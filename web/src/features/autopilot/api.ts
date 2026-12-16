import { requestJson } from '../../lib/api'

export interface AutopilotRun {
  id: string
  instance_id: string
  instance_name: string
  workspace_id: string
  workspace_name?: string
  autopilot_id: string
  autopilot_name?: string
  trigger_id?: string
  source?: string
  status: string
  issue_id?: string
  task_id?: string
  failure_reason?: string
  reason_code?: string
  triggered_at?: string
  completed_at?: string
  created_at?: string
  duration_ms?: number
  failed: boolean
}

export interface AutopilotRunsResponse {
  refreshed_at: string
  runs: AutopilotRun[]
  total: number
  limit: number
  offset: number
}

export interface AutopilotRunsQuery {
  status?: string
  limit?: number
  offset?: number
}

export function fetchAutopilotRuns(
  query: AutopilotRunsQuery = {},
  signal?: AbortSignal,
): Promise<AutopilotRunsResponse> {
  const params = new URLSearchParams()
  if (query.status) {
    params.set('status', query.status)
  }
  if (query.limit !== undefined) {
    params.set('limit', String(query.limit))
  }
  if (query.offset !== undefined) {
    params.set('offset', String(query.offset))
  }
  const search = params.toString()
  return requestJson<AutopilotRunsResponse>(
    `/api/autopilot-runs${search ? `?${search}` : ''}`,
    { signal },
  )
}

export const RUN_COUNT_STATUSES = [
  'completed',
  'issue_created',
  'running',
  'failed',
  'skipped',
] as const

export type RunCountStatus = (typeof RUN_COUNT_STATUSES)[number]

export type AutopilotRunCounts = { all: number } & Record<RunCountStatus, number>

/**
 * The M1-5 runs endpoint returns a total for the filtered query but no facets,
 * so each status total is read with a lightweight limit=1 query.
 */
export async function fetchAutopilotRunCounts(signal?: AbortSignal): Promise<AutopilotRunCounts> {
  const [allResponse, ...statusResponses] = await Promise.all([
    fetchAutopilotRuns({ limit: 1 }, signal),
    ...RUN_COUNT_STATUSES.map((status) => fetchAutopilotRuns({ status, limit: 1 }, signal)),
  ])

  const counts = { all: allResponse.total } as AutopilotRunCounts
  RUN_COUNT_STATUSES.forEach((status, index) => {
    counts[status] = statusResponses[index]?.total ?? 0
  })
  return counts
}
