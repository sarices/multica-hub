import { EmptyState } from '../../components/States'
import { RuntimesIcon } from '../../components/icons'
import type { Runtime } from '../../lib/api'
import { formatNumber } from '../../lib/format'
import {
  ALL_RUNTIMES_STATUS,
  paginationItems,
  type RuntimePage,
  type RuntimeStatusOption,
} from './model'
import { RuntimeTable } from './RuntimeTable'
import {
  ChevronDownIcon,
  ChevronLeftIcon,
  ChevronRightIcon,
  FilterIcon,
  SearchIcon,
} from './icons'

interface RuntimeListCardProps {
  totalRuntimes: number
  page: RuntimePage<Runtime>
  statusOptions: RuntimeStatusOption[]
  search: string
  statusFilter: string
  onSearchChange: (value: string) => void
  onStatusChange: (value: string) => void
  onPageChange: (page: number) => void
  onClearFilters: () => void
}

export function RuntimeListCard({
  totalRuntimes,
  page,
  statusOptions,
  search,
  statusFilter,
  onSearchChange,
  onStatusChange,
  onPageChange,
  onClearFilters,
}: RuntimeListCardProps) {
  const hasFilters = search.trim() !== '' || statusFilter !== ALL_RUNTIMES_STATUS
  const pageNumbers = paginationItems(page.page, page.totalPages)

  return (
    <section className="card runtime-list-card" aria-labelledby="runtimes-list-title">
      <div className="card-head runtimes-card-head">
        <div>
          <h2 id="runtimes-list-title">运行时列表</h2>
          <p className="card-subtitle">按最后心跳更新排序</p>
        </div>
        <span className="card-chip">只读视图</span>
      </div>

      <div className="runtime-toolbar">
        <div className="search-field">
          <span className="search-field-icon" aria-hidden="true">
            <SearchIcon width="16" height="16" />
          </span>
          <input
            type="search"
            value={search}
            onChange={(event) => onSearchChange(event.target.value)}
            placeholder="搜索运行时、主机、智能体…"
            aria-label="搜索运行时"
            autoComplete="off"
          />
        </div>
        <div className="select-field">
          <span className="select-field-icon" aria-hidden="true">
            <FilterIcon width="15" height="15" />
          </span>
          <select
            value={statusFilter}
            onChange={(event) => onStatusChange(event.target.value)}
            aria-label="按状态筛选"
          >
            <option value={ALL_RUNTIMES_STATUS}>全部状态</option>
            {statusOptions.map((option) => (
              <option key={option.value} value={option.value}>
                {option.label}
              </option>
            ))}
          </select>
          <span className="select-field-chevron" aria-hidden="true">
            <ChevronDownIcon width="14" height="14" />
          </span>
        </div>
      </div>

      {totalRuntimes === 0 ? (
        <EmptyState
          title="暂无运行时"
          description="接入的实例还没有上报运行时，或尚未完成首次轮询。"
          icon={<RuntimesIcon width="22" height="22" />}
        />
      ) : page.total === 0 ? (
        <div className="runtime-empty">
          <EmptyState
            compact
            title="没有匹配的运行时"
            description="尝试调整搜索关键词或状态筛选。"
            icon={<SearchIcon width="20" height="20" />}
          />
          <button type="button" className="btn btn-secondary btn-small" onClick={onClearFilters}>
            清除筛选
          </button>
        </div>
      ) : (
        <RuntimeTable runtimes={page.items} />
      )}

      {totalRuntimes > 0 ? (
        <div className="runtime-list-foot">
          <span>
            共 {formatNumber(totalRuntimes)} 个运行时
            {hasFilters
              ? `，筛选后 ${formatNumber(page.total)} 个`
              : `，显示 ${formatNumber(page.items.length)} 个`}
          </span>
          {page.totalPages > 1 ? (
            <nav className="pager" aria-label="运行时分页">
              <button
                type="button"
                className="pager-btn"
                onClick={() => onPageChange(page.page - 1)}
                disabled={page.page <= 1}
                aria-label="上一页"
              >
                <ChevronLeftIcon width="15" height="15" />
              </button>
              {pageNumbers.map((item, index) =>
                item === 'ellipsis' ? (
                  <span className="pager-ellipsis" key={`ellipsis-${index}`} aria-hidden="true">
                    …
                  </span>
                ) : (
                  <button
                    key={item}
                    type="button"
                    className={`pager-btn${item === page.page ? ' is-active' : ''}`}
                    onClick={() => onPageChange(item)}
                    aria-label={`第 ${item} 页`}
                    aria-current={item === page.page ? 'page' : undefined}
                  >
                    {item}
                  </button>
                ),
              )}
              <button
                type="button"
                className="pager-btn"
                onClick={() => onPageChange(page.page + 1)}
                disabled={page.page >= page.totalPages}
                aria-label="下一页"
              >
                <ChevronRightIcon width="15" height="15" />
              </button>
            </nav>
          ) : null}
        </div>
      ) : null}
    </section>
  )
}
