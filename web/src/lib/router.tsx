import {
  createContext,
  useCallback,
  useContext,
  useEffect,
  useMemo,
  useState,
  type AnchorHTMLAttributes,
  type MouseEvent,
  type ReactNode,
} from 'react'

export interface NavigateOptions {
  replace?: boolean
}

interface RouterValue {
  pathname: string
  navigate: (to: string, options?: NavigateOptions) => void
}

const RouterContext = createContext<RouterValue | null>(null)

export function normalizePath(path: string): string {
  if (!path || path === '/') {
    return '/'
  }
  const [withoutHash] = path.split('#')
  const [withoutQuery] = withoutHash.split('?')
  const trimmed = withoutQuery.replace(/\/+$/, '')
  if (!trimmed) {
    return '/'
  }
  return trimmed.startsWith('/') ? trimmed : `/${trimmed}`
}

export function RouterProvider({ children }: { children: ReactNode }) {
  const [pathname, setPathname] = useState(() => normalizePath(window.location.pathname))

  useEffect(() => {
    function handlePopState() {
      setPathname(normalizePath(window.location.pathname))
    }
    window.addEventListener('popstate', handlePopState)
    return () => window.removeEventListener('popstate', handlePopState)
  }, [])

  const navigate = useCallback((to: string, options?: NavigateOptions) => {
    const target = normalizePath(to)
    if (options?.replace) {
      window.history.replaceState(null, '', target)
    } else {
      window.history.pushState(null, '', target)
    }
    setPathname(target)
    window.scrollTo({ top: 0 })
  }, [])

  const value = useMemo(() => ({ pathname, navigate }), [pathname, navigate])
  return <RouterContext.Provider value={value}>{children}</RouterContext.Provider>
}

export function useRouter(): RouterValue {
  const context = useContext(RouterContext)
  if (!context) {
    throw new Error('useRouter must be used inside a RouterProvider')
  }
  return context
}

interface LinkProps extends Omit<AnchorHTMLAttributes<HTMLAnchorElement>, 'href'> {
  to: string
}

export function Link({ to, onClick, target, ...rest }: LinkProps) {
  const { navigate } = useRouter()

  function handleClick(event: MouseEvent<HTMLAnchorElement>) {
    onClick?.(event)
    if (
      event.defaultPrevented ||
      event.button !== 0 ||
      event.metaKey ||
      event.ctrlKey ||
      event.shiftKey ||
      event.altKey ||
      target
    ) {
      return
    }
    if (!to.startsWith('/')) {
      return
    }
    event.preventDefault()
    navigate(to)
  }

  return <a href={to} target={target} onClick={handleClick} {...rest} />
}

interface NavLinkProps extends Omit<LinkProps, 'className'> {
  className?: string
  activeClassName?: string
  match?: 'exact' | 'prefix'
}

export function NavLink({
  to,
  className = '',
  activeClassName = 'is-active',
  match = 'prefix',
  ...rest
}: NavLinkProps) {
  const { pathname } = useRouter()
  const target = normalizePath(to)
  const active =
    match === 'exact' ? pathname === target : pathname === target || pathname.startsWith(`${target}/`)
  const classes = [className, active ? activeClassName : ''].filter(Boolean).join(' ')

  return <Link to={to} className={classes} aria-current={active ? 'page' : undefined} {...rest} />
}
