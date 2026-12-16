import { useCallback, type ReactNode } from 'react'
import { fetchOverview, type Anomaly, type Issue, type Overview } from '../lib/api'
import { DEFAULT_REFRESH_SECONDS, useAutoRefresh } from '../hooks/useAutoRefresh'
import {
  anomalySeverityLabel,
  anomalyTypeLabel,
  formatDateTime,
  formatNumber,
  formatRelativeTime,
  formatShortTime,
  issueStatusMeta,
  type StatusMeta,
} from '../lib/format'
import { PageHeader } from '../layout/PageHeader'
import { RefreshIndicator } from '../components/RefreshIndicator'
import { StatusBadge } from '../components/StatusBadge'
import { EmptyState, ErrorState } from '../components/States'
import {
  AlertIcon,
  ClockIcon,
  LayersIcon,
  MembersIcon,
  MonitorIcon,
  RefreshIcon,
  ShieldCheckIcon,
  TaskDocIcon,
} from '../components/icons'

const PLOT_HEIGHT = 196

type BarTone = 'slate' | 'blue' | 'amber' | 'red' | 'green' | 'gray'

interface DistributionRow {
  key: string
  label: string
  value: number
  tone: BarTone
}

const baseDistribution: Array<{ key: string; label: string; tone: BarTone }> = [
  { key: 'todo', label: '待办', tone: 'slate' },
  { key: 'in_progress', label: '进行中', tone: 'blue' },
  { key: 'in_review', label: '待评审', tone: 'amber' },
  { key: 'blocked', label: '阻塞', tone: 'red' },
  { key: 'done', label: '已完成', tone: 'green' },
]

const avatarTones = ['indigo', 'sky', 'emerald', 'amber', 'rose', 'violet'] as const

export function OverviewPage() {
  const fetcher = useCallback((signal: AbortSignal) => fetchOverview(signal), [])
  const resolveInterval = useCallback(
    (overview: Overview) => overview.refresh_interval_seconds || DEFAULT_REFRESH_SECONDS,
    [],
  )
  const {
    data,
    error,
    isLoading,
    isRefreshing,
    lastUpdatedAt,
    intervalSeconds,
    refresh,
  } = useAutoRefresh(fetcher, {
    intervalSeconds: DEFAULT_REFRESH_SECONDS,
    resolveIntervalSeconds: resolveInterval,
  })

  const effectiveInterval = data?.refresh_interval_seconds ?? intervalSeconds

  return (
    <>
      <PageHeader
        eyebrow="MULTICA HUB / 控制台"
        title="总览"
        subtitle="欢迎回来，这是您的 Multica Hub 概览。"
        actions={
          <RefreshIndicator
            intervalSeconds={effectiveInterval}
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

      {isLoading && !data ? <OverviewSkeleton /> : null}

      {!data && error && !isLoading ? (
        <ErrorState
          title="总览数据加载失败"
          message={error.message}
          onRetry={refresh}
        />
      ) : null}

      {data ? <OverviewContent overview={data} /> : null}
    </>
  )
}

function OverviewContent({ overview }: { overview: Overview }) {
  const { kpi } = overview
  const anomalies = overview.anomalies ?? []
  const issues = overview.recent_issues ?? []
  const issuesByStatus = overview.issues_by_status ?? {}

  const distribution: DistributionRow[] = baseDistribution.map((row) => ({
    ...row,
    value: issuesByStatus[row.key] ?? 0,
  }))
  const cancelledCount = issuesByStatus.cancelled ?? 0
  if (cancelledCount > 0) {
    distribution.push({ key: 'cancelled', label: '已取消', value: cancelledCount, tone: 'gray' })
  }
  const totalIssues = kpi.issues ?? distribution.reduce((sum, row) => sum + row.value, 0)

  return (
    <div className="overview">
      <section className="kpi-grid" aria-label="关键指标">
        <KpiCard
          label="工作区"
          value={kpi.workspaces}
          tone="indigo"
          icon={<LayersIcon width="20" height="20" />}
          footnote={`${kpi.online_instances} / ${kpi.instances} 个实例在线`}
          hint={`共 ${kpi.instances} 个实例`}
        />
        <KpiCard
          label="成员"
          value={kpi.members}
          tone="sky"
          icon={<MembersIcon width="20" height="20" />}
          footnote={`${kpi.agents} 个智能体`}
          hint="全部成员"
        />
        <KpiCard
          label="进行中任务"
          value={kpi.in_progress_issues}
          tone="amber"
          icon={<ClockIcon width="20" height="20" />}
          footnote={`待评审 ${kpi.in_review_issues} · 阻塞 ${kpi.blocked_issues}`}
          hint={`共 ${kpi.issues} 个任务`}
        />
        <KpiCard
          label="在线运行时"
          value={kpi.online_runtimes}
          tone="green"
          icon={<MonitorIcon width="20" height="20" />}
          footnote={
            kpi.runtimes === 0
              ? '暂无运行时'
              : kpi.offline_runtimes === 0
                ? '全部在线'
                : `${kpi.offline_runtimes} 个离线`
          }
          footnoteTone={
            kpi.runtimes === 0 ? 'default' : kpi.offline_runtimes > 0 ? 'warning' : 'success'
          }
          hint={`共 ${kpi.runtimes} 个运行时`}
        />
      </section>

      {kpi.instances === 0 ? (
        <div className="notice-banner" role="status">
          <AlertIcon width="16" height="16" />
          <span>
            当前没有已接入的实例，或实例尚未完成首次轮询。接入实例后，这里的 KPI、任务分布、异常和最近任务会由后端自动聚合。
          </span>
        </div>
      ) : null}

      <div className="overview-grid">
        <section className="card chart-card" aria-labelledby="distribution-title">
          <div className="card-head">
            <div>
              <h2 id="distribution-title">任务状态分布</h2>
              <p className="card-subtitle">按当前实例快照统计</p>
            </div>
            <span className="card-chip">实时快照</span>
          </div>

          {totalIssues === 0 ? (
            <EmptyState
              title="暂无任务数据"
              description="接入的实例还没有任务，或尚未完成首次轮询。"
              icon={<TaskDocIcon width="22" height="22" />}
            />
          ) : (
            <StatusDistributionChart rows={distribution} total={totalIssues} />
          )}

          <div className="chart-foot">
            <span>— 总计 {formatNumber(totalIssues)} 个任务</span>
            <span>{kpi.online_instances} 个实例参与聚合</span>
          </div>
        </section>

        <section className="card anomaly-card" aria-labelledby="anomaly-title">
          <div className="card-head">
            <div className="anomaly-heading">
              <span className="anomaly-heading-icon" aria-hidden="true">
                <AlertIcon width="18" height="18" />
              </span>
              <h2 id="anomaly-title">异常提醒</h2>
            </div>
            <span className={`count-chip ${anomalies.length > 0 ? 'count-chip-danger' : 'count-chip-ok'}`}>
              {anomalies.length > 0 ? `${anomalies.length} 条待处理` : '无异常'}
            </span>
          </div>

          {anomalies.length === 0 ? (
            <EmptyState
              title="当前没有异常"
              description="所有已接入实例的 Autopilot、运行时和任务状态均正常。"
              icon={<ShieldCheckIcon width="24" height="24" />}
            />
          ) : (
            <ul className="anomaly-list">
              {anomalies.map((anomaly) => (
                <AnomalyItem key={anomaly.id || anomaly.fingerprint} anomaly={anomaly} />
              ))}
            </ul>
          )}

          {anomalies.length > 0 ? (
            <div className="anomaly-summary">
              <span>严重 {kpi.error_anomalies}</span>
              <span>警告 {kpi.warning_anomalies}</span>
              {Object.entries(overview.anomalies_by_type ?? {})
                .filter(([, count]) => count > 0)
                .map(([type, count]) => (
                  <span key={type}>
                    {anomalyTypeLabel(type)} {count}
                  </span>
                ))}
            </div>
          ) : null}
        </section>
      </div>

      <section className="card recent-card" aria-labelledby="recent-title">
        <div className="card-head">
          <div>
            <h2 id="recent-title">最近任务动态</h2>
            <p className="card-subtitle">按更新时间排序 · 最近更新的任务</p>
          </div>
          <span className="card-chip">只读视图</span>
        </div>

        {issues.length === 0 ? (
          <EmptyState
            title="暂无最近任务动态"
            description="接入实例并有任务更新后，这里会显示最近更新的任务。"
            icon={<TaskDocIcon width="22" height="22" />}
          />
        ) : (
          <div className="table-scroll">
            <table className="data-table">
              <thead>
                <tr>
                  <th scope="col">任务</th>
                  <th scope="col">工作区</th>
                  <th scope="col">实例</th>
                  <th scope="col">负责人</th>
                  <th scope="col">状态</th>
                  <th scope="col">更新时间</th>
                </tr>
              </thead>
              <tbody>
                {issues.map((issue) => (
                  <IssueRow key={`${issue.instance_id}:${issue.id}`} issue={issue} />
                ))}
              </tbody>
            </table>
          </div>
        )}
      </section>

      <footer className="overview-meta">
        <span>数据生成于 {formatDateTime(overview.generated_at)}</span>
        <span>最近一次轮询刷新 {formatDateTime(overview.refreshed_at)}</span>
        <span>刷新周期 {overview.refresh_interval_seconds} 秒</span>
      </footer>
    </div>
  )
}

interface KpiCardProps {
  label: string
  value: number
  tone: 'indigo' | 'sky' | 'amber' | 'green'
  icon: ReactNode
  footnote: string
  footnoteTone?: 'default' | 'success' | 'warning'
  hint: string
}

function KpiCard({
  label,
  value,
  tone,
  icon,
  footnote,
  footnoteTone = 'default',
  hint,
}: KpiCardProps) {
  return (
    <article className="card kpi-card">
      <div className="kpi-head">
        <span className={`kpi-icon kpi-icon-${tone}`} aria-hidden="true">
          {icon}
        </span>
        <span className="kpi-label">{label}</span>
        {footnoteTone === 'success' ? <span className="kpi-live-dot" aria-hidden="true" /> : null}
      </div>
      <div className="kpi-value">{formatNumber(value)}</div>
      <div className="kpi-foot">
        <span className={`kpi-footnote kpi-footnote-${footnoteTone}`}>{footnote}</span>
        <span className="kpi-hint">{hint}</span>
      </div>
    </article>
  )
}

function niceStep(rough: number): number {
  if (rough <= 0) {
    return 1
  }
  const magnitude = 10 ** Math.floor(Math.log10(rough))
  const candidates = [1, 2, 2.5, 5, 10]
  const step = candidates.map((candidate) => candidate * magnitude).find((candidate) => candidate >= rough)
  const resolved = step ?? 10 * magnitude
  return resolved >= 1 ? Math.round(resolved) : 1
}

function computeAxis(maxValue: number): { max: number; step: number; ticks: number[] } {
  if (maxValue <= 0) {
    return { max: 4, step: 1, ticks: [0, 1, 2, 3, 4] }
  }
  const step = niceStep(maxValue / 3.5)
  const max = Math.ceil(maxValue / step) * step
  const ticks: number[] = []
  for (let value = 0; value <= max; value += step) {
    ticks.push(value)
  }
  return { max, step, ticks }
}

function StatusDistributionChart({ rows, total }: { rows: DistributionRow[]; total: number }) {
  const axis = computeAxis(Math.max(...rows.map((row) => row.value), 0))
  const ariaLabel = `任务状态分布：${rows.map((row) => `${row.label} ${row.value} 个`).join('，')}，总计 ${total} 个`
  const columns = `repeat(${rows.length}, minmax(0, 1fr))`

  return (
    <div className="chart-wrap" role="img" aria-label={ariaLabel}>
      <div className="chart-y-axis" style={{ height: PLOT_HEIGHT }} aria-hidden="true">
        {axis.ticks.map((tick) => (
          <span key={tick} style={{ bottom: `${(tick / axis.max) * PLOT_HEIGHT}px` }}>
            {formatNumber(tick)}
          </span>
        ))}
      </div>

      <div className="chart-main">
        <div className="chart-plot" style={{ height: PLOT_HEIGHT }}>
          {axis.ticks.map((tick) => (
            <span
              key={tick}
              className="chart-gridline"
              style={{ bottom: `${(tick / axis.max) * PLOT_HEIGHT}px` }}
              aria-hidden="true"
            />
          ))}

          <div className="chart-bars" style={{ gridTemplateColumns: columns }}>
            {rows.map((row) => {
              const barHeight =
                row.value === 0 ? 0 : Math.max(5, (row.value / axis.max) * PLOT_HEIGHT)
              return (
                <div className="chart-column" key={row.key}>
                  <span
                    className="chart-value"
                    style={{ bottom: `${barHeight + 7}px` }}
                    aria-hidden="true"
                  >
                    {formatNumber(row.value)}
                  </span>
                  <span
                    className={`chart-bar chart-bar-${row.tone}`}
                    style={{ height: `${barHeight}px` }}
                    aria-hidden="true"
                  />
                </div>
              )
            })}
          </div>
        </div>

        <div className="chart-legend" style={{ gridTemplateColumns: columns }}>
          {rows.map((row) => (
            <div className="chart-legend-item" key={row.key}>
              <span className={`chart-dot chart-dot-${row.tone}`} aria-hidden="true" />
              {row.label}
            </div>
          ))}
        </div>
      </div>
    </div>
  )
}

function AnomalyItem({ anomaly }: { anomaly: Anomaly }) {
  const severity = anomaly.severity === 'warning' ? 'warning' : 'error'
  const timeSource = anomaly.detected_at || anomaly.recorded_at

  return (
    <li className={`anomaly-item anomaly-item-${severity}`}>
      <span className="anomaly-item-icon" aria-hidden="true">
        <AlertIcon width="18" height="18" />
      </span>
      <div className="anomaly-item-body">
        <div className="anomaly-item-title">{anomaly.title || anomalyTypeLabel(anomaly.type)}</div>
        <div className="anomaly-item-meta">
          <span>{anomaly.instance_name || '未知实例'}</span>
          {!anomaly.title ? <span>{anomalyTypeLabel(anomaly.type)}</span> : null}
          {anomaly.detail ? <span>{anomaly.detail}</span> : null}
        </div>
        <div className="anomaly-item-time" title={formatDateTime(timeSource)}>
          <ClockIcon width="13" height="13" aria-hidden="true" />
          <span>{formatShortTime(timeSource)}</span>
          <span>· {formatRelativeTime(timeSource)}</span>
        </div>
      </div>
      <span className={`severity-tag severity-tag-${severity}`}>
        {anomalySeverityLabel(anomaly.severity)}
      </span>
    </li>
  )
}

function avatarTone(name: string): (typeof avatarTones)[number] {
  let hash = 0
  for (const char of name) {
    hash = (hash * 31 + char.codePointAt(0)!) >>> 0
  }
  return avatarTones[hash % avatarTones.length]
}

function IssueRow({ issue }: { issue: Issue }) {
  const status: StatusMeta = issueStatusMeta(issue.status, issue.status_name)
  const assigneeName = issue.assignee_name?.trim()
  const assigneeLabel = assigneeName || (issue.assignee_id ? '未知负责人' : '未指派')
  const initial = Array.from(assigneeLabel)[0] ?? '—'
  const updatedAt = issue.updated_at || issue.last_activity_at

  return (
    <tr>
      <td>
        <div className="task-cell">
          <span className="task-icon" aria-hidden="true">
            <TaskDocIcon width="16" height="16" />
          </span>
          <div className="task-copy">
            <span className="task-title">{issue.title || '未命名任务'}</span>
            <span className="task-identifier">
              {issue.identifier ? `#${issue.identifier}` : issue.id}
              {issue.stale ? <em className="stale-flag">已停滞</em> : null}
            </span>
          </div>
        </div>
      </td>
      <td>
        <span className="workspace-chip">{issue.workspace_name || issue.workspace_id || '—'}</span>
      </td>
      <td>
        <span className="instance-name">{issue.instance_name || '—'}</span>
      </td>
      <td>
        <div className="assignee-cell">
          <span className={`avatar avatar-${avatarTone(assigneeLabel)}`} aria-hidden="true">
            {assigneeName ? initial : '·'}
          </span>
          <span className="assignee-name">{assigneeLabel}</span>
        </div>
      </td>
      <td>
        <StatusBadge label={status.label} tone={status.tone} />
      </td>
      <td>
        <span className="time-cell" title={formatDateTime(updatedAt)}>
          {updatedAt ? formatShortTime(updatedAt) : '—'}
        </span>
      </td>
    </tr>
  )
}

function OverviewSkeleton() {
  return (
    <div className="overview" aria-hidden="true">
      <div className="kpi-grid">
        {[0, 1, 2, 3].map((item) => (
          <div className="card kpi-card skeleton-card" key={item}>
            <span className="skeleton skeleton-line skeleton-line-sm" />
            <span className="skeleton skeleton-line skeleton-line-lg" />
            <span className="skeleton skeleton-line skeleton-line-md" />
          </div>
        ))}
      </div>
      <div className="overview-grid">
        <div className="card skeleton-card skeleton-panel">
          <span className="skeleton skeleton-line skeleton-line-md" />
          <span className="skeleton skeleton-block" />
        </div>
        <div className="card skeleton-card skeleton-panel">
          <span className="skeleton skeleton-line skeleton-line-md" />
          <span className="skeleton skeleton-block" />
        </div>
      </div>
      <div className="card skeleton-card skeleton-table">
        <span className="skeleton skeleton-line skeleton-line-md" />
        <span className="skeleton skeleton-line skeleton-line-full" />
        <span className="skeleton skeleton-line skeleton-line-full" />
        <span className="skeleton skeleton-line skeleton-line-full" />
      </div>
      <p className="skeleton-caption">正在加载总览数据…</p>
    </div>
  )
}
