const MULTICA_API_PORT = '8080'
const MULTICA_WEB_PORT = '3000'

export function isSafeHttpUrl(raw?: string | null): boolean {
  if (!raw) {
    return false
  }
  try {
    const url = new URL(raw)
    return (
      (url.protocol === 'http:' || url.protocol === 'https:') &&
      !url.username &&
      !url.password
    )
  } catch {
    return false
  }
}

export function resolveMulticaWebBase(
  apiUrl?: string | null,
  webUrl?: string | null,
): URL | null {
  const explicitWebUrl = webUrl?.trim()
  const raw = explicitWebUrl || apiUrl?.trim()
  if (!raw) {
    return null
  }
  let url: URL
  try {
    url = new URL(raw)
  } catch {
    return null
  }
  if (url.protocol !== 'http:' && url.protocol !== 'https:') {
    return null
  }
  if (url.username || url.password) {
    return null
  }
  if (!explicitWebUrl && url.port === MULTICA_API_PORT) {
    url.port = MULTICA_WEB_PORT
  }
  url.search = ''
  url.hash = ''
  url.pathname = url.pathname.replace(/\/+$/, '') || '/'
  return url
}

export interface MulticaTaskLinkInput {
  apiUrl?: string | null
  webUrl?: string | null
  workspaceSlug?: string | null
  identifier?: string | null
  issueId?: string | null
}

export function buildMulticaTaskUrl(input: MulticaTaskLinkInput): string | null {
  const base = resolveMulticaWebBase(input.apiUrl, input.webUrl)
  if (!base) {
    return null
  }
  const workspaceSlug = input.workspaceSlug?.trim()
  const issueRef = input.identifier?.trim() || input.issueId?.trim()
  if (!workspaceSlug || !issueRef) {
    return null
  }
  const prefix = base.pathname === '/' ? '' : base.pathname
  const target = `${base.origin}${prefix}/${encodeURIComponent(workspaceSlug)}/issues/${encodeURIComponent(issueRef)}`
  return isSafeHttpUrl(target) ? target : null
}
