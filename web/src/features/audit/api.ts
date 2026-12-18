import { requestJson } from '../../lib/api'

export const AUDIT_ACTION_VALUES = [
  'delete_workspace',
  'remove_member',
  'change_role',
  'trigger_autopilot',
  'delete_account',
  'login_failed',
  'login_locked',
] as const

export const AUDIT_OUTCOME_VALUES = ['pending', 'success', 'failed', 'unknown'] as const

export interface AuditEntry {
  id: string
  request_id: string
  action: string
  outcome: string
  operator: string
  client_ip: string
  user_agent: string
  instance_id: string
  instance_name: string
  workspace_id?: string
  target_type?: string
  target_id?: string
  target_name?: string
  role?: string
  idempotency_key?: string
  hub_status_code?: number
  upstream_status?: number
  upstream_code?: string
  error_code?: string
  error_summary?: string
  started_at: string
  finished_at?: string
}

export interface AuditLogsResponse {
  entries: AuditEntry[]
  total: number
  limit: number
  offset: number
}

export interface AuditLogsQuery {
  action?: string
  outcome?: string
  instance_id?: string
  workspace_id?: string
  request_id?: string
  limit?: number
  offset?: number
}

export function fetchAuditLogs(
  query: AuditLogsQuery = {},
  signal?: AbortSignal,
): Promise<AuditLogsResponse> {
  const params = new URLSearchParams()
  if (query.action) {
    params.set('action', query.action)
  }
  if (query.outcome) {
    params.set('outcome', query.outcome)
  }
  if (query.instance_id) {
    params.set('instance_id', query.instance_id)
  }
  if (query.workspace_id) {
    params.set('workspace_id', query.workspace_id)
  }
  if (query.request_id) {
    params.set('request_id', query.request_id)
  }
  if (query.limit !== undefined) {
    params.set('limit', String(query.limit))
  }
  if (query.offset !== undefined) {
    params.set('offset', String(query.offset))
  }
  const search = params.toString()
  return requestJson<AuditLogsResponse>(
    `/api/audit-logs${search ? `?${search}` : ''}`,
    { signal },
  )
}
