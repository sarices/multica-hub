# Multica API client (`internal/multica`)

Read-only Go client for a self-hosted Multica instance's REST API, targeting
Multica v0.16.0. It authenticates with the instance owner PAT
(`Authorization: Bearer mul_...`), scopes workspace requests with
`X-Workspace-ID`, and only ever issues `GET` requests — there are no write
methods in this package.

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
