import { AlertIcon, RefreshIcon } from '../../components/icons'
import { describeManagementError } from './errors'

interface ManagementErrorAlertProps {
  error: unknown
  onRefresh?: () => void
  refreshLabel?: string
  compact?: boolean
}

export function ManagementErrorAlert({
  error,
  onRefresh,
  refreshLabel = '刷新确认',
  compact = false,
}: ManagementErrorAlertProps) {
  const info = describeManagementError(error)

  return (
    <div
      className={`mgmt-error-alert mgmt-error-alert-${info.tone}${compact ? ' is-compact' : ''}`}
      role="alert"
    >
      <div className="mgmt-error-head">
        <span className="mgmt-error-icon" aria-hidden="true">
          <AlertIcon width="18" height="18" />
        </span>
        <div className="mgmt-error-copy">
          <p className="mgmt-error-title">
            <span>{info.title}</span>
            {info.isUnknownOutcome ? (
              <span className="mgmt-outcome-badge">结果未知</span>
            ) : null}
          </p>
          <p className="mgmt-error-description">{info.description}</p>
        </div>
      </div>

      {info.backendMessage ? (
        <p className="mgmt-error-server-message">
          <span>服务端信息</span>
          <span>{info.backendMessage}</span>
        </p>
      ) : null}

      {info.details.length > 0 ? (
        <dl className="mgmt-error-details">
          {info.details.map((detail) => (
            <div key={`${detail.label}:${detail.value}`}>
              <dt>{detail.label}</dt>
              <dd>{detail.value}</dd>
            </div>
          ))}
        </dl>
      ) : null}

      {info.isUnknownOutcome && onRefresh ? (
        <div className="mgmt-error-actions">
          <p>请先刷新确认实例上的实际状态，再决定是否重新发起操作；前端不会自动重试。</p>
          <button type="button" className="btn btn-secondary btn-small" onClick={onRefresh}>
            <RefreshIcon width="14" height="14" />
            {refreshLabel}
          </button>
        </div>
      ) : null}
    </div>
  )
}
