import { formatNumber } from '../../lib/format'
import { AlertIcon, InstancesIcon, ShieldCheckIcon } from '../../components/icons'
import type { InstanceStats } from './model'

export function InstancesStats({ stats }: { stats: InstanceStats }) {
  const healthRate = stats.total > 0 ? Math.round((stats.healthy / stats.total) * 100) : null
  const errorRate = stats.total > 0 ? Math.round((stats.error / stats.total) * 100) : null
  const otherStatuses = stats.pending + stats.unsupported + stats.unknown

  return (
    <section className="instances-stats" aria-label="实例统计">
      <article className="card kpi-card" aria-label="实例总数">
        <div className="kpi-head">
          <span className="kpi-icon kpi-icon-indigo" aria-hidden="true">
            <InstancesIcon width="20" height="20" />
          </span>
          <span className="kpi-label">实例</span>
        </div>
        <div className="kpi-value">{formatNumber(stats.total)}</div>
        <div className="kpi-foot">
          <span className="kpi-footnote">全部实例</span>
          <span className="kpi-hint">已接入 {formatNumber(stats.total)} 个</span>
        </div>
      </article>

      <article className="card kpi-card" aria-label="健康实例数">
        <div className="kpi-head">
          <span className="kpi-icon kpi-icon-green" aria-hidden="true">
            <ShieldCheckIcon width="20" height="20" />
          </span>
          <span className="kpi-label">健康</span>
          {stats.healthy > 0 ? <span className="kpi-live-dot" aria-hidden="true" /> : null}
        </div>
        <div className="kpi-value">{formatNumber(stats.healthy)}</div>
        <div className="kpi-foot">
          <span
            className={`kpi-footnote${stats.healthy > 0 ? ' kpi-footnote-success' : ''}`}
          >
            运行正常
          </span>
          <span className="kpi-hint">
            {healthRate === null ? '暂无实例' : `健康率 ${healthRate}%`}
          </span>
        </div>
      </article>

      <article className="card kpi-card" aria-label="异常实例数">
        <div className="kpi-head">
          <span className="kpi-icon kpi-icon-red" aria-hidden="true">
            <AlertIcon width="20" height="20" />
          </span>
          <span className="kpi-label">异常</span>
        </div>
        <div className="kpi-value">{formatNumber(stats.error)}</div>
        <div className="kpi-foot">
          <span className={`kpi-footnote${stats.error > 0 ? ' kpi-footnote-warning' : ''}`}>
            需要检查
          </span>
          <span className="kpi-hint">
            {otherStatuses > 0
              ? `另有 ${formatNumber(otherStatuses)} 个其他状态`
              : errorRate === null
                ? '暂无实例'
                : `异常率 ${errorRate}%`}
          </span>
        </div>
      </article>
    </section>
  )
}
