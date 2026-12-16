import type { InstanceSummary } from '../../lib/api'
import {
  formatNumber,
  formatRelativeTime,
  instanceStatusMeta,
} from '../../lib/format'
import { StatusBadge } from '../../components/StatusBadge'
import { EmptyState } from '../../components/States'
import {
  AlertIcon,
  ArrowUpRightIcon,
  ChevronLeftIcon,
  ChevronRightIcon,
  InstancesIcon,
  SearchIcon,
} from '../../components/icons'
import {
  autopilotStatusMeta,
  buildPageItems,
  formatInstanceVersion,
  hasInstanceCounts,
  normalizeInstanceStatus,
  safeExternalUrl,
  syncTimeTitle,
} from './model'

interface InstancesTableProps {
  rows: InstanceSummary[]
  filteredTotal: number
  total: number
  query: string
  page: number
  totalPages: number
  onPageChange: (page: number) => void
  onClearSearch: () => void
}

export function InstancesTable({
  rows,
  filteredTotal,
  total,
  query,
  page,
  totalPages,
  onPageChange,
  onClearSearch,
}: InstancesTableProps) {
  const activeQuery = query.trim()

  return (
    <section className="card instances-card" aria-labelledby="instances-table-title">
      <div className="card-head">
        <div>
          <h2 id="instances-table-title">实例列表</h2>
          <p className="card-subtitle">
            {activeQuery
              ? `搜索「${activeQuery}」匹配 ${formatNumber(filteredTotal)} 个实例`
              : `共 ${formatNumber(total)} 个实例 · 按名称排序`}
          </p>
        </div>
        <span className="card-chip">只读视图</span>
      </div>

      {rows.length === 0 ? (
        activeQuery ? (
          <div className="instances-empty">
            <EmptyState
              title="没有匹配的实例"
              description={`未找到与「${activeQuery}」匹配的实例，请尝试其他名称或 API 地址。`}
              icon={<SearchIcon width="22" height="22" />}
              compact
            />
            <button type="button" className="btn btn-secondary btn-small" onClick={onClearSearch}>
              清除搜索
            </button>
          </div>
        ) : (
          <EmptyState
            title="暂无已接入实例"
            description="接入 Multica 实例并完成首次轮询后，这里会展示实例状态与统计数据。"
            icon={<InstancesIcon width="22" height="22" />}
          />
        )
      ) : (
        <>
          <div className="table-scroll">
            <table className="data-table instances-table">
              <thead>
                <tr>
                  <th scope="col">实例名称</th>
                  <th scope="col">API 地址</th>
                  <th scope="col">版本</th>
                  <th scope="col">工作区数</th>
                  <th scope="col">任务数</th>
                  <th scope="col">Autopilot 状态</th>
                  <th scope="col">状态</th>
                  <th scope="col">上次同步时间</th>
                </tr>
              </thead>
              <tbody>
                {rows.map((instance) => (
                  <InstanceRow
                    key={instance.id || `${instance.name}:${instance.api_url}`}
                    instance={instance}
                  />
                ))}
              </tbody>
            </table>
          </div>
          <div className="instances-table-foot">
            <span className="instances-count">
              {activeQuery
                ? `共 ${formatNumber(filteredTotal)} 个匹配实例 / 全部 ${formatNumber(total)} 个`
                : `共 ${formatNumber(total)} 个实例`}
            </span>
            <Pagination page={page} totalPages={totalPages} onPageChange={onPageChange} />
          </div>
        </>
      )}
    </section>
  )
}

function InstanceRow({ instance }: { instance: InstanceSummary }) {
  const statusKey = normalizeInstanceStatus(instance.status)
  const status = instanceStatusMeta(instance.status)
  const autopilot = autopilotStatusMeta(instance)
  const showCounts = hasInstanceCounts(instance)
  const apiText = instance.api_url?.trim() ?? ''
  const apiHref = safeExternalUrl(apiText)
  const versionText = instance.version?.trim() ?? ''
  const counts = instance.counts
  const syncText = instance.fetched_at
    ? formatRelativeTime(instance.fetched_at)
    : statusKey === 'pending'
      ? '尚未同步'
      : statusKey === 'error'
        ? '同步失败'
        : '—'
  const syncHasWarning = statusKey === 'error'
  const statusTitle = [instance.error, instance.version_error].filter(Boolean).join(' · ') || undefined
  const iconTone =
    statusKey === 'ok'
      ? 'ok'
      : statusKey === 'error'
        ? 'error'
        : statusKey === 'unsupported'
          ? 'warning'
          : 'pending'

  return (
    <tr>
      <td>
        <div className="instance-identity">
          <span
            className={`instance-identity-icon instance-identity-icon-${iconTone}`}
            aria-hidden="true"
          >
            <InstancesIcon width="17" height="17" />
          </span>
          <div className="instance-identity-copy">
            <span className="instance-identity-name" title={instance.name}>
              {instance.name?.trim() || '未命名实例'}
            </span>
            <span className="instance-identity-id" title={instance.id}>
              {instance.id || '—'}
            </span>
          </div>
        </div>
      </td>
      <td>
        {apiText ? (
          apiHref ? (
            <a
              className="instance-api-link"
              href={apiHref}
              target="_blank"
              rel="noreferrer noopener"
              title={`打开 ${apiText}`}
            >
              <span>{apiText}</span>
              <ArrowUpRightIcon width="14" height="14" />
            </a>
          ) : (
            <span className="instance-api-text" title={apiText}>
              {apiText}
            </span>
          )
        ) : (
          <span className="cell-placeholder">—</span>
        )}
      </td>
      <td>
        {versionText ? (
          <span
            className={`version-pill${instance.version_supported === false ? ' version-pill-warning' : ''}`}
            title={instance.version_error || undefined}
          >
            {formatInstanceVersion(versionText)}
          </span>
        ) : (
          <span className="cell-placeholder" title={instance.version_error || undefined}>
            —
          </span>
        )}
      </td>
      <td>
        {showCounts ? (
          <span className="count-cell">{formatNumber(counts?.workspaces ?? 0)}</span>
        ) : (
          <span className="cell-placeholder" title="尚未同步或版本不支持，暂无统计数据">
            —
          </span>
        )}
      </td>
      <td>
        {showCounts ? (
          <span className="count-cell">{formatNumber(counts?.issues ?? 0)}</span>
        ) : (
          <span className="cell-placeholder" title="尚未同步或版本不支持，暂无统计数据">
            —
          </span>
        )}
      </td>
      <td>
        <span className="autopilot-cell" title={autopilot.detail}>
          <StatusBadge label={autopilot.label} tone={autopilot.tone} dot />
        </span>
      </td>
      <td>
        <span className="status-cell" title={statusTitle}>
          <StatusBadge label={status.label} tone={status.tone} dot />
        </span>
      </td>
      <td>
        <span className="sync-cell" title={syncTimeTitle(instance)}>
          <span>{syncText}</span>
          {syncHasWarning ? (
            <AlertIcon width="14" height="14" className="sync-warning" aria-label="同步异常" />
          ) : null}
        </span>
      </td>
    </tr>
  )
}

function Pagination({
  page,
  totalPages,
  onPageChange,
}: {
  page: number
  totalPages: number
  onPageChange: (page: number) => void
}) {
  const safeTotal = Math.max(1, totalPages)
  const safePage = Math.min(Math.max(1, page), safeTotal)
  const items = buildPageItems(safePage, safeTotal)

  return (
    <nav className="pagination" aria-label="实例分页">
      <button
        type="button"
        className="page-btn page-btn-icon"
        onClick={() => onPageChange(safePage - 1)}
        disabled={safePage <= 1}
        aria-label="上一页"
      >
        <ChevronLeftIcon width="15" height="15" />
      </button>
      {items.map((item, index) =>
        item === 'ellipsis' ? (
          <span className="pagination-ellipsis" key={`ellipsis-${index}`} aria-hidden="true">
            …
          </span>
        ) : (
          <button
            key={item}
            type="button"
            className={`page-btn${item === safePage ? ' is-active' : ''}`}
            onClick={() => onPageChange(item)}
            aria-label={`第 ${item} 页`}
            aria-current={item === safePage ? 'page' : undefined}
          >
            {item}
          </button>
        ),
      )}
      <button
        type="button"
        className="page-btn page-btn-icon"
        onClick={() => onPageChange(safePage + 1)}
        disabled={safePage >= safeTotal}
        aria-label="下一页"
      >
        <ChevronRightIcon width="15" height="15" />
      </button>
    </nav>
  )
}
