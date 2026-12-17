import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import {
  ApiError,
  exportTasksCsv,
  fetchAllAgents,
  fetchInstances,
  fetchIssues,
  type Agent,
  type InstanceSummary,
  type Issue,
  type IssuesResponse,
} from '../lib/api'
import { fetchAllManagedWorkspaces, type ManagedWorkspace } from '../features/management/api'
import { ExportErrorAlert } from '../components/ExportErrorAlert'
import { RefreshIndicator } from '../components/RefreshIndicator'
import { EmptyState, ErrorState } from '../components/States'
import {
  AlertIcon,
  DownloadIcon,
  RefreshIcon,
  TaskDocIcon,
} from '../components/icons'
import { TaskStatusFilterBar } from '../features/tasks/TaskStatusFilterBar'
import { TaskTable } from '../features/tasks/TaskTable'
import { Pagination } from '../features/tasks/Pagination'
import {
  TASK_PAGE_SIZE,
  buildTaskIssuesQuery,
  hasActiveTaskFilters,
  statusFilterCount,
  type TaskStatusFilter,
} from '../features/tasks/taskFilters'
import { DEFAULT_REFRESH_SECONDS, useAutoRefresh } from '../hooks/useAutoRefresh'
import { PageHeader } from '../layout/PageHeader'
import { triggerBlobDownload } from '../lib/download'
import { formatDateTime, formatNumber } from '../lib/format'
import { buildMulticaTaskUrl } from '../lib/multicaLinks'

interface TaskMetadata {
  instances: InstanceSummary[]
  workspaces: ManagedWorkspace[]
  agents: Agent[]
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

export function TasksPage() {
  const [statusFilter, setStatusFilter] = useState<TaskStatusFilter>('all')
  const [workspaceFilter, setWorkspaceFilter] = useState('all')
  const [agentFilter, setAgentFilter] = useState('all')
  const [page, setPage] = useState(1)
  const [isExporting, setIsExporting] = useState(false)
  const [exportError, setExportError] = useState<ApiError | null>(null)
  const [exportedFilename, setExportedFilename] = useState<string | null>(null)
  const statusFilterRef = useRef<TaskStatusFilter>('all')
  const workspaceFilterRef = useRef('all')
  const agentFilterRef = useRef('all')
  const pageRef = useRef(1)
  const exportingRef = useRef(false)

  const metadataFetcher = useCallback(async (signal: AbortSignal): Promise<TaskMetadata> => {
    const [instancesResponse, workspacesSnapshot, agentsResponse] = await Promise.all([
      fetchInstances(signal),
      fetchAllManagedWorkspaces(undefined, undefined, signal),
      fetchAllAgents(signal),
    ])
    return {
      instances: instancesResponse.instances ?? [],
      workspaces: workspacesSnapshot.workspaces ?? [],
      agents: agentsResponse.agents ?? [],
    }
  }, [])

  const {
    data: metadata,
    error: metadataError,
    isLoading: isMetadataLoading,
    isRefreshing: isMetadataRefreshing,
    refresh: refreshMetadata,
  } = useAutoRefresh<TaskMetadata>(metadataFetcher, {
    intervalSeconds: DEFAULT_REFRESH_SECONDS,
  })

  const fetcher = useCallback((signal: AbortSignal) => {
    const filters = buildTaskIssuesQuery({
      status: statusFilterRef.current,
      workspaceId: workspaceFilterRef.current,
      agentId: agentFilterRef.current,
    })
    return fetchIssues(
      {
        ...filters,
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

  const resetAndRefresh = useCallback(() => {
    pageRef.current = 1
    setPage(1)
    setExportError(null)
    setExportedFilename(null)
    refresh()
  }, [refresh])

  const handleStatusChange = useCallback(
    (next: TaskStatusFilter) => {
      if (next === statusFilterRef.current) {
        return
      }
      statusFilterRef.current = next
      setStatusFilter(next)
      resetAndRefresh()
    },
    [resetAndRefresh],
  )

  const handleWorkspaceChange = useCallback(
    (next: string) => {
      if (next === workspaceFilterRef.current) {
        return
      }
      workspaceFilterRef.current = next
      setWorkspaceFilter(next)
      resetAndRefresh()
    },
    [resetAndRefresh],
  )

  const handleAgentChange = useCallback(
    (next: string) => {
      if (next === agentFilterRef.current) {
        return
      }
      agentFilterRef.current = next
      setAgentFilter(next)
      resetAndRefresh()
    },
    [resetAndRefresh],
  )

  const handleClearFilters = useCallback(() => {
    statusFilterRef.current = 'all'
    workspaceFilterRef.current = 'all'
    agentFilterRef.current = 'all'
    setStatusFilter('all')
    setWorkspaceFilter('all')
    setAgentFilter('all')
    resetAndRefresh()
  }, [resetAndRefresh])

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

  const handleManualRefresh = useCallback(() => {
    refresh()
    refreshMetadata()
  }, [refresh, refreshMetadata])

  const handleExport = useCallback(async () => {
    if (exportingRef.current) {
      return
    }
    exportingRef.current = true
    setIsExporting(true)
    setExportError(null)
    setExportedFilename(null)
    try {
      const filters = buildTaskIssuesQuery({
        status: statusFilterRef.current,
        workspaceId: workspaceFilterRef.current,
        agentId: agentFilterRef.current,
      })
      const file = await exportTasksCsv(filters)
      triggerBlobDownload(file.filename, file.blob)
      setExportedFilename(file.filename)
    } catch (caught) {
      setExportError(toApiError(caught))
    } finally {
      exportingRef.current = false
      setIsExporting(false)
    }
  }, [])

  const instanceMap = useMemo(() => {
    const map = new Map<string, InstanceSummary>()
    for (const instance of metadata?.instances ?? []) {
      map.set(instance.id, instance)
    }
    return map
  }, [metadata])

  const workspaceSlugMap = useMemo(() => {
    const map = new Map<string, string>()
    for (const workspace of metadata?.workspaces ?? []) {
      const slug = workspace.slug?.trim()
      if (slug) {
        map.set(`${workspace.instance_id}:${workspace.id}`, slug)
      }
    }
    return map
  }, [metadata])

  const getTaskUrl = useCallback(
    (issue: Issue): string | null => {
      const instance = instanceMap.get(issue.instance_id)
      const workspaceSlug = workspaceSlugMap.get(`${issue.instance_id}:${issue.workspace_id}`)
      return buildMulticaTaskUrl({
        apiUrl: instance?.api_url,
        workspaceSlug,
        identifier: issue.identifier,
        issueId: issue.id,
      })
    },
    [instanceMap, workspaceSlugMap],
  )

  const workspaceOptions = useMemo(() => {
    return [...(metadata?.workspaces ?? [])].sort((left, right) => {
      const byName = (left.name || left.id).localeCompare(right.name || right.id, 'zh-CN')
      if (byName !== 0) {
        return byName
      }
      return `${left.instance_id}:${left.id}`.localeCompare(`${right.instance_id}:${right.id}`)
    })
  }, [metadata?.workspaces])

  const agentOptions = useMemo(() => {
    return [...(metadata?.agents ?? [])].sort((left, right) => {
      const byName = (left.name || left.id).localeCompare(right.name || right.id, 'zh-CN')
      if (byName !== 0) {
        return byName
      }
      return `${left.instance_id}:${left.id}`.localeCompare(`${right.instance_id}:${right.id}`)
    })
  }, [metadata?.agents])

  const allTaskCount = data ? statusFilterCount('all', data.facets) : null
  const scopedFilterActive = workspaceFilter !== 'all' || agentFilter !== 'all'
  const subtitle =
    allTaskCount === null
      ? '跨实例查看全部任务。'
      : scopedFilterActive
        ? `当前筛选范围共 ${formatNumber(allTaskCount)} 个任务`
        : `全部实例共 ${formatNumber(allTaskCount)} 个任务`

  return (
    <>
      <PageHeader
        eyebrow="MULTICA HUB / 控制台"
        title="任务"
        subtitle={subtitle}
        actions={
          <RefreshIndicator
            intervalSeconds={intervalSeconds}
            lastUpdatedAt={lastUpdatedAt}
            isRefreshing={isRefreshing || isMetadataRefreshing}
            isLoading={isLoading}
            hasData={data !== null}
            hasError={error !== null || metadataError !== null}
            onRefresh={handleManualRefresh}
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

      {metadataError ? (
        <div className="inline-alert" role="alert">
          <AlertIcon width="16" height="16" />
          <span>
            实例、工作区或 Agent 元数据加载失败：{metadataError.message}
            ，筛选选项与任务跳转可能暂不可用。
          </span>
          <button type="button" className="btn btn-small" onClick={refreshMetadata}>
            <RefreshIcon width="14" height="14" />
            重试
          </button>
        </div>
      ) : null}

      {exportedFilename ? (
        <div className="notice-banner tasks-export-success" role="status">
          <DownloadIcon width="16" height="16" />
          <span>
            已导出 <code>{exportedFilename}</code>
            ：包含当前筛选条件下的全部匹配任务（非仅当前页），时间与文件名日期使用浏览器本地时区。
          </span>
        </div>
      ) : null}

      {exportError ? (
        <ExportErrorAlert error={exportError} onRetry={handleExport} retrying={isExporting} />
      ) : null}

      {isLoading && !data ? <TasksSkeleton /> : null}

      {!data && error && !isLoading ? (
        <ErrorState title="任务数据加载失败" message={error.message} onRetry={handleManualRefresh} />
      ) : null}

      {data ? (
        <TasksContent
          data={data}
          statusFilter={statusFilter}
          workspaceFilter={workspaceFilter}
          agentFilter={agentFilter}
          workspaceOptions={workspaceOptions}
          agentOptions={agentOptions}
          metadataReady={metadata !== null}
          metadataLoading={isMetadataLoading}
          page={displayPage}
          totalPages={totalPages}
          isRefreshing={isRefreshing}
          isExporting={isExporting}
          getTaskUrl={getTaskUrl}
          onStatusChange={handleStatusChange}
          onWorkspaceChange={handleWorkspaceChange}
          onAgentChange={handleAgentChange}
          onClearFilters={handleClearFilters}
          onExport={handleExport}
          onPageChange={handlePageChange}
        />
      ) : null}
    </>
  )
}

interface TasksContentProps {
  data: IssuesResponse
  statusFilter: TaskStatusFilter
  workspaceFilter: string
  agentFilter: string
  workspaceOptions: ManagedWorkspace[]
  agentOptions: Agent[]
  metadataReady: boolean
  metadataLoading: boolean
  page: number
  totalPages: number
  isRefreshing: boolean
  isExporting: boolean
  getTaskUrl: (issue: Issue) => string | null
  onStatusChange: (next: TaskStatusFilter) => void
  onWorkspaceChange: (next: string) => void
  onAgentChange: (next: string) => void
  onClearFilters: () => void
  onExport: () => void
  onPageChange: (page: number) => void
}

function TasksContent({
  data,
  statusFilter,
  workspaceFilter,
  agentFilter,
  workspaceOptions,
  agentOptions,
  metadataReady,
  metadataLoading,
  page,
  totalPages,
  isRefreshing,
  isExporting,
  getTaskUrl,
  onStatusChange,
  onWorkspaceChange,
  onAgentChange,
  onClearFilters,
  onExport,
  onPageChange,
}: TasksContentProps) {
  const issues = data.issues ?? []
  const total = Number.isFinite(data.total) ? data.total : issues.length
  const hasPagination = total > 0
  const hasFilters = hasActiveTaskFilters({
    status: statusFilter,
    workspaceId: workspaceFilter,
    agentId: agentFilter,
  })
  const metadataHint = metadataLoading
    ? '正在加载筛选选项…'
    : !metadataReady
      ? '筛选选项加载失败'
      : undefined

  return (
    <div className="tasks-page">
      <section className="card tasks-card" aria-label="任务列表">
        <div className="tasks-toolbar">
          <TaskStatusFilterBar
            active={statusFilter}
            facets={data.facets}
            onChange={onStatusChange}
          />
          <div className="tasks-toolbar-controls">
            <label className="task-select-field" title={metadataHint}>
              <span>工作区</span>
              <select
                value={workspaceFilter}
                onChange={(event) => onWorkspaceChange(event.target.value)}
                disabled={!metadataReady}
                aria-label="按工作区筛选任务"
              >
                <option value="all">全部工作区</option>
                {workspaceOptions.map((workspace) => (
                  <option
                    key={`${workspace.instance_id}:${workspace.id}`}
                    value={workspace.id}
                  >
                    {workspace.name?.trim() || workspace.id}
                    {workspace.instance_name?.trim() ? ` · ${workspace.instance_name}` : ''}
                  </option>
                ))}
              </select>
            </label>
            <label className="task-select-field" title={metadataHint}>
              <span>Agent</span>
              <select
                value={agentFilter}
                onChange={(event) => onAgentChange(event.target.value)}
                disabled={!metadataReady}
                aria-label="按负责人 Agent 筛选任务"
              >
                <option value="all">全部 Agent</option>
                {agentOptions.map((agent) => (
                  <option key={`${agent.instance_id}:${agent.id}`} value={agent.id}>
                    {agent.name?.trim() || agent.id}
                    {agent.workspace_name?.trim() ? ` · ${agent.workspace_name}` : ''}
                  </option>
                ))}
              </select>
            </label>
            {hasFilters ? (
              <button
                type="button"
                className="btn btn-secondary btn-small"
                onClick={onClearFilters}
              >
                清空筛选
              </button>
            ) : null}
            <button
              type="button"
              className="btn btn-primary tasks-export-btn"
              onClick={onExport}
              disabled={isExporting}
              aria-busy={isExporting}
              title="导出当前筛选下的全部任务（不分页）"
            >
              {isExporting ? (
                <span className="spinner spinner-inline" aria-hidden="true" />
              ) : (
                <DownloadIcon width="15" height="15" />
              )}
              {isExporting ? '导出中…' : '导出 CSV'}
            </button>
          </div>
        </div>

        {issues.length === 0 ? (
          <EmptyState
            title={hasFilters ? '当前筛选条件下暂无任务' : '暂无任务数据'}
            description={
              hasFilters
                ? '可以调整或清空状态、工作区、Agent 筛选条件后重试。'
                : '接入实例并完成首次轮询后，这里会显示跨实例任务。'
            }
            icon={<TaskDocIcon width="22" height="22" />}
          />
        ) : (
          <TaskTable issues={issues} busy={isRefreshing} getTaskUrl={getTaskUrl} />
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
        <span>点击任务标题在新的标签页打开对应 Multica 实例</span>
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
