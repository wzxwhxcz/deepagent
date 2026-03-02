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
- supports `stream=true` via SSE (`data: ...` + `data: [DONE]`)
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
   - `CONTEXT_KEEP_MESSAGES` (optional; `0` means no context limit)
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

### 服务器部署教程（Docker）

以下以 Ubuntu 22.04/24.04 为例，部署本项目后端到生产服务器。

1. 准备系统依赖
```bash
sudo apt update
sudo apt install -y ca-certificates curl git
```

2. 安装 Docker 与 Compose
```bash
curl -fsSL https://get.docker.com | sh
sudo usermod -aG docker $USER
newgrp docker
docker --version
docker compose version
```

3. 拉取代码并进入后端目录
```bash
git clone https://github.com/wzxwhxcz/deep.git
cd deep/backend-go
```

4. 生成并编辑环境变量
```bash
cp .env.example .env
nano .env
```

最少建议配置：
```env
PORT=8080
CONFIG_FILE=/app/data/admin-config.json
ADMIN_TOKEN=请改成强密码
SERVER_API_KEY=请改成强密码
UPSTREAM_API_KEY=dummy
```

5. 启动容器
```bash
docker compose up -d --build
docker compose ps
docker compose logs -f deepthink-api
```

6. 验证服务
```bash
curl http://127.0.0.1:8080/healthz
curl -H "Authorization: Bearer 你的SERVER_API_KEY" http://127.0.0.1:8080/v1/models
```

7. 进入管理面板配置多上游与路由
- 打开：`http://服务器IP:8080/admin`
- 配置：
  - `upstreams`：多个 OpenAI 兼容上游
  - `routes`：`public_model -> upstream_id + upstream_model`

8. 业务调用示例
```bash
curl -X POST "http://服务器IP:8080/v1/chat/completions" \
  -H "Content-Type: application/json" \
  -H "Authorization: Bearer 你的SERVER_API_KEY" \
  -d '{
    "model":"deep-c1",
    "messages":[{"role":"user","content":"你好，给我一个部署检查清单"}]
  }'
```

9. 更新服务
```bash
cd ~/deep/backend-go
git pull
docker compose up -d --build
```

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
  "default_public_model": "deep-gpt4",
  "context_keep_messages": 0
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

### Stream Deep Response (SSE)

```bash
curl -N -X POST "http://127.0.0.1:8080/v1/chat/completions" \
  -H "Content-Type: application/json" \
  -d '{
    "model":"deep-gpt4",
    "stream": true,
    "messages":[{"role":"user","content":"用三点总结这个系统的能力"}]
  }'
```

说明：
- `stream=true` 为 OpenAI 兼容 SSE 流。
- DeepThink 会先执行分析/专家阶段，再在 synthesis 阶段开始输出 token，因此首 token 会有等待时间。
- 如需返回完整思考轨迹，请使用非流式请求并设置 `deepthink.include_trace=true`。
