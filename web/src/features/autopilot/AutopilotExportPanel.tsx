import { useCallback, useRef, useState } from 'react'
import { ExportErrorAlert } from '../../components/ExportErrorAlert'
import { ErrorFields } from '../../components/ErrorFields'
import { AlertIcon, DownloadIcon } from '../../components/icons'
import { ApiError } from '../../lib/api'
import { triggerBlobDownload } from '../../lib/download'
import type { AutopilotDefinition } from '../management/api'
import { exportAutopilotRunsCsv } from './api'
import { parseLocalDateTimeInput, toRfc3339WithOffset } from './exportTime'

interface AutopilotExportPanelProps {
  autopilots: AutopilotDefinition[]
  autopilotsLoading: boolean
  autopilotsError: ApiError | null
  statusFilter: string
  statusLabel: string
}

function toApiError(error: unknown): ApiError {
  if (error instanceof ApiError) {
    return error
  }
  if (error instanceof Error && error.message) {
    return new ApiError(error.message, 0, 'unknown_error')
  }
  return new ApiError('导出失败，请稍后重试', 0, 'unknown_error')
}

export function AutopilotExportPanel({
  autopilots,
  autopilotsLoading,
  autopilotsError,
  statusFilter,
  statusLabel,
}: AutopilotExportPanelProps) {
  const [autopilotId, setAutopilotId] = useState('')
  const [fromInput, setFromInput] = useState('')
  const [toInput, setToInput] = useState('')
  const [isExporting, setIsExporting] = useState(false)
  const [error, setError] = useState<ApiError | null>(null)
  const [validationFields, setValidationFields] = useState<Record<string, string>>({})
  const [validationMessage, setValidationMessage] = useState<string | null>(null)
  const [exportedFilename, setExportedFilename] = useState<string | null>(null)
  const exportingRef = useRef(false)

  const selectedAutopilotMissing =
    autopilotId !== '' && !autopilots.some((autopilot) => autopilot.id === autopilotId)

  const handleReset = useCallback(() => {
    setAutopilotId('')
    setFromInput('')
    setToInput('')
    setValidationFields({})
    setValidationMessage(null)
    setError(null)
    setExportedFilename(null)
  }, [])

  const handleExport = useCallback(async () => {
    if (exportingRef.current) {
      return
    }

    const fields: Record<string, string> = {}
    let fromDate: Date | null = null
    let toDate: Date | null = null

    if (fromInput.trim()) {
      fromDate = parseLocalDateTimeInput(fromInput)
      if (!fromDate) {
        fields.from = '开始时间格式无效，请重新选择'
      }
    }
    if (toInput.trim()) {
      toDate = parseLocalDateTimeInput(toInput)
      if (!toDate) {
        fields.to = '结束时间格式无效，请重新选择'
      }
    }
    if (fromDate && toDate && fromDate.getTime() >= toDate.getTime()) {
      fields.to = '结束时间必须晚于开始时间（开始时间包含、结束时间不包含）'
    }
    if (autopilotId) {
      if (autopilotsLoading && autopilots.length === 0) {
        fields.autopilot_id = '正在加载 Autopilot 列表，请稍后再导出'
      } else if (autopilotsError && autopilots.length === 0) {
        fields.autopilot_id = 'Autopilot 列表加载失败，无法校验所选值；请选择「全部 Autopilot」后重试'
      } else if (!autopilots.some((autopilot) => autopilot.id === autopilotId)) {
        fields.autopilot_id = '所选 Autopilot 不存在或已失效，请重新选择'
      }
    }

    if (Object.keys(fields).length > 0) {
      setValidationFields(fields)
      setValidationMessage('导出条件无效，已阻止请求；请修正后重试。')
      setError(null)
      setExportedFilename(null)
      return
    }

    setValidationFields({})
    setValidationMessage(null)
    setError(null)
    setExportedFilename(null)
    exportingRef.current = true
    setIsExporting(true)
    try {
      const file = await exportAutopilotRunsCsv({
        autopilotId: autopilotId || undefined,
        from: fromDate ? toRfc3339WithOffset(fromDate) : undefined,
        to: toDate ? toRfc3339WithOffset(toDate) : undefined,
        status: statusFilter === 'all' ? undefined : statusFilter,
      })
      triggerBlobDownload(file.filename, file.blob)
      setExportedFilename(file.filename)
    } catch (caught) {
      setError(toApiError(caught))
    } finally {
      exportingRef.current = false
      setIsExporting(false)
    }
  }, [autopilotId, autopilots, autopilotsError, autopilotsLoading, fromInput, statusFilter, toInput])

  return (
    <div className="run-export-panel" aria-labelledby="run-export-title">
      <div className="run-export-head">
        <div>
          <h3 id="run-export-title">导出运行记录 CSV</h3>
          <p className="run-export-subtitle">
            按 Autopilot 与运行开始时间范围导出全部匹配记录；当前状态筛选：
            <strong>{statusFilter === 'all' ? '全部' : statusLabel}</strong>
            {statusFilter === 'all' ? '' : '（将随导出透传）'}
          </p>
        </div>
        <button
          type="button"
          className="btn btn-secondary btn-small"
          onClick={handleReset}
          disabled={isExporting}
        >
          重置导出条件
        </button>
      </div>

      <div className="run-export-fields">
        <label className="run-export-field run-export-field-wide">
          <span>Autopilot</span>
          <select
            value={autopilotId}
            onChange={(event) => setAutopilotId(event.target.value)}
            disabled={isExporting}
            aria-label="选择要导出的 Autopilot"
          >
            <option value="">全部 Autopilot</option>
            {autopilots.map((autopilot) => (
              <option
                key={`${autopilot.instance_id}:${autopilot.id}`}
                value={autopilot.id}
              >
                {autopilot.title?.trim() || autopilot.id}
                {autopilot.workspace_name?.trim() ? ` · ${autopilot.workspace_name}` : ''}
                {autopilot.instance_name?.trim() ? ` · ${autopilot.instance_name}` : ''}
              </option>
            ))}
            {selectedAutopilotMissing ? (
              <option value={autopilotId}>所选 Autopilot 已失效（{autopilotId}）</option>
            ) : null}
          </select>
        </label>

        <label className="run-export-field">
          <span>开始时间（含）</span>
          <input
            type="datetime-local"
            step={1}
            value={fromInput}
            onChange={(event) => setFromInput(event.target.value)}
            disabled={isExporting}
            aria-label="导出开始时间（本地时间，包含）"
          />
        </label>

        <label className="run-export-field">
          <span>结束时间（不含）</span>
          <input
            type="datetime-local"
            step={1}
            value={toInput}
            onChange={(event) => setToInput(event.target.value)}
            disabled={isExporting}
            aria-label="导出结束时间（本地时间，不包含）"
          />
        </label>

        <button
          type="button"
          className="btn btn-primary run-export-btn"
          onClick={handleExport}
          disabled={isExporting}
          aria-busy={isExporting}
          title="导出当前条件下的全部运行记录（不分页）"
        >
          {isExporting ? (
            <span className="spinner spinner-inline" aria-hidden="true" />
          ) : (
            <DownloadIcon width="15" height="15" />
          )}
          {isExporting ? '导出中…' : '导出 CSV'}
        </button>
      </div>

      <p className="run-export-hint">
        时间按浏览器本地时区选择并转换为 RFC3339；后端按运行开始时间过滤，开始时间包含（≥）、结束时间不包含（&lt;）。未选择 Autopilot 时导出全部 Autopilot；若当前条件下没有匹配记录，CSV
        仍会下载并仅包含表头。
      </p>

      {autopilotsError && autopilots.length === 0 ? (
        <p className="run-export-note" role="status">
          Autopilot 列表加载失败：{autopilotsError.message}。可选择「全部 Autopilot」直接导出。
        </p>
      ) : null}

      {validationMessage ? (
        <div className="inline-alert run-export-validation" role="alert">
          <AlertIcon width="16" height="16" />
          <div className="run-export-validation-copy">
            <span>{validationMessage}</span>
            <ErrorFields fields={validationFields} compact />
          </div>
        </div>
      ) : null}

      {error ? <ExportErrorAlert error={error} onRetry={handleExport} retrying={isExporting} /> : null}

      {exportedFilename ? (
        <div className="notice-banner run-export-success" role="status">
          <DownloadIcon width="16" height="16" />
          <span>
            已导出 <code>{exportedFilename}</code>
            ：按当前 Autopilot、时间范围与状态筛选，包含全部匹配记录。
          </span>
        </div>
      ) : null}
    </div>
  )
}
