import {
  getBrowserTimeZone,
  localDateStamp,
  parseContentDispositionFilename,
  type DownloadedFile,
} from './download'

export interface InstanceCounts {
  workspaces: number
  members: number
  agents: number
  issues: number
  issues_in_progress: number
  issues_blocked: number
  autopilots: number
  autopilots_active: number
  autopilots_paused: number
  autopilot_runs: number
  autopilot_runs_failed: number
  runtimes: number
  runtimes_online: number
  runtimes_offline: number
}

export interface InstanceSummary {
  id: string
  name: string
  api_url: string
  db_host: string
  db_port: number
  db_name: string
  db_user: string
  db_sslmode: string
  version: string
  has_owner_pat: boolean
  has_db_password: boolean
  created_at: string
  updated_at: string
  status: 'ok' | 'error' | 'unsupported' | 'pending' | string
  healthy: boolean
  error?: string
  version_supported: boolean
  version_error?: string
  fetched_at?: string
  attempted_at?: string
  counts: InstanceCounts
  active_anomalies: number
}

export interface Issue {
  id: string
  instance_id: string
  instance_name: string
  workspace_id: string
  workspace_name?: string
  identifier?: string
  title: string
  description?: string
  status: string
  status_category?: string
  status_name?: string
  priority?: string
  assignee_type?: string
  assignee_id?: string
  assignee_name?: string
  project_id?: string
  parent_issue_id?: string
  created_at?: string
  updated_at?: string
  last_activity_at?: string
  stale: boolean
}

export interface Workspace {
  id: string
  instance_id: string
  instance_name: string
  name: string
  slug?: string
  description?: string
  issue_prefix?: string
  member_count: number
  created_at?: string
  updated_at?: string
}

export interface Member {
  id: string
  instance_id: string
  instance_name: string
  workspace_id: string
  workspace_name?: string
  user_id: string
  role: string
  name?: string
  email?: string
  created_at?: string
}

export interface Agent {
  id: string
  instance_id: string
  instance_name: string
  workspace_id: string
  workspace_name?: string
  name: string
  description?: string
  status: string
  runtime_id?: string
  runtime_mode?: string
  model?: string
  created_at?: string
  updated_at?: string
}

export interface Anomaly {
  id: string
  fingerprint: string
  instance_id: string
  instance_name: string
  type: 'autopilot_run_failed' | 'runtime_offline' | 'task_stale' | string
  severity: 'error' | 'warning' | string
  subject_type: string
  subject_id: string
  workspace_id?: string
  title: string
  detail?: string
  metadata?: Record<string, unknown>
  detected_at: string
  recorded_at: string
}

export interface KPI {
  instances: number
  online_instances: number
  error_instances: number
  unsupported_instances: number
  pending_instances: number
  workspaces: number
  members: number
  agents: number
  issues: number
  todo_issues: number
  in_progress_issues: number
  blocked_issues: number
  in_review_issues: number
  done_issues: number
  cancelled_issues: number
  autopilots: number
  autopilot_runs: number
  failed_autopilot_runs: number
  runtimes: number
  online_runtimes: number
  offline_runtimes: number
  anomalies: number
  error_anomalies: number
  warning_anomalies: number
}

export interface Overview {
  generated_at: string
  refreshed_at: string
  refresh_interval_seconds: number
  kpi: KPI
  instances: InstanceSummary[]
  anomalies: Anomaly[]
  anomalies_by_type: Record<string, number>
  issues_by_status: Record<string, number>
  recent_issues: Issue[]
}

export interface IssueFacets {
  by_instance: Record<string, number>
  by_status: Record<string, number>
  by_priority: Record<string, number>
}

export interface IssuesResponse {
  refreshed_at?: string
  issues: Issue[]
  total: number
  limit: number
  offset: number
  facets: IssueFacets
}

export interface IssuesQuery {
  status?: string
  workspaceId?: string
  assigneeType?: string
  assigneeId?: string
  limit?: number
  offset?: number
}

export interface SearchCounts {
  tasks: number
  members: number
  workspaces: number
  total: number
}

export interface SearchResponse {
  query: string
  refreshed_at?: string
  tasks: Issue[]
  members: Member[]
  workspaces: Workspace[]
  counts: SearchCounts
  limit: number
}

export interface AgentsResponse {
  refreshed_at?: string
  agents: Agent[]
  total: number
  limit: number
  offset: number
}

export interface AuthStatus {
  authenticated: boolean
  demo_mode: boolean
}

export interface DeploymentVersion {
  version: string
}

export interface InstancesResponse {
  refreshed_at: string
  instances: InstanceSummary[]
  total: number
  limit: number
  offset: number
}

export class ApiError extends Error {
  status: number
  code: string
  fields: Record<string, string>
  requestId: string | null
  retryAfterSeconds: number | null

  constructor(
    message: string,
    status = 0,
    code = 'request_failed',
    options: {
      fields?: Record<string, string>
      requestId?: string | null
      retryAfterSeconds?: number | null
    } = {},
  ) {
    super(message)
    this.name = 'ApiError'
    this.status = status
    this.code = code
    this.fields = options.fields ?? {}
    this.requestId = options.requestId ?? null
    this.retryAfterSeconds = options.retryAfterSeconds ?? null
  }
}

interface ErrorEnvelope {
  error?: {
    code?: string
    message?: string
    fields?: Record<string, unknown> | null
  }
}

const AUTH_ENDPOINTS = new Set(['/api/auth/login', '/api/auth/logout', '/api/auth/status'])

let unauthorizedHandler: (() => void) | null = null

export function setUnauthorizedHandler(handler: (() => void) | null): void {
  unauthorizedHandler = handler
}

function isAuthEndpoint(path: string): boolean {
  return AUTH_ENDPOINTS.has(path.split('?')[0])
}

function normalizeFields(raw: unknown): Record<string, string> {
  if (!raw || typeof raw !== 'object') {
    return {}
  }
  const fields: Record<string, string> = {}
  for (const [key, value] of Object.entries(raw as Record<string, unknown>)) {
    if (value === null || value === undefined) {
      continue
    }
    fields[key] = typeof value === 'string' ? value : JSON.stringify(value)
  }
  return fields
}

function parseRetryAfter(value: string | null): number | null {
  if (!value) {
    return null
  }
  const seconds = Number(value)
  if (Number.isFinite(seconds) && seconds > 0) {
    return Math.ceil(seconds)
  }
  const timestamp = Date.parse(value)
  if (!Number.isNaN(timestamp)) {
    const remaining = Math.ceil((timestamp - Date.now()) / 1000)
    return remaining > 0 ? remaining : 1
  }
  return null
}

function readRequestId(response: Response): string | null {
  const value = response.headers.get('X-Request-ID')
  return value && value.trim() ? value.trim() : null
}

async function fetchApi(path: string, init: RequestInit = {}): Promise<Response> {
  let response: Response
  try {
    response = await fetch(path, {
      credentials: 'same-origin',
      ...init,
      headers: {
        Accept: 'application/json',
        ...(init.headers ?? {}),
      },
    })
  } catch (error) {
    if (init.signal?.aborted) {
      throw error
    }
    throw new ApiError('无法连接后端服务，请检查网络或服务状态', 0, 'network_error')
  }

  if (!response.ok) {
    let message = `接口返回 HTTP ${response.status}`
    let code = 'http_error'
    let fields: Record<string, string> = {}
    try {
      const payload = (await response.json()) as ErrorEnvelope
      if (payload.error?.message) {
        message = payload.error.message
      }
      if (payload.error?.code) {
        code = payload.error.code
      }
      fields = normalizeFields(payload.error?.fields)
    } catch {
      // Keep the HTTP status fallback when the error body is not JSON.
    }
    if (response.status === 401 && !isAuthEndpoint(path)) {
      unauthorizedHandler?.()
    }
    throw new ApiError(message, response.status, code, {
      fields,
      requestId: readRequestId(response),
      retryAfterSeconds: parseRetryAfter(response.headers.get('Retry-After')),
    })
  }

  return response
}

export async function requestJson<T>(path: string, init: RequestInit = {}): Promise<T> {
  const response = await fetchApi(path, init)

  try {
    return (await response.json()) as T
  } catch {
    throw new ApiError('接口返回的数据无法解析', response.status, 'invalid_response')
  }
}

export async function requestVoid(
  path: string,
  init: RequestInit = {},
): Promise<{ requestId: string | null }> {
  const response = await fetchApi(path, init)
  return { requestId: readRequestId(response) }
}

export async function requestCsvDownload(
  path: string,
  fallbackFilename: string,
  init: RequestInit = {},
): Promise<DownloadedFile> {
  const response = await fetchApi(path, {
    ...init,
    headers: {
      Accept: 'text/csv',
      ...(init.headers ?? {}),
    },
  })
  const filename =
    parseContentDispositionFilename(response.headers.get('Content-Disposition')) ??
    fallbackFilename
  const blob = await response.blob()
  return { filename, blob }
}

function normalizeAuthStatus(status: AuthStatus): AuthStatus {
  return {
    authenticated: Boolean(status.authenticated),
    demo_mode: Boolean(status.demo_mode),
  }
}

export async function fetchAuthStatus(signal?: AbortSignal): Promise<AuthStatus> {
  try {
    return normalizeAuthStatus(await requestJson<AuthStatus>('/api/auth/status', { signal }))
  } catch (error) {
    if (error instanceof ApiError && error.status === 401) {
      return { authenticated: false, demo_mode: false }
    }
    throw error
  }
}

export async function login(token: string): Promise<AuthStatus> {
  const status = await requestJson<AuthStatus>('/api/auth/login', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ token }),
  })
  return normalizeAuthStatus(status)
}

export async function logout(): Promise<AuthStatus> {
  const status = await requestJson<AuthStatus>('/api/auth/logout', { method: 'POST' })
  return normalizeAuthStatus(status)
}

export function fetchDeploymentVersion(signal?: AbortSignal): Promise<DeploymentVersion> {
  return requestJson<DeploymentVersion>('/api/version', { signal })
}

export function fetchOverview(signal?: AbortSignal): Promise<Overview> {
  return requestJson<Overview>('/api/overview', { signal })
}

export function buildIssuesQueryParams(query: IssuesQuery = {}): URLSearchParams {
  const params = new URLSearchParams()
  if (query.status) {
    params.set('status', query.status)
  }
  if (query.workspaceId) {
    params.set('workspace_id', query.workspaceId)
  }
  if (query.assigneeType) {
    params.set('assignee_type', query.assigneeType)
  }
  if (query.assigneeId) {
    params.set('assignee_id', query.assigneeId)
  }
  if (query.limit !== undefined) {
    params.set('limit', String(query.limit))
  }
  if (query.offset !== undefined) {
    params.set('offset', String(query.offset))
  }
  return params
}

export function fetchIssues(query: IssuesQuery = {}, signal?: AbortSignal): Promise<IssuesResponse> {
  const params = buildIssuesQueryParams(query)
  const search = params.toString()
  return requestJson<IssuesResponse>(`/api/tasks${search ? `?${search}` : ''}`, { signal })
}

export function exportTasksCsv(
  query: IssuesQuery = {},
  signal?: AbortSignal,
): Promise<DownloadedFile> {
  const params = buildIssuesQueryParams({
    status: query.status,
    workspaceId: query.workspaceId,
    assigneeType: query.assigneeType,
    assigneeId: query.assigneeId,
  })
  const timeZone = getBrowserTimeZone()
  if (timeZone) {
    params.set('tz', timeZone)
  }
  const search = params.toString()
  return requestCsvDownload(
    `/api/tasks/export${search ? `?${search}` : ''}`,
    `tasks-${localDateStamp()}.csv`,
    { signal },
  )
}

export function fetchSearch(
  query: string,
  limit = 20,
  signal?: AbortSignal,
): Promise<SearchResponse> {
  const params = new URLSearchParams()
  params.set('q', query)
  params.set('limit', String(limit))
  return requestJson<SearchResponse>(`/api/search?${params.toString()}`, { signal })
}

export function fetchInstances(signal?: AbortSignal): Promise<InstancesResponse> {
  return requestJson<InstancesResponse>('/api/instances?limit=500', { signal })
}

export interface Runtime {
  id: string
  instance_id: string
  instance_name: string
  workspace_id: string
  workspace_name?: string
  name: string
  custom_name?: string
  status: string
  online: boolean
  runtime_mode?: string
  provider?: string
  daemon_id?: string
  device_info?: string
  last_seen_at?: string
  created_at?: string
  updated_at?: string
  agent_count: number
  agent_names: string[]
}

export interface RuntimesResponse {
  refreshed_at?: string
  runtimes: Runtime[]
  total: number
  limit: number
  offset: number
}

const RUNTIMES_FETCH_LIMIT = 500

export async function fetchRuntimes(signal?: AbortSignal): Promise<RuntimesResponse> {
  const first = await requestJson<RuntimesResponse>(
    `/api/runtimes?limit=${RUNTIMES_FETCH_LIMIT}`,
    { signal },
  )
  const runtimes = [...(first.runtimes ?? [])]
  let offset = (first.offset || 0) + runtimes.length
  while (runtimes.length < first.total && offset < first.total) {
    const page = await requestJson<RuntimesResponse>(
      `/api/runtimes?limit=${RUNTIMES_FETCH_LIMIT}&offset=${offset}`,
      { signal },
    )
    const batch = page.runtimes ?? []
    if (batch.length === 0) {
      break
    }
    runtimes.push(...batch)
    offset += batch.length
  }
  return { ...first, runtimes }
}

const AGENTS_FETCH_LIMIT = 500

export async function fetchAllAgents(signal?: AbortSignal): Promise<AgentsResponse> {
  const first = await requestJson<AgentsResponse>(
    `/api/agents?limit=${AGENTS_FETCH_LIMIT}`,
    { signal },
  )
  const agents = [...(first.agents ?? [])]
  let offset = (first.offset || 0) + agents.length
  while (agents.length < first.total && offset < first.total) {
    const page = await requestJson<AgentsResponse>(
      `/api/agents?limit=${AGENTS_FETCH_LIMIT}&offset=${offset}`,
      { signal },
    )
    const batch = page.agents ?? []
    if (batch.length === 0) {
      break
    }
    agents.push(...batch)
    offset += batch.length
  }
  return { ...first, agents }
}
