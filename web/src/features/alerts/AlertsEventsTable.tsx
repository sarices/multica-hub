import { StatusBadge } from '../../components/StatusBadge'
import { anomalyTypeLabel } from '../../lib/format'
import type { AlertDelivery, AlertEvent } from './api'
import {
  alertChannelLabel,
  alertDeliveryStatusMeta,
  alertKindMeta,
  alertSeverityMeta,
  formatAlertDateTime,
} from './model'

interface AlertsEventsTableProps {
  events: AlertEvent[]
  busy?: boolean
}

export function AlertsEventsTable({ events, busy = false }: AlertsEventsTableProps) {
  return (
    <div className="table-scroll alerts-table-scroll" aria-busy={busy}>
      <table className="data-table alerts-table alerts-events-table">
        <thead>
          <tr>
            <th scope="col">时间</th>
            <th scope="col">事件</th>
            <th scope="col">实例</th>
            <th scope="col">异常与对象</th>
            <th scope="col">投递记录（deliveries）</th>
          </tr>
        </thead>
        <tbody>
          {events.map((event) => (
            <AlertsEventRow key={event.id} event={event} />
          ))}
        </tbody>
      </table>
    </div>
  )
}

function AlertsEventRow({ event }: { event: AlertEvent }) {
  const kindMeta = alertKindMeta(event.kind)
  const anomalyType = event.anomaly_type?.trim() ?? ''
  const severity = event.severity?.trim() ?? ''
  const subjectType = event.subject_type?.trim() ?? ''
  const subjectId = event.subject_id?.trim() ?? ''
  const subjectLabel = [subjectType, subjectId].filter(Boolean).join(' ')
  const workspaceId = event.workspace_id?.trim() ?? ''
  const instanceName = event.instance_name?.trim() ?? ''
  const instanceId = event.instance_id?.trim() ?? ''
  const showInstanceId = Boolean(instanceId && instanceId !== instanceName)
  const deliveries = event.deliveries ?? []

  return (
    <tr>
      <td>
        <div className="alerts-time-cell">
          <span className="alerts-time">{formatAlertDateTime(event.created_at)}</span>
        </div>
      </td>
      <td>
        <div className="alerts-cell-stack alerts-event-cell">
          <div className="alerts-event-title-row">
            <StatusBadge label={kindMeta.label} tone={kindMeta.tone} />
            <span className="alerts-event-title" title={event.title}>
              {event.title?.trim() || '（无标题）'}
            </span>
          </div>
          {event.detail?.trim() ? (
            <p className="alerts-event-detail">{event.detail}</p>
          ) : null}
          <code className="alerts-mono alerts-event-id" title={event.id}>
            {event.id}
          </code>
        </div>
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
          {anomalyType ? (
            <div className="alerts-anomaly-line">
              <span className="alerts-anomaly-label">{anomalyTypeLabel(anomalyType)}</span>
              {severity ? (
                <StatusBadge
                  label={alertSeverityMeta(severity).label}
                  tone={alertSeverityMeta(severity).tone}
                />
              ) : null}
            </div>
          ) : (
            <span className="cell-placeholder">
              {event.kind === 'test' ? '测试通知（无异常）' : '—'}
            </span>
          )}
          {subjectLabel ? (
            <span className="alerts-cell-sub" title={subjectLabel}>
              {subjectType ? `${subjectType}: ` : ''}
              {subjectId || '—'}
            </span>
          ) : null}
          {workspaceId ? (
            <span className="alerts-cell-sub" title={workspaceId}>
              工作区 {workspaceId}
            </span>
          ) : null}
          {event.incident_fingerprint?.trim() ? (
            <code
              className="alerts-mono alerts-fingerprint"
              title={event.incident_fingerprint}
            >
              {event.incident_fingerprint}
            </code>
          ) : null}
        </div>
      </td>
      <td>
        {deliveries.length === 0 ? (
          <span className="cell-placeholder">无投递记录</span>
        ) : (
          <div className="alerts-deliveries">
            {deliveries.map((delivery, index) => (
              <AlertDeliveryItem
                key={delivery.id || `${delivery.channel}-${index}`}
                delivery={delivery}
              />
            ))}
          </div>
        )}
      </td>
    </tr>
  )
}

export function AlertDeliveryItem({ delivery }: { delivery: AlertDelivery }) {
  const statusMeta = alertDeliveryStatusMeta(delivery.status)
  const sentAt = delivery.sent_at ? formatAlertDateTime(delivery.sent_at) : ''
  const nextAttemptAt = delivery.next_attempt_at
    ? formatAlertDateTime(delivery.next_attempt_at)
    : ''

  return (
    <div className="alerts-delivery">
      <div className="alerts-delivery-head">
        <span className="alerts-delivery-channel">{alertChannelLabel(delivery.channel)}</span>
        <StatusBadge label={statusMeta.label} tone={statusMeta.tone} dot />
        <span className="alerts-delivery-attempts">尝试 {delivery.attempts ?? 0} 次</span>
      </div>
      {sentAt || nextAttemptAt ? (
        <div className="alerts-delivery-times">
          {sentAt ? <span>已发送：{sentAt}</span> : null}
          {nextAttemptAt ? <span>下次尝试：{nextAttemptAt}</span> : null}
        </div>
      ) : null}
      {delivery.last_error?.trim() ? (
        <p className="alerts-delivery-error">{delivery.last_error}</p>
      ) : null}
    </div>
  )
}
