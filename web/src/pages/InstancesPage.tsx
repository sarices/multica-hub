import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { fetchInstances, type InstancesResponse } from '../lib/api'
import { DEFAULT_REFRESH_SECONDS, useAutoRefresh } from '../hooks/useAutoRefresh'
import { formatDateTime, formatNumber } from '../lib/format'
import { PageHeader } from '../layout/PageHeader'
import { RefreshIndicator } from '../components/RefreshIndicator'
import { ErrorState } from '../components/States'
import { AlertIcon, PlusIcon, SearchIcon } from '../components/icons'
import { InstancesStats } from '../features/instances/InstancesStats'
import { InstancesTable } from '../features/instances/InstancesTable'
import {
  INSTANCES_PAGE_SIZE,
  matchesInstanceSearch,
  summarizeInstances,
} from '../features/instances/model'

export function InstancesPage() {
  const fetcher = useCallback((signal: AbortSignal) => fetchInstances(signal), [])
  const { data, error, isLoading, isRefreshing, lastUpdatedAt, intervalSeconds, refresh } =
    useAutoRefresh<InstancesResponse>(fetcher, {
      intervalSeconds: DEFAULT_REFRESH_SECONDS,
    })

  const [query, setQuery] = useState('')
  const [page, setPage] = useState(1)
  const [showAddNotice, setShowAddNotice] = useState(false)
  const searchInputRef = useRef<HTMLInputElement>(null)

  useEffect(() => {
    function handleKeyDown(event: KeyboardEvent) {
      if ((event.metaKey || event.ctrlKey) && event.key.toLowerCase() === 'k') {
        event.preventDefault()
        searchInputRef.current?.focus()
        searchInputRef.current?.select()
      }
    }
    window.addEventListener('keydown', handleKeyDown)
    return () => window.removeEventListener('keydown', handleKeyDown)
  }, [])

  const allInstances = useMemo(() => data?.instances ?? [], [data])
  const stats = useMemo(
    () => summarizeInstances(allInstances, data?.total ?? allInstances.length),
    [allInstances, data?.total],
  )
  const filteredInstances = useMemo(
    () => allInstances.filter((instance) => matchesInstanceSearch(instance, query)),
    [allInstances, query],
  )
  const totalPages = Math.max(1, Math.ceil(filteredInstances.length / INSTANCES_PAGE_SIZE))
  const safePage = Math.min(page, totalPages)
  const pageRows = useMemo(() => {
    const start = (safePage - 1) * INSTANCES_PAGE_SIZE
    return filteredInstances.slice(start, start + INSTANCES_PAGE_SIZE)
  }, [filteredInstances, safePage])

  useEffect(() => {
    if (page > totalPages) {
      setPage(totalPages)
    }
  }, [page, totalPages])

  function handleQueryChange(value: string) {
    setQuery(value)
    setPage(1)
  }

  function clearSearch() {
    setQuery('')
    setPage(1)
    searchInputRef.current?.focus()
  }

  function handlePageChange(nextPage: number) {
    setPage(Math.min(Math.max(1, nextPage), totalPages))
  }

  const subtitle = data
    ? `已接入 ${formatNumber(stats.total)} 个 Multica 实例 · 统一管理、监控与同步多实例状态。`
    : '统一管理、监控与同步多实例状态。'
  const extraInstances = data ? Math.max(0, data.total - data.instances.length) : 0

  return (
    <>
      <PageHeader
        eyebrow="MULTICA HUB / 控制台"
        title="实例"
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

      <div className="instances-toolbar">
        <div className="search-box">
          <SearchIcon width="16" height="16" className="search-box-icon" aria-hidden="true" />
          <input
            ref={searchInputRef}
            type="search"
            value={query}
            onChange={(event) => handleQueryChange(event.target.value)}
            placeholder="搜索实例、API 地址…"
            aria-label="搜索实例、API 地址"
            autoComplete="off"
            spellCheck={false}
          />
          {query ? (
            <button
              type="button"
              className="search-clear"
              onClick={clearSearch}
              aria-label="清空搜索框"
            >
              ×
            </button>
          ) : (
            <kbd className="search-kbd" aria-hidden="true">
              ⌘K
            </kbd>
          )}
        </div>

        <button
          type="button"
          className="btn btn-primary btn-add-instance"
          onClick={() => setShowAddNotice(true)}
          aria-expanded={showAddNotice}
          aria-controls="add-instance-notice"
        >
          <PlusIcon width="16" height="16" />
          添加实例
        </button>
      </div>

      {showAddNotice ? (
        <div
          className="notice-banner instances-readonly-notice"
          id="add-instance-notice"
          role="status"
        >
          <AlertIcon width="16" height="16" />
          <span>
            <strong>添加实例暂未开放：</strong>M1 为只读版本，当前页面仅展示实例状态，不会提交任何写入请求。
          </span>
          <button
            type="button"
            className="btn btn-secondary btn-small"
            onClick={() => setShowAddNotice(false)}
          >
            知道了
          </button>
        </div>
      ) : null}

      {error && data ? (
        <div className="inline-alert" role="alert">
          <AlertIcon width="16" height="16" />
          <span>自动刷新失败：{error.message}，当前展示的是上次成功获取的数据。</span>
          <button type="button" className="btn btn-small" onClick={refresh}>
            重试
          </button>
        </div>
      ) : null}

      {extraInstances > 0 ? (
        <div className="notice-banner" role="status">
          <AlertIcon width="16" height="16" />
          <span>
            后端共有 {formatNumber(data?.total ?? 0)} 个实例，当前页面按前{' '}
            {formatNumber(data?.instances.length ?? 0)} 个实例进行统计与筛选。
          </span>
        </div>
      ) : null}

      {isLoading && !data ? <InstancesSkeleton /> : null}

      {!data && error && !isLoading ? (
        <ErrorState title="实例数据加载失败" message={error.message} onRetry={refresh} />
      ) : null}

      {data ? (
        <div className="instances">
          <InstancesStats stats={stats} />
          <InstancesTable
            rows={pageRows}
            filteredTotal={filteredInstances.length}
            total={stats.total}
            query={query}
            page={safePage}
            totalPages={totalPages}
            onPageChange={handlePageChange}
            onClearSearch={clearSearch}
          />
          <footer className="overview-meta">
            <span>快照刷新于 {formatDateTime(data.refreshed_at)}</span>
            <span>每 {intervalSeconds} 秒自动刷新</span>
            <span>只读模式 · 不提供写入操作</span>
          </footer>
        </div>
      ) : null}
    </>
  )
}

function InstancesSkeleton() {
  return (
    <div className="instances" role="status" aria-live="polite">
      <div className="instances-stats" aria-hidden="true">
        {[0, 1, 2].map((item) => (
          <div className="card kpi-card skeleton-card" key={item}>
            <span className="skeleton skeleton-line skeleton-line-sm" />
            <span className="skeleton skeleton-line skeleton-line-lg" />
            <span className="skeleton skeleton-line skeleton-line-md" />
          </div>
        ))}
      </div>
      <div className="card skeleton-card skeleton-table" aria-hidden="true">
        <span className="skeleton skeleton-line skeleton-line-md" />
        <span className="skeleton skeleton-line skeleton-line-full" />
        <span className="skeleton skeleton-line skeleton-line-full" />
        <span className="skeleton skeleton-line skeleton-line-full" />
      </div>
      <p className="skeleton-caption">正在加载实例数据…</p>
    </div>
  )
}
