export interface TargetSummaryField {
  label: string
  value?: string | number | null
  mono?: boolean
  wide?: boolean
}

interface TargetSummaryProps {
  fields: TargetSummaryField[]
}

export function TargetSummary({ fields }: TargetSummaryProps) {
  return (
    <dl className="mgmt-target-summary">
      {fields.map((field) => {
        const raw = field.value === undefined || field.value === null ? '' : String(field.value)
        const value = raw.trim() || '—'
        return (
          <div
            className={`mgmt-target-field${field.wide ? ' is-wide' : ''}`}
            key={field.label}
          >
            <dt>{field.label}</dt>
            <dd className={field.mono ? 'is-mono' : undefined} title={value}>
              {value}
            </dd>
          </div>
        )
      })}
    </dl>
  )
}
