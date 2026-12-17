import {
  ALERT_CHANNEL_OPTIONS,
  ALERT_DELIVERY_STATUS_OPTIONS,
  ALERT_INCIDENT_ACTIVE_OPTIONS,
  ALERT_INCIDENT_TYPE_OPTIONS,
  ALERT_KIND_OPTIONS,
  ALERT_SEVERITY_OPTIONS,
  type AlertOption,
} from './model'

export interface AlertEventFilters {
  instanceId: string
  kind: string
  channel: string
  status: string
}

export interface AlertIncidentFilters {
  instanceId: string
  type: string
  severity: string
  active: string
}

export interface AlertInstanceOption {
  id: string
  name: string
}

interface InstanceSelectProps {
  id: string
  value: string
  options: AlertInstanceOption[]
  onChange: (value: string) => void
}

function InstanceSelect({ id, value, options, onChange }: InstanceSelectProps) {
  const missing =
    value !== '' && !options.some((option) => option.id === value)

  return (
    <select id={id} value={value} onChange={(event) => onChange(event.target.value)}>
      <option value="">全部实例</option>
      {missing ? <option value={value}>{value}</option> : null}
      {options.map((option) => {
        const label =
          option.name && option.name !== option.id
            ? `${option.name} · ${option.id}`
            : option.id
        return (
          <option key={option.id} value={option.id}>
            {label}
          </option>
        )
      })}
    </select>
  )
}

function OptionSelect({
  id,
  value,
  allLabel,
  options,
  onChange,
}: {
  id: string
  value: string
  allLabel: string
  options: AlertOption[]
  onChange: (value: string) => void
}) {
  return (
    <select id={id} value={value} onChange={(event) => onChange(event.target.value)}>
      <option value="">{allLabel}</option>
      {options.map((option) => (
        <option key={option.value} value={option.value}>
          {option.label}
        </option>
      ))}
    </select>
  )
}

interface AlertsEventsFilterBarProps {
  filters: AlertEventFilters
  instanceOptions: AlertInstanceOption[]
  hasActiveFilters: boolean
  onChange: (patch: Partial<AlertEventFilters>) => void
  onClear: () => void
}

export function AlertsEventsFilterBar({
  filters,
  instanceOptions,
  hasActiveFilters,
  onChange,
  onClear,
}: AlertsEventsFilterBarProps) {
  return (
    <form
      className="alerts-filter-form"
      aria-label="筛选告警事件"
      onSubmit={(event) => event.preventDefault()}
    >
      <div className="alerts-filter-field">
        <label htmlFor="alerts-events-instance">实例</label>
        <InstanceSelect
          id="alerts-events-instance"
          value={filters.instanceId}
          options={instanceOptions}
          onChange={(value) => onChange({ instanceId: value })}
        />
      </div>
      <div className="alerts-filter-field">
        <label htmlFor="alerts-events-kind">事件类型</label>
        <OptionSelect
          id="alerts-events-kind"
          value={filters.kind}
          allLabel="全部类型"
          options={ALERT_KIND_OPTIONS}
          onChange={(value) => onChange({ kind: value })}
        />
      </div>
      <div className="alerts-filter-field">
        <label htmlFor="alerts-events-channel">渠道</label>
        <OptionSelect
          id="alerts-events-channel"
          value={filters.channel}
          allLabel="全部渠道"
          options={ALERT_CHANNEL_OPTIONS}
          onChange={(value) => onChange({ channel: value })}
        />
      </div>
      <div className="alerts-filter-field">
        <label htmlFor="alerts-events-status">投递状态</label>
        <OptionSelect
          id="alerts-events-status"
          value={filters.status}
          allLabel="全部状态"
          options={ALERT_DELIVERY_STATUS_OPTIONS}
          onChange={(value) => onChange({ status: value })}
        />
      </div>
      <div className="alerts-filter-actions">
        <button
          type="button"
          className="btn btn-secondary"
          onClick={onClear}
          disabled={!hasActiveFilters}
        >
          清空筛选
        </button>
      </div>
    </form>
  )
}

interface AlertsIncidentsFilterBarProps {
  filters: AlertIncidentFilters
  instanceOptions: AlertInstanceOption[]
  hasActiveFilters: boolean
  onChange: (patch: Partial<AlertIncidentFilters>) => void
  onClear: () => void
}

export function AlertsIncidentsFilterBar({
  filters,
  instanceOptions,
  hasActiveFilters,
  onChange,
  onClear,
}: AlertsIncidentsFilterBarProps) {
  return (
    <form
      className="alerts-filter-form"
      aria-label="筛选告警 Incident"
      onSubmit={(event) => event.preventDefault()}
    >
      <div className="alerts-filter-field">
        <label htmlFor="alerts-incidents-instance">实例</label>
        <InstanceSelect
          id="alerts-incidents-instance"
          value={filters.instanceId}
          options={instanceOptions}
          onChange={(value) => onChange({ instanceId: value })}
        />
      </div>
      <div className="alerts-filter-field">
        <label htmlFor="alerts-incidents-type">异常类型</label>
        <OptionSelect
          id="alerts-incidents-type"
          value={filters.type}
          allLabel="全部异常类型"
          options={ALERT_INCIDENT_TYPE_OPTIONS}
          onChange={(value) => onChange({ type: value })}
        />
      </div>
      <div className="alerts-filter-field">
        <label htmlFor="alerts-incidents-severity">严重级别</label>
        <OptionSelect
          id="alerts-incidents-severity"
          value={filters.severity}
          allLabel="全部级别"
          options={ALERT_SEVERITY_OPTIONS}
          onChange={(value) => onChange({ severity: value })}
        />
      </div>
      <div className="alerts-filter-field">
        <label htmlFor="alerts-incidents-active">Incident 状态</label>
        <OptionSelect
          id="alerts-incidents-active"
          value={filters.active}
          allLabel="全部状态"
          options={ALERT_INCIDENT_ACTIVE_OPTIONS}
          onChange={(value) => onChange({ active: value })}
        />
      </div>
      <div className="alerts-filter-actions">
        <button
          type="button"
          className="btn btn-secondary"
          onClick={onClear}
          disabled={!hasActiveFilters}
        >
          清空筛选
        </button>
      </div>
    </form>
  )
}
