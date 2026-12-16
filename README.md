# Multica Hub

面向自建 Multica 实例的独立多实例管理后台。仓库采用 `backend/` + `web/` 的 monorepo 结构：后端使用 Go，前端使用 React + Vite。

当前 M1 运行面提供：

- 实例注册与凭据管理：Owner PAT / 数据库密码使用 AES-256-GCM 加密后落 SQLite，接口只返回 `has_owner_pat` / `has_db_password`。
- 版本检测与门控：读取实例 `schema_migrations` 识别 Multica 版本，启动时显式拒绝不受支持版本；被拒绝的实例不会请求 Multica API。
- 轮询与异常检测：默认每 60 秒拉取所有实例快照，按 `poller` 包实现检测运行时离线、Autopilot 运行失败、超 24h 未更新任务，并持久化异常日志与去重。
- 总览 API 与 React 管理界面：总览 KPI、实例、任务、Autopilot、运行时与异常区。
- 容器部署：多阶段构建产出前端静态资源 + Go 单二进制，支持只读根文件系统与 data 卷持久化。

## 目录结构

```text
.
├── backend/                 Go module
│   ├── cmd/server/          服务入口
│   └── internal/
│       ├── api/             总览、任务、运行时、Autopilot、异常 API
│       ├── config/          环境变量配置
│       ├── crypto/          凭据加密与主密钥加载
│       ├── database/        SQLite 打开与 schema 迁移
│       ├── fetcher/         实例注册表 + 版本门控 -> poller 快照
│       ├── httpapi/         健康检查、静态资源托管与 SPA 回退
│       ├── httpx/           JSON 编解码、错误封装、CORS/日志/恢复中间件
│       ├── instance/        实例注册表、CRUD API、凭据加密存储
│       ├── multica/         Multica 只读 API 客户端
│       ├── poller/          BLUE-303 轮询缓存、异常检测与 SQLite 持久化
│       └── version/         schema_migrations 指纹识别与版本门控
├── web/                     React + Vite + TypeScript 前端
│   ├── public/
│   └── src/
├── deploy/
│   ├── atelier/             atelier 部署 Compose
│   └── deploy-to-atelier.sh 干净同步源码、构建并启动
├── Dockerfile               多阶段构建：前端静态资源 + Go 单二进制
├── compose.yaml             本地单服务部署编排
├── Makefile                 常用开发与构建命令
└── .env.example             部署环境变量示例
```

## 环境要求

- Go 1.24+
- Node.js 22.12+ 与 npm 10+
- Docker 与 Docker Compose（可选，用于容器构建）

## 配置

| 环境变量 | 默认值 | 说明 |
| --- | --- | --- |
| `HUB_ADDR` | `0.0.0.0:8080` | 后端监听地址，必须满足 `host:port` 格式 |
| `HUB_DATA_DIR` | `./data` | 数据目录，存 SQLite 与默认主密钥文件 |
| `HUB_DB_PATH` | `<HUB_DATA_DIR>/multica-hub.db` | SQLite 文件路径 |
| `HUB_ENCRYPTION_KEY` | 空 | 32 字节主密钥（hex/base64）；为空时读取或生成密钥文件 |
| `HUB_ENCRYPTION_KEY_FILE` | `<HUB_DATA_DIR>/master.key` | 主密钥文件路径（首次启动自动生成，0600） |
| `HUB_STATIC_DIR` | 空 | 前端构建产物目录；设置后必须存在且包含 `index.html` |
| `HUB_POLL_INTERVAL` | `60s` | 轮询间隔，必须为正时长 |
| `HUB_CORS_ORIGINS` | `*` | 允许的浏览器来源，逗号分隔 |
| `VITE_API_PROXY_TARGET` | `http://127.0.0.1:8080` | Vite 开发服务器代理目标 |
| `HUB_BIND_IP` | `0.0.0.0` | Compose 宿主机绑定地址（atelier 部署固定为 Tailscale IP） |
| `HUB_PORT` | `3100` | Compose 宿主机端口 |
| `HUB_TAG` | `local` | 本地 Compose 镜像标签 |
| `VERSION` | `dev` | 构建时注入健康检查响应的版本号 |
| `TZ` | `Asia/Shanghai` | 容器时区 |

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

`/healthz` 返回 `{"status":"ok"}`，供容器健康检查与运维探针使用。

### 2. 启动前端

新开一个终端：

```bash
cd web
npm ci
npm run dev
```

Vite 监听 `0.0.0.0:5173`，访问 <http://localhost:5173>。默认代理目标为 `http://127.0.0.1:8080`，可用 `VITE_API_PROXY_TARGET` 覆盖。

### 3. 本地模拟生产形态

```bash
make preview
```

该命令会先构建 `web/dist`，再编译 `bin/multica-hub`，最后以 `HUB_STATIC_DIR=web/dist` 启动服务。访问 <http://localhost:8080>。

## Docker Compose

```bash
docker compose up --build -d
curl http://localhost:3100/api/health
docker compose logs -f hub
docker compose down
```

默认把容器 `3100` 映射到宿主机 `0.0.0.0:3100`，数据持久化到 `./data`。修改宿主机端口：

```bash
HUB_PORT=18080 docker compose up --build -d
```

镜像构建分为三个阶段：

1. `node:22-alpine` 安装依赖并构建前端静态资源。
2. `golang:1.24-alpine` 下载模块依赖并编译静态链接的 Go 单二进制，通过 `VERSION` 注入版本号。
3. `alpine:3.20` 仅保留二进制、前端 `dist` 与 CA 证书，使用非 root 用户 `10001` 运行。

## 部署到 atelier

`deploy/deploy-to-atelier.sh` 会从当前仓库检出清空 `/data/docker/multica-hub/src` 并同步源码，随后安装 `deploy/atelier/docker-compose.yml` 并重新构建启动。部署前需保证 atelier 上已有 `/data/docker/multica-hub/.env` 与 `/data/docker/multica-hub/data`，且 demo Multica 所在 Docker 网络 `multica_default` 存在。

```bash
deploy/deploy-to-atelier.sh atelier
```

脚本只清理 `src/`，不会触碰 `data/` 与 `.env`。atelier Compose 仅绑定 Tailscale IP `100.79.24.69:3100`，不对公网监听。

## API

### 健康检查

- `GET /healthz`：返回 `{"status":"ok"}`。
- `GET /api/health`：返回 `status`、`service`、`version`，支持 `GET`/`HEAD`，禁止缓存。

### 实例管理

- `GET /api/instances`、`GET /api/instances/{id}`
- `POST /api/instances`：注册实例，写入前执行版本门控；
- `PUT /api/instances/{id}`、`PATCH /api/instances/{id}`：更新实例；修改数据库连接时重新执行版本门控；
- `DELETE /api/instances/{id}`

实例创建、更新、删除后都会触发一次即时轮询刷新；`GET` 不会触发。

### 仪表盘（只读缓存）

- `GET /api/overview`
- `GET /api/issues`
- `GET /api/autopilots`
- `GET /api/runtimes`
- `GET /api/anomalies`
- `GET /api/anomalies/recorded?since=<RFC3339>`
- `POST /api/refresh`：异步触发一次立即刷新，返回 `202`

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
cd backend && gofmt -l . && go vet ./... && go test -race ./...
cd web && npm run typecheck && npm run build
```

后端测试覆盖 `config`、`crypto`、`database`、`httpx`、`instance`、`multica`、`version`、`fetcher`、`api`、`httpapi` 与 `poller`，包括轮询缓存、异常检测、去重持久化、并发与超时控制、版本门控、实例 CRUD 与加密存储。

## 安全与部署注意事项

- `.env`、`master.key` 与实例凭据绝不应提交到仓库或输出到日志/接口响应。
- 前端为 SPA，后端对非 `/api/*` 的 GET/HEAD 请求回退到 `index.html`；缺失的静态资源直接返回 404。
- 健康检查使用 `/healthz` 或 `/api/health`；Compose 默认每 15 秒检查一次。
- 当前没有登录鉴权，部署时必须通过 Tailscale / 反向代理限制访问，不要直接暴露公网。
