# Multica Hub

面向自建 Multica 实例的独立多实例管理后台。仓库采用 `backend/` + `web/` 的 monorepo 结构：后端使用 Go，前端使用 React + Vite。

当前后端提供健康检查、实例注册表、60 秒轮询缓存（含异常检测）、只读的仪表盘查询 API（总览 / 实例 / 任务 / autopilot 运行 / 运行时等）、token 登录认证、M3 管理写操作代理与审计日志（删工作区 / 移除成员 / 改角色 / 重触发 autopilot）、M4 异常告警（side chat + 邮件，卡住阈值默认 24h）、P1 全站账号管理（跨实例账号列表、改角色 / 移除成员复用 M3 接口、账号软删除）、M5 全局搜索与任务 / Autopilot 运行记录 CSV 导出接口，M6 安全加固（登录失败按 IP 锁定、审计日志默认保留 90 天并自动清理），以及 M7 安全加固二期（安全响应头、实例 URL 防 SSRF、CORS 默认同源、登录失败/锁定审计、demo 双开关、SQLite 0600、健康检查去版本）。非 demo 模式请使用强 token 并优先通过 HTTPS 访问。

## 目录结构

```text
.
├── backend/                 Go module
│   ├── cmd/server/          服务入口
│   └── internal/
│       ├── api/             只读仪表盘查询 API 与聚合
│       ├── accounts/        全站账号列表与软删除（直连实例 PG，P1）
│       ├── alert/           告警事件/事件投递、side chat 与邮件通知（M4）
│       ├── auth/            Token 登录、会话与鉴权中间件
│       ├── config/          环境变量配置
│       ├── crypto/          AES-256-GCM 凭据加密
│       ├── database/        Hub SQLite 打开与迁移
│       ├── httpapi/         API、静态资源托管与测试
│       ├── httpx/           中间件与 JSON 错误响应
│       ├── hub/             版本门控与快照抓取适配
│       ├── instance/        实例注册表 CRUD
│       ├── management/      管理写操作代理与审计日志（M3）
│       ├── multica/         Multica 上游客户端（查询只读 + M3 写方法 + chat 会话）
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
├── .github/
│   ├── scripts/image-metadata.sh        发布镜像标签与 VERSION 计算（可本地 dry-run）
│   ├── workflows/deploy-atelier.yml     push main / 手动触发自动部署
│   └── workflows/publish-image.yml      构建并发布 ghcr.io/sarices/multica-hub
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
{"status":"ok","service":"multica-hub"}
```

### 2. 启动前端

新开一个终端：

```bash
cd web
npm ci
npm run dev
```

Vite 监听 `0.0.0.0:5173`，访问 <http://localhost:5173>。总览页（`/`）请求 `/api/overview` 展示 KPI、任务状态分布、异常提醒与最近任务动态；搜索页（`/search`）请求 `/api/search` 按 Enter 触发跨实例全局搜索，分组展示任务 / 成员 / 工作区结果与 `counts` 截断提示，任务结果在新标签页打开对应实例的 Multica 任务页，成员 / 工作区结果跳转 Hub 内 `/members`、`/workspaces` 并预筛选、高亮目标；实例页（`/instances`）请求 `/api/instances` 展示统计卡、可搜索分页的实例表与只读的「添加实例」入口；工作区页（`/workspaces`）请求 `/api/workspaces` 展示跨实例工作区列表，并提供删除工作区入口（输入工作区名称二次确认）；成员页（`/members`）请求 `/api/members` 展示成员关系、成员行 ID 与角色，并提供改角色（仅 owner / admin / member）与移除成员入口（二次确认）；全站账号页（`/accounts`）请求 `/api/accounts` 跨实例展示账号、状态（active / deleted）与工作区成员关系（含 `member_id`），支持按实例、工作区、角色、状态与关键词筛选和分页，复用 M3 成员弹窗改角色 / 移除成员，并提供软删除账号入口（需手动输入当前邮箱二次确认；`instance_errors` 以警告条逐个实例展示）；任务页（`/tasks`）请求 `/api/tasks` 展示状态 / 工作区 / Agent 筛选（含各状态计数）、任务表与分页，任务标题在新标签页打开对应 Multica 任务，并提供「导出 CSV」按钮调用 `/api/tasks/export` 导出当前筛选下全部匹配任务（透传 `status`、`workspace_id`、`assignee_type`、`assignee_id` 与浏览器 `tz`，不传分页）；Autopilot 页（`/autopilot`）请求 `/api/autopilot-runs` 展示运行记录、状态筛选与分页，并请求 `/api/autopilots` 提供「立即运行」触发入口（携带唯一 `Idempotency-Key`），运行记录区域提供「导出 CSV」面板：选择 Autopilot 与本地时间范围（转换为带时区偏移的 RFC3339，左闭右开）后调用 `/api/autopilot-runs/export` 导出当前状态筛选下全部匹配记录；运行时页（`/runtimes`）请求 `/api/runtimes` 展示在线/离线/执行中统计卡与运行时列表，支持搜索、状态筛选与分页；告警页（`/alerts`）请求 `/api/alerts` 与 `/api/alert-incidents` 展示告警事件、各渠道投递状态（status / attempts / last_error / next_attempt_at / sent_at）、渠道配置状态与 Incident 活跃/恢复状态，并支持筛选、分页与测试发送（`POST /api/alerts/test`，展示各渠道 `sent/failed/skipped` 与错误）；审计日志页（`/audit-logs`）请求 `/api/audit-logs`，支持按操作类型（含 `delete_account`）、结果、实例、工作区与 request_id 筛选并分页展示审计记录。左侧导航提供「总览 / 搜索 / 实例 / 工作区 / 成员 / 全站账号 / 任务 / Autopilot / 运行时 / 告警 / 审计日志」十一个路由，页面每 60 秒自动刷新一次（总览以接口返回的 `refresh_interval_seconds` 为准，其余页面默认 60 秒）。写操作在 demo 模式下禁用；成功或结果未知时前端会轮询确认快照刷新，不自动重试写请求。

任务跳转统一复用 `web/src/lib/multicaLinks.ts`：根据任务所属实例的 `api_url` 推导 Multica Web 基址（默认自建部署的后端端口 `8080` 映射为前端端口 `3000`，helper 预留 `webUrl` 参数用于后续显式配置），再结合 `/api/workspaces` 中的工作区 slug 与任务 `identifier`（缺省回退任务 id）拼接 `/{workspaceSlug}/issues/{identifier}`；跨实例任务按各自实例与工作区解析，且只允许不带凭据的 `http` / `https` 链接，缺少 slug 或地址非法时不生成跳转。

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

## 容器镜像（GitHub Container Registry）

`.github/workflows/publish-image.yml` 在 push 到 `main`、推送 `v*` 标签以及手动 `workflow_dispatch` 时，使用仓库根目录 `Dockerfile` 构建 `linux/amd64` 镜像并发布到 GitHub Container Registry（当前仅支持 `linux/amd64`，不发布 `arm64`）：

- 镜像地址：`ghcr.io/sarices/multica-hub`
- push 到 `main`：`latest` + `sha-<短 commit>`，镜像内 `VERSION` 为短 commit
- 推送 `vX.Y.Z` 标签（如 `v1.2.3`）：`v1.2.3` + `v1.2` + `latest`，镜像内 `VERSION` 为标签名
- 手动触发非 `main` 分支：仅 `sha-<短 commit>`，不移动 `latest`

工作流使用内置 `GITHUB_TOKEN` 登录 ghcr.io（已声明 `packages: write`），不需要新增任何 Secrets。

### 拉取与运行

```bash
docker pull ghcr.io/sarices/multica-hub:latest

docker run -d --name multica-hub \
  --restart unless-stopped \
  -p 0.0.0.0:8080:8080 \
  -v multica-hub-data:/data \
  -e HUB_AUTH_TOKEN='<强随机 token>' \
  -e HUB_ENCRYPTION_KEY='<32 字节 hex 或 base64 key>' \
  ghcr.io/sarices/multica-hub:latest

curl http://localhost:8080/api/health
```

- 端口：容器内监听 `0.0.0.0:8080`，`-p 0.0.0.0:8080:8080` 映射到宿主机 8080，按需修改冒号左侧端口。
- 数据卷：必须把持久化卷（或目录）挂载到 `/data`，用于保存 Hub SQLite 数据库、`master.key` 与 `auth-token`；镜像以 uid/gid `10001` 运行，使用 bind mount 时请确保该用户可写。
- 环境变量：`HUB_ENCRYPTION_KEY` 未设置时会在 `/data/master.key` 自动生成，建议显式注入并保持稳定（更换后已存凭据无法解密）；`HUB_AUTH_TOKEN` 未设置时会在 `/data/auth-token` 自动生成并在首次启动日志打印一次，非 demo 登录需要该 token；启用 demo 模式必须同时设置 `HUB_DEMO_MODE=true` 与 `HUB_ALLOW_DEMO_MODE=true`。其余可选配置见下文「配置」。
- 镜像内置 `/api/health` 健康检查；`GET /api/version` 返回的版本与发布标签或短 commit 一致（非 demo 模式需登录）。

## 自动部署到 atelier（GitHub Actions）

`.github/workflows/deploy-atelier.yml` 在 push 到 `main` 以及手动 `workflow_dispatch` 时，通过 SSH 把最新代码部署到 atelier（`122.152.224.55`），与 demo 实例同机、仅经 Tailscale 访问：`http://100.79.24.69:3100`。

### 部署方式

- **前端在 GitHub Actions Runner 上从源码构建**：工作流拆成 `build-web` 和 `deploy` 两个 job（`deploy` 通过 `needs: build-web` 依赖前者）；`build-web` 用 `actions/setup-node@v4`（Node 22）执行 `cd web && npm ci && npm run build` 生成 `web/dist` 并上传 artifact；构建失败时 `deploy` job 不会启动，不会进入 SSH/部署步骤。
- `deploy` job 下载 `web-dist` artifact 到 `web/dist` 后再执行部署脚本，脚本会在本地校验 `web/dist/index.html` 是否存在。
- 前端源码不会上传到 atelier：`deploy/deploy-to-atelier.sh` 用 `rsync` 同步仓库时只带 `web/dist/`，并把 atelier 上遗留的前端源码目录清理掉，部署前校验远端 `web/` 下只有 `dist`。
- 后端仍在 atelier 上构建：同步会用 `deploy/atelier/docker-compose.yml` 更新 `/data/docker/multica-hub/docker-compose.yml`，以 `VERSION=<commit SHA>` 使用 `deploy/atelier/Dockerfile` 执行 `docker compose build`（仅编译 Go 后端并复制 Runner 产出的 `web/dist`）和 `docker compose up -d --remove-orphans`，重建并重启 `multica-hub` 容器。
- 部署不会覆盖 atelier 上已有的 `/data/docker/multica-hub/.env` 和 `/data/docker/multica-hub/data/`；脚本会校验部署前后 `.env` 的 SHA-256 保持一致。
- 部署完成前在 atelier 本机做健康检查（最多等待 90 秒）：`GET http://100.79.24.69:3100/api/health` 返回 `status=ok` 且 `service=multica-hub`、`GET /api/overview` 返回 200（demo 模式）或 401（非 demo 模式未登录，代表认证中间件已生效）、`GET /` 返回 200。任一检查失败时 Action 明确报错并输出 `docker compose ps` 与最近 100 行容器日志。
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
| `HUB_CORS_ORIGINS` | 空 | 允许的跨域来源，逗号分隔或 `*`；为空时仅允许同源，外部 Origin 不会收到 `Access-Control-Allow-Origin` |
| `HUB_STATIC_DIR` | 空 | 前端构建产物目录；为空时仅提供 API |
| `HUB_DEMO_MODE` | `false` | 与 `HUB_ALLOW_DEMO_MODE=true` 同时为 `true` 时才进入 demo 模式（跳过登录，且 M3 写接口固定返回 403）；仅本项为 `true` 时强制按登录模式运行并打印启动告警 |
| `HUB_ALLOW_DEMO_MODE` | `false` | demo 模式第二道开关：必须显式为 `true` 才允许 `HUB_DEMO_MODE=true` 生效 |
| `HUB_AUTH_TOKEN` | 空 | 登录 token；为空时首次启动自动生成 32 字节随机 token，保存到 `<HUB_DATA_DIR>/auth-token`（0600）并在日志中打印一次 |
| `HUB_AUTH_LOCKOUT_MAX_FAILURES` | `5` | 同一客户端 IP 连续登录失败多少次后锁定（正整数；仅非 demo 登录模式生效） |
| `HUB_AUTH_LOCKOUT_DURATION` | `15m` | 登录失败锁定持续时间（正 Go duration） |
| `HUB_AUTH_LOCKOUT_WINDOW` | `15m` | 连续失败计数窗口：距上次失败超过该时长后计数从 0 重新开始（正 Go duration） |
| `HUB_TRUSTED_PROXIES` | 空 | 受信代理 IP / CIDR，逗号分隔；仅当连接对端命中该列表时才信任 `X-Forwarded-For`（从右向左取第一个非受信地址） |
| `HUB_AUTH_LOCKOUT_ALLOWLIST` | 空 | 免锁定管理员 IP / CIDR，逗号分隔（应急豁免，命中时不计失败也不锁定） |
| `HUB_AUDIT_RETENTION_DAYS` | `90` | 审计日志保留天数（正整数）；超过该天数的行会被清理 |
| `HUB_AUDIT_CLEANUP_INTERVAL` | `24h` | 审计日志清理周期（正 Go duration）；启动时先清理一次，之后按周期执行 |
| `HUB_POLL_INTERVAL` | `60s` | 仪表盘快照轮询间隔（正 Go duration） |
| `HUB_REQUEST_TIMEOUT` | `15s` | 上游 Multica API / 数据库请求超时（正 Go duration） |
| `HUB_STALE_TASK_THRESHOLD` | `24h` | 任务卡住阈值：`in_progress` / `blocked` 超过该时长未更新即判定为 `task_stale`（正 Go duration） |
| `HUB_PUBLIC_URL` | 空 | 告警消息中附带的 Hub 控制台地址（可选，`http(s)://` URL） |
| `HUB_ALERT_SIDE_CHAT_INSTANCE_ID` | 空 | side chat 告警使用的 Hub 实例 ID；与 `WORKSPACE_ID`、`AGENT_ID` 同时配置才启用 |
| `HUB_ALERT_SIDE_CHAT_WORKSPACE_ID` | 空 | side chat 告警所在的 Multica 工作区 ID |
| `HUB_ALERT_SIDE_CHAT_AGENT_ID` | 空 | side chat 告警使用的 Multica agent ID（该 agent 必须在 Multica 绑定 runtime） |
| `HUB_ALERT_SIDE_CHAT_SESSION_ID` | 空 | 可选：固定复用的 chat session ID；为空时 Hub 自动创建并缓存到 SQLite `alert_settings` |
| `HUB_ALERT_SIDE_CHAT_TITLE` | `Multica Hub 告警` | 自动创建 chat session 时的标题 |
| `HUB_ALERT_EMAIL_TO` | 空 | 告警收件人，逗号分隔；配置后启用邮件渠道 |
| `HUB_ALERT_EMAIL_FROM` | 空 | 发件人（邮件渠道必填） |
| `HUB_ALERT_EMAIL_SUBJECT_PREFIX` | `[Multica Hub]` | 邮件主题前缀 |
| `HUB_ALERT_RESEND_API_KEY` | 空 | Resend API key；配置后优先于 SMTP |
| `HUB_ALERT_RESEND_BASE_URL` | `https://api.resend.com` | Resend API 地址（可指向本地/测试端点） |
| `HUB_ALERT_SMTP_HOST` | 空 | SMTP 主机；未配置 Resend 时使用 |
| `HUB_ALERT_SMTP_PORT` | `587` | SMTP 端口 |
| `HUB_ALERT_SMTP_USERNAME` | 空 | SMTP 用户名（可选） |
| `HUB_ALERT_SMTP_PASSWORD` | 空 | SMTP 密码（可选） |
| `HUB_ALERT_SMTP_TLS` | `starttls` | `starttls` / `tls` / `none` |
| `HUB_ALERT_MAX_ATTEMPTS` | `5` | 每个渠道单条通知的最大投递尝试次数（正整数） |
| `HUB_ALERT_DISABLED_INSTANCES` | 空 | 强制关闭告警的实例名单，逗号分隔，可填实例 ID 或名称（不区分大小写）；启动时读取 |
| `VITE_API_PROXY_TARGET` | `http://127.0.0.1:8080` | Vite 开发服务器代理目标 |
| `HUB_PORT` | `8080` | Compose 映射到宿主机的端口 |
| `HUB_TAG` | `local` | Compose 本地镜像标签 |
| `VERSION` | `dev` | 构建时注入的部署版本号，登录后通过 `GET /api/version` 与侧边栏底部展示 |
| `TZ` | `Asia/Shanghai` | 容器时区 |

设置 `HUB_STATIC_DIR` 时目录必须存在且包含 `index.html`，否则服务启动失败。

`HUB_POLL_INTERVAL` 与 `HUB_REQUEST_TIMEOUT` 必须是正的 Go duration，否则服务启动失败。

告警渠道全部可选：触发事件只为已配置渠道创建投递行，未配置渠道不会收到投递，也不会阻止服务启动；`skipped` 仅出现在测试接口显式指定未配置渠道，或事件创建后渠道配置被关闭的情况。部分配置 side chat（如只配了 `INSTANCE_ID`）或配置了收件人但缺少发件人/邮件服务商会启动失败。

## API

### `GET /api/health`

返回服务状态，支持 `GET` 与 `HEAD`，响应禁止缓存。

```json
{
  "status": "ok",
  "service": "multica-hub"
}
```

### `GET /api/version`

返回当前部署版本（`{"version":"<VERSION>"}`），支持 `GET` 与 `HEAD`；非 demo 模式下需要登录，前端在侧边栏底部展示。健康检查不再暴露完整 commit SHA。

### 安全响应头

所有响应统一附带 `X-Content-Type-Options: nosniff`、`X-Frame-Options: DENY`、`Referrer-Policy: strict-origin-when-cross-origin`、`Content-Security-Policy`（允许 SPA 自身脚本/样式与同源 API，样式内联以适应 React 行内样式）；仅 HTTPS 请求（TLS 或 `X-Forwarded-Proto: https`）附带 `Strict-Transport-Security`。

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
- 登录失败锁定（非 demo 模式）：同一客户端 IP 连续 5 次错误 token 后锁定 15 分钟（可通过 `HUB_AUTH_LOCKOUT_MAX_FAILURES` / `HUB_AUTH_LOCKOUT_DURATION` 配置），失败计数与锁定截止时间持久化在 Hub SQLite `login_lockouts` 表，重启不丢；成功登录会清零该 IP 的失败计数。锁定期间即使提交正确 token 也返回 `429 login_locked`，响应头带 `Retry-After`（剩余秒数），`error.message` 含可读剩余时间（如“请在 14 分 59 秒后重试”），`error.fields` 含 `retry_after_seconds` 与 `locked_until`；15 分钟到期后自动恢复并从 0 重新计数。demo 模式跳过登录，不适用锁定。
- 登录失败审计：每次失败登录写入审计日志 `action=login_failed`，触发锁定追加 `action=login_locked`（均可通过 `GET /api/audit-logs?action=...` 筛选）；仅记录客户端 IP、时间、User-Agent、结果与错误码，绝不记录尝试的 token 值。
- 锁定按客户端 IP 计数而非按 token：连接对端默认即客户端 IP，`X-Forwarded-For` 仅在连接对端属于 `HUB_TRUSTED_PROXIES` 时才被采用（从右向左跳过受信代理，取第一个非受信地址，防止伪造左侧条目“换 IP”绕过，也避免反代后全员共用代理 IP 而误锁管理员）；IPv6 按 `/64` 前缀归并以防轮换隐私地址。`HUB_AUTH_LOCKOUT_ALLOWLIST` 可显式豁免管理员 IP，已有登录会话在锁定期间不受影响。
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

API URL 防 SSRF：注册/修改实例时以及每次出站请求（自定义 DialContext，防 DNS 重绑定）都会校验目标地址，拒绝回环、RFC1918 私网、链路本地/云元数据（含 `169.254.169.254`）、未指定、组播与保留地址；`100.64.0.0/10`（Tailscale CGNAT）明确放行，demo 实例 `http://100.79.24.69:8080` 不受影响。校验失败仅返回通用 `api_url` 错误，不回显解析到的内网地址。

Hub 自身 SQLite 主库及 `-wal`/`-shm` 文件创建与启动时统一收紧为 `0600`（仅属主可读写）。

### 只读仪表盘查询 API

所有仪表盘数据来自轮询缓存（默认每 60 秒刷新），该查询 API 自身对上游 Multica 只发起 GET 读取；唯一的写入口是下方的 M3 管理写操作代理（不含任务、运行时、agent 写接口）。

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| `GET` | `/api/overview` | KPI、任务状态分布、异常分布、最近任务、按实例汇总 |
| `GET` | `/api/instances` | 实例列表，附加 `status` / `counts` / 版本门控与同步时间 |
| `GET` | `/api/instances/{id}` | 单个实例摘要 |
| `GET` | `/api/workspaces` | 跨实例工作区列表（含所属实例与成员数） |
| `GET` | `/api/members` | 跨实例工作区成员列表（成员行 `id`、`user_id`、角色、名称、邮箱） |
| `GET` | `/api/search` | 跨实例全局搜索（任务编号/标题、成员姓名/邮箱、工作区名称/slug，按类型分组） |
| `GET` | `/api/tasks` | 跨实例任务列表，支持筛选、facets 与分页 |
| `GET` | `/api/tasks/export` | 按任务页筛选条件导出全部匹配任务为 CSV（带 UTF-8 BOM、日期文件名） |
| `GET` | `/api/issues` | `/api/tasks` 的别名 |
| `GET` | `/api/autopilots` | autopilot 定义与最近运行摘要 |
| `GET` | `/api/autopilot-runs` | 跨实例 autopilot 运行记录 |
| `GET` | `/api/autopilot-runs/export` | 按 autopilot 与时间范围导出全部匹配运行记录为 CSV |
| `GET` | `/api/autopilots/{id}/runs` | 单个 autopilot 的运行记录 |
| `GET` | `/api/runtimes` | agent 运行时列表（在线状态、绑定 agent） |
| `GET` | `/api/agents` | 活跃 agent 列表 |
| `GET` | `/api/anomalies` | 活跃异常列表 |
| `GET` | `/api/alerts` | 告警事件与各渠道投递记录（含渠道配置状态） |
| `GET` | `/api/alert-incidents` | 当前/历史告警 incident 状态（活跃、已恢复） |
| `POST` | `/api/alerts/test` | 发送测试通知（非 demo 模式；可指定渠道） |
| `GET` | `/api/alert-settings` | 各实例告警开关的生效状态（含是否被环境变量关闭）与 `env_disabled` 名单 |
| `PUT` | `/api/alert-settings/{instanceId}` | 切换实例告警开关，请求体 `{"enabled":bool}`（路径可填实例 ID 或名称；demo 模式 403） |
| `GET` | `/api/accounts` | 跨实例全站账号列表（直连各实例 PG；支持筛选/分页） |

实例状态取值：`ok`（轮询成功）、`error`（数据库/API 检查失败）、`unsupported`（schema 版本不在支持范围，不参与聚合且不返回缓存数据/异常）、`pending`（尚未完成首次轮询）。

通用查询参数：`limit`（默认任务/运行 50、其余 200，上限 500）、`offset`、`instance_id(s)`、`workspace_id(s)`、`q`，以及按资源的 `status(es)`、`priority(ies)`、`assignee_type(s)`、`assignee_id(s)`、`autopilot_id(s)`、`provider(s)`、`type(s)`、`severity(ies)`、`subject_type(s)`，运行记录另支持 `from` / `to`（RFC3339，左闭右开，按 `triggered_at`，缺失时用 `created_at`）。无效查询参数返回 `400 invalid_query` 与 `error.fields`。

列表响应统一包含 `refreshed_at`、`total`、`limit`、`offset` 与资源数组（空数组为 `[]`），任务列表额外返回 `facets`（`by_instance` / `by_status` / `by_priority`）。

M5 搜索与导出接口（均只读，非 demo 模式需登录，demo 模式按读接口放行）：

- `GET /api/search?q=<关键词>&limit=20`：同时匹配全部已轮询受支持实例的任务（`identifier` / `title`）、成员（`name` / `email`）与工作区（`name` / `slug`），返回 `tasks` / `members` / `workspaces` 三组、`counts`（截断前的总数）和 `limit`（默认 20、上限 50）；任务编号精确匹配优先排序。
- `GET /api/tasks/export`：复用 `/api/tasks` 的筛选（含 `assignee_id(s)`），忽略 `limit`/`offset`，导出全部匹配任务；CSV 列与任务页一致（`任务 / 工作区 / 实例 / 负责人 / 状态 / 更新时间`），文件名 `tasks-YYYY-MM-DD.csv`。
- `GET /api/autopilot-runs/export`：支持 `autopilot_id(s)`、`from`/`to`（左闭右开 RFC3339，按开始时间）及 `/api/autopilot-runs` 的其余筛选，忽略分页导出全部匹配记录；CSV 列与运行记录页一致（`运行 ID / Autopilot 名称 / 触发方式 / 状态 / 开始时间 / 耗时 / 失败原因`），文件名 `autopilot-runs-YYYY-MM-DD.csv`。
- 两个导出接口均返回 `text/csv; charset=utf-8`、`Content-Disposition: attachment`，正文以 UTF-8 BOM 开头并使用 CRLF；支持 `tz=<IANA 时区>` 将单元格时间与文件名日期转换为本地时间（缺省使用服务端本地时区，前端应传浏览器时区）。完整列值、筛选语义与错误契约见 `backend/README.md`。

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
- `GET /api/audit-logs` 查询审计日志（`action`/`instance_id`/`workspace_id`/`outcome`/`request_id`/`limit`/`offset`，倒序分页）；审计表只允许追加与 `pending→终态` 更新，SQLite 触发器仅允许保留期清理事务删除超期行并禁止修改终态。
- 审计日志保留：默认保留 90 天（`HUB_AUDIT_RETENTION_DAYS`），启动时与之后每 `HUB_AUDIT_CLEANUP_INTERVAL`（默认 24h）清理一次 `started_at` 早于 `now - 保留期` 的行，90 天内记录不受影响；清理本身不写审计行。最近一次清理结果在启动日志中输出，并可通过 `GET /api/audit-logs/retention` 查询（`retention_days`、`retention_seconds`、`cleanup_interval_seconds`、`last_run_at`、`last_cutoff`、`last_deleted`、`last_duration_ms`、`last_error`、`next_run_at`，结果持久化在 SQLite，重启后仍可查）。
- 上游 `400/401/403/404/409/429/503/5xx/超时` 均映射为稳定 Hub 错误码（如 `upstream_invalid_request`、`upstream_unauthorized`、`upstream_forbidden`、`member_not_found`、`workspace_subscription_active`、`workspace_delete_qoder_pending`、`upstream_quota_exceeded`、`upstream_route_not_found`、`upstream_timeout` 等）；完整接口契约与错误码见 `backend/README.md`。

### 告警通知（M4）

每轮轮询后，Hub 将全部实例当前活跃异常（`autopilot_run_failed`、`runtime_offline`、`task_stale`）与 SQLite 中的 incident 状态做幂等对账：新出现或恢复后再次出现的异常生成一条 `triggered` 事件，并通过已配置渠道（side chat + 邮件）各投递一条通知；异常消失时 incident 标记为已恢复，不发送恢复通知。同一 fingerprint 持续存在时不会重复通知。`task_stale` 判定条件为 `in_progress` / `blocked` 且距上次更新超过 `HUB_STALE_TASK_THRESHOLD`（默认 24h）。

- **side chat**：复用已配置的 `HUB_ALERT_SIDE_CHAT_SESSION_ID`，未配置时首次发送通过 `POST /api/chat/sessions` 创建一个 chat session 并把 session id 缓存到 Hub SQLite；之后通过 `POST /api/chat/sessions/{id}/messages` 发送告警文本（出现在 Multica 聊天/侧栏会话中）。缓存的 session 被删除/归档时自动重建一次。**配置的 agent 必须在 Multica 绑定 runtime**，否则 Multica 返回 `409 agent_runtime_required`，投递失败并重试。
- **邮件**：Resend HTTP API（`HUB_ALERT_RESEND_API_KEY`，优先）或 SMTP（`HUB_ALERT_SMTP_HOST`，支持 `starttls` / `tls` / `none`），收件人 `HUB_ALERT_EMAIL_TO` 逗号分隔；正文为纯文本，包含实例、异常类型、标题、详情、元数据与 Hub 链接（若配置了 `HUB_PUBLIC_URL`）。
- **重试**：每条渠道投递独立持久化（`alert_deliveries`），失败按指数退避重试（`10s` 起，上限 `5m`），最多 `HUB_ALERT_MAX_ATTEMPTS` 次后标记 `failed`；重试状态跨进程重启保留。通知文本不包含 PAT、DB 密码等密钥。
- **测试入口**：`POST /api/alerts/test`（非 demo 模式；demo 下 `403 alerts_test_disabled_in_demo_mode`）同步向指定 `channels`（缺省为所有已配置渠道）发送测试事件，返回 `{"ok":bool,"event":{…},"results":[{channel,status,error?}]}`；无已配置渠道返回 `409 alert_channels_not_configured`。`GET /api/alerts` 返回的 `channels` 字段展示 `side_chat` / `email` 是否配置、邮件服务商与收件人数（不含密钥）。
- **按实例开关**：告警开关默认开启。关闭的实例不产生新事件、不投递（已排队的 pending 投递标记 `skipped`），不计入活跃 incident；关闭时已有的活跃 incident 立即标记为 resolved，不发送恢复通知。可通过 `PUT /api/alert-settings/{instanceId}`（请求体 `{"enabled":false}`，路径支持实例 ID 或名称，即时生效；重新开启会触发一次即时轮询）或环境变量 `HUB_ALERT_DISABLED_INSTANCES`（启动时读取的强制关闭名单，优先于 API 开关）控制。`GET /api/alert-settings` 可查看各实例生效状态。

### 全站账号管理（P1）

Multica v0.16.0 REST API 没有 `/api/users`，因此账号列表与软删除直连各受管实例的 PostgreSQL（复用已保存的实例 DB 凭据，版本门控不支持的实例跳过并出现在 `instance_errors`）。

- `GET /api/accounts`：跨实例合并账号列表，返回 `{"accounts":[…],"total":N,"limit":L,"offset":O,"instance_errors":[…]}`。支持 `instance_id(s)`、`workspace_id(s)`、`role(s)`（`owner|admin|member|guest`）、`status(es)`（`active|deleted`）、`q`（匹配姓名/邮箱/用户 ID/工作区名）与 `limit`/`offset`（默认 50、上限 500）。账号字段含 `id`、`instance_id`、`instance_name`、`name`、`email`、`avatar_url`、`status`、`deleted_at`、`created_at`、`updated_at`、`memberships`（每项含成员行 `member_id`、`workspace_id`、`workspace_name`、`role`、`created_at`）。`instance_errors` 使用稳定错误码（`version_not_supported`、`instance_unavailable`、`instance_credentials_invalid`、`instance_db_timeout`、`instance_db_unavailable`、`request_cancelled`），单个实例失败不影响其他实例结果。
- `DELETE /api/instances/{instanceID}/accounts/{userID}`：请求体 `{"confirm":{"action":"delete_account","user_id":"<userID>","email":"<账号邮箱>"}}`，邮箱需与当前账号邮箱大小写不敏感匹配；成功 `204`。仅软删除：事务内 `FOR UPDATE` 锁定用户行，设置 `deleted_at`，按 Multica 自身的 `TombstoneUser` 语义清空个人字段并把邮箱改为 `deleted-<id>@deleted.invalid`，同时撤销该用户的 PAT、task token、daemon token、CLI 登录码与 MCP OAuth 凭证；保留 user 行、历史内容与成员关系。修改成员角色 / 移除成员继续复用 M3 的成员写接口（使用账号 `memberships[].member_id`）。
- 安全与审计：所有删除尝试写入 `audit_log`（`action=delete_account`，`target_type=account`，`target_id=userID`，`target_name` 为确认邮箱），`pending → success|failed|unknown`；demo 模式返回 `403 management_disabled_in_demo_mode` 且不写审计、不连库；超时/取消返回 `504 instance_db_timeout` 且审计 `unknown`；错误码含 `account_not_found`（404）、`account_already_deleted`（409）、`confirmation_failed`（422）、`instance_unsupported`（409）、`instance_credentials_invalid`（409）、`instance_db_unavailable`（503）。`GET /api/audit-logs?action=delete_account` 可查询。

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

后端测试覆盖实例注册表与凭据加密、版本门控、轮询与异常检测、只读查询 API 聚合/筛选/分页/脱敏、M3 管理写代理与审计日志（写请求不重试、上游错误体解析与映射、二次确认、demo 模式拒绝、登录校验、审计不可变/分页过滤、超时与断连 unknown 态、幂等键并发去重、敏感信息不落库/不出响应）、M4 告警（incident 幂等对账/恢复、投递重试退避与失败终态、side chat 会话复用/重建与错误提示、Resend/SMTP 请求与脱敏、测试发送接口与 demo 拒绝）、P1 账号管理（跨实例合并/筛选/分页/实例错误隔离、软删确认与错误映射、审计与 demo 拒绝）、M6 安全加固（按 IP 连续失败锁定/剩余时间/demo 跳过/重启持久化/受信代理与伪造 XFF/IPv6 /64/管理员白名单/并发失败，审计保留期清理/边界保留/不写审计/状态持久化/触发器迁移/定时清理），以及配置加载、健康检查、JSON 404、静态文件缓存策略、SPA 回退、路径穿越防护与错误方法拒绝。

## 部署注意事项

- Hub 需要持久化卷保存 SQLite 数据库与 master key（Compose 默认 `/data` + `hub-data` 卷）；`HUB_ENCRYPTION_KEY` 未显式配置时会自动生成 `master.key`，请与数据库一同备份。
- 对受管 Multica 实例的业务写操作仅限 M3 管理代理四类接口（非 demo 模式 + 登录 + 后端二次确认）；查询与 schema 版本检测保持只读，版本不支持的实例不会进入聚合结果。
- 若显式配置 `HUB_ENCRYPTION_KEY`，部署时保持稳定；更换密钥会导致已存凭据无法解密。
- 前端为 SPA，后端对非 `/api/*` 的 GET/HEAD 请求回退到 `index.html`；缺失的静态资源直接返回 404。
- 健康检查使用 `/api/health`，Compose 默认每 15 秒检查一次。
- atelier 部署配置（`deploy/atelier/docker-compose.yml`）现已设置 `HUB_DEMO_MODE: "false"`（demo 模式还需 `HUB_ALLOW_DEMO_MODE=true` 才生效，M3 写接口在 demo 模式下会被 403 拒绝）；部署前请在 atelier 的 `/data/docker/multica-hub/.env` 配置 `HUB_AUTH_TOKEN`（或读取 `<HUB_DATA_DIR>/auth-token` 中自动生成的 token）以登录。
- M4 告警需要在 `.env` 配置 side chat 与/或邮件渠道后才会投递；两侧均未配置时服务正常运行但不发送通知（`GET /api/alerts` 的 `channels` 可确认）。side chat 使用的 Multica agent 必须绑定 runtime；邮件密钥只放在 `.env`，不要提交到仓库或写入评论。
