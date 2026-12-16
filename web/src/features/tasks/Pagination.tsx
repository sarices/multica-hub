import { ChevronLeftIcon, ChevronRightIcon } from '../../components/icons'
import { buildPageItems } from './taskFilters'

interface PaginationProps {
  page: number
  totalPages: number
  onPageChange: (page: number) => void
}

export function Pagination({ page, totalPages, onPageChange }: PaginationProps) {
  if (totalPages <= 0) {
    return null
  }

  const current = Math.min(Math.max(1, page), totalPages)
  const items = buildPageItems(current, totalPages)

  return (
    <nav className="pagination" aria-label="任务列表分页">
      <button
        type="button"
        className="page-btn page-btn-icon"
        aria-label="上一页"
        disabled={current <= 1}
        onClick={() => onPageChange(current - 1)}
      >
        <ChevronLeftIcon width="15" height="15" />
      </button>

      {items.map((item) =>
        typeof item === 'number' ? (
          <button
            key={item}
            type="button"
            className={`page-btn${item === current ? ' is-active' : ''}`}
            aria-label={`第 ${item} 页`}
            aria-current={item === current ? 'page' : undefined}
            onClick={() => {
              if (item !== current) {
                onPageChange(item)
              }
            }}
          >
            {item}
          </button>
        ) : (
          <span key={item} className="pagination-ellipsis" aria-hidden="true">
            …
          </span>
        ),
      )}

      <button
        type="button"
        className="page-btn page-btn-icon"
        aria-label="下一页"
        disabled={current >= totalPages}
        onClick={() => onPageChange(current + 1)}
      >
        <ChevronRightIcon width="15" height="15" />
      </button>
    </nav>
  )
}
