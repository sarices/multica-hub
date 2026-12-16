import { useCallback, useEffect, useRef, useState } from 'react'
import { fetchIssues, type IssuesResponse } from '../lib/api'
import { DEFAULT_REFRESH_SECONDS, useAutoRefresh } from '../hooks/useAutoRefresh'
import { formatDateTime, formatNumber } from '../lib/format'
import { PageHeader } from '../layout/PageHeader'
import { RefreshIndicator } from '../components/RefreshIndicator'
import { EmptyState, ErrorState } from '../components/States'
import { AlertIcon, RefreshIcon, TaskDocIcon } from '../components/icons'
import { TaskStatusFilterBar } from '../features/tasks/TaskStatusFilterBar'
import { TaskTable } from '../features/tasks/TaskTable'
import { Pagination } from '../features/tasks/Pagination'
import {
  TASK_PAGE_SIZE,
  statusFilterCount,
  statusFilterParam,
  type TaskStatusFilter,
} from '../features/tasks/taskFilters'

export function TasksPage() {
  const [statusFilter, setStatusFilter] = useState<TaskStatusFilter>('all')
  const [page, setPage] = useState(1)
  const statusFilterRef = useRef<TaskStatusFilter>('all')
  const pageRef = useRef(1)

  const fetcher = useCallback((signal: AbortSignal) => {
    return fetchIssues(
      {
        status: statusFilterParam(statusFilterRef.current),
        limit: TASK_PAGE_SIZE,
        offset: (pageRef.current - 1) * TASK_PAGE_SIZE,
      },
      signal,
    )
  }, [])

  const {
    data,
    error,
    isLoading,
    isRefreshing,
    lastUpdatedAt,
    intervalSeconds,
    refresh,
  } = useAutoRefresh(fetcher, { intervalSeconds: DEFAULT_REFRESH_SECONDS })

  const totalCount = data
    ? Number.isFinite(data.total)
      ? data.total
      : (data.issues?.length ?? 0)
    : 0
  const totalPages = data ? Math.max(1, Math.ceil(totalCount / TASK_PAGE_SIZE)) : 1
  const displayPage = Math.min(page, totalPages)

  useEffect(() => {
    if (data && page > totalPages) {
      pageRef.current = totalPages
      setPage(totalPages)
      refresh()
    }
  }, [data, page, totalPages, refresh])

  const handleStatusChange = useCallback(
    (next: TaskStatusFilter) => {
      if (next === statusFilterRef.current) {
        return
      }
      statusFilterRef.current = next
      pageRef.current = 1
      setStatusFilter(next)
      setPage(1)
      refresh()
    },
    [refresh],
  )

  const handlePageChange = useCallback(
    (next: number) => {
      const clamped = Math.min(Math.max(1, next), totalPages)
      if (clamped === pageRef.current) {
        return
      }
      pageRef.current = clamped
      setPage(clamped)
      refresh()
    },
    [refresh, totalPages],
  )

  const allTaskCount = data ? statusFilterCount('all', data.facets) : null

  return (
    <>
      <PageHeader
        eyebrow="MULTICA HUB / 控制台"
        title="任务"
        subtitle={
          allTaskCount === null
            ? '跨实例查看全部任务。'
            : `全部实例共 ${formatNumber(allTaskCount)} 个任务`
        }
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

      {isLoading && !data ? <TasksSkeleton /> : null}

      {!data && error && !isLoading ? (
        <ErrorState title="任务数据加载失败" message={error.message} onRetry={refresh} />
      ) : null}

      {data ? (
        <TasksContent
          data={data}
          statusFilter={statusFilter}
          page={displayPage}
          totalPages={totalPages}
          isRefreshing={isRefreshing}
          onStatusChange={handleStatusChange}
          onPageChange={handlePageChange}
        />
      ) : null}
    </>
  )
}

interface TasksContentProps {
  data: IssuesResponse
  statusFilter: TaskStatusFilter
  page: number
  totalPages: number
  isRefreshing: boolean
  onStatusChange: (next: TaskStatusFilter) => void
  onPageChange: (page: number) => void
}

function TasksContent({
  data,
  statusFilter,
  page,
  totalPages,
  isRefreshing,
  onStatusChange,
  onPageChange,
}: TasksContentProps) {
  const issues = data.issues ?? []
  const total = Number.isFinite(data.total) ? data.total : issues.length
  const hasPagination = total > 0

  return (
    <div className="tasks-page">
      <section className="card tasks-card" aria-label="任务列表">
        <div className="tasks-toolbar">
          <TaskStatusFilterBar
            active={statusFilter}
            facets={data.facets}
            onChange={onStatusChange}
          />
        </div>

        {issues.length === 0 ? (
          <EmptyState
            title={statusFilter === 'all' ? '暂无任务数据' : '该状态下暂无任务'}
            description={
              statusFilter === 'all'
                ? '接入实例并完成首次轮询后，这里会显示跨实例任务。'
                : '可以切换到其他状态，查看其余任务。'
            }
            icon={<TaskDocIcon width="22" height="22" />}
          />
        ) : (
          <TaskTable issues={issues} busy={isRefreshing} />
        )}

        <div className="tasks-foot">
          <span className="tasks-total">共 {formatNumber(total)} 个任务</span>
          {hasPagination ? (
            <Pagination page={page} totalPages={totalPages} onPageChange={onPageChange} />
          ) : null}
        </div>
      </section>

      <footer className="overview-meta tasks-meta">
        <span>只读视图 · 仅展示读取接口数据</span>
        {data.refreshed_at ? (
          <span>最近一次轮询刷新 {formatDateTime(data.refreshed_at)}</span>
        ) : null}
      </footer>
    </div>
  )
}

function TasksSkeleton() {
  return (
    <div className="tasks-page">
      <div className="card tasks-card" aria-hidden="true">
        <div className="tasks-toolbar">
          {[0, 1, 2, 3, 4, 5].map((item) => (
            <span className="skeleton skeleton-pill" key={item} />
          ))}
        </div>
        <div className="skeleton-table">
          {[0, 1, 2, 3, 4].map((item) => (
            <span className="skeleton skeleton-line skeleton-line-full" key={item} />
          ))}
        </div>
      </div>
      <p className="skeleton-caption" role="status" aria-live="polite">
        正在加载任务数据…
      </p>
    </div>
  )
}
