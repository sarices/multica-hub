import type { AutopilotRun } from './api'
import {
  autopilotRunStatusMeta,
  formatRunDuration,
  formatRunTimestamp,
  normalizeRunStatus,
  triggerSourceLabel,
} from './format'
import { StatusBadge } from '../../components/StatusBadge'
import { AlertIcon } from '../../components/icons'

interface AutopilotRunsTableProps {
  runs: AutopilotRun[]
}

export function AutopilotRunsTable({ runs }: AutopilotRunsTableProps) {
  return (
    <div className="table-scroll">
      <table className="data-table run-table">
        <thead>
          <tr>
            <th scope="col">运行 ID</th>
            <th scope="col">Autopilot 名称</th>
            <th scope="col">触发方式</th>
            <th scope="col">状态</th>
            <th scope="col">开始时间</th>
            <th scope="col">耗时</th>
            <th scope="col">失败原因</th>
          </tr>
        </thead>
        <tbody>
          {runs.map((run) => (
            <AutopilotRunRow key={`${run.instance_id}:${run.id}`} run={run} />
          ))}
        </tbody>
      </table>
    </div>
  )
}

function AutopilotRunRow({ run }: { run: AutopilotRun }) {
  const statusKey = normalizeRunStatus(run.status)
  const isFailed = run.failed || statusKey === 'failed'
  const isActive = statusKey === 'running' || statusKey === 'pending'
  const statusMeta = autopilotRunStatusMeta(run.status)

  const autopilotName = run.autopilot_name?.trim()
  const autopilotId = run.autopilot_id?.trim()
  const showIdFallback = !autopilotName && Boolean(autopilotId)
  const nameSubtitle = [run.workspace_name?.trim(), run.instance_name?.trim()]
    .filter(Boolean)
    .join(' · ')
  const startedAt = run.triggered_at || run.created_at
  const duration = formatRunDuration(run.duration_ms)
  const failureReason = run.failure_reason?.trim() || ''
  const reasonCode = run.reason_code?.trim() || ''
  const displayedReason = failureReason || reasonCode

  return (
    <tr className={isFailed ? 'run-row run-row-failed' : 'run-row'}>
      <td>
        <code className="run-id" title={run.id || undefined}>
          {run.id || '—'}
        </code>
      </td>
      <td>
        <div className="run-autopilot">
          <span
            className="run-autopilot-name"
            title={showIdFallback ? `接口未返回 Autopilot 名称，显示 ID：${autopilotId}` : undefined}
          >
            {autopilotName || autopilotId || '—'}
          </span>
          {nameSubtitle ? <span className="run-autopilot-meta">{nameSubtitle}</span> : null}
        </div>
      </td>
      <td>
        <span
          className="run-trigger"
          title={run.source?.trim() ? `source: ${run.source.trim()}` : '接口未返回触发方式'}
        >
          {run.source?.trim() ? <span className="run-trigger-dot" aria-hidden="true" /> : null}
          {triggerSourceLabel(run.source)}
        </span>
      </td>
      <td>
        <StatusBadge label={statusMeta.label} tone={statusMeta.tone} dot />
      </td>
      <td>
        <span className="time-cell">{formatRunTimestamp(startedAt)}</span>
      </td>
      <td>
        {duration !== null ? (
          <span className="run-duration">{duration}</span>
        ) : (
          <span
            className="cell-placeholder"
            title={isActive ? '运行结束后由接口返回耗时' : '接口未返回耗时'}
          >
            {isActive ? '进行中' : '—'}
          </span>
        )}
      </td>
      <td>
        {isFailed ? (
          <div className="run-failure">
            <AlertIcon width="14" height="14" aria-hidden="true" />
            <div className="run-failure-copy">
              <span className="run-failure-reason" title={displayedReason || undefined}>
                {displayedReason || '接口未返回失败原因'}
              </span>
              {failureReason && reasonCode && failureReason !== reasonCode ? (
                <span className="run-reason-code">{reasonCode}</span>
              ) : null}
            </div>
          </div>
        ) : displayedReason ? (
          <div className="run-reason-note">
            <span title={displayedReason}>{displayedReason}</span>
            {failureReason && reasonCode && failureReason !== reasonCode ? (
              <span className="run-reason-code run-reason-code-neutral">{reasonCode}</span>
            ) : null}
          </div>
        ) : (
          <span className="cell-placeholder">—</span>
        )}
      </td>
    </tr>
  )
}
