import { requestJson } from '../../lib/api'

export const ALERT_CHANNELS = ['side_chat', 'email'] as const
export type AlertChannel = (typeof ALERT_CHANNELS)[number]

export const ALERT_KINDS = ['triggered', 'test'] as const
export type AlertKind = (typeof ALERT_KINDS)[number]

export const ALERT_DELIVERY_STATUSES = ['pending', 'sent', 'failed', 'skipped'] as const
export type AlertDeliveryStatus = (typeof ALERT_DELIVERY_STATUSES)[number]

export const ALERT_INCIDENT_TYPES = [
  'autopilot_run_failed',
  'runtime_offline',
  'task_stale',
] as const

export const ALERT_SEVERITIES = ['error', 'warning'] as const
export type AlertSeverity = (typeof ALERT_SEVERITIES)[number]

export interface AlertChannelStatus {
  configured: boolean
  provider?: string
  recipient_count?: number
}

export interface AlertChannelsStatus {
  side_chat: AlertChannelStatus
  email: AlertChannelStatus
}

export interface AlertDelivery {
  id: string
  event_id: string
  channel: AlertChannel | string
  status: AlertDeliveryStatus | string
  attempts: number
  last_error?: string
  next_attempt_at?: string
  created_at: string
  updated_at: string
  sent_at?: string
}

export interface AlertEvent {
  id: string
  incident_fingerprint?: string
  kind: AlertKind | string
  instance_id?: string
  instance_name?: string
  anomaly_type?: string
  severity?: string
  subject_type?: string
  subject_id?: string
  workspace_id?: string
  title: string
  detail?: string
  metadata?: Record<string, unknown>
  created_at: string
  deliveries: AlertDelivery[]
}

export interface AlertsResponse {
  events: AlertEvent[]
  total: number
  limit: number
  offset: number
  channels: AlertChannelsStatus
}

export interface AlertsQuery {
  instanceId?: string
  kind?: string
  channel?: string
  status?: string
  limit?: number
  offset?: number
}

export interface AlertIncident {
  fingerprint: string
  instance_id: string
  instance_name: string
  type: string
  severity: string
  subject_type: string
  subject_id: string
  workspace_id?: string
  title: string
  detail?: string
  metadata?: Record<string, unknown>
  active: boolean
  first_seen_at: string
  last_seen_at: string
  resolved_at?: string
  created_at: string
  updated_at: string
}

export interface AlertIncidentsResponse {
  incidents: AlertIncident[]
  total: number
  limit: number
  offset: number
}

export interface AlertIncidentsQuery {
  instanceId?: string
  type?: string
  severity?: string
  active?: boolean
  limit?: number
  offset?: number
}

export interface TestAlertInput {
  channels?: string[]
  title?: string
  detail?: string
}

export interface TestAlertResponse {
  ok: boolean
  event: AlertEvent
  results: TestAlertResult[]
}

export interface TestAlertResult {
  channel: string
  status: string
  error?: string
}

function buildAlertsQuery(query: AlertsQuery): string {
  const params = new URLSearchParams()
  if (query.instanceId) {
    params.set('instance_id', query.instanceId)
  }
  if (query.kind) {
    params.set('kind', query.kind)
  }
  if (query.channel) {
    params.set('channel', query.channel)
  }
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
  return search ? `?${search}` : ''
}

export function fetchAlerts(
  query: AlertsQuery = {},
  signal?: AbortSignal,
): Promise<AlertsResponse> {
  return requestJson<AlertsResponse>(`/api/alerts${buildAlertsQuery(query)}`, { signal })
}

export function fetchAlertIncidents(
  query: AlertIncidentsQuery = {},
  signal?: AbortSignal,
): Promise<AlertIncidentsResponse> {
  const params = new URLSearchParams()
  if (query.instanceId) {
    params.set('instance_id', query.instanceId)
  }
  if (query.type) {
    params.set('type', query.type)
  }
  if (query.severity) {
    params.set('severity', query.severity)
  }
  if (query.active !== undefined) {
    params.set('active', query.active ? 'true' : 'false')
  }
  if (query.limit !== undefined) {
    params.set('limit', String(query.limit))
  }
  if (query.offset !== undefined) {
    params.set('offset', String(query.offset))
  }
  const search = params.toString()
  return requestJson<AlertIncidentsResponse>(
    `/api/alert-incidents${search ? `?${search}` : ''}`,
    { signal },
  )
}

export function sendTestAlert(input: TestAlertInput): Promise<TestAlertResponse> {
  const payload: TestAlertInput = {}
  if (input.channels && input.channels.length > 0) {
    payload.channels = input.channels
  }
  if (input.title) {
    payload.title = input.title
  }
  if (input.detail) {
    payload.detail = input.detail
  }
  return requestJson<TestAlertResponse>('/api/alerts/test', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(payload),
  })
}
