import { useCallback, useEffect, useMemo, useState } from 'react'
import { PageHeader } from '../layout/PageHeader'
import { RefreshIndicator } from '../components/RefreshIndicator'
import { EmptyState, ErrorState } from '../components/States'
import { AlertIcon, AutopilotIcon, RefreshIcon } from '../components/icons'
import { DEFAULT_REFRESH_SECONDS, useAutoRefresh } from '../hooks/useAutoRefresh'
import { ApiError } from '../lib/api'
import { formatNumber } from '../lib/format'
import {
  fetchAutopilotRunCounts,
  fetchAutopilotRuns,
  type AutopilotRunCounts,
  type AutopilotRunsResponse,
} from '../features/autopilot/api'
import { filterCount, visibleStatusFilters } from '../features/autopilot/format'
import { AutopilotRunsTable } from '../features/autopilot/AutopilotRunsTable'
import { RunPagination } from '../features/autopilot/Pagination'
import '../features/autopilot/autopilot.css'

const DEFAULT_PAGE_SIZE = 20

interface RunsResult {
  queryKey: string
  response: AutopilotRunsResponse
}

class AutopilotQueryError extends ApiError {
  readonly queryKey: string

  constructor(error: ApiError, queryKey: string) {
    super(error.message, error.status, error.code)
    this.name = 'AutopilotQueryError'
    this.queryKey = queryKey
  }
}

function buildQueryKey(status: string, page: number, pageSize: number): string {
  return `${status}:${page}:${pageSize}`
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

export function AutopilotPage() {
  const [status, setStatus] = useState('all')
  const [page, setPage] = useState(1)
  const [pageSize, setPageSize] = useState(DEFAULT_PAGE_SIZE)

  const queryKey = buildQueryKey(status, page, pageSize)

  const fetcher = useCallback(
    async (signal: AbortSignal): Promise<RunsResult> => {
      const key = buildQueryKey(status, page, pageSize)
      try {
        const response = await fetchAutopilotRuns(
          {
            status: status === 'all' ? undefined : status,
            limit: pageSize,
            offset: (page - 1) * pageSize,
          },
          signal,
        )
        return { queryKey: key, response }
      } catch (error) {
        if (signal.aborted) {
          throw error
        }
        throw new AutopilotQueryError(toApiError(error), key)
      }
    },
    [status, page, pageSize],
  )

  const { data, error, isLoading, isRefreshing, lastUpdatedAt, refresh } = useAutoRefresh(fetcher, {
    intervalSeconds: DEFAULT_REFRESH_SECONDS,
  })

  const countsFetcher = useCallback(
    (signal: AbortSignal) => fetchAutopilotRunCounts(signal),
    [],
  )
  const {
    data: countsData,
    isRefreshing: isCountsRefreshing,
    refresh: refreshCounts,
  } = useAutoRefresh(countsFetcher, { intervalSeconds: DEFAULT_REFRESH_SECONDS })

  const currentResult = data?.queryKey === queryKey ? data : null
  const response = currentResult?.response ?? null
  const errorForCurrentQuery =
    error === null
      ? null
      : error instanceof AutopilotQueryError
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
    if (response.total > 0 && response.runs.length === 0 && page > 1) {
      setPage(Math.max(1, Math.ceil(response.total / pageSize)))
    }
  }, [response, page, pageSize])

  const counts: AutopilotRunCounts | null = countsData
  const statusFilters = useMemo(() => visibleStatusFilters(status, counts), [status, counts])
  const activeFilterLabel =
    statusFilters.find((option) => option.value === status)?.label ??
    (status === 'all' ? '全部' : status)

  const initialFailure = errorForCurrentQuery !== null && data === null
  const backgroundFailure = errorForCurrentQuery !== null && response !== null
  const switchFailure = errorForCurrentQuery !== null && data !== null && response === null

  const handleStatusChange = useCallback((next: string) => {
    setStatus(next)
    setPage(1)
  }, [])

  const handlePageSizeChange = useCallback((next: number) => {
    setPageSize(next)
    setPage(1)
  }, [])

  const handleManualRefresh = useCallback(() => {
    refresh()
    refreshCounts()
  }, [refresh, refreshCounts])

  const total = response?.total ?? 0
  const totalPages = Math.max(1, Math.ceil(total / pageSize))

  return (
    <>
      <PageHeader
        eyebrow="MULTICA HUB / 控制台"
        title="Autopilot"
        subtitle="查看所有 Autopilot 的运行记录、状态与失败详情。"
        actions={
          <RefreshIndicator
            intervalSeconds={DEFAULT_REFRESH_SECONDS}
            lastUpdatedAt={lastUpdatedAt}
            isRefreshing={isRefreshing || isCountsRefreshing}
            isLoading={isLoading}
            hasData={response !== null}
            hasError={errorForCurrentQuery !== null}
            onRefresh={handleManualRefresh}
          />
        }
      />

      {backgroundFailure ? (
        <div className="inline-alert" role="alert">
          <AlertIcon width="16" height="16" />
          <span>自动刷新失败：{errorForCurrentQuery.message}，当前展示的是上次成功获取的数据。</span>
          <button type="button" className="btn btn-small" onClick={handleManualRefresh}>
            <RefreshIcon width="14" height="14" />
            重试
          </button>
        </div>
      ) : null}

      {initialFailure ? (
        <ErrorState
          title="Autopilot 运行记录加载失败"
          message={errorForCurrentQuery.message}
          onRetry={handleManualRefresh}
        />
      ) : (
        <section className="card runs-card" aria-labelledby="runs-title">
          <div className="card-head">
            <div>
              <h2 id="runs-title">运行记录</h2>
              <p className="card-subtitle">按开始时间倒序 · 数据来自 M1-5 只读查询接口</p>
            </div>
            <span className="card-chip">只读视图</span>
          </div>

          <div className="run-filter-bar" role="group" aria-label="按状态筛选运行记录">
            {statusFilters.map((option) => {
              const active = status === option.value
              const count = filterCount(counts, option.value)
              return (
                <button
                  key={option.value}
                  type="button"
                  className={`run-filter-pill${active ? ' is-active' : ''}`}
                  aria-pressed={active}
                  onClick={() => handleStatusChange(option.value)}
                >
                  <span>{option.label}</span>
                  {count !== undefined ? (
                    <span className="run-filter-count">{formatNumber(count)}</span>
                  ) : null}
                </button>
              )
            })}
          </div>

          {response ? (
            <>
              {response.runs.length === 0 ? (
                <EmptyState
                  title={
                    status === 'all'
                      ? '暂无 Autopilot 运行记录'
                      : `暂无「${activeFilterLabel}」状态的运行记录`
                  }
                  description={
                    status === 'all'
                      ? '已接入的实例尚未产生 Autopilot 运行，或尚未完成首次轮询。'
                      : '可以切换其他状态筛选，或查看全部运行记录。'
                  }
                  icon={<AutopilotIcon width="22" height="22" />}
                />
              ) : (
                <AutopilotRunsTable runs={response.runs} />
              )}

              <div className="run-card-foot">
                <span className="run-total" aria-live="polite">
                  共 {formatNumber(total)} 条记录
                  {total > 0 ? ` · 第 ${Math.min(page, totalPages)} / ${totalPages} 页` : ''}
                </span>
                <RunPagination
                  page={page}
                  pageSize={pageSize}
                  total={total}
                  onPageChange={setPage}
                  onPageSizeChange={handlePageSizeChange}
                />
              </div>
            </>
          ) : switchFailure ? (
            <div className="runs-inline-state">
              <ErrorState
                title="Autopilot 运行记录加载失败"
                message={errorForCurrentQuery.message}
                onRetry={handleManualRefresh}
              />
            </div>
          ) : (
            <RunsTableSkeleton />
          )}

          <p className="run-note">
            字段说明：耗时在运行完成后由接口返回，运行中或缺少完成时间的记录显示占位；失败原因为空时展示占位，不补造数据。M1 为只读视图，不提供重试、导出等写操作。
          </p>
        </section>
      )}
    </>
  )
}

function RunsTableSkeleton() {
  return (
    <div className="runs-table-skeleton" role="status" aria-live="polite">
      <div className="runs-skeleton-scroll">
        <div className="run-skeleton-row run-skeleton-head" aria-hidden="true">
          <span>运行 ID</span>
          <span>Autopilot 名称</span>
          <span>触发方式</span>
          <span>状态</span>
          <span>开始时间</span>
          <span>耗时</span>
          <span>失败原因</span>
        </div>
        {[0, 1, 2, 3, 4].map((row) => (
          <div className="run-skeleton-row" key={row} aria-hidden="true">
            {[0, 1, 2, 3, 4, 5, 6].map((column) => (
              <span className="skeleton skeleton-line" key={column} />
            ))}
          </div>
        ))}
      </div>
      <p className="skeleton-caption">正在加载 Autopilot 运行记录…</p>
    </div>
  )
}
