interface ErrorFieldsProps {
  fields?: Record<string, string>
  compact?: boolean
}

export function ErrorFields({ fields, compact = false }: ErrorFieldsProps) {
  const entries = Object.entries(fields ?? {}).filter(([key, value]) => Boolean(key && value))
  if (entries.length === 0) {
    return null
  }
  return (
    <div
      className={`error-fields${compact ? ' error-fields-inline' : ''}`}
      role="group"
      aria-label="服务端字段错误"
    >
      <p className="error-fields-title">字段错误：</p>
      <ul>
        {entries.map(([field, message]) => (
          <li key={field}>
            <code>{field}</code>
            {message}
          </li>
        ))}
      </ul>
    </div>
  )
}
