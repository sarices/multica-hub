import { MonitorIcon } from '../../components/icons'
import { StatusBadge } from '../../components/StatusBadge'
import type { Runtime } from '../../lib/api'
import { formatDateTime, formatRelativeTime } from '../../lib/format'
import {
  isExecutingRuntime,
  isOnlineRuntime,
  runtimeAvatarTone,
  runtimeMonogram,
  runtimeName,
  runtimeStatusDisplay,
  runtimeSystemLabel,
} from './model'

function AgentCell({ runtime }: { runtime: Runtime }) {
  const names = (runtime.agent_names ?? []).map((name) => name.trim()).filter(Boolean)
  if (names.length === 0) {
    if (runtime.agent_count > 0) {
      return <span className="runtime-muted">{runtime.agent_count} 个智能体</span>
    }
    return (
      <span className="runtime-muted" title="M1-5 未返回绑定智能体">
        —
      </span>
    )
  }
  const visible = names.slice(0, 2)
  const remaining = names.length - visible.length
  return (
    <div className="agent-chips" title={names.join('、')}>
      {visible.map((name) => (
        <span className="agent-chip" key={name}>
          {name}
        </span>
      ))}
      {remaining > 0 ? <span className="agent-chip agent-chip-more">+{remaining}</span> : null}
    </div>
  )
}

function HostCell({ runtime }: { runtime: Runtime }) {
  const host = (runtime.device_info || runtime.daemon_id || '').trim()
  const instanceName = runtime.instance_name?.trim()
  if (!host && !instanceName) {
    return <span className="runtime-muted">—</span>
  }
  return (
    <div className="host-cell">
      {host ? (
        <span className="host-primary" title={host}>
          <MonitorIcon width="14" height="14" aria-hidden="true" />
          <span className="host-label">{host}</span>
        </span>
      ) : (
        <span className="runtime-muted">—</span>
      )}
      {instanceName ? (
        <span className="host-sub" title={instanceName}>
          {instanceName}
        </span>
      ) : null}
    </div>
  )
}

function TaskCell({ runtime }: { runtime: Runtime }) {
  if (isExecutingRuntime(runtime)) {
    return (
      <div className="runtime-task">
        <span className="task-pill task-pill-active">执行中</span>
        <span className="runtime-muted" title="M1-5 接口未提供运行时当前任务字段">
          —
        </span>
      </div>
    )
  }
  if (isOnlineRuntime(runtime)) {
    return (
      <div className="runtime-task">
        <span className="task-pill task-pill-idle">空闲</span>
        <span className="runtime-muted" title="M1-5 接口未提供运行时当前任务字段">
          —
        </span>
      </div>
    )
  }
  return (
    <span className="runtime-muted" title="运行时离线">
      —
    </span>
  )
}

function HeartbeatCell({ runtime }: { runtime: Runtime }) {
  const lastSeen = runtime.last_seen_at
  if (!lastSeen) {
    return (
      <span className="runtime-muted" title="后端未提供最后心跳时间">
        —
      </span>
    )
  }
  const tone = isExecutingRuntime(runtime)
    ? 'info'
    : isOnlineRuntime(runtime)
      ? 'online'
      : 'offline'
  return (
    <span className={`heartbeat heartbeat-${tone}`}>
      <span className="heartbeat-dot" aria-hidden="true" />
      <time dateTime={lastSeen} title={formatDateTime(lastSeen)}>
        {formatRelativeTime(lastSeen)}
      </time>
    </span>
  )
}

function RuntimeRow({ runtime }: { runtime: Runtime }) {
  const displayName = runtimeName(runtime)
  const system = runtimeSystemLabel(runtime)
  const status = runtimeStatusDisplay(runtime)
  const idLabel = system ? `${runtime.id} · ${system}` : runtime.id

  return (
    <tr>
      <td>
        <div className="runtime-cell">
          <span
            className={`runtime-avatar runtime-avatar-${runtimeAvatarTone(runtime)}`}
            aria-hidden="true"
          >
            {runtimeMonogram(runtime)}
          </span>
          <div className="runtime-copy">
            <span className="runtime-name" title={displayName}>
              {displayName}
            </span>
            <span className="runtime-meta" title={idLabel}>
              {idLabel}
            </span>
          </div>
        </div>
      </td>
      <td>
        <AgentCell runtime={runtime} />
      </td>
      <td>
        <HostCell runtime={runtime} />
      </td>
      <td>
        <StatusBadge label={status.label} tone={status.tone} dot />
      </td>
      <td>
        <TaskCell runtime={runtime} />
      </td>
      <td>
        <HeartbeatCell runtime={runtime} />
      </td>
    </tr>
  )
}

export function RuntimeTable({ runtimes }: { runtimes: Runtime[] }) {
  return (
    <div className="table-scroll">
      <table className="data-table runtimes-table" aria-label="运行时列表">
        <thead>
          <tr>
            <th scope="col">运行时</th>
            <th scope="col">智能体</th>
            <th scope="col">所在主机</th>
            <th scope="col">状态</th>
            <th scope="col">当前任务</th>
            <th scope="col">最后心跳</th>
          </tr>
        </thead>
        <tbody>
          {runtimes.map((runtime) => (
            <RuntimeRow key={`${runtime.instance_id}:${runtime.id}`} runtime={runtime} />
          ))}
        </tbody>
      </table>
    </div>
  )
}
