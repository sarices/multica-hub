import { requestJson, requestVoid } from '../../lib/api'

export type AccountStatus = 'active' | 'deleted'

export const ACCOUNT_ROLE_VALUES = ['owner', 'admin', 'member', 'guest'] as const
export type AccountRole = (typeof ACCOUNT_ROLE_VALUES)[number]

export interface AccountMembership {
  member_id: string
  workspace_id: string
  workspace_name?: string
  role: string
  created_at?: string
}

export interface Account {
  id: string
  instance_id: string
  instance_name: string
  name: string
  email: string
  avatar_url?: string
  status: AccountStatus | string
  deleted_at?: string
  created_at?: string
  updated_at?: string
  memberships: AccountMembership[]
}

export interface InstanceAccountError {
  instance_id: string
  instance_name: string
  code: string
  message: string
}

export interface AccountsResponse {
  accounts: Account[]
  total: number
  limit: number
  offset: number
  instance_errors: InstanceAccountError[]
}

export interface AccountsQuery {
  instanceId?: string
  workspaceId?: string
  role?: string
  status?: string
  q?: string
  limit?: number
  offset?: number
}

export interface DeleteAccountInput {
  instanceId: string
  userId: string
  email: string
}

export function fetchAccounts(
  query: AccountsQuery = {},
  signal?: AbortSignal,
): Promise<AccountsResponse> {
  const params = new URLSearchParams()
  if (query.instanceId) {
    params.set('instance_id', query.instanceId)
  }
  if (query.workspaceId) {
    params.set('workspace_id', query.workspaceId)
  }
  if (query.role) {
    params.set('role', query.role)
  }
  if (query.status) {
    params.set('status', query.status)
  }
  if (query.q) {
    params.set('q', query.q)
  }
  if (query.limit !== undefined) {
    params.set('limit', String(query.limit))
  }
  if (query.offset !== undefined) {
    params.set('offset', String(query.offset))
  }
  const search = params.toString()
  return requestJson<AccountsResponse>(`/api/accounts${search ? `?${search}` : ''}`, {
    signal,
  })
}

export function deleteAccount(input: DeleteAccountInput): Promise<{ requestId: string | null }> {
  const path = `/api/instances/${encodeURIComponent(input.instanceId)}/accounts/${encodeURIComponent(input.userId)}`
  return requestVoid(path, {
    method: 'DELETE',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({
      confirm: {
        action: 'delete_account',
        user_id: input.userId,
        email: input.email,
      },
    }),
  })
}
