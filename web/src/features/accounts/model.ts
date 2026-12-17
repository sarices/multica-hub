import type { StatusMeta } from '../../lib/format'
import type { ManagedMember } from '../management/api'
import { memberRoleMeta } from '../management/model'
import { fetchAccounts, type Account, type AccountMembership } from './api'

export const ACCOUNT_ROLE_FILTER_OPTIONS: Array<{ value: string; label: string }> = [
  { value: 'owner', label: 'Owner' },
  { value: 'admin', label: 'Admin' },
  { value: 'member', label: 'Member' },
  { value: 'guest', label: 'Guest' },
]

export const ACCOUNT_STATUS_FILTER_OPTIONS: Array<{ value: string; label: string }> = [
  { value: 'active', label: 'active（正常）' },
  { value: 'deleted', label: 'deleted（已删除）' },
]

const statusMetaMap: Record<string, StatusMeta> = {
  active: { label: 'active', tone: 'success' },
  deleted: { label: 'deleted', tone: 'neutral' },
}

export function accountStatusMeta(status?: string): StatusMeta {
  const raw = (status ?? '').trim()
  return statusMetaMap[raw.toLowerCase()] ?? { label: raw || '未知状态', tone: 'neutral' }
}

const instanceErrorMetaMap: Record<string, StatusMeta> = {
  version_not_supported: { label: '版本不支持', tone: 'warning' },
  instance_unavailable: { label: '实例不可用', tone: 'danger' },
  instance_credentials_invalid: { label: '实例凭据无效', tone: 'danger' },
  instance_db_timeout: { label: '数据库超时', tone: 'danger' },
  instance_db_unavailable: { label: '数据库不可用', tone: 'danger' },
  request_cancelled: { label: '请求已取消', tone: 'neutral' },
}

export function instanceErrorMeta(code?: string): StatusMeta {
  const raw = (code ?? '').trim()
  return (
    instanceErrorMetaMap[raw.toLowerCase()] ?? { label: raw || '未知错误', tone: 'neutral' }
  )
}

export function accountDisplayName(account: Account): string {
  const name = account.name?.trim()
  if (name) {
    return name
  }
  const email = account.email?.trim() ?? ''
  if (email && !/^deleted-[0-9a-f-]+@deleted\.invalid$/i.test(email)) {
    return email
  }
  return '已删除账号'
}

export function accountInitials(account: Account): string {
  const name = accountDisplayName(account).trim()
  if (!name) {
    return '?'
  }
  const chars = Array.from(name)
  if (chars.length === 1) {
    return chars[0]!.toUpperCase()
  }
  const first = chars[0] ?? ''
  const second = chars[1] ?? ''
  if (/[A-Za-z]/.test(first) && /[A-Za-z]/.test(second)) {
    return `${first}${second}`.toUpperCase()
  }
  if (/[A-Za-z]/.test(first) && !/[A-Za-z]/.test(second)) {
    return first.toUpperCase()
  }
  return chars.length >= 2 ? `${chars[0]}${chars[1]}` : first.toUpperCase()
}

const avatarTones = ['indigo', 'sky', 'emerald', 'amber', 'rose', 'violet']

export function accountAvatarTone(account: Account): string {
  const seed = `${account.instance_id}:${account.id}:${account.email ?? ''}:${account.name ?? ''}`
  let hash = 0
  for (let index = 0; index < seed.length; index += 1) {
    hash = (hash * 31 + seed.charCodeAt(index)) >>> 0
  }
  return avatarTones[hash % avatarTones.length] ?? 'indigo'
}

export function membershipWorkspaceName(membership: AccountMembership): string {
  return membership.workspace_name?.trim() || membership.workspace_id || '—'
}

export function membershipRoleMeta(membership: AccountMembership): StatusMeta {
  return memberRoleMeta(membership.role)
}

/**
 * Adapts an account membership to the M3 member shape so the existing
 * MemberRoleDialog / MemberRemoveDialog and write endpoints can be reused.
 * The write routes use memberships[].member_id, never the account id/user_id.
 */
export function toManagedMember(account: Account, membership: AccountMembership): ManagedMember {
  return {
    id: membership.member_id,
    instance_id: account.instance_id,
    instance_name: account.instance_name,
    workspace_id: membership.workspace_id,
    workspace_name: membership.workspace_name,
    user_id: account.id,
    role: membership.role,
    name: account.name,
    email: account.email,
    created_at: membership.created_at,
  }
}

export async function lookupAccount(
  instanceId: string,
  userId: string,
  signal?: AbortSignal,
): Promise<
  | { state: 'found'; account: Account }
  | { state: 'missing' }
  | { state: 'unknown' }
> {
  try {
    const response = await fetchAccounts(
      { instanceId, q: userId, limit: 500, offset: 0 },
      signal,
    )
    const account = (response.accounts ?? []).find(
      (item) => item.id === userId && item.instance_id === instanceId,
    )
    if (!account) {
      return { state: 'missing' }
    }
    return { state: 'found', account }
  } catch {
    return { state: 'unknown' }
  }
}
