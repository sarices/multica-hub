import { useCallback, useEffect, useRef, useState } from 'react'
import { PageHeader } from '../layout/PageHeader'
import { RefreshIndicator } from '../components/RefreshIndicator'
import { EmptyState, ErrorState, LoadingState } from '../components/States'
import { AlertIcon, AuditLogIcon, RefreshIcon } from '../components/icons'
import { DEFAULT_REFRESH_SECONDS, useAutoRefresh } from '../hooks/useAutoRefresh'
import { ApiError, fetchInstances, type InstanceSummary } from '../lib/api'
import { formatNumber } from '../lib/format'
import { fetchAuditLogs, type AuditLogsResponse } from '../features/audit/api'
import { AuditFilterBar, type AuditFilters } from '../features/audit/AuditFilterBar'
import { AuditLogsTable } from '../features/audit/AuditLogsTable'
import { AuditPagination } from '../features/audit/AuditPagination'
import '../features/audit/audit.css'

const AUDIT_PAGE_SIZE = 50
const FILTER_INPUT_DEBOUNCE_MS = 320

const EMPTY_FILTERS: AuditFilters = {
  action: '',
  outcome: '',
  instanceId: '',
  workspaceId: '',
  requestId: '',
}

interface AuditQueryResult {
  queryKey: string
  response: AuditLogsResponse
}

class AuditQueryError extends ApiError {
  readonly queryKey: string

  constructor(error: ApiError, queryKey: string) {
    super(error.message, error.status, error.code, {
      fields: error.fields,
      requestId: error.requestId,
      retryAfterSeconds: error.retryAfterSeconds,
    })
    this.name = 'AuditQueryError'
    this.queryKey = queryKey
  }
}

function toApiError(error: unknown): ApiError {
  if (error instanceof ApiError) {
    return error
  }
  if (error instanceof Error && error.message) {
    return new ApiError(error.message, 0, 'unknown_error')
  }
  return new ApiError('请求失败，请稍后重试', 0, 'unknown_error')
}

function buildQueryKey(filters: AuditFilters, offset: number): string {
  return JSON.stringify([
    filters.action,
    filters.outcome,
    filters.instanceId,
    filters.workspaceId,
    filters.requestId,
    AUDIT_PAGE_SIZE,
    offset,
  ])
}

function hasAnyFilter(filters: AuditFilters): boolean {
  return Boolean(
    filters.action ||
      filters.outcome ||
      filters.instanceId ||
      filters.workspaceId ||
      filters.requestId,
  )
}

function errorFieldEntries(fields?: Record<string, string>): [string, string][] {
  if (!fields) {
    return []
  }
  return Object.entries(fields).filter(([key, value]) => Boolean(key && value))
}

function AuditErrorFields({
  fields,
  compact = false,
}: {
  fields?: Record<string, string>
  compact?: boolean
}) {
  const entries = errorFieldEntries(fields)
  if (entries.length === 0) {
    return null
  }
  return (
    <div
      className={`audit-error-fields${compact ? ' audit-error-fields-inline' : ''}`}
      role="group"
      aria-label="服务端字段错误"
    >
      <p className="audit-error-fields-title">字段错误：</p>
      <ul>
        {entries.map(([field, message]) => (
          <li key={field}>
            <code>{field}</code>
            {message}
          </li>
        ))}
      </ul>
    </div>
  )
}

export function AuditLogsPage() {
  const [filters, setFilters] = useState<AuditFilters>(EMPTY_FILTERS)
  const [appliedFilters, setAppliedFilters] = useState<AuditFilters>(EMPTY_FILTERS)
  const [page, setPage] = useState(1)
  const filterTimerRef = useRef<number | null>(null)

  const [instances, setInstances] = useState<InstanceSummary[]>([])
  const [instancesLoading, setInstancesLoading] = useState(true)
  const [instancesError, setInstancesError] = useState<string | null>(null)

  useEffect(() => {
    const controller = new AbortController()
    fetchInstances(controller.signal)
      .then((response) => {
        if (controller.signal.aborted) {
          return
        }
        setInstances(response.instances ?? [])
        setInstancesLoading(false)
        setInstancesError(null)
      })
      .catch((error: unknown) => {
        if (controller.signal.aborted) {
          return
        }
        setInstances([])
        setInstancesLoading(false)
        setInstancesError(toApiError(error).message)
      })
    return () => controller.abort()
  }, [])

  const clearFilterTimer = useCallback(() => {
    if (filterTimerRef.current !== null) {
      window.clearTimeout(filterTimerRef.current)
      filterTimerRef.current = null
    }
  }, [])

  useEffect(() => clearFilterTimer, [clearFilterTimer])

  const applyFilters = useCallback(
    (next: AuditFilters) => {
      clearFilterTimer()
      const cleaned: AuditFilters = {
        action: next.action,
        outcome: next.outcome,
        instanceId: next.instanceId.trim(),
        workspaceId: next.workspaceId.trim(),
        requestId: next.requestId.trim(),
      }
      setFilters(cleaned)
      setAppliedFilters(cleaned)
      setPage(1)
    },
    [clearFilterTimer],
  )

  const handleSelectChange = useCallback(
    (key: 'action' | 'outcome' | 'instanceId', value: string) => {
      applyFilters({ ...filters, [key]: value })
    },
    [applyFilters, filters],
  )

  const handleTextChange = useCallback(
    (key: 'workspaceId' | 'requestId', value: string) => {
      const next = { ...filters, [key]: value }
      setFilters(next)
      clearFilterTimer()
      filterTimerRef.current = window.setTimeout(() => {
        filterTimerRef.current = null
        setAppliedFilters((previous) => ({
          ...previous,
          workspaceId: next.workspaceId.trim(),
          requestId: next.requestId.trim(),
        }))
        setPage(1)
      }, FILTER_INPUT_DEBOUNCE_MS)
    },
    [clearFilterTimer, filters],
  )

  const handleApply = useCallback(() => {
    applyFilters(filters)
  }, [applyFilters, filters])

  const handleClear = useCallback(() => {
    applyFilters(EMPTY_FILTERS)
  }, [applyFilters])

  const offset = (page - 1) * AUDIT_PAGE_SIZE
  const queryKey = buildQueryKey(appliedFilters, offset)

  const fetcher = useCallback(
    async (signal: AbortSignal): Promise<AuditQueryResult> => {
      const key = buildQueryKey(appliedFilters, offset)
      try {
        const response = await fetchAuditLogs(
          {
            action: appliedFilters.action || undefined,
            outcome: appliedFilters.outcome || undefined,
            instance_id: appliedFilters.instanceId || undefined,
            workspace_id: appliedFilters.workspaceId || undefined,
            request_id: appliedFilters.requestId || undefined,
            limit: AUDIT_PAGE_SIZE,
            offset,
          },
          signal,
        )
        return { queryKey: key, response }
      } catch (error) {
        if (signal.aborted) {
          throw error
        }
        throw new AuditQueryError(toApiError(error), key)
      }
    },
    [appliedFilters, offset],
  )

  const { data, error, isLoading, isRefreshing, lastUpdatedAt, refresh } = useAutoRefresh(
    fetcher,
    { intervalSeconds: DEFAULT_REFRESH_SECONDS },
  )

  const currentResult = data?.queryKey === queryKey ? data : null
  const response = currentResult?.response ?? null
  const errorForCurrentQuery =
    error === null
      ? null
      : error instanceof AuditQueryError
        ? error.queryKey === queryKey
          ? error
          : null
        : error

  useEffect(() => {
    if (data?.queryKey === queryKey) {
      return
    }
    if (isLoading || isRefreshing) {
      return
    }
    if (errorForCurrentQuery) {
      return
    }
    refresh()
  }, [data, errorForCurrentQuery, isLoading, isRefreshing, queryKey, refresh])

  useEffect(() => {
    if (!response) {
      return
    }
    const totalPages = Math.max(1, Math.ceil(response.total / AUDIT_PAGE_SIZE))
    if (page > totalPages) {
      setPage(totalPages)
    }
  }, [response, page])

  const handlePageChange = useCallback((nextPage: number) => {
    setPage((previous) => {
      const totalPages = Math.max(
        1,
        Math.ceil((response?.total ?? 0) / AUDIT_PAGE_SIZE),
      )
      const clamped = Math.min(Math.max(1, nextPage), totalPages)
      return clamped === previous ? previous : clamped
    })
  }, [response?.total])

  const handleManualRefresh = useCallback(() => {
    refresh()
  }, [refresh])

  const total = response?.total ?? 0
  const entries = response?.entries ?? []
  const totalPages = Math.max(1, Math.ceil(total / AUDIT_PAGE_SIZE))
  const safePage = Math.min(Math.max(1, page), totalPages)
  const limit = response?.limit || AUDIT_PAGE_SIZE
  const outOfRange = Boolean(response && total > 0 && entries.length === 0)
  const startIndex = response && total > 0 ? response.offset + 1 : 0
  const endIndex =
    response && total > 0 ? Math.min(total, response.offset + entries.length) : 0
  const rangeLabel =
    total === 0
      ? '共 0 条记录'
      : `共 ${formatNumber(total)} 条记录 · 第 ${startIndex}–${endIndex} 条 · 每页 ${formatNumber(limit)} 条`

  const hasActiveFilters = hasAnyFilter(filters)
  const hasAppliedFilters = hasAnyFilter(appliedFilters)
  const initialFailure = errorForCurrentQuery !== null && response === null
  const backgroundFailure = errorForCurrentQuery !== null && response !== null
  const failureTitle =
    errorForCurrentQuery?.code === 'invalid_query' ? '筛选参数无效' : '审计日志加载失败'

  return (
    <>
      <PageHeader
        eyebrow="MULTICA HUB / 控制台"
        title="审计日志"
        subtitle="查看工作区、成员、Autopilot 与账号管理写操作的审计记录，按开始时间倒序展示。"
        actions={
          <RefreshIndicator
            intervalSeconds={DEFAULT_REFRESH_SECONDS}
            lastUpdatedAt={lastUpdatedAt}
            isRefreshing={isRefreshing}
            isLoading={isLoading}
            hasData={response !== null}
            hasError={errorForCurrentQuery !== null}
            onRefresh={handleManualRefresh}
          />
        }
      />

      {backgroundFailure ? (
        <div className="inline-alert audit-inline-alert" role="alert">
          <AlertIcon width="16" height="16" />
          <div className="audit-inline-alert-copy">
            <span>自动刷新失败：{errorForCurrentQuery.message}，当前展示的是上次成功获取的数据。</span>
            <AuditErrorFields fields={errorForCurrentQuery.fields} compact />
            <button type="button" className="btn btn-small" onClick={handleManualRefresh}>
              <RefreshIcon width="14" height="14" />
              重试
            </button>
          </div>
        </div>
      ) : null}

      <div className="audit-page">
        <section className="card audit-card audit-filter-card" aria-labelledby="audit-filter-title">
          <div className="card-head">
            <div>
              <h2 id="audit-filter-title">筛选条件</h2>
              <p className="card-subtitle">均为精确匹配 · 筛选变化后自动回到第一页重新查询</p>
            </div>
            <span className="card-chip">只读视图</span>
          </div>
          <AuditFilterBar
            filters={filters}
            instances={instances}
            instancesLoading={instancesLoading}
            instancesError={instancesError}
            hasActiveFilters={hasActiveFilters}
            onSelectChange={handleSelectChange}
            onTextChange={handleTextChange}
            onApply={handleApply}
            onClear={handleClear}
          />
        </section>

        {initialFailure ? (
          <div className="audit-failure">
            <ErrorState
              title={failureTitle}
              message={errorForCurrentQuery.message}
              onRetry={handleManualRefresh}
            />
            <AuditErrorFields fields={errorForCurrentQuery.fields} />
          </div>
        ) : response && !outOfRange ? (
          <section className="card audit-card audit-results-card" aria-label="审计记录列表">
            <div className="card-head">
              <div>
                <h2>审计记录</h2>
                <p className="card-subtitle">按开始时间倒序 · 最新在前</p>
              </div>
              <span className="card-chip">共 {formatNumber(total)} 条</span>
            </div>

            {entries.length === 0 ? (
              <EmptyState
                title="暂无审计记录"
                description={
                  hasAppliedFilters
                    ? '当前筛选条件下没有匹配的审计记录，可以调整筛选或清空筛选后重试。'
                    : '写操作产生后会在这里留下不可修改的审计记录。'
                }
                icon={<AuditLogIcon width="22" height="22" />}
              />
            ) : (
              <AuditLogsTable entries={entries} busy={isRefreshing} />
            )}

            <div className="audit-card-foot">
              <span className="audit-range" role="status" aria-live="polite">
                {rangeLabel}
              </span>
              {total > 0 ? (
                <AuditPagination
                  page={safePage}
                  totalPages={totalPages}
                  disabled={isRefreshing}
                  onPageChange={handlePageChange}
                />
              ) : null}
            </div>
          </section>
        ) : (
          <LoadingState label="正在加载审计记录…" />
        )}

        <footer className="overview-meta">
          <span>审计日志仅追加 · 不提供修改或删除入口</span>
          <span>每 {DEFAULT_REFRESH_SECONDS} 秒自动刷新</span>
        </footer>
      </div>
    </>
  )
}
