import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { RefreshIndicator } from '../components/RefreshIndicator'
import { EmptyState, ErrorState } from '../components/States'
import {
  AlertIcon,
  LayersIcon,
  RefreshIcon,
  SearchIcon,
} from '../components/icons'
import { ManagementNoticeBanner, type ManagementNotice } from '../features/management/ManagementNoticeBanner'
import { ManagementPagination } from '../features/management/ManagementPagination'
import { WorkspaceDeleteDialog } from '../features/management/WorkspaceDeleteDialog'
import {
  fetchAllManagedWorkspaces,
  type ManagedWorkspace,
} from '../features/management/api'
import {
  MANAGEMENT_PAGE_SIZE,
  matchesWorkspaceSearch,
  workspaceDisplayId,
  workspaceDisplayName,
  workspaceInstanceName,
} from '../features/management/model'
import {
  checkWorkspacePresence,
  waitForWorkspaceDeletion,
} from '../features/management/refresh'
import { DEFAULT_REFRESH_SECONDS, useAutoRefresh } from '../hooks/useAutoRefresh'
import { PageHeader } from '../layout/PageHeader'
import {
  fetchInstances,
  type InstanceSummary,
} from '../lib/api'
import { formatDateTime, formatNumber } from '../lib/format'
import { useRouter } from '../lib/router'
import '../features/management/management.css'

interface WorkspacesData {
  refreshedAt?: string
  instances: InstanceSummary[]
  workspaces: ManagedWorkspace[]
}

interface WorkspacesPageProps {
  demoMode?: boolean
}

function workspaceRowElementId(
  workspace: Pick<ManagedWorkspace, 'instance_id' | 'id'>,
): string {
  return `workspace-row-${workspace.instance_id}-${workspace.id}`
}

export function WorkspacesPage({ demoMode = false }: WorkspacesPageProps) {
  const { searchParams, navigate } = useRouter()
  const instanceParam = searchParams.get('instance_id')?.trim() ?? ''
  const workspaceParam = searchParams.get('workspace_id')?.trim() ?? ''

  const fetcher = useCallback(async (signal: AbortSignal): Promise<WorkspacesData> => {
    const [instancesResponse, workspacesSnapshot] = await Promise.all([
      fetchInstances(signal),
      fetchAllManagedWorkspaces(undefined, undefined, signal),
    ])
    return {
      refreshedAt: workspacesSnapshot.refreshed_at,
      instances: instancesResponse.instances ?? [],
      workspaces: workspacesSnapshot.workspaces ?? [],
    }
  }, [])

  const {
    data,
    error,
    isLoading,
    isRefreshing,
    lastUpdatedAt,
    intervalSeconds,
    refresh,
  } = useAutoRefresh<WorkspacesData>(fetcher, {
    intervalSeconds: DEFAULT_REFRESH_SECONDS,
  })

  const [search, setSearch] = useState('')
  const [instanceFilter, setInstanceFilter] = useState(instanceParam || 'all')
  const [highlightWorkspaceId, setHighlightWorkspaceId] = useState(workspaceParam)
  const [requestedPage, setRequestedPage] = useState(1)
  const [pageSize, setPageSize] = useState(MANAGEMENT_PAGE_SIZE)
  const [deletingWorkspace, setDeletingWorkspace] = useState<ManagedWorkspace | null>(null)
  const [notice, setNotice] = useState<ManagementNotice | null>(null)
  const verificationRef = useRef<AbortController | null>(null)
  const appliedQueryRef = useRef('')
  const appliedHighlightRef = useRef('')
  const scrolledHighlightRef = useRef('')

  useEffect(() => {
    return () => {
      verificationRef.current?.abort()
    }
  }, [])

  useEffect(() => {
    const signature = `${instanceParam}|${workspaceParam}`
    if (signature === appliedQueryRef.current) {
      return
    }
    appliedQueryRef.current = signature
    appliedHighlightRef.current = ''
    scrolledHighlightRef.current = ''
    setInstanceFilter(instanceParam || 'all')
    setHighlightWorkspaceId(workspaceParam)
    setRequestedPage(1)
  }, [instanceParam, workspaceParam])

  const workspaces = useMemo(() => data?.workspaces ?? [], [data])

  const instanceOptions = useMemo(() => {
    const options = new Map<string, string>()
    for (const instance of data?.instances ?? []) {
      options.set(instance.id, instance.name?.trim() || instance.id)
    }
    for (const workspace of workspaces) {
      if (!options.has(workspace.instance_id)) {
        options.set(workspace.instance_id, workspace.instance_name?.trim() || workspace.instance_id)
      }
    }
    return Array.from(options.entries())
      .map(([id, name]) => ({ id, name }))
      .sort((left, right) => {
        const byName = left.name.localeCompare(right.name, 'zh-CN')
        return byName !== 0 ? byName : left.id.localeCompare(right.id)
      })
  }, [data?.instances, workspaces])

  const filteredWorkspaces = useMemo(() => {
    return workspaces.filter((workspace) => {
      if (instanceFilter !== 'all' && workspace.instance_id !== instanceFilter) {
        return false
      }
      return matchesWorkspaceSearch(workspace, search)
    })
  }, [workspaces, instanceFilter, search])

  const totalPages = Math.max(1, Math.ceil(filteredWorkspaces.length / pageSize))
  const safePage = Math.min(requestedPage, totalPages)
  const pageRows = useMemo(() => {
    const start = (safePage - 1) * pageSize
    return filteredWorkspaces.slice(start, start + pageSize)
  }, [filteredWorkspaces, safePage, pageSize])

  const highlightIndex = highlightWorkspaceId
    ? filteredWorkspaces.findIndex(
        (workspace) =>
          workspace.id === highlightWorkspaceId &&
          (!instanceParam || workspace.instance_id === instanceParam),
      )
    : -1

  const highlightedRow =
    highlightIndex >= 0
      ? (pageRows.find(
          (workspace) =>
            workspace.id === highlightWorkspaceId &&
            (!instanceParam || workspace.instance_id === instanceParam),
        ) ?? null)
      : null

  useEffect(() => {
    if (highlightIndex < 0) {
      return
    }
    const key = `${instanceParam}:${highlightWorkspaceId}`
    if (appliedHighlightRef.current === key) {
      return
    }
    appliedHighlightRef.current = key
    const targetPage = Math.floor(highlightIndex / pageSize) + 1
    if (targetPage !== safePage) {
      setRequestedPage(targetPage)
    }
  }, [highlightIndex, highlightWorkspaceId, instanceParam, pageSize, safePage])

  useEffect(() => {
    if (!highlightedRow) {
      return
    }
    const key = `${highlightedRow.instance_id}:${highlightedRow.id}`
    if (scrolledHighlightRef.current === key) {
      return
    }
    scrolledHighlightRef.current = key
    const row = document.getElementById(workspaceRowElementId(highlightedRow))
    if (!row || typeof row.scrollIntoView !== 'function') {
      return
    }
    const reduceMotion = window.matchMedia?.('(prefers-reduced-motion: reduce)').matches
    row.scrollIntoView({ block: 'center', behavior: reduceMotion ? 'auto' : 'smooth' })
  }, [highlightedRow])

  useEffect(() => {
    if (requestedPage > totalPages) {
      setRequestedPage(totalPages)
    }
  }, [requestedPage, totalPages])

  const hasActiveFilters = instanceFilter !== 'all' || search.trim() !== ''

  const startVerification = useCallback(() => {
    verificationRef.current?.abort()
    const controller = new AbortController()
    verificationRef.current = controller
    return controller
  }, [])

  const handleSearchChange = useCallback((value: string) => {
    setSearch(value)
    setRequestedPage(1)
  }, [])

  const handleInstanceChange = useCallback((value: string) => {
    setInstanceFilter(value)
    setRequestedPage(1)
  }, [])

  const handleClearFilters = useCallback(() => {
    setSearch('')
    setInstanceFilter('all')
    setHighlightWorkspaceId('')
    setRequestedPage(1)
    appliedHighlightRef.current = ''
    scrolledHighlightRef.current = ''
    if (instanceParam || workspaceParam) {
      navigate('/workspaces', { replace: true })
    }
  }, [instanceParam, navigate, workspaceParam])

  const handlePageSizeChange = useCallback((nextSize: number) => {
    setPageSize(nextSize)
    setRequestedPage(1)
  }, [])

  const handleDeleteSuccess = useCallback(
    async ({
      workspace,
      requestId,
    }: {
      workspace: ManagedWorkspace
      requestId: string | null
    }) => {
      setDeletingWorkspace(null)
      const controller = startVerification()
      const name = workspaceDisplayName(workspace)
      setNotice({
        tone: 'info',
        title: '删除请求已成功提交',
        message: `工作区「${name}」已删除，正在等待快照刷新并确认列表…`,
        requestId,
      })
      const outcome = await waitForWorkspaceDeletion(
        workspace.instance_id,
        workspace.id,
        controller.signal,
      )
      if (controller.signal.aborted) {
        return
      }
      refresh()
      if (outcome === 'confirmed') {
        setNotice({
          tone: 'success',
          title: '工作区已删除',
          message: `工作区「${name}」已从快照中移除，列表已刷新。`,
          requestId,
        })
      } else {
        setNotice({
          tone: 'warning',
          title: '删除已成功提交，但快照尚未确认',
          message: '后端已返回成功，但快照在轮询窗口内尚未反映最新状态；请稍后点击「立即刷新」确认。',
          requestId,
        })
      }
    },
    [refresh, startVerification],
  )

  const handleRefreshConfirm = useCallback(
    async (workspace: ManagedWorkspace) => {
      setDeletingWorkspace(null)
      const controller = startVerification()
      const name = workspaceDisplayName(workspace)
      setNotice({
        tone: 'info',
        title: '正在刷新确认',
        message: `正在检查工作区「${name}」是否仍然存在…`,
      })
      const outcome = await waitForWorkspaceDeletion(
        workspace.instance_id,
        workspace.id,
        controller.signal,
      )
      if (controller.signal.aborted) {
        return
      }
      if (outcome === 'confirmed') {
        refresh()
        setNotice({
          tone: 'success',
          title: '刷新确认：工作区已不存在',
          message: `工作区「${name}」已从快照中移除，删除操作已生效。`,
        })
        return
      }
      const presence = await checkWorkspacePresence(
        workspace.instance_id,
        workspace.id,
        controller.signal,
      )
      if (controller.signal.aborted) {
        return
      }
      refresh()
      if (presence === 'missing') {
        setNotice({
          tone: 'success',
          title: '刷新确认：工作区已不存在',
          message: `工作区「${name}」已从快照中移除，删除操作已生效。`,
        })
      } else if (presence === 'present') {
        setNotice({
          tone: 'warning',
          title: '刷新确认：工作区仍存在',
          message: '删除操作未生效，或快照尚未完成同步。请确认最新状态后再决定是否重新发起删除。',
        })
      } else {
        setNotice({
          tone: 'warning',
          title: '刷新确认：暂时无法确认工作区状态',
          message: '刷新请求失败，请稍后点击「立即刷新」确认结果后再决定是否重试。',
        })
      }
    },
    [refresh, startVerification],
  )

  const totalWorkspaces = workspaces.length
  const subtitle = data
    ? `共 ${formatNumber(totalWorkspaces)} 个工作区，分布在 ${formatNumber(instanceOptions.length)} 个实例；删除工作区为不可恢复操作。`
    : '查看并管理各实例下的工作区。'

  return (
    <>
      <PageHeader
        eyebrow="MULTICA HUB / 控制台"
        title="工作区"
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

      {demoMode ? (
        <div className="notice-banner mgmt-demo-banner" role="status">
          <AlertIcon width="16" height="16" />
          <span>
            <strong>Demo 模式：</strong>当前 Hub 运行在 Demo 模式，管理写接口会返回 403{' '}
            <code>management_disabled_in_demo_mode</code>。下方删除操作已禁用，请关闭 Demo
            模式并登录后再操作。
          </span>
        </div>
      ) : null}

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

      {notice ? (
        <ManagementNoticeBanner notice={notice} onDismiss={() => setNotice(null)} />
      ) : null}

      <div className="mgmt-toolbar">
        <div className="search-box">
          <SearchIcon width="16" height="16" className="search-box-icon" aria-hidden="true" />
          <input
            type="search"
            value={search}
            onChange={(event) => handleSearchChange(event.target.value)}
            placeholder="搜索工作区名称、ID、slug、实例…"
            aria-label="搜索工作区名称、ID、slug 或实例"
            autoComplete="off"
            spellCheck={false}
          />
          {search ? (
            <button
              type="button"
              className="search-clear"
              onClick={() => handleSearchChange('')}
              aria-label="清空搜索框"
            >
              ×
            </button>
          ) : null}
        </div>

        <div className="mgmt-filter-group">
          <label className="mgmt-select-field">
            <span>实例</span>
            <select
              value={instanceFilter}
              onChange={(event) => handleInstanceChange(event.target.value)}
              disabled={!data}
            >
              <option value="all">全部实例</option>
              {instanceOptions.map((option) => (
                <option key={option.id} value={option.id}>
                  {option.name}
                </option>
              ))}
            </select>
          </label>
          {hasActiveFilters ? (
            <button type="button" className="btn btn-secondary" onClick={handleClearFilters}>
              清空筛选
            </button>
          ) : null}
        </div>
      </div>

      {isLoading && !data ? <WorkspacesSkeleton /> : null}

      {!data && error && !isLoading ? (
        <ErrorState title="工作区数据加载失败" message={error.message} onRetry={refresh} />
      ) : null}

      {data ? (
        <>
          <section className="card mgmt-card" aria-labelledby="workspaces-list-title">
            <div className="card-head">
              <div>
                <h2 id="workspaces-list-title">工作区列表</h2>
                <p className="card-subtitle">
                  {hasActiveFilters
                    ? `筛选后 ${formatNumber(filteredWorkspaces.length)} 个 / 全部 ${formatNumber(totalWorkspaces)} 个`
                    : `共 ${formatNumber(totalWorkspaces)} 个工作区 · 按实例与名称排序`}
                </p>
              </div>
              <span className="card-chip">M3 管理</span>
            </div>

            {filteredWorkspaces.length === 0 ? (
              hasActiveFilters ? (
                <div className="mgmt-empty">
                  <EmptyState
                    title="没有匹配的工作区"
                    description="未找到符合当前搜索与实例筛选条件的工作区，请尝试调整筛选。"
                    icon={<SearchIcon width="22" height="22" />}
                    compact
                  />
                  <button
                    type="button"
                    className="btn btn-secondary btn-small"
                    onClick={handleClearFilters}
                  >
                    清空筛选
                  </button>
                </div>
              ) : (
                <EmptyState
                  title="暂无工作区"
                  description="已接入实例完成首次轮询后，这里会展示工作区列表与删除入口。"
                  icon={<LayersIcon width="22" height="22" />}
                />
              )
            ) : (
              <>
                <div className="table-scroll">
                  <table className="data-table mgmt-table mgmt-workspaces-table">
                    <thead>
                      <tr>
                        <th scope="col">工作区</th>
                        <th scope="col">所属实例</th>
                        <th scope="col">标识</th>
                        <th scope="col">成员数</th>
                        <th scope="col">描述</th>
                        <th scope="col">创建时间</th>
                        <th scope="col">操作</th>
                      </tr>
                    </thead>
                    <tbody>
                      {pageRows.map((workspace) => (
                        <WorkspaceRow
                          key={`${workspace.instance_id}:${workspace.id}`}
                          workspace={workspace}
                          highlighted={highlightedRow === workspace}
                          demoMode={demoMode}
                          onDelete={() => setDeletingWorkspace(workspace)}
                        />
                      ))}
                    </tbody>
                  </table>
                </div>
                <div className="mgmt-card-foot">
                  <span className="mgmt-card-count">
                    共 {formatNumber(filteredWorkspaces.length)} 个工作区
                    {hasActiveFilters ? ` / 全部 ${formatNumber(totalWorkspaces)} 个` : ''}
                  </span>
                  <ManagementPagination
                    page={safePage}
                    pageSize={pageSize}
                    total={filteredWorkspaces.length}
                    label="工作区分页"
                    onPageChange={setRequestedPage}
                    onPageSizeChange={handlePageSizeChange}
                  />
                </div>
              </>
            )}

            <p className="mgmt-card-note">
              删除工作区会永久删除其任务、文档、Agent、活动日志与附件等数据，不可恢复；操作通过实例
              owner PAT 执行，需要二次确认并写入审计日志。
            </p>
          </section>

          <footer className="overview-meta">
            <span>快照刷新于 {formatDateTime(data.refreshedAt)}</span>
            <span>每 {intervalSeconds} 秒自动刷新</span>
            <span>写操作成功后自动等待快照刷新确认</span>
          </footer>
        </>
      ) : null}

      {deletingWorkspace ? (
        <WorkspaceDeleteDialog
          workspace={deletingWorkspace}
          onClose={() => setDeletingWorkspace(null)}
          onSuccess={handleDeleteSuccess}
          onRefreshConfirm={handleRefreshConfirm}
        />
      ) : null}
    </>
  )
}

function WorkspaceRow({
  workspace,
  highlighted,
  demoMode,
  onDelete,
}: {
  workspace: ManagedWorkspace
  highlighted: boolean
  demoMode: boolean
  onDelete: () => void
}) {
  const name = workspaceDisplayName(workspace)
  const id = workspaceDisplayId(workspace)
  const slug = workspace.slug?.trim() ?? ''
  const issuePrefix = workspace.issue_prefix?.trim() ?? ''
  const description = workspace.description?.trim() ?? ''

  return (
    <tr
      id={workspaceRowElementId(workspace)}
      className={highlighted ? 'mgmt-row-highlight' : undefined}
    >
      <td>
        <div className="mgmt-entity-cell">
          <span className="mgmt-entity-icon" aria-hidden="true">
            <LayersIcon width="16" height="16" />
          </span>
          <div className="mgmt-entity-copy">
            <div className="mgmt-entity-name-row">
              <span className="mgmt-entity-name" title={name}>
                {name}
              </span>
              {highlighted ? <span className="mgmt-locate-badge">已定位</span> : null}
            </div>
            <code className="mgmt-entity-id" title={id}>
              {id}
            </code>
          </div>
        </div>
      </td>
      <td>
        <span className="mgmt-instance-name" title={workspace.instance_id}>
          {workspaceInstanceName(workspace)}
        </span>
      </td>
      <td>
        {slug || issuePrefix ? (
          <div className="mgmt-tag-group">
            {slug ? <span className="workspace-chip">{slug}</span> : null}
            {issuePrefix ? <span className="workspace-chip">{issuePrefix}</span> : null}
          </div>
        ) : (
          <span className="cell-placeholder">—</span>
        )}
      </td>
      <td>
        <span className="count-cell">{formatNumber(workspace.member_count ?? 0)}</span>
      </td>
      <td>
        {description ? (
          <span className="mgmt-description" title={description}>
            {description}
          </span>
        ) : (
          <span className="cell-placeholder">—</span>
        )}
      </td>
      <td>
        <span className="time-cell">{formatDateTime(workspace.created_at)}</span>
      </td>
      <td>
        <button
          type="button"
          className="btn btn-danger-outline btn-small"
          onClick={onDelete}
          disabled={demoMode}
          title={demoMode ? 'Demo 模式不开放管理写操作' : '删除工作区（需二次确认）'}
        >
          删除工作区
        </button>
      </td>
    </tr>
  )
}

function WorkspacesSkeleton() {
  return (
    <div className="card skeleton-card mgmt-skeleton" role="status" aria-live="polite">
      <span className="skeleton skeleton-line skeleton-line-md" />
      <span className="skeleton skeleton-line skeleton-line-full" />
      <span className="skeleton skeleton-line skeleton-line-full" />
      <span className="skeleton skeleton-line skeleton-line-full" />
      <span className="skeleton skeleton-line skeleton-line-full" />
      <p className="skeleton-caption">正在加载工作区…</p>
    </div>
  )
}
