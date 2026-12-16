import type { StatusMeta } from '../../lib/format'
import type { AutopilotRunCounts } from './api'

const runStatusMap: Record<string, StatusMeta> = {
  completed: { label: '成功', tone: 'success' },
  issue_created: { label: '已创建任务', tone: 'violet' },
  running: { label: '运行中', tone: 'info' },
  failed: { label: '失败', tone: 'danger' },
  skipped: { label: '已跳过', tone: 'neutral' },
  pending: { label: '等待中', tone: 'neutral' },
}

export function normalizeRunStatus(status?: string): string {
  return (status ?? '').trim().toLowerCase()
}

export function autopilotRunStatusMeta(status?: string): StatusMeta {
  const key = normalizeRunStatus(status)
  const known = runStatusMap[key]
  if (known) {
    return known
  }
  return {
    label: status?.trim() || '未知状态',
    tone: 'neutral',
  }
}

export interface RunStatusOption {
  value: string
  label: string
}

const baseStatusFilters: RunStatusOption[] = [
  { value: 'all', label: '全部' },
  { value: 'completed', label: '成功' },
  { value: 'failed', label: '失败' },
  { value: 'running', label: '运行中' },
  { value: 'skipped', label: '已跳过' },
]

export function visibleStatusFilters(
  activeStatus: string,
  counts: AutopilotRunCounts | null,
): RunStatusOption[] {
  const showIssueCreated = (counts?.issue_created ?? 0) > 0 || activeStatus === 'issue_created'
  if (!showIssueCreated) {
    return baseStatusFilters
  }
  const options = [...baseStatusFilters]
  options.splice(2, 0, { value: 'issue_created', label: '已创建任务' })
  return options
}

export function filterCount(
  counts: AutopilotRunCounts | null,
  value: string,
): number | undefined {
  if (!counts) {
    return undefined
  }
  if (value === 'all') {
    return counts.all
  }
  if (value in counts) {
    return counts[value as keyof AutopilotRunCounts]
  }
  return undefined
}

const triggerSourceLabels: Record<string, string> = {
  schedule: '定时调度',
  manual: '手动',
  webhook: 'Webhook',
  api: 'API',
}

export function triggerSourceLabel(source?: string): string {
  const key = (source ?? '').trim().toLowerCase()
  if (!key) {
    return '—'
  }
  return triggerSourceLabels[key] ?? source!.trim()
}

function pad(value: number): string {
  return String(value).padStart(2, '0')
}

export function formatRunTimestamp(value?: string | null): string {
  if (!value) {
    return '—'
  }
  const date = new Date(value)
  if (Number.isNaN(date.getTime()) || date.getUTCFullYear() <= 1) {
    return '—'
  }
  return `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())} ${pad(date.getHours())}:${pad(date.getMinutes())}:${pad(date.getSeconds())}`
}

export function formatRunDuration(durationMs?: number | null): string | null {
  if (
    durationMs === undefined ||
    durationMs === null ||
    !Number.isFinite(durationMs) ||
    durationMs < 0
  ) {
    return null
  }
  if (durationMs < 1000) {
    return `${Math.round(durationMs)}ms`
  }
  const totalSeconds = Math.round(durationMs / 1000)
  if (totalSeconds < 60) {
    return `${totalSeconds}s`
  }
  const minutes = Math.floor(totalSeconds / 60)
  const seconds = totalSeconds % 60
  if (minutes < 60) {
    return seconds === 0 ? `${minutes}m` : `${minutes}m ${seconds}s`
  }
  const hours = Math.floor(minutes / 60)
  const remainingMinutes = minutes % 60
  return remainingMinutes === 0 ? `${hours}h` : `${hours}h ${remainingMinutes}m`
}
