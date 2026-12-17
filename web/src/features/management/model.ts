import type { StatusMeta } from '../../lib/format'
import type {
  AutopilotDefinition,
  ManagedMember,
  ManagedWorkspace,
  MemberRole,
} from './api'

export const MANAGEMENT_PAGE_SIZE = 20

export const MEMBER_ROLE_OPTIONS: Array<{
  value: MemberRole
  label: string
  description: string
}> = [
  { value: 'owner', label: 'Owner（所有者）', description: '可管理实例与成员，并可删除工作区' },
  { value: 'admin', label: 'Admin（管理员）', description: '可管理成员与成员角色' },
  { value: 'member', label: 'Member（成员）', description: '普通成员，可参与工作区协作' },
]

const roleMetaMap: Record<string, StatusMeta> = {
  owner: { label: 'Owner', tone: 'violet' },
  admin: { label: 'Admin', tone: 'info' },
  member: { label: 'Member', tone: 'success' },
  guest: { label: 'Guest', tone: 'warning' },
}

export function memberRoleMeta(role?: string): StatusMeta {
  const raw = (role ?? '').trim()
  const key = raw.toLowerCase()
  return roleMetaMap[key] ?? { label: raw || '未知角色', tone: 'neutral' }
}

export function memberRoleLabel(role?: string): string {
  return memberRoleMeta(role).label
}

export function memberDisplayName(member: ManagedMember): string {
  return (
    member.name?.trim() ||
    member.email?.trim() ||
    member.user_id?.trim() ||
    member.id?.trim() ||
    '未命名成员'
  )
}

export function memberInitials(member: ManagedMember): string {
  const name = memberDisplayName(member).trim()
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

export function memberAvatarTone(member: ManagedMember): string {
  const seed = `${member.id}:${member.email ?? ''}:${member.name ?? ''}`
  let hash = 0
  for (let index = 0; index < seed.length; index += 1) {
    hash = (hash * 31 + seed.charCodeAt(index)) >>> 0
  }
  return avatarTones[hash % avatarTones.length] ?? 'indigo'
}

export function workspaceDisplayName(workspace: ManagedWorkspace): string {
  return workspace.name?.trim() || workspace.slug?.trim() || workspace.id || '未命名工作区'
}

export function workspaceDisplayId(workspace: ManagedWorkspace): string {
  return workspace.id?.trim() || '—'
}

export function workspaceInstanceName(workspace: ManagedWorkspace): string {
  return workspace.instance_name?.trim() || workspace.instance_id?.trim() || '—'
}

export function matchesWorkspaceSearch(workspace: ManagedWorkspace, rawQuery: string): boolean {
  const query = rawQuery.trim().toLowerCase()
  if (!query) {
    return true
  }
  const haystack = [
    workspace.id,
    workspace.name,
    workspace.slug,
    workspace.description,
    workspace.issue_prefix,
    workspace.instance_id,
    workspace.instance_name,
  ]
    .filter(Boolean)
    .join(' ')
    .toLowerCase()
  return haystack.includes(query)
}

export function matchesMemberSearch(member: ManagedMember, rawQuery: string): boolean {
  const query = rawQuery.trim().toLowerCase()
  if (!query) {
    return true
  }
  const haystack = [
    member.id,
    member.user_id,
    member.name,
    member.email,
    member.role,
    member.workspace_id,
    member.workspace_name,
    member.instance_id,
    member.instance_name,
  ]
    .filter(Boolean)
    .join(' ')
    .toLowerCase()
  return haystack.includes(query)
}

export function matchesMemberRole(member: ManagedMember, roleFilter: string): boolean {
  if (roleFilter === 'all') {
    return true
  }
  return (member.role ?? '').trim().toLowerCase() === roleFilter
}

export function autopilotStatusMeta(status?: string): StatusMeta {
  const raw = (status ?? '').trim()
  switch (raw.toLowerCase()) {
    case 'active':
      return { label: 'Active', tone: 'success' }
    case 'paused':
      return { label: 'Paused', tone: 'warning' }
    case 'archived':
      return { label: 'Archived', tone: 'neutral' }
    default:
      return { label: raw || '未知状态', tone: 'neutral' }
  }
}

export function isAutopilotActive(autopilot: AutopilotDefinition): boolean {
  return (autopilot.status ?? '').trim().toLowerCase() === 'active'
}

export type PageItem = number | 'ellipsis'

export function buildManagementPageItems(current: number, totalPages: number): PageItem[] {
  if (totalPages <= 7) {
    return Array.from({ length: totalPages }, (_, index) => index + 1)
  }
  const pages = new Set<number>([1, totalPages, current - 1, current, current + 1])
  if (current <= 3) {
    pages.add(2)
    pages.add(3)
    pages.add(4)
  }
  if (current >= totalPages - 2) {
    pages.add(totalPages - 1)
    pages.add(totalPages - 2)
    pages.add(totalPages - 3)
  }
  const sorted = [...pages]
    .filter((value) => value >= 1 && value <= totalPages)
    .sort((left, right) => left - right)
  const items: PageItem[] = []
  let previous = 0
  for (const value of sorted) {
    if (value - previous > 1) {
      items.push('ellipsis')
    }
    items.push(value)
    previous = value
  }
  return items
}

export function paginateItems<T>(items: T[], page: number, pageSize: number): T[] {
  const totalPages = Math.max(1, Math.ceil(items.length / pageSize))
  const safePage = Math.min(Math.max(1, page), totalPages)
  const start = (safePage - 1) * pageSize
  return items.slice(start, start + pageSize)
}
