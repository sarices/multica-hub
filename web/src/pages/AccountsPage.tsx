import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { ErrorFields } from '../components/ErrorFields'
import { RefreshIndicator } from '../components/RefreshIndicator'
import { EmptyState, ErrorState, LoadingState } from '../components/States'
import { StatusBadge } from '../components/StatusBadge'
import { AlertIcon, RefreshIcon, SearchIcon } from '../components/icons'
import { AccountDeleteDialog } from '../features/accounts/AccountDeleteDialog'
import { fetchAccounts, type Account, type AccountMembership } from '../features/accounts/api'
import {
  ACCOUNT_ROLE_FILTER_OPTIONS,
  ACCOUNT_STATUS_FILTER_OPTIONS,
  accountAvatarTone,
  accountDisplayName,
  accountInitials,
  accountStatusMeta,
  instanceErrorMeta,
  lookupAccount,
  membershipRoleMeta,
  membershipWorkspaceName,
  toManagedMember,
} from '../features/accounts/model'
import { MemberRemoveDialog } from '../features/management/MemberRemoveDialog'
import { MemberRoleDialog } from '../features/management/MemberRoleDialog'
import {
  ManagementNoticeBanner,
  type ManagementNotice,
} from '../features/management/ManagementNoticeBanner'
import { ManagementPagination } from '../features/management/ManagementPagination'
import {
  fetchAllManagedWorkspaces,
  type ManagedMember,
  type ManagedWorkspace,
  type MemberRole,
} from '../features/management/api'
import { memberDisplayName, memberRoleLabel } from '../features/management/model'
import { DEFAULT_REFRESH_SECONDS } from '../hooks/useAutoRefresh'
import { useQueryAutoRefresh } from '../hooks/useQueryAutoRefresh'
import { PageHeader } from '../layout/PageHeader'
import { fetchInstances, type InstanceSummary } from '../lib/api'
import { formatDateTime, formatNumber } from '../lib/format'
import '../features/management/management.css'
import '../features/accounts/accounts.css'

const ACCOUNT_PAGE_SIZE = 50
const FILTER_INPUT_DEBOUNCE_MS = 320

interface AccountFilters {
  instanceId: string
  workspaceId: string
  role: string
  status: string
  q: string
}

const EMPTY_FILTERS: AccountFilters = {
  instanceId: '',
  workspaceId: '',
  role: '',
  status: '',
  q: '',
}

interface RoleTarget {
  account: Account
  membership: AccountMembership
}

interface RemoveTarget {
  account: Account
  membership: AccountMembership
}

interface AccountsPageProps {
  demoMode?: boolean
}

function hasAnyFilter(filters: AccountFilters): boolean {
  return Boolean(
    filters.instanceId || filters.workspaceId || filters.role || filters.status || filters.q,
  )
}

function cleanFilters(filters: AccountFilters): AccountFilters {
  return {
    instanceId: filters.instanceId.trim(),
    workspaceId: filters.workspaceId.trim(),
    role: filters.role,
    status: filters.status,
    q: filters.q.trim(),
  }
}

export function AccountsPage({ demoMode = false }: AccountsPageProps) {
  const [filters, setFilters] = useState<AccountFilters>(EMPTY_FILTERS)
  const [appliedFilters, setAppliedFilters] = useState<AccountFilters>(EMPTY_FILTERS)
  const [page, setPage] = useState(1)
  const [pageSize, setPageSize] = useState(ACCOUNT_PAGE_SIZE)

  const [instances, setInstances] = useState<InstanceSummary[]>([])
  const [workspaces, setWorkspaces] = useState<ManagedWorkspace[]>([])
  const [workspacesFailed, setWorkspacesFailed] = useState(false)

  const [notice, setNotice] = useState<ManagementNotice | null>(null)
  const [roleTarget, setRoleTarget] = useState<RoleTarget | null>(null)
  const [removeTarget, setRemoveTarget] = useState<RemoveTarget | null>(null)
  const [deleteTarget, setDeleteTarget] = useState<Account | null>(null)

  const filterTimerRef = useRef<number | null>(null)
  const verificationRef = useRef<AbortController | null>(null)

  const clearFilterTimer = useCallback(() => {
    if (filterTimerRef.current !== null) {
      window.clearTimeout(filterTimerRef.current)
      filterTimerRef.current = null
    }
  }, [])

  useEffect(() => {
    clearFilterTimer()
    return () => {
      clearFilterTimer()
      verificationRef.current?.abort()
    }
  }, [clearFilterTimer])

  useEffect(() => {
    const controller = new AbortController()
    fetchInstances(controller.signal)
      .then((response) => {
        if (!controller.signal.aborted) {
          setInstances(response.instances ?? [])
        }
      })
      .catch(() => {
        if (!controller.signal.aborted) {
          setInstances([])
        }
      })
    fetchAllManagedWorkspaces(undefined, undefined, controller.signal)
      .then((snapshot) => {
        if (controller.signal.aborted) {
          return
        }
        setWorkspaces(snapshot.workspaces ?? [])
        setWorkspacesFailed(false)
      })
      .catch(() => {
        if (controller.signal.aborted) {
          return
        }
        setWorkspaces([])
        setWorkspacesFailed(true)
      })
    return () => controller.abort()
  }, [])

  const offset = (page - 1) * pageSize
  const queryKey = JSON.stringify([
    appliedFilters.instanceId,
    appliedFilters.workspaceId,
    appliedFilters.role,
    appliedFilters.status,
    appliedFilters.q,
    pageSize,
    offset,
  ])

  const fetcher = useCallback(
    (signal: AbortSignal) =>
      fetchAccounts(
        {
          instanceId: appliedFilters.instanceId || undefined,
          workspaceId: appliedFilters.workspaceId || undefined,
          role: appliedFilters.role || undefined,
          status: appliedFilters.status || undefined,
          q: appliedFilters.q || undefined,
          limit: pageSize,
          offset,
        },
        signal,
      ),
    [appliedFilters, pageSize, offset],
  )

  const { response, error, isLoading, isRefreshing, lastUpdatedAt, refresh } =
    useQueryAutoRefresh(queryKey, fetcher, { intervalSeconds: DEFAULT_REFRESH_SECONDS })

  const accounts = response?.accounts ?? []
  const instanceErrors = response?.instance_errors ?? []

  useEffect(() => {
    if (!response) {
      return
    }
    const totalPages = Math.max(1, Math.ceil(response.total / pageSize))
    if (page > totalPages) {
      setPage(totalPages)
    }
  }, [response, page, pageSize])

  const instanceOptions = useMemo(() => {
    const options = new Map<string, string>()
    for (const instance of instances) {
      options.set(instance.id, instance.name?.trim() || instance.id)
    }
    for (const instanceError of instanceErrors) {
      if (!options.has(instanceError.instance_id)) {
        options.set(
          instanceError.instance_id,
          instanceError.instance_name?.trim() || instanceError.instance_id,
        )
      }
    }
    for (const account of accounts) {
      if (!options.has(account.instance_id)) {
        options.set(account.instance_id, account.instance_name?.trim() || account.instance_id)
      }
    }
    return Array.from(options.entries())
      .map(([id, name]) => ({ id, name }))
      .sort((left, right) => {
        const byName = left.name.localeCompare(right.name, 'zh-CN')
        return byName !== 0 ? byName : left.id.localeCompare(right.id)
      })
  }, [instances, instanceErrors, accounts])

  const workspaceOptions = useMemo(() => {
    const options = new Map<
      string,
      { id: string; name: string; instanceId?: string; instanceName?: string }
    >()
    for (const workspace of workspaces) {
      options.set(workspace.id, {
        id: workspace.id,
        name: workspace.name?.trim() || workspace.id,
        instanceId: workspace.instance_id,
        instanceName: workspace.instance_name,
      })
    }
    for (const account of accounts) {
      for (const membership of account.memberships ?? []) {
        if (!options.has(membership.workspace_id)) {
          options.set(membership.workspace_id, {
            id: membership.workspace_id,
            name: membership.workspace_name?.trim() || membership.workspace_id,
            instanceId: account.instance_id,
            instanceName: account.instance_name,
          })
        }
      }
    }
    let entries = [...options.values()]
    if (appliedFilters.instanceId) {
      entries = entries.filter(
        (item) => !item.instanceId || item.instanceId === appliedFilters.instanceId,
      )
    }
    return entries.sort((left, right) => {
      const byName = left.name.localeCompare(right.name, 'zh-CN')
      return byName !== 0 ? byName : left.id.localeCompare(right.id)
    })
  }, [workspaces, accounts, appliedFilters.instanceId])

  const useWorkspaceSelect = workspaceOptions.length > 0 && !workspacesFailed

  const applyFilters = useCallback(
    (next: AccountFilters) => {
      clearFilterTimer()
      const cleaned = cleanFilters(next)
      setFilters(cleaned)
      setAppliedFilters(cleaned)
      setPage(1)
    },
    [clearFilterTimer],
  )

  const handleSelectChange = useCallback(
    (key: 'instanceId' | 'workspaceId' | 'role' | 'status', value: string) => {
      const next = { ...filters, [key]: value }
      if (key === 'instanceId') {
        next.workspaceId = ''
      }
      applyFilters(next)
    },
    [applyFilters, filters],
  )

  const handleTextChange = useCallback(
    (key: 'q' | 'workspaceId', value: string) => {
      const next = { ...filters, [key]: value }
      setFilters(next)
      clearFilterTimer()
      filterTimerRef.current = window.setTimeout(() => {
        filterTimerRef.current = null
        setAppliedFilters((previous) => ({
          ...previous,
          q: next.q.trim(),
          workspaceId: next.workspaceId.trim(),
        }))
        setPage(1)
      }, FILTER_INPUT_DEBOUNCE_MS)
    },
    [clearFilterTimer, filters],
  )

  const handleApply = useCallback(() => {
    applyFilters(filters)
  }, [applyFilters, filters])

  const handleClearFilters = useCallback(() => {
    applyFilters(EMPTY_FILTERS)
  }, [applyFilters])

  const handlePageSizeChange = useCallback((nextSize: number) => {
    setPageSize(nextSize)
    setPage(1)
  }, [])

  const startVerification = useCallback(() => {
    verificationRef.current?.abort()
    const controller = new AbortController()
    verificationRef.current = controller
    return controller
  }, [])

  const handleRoleSuccess = useCallback(
    async ({
      member,
      requestId,
      newRole,
    }: {
      member: ManagedMember
      requestId: string
      newRole: MemberRole
    }) => {
      setRoleTarget(null)
      refresh()
      const workspaceLabel = member.workspace_name?.trim() || member.workspace_id
      setNotice({
        tone: 'success',
        title: '成员角色已更新',
        message: `「${memberDisplayName(member)}」在「${workspaceLabel}」的角色已更新为 ${memberRoleLabel(newRole)}，账号列表已刷新。`,
        requestId,
      })
    },
    [refresh],
  )

  const handleRoleRefreshConfirm = useCallback(
    async (member: ManagedMember, expectedRole: string) => {
      setRoleTarget(null)
      const controller = startVerification()
      const displayName = memberDisplayName(member)
      const workspaceLabel = member.workspace_name?.trim() || member.workspace_id
      setNotice({
        tone: 'info',
        title: '正在刷新确认',
        message: `正在检查「${displayName}」在「${workspaceLabel}」的角色是否已变更为 ${memberRoleLabel(expectedRole)}…`,
      })
      const lookup = await lookupAccount(member.instance_id, member.user_id, controller.signal)
      if (controller.signal.aborted) {
        return
      }
      refresh()
      if (lookup.state === 'unknown') {
        setNotice({
          tone: 'warning',
          title: '刷新确认：暂时无法确认成员状态',
          message: '刷新请求失败，请稍后点击「立即刷新」确认结果后再决定是否重试。',
        })
        return
      }
      const membership =
        lookup.state === 'found'
          ? lookup.account.memberships?.find((item) => item.member_id === member.id)
          : undefined
      if (!membership) {
        setNotice({
          tone: 'warning',
          title: '刷新确认：成员关系已不存在',
          message: `刷新时未找到「${displayName}」在「${workspaceLabel}」的成员记录，成员关系可能已被移除。`,
        })
        return
      }
      if ((membership.role ?? '').toLowerCase() === expectedRole.toLowerCase()) {
        setNotice({
          tone: 'success',
          title: '刷新确认：角色已更新',
          message: `「${displayName}」在「${workspaceLabel}」的角色已变更为 ${memberRoleLabel(expectedRole)}，修改已生效。`,
        })
      } else {
        setNotice({
          tone: 'warning',
          title: '刷新确认：角色尚未变更',
          message: `「${displayName}」当前角色仍为 ${memberRoleLabel(membership.role)}，修改未生效；请确认后再决定是否重新发起。`,
        })
      }
    },
    [refresh, startVerification],
  )

  const handleRemoveSuccess = useCallback(
    async ({ member, requestId }: { member: ManagedMember; requestId: string | null }) => {
      setRemoveTarget(null)
      refresh()
      const workspaceLabel = member.workspace_name?.trim() || member.workspace_id
      setNotice({
        tone: 'success',
        title: '成员已移除',
        message: `「${memberDisplayName(member)}」已从「${workspaceLabel}」的成员列表移除，账号列表已刷新。`,
        requestId,
      })
    },
    [refresh],
  )

  const handleRemoveRefreshConfirm = useCallback(
    async (member: ManagedMember) => {
      setRemoveTarget(null)
      const controller = startVerification()
      const displayName = memberDisplayName(member)
      const workspaceLabel = member.workspace_name?.trim() || member.workspace_id
      setNotice({
        tone: 'info',
        title: '正在刷新确认',
        message: `正在检查「${displayName}」在「${workspaceLabel}」的成员关系…`,
      })
      const lookup = await lookupAccount(member.instance_id, member.user_id, controller.signal)
      if (controller.signal.aborted) {
        return
      }
      refresh()
      if (lookup.state === 'unknown') {
        setNotice({
          tone: 'warning',
          title: '刷新确认：暂时无法确认成员状态',
          message: '刷新请求失败，请稍后点击「立即刷新」确认结果后再决定是否重试。',
        })
        return
      }
      const membership =
        lookup.state === 'found'
          ? lookup.account.memberships?.find((item) => item.member_id === member.id)
          : undefined
      if (!membership) {
        setNotice({
          tone: 'success',
          title: '刷新确认：成员关系已移除',
          message: `「${displayName}」已不在「${workspaceLabel}」的成员列表中，移除操作已生效。`,
        })
      } else {
        setNotice({
          tone: 'warning',
          title: '刷新确认：成员关系仍存在',
          message: `「${displayName}」仍以 ${memberRoleLabel(membership.role)} 身份留在「${workspaceLabel}」，移除未生效；请确认后再决定是否重新发起。`,
        })
      }
    },
    [refresh, startVerification],
  )

  const handleDeleteSuccess = useCallback(
    async ({ account, requestId }: { account: Account; requestId: string | null }) => {
      setDeleteTarget(null)
      refresh()
      setNotice({
        tone: 'success',
        title: '账号已软删除',
        message: `「${accountDisplayName(account)}」已软删除（deleted），无法登录且凭证已撤销，历史内容与成员关系保留；账号列表已刷新。`,
        requestId,
      })
    },
    [refresh],
  )

  const handleDeleteRefreshConfirm = useCallback(
    async (account: Account) => {
      setDeleteTarget(null)
      const controller = startVerification()
      const displayName = accountDisplayName(account)
      setNotice({
        tone: 'info',
        title: '正在刷新确认',
        message: `正在检查账号「${displayName}」的当前状态…`,
      })
      const lookup = await lookupAccount(account.instance_id, account.id, controller.signal)
      if (controller.signal.aborted) {
        return
      }
      refresh()
      if (lookup.state === 'found') {
        if ((lookup.account.status ?? '').toLowerCase() === 'deleted') {
          setNotice({
            tone: 'success',
            title: '刷新确认：账号已软删除',
            message: `「${displayName}」当前状态为 deleted，删除操作已生效。`,
          })
        } else {
          setNotice({
            tone: 'warning',
            title: '刷新确认：账号仍为 active',
            message: `刷新时「${displayName}」仍处于 active 状态，删除可能未生效；请确认后再决定是否重新发起。`,
          })
        }
        return
      }
      if (lookup.state === 'missing') {
        setNotice({
          tone: 'warning',
          title: '刷新确认：未找到该账号',
          message: '刷新时未在该实例中找到该账号，请稍后点击「立即刷新」确认列表状态。',
        })
        return
      }
      setNotice({
        tone: 'warning',
        title: '刷新确认：暂时无法确认账号状态',
        message: '刷新请求失败，请稍后点击「立即刷新」确认结果后再决定是否重试。',
      })
    },
    [refresh, startVerification],
  )

  const total = response?.total ?? 0
  const totalPages = Math.max(1, Math.ceil(total / pageSize))
  const safePage = Math.min(Math.max(1, page), totalPages)
  const outOfRange = Boolean(response && total > 0 && accounts.length === 0)
  const hasAppliedFilters = hasAnyFilter(appliedFilters)
  const backgroundFailure = error !== null && response !== null
  const rangeLabel =
    total === 0
      ? '共 0 个账号'
      : response
        ? `共 ${formatNumber(total)} 个账号 · 第 ${response.offset + 1}–${Math.min(total, response.offset + accounts.length)} 个 · 每页 ${formatNumber(pageSize)} 个`
        : ''

  return (
    <>
      <PageHeader
        eyebrow="MULTICA HUB / 控制台"
        title="全站账号"
        subtitle="跨实例查看全部 Multica 账号与工作区成员关系；改角色与移除成员复用 M3 成员接口，账号删除为软删除。"
        actions={
          <RefreshIndicator
            intervalSeconds={DEFAULT_REFRESH_SECONDS}
            lastUpdatedAt={lastUpdatedAt}
            isRefreshing={isRefreshing}
            isLoading={isLoading}
            hasData={response !== null}
            hasError={error !== null}
            onRefresh={refresh}
          />
        }
      />

      {demoMode ? (
        <div className="notice-banner mgmt-demo-banner" role="status">
          <AlertIcon width="16" height="16" />
          <span>
            <strong>Demo 模式：</strong>当前 Hub 运行在 Demo 模式，改角色、移除成员与软删除账号都会返回 403{' '}
            <code>management_disabled_in_demo_mode</code>。下方写操作按钮已禁用，请关闭 Demo
            模式并登录后再操作。
          </span>
        </div>
      ) : null}

      {instanceErrors.length > 0 ? (
        <div className="acct-instance-errors" role="alert">
          <div className="acct-instance-errors-head">
            <AlertIcon width="18" height="18" />
            <div>
              <p className="acct-instance-errors-title">部分实例的账号数据未能加载</p>
              <p className="acct-instance-errors-desc">
                以下实例被跳过，不影响其他实例的账号展示；请检查实例版本、凭据或数据库状态后刷新重试。
              </p>
            </div>
          </div>
          <ul className="acct-instance-errors-list">
            {instanceErrors.map((instanceError, index) => {
              const meta = instanceErrorMeta(instanceError.code)
              return (
                <li key={`${instanceError.instance_id}-${instanceError.code}-${index}`}>
                  <span className="acct-instance-errors-name">
                    {instanceError.instance_name?.trim() || instanceError.instance_id}
                  </span>
                  <code className="acct-instance-errors-id">{instanceError.instance_id}</code>
                  <StatusBadge label={`${meta.label}（${instanceError.code}）`} tone={meta.tone} />
                  {instanceError.message?.trim() ? (
                    <span className="acct-instance-errors-msg">{instanceError.message}</span>
                  ) : null}
                </li>
              )
            })}
          </ul>
        </div>
      ) : null}

      {backgroundFailure && error ? (
        <div className="inline-alert acct-inline-alert" role="alert">
          <AlertIcon width="16" height="16" />
          <div className="acct-inline-alert-copy">
            <span>
              自动刷新失败：{error.message}，当前展示的是上次成功获取的数据。
            </span>
            <ErrorFields fields={error.fields} compact />
            <button type="button" className="btn btn-small" onClick={refresh}>
              <RefreshIcon width="14" height="14" />
              重试
            </button>
          </div>
        </div>
      ) : null}

      {notice ? (
        <ManagementNoticeBanner notice={notice} onDismiss={() => setNotice(null)} />
      ) : null}

      <div className="mgmt-toolbar mgmt-toolbar-wrap">
        <form
          className="acct-search-form"
          onSubmit={(event) => {
            event.preventDefault()
            handleApply()
          }}
        >
          <div className="search-box">
            <SearchIcon width="16" height="16" className="search-box-icon" aria-hidden="true" />
            <input
              type="search"
              value={filters.q}
              onChange={(event) => handleTextChange('q', event.target.value)}
              placeholder="搜索姓名、邮箱、用户 ID、工作区名…"
              aria-label="搜索账号姓名、邮箱、用户 ID 或工作区名"
              autoComplete="off"
              spellCheck={false}
            />
            {filters.q ? (
              <button
                type="button"
                className="search-clear"
                onClick={() => handleTextChange('q', '')}
                aria-label="清空搜索框"
              >
                ×
              </button>
            ) : null}
          </div>
        </form>

        <div className="mgmt-filter-group">
          <label className="mgmt-select-field">
            <span>实例</span>
            <select
              value={filters.instanceId}
              onChange={(event) => handleSelectChange('instanceId', event.target.value)}
              disabled={!response && instanceOptions.length === 0}
            >
              <option value="">全部实例</option>
              {instanceOptions.map((option) => (
                <option key={option.id} value={option.id}>
                  {option.name}
                </option>
              ))}
            </select>
          </label>
          <label className="mgmt-select-field">
            <span>工作区</span>
            {useWorkspaceSelect ? (
              <select
                value={filters.workspaceId}
                onChange={(event) => handleSelectChange('workspaceId', event.target.value)}
              >
                <option value="">全部工作区</option>
                {workspaceOptions.map((option) => (
                  <option key={option.id} value={option.id}>
                    {option.name}
                    {filters.instanceId === '' && option.instanceName
                      ? ` · ${option.instanceName}`
                      : ''}
                  </option>
                ))}
              </select>
            ) : (
              <input
                type="text"
                className="acct-filter-input"
                value={filters.workspaceId}
                onChange={(event) => handleTextChange('workspaceId', event.target.value)}
                placeholder="精确匹配 workspace_id"
                autoComplete="off"
                spellCheck={false}
              />
            )}
          </label>
          <label className="mgmt-select-field">
            <span>角色</span>
            <select
              value={filters.role}
              onChange={(event) => handleSelectChange('role', event.target.value)}
            >
              <option value="">全部角色</option>
              {ACCOUNT_ROLE_FILTER_OPTIONS.map((option) => (
                <option key={option.value} value={option.value}>
                  {option.label}
                </option>
              ))}
            </select>
          </label>
          <label className="mgmt-select-field">
            <span>账号状态</span>
            <select
              value={filters.status}
              onChange={(event) => handleSelectChange('status', event.target.value)}
            >
              <option value="">全部状态</option>
              {ACCOUNT_STATUS_FILTER_OPTIONS.map((option) => (
                <option key={option.value} value={option.value}>
                  {option.label}
                </option>
              ))}
            </select>
          </label>
          {hasAnyFilter(filters) ? (
            <button type="button" className="btn btn-secondary" onClick={handleClearFilters}>
              清空筛选
            </button>
          ) : null}
        </div>
      </div>

      {!response && !error ? <AccountsLoading /> : null}

      {!response && error ? (
        <div className="acct-failure">
          <ErrorState
            title={error.code === 'invalid_query' ? '筛选参数无效' : '全站账号加载失败'}
            message={error.message}
            onRetry={refresh}
          />
          <ErrorFields fields={error.fields} />
        </div>
      ) : null}

      {response && !outOfRange ? (
        <>
          <section className="card mgmt-card" aria-labelledby="accounts-list-title">
            <div className="card-head">
              <div>
                <h2 id="accounts-list-title">账号列表</h2>
                <p className="card-subtitle">
                  {hasAppliedFilters
                    ? `筛选后共 ${formatNumber(total)} 个账号 · 跨实例直连 PostgreSQL 查询`
                    : `共 ${formatNumber(total)} 个账号 · 按创建时间倒序 · 跨实例合并`}
                </p>
              </div>
              <span className="card-chip">P1 账号管理</span>
            </div>

            {accounts.length === 0 ? (
              hasAppliedFilters ? (
                <div className="mgmt-empty">
                  <EmptyState
                    title="没有匹配的账号"
                    description="未找到符合当前实例、工作区、角色、状态与搜索条件的账号，请尝试调整筛选。"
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
                  title="暂无账号"
                  description="已接入实例的 PostgreSQL 中暂无账号数据，或实例版本暂不支持全站账号管理。"
                  icon={<SearchIcon width="22" height="22" />}
                />
              )
            ) : (
              <div className="table-scroll">
                <table className="data-table mgmt-table acct-table">
                  <thead>
                    <tr>
                      <th scope="col">账号</th>
                      <th scope="col">状态</th>
                      <th scope="col">所属实例</th>
                      <th scope="col">工作区成员关系（memberships）</th>
                      <th scope="col">创建时间</th>
                      <th scope="col">操作</th>
                    </tr>
                  </thead>
                  <tbody>
                    {accounts.map((account) => (
                      <AccountRow
                        key={`${account.instance_id}:${account.id}`}
                        account={account}
                        demoMode={demoMode}
                        onChangeRole={(account, membership) =>
                          setRoleTarget({ account, membership })
                        }
                        onRemoveMember={(account, membership) =>
                          setRemoveTarget({ account, membership })
                        }
                        onDeleteAccount={(account) => setDeleteTarget(account)}
                      />
                    ))}
                  </tbody>
                </table>
              </div>
            )}

            {accounts.length > 0 ? (
              <div className="mgmt-card-foot">
                <span className="acct-range" role="status" aria-live="polite">
                  {rangeLabel}
                </span>
                {total > 0 ? (
                  <ManagementPagination
                    page={safePage}
                    pageSize={pageSize}
                    total={total}
                    label="全站账号分页"
                    disabled={isRefreshing}
                    onPageChange={setPage}
                    onPageSizeChange={handlePageSizeChange}
                  />
                ) : null}
              </div>
            ) : null}

            <p className="mgmt-card-note">
              软删除会二次确认并要求手动输入当前账号邮箱（不预填，不匹配或取消不发请求）；请求体回填{' '}
              <code>confirm.action=delete_account</code> / <code>user_id</code> /{' '}
              <code>email</code>。改角色与移除成员复用 M3 成员接口，<code>member_id</code> 取自{' '}
              <code>memberships[].member_id</code>，不是账号 <code>id</code>/<code>user_id</code>。
            </p>
          </section>

          <footer className="overview-meta">
            <span>每 {DEFAULT_REFRESH_SECONDS} 秒自动刷新</span>
            <span>写操作成功后立即刷新账号列表，不自动重试</span>
            <span>单实例失败不影响其他实例展示</span>
          </footer>
        </>
      ) : null}

      {response && outOfRange ? <LoadingState label="正在加载账号列表…" /> : null}

      {!demoMode && roleTarget ? (
        <MemberRoleDialog
          member={toManagedMember(roleTarget.account, roleTarget.membership)}
          onClose={() => setRoleTarget(null)}
          onSuccess={handleRoleSuccess}
          onRefreshConfirm={handleRoleRefreshConfirm}
        />
      ) : null}

      {!demoMode && removeTarget ? (
        <MemberRemoveDialog
          member={toManagedMember(removeTarget.account, removeTarget.membership)}
          onClose={() => setRemoveTarget(null)}
          onSuccess={handleRemoveSuccess}
          onRefreshConfirm={handleRemoveRefreshConfirm}
        />
      ) : null}

      {!demoMode && deleteTarget ? (
        <AccountDeleteDialog
          account={deleteTarget}
          onClose={() => setDeleteTarget(null)}
          onSuccess={handleDeleteSuccess}
          onRefreshConfirm={handleDeleteRefreshConfirm}
        />
      ) : null}
    </>
  )
}

function AccountRow({
  account,
  demoMode,
  onChangeRole,
  onRemoveMember,
  onDeleteAccount,
}: {
  account: Account
  demoMode: boolean
  onChangeRole: (account: Account, membership: AccountMembership) => void
  onRemoveMember: (account: Account, membership: AccountMembership) => void
  onDeleteAccount: (account: Account) => void
}) {
  const displayName = accountDisplayName(account)
  const email = account.email?.trim() ?? ''
  const statusKey = (account.status ?? '').trim().toLowerCase()
  const statusMeta = accountStatusMeta(account.status)
  const isDeleted = statusKey === 'deleted'
  const memberships = account.memberships ?? []
  const instanceName = account.instance_name?.trim() || account.instance_id
  const instanceId = account.instance_id?.trim() ?? ''
  const showInstanceId = Boolean(instanceId && instanceId !== instanceName)
  const demoReason = demoMode ? 'Demo 模式不开放管理写操作' : undefined

  const deleteDisabled = demoMode || isDeleted || email === ''
  const deleteTitle = demoMode
    ? demoReason
    : isDeleted
      ? '账号已是 deleted 状态，无需重复删除'
      : email === ''
        ? '当前账号没有可用邮箱，无法完成邮箱二次确认'
        : '软删除账号（需手动输入当前邮箱二次确认）'

  return (
    <tr className={isDeleted ? 'acct-row acct-row-deleted' : 'acct-row'}>
      <td>
        <div className="mgmt-member-cell">
          <span
            className={`avatar avatar-${accountAvatarTone(account)} mgmt-avatar`}
            aria-hidden="true"
          >
            {accountInitials(account)}
          </span>
          <div className="mgmt-member-copy">
            <span className="mgmt-entity-name" title={displayName}>
              {displayName}
            </span>
            <span className="mgmt-member-sub" title={email || account.id}>
              {email || '—'}
            </span>
            <code className="acct-user-id mgmt-mono" title={account.id}>
              user_id: {account.id}
            </code>
          </div>
        </div>
      </td>
      <td>
        <div className="acct-status-cell">
          <StatusBadge label={statusMeta.label} tone={statusMeta.tone} dot />
          {isDeleted ? (
            <span className="acct-deleted-at" title={account.deleted_at}>
              删除于 {formatDateTime(account.deleted_at)}
            </span>
          ) : (
            <span className="acct-status-hint">正常</span>
          )}
        </div>
      </td>
      <td>
        <div className="acct-instance-cell">
          <span className="mgmt-instance-name" title={instanceId}>
            {instanceName || '—'}
          </span>
          {showInstanceId ? (
            <code className="acct-instance-id mgmt-mono" title={instanceId}>
              {instanceId}
            </code>
          ) : null}
        </div>
      </td>
      <td>
        {memberships.length === 0 ? (
          <span className="cell-placeholder">无工作区成员关系</span>
        ) : (
          <div className="acct-memberships">
            {memberships.map((membership, index) => {
              const roleMeta = membershipRoleMeta(membership)
              const workspaceName = membershipWorkspaceName(membership)
              return (
                <div
                  key={`${membership.member_id}-${index}`}
                  className="acct-membership"
                >
                  <div className="acct-membership-head">
                    <span className="acct-membership-ws" title={membership.workspace_id}>
                      {workspaceName}
                    </span>
                    <StatusBadge label={roleMeta.label} tone={roleMeta.tone} dot />
                  </div>
                  <div className="acct-membership-meta">
                    <code className="acct-membership-id mgmt-mono" title="成员行 ID（member_id）">
                      member_id: {membership.member_id || '—'}
                    </code>
                    <code
                      className="acct-membership-ws-id mgmt-mono"
                      title={membership.workspace_id}
                    >
                      workspace_id: {membership.workspace_id || '—'}
                    </code>
                  </div>
                  <div className="mgmt-row-actions acct-membership-actions">
                    <button
                      type="button"
                      className="btn btn-secondary btn-small"
                      onClick={() => onChangeRole(account, membership)}
                      disabled={demoMode}
                      title={demoReason ?? '修改成员角色（需二次确认，使用 member_id）'}
                    >
                      改角色
                    </button>
                    <button
                      type="button"
                      className="btn btn-danger-outline btn-small"
                      onClick={() => onRemoveMember(account, membership)}
                      disabled={demoMode}
                      title={demoReason ?? '移除成员（需二次确认，使用 member_id）'}
                    >
                      移除成员
                    </button>
                  </div>
                </div>
              )
            })}
          </div>
        )}
      </td>
      <td>
        <div className="acct-dates">
          <span className="time-cell" title={`创建于 ${account.created_at ?? ''}`}>
            {formatDateTime(account.created_at)}
          </span>
        </div>
      </td>
      <td>
        <div className="mgmt-row-actions acct-row-actions">
          <button
            type="button"
            className="btn btn-danger-outline btn-small"
            onClick={() => onDeleteAccount(account)}
            disabled={deleteDisabled}
            title={deleteTitle}
          >
            {isDeleted ? '已删除' : '删除账号'}
          </button>
        </div>
      </td>
    </tr>
  )
}

function AccountsLoading() {
  return (
    <div className="card skeleton-card mgmt-skeleton" role="status" aria-live="polite">
      <span className="skeleton skeleton-line skeleton-line-md" />
      <span className="skeleton skeleton-line skeleton-line-full" />
      <span className="skeleton skeleton-line skeleton-line-full" />
      <span className="skeleton skeleton-line skeleton-line-full" />
      <span className="skeleton skeleton-line skeleton-line-full" />
      <p className="skeleton-caption">正在加载全站账号…</p>
    </div>
  )
}
