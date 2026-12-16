import type { InstanceSummary } from '../../lib/api'
import { formatDateTime, type StatusMeta } from '../../lib/format'

export const INSTANCES_PAGE_SIZE = 10

export interface InstanceStats {
  loaded: number
  total: number
  healthy: number
  error: number
  pending: number
  unsupported: number
  unknown: number
}

export interface AutopilotMeta extends StatusMeta {
  detail: string
}

export type PageItem = number | 'ellipsis'

export function normalizeInstanceStatus(status?: string): string {
  return status?.trim().toLowerCase() ?? ''
}

export function hasInstanceCounts(instance: InstanceSummary): boolean {
  const status = normalizeInstanceStatus(instance.status)
  return status !== 'pending' && status !== 'unsupported'
}

export function summarizeInstances(
  instances: InstanceSummary[],
  total = instances.length,
): InstanceStats {
  const stats: InstanceStats = {
    loaded: instances.length,
    total: Math.max(total, 0),
    healthy: 0,
    error: 0,
    pending: 0,
    unsupported: 0,
    unknown: 0,
  }

  for (const instance of instances) {
    switch (normalizeInstanceStatus(instance.status)) {
      case 'ok':
        stats.healthy += 1
        break
      case 'error':
        stats.error += 1
        break
      case 'pending':
        stats.pending += 1
        break
      case 'unsupported':
        stats.unsupported += 1
        break
      default:
        if (instance.healthy) {
          stats.healthy += 1
        } else {
          stats.unknown += 1
        }
    }
  }

  return stats
}

export function matchesInstanceSearch(instance: InstanceSummary, rawQuery: string): boolean {
  const query = rawQuery.trim().toLowerCase()
  if (!query) {
    return true
  }
  const haystack = [instance.name, instance.api_url, instance.version, instance.id]
  return haystack.some(
    (field) => typeof field === 'string' && field.toLowerCase().includes(query),
  )
}

export function autopilotStatusMeta(instance: InstanceSummary): AutopilotMeta {
  const counts = instance.counts
  const total = counts?.autopilots ?? 0
  const active = counts?.autopilots_active ?? 0
  const paused = counts?.autopilots_paused ?? 0
  const detail =
    total > 0
      ? `共 ${total} 个 Autopilot · 启用 ${active} · 暂停 ${paused}`
      : '未配置 Autopilot'

  switch (normalizeInstanceStatus(instance.status)) {
    case 'ok':
      if (total === 0) {
        return { label: '未开启', tone: 'neutral', detail }
      }
      if (active > 0) {
        return { label: '已开启', tone: 'info', detail }
      }
      if (paused > 0) {
        return { label: '已暂停', tone: 'warning', detail }
      }
      return { label: '已配置', tone: 'neutral', detail }
    case 'error':
      return { label: '离线', tone: 'danger', detail }
    case 'pending':
      return { label: '待同步', tone: 'neutral', detail }
    case 'unsupported':
      return { label: '不支持', tone: 'warning', detail }
    default:
      return { label: '未知', tone: 'neutral', detail }
  }
}

export function formatInstanceVersion(version?: string): string {
  const trimmed = version?.trim() ?? ''
  if (!trimmed) {
    return '—'
  }
  return /^v/i.test(trimmed) ? trimmed : `v${trimmed}`
}

export function safeExternalUrl(raw?: string): string | null {
  const trimmed = raw?.trim() ?? ''
  if (!trimmed) {
    return null
  }
  try {
    const parsed = new URL(trimmed)
    if (parsed.protocol === 'http:' || parsed.protocol === 'https:') {
      return parsed.toString()
    }
  } catch {
    return null
  }
  return null
}

export function syncTimeTitle(instance: InstanceSummary): string {
  const parts: string[] = []
  parts.push(
    instance.fetched_at
      ? `上次成功同步：${formatDateTime(instance.fetched_at)}`
      : '尚无成功同步记录',
  )
  if (instance.attempted_at) {
    parts.push(`最近尝试：${formatDateTime(instance.attempted_at)}`)
  }
  if (instance.error) {
    parts.push(`错误：${instance.error}`)
  }
  return parts.join(' · ')
}

export function buildPageItems(current: number, totalPages: number): PageItem[] {
  const total = Math.max(1, totalPages)
  const page = Math.min(Math.max(1, current), total)
  if (total <= 7) {
    return Array.from({ length: total }, (_, index) => index + 1)
  }

  const items: PageItem[] = [1]
  const start = page <= 3 ? 2 : Math.min(total - 3, page - 1)
  const end = page >= total - 2 ? total - 1 : Math.max(4, page + 1)
  if (start > 2) {
    items.push('ellipsis')
  }
  for (let value = start; value <= end; value += 1) {
    items.push(value)
  }
  if (end < total - 1) {
    items.push('ellipsis')
  }
  items.push(total)
  return items
}
