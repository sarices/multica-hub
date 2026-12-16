# Multica Hub

面向自建 Multica 实例的独立多实例管理后台。仓库采用 `backend/` + `web/` 的 monorepo 结构：后端使用 Go，前端使用 React + Vite。

> 当前为 M1-1 工程脚手架，只提供健康检查与基础界面，不包含认证、实例接入或数据库管理能力，请勿直接暴露到公网。

## 目录结构

```text
.
├── backend/                 Go module
│   ├── cmd/server/          服务入口
│   └── internal/
│       ├── config/          环境变量配置
│       ├── httpapi/         API、静态资源托管与测试
│       └── poller/          实例轮询、异常检测与 SQLite 持久化
├── web/                     React + Vite + TypeScript 前端
│   ├── public/
│   └── src/
├── Dockerfile               多阶段构建：前端静态资源 + Go 单二进制
├── compose.yaml             单服务部署编排
├── Makefile                 常用开发与构建命令
└── .env.example             Compose 环境变量示例
```

## 环境要求

- Go 1.24+
- Node.js 22.12+ 与 npm 10+
- Docker 与 Docker Compose（可选，用于容器构建）

## 本地开发

推荐前后端分别启动，前端开发服务器会把 `/api` 代理到后端。

### 1. 启动后端

```bash
cd backend
go run ./cmd/server
```

后端监听 `0.0.0.0:8080`，验证健康检查：

```bash
curl http://localhost:8080/api/health
```

预期响应：

```json
{"status":"ok","service":"multica-hub","version":"dev"}
```

### 2. 启动前端

新开一个终端：

```bash
cd web
npm ci
npm run dev
```

Vite 监听 `0.0.0.0:5173`，访问 <http://localhost:5173>。页面会请求 `/api/health` 并展示后端连接状态。

默认代理目标为 `http://127.0.0.1:8080`。后端不在默认地址时，可以通过 `VITE_API_PROXY_TARGET` 覆盖：

```bash
VITE_API_PROXY_TARGET=http://127.0.0.1:9090 npm run dev
```

### 3. 本地模拟生产形态

Go 服务可以在单个进程内同时提供 API 和前端静态文件：

```bash
make preview
```

该命令会先构建 `web/dist`，再编译 `bin/multica-hub`，最后以 `HUB_STATIC_DIR=web/dist` 启动服务。访问 <http://localhost:8080>。

也可以分步执行：

```bash
make build
HUB_STATIC_DIR=web/dist ./bin/multica-hub
```

## Docker Compose

```bash
docker compose up --build -d
curl http://localhost:8080/api/health
docker compose logs -f hub
docker compose down
```

默认把容器 `8080` 映射到宿主机 `0.0.0.0:8080`。修改宿主机端口：

```bash
HUB_PORT=18080 docker compose up --build -d
```

镜像构建分为三个阶段：

1. `node:22-bookworm-slim` 安装依赖并构建前端静态资源。
2. `golang:1.24-alpine` 下载模块依赖并编译静态链接的 Go 单二进制，通过 `VERSION` 注入版本号。
3. `alpine:3.22` 仅保留二进制、前端 `dist` 与 CA 证书，使用非 root 用户 `10001` 运行。

Compose 以只读根文件系统、`no-new-privileges` 和内置 `/api/health` 健康检查运行容器。

## 配置

| 环境变量 | 默认值 | 说明 |
| --- | --- | --- |
| `HUB_ADDR` | `0.0.0.0:8080` | 后端监听地址，必须满足 `host:port` 格式 |
| `HUB_STATIC_DIR` | 空 | 前端构建产物目录；为空时仅提供 API |
| `VITE_API_PROXY_TARGET` | `http://127.0.0.1:8080` | Vite 开发服务器代理目标 |
| `HUB_PORT` | `8080` | Compose 映射到宿主机的端口 |
| `HUB_TAG` | `local` | Compose 本地镜像标签 |
| `VERSION` | `dev` | 构建时注入健康检查响应的版本号 |
| `TZ` | `Asia/Shanghai` | 容器时区 |

设置 `HUB_STATIC_DIR` 时目录必须存在且包含 `index.html`，否则服务启动失败。

## API

### `GET /api/health`

返回服务状态，支持 `GET` 与 `HEAD`，响应禁止缓存。

```json
{
  "status": "ok",
  "service": "multica-hub",
  "version": "dev"
}
```

未知的 `/api/*` 路径返回 JSON 404，不会落入前端 SPA 回退：

```json
{
  "error": {
    "code": "not_found",
    "message": "API endpoint not found"
  }
}
```

## 常用命令

```bash
make dev-backend      # 单独启动 Go 后端
make dev-frontend     # 单独启动 Vite 前端
make test             # 后端测试 + 前端类型检查
make build            # 构建 web/dist 与 bin/multica-hub
make preview          # 构建后以单进程启动 API + 前端
make compose-up       # 构建并后台启动 Compose 服务
make compose-down     # 停止并移除 Compose 服务
```

## 测试与检查

```bash
cd backend && go test -race ./...
cd web && npm run typecheck && npm run build
```

后端测试覆盖 `internal/poller` 的轮询、异常检测与 SQLite 持久化，以及脚手架新增的配置加载、健康检查、JSON 404、静态文件缓存策略、SPA 回退、路径穿越防护与错误方法拒绝。

## 部署注意事项

- 服务无状态，不需要持久化卷，适合只读根文件系统。
- 前端为 SPA，后端对非 `/api/*` 的 GET/HEAD 请求回退到 `index.html`；缺失的静态资源直接返回 404。
- 健康检查使用 `/api/health`，Compose 默认每 15 秒检查一次。
- 当前没有鉴权，部署到共享网络前应先完成认证与访问控制。
