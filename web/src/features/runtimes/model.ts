import type { Runtime } from '../../lib/api'
import { runtimeStatusMeta, type StatusMeta } from '../../lib/format'

export const ALL_RUNTIMES_STATUS = ''
export const RUNTIMES_PAGE_SIZE = 5

const EXECUTING_STATUSES = new Set(['busy', 'running', 'executing'])

const providerLabels: Record<string, string> = {
  claude: 'Claude',
  claude_code: 'Claude Code',
  codex: 'Codex',
  openai: 'OpenAI',
  pi: 'Pi',
  gemini: 'Gemini',
  opencode: 'OpenCode',
  cursor: 'Cursor',
}

const avatarTones = ['indigo', 'sky', 'emerald', 'amber', 'violet', 'slate'] as const

export type RuntimeAvatarTone = (typeof avatarTones)[number]

export interface RuntimeSummary {
  total: number
  online: number
  offline: number
  executing: number
}

export interface RuntimeStatusOption {
  value: string
  label: string
}

export interface RuntimeQuery {
  search: string
  status: string
}

export interface RuntimePage<T> {
  items: T[]
  page: number
  totalPages: number
  total: number
  pageSize: number
}

const baseStatusOptions: RuntimeStatusOption[] = [
  { value: 'online', label: '在线' },
  { value: 'offline', label: '离线' },
  { value: 'busy', label: '执行中' },
]

export function normalizeRuntimeStatus(status: string): string {
  return status.trim().toLowerCase()
}

export function isExecutingRuntime(runtime: Runtime): boolean {
  return EXECUTING_STATUSES.has(normalizeRuntimeStatus(runtime.status))
}

export function isOnlineRuntime(runtime: Runtime): boolean {
  const status = normalizeRuntimeStatus(runtime.status)
  return runtime.online || status === 'online' || isExecutingRuntime(runtime)
}

export function isOfflineRuntime(runtime: Runtime): boolean {
  return !isOnlineRuntime(runtime)
}

export function runtimeStatusDisplay(runtime: Runtime): StatusMeta {
  if (isExecutingRuntime(runtime)) {
    return runtimeStatusMeta('busy')
  }
  return runtimeStatusMeta(runtime.status)
}

export function summarizeRuntimes(runtimes: Runtime[]): RuntimeSummary {
  let online = 0
  let offline = 0
  let executing = 0
  for (const runtime of runtimes) {
    if (isOnlineRuntime(runtime)) {
      online += 1
    } else {
      offline += 1
    }
    if (isExecutingRuntime(runtime)) {
      executing += 1
    }
  }
  return { total: runtimes.length, online, offline, executing }
}

function runtimeSearchValues(runtime: Runtime): Array<string | undefined> {
  return [
    runtime.name,
    runtime.custom_name,
    runtime.id,
    runtime.instance_id,
    runtime.instance_name,
    runtime.workspace_id,
    runtime.workspace_name,
    runtime.provider,
    runtime.runtime_mode,
    runtime.daemon_id,
    runtime.device_info,
    runtime.status,
    runtimeStatusDisplay(runtime).label,
    ...(runtime.agent_names ?? []),
  ]
}

export function runtimeMatchesSearch(runtime: Runtime, query: string): boolean {
  const needle = query.trim().toLowerCase()
  if (!needle) {
    return true
  }
  return runtimeSearchValues(runtime).some((value) => value?.toLowerCase().includes(needle))
}

export function runtimeMatchesStatus(runtime: Runtime, statusFilter: string): boolean {
  if (!statusFilter) {
    return true
  }
  const key = normalizeRuntimeStatus(statusFilter)
  if (key === 'online') {
    return isOnlineRuntime(runtime)
  }
  if (key === 'offline') {
    return isOfflineRuntime(runtime)
  }
  if (key === 'busy') {
    return isExecutingRuntime(runtime)
  }
  return normalizeRuntimeStatus(runtime.status) === key
}

export function runtimeName(runtime: Runtime): string {
  const name = (runtime.custom_name || runtime.name || '').trim()
  return name || runtime.id || '未知运行时'
}

function runtimeHeartbeatTimestamp(runtime: Runtime): number | null {
  if (!runtime.last_seen_at) {
    return null
  }
  const timestamp = new Date(runtime.last_seen_at).getTime()
  return Number.isNaN(timestamp) ? null : timestamp
}

export function sortRuntimesByHeartbeat(runtimes: Runtime[]): Runtime[] {
  return [...runtimes].sort((left, right) => {
    const leftTime = runtimeHeartbeatTimestamp(left)
    const rightTime = runtimeHeartbeatTimestamp(right)
    if (leftTime !== rightTime) {
      if (leftTime === null) {
        return 1
      }
      if (rightTime === null) {
        return -1
      }
      return rightTime - leftTime
    }
    const nameDiff = runtimeName(left).localeCompare(runtimeName(right), 'zh-CN')
    if (nameDiff !== 0) {
      return nameDiff
    }
    return left.id.localeCompare(right.id)
  })
}

export function runtimeStatusOptions(
  runtimes: Runtime[],
  selectedStatus: string = '',
): RuntimeStatusOption[] {
  const options = [...baseStatusOptions]
  const seen = new Set(options.map((option) => option.value))
  for (const runtime of runtimes) {
    const key = normalizeRuntimeStatus(runtime.status)
    if (!key || seen.has(key) || EXECUTING_STATUSES.has(key)) {
      continue
    }
    seen.add(key)
    options.push({ value: key, label: runtimeStatusMeta(runtime.status).label })
  }
  const selectedKey = normalizeRuntimeStatus(selectedStatus)
  if (selectedKey && !seen.has(selectedKey)) {
    options.push({ value: selectedKey, label: runtimeStatusMeta(selectedKey).label })
  }
  return options
}

export function queryRuntimes(runtimes: Runtime[], query: RuntimeQuery): Runtime[] {
  const filtered = runtimes.filter(
    (runtime) =>
      runtimeMatchesStatus(runtime, query.status) && runtimeMatchesSearch(runtime, query.search),
  )
  return sortRuntimesByHeartbeat(filtered)
}

export function paginateRuntimes<T>(
  items: T[],
  requestedPage: number,
  pageSize: number = RUNTIMES_PAGE_SIZE,
): RuntimePage<T> {
  const total = items.length
  const totalPages = Math.max(1, Math.ceil(total / pageSize))
  const safePage = Math.min(Math.max(1, Math.floor(requestedPage) || 1), totalPages)
  const start = (safePage - 1) * pageSize
  return {
    items: items.slice(start, start + pageSize),
    page: safePage,
    totalPages,
    total,
    pageSize,
  }
}

export function paginationItems(currentPage: number, totalPages: number): Array<number | 'ellipsis'> {
  if (totalPages <= 7) {
    return Array.from({ length: totalPages }, (_, index) => index + 1)
  }
  const pages: Array<number | 'ellipsis'> = [1]
  const start = Math.max(2, currentPage - 1)
  const end = Math.min(totalPages - 1, currentPage + 1)
  if (start > 2) {
    pages.push('ellipsis')
  }
  for (let page = start; page <= end; page += 1) {
    pages.push(page)
  }
  if (end < totalPages - 1) {
    pages.push('ellipsis')
  }
  pages.push(totalPages)
  return pages
}

export function runtimeSystemLabel(runtime: Runtime): string {
  const provider = runtime.provider?.trim()
  if (provider) {
    return providerLabels[provider.toLowerCase()] ?? provider
  }
  const mode = runtime.runtime_mode?.trim()
  if (!mode) {
    return ''
  }
  const key = mode.toLowerCase()
  if (key === 'daemon') {
    return 'Daemon'
  }
  if (key === 'cloud') {
    return 'Cloud'
  }
  return mode
}

export function runtimeMonogram(runtime: Runtime): string {
  const source = (runtime.provider?.trim() || runtimeName(runtime)).trim()
  const first = Array.from(source)[0]
  return first ? first.toUpperCase() : 'R'
}

export function runtimeAvatarTone(runtime: Runtime): RuntimeAvatarTone {
  const provider = (runtime.provider || '').toLowerCase()
  if (provider.includes('claude')) {
    return 'indigo'
  }
  if (provider.includes('codex') || provider.includes('openai')) {
    return 'slate'
  }
  if (provider === 'pi') {
    return 'emerald'
  }
  if (provider.includes('gemini')) {
    return 'sky'
  }
  if (provider.includes('cursor')) {
    return 'violet'
  }
  let hash = 0
  for (const char of runtimeName(runtime)) {
    hash = (hash * 31 + (char.codePointAt(0) ?? 0)) >>> 0
  }
  return avatarTones[hash % avatarTones.length]
}
