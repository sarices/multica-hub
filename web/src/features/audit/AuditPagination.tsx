import { ChevronLeftIcon, ChevronRightIcon } from '../../components/icons'

interface AuditPaginationProps {
  page: number
  totalPages: number
  disabled?: boolean
  onPageChange: (page: number) => void
}

export function AuditPagination({
  page,
  totalPages,
  disabled = false,
  onPageChange,
}: AuditPaginationProps) {
  const safeTotalPages = Math.max(1, totalPages)
  const current = Math.min(Math.max(1, page), safeTotalPages)

  return (
    <nav className="pagination audit-pagination" aria-label="审计日志分页">
      <button
        type="button"
        className="page-btn page-btn-icon"
        aria-label="上一页"
        disabled={disabled || current <= 1}
        onClick={() => onPageChange(current - 1)}
      >
        <ChevronLeftIcon width="15" height="15" />
      </button>
      <span className="audit-page-indicator" aria-current="page">
        第 {current} / {safeTotalPages} 页
      </span>
      <button
        type="button"
        className="page-btn page-btn-icon"
        aria-label="下一页"
        disabled={disabled || current >= safeTotalPages}
        onClick={() => onPageChange(current + 1)}
      >
        <ChevronRightIcon width="15" height="15" />
      </button>
    </nav>
  )
}
