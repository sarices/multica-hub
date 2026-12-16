import type { IssueFacets } from '../../lib/api'
import { formatNumber } from '../../lib/format'
import {
  buildStatusOptions,
  statusFilterCount,
  type TaskStatusFilter,
} from './taskFilters'

interface TaskStatusFilterBarProps {
  active: TaskStatusFilter
  facets?: IssueFacets | null
  onChange: (next: TaskStatusFilter) => void
}

export function TaskStatusFilterBar({
  active,
  facets,
  onChange,
}: TaskStatusFilterBarProps) {
  const options = buildStatusOptions(facets, active)

  return (
    <div className="status-filter" role="group" aria-label="按状态筛选任务">
      {options.map((option) => {
        const isActive = option.value === active
        return (
          <button
            key={option.value}
            type="button"
            className={`status-filter-btn${isActive ? ' is-active' : ''}`}
            aria-pressed={isActive}
            data-status={option.value}
            onClick={() => {
              if (!isActive) {
                onChange(option.value)
              }
            }}
          >
            {option.dotTone ? (
              <span
                className={`filter-dot filter-dot-${option.dotTone}`}
                aria-hidden="true"
              />
            ) : null}
            <span>{option.label}</span>
            <span className="filter-count">
              {formatNumber(statusFilterCount(option.value, facets))}
            </span>
          </button>
        )
      })}
    </div>
  )
}
