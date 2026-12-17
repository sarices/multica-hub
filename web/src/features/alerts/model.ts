import { anomalyTypeLabel, type StatusMeta } from '../../lib/format'

export interface AlertOption {
  value: string
  label: string
}

export const ALERT_KIND_OPTIONS: AlertOption[] = [
  { value: 'triggered', label: '触发告警' },
  { value: 'test', label: '测试发送' },
]

export const ALERT_CHANNEL_OPTIONS: AlertOption[] = [
  { value: 'side_chat', label: 'Side Chat' },
  { value: 'email', label: '邮件' },
]

export const ALERT_DELIVERY_STATUS_OPTIONS: AlertOption[] = [
  { value: 'pending', label: '待发送' },
  { value: 'sent', label: '已发送' },
  { value: 'failed', label: '失败' },
  { value: 'skipped', label: '已跳过' },
]

export const ALERT_INCIDENT_TYPE_OPTIONS: AlertOption[] = [
  { value: 'autopilot_run_failed', label: 'Autopilot 运行失败' },
  { value: 'runtime_offline', label: '运行时离线' },
  { value: 'task_stale', label: '任务停滞' },
]

export const ALERT_SEVERITY_OPTIONS: AlertOption[] = [
  { value: 'error', label: '严重（error）' },
  { value: 'warning', label: '警告（warning）' },
]

export const ALERT_INCIDENT_ACTIVE_OPTIONS: AlertOption[] = [
  { value: 'true', label: '活跃' },
  { value: 'false', label: '已恢复' },
]

const kindMetaMap: Record<string, StatusMeta> = {
  triggered: { label: '触发告警', tone: 'danger' },
  test: { label: '测试发送', tone: 'info' },
}

export function alertKindMeta(kind?: string): StatusMeta {
  const raw = (kind ?? '').trim()
  return kindMetaMap[raw.toLowerCase()] ?? { label: raw || '未知事件', tone: 'neutral' }
}

export function alertKindLabel(kind?: string): string {
  return alertKindMeta(kind).label
}

const channelLabelMap: Record<string, string> = {
  side_chat: 'Side Chat',
  email: '邮件',
}

export function alertChannelLabel(channel?: string): string {
  const raw = (channel ?? '').trim()
  return channelLabelMap[raw.toLowerCase()] ?? (raw || '未知渠道')
}

const deliveryStatusMetaMap: Record<string, StatusMeta> = {
  pending: { label: '待发送', tone: 'info' },
  sent: { label: '已发送', tone: 'success' },
  failed: { label: '失败', tone: 'danger' },
  skipped: { label: '已跳过', tone: 'neutral' },
}

export function alertDeliveryStatusMeta(status?: string): StatusMeta {
  const raw = (status ?? '').trim()
  return (
    deliveryStatusMetaMap[raw.toLowerCase()] ?? { label: raw || '未知状态', tone: 'neutral' }
  )
}

const severityMetaMap: Record<string, StatusMeta> = {
  error: { label: '严重', tone: 'danger' },
  warning: { label: '警告', tone: 'warning' },
}

export function alertSeverityMeta(severity?: string): StatusMeta {
  const raw = (severity ?? '').trim()
  return severityMetaMap[raw.toLowerCase()] ?? { label: raw || '—', tone: 'neutral' }
}

export function alertIncidentStatusMeta(active: boolean): StatusMeta {
  return active
    ? { label: '活跃', tone: 'danger' }
    : { label: '已恢复', tone: 'success' }
}

export function alertIncidentTypeLabel(type?: string): string {
  const raw = (type ?? '').trim()
  return raw ? anomalyTypeLabel(raw) : '—'
}

const providerLabelMap: Record<string, string> = {
  resend: 'Resend',
  smtp: 'SMTP',
}

export function alertEmailProviderLabel(provider?: string): string {
  const raw = (provider ?? '').trim()
  if (!raw) {
    return '—'
  }
  return providerLabelMap[raw.toLowerCase()] ?? raw
}

function parseAlertDate(value?: string | null): Date | null {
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

export function formatAlertDateTime(value?: string | null): string {
  const date = parseAlertDate(value)
  if (!date) {
    return '—'
  }
  return `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())} ${pad(date.getHours())}:${pad(date.getMinutes())}:${pad(date.getSeconds())}`
}
