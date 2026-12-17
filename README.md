# Multica Hub

面向自建 Multica 实例的独立多实例管理后台。仓库采用 `backend/` + `web/` 的 monorepo 结构：后端使用 Go，前端使用 React + Vite。

当前后端提供健康检查、实例注册表、60 秒轮询缓存（含异常检测）、只读的仪表盘查询 API（总览 / 实例 / 任务 / autopilot 运行 / 运行时等）、token 登录认证，以及 M3 管理写操作代理与审计日志（删工作区 / 移除成员 / 改角色 / 重触发 autopilot，仅非 demo 模式可用）。非 demo 模式请使用强 token 并优先通过 HTTPS 访问。

## 目录结构

```text
.
├── backend/                 Go module
│   ├── cmd/server/          服务入口
│   └── internal/
│       ├── api/             只读仪表盘查询 API 与聚合
│       ├── auth/            Token 登录、会话与鉴权中间件
│       ├── config/          环境变量配置
│       ├── crypto/          AES-256-GCM 凭据加密
│       ├── database/        Hub SQLite 打开与迁移
│       ├── httpapi/         API、静态资源托管与测试
│       ├── httpx/           中间件与 JSON 错误响应
│       ├── hub/             版本门控与快照抓取适配
│       ├── instance/        实例注册表 CRUD
│       ├── management/      管理写操作代理与审计日志（M3）
│       ├── multica/         Multica 上游客户端（查询只读 + M3 写方法）
│       └── poller/          实例轮询、异常检测与 SQLite 持久化
│       └── version/         Multica schema 版本检测
├── web/                     React + Vite + TypeScript 前端
│   ├── public/
│   └── src/
├── Dockerfile               多阶段构建：前端静态资源 + Go 单二进制
├── compose.yaml             单服务部署编排
├── deploy/
│   ├── atelier/Dockerfile          atelier 后端镜像（复用 Runner 构建好的 web/dist）
│   ├── atelier/docker-compose.yml  atelier 生产编排（Tailscale 3100、持久化数据目录）
│   └── deploy-to-atelier.sh        同步源码、重建并健康检查的部署脚本
├── .github/workflows/deploy-atelier.yml  push main / 手动触发自动部署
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

Vite 监听 `0.0.0.0:5173`，访问 <http://localhost:5173>。总览页（`/`）请求 `/api/overview` 展示 KPI、任务状态分布、异常提醒与最近任务动态；实例页（`/instances`）请求 `/api/instances` 展示统计卡、可搜索分页的实例表与只读的「添加实例」入口；工作区页（`/workspaces`）请求 `/api/workspaces` 展示跨实例工作区列表，并提供删除工作区入口（输入工作区名称二次确认）；成员页（`/members`）请求 `/api/members` 展示成员关系、成员行 ID 与角色，并提供改角色（仅 owner / admin / member）与移除成员入口（二次确认）；全站账号页（`/accounts`）请求 `/api/accounts` 跨实例展示账号、状态（active / deleted）与工作区成员关系（含 `member_id`），支持按实例、工作区、角色、状态与关键词筛选和分页，复用 M3 成员弹窗改角色 / 移除成员，并提供软删除账号入口（需手动输入当前邮箱二次确认；`instance_errors` 以警告条逐个实例展示）；任务页（`/tasks`）请求 `/api/tasks` 展示状态筛选（含各状态计数）、任务表与分页；Autopilot 页（`/autopilot`）请求 `/api/autopilot-runs` 展示运行记录、状态筛选与分页，并请求 `/api/autopilots` 提供「立即运行」触发入口（携带唯一 `Idempotency-Key`）；运行时页（`/runtimes`）请求 `/api/runtimes` 展示在线/离线/执行中统计卡与运行时列表，支持搜索、状态筛选与分页；告警页（`/alerts`）请求 `/api/alerts` 与 `/api/alert-incidents` 展示告警事件、各渠道投递状态（status / attempts / last_error / next_attempt_at / sent_at）、渠道配置状态与 Incident 活跃/恢复状态，并支持筛选、分页与测试发送（`POST /api/alerts/test`，展示各渠道 `sent/failed/skipped` 与错误）；审计日志页（`/audit-logs`）请求 `/api/audit-logs`，支持按操作类型（含 `delete_account`）、结果、实例、工作区与 request_id 筛选并分页展示审计记录。左侧导航提供「总览 / 实例 / 工作区 / 成员 / 全站账号 / 任务 / Autopilot / 运行时 / 告警 / 审计日志」十个路由，页面每 60 秒自动刷新一次（总览以接口返回的 `refresh_interval_seconds` 为准，其余页面默认 60 秒）。写操作在 demo 模式下禁用；成功或结果未知时前端会轮询确认快照刷新，不自动重试写请求。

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

Compose 使用命名卷 `hub-data` 挂载到容器 `/data`，保存 Hub 自身的 SQLite 数据库与自动生成的 master key。请把该卷与 master key 一并备份；丢失 master key 后已保存的 PAT 与数据库密码将无法解密。

本地/通用镜像（根目录 `Dockerfile`）构建分为三个阶段：

1. `node:22-bookworm-slim` 安装依赖并构建前端静态资源。
2. `golang:1.24-alpine` 下载模块依赖并编译静态链接的 Go 单二进制，通过 `VERSION` 注入版本号。
3. `alpine:3.22` 仅保留二进制、前端 `dist`、CA 证书与 `/data` 目录，使用非 root 用户 `10001` 运行。

Compose 以只读根文件系统（`/data` 卷可写）、`no-new-privileges` 和内置 `/api/health` 健康检查运行容器。

构建参数 `GOPROXY`、`NPM_REGISTRY`、`ALPINE_MIRROR` 可覆盖依赖源；`deploy/atelier/Dockerfile` 只构建 Go 后端并直接复制预构建的 `web/dist`，`deploy/atelier/docker-compose.yml` 默认使用 `mirrors.tencent.com/go` 与 `mirrors.aliyun.com`，避免 atelier 访问官方源超时。

## 自动部署到 atelier（GitHub Actions）

`.github/workflows/deploy-atelier.yml` 在 push 到 `main` 以及手动 `workflow_dispatch` 时，通过 SSH 把最新代码部署到 atelier（`122.152.224.55`），与 demo 实例同机、仅经 Tailscale 访问：`http://100.79.24.69:3100`。

### 部署方式

- **前端在 GitHub Actions Runner 上从源码构建**：工作流拆成 `build-web` 和 `deploy` 两个 job（`deploy` 通过 `needs: build-web` 依赖前者）；`build-web` 用 `actions/setup-node@v4`（Node 22）执行 `cd web && npm ci && npm run build` 生成 `web/dist` 并上传 artifact；构建失败时 `deploy` job 不会启动，不会进入 SSH/部署步骤。
- `deploy` job 下载 `web-dist` artifact 到 `web/dist` 后再执行部署脚本，脚本会在本地校验 `web/dist/index.html` 是否存在。
- 前端源码不会上传到 atelier：`deploy/deploy-to-atelier.sh` 用 `rsync` 同步仓库时只带 `web/dist/`，并把 atelier 上遗留的前端源码目录清理掉，部署前校验远端 `web/` 下只有 `dist`。
- 后端仍在 atelier 上构建：同步会用 `deploy/atelier/docker-compose.yml` 更新 `/data/docker/multica-hub/docker-compose.yml`，以 `VERSION=<commit SHA>` 使用 `deploy/atelier/Dockerfile` 执行 `docker compose build`（仅编译 Go 后端并复制 Runner 产出的 `web/dist`）和 `docker compose up -d --remove-orphans`，重建并重启 `multica-hub` 容器。
- 部署不会覆盖 atelier 上已有的 `/data/docker/multica-hub/.env` 和 `/data/docker/multica-hub/data/`；脚本会校验部署前后 `.env` 的 SHA-256 保持一致。
- 部署完成前在 atelier 本机做健康检查（最多等待 90 秒）：`GET http://100.79.24.69:3100/api/health` 返回 `status=ok` 且 `version` 等于本次提交 SHA、`GET /api/overview` 返回 200（demo 模式）或 401（非 demo 模式未登录，代表认证中间件已生效）、`GET /` 返回 200。任一检查失败时 Action 明确报错并输出 `docker compose ps` 与最近 100 行容器日志。
- atelier 上 Hub 是单容器（后端 API 与前端静态资源同进程），监听 Tailscale IP `100.79.24.69:3100`；同机 demo 实例的后端 8080 / 前端 3000 属于 demo 自己的 compose 栈，不在本次部署的健康检查范围内。
- SSH 主机公钥固定在同仓库的 `.github/atelier_known_hosts`，工作流不使用 `ssh-keyscan`（避免触发 atelier 的 fail2ban）。

### 一次性配置

1. 生成部署专用 SSH 密钥（不要提交私钥到仓库）：

   ```bash
   ssh-keygen -t ed25519 -C "github-actions-multica-hub" -f atelier_deploy -N ""
   ```

2. 将公钥加入 atelier 的 `/root/.ssh/authorized_keys`：

   ```bash
   ssh atelier 'mkdir -p ~/.ssh && chmod 700 ~/.ssh && cat >> ~/.ssh/authorized_keys && chmod 600 ~/.ssh/authorized_keys' < atelier_deploy.pub
   ```

3. 在 GitHub 仓库添加 Actions Secret：
   - 页面：`Settings → Secrets and variables → Actions → New repository secret`
   - Name：`ATELIER_SSH_KEY`
   - Secret：`atelier_deploy` 私钥文件的完整内容（含 `BEGIN/END` 行）

   或使用 `gh`：

   ```bash
   gh secret set ATELIER_SSH_KEY -R sarices/multica-hub < atelier_deploy
   ```

4. 确认 atelier 已具备部署前提：`/data/docker/multica-hub/.env` 已准备好（保留 `HUB_ENCRYPTION_KEY` 等配置）、`/data/docker/multica-hub/data/` 持久化目录存在、Docker Compose 与 `rsync` 可用、`multica_default` Docker 网络存在（demo 实例的 compose 网络）。

### 手动触发

在 GitHub Actions 页面选择 `Deploy to atelier → Run workflow → Branch: main`，或执行：

```bash
gh workflow run deploy-atelier.yml -R sarices/multica-hub --ref main
```

手动触发同样部署所选分支的最新提交并执行全部健康检查。

## 配置

| 环境变量 | 默认值 | 说明 |
| --- | --- | --- |
| `HUB_ADDR` | `0.0.0.0:8080` | 后端监听地址，必须满足 `host:port` 格式 |
| `HUB_DATA_DIR` | `./data` | 数据目录，容器内默认 `/data` |
| `HUB_DB_PATH` | `<HUB_DATA_DIR>/multica-hub.db` | Hub 自身 SQLite 数据库路径 |
| `HUB_ENCRYPTION_KEY` | 空 | 32 字节 master key（hex 或 base64），优先于 key 文件；生产建议由密钥管理注入 |
| `HUB_ENCRYPTION_KEY_FILE` | `<HUB_DATA_DIR>/master.key` | master key 文件路径；为空时首次启动自动生成 `0600` 文件 |
| `HUB_CORS_ORIGINS` | `*` | 允许的跨域来源，逗号分隔或 `*` |
| `HUB_STATIC_DIR` | 空 | 前端构建产物目录；为空时仅提供 API |
| `HUB_DEMO_MODE` | `false` | `true` 时跳过登录（demo 模式，且 M3 写接口固定返回 403）；`false` 时除 `/api/health` 与 `/api/auth/login` 外的 `/api/*` 都需要登录 |
| `HUB_AUTH_TOKEN` | 空 | 登录 token；为空时首次启动自动生成 32 字节随机 token，保存到 `<HUB_DATA_DIR>/auth-token`（0600）并在日志中打印一次 |
| `HUB_POLL_INTERVAL` | `60s` | 仪表盘快照轮询间隔（正 Go duration） |
| `HUB_REQUEST_TIMEOUT` | `15s` | 上游 Multica API / 数据库请求超时（正 Go duration） |
| `VITE_API_PROXY_TARGET` | `http://127.0.0.1:8080` | Vite 开发服务器代理目标 |
| `HUB_PORT` | `8080` | Compose 映射到宿主机的端口 |
| `HUB_TAG` | `local` | Compose 本地镜像标签 |
| `VERSION` | `dev` | 构建时注入健康检查响应的版本号 |
| `TZ` | `Asia/Shanghai` | 容器时区 |

设置 `HUB_STATIC_DIR` 时目录必须存在且包含 `index.html`，否则服务启动失败。

`HUB_POLL_INTERVAL` 与 `HUB_REQUEST_TIMEOUT` 必须是正的 Go duration，否则服务启动失败。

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

### 认证（非 demo 模式）

非 demo 模式下，除 `/api/health` 与 `POST /api/auth/login` 外的所有 `/api/*` 请求都需要有效的会话 cookie，否则返回 `401 unauthorized`。前端静态资源仍可加载，由前端路由展示登录页。

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| `POST` | `/api/auth/login` | 请求体 `{"token":"..."}`；校验通过后签发 `hub_session` cookie（HttpOnly、SameSite=Lax、30 天有效），否则 `401 invalid_token` |
| `POST` | `/api/auth/logout` | 删除服务端会话并清除 cookie |
| `GET` | `/api/auth/status` | 返回 `{"authenticated":true,"demo_mode":false}`；未登录返回 `401`；demo 模式下直接返回 `{"authenticated":true,"demo_mode":true}` |

- Token 校验使用常量时间比较；未配置 `HUB_AUTH_TOKEN` 时会在首次启动生成并持久化到 `<HUB_DATA_DIR>/auth-token`（`0600`），重启后复用，且仅在生成当次启动日志中打印一次。
- 会话保存在服务端内存中（30 天过期），服务重启后需要重新登录。
- `Secure` cookie 属性仅在 HTTPS 请求（`X-Forwarded-Proto: https` 或直接 TLS）时添加，Tailscale 明文 HTTP 访问仍可登录。
- 示例：

```bash
curl -sS -c cookiejar -X POST http://localhost:8080/api/auth/login \
  -H 'Content-Type: application/json' -d '{"token":"<token>"}'
curl -sS -b cookiejar http://localhost:8080/api/overview
```

### 实例注册表

Hub 自身管理多个自建 Multica 实例，写操作只作用于 Hub 的实例注册表，不会修改受管 Multica 实例：

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| `GET` | `/api/instances` | 实例列表（含实时状态、KPI 计数、版本门控结果） |
| `GET` | `/api/instances/{id}` | 单个实例详情 |
| `POST` | `/api/instances` | 注册实例，返回脱敏视图 |
| `PUT` / `PATCH` | `/api/instances/{id}` | 局部更新；省略/空密钥字段保留原密钥 |
| `DELETE` | `/api/instances/{id}` | 移除实例 |

`owner_pat` 与 `db_password` 只写不读，任何响应都只返回 `has_owner_pat` / `has_db_password`，不返回明文。

### 只读仪表盘查询 API

所有仪表盘数据来自轮询缓存（默认每 60 秒刷新），该查询 API 自身对上游 Multica 只发起 GET 读取；唯一的写入口是下方的 M3 管理写操作代理（不含任务、运行时、agent 写接口）。

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| `GET` | `/api/overview` | KPI、任务状态分布、异常分布、最近任务、按实例汇总 |
| `GET` | `/api/instances` | 实例列表，附加 `status` / `counts` / 版本门控与同步时间 |
| `GET` | `/api/instances/{id}` | 单个实例摘要 |
| `GET` | `/api/workspaces` | 跨实例工作区列表（含所属实例与成员数） |
| `GET` | `/api/members` | 跨实例工作区成员列表（成员行 `id`、`user_id`、角色、名称、邮箱） |
| `GET` | `/api/tasks` | 跨实例任务列表，支持筛选、facets 与分页 |
| `GET` | `/api/issues` | `/api/tasks` 的别名 |
| `GET` | `/api/autopilots` | autopilot 定义与最近运行摘要 |
| `GET` | `/api/autopilot-runs` | 跨实例 autopilot 运行记录 |
| `GET` | `/api/autopilots/{id}/runs` | 单个 autopilot 的运行记录 |
| `GET` | `/api/runtimes` | agent 运行时列表（在线状态、绑定 agent） |
| `GET` | `/api/agents` | 活跃 agent 列表 |
| `GET` | `/api/anomalies` | 活跃异常列表 |

实例状态取值：`ok`（轮询成功）、`error`（数据库/API 检查失败）、`unsupported`（schema 版本不在支持范围，不参与聚合且不返回缓存数据/异常）、`pending`（尚未完成首次轮询）。

通用查询参数：`limit`（默认任务/运行 50、其余 200，上限 500）、`offset`、`instance_id(s)`、`workspace_id(s)`、`q`，以及按资源的 `status(es)`、`priority(ies)`、`assignee_type(s)`、`autopilot_id(s)`、`provider(s)`、`type(s)`、`severity(ies)`、`subject_type(s)`。无效 `limit` / `offset` 返回 `400 invalid_query` 与 `error.fields`。

列表响应统一包含 `refreshed_at`、`total`、`limit`、`offset` 与资源数组（空数组为 `[]`），任务列表额外返回 `facets`（`by_instance` / `by_status` / `by_priority`）。

`GET /api/workspaces` 字段：`id`、`instance_id`、`instance_name`、`name`、`slug`、`description`、`issue_prefix`、`member_count`、`created_at`、`updated_at`。`GET /api/members` 字段：`id`（成员行 `id`，写操作用作 `memberId`，不是 `user_id`）、`user_id`、`role`、`name`、`email`、`workspace_id`、`workspace_name`、`instance_id`、`instance_name`、`created_at`。两者均来自轮询快照；`instance_id` / `workspace_id` 过滤、`q` 搜索、分页与快照缺失（不支持实例、未完成首次轮询）时的空数组语义与其他只读列表一致。字段契约详见 `backend/README.md`。

### 管理写操作代理与审计日志（M3）

仅 `HUB_DEMO_MODE=false` 且已登录时可写；demo 模式下四类写接口硬拒绝 `403 management_disabled_in_demo_mode`。写操作经各受管实例 REST API 执行（owner PAT 服务端解密），不直接写 Multica 数据库；所有尝试先写 Hub 的 `pending` 审计行，完成后更新为 `success | failed | unknown`（客户端断连/超时/连接中断为 `unknown`，提示刷新确认后再重试），启动时遗留 `pending` 自动标记 `unknown`。写请求不自动重试；成功后会触发一次即时快照刷新。

| 方法 | 路径 | 请求体 / 头 | 成功响应 |
| --- | --- | --- | --- |
| `DELETE` | `/api/instances/{instanceID}/workspaces/{workspaceID}` | `{"confirm":{"action":"delete_workspace","workspace_id":"<workspaceID>"}}` | `204` |
| `DELETE` | `/api/instances/{instanceID}/workspaces/{workspaceID}/members/{memberID}` | `{"confirm":{"action":"remove_member","workspace_id":"…","member_id":"…"}}` | `204` |
| `PATCH` | `/api/instances/{instanceID}/workspaces/{workspaceID}/members/{memberID}` | `{"role":"owner\|admin\|member","confirm":{"action":"change_role","workspace_id":"…","member_id":"…","role":"…"}}` | `200 {"request_id","member"}` |
| `POST` | `/api/instances/{instanceID}/workspaces/{workspaceID}/autopilots/{autopilotID}/trigger` | 可选头 `Idempotency-Key`（≤255 字符，缺省生成） | `200 {"request_id","idempotency_key","run"}` |

- 所有写响应带 `X-Request-ID` 头；缺省/不匹配的 `confirm` 返回 `422 confirmation_failed` 且不调用上游；`memberID` 为成员行 `id`（非 `user_id`）；`role` 仅放行 `owner|admin|member`。
- `GET /api/audit-logs` 查询审计日志（`action`/`instance_id`/`workspace_id`/`outcome`/`request_id`/`limit`/`offset`，倒序分页）；审计表只允许追加与 `pending→终态` 更新，SQLite 触发器禁止删除和修改终态。
- 上游 `400/401/403/404/409/429/503/5xx/超时` 均映射为稳定 Hub 错误码（如 `upstream_invalid_request`、`upstream_unauthorized`、`upstream_forbidden`、`member_not_found`、`workspace_subscription_active`、`workspace_delete_qoder_pending`、`upstream_quota_exceeded`、`upstream_route_not_found`、`upstream_timeout` 等）；完整接口契约与错误码见 `backend/README.md`。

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

后端测试覆盖实例注册表与凭据加密、版本门控、轮询与异常检测、只读查询 API 聚合/筛选/分页/脱敏、M3 管理写代理与审计日志（写请求不重试、上游错误体解析与映射、二次确认、demo 模式拒绝、登录校验、审计不可变/分页过滤、超时与断连 unknown 态、幂等键并发去重、敏感信息不落库/不出响应），以及配置加载、健康检查、JSON 404、静态文件缓存策略、SPA 回退、路径穿越防护与错误方法拒绝。

## 部署注意事项

- Hub 需要持久化卷保存 SQLite 数据库与 master key（Compose 默认 `/data` + `hub-data` 卷）；`HUB_ENCRYPTION_KEY` 未显式配置时会自动生成 `master.key`，请与数据库一同备份。
- 对受管 Multica 实例的业务写操作仅限 M3 管理代理四类接口（非 demo 模式 + 登录 + 后端二次确认）；查询与 schema 版本检测保持只读，版本不支持的实例不会进入聚合结果。
- 若显式配置 `HUB_ENCRYPTION_KEY`，部署时保持稳定；更换密钥会导致已存凭据无法解密。
- 前端为 SPA，后端对非 `/api/*` 的 GET/HEAD 请求回退到 `index.html`；缺失的静态资源直接返回 404。
- 健康检查使用 `/api/health`，Compose 默认每 15 秒检查一次。
- atelier 部署配置（`deploy/atelier/docker-compose.yml`）现已设置 `HUB_DEMO_MODE: "false"`（M3 写接口在 demo 模式下会被 403 拒绝）；部署前请在 atelier 的 `/data/docker/multica-hub/.env` 配置 `HUB_AUTH_TOKEN`（或读取 `<HUB_DATA_DIR>/auth-token` 中自动生成的 token）以登录。
