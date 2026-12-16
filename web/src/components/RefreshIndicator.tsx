import { RefreshIcon } from './icons'

interface RefreshIndicatorProps {
  intervalSeconds: number
  lastUpdatedAt: number | null
  isRefreshing: boolean
  isLoading: boolean
  hasData: boolean
  hasError: boolean
  onRefresh: () => void
}

export function RefreshIndicator({
  intervalSeconds,
  lastUpdatedAt,
  isRefreshing,
  isLoading,
  hasData,
  hasError,
  onRefresh,
}: RefreshIndicatorProps) {
  let copy: string
  if (isLoading) {
    copy = '正在加载数据…'
  } else if (isRefreshing) {
    copy = '正在刷新数据…'
  } else if (hasError && hasData) {
    copy = '刷新失败，已保留上次数据'
  } else if (lastUpdatedAt) {
    const updated = new Date(lastUpdatedAt)
    const hhmmss = `${String(updated.getHours()).padStart(2, '0')}:${String(updated.getMinutes()).padStart(2, '0')}:${String(updated.getSeconds()).padStart(2, '0')}`
    copy = `每 ${intervalSeconds} 秒自动刷新 · 更新于 ${hhmmss}`
  } else {
    copy = `每 ${intervalSeconds} 秒自动刷新`
  }

  return (
    <div className="refresh-bar">
      <span
        className={`refresh-status${hasError && hasData ? ' refresh-status-error' : ''}`}
        role="status"
        aria-live="polite"
      >
        <span className="refresh-status-dot" aria-hidden="true" />
        {copy}
      </span>
      <button
        type="button"
        className="btn btn-secondary"
        onClick={onRefresh}
        disabled={isRefreshing || isLoading}
      >
        <RefreshIcon
          width="15"
          height="15"
          className={isRefreshing || isLoading ? 'spin-icon' : undefined}
        />
        立即刷新
      </button>
    </div>
  )
}
