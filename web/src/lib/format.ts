export interface StatusMeta {
  label: string
  tone: 'neutral' | 'info' | 'success' | 'warning' | 'danger' | 'violet'
}

const issueStatusMap: Record<string, StatusMeta> = {
  todo: { label: '待办', tone: 'neutral' },
  in_progress: { label: '进行中', tone: 'info' },
  in_review: { label: '待评审', tone: 'warning' },
  blocked: { label: '阻塞', tone: 'danger' },
  done: { label: '已完成', tone: 'success' },
  cancelled: { label: '已取消', tone: 'neutral' },
}

export function issueStatusMeta(status: string, statusName?: string): StatusMeta {
  const key = status.trim().toLowerCase()
  const known = issueStatusMap[key]
  if (known) {
    return statusName ? { ...known, label: known.label } : known
  }
  return {
    label: statusName?.trim() || status.trim() || '未知状态',
    tone: 'neutral',
  }
}

const anomalyTypeLabels: Record<string, string> = {
  autopilot_run_failed: 'Autopilot 运行失败',
  runtime_offline: '运行时离线',
  task_stale: '任务停滞',
}

export function anomalyTypeLabel(type: string): string {
  return anomalyTypeLabels[type] ?? type
}

const anomalySeverityLabels: Record<string, string> = {
  error: '严重',
  warning: '警告',
}

export function anomalySeverityLabel(severity: string): string {
  return anomalySeverityLabels[severity] ?? severity
}

const instanceStatusMap: Record<string, StatusMeta> = {
  ok: { label: '健康', tone: 'success' },
  error: { label: '异常', tone: 'danger' },
  unsupported: { label: '版本不支持', tone: 'warning' },
  pending: { label: '待轮询', tone: 'neutral' },
}

export function instanceStatusMeta(status?: string): StatusMeta {
  const raw = status?.trim() ?? ''
  return instanceStatusMap[raw.toLowerCase()] ?? { label: raw || '未知状态', tone: 'neutral' }
}

const runtimeStatusMap: Record<string, StatusMeta> = {
  online: { label: '在线', tone: 'success' },
  offline: { label: '离线', tone: 'danger' },
  busy: { label: '执行中', tone: 'info' },
}

export function runtimeStatusMeta(status: string): StatusMeta {
  return runtimeStatusMap[status.trim().toLowerCase()] ?? { label: status || '未知', tone: 'neutral' }
}

function parseDate(value?: string | null): Date | null {
  if (!value) {
    return null
  }
  const date = new Date(value)
  if (Number.isNaN(date.getTime()) || date.getUTCFullYear() <= 1) {
    return null
  }
  return date
}

function pad(value: number): string {
  return String(value).padStart(2, '0')
}

export function formatClock(value?: string | null): string {
  const date = parseDate(value)
  if (!date) {
    return '—'
  }
  return `${pad(date.getHours())}:${pad(date.getMinutes())}:${pad(date.getSeconds())}`
}

export function formatDateTime(value?: string | null): string {
  const date = parseDate(value)
  if (!date) {
    return '—'
  }
  return `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())} ${pad(date.getHours())}:${pad(date.getMinutes())}`
}

export function formatShortTime(value?: string | null, now = new Date()): string {
  const date = parseDate(value)
  if (!date) {
    return '—'
  }
  const sameDay =
    date.getFullYear() === now.getFullYear() &&
    date.getMonth() === now.getMonth() &&
    date.getDate() === now.getDate()
  if (sameDay) {
    return `${pad(date.getHours())}:${pad(date.getMinutes())}`
  }
  return `${pad(date.getMonth() + 1)}-${pad(date.getDate())} ${pad(date.getHours())}:${pad(date.getMinutes())}`
}

export function formatRelativeTime(value?: string | null, nowMs = Date.now()): string {
  const date = parseDate(value)
  if (!date) {
    return '—'
  }
  const diffSeconds = Math.round((nowMs - date.getTime()) / 1000)
  if (diffSeconds < 0) {
    const aheadMinutes = Math.floor(Math.abs(diffSeconds) / 60)
    if (aheadMinutes < 1) {
      return '即将'
    }
    return `${aheadMinutes} 分钟后`
  }
  if (diffSeconds < 45) {
    return '刚刚'
  }
  const minutes = Math.floor(diffSeconds / 60)
  if (minutes < 1) {
    return '刚刚'
  }
  if (minutes < 60) {
    return `${minutes} 分钟前`
  }
  const hours = Math.floor(minutes / 60)
  if (hours < 24) {
    return `${hours} 小时前`
  }
  const days = Math.floor(hours / 24)
  if (days < 30) {
    return `${days} 天前`
  }
  return formatDateTime(value)
}

export function formatNumber(value: number): string {
  return new Intl.NumberFormat('zh-CN').format(Number.isFinite(value) ? value : 0)
}
