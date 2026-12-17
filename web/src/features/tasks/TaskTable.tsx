import type { Issue } from '../../lib/api'
import { formatDateTime, formatRelativeTime, issueStatusMeta, type StatusMeta } from '../../lib/format'
import { StatusBadge } from '../../components/StatusBadge'
import { ArrowUpRightIcon, MonitorIcon, TaskDocIcon } from '../../components/icons'

const avatarTones = ['indigo', 'sky', 'emerald', 'amber', 'rose', 'violet'] as const

function avatarTone(name: string): (typeof avatarTones)[number] {
  let hash = 0
  for (const char of name) {
    hash = (hash * 31 + char.codePointAt(0)!) >>> 0
  }
  return avatarTones[hash % avatarTones.length]
}

interface TaskTableProps {
  issues: Issue[]
  busy?: boolean
  getTaskUrl?: (issue: Issue) => string | null
}

export function TaskTable({ issues, busy = false, getTaskUrl }: TaskTableProps) {
  return (
    <div className="table-scroll tasks-table-scroll" aria-busy={busy}>
      <table className="data-table tasks-table">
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
            <TaskRow
              key={`${issue.instance_id}:${issue.id}`}
              issue={issue}
              taskUrl={getTaskUrl?.(issue) ?? null}
            />
          ))}
        </tbody>
      </table>
    </div>
  )
}

function TaskRow({ issue, taskUrl }: { issue: Issue; taskUrl: string | null }) {
  const status: StatusMeta = issueStatusMeta(issue.status, issue.status_name)
  const assigneeName = issue.assignee_name?.trim()
  const assigneeLabel = assigneeName || (issue.assignee_id ? '未知负责人' : '未指派')
  const initial = Array.from(assigneeLabel)[0] ?? '—'
  const title = issue.title?.trim() || '未命名任务'
  const identifier = issue.identifier?.trim() || issue.id?.trim() || '—'
  const workspace = issue.workspace_name?.trim() || issue.workspace_id?.trim() || '—'
  const instance = issue.instance_name?.trim() || '—'
  const updatedAt = issue.updated_at || issue.last_activity_at

  return (
    <tr>
      <td>
        <div className="task-cell">
          <span className="task-icon" aria-hidden="true">
            <TaskDocIcon width="16" height="16" />
          </span>
          <div className="task-copy">
            {taskUrl ? (
              <a
                className="task-title task-title-link"
                href={taskUrl}
                target="_blank"
                rel="noopener noreferrer"
                title={`在 ${instance} 的 Multica 中打开任务 ${identifier}`}
              >
                <span>{title}</span>
                <ArrowUpRightIcon width="13" height="13" />
              </a>
            ) : (
              <span className="task-title">{title}</span>
            )}
            <span className="task-identifier">
              {identifier}
              {issue.stale ? <em className="stale-flag">已停滞</em> : null}
            </span>
          </div>
        </div>
      </td>
      <td>
        <span className="workspace-chip">{workspace}</span>
      </td>
      <td>
        <span className="instance-cell">
          <span className="instance-cell-icon" aria-hidden="true">
            <MonitorIcon width="15" height="15" />
          </span>
          <span className="instance-name">{instance}</span>
        </span>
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
        <StatusBadge label={status.label} tone={status.tone} dot />
      </td>
      <td>
        <span
          className="time-cell"
          title={updatedAt ? formatDateTime(updatedAt) : undefined}
        >
          {updatedAt ? formatRelativeTime(updatedAt) : '—'}
        </span>
      </td>
    </tr>
  )
}
