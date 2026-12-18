import type { AuditEntry } from './api'
import {
  auditActionLabel,
  auditOutcomeMeta,
  formatAuditFinishedAt,
  formatAuditTime,
} from './format'
import { StatusBadge } from '../../components/StatusBadge'

interface AuditLogsTableProps {
  entries: AuditEntry[]
  busy?: boolean
}

export function AuditLogsTable({ entries, busy = false }: AuditLogsTableProps) {
  return (
    <div className="table-scroll audit-table-scroll" aria-busy={busy}>
      <table className="data-table audit-table">
        <thead>
          <tr>
            <th scope="col">开始时间</th>
            <th scope="col">操作类型</th>
            <th scope="col">结果</th>
            <th scope="col">来源 IP</th>
            <th scope="col">实例</th>
            <th scope="col">工作区 / 目标</th>
            <th scope="col">角色</th>
            <th scope="col">request_id</th>
            <th scope="col">上游状态 / 错误码</th>
            <th scope="col">错误摘要</th>
          </tr>
        </thead>
        <tbody>
          {entries.map((entry, index) => (
            <AuditRow key={`${entry.id || entry.request_id || 'audit'}-${index}`} entry={entry} />
          ))}
        </tbody>
      </table>
    </div>
  )
}

function AuditRow({ entry }: { entry: AuditEntry }) {
  const outcomeKey = (entry.outcome ?? '').trim().toLowerCase()
  const outcomeMeta = auditOutcomeMeta(entry.outcome)
  const rowClass =
    outcomeKey === 'failed'
      ? 'audit-row audit-row-failed'
      : outcomeKey === 'unknown'
        ? 'audit-row audit-row-unknown'
        : 'audit-row'

  const finishedLabel = formatAuditFinishedAt(entry.started_at, entry.finished_at)

  const instanceName = entry.instance_name?.trim() || ''
  const instanceId = entry.instance_id?.trim() || ''
  const instanceLabel = instanceName || instanceId || '—'
  const showInstanceId = Boolean(instanceName && instanceId && instanceName !== instanceId)

  const targetName = entry.target_name?.trim() || ''
  const targetId = entry.target_id?.trim() || ''
  const targetType = entry.target_type?.trim() || ''
  const workspaceId = entry.workspace_id?.trim() || ''
  const targetPrimary = targetName || targetId || workspaceId || '—'
  const targetMeta: string[] = []
  if (targetName && targetId && targetId !== targetName) {
    targetMeta.push(targetType ? `${targetType} · ${targetId}` : targetId)
  } else if (targetType) {
    targetMeta.push(targetType)
  }
  if (workspaceId && workspaceId !== targetPrimary) {
    targetMeta.push(`工作区 ${workspaceId}`)
  }

  const role = entry.role?.trim() || ''

  const upstreamChips: string[] = []
  if (
    typeof entry.upstream_status === 'number' &&
    Number.isFinite(entry.upstream_status) &&
    entry.upstream_status > 0
  ) {
    upstreamChips.push(`上游 ${entry.upstream_status}`)
  }
  const upstreamCode = entry.upstream_code?.trim() || ''
  if (upstreamCode) {
    upstreamChips.push(`上游码 ${upstreamCode}`)
  }
  const errorCode = entry.error_code?.trim() || ''
  if (errorCode) {
    upstreamChips.push(`错误码 ${errorCode}`)
  }

  const hasErrorSummary = Boolean(entry.error_summary?.trim())

  return (
    <tr className={rowClass}>
      <td>
        <div className="audit-time-cell">
          <span className="audit-time">{formatAuditTime(entry.started_at)}</span>
          {finishedLabel ? <span className="audit-time-sub">{finishedLabel}</span> : null}
        </div>
      </td>
      <td>
        <span className="audit-action-label">{auditActionLabel(entry.action)}</span>
      </td>
      <td>
        <StatusBadge label={outcomeMeta.label} tone={outcomeMeta.tone} dot />
      </td>
      <td>
        {entry.client_ip?.trim() ? (
          <code className="audit-mono">{entry.client_ip}</code>
        ) : (
          <span className="cell-placeholder">—</span>
        )}
      </td>
      <td>
        <div className="audit-cell-stack">
          <span className="audit-instance-name">{instanceLabel}</span>
          {showInstanceId ? <code className="audit-cell-sub audit-mono">{instanceId}</code> : null}
        </div>
      </td>
      <td>
        <div className="audit-cell-stack">
          <span className="audit-target-name">{targetPrimary}</span>
          {targetMeta.length > 0 ? (
            <span className="audit-cell-sub">{targetMeta.join(' · ')}</span>
          ) : null}
        </div>
      </td>
      <td>
        {role ? <span className="workspace-chip">{role}</span> : <span className="cell-placeholder">—</span>}
      </td>
      <td>
        {entry.request_id?.trim() ? (
          <code className="audit-mono audit-request-id" title={entry.request_id}>
            {entry.request_id}
          </code>
        ) : (
          <span className="cell-placeholder">—</span>
        )}
      </td>
      <td>
        {upstreamChips.length > 0 ? (
          <div className="audit-code-list">
            {upstreamChips.map((chip) => (
              <span className="audit-code-chip" key={chip}>
                {chip}
              </span>
            ))}
          </div>
        ) : (
          <span className="cell-placeholder">—</span>
        )}
      </td>
      <td>
        {hasErrorSummary ? (
          <span className="audit-error-summary">{entry.error_summary}</span>
        ) : (
          <span className="cell-placeholder">—</span>
        )}
      </td>
    </tr>
  )
}
