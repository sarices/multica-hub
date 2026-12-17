import { useCallback, useEffect, useState } from 'react'
import { AppShell } from './layout/AppShell'
import { RouterProvider, useRouter } from './lib/router'
import {
  ApiError,
  fetchAuthStatus,
  logout,
  setUnauthorizedHandler,
  type AuthStatus,
} from './lib/api'
import { ErrorState } from './components/States'
import { LoginPage } from './pages/LoginPage'
import { InstancesPage } from './pages/InstancesPage'
import { OverviewPage } from './pages/OverviewPage'
import { AutopilotPage } from './pages/AutopilotPage'
import { TasksPage } from './pages/TasksPage'
import { RuntimesPage } from './pages/RuntimesPage'
import { WorkspacesPage } from './pages/WorkspacesPage'
import { MembersPage } from './pages/MembersPage'
import { AccountsPage } from './pages/AccountsPage'
import { AlertsPage } from './pages/AlertsPage'
import { AuditLogsPage } from './pages/AuditLogsPage'
import { SearchPage } from './pages/SearchPage'

const knownPaths = new Set([
  '/',
  '/search',
  '/instances',
  '/workspaces',
  '/members',
  '/accounts',
  '/tasks',
  '/autopilot',
  '/runtimes',
  '/alerts',
  '/audit-logs',
])

type AuthState =
  | { phase: 'loading' }
  | { phase: 'error'; error: ApiError }
  | { phase: 'ready'; status: AuthStatus }

function toApiError(error: unknown): ApiError {
  if (error instanceof ApiError) {
    return error
  }
  if (error instanceof Error && error.message) {
    return new ApiError(error.message, 0, 'unknown_error')
  }
  return new ApiError('无法确认登录状态，请稍后重试', 0, 'unknown_error')
}

function AppRoutes({ demoMode }: { demoMode: boolean }) {
  const { pathname, navigate } = useRouter()

  useEffect(() => {
    if (!knownPaths.has(pathname)) {
      navigate('/', { replace: true })
    }
  }, [pathname, navigate])

  switch (pathname) {
    case '/':
      return <OverviewPage />
    case '/search':
      return <SearchPage />
    case '/instances':
      return <InstancesPage />
    case '/workspaces':
      return <WorkspacesPage demoMode={demoMode} />
    case '/members':
      return <MembersPage demoMode={demoMode} />
    case '/accounts':
      return <AccountsPage demoMode={demoMode} />
    case '/tasks':
      return <TasksPage />
    case '/autopilot':
      return <AutopilotPage demoMode={demoMode} />
    case '/runtimes':
      return <RuntimesPage />
    case '/alerts':
      return <AlertsPage demoMode={demoMode} />
    case '/audit-logs':
      return <AuditLogsPage />
    default:
      return null
  }
}

function AuthGate() {
  const { navigate } = useRouter()
  const [auth, setAuth] = useState<AuthState>({ phase: 'loading' })
  const [reloadToken, setReloadToken] = useState(0)

  useEffect(() => {
    const controller = new AbortController()
    fetchAuthStatus(controller.signal)
      .then((status) => {
        if (!controller.signal.aborted) {
          setAuth({ phase: 'ready', status })
        }
      })
      .catch((error: unknown) => {
        if (!controller.signal.aborted) {
          setAuth({ phase: 'error', error: toApiError(error) })
        }
      })
    return () => controller.abort()
  }, [reloadToken])

  useEffect(() => {
    setUnauthorizedHandler(() => {
      setAuth((previous) => {
        if (previous.phase !== 'ready') {
          return previous
        }
        if (previous.status.demo_mode || !previous.status.authenticated) {
          return previous
        }
        return {
          phase: 'ready',
          status: { authenticated: false, demo_mode: false },
        }
      })
    })
    return () => setUnauthorizedHandler(null)
  }, [])

  const handleRetry = useCallback(() => {
    setAuth({ phase: 'loading' })
    setReloadToken((value) => value + 1)
  }, [])

  const handleLoginSuccess = useCallback(
    (status: AuthStatus) => {
      setAuth({ phase: 'ready', status })
      navigate('/', { replace: true })
    },
    [navigate],
  )

  const handleLogout = useCallback(async () => {
    await logout()
    setAuth({ phase: 'ready', status: { authenticated: false, demo_mode: false } })
    navigate('/', { replace: true })
  }, [navigate])

  if (auth.phase === 'loading') {
    return (
      <div className="auth-page">
        <div className="state-block" role="status" aria-live="polite">
          <span className="spinner" aria-hidden="true" />
          <p className="state-title">正在检查登录状态…</p>
        </div>
      </div>
    )
  }

  if (auth.phase === 'error') {
    return (
      <div className="auth-page">
        <ErrorState
          title="无法确认登录状态"
          message={auth.error.message}
          onRetry={handleRetry}
        />
      </div>
    )
  }

  if (!auth.status.demo_mode && !auth.status.authenticated) {
    return <LoginPage onSuccess={handleLoginSuccess} />
  }

  return (
    <AppShell demoMode={auth.status.demo_mode} onLogout={handleLogout}>
      <AppRoutes demoMode={auth.status.demo_mode} />
    </AppShell>
  )
}

function App() {
  return (
    <RouterProvider>
      <AuthGate />
    </RouterProvider>
  )
}

export default App
