import { requestJson, requestVoid } from '../../lib/api'

export type MemberRole = 'owner' | 'admin' | 'member'

export const ASSIGNABLE_MEMBER_ROLES: readonly MemberRole[] = ['owner', 'admin', 'member']

const MAX_PAGE_LIMIT = 500

export interface ManagedWorkspace {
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

export interface ManagedWorkspacesResponse {
  refreshed_at?: string
  workspaces: ManagedWorkspace[]
  total: number
  limit: number
  offset: number
}

export interface ManagedWorkspacesQuery {
  instanceId?: string
  workspaceId?: string
  search?: string
  limit?: number
  offset?: number
}

export interface ManagedMember {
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

export interface ManagedMembersResponse {
  refreshed_at?: string
  members: ManagedMember[]
  total: number
  limit: number
  offset: number
}

export interface ManagedMembersQuery {
  instanceId?: string
  workspaceId?: string
  search?: string
  limit?: number
  offset?: number
}

export interface AutopilotDefinition {
  id: string
  instance_id: string
  instance_name: string
  workspace_id: string
  workspace_name?: string
  project_id?: string
  title: string
  description?: string
  status: string
  pause_reason?: string
  assignee_type?: string
  assignee_id?: string
  assignee_name?: string
  execution_mode?: string
  last_run_at?: string
  last_run_status?: string
  next_run_at?: string
  trigger_kinds?: string[]
  latest_run_id?: string
  latest_run_status?: string
  latest_run_at?: string
  recent_run_count?: number
  created_at?: string
  updated_at?: string
}

export interface AutopilotsResponse {
  refreshed_at?: string
  autopilots: AutopilotDefinition[]
  total: number
  limit: number
  offset: number
}

export interface TriggeredAutopilotRun {
  id: string
  autopilot_id: string
  autopilot_title?: string
  workspace_id?: string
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
}

export interface TriggerAutopilotResponse {
  request_id: string
  idempotency_key: string
  run: TriggeredAutopilotRun
}

export interface UpdatedMember {
  id: string
  workspace_id: string
  user_id: string
  role: string
  name?: string
  email?: string
  avatar_url?: string
  created_at?: string
}

export interface ChangeMemberRoleResponse {
  request_id: string
  member: UpdatedMember
}

export interface DeleteWorkspaceInput {
  instanceId: string
  workspaceId: string
}

export interface RemoveMemberInput {
  instanceId: string
  workspaceId: string
  memberId: string
}

export interface ChangeMemberRoleInput extends RemoveMemberInput {
  role: MemberRole
}

export interface TriggerAutopilotInput {
  instanceId: string
  workspaceId: string
  autopilotId: string
  idempotencyKey: string
}

function buildQuery(params: Record<string, string | number | undefined>): string {
  const search = new URLSearchParams()
  for (const [key, value] of Object.entries(params)) {
    if (value === undefined || value === '') {
      continue
    }
    search.set(key, String(value))
  }
  const query = search.toString()
  return query ? `?${query}` : ''
}

function enc(value: string): string {
  return encodeURIComponent(value)
}

export function fetchManagedWorkspaces(
  query: ManagedWorkspacesQuery = {},
  signal?: AbortSignal,
): Promise<ManagedWorkspacesResponse> {
  const search = buildQuery({
    instance_id: query.instanceId,
    workspace_id: query.workspaceId,
    q: query.search,
    limit: query.limit,
    offset: query.offset,
  })
  return requestJson<ManagedWorkspacesResponse>(`/api/workspaces${search}`, { signal })
}

export interface ManagedWorkspacesSnapshot {
  refreshed_at?: string
  workspaces: ManagedWorkspace[]
  total: number
}

export async function fetchAllManagedWorkspaces(
  instanceId?: string,
  search?: string,
  signal?: AbortSignal,
): Promise<ManagedWorkspacesSnapshot> {
  const first = await fetchManagedWorkspaces(
    { instanceId, search, limit: MAX_PAGE_LIMIT, offset: 0 },
    signal,
  )
  const workspaces = [...(first.workspaces ?? [])]
  let offset = workspaces.length
  while (workspaces.length < first.total && offset < first.total) {
    const page = await fetchManagedWorkspaces(
      { instanceId, search, limit: MAX_PAGE_LIMIT, offset },
      signal,
    )
    const batch = page.workspaces ?? []
    if (batch.length === 0) {
      break
    }
    workspaces.push(...batch)
    offset += batch.length
  }
  return { refreshed_at: first.refreshed_at, workspaces, total: first.total }
}

export function fetchManagedMembers(
  query: ManagedMembersQuery = {},
  signal?: AbortSignal,
): Promise<ManagedMembersResponse> {
  const search = buildQuery({
    instance_id: query.instanceId,
    workspace_id: query.workspaceId,
    q: query.search,
    limit: query.limit,
    offset: query.offset,
  })
  return requestJson<ManagedMembersResponse>(`/api/members${search}`, { signal })
}

export interface ManagedMembersSnapshot {
  refreshed_at?: string
  members: ManagedMember[]
  total: number
}

export async function fetchAllManagedMembers(
  instanceId?: string,
  workspaceId?: string,
  search?: string,
  signal?: AbortSignal,
): Promise<ManagedMembersSnapshot> {
  const first = await fetchManagedMembers(
    { instanceId, workspaceId, search, limit: MAX_PAGE_LIMIT, offset: 0 },
    signal,
  )
  const members = [...(first.members ?? [])]
  let offset = members.length
  while (members.length < first.total && offset < first.total) {
    const page = await fetchManagedMembers(
      { instanceId, workspaceId, search, limit: MAX_PAGE_LIMIT, offset },
      signal,
    )
    const batch = page.members ?? []
    if (batch.length === 0) {
      break
    }
    members.push(...batch)
    offset += batch.length
  }
  return { refreshed_at: first.refreshed_at, members, total: first.total }
}

export async function fetchAllAutopilots(
  instanceId?: string,
  signal?: AbortSignal,
): Promise<{ refreshed_at?: string; autopilots: AutopilotDefinition[]; total: number }> {
  const query = buildQuery({ instance_id: instanceId, limit: MAX_PAGE_LIMIT, offset: 0 })
  const first = await requestJson<AutopilotsResponse>(`/api/autopilots${query}`, { signal })
  const autopilots = [...(first.autopilots ?? [])]
  let offset = autopilots.length
  while (autopilots.length < first.total && offset < first.total) {
    const nextQuery = buildQuery({
      instance_id: instanceId,
      limit: MAX_PAGE_LIMIT,
      offset,
    })
    const page = await requestJson<AutopilotsResponse>(`/api/autopilots${nextQuery}`, { signal })
    const batch = page.autopilots ?? []
    if (batch.length === 0) {
      break
    }
    autopilots.push(...batch)
    offset += batch.length
  }
  return { refreshed_at: first.refreshed_at, autopilots, total: first.total }
}

export function deleteWorkspace(
  input: DeleteWorkspaceInput,
): Promise<{ requestId: string | null }> {
  const base = `/api/instances/${enc(input.instanceId)}/workspaces/${enc(input.workspaceId)}`
  return requestVoid(base, {
    method: 'DELETE',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({
      confirm: {
        action: 'delete_workspace',
        workspace_id: input.workspaceId,
      },
    }),
  })
}

export function removeMember(input: RemoveMemberInput): Promise<{ requestId: string | null }> {
  const path = `/api/instances/${enc(input.instanceId)}/workspaces/${enc(input.workspaceId)}/members/${enc(input.memberId)}`
  return requestVoid(path, {
    method: 'DELETE',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({
      confirm: {
        action: 'remove_member',
        workspace_id: input.workspaceId,
        member_id: input.memberId,
      },
    }),
  })
}

export function changeMemberRole(input: ChangeMemberRoleInput): Promise<ChangeMemberRoleResponse> {
  const path = `/api/instances/${enc(input.instanceId)}/workspaces/${enc(input.workspaceId)}/members/${enc(input.memberId)}`
  return requestJson<ChangeMemberRoleResponse>(path, {
    method: 'PATCH',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({
      role: input.role,
      confirm: {
        action: 'change_role',
        workspace_id: input.workspaceId,
        member_id: input.memberId,
        role: input.role,
      },
    }),
  })
}

export function triggerAutopilot(input: TriggerAutopilotInput): Promise<TriggerAutopilotResponse> {
  const path = `/api/instances/${enc(input.instanceId)}/workspaces/${enc(input.workspaceId)}/autopilots/${enc(input.autopilotId)}/trigger`
  return requestJson<TriggerAutopilotResponse>(path, {
    method: 'POST',
    headers: {
      'Idempotency-Key': input.idempotencyKey,
    },
  })
}

export function createIdempotencyKey(): string {
  if (typeof crypto !== 'undefined' && typeof crypto.randomUUID === 'function') {
    return `hub-web-${crypto.randomUUID()}`
  }
  const bytes = new Uint8Array(16)
  if (typeof crypto !== 'undefined' && typeof crypto.getRandomValues === 'function') {
    crypto.getRandomValues(bytes)
  } else {
    for (let index = 0; index < bytes.length; index += 1) {
      bytes[index] = Math.floor(Math.random() * 256)
    }
  }
  const hex = Array.from(bytes, (byte) => byte.toString(16).padStart(2, '0')).join('')
  return `hub-web-${Date.now().toString(36)}-${hex}`
}

export function isAssignableMemberRole(role: string): role is MemberRole {
  return ASSIGNABLE_MEMBER_ROLES.includes(role as MemberRole)
}
