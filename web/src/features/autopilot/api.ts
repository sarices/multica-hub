import { requestCsvDownload, requestJson } from '../../lib/api'
import {
  getBrowserTimeZone,
  localDateStamp,
  type DownloadedFile,
} from '../../lib/download'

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
  autopilotId?: string
  from?: string
  to?: string
  limit?: number
  offset?: number
}

export function buildAutopilotRunsParams(query: AutopilotRunsQuery = {}): URLSearchParams {
  const params = new URLSearchParams()
  if (query.status) {
    params.set('status', query.status)
  }
  if (query.autopilotId) {
    params.set('autopilot_id', query.autopilotId)
  }
  if (query.from) {
    params.set('from', query.from)
  }
  if (query.to) {
    params.set('to', query.to)
  }
  if (query.limit !== undefined) {
    params.set('limit', String(query.limit))
  }
  if (query.offset !== undefined) {
    params.set('offset', String(query.offset))
  }
  return params
}

export function fetchAutopilotRuns(
  query: AutopilotRunsQuery = {},
  signal?: AbortSignal,
): Promise<AutopilotRunsResponse> {
  const params = buildAutopilotRunsParams(query)
  const search = params.toString()
  return requestJson<AutopilotRunsResponse>(
    `/api/autopilot-runs${search ? `?${search}` : ''}`,
    { signal },
  )
}

export function exportAutopilotRunsCsv(
  query: Omit<AutopilotRunsQuery, 'limit' | 'offset'> = {},
  signal?: AbortSignal,
): Promise<DownloadedFile> {
  const params = buildAutopilotRunsParams(query)
  const timeZone = getBrowserTimeZone()
  if (timeZone) {
    params.set('tz', timeZone)
  }
  const search = params.toString()
  return requestCsvDownload(
    `/api/autopilot-runs/export${search ? `?${search}` : ''}`,
    `autopilot-runs-${localDateStamp()}.csv`,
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
