import type { ApiError } from '../lib/api'
import { ErrorFields } from './ErrorFields'
import { AlertIcon, RefreshIcon } from './icons'

interface ExportErrorAlertProps {
  error: ApiError
  onRetry?: () => void
  retrying?: boolean
}

function describeExportError(error: ApiError): {
  title: string
  description: string
  canRetry: boolean
} {
  if (error.status === 401) {
    return {
      title: '登录已失效（401）',
      description: '请重新登录后再导出；当前会话已无法访问导出接口。',
      canRetry: false,
    }
  }
  if (error.code === 'invalid_query' || error.status === 400) {
    return {
      title: '导出参数无效（400）',
      description: '请根据下方字段错误调整筛选或时间范围后重试。',
      canRetry: false,
    }
  }
  if (error.status >= 500) {
    return {
      title: `导出失败（${error.status}）`,
      description: '服务端暂时无法完成导出，请稍后重试。',
      canRetry: true,
    }
  }
  if (error.code === 'network_error' || error.status === 0) {
    return {
      title: '无法连接 Hub 后端',
      description: '请检查网络连接或服务状态后重试。',
      canRetry: true,
    }
  }
  return {
    title: '导出失败',
    description: error.message || '导出请求未能完成，请稍后重试。',
    canRetry: true,
  }
}

export function ExportErrorAlert({ error, onRetry, retrying = false }: ExportErrorAlertProps) {
  const info = describeExportError(error)
  const hasFields = Object.keys(error.fields ?? {}).length > 0

  return (
    <div className="export-error-alert" role="alert">
      <span className="export-error-icon" aria-hidden="true">
        <AlertIcon width="16" height="16" />
      </span>
      <div className="export-error-copy">
        <p className="export-error-title">{info.title}</p>
        <p className="export-error-description">{info.description}</p>
        {error.message ? (
          <p className="export-error-server">
            <span>服务端信息</span>
            <span>{error.message}</span>
          </p>
        ) : null}
        {hasFields ? <ErrorFields fields={error.fields} compact /> : null}
      </div>
      {onRetry && info.canRetry ? (
        <button
          type="button"
          className="btn btn-small export-error-retry"
          onClick={onRetry}
          disabled={retrying}
        >
          <RefreshIcon
            width="14"
            height="14"
            className={retrying ? 'spin-icon' : undefined}
          />
          {retrying ? '重试中…' : '重试'}
        </button>
      ) : null}
    </div>
  )
}
