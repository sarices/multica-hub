import type { StatusMeta } from '../lib/format'

interface StatusBadgeProps {
  label: string
  tone: StatusMeta['tone']
  dot?: boolean
}

export function StatusBadge({ label, tone, dot = false }: StatusBadgeProps) {
  return (
    <span className={`status-badge status-badge-${tone}`}>
      {dot ? <span className="status-badge-dot" aria-hidden="true" /> : null}
      {label}
    </span>
  )
}
