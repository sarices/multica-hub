import { useEffect } from 'react'
import { AppShell } from './layout/AppShell'
import { RouterProvider, useRouter } from './lib/router'
import { InstancesPage } from './pages/InstancesPage'
import { OverviewPage } from './pages/OverviewPage'
import { AutopilotPage } from './pages/AutopilotPage'
import { TasksPage } from './pages/TasksPage'
import { RuntimesPage } from './pages/RuntimesPage'

const knownPaths = new Set(['/', '/instances', '/tasks', '/autopilot', '/runtimes'])

function AppRoutes() {
  const { pathname, navigate } = useRouter()

  useEffect(() => {
    if (!knownPaths.has(pathname)) {
      navigate('/', { replace: true })
    }
  }, [pathname, navigate])

  switch (pathname) {
    case '/':
      return <OverviewPage />
    case '/instances':
      return <InstancesPage />
    case '/tasks':
      return <TasksPage />
    case '/autopilot':
      return <AutopilotPage />
    case '/runtimes':
      return <RuntimesPage />
    default:
      return null
  }
}

function App() {
  return (
    <RouterProvider>
      <AppShell>
        <AppRoutes />
      </AppShell>
    </RouterProvider>
  )
}

export default App
