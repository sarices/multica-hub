import type { ReactNode } from 'react'
import { Link, NavLink } from '../lib/router'
import {
  AutopilotIcon,
  InstancesIcon,
  OverviewIcon,
  RuntimesIcon,
  TasksIcon,
} from '../components/icons'

const navItems = [
  { to: '/', label: '总览', icon: OverviewIcon, match: 'exact' as const },
  { to: '/instances', label: '实例', icon: InstancesIcon, match: 'prefix' as const },
  { to: '/tasks', label: '任务', icon: TasksIcon, match: 'prefix' as const },
  { to: '/autopilot', label: 'Autopilot', icon: AutopilotIcon, match: 'prefix' as const },
  { to: '/runtimes', label: '运行时', icon: RuntimesIcon, match: 'prefix' as const },
]

export function AppShell({ children }: { children: ReactNode }) {
  return (
    <div className="app-shell">
      <aside className="sidebar">
        <Link className="brand" to="/" aria-label="Multica Hub 首页">
          <span className="brand-mark" aria-hidden="true">
            <span />
            <span />
            <span />
          </span>
          <span className="brand-copy">
            <strong>Multica Hub</strong>
            <small>多实例管理后台</small>
          </span>
        </Link>

        <nav className="nav" aria-label="主导航">
          {navItems.map((item) => {
            const Icon = item.icon
            return (
              <NavLink
                key={item.to}
                to={item.to}
                match={item.match}
                className="nav-item"
                activeClassName="is-active"
              >
                <span className="nav-icon" aria-hidden="true">
                  <Icon width="18" height="18" />
                </span>
                <span>{item.label}</span>
              </NavLink>
            )
          })}
        </nav>

        <div className="sidebar-foot">
          <span className="sidebar-kicker">CONTROL PLANE</span>
          <p>只读控制台 · M1</p>
          <span>数据每 60 秒自动同步</span>
        </div>
      </aside>

      <main className="main">{children}</main>
    </div>
  )
}
