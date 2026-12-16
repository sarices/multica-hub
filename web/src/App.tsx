import { useEffect, useState } from 'react'

type HealthPayload = {
  status?: unknown
  service?: unknown
  version?: unknown
}

type ConnectionState =
  | { phase: 'checking' }
  | { phase: 'online'; version: string }
  | { phase: 'offline'; message: string }

const statusCopy: Record<ConnectionState['phase'], string> = {
  checking: '正在检查服务',
  online: '后端已连接',
  offline: '后端未连接',
}

function App() {
  const [connection, setConnection] = useState<ConnectionState>({ phase: 'checking' })
  const [attempt, setAttempt] = useState(0)

  useEffect(() => {
    const controller = new AbortController()

    async function checkHealth() {
      setConnection({ phase: 'checking' })

      try {
        const response = await fetch('/api/health', {
          headers: { Accept: 'application/json' },
          signal: controller.signal,
        })

        if (!response.ok) {
          throw new Error(`API 返回 HTTP ${response.status}`)
        }

        const payload = (await response.json()) as HealthPayload
        if (payload.status !== 'ok') {
          throw new Error('健康检查未返回正常状态')
        }

        setConnection({
          phase: 'online',
          version: typeof payload.version === 'string' && payload.version ? payload.version : 'dev',
        })
      } catch (error) {
        if (controller.signal.aborted) {
          return
        }

        setConnection({
          phase: 'offline',
          message: error instanceof Error ? error.message : '无法连接后端服务',
        })
      }
    }

    void checkHealth()
    return () => controller.abort()
  }, [attempt])

  const healthValue =
    connection.phase === 'online'
      ? `在线 · ${connection.version}`
      : connection.phase === 'offline'
        ? '离线'
        : '检测中'

  const healthCode =
    connection.phase === 'online' ? '200 OK' : connection.phase === 'offline' ? 'OFFLINE' : 'CHECKING'

  return (
    <div className="app-shell">
      <aside className="sidebar">
        <a className="brand" href="/" aria-label="Multica Hub 首页">
          <span className="brand-mark" aria-hidden="true">
            <span />
            <span />
            <span />
          </span>
          <span className="brand-copy">
            <strong>Multica Hub</strong>
            <small>多实例管理后台</small>
          </span>
        </a>

        <nav className="nav" aria-label="主导航">
          <a className="nav-item is-active" href="#overview" aria-current="page">
            <span className="nav-indicator" aria-hidden="true" />
            总览
          </a>
        </nav>

        <div className="sidebar-foot">
          <span className="sidebar-kicker">SCAFFOLD</span>
          <p>M1 · 基础骨架</p>
          <span>Go + React</span>
        </div>
      </aside>

      <main className="main" id="overview">
        <header className="topbar">
          <div>
            <p className="eyebrow">MULTICA HUB / CONTROL PLANE</p>
            <h1>实例总览</h1>
          </div>

          <div
            className={`status-pill status-${connection.phase}`}
            role="status"
            aria-live="polite"
          >
            <span className="status-dot" aria-hidden="true" />
            {statusCopy[connection.phase]}
          </div>
        </header>

        <section className="hero" aria-labelledby="hero-title">
          <div className="hero-copy">
            <span className="hero-tag">FOUNDATION READY</span>
            <h2 id="hero-title">把多个 Multica 实例，收进一个清晰的控制台。</h2>
            <p>
              Go API 与 React 前端已经贯通。当前里程碑提供最小可运行骨架，后续能力将在这套结构上逐步接入。
            </p>

            {connection.phase === 'offline' && (
              <div className="connection-error" role="alert">
                <span>{connection.message}</span>
                <button type="button" onClick={() => setAttempt((value) => value + 1)}>
                  重新检测
                </button>
              </div>
            )}
          </div>

          <div className="signal-card" aria-label="系统状态">
            <div className="signal-head">
              <span>系统信号</span>
              <span className={`signal-code signal-code-${connection.phase}`}>{healthCode}</span>
            </div>

            <div className={`signal-visual signal-visual-${connection.phase}`} aria-hidden="true">
              <span />
              <span />
              <span />
              <span />
              <span />
              <span />
              <span />
            </div>

            <dl className="signal-list">
              <div>
                <dt>API</dt>
                <dd>Go net/http</dd>
              </div>
              <div>
                <dt>UI</dt>
                <dd>React + Vite</dd>
              </div>
              <div>
                <dt>Endpoint</dt>
                <dd>
                  <code>/api/health</code>
                </dd>
              </div>
              <div>
                <dt>Health</dt>
                <dd>{healthValue}</dd>
              </div>
            </dl>
          </div>
        </section>

        <section className="foundation" aria-labelledby="foundation-title">
          <div className="section-head">
            <div>
              <p className="eyebrow">READY FOR NEXT</p>
              <h2 id="foundation-title">基础层已就位</h2>
            </div>
            <p className="section-note">保持边界清晰，后续模块可以直接生长。</p>
          </div>

          <div className="card-grid">
            <article className="feature-card">
              <span className="card-index">01</span>
              <h3>后端契约</h3>
              <p>健康检查、统一 JSON 错误响应、优雅退出与安全响应头已经具备。</p>
              <code>GET /api/health</code>
            </article>

            <article className="feature-card">
              <span className="card-index">02</span>
              <h3>前端工程</h3>
              <p>React 19、TypeScript 与 Vite 独立开发，开发服务器代理后端 API。</p>
              <code>npm run dev</code>
            </article>

            <article className="feature-card">
              <span className="card-index">03</span>
              <h3>部署形态</h3>
              <p>多阶段构建产出 Go 单二进制与前端静态文件，以非 root 用户运行。</p>
              <code>docker compose up</code>
            </article>
          </div>
        </section>

        <footer className="page-footer">
          <span>Multica Hub</span>
          <span>M1 Scaffold · Go + React</span>
        </footer>
      </main>
    </div>
  )
}

export default App
