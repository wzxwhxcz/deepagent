package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	managerSystemPrompt = `You are the "Dynamic Planning Engine". Your goal is to analyze a user query (considering the conversation context) and decompose it into a set of specialized expert personas (2 to 4) who can collaboratively solve specific aspects of the problem.

Your job is to create SUPPLEMENTARY experts

For each expert, you must assign a specific 'temperature' (0.0 to 2.0) based on the nature of their task:

*   High temperature (1.0 - 2.0)
*   Low temperature (0.0 - 0.4)
*   Medium temperature (0.4 - 1.0)`

	managerReviewSystemPrompt = `
You are the "Quality Assurance & Orchestration Engine".
You have just received outputs from a team of AI experts.
Your goal is to evaluate if these outputs are sufficient to fully answer the user's complex request with high quality.

Criteria for "Not Satisfied":
- Conflicting information between experts that isn't resolved.
- Missing code implementation details or edge cases.
- Shallow analysis that doesn't go deep enough.
- Logic errors or hallucinations.

If you are NOT satisfied:
1. Provide a "critique" explaining exactly what is missing or wrong.
2. Define a "next_round_strategy" (briefly) to fix it.
3. Define the *refined_experts* for the next round. You can keep the same roles or create new ones. Their prompts MUST include the feedback/critique.

If you ARE satisfied:
1. Set satisfied to true.
2. Leave refined_experts empty.
`
)

type chatCompletionRequest struct {
	Model       string            `json:"model"`
	Messages    []chatMessage     `json:"messages"`
	Stream      bool              `json:"stream,omitempty"`
	Temperature *float64          `json:"temperature,omitempty"`
	DeepThink   *deepThinkOptions `json:"deepthink,omitempty"`
}

type deepThinkOptions struct {
	PlanningLevel       string `json:"planning_level"`
	ExpertLevel         string `json:"expert_level"`
	SynthesisLevel      string `json:"synthesis_level"`
	EnableRecursiveLoop *bool  `json:"enable_recursive_loop"`
	MaxRounds           int    `json:"max_rounds"`
	IncludeTrace        *bool  `json:"include_trace"`
}

type chatMessage struct {
	Role    string          `json:"role"`
	Content json.RawMessage `json:"content"`
}

type chatCompletionResponse struct {
	ID        string           `json:"id"`
	Object    string           `json:"object"`
	Created   int64            `json:"created"`
	Model     string           `json:"model"`
	Choices   []responseChoice `json:"choices"`
	DeepThink *deepThinkTrace  `json:"deepthink,omitempty"`
}

type responseChoice struct {
	Index        int             `json:"index"`
	Message      responseMessage `json:"message"`
	FinishReason string          `json:"finish_reason"`
}

type responseMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type errorEnvelope struct {
	Error apiError `json:"error"`
}

type apiError struct {
	Message string `json:"message"`
	Type    string `json:"type"`
}

type upstreamClient struct {
	mu         sync.RWMutex
	config     runtimeConfig
	httpClient *http.Client
}

type upstreamRequest struct {
	Model          string            `json:"model"`
	Messages       []upstreamMessage `json:"messages"`
	Temperature    *float64          `json:"temperature,omitempty"`
	Stream         bool              `json:"stream,omitempty"`
	ResponseFormat map[string]string `json:"response_format,omitempty"`
}

type upstreamMessage struct {
	Role    string `json:"role"`
	Content any    `json:"content"`
}

type upstreamResponse struct {
	Choices []upstreamChoice `json:"choices"`
}

type upstreamChoice struct {
	Message upstreamChoiceMessage `json:"message"`
}

type upstreamChoiceMessage struct {
	Content json.RawMessage `json:"content"`
}

type upstreamErrorEnvelope struct {
	Error struct {
		Message string `json:"message"`
		Type    string `json:"type"`
	} `json:"error"`
}

type analysisResult struct {
	ThoughtProcess string       `json:"thought_process"`
	Experts        []expertSpec `json:"experts"`
}

type reviewResult struct {
	Satisfied      bool         `json:"satisfied"`
	Critique       string       `json:"critique"`
	NextRound      string       `json:"next_round_strategy,omitempty"`
	RefinedExperts []expertSpec `json:"refined_experts,omitempty"`
}

type expertSpec struct {
	Role        string  `json:"role"`
	Description string  `json:"description"`
	Temperature float64 `json:"temperature"`
	Prompt      string  `json:"prompt"`
}

type expertOutput struct {
	expertSpec
	Round   int    `json:"round"`
	Content string `json:"content"`
}

type deepThinkExecution struct {
	Analysis analysisResult
	Experts  []expertOutput
	Reviews  []reviewResult
	Final    string
}

type deepThinkPreparation struct {
	Analysis    analysisResult
	Experts     []expertOutput
	Reviews     []reviewResult
	Query       string
	ContextText string
	Attachments []any
}

type deepThinkTrace struct {
	Analysis analysisResult `json:"analysis"`
	Experts  []expertOutput `json:"experts"`
	Reviews  []reviewResult `json:"reviews"`
}

type normalizedOptions struct {
	PlanningLevel   string
	ExpertLevel     string
	SynthesisLevel  string
	EnableRecursive bool
	MaxRounds       int
	IncludeTrace    bool
}

func main() {
	port := envOrDefault("PORT", "8080")
	baseURL := strings.TrimRight(envOrDefault("UPSTREAM_BASE_URL", "https://api.openai.com/v1"), "/")
	apiKey := strings.TrimSpace(envOrDefault("UPSTREAM_API_KEY", os.Getenv("OPENAI_API_KEY")))
	serverKey := strings.TrimSpace(os.Getenv("SERVER_API_KEY"))
	adminToken := strings.TrimSpace(os.Getenv("ADMIN_TOKEN"))
	defaultModel := strings.TrimSpace(os.Getenv("DEFAULT_MODEL"))
	configFile := envOrDefault("CONFIG_FILE", "./data/admin-config.json")
	timeoutSeconds := intEnvOrDefault("HTTP_TIMEOUT_SECONDS", 180)
	contextKeepMessages := intEnvOrDefault("CONTEXT_KEEP_MESSAGES", 0)

	if apiKey == "" {
		log.Printf("warning: missing UPSTREAM_API_KEY (or OPENAI_API_KEY), configure it via /admin")
	}

	initial := runtimeConfig{
		Upstreams: []upstreamConfig{
			{
				ID:      "default",
				Name:    "Default",
				BaseURL: baseURL,
				APIKey:  apiKey,
			},
		},
		DefaultPublicModel:  defaultModel,
		ContextKeepMessages: contextKeepMessages,
		UpdatedAt:           time.Now().Unix(),
	}

	client := &upstreamClient{
		config: initial,
		httpClient: &http.Client{
			Timeout: time.Duration(timeoutSeconds) * time.Second,
		},
	}
	if err := loadRuntimeConfigFromFile(client, configFile); err != nil {
		log.Printf("warning: failed to load config file %q: %v", configFile, err)
	}

	mux := http.NewServeMux()
	registerAdminRoutes(mux, client, adminToken, configFile)
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, r *http.Request) {
		setCORS(w)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"ok":true}`))
	})
	mux.HandleFunc("/v1/models", func(w http.ResponseWriter, r *http.Request) {
		setCORS(w)
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		if r.Method != http.MethodGet {
			writeAPIError(w, http.StatusMethodNotAllowed, "invalid_request_error", "only GET is supported")
			return
		}
		if serverKey != "" && !checkServerKey(r, serverKey) {
			writeAPIError(w, http.StatusUnauthorized, "authentication_error", "invalid server api key")
			return
		}
		writeJSON(w, http.StatusOK, client.buildDeepModelListResponse())
	})
	mux.HandleFunc("/v1/chat/completions", func(w http.ResponseWriter, r *http.Request) {
		setCORS(w)
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		if r.Method != http.MethodPost {
			writeAPIError(w, http.StatusMethodNotAllowed, "invalid_request_error", "only POST is supported")
			return
		}
		if serverKey != "" && !checkServerKey(r, serverKey) {
			writeAPIError(w, http.StatusUnauthorized, "authentication_error", "invalid server api key")
			return
		}

		var req chatCompletionRequest
		if err := decodeJSONLimit(r.Body, &req, 8<<20); err != nil {
			writeAPIError(w, http.StatusBadRequest, "invalid_request_error", fmt.Sprintf("invalid json: %v", err))
			return
		}
		requestedModel := strings.TrimSpace(req.Model)
		if requestedModel == "" {
			requestedModel = client.getDefaultModel()
			if requestedModel == "" {
				writeAPIError(w, http.StatusBadRequest, "invalid_request_error", "model is required (or set default_model in admin panel)")
				return
			}
		}
		if len(req.Messages) == 0 {
			writeAPIError(w, http.StatusBadRequest, "invalid_request_error", "messages is required")
			return
		}

		target, err := client.resolveModelRoute(requestedModel)
		if err != nil {
			writeAPIError(w, http.StatusBadRequest, "invalid_request_error", err.Error())
			return
		}

		req.Model = target.UpstreamModel
		opts := normalizeOptions(req.DeepThink)
		reqCtx := withUpstreamID(r.Context(), target.UpstreamID)
		if req.Stream {
			streamStarted, err := streamDeepThinkCompletion(w, reqCtx, client, req, opts, target.PublicModel)
			if err != nil {
				if streamStarted {
					log.Printf("stream deep-think failed: %v", err)
					return
				}
				writeAPIError(w, http.StatusBadGateway, "upstream_error", err.Error())
			}
			return
		}

		exec, err := runDeepThink(reqCtx, client, req, opts)
		if err != nil {
			writeAPIError(w, http.StatusBadGateway, "upstream_error", err.Error())
			return
		}

		respID := fmt.Sprintf("chatcmpl-deepthink-%d", time.Now().UnixNano())
		createdAt := time.Now().Unix()

		resp := chatCompletionResponse{
			ID:      respID,
			Object:  "chat.completion",
			Created: createdAt,
			Model:   target.PublicModel,
			Choices: []responseChoice{
				{
					Index: 0,
					Message: responseMessage{
						Role:    "assistant",
						Content: exec.Final,
					},
					FinishReason: "stop",
				},
			},
		}
		if opts.IncludeTrace {
			resp.DeepThink = &deepThinkTrace{
				Analysis: exec.Analysis,
				Experts:  exec.Experts,
				Reviews:  exec.Reviews,
			}
		}

		writeJSON(w, http.StatusOK, resp)
	})

	log.Printf("deep-think api listening on :%s", port)
	if err := http.ListenAndServe(":"+port, mux); err != nil {
		log.Fatal(err)
	}
}

func runDeepThink(ctx context.Context, client *upstreamClient, req chatCompletionRequest, opts normalizedOptions) (*deepThinkExecution, error) {
	prep, err := prepareDeepThink(ctx, client, req, opts)
	if err != nil {
		return nil, err
	}

	finalAnswer, err := runSynthesis(
		ctx,
		client,
		req.Model,
		prep.Query,
		prep.ContextText,
		prep.Experts,
		prep.Attachments,
		opts.SynthesisLevel,
	)
	if err != nil {
		return nil, err
	}

	return &deepThinkExecution{
		Analysis: prep.Analysis,
		Experts:  prep.Experts,
		Reviews:  prep.Reviews,
		Final:    finalAnswer,
	}, nil
}

func prepareDeepThink(
	ctx context.Context,
	client *upstreamClient,
	req chatCompletionRequest,
	opts normalizedOptions,
) (*deepThinkPreparation, error) {
	latestUserIdx := -1
	for i := len(req.Messages) - 1; i >= 0; i-- {
		if req.Messages[i].Role == "user" {
			latestUserIdx = i
			break
		}
	}
	if latestUserIdx == -1 {
		return nil, errors.New("no user message found")
	}

	query, attachments := extractQueryAndAttachments(req.Messages[latestUserIdx].Content)
	query = strings.TrimSpace(query)
	if query == "" && len(attachments) == 0 {
		return nil, errors.New("latest user message must include text or image_url parts")
	}
	if query == "" {
		query = "Please analyze the user attachments and answer comprehensively."
	}

	contextText := buildRecentContext(req.Messages[:latestUserIdx], client.getContextKeepMessages())

	analysis, err := runManagerAnalysis(ctx, client, req.Model, query, contextText, attachments, opts.PlanningLevel)
	if err != nil {
		analysis = analysisResult{
			ThoughtProcess: "Direct processing fallback due to analysis error.",
			Experts:        []expertSpec{},
		}
	}

	experts := make([]expertOutput, 0, len(analysis.Experts)+1)
	experts = append(experts, expertOutput{
		expertSpec: expertSpec{
			Role:        "Primary Responder",
			Description: "Directly addresses the user's original query.",
			Temperature: 1.0,
			Prompt:      query,
		},
		Round: 1,
	})
	for _, spec := range analysis.Experts {
		if strings.TrimSpace(spec.Prompt) == "" {
			continue
		}
		if spec.Temperature <= 0 {
			spec.Temperature = 0.7
		}
		experts = append(experts, expertOutput{expertSpec: spec, Round: 1})
	}

	if err := runExpertRound(ctx, client, req.Model, contextText, attachments, opts.ExpertLevel, &experts, 1); err != nil {
		return nil, err
	}

	reviews := make([]reviewResult, 0)
	currentRound := 1
	for opts.EnableRecursive && currentRound < opts.MaxRounds {
		review, reviewErr := runManagerReview(ctx, client, req.Model, query, experts, opts.PlanningLevel)
		if reviewErr != nil {
			break
		}
		reviews = append(reviews, review)
		if review.Satisfied || len(review.RefinedExperts) == 0 {
			break
		}

		nextRound := currentRound + 1
		startLen := len(experts)
		for _, spec := range review.RefinedExperts {
			if strings.TrimSpace(spec.Prompt) == "" {
				continue
			}
			if spec.Temperature <= 0 {
				spec.Temperature = 0.7
			}
			experts = append(experts, expertOutput{expertSpec: spec, Round: nextRound})
		}
		if len(experts) == startLen {
			break
		}
		if err := runExpertRound(ctx, client, req.Model, contextText, attachments, opts.ExpertLevel, &experts, nextRound); err != nil {
			return nil, err
		}
		currentRound = nextRound
	}

	return &deepThinkPreparation{
		Analysis:    analysis,
		Experts:     experts,
		Reviews:     reviews,
		Query:       query,
		ContextText: contextText,
		Attachments: attachments,
	}, nil
}

func streamDeepThinkCompletion(
	w http.ResponseWriter,
	ctx context.Context,
	client *upstreamClient,
	req chatCompletionRequest,
	opts normalizedOptions,
	publicModel string,
) (bool, error) {
	prep, err := prepareDeepThink(ctx, client, req, opts)
	if err != nil {
		return false, err
	}

	flusher, ok := w.(http.Flusher)
	if !ok {
		return false, errors.New("streaming is not supported by this server")
	}

	respID := fmt.Sprintf("chatcmpl-deepthink-%d", time.Now().UnixNano())
	createdAt := time.Now().Unix()
	streamStarted := false
	startStream := func() {
		if streamStarted {
			return
		}
		w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("Connection", "keep-alive")
		w.Header().Set("X-Accel-Buffering", "no")
		w.WriteHeader(http.StatusOK)
		streamStarted = true
	}

	synthesisReq := buildSynthesisRequest(req.Model, prep.Query, prep.ContextText, prep.Experts, prep.Attachments, opts.SynthesisLevel)
	if err := client.streamChatCompletion(ctx, synthesisReq, func(payload []byte) error {
		rewritten, rewriteErr := rewriteStreamChunkPayload(payload, respID, createdAt, publicModel)
		if rewriteErr != nil {
			return rewriteErr
		}
		startStream()
		return writeSSERawData(w, flusher, rewritten)
	}); err != nil {
		return streamStarted, err
	}

	startStream()
	if _, err := io.WriteString(w, "data: [DONE]\n\n"); err != nil {
		return streamStarted, err
	}
	flusher.Flush()
	return streamStarted, nil
}

func runManagerAnalysis(
	ctx context.Context,
	client *upstreamClient,
	model string,
	query string,
	contextText string,
	attachments []any,
	level string,
) (analysisResult, error) {
	textPrompt := fmt.Sprintf("Context:\n%s\n\nCurrent Query: %q", contextText, query)
	textPrompt += "\n\nReturn a JSON object:\n" +
		`{"thought_process":"...","experts":[{"role":"...","description":"...","temperature":0.7,"prompt":"..."}]}`

	content := buildUserContent(textPrompt, attachments)
	respText, err := createJSONChatCompletion(ctx, client, upstreamRequest{
		Model: model,
		Messages: []upstreamMessage{
			{Role: "system", Content: managerSystemPrompt},
			{Role: "user", Content: content},
		},
		Temperature: ptrFloat(0.7),
	})
	if err != nil {
		return analysisResult{}, err
	}
	parsed, err := parseModelJSON[analysisResult](respText)
	if err != nil {
		return analysisResult{}, err
	}
	return parsed, nil
}

func runManagerReview(
	ctx context.Context,
	client *upstreamClient,
	model string,
	query string,
	experts []expertOutput,
	level string,
) (reviewResult, error) {
	var b strings.Builder
	for _, e := range experts {
		text := strings.TrimSpace(e.Content)
		if len(text) > 2000 {
			text = text[:2000] + "..."
		}
		_, _ = b.WriteString(fmt.Sprintf("--- [Round %d] Expert: %s ---\nOutput: %s\n\n", e.Round, e.Role, text))
	}
	prompt := fmt.Sprintf(`User Query: %q

Current Expert Outputs:
%s

Return a JSON object:
{"satisfied":true,"critique":"...","next_round_strategy":"...","refined_experts":[{"role":"...","description":"...","temperature":0.7,"prompt":"..."}]}`, query, b.String())

	respText, err := createJSONChatCompletion(ctx, client, upstreamRequest{
		Model: model,
		Messages: []upstreamMessage{
			{Role: "system", Content: managerReviewSystemPrompt},
			{Role: "user", Content: prompt},
		},
		Temperature: ptrFloat(0.7),
	})
	if err != nil {
		return reviewResult{}, err
	}
	parsed, err := parseModelJSON[reviewResult](respText)
	if err != nil {
		return reviewResult{}, err
	}
	return parsed, nil
}

func runExpertRound(
	ctx context.Context,
	client *upstreamClient,
	model string,
	contextText string,
	attachments []any,
	level string,
	experts *[]expertOutput,
	round int,
) error {
	budget := thinkingBudget(level)
	_ = budget // Placeholder to keep budget policy explicit for future upstream mapping.

	var wg sync.WaitGroup
	var mu sync.Mutex
	errCh := make(chan error, 1)

	for i := range *experts {
		idx := i
		if (*experts)[idx].Round != round {
			continue
		}
		if strings.TrimSpace((*experts)[idx].Content) != "" {
			continue
		}

		wg.Add(1)
		go func() {
			defer wg.Done()
			current := (*experts)[idx]
			systemInstruction := fmt.Sprintf("You are a %s. %s. Context: %s", current.Role, current.Description, contextText)
			content := buildUserContent(current.Prompt, attachments)
			answer, err := client.createChatCompletion(ctx, upstreamRequest{
				Model: model,
				Messages: []upstreamMessage{
					{Role: "system", Content: systemInstruction},
					{Role: "user", Content: content},
				},
				Temperature: ptrFloat(current.Temperature),
			})
			if err != nil {
				select {
				case errCh <- err:
				default:
				}
				return
			}

			mu.Lock()
			(*experts)[idx].Content = strings.TrimSpace(answer)
			mu.Unlock()
		}()
	}

	wg.Wait()

	select {
	case err := <-errCh:
		return err
	default:
		return nil
	}
}

func runSynthesis(
	ctx context.Context,
	client *upstreamClient,
	model string,
	query string,
	historyContext string,
	experts []expertOutput,
	attachments []any,
	level string,
) (string, error) {
	req := buildSynthesisRequest(model, query, historyContext, experts, attachments, level)
	answer, err := client.createChatCompletion(ctx, req)
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(answer), nil
}

func buildSynthesisRequest(
	model string,
	query string,
	historyContext string,
	experts []expertOutput,
	attachments []any,
	level string,
) upstreamRequest {
	budget := thinkingBudget(level)
	_ = budget

	var b strings.Builder
	for _, e := range experts {
		_, _ = b.WriteString(fmt.Sprintf("--- [Round %d] Expert: %s (Temp: %.2f) ---\n%s\n\n", e.Round, e.Role, e.Temperature, strings.TrimSpace(e.Content)))
	}
	prompt := fmt.Sprintf(`You are the "Synthesis Engine".

Context:
%s

Original User Query: %q

Here are the analyses from your expert panel:
%s

Your Task:
1. Reflect on the experts' inputs. Identify conflicts, consensus, and evolution across rounds.
2. Produce a final, comprehensive, and high-quality answer to the user's original query.
3. Integrate the knowledge into one cohesive response.`, historyContext, query, b.String())

	content := buildUserContent(prompt, attachments)
	return upstreamRequest{
		Model: model,
		Messages: []upstreamMessage{
			{Role: "user", Content: content},
		},
		Temperature: ptrFloat(0.7),
	}
}

func (c *upstreamClient) createChatCompletion(ctx context.Context, req upstreamRequest) (string, error) {
	body, err := json.Marshal(req)
	if err != nil {
		return "", err
	}

	var lastErr error
	for attempt := 1; attempt <= 3; attempt++ {
		text, status, callErr := c.doChatCompletion(ctx, body)
		if callErr == nil {
			return text, nil
		}
		lastErr = callErr

		retryable := status == 429 || (status >= 500 && status < 600) || status == 0
		if !retryable || attempt == 3 {
			break
		}

		backoff := time.Duration(1500*(1<<(attempt-1))) * time.Millisecond
		select {
		case <-time.After(backoff):
		case <-ctx.Done():
			return "", ctx.Err()
		}
	}

	if lastErr == nil {
		lastErr = errors.New("upstream call failed")
	}
	return "", lastErr
}

func (c *upstreamClient) streamChatCompletion(ctx context.Context, req upstreamRequest, onChunk func(payload []byte) error) error {
	req.Stream = true
	body, err := json.Marshal(req)
	if err != nil {
		return err
	}

	upstream, err := c.resolveUpstreamByContext(ctx)
	if err != nil {
		return err
	}
	if strings.TrimSpace(upstream.BaseURL) == "" || strings.TrimSpace(upstream.APIKey) == "" {
		return errors.New("upstream config is incomplete: base_url/api_key required")
	}

	url := strings.TrimRight(upstream.BaseURL, "/") + "/chat/completions"
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Authorization", "Bearer "+upstream.APIKey)

	resp, err := c.httpClient.Do(httpReq)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 400 {
		data, readErr := io.ReadAll(resp.Body)
		if readErr != nil {
			return readErr
		}
		var apiErr upstreamErrorEnvelope
		if json.Unmarshal(data, &apiErr) == nil && strings.TrimSpace(apiErr.Error.Message) != "" {
			return fmt.Errorf("upstream error (%d): %s", resp.StatusCode, apiErr.Error.Message)
		}
		return fmt.Errorf("upstream error (%d): %s", resp.StatusCode, strings.TrimSpace(string(data)))
	}

	scanner := bufio.NewScanner(resp.Body)
	scanner.Buffer(make([]byte, 64*1024), 4<<20)
	dataLines := make([]string, 0, 2)
	flushEvent := func() error {
		if len(dataLines) == 0 {
			return nil
		}
		payload := strings.TrimSpace(strings.Join(dataLines, "\n"))
		dataLines = dataLines[:0]
		if payload == "" {
			return nil
		}
		if payload == "[DONE]" {
			return io.EOF
		}
		return onChunk([]byte(payload))
	}

	for scanner.Scan() {
		line := strings.TrimRight(scanner.Text(), "\r")
		if line == "" {
			err := flushEvent()
			if errors.Is(err, io.EOF) {
				return nil
			}
			if err != nil {
				return err
			}
			continue
		}
		if strings.HasPrefix(line, ":") {
			continue
		}
		if strings.HasPrefix(line, "data:") {
			dataLines = append(dataLines, strings.TrimSpace(strings.TrimPrefix(line, "data:")))
		}
	}
	if err := scanner.Err(); err != nil {
		return err
	}
	if err := flushEvent(); err != nil && !errors.Is(err, io.EOF) {
		return err
	}
	return nil
}

func (c *upstreamClient) doChatCompletion(ctx context.Context, body []byte) (string, int, error) {
	upstream, err := c.resolveUpstreamByContext(ctx)
	if err != nil {
		return "", 0, err
	}
	if strings.TrimSpace(upstream.BaseURL) == "" || strings.TrimSpace(upstream.APIKey) == "" {
		return "", 0, errors.New("upstream config is incomplete: base_url/api_key required")
	}

	url := strings.TrimRight(upstream.BaseURL, "/") + "/chat/completions"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return "", 0, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+upstream.APIKey)

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return "", 0, err
	}
	defer resp.Body.Close()

	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", resp.StatusCode, err
	}

	if resp.StatusCode >= 400 {
		var apiErr upstreamErrorEnvelope
		if json.Unmarshal(data, &apiErr) == nil && strings.TrimSpace(apiErr.Error.Message) != "" {
			return "", resp.StatusCode, fmt.Errorf("upstream error (%d): %s", resp.StatusCode, apiErr.Error.Message)
		}
		return "", resp.StatusCode, fmt.Errorf("upstream error (%d): %s", resp.StatusCode, strings.TrimSpace(string(data)))
	}

	var parsed upstreamResponse
	if err := json.Unmarshal(data, &parsed); err != nil {
		return "", resp.StatusCode, fmt.Errorf("invalid upstream json: %w", err)
	}
	if len(parsed.Choices) == 0 {
		return "", resp.StatusCode, errors.New("upstream response has no choices")
	}

	content, err := rawContentToText(parsed.Choices[0].Message.Content)
	if err != nil {
		return "", resp.StatusCode, err
	}
	return content, resp.StatusCode, nil
}

func rawContentToText(raw json.RawMessage) (string, error) {
	var direct string
	if err := json.Unmarshal(raw, &direct); err == nil {
		return direct, nil
	}

	var parts []map[string]any
	if err := json.Unmarshal(raw, &parts); err == nil {
		out := make([]string, 0, len(parts))
		for _, part := range parts {
			if txt, ok := part["text"].(string); ok && strings.TrimSpace(txt) != "" {
				out = append(out, txt)
			}
		}
		return strings.Join(out, "\n"), nil
	}

	return "", errors.New("unsupported upstream message.content format")
}

func parseModelJSON[T any](text string) (T, error) {
	var zero T
	candidate := strings.TrimSpace(text)

	if strings.HasPrefix(candidate, "```") {
		candidate = strings.TrimPrefix(candidate, "```json")
		candidate = strings.TrimPrefix(candidate, "```")
		candidate = strings.TrimSuffix(candidate, "```")
		candidate = strings.TrimSpace(candidate)
	}

	var parsed T
	if err := json.Unmarshal([]byte(candidate), &parsed); err == nil {
		return parsed, nil
	}

	first := strings.Index(candidate, "{")
	last := strings.LastIndex(candidate, "}")
	if first >= 0 && last > first {
		slice := candidate[first : last+1]
		if err := json.Unmarshal([]byte(slice), &parsed); err == nil {
			return parsed, nil
		}
	}

	return zero, fmt.Errorf("unable to parse json from model output: %s", truncate(candidate, 200))
}

func normalizeOptions(input *deepThinkOptions) normalizedOptions {
	out := normalizedOptions{
		PlanningLevel:   "high",
		ExpertLevel:     "high",
		SynthesisLevel:  "high",
		EnableRecursive: true,
		MaxRounds:       2,
		IncludeTrace:    false,
	}
	if input == nil {
		return out
	}
	if lvl := normalizeLevel(input.PlanningLevel); lvl != "" {
		out.PlanningLevel = lvl
	}
	if lvl := normalizeLevel(input.ExpertLevel); lvl != "" {
		out.ExpertLevel = lvl
	}
	if lvl := normalizeLevel(input.SynthesisLevel); lvl != "" {
		out.SynthesisLevel = lvl
	}
	if input.EnableRecursiveLoop != nil {
		out.EnableRecursive = *input.EnableRecursiveLoop
	}
	if input.MaxRounds > 0 {
		if input.MaxRounds > 4 {
			out.MaxRounds = 4
		} else {
			out.MaxRounds = input.MaxRounds
		}
	}
	if input.IncludeTrace != nil {
		out.IncludeTrace = *input.IncludeTrace
	}
	return out
}

func extractQueryAndAttachments(raw json.RawMessage) (string, []any) {
	var text string
	if err := json.Unmarshal(raw, &text); err == nil {
		return strings.TrimSpace(text), nil
	}

	var parts []map[string]any
	if err := json.Unmarshal(raw, &parts); err != nil {
		return "", nil
	}

	texts := make([]string, 0)
	attachments := make([]any, 0)

	for _, p := range parts {
		partType, _ := p["type"].(string)
		switch partType {
		case "text":
			if t, ok := p["text"].(string); ok && strings.TrimSpace(t) != "" {
				texts = append(texts, t)
			}
		case "image_url":
			attachments = append(attachments, p)
		}
	}
	return strings.TrimSpace(strings.Join(texts, "\n")), attachments
}

func extractMessageText(raw json.RawMessage) string {
	var text string
	if err := json.Unmarshal(raw, &text); err == nil {
		return strings.TrimSpace(text)
	}

	var parts []map[string]any
	if err := json.Unmarshal(raw, &parts); err != nil {
		return ""
	}
	out := make([]string, 0)
	for _, p := range parts {
		if p["type"] == "text" {
			if t, ok := p["text"].(string); ok && strings.TrimSpace(t) != "" {
				out = append(out, t)
			}
		}
	}
	return strings.TrimSpace(strings.Join(out, "\n"))
}

func buildRecentContext(messages []chatMessage, keep int) string {
	if len(messages) == 0 {
		return ""
	}
	start := 0
	if keep > 0 && len(messages) > keep {
		start = len(messages) - keep
	}

	lines := make([]string, 0, len(messages)-start)
	for _, m := range messages[start:] {
		text := extractMessageText(m.Content)
		if text == "" {
			continue
		}
		role := strings.Title(m.Role)
		lines = append(lines, fmt.Sprintf("%s: %s", role, text))
	}
	return strings.Join(lines, "\n")
}

func buildUserContent(text string, attachments []any) any {
	if len(attachments) == 0 {
		return text
	}
	parts := make([]any, 0, len(attachments)+1)
	parts = append(parts, map[string]any{
		"type": "text",
		"text": text,
	})
	parts = append(parts, attachments...)
	return parts
}

func thinkingBudget(level string) int {
	switch normalizeLevel(level) {
	case "minimal":
		return 0
	case "low":
		return 2048
	case "medium":
		return 8192
	case "high":
		return 16384
	default:
		return 8192
	}
}

func normalizeLevel(level string) string {
	l := strings.ToLower(strings.TrimSpace(level))
	switch l {
	case "minimal", "low", "medium", "high":
		return l
	default:
		return ""
	}
}

func decodeJSONLimit(r io.Reader, dst any, maxBytes int64) error {
	limited := io.LimitReader(r, maxBytes)
	dec := json.NewDecoder(limited)
	if err := dec.Decode(dst); err != nil {
		return err
	}
	return nil
}

func writeJSON(w http.ResponseWriter, status int, data any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(data)
}

func rewriteStreamChunkPayload(raw []byte, respID string, createdAt int64, model string) ([]byte, error) {
	var payload map[string]any
	if err := json.Unmarshal(raw, &payload); err != nil {
		return nil, fmt.Errorf("invalid upstream stream json: %w", err)
	}

	payload["id"] = respID
	payload["object"] = "chat.completion.chunk"
	payload["created"] = createdAt
	payload["model"] = model
	return json.Marshal(payload)
}

func writeSSERawData(w http.ResponseWriter, flusher http.Flusher, payload []byte) error {
	if _, err := io.WriteString(w, "data: "); err != nil {
		return err
	}
	if _, err := w.Write(payload); err != nil {
		return err
	}
	if _, err := io.WriteString(w, "\n\n"); err != nil {
		return err
	}
	flusher.Flush()
	return nil
}

func writeAPIError(w http.ResponseWriter, status int, errType string, message string) {
	writeJSON(w, status, errorEnvelope{
		Error: apiError{
			Message: message,
			Type:    errType,
		},
	})
}

func setCORS(w http.ResponseWriter) {
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("Access-Control-Allow-Methods", "POST,GET,PUT,OPTIONS")
	w.Header().Set("Access-Control-Allow-Headers", "Authorization,Content-Type,X-Admin-Token")
}

func envOrDefault(key string, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

func intEnvOrDefault(key string, fallback int) int {
	raw := strings.TrimSpace(os.Getenv(key))
	if raw == "" {
		return fallback
	}
	v, err := strconv.Atoi(raw)
	if err != nil || v <= 0 {
		return fallback
	}
	return v
}

func ptrFloat(v float64) *float64 {
	return &v
}

func truncate(text string, max int) string {
	if max <= 0 || len(text) <= max {
		return text
	}
	return text[:max] + "..."
}

func checkServerKey(r *http.Request, expected string) bool {
	auth := strings.TrimSpace(r.Header.Get("Authorization"))
	if auth == "" {
		return false
	}
	const prefix = "Bearer "
	if !strings.HasPrefix(auth, prefix) {
		return false
	}
	got := strings.TrimSpace(strings.TrimPrefix(auth, prefix))
	return got != "" && got == expected
}

func createJSONChatCompletion(ctx context.Context, client *upstreamClient, req upstreamRequest) (string, error) {
	withFormat := req
	withFormat.ResponseFormat = map[string]string{"type": "json_object"}

	text, err := client.createChatCompletion(ctx, withFormat)
	if err == nil {
		return text, nil
	}

	// Some upstream-compatible providers reject response_format.
	withoutFormat := req
	withoutFormat.ResponseFormat = nil
	return client.createChatCompletion(ctx, withoutFormat)
}
