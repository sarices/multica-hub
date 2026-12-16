import { useEffect } from 'react'
import { AppShell } from './layout/AppShell'
import { RouterProvider, useRouter } from './lib/router'
import { InstancesPage } from './pages/InstancesPage'
import { OverviewPage } from './pages/OverviewPage'
import { PlaceholderPage } from './pages/PlaceholderPage'
import { TasksPage } from './pages/TasksPage'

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
      return (
        <PlaceholderPage
          title="Autopilot"
          subtitle="查看 Autopilot 运行记录。"
          description="运行记录列表、状态筛选与分页由五页前端-4 任务在此路由下实现。"
        />
      )
    case '/runtimes':
      return (
        <PlaceholderPage
          title="运行时"
          subtitle="查看智能体运行时状态。"
          description="统计卡与运行时列表由五页前端-5 任务在此路由下实现。"
        />
      )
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
