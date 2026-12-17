import { StatusBadge } from '../../components/StatusBadge'
import type { AlertIncident } from './api'
import { formatDateTime } from '../../lib/format'
import {
  alertIncidentStatusMeta,
  alertIncidentTypeLabel,
  alertSeverityMeta,
} from './model'

interface AlertsIncidentsTableProps {
  incidents: AlertIncident[]
  busy?: boolean
}

export function AlertsIncidentsTable({ incidents, busy = false }: AlertsIncidentsTableProps) {
  return (
    <div className="table-scroll alerts-table-scroll" aria-busy={busy}>
      <table className="data-table alerts-table alerts-incidents-table">
        <thead>
          <tr>
            <th scope="col">状态</th>
            <th scope="col">实例</th>
            <th scope="col">异常类型 / 严重级别</th>
            <th scope="col">标题与详情</th>
            <th scope="col">对象</th>
            <th scope="col">首次发现</th>
            <th scope="col">最近发现</th>
            <th scope="col">恢复时间</th>
          </tr>
        </thead>
        <tbody>
          {incidents.map((incident) => (
            <AlertsIncidentRow key={`${incident.fingerprint}-${incident.instance_id}`} incident={incident} />
          ))}
        </tbody>
      </table>
    </div>
  )
}

function AlertsIncidentRow({ incident }: { incident: AlertIncident }) {
  const statusMeta = alertIncidentStatusMeta(Boolean(incident.active))
  const severityMeta = alertSeverityMeta(incident.severity)
  const instanceName = incident.instance_name?.trim() ?? ''
  const instanceId = incident.instance_id?.trim() ?? ''
  const showInstanceId = Boolean(instanceId && instanceId !== instanceName)
  const subjectType = incident.subject_type?.trim() ?? ''
  const subjectId = incident.subject_id?.trim() ?? ''
  const workspaceId = incident.workspace_id?.trim() ?? ''

  return (
    <tr className={incident.active ? 'alerts-incident-active' : undefined}>
      <td>
        <StatusBadge label={statusMeta.label} tone={statusMeta.tone} dot />
      </td>
      <td>
        <div className="alerts-cell-stack">
          <span className="alerts-instance-name">{instanceName || instanceId || '—'}</span>
          {showInstanceId ? (
            <code className="alerts-mono alerts-cell-sub" title={instanceId}>
              {instanceId}
            </code>
          ) : null}
        </div>
      </td>
      <td>
        <div className="alerts-cell-stack">
          <span className="alerts-anomaly-label">{alertIncidentTypeLabel(incident.type)}</span>
          <div>
            <StatusBadge label={severityMeta.label} tone={severityMeta.tone} />
          </div>
          <code
            className="alerts-mono alerts-cell-sub alerts-incident-type-code"
            title={incident.type}
          >
            {incident.type || '—'}
          </code>
        </div>
      </td>
      <td>
        <div className="alerts-cell-stack alerts-incident-copy">
          <span className="alerts-event-title" title={incident.title}>
            {incident.title?.trim() || '（无标题）'}
          </span>
          {incident.detail?.trim() ? (
            <p className="alerts-event-detail">{incident.detail}</p>
          ) : null}
        </div>
      </td>
      <td>
        <div className="alerts-cell-stack">
          {subjectType || subjectId ? (
            <span className="alerts-cell-sub" title={`${subjectType} ${subjectId}`}>
              {subjectType ? `${subjectType}: ` : ''}
              {subjectId || '—'}
            </span>
          ) : (
            <span className="cell-placeholder">—</span>
          )}
          {workspaceId ? (
            <span className="alerts-cell-sub" title={workspaceId}>
              工作区 {workspaceId}
            </span>
          ) : null}
          {incident.fingerprint ? (
            <code className="alerts-mono alerts-fingerprint" title={incident.fingerprint}>
              {incident.fingerprint}
            </code>
          ) : null}
        </div>
      </td>
      <td>
        <span className="alerts-time">{formatDateTime(incident.first_seen_at)}</span>
      </td>
      <td>
        <span className="alerts-time">{formatDateTime(incident.last_seen_at)}</span>
      </td>
      <td>
        {incident.resolved_at ? (
          <span className="alerts-time">{formatDateTime(incident.resolved_at)}</span>
        ) : (
          <span className="cell-placeholder">—</span>
        )}
      </td>
    </tr>
  )
}
