# Multica Hub Backend

Go backend for Multica Hub. It provides the **instance registry** (register and
manage multiple self-hosted Multica instances, with API address, owner PAT,
database connection, and Multica version), the 60-second polling cache with
anomaly detection, the **read-only dashboard query API (M1-5)**, the
**management write proxy + audit log (M3)**, **alerting (M4)**,
**site-wide account management (P1)**, **global search and CSV export (M5)**,
and **M6 security hardening** (per-IP login failure lockout and 90-day audit
log retention).

## Security model

- `owner_pat` and `db_password` are **write-only** over the HTTP API. Every API
  response uses a sanitized `View` that only exposes `has_owner_pat` and
  `has_db_password`; plaintext secrets are never returned to the frontend.
- Secrets are encrypted before they reach SQLite with **AES-256-GCM**
  (`v1:` + base64url(nonce || ciphertext)).
- Each ciphertext is bound with Additional Authenticated Data (AAD) to its
  instance id and field name (`multica-hub:instance:<id>:owner_pat` /
  `:db_password`), so ciphertext cannot be swapped between records or fields.
- A random 96-bit nonce is generated for every encryption, so re-encrypting the
  same value produces different ciphertexts.
- Request bodies and `Authorization` headers are never logged. Validation
  errors never echo submitted values.
- Master key resolution order:
  1. `HUB_ENCRYPTION_KEY` — 32-byte key encoded as hex or base64 (recommended
     for production/deployments; inject from a secret store).
  2. `HUB_ENCRYPTION_KEY_FILE` (default `<HUB_DATA_DIR>/master.key`) — loaded
     if present, otherwise generated as a `0600` file on first start.

  Losing the master key makes stored PATs and DB passwords unrecoverable; back
  it up together with the database or keep it in an external secret store.

## Configuration

| Env var | Default | Description |
| --- | --- | --- |
| `HUB_ADDR` | `0.0.0.0:8080` | Listen address (binds all interfaces for local testing) |
| `HUB_DATA_DIR` | `./data` | Data directory |
| `HUB_DB_PATH` | `<HUB_DATA_DIR>/multica-hub.db` | Hub SQLite database path |
| `HUB_ENCRYPTION_KEY` | (empty) | 32-byte master key (hex or base64); takes precedence over key file |
| `HUB_ENCRYPTION_KEY_FILE` | `<HUB_DATA_DIR>/master.key` | Master key file path |
| `HUB_CORS_ORIGINS` | (empty) | Comma-separated allowed origins (or `*`); empty allows same-origin only and emits no `Access-Control-Allow-Origin` |
| `HUB_STATIC_DIR` | (empty) | Built frontend directory served with SPA fallback when set |
| `HUB_DEMO_MODE` | `false` | Demo mode request; only effective when `HUB_ALLOW_DEMO_MODE=true`, otherwise the server runs in login mode and logs a warning |
| `HUB_ALLOW_DEMO_MODE` | `false` | Second explicit switch required for demo mode; when both are true login is skipped for all routes and management write routes are hard-rejected with `403` |
| `HUB_AUTH_TOKEN` | (empty) | Fixed login token; empty generates `<HUB_DATA_DIR>/auth-token` (0600) on first start |
| `HUB_AUTH_LOCKOUT_MAX_FAILURES` | `5` | Consecutive failed logins from one client IP before that IP is locked (positive int; login mode only) |
| `HUB_AUTH_LOCKOUT_DURATION` | `15m` | Login lockout duration (positive Go duration) |
| `HUB_AUTH_LOCKOUT_WINDOW` | `15m` | Idle window after which consecutive failures reset to zero (positive Go duration) |
| `HUB_TRUSTED_PROXIES` | (empty) | Comma-separated proxy IPs/CIDRs; `X-Forwarded-For` is trusted only from these peers (right-to-left untrusted lookup) |
| `HUB_AUTH_LOCKOUT_ALLOWLIST` | (empty) | Comma-separated admin IPs/CIDRs exempt from login failure counting and lockout |
| `HUB_AUDIT_RETENTION_DAYS` | `90` | Audit log retention in days (positive int); older rows are purged |
| `HUB_AUDIT_CLEANUP_INTERVAL` | `24h` | Audit retention cleanup interval (positive Go duration); cleanup also runs once at startup |
| `HUB_POLL_INTERVAL` | `60s` | Dashboard snapshot polling interval (positive Go duration) |
| `HUB_REQUEST_TIMEOUT` | `15s` | Upstream Multica API/DB request timeout (positive Go duration) |
| `HUB_STALE_TASK_THRESHOLD` | `24h` | `in_progress`/`blocked` tasks untouched longer than this are reported as `task_stale` |
| `HUB_PUBLIC_URL` | (empty) | Optional Hub URL included in alert notifications |
| `HUB_ALERT_SIDE_CHAT_INSTANCE_ID` | (empty) | Hub instance used for side-chat alerts (requires workspace + agent id) |
| `HUB_ALERT_SIDE_CHAT_WORKSPACE_ID` | (empty) | Multica workspace that hosts the alert chat session |
| `HUB_ALERT_SIDE_CHAT_AGENT_ID` | (empty) | Multica agent for the chat session; must be bound to a runtime |
| `HUB_ALERT_SIDE_CHAT_SESSION_ID` | (empty) | Optional pinned chat session id; auto-created and cached when empty |
| `HUB_ALERT_SIDE_CHAT_TITLE` | `Multica Hub 告警` | Title used when auto-creating a chat session |
| `HUB_ALERT_EMAIL_TO` | (empty) | Comma-separated recipients; enables the email channel |
| `HUB_ALERT_EMAIL_FROM` | (empty) | Sender address (required when `HUB_ALERT_EMAIL_TO` is set) |
| `HUB_ALERT_EMAIL_SUBJECT_PREFIX` | `[Multica Hub]` | Alert email subject prefix |
| `HUB_ALERT_RESEND_API_KEY` | (empty) | Resend API key; takes precedence over SMTP |
| `HUB_ALERT_RESEND_BASE_URL` | `https://api.resend.com` | Resend API base URL override |
| `HUB_ALERT_SMTP_HOST` | (empty) | SMTP host used when no Resend key is configured |
| `HUB_ALERT_SMTP_PORT` | `587` | SMTP port |
| `HUB_ALERT_SMTP_USERNAME` | (empty) | Optional SMTP username |
| `HUB_ALERT_SMTP_PASSWORD` | (empty) | Optional SMTP password |
| `HUB_ALERT_SMTP_TLS` | `starttls` | `starttls`, `tls`, or `none` |
| `HUB_ALERT_MAX_ATTEMPTS` | `5` | Maximum delivery attempts per channel before `failed` |
| `HUB_ALERT_DISABLED_INSTANCES` | (empty) | Comma-separated instance IDs or names (case-insensitive) whose alerts are force-disabled; read at startup |

## Run

```bash
cd backend
go run ./cmd/server

# with an explicit key (example, do not commit real keys)
HUB_ENCRYPTION_KEY=$(openssl rand -hex 32) go run ./cmd/server
```

Health check: `GET /api/health` → `{"status":"ok","service":"multica-hub"}` (no commit/version fingerprint). `GET /api/version` returns `{"version":"<VERSION>"}` and requires login outside demo mode.

All responses carry `X-Content-Type-Options: nosniff`, `X-Frame-Options: DENY`, `Referrer-Policy: strict-origin-when-cross-origin` and a SPA-compatible `Content-Security-Policy`; HTTPS requests additionally receive `Strict-Transport-Security`.

Instance `api_url` values and every outbound Multica API request (custom `DialContext`, preventing DNS rebinding) reject loopback, RFC1918 private, link-local/metadata (`169.254.169.254`), unspecified, multicast and reserved addresses. Tailscale CGNAT `100.64.0.0/10` is explicitly allowed. Hub SQLite database and `-wal`/`-shm` files are kept at mode `0600`.

## Authentication

In non-demo mode (`HUB_DEMO_MODE=false`, the default), every `/api/*` endpoint
except `/api/health` and `POST /api/auth/login` requires a valid session cookie
and otherwise returns `401 {"error":{"code":"unauthorized",...}}`. Static files
and SPA routes remain reachable so the frontend can render its login page.

| Method | Path | Description |
| --- | --- | --- |
| `POST` | `/api/auth/login` | Body `{"token":"..."}`; sets `hub_session` (HttpOnly, SameSite=Lax, 30 days) or returns `401 invalid_token` |
| `POST` | `/api/auth/logout` | Deletes the server-side session and expires the cookie |
| `GET` | `/api/auth/status` | `200 {"authenticated":true,"demo_mode":false}` when logged in; `200 {"authenticated":true,"demo_mode":true}` in demo mode |

- Token comparison is constant-time. When `HUB_AUTH_TOKEN` is unset, a random
  32-byte token is generated on first start, persisted to
  `<HUB_DATA_DIR>/auth-token` with mode `0600`, reused on restart, and logged
  once on the startup that generated it.
- Sessions are stored in memory with a 30-day expiry, so a restart logs users
  out.
- The cookie gets `Secure` only for HTTPS requests (`X-Forwarded-Proto: https`
  or direct TLS), keeping plain HTTP Tailscale access working.
- Login failure lockout (login mode only; demo mode skips login and lockout):
  five consecutive failed logins from one client IP lock that IP for 15
  minutes. Failure counts and lock deadlines are persisted in the Hub SQLite
  `login_lockouts` table so restarts keep the lock; a successful login clears
  the counter. While locked, every login attempt (including the correct token)
  returns `429` with `Retry-After` (remaining seconds) and:

  ```json
  {
    "error": {
      "code": "login_locked",
      "message": "登录失败次数过多，请在 14 分 59 秒后重试",
      "fields": {
        "retry_after_seconds": "899",
        "locked_until": "2026-12-17T10:15:00Z"
      }
    }
  }
  ```

  After the lock expires the counter starts from zero again. Failures older
  than `HUB_AUTH_LOCKOUT_WINDOW` (default 15m) also reset the counter.
- Lockout is keyed per client IP (not per token) so one source cannot lock the
  administrator out. The connection peer is authoritative unless it is listed
  in `HUB_TRUSTED_PROXIES`; then `X-Forwarded-For` is walked right-to-left to
  the first untrusted address, so spoofed leftmost entries cannot rotate the
  key and clients behind one reverse proxy remain independent. IPv6 addresses
  are bucketed by `/64` so privacy-address rotation does not bypass the lock.
  `HUB_AUTH_LOCKOUT_ALLOWLIST` explicitly exempts break-glass admin IPs, and
  already-authenticated sessions stay valid while an IP is locked.
- Failed logins and lock triggers are written to the audit log as
  `action=login_failed` and `action=login_locked` (filterable via
  `GET /api/audit-logs?action=...`). Entries record only client IP, time,
  user agent, outcome and error code; the attempted token is never recorded.

## Instance registry REST API

Instance `api_url` registration and updates reject hosts that resolve to
loopback, RFC1918 private, link-local (including `169.254.169.254`),
unspecified, multicast or reserved addresses. Tailscale CGNAT
`100.64.0.0/10` is allowed. The same policy runs on every outbound request
through a guarded `DialContext`, so DNS rebinding cannot reach internal
addresses after registration. The error response never echoes resolved IPs.

Base path: `/api/instances`.

### Data shapes

Instance view (never contains secrets):

```json
{
  "id": "7d0f0f2a-6a9a-4f3e-9c0e-3f3d2f0f8d1a",
  "name": "atelier-demo",
  "api_url": "http://100.79.24.69:8080",
  "db_host": "127.0.0.1",
  "db_port": 5432,
  "db_name": "multica",
  "db_user": "multica",
  "db_sslmode": "disable",
  "version": "v0.16.0",
  "has_owner_pat": true,
  "has_db_password": true,
  "created_at": "2026-12-16T03:00:00Z",
  "updated_at": "2026-12-16T03:00:00Z"
}
```

Error envelope:

```json
{
  "error": {
    "code": "validation_failed",
    "message": "request validation failed",
    "fields": {"api_url": "must use http or https"}
  }
}
```

### Endpoints

| Method | Path | Description | Success |
| --- | --- | --- | --- |
| `GET` | `/api/instances` | List instances | `200 {"instances":[...],"total":N}` |
| `POST` | `/api/instances` | Register an instance | `201` view + `Location` header |
| `GET` | `/api/instances/{id}` | Get one instance | `200` view |
| `PUT` / `PATCH` | `/api/instances/{id}` | Partial update | `200` view |
| `DELETE` | `/api/instances/{id}` | Remove an instance | `204` |

### Create request (`POST /api/instances`)

```json
{
  "name": "atelier-demo",
  "api_url": "http://100.79.24.69:8080",
  "owner_pat": "mca_pat_...",
  "db_host": "127.0.0.1",
  "db_port": 5432,
  "db_name": "multica",
  "db_user": "multica",
  "db_password": "secret",
  "db_sslmode": "disable",
  "version": "v0.16.0"
}
```

Required: `name` (unique, ≤100 chars), `api_url` (http/https, no credentials,
query, or fragment), `owner_pat`, `db_host`, `db_name`, `db_user`.
Optional: `db_port` (default `5432`), `db_sslmode` (`disable|allow|prefer|require|verify-ca|verify-full`,
default `prefer`), `db_password`, `version` (≤64 chars). Unknown JSON fields are rejected.

### Update semantics (`PUT`/`PATCH /api/instances/{id}`)

All fields are optional; omitted fields keep their stored values.

- `owner_pat` / `db_password`: omitted, `null`, or `""` **preserves** the stored
  secret (so editing metadata from a form that leaves secret inputs blank will
  not wipe credentials). A non-empty value rotates the secret.
- `db_port: 0` resolves to the default `5432`.
- `name` uniqueness is enforced with `409 instance_name_conflict`.

### Error codes

| HTTP | `error.code` | When |
| --- | --- | --- |
| `400` | `invalid_json` | Malformed JSON, empty body, unknown field, trailing data |
| `404` | `instance_not_found` | Unknown instance id |
| `409` | `instance_name_conflict` | Duplicate instance name |
| `413` | `payload_too_large` | Request body > 1 MiB |
| `422` | `validation_failed` | Field validation errors (`error.fields`) |
| `500` | `internal_error` | Unexpected server error |

### Example

```bash
curl -sS -X POST http://localhost:8080/api/instances \
  -H 'Content-Type: application/json' \
  -d '{
    "name":"atelier-demo",
    "api_url":"http://100.79.24.69:8080",
    "owner_pat":"mca_pat_example",
    "db_host":"127.0.0.1",
    "db_name":"multica",
    "db_user":"multica",
    "db_password":"example",
    "version":"v0.16.0"
  }'

curl -sS http://localhost:8080/api/instances
curl -sS -X PATCH http://localhost:8080/api/instances/<id> \
  -H 'Content-Type: application/json' -d '{"version":"v0.16.1"}'
curl -sS -X DELETE http://localhost:8080/api/instances/<id>
```

## Read-only dashboard query API (M1-5)

All dashboard data is served from the poller's in-memory snapshot cache, which
is refreshed every `HUB_POLL_INTERVAL` (default 60s). The query endpoints are
GET-only and never write to a managed Multica instance; the only write paths
are the explicit management proxy endpoints below.

Before an instance is polled, the version gate checks its
`schema_migrations` fingerprint against supported releases (`v0.16.0` at the
time of writing). An unsupported instance is reported as `status: "unsupported"`
and its cached data and anomalies are excluded from aggregates and lists. A
failed DB/API check is `status: "error"`; an instance with no completed poll
yet is `status: "pending"`; a healthy polled instance is `status: "ok"`.

### Endpoints

| Method | Path | Description |
| --- | --- | --- |
| `GET` | `/api/overview` | Dashboard KPI, task status distribution, active anomalies, recent tasks, and per-instance summaries |
| `GET` | `/api/instances` | Instance list with live status, KPI counts, version gate result, and last sync timestamps |
| `GET` | `/api/instances/{id}` | One enhanced instance summary |
| `GET` | `/api/workspaces` | Workspaces across instances with instance identity and member counts |
| `GET` | `/api/members` | Workspace memberships across instances (member row `id`, `user_id`, role, profile) |
| `GET` | `/api/search` | Global grouped search across tasks, members, and workspaces |
| `GET` | `/api/tasks` | Tasks/issues across instances with filters, facets, and pagination |
| `GET` | `/api/tasks/export` | Export all filtered tasks as a UTF-8 CSV download |
| `GET` | `/api/issues` | Alias of `/api/tasks` |
| `GET` | `/api/autopilots` | Autopilot definitions with latest-run summary |
| `GET` | `/api/autopilot-runs` | Autopilot run records across instances |
| `GET` | `/api/autopilot-runs/export` | Export all filtered autopilot runs as a UTF-8 CSV download |
| `GET` | `/api/autopilots/{id}/runs` | Run records for one autopilot |
| `GET` | `/api/runtimes` | Agent runtimes with online state and bound agent names |
| `GET` | `/api/agents` | Active agents across instances |
| `GET` | `/api/anomalies` | Active anomalies across instances |

`GET /api/instances` and `GET /api/instances/{id}` keep all sanitized fields
from the instance registry and add `status`, `healthy`, `error`,
`version_supported`, `version_error`, `fetched_at`, `attempted_at`, `counts`,
and `active_anomalies`. Secrets remain write-only: `owner_pat` and
`db_password` are never present in any response.

### Workspaces and members

`GET /api/workspaces` returns cached workspaces served from the poller snapshot:

| Field | Description |
| --- | --- |
| `id` | Workspace id |
| `instance_id`, `instance_name` | Owning Hub instance |
| `name`, `slug`, `description`, `issue_prefix` | Workspace metadata (optional fields omitted when empty) |
| `member_count` | Number of member rows in the cached snapshot for this workspace |
| `created_at`, `updated_at` | Upstream timestamps |

`GET /api/members` returns cached workspace memberships:

| Field | Description |
| --- | --- |
| `id` | Member row id (the value required as `memberId` by the M3 write proxy, not `user_id`) |
| `user_id` | Underlying user id |
| `role` | `owner \| admin \| member \| guest` (as reported by the instance) |
| `name`, `email` | Member profile fields (optional when absent) |
| `workspace_id`, `workspace_name` | Owning workspace |
| `instance_id`, `instance_name` | Owning Hub instance |
| `created_at` | Membership creation time |

Both endpoints use the same `limit` / `offset` pagination and envelope
(`refreshed_at`, `total`, `limit`, `offset`, array) as other list endpoints.
Unsupported instances and instances without a completed snapshot contribute no
rows; filtered or empty results are returned as `[]` with `total: 0`, never
`null`.

### Common query parameters

All list endpoints accept:

- `limit` (non-negative integer, default 50 for tasks/runs and 200 for other
  lists, capped at 500; `0` selects the default)
- `offset` (non-negative integer, default 0)
- `instance_id` / `instance_ids` (repeatable or comma-separated)
- `q` (case-insensitive substring search over resource-specific text fields)

Resource-specific filters:

| Endpoint | Additional parameters |
| --- | --- |
| `/api/instances` | `status` (`ok\|error\|unsupported\|pending`, repeatable/comma-separated); `q` matches name, API URL, version, id |
| `/api/workspaces` | `workspace_id` / `workspace_ids`; `q` matches name, slug, description, issue prefix, id, instance name |
| `/api/members` | `workspace_id` / `workspace_ids`; `q` matches name, email, role, user id, member row id, workspace name, instance name |
| `/api/tasks` | `status` / `statuses`, `priority` / `priorities`, `assignee_type` / `assignee_types`, `assignee_id` / `assignee_ids`, `workspace_id` / `workspace_ids` |
| `/api/autopilots` | `status`, `assignee_type` / `assignee_types`, `workspace_id` / `workspace_ids` |
| `/api/autopilot-runs` | `status`, `autopilot_id` / `autopilot_ids`, `workspace_id` / `workspace_ids`, `from` / `to` (RFC3339, half-open range over `triggered_at`, falling back to `created_at`) |
| `/api/runtimes` | `status`, `provider` / `providers`, `workspace_id` / `workspace_ids` |
| `/api/agents` | `status`, `workspace_id` / `workspace_ids` |
| `/api/anomalies` | `workspace_id` / `workspace_ids`, `type` / `types`, `severity` / `severities`, `subject_type` / `subject_types` |

Invalid `limit` or `offset` returns `400 invalid_query` with `error.fields`.

### Response shapes

List endpoints return `refreshed_at` (start of the last completed poll cycle),
`total` (count before pagination), `limit`, `offset`, the resource array, and
facets where applicable. Empty arrays are returned as `[]`, never `null`.

- **Overview KPI**: `kpi` contains instance totals (`instances`,
  `online_instances`, `error_instances`, `unsupported_instances`,
  `pending_instances`), entity counts (`workspaces`, `members`, `agents`),
  issue counts (`issues`, `todo_issues`, `in_progress_issues`,
  `in_review_issues`, `blocked_issues`, `done_issues`, `cancelled_issues`),
  autopilot counts (`autopilots`, `autopilot_runs`,
  `failed_autopilot_runs`), runtime counts (`runtimes`, `online_runtimes`,
  `offline_runtimes`), and anomaly counts (`anomalies`, `error_anomalies`,
  `warning_anomalies`).
- **Task status distribution**: `overview.issues_by_status` always includes
  `todo`, `in_progress`, `in_review`, `blocked`, `done`, and `cancelled` with
  zero defaults, plus any additional instance status keys observed. Task
  `status` values are the Multica workspace status keys, matched
  case-insensitively by the API filters.
- **Recent tasks**: `overview.recent_issues` contains up to the 10 most
  recently updated tasks (already sorted newest first).
- **Task facets**: `facets.by_instance`, `facets.by_status`, and
  `facets.by_priority` are computed after instance/workspace/assignee/search
  filters and before status/priority filters, so status pills can show all
  available counts while filtering the table.
- **Autopilot runs**: include `duration_ms` when both `triggered_at` and
  `completed_at` are present, and `failed: true` when status is `failed`.
- **Runtimes**: include `agent_count` and `agent_names`; `online` is true when
  status is `online`.
- **Anomalies**: active anomalies returned by the poller; `type` is one of
  `autopilot_run_failed`, `runtime_offline`, `task_stale`; `severity` is
  `error` or `warning`. In-progress/blocked tasks not updated for 24 hours are
  flagged `task_stale`.

Example:

```bash
curl -sS 'http://localhost:8080/api/overview'
curl -sS 'http://localhost:8080/api/instances?status=ok'
curl -sS 'http://localhost:8080/api/tasks?status=in_progress&limit=20&offset=0'
curl -sS 'http://localhost:8080/api/autopilot-runs?status=failed&limit=20'
curl -sS 'http://localhost:8080/api/runtimes?status=online'
curl -sS 'http://localhost:8080/api/anomalies?severity=error'
```

Query error codes:

| HTTP | `error.code` | When |
| --- | --- | --- |
| `400` | `invalid_query` | Invalid query parameter such as `limit`/`offset`/`q`/`tz`/`from`/`to` (`error.fields` names the parameter) |
| `404` | `instance_not_found` | Unknown instance id on `/api/instances/{id}` |
| `404` | `not_found` | Unknown `/api/*` path (JSON envelope even when static files are served) |
| `405` | `method_not_allowed` | Non-GET/HEAD request to a static fallback path |
| `500` | `internal_error` | Registry/cache read failure (details are logged, not returned) |

When `HUB_STATIC_DIR` is set, non-API GET requests serve files from that
directory and fall back to `index.html` for client-side routes.

## Search and CSV export API (M5)

M5 adds read-only global search and streaming CSV exports. These endpoints
only read the poller's in-memory snapshot cache and never write to a managed
Multica instance. They are ordinary `GET /api/*` routes: non-demo mode requires
the existing session cookie, while demo mode allows them as read endpoints
without enabling any write route. Non-GET methods return `405`.

### Global search

`GET /api/search?q=<keyword>&limit=20`

- `q` is required, trimmed, and limited to 200 characters.
- Matching is case-insensitive substring matching within each resource type:
  - `tasks`: `identifier` and `title`
  - `members`: `name` and `email`
  - `workspaces`: `name` and `slug`
- Searches every registered instance that has a supported, completed snapshot;
  unsupported/error/pending instances contribute no rows.
- `limit` defaults to `20` and is capped at `50` per result group; `0` selects
  the default. It does not affect `counts`.
- Exact identifier matches rank before identifier prefix/substring and title
  matches. Exact member name/email and workspace name/slug matches rank first
  within their groups. Remaining ties preserve the dataset ordering.

Response shape:

```json
{
  "query": "BLUE-340",
  "refreshed_at": "2026-12-17T04:00:00Z",
  "tasks": [],
  "members": [],
  "workspaces": [],
  "counts": {
    "tasks": 1,
    "members": 0,
    "workspaces": 0,
    "total": 1
  },
  "limit": 20
}
```

- `tasks` items use the same `Issue` shape as `/api/tasks` (including
  `instance_id`, `instance_name`, `workspace_id`, `workspace_name`, `id`,
  `identifier`, `title`, `status`, and assignee fields).
- `members` items use the same `Member` shape as `/api/members` (including
  `instance_id`, `instance_name`, `workspace_id`, `workspace_name`, `name`,
  `email`, and `user_id`).
- `workspaces` items use the same `Workspace` shape as `/api/workspaces`
  (including `instance_id`, `instance_name`, `id`, `name`, and `slug`).
- `counts` always reports the full match counts before `limit` is applied.
  Arrays are always `[]` when empty.
- Missing/blank `q` or invalid `limit` returns `400 invalid_query` with
  `error.fields`.

### CSV exports

| Method | Path | Same filters as |
| --- | --- | --- |
| `GET` | `/api/tasks/export` | `/api/tasks` |
| `GET` | `/api/autopilot-runs/export` | `/api/autopilot-runs` |

Exports apply the same filters as their list endpoints but ignore `limit` and
`offset`: every matching row is streamed, with no 500-row cap or truncation.
Task exports accept `instance_id(s)`, `workspace_id(s)`, `status(es)`,
`priority(ies)`, `assignee_type(s)`, `assignee_id(s)`, and `q`. Run exports
accept `instance_id(s)`, `workspace_id(s)`, `autopilot_id(s)`, `status(es)`,
`q`, `from`, and `to`; `from` is inclusive, `to` is exclusive, both are
RFC3339 timestamps, and the range is evaluated against `triggered_at` (or
`created_at` when `triggered_at` is absent).

Both export endpoints accept an optional `tz` query parameter (IANA timezone
name, for example `Asia/Shanghai`). Timestamps in CSV cells and the date in the
download filename are rendered in that timezone; when omitted, the server's
local timezone is used. Frontends should pass the browser's IANA timezone so
users see local time. An unknown `tz`, malformed `from`/`to`, or `to <= from`
returns `400 invalid_query` with `error.fields`.

Success response headers:

- `Content-Type: text/csv; charset=utf-8`
- `Content-Disposition: attachment; filename="tasks-YYYY-MM-DD.csv"` for tasks
  and `filename="autopilot-runs-YYYY-MM-DD.csv"` for runs
- `Cache-Control: no-store`
- `X-Content-Type-Options: nosniff`

The response body starts with a UTF-8 BOM (`EF BB BF`), uses CRLF row endings,
and is encoded with Go's `encoding/csv` quoting rules.

**Task CSV columns** (aligned with the task monitoring table):

| Column | Value |
| --- | --- |
| `任务` | `标题 (编号)`; uses `id` when `identifier` is absent and omits the suffix when both are absent |
| `工作区` | `workspace_name`, falling back to `workspace_id` |
| `实例` | `instance_name` |
| `负责人` | `assignee_name`, falling back to `未知负责人` when an assignee id exists, otherwise `未指派` |
| `状态` | `待办` / `进行中` / `待评审` / `阻塞` / `已完成` / `已取消`; unknown statuses use `status_name` then `status` |
| `更新时间` | `updated_at`, falling back to `last_activity_at`, formatted `YYYY-MM-DD HH:mm` in `tz`; missing values are `—` |

**Autopilot run CSV columns** (aligned with the run table):

| Column | Value |
| --- | --- |
| `运行 ID` | `id` |
| `Autopilot 名称` | `autopilot_name`, falling back to `autopilot_id` |
| `触发方式` | `定时调度` / `手动` / `Webhook` / `API`, or the raw `source` |
| `状态` | `成功` / `已创建任务` / `运行中` / `失败` / `已跳过` / `等待中`, or the raw status |
| `开始时间` | `triggered_at`, falling back to `created_at`, formatted `YYYY-MM-DD HH:mm:ss` in `tz`; missing values are `—` |
| `耗时` | Formatted like the UI (`ms`, `s`, `m`, `h`); active runs without a duration show `进行中`, others `—` |
| `失败原因` | `failure_reason` (with `reason_code` in parentheses when different), or `接口未返回失败原因` for failed runs without one |

Examples:

```bash
curl -sS -b cookiejar 'http://localhost:8080/api/search?q=DEMO-12'
curl -sS -b cookiejar -OJ \
  'http://localhost:8080/api/tasks/export?status=in_progress&workspace_id=<workspaceID>&assignee_type=agent&assignee_id=<agentID>&tz=Asia/Shanghai'
curl -sS -b cookiejar -OJ \
  'http://localhost:8080/api/autopilot-runs/export?autopilot_id=<autopilotID>&from=2026-12-16T00:00:00%2B08:00&to=2026-12-17T00:00:00%2B08:00&tz=Asia/Shanghai'
```

## Management write proxy API (M3)

Four write operations are proxied to the managed Multica instance over its
REST API using the instance owner PAT (decrypted server-side only). The Hub
database stays read-only with respect to Multica business data; every write
attempt is recorded in the Hub's append-only `audit_log` table.

**Prerequisites and safety gates**

- `HUB_DEMO_MODE=false` is required. In demo mode all four write routes return
  `403 management_disabled_in_demo_mode` before touching the upstream or the
  audit log.
- Every write route requires an authenticated session (except in demo mode)
  via the existing auth middleware; unauthenticated requests return
  `401 unauthorized`.
- `audit_log` rows are written `pending` before the upstream call and
  finalized to `success | failed | unknown` with a context decoupled from the
  request context. A failed pending insert returns `500 audit_unavailable` and
  does not call upstream. On startup, any leftover `pending` rows from a
  previous process are marked `unknown` (`error_code=process_restarted`).
- Writes are never retried automatically. A timeout or connection interruption
  is audited as `unknown` (not `failed`), returns `504 upstream_timeout` or
  `502 upstream_unavailable` with `error.fields.outcome=unknown`, and tells the
  caller to refresh and confirm before retrying. `HUB_REQUEST_TIMEOUT` bounds
  each upstream write; `http.Server.WriteTimeout` is at least
  `max(30s, HUB_REQUEST_TIMEOUT+10s)` so the 504 and audit finalization can
  still be delivered.
- After a successful write the poller receives an immediate (coalesced,
  non-blocking) refresh trigger so the cached dashboard reflects the change
  without waiting for the next polling tick.
- `operator` is the fixed Hub subject `hub`; the audit row also records
  `client_ip` and `user_agent` (there is no per-user identity with the shared
  Hub login token). Secrets (PAT, DB password, Authorization headers) are never
  logged or audited; upstream error summaries are redacted and truncated.

### Write endpoints and confirmation contract

All routes return an `X-Request-ID` response header (UUID) which is also stored
as `audit_log.request_id`. `memberId` must be the member row id returned as
`id` by `GET /api/members?workspace_id=<workspaceID>` (not `user_id`).

| Method | Path | Request body | Success |
| --- | --- | --- | --- |
| `DELETE` | `/api/instances/{instanceID}/workspaces/{workspaceID}` | `{"confirm":{"action":"delete_workspace","workspace_id":"<workspaceID>"}}` | `204 No Content` |
| `DELETE` | `/api/instances/{instanceID}/workspaces/{workspaceID}/members/{memberID}` | `{"confirm":{"action":"remove_member","workspace_id":"<workspaceID>","member_id":"<memberID>"}}` | `204 No Content` |
| `PATCH` | `/api/instances/{instanceID}/workspaces/{workspaceID}/members/{memberID}` | `{"role":"owner\|admin\|member","confirm":{"action":"change_role","workspace_id":"<workspaceID>","member_id":"<memberID>","role":"<role>"}}` | `200 {"request_id":"…","member":{…}}` |
| `POST` | `/api/instances/{instanceID}/workspaces/{workspaceID}/autopilots/{autopilotID}/trigger` | none (optional header `Idempotency-Key`, max 255 chars; generated when absent) | `200 {"request_id":"…","idempotency_key":"…","run":{…}}` |

The `confirm` object is the backend-enforced second confirmation: it must be
present and every field must echo the target exactly. Missing or mismatched
values return `422 confirmation_failed` with `error.fields` and never call
upstream. `role` accepts only `owner`, `admin`, or `member`; `guest` is
rejected locally with `422 validation_failed` (it requires `project_ids` and is
out of M3 scope). `Idempotency-Key` is forwarded upstream so concurrent retries
with the same key deduplicate to the same run.

### Management error codes

| HTTP | `error.code` | When |
| --- | --- | --- |
| `400` | `invalid_json` | Malformed/missing JSON body or unknown field |
| `400` | `invalid_query` | Invalid audit query parameter |
| `403` | `management_disabled_in_demo_mode` | Any write route while `HUB_DEMO_MODE=true` |
| `403` | `upstream_forbidden` | Upstream returned `403` |
| `404` | `instance_not_found` | Unknown Hub instance id |
| `404` | `workspace_not_found` / `member_not_found` / `autopilot_not_found` | Upstream JSON `404` resource response (mapped from its `error` message) |
| `404` | `upstream_not_found` | Other upstream JSON `404` |
| `409` | `instance_pat_missing` | Instance has no owner PAT configured |
| `409` | `instance_credentials_invalid` | Stored PAT could not be decrypted |
| `409` | `workspace_subscription_active` | Upstream `409` with `workspace_subscription_active` / subscription message |
| `409` | `workspace_delete_qoder_pending` | Upstream `409` Qoder cleanup pending |
| `409` | `upstream_conflict` | Other upstream `409` |
| `422` | `confirmation_failed` | Missing/mismatched `confirm` payload (`error.fields` names the field) |
| `422` | `validation_failed` | Invalid path id, unsupported role, or idempotency key too long |
| `429` | `upstream_quota_exceeded` | Upstream top-level `429 {"reason_code":"quota_exceeded",…}`; `Retry-After` forwarded when present |
| `429` | `upstream_rate_limited` | Other upstream `429` |
| `500` | `audit_unavailable` | Audit pending insert failed; upstream was not called |
| `500` | `internal_error` | Unexpected server error |
| `502` | `upstream_unauthorized` | Upstream `401` (instance PAT invalid/revoked) |
| `502` | `upstream_route_not_found` | Upstream plain-text `404 page not found` (route absent, likely version mismatch) |
| `502` | `upstream_invalid_response` | Upstream `2xx` with undecodable body |
| `502` | `upstream_error` | Other upstream `5xx` / unclassified upstream status |
| `502` | `upstream_unavailable` | Transport failure (connection reset etc.); audit outcome `unknown` |
| `503` | `workspace_subscription_check_failed` | Upstream `503` subscription summary check failed |
| `503` | `upstream_service_unavailable` | Other upstream `503` |
| `504` | `upstream_timeout` | Upstream request timed out; audit outcome `unknown` |

Upstream errors include `error.fields.upstream_status` and, when present,
`error.fields.upstream_code`; unknown-outcome errors also include
`error.fields.outcome=unknown`.

### Audit log query

`GET /api/audit-logs` returns entries newest first.

| Parameter | Description |
| --- | --- |
| `action` | `delete_workspace \| remove_member \| change_role \| trigger_autopilot \| delete_account \| login_failed \| login_locked` |
| `instance_id`, `workspace_id`, `request_id` | Exact-match filters |
| `outcome` | `pending \| success \| failed \| unknown` |
| `limit` | Default 50, max 500 (`0` selects default) |
| `offset` | Default 0 |

Response: `200 {"entries":[…],"total":N,"limit":L,"offset":O}`; `entries` is
always an array. Invalid filters/pagination return `400 invalid_query` with
`error.fields`. The audit table is append-only: SQLite triggers reject updates
of terminal rows and reject every `DELETE` except inside a retention cleanup
transaction for rows older than the retention cutoff; only
`pending -> terminal` transitions are allowed. There are no mutation
endpoints for the audit log.

### Audit retention (M6)

Audit rows are kept for `HUB_AUDIT_RETENTION_DAYS` (default 90 days). Cleanup
runs synchronously at startup and then every `HUB_AUDIT_CLEANUP_INTERVAL`
(default 24h), deleting only rows with `started_at` strictly older than
`now - retention`; rows inside the retention window are untouched and audit
filtering/pagination are unchanged. Cleanup itself never writes an audit row.
Each run logs its result at startup/scheduled runs and persists the latest
result in SQLite (`audit_retention_state`), so it survives restarts.

`GET /api/audit-logs/retention` returns the latest cleanup result:

```json
{
  "retention_days": 90,
  "retention_seconds": 7776000,
  "cleanup_interval_seconds": 86400,
  "last_run_at": "2026-12-17T10:00:00Z",
  "last_cutoff": "2026-09-18T10:00:00Z",
  "last_deleted": 12,
  "last_duration_ms": 3,
  "last_error": "",
  "next_run_at": "2026-12-18T10:00:00Z"
}
```

`last_error` is empty on success; `last_run_at`/`last_cutoff` are empty only
before the first cleanup (which normally runs at startup).

## Alerting (M4)

After every completed poll cycle the poller hands all active anomalies
(`autopilot_run_failed`, `runtime_offline`, `task_stale`) to the alert service.
The service reconciles them against persisted `alert_incidents` in Hub SQLite:
new (or re-activated) fingerprints create one `triggered` event with one
pending `alert_deliveries` row per configured channel; incidents that disappear
are marked resolved without a recovery notification; repeated cycles do not
re-notify. `task_stale` uses `HUB_STALE_TASK_THRESHOLD` (default `24h`):
`in_progress`/`blocked` issues whose `updated_at` (or `last_activity_at`) is
older than the threshold.

Channels (both optional; trigger events create deliveries only for configured
channels; `skipped` appears only when a test explicitly requests an
unconfigured channel, or when a channel is disabled after the event was
created):

- `side_chat`: posts a formatted alert message into a Multica chat session
  (`POST /api/chat/sessions` + `POST /api/chat/sessions/{id}/messages`) using
  the configured instance's owner PAT. If `HUB_ALERT_SIDE_CHAT_SESSION_ID` is
  empty, Hub creates a session with `HUB_ALERT_SIDE_CHAT_TITLE` the first time
  and caches its id in `alert_settings`. A cached session that was deleted or
  archived upstream is recreated once. The configured agent **must be bound to
  a runtime** in Multica; otherwise Multica rejects the send with
  `409 agent_runtime_required` and the delivery is retried/failed with a hint.
- `email`: Resend HTTP API (`/emails`, `Authorization: Bearer <key>`) when
  `HUB_ALERT_RESEND_API_KEY` is set, otherwise SMTP (plain, STARTTLS or implicit
  TLS). Bodies are plain text and never include secrets.

Delivery retries use exponential backoff starting at `10s` (capped at `5m`)
up to `HUB_ALERT_MAX_ATTEMPTS` (default 5); final state is
`sent | failed | skipped`. Pending deliveries are persisted, so retries resume
after a restart. Alert message text includes the instance, anomaly type,
severity, title, detail, metadata and (when `HUB_PUBLIC_URL` is set) a Hub
link.

### Per-instance alert switch

Every registered instance has an alert switch that is **on by default**.
Disabled instances are filtered out before reconciliation: they create no new
events, receive no deliveries (new or already-queued pending deliveries are
marked `skipped`), and are excluded from active incidents. When an instance is
disabled, its active incidents are marked resolved immediately without a
recovery notification.

- **API**: `GET /api/alert-settings` lists each instance's effective state;
  `PUT /api/alert-settings/{instanceId}` with `{"enabled":bool}` toggles it.
  The path accepts an instance ID or name. Disabling takes effect immediately
  (resolves incidents and skips pending deliveries); re-enabling persists the
  switch and triggers an immediate poll cycle so active anomalies re-alert.
  Writes are rejected in demo mode (`403 alert_settings_disabled_in_demo_mode`).
- **Environment**: `HUB_ALERT_DISABLED_INSTANCES` is a comma-separated list of
  instance IDs or names (case-insensitive) that force alerts off. It is read
  at startup and overrides the API switch: re-enabling such an instance via
  the API returns `409 instance_alerts_disabled_by_env`.

### Alert endpoints

| Method | Path | Description |
| --- | --- | --- |
| `GET` | `/api/alerts` | List alert events newest first with deliveries and channel status. Filters: `instance_id`, `kind` (`triggered\|test`), `channel` (`side_chat\|email`), `status` (`pending\|sent\|failed\|skipped`), `limit`/`offset` |
| `GET` | `/api/alert-incidents` | List incident state. Filters: `instance_id`, `type`, `severity` (`error\|warning`), `active` (`true\|false`), `limit`/`offset` |
| `POST` | `/api/alerts/test` | Synchronously send a test notification. Body `{"channels":["side_chat","email"],"title":"…","detail":"…"}` (`channels` defaults to all configured channels). Returns `200 {"ok":bool,"event":{…},"results":[…]}`; `409 alert_channels_not_configured` when nothing is configured; `403 alerts_test_disabled_in_demo_mode` in demo mode; `422 validation_failed` for invalid input |
| `GET` | `/api/alert-settings` | List every registered instance with its effective alert switch (`instance_id`, `instance_name`, `alerts_enabled`, `disabled_by_env`) plus `env_disabled` |
| `PUT` | `/api/alert-settings/{instanceId}` | Toggle one instance's alert switch. Body `{"enabled":bool}`. Accepts instance ID or name; returns the updated item. `403 alert_settings_disabled_in_demo_mode`, `404 instance_not_found`, `409 instance_alerts_disabled_by_env`, `422 validation_failed` |

`GET /api/alerts` response:
`{"events":[…],"total":N,"limit":L,"offset":O,"channels":{"side_chat":{"configured":bool},"email":{"configured":bool,"provider":"resend|smtp","recipient_count":N}}}`.
Each event carries `id`, `incident_fingerprint`, `kind`, instance/anomaly/
subject metadata, `title`, `detail`, `metadata`, `created_at` and
`deliveries` (`id`, `channel`, `status`, `attempts`, `last_error`,
`next_attempt_at`, `created_at`, `updated_at`, `sent_at`). Channel status
never includes secrets. When `channel` and `status` are combined, both must
match the same delivery row. Invalid filters return `400 invalid_query`.

## Site-wide account management (P1)

Multica v0.16.0 has no `/api/users` REST endpoint, so account listing and
soft-deletion connect directly to each managed instance's PostgreSQL database
using the stored `db_*` credentials. Instances whose version gate is unknown or
unsupported are skipped for writes / reported in `instance_errors` for reads.

### `GET /api/accounts`

Response: `{"accounts":[…],"total":N,"limit":L,"offset":O,"instance_errors":[…]}`.
Query parameters: `instance_id(s)`, `workspace_id(s)`, `role(s)`
(`owner|admin|member|guest`), `status(es)` (`active|deleted`), `q` (case-
insensitive match on name, email, user id, or workspace name), `limit`
(default 50, max 500), `offset`. Invalid values return `400 invalid_query`.

Account fields: `id`, `instance_id`, `instance_name`, `name`, `email`,
`avatar_url`, `status` (`active|deleted`), `deleted_at`, `created_at`,
`updated_at`, `memberships` (each: `member_id` — the workspace member row id
used by M3 write routes, `workspace_id`, `workspace_name`, `role`,
`created_at`). Membership-based filters (`workspace_id(s)`, `role(s)`) are
applied across all memberships. Accounts are sorted by `created_at DESC`,
then `instance_id`, then `id`.

`instance_errors` items: `{"instance_id","instance_name","code","message"}`
with codes `version_not_supported`, `instance_unavailable`,
`instance_credentials_invalid`, `instance_db_timeout`,
`instance_db_unavailable`, `request_cancelled`. One failing instance does not
fail the whole list.

### `DELETE /api/instances/{instanceID}/accounts/{userID}`

Request body:
`{"confirm":{"action":"delete_account","user_id":"<userID>","email":"<account email>"}}`.

- `confirm.email` must match the account's current email (case-insensitive).
- In a single transaction Hub locks the user row `FOR UPDATE`, returns
  `404 account_not_found` / `409 account_already_deleted` /
  `422 confirmation_failed` as appropriate, then tombstones the account the
  same way Multica's `TombstoneUser` does: sets `deleted_at`, clears personal
  fields (`name`, `avatar_url`, profile, onboarding, waitlist, language,
  timezone, github/git fields) and replaces the email with
  `deleted-<id>@deleted.invalid`. It also revokes the user's
  `personal_access_token`, `task_token`, `daemon_token`, `cli_login_code` and
  `mcp_oauth_*` rows. The user row, authored content and workspace memberships
  are kept (soft delete only; no hard delete).
- All attempts are audited (`action=delete_account`, `target_type=account`,
  `target_id=userID`, `target_name=confirm email`) with
  `pending → success|failed|unknown`; success returns `204` and triggers an
  immediate snapshot refresh. Demo mode returns
  `403 management_disabled_in_demo_mode` without auditing or touching the DB.
- Timeout/cancellation returns `504 instance_db_timeout` with
  `error.fields.outcome=unknown` and audits `unknown`; other errors map to
  `409 instance_unsupported`, `409 instance_credentials_invalid`,
  `503 instance_db_unavailable`, `404 account_not_found`,
  `409 account_already_deleted`, `422 confirmation_failed`.
- Changing roles / removing members for an account continues to use the M3
  workspace member routes with `memberships[].member_id`.

## Internal Go API (for M1-3 client, M1-5 REST API, M1-8 version detection)

`internal/instance.Service` is the in-process entry point:

- `Create`, `Get`, `List`, `Update`, `UpdateVersion`, `Delete` — return
  sanitized `*View` values.
- `Credentials(ctx, id)` — decrypts `OwnerPAT` and `DBPassword` for backend
  consumers only. **Never expose this over HTTP.**
- `Instance` already carries `DBHost`, `DBPort`, `DBName`, `DBUser`,
  `DBSSLMode` in the view.

The SQLite schema is embedded in `internal/database/schema.sql` and applied
idempotently at startup. The hub database is separate from each managed
instance's Multica database.

## Tests

```bash
cd backend
go test -race ./...
```

Coverage includes AES-GCM round-trip/tamper/AAD tests, encryption-at-rest
verification (raw SQLite rows and database files contain no plaintext
secrets), full CRUD + secret-preservation/rotation, validation, conflict
handling, HTTP redaction, CORS, and payload limits. M1-5 adds tests for
overview aggregation, KPI/facet/pagination filtering, unsupported-instance
exclusion, secret redaction, static SPA fallback, JSON error envelopes,
version-gate rejection, and snapshot conversion.
