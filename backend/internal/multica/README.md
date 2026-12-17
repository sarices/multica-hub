# Multica API client (`internal/multica`)

Go client for a self-hosted Multica instance's REST API, targeting Multica
v0.16.0. It authenticates with the instance owner PAT
(`Authorization: Bearer mul_...`), scopes workspace requests with
`X-Workspace-ID`, and supports both read methods (dashboard snapshots) and the
four M3 write methods used by the management proxy.

## Endpoints used

| Method | Endpoint | Purpose |
| --- | --- | --- |
| GET | `/api/workspaces` | Workspaces visible to the owner PAT |
| GET | `/api/workspaces/{id}/members` | Members, including guests (`X-Client-Capabilities: workspace-guests-v1`) |
| GET | `/api/issues?status=...&statuses=...&limit=...&offset=...` | Tasks, optionally filtered by status |
| GET | `/api/autopilots` | Autopilot definitions (with `last_run_status`, `next_run_at`, `trigger_kinds`) |
| GET | `/api/autopilots/{id}/runs?limit=...&offset=...` | Autopilot run history |
| GET | `/api/runtimes` | Agent runtimes and liveness status |
| GET | `/api/agents?include_archived=true` | Agents (active returned; archived used for name lookup) |
| GET | `/api/squads` | Squads (used to resolve squad-assigned issue names) |
| DELETE | `/api/workspaces/{id}` | Delete a workspace (owner-only, irreversible) |
| PATCH | `/api/workspaces/{id}/members/{memberId}` | Change a workspace member's role (`{"role":"owner\|admin\|member"}`) |
| DELETE | `/api/workspaces/{id}/members/{memberId}` | Remove a workspace member (`memberId` is the member row id) |
| POST | `/api/autopilots/{id}/trigger` | Trigger an immediate autopilot run (`X-Workspace-ID`, optional `Idempotency-Key`) |

## Usage

```go
client, err := multica.NewClient(multica.Config{
    BaseURL: inst.APIURL,          // e.g. http://100.79.24.69:8080
    Token:   creds.OwnerPAT,       // decrypted in-process, never logged
})
if err != nil {
    return err
}

snap, err := client.FetchSnapshot(ctx)
if err != nil {
    return err
}
byStatus := snap.IssuesByStatus() // map[statusKey][]multica.Issue
```

Individual readers are also exported: `ListWorkspaces`, `ListMembers`,
`ListIssues`, `ListIssuesByStatus`, `ListAutopilots`, `ListAutopilotRuns`,
`ListRuntimes`, `ListAgents`, and `ListSquads`.

Write methods: `DeleteWorkspace`, `UpdateMemberRole`, `DeleteMember`, and
`TriggerAutopilot`. They issue exactly one upstream request and **never
retry**, because a mutating request can take effect upstream before a timeout
or connection failure.

Chat methods for M4 alerts: `CreateChatSession` (`POST /api/chat/sessions` with
`{"agent_id","title"}` and `X-Workspace-ID`) and `SendChatMessage`
(`POST /api/chat/sessions/{sessionId}/messages` with `{"content"}`). Both are
single-attempt writes. Multica's send endpoint enqueues an agent turn, so the
session's agent must be bound to a runtime; without one, Multica answers
`409 {"error":"the target needs a runtime","reason_code":"agent_runtime_required"}`.

## Snapshot behavior

`FetchSnapshot` loops every workspace returned by `/api/workspaces` and
collects:

- workspaces, members, runtimes, and active agents;
- all issues, paginated at `IssuePageSize` (default 100, max 100 per page)
  with `MaxIssuePages` as a runaway guard (default 200 pages);
- autopilot definitions and recent runs per autopilot. Runs are fetched newest
  first, capped at `MaxAutopilotRunsPerAutopilot` (default 100; negative =
  unlimited) and stop paginating once a page reaches history older than
  `AutopilotRunLookback` (default 7 days; negative = unlimited). This keeps
  the 24h failure window used by the poller well covered without unbounded
  history.

Each run is annotated with its `WorkspaceID` and `AutopilotName` (the runs
endpoint itself omits both). Issue `AssigneeName` is resolved from workspace
members, agents, and squads, including archived agents looked up via
`include_archived=true`; archived agents are not included in
`Snapshot.Agents`. Squads are fetched only to resolve assignee names and are
not part of `Snapshot`, keeping its seven slices aligned with the poller.

`Snapshot`'s seven slices align with the poller snapshot
(`workspaces`, `members`, `issues`, `autopilots`, `autopilot_runs`,
`runtimes`, `agents`) so the poller adapter is a direct field mapping, with
`time.Time` timestamps already parsed.

## Retry and error behavior

- A transient failure is retried **once** (2 attempts total): network/transport
  errors, 408, 429, 500, 502, 503, 504. Non-retryable 4xx responses are
  returned immediately.
- On 429/503, `Retry-After` (seconds or HTTP date) is honored, capped at 5s;
  otherwise `RetryDelay` (default 200ms) is used. A negative `RetryDelay`
  disables waiting in tests.
- Malformed JSON responses are not retried.
- Non-2xx responses return `*multica.HTTPError` carrying status, method,
  path, and the instance's `error`/`code` message. `errors.Is` matches
  `ErrUnauthorized` (401), `ErrForbidden` (403), `ErrNotFound` (404), and
  `ErrRateLimited` (429).
- Errors never include the PAT or request headers.
- Requests honor the caller's context for cancellation and timeouts. A
  snapshot fails as a whole if any workspace request fails, so a partial view
  is never reported as healthy.
- Write methods perform a single attempt. Failures before a complete HTTP
  response return `*TransportError` (outcome unknown — the request may have
  reached the instance); undecodable 2xx bodies return `*DecodeError`.
- `*HTTPError` also exposes `ReasonCode` / `Quota` for the top-level 429 quota
  payload (`{"reason_code":"quota_exceeded",...}`, which has no `error`
  envelope), and `RouteNotFound` for a plain-text `404 page not found`
  response, distinguishing a missing route (likely version mismatch) from a
  JSON `{"error":"... not found"}` resource response. `RetryAfter` is parsed
  for 429/503 responses.
- Known limit: an autopilot that produces more than
  `MaxAutopilotRunsPerAutopilot` (default 100) runs inside the lookback window
  can hide older failures after a Hub restart. Routine 60-second polling only
  ever sees the newest runs, so this matters only for very high-frequency
  autopilots; raise the config value when needed.

## Live smoke check

```bash
cd backend
MULTICA_API_URL=http://100.79.24.69:8080 \
MULTICA_OWNER_PAT=mul_... \
go run ./cmd/multica-smoke
```

The command performs one `FetchSnapshot` and prints per-entity counts; it
cannot mutate the instance.
