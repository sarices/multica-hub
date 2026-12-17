import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { PageHeader } from '../layout/PageHeader'
import { RefreshIndicator } from '../components/RefreshIndicator'
import { EmptyState, ErrorState } from '../components/States'
import { StatusBadge } from '../components/StatusBadge'
import { AlertIcon, AutopilotIcon, RefreshIcon } from '../components/icons'
import { DEFAULT_REFRESH_SECONDS, useAutoRefresh } from '../hooks/useAutoRefresh'
import { ApiError } from '../lib/api'
import { formatDateTime, formatNumber } from '../lib/format'
import {
  fetchAutopilotRunCounts,
  fetchAutopilotRuns,
  type AutopilotRunCounts,
  type AutopilotRunsResponse,
} from '../features/autopilot/api'
import {
  autopilotRunStatusMeta,
  filterCount,
  formatRunTimestamp,
  visibleStatusFilters,
} from '../features/autopilot/format'
import { AutopilotRunsTable } from '../features/autopilot/AutopilotRunsTable'
import { AutopilotExportPanel } from '../features/autopilot/AutopilotExportPanel'
import { RunPagination } from '../features/autopilot/Pagination'
import { ManagementErrorAlert } from '../features/management/ManagementErrorAlert'
import {
  ManagementNoticeBanner,
  type ManagementNotice,
} from '../features/management/ManagementNoticeBanner'
import { TargetSummary } from '../features/management/TargetSummary'
import {
  createIdempotencyKey,
  fetchAllAutopilots,
  triggerAutopilot,
  type AutopilotDefinition,
  type TriggeredAutopilotRun,
} from '../features/management/api'
import { describeManagementError } from '../features/management/errors'
import {
  autopilotStatusMeta,
  isAutopilotActive,
} from '../features/management/model'
import { waitForNewRun } from '../features/management/refresh'
import '../features/autopilot/autopilot.css'
import '../features/management/management.css'

const DEFAULT_PAGE_SIZE = 20

interface RunsResult {
  queryKey: string
  response: AutopilotRunsResponse
}

class AutopilotQueryError extends ApiError {
  readonly queryKey: string

  constructor(error: ApiError, queryKey: string) {
    super(error.message, error.status, error.code, {
      fields: error.fields,
      requestId: error.requestId,
      retryAfterSeconds: error.retryAfterSeconds,
    })
    this.name = 'AutopilotQueryError'
    this.queryKey = queryKey
  }
}

function buildQueryKey(status: string, page: number, pageSize: number): string {
  return `${status}:${page}:${pageSize}`
}

function toApiError(error: unknown): ApiError {
  if (error instanceof ApiError) {
    return error
  }
  if (error instanceof Error && error.message) {
    return new ApiError(error.message, 0, 'unknown_error')
  }
  return new ApiError('请求失败，请稍后重试', 0, 'unknown_error')
}

interface TriggerResult {
  autopilot: AutopilotDefinition
  run: TriggeredAutopilotRun | null
  requestId: string
  idempotencyKey: string
  resultNote: string
}

interface TriggerError {
  autopilot: AutopilotDefinition
  error: ApiError
}

interface AutopilotDefinitionData {
  refreshed_at?: string
  autopilots: AutopilotDefinition[]
  total: number
}

interface AutopilotPageProps {
  demoMode?: boolean
}

export function AutopilotPage({ demoMode = false }: AutopilotPageProps) {
  const [status, setStatus] = useState('all')
  const [page, setPage] = useState(1)
  const [pageSize, setPageSize] = useState(DEFAULT_PAGE_SIZE)
  const [triggeringKey, setTriggeringKey] = useState<string | null>(null)
  const [triggerResult, setTriggerResult] = useState<TriggerResult | null>(null)
  const [triggerError, setTriggerError] = useState<TriggerError | null>(null)
  const [triggerNotice, setTriggerNotice] = useState<ManagementNotice | null>(null)
  const triggeringRef = useRef(false)
  const triggerControllerRef = useRef<AbortController | null>(null)

  const queryKey = buildQueryKey(status, page, pageSize)

  const fetcher = useCallback(
    async (signal: AbortSignal): Promise<RunsResult> => {
      const key = buildQueryKey(status, page, pageSize)
      try {
        const response = await fetchAutopilotRuns(
          {
            status: status === 'all' ? undefined : status,
            limit: pageSize,
            offset: (page - 1) * pageSize,
          },
          signal,
        )
        return { queryKey: key, response }
      } catch (error) {
        if (signal.aborted) {
          throw error
        }
        throw new AutopilotQueryError(toApiError(error), key)
      }
    },
    [status, page, pageSize],
  )

  const { data, error, isLoading, isRefreshing, lastUpdatedAt, refresh } = useAutoRefresh(fetcher, {
    intervalSeconds: DEFAULT_REFRESH_SECONDS,
  })

  const countsFetcher = useCallback(
    (signal: AbortSignal) => fetchAutopilotRunCounts(signal),
    [],
  )
  const {
    data: countsData,
    isRefreshing: isCountsRefreshing,
    refresh: refreshCounts,
  } = useAutoRefresh(countsFetcher, { intervalSeconds: DEFAULT_REFRESH_SECONDS })

  const autopilotsFetcher = useCallback(
    (signal: AbortSignal): Promise<AutopilotDefinitionData> =>
      fetchAllAutopilots(undefined, signal),
    [],
  )
  const {
    data: autopilotsData,
    error: autopilotsError,
    isLoading: isAutopilotsLoading,
    isRefreshing: isAutopilotsRefreshing,
    refresh: refreshAutopilots,
  } = useAutoRefresh<AutopilotDefinitionData>(autopilotsFetcher, {
    intervalSeconds: DEFAULT_REFRESH_SECONDS,
  })

  useEffect(() => {
    return () => {
      triggerControllerRef.current?.abort()
    }
  }, [])

  const currentResult = data?.queryKey === queryKey ? data : null
  const response = currentResult?.response ?? null
  const errorForCurrentQuery =
    error === null
      ? null
      : error instanceof AutopilotQueryError
        ? error.queryKey === queryKey
          ? error
          : null
        : error

  useEffect(() => {
    if (data?.queryKey === queryKey) {
      return
    }
    if (isLoading || isRefreshing) {
      return
    }
    if (errorForCurrentQuery) {
      return
    }
    refresh()
  }, [data, errorForCurrentQuery, isLoading, isRefreshing, queryKey, refresh])

  useEffect(() => {
    if (!response) {
      return
    }
    if (response.total > 0 && response.runs.length === 0 && page > 1) {
      setPage(Math.max(1, Math.ceil(response.total / pageSize)))
    }
  }, [response, page, pageSize])

  const counts: AutopilotRunCounts | null = countsData
  const statusFilters = useMemo(() => visibleStatusFilters(status, counts), [status, counts])
  const activeFilterLabel =
    statusFilters.find((option) => option.value === status)?.label ??
    (status === 'all' ? '全部' : status)

  const initialFailure = errorForCurrentQuery !== null && data === null
  const backgroundFailure = errorForCurrentQuery !== null && response !== null
  const switchFailure = errorForCurrentQuery !== null && data !== null && response === null

  const handleStatusChange = useCallback((next: string) => {
    setStatus(next)
    setPage(1)
  }, [])

  const handlePageSizeChange = useCallback((next: number) => {
    setPageSize(next)
    setPage(1)
  }, [])

  const handleManualRefresh = useCallback(() => {
    refresh()
    refreshCounts()
    refreshAutopilots()
  }, [refresh, refreshAutopilots, refreshCounts])

  const handleTrigger = useCallback(
    async (autopilot: AutopilotDefinition) => {
      if (triggeringRef.current) {
        return
      }
      if (
        triggerError &&
        describeManagementError(triggerError.error).isUnknownOutcome
      ) {
        return
      }
      triggeringRef.current = true
      const key = `${autopilot.instance_id}:${autopilot.id}`
      setTriggeringKey(key)
      setTriggerError(null)
      setTriggerResult(null)
      setTriggerNotice(null)
      const idempotencyKey = createIdempotencyKey()
      try {
        const response = await triggerAutopilot({
          instanceId: autopilot.instance_id,
          workspaceId: autopilot.workspace_id,
          autopilotId: autopilot.id,
          idempotencyKey,
        })
        triggerControllerRef.current?.abort()
        const controller = new AbortController()
        triggerControllerRef.current = controller
        const run = response.run ?? null
        const resolvedKey = response.idempotency_key || idempotencyKey
        setTriggerResult({
          autopilot,
          run,
          requestId: response.request_id || '',
          idempotencyKey: resolvedKey,
          resultNote: run?.id
            ? '已收到触发响应，正在等待运行记录快照刷新并重新拉取列表…'
            : '后端返回成功，但响应中缺少 run 详情，请点击「立即刷新」确认运行记录。',
        })
        triggeringRef.current = false
        setTriggeringKey(null)

        if (run?.id) {
          const recorded = await waitForNewRun(run.id, controller.signal)
          if (controller.signal.aborted) {
            return
          }
          const note = recorded
            ? '运行记录快照已刷新，列表已重新拉取。'
            : '已返回 run，但运行记录快照尚未反映最新状态，可稍后点击「立即刷新」。'
          setTriggerResult((current) =>
            current && current.idempotencyKey === resolvedKey
              ? { ...current, resultNote: note }
              : current,
          )
        }
        refresh()
        refreshCounts()
        refreshAutopilots()
      } catch (caught) {
        setTriggerError({ autopilot, error: toApiError(caught) })
      } finally {
        triggeringRef.current = false
        setTriggeringKey(null)
      }
    },
    [refresh, refreshAutopilots, refreshCounts, triggerError],
  )

  const handleTriggerRefreshConfirm = useCallback(() => {
    setTriggerError(null)
    refresh()
    refreshCounts()
    refreshAutopilots()
    setTriggerNotice({
      tone: 'warning',
      title: '已刷新运行记录',
      message: '请确认目标 Autopilot 是否已生成新的 run，再决定是否重新触发；前端不会自动重试。',
    })
  }, [refresh, refreshAutopilots, refreshCounts])

  const total = response?.total ?? 0
  const totalPages = Math.max(1, Math.ceil(total / pageSize))

  return (
    <>
      <PageHeader
        eyebrow="MULTICA HUB / 控制台"
        title="Autopilot"
        subtitle="查看 Autopilot 定义与运行记录，并可立即触发一次新的运行。"
        actions={
          <RefreshIndicator
            intervalSeconds={DEFAULT_REFRESH_SECONDS}
            lastUpdatedAt={lastUpdatedAt}
            isRefreshing={isRefreshing || isCountsRefreshing || isAutopilotsRefreshing}
            isLoading={isLoading || isAutopilotsLoading}
            hasData={response !== null && autopilotsData !== null}
            hasError={errorForCurrentQuery !== null || autopilotsError !== null}
            onRefresh={handleManualRefresh}
          />
        }
      />

      {demoMode ? (
        <div className="notice-banner mgmt-demo-banner" role="status">
          <AlertIcon width="16" height="16" />
          <span>
            <strong>Demo 模式：</strong>当前 Hub 运行在 Demo 模式，Autopilot 触发接口会返回 403{' '}
            <code>management_disabled_in_demo_mode</code>。下方触发按钮已禁用，请关闭 Demo
            模式并登录后再操作。
          </span>
        </div>
      ) : null}

      {triggerNotice ? (
        <ManagementNoticeBanner notice={triggerNotice} onDismiss={() => setTriggerNotice(null)} />
      ) : null}

      {backgroundFailure ? (
        <div className="inline-alert" role="alert">
          <AlertIcon width="16" height="16" />
          <span>自动刷新失败：{errorForCurrentQuery.message}，当前展示的是上次成功获取的数据。</span>
          <button type="button" className="btn btn-small" onClick={handleManualRefresh}>
            <RefreshIcon width="14" height="14" />
            重试
          </button>
        </div>
      ) : null}

      <AutopilotsTriggerCard
        demoMode={demoMode}
        data={autopilotsData}
        error={autopilotsError}
        isLoading={isAutopilotsLoading}
        isRefreshing={isAutopilotsRefreshing}
        triggeringKey={triggeringKey}
        triggerResult={triggerResult}
        triggerError={triggerError}
        onTrigger={handleTrigger}
        onRefresh={refreshAutopilots}
        onRefreshConfirm={handleTriggerRefreshConfirm}
        onDismissResult={() => setTriggerResult(null)}
      />

      {initialFailure ? (
        <ErrorState
          title="Autopilot 运行记录加载失败"
          message={errorForCurrentQuery.message}
          onRetry={handleManualRefresh}
        />
      ) : (
        <section className="card runs-card" aria-labelledby="runs-title">
          <div className="card-head">
            <div>
              <h2 id="runs-title">运行记录</h2>
              <p className="card-subtitle">按开始时间倒序 · 数据来自 M1-5 只读查询接口</p>
            </div>
            <span className="card-chip">只读视图</span>
          </div>

          <div className="run-filter-bar" role="group" aria-label="按状态筛选运行记录">
            {statusFilters.map((option) => {
              const active = status === option.value
              const count = filterCount(counts, option.value)
              return (
                <button
                  key={option.value}
                  type="button"
                  className={`run-filter-pill${active ? ' is-active' : ''}`}
                  aria-pressed={active}
                  onClick={() => handleStatusChange(option.value)}
                >
                  <span>{option.label}</span>
                  {count !== undefined ? (
                    <span className="run-filter-count">{formatNumber(count)}</span>
                  ) : null}
                </button>
              )
            })}
          </div>

          <AutopilotExportPanel
            autopilots={autopilotsData?.autopilots ?? []}
            autopilotsLoading={isAutopilotsLoading}
            autopilotsError={autopilotsError}
            statusFilter={status}
            statusLabel={activeFilterLabel}
          />

          {response ? (
            <>
              {response.runs.length === 0 ? (
                <EmptyState
                  title={
                    status === 'all'
                      ? '暂无 Autopilot 运行记录'
                      : `暂无「${activeFilterLabel}」状态的运行记录`
                  }
                  description={
                    status === 'all'
                      ? '已接入的实例尚未产生 Autopilot 运行，或尚未完成首次轮询。'
                      : '可以切换其他状态筛选，或查看全部运行记录。'
                  }
                  icon={<AutopilotIcon width="22" height="22" />}
                />
              ) : (
                <AutopilotRunsTable runs={response.runs} />
              )}

              <div className="run-card-foot">
                <span className="run-total" aria-live="polite">
                  共 {formatNumber(total)} 条记录
                  {total > 0 ? ` · 第 ${Math.min(page, totalPages)} / ${totalPages} 页` : ''}
                </span>
                <RunPagination
                  page={page}
                  pageSize={pageSize}
                  total={total}
                  onPageChange={setPage}
                  onPageSizeChange={handlePageSizeChange}
                />
              </div>
            </>
          ) : switchFailure ? (
            <div className="runs-inline-state">
              <ErrorState
                title="Autopilot 运行记录加载失败"
                message={errorForCurrentQuery.message}
                onRetry={handleManualRefresh}
              />
            </div>
          ) : (
            <RunsTableSkeleton />
          )}

          <p className="run-note">
            字段说明：耗时在运行完成后由接口返回，运行中或缺少完成时间的记录显示占位；失败原因为空时展示占位，不补造数据。上方「立即运行」为 M3
            受控写操作：需登录、携带唯一 Idempotency-Key，并写入 Hub 审计日志。
          </p>
        </section>
      )}
    </>
  )
}

function AutopilotsTriggerCard({
  demoMode,
  data,
  error,
  isLoading,
  isRefreshing,
  triggeringKey,
  triggerResult,
  triggerError,
  onTrigger,
  onRefresh,
  onRefreshConfirm,
  onDismissResult,
}: {
  demoMode: boolean
  data: AutopilotDefinitionData | null
  error: ApiError | null
  isLoading: boolean
  isRefreshing: boolean
  triggeringKey: string | null
  triggerResult: TriggerResult | null
  triggerError: TriggerError | null
  onTrigger: (autopilot: AutopilotDefinition) => void
  onRefresh: () => void
  onRefreshConfirm: () => void
  onDismissResult: () => void
}) {
  const autopilots = data?.autopilots ?? []
  const anyTriggering = triggeringKey !== null
  const unknownOutcomeKey =
    triggerError && describeManagementError(triggerError.error).isUnknownOutcome
      ? `${triggerError.autopilot.instance_id}:${triggerError.autopilot.id}`
      : null

  return (
    <section className="card mgmt-autopilots-card" aria-labelledby="autopilot-defs-title">
      <div className="card-head">
        <div>
          <h2 id="autopilot-defs-title">Autopilot 列表</h2>
          <p className="card-subtitle">
            {data
              ? `共 ${formatNumber(data.total)} 个 Autopilot · 仅 active 状态可立即运行`
              : '选择一个 Autopilot 立即派发一次新的运行。'}
          </p>
        </div>
        <span className="card-chip">M3 触发</span>
      </div>

      {error && data ? (
        <div className="inline-alert mgmt-inline-alert" role="alert">
          <AlertIcon width="16" height="16" />
          <span>Autopilot 列表刷新失败：{error.message}，当前展示的是上次成功获取的数据。</span>
          <button type="button" className="btn btn-small" onClick={onRefresh}>
            <RefreshIcon width="14" height="14" />
            重试
          </button>
        </div>
      ) : null}

      {triggerError ? (
        <div className="mgmt-trigger-error">
          <ManagementErrorAlert error={triggerError.error} onRefresh={onRefreshConfirm} />
        </div>
      ) : null}

      {triggerResult ? (
        <TriggerResultPanel result={triggerResult} onDismiss={onDismissResult} />
      ) : null}

      {isLoading && !data ? (
        <AutopilotsSkeleton />
      ) : !data && error ? (
        <div className="runs-inline-state">
          <ErrorState
            title="Autopilot 列表加载失败"
            message={error.message}
            onRetry={onRefresh}
          />
        </div>
      ) : data && autopilots.length === 0 ? (
        <EmptyState
          title="暂无可触发的 Autopilot"
          description="已接入实例尚未同步到 Autopilot 定义，或当前实例下没有 Autopilot。"
          icon={<AutopilotIcon width="22" height="22" />}
        />
      ) : data ? (
        <>
          <div className="table-scroll">
            <table className="data-table mgmt-table mgmt-autopilots-table">
              <thead>
                <tr>
                  <th scope="col">Autopilot</th>
                  <th scope="col">所属实例 / 工作区</th>
                  <th scope="col">状态</th>
                  <th scope="col">最近运行</th>
                  <th scope="col">操作</th>
                </tr>
              </thead>
              <tbody>
                {autopilots.map((autopilot) => (
                  <AutopilotRow
                    key={`${autopilot.instance_id}:${autopilot.id}`}
                    autopilot={autopilot}
                    demoMode={demoMode}
                    triggeringKey={triggeringKey}
                    anyTriggering={anyTriggering}
                    unknownOutcomeKey={unknownOutcomeKey}
                    onTrigger={onTrigger}
                  />
                ))}
              </tbody>
            </table>
          </div>
          {isRefreshing ? <p className="mgmt-inline-note">正在刷新 Autopilot 列表…</p> : null}
        </>
      ) : null}

      <p className="run-note">
        点击「立即运行」会调用 M3 触发接口并携带唯一 <code>Idempotency-Key</code>；请求进行中按钮会被禁用，避免重复点击产生重复
        run。超时或结果未知时不会自动重试，请先刷新运行记录确认结果。
      </p>
    </section>
  )
}

function AutopilotRow({
  autopilot,
  demoMode,
  triggeringKey,
  anyTriggering,
  unknownOutcomeKey,
  onTrigger,
}: {
  autopilot: AutopilotDefinition
  demoMode: boolean
  triggeringKey: string | null
  anyTriggering: boolean
  unknownOutcomeKey: string | null
  onTrigger: (autopilot: AutopilotDefinition) => void
}) {
  const rowKey = `${autopilot.instance_id}:${autopilot.id}`
  const isTriggering = triggeringKey === rowKey
  const lockedByUnknown = unknownOutcomeKey === rowKey
  const blockedByOtherUnknown = unknownOutcomeKey !== null && !lockedByUnknown
  const active = isAutopilotActive(autopilot)
  const statusMeta = autopilotStatusMeta(autopilot.status)
  const latestStatus = autopilot.latest_run_status || autopilot.last_run_status
  const latestAt = autopilot.latest_run_at || autopilot.last_run_at
  const latestMeta = latestStatus ? autopilotRunStatusMeta(latestStatus) : null
  const title = autopilot.title?.trim() || autopilot.id
  const disabled = !active || anyTriggering || demoMode || unknownOutcomeKey !== null
  const disabledReason = demoMode
    ? 'Demo 模式不开放管理写操作'
    : lockedByUnknown
      ? '上次触发结果未知，请先点击上方「刷新确认」再决定是否重试'
      : blockedByOtherUnknown
        ? '存在结果未知的触发请求，请先点击上方「刷新确认」'
        : !active
          ? `仅 active 状态的 Autopilot 可立即运行（当前：${autopilot.status || '未知'}）`
          : anyTriggering && !isTriggering
            ? '已有触发请求正在执行，请稍候'
            : undefined

  return (
    <tr>
      <td>
        <div className="mgmt-autopilot-cell">
          <span className="mgmt-entity-name" title={title}>
            {title}
          </span>
          <code className="mgmt-entity-id" title={autopilot.id}>
            {autopilot.id}
          </code>
        </div>
      </td>
      <td>
        <div className="mgmt-autopilot-cell">
          <span className="mgmt-instance-name" title={autopilot.instance_id}>
            {autopilot.instance_name?.trim() || autopilot.instance_id}
          </span>
          <span className="mgmt-member-sub" title={autopilot.workspace_id}>
            {autopilot.workspace_name?.trim() || autopilot.workspace_id}
          </span>
        </div>
      </td>
      <td>
        <div className="mgmt-role-cell">
          <StatusBadge label={statusMeta.label} tone={statusMeta.tone} dot />
          {autopilot.pause_reason ? (
            <span className="mgmt-role-hint" title={autopilot.pause_reason}>
              {autopilot.pause_reason}
            </span>
          ) : null}
        </div>
      </td>
      <td>
        {latestMeta ? (
          <div className="mgmt-latest-run">
            <StatusBadge label={latestMeta.label} tone={latestMeta.tone} dot />
            <span className="time-cell">{formatRunTimestamp(latestAt)}</span>
          </div>
        ) : (
          <span className="cell-placeholder">暂无运行</span>
        )}
      </td>
      <td>
        <button
          type="button"
          className="btn btn-primary btn-small"
          onClick={() => onTrigger(autopilot)}
          disabled={disabled}
          title={disabledReason ?? '立即触发一次新的运行（带唯一 Idempotency-Key）'}
        >
          {lockedByUnknown ? '待刷新确认' : isTriggering ? '正在触发…' : '立即运行'}
        </button>
      </td>
    </tr>
  )
}

function TriggerResultPanel({
  result,
  onDismiss,
}: {
  result: TriggerResult
  onDismiss: () => void
}) {
  const run = result.run
  const statusMeta = run ? autopilotRunStatusMeta(run.status) : null
  const reasonCode = run?.reason_code?.trim() ?? ''
  const failureReason = run?.failure_reason?.trim() ?? ''
  const title = result.autopilot.title?.trim() || result.autopilot.id

  return (
    <div className="mgmt-trigger-result" role="status" aria-live="polite">
      <div className="mgmt-trigger-result-head">
        <div>
          <p className="mgmt-trigger-result-eyebrow">触发成功 · 最近一次触发结果</p>
          <h3>{title}</h3>
        </div>
        <button type="button" className="btn btn-secondary btn-small" onClick={onDismiss}>
          关闭
        </button>
      </div>

      <div className="mgmt-trigger-statusline">
        <span className="mgmt-trigger-label">run 状态</span>
        {statusMeta ? (
          <StatusBadge label={statusMeta.label} tone={statusMeta.tone} dot />
        ) : (
          <span className="cell-placeholder">响应未包含 run 状态</span>
        )}
        {reasonCode ? (
          <span className="mgmt-reason-chip">
            reason_code: <code>{reasonCode}</code>
          </span>
        ) : null}
      </div>

      <TargetSummary
        fields={[
          { label: 'run ID', value: run?.id || '—', mono: true },
          { label: '触发方式', value: run?.source || '—' },
          {
            label: 'run 创建时间',
            value: formatDateTime(run?.triggered_at || run?.created_at),
          },
          { label: 'request_id', value: result.requestId || '—', mono: true },
          {
            label: 'Idempotency-Key',
            value: result.idempotencyKey,
            mono: true,
            wide: true,
          },
        ]}
      />

      {reasonCode ? (
        <p className="mgmt-trigger-note">
          {reasonCode.toLowerCase() === 'quota_exceeded'
            ? '上游返回 reason_code=quota_exceeded：当前配额已用尽，本次运行未实际执行；请等待配额重置后再试。'
            : `上游返回 reason_code=${reasonCode}，请结合 run 状态确认结果。`}
        </p>
      ) : null}

      {failureReason ? (
        <p className="mgmt-trigger-note mgmt-trigger-note-danger">
          <span>failure_reason：</span>
          {failureReason}
        </p>
      ) : null}

      <p className="mgmt-trigger-verification">{result.resultNote}</p>
    </div>
  )
}

function AutopilotsSkeleton() {
  return (
    <div className="mgmt-autopilots-skeleton" role="status" aria-live="polite">
      <span className="skeleton skeleton-line skeleton-line-full" />
      <span className="skeleton skeleton-line skeleton-line-full" />
      <span className="skeleton skeleton-line skeleton-line-full" />
      <p className="skeleton-caption">正在加载 Autopilot 列表…</p>
    </div>
  )
}

function RunsTableSkeleton() {
  return (
    <div className="runs-table-skeleton" role="status" aria-live="polite">
      <div className="runs-skeleton-scroll">
        <div className="run-skeleton-row run-skeleton-head" aria-hidden="true">
          <span>运行 ID</span>
          <span>Autopilot 名称</span>
          <span>触发方式</span>
          <span>状态</span>
          <span>开始时间</span>
          <span>耗时</span>
          <span>失败原因</span>
        </div>
        {[0, 1, 2, 3, 4].map((row) => (
          <div className="run-skeleton-row" key={row} aria-hidden="true">
            {[0, 1, 2, 3, 4, 5, 6].map((column) => (
              <span className="skeleton skeleton-line" key={column} />
            ))}
          </div>
        ))}
      </div>
      <p className="skeleton-caption">正在加载 Autopilot 运行记录…</p>
    </div>
  )
}
