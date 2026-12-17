import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { RefreshIndicator } from '../components/RefreshIndicator'
import { EmptyState, ErrorState } from '../components/States'
import { StatusBadge } from '../components/StatusBadge'
import {
  AlertIcon,
  MembersIcon,
  RefreshIcon,
  SearchIcon,
} from '../components/icons'
import { MemberRemoveDialog } from '../features/management/MemberRemoveDialog'
import { MemberRoleDialog } from '../features/management/MemberRoleDialog'
import { ManagementNoticeBanner, type ManagementNotice } from '../features/management/ManagementNoticeBanner'
import { ManagementPagination } from '../features/management/ManagementPagination'
import {
  fetchAllManagedMembers,
  type ManagedMember,
  type MemberRole,
} from '../features/management/api'
import {
  MANAGEMENT_PAGE_SIZE,
  matchesMemberRole,
  matchesMemberSearch,
  memberAvatarTone,
  memberDisplayName,
  memberInitials,
  memberRoleLabel,
  memberRoleMeta,
  paginateItems,
} from '../features/management/model'
import {
  checkMemberPresence,
  waitForMemberMissingOrRole,
  waitForMemberRemoval,
  waitForMemberRole,
} from '../features/management/refresh'
import { DEFAULT_REFRESH_SECONDS, useAutoRefresh } from '../hooks/useAutoRefresh'
import { PageHeader } from '../layout/PageHeader'
import { fetchInstances, type InstanceSummary } from '../lib/api'
import { formatDateTime, formatNumber } from '../lib/format'
import { useRouter } from '../lib/router'
import '../features/management/management.css'

interface MembersData {
  refreshedAt?: string
  instances: InstanceSummary[]
  members: ManagedMember[]
}

interface MembersPageProps {
  demoMode?: boolean
}

interface WorkspaceOption {
  key: string
  id: string
  name: string
  instanceId: string
  instanceName: string
}

const ROLE_FILTER_LABELS: Record<string, string> = {
  all: '全部',
  owner: 'Owner',
  admin: 'Admin',
  member: 'Member',
  guest: 'Guest',
}

function memberRowElementId(
  member: Pick<ManagedMember, 'instance_id' | 'workspace_id' | 'id'>,
): string {
  return `member-row-${member.instance_id}-${member.workspace_id}-${member.id}`
}

export function MembersPage({ demoMode = false }: MembersPageProps) {
  const { searchParams, navigate } = useRouter()
  const instanceParam = searchParams.get('instance_id')?.trim() ?? ''
  const workspaceParam = searchParams.get('workspace_id')?.trim() ?? ''
  const memberParam = searchParams.get('member_id')?.trim() ?? ''

  const fetcher = useCallback(async (signal: AbortSignal): Promise<MembersData> => {
    const [instancesResponse, membersSnapshot] = await Promise.all([
      fetchInstances(signal),
      fetchAllManagedMembers(undefined, undefined, undefined, signal),
    ])
    return {
      refreshedAt: membersSnapshot.refreshed_at,
      instances: instancesResponse.instances ?? [],
      members: membersSnapshot.members ?? [],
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
  } = useAutoRefresh<MembersData>(fetcher, {
    intervalSeconds: DEFAULT_REFRESH_SECONDS,
  })

  const [search, setSearch] = useState('')
  const [instanceFilter, setInstanceFilter] = useState(instanceParam || 'all')
  const [workspaceFilterKey, setWorkspaceFilterKey] = useState(
    instanceParam && workspaceParam ? `${instanceParam}:${workspaceParam}` : 'all',
  )
  const [roleFilter, setRoleFilter] = useState('all')
  const [highlightMemberId, setHighlightMemberId] = useState(memberParam)
  const [requestedPage, setRequestedPage] = useState(1)
  const [pageSize, setPageSize] = useState(MANAGEMENT_PAGE_SIZE)
  const [roleDialogMember, setRoleDialogMember] = useState<ManagedMember | null>(null)
  const [removeDialogMember, setRemoveDialogMember] = useState<ManagedMember | null>(null)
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
    const signature = `${instanceParam}|${workspaceParam}|${memberParam}`
    if (signature === appliedQueryRef.current) {
      return
    }
    appliedQueryRef.current = signature
    appliedHighlightRef.current = ''
    scrolledHighlightRef.current = ''
    setInstanceFilter(instanceParam || 'all')
    setWorkspaceFilterKey(
      instanceParam && workspaceParam ? `${instanceParam}:${workspaceParam}` : 'all',
    )
    setHighlightMemberId(memberParam)
    setRequestedPage(1)
  }, [instanceParam, memberParam, workspaceParam])

  const members = useMemo(() => data?.members ?? [], [data])

  const instanceOptions = useMemo(() => {
    const options = new Map<string, string>()
    for (const instance of data?.instances ?? []) {
      options.set(instance.id, instance.name?.trim() || instance.id)
    }
    for (const member of members) {
      if (!options.has(member.instance_id)) {
        options.set(member.instance_id, member.instance_name?.trim() || member.instance_id)
      }
    }
    return Array.from(options.entries())
      .map(([id, name]) => ({ id, name }))
      .sort((left, right) => {
        const byName = left.name.localeCompare(right.name, 'zh-CN')
        return byName !== 0 ? byName : left.id.localeCompare(right.id)
      })
  }, [data?.instances, members])

  const workspaceOptions = useMemo<WorkspaceOption[]>(() => {
    const options = new Map<string, WorkspaceOption>()
    for (const member of members) {
      const key = `${member.instance_id}:${member.workspace_id}`
      if (options.has(key)) {
        continue
      }
      options.set(key, {
        key,
        id: member.workspace_id,
        name: member.workspace_name?.trim() || member.workspace_id,
        instanceId: member.instance_id,
        instanceName: member.instance_name?.trim() || member.instance_id,
      })
    }
    return [...options.values()]
      .filter((option) => instanceFilter === 'all' || option.instanceId === instanceFilter)
      .sort((left, right) => {
        const byName = left.name.localeCompare(right.name, 'zh-CN')
        return byName !== 0 ? byName : left.key.localeCompare(right.key)
      })
  }, [members, instanceFilter])

  const totalWorkspaceCount = useMemo(() => {
    const keys = new Set<string>()
    for (const member of members) {
      keys.add(`${member.instance_id}:${member.workspace_id}`)
    }
    return keys.size
  }, [members])

  useEffect(() => {
    if (!data) {
      return
    }
    if (workspaceFilterKey === 'all') {
      return
    }
    if (!workspaceOptions.some((option) => option.key === workspaceFilterKey)) {
      setWorkspaceFilterKey('all')
      setRequestedPage(1)
    }
  }, [data, workspaceFilterKey, workspaceOptions])

  const scopedMembers = useMemo(() => {
    return members.filter((member) => {
      if (instanceFilter !== 'all' && member.instance_id !== instanceFilter) {
        return false
      }
      if (
        workspaceFilterKey !== 'all' &&
        `${member.instance_id}:${member.workspace_id}` !== workspaceFilterKey
      ) {
        return false
      }
      return true
    })
  }, [members, instanceFilter, workspaceFilterKey])

  const roleCounts = useMemo(() => {
    const counts: Record<string, number> = { all: scopedMembers.length }
    for (const member of scopedMembers) {
      const role = (member.role ?? '').trim().toLowerCase() || 'unknown'
      counts[role] = (counts[role] ?? 0) + 1
    }
    return counts
  }, [scopedMembers])

  const roleFilterValues = useMemo(() => {
    const base = ['owner', 'admin', 'member']
    const extras = Object.keys(roleCounts).filter(
      (role) => role !== 'all' && role !== 'guest' && !base.includes(role),
    )
    const values = [...base]
    if ((roleCounts.guest ?? 0) > 0) {
      values.push('guest')
    }
    values.push(...extras)
    return values
  }, [roleCounts])

  useEffect(() => {
    if (roleFilter !== 'all' && !roleFilterValues.includes(roleFilter)) {
      setRoleFilter('all')
      setRequestedPage(1)
    }
  }, [roleFilter, roleFilterValues])

  const filteredMembers = useMemo(() => {
    return scopedMembers.filter((member) => {
      if (!matchesMemberRole(member, roleFilter)) {
        return false
      }
      return matchesMemberSearch(member, search)
    })
  }, [scopedMembers, roleFilter, search])

  const totalPages = Math.max(1, Math.ceil(filteredMembers.length / pageSize))
  const safePage = Math.min(requestedPage, totalPages)
  const pageRows = useMemo(
    () => paginateItems(filteredMembers, safePage, pageSize),
    [filteredMembers, safePage, pageSize],
  )

  const highlightIndex = highlightMemberId
    ? filteredMembers.findIndex(
        (member) =>
          member.id === highlightMemberId &&
          (!workspaceParam || member.workspace_id === workspaceParam) &&
          (!instanceParam || member.instance_id === instanceParam),
      )
    : -1

  const highlightedRow =
    highlightIndex >= 0
      ? (pageRows.find(
          (member) =>
            member.id === highlightMemberId &&
            (!workspaceParam || member.workspace_id === workspaceParam) &&
            (!instanceParam || member.instance_id === instanceParam),
        ) ?? null)
      : null

  useEffect(() => {
    if (highlightIndex < 0) {
      return
    }
    const key = `${instanceParam}:${workspaceParam}:${highlightMemberId}`
    if (appliedHighlightRef.current === key) {
      return
    }
    appliedHighlightRef.current = key
    const targetPage = Math.floor(highlightIndex / pageSize) + 1
    if (targetPage !== safePage) {
      setRequestedPage(targetPage)
    }
  }, [highlightIndex, highlightMemberId, instanceParam, pageSize, safePage, workspaceParam])

  useEffect(() => {
    if (!highlightedRow) {
      return
    }
    const key = `${highlightedRow.instance_id}:${highlightedRow.workspace_id}:${highlightedRow.id}`
    if (scrolledHighlightRef.current === key) {
      return
    }
    scrolledHighlightRef.current = key
    const row = document.getElementById(memberRowElementId(highlightedRow))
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

  const hasActiveFilters =
    search.trim() !== '' ||
    instanceFilter !== 'all' ||
    workspaceFilterKey !== 'all' ||
    roleFilter !== 'all'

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
    setWorkspaceFilterKey('all')
    setRequestedPage(1)
  }, [])

  const handleWorkspaceChange = useCallback((value: string) => {
    setWorkspaceFilterKey(value)
    setRequestedPage(1)
  }, [])

  const handleRoleFilterChange = useCallback((value: string) => {
    setRoleFilter(value)
    setRequestedPage(1)
  }, [])

  const handleClearFilters = useCallback(() => {
    setSearch('')
    setInstanceFilter('all')
    setWorkspaceFilterKey('all')
    setRoleFilter('all')
    setHighlightMemberId('')
    setRequestedPage(1)
    appliedHighlightRef.current = ''
    scrolledHighlightRef.current = ''
    if (instanceParam || workspaceParam || memberParam) {
      navigate('/members', { replace: true })
    }
  }, [instanceParam, memberParam, navigate, workspaceParam])

  const handlePageSizeChange = useCallback((nextSize: number) => {
    setPageSize(nextSize)
    setRequestedPage(1)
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
      setRoleDialogMember(null)
      const controller = startVerification()
      const name = memberDisplayName(member)
      setNotice({
        tone: 'info',
        title: '角色修改请求已成功提交',
        message: `正在等待快照确认「${name}」的角色变更为 ${memberRoleLabel(newRole)}…`,
        requestId,
      })
      const outcome = await waitForMemberRole(
        member.instance_id,
        member.workspace_id,
        member.id,
        newRole,
        controller.signal,
      )
      if (controller.signal.aborted) {
        return
      }
      refresh()
      if (outcome === 'confirmed') {
        setNotice({
          tone: 'success',
          title: '成员角色已更新',
          message: `「${name}」的角色已更新为 ${memberRoleLabel(newRole)}，列表已刷新。`,
          requestId,
        })
      } else {
        setNotice({
          tone: 'warning',
          title: '角色修改成功，但快照尚未确认',
          message: '后端已返回成功，但快照在轮询窗口内尚未反映新角色；请稍后点击「立即刷新」确认。',
          requestId,
        })
      }
    },
    [refresh, startVerification],
  )

  const handleRoleRefreshConfirm = useCallback(
    async (member: ManagedMember, expectedRole: string) => {
      setRoleDialogMember(null)
      const controller = startVerification()
      const name = memberDisplayName(member)
      const expectedLabel = memberRoleLabel(expectedRole)
      setNotice({
        tone: 'info',
        title: '正在刷新确认',
        message: `正在检查「${name}」的角色是否已变更为 ${expectedLabel}…`,
      })
      const state = await waitForMemberMissingOrRole(
        member.instance_id,
        member.workspace_id,
        member.id,
        expectedRole,
        controller.signal,
      )
      if (controller.signal.aborted) {
        return
      }
      if (state === 'changed') {
        refresh()
        setNotice({
          tone: 'success',
          title: '刷新确认：角色已更新',
          message: `「${name}」的角色已变更为 ${expectedLabel}，修改已生效。`,
        })
        return
      }
      if (state === 'missing') {
        refresh()
        setNotice({
          tone: 'warning',
          title: '刷新确认：成员已不在该工作区',
          message: `刷新时未找到「${name}」的成员记录，成员可能已被其他操作移除。`,
        })
        return
      }
      const presence = await checkMemberPresence(
        member.instance_id,
        member.workspace_id,
        member.id,
        controller.signal,
      )
      if (controller.signal.aborted) {
        return
      }
      refresh()
      if (presence.state === 'present') {
        setNotice({
          tone: 'warning',
          title: '刷新确认：角色尚未变更',
          message: `「${name}」当前角色仍为 ${memberRoleLabel(presence.role)}，修改未生效或快照尚未同步；请确认后再决定是否重新发起。`,
        })
      } else if (presence.state === 'missing') {
        setNotice({
          tone: 'warning',
          title: '刷新确认：成员已不在该工作区',
          message: `刷新时未找到「${name}」的成员记录，成员可能已被移除。`,
        })
      } else {
        setNotice({
          tone: 'warning',
          title: '刷新确认：暂时无法确认成员状态',
          message: '刷新请求失败，请稍后点击「立即刷新」确认结果后再决定是否重试。',
        })
      }
    },
    [refresh, startVerification],
  )

  const handleRemoveSuccess = useCallback(
    async ({
      member,
      requestId,
    }: {
      member: ManagedMember
      requestId: string | null
    }) => {
      setRemoveDialogMember(null)
      const controller = startVerification()
      const name = memberDisplayName(member)
      setNotice({
        tone: 'info',
        title: '移除成员请求已成功提交',
        message: `已移除「${name}」，正在等待快照刷新并确认列表…`,
        requestId,
      })
      const outcome = await waitForMemberRemoval(
        member.instance_id,
        member.workspace_id,
        member.id,
        controller.signal,
      )
      if (controller.signal.aborted) {
        return
      }
      refresh()
      if (outcome === 'confirmed') {
        setNotice({
          tone: 'success',
          title: '成员已移除',
          message: `「${name}」已从工作区成员列表中移除，列表已刷新。`,
          requestId,
        })
      } else {
        setNotice({
          tone: 'warning',
          title: '移除已成功提交，但快照尚未确认',
          message: '后端已返回成功，但快照在轮询窗口内尚未反映最新状态；请稍后点击「立即刷新」确认。',
          requestId,
        })
      }
    },
    [refresh, startVerification],
  )

  const handleRemoveRefreshConfirm = useCallback(
    async (member: ManagedMember) => {
      setRemoveDialogMember(null)
      const controller = startVerification()
      const name = memberDisplayName(member)
      setNotice({
        tone: 'info',
        title: '正在刷新确认',
        message: `正在检查成员「${name}」是否仍在该工作区…`,
      })
      const outcome = await waitForMemberRemoval(
        member.instance_id,
        member.workspace_id,
        member.id,
        controller.signal,
      )
      if (controller.signal.aborted) {
        return
      }
      if (outcome === 'confirmed') {
        refresh()
        setNotice({
          tone: 'success',
          title: '刷新确认：成员已移除',
          message: `「${name}」已不在该工作区，移除操作已生效。`,
        })
        return
      }
      const presence = await checkMemberPresence(
        member.instance_id,
        member.workspace_id,
        member.id,
        controller.signal,
      )
      if (controller.signal.aborted) {
        return
      }
      refresh()
      if (presence.state === 'present') {
        setNotice({
          tone: 'warning',
          title: '刷新确认：成员仍存在',
          message: `「${name}」仍以 ${memberRoleLabel(presence.role)} 身份留在工作区，移除未生效或快照尚未同步；请确认后再决定是否重新发起。`,
        })
      } else if (presence.state === 'missing') {
        setNotice({
          tone: 'success',
          title: '刷新确认：成员已移除',
          message: `「${name}」已不在该工作区，移除操作已生效。`,
        })
      } else {
        setNotice({
          tone: 'warning',
          title: '刷新确认：暂时无法确认成员状态',
          message: '刷新请求失败，请稍后点击「立即刷新」确认结果后再决定是否重试。',
        })
      }
    },
    [refresh, startVerification],
  )

  const subtitle = data
    ? `共 ${formatNumber(members.length)} 条成员关系，分布在 ${formatNumber(totalWorkspaceCount)} 个工作区；改角色与移除成员会立即同步到实例。`
    : '查看并管理各工作区的成员与角色。'

  return (
    <>
      <PageHeader
        eyebrow="MULTICA HUB / 控制台"
        title="成员"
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
            <strong>Demo 模式：</strong>当前 Hub 运行在 Demo 模式，改角色与移除成员接口会返回 403{' '}
            <code>management_disabled_in_demo_mode</code>。下方操作已禁用，请关闭 Demo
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

      <div className="mgmt-toolbar mgmt-toolbar-wrap">
        <div className="search-box">
          <SearchIcon width="16" height="16" className="search-box-icon" aria-hidden="true" />
          <input
            type="search"
            value={search}
            onChange={(event) => handleSearchChange(event.target.value)}
            placeholder="搜索成员名称、邮箱、成员 ID、工作区…"
            aria-label="搜索成员名称、邮箱、成员 ID、工作区或实例"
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
          <label className="mgmt-select-field">
            <span>工作区</span>
            <select
              value={workspaceFilterKey}
              onChange={(event) => handleWorkspaceChange(event.target.value)}
              disabled={!data}
            >
              <option value="all">全部工作区</option>
              {workspaceOptions.map((option) => (
                <option key={option.key} value={option.key}>
                  {option.name}
                  {instanceFilter === 'all' ? ` · ${option.instanceName}` : ''}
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

      {isLoading && !data ? <MembersSkeleton /> : null}

      {!data && error && !isLoading ? (
        <ErrorState title="成员数据加载失败" message={error.message} onRetry={refresh} />
      ) : null}

      {data ? (
        <>
          <section className="card mgmt-card" aria-labelledby="members-list-title">
            <div className="card-head">
              <div>
                <h2 id="members-list-title">成员列表</h2>
                <p className="card-subtitle">
                  {hasActiveFilters
                    ? `筛选后 ${formatNumber(filteredMembers.length)} 条 / 当前范围 ${formatNumber(scopedMembers.length)} 条`
                    : `共 ${formatNumber(members.length)} 条成员关系 · 按实例、工作区与成员排序`}
                </p>
              </div>
              <span className="card-chip">M3 管理</span>
            </div>

            <div className="run-filter-bar mgmt-role-filter-bar" role="group" aria-label="按角色筛选成员">
              <button
                type="button"
                className={`run-filter-pill${roleFilter === 'all' ? ' is-active' : ''}`}
                aria-pressed={roleFilter === 'all'}
                onClick={() => handleRoleFilterChange('all')}
              >
                <span>全部</span>
                <span className="run-filter-count">{formatNumber(roleCounts.all ?? 0)}</span>
              </button>
              {roleFilterValues.map((role) => {
                const active = roleFilter === role
                return (
                  <button
                    key={role}
                    type="button"
                    className={`run-filter-pill${active ? ' is-active' : ''}`}
                    aria-pressed={active}
                    onClick={() => handleRoleFilterChange(role)}
                  >
                    <span>{ROLE_FILTER_LABELS[role] ?? role}</span>
                    <span className="run-filter-count">
                      {formatNumber(roleCounts[role] ?? 0)}
                    </span>
                  </button>
                )
              })}
            </div>

            {filteredMembers.length === 0 ? (
              hasActiveFilters ? (
                <div className="mgmt-empty">
                  <EmptyState
                    title="没有匹配的成员"
                    description="未找到符合当前搜索、实例、工作区与角色筛选条件的成员，请尝试调整筛选。"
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
                  title="暂无成员"
                  description="已接入实例完成首次轮询后，这里会展示工作区成员、角色与成员行 ID。"
                  icon={<MembersIcon width="22" height="22" />}
                />
              )
            ) : (
              <>
                <div className="table-scroll">
                  <table className="data-table mgmt-table mgmt-members-table">
                    <thead>
                      <tr>
                        <th scope="col">成员</th>
                        <th scope="col">成员行 ID（member_id）</th>
                        <th scope="col">角色</th>
                        <th scope="col">工作区</th>
                        <th scope="col">所属实例</th>
                        <th scope="col">加入时间</th>
                        <th scope="col">操作</th>
                      </tr>
                    </thead>
                    <tbody>
                      {pageRows.map((member) => (
                        <MemberRow
                          key={`${member.instance_id}:${member.workspace_id}:${member.id}`}
                          member={member}
                          highlighted={highlightedRow === member}
                          demoMode={demoMode}
                          onChangeRole={() => setRoleDialogMember(member)}
                          onRemove={() => setRemoveDialogMember(member)}
                        />
                      ))}
                    </tbody>
                  </table>
                </div>
                <div className="mgmt-card-foot">
                  <span className="mgmt-card-count">
                    共 {formatNumber(filteredMembers.length)} 条成员关系
                    {hasActiveFilters ? ` / 全部 ${formatNumber(members.length)} 条` : ''}
                  </span>
                  <ManagementPagination
                    page={safePage}
                    pageSize={pageSize}
                    total={filteredMembers.length}
                    label="成员分页"
                    onPageChange={setRequestedPage}
                    onPageSizeChange={handlePageSizeChange}
                  />
                </div>
              </>
            )}

            <p className="mgmt-card-note">
              改角色仅提供 Owner / Admin / Member，不提供 Guest；移除成员与改角色都会二次确认并回填{' '}
              <code>confirm</code> 载荷。请求中的 <code>member_id</code> 使用成员行 ID，不是{' '}
              <code>user_id</code>。
            </p>
          </section>

          <footer className="overview-meta">
            <span>快照刷新于 {formatDateTime(data.refreshedAt)}</span>
            <span>每 {intervalSeconds} 秒自动刷新</span>
            <span>写操作成功后自动等待快照刷新确认</span>
          </footer>
        </>
      ) : null}

      {roleDialogMember ? (
        <MemberRoleDialog
          member={roleDialogMember}
          onClose={() => setRoleDialogMember(null)}
          onSuccess={handleRoleSuccess}
          onRefreshConfirm={handleRoleRefreshConfirm}
        />
      ) : null}

      {removeDialogMember ? (
        <MemberRemoveDialog
          member={removeDialogMember}
          onClose={() => setRemoveDialogMember(null)}
          onSuccess={handleRemoveSuccess}
          onRefreshConfirm={handleRemoveRefreshConfirm}
        />
      ) : null}
    </>
  )
}

function MemberRow({
  member,
  highlighted,
  demoMode,
  onChangeRole,
  onRemove,
}: {
  member: ManagedMember
  highlighted: boolean
  demoMode: boolean
  onChangeRole: () => void
  onRemove: () => void
}) {
  const name = memberDisplayName(member)
  const role = (member.role ?? '').trim()
  const roleMeta = memberRoleMeta(role)
  const email = member.email?.trim() ?? ''
  const userId = member.user_id?.trim() ?? ''
  const workspaceName = member.workspace_name?.trim() || member.workspace_id || '—'
  const disabledReason = demoMode ? 'Demo 模式不开放管理写操作' : undefined

  return (
    <tr
      id={memberRowElementId(member)}
      className={highlighted ? 'mgmt-row-highlight' : undefined}
    >
      <td>
        <div className="mgmt-member-cell">
          <span
            className={`avatar avatar-${memberAvatarTone(member)} mgmt-avatar`}
            aria-hidden="true"
          >
            {memberInitials(member)}
          </span>
          <div className="mgmt-member-copy">
            <div className="mgmt-entity-name-row">
              <span className="mgmt-entity-name" title={name}>
                {name}
              </span>
              {highlighted ? <span className="mgmt-locate-badge">已定位</span> : null}
            </div>
            <span className="mgmt-member-sub" title={email || userId}>
              {email || userId || '—'}
            </span>
            {email && userId ? (
              <span className="mgmt-member-user" title={userId}>
                user_id: {userId}
              </span>
            ) : null}
          </div>
        </div>
      </td>
      <td>
        <code className="mgmt-entity-id mgmt-member-id" title={member.id}>
          {member.id || '—'}
        </code>
      </td>
      <td>
        <span className="mgmt-role-cell" title={`当前角色：${role || '未知'}`}>
          <StatusBadge label={roleMeta.label} tone={roleMeta.tone} dot />
          {role.toLowerCase() === 'guest' ? (
            <span className="mgmt-role-hint">可改为 Owner / Admin / Member</span>
          ) : null}
        </span>
      </td>
      <td>
        <div className="mgmt-workspace-cell">
          <span className="mgmt-workspace-name" title={workspaceName}>
            {workspaceName}
          </span>
          <code className="mgmt-entity-id" title={member.workspace_id}>
            {member.workspace_id || '—'}
          </code>
        </div>
      </td>
      <td>
        <span className="mgmt-instance-name" title={member.instance_id}>
          {member.instance_name?.trim() || member.instance_id || '—'}
        </span>
      </td>
      <td>
        <span className="time-cell">{formatDateTime(member.created_at)}</span>
      </td>
      <td>
        <div className="mgmt-row-actions">
          <button
            type="button"
            className="btn btn-secondary btn-small"
            onClick={onChangeRole}
            disabled={demoMode}
            title={disabledReason ?? '修改成员角色（需二次确认）'}
          >
            改角色
          </button>
          <button
            type="button"
            className="btn btn-danger-outline btn-small"
            onClick={onRemove}
            disabled={demoMode}
            title={disabledReason ?? '移除成员（需二次确认）'}
          >
            移除成员
          </button>
        </div>
      </td>
    </tr>
  )
}

function MembersSkeleton() {
  return (
    <div className="card skeleton-card mgmt-skeleton" role="status" aria-live="polite">
      <span className="skeleton skeleton-line skeleton-line-md" />
      <span className="skeleton skeleton-line skeleton-line-full" />
      <span className="skeleton skeleton-line skeleton-line-full" />
      <span className="skeleton skeleton-line skeleton-line-full" />
      <span className="skeleton skeleton-line skeleton-line-full" />
      <p className="skeleton-caption">正在加载成员…</p>
    </div>
  )
}
