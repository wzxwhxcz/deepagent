<div align="center">
<img width="1200" height="475" alt="GHBanner" src="https://github.com/user-attachments/assets/0aa67016-6eaf-458a-adb2-6e31a0763ed6" />
</div>

# Run and deploy your AI Studio app

This contains everything you need to run your app locally.

View your app in AI Studio: https://ai.studio/apps/drive/1JWPILJ3NT10NR4eOeGiqBi6OZuRaEszO

## Run Locally

**Prerequisites:**  Node.js


1. Install dependencies:
   `npm install`
2. Set the `GEMINI_API_KEY` in [.env.local](.env.local) to your Gemini API key
3. Run the app:
   `npm run dev`

## DeepThink Go Backend (OpenAI-Compatible)

The repository now includes a Go backend at `backend-go/` with:
- `POST /v1/chat/completions` (OpenAI-compatible request/response)
- `GET /v1/models` (deep model list)
- internal orchestration: manager analysis -> expert rounds -> synthesis
- direct final answer return in `choices[0].message.content`
- built-in admin panel at `/admin` for multi-upstream + model routing config

### Start Backend

1. Install Go (1.22+)
2. Set environment variables:
   - `UPSTREAM_API_KEY` (optional at startup; can be set in admin panel later)
   - `UPSTREAM_BASE_URL` (optional, default `https://api.openai.com/v1`)
   - `PORT` (optional, default `8080`)
   - `SERVER_API_KEY` (optional; enable backend auth)
   - `ADMIN_TOKEN` (optional; protects `/admin/api/*`)
   - `DEFAULT_MODEL` (optional; default deep public model)
   - `CONFIG_FILE` (optional, default `./data/admin-config.json`)
3. Run:
   `cd backend-go && go run ./cmd/server`

### Docker Deploy (Recommended for Server)

1. Prepare env file:
   - `cd backend-go`
   - `cp .env.example .env` (Linux/macOS) or `copy .env.example .env` (Windows)
   - edit `.env` with real values (especially `UPSTREAM_API_KEY`)
2. Start service:
   - `docker compose up -d --build`
3. Check status:
   - `docker compose ps`
   - `docker compose logs -f deepthink-api`

The container exposes `8080` and persists admin config to `backend-go/data/` via volume mount.

### Configure Multiple Upstreams

Open `http://127.0.0.1:8080/admin` and configure:
- `upstreams`: multiple OpenAI-compatible providers (`id`, `base_url`, `api_key`)
- `routes`: model mapping (`public_model` -> `upstream_id` + `upstream_model`)

When calling `/v1/chat/completions`, request `model` is the public model.  
The backend resolves route and runs deep workflow on the mapped upstream/model.

Example config payload:

```json
{
  "upstreams": [
    { "id": "openai", "name": "OpenAI", "base_url": "https://api.openai.com/v1", "api_key": "sk-xxx" },
    { "id": "proxy1", "name": "Proxy1", "base_url": "https://your-proxy/v1", "api_key": "sk-proxy" }
  ],
  "routes": [
    { "public_model": "deep-gpt4", "upstream_id": "openai", "upstream_model": "gpt-4.1" },
    { "public_model": "deep-fast", "upstream_id": "proxy1", "upstream_model": "gpt-4.1-mini" }
  ],
  "default_public_model": "deep-gpt4"
}
```

### Example Deep Request

```bash
curl -X POST "http://127.0.0.1:8080/v1/chat/completions" \
  -H "Content-Type: application/json" \
  -d '{
    "model": "gpt-4.1",
    "messages": [
      {"role":"user","content":"请分析这个需求并给出实现方案"}
    ],
    "deepthink": {
      "planning_level": "high",
      "expert_level": "high",
      "synthesis_level": "high",
      "enable_recursive_loop": true,
      "max_rounds": 2
    }
  }'
```

### Get Deep Models

```bash
curl "http://127.0.0.1:8080/v1/models"
```
