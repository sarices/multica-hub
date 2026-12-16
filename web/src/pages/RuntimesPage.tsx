import { useCallback, useMemo, useState } from 'react'
import { AlertIcon, RefreshIcon } from '../components/icons'
import { RefreshIndicator } from '../components/RefreshIndicator'
import { ErrorState } from '../components/States'
import { RuntimeListCard } from '../features/runtimes/RuntimeListCard'
import { RuntimeSummaryCards } from '../features/runtimes/RuntimeSummaryCards'
import { RuntimesSkeleton } from '../features/runtimes/RuntimesSkeleton'
import {
  ALL_RUNTIMES_STATUS,
  RUNTIMES_PAGE_SIZE,
  paginateRuntimes,
  queryRuntimes,
  runtimeStatusOptions,
  summarizeRuntimes,
} from '../features/runtimes/model'
import { DEFAULT_REFRESH_SECONDS, useAutoRefresh } from '../hooks/useAutoRefresh'
import { PageHeader } from '../layout/PageHeader'
import { fetchRuntimes } from '../lib/api'
import { formatDateTime, formatNumber } from '../lib/format'
import '../features/runtimes/runtimes.css'

export function RuntimesPage() {
  const fetcher = useCallback((signal: AbortSignal) => fetchRuntimes(signal), [])
  const {
    data,
    error,
    isLoading,
    isRefreshing,
    lastUpdatedAt,
    intervalSeconds,
    refresh,
  } = useAutoRefresh(fetcher, { intervalSeconds: DEFAULT_REFRESH_SECONDS })

  const [search, setSearch] = useState('')
  const [statusFilter, setStatusFilter] = useState(ALL_RUNTIMES_STATUS)
  const [requestedPage, setRequestedPage] = useState(1)

  const runtimes = data?.runtimes ?? []
  const summary = useMemo(() => summarizeRuntimes(runtimes), [runtimes])
  const filtered = useMemo(
    () => queryRuntimes(runtimes, { search, status: statusFilter }),
    [runtimes, search, statusFilter],
  )
  const page = useMemo(
    () => paginateRuntimes(filtered, requestedPage, RUNTIMES_PAGE_SIZE),
    [filtered, requestedPage],
  )
  const statusOptions = useMemo(
    () => runtimeStatusOptions(runtimes, statusFilter),
    [runtimes, statusFilter],
  )

  const handleSearchChange = useCallback((value: string) => {
    setSearch(value)
    setRequestedPage(1)
  }, [])

  const handleStatusChange = useCallback((value: string) => {
    setStatusFilter(value)
    setRequestedPage(1)
  }, [])

  const handleClearFilters = useCallback(() => {
    setSearch('')
    setStatusFilter(ALL_RUNTIMES_STATUS)
    setRequestedPage(1)
  }, [])

  const subtitle = data
    ? `${formatNumber(summary.total)} 个运行时，${formatNumber(summary.online)} 个在线`
    : '查看智能体运行时状态。'

  return (
    <>
      <PageHeader
        eyebrow="MULTICA HUB / 控制台"
        title="运行时"
        subtitle={subtitle}
        actions={
          <RefreshIndicator
            intervalSeconds={intervalSeconds}
            lastUpdatedAt={lastUpdatedAt}
            isRefreshing={isRefreshing}
            isLoading={isLoading}
            hasData={data !== null}
            hasError={error !== null}
            onRefresh={refresh}
          />
        }
      />

      {error && data ? (
        <div className="inline-alert" role="alert">
          <AlertIcon width="16" height="16" />
          <span>自动刷新失败：{error.message}，当前展示的是上次成功获取的数据。</span>
          <button type="button" className="btn btn-small" onClick={refresh}>
            <RefreshIcon width="14" height="14" />
            重试
          </button>
        </div>
      ) : null}

      {isLoading && !data ? <RuntimesSkeleton /> : null}

      {!data && error && !isLoading ? (
        <ErrorState title="运行时数据加载失败" message={error.message} onRetry={refresh} />
      ) : null}

      {data ? (
        <div className="runtimes">
          <RuntimeSummaryCards summary={summary} />
          <RuntimeListCard
            totalRuntimes={runtimes.length}
            page={page}
            statusOptions={statusOptions}
            search={search}
            statusFilter={statusFilter}
            onSearchChange={handleSearchChange}
            onStatusChange={handleStatusChange}
            onPageChange={setRequestedPage}
            onClearFilters={handleClearFilters}
          />
          <footer className="overview-meta">
            <span>最近一次轮询刷新 {formatDateTime(data.refreshed_at)}</span>
            <span>刷新周期 {intervalSeconds} 秒</span>
          </footer>
        </div>
      ) : null}
    </>
  )
}
