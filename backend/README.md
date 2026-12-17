# Multica Hub Backend

Go backend for Multica Hub. It provides the **instance registry** (register and
manage multiple self-hosted Multica instances, with API address, owner PAT,
database connection, and Multica version), the 60-second polling cache with
anomaly detection, the **read-only dashboard query API (M1-5)**, and the
**management write proxy + audit log (M3)**.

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
| `HUB_CORS_ORIGINS` | `*` | Comma-separated allowed origins (or `*`) |
| `HUB_STATIC_DIR` | (empty) | Built frontend directory served with SPA fallback when set |
| `HUB_DEMO_MODE` | `false` | Demo mode skips login for all routes; management write routes are hard-rejected with `403` |
| `HUB_AUTH_TOKEN` | (empty) | Fixed login token; empty generates `<HUB_DATA_DIR>/auth-token` (0600) on first start |
| `HUB_POLL_INTERVAL` | `60s` | Dashboard snapshot polling interval (positive Go duration) |
| `HUB_REQUEST_TIMEOUT` | `15s` | Upstream Multica API/DB request timeout (positive Go duration) |

## Run

```bash
cd backend
go run ./cmd/server

# with an explicit key (example, do not commit real keys)
HUB_ENCRYPTION_KEY=$(openssl rand -hex 32) go run ./cmd/server
```

Health check: `GET /api/health` → `{"status":"ok","service":"multica-hub","version":"dev"}`.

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

## Instance registry REST API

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
| `GET` | `/api/tasks` | Tasks/issues across instances with filters, facets, and pagination |
| `GET` | `/api/issues` | Alias of `/api/tasks` |
| `GET` | `/api/autopilots` | Autopilot definitions with latest-run summary |
| `GET` | `/api/autopilot-runs` | Autopilot run records across instances |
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
| `/api/tasks` | `status` / `statuses`, `priority` / `priorities`, `assignee_type` / `assignee_types`, `workspace_id` / `workspace_ids` |
| `/api/autopilots` | `status`, `assignee_type` / `assignee_types`, `workspace_id` / `workspace_ids` |
| `/api/autopilot-runs` | `status`, `autopilot_id` / `autopilot_ids`, `workspace_id` / `workspace_ids` (path form fixes `autopilot_id`) |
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
| `400` | `invalid_query` | Invalid `limit`/`offset` (`error.fields` names the parameter) |
| `404` | `instance_not_found` | Unknown instance id on `/api/instances/{id}` |
| `404` | `not_found` | Unknown `/api/*` path (JSON envelope even when static files are served) |
| `405` | `method_not_allowed` | Non-GET/HEAD request to a static fallback path |
| `500` | `internal_error` | Registry/cache read failure (details are logged, not returned) |

When `HUB_STATIC_DIR` is set, non-API GET requests serve files from that
directory and fall back to `index.html` for client-side routes.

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
| `action` | `delete_workspace \| remove_member \| change_role \| trigger_autopilot` |
| `instance_id`, `workspace_id`, `request_id` | Exact-match filters |
| `outcome` | `pending \| success \| failed \| unknown` |
| `limit` | Default 50, max 500 (`0` selects default) |
| `offset` | Default 0 |

Response: `200 {"entries":[…],"total":N,"limit":L,"offset":O}`; `entries` is
always an array. Invalid filters/pagination return `400 invalid_query` with
`error.fields`. The audit table is append-only: SQLite triggers reject any
`DELETE` and any update of a terminal row; only `pending -> terminal`
transitions are allowed. There are no mutation endpoints for the audit log.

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
