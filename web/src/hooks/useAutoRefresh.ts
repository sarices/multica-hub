import { useCallback, useEffect, useRef, useState } from 'react'
import { ApiError } from '../lib/api'

export const DEFAULT_REFRESH_SECONDS = 60

export interface AutoRefreshOptions<T> {
  intervalSeconds?: number
  resolveIntervalSeconds?: (data: T) => number
}

export interface AutoRefreshResult<T> {
  data: T | null
  error: ApiError | null
  isLoading: boolean
  isRefreshing: boolean
  lastUpdatedAt: number | null
  intervalSeconds: number
  refresh: () => void
}

interface AutoRefreshState<T> {
  data: T | null
  error: ApiError | null
  isLoading: boolean
  isRefreshing: boolean
  lastUpdatedAt: number | null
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

/**
 * Fetches data immediately, then re-fetches every `intervalSeconds` after the
 * previous request settles. Overlapping requests are skipped, the timer is
 * cleared on unmount, and aborted requests never update state.
 */
export function useAutoRefresh<T>(
  fetcher: (signal: AbortSignal) => Promise<T>,
  options: AutoRefreshOptions<T> = {},
): AutoRefreshResult<T> {
  const intervalSeconds = Math.max(1, Math.floor(options.intervalSeconds ?? DEFAULT_REFRESH_SECONDS))

  const fetcherRef = useRef(fetcher)
  fetcherRef.current = fetcher
  const resolveIntervalRef = useRef(options.resolveIntervalSeconds)
  resolveIntervalRef.current = options.resolveIntervalSeconds
  const intervalRef = useRef(intervalSeconds)
  intervalRef.current = intervalSeconds

  const [state, setState] = useState<AutoRefreshState<T>>({
    data: null,
    error: null,
    isLoading: true,
    isRefreshing: false,
    lastUpdatedAt: null,
  })

  const requestRef = useRef<{ controller: AbortController } | null>(null)
  const timerRef = useRef<number | null>(null)
  const mountedRef = useRef(false)
  const runRef = useRef<() => void>(() => {})

  const clearTimer = useCallback(() => {
    if (timerRef.current !== null) {
      window.clearTimeout(timerRef.current)
      timerRef.current = null
    }
  }, [])

  const scheduleNext = useCallback(
    (seconds: number) => {
      clearTimer()
      if (!mountedRef.current) {
        return
      }
      timerRef.current = window.setTimeout(() => {
        timerRef.current = null
        runRef.current()
      }, Math.max(1, Math.floor(seconds)) * 1000)
    },
    [clearTimer],
  )

  const run = useCallback(
    async () => {
      if (!mountedRef.current) {
        return
      }
      if (requestRef.current) {
        const previous = requestRef.current
        requestRef.current = null
        previous.controller.abort()
      }
      clearTimer()

      const controller = new AbortController()
      requestRef.current = { controller }
      let nextInterval = intervalRef.current
      setState((prev) => ({
        ...prev,
        isLoading: prev.data === null,
        isRefreshing: prev.data !== null,
      }))

      try {
        const data = await fetcherRef.current(controller.signal)
        if (controller.signal.aborted || !mountedRef.current) {
          return
        }
        const resolved = resolveIntervalRef.current?.(data)
        if (resolved && resolved > 0) {
          nextInterval = resolved
        }
        setState({
          data,
          error: null,
          isLoading: false,
          isRefreshing: false,
          lastUpdatedAt: Date.now(),
        })
      } catch (error) {
        if (controller.signal.aborted || !mountedRef.current) {
          return
        }
        setState((prev) => ({
          ...prev,
          error: toApiError(error),
          isLoading: false,
          isRefreshing: false,
        }))
      } finally {
        if (requestRef.current?.controller === controller) {
          requestRef.current = null
        }
        if (!controller.signal.aborted && mountedRef.current) {
          scheduleNext(nextInterval)
        }
      }
    },
    [clearTimer, scheduleNext],
  )

  runRef.current = () => {
    void run()
  }

  useEffect(() => {
    mountedRef.current = true
    void run()
    return () => {
      mountedRef.current = false
      clearTimer()
      const current = requestRef.current
      requestRef.current = null
      current?.controller.abort()
    }
  }, [clearTimer, run])

  const refresh = useCallback(() => {
    void run()
  }, [run])

  return {
    data: state.data,
    error: state.error,
    isLoading: state.isLoading,
    isRefreshing: state.isRefreshing,
    lastUpdatedAt: state.lastUpdatedAt,
    intervalSeconds,
    refresh,
  }
}
