import type { IssueFacets, IssuesQuery } from '../../lib/api'

export type TaskStatusFilter =
  | 'all'
  | 'todo'
  | 'in_progress'
  | 'in_review'
  | 'blocked'
  | 'done'
  | 'cancelled'

export interface TaskStatusOption {
  value: TaskStatusFilter
  label: string
  dotTone?: 'slate' | 'blue' | 'amber' | 'red' | 'green' | 'gray'
}

export const TASK_PAGE_SIZE = 10

const baseStatusOptions: TaskStatusOption[] = [
  { value: 'all', label: '全部' },
  { value: 'todo', label: '待办', dotTone: 'slate' },
  { value: 'in_progress', label: '进行中', dotTone: 'blue' },
  { value: 'in_review', label: '待评审', dotTone: 'amber' },
  { value: 'blocked', label: '阻塞', dotTone: 'red' },
  { value: 'done', label: '已完成', dotTone: 'green' },
]

export function buildStatusOptions(
  facets?: IssueFacets | null,
  active: TaskStatusFilter = 'all',
): TaskStatusOption[] {
  const options = [...baseStatusOptions]
  const cancelledCount = facets?.by_status?.cancelled ?? 0
  if (cancelledCount > 0 || active === 'cancelled') {
    options.push({ value: 'cancelled', label: '已取消', dotTone: 'gray' })
  }
  return options
}

export function statusFilterParam(status: TaskStatusFilter): string | undefined {
  return status === 'all' ? undefined : status
}

export interface TaskFilterSelection {
  status: TaskStatusFilter
  workspaceId: string
  agentId: string
}

export function buildTaskIssuesQuery(filters: TaskFilterSelection): IssuesQuery {
  const agentId = filters.agentId === 'all' ? undefined : filters.agentId
  return {
    status: statusFilterParam(filters.status),
    workspaceId: filters.workspaceId === 'all' ? undefined : filters.workspaceId,
    assigneeType: agentId ? 'agent' : undefined,
    assigneeId: agentId,
  }
}

export function hasActiveTaskFilters(filters: TaskFilterSelection): boolean {
  return filters.status !== 'all' || filters.workspaceId !== 'all' || filters.agentId !== 'all'
}

export function statusFilterCount(
  status: TaskStatusFilter,
  facets?: IssueFacets | null,
): number {
  const byStatus = facets?.by_status ?? {}
  if (status === 'all') {
    return Object.values(byStatus).reduce(
      (sum, value) => sum + (Number.isFinite(value) ? value : 0),
      0,
    )
  }
  return byStatus[status] ?? 0
}

export type PageItem = number | 'ellipsis-start' | 'ellipsis-end'

export function buildPageItems(currentPage: number, totalPages: number): PageItem[] {
  if (totalPages <= 0) {
    return []
  }
  if (totalPages <= 7) {
    return Array.from({ length: totalPages }, (_, index) => index + 1)
  }

  const current = Math.min(Math.max(1, currentPage), totalPages)
  const items: PageItem[] = [1]
  const start = current <= 3 ? 2 : Math.min(totalPages - 3, current - 1)
  const end = current >= totalPages - 2 ? totalPages - 1 : Math.max(4, current + 1)

  if (start > 2) {
    items.push('ellipsis-start')
  }
  for (let page = start; page <= end; page += 1) {
    items.push(page)
  }
  if (end < totalPages - 1) {
    items.push('ellipsis-end')
  }
  items.push(totalPages)
  return items
}
