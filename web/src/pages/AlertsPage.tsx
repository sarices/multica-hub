import { useCallback, useEffect, useMemo, useState } from 'react'
import { ErrorFields } from '../components/ErrorFields'
import { RefreshIndicator } from '../components/RefreshIndicator'
import { EmptyState, ErrorState, LoadingState } from '../components/States'
import { StatusBadge } from '../components/StatusBadge'
import { AlertIcon, BellIcon, RefreshIcon } from '../components/icons'
import { ManagementPagination } from '../features/management/ManagementPagination'
import { AlertsEventsTable } from '../features/alerts/AlertsEventsTable'
import {
  AlertsEventsFilterBar,
  AlertsIncidentsFilterBar,
  type AlertEventFilters,
  type AlertIncidentFilters,
  type AlertInstanceOption,
} from '../features/alerts/AlertsFilterBar'
import { AlertsIncidentsTable } from '../features/alerts/AlertsIncidentsTable'
import { AlertsTestPanel } from '../features/alerts/AlertsTestPanel'
import {
  fetchAlertIncidents,
  fetchAlerts,
  type AlertChannelsStatus,
  type AlertEvent,
  type AlertIncident,
} from '../features/alerts/api'
import { alertEmailProviderLabel } from '../features/alerts/model'
import { DEFAULT_REFRESH_SECONDS } from '../hooks/useAutoRefresh'
import { useQueryAutoRefresh } from '../hooks/useQueryAutoRefresh'
import { PageHeader } from '../layout/PageHeader'
import { fetchInstances, type InstanceSummary } from '../lib/api'
import { formatNumber } from '../lib/format'
import '../features/management/management.css'
import '../features/alerts/alerts.css'

const EVENT_PAGE_SIZE = 20
const INCIDENT_PAGE_SIZE = 20

const EMPTY_EVENT_FILTERS: AlertEventFilters = {
  instanceId: '',
  kind: '',
  channel: '',
  status: '',
}

const EMPTY_INCIDENT_FILTERS: AlertIncidentFilters = {
  instanceId: '',
  type: '',
  severity: '',
  active: '',
}

type AlertTab = 'events' | 'incidents'

interface AlertsPageProps {
  demoMode?: boolean
}

function hasAnyEventFilter(filters: AlertEventFilters): boolean {
  return Boolean(filters.instanceId || filters.kind || filters.channel || filters.status)
}

function hasAnyIncidentFilter(filters: AlertIncidentFilters): boolean {
  return Boolean(filters.instanceId || filters.type || filters.severity || filters.active)
}

function buildInstanceOptions(
  instances: InstanceSummary[],
  events: AlertEvent[],
  incidents: AlertIncident[],
): AlertInstanceOption[] {
  const options = new Map<string, string>()
  for (const instance of instances) {
    options.set(instance.id, instance.name?.trim() || instance.id)
  }
  for (const event of events) {
    const id = event.instance_id?.trim()
    if (id && !options.has(id)) {
      options.set(id, event.instance_name?.trim() || id)
    }
  }
  for (const incident of incidents) {
    const id = incident.instance_id?.trim()
    if (id && !options.has(id)) {
      options.set(id, incident.instance_name?.trim() || id)
    }
  }
  return Array.from(options.entries())
    .map(([id, name]) => ({ id, name }))
    .sort((left, right) => {
      const byName = left.name.localeCompare(right.name, 'zh-CN')
      return byName !== 0 ? byName : left.id.localeCompare(right.id)
    })
}

export function AlertsPage({ demoMode = false }: AlertsPageProps) {
  const [tab, setTab] = useState<AlertTab>('events')

  const [eventFilters, setEventFilters] = useState<AlertEventFilters>(EMPTY_EVENT_FILTERS)
  const [eventPage, setEventPage] = useState(1)
  const [eventPageSize, setEventPageSize] = useState(EVENT_PAGE_SIZE)

  const [incidentFilters, setIncidentFilters] =
    useState<AlertIncidentFilters>(EMPTY_INCIDENT_FILTERS)
  const [incidentPage, setIncidentPage] = useState(1)
  const [incidentPageSize, setIncidentPageSize] = useState(INCIDENT_PAGE_SIZE)

  const [instances, setInstances] = useState<InstanceSummary[]>([])
  const [channels, setChannels] = useState<AlertChannelsStatus | null>(null)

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
    return () => controller.abort()
  }, [])

  const eventOffset = (eventPage - 1) * eventPageSize
  const eventQueryKey = JSON.stringify([
    eventFilters.instanceId,
    eventFilters.kind,
    eventFilters.channel,
    eventFilters.status,
    eventPageSize,
    eventOffset,
  ])

  const fetchEvents = useCallback(
    (signal: AbortSignal) =>
      fetchAlerts(
        {
          instanceId: eventFilters.instanceId || undefined,
          kind: eventFilters.kind || undefined,
          channel: eventFilters.channel || undefined,
          status: eventFilters.status || undefined,
          limit: eventPageSize,
          offset: eventOffset,
        },
        signal,
      ),
    [eventFilters, eventPageSize, eventOffset],
  )

  const eventsState = useQueryAutoRefresh(eventQueryKey, fetchEvents, {
    intervalSeconds: DEFAULT_REFRESH_SECONDS,
  })

  const incidentOffset = (incidentPage - 1) * incidentPageSize
  const incidentActive =
    incidentFilters.active === '' ? undefined : incidentFilters.active === 'true'
  const incidentQueryKey = JSON.stringify([
    incidentFilters.instanceId,
    incidentFilters.type,
    incidentFilters.severity,
    incidentFilters.active,
    incidentPageSize,
    incidentOffset,
  ])

  const fetchIncidents = useCallback(
    (signal: AbortSignal) =>
      fetchAlertIncidents(
        {
          instanceId: incidentFilters.instanceId || undefined,
          type: incidentFilters.type || undefined,
          severity: incidentFilters.severity || undefined,
          active: incidentActive,
          limit: incidentPageSize,
          offset: incidentOffset,
        },
        signal,
      ),
    [incidentFilters, incidentActive, incidentPageSize, incidentOffset],
  )

  const incidentsState = useQueryAutoRefresh(incidentQueryKey, fetchIncidents, {
    intervalSeconds: DEFAULT_REFRESH_SECONDS,
  })

  const eventsResponse = eventsState.response
  const incidentsResponse = incidentsState.response
  const events = eventsResponse?.events ?? []
  const incidents = incidentsResponse?.incidents ?? []

  useEffect(() => {
    if (eventsResponse?.channels) {
      setChannels(eventsResponse.channels)
    }
  }, [eventsResponse])

  const instanceOptions = useMemo(
    () => buildInstanceOptions(instances, events, incidents),
    [instances, events, incidents],
  )

  useEffect(() => {
    if (!eventsResponse) {
      return
    }
    const totalPages = Math.max(1, Math.ceil(eventsResponse.total / eventPageSize))
    if (eventPage > totalPages) {
      setEventPage(totalPages)
    }
  }, [eventsResponse, eventPage, eventPageSize])

  useEffect(() => {
    if (!incidentsResponse) {
      return
    }
    const totalPages = Math.max(1, Math.ceil(incidentsResponse.total / incidentPageSize))
    if (incidentPage > totalPages) {
      setIncidentPage(totalPages)
    }
  }, [incidentsResponse, incidentPage, incidentPageSize])

  const handleEventFilterChange = useCallback((patch: Partial<AlertEventFilters>) => {
    setEventFilters((previous) => ({ ...previous, ...patch }))
    setEventPage(1)
  }, [])

  const handleClearEventFilters = useCallback(() => {
    setEventFilters(EMPTY_EVENT_FILTERS)
    setEventPage(1)
  }, [])

  const handleIncidentFilterChange = useCallback(
    (patch: Partial<AlertIncidentFilters>) => {
      setIncidentFilters((previous) => ({ ...previous, ...patch }))
      setIncidentPage(1)
    },
    [],
  )

  const handleClearIncidentFilters = useCallback(() => {
    setIncidentFilters(EMPTY_INCIDENT_FILTERS)
    setIncidentPage(1)
  }, [])

  const handleEventPageSizeChange = useCallback((nextSize: number) => {
    setEventPageSize(nextSize)
    setEventPage(1)
  }, [])

  const handleIncidentPageSizeChange = useCallback((nextSize: number) => {
    setIncidentPageSize(nextSize)
    setIncidentPage(1)
  }, [])

  const refreshEvents = eventsState.refresh
  const refreshIncidents = incidentsState.refresh

  const handleRefreshAll = useCallback(() => {
    refreshEvents()
    refreshIncidents()
  }, [refreshEvents, refreshIncidents])

  const handleTestSent = useCallback(() => {
    handleRefreshAll()
  }, [handleRefreshAll])

  const lastUpdatedAt = useMemo(() => {
    const values = [eventsState.lastUpdatedAt, incidentsState.lastUpdatedAt].filter(
      (value): value is number => value !== null,
    )
    return values.length > 0 ? Math.max(...values) : null
  }, [eventsState.lastUpdatedAt, incidentsState.lastUpdatedAt])

  const eventsTotal = eventsResponse?.total ?? 0
  const incidentsTotal = incidentsResponse?.total ?? 0
  const eventTotalPages = Math.max(1, Math.ceil(eventsTotal / eventPageSize))
  const incidentTotalPages = Math.max(1, Math.ceil(incidentsTotal / incidentPageSize))
  const safeEventPage = Math.min(Math.max(1, eventPage), eventTotalPages)
  const safeIncidentPage = Math.min(Math.max(1, incidentPage), incidentTotalPages)
  const eventOutOfRange = Boolean(eventsResponse && eventsTotal > 0 && events.length === 0)
  const incidentOutOfRange = Boolean(
    incidentsResponse && incidentsTotal > 0 && incidents.length === 0,
  )

  const eventBackgroundFailure = eventsState.error !== null && eventsResponse !== null
  const incidentBackgroundFailure = incidentsState.error !== null && incidentsResponse !== null

  const eventRangeLabel =
    eventsTotal === 0
      ? '共 0 条告警事件'
      : eventsResponse
        ? `共 ${formatNumber(eventsTotal)} 条告警事件 · 第 ${eventsResponse.offset + 1}–${Math.min(eventsTotal, eventsResponse.offset + events.length)} 条`
        : ''
  const incidentRangeLabel =
    incidentsTotal === 0
      ? '共 0 条告警 Incident'
      : incidentsResponse
        ? `共 ${formatNumber(incidentsTotal)} 条告警 Incident · 第 ${incidentsResponse.offset + 1}–${Math.min(incidentsTotal, incidentsResponse.offset + incidents.length)} 条`
        : ''

  return (
    <>
      <PageHeader
        eyebrow="MULTICA HUB / 控制台"
        title="告警"
        subtitle="查看异常触发的告警事件、各渠道投递结果与 Incident 活跃状态，并可发送测试通知验证 side chat 与邮件渠道。"
        actions={
          <RefreshIndicator
            intervalSeconds={DEFAULT_REFRESH_SECONDS}
            lastUpdatedAt={lastUpdatedAt}
            isRefreshing={eventsState.isRefreshing || incidentsState.isRefreshing}
            isLoading={eventsState.isLoading && incidentsState.isLoading}
            hasData={eventsResponse !== null || incidentsResponse !== null}
            hasError={eventsState.error !== null || incidentsState.error !== null}
            onRefresh={handleRefreshAll}
          />
        }
      />

      {demoMode ? (
        <div className="notice-banner mgmt-demo-banner" role="status">
          <AlertIcon width="16" height="16" />
          <span>
            <strong>Demo 模式：</strong>测试发送接口会返回 403{' '}
            <code>alerts_test_disabled_in_demo_mode</code>，不会真正发送通知。告警列表仍可正常查看。
          </span>
        </div>
      ) : null}

      <div className="alerts-page">
        <section className="card alerts-channels-card" aria-labelledby="alerts-channels-title">
          <div className="card-head">
            <div>
              <h2 id="alerts-channels-title">告警渠道配置</h2>
              <p className="card-subtitle">
                来自 <code>GET /api/alerts</code> 的 <code>channels</code>{' '}
                字段，仅展示配置状态，不包含任何密钥。
              </p>
            </div>
            <span className="card-chip">{channels ? '配置已读取' : '读取中'}</span>
          </div>
          <div className="alerts-channel-grid">
            <ChannelStatusCard
              name="Side Chat"
              code="side_chat"
              config={channels?.side_chat ?? null}
              description={
                channels?.side_chat?.configured
                  ? '已配置 Multica 聊天会话，告警会投递到 side chat。'
                  : '未配置；告警事件的 side_chat 投递会记录为 skipped。'
              }
              facts={[
                {
                  label: 'configured',
                  value: channels ? String(Boolean(channels.side_chat?.configured)) : '—',
                },
              ]}
            />
            <ChannelStatusCard
              name="邮件"
              code="email"
              config={channels?.email ?? null}
              description={
                channels?.email?.configured
                  ? `已配置邮件渠道，收件人 ${formatNumber(channels.email.recipient_count ?? 0)} 人。`
                  : '未配置；告警事件的 email 投递会记录为 skipped。'
              }
              facts={[
                {
                  label: 'configured',
                  value: channels ? String(Boolean(channels.email?.configured)) : '—',
                },
                {
                  label: 'provider',
                  value: channels
                    ? alertEmailProviderLabel(channels.email?.provider)
                    : '—',
                },
                {
                  label: 'recipient_count',
                  value: channels
                    ? String(channels.email?.recipient_count ?? 0)
                    : '—',
                },
              ]}
            />
          </div>
        </section>

        <section className="card alerts-test-card" aria-labelledby="alerts-test-heading">
          <div className="card-head">
            <div>
              <h2 id="alerts-test-heading">测试发送</h2>
              <p className="card-subtitle">
                调用 <code>POST /api/alerts/test</code>{' '}
                同步发送一条测试通知，并立即刷新告警列表。
              </p>
            </div>
            <span className="card-chip">不自动重试</span>
          </div>
          <AlertsTestPanel channels={channels} onSent={handleTestSent} />
        </section>

        <section className="card alerts-list-card" aria-labelledby="alerts-list-title">
          <div className="card-head">
            <div>
              <h2 id="alerts-list-title">告警记录</h2>
              <p className="card-subtitle">
                告警事件按创建时间倒序；Incident 按首次发现时间倒序。每 60 秒自动刷新。
              </p>
            </div>
            <span className="card-chip">M4 告警</span>
          </div>

          <div className="alerts-tabs" role="tablist" aria-label="告警数据视图">
            <button
              type="button"
              role="tab"
              id="alerts-tab-events"
              aria-selected={tab === 'events'}
              aria-controls="alerts-panel-events"
              className={`alerts-tab${tab === 'events' ? ' is-active' : ''}`}
              onClick={() => setTab('events')}
            >
              <BellIcon width="15" height="15" />
              告警事件
              <span className="alerts-tab-count">
                {eventsResponse ? formatNumber(eventsTotal) : '—'}
              </span>
            </button>
            <button
              type="button"
              role="tab"
              id="alerts-tab-incidents"
              aria-selected={tab === 'incidents'}
              aria-controls="alerts-panel-incidents"
              className={`alerts-tab${tab === 'incidents' ? ' is-active' : ''}`}
              onClick={() => setTab('incidents')}
            >
              <AlertIcon width="15" height="15" />
              告警 Incident
              <span className="alerts-tab-count">
                {incidentsResponse ? formatNumber(incidentsTotal) : '—'}
              </span>
            </button>
          </div>

          {tab === 'events' ? (
            <div
              id="alerts-panel-events"
              role="tabpanel"
              aria-labelledby="alerts-tab-events"
              className="alerts-panel"
            >
              <AlertsEventsFilterBar
                filters={eventFilters}
                instanceOptions={instanceOptions}
                hasActiveFilters={hasAnyEventFilter(eventFilters)}
                onChange={handleEventFilterChange}
                onClear={handleClearEventFilters}
              />

              {eventBackgroundFailure && eventsState.error ? (
                <div className="inline-alert alerts-inline-alert" role="alert">
                  <AlertIcon width="16" height="16" />
                  <div className="alerts-inline-alert-copy">
                    <span>
                      自动刷新告警事件失败：{eventsState.error.message}
                      ，当前展示的是上次成功获取的数据。
                    </span>
                    <ErrorFields fields={eventsState.error.fields} compact />
                    <button
                      type="button"
                      className="btn btn-small"
                      onClick={eventsState.refresh}
                    >
                      <RefreshIcon width="14" height="14" />
                      重试
                    </button>
                  </div>
                </div>
              ) : null}

              {eventsState.error && eventsResponse === null ? (
                <div className="alerts-failure">
                  <ErrorState
                    title={
                      eventsState.error.code === 'invalid_query'
                        ? '筛选参数无效'
                        : '告警事件加载失败'
                    }
                    message={eventsState.error.message}
                    onRetry={eventsState.refresh}
                  />
                  <ErrorFields fields={eventsState.error.fields} />
                </div>
              ) : eventsResponse && !eventOutOfRange ? (
                <>
                  {events.length === 0 ? (
                    <EmptyState
                      title="暂无告警事件"
                      description={
                        hasAnyEventFilter(eventFilters)
                          ? '当前筛选条件下没有匹配的告警事件，可以调整筛选或清空筛选后重试。'
                          : '轮询检测到异常并触发通知后，告警事件与各渠道投递记录会展示在这里。'
                      }
                      icon={<BellIcon width="22" height="22" />}
                    />
                  ) : (
                    <AlertsEventsTable events={events} busy={eventsState.isRefreshing} />
                  )}
                  <div className="mgmt-card-foot">
                    <span className="alerts-range" role="status" aria-live="polite">
                      {eventRangeLabel}
                    </span>
                    {eventsTotal > 0 ? (
                      <ManagementPagination
                        page={safeEventPage}
                        pageSize={eventPageSize}
                        total={eventsTotal}
                        label="告警事件分页"
                        disabled={eventsState.isRefreshing}
                        onPageChange={setEventPage}
                        onPageSizeChange={handleEventPageSizeChange}
                      />
                    ) : null}
                  </div>
                </>
              ) : (
                <LoadingState label="正在加载告警事件…" />
              )}
            </div>
          ) : (
            <div
              id="alerts-panel-incidents"
              role="tabpanel"
              aria-labelledby="alerts-tab-incidents"
              className="alerts-panel"
            >
              <AlertsIncidentsFilterBar
                filters={incidentFilters}
                instanceOptions={instanceOptions}
                hasActiveFilters={hasAnyIncidentFilter(incidentFilters)}
                onChange={handleIncidentFilterChange}
                onClear={handleClearIncidentFilters}
              />

              {incidentBackgroundFailure && incidentsState.error ? (
                <div className="inline-alert alerts-inline-alert" role="alert">
                  <AlertIcon width="16" height="16" />
                  <div className="alerts-inline-alert-copy">
                    <span>
                      自动刷新告警 Incident 失败：{incidentsState.error.message}
                      ，当前展示的是上次成功获取的数据。
                    </span>
                    <ErrorFields fields={incidentsState.error.fields} compact />
                    <button
                      type="button"
                      className="btn btn-small"
                      onClick={incidentsState.refresh}
                    >
                      <RefreshIcon width="14" height="14" />
                      重试
                    </button>
                  </div>
                </div>
              ) : null}

              {incidentsState.error && incidentsResponse === null ? (
                <div className="alerts-failure">
                  <ErrorState
                    title={
                      incidentsState.error.code === 'invalid_query'
                        ? '筛选参数无效'
                        : '告警 Incident 加载失败'
                    }
                    message={incidentsState.error.message}
                    onRetry={incidentsState.refresh}
                  />
                  <ErrorFields fields={incidentsState.error.fields} />
                </div>
              ) : incidentsResponse && !incidentOutOfRange ? (
                <>
                  {incidents.length === 0 ? (
                    <EmptyState
                      title="暂无告警 Incident"
                      description={
                        hasAnyIncidentFilter(incidentFilters)
                          ? '当前筛选条件下没有匹配的告警 Incident，可以调整筛选或清空筛选后重试。'
                          : '异常触发告警后会生成 Incident，活跃与恢复状态会展示在这里。'
                      }
                      icon={<AlertIcon width="22" height="22" />}
                    />
                  ) : (
                    <AlertsIncidentsTable
                      incidents={incidents}
                      busy={incidentsState.isRefreshing}
                    />
                  )}
                  <div className="mgmt-card-foot">
                    <span className="alerts-range" role="status" aria-live="polite">
                      {incidentRangeLabel}
                    </span>
                    {incidentsTotal > 0 ? (
                      <ManagementPagination
                        page={safeIncidentPage}
                        pageSize={incidentPageSize}
                        total={incidentsTotal}
                        label="告警 Incident 分页"
                        disabled={incidentsState.isRefreshing}
                        onPageChange={setIncidentPage}
                        onPageSizeChange={handleIncidentPageSizeChange}
                      />
                    ) : null}
                  </div>
                </>
              ) : (
                <LoadingState label="正在加载告警 Incident…" />
              )}
            </div>
          )}

          <p className="mgmt-card-note">
            异常（<code>autopilot_run_failed</code> / <code>runtime_offline</code> /{' '}
            <code>task_stale</code>）连续存在时不会重复触发通知；恢复时 Incident 标记为已恢复，不发送恢复通知。
          </p>
        </section>

        <footer className="overview-meta">
          <span>告警事件与 Incident 每 {DEFAULT_REFRESH_SECONDS} 秒自动刷新</span>
          <span>测试发送失败不会自动重试；渠道投递失败由后端按退避策略重试</span>
          <span>页面不展示任何渠道密钥</span>
        </footer>
      </div>
    </>
  )
}

interface ChannelFact {
  label: string
  value: string
}

function ChannelStatusCard({
  name,
  code,
  config,
  description,
  facts,
}: {
  name: string
  code: string
  config: AlertChannelsStatus['side_chat'] | null
  description: string
  facts: ChannelFact[]
}) {
  const configured = Boolean(config?.configured)
  return (
    <div className={`alerts-channel-card${configured ? ' is-configured' : ''}`}>
      <div className="alerts-channel-card-head">
        <div className="alerts-channel-card-title-group">
          <span className="alerts-channel-card-name">{name}</span>
          <code className="alerts-mono">{code}</code>
        </div>
        {config === null ? (
          <span className="cell-placeholder">读取中…</span>
        ) : (
          <StatusBadge
            label={configured ? '已配置' : '未配置'}
            tone={configured ? 'success' : 'neutral'}
            dot
          />
        )}
      </div>
      <p className="alerts-channel-card-desc">{description}</p>
      <dl className="alerts-channel-facts">
        {facts.map((fact) => (
          <div key={fact.label}>
            <dt>{fact.label}</dt>
            <dd>{fact.value}</dd>
          </div>
        ))}
      </dl>
    </div>
  )
}
