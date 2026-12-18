import { useEffect, useState, type ReactNode } from 'react'
import { Link, NavLink } from '../lib/router'
import brandMarkUrl from '../assets/brand-mark.png'
import { fetchDeploymentVersion } from '../lib/api'
import {
  AccountsIcon,
  AuditLogIcon,
  AutopilotIcon,
  BellIcon,
  InstancesIcon,
  LayersIcon,
  LogoutIcon,
  MembersIcon,
  OverviewIcon,
  RuntimesIcon,
  SearchIcon,
  TasksIcon,
} from '../components/icons'

const navItems = [
  { to: '/', label: '总览', icon: OverviewIcon, match: 'exact' as const },
  { to: '/search', label: '搜索', icon: SearchIcon, match: 'prefix' as const },
  { to: '/instances', label: '实例', icon: InstancesIcon, match: 'prefix' as const },
  { to: '/workspaces', label: '工作区', icon: LayersIcon, match: 'prefix' as const },
  { to: '/members', label: '成员', icon: MembersIcon, match: 'prefix' as const },
  { to: '/accounts', label: '全站账号', icon: AccountsIcon, match: 'prefix' as const },
  { to: '/tasks', label: '任务', icon: TasksIcon, match: 'prefix' as const },
  { to: '/autopilot', label: 'Autopilot', icon: AutopilotIcon, match: 'prefix' as const },
  { to: '/runtimes', label: '运行时', icon: RuntimesIcon, match: 'prefix' as const },
  { to: '/alerts', label: '告警', icon: BellIcon, match: 'prefix' as const },
  { to: '/audit-logs', label: '审计日志', icon: AuditLogIcon, match: 'prefix' as const },
]

interface AppShellProps {
  children: ReactNode
  demoMode: boolean
  onLogout: () => Promise<void>
}

export function AppShell({ children, demoMode, onLogout }: AppShellProps) {
  const [isLoggingOut, setIsLoggingOut] = useState(false)
  const [logoutError, setLogoutError] = useState<string | null>(null)
  const [deploymentVersion, setDeploymentVersion] = useState<string | null>(null)

  useEffect(() => {
    const controller = new AbortController()
    fetchDeploymentVersion(controller.signal)
      .then((result) => {
        if (!controller.signal.aborted) {
          setDeploymentVersion(result.version?.trim() || null)
        }
      })
      .catch(() => {
        // Version display is informational only; ignore failures.
      })
    return () => controller.abort()
  }, [])

  const shortVersion =
    deploymentVersion && deploymentVersion.length > 12
      ? deploymentVersion.slice(0, 7)
      : deploymentVersion

  async function handleLogout() {
    if (isLoggingOut) {
      return
    }
    setIsLoggingOut(true)
    setLogoutError(null)
    try {
      await onLogout()
    } catch (error) {
      const message = error instanceof Error && error.message ? error.message : '请稍后重试'
      setLogoutError(`退出登录失败：${message}`)
    } finally {
      setIsLoggingOut(false)
    }
  }

  return (
    <div className="app-shell">
      <aside className="sidebar">
        <Link className="brand" to="/" aria-label="Multica Hub 首页">
          <img className="brand-mark" src={brandMarkUrl} alt="" width="36" height="36" />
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
          <p>多实例管理控制台</p>
          <span>读操作每 60 秒自动同步</span>
          {shortVersion ? (
            <span className="sidebar-version" title={`Hub 版本 ${deploymentVersion}`}>
              版本 <code>{shortVersion}</code>
            </span>
          ) : null}
        </div>

        {!demoMode ? (
          <div className="sidebar-account">
            <button
              type="button"
              className="btn btn-secondary btn-small sidebar-logout"
              onClick={handleLogout}
              disabled={isLoggingOut}
            >
              <LogoutIcon width="14" height="14" />
              {isLoggingOut ? '退出中…' : '退出登录'}
            </button>
            {logoutError ? (
              <p className="sidebar-logout-error" role="alert">
                {logoutError}
              </p>
            ) : null}
          </div>
        ) : null}
      </aside>

      <main className="main">{children}</main>
    </div>
  )
}
