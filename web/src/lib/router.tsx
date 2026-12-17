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
  search: string
  searchParams: URLSearchParams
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

interface ParsedLocation {
  pathname: string
  search: string
  hash: string
}

function normalizeSearch(search: string): string {
  if (!search || search === '?') {
    return ''
  }
  return search.startsWith('?') ? search : `?${search}`
}

function readLocation(): ParsedLocation {
  return {
    pathname: normalizePath(window.location.pathname),
    search: normalizeSearch(window.location.search),
    hash: window.location.hash,
  }
}

function parseTarget(to: string): ParsedLocation {
  const url = new URL(to, window.location.origin)
  return {
    pathname: normalizePath(url.pathname),
    search: normalizeSearch(url.search),
    hash: url.hash,
  }
}

export function RouterProvider({ children }: { children: ReactNode }) {
  const [location, setLocation] = useState<ParsedLocation>(() =>
    typeof window === 'undefined'
      ? { pathname: '/', search: '', hash: '' }
      : readLocation(),
  )

  useEffect(() => {
    function handlePopState() {
      setLocation(readLocation())
    }
    window.addEventListener('popstate', handlePopState)
    return () => window.removeEventListener('popstate', handlePopState)
  }, [])

  const navigate = useCallback((to: string, options?: NavigateOptions) => {
    const next = parseTarget(to)
    const target = `${next.pathname}${next.search}${next.hash}`
    if (options?.replace) {
      window.history.replaceState(null, '', target)
    } else {
      window.history.pushState(null, '', target)
    }
    setLocation(next)
    window.scrollTo({ top: 0 })
  }, [])

  const value = useMemo(
    () => ({
      pathname: location.pathname,
      search: location.search,
      searchParams: new URLSearchParams(location.search),
      navigate,
    }),
    [location.pathname, location.search, navigate],
  )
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
