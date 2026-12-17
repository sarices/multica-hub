import { AlertIcon, ShieldCheckIcon } from '../../components/icons'

export interface ManagementNotice {
  tone: 'success' | 'warning' | 'info'
  title: string
  message?: string
  requestId?: string | null
}

interface ManagementNoticeBannerProps {
  notice: ManagementNotice
  onDismiss?: () => void
}

export function ManagementNoticeBanner({
  notice,
  onDismiss,
}: ManagementNoticeBannerProps) {
  return (
    <div
      className={`mgmt-notice mgmt-notice-${notice.tone}`}
      role={notice.tone === 'warning' ? 'alert' : 'status'}
    >
      <span className="mgmt-notice-icon" aria-hidden="true">
        {notice.tone === 'success' ? (
          <ShieldCheckIcon width="18" height="18" />
        ) : (
          <AlertIcon width="18" height="18" />
        )}
      </span>
      <div className="mgmt-notice-copy">
        <p className="mgmt-notice-title">{notice.title}</p>
        {notice.message ? <p className="mgmt-notice-message">{notice.message}</p> : null}
        {notice.requestId ? (
          <p className="mgmt-notice-meta">
            <span>request_id</span>
            <code>{notice.requestId}</code>
          </p>
        ) : null}
      </div>
      {onDismiss ? (
        <button
          type="button"
          className="mgmt-notice-dismiss"
          onClick={onDismiss}
          aria-label="关闭提示"
        >
          ×
        </button>
      ) : null}
    </div>
  )
}
