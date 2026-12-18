import type { StatusMeta } from '../../lib/format'

export interface AuditOption {
  value: string
  label: string
}

export const AUDIT_ACTION_OPTIONS: AuditOption[] = [
  { value: 'delete_workspace', label: '删除工作区' },
  { value: 'remove_member', label: '移除成员' },
  { value: 'change_role', label: '修改角色' },
  { value: 'trigger_autopilot', label: '重触发 Autopilot' },
  { value: 'delete_account', label: '删除账号' },
  { value: 'login_failed', label: '登录失败' },
  { value: 'login_locked', label: '登录锁定' },
]

const actionLabelMap: Record<string, string> = Object.fromEntries(
  AUDIT_ACTION_OPTIONS.map((option) => [option.value, option.label]),
)

export function auditActionLabel(action?: string): string {
  const raw = (action ?? '').trim()
  if (!raw) {
    return '—'
  }
  return actionLabelMap[raw.toLowerCase()] ?? raw
}

export const AUDIT_OUTCOME_OPTIONS: AuditOption[] = [
  { value: 'pending', label: '处理中' },
  { value: 'success', label: '成功' },
  { value: 'failed', label: '失败' },
  { value: 'unknown', label: '结果未知' },
]

const outcomeMetaMap: Record<string, StatusMeta> = {
  pending: { label: '处理中', tone: 'info' },
  success: { label: '成功', tone: 'success' },
  failed: { label: '失败', tone: 'danger' },
  unknown: { label: '结果未知', tone: 'violet' },
}

export function auditOutcomeMeta(outcome?: string): StatusMeta {
  const raw = (outcome ?? '').trim()
  if (!raw) {
    return { label: '未知结果', tone: 'neutral' }
  }
  return outcomeMetaMap[raw.toLowerCase()] ?? { label: raw, tone: 'neutral' }
}

function parseAuditDate(value?: string | null): Date | null {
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

export function formatAuditTime(value?: string | null): string {
  const date = parseAuditDate(value)
  if (!date) {
    return '—'
  }
  return `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())} ${pad(date.getHours())}:${pad(date.getMinutes())}:${pad(date.getSeconds())}`
}

export function formatAuditFinishedAt(
  startedAt?: string | null,
  finishedAt?: string | null,
): string | null {
  const finished = parseAuditDate(finishedAt)
  if (!finished) {
    return null
  }
  const started = parseAuditDate(startedAt)
  if (started && started.toDateString() === finished.toDateString()) {
    return `完成 ${pad(finished.getHours())}:${pad(finished.getMinutes())}:${pad(finished.getSeconds())}`
  }
  return `完成 ${formatAuditTime(finishedAt)}`
}
