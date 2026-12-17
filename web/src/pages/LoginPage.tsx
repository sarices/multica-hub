import { useRef, useState, type FormEvent } from 'react'
import { ApiError, login, type AuthStatus } from '../lib/api'
import brandLockupUrl from '../assets/brand-lockup.png'
import { AlertIcon } from '../components/icons'

const INVALID_TOKEN_MESSAGE = 'token 不正确'

interface LoginPageProps {
  onSuccess: (status: AuthStatus) => void
}

export function LoginPage({ onSuccess }: LoginPageProps) {
  const [token, setToken] = useState('')
  const [error, setError] = useState<string | null>(null)
  const [isSubmitting, setIsSubmitting] = useState(false)
  const inputRef = useRef<HTMLInputElement>(null)

  async function handleSubmit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    if (isSubmitting) {
      return
    }
    setIsSubmitting(true)
    setError(null)
    try {
      const status = await login(token.trim())
      onSuccess(status)
    } catch (err) {
      if (err instanceof ApiError && err.code === 'login_locked') {
        setError(err.message)
      } else if (err instanceof ApiError && (err.status === 401 || err.code === 'invalid_token')) {
        setError(INVALID_TOKEN_MESSAGE)
      } else if (err instanceof Error && err.message) {
        setError(`登录失败：${err.message}`)
      } else {
        setError('登录失败，请稍后重试')
      }
      setIsSubmitting(false)
      inputRef.current?.focus()
      inputRef.current?.select()
    }
  }

  function handleTokenChange(value: string) {
    setToken(value)
    if (error) {
      setError(null)
    }
  }

  return (
    <main className="auth-page">
      <section className="login-card" aria-labelledby="login-title">
        <div className="login-brand">
          <img
            className="login-lockup"
            src={brandLockupUrl}
            alt="Multica Hub"
            width="800"
            height="556"
          />
          <p className="login-tagline">多实例管理后台</p>
        </div>

        <h1 id="login-title" className="login-title">
          登录 Multica Hub
        </h1>
        <p className="login-subtitle">请输入访问 Token 以进入控制台。</p>

        <form className="login-form" onSubmit={handleSubmit} aria-busy={isSubmitting}>
          <div className="login-field">
            <label htmlFor="login-token">访问 Token</label>
            <input
              ref={inputRef}
              id="login-token"
              name="token"
              type="password"
              value={token}
              onChange={(event) => handleTokenChange(event.target.value)}
              aria-invalid={error ? true : undefined}
              aria-describedby={error ? 'login-error login-hint' : 'login-hint'}
              autoComplete="off"
              autoCapitalize="none"
              autoCorrect="off"
              spellCheck={false}
              autoFocus
            />
          </div>

          {error ? (
            <p id="login-error" className="login-error" role="alert">
              <AlertIcon width="15" height="15" aria-hidden="true" />
              <span>{error}</span>
            </p>
          ) : null}

          <p id="login-hint" className="login-hint">
            Token 由管理员提供，登录状态将保存在当前浏览器中。
          </p>

          <button type="submit" className="btn btn-primary login-submit" disabled={isSubmitting}>
            {isSubmitting ? '登录中…' : '登录'}
          </button>
        </form>
      </section>
    </main>
  )
}
