package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

type upstreamConfig struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	BaseURL string `json:"base_url"`
	APIKey  string `json:"api_key"`
}

type modelRoute struct {
	PublicModel   string `json:"public_model"`
	UpstreamID    string `json:"upstream_id"`
	UpstreamModel string `json:"upstream_model"`
}

type runtimeConfig struct {
	Upstreams           []upstreamConfig `json:"upstreams"`
	Routes              []modelRoute     `json:"routes"`
	DefaultPublicModel  string           `json:"default_public_model"`
	ContextKeepMessages int              `json:"context_keep_messages,omitempty"`
	UpdatedAt           int64            `json:"updated_at"`
}

type modelResolution struct {
	PublicModel   string
	UpstreamID    string
	UpstreamModel string
}

type modelListResponse struct {
	Object string          `json:"object"`
	Data   []modelListItem `json:"data"`
}

type modelListItem struct {
	ID       string            `json:"id"`
	Object   string            `json:"object"`
	Created  int64             `json:"created"`
	OwnedBy  string            `json:"owned_by"`
	Metadata map[string]string `json:"metadata,omitempty"`
}

type ctxKey string

const (
	contextUpstreamID ctxKey = "deep_upstream_id"
)

func withUpstreamID(ctx context.Context, upstreamID string) context.Context {
	if strings.TrimSpace(upstreamID) == "" {
		return ctx
	}
	return context.WithValue(ctx, contextUpstreamID, upstreamID)
}

func upstreamIDFromContext(ctx context.Context) string {
	v := ctx.Value(contextUpstreamID)
	upstreamID, _ := v.(string)
	return strings.TrimSpace(upstreamID)
}

func registerAdminRoutes(mux *http.ServeMux, client *upstreamClient, adminToken string, configFile string) {
	mux.HandleFunc("/admin/logout", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodPost {
			writeAPIError(w, http.StatusMethodNotAllowed, "invalid_request_error", "only GET/POST are supported")
			return
		}
		http.SetCookie(w, &http.Cookie{
			Name:     "admin_token",
			Value:    "",
			Path:     "/",
			HttpOnly: true,
			MaxAge:   -1,
			SameSite: http.SameSiteLaxMode,
		})
		http.Redirect(w, r, "/admin", http.StatusFound)
	})

	mux.HandleFunc("/admin", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			writeAPIError(w, http.StatusMethodNotAllowed, "invalid_request_error", "only GET is supported")
			return
		}

		// If ADMIN_TOKEN is enabled, allow "?token=..." to establish a session cookie.
		if strings.TrimSpace(adminToken) != "" {
			qToken := strings.TrimSpace(r.URL.Query().Get("token"))
			if qToken != "" && qToken == adminToken {
				http.SetCookie(w, &http.Cookie{
					Name:     "admin_token",
					Value:    qToken,
					Path:     "/",
					HttpOnly: true,
					MaxAge:   86400,
					SameSite: http.SameSiteLaxMode,
				})
				http.Redirect(w, r, "/admin", http.StatusFound)
				return
			}
			if !checkAdminAccess(r, adminToken) {
				w.Header().Set("Content-Type", "text/html; charset=utf-8")
				_, _ = w.Write([]byte(adminLoginHTML))
				return
			}
		}

		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(adminPanelHTML))
	})

	mux.HandleFunc("/admin/api/config", func(w http.ResponseWriter, r *http.Request) {
		setCORS(w)
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		if !checkAdminAccess(r, adminToken) {
			writeAPIError(w, http.StatusUnauthorized, "authentication_error", "invalid admin token")
			return
		}

		switch r.Method {
		case http.MethodGet:
			writeJSON(w, http.StatusOK, client.getConfigSnapshot())
			return
		case http.MethodPut:
			var incoming runtimeConfig
			if err := decodeJSONLimit(r.Body, &incoming, 4<<20); err != nil {
				writeAPIError(w, http.StatusBadRequest, "invalid_request_error", fmt.Sprintf("invalid config json: %v", err))
				return
			}
			normalized, err := normalizeRuntimeConfig(incoming)
			if err != nil {
				writeAPIError(w, http.StatusBadRequest, "invalid_request_error", err.Error())
				return
			}
			client.setConfig(normalized)
			if err := saveRuntimeConfigToFile(configFile, normalized); err != nil {
				writeAPIError(w, http.StatusInternalServerError, "server_error", fmt.Sprintf("save config failed: %v", err))
				return
			}
			writeJSON(w, http.StatusOK, normalized)
			return
		default:
			writeAPIError(w, http.StatusMethodNotAllowed, "invalid_request_error", "only GET/PUT are supported")
			return
		}
	})

	mux.HandleFunc("/admin/api/upstream-models", func(w http.ResponseWriter, r *http.Request) {
		setCORS(w)
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		if r.Method != http.MethodGet {
			writeAPIError(w, http.StatusMethodNotAllowed, "invalid_request_error", "only GET is supported")
			return
		}
		if !checkAdminAccess(r, adminToken) {
			writeAPIError(w, http.StatusUnauthorized, "authentication_error", "invalid admin token")
			return
		}
		upstreamID := strings.TrimSpace(r.URL.Query().Get("upstream_id"))
		models, usedUpstreamID, err := client.fetchUpstreamModels(r.Context(), upstreamID)
		if err != nil {
			writeAPIError(w, http.StatusBadGateway, "upstream_error", err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"upstream_id": usedUpstreamID,
			"models":      models,
		})
	})

	mux.HandleFunc("/admin/api/deep-models", func(w http.ResponseWriter, r *http.Request) {
		setCORS(w)
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		if r.Method != http.MethodGet {
			writeAPIError(w, http.StatusMethodNotAllowed, "invalid_request_error", "only GET is supported")
			return
		}
		if !checkAdminAccess(r, adminToken) {
			writeAPIError(w, http.StatusUnauthorized, "authentication_error", "invalid admin token")
			return
		}
		writeJSON(w, http.StatusOK, client.buildDeepModelListResponse())
	})
}

func checkAdminAccess(r *http.Request, expectedToken string) bool {
	if strings.TrimSpace(expectedToken) == "" {
		return true
	}

	queryToken := strings.TrimSpace(r.URL.Query().Get("token"))
	if queryToken != "" && queryToken == expectedToken {
		return true
	}

	if c, err := r.Cookie("admin_token"); err == nil {
		cookieToken := strings.TrimSpace(c.Value)
		if cookieToken != "" && cookieToken == expectedToken {
			return true
		}
	}

	headerToken := strings.TrimSpace(r.Header.Get("X-Admin-Token"))
	if headerToken != "" && headerToken == expectedToken {
		return true
	}

	auth := strings.TrimSpace(r.Header.Get("Authorization"))
	if strings.HasPrefix(auth, "Bearer ") {
		bearer := strings.TrimSpace(strings.TrimPrefix(auth, "Bearer "))
		if bearer == expectedToken {
			return true
		}
	}
	return false
}

func loadRuntimeConfigFromFile(client *upstreamClient, configFile string) error {
	configPath := strings.TrimSpace(configFile)
	if configPath == "" {
		return nil
	}
	data, err := os.ReadFile(configPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}

	var cfg runtimeConfig
	if err := json.Unmarshal(data, &cfg); err != nil {
		return err
	}

	normalized, err := normalizeRuntimeConfig(cfg)
	if err != nil {
		return err
	}

	client.setConfig(normalized)
	return nil
}

func saveRuntimeConfigToFile(configFile string, cfg runtimeConfig) error {
	configPath := strings.TrimSpace(configFile)
	if configPath == "" {
		return nil
	}
	dir := filepath.Dir(configPath)
	if dir != "." && dir != "" {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
	}
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(configPath, data, 0o600)
}

func normalizeRuntimeConfig(input runtimeConfig) (runtimeConfig, error) {
	contextKeep := input.ContextKeepMessages
	if contextKeep < 0 {
		contextKeep = 0
	}
	cfg := runtimeConfig{
		Upstreams:           make([]upstreamConfig, 0, len(input.Upstreams)),
		Routes:              make([]modelRoute, 0, len(input.Routes)),
		DefaultPublicModel:  strings.TrimSpace(input.DefaultPublicModel),
		ContextKeepMessages: contextKeep,
		UpdatedAt:           time.Now().Unix(),
	}

	if len(input.Upstreams) == 0 {
		return cfg, errors.New("upstreams is required")
	}

	upstreamSeen := map[string]struct{}{}
	for _, raw := range input.Upstreams {
		u := upstreamConfig{
			ID:      strings.TrimSpace(raw.ID),
			Name:    strings.TrimSpace(raw.Name),
			BaseURL: strings.TrimRight(strings.TrimSpace(raw.BaseURL), "/"),
			APIKey:  strings.TrimSpace(raw.APIKey),
		}
		if u.ID == "" {
			return cfg, errors.New("upstream id cannot be empty")
		}
		if _, ok := upstreamSeen[u.ID]; ok {
			return cfg, fmt.Errorf("duplicate upstream id: %s", u.ID)
		}
		upstreamSeen[u.ID] = struct{}{}
		if u.Name == "" {
			u.Name = u.ID
		}
		if !isValidHTTPURL(u.BaseURL) {
			return cfg, fmt.Errorf("invalid upstream base_url for %s", u.ID)
		}
		cfg.Upstreams = append(cfg.Upstreams, u)
	}

	routeSeen := map[string]struct{}{}
	for _, raw := range input.Routes {
		r := modelRoute{
			PublicModel:   strings.TrimSpace(raw.PublicModel),
			UpstreamID:    strings.TrimSpace(raw.UpstreamID),
			UpstreamModel: strings.TrimSpace(raw.UpstreamModel),
		}
		if r.PublicModel == "" {
			return cfg, errors.New("route public_model cannot be empty")
		}
		if _, ok := routeSeen[r.PublicModel]; ok {
			return cfg, fmt.Errorf("duplicate route public_model: %s", r.PublicModel)
		}
		routeSeen[r.PublicModel] = struct{}{}
		if r.UpstreamID == "" {
			return cfg, fmt.Errorf("route %s missing upstream_id", r.PublicModel)
		}
		if _, ok := upstreamSeen[r.UpstreamID]; !ok {
			return cfg, fmt.Errorf("route %s references unknown upstream_id: %s", r.PublicModel, r.UpstreamID)
		}
		if r.UpstreamModel == "" {
			r.UpstreamModel = r.PublicModel
		}
		cfg.Routes = append(cfg.Routes, r)
	}

	return cfg, nil
}

func isValidHTTPURL(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil {
		return false
	}
	return u.Scheme == "http" || u.Scheme == "https"
}

func cloneRuntimeConfig(cfg runtimeConfig) runtimeConfig {
	out := runtimeConfig{
		Upstreams:           make([]upstreamConfig, len(cfg.Upstreams)),
		Routes:              make([]modelRoute, len(cfg.Routes)),
		DefaultPublicModel:  cfg.DefaultPublicModel,
		ContextKeepMessages: cfg.ContextKeepMessages,
		UpdatedAt:           cfg.UpdatedAt,
	}
	copy(out.Upstreams, cfg.Upstreams)
	copy(out.Routes, cfg.Routes)
	return out
}

func (c *upstreamClient) setConfig(cfg runtimeConfig) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.config = cloneRuntimeConfig(cfg)
}

func (c *upstreamClient) getConfigSnapshot() runtimeConfig {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return cloneRuntimeConfig(c.config)
}

func (c *upstreamClient) getDefaultModel() string {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return strings.TrimSpace(c.config.DefaultPublicModel)
}

func (c *upstreamClient) getContextKeepMessages() int {
	c.mu.RLock()
	defer c.mu.RUnlock()
	if c.config.ContextKeepMessages < 0 {
		return 0
	}
	return c.config.ContextKeepMessages
}

func (c *upstreamClient) resolveModelRoute(requestModel string) (modelResolution, error) {
	cfg := c.getConfigSnapshot()
	model := strings.TrimSpace(requestModel)
	if model == "" {
		model = strings.TrimSpace(cfg.DefaultPublicModel)
	}
	if model == "" {
		return modelResolution{}, errors.New("model is empty and default_public_model is not configured")
	}

	for _, route := range cfg.Routes {
		if route.PublicModel == model {
			upstream, ok := findUpstreamByID(cfg.Upstreams, route.UpstreamID)
			if !ok {
				return modelResolution{}, fmt.Errorf("route %s points to missing upstream %s", model, route.UpstreamID)
			}
			if strings.TrimSpace(upstream.APIKey) == "" {
				return modelResolution{}, fmt.Errorf("upstream %s has empty api_key", upstream.ID)
			}
			return modelResolution{
				PublicModel:   model,
				UpstreamID:    route.UpstreamID,
				UpstreamModel: route.UpstreamModel,
			}, nil
		}
	}

	// Quick direct target: "<upstream_id>:<upstream_model>"
	if parts := strings.SplitN(model, ":", 2); len(parts) == 2 {
		upstreamID := strings.TrimSpace(parts[0])
		upstreamModel := strings.TrimSpace(parts[1])
		if upstreamID != "" && upstreamModel != "" {
			upstream, ok := findUpstreamByID(cfg.Upstreams, upstreamID)
			if ok {
				if strings.TrimSpace(upstream.APIKey) == "" {
					return modelResolution{}, fmt.Errorf("upstream %s has empty api_key", upstream.ID)
				}
				return modelResolution{
					PublicModel:   model,
					UpstreamID:    upstreamID,
					UpstreamModel: upstreamModel,
				}, nil
			}
		}
	}

	if len(cfg.Routes) > 0 {
		return modelResolution{}, fmt.Errorf("model %q is not configured in routes", model)
	}

	defaultUpstream, err := getDefaultUpstream(cfg.Upstreams)
	if err != nil {
		return modelResolution{}, err
	}
	if strings.TrimSpace(defaultUpstream.APIKey) == "" {
		return modelResolution{}, fmt.Errorf("upstream %s has empty api_key", defaultUpstream.ID)
	}

	return modelResolution{
		PublicModel:   model,
		UpstreamID:    defaultUpstream.ID,
		UpstreamModel: model,
	}, nil
}

func findUpstreamByID(upstreams []upstreamConfig, upstreamID string) (upstreamConfig, bool) {
	for _, u := range upstreams {
		if u.ID == upstreamID {
			return u, true
		}
	}
	return upstreamConfig{}, false
}

func getDefaultUpstream(upstreams []upstreamConfig) (upstreamConfig, error) {
	for _, u := range upstreams {
		if u.ID == "default" {
			return u, nil
		}
	}
	if len(upstreams) == 0 {
		return upstreamConfig{}, errors.New("no upstream configured")
	}
	return upstreams[0], nil
}

func (c *upstreamClient) resolveUpstreamByContext(ctx context.Context) (upstreamConfig, error) {
	cfg := c.getConfigSnapshot()
	wantID := upstreamIDFromContext(ctx)
	if wantID != "" {
		u, ok := findUpstreamByID(cfg.Upstreams, wantID)
		if !ok {
			return upstreamConfig{}, fmt.Errorf("unknown upstream_id in request context: %s", wantID)
		}
		return u, nil
	}
	return getDefaultUpstream(cfg.Upstreams)
}

func (c *upstreamClient) fetchUpstreamModels(ctx context.Context, upstreamID string) ([]string, string, error) {
	cfg := c.getConfigSnapshot()
	var upstream upstreamConfig
	var ok bool

	if strings.TrimSpace(upstreamID) == "" {
		var err error
		upstream, err = getDefaultUpstream(cfg.Upstreams)
		if err != nil {
			return nil, "", err
		}
	} else {
		trimmed := strings.TrimSpace(upstreamID)
		upstream, ok = findUpstreamByID(cfg.Upstreams, trimmed)
		if !ok {
			// Backward-compatible convenience: treat numeric upstream_id as 1-based index.
			if idx, err := strconv.Atoi(trimmed); err == nil {
				if idx >= 1 && idx <= len(cfg.Upstreams) {
					upstream = cfg.Upstreams[idx-1]
					ok = true
				}
			}
		}
		if !ok {
			return nil, "", fmt.Errorf("unknown upstream_id: %s (available: %s)", upstreamID, strings.Join(listUpstreamIDs(cfg.Upstreams), ", "))
		}
	}

	if strings.TrimSpace(upstream.APIKey) == "" {
		return nil, upstream.ID, fmt.Errorf("upstream %s has empty api_key", upstream.ID)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(upstream.BaseURL, "/")+"/models", nil)
	if err != nil {
		return nil, upstream.ID, err
	}
	req.Header.Set("Authorization", "Bearer "+upstream.APIKey)
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, upstream.ID, err
	}
	defer resp.Body.Close()

	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, upstream.ID, err
	}
	if resp.StatusCode >= 400 {
		return nil, upstream.ID, fmt.Errorf("upstream error (%d): %s", resp.StatusCode, strings.TrimSpace(string(data)))
	}

	ids := map[string]struct{}{}

	var listObj struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := json.Unmarshal(data, &listObj); err == nil {
		for _, item := range listObj.Data {
			id := strings.TrimSpace(item.ID)
			if id != "" {
				ids[id] = struct{}{}
			}
		}
	}

	if len(ids) == 0 {
		var arrayResp []struct {
			ID string `json:"id"`
		}
		if err := json.Unmarshal(data, &arrayResp); err == nil {
			for _, item := range arrayResp {
				id := strings.TrimSpace(item.ID)
				if id != "" {
					ids[id] = struct{}{}
				}
			}
		}
	}

	if len(ids) == 0 {
		return nil, upstream.ID, errors.New("no model ids found in upstream /models response")
	}

	models := make([]string, 0, len(ids))
	for id := range ids {
		models = append(models, id)
	}
	sort.Strings(models)
	return models, upstream.ID, nil
}

func listUpstreamIDs(upstreams []upstreamConfig) []string {
	out := make([]string, 0, len(upstreams))
	for _, u := range upstreams {
		if strings.TrimSpace(u.ID) != "" {
			out = append(out, u.ID)
		}
	}
	sort.Strings(out)
	return out
}

func (c *upstreamClient) buildDeepModelListResponse() modelListResponse {
	cfg := c.getConfigSnapshot()
	seen := map[string]modelListItem{}

	for _, route := range cfg.Routes {
		publicModel := strings.TrimSpace(route.PublicModel)
		if publicModel == "" {
			continue
		}
		seen[publicModel] = modelListItem{
			ID:      publicModel,
			Object:  "model",
			Created: cfg.UpdatedAt,
			OwnedBy: "deepthink",
			Metadata: map[string]string{
				"upstream_id":    route.UpstreamID,
				"upstream_model": route.UpstreamModel,
			},
		}
	}

	if cfg.DefaultPublicModel != "" {
		if _, ok := seen[cfg.DefaultPublicModel]; !ok {
			if resolved, err := c.resolveModelRoute(cfg.DefaultPublicModel); err == nil {
				seen[cfg.DefaultPublicModel] = modelListItem{
					ID:      cfg.DefaultPublicModel,
					Object:  "model",
					Created: cfg.UpdatedAt,
					OwnedBy: "deepthink",
					Metadata: map[string]string{
						"upstream_id":    resolved.UpstreamID,
						"upstream_model": resolved.UpstreamModel,
					},
				}
			}
		}
	}

	keys := make([]string, 0, len(seen))
	for k := range seen {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	out := modelListResponse{
		Object: "list",
		Data:   make([]modelListItem, 0, len(keys)),
	}
	for _, k := range keys {
		out.Data = append(out.Data, seen[k])
	}
	return out
}

const adminLoginHTML = `<!doctype html>
<html lang="zh-CN">
<head>
  <meta charset="UTF-8" />
  <meta name="viewport" content="width=device-width, initial-scale=1.0" />
  <title>管理登录</title>
  <style>
    body {
      margin: 0;
      min-height: 100vh;
      display: grid;
      place-items: center;
      background: linear-gradient(160deg, #eff6ff, #f8fafc 40%, #eef2ff);
      font-family: "Segoe UI", "PingFang SC", "Microsoft YaHei", sans-serif;
      color: #0f172a;
    }
    .card {
      width: min(420px, 92vw);
      border: 1px solid #dbe5f3;
      border-radius: 14px;
      background: #fff;
      box-shadow: 0 16px 30px rgba(15, 23, 42, 0.08);
      padding: 20px;
    }
    h1 { margin: 0 0 8px; font-size: 22px; }
    p { margin: 0 0 14px; color: #64748b; font-size: 13px; }
    label { display:block; margin-bottom: 6px; color: #334155; font-weight: 600; font-size: 13px; }
    input {
      width: 100%;
      box-sizing: border-box;
      border: 1px solid #d1d9e6;
      border-radius: 10px;
      padding: 10px 12px;
      font: inherit;
      margin-bottom: 12px;
    }
    input:focus { outline: none; border-color: #93c5fd; box-shadow: 0 0 0 3px rgba(59,130,246,0.15); }
    button {
      width: 100%;
      border: 1px solid #2563eb;
      background: #2563eb;
      color: #fff;
      border-radius: 10px;
      padding: 10px 12px;
      font-weight: 700;
      cursor: pointer;
    }
    .err {
      margin-top: 10px;
      color: #dc2626;
      font-size: 12px;
      min-height: 18px;
    }
  </style>
</head>
<body>
  <div class="card">
    <h1>管理面板登录</h1>
    <p>此服务已启用 <code>ADMIN_TOKEN</code>。请输入管理密码继续。</p>
    <label>管理密码</label>
    <input id="token" type="password" placeholder="请输入 ADMIN_TOKEN" />
    <button id="submit">进入管理面板</button>
    <div id="err" class="err"></div>
  </div>
  <script>
    const tokenInput = document.getElementById("token");
    const errEl = document.getElementById("err");
    const submit = function() {
      const t = (tokenInput.value || "").trim();
      if (!t) {
        errEl.textContent = "请输入密码。";
        return;
      }
      location.href = "/admin?token=" + encodeURIComponent(t);
    };
    document.getElementById("submit").addEventListener("click", submit);
    tokenInput.addEventListener("keydown", function(e){ if (e.key === "Enter") submit(); });
    tokenInput.focus();
  </script>
</body>
</html>
`

const adminPanelHTML = `<!doctype html>
<html lang="zh-CN">
<head>
  <meta charset="UTF-8" />
  <meta name="viewport" content="width=device-width, initial-scale=1.0" />
  <title>DeepThink 管理面板</title>
  <style>
    :root {
      --bg: #f1f5f9;
      --card: #ffffff;
      --line: #e2e8f0;
      --text: #0f172a;
      --muted: #64748b;
      --primary: #2563eb;
      --primary-dark: #1d4ed8;
      --danger: #dc2626;
      --ok: #059669;
      --warn: #d97706;
    }
    * { box-sizing: border-box; }
    body {
      margin: 0;
      min-height: 100vh;
      padding: 24px;
      color: var(--text);
      background: radial-gradient(1200px 600px at 100% -10%, #dbeafe 0%, #f8fafc 45%, var(--bg) 100%);
      font: 14px/1.45 "Segoe UI", "PingFang SC", "Microsoft YaHei", -apple-system, BlinkMacSystemFont, sans-serif;
    }
    .page { max-width: 1180px; margin: 0 auto; display: grid; gap: 14px; }
    .card {
      background: var(--card);
      border: 1px solid var(--line);
      border-radius: 14px;
      box-shadow: 0 8px 20px rgba(15, 23, 42, 0.04);
      padding: 16px;
    }
    .head {
      display: flex;
      align-items: flex-start;
      justify-content: space-between;
      gap: 16px;
      flex-wrap: wrap;
    }
    .head h1 { margin: 0 0 6px 0; font-size: 22px; line-height: 1.2; }
    .head p { margin: 0; color: var(--muted); max-width: 700px; }
    .section-title {
      margin: 0;
      font-size: 15px;
      font-weight: 700;
      color: #1e293b;
    }
    .section-sub {
      margin: 4px 0 0;
      font-size: 12px;
      color: var(--muted);
    }
    .toolbar {
      display: flex;
      gap: 8px;
      flex-wrap: wrap;
      align-items: center;
      margin-top: 12px;
    }
    .grid-2 { display: grid; grid-template-columns: 1fr 1fr; gap: 12px; }
    .grid-3 { display: grid; grid-template-columns: 1fr 1fr 1fr; gap: 12px; }
    .grid-4 { display: grid; grid-template-columns: 1fr 1fr 1fr 1fr; gap: 12px; }
    label {
      display: block;
      margin-bottom: 6px;
      font-size: 12px;
      color: #475569;
      font-weight: 600;
    }
    input, select, button, textarea {
      width: 100%;
      border: 1px solid #d1d9e6;
      border-radius: 10px;
      padding: 9px 10px;
      font: inherit;
      color: #0f172a;
      background: #fff;
    }
    textarea { min-height: 140px; resize: vertical; }
    input:focus, select:focus, textarea:focus {
      outline: none;
      border-color: #93c5fd;
      box-shadow: 0 0 0 3px rgba(59, 130, 246, 0.15);
    }
    button {
      cursor: pointer;
      transition: 0.15s ease;
      font-weight: 600;
    }
    button:hover { transform: translateY(-1px); }
    button.primary {
      background: var(--primary);
      color: #fff;
      border-color: var(--primary);
    }
    button.primary:hover { background: var(--primary-dark); border-color: var(--primary-dark); }
    button.ghost {
      background: #f8fafc;
      color: #334155;
    }
    button.ghost:hover { background: #eef2f7; }
    button.danger {
      background: #fff5f5;
      color: var(--danger);
      border-color: #fecaca;
    }
    button.danger:hover { background: #fee2e2; }
    button.small {
      width: auto;
      padding: 6px 10px;
      font-size: 12px;
      border-radius: 8px;
    }
    .inline-actions { display: flex; align-items: center; gap: 8px; flex-wrap: wrap; }
    .pill {
      display: inline-flex;
      align-items: center;
      padding: 3px 8px;
      border-radius: 999px;
      font-size: 11px;
      border: 1px solid #dbe4f0;
      background: #f8fafc;
      color: #334155;
    }
    .upstream-list { margin-top: 12px; display: grid; gap: 10px; }
    .upstream-card {
      border: 1px solid #e6edf7;
      border-radius: 12px;
      padding: 12px;
      background: #fbfdff;
    }
    .upstream-head {
      display: flex;
      justify-content: space-between;
      align-items: center;
      gap: 8px;
      margin-bottom: 10px;
    }
    .upstream-name {
      font-weight: 700;
      color: #1e293b;
      display: flex;
      align-items: center;
      gap: 8px;
    }
    .empty {
      border: 1px dashed #cbd5e1;
      background: #f8fafc;
      color: #64748b;
      border-radius: 12px;
      padding: 14px;
      text-align: center;
      font-size: 13px;
      margin-top: 10px;
    }
    table {
      width: 100%;
      border-collapse: collapse;
      margin-top: 10px;
      font-size: 13px;
    }
    th, td {
      border-bottom: 1px solid #eef2f7;
      padding: 9px 6px;
      text-align: left;
      vertical-align: middle;
    }
    th { color: #64748b; font-weight: 700; font-size: 12px; }
    .mono { font-family: ui-monospace, SFMono-Regular, Menlo, Consolas, monospace; }
    .status {
      border: 1px solid #e2e8f0;
      background: #f8fafc;
      border-radius: 10px;
      padding: 10px;
      min-height: 52px;
      white-space: pre-wrap;
      color: #334155;
    }
    .ok { color: var(--ok); }
    .warn { color: var(--warn); }
    .err { color: var(--danger); }
    .output-grid { display: grid; grid-template-columns: 1fr 1fr; gap: 12px; margin-top: 10px; }
    .output-box {
      border: 1px solid #e2e8f0;
      border-radius: 10px;
      background: #f8fafc;
      padding: 10px;
      min-height: 140px;
      white-space: pre-wrap;
      overflow: auto;
      font-family: ui-monospace, SFMono-Regular, Menlo, Consolas, monospace;
      font-size: 12px;
      color: #1e293b;
    }
    .muted { color: var(--muted); font-size: 12px; }
    @media (max-width: 980px) {
      body { padding: 14px; }
      .grid-2, .grid-3, .grid-4, .output-grid { grid-template-columns: 1fr; }
      table, thead, tbody, tr, td, th { display: block; }
      thead { display: none; }
      tr { border: 1px solid #e5eaf3; border-radius: 10px; margin-bottom: 8px; padding: 6px; }
      td { border: none; padding: 6px 2px; }
      td[data-label]:before {
        content: attr(data-label) "：";
        display: inline-block;
        min-width: 88px;
        color: #64748b;
        font-weight: 700;
      }
    }
  </style>
</head>
<body>
  <div class="page">
    <section class="card head">
      <div>
        <h1>DeepThink 管理面板</h1>
        <p>按“渠道配置 + 模型路由”管理深度思考请求。客户端传入的 model 会映射到指定上游与上游模型，再执行 deep 流程。</p>
      </div>
      <div class="inline-actions">
        <button class="ghost small" id="btnLoad">重新加载</button>
        <button class="primary small" id="btnSave">保存配置</button>
        <button class="ghost small" id="btnLogout">退出登录</button>
      </div>
    </section>

    <section class="card">
      <h2 class="section-title">管理鉴权</h2>
      <p class="section-sub">如果服务设置了 ADMIN_TOKEN，这里填写管理密码用于当前请求鉴权。注意：这里不会修改服务端密码，服务端密码必须在 .env 的 ADMIN_TOKEN 设置并重启服务。</p>
      <div class="grid-3" style="margin-top:10px;">
        <div>
          <label>管理密码（ADMIN_TOKEN）</label>
          <input id="adminToken" type="password" placeholder="输入管理密码（可选）" />
        </div>
        <div>
          <label>默认 Deep 模型（public model）</label>
          <input id="defaultModel" list="defaultModelList" placeholder="例如 deep-gpt4" />
          <datalist id="defaultModelList"></datalist>
        </div>
        <div>
          <label>上下文条数限制</label>
          <input id="contextKeepMessages" type="number" min="0" step="1" placeholder="留空或 0 表示不限制" />
        </div>
      </div>
    </section>

    <section class="card">
      <div class="head" style="padding:0;">
        <div>
          <h2 class="section-title">上游渠道配置</h2>
          <p class="section-sub">一个渠道对应一个 OpenAI 兼容上游（base_url + api_key）。</p>
        </div>
      </div>

      <div class="grid-4" style="margin-top:10px;">
        <div>
          <label>渠道 ID（唯一，可留空自动生成）</label>
          <input id="newUpstreamId" class="mono" placeholder="例如 openai-prod（留空自动生成）" />
        </div>
        <div>
          <label>名称</label>
          <input id="newUpstreamName" placeholder="例如 OpenAI 生产" />
        </div>
        <div>
          <label>Base URL</label>
          <input id="newUpstreamBaseUrl" placeholder="https://api.openai.com/v1" />
        </div>
        <div>
          <label>API Key</label>
          <input id="newUpstreamApiKey" type="password" placeholder="sk-..." />
        </div>
      </div>
      <div class="toolbar">
        <button class="primary small" id="btnAddUpstream">新增渠道</button>
      </div>

      <div id="upstreamList" class="upstream-list"></div>
    </section>

    <section class="card">
      <div class="head" style="padding:0;">
        <div>
          <h2 class="section-title">Deep 模型路由</h2>
          <p class="section-sub">public_model -> upstream_id + upstream_model。客户端调用 /v1/chat/completions 时传 public_model。</p>
        </div>
      </div>

      <div class="grid-3" style="margin-top:10px;">
        <div>
          <label>public_model</label>
          <input id="newRoutePublicModel" class="mono" placeholder="例如 deep-gpt4" />
        </div>
        <div>
          <label>upstream_id</label>
          <select id="newRouteUpstreamId"></select>
        </div>
        <div>
          <label>upstream_model</label>
          <input id="newRouteUpstreamModel" class="mono" list="upstreamModelList" placeholder="例如 gpt-4.1（可从下方模型探测选择）" />
          <datalist id="upstreamModelList"></datalist>
        </div>
      </div>
      <div class="toolbar">
        <button class="primary small" id="btnAddRoute">新增路由</button>
        <button class="ghost small" id="btnGetDeepModels">获取 Deep 模型列表</button>
      </div>

      <table>
        <thead>
          <tr>
            <th>public_model</th>
            <th>upstream_id</th>
            <th>upstream_model</th>
            <th style="width:90px;">操作</th>
          </tr>
        </thead>
        <tbody id="routeTableBody"></tbody>
      </table>
      <div id="routeEmpty" class="empty" style="display:none;">还没有路由。请先新增一条。</div>
    </section>

    <section class="card">
      <h2 class="section-title">模型探测</h2>
      <p class="section-sub">从指定渠道调用 /models，辅助你填写 upstream_model。</p>
      <div class="grid-3" style="margin-top:10px;">
        <div>
          <label>查询渠道</label>
          <select id="queryUpstreamId"></select>
        </div>
        <div class="inline-actions" style="align-items:flex-end;">
          <button class="ghost small" id="btnFetchUpstreamModels">拉取该渠道模型</button>
        </div>
        <div class="muted" style="display:flex;align-items:flex-end;">返回结果会显示在下方输出区。</div>
      </div>
      <div class="grid-3" style="margin-top:10px;">
        <div>
          <label>已拉取模型</label>
          <select id="fetchedModelSelect"></select>
        </div>
        <div class="inline-actions" style="align-items:flex-end;">
          <button class="ghost small" id="btnUseFetchedModel">填入路由模型</button>
          <button class="primary small" id="btnQuickAddRoute">一键新增路由</button>
        </div>
        <div class="muted" style="display:flex;align-items:flex-end;">会自动把 upstream_id 设置为当前查询渠道。</div>
      </div>
    </section>

    <section class="card">
      <h2 class="section-title">操作输出</h2>
      <div id="status" class="status">准备就绪</div>
      <div class="output-grid">
        <div>
          <label>渠道模型结果</label>
          <div id="upstreamModelOutput" class="output-box">（尚未查询）</div>
        </div>
        <div>
          <label>Deep 模型结果</label>
          <div id="deepModelOutput" class="output-box">（尚未查询）</div>
        </div>
      </div>
    </section>
  </div>

  <script>
    const state = {
      upstreams: [],
      routes: [],
      default_public_model: "",
      context_keep_messages: 0,
      fetched_models: [],
      fetched_upstream_id: ""
    };

    function $(id) { return document.getElementById(id); }
    function esc(input) {
      const value = String(input == null ? "" : input);
      return value
        .replace(/&/g, "&amp;")
        .replace(/</g, "&lt;")
        .replace(/>/g, "&gt;")
        .replace(/"/g, "&quot;")
        .replace(/'/g, "&#39;");
    }

    function setStatus(text, cls) {
      const el = $("status");
      el.textContent = text;
      el.className = "status " + (cls || "");
    }

    function authHeaders() {
      const token = $("adminToken").value.trim();
      const h = { "Content-Type": "application/json" };
      if (token) h["X-Admin-Token"] = token;
      return h;
    }

    function syncDefaultModelInput() {
      $("defaultModel").value = state.default_public_model || "";
    }

    function syncContextKeepInput() {
      const value = Number(state.context_keep_messages || 0);
      $("contextKeepMessages").value = value > 0 ? String(value) : "";
    }

    function syncDefaultModelOptions() {
      const list = $("defaultModelList");
      list.innerHTML = "";
      const unique = {};
      state.routes.forEach(function (r) {
        if (!r || !r.public_model) return;
        unique[r.public_model] = true;
      });
      Object.keys(unique).sort().forEach(function (model) {
        const opt = document.createElement("option");
        opt.value = model;
        list.appendChild(opt);
      });
    }

    function syncUpstreamSelectOptions() {
      const options = [];
      const previousNewRouteUpstreamID = $("newRouteUpstreamId").value;
      const previousQueryUpstreamID = $("queryUpstreamId").value;
      state.upstreams.forEach(function (u) {
        options.push('<option value="' + esc(u.id) + '">' + esc(u.id) + '</option>');
      });
      if (options.length === 0) {
        options.push('<option value="">请先新增渠道</option>');
      }
      $("newRouteUpstreamId").innerHTML = options.join("");
      $("queryUpstreamId").innerHTML = options.join("");

      if (previousNewRouteUpstreamID && state.upstreams.some(function (u) { return u.id === previousNewRouteUpstreamID; })) {
        $("newRouteUpstreamId").value = previousNewRouteUpstreamID;
      }
      if (previousQueryUpstreamID && state.upstreams.some(function (u) { return u.id === previousQueryUpstreamID; })) {
        $("queryUpstreamId").value = previousQueryUpstreamID;
      }
    }

    function syncFetchedModelOptions() {
      const select = $("fetchedModelSelect");
      const list = $("upstreamModelList");
      const models = Array.isArray(state.fetched_models) ? state.fetched_models : [];
      const previous = select.value;

      if (!models.length) {
        select.innerHTML = '<option value="">请先拉取渠道模型</option>';
        list.innerHTML = "";
        return;
      }

      const options = [];
      models.forEach(function (m) {
        options.push('<option value="' + esc(m) + '">' + esc(m) + '</option>');
      });
      select.innerHTML = options.join("");
      if (previous && models.indexOf(previous) >= 0) {
        select.value = previous;
      }

      list.innerHTML = "";
      models.forEach(function (m) {
        const opt = document.createElement("option");
        opt.value = m;
        list.appendChild(opt);
      });
    }

    function renderUpstreams() {
      const wrap = $("upstreamList");
      if (!state.upstreams || state.upstreams.length === 0) {
        wrap.innerHTML = '<div class="empty">还没有渠道。至少需要一个渠道才能保存。</div>';
        return;
      }

      let html = "";
      state.upstreams.forEach(function (u, idx) {
        html += '<div class="upstream-card">';
        html += '  <div class="upstream-head">';
        html += '    <div class="upstream-name">' + esc(u.name || u.id) + ' <span class="pill mono">' + esc(u.id) + '</span></div>';
        html += '    <div class="inline-actions">';
        html += '      <button class="ghost small btn-test-upstream" data-index="' + idx + '">测试模型</button>';
        html += '      <button class="danger small btn-del-upstream" data-index="' + idx + '">删除</button>';
        html += '    </div>';
        html += '  </div>';
        html += '  <div class="grid-3">';
        html += '    <div>';
        html += '      <label>名称</label>';
        html += '      <input data-index="' + idx + '" data-field="name" value="' + esc(u.name || "") + '" placeholder="渠道名称" />';
        html += '    </div>';
        html += '    <div>';
        html += '      <label>Base URL</label>';
        html += '      <input data-index="' + idx + '" data-field="base_url" value="' + esc(u.base_url || "") + '" placeholder="https://.../v1" />';
        html += '    </div>';
        html += '    <div>';
        html += '      <label>API Key</label>';
        html += '      <input type="password" data-index="' + idx + '" data-field="api_key" value="' + esc(u.api_key || "") + '" placeholder="sk-..." />';
        html += '    </div>';
        html += '  </div>';
        html += '</div>';
      });
      wrap.innerHTML = html;

      wrap.querySelectorAll("input[data-field]").forEach(function (el) {
        el.addEventListener("input", function (e) {
          const idx = Number(e.target.getAttribute("data-index"));
          const field = e.target.getAttribute("data-field");
          if (!state.upstreams[idx]) return;
          state.upstreams[idx][field] = e.target.value;
        });
      });

      wrap.querySelectorAll(".btn-del-upstream").forEach(function (el) {
        el.addEventListener("click", function () {
          const idx = Number(el.getAttribute("data-index"));
          if (Number.isNaN(idx) || !state.upstreams[idx]) return;
          const removed = state.upstreams[idx];
          state.upstreams.splice(idx, 1);
          state.routes = state.routes.filter(function (r) { return r.upstream_id !== removed.id; });
          renderAll();
          setStatus("已删除渠道：" + removed.id + "。关联路由已同步移除。", "warn");
        });
      });

      wrap.querySelectorAll(".btn-test-upstream").forEach(function (el) {
        el.addEventListener("click", function () {
          const idx = Number(el.getAttribute("data-index"));
          if (Number.isNaN(idx) || !state.upstreams[idx]) return;
          fetchUpstreamModels(state.upstreams[idx].id);
        });
      });
    }

    function renderRoutes() {
      const tbody = $("routeTableBody");
      const empty = $("routeEmpty");
      if (!state.routes || state.routes.length === 0) {
        tbody.innerHTML = "";
        empty.style.display = "block";
        return;
      }
      empty.style.display = "none";

      let html = "";
      state.routes.forEach(function (r, idx) {
        const upstreamOptions = [];
        state.upstreams.forEach(function (u) {
          const selected = u.id === r.upstream_id ? " selected" : "";
          upstreamOptions.push('<option value="' + esc(u.id) + '"' + selected + '>' + esc(u.id) + '</option>');
        });
        if (upstreamOptions.length === 0) upstreamOptions.push('<option value="">无渠道</option>');

        html += '<tr>';
        html += '  <td data-label="public_model"><input class="mono" data-rindex="' + idx + '" data-rfield="public_model" value="' + esc(r.public_model || "") + '" /></td>';
        html += '  <td data-label="upstream_id"><select data-rindex="' + idx + '" data-rfield="upstream_id">' + upstreamOptions.join("") + '</select></td>';
        html += '  <td data-label="upstream_model"><input class="mono" data-rindex="' + idx + '" data-rfield="upstream_model" value="' + esc(r.upstream_model || "") + '" /></td>';
        html += '  <td data-label="操作"><button class="danger small btn-del-route" data-rindex="' + idx + '">删除</button></td>';
        html += '</tr>';
      });
      tbody.innerHTML = html;

      tbody.querySelectorAll("input[data-rfield],select[data-rfield]").forEach(function (el) {
        el.addEventListener("input", function (e) {
          const idx = Number(e.target.getAttribute("data-rindex"));
          const field = e.target.getAttribute("data-rfield");
          if (!state.routes[idx]) return;
          state.routes[idx][field] = e.target.value;
          syncDefaultModelOptions();
        });
      });

      tbody.querySelectorAll(".btn-del-route").forEach(function (el) {
        el.addEventListener("click", function () {
          const idx = Number(el.getAttribute("data-rindex"));
          if (Number.isNaN(idx) || !state.routes[idx]) return;
          const removed = state.routes[idx];
          state.routes.splice(idx, 1);
          if (state.default_public_model === removed.public_model) {
            state.default_public_model = "";
            syncDefaultModelInput();
          }
          renderRoutes();
          syncDefaultModelOptions();
          setStatus("已删除路由：" + removed.public_model, "warn");
        });
      });
    }

    function renderAll() {
      syncUpstreamSelectOptions();
      renderUpstreams();
      renderRoutes();
      syncDefaultModelInput();
      syncContextKeepInput();
      syncDefaultModelOptions();
      syncFetchedModelOptions();
    }

    function addUpstream() {
      const rawID = $("newUpstreamId").value.trim();
      const name = $("newUpstreamName").value.trim();
      const baseUrl = $("newUpstreamBaseUrl").value.trim();
      const apiKey = $("newUpstreamApiKey").value.trim();

      if (!baseUrl) return setStatus("Base URL 不能为空。", "err");
      if (!apiKey) return setStatus("API Key 不能为空。", "err");

      function toSlug(input) {
        return String(input || "")
          .toLowerCase()
          .replace(/[^a-z0-9]+/g, "-")
          .replace(/^-+|-+$/g, "");
      }

      function uniqueID(seed) {
        const used = {};
        state.upstreams.forEach(function (u) { used[u.id] = true; });
        let candidate = seed || "channel";
        if (!used[candidate]) return candidate;
        let i = 2;
        while (used[candidate + "-" + i]) i++;
        return candidate + "-" + i;
      }

      const baseSeed = toSlug(rawID) || toSlug(name) || "channel";
      const id = uniqueID(baseSeed);

      state.upstreams.push({
        id: id,
        name: name || id,
        base_url: baseUrl,
        api_key: apiKey
      });

      $("newUpstreamId").value = "";
      $("newUpstreamName").value = "";
      $("newUpstreamBaseUrl").value = "";
      $("newUpstreamApiKey").value = "";
      renderAll();
      setStatus("已新增渠道：" + id, "ok");
    }

    function addRoute() {
      const publicModel = $("newRoutePublicModel").value.trim();
      const upstreamID = $("newRouteUpstreamId").value.trim();
      const upstreamModel = $("newRouteUpstreamModel").value.trim();

      if (!publicModel) return setStatus("public_model 不能为空。", "err");
      if (!upstreamID) return setStatus("upstream_id 不能为空。", "err");
      if (!upstreamModel) return setStatus("upstream_model 不能为空。", "err");
      if (state.routes.some(function (r) { return r.public_model === publicModel; })) {
        return setStatus("public_model 已存在：" + publicModel, "err");
      }

      state.routes.push({
        public_model: publicModel,
        upstream_id: upstreamID,
        upstream_model: upstreamModel
      });
      $("newRoutePublicModel").value = "";
      $("newRouteUpstreamModel").value = "";
      renderRoutes();
      syncDefaultModelOptions();
      setStatus("已新增路由：" + publicModel + " -> " + upstreamID + "/" + upstreamModel, "ok");
    }

    function buildPublicModelName(upstreamModel) {
      const cleaned = String(upstreamModel || "")
        .toLowerCase()
        .replace(/[^a-z0-9]+/g, "-")
        .replace(/^-+|-+$/g, "");
      if (!cleaned) return "";
      return "deep-" + cleaned;
    }

    function fillRouteModelFromFetched() {
      const selectedModel = $("fetchedModelSelect").value.trim();
      if (!selectedModel) {
        setStatus("请先拉取并选择一个模型。", "err");
        return false;
      }
      if (state.fetched_upstream_id) {
        $("newRouteUpstreamId").value = state.fetched_upstream_id;
      }
      $("newRouteUpstreamModel").value = selectedModel;
      if (!$("newRoutePublicModel").value.trim()) {
        $("newRoutePublicModel").value = buildPublicModelName(selectedModel);
      }
      setStatus("已填入模型：" + selectedModel, "ok");
      return true;
    }

    function quickAddRouteFromFetched() {
      if (!fillRouteModelFromFetched()) return;
      addRoute();
    }

    function parseContextKeepMessages(raw) {
      const v = String(raw == null ? "" : raw).trim();
      if (!v) return { ok: true, value: 0 };
      if (!/^\d+$/.test(v)) {
        return { ok: false, error: "上下文条数限制必须是大于等于 0 的整数。" };
      }
      const n = Number(v);
      if (!Number.isFinite(n) || n < 0) {
        return { ok: false, error: "上下文条数限制必须是大于等于 0 的整数。" };
      }
      return { ok: true, value: n };
    }

    function validateBeforeSave() {
      if (!state.upstreams.length) return "至少需要一个渠道。";
      if (!Number.isInteger(state.context_keep_messages) || state.context_keep_messages < 0) {
        return "上下文条数限制必须是大于等于 0 的整数。";
      }

      const upstreamMap = {};
      for (let i = 0; i < state.upstreams.length; i++) {
        const u = state.upstreams[i];
        if (!u.id || !u.id.trim()) return "渠道 ID 不能为空（第 " + (i + 1) + " 条）。";
        if (upstreamMap[u.id]) return "渠道 ID 重复：" + u.id;
        upstreamMap[u.id] = true;
        if (!u.base_url || !u.base_url.trim()) return "渠道 " + u.id + " 的 Base URL 不能为空。";
        if (!u.api_key || !u.api_key.trim()) return "渠道 " + u.id + " 的 API Key 不能为空。";
      }

      const routeMap = {};
      for (let i = 0; i < state.routes.length; i++) {
        const r = state.routes[i];
        if (!r.public_model || !r.public_model.trim()) return "存在空的 public_model。";
        if (routeMap[r.public_model]) return "public_model 重复：" + r.public_model;
        routeMap[r.public_model] = true;
        if (!r.upstream_id || !upstreamMap[r.upstream_id]) return "路由 " + r.public_model + " 的 upstream_id 无效。";
        if (!r.upstream_model || !r.upstream_model.trim()) return "路由 " + r.public_model + " 的 upstream_model 不能为空。";
      }

      if (state.default_public_model && !routeMap[state.default_public_model]) {
        return "默认模型 " + state.default_public_model + " 不在路由中。";
      }
      return "";
    }

    async function loadConfig() {
      setStatus("正在加载配置...", "warn");
      const r = await fetch("/admin/api/config", { headers: authHeaders() });
      const t = await r.text();
      if (!r.ok) return setStatus("加载失败：\n" + t, "err");

      const cfg = JSON.parse(t);
      state.upstreams = Array.isArray(cfg.upstreams) ? cfg.upstreams : [];
      state.routes = Array.isArray(cfg.routes) ? cfg.routes : [];
      state.default_public_model = cfg.default_public_model || "";
      {
        const n = Number(cfg.context_keep_messages);
        state.context_keep_messages = Number.isInteger(n) && n >= 0 ? n : 0;
      }
      renderAll();
      setStatus("配置已加载。", "ok");
    }

    async function saveConfig() {
      state.default_public_model = $("defaultModel").value.trim();
      const parsedKeep = parseContextKeepMessages($("contextKeepMessages").value);
      if (!parsedKeep.ok) return setStatus(parsedKeep.error, "err");
      state.context_keep_messages = parsedKeep.value;
      const error = validateBeforeSave();
      if (error) return setStatus("保存前校验失败：\n" + error, "err");

      const payload = {
        upstreams: state.upstreams,
        routes: state.routes,
        default_public_model: state.default_public_model,
        context_keep_messages: state.context_keep_messages
      };

      setStatus("正在保存配置...", "warn");
      const r = await fetch("/admin/api/config", {
        method: "PUT",
        headers: authHeaders(),
        body: JSON.stringify(payload)
      });
      const t = await r.text();
      if (!r.ok) return setStatus("保存失败：\n" + t, "err");
      setStatus("配置保存成功。", "ok");
    }

    async function fetchUpstreamModels(upstreamID) {
      const id = (upstreamID || $("queryUpstreamId").value || "").trim();
      if (!id) return setStatus("请先选择一个渠道。", "err");

      setStatus("正在从渠道 " + id + " 拉取模型...", "warn");
      const r = await fetch("/admin/api/upstream-models?upstream_id=" + encodeURIComponent(id), { headers: authHeaders() });
      const t = await r.text();
      if (!r.ok) return setStatus("拉取失败：\n" + t, "err");

      let payload = null;
      try {
        payload = JSON.parse(t);
      } catch (e) {
        $("upstreamModelOutput").textContent = t;
        return setStatus("拉取成功，但返回不是标准 JSON。", "warn");
      }

      const models = Array.isArray(payload.models) ? payload.models : [];
      const usedUpstreamID = String(payload.upstream_id || id);

      state.fetched_models = models;
      state.fetched_upstream_id = usedUpstreamID;
      syncFetchedModelOptions();

      if (usedUpstreamID && state.upstreams.some(function (u) { return u.id === usedUpstreamID; })) {
        $("newRouteUpstreamId").value = usedUpstreamID;
        $("queryUpstreamId").value = usedUpstreamID;
      }

      $("upstreamModelOutput").textContent = JSON.stringify(payload, null, 2);
      setStatus("渠道模型拉取成功：" + usedUpstreamID + "（共 " + models.length + " 个）", "ok");
    }

    async function fetchDeepModels() {
      setStatus("正在获取 Deep 模型列表...", "warn");
      const r = await fetch("/admin/api/deep-models", { headers: authHeaders() });
      const t = await r.text();
      if (!r.ok) return setStatus("获取失败：\n" + t, "err");
      $("deepModelOutput").textContent = t;
      setStatus("Deep 模型列表已更新。", "ok");
    }

    $("btnLoad").addEventListener("click", function () { loadConfig().catch(function (e) { setStatus(String(e), "err"); }); });
    $("btnSave").addEventListener("click", function () { saveConfig().catch(function (e) { setStatus(String(e), "err"); }); });
    $("btnLogout").addEventListener("click", function () { location.href = "/admin/logout"; });
    $("btnAddUpstream").addEventListener("click", addUpstream);
    $("btnAddRoute").addEventListener("click", addRoute);
    $("btnFetchUpstreamModels").addEventListener("click", function () { fetchUpstreamModels("").catch(function (e) { setStatus(String(e), "err"); }); });
    $("btnGetDeepModels").addEventListener("click", function () { fetchDeepModels().catch(function (e) { setStatus(String(e), "err"); }); });
    $("btnUseFetchedModel").addEventListener("click", fillRouteModelFromFetched);
    $("btnQuickAddRoute").addEventListener("click", quickAddRouteFromFetched);

    $("defaultModel").addEventListener("input", function (e) {
      state.default_public_model = e.target.value.trim();
    });
    $("contextKeepMessages").addEventListener("input", function (e) {
      const parsed = parseContextKeepMessages(e.target.value);
      if (parsed.ok) {
        state.context_keep_messages = parsed.value;
      }
    });

    loadConfig().catch(function (e) {
      setStatus("初始化失败：\n" + String(e), "err");
    });
  </script>
</body>
</html>
`
