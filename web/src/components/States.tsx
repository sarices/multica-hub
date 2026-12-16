import type { ReactNode } from 'react'
import { AlertIcon, RefreshIcon } from './icons'

interface LoadingStateProps {
  label?: string
}

export function LoadingState({ label = '正在加载数据…' }: LoadingStateProps) {
  return (
    <div className="state-block" role="status" aria-live="polite">
      <span className="spinner" aria-hidden="true" />
      <p className="state-title">{label}</p>
      <p className="state-description">正在从 Multica Hub 读取最新快照。</p>
    </div>
  )
}

interface ErrorStateProps {
  title?: string
  message: string
  onRetry: () => void
  retryLabel?: string
}

export function ErrorState({
  title = '数据加载失败',
  message,
  onRetry,
  retryLabel = '重试',
}: ErrorStateProps) {
  return (
    <div className="state-block state-block-error" role="alert">
      <span className="state-icon state-icon-error" aria-hidden="true">
        <AlertIcon width="22" height="22" />
      </span>
      <p className="state-title">{title}</p>
      <p className="state-description">{message}</p>
      <button type="button" className="btn btn-primary" onClick={onRetry}>
        <RefreshIcon width="15" height="15" />
        {retryLabel}
      </button>
    </div>
  )
}

interface EmptyStateProps {
  title: string
  description?: string
  icon?: ReactNode
  compact?: boolean
}

export function EmptyState({ title, description, icon, compact = false }: EmptyStateProps) {
  return (
    <div className={compact ? 'empty-block empty-block-compact' : 'empty-block'}>
      {icon ? (
        <span className="empty-icon" aria-hidden="true">
          {icon}
        </span>
      ) : null}
      <p className="empty-title">{title}</p>
      {description ? <p className="empty-description">{description}</p> : null}
    </div>
  )
}
