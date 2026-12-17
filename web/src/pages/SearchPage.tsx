import {
  useCallback,
  useMemo,
  useRef,
  useState,
  type FormEvent,
  type ReactNode,
} from 'react'
import { ErrorFields } from '../components/ErrorFields'
import { RefreshIndicator } from '../components/RefreshIndicator'
import { EmptyState, ErrorState, LoadingState } from '../components/States'
import { StatusBadge } from '../components/StatusBadge'
import {
  AlertIcon,
  ArrowUpRightIcon,
  LayersIcon,
  MembersIcon,
  MonitorIcon,
  RefreshIcon,
  SearchIcon,
  TaskDocIcon,
} from '../components/icons'
import { fetchAllManagedWorkspaces } from '../features/management/api'
import { DEFAULT_REFRESH_SECONDS, useAutoRefresh } from '../hooks/useAutoRefresh'
import { useQueryAutoRefresh } from '../hooks/useQueryAutoRefresh'
import {
  fetchInstances,
  fetchSearch,
  type InstanceSummary,
  type Issue,
  type Member,
  type SearchResponse,
  type Workspace,
} from '../lib/api'
import { formatDateTime, formatNumber, issueStatusMeta } from '../lib/format'
import { buildMulticaTaskUrl } from '../lib/multicaLinks'
import { Link } from '../lib/router'
import { PageHeader } from '../layout/PageHeader'
import '../features/search/search.css'

const SEARCH_LIMIT = 20
const MAX_QUERY_LENGTH = 200

interface SearchMetadata {
  instances: InstanceSummary[]
  workspaces: Workspace[]
}

export function SearchPage() {
  const [input, setInput] = useState('')
  const [submittedQuery, setSubmittedQuery] = useState('')
  const [validationError, setValidationError] = useState<string | null>(null)
  const inputRef = useRef<HTMLInputElement>(null)

  const metadataFetcher = useCallback(async (signal: AbortSignal): Promise<SearchMetadata> => {
    const [instancesResponse, workspacesSnapshot] = await Promise.all([
      fetchInstances(signal),
      fetchAllManagedWorkspaces(undefined, undefined, signal),
    ])
    return {
      instances: instancesResponse.instances ?? [],
      workspaces: workspacesSnapshot.workspaces ?? [],
    }
  }, [])

  const {
    data: metadata,
    error: metadataError,
    isLoading: isMetadataLoading,
    isRefreshing: isMetadataRefreshing,
    refresh: refreshMetadata,
  } = useAutoRefresh<SearchMetadata>(metadataFetcher, {
    intervalSeconds: DEFAULT_REFRESH_SECONDS,
  })

  const searchQueryKey = submittedQuery ? `search:${submittedQuery}` : 'search:idle'
  const searchFetcher = useCallback(
    (signal: AbortSignal): Promise<SearchResponse | null> => {
      if (!submittedQuery) {
        return Promise.resolve(null)
      }
      return fetchSearch(submittedQuery, SEARCH_LIMIT, signal)
    },
    [submittedQuery],
  )

  const {
    response,
    error: searchError,
    isRefreshing: isSearchRefreshing,
    lastUpdatedAt,
    refresh: refreshSearch,
  } = useQueryAutoRefresh<SearchResponse | null>(searchQueryKey, searchFetcher, {
    intervalSeconds: DEFAULT_REFRESH_SECONDS,
  })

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

  const resolveTaskUrl = useCallback(
    (task: Issue): string | null => {
      const instance = instanceMap.get(task.instance_id)
      const workspaceSlug = workspaceSlugMap.get(`${task.instance_id}:${task.workspace_id}`)
      return buildMulticaTaskUrl({
        apiUrl: instance?.api_url,
        workspaceSlug,
        identifier: task.identifier,
        issueId: task.id,
      })
    },
    [instanceMap, workspaceSlugMap],
  )

  const isSearchPending = submittedQuery !== '' && response === null && searchError === null

  const handleSubmit = useCallback(
    (event: FormEvent<HTMLFormElement>) => {
      event.preventDefault()
      const trimmed = input.trim()
      if (!trimmed) {
        setInput('')
        setSubmittedQuery('')
        setValidationError(null)
        return
      }
      if (Array.from(trimmed).length > MAX_QUERY_LENGTH) {
        setValidationError(`关键词不能超过 ${MAX_QUERY_LENGTH} 个字符`)
        return
      }
      setValidationError(null)
      if (trimmed === submittedQuery) {
        refreshSearch()
      } else {
        setSubmittedQuery(trimmed)
      }
    },
    [input, submittedQuery, refreshSearch],
  )

  const handleClear = useCallback(() => {
    setInput('')
    setSubmittedQuery('')
    setValidationError(null)
    inputRef.current?.focus()
  }, [])

  const handleRefresh = useCallback(() => {
    refreshSearch()
    refreshMetadata()
  }, [refreshMetadata, refreshSearch])

  return (
    <>
      <PageHeader
        eyebrow="MULTICA HUB / 全局搜索"
        title="全局搜索"
        subtitle="跨全部已接入实例同时搜索任务、成员与工作区，并注明所属实例与工作区。"
        actions={
          submittedQuery ? (
            <RefreshIndicator
              intervalSeconds={DEFAULT_REFRESH_SECONDS}
              lastUpdatedAt={lastUpdatedAt}
              isRefreshing={isSearchRefreshing || isMetadataRefreshing}
              isLoading={isSearchPending}
              hasData={response !== null}
              hasError={searchError !== null || metadataError !== null}
              onRefresh={handleRefresh}
            />
          ) : null
        }
      />

      <section className="card search-card" aria-label="全局搜索表单">
        <form className="global-search-form" role="search" onSubmit={handleSubmit}>
          <div className="search-box global-search-box">
            <SearchIcon width="17" height="17" className="search-box-icon" aria-hidden="true" />
            <input
              ref={inputRef}
              type="search"
              value={input}
              onChange={(event) => {
                setInput(event.target.value)
                if (validationError) {
                  setValidationError(null)
                }
              }}
              placeholder="输入任务编号/标题、成员姓名/邮箱、工作区名称/slug"
              aria-label="搜索任务编号、标题、成员姓名、邮箱、工作区名称或 slug"
              aria-describedby="global-search-hint"
              autoComplete="off"
              spellCheck={false}
              maxLength={MAX_QUERY_LENGTH}
            />
            {input || submittedQuery ? (
              <button
                type="button"
                className="search-clear"
                onClick={handleClear}
                aria-label="清空搜索框并重置结果"
              >
                ×
              </button>
            ) : null}
          </div>
          <button
            type="submit"
            className="btn btn-primary global-search-submit"
            aria-busy={isSearchPending}
          >
            {isSearchPending ? (
              <span className="spinner spinner-inline" aria-hidden="true" />
            ) : (
              <SearchIcon width="15" height="15" />
            )}
            {isSearchPending ? '搜索中…' : '搜索'}
          </button>
        </form>
        <p id="global-search-hint" className="global-search-hint">
          按 Enter 或点击「搜索」触发；命中任务编号时精确结果优先。每组默认显示前 {SEARCH_LIMIT}{' '}
          条（后端上限 50），并展示截断前的总数。
        </p>
        {validationError ? (
          <div className="inline-alert search-validation-alert" role="alert">
            <AlertIcon width="16" height="16" />
            <span>{validationError}</span>
          </div>
        ) : null}
      </section>

      {submittedQuery === '' ? (
        <section className="card search-results-card" aria-label="搜索提示">
          <EmptyState
            title="输入关键词开始搜索"
            description="支持任务编号（如 BLUE-343）与标题、成员姓名与邮箱、工作区名称与 slug；搜索范围覆盖全部已接入实例。"
            icon={<SearchIcon width="22" height="22" />}
          />
        </section>
      ) : searchError && response === null ? (
        <section className="card search-results-card" aria-label="搜索失败">
          <ErrorState
            title="搜索失败"
            message={searchError.message}
            onRetry={handleRefresh}
          />
          <div className="search-error-fields">
            <ErrorFields fields={searchError.fields} />
          </div>
        </section>
      ) : response === null ? (
        <section className="card search-results-card" aria-label="搜索加载中">
          <LoadingState label={`正在搜索「${submittedQuery}」…`} />
        </section>
      ) : (
        <>
          {searchError ? (
            <div className="inline-alert" role="alert">
              <AlertIcon width="16" height="16" />
              <span>自动刷新失败：{searchError.message}，当前展示的是上次搜索结果。</span>
              <button type="button" className="btn btn-small" onClick={handleRefresh}>
                <RefreshIcon width="14" height="14" />
                重试
              </button>
            </div>
          ) : null}
          {metadataError ? (
            <div className="inline-alert" role="alert">
              <AlertIcon width="16" height="16" />
              <span>
                实例与工作区元数据加载失败：{metadataError.message}，任务链接可能暂时不可用。
              </span>
              <button type="button" className="btn btn-small" onClick={refreshMetadata}>
                <RefreshIcon width="14" height="14" />
                重试
              </button>
            </div>
          ) : null}
          <SearchResults
            response={response}
            resolveTaskUrl={resolveTaskUrl}
            metadataLoading={isMetadataLoading}
          />
        </>
      )}
    </>
  )
}

interface SearchResultsProps {
  response: SearchResponse
  resolveTaskUrl: (task: Issue) => string | null
  metadataLoading: boolean
}

function SearchResults({ response, resolveTaskUrl, metadataLoading }: SearchResultsProps) {
  const tasks = response.tasks ?? []
  const members = response.members ?? []
  const workspaces = response.workspaces ?? []
  const counts = response.counts ?? {
    tasks: tasks.length,
    members: members.length,
    workspaces: workspaces.length,
    total: tasks.length + members.length + workspaces.length,
  }
  const limit = response.limit ?? SEARCH_LIMIT
  const shownTotal = tasks.length + members.length + workspaces.length

  return (
    <div className="search-results">
      <div className="card search-summary" role="status" aria-live="polite">
        <div className="search-summary-copy">
          <p className="search-summary-query">关键词「{response.query}」</p>
          <p className="search-summary-counts">
            共命中 {formatNumber(counts.total)} 条：任务 {formatNumber(counts.tasks)} · 成员{' '}
            {formatNumber(counts.members)} · 工作区 {formatNumber(counts.workspaces)}
          </p>
        </div>
        <span className="search-summary-chip">每组最多 {formatNumber(limit)} 条</span>
      </div>

      {shownTotal === 0 ? (
        <section className="card search-results-card" aria-label="无搜索结果">
          <EmptyState
            title={`未找到与「${response.query}」匹配的结果`}
            description="请检查关键词拼写，或尝试任务编号、标题片段、成员姓名/邮箱、工作区名称或 slug。"
            icon={<SearchIcon width="22" height="22" />}
          />
        </section>
      ) : (
        <>
          <SearchGroup
            id="search-group-tasks"
            title="任务"
            icon={<TaskDocIcon width="17" height="17" />}
            count={counts.tasks}
            shown={tasks.length}
            limit={limit}
            emptyText="没有匹配的任务"
          >
            <ul className="search-result-list">
              {tasks.map((task) => (
                <li key={`${task.instance_id}:${task.id}`}>
                  <TaskResultItem
                    task={task}
                    taskUrl={resolveTaskUrl(task)}
                    metadataLoading={metadataLoading}
                  />
                </li>
              ))}
            </ul>
          </SearchGroup>

          <SearchGroup
            id="search-group-members"
            title="成员"
            icon={<MembersIcon width="17" height="17" />}
            count={counts.members}
            shown={members.length}
            limit={limit}
            emptyText="没有匹配的成员"
          >
            <ul className="search-result-list">
              {members.map((member) => (
                <li key={`${member.instance_id}:${member.workspace_id}:${member.id}`}>
                  <MemberResultItem member={member} />
                </li>
              ))}
            </ul>
          </SearchGroup>

          <SearchGroup
            id="search-group-workspaces"
            title="工作区"
            icon={<LayersIcon width="17" height="17" />}
            count={counts.workspaces}
            shown={workspaces.length}
            limit={limit}
            emptyText="没有匹配的工作区"
          >
            <ul className="search-result-list">
              {workspaces.map((workspace) => (
                <li key={`${workspace.instance_id}:${workspace.id}`}>
                  <WorkspaceResultItem workspace={workspace} />
                </li>
              ))}
            </ul>
          </SearchGroup>

          <footer className="overview-meta search-meta">
            <span>只读视图 · 搜索结果来自轮询快照</span>
            <span>点击任务在新的标签页打开对应 Multica 实例</span>
            {response.refreshed_at ? (
              <span>快照刷新于 {formatDateTime(response.refreshed_at)}</span>
            ) : null}
          </footer>
        </>
      )}
    </div>
  )
}

interface SearchGroupProps {
  id: string
  title: string
  icon: ReactNode
  count: number
  shown: number
  limit: number
  emptyText: string
  children: ReactNode
}

function SearchGroup({
  id,
  title,
  icon,
  count,
  shown,
  limit,
  emptyText,
  children,
}: SearchGroupProps) {
  const truncated = count > shown
  return (
    <section className="card search-group" aria-labelledby={id}>
      <div className="search-group-head">
        <div className="search-group-title">
          <span className="search-group-icon" aria-hidden="true">
            {icon}
          </span>
          <h2 id={id}>{title}</h2>
          <span className="search-group-count">{formatNumber(count)}</span>
        </div>
        {truncated ? (
          <span className="search-truncated-chip">
            共 {formatNumber(count)} 条，仅显示前 {formatNumber(shown)} 条（limit {limit}）
          </span>
        ) : null}
      </div>
      {shown === 0 ? <p className="search-group-empty">{emptyText}</p> : children}
    </section>
  )
}

function TaskResultItem({
  task,
  taskUrl,
  metadataLoading,
}: {
  task: Issue
  taskUrl: string | null
  metadataLoading: boolean
}) {
  const status = issueStatusMeta(task.status, task.status_name)
  const identifier = task.identifier?.trim() || task.id?.trim() || '—'
  const title = task.title?.trim() || '未命名任务'
  const assignee = task.assignee_name?.trim() || (task.assignee_id ? '未知负责人' : '未指派')
  const instanceName = task.instance_name?.trim() || task.instance_id || '未知实例'
  const workspaceName = task.workspace_name?.trim() || task.workspace_id || '未知工作区'

  const body = (
    <>
      <div className="search-result-main">
        <div className="search-result-title-row">
          <code className="search-result-identifier">{identifier}</code>
          <StatusBadge label={status.label} tone={status.tone} dot />
        </div>
        <p className="search-result-title">{title}</p>
        <div className="search-result-meta">
          <span className="search-result-meta-item">
            <MonitorIcon width="14" height="14" />
            {instanceName}
          </span>
          <span className="workspace-chip">{workspaceName}</span>
          <span className="search-result-meta-item">负责人：{assignee}</span>
        </div>
      </div>
      {taskUrl ? (
        <span className="search-result-action" aria-hidden="true">
          打开任务
          <ArrowUpRightIcon width="15" height="15" />
        </span>
      ) : (
        <span
          className="search-result-unavailable"
          title="缺少实例 API 地址、工作区 slug 或合法 http(s) 地址"
        >
          {metadataLoading ? '正在解析链接…' : '暂不可跳转'}
        </span>
      )}
    </>
  )

  if (taskUrl) {
    return (
      <a
        className="search-result search-result-link"
        href={taskUrl}
        target="_blank"
        rel="noopener noreferrer"
        title={`在 ${instanceName} 的 Multica 中打开任务 ${identifier}`}
      >
        {body}
      </a>
    )
  }

  return (
    <div className="search-result search-result-static" aria-disabled="true">
      {body}
    </div>
  )
}

function MemberResultItem({ member }: { member: Member }) {
  const params = new URLSearchParams()
  if (member.instance_id) {
    params.set('instance_id', member.instance_id)
  }
  if (member.workspace_id) {
    params.set('workspace_id', member.workspace_id)
  }
  if (member.id) {
    params.set('member_id', member.id)
  }
  const query = params.toString()
  const href = `/members${query ? `?${query}` : ''}`
  const name = member.name?.trim() || member.email?.trim() || member.user_id?.trim() || '未命名成员'
  const email = member.email?.trim() || '未提供邮箱'
  const workspaceName = member.workspace_name?.trim() || member.workspace_id || '未知工作区'
  const instanceName = member.instance_name?.trim() || member.instance_id || '未知实例'

  return (
    <Link
      className="search-result search-result-link"
      to={href}
      title={`在成员页定位 ${name}`}
    >
      <div className="search-result-main">
        <p className="search-result-title">{name}</p>
        <div className="search-result-meta">
          <span className="search-result-meta-item">{email}</span>
          <span className="workspace-chip">{workspaceName}</span>
          <span className="search-result-meta-item">
            <MonitorIcon width="14" height="14" />
            {instanceName}
          </span>
        </div>
      </div>
      <span className="search-result-action" aria-hidden="true">
        在成员页查看
        <ArrowUpRightIcon width="15" height="15" />
      </span>
    </Link>
  )
}

function WorkspaceResultItem({ workspace }: { workspace: Workspace }) {
  const params = new URLSearchParams()
  if (workspace.instance_id) {
    params.set('instance_id', workspace.instance_id)
  }
  if (workspace.id) {
    params.set('workspace_id', workspace.id)
  }
  const query = params.toString()
  const href = `/workspaces${query ? `?${query}` : ''}`
  const name =
    workspace.name?.trim() || workspace.slug?.trim() || workspace.id?.trim() || '未命名工作区'
  const slug = workspace.slug?.trim() || '无 slug'
  const instanceName = workspace.instance_name?.trim() || workspace.instance_id || '未知实例'

  return (
    <Link
      className="search-result search-result-link"
      to={href}
      title={`在工作区页定位 ${name}`}
    >
      <div className="search-result-main">
        <p className="search-result-title">{name}</p>
        <div className="search-result-meta">
          <code className="search-result-slug">{slug}</code>
          <span className="search-result-meta-item">
            <MonitorIcon width="14" height="14" />
            {instanceName}
          </span>
        </div>
      </div>
      <span className="search-result-action" aria-hidden="true">
        在工作区页查看
        <ArrowUpRightIcon width="15" height="15" />
      </span>
    </Link>
  )
}
