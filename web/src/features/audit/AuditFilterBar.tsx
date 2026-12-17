import type { InstanceSummary } from '../../lib/api'
import {
  AUDIT_ACTION_OPTIONS,
  AUDIT_OUTCOME_OPTIONS,
} from './format'

export interface AuditFilters {
  action: string
  outcome: string
  instanceId: string
  workspaceId: string
  requestId: string
}

interface AuditFilterBarProps {
  filters: AuditFilters
  instances: InstanceSummary[]
  instancesLoading: boolean
  instancesError: string | null
  hasActiveFilters: boolean
  onSelectChange: (key: 'action' | 'outcome' | 'instanceId', value: string) => void
  onTextChange: (key: 'workspaceId' | 'requestId', value: string) => void
  onApply: () => void
  onClear: () => void
}

export function AuditFilterBar({
  filters,
  instances,
  instancesLoading,
  instancesError,
  hasActiveFilters,
  onSelectChange,
  onTextChange,
  onApply,
  onClear,
}: AuditFilterBarProps) {
  const canSelectInstance = instances.length > 0
  const instanceOptionMissing =
    canSelectInstance &&
    filters.instanceId !== '' &&
    !instances.some((instance) => instance.id === filters.instanceId)

  return (
    <form
      className="audit-filter-form"
      aria-label="筛选审计记录"
      onSubmit={(event) => {
        event.preventDefault()
        onApply()
      }}
    >
      <div className="audit-field">
        <label htmlFor="audit-filter-action">操作类型</label>
        <select
          id="audit-filter-action"
          value={filters.action}
          onChange={(event) => onSelectChange('action', event.target.value)}
        >
          <option value="">全部操作</option>
          {AUDIT_ACTION_OPTIONS.map((option) => (
            <option key={option.value} value={option.value}>
              {option.label}
            </option>
          ))}
        </select>
      </div>

      <div className="audit-field">
        <label htmlFor="audit-filter-outcome">结果状态</label>
        <select
          id="audit-filter-outcome"
          value={filters.outcome}
          onChange={(event) => onSelectChange('outcome', event.target.value)}
        >
          <option value="">全部状态</option>
          {AUDIT_OUTCOME_OPTIONS.map((option) => (
            <option key={option.value} value={option.value}>
              {option.label}
            </option>
          ))}
        </select>
      </div>

      <div className="audit-field">
        <label htmlFor="audit-filter-instance">实例</label>
        {canSelectInstance ? (
          <select
            id="audit-filter-instance"
            value={filters.instanceId}
            onChange={(event) => onSelectChange('instanceId', event.target.value)}
          >
            <option value="">全部实例</option>
            {instanceOptionMissing ? (
              <option value={filters.instanceId}>{filters.instanceId}</option>
            ) : null}
            {instances.map((instance) => {
              const name = instance.name?.trim() || instance.id
              const label = name === instance.id ? instance.id : `${name} · ${instance.id}`
              return (
                <option key={instance.id} value={instance.id}>
                  {label}
                </option>
              )
            })}
          </select>
        ) : (
          <input
            id="audit-filter-instance"
            type="text"
            value={filters.instanceId}
            onChange={(event) => onSelectChange('instanceId', event.target.value)}
            placeholder={instancesLoading ? '实例列表加载中…' : '实例 ID（精确匹配）'}
            autoComplete="off"
            spellCheck={false}
          />
        )}
        {!canSelectInstance && !instancesLoading ? (
          <span className="audit-field-hint">
            {instancesError ? '实例列表加载失败，可直接输入实例 ID 精确匹配' : '暂无可选实例，可直接输入实例 ID 精确匹配'}
          </span>
        ) : null}
      </div>

      <div className="audit-field">
        <label htmlFor="audit-filter-workspace">工作区 ID</label>
        <input
          id="audit-filter-workspace"
          type="text"
          value={filters.workspaceId}
          onChange={(event) => onTextChange('workspaceId', event.target.value)}
          placeholder="精确匹配 workspace_id"
          autoComplete="off"
          spellCheck={false}
        />
      </div>

      <div className="audit-field">
        <label htmlFor="audit-filter-request">请求 ID</label>
        <input
          id="audit-filter-request"
          type="text"
          value={filters.requestId}
          onChange={(event) => onTextChange('requestId', event.target.value)}
          placeholder="精确匹配 request_id"
          autoComplete="off"
          spellCheck={false}
        />
      </div>

      <div className="audit-filter-actions">
        <button type="submit" className="btn btn-primary">
          查询
        </button>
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
