import { AlertIcon, ClockIcon, MonitorIcon } from '../../components/icons'
import { formatNumber } from '../../lib/format'
import type { RuntimeSummary } from './model'

export function RuntimeSummaryCards({ summary }: { summary: RuntimeSummary }) {
  return (
    <section className="runtime-stats" aria-label="运行时统计">
      <article className="card runtime-stat-card">
        <div className="runtime-stat-head">
          <span className="runtime-stat-icon runtime-stat-icon-online" aria-hidden="true">
            <MonitorIcon width="20" height="20" />
          </span>
          <span className="runtime-stat-label">在线</span>
          {summary.online > 0 ? <span className="runtime-stat-live" aria-hidden="true" /> : null}
        </div>
        <div className="runtime-stat-value">{formatNumber(summary.online)}</div>
        <div className="runtime-stat-foot">
          <span className="runtime-stat-note">共 {formatNumber(summary.total)} 个运行时</span>
          <span
            className={`runtime-stat-hint${summary.online > 0 ? ' runtime-stat-hint-success' : ''}`}
          >
            {summary.online > 0 ? <span className="runtime-hint-dot" aria-hidden="true" /> : null}
            {summary.online > 0 ? '运行正常' : '暂无在线运行时'}
          </span>
        </div>
      </article>

      <article className="card runtime-stat-card">
        <div className="runtime-stat-head">
          <span className="runtime-stat-icon runtime-stat-icon-offline" aria-hidden="true">
            <AlertIcon width="20" height="20" />
          </span>
          <span className="runtime-stat-label">离线</span>
        </div>
        <div className="runtime-stat-value">{formatNumber(summary.offline)}</div>
        <div className="runtime-stat-foot">
          <span
            className={`runtime-stat-hint${summary.offline > 0 ? ' runtime-stat-hint-danger' : ''}`}
          >
            {summary.offline > 0 ? '需要检查连接' : '没有离线运行时'}
          </span>
        </div>
      </article>

      <article className="card runtime-stat-card">
        <div className="runtime-stat-head">
          <span className="runtime-stat-icon runtime-stat-icon-executing" aria-hidden="true">
            <ClockIcon width="20" height="20" />
          </span>
          <span className="runtime-stat-label">执行中</span>
        </div>
        <div className="runtime-stat-value">{formatNumber(summary.executing)}</div>
        <div className="runtime-stat-foot">
          <span
            className={`runtime-stat-hint${summary.executing > 0 ? ' runtime-stat-hint-info' : ''}`}
          >
            {summary.executing > 0 ? '当前有任务在运行' : '未检测到执行中运行时'}
          </span>
        </div>
      </article>
    </section>
  )
}
