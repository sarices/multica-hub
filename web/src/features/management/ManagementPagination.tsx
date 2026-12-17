import { buildManagementPageItems } from './model'

interface ManagementPaginationProps {
  page: number
  pageSize: number
  total: number
  label: string
  disabled?: boolean
  onPageChange: (page: number) => void
  onPageSizeChange: (pageSize: number) => void
}

const PAGE_SIZE_OPTIONS = [10, 20, 50]

export function ManagementPagination({
  page,
  pageSize,
  total,
  label,
  disabled = false,
  onPageChange,
  onPageSizeChange,
}: ManagementPaginationProps) {
  const totalPages = Math.max(1, Math.ceil(total / pageSize))
  const currentPage = Math.min(Math.max(1, page), totalPages)
  const items = buildManagementPageItems(currentPage, totalPages)

  return (
    <div className="mgmt-pagination">
      <label className="mgmt-page-size">
        每页
        <select
          value={pageSize}
          disabled={disabled}
          onChange={(event) => onPageSizeChange(Number(event.target.value))}
          aria-label="每页显示条数"
        >
          {PAGE_SIZE_OPTIONS.map((size) => (
            <option key={size} value={size}>
              {size} 条
            </option>
          ))}
        </select>
      </label>

      <nav className="mgmt-pager" aria-label={label}>
        <button
          type="button"
          className="pager-btn"
          onClick={() => onPageChange(currentPage - 1)}
          disabled={disabled || currentPage <= 1}
          aria-label="上一页"
        >
          ‹
        </button>
        {items.map((item, index) =>
          item === 'ellipsis' ? (
            <span key={`ellipsis-${index}`} className="pager-ellipsis" aria-hidden="true">
              …
            </span>
          ) : (
            <button
              key={item}
              type="button"
              className={`pager-btn${item === currentPage ? ' is-active' : ''}`}
              onClick={() => onPageChange(item)}
              disabled={disabled}
              aria-label={`第 ${item} 页`}
              aria-current={item === currentPage ? 'page' : undefined}
            >
              {item}
            </button>
          ),
        )}
        <button
          type="button"
          className="pager-btn"
          onClick={() => onPageChange(currentPage + 1)}
          disabled={disabled || currentPage >= totalPages}
          aria-label="下一页"
        >
          ›
        </button>
      </nav>
    </div>
  )
}
