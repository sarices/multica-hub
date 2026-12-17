import { useCallback, useEffect, useRef } from 'react'
import { ApiError } from '../lib/api'
import { useAutoRefresh, type AutoRefreshOptions } from './useAutoRefresh'

class QueryKeyError extends ApiError {
  readonly queryKey: string

  constructor(error: ApiError, queryKey: string) {
    super(error.message, error.status, error.code, {
      fields: error.fields,
      requestId: error.requestId,
      retryAfterSeconds: error.retryAfterSeconds,
    })
    this.name = 'QueryKeyError'
    this.queryKey = queryKey
  }
}

interface KeyedResult<T> {
  queryKey: string
  response: T
}

export interface QueryAutoRefreshResult<T> {
  response: T | null
  error: ApiError | null
  isLoading: boolean
  isRefreshing: boolean
  lastUpdatedAt: number | null
  refresh: () => void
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
 * Wraps useAutoRefresh for queries whose parameters are encoded in a string
 * key. Responses and errors belonging to a previous key are hidden, and a new
 * request starts as soon as the key changes.
 */
export function useQueryAutoRefresh<T>(
  queryKey: string,
  fetcher: (signal: AbortSignal) => Promise<T>,
  options: Pick<AutoRefreshOptions<T>, 'intervalSeconds'> = {},
): QueryAutoRefreshResult<T> {
  const fetcherRef = useRef(fetcher)
  fetcherRef.current = fetcher
  const activeKeyRef = useRef(queryKey)

  const keyedFetcher = useCallback(
    async (signal: AbortSignal): Promise<KeyedResult<T>> => {
      const key = queryKey
      try {
        const response = await fetcherRef.current(signal)
        return { queryKey: key, response }
      } catch (error) {
        if (signal.aborted) {
          throw error
        }
        throw new QueryKeyError(toApiError(error), key)
      }
    },
    [queryKey],
  )

  const { data, error, isLoading, isRefreshing, lastUpdatedAt, refresh } = useAutoRefresh<
    KeyedResult<T>
  >(
    keyedFetcher,
    options,
  )

  const response = data?.queryKey === queryKey ? data.response : null
  const currentError =
    error === null
      ? null
      : error instanceof QueryKeyError
        ? error.queryKey === queryKey
          ? error
          : null
        : error

  useEffect(() => {
    if (activeKeyRef.current !== queryKey) {
      activeKeyRef.current = queryKey
      refresh()
      return
    }
    if (data?.queryKey === queryKey) {
      return
    }
    if (isLoading || isRefreshing) {
      return
    }
    if (currentError) {
      return
    }
    refresh()
  }, [data, currentError, isLoading, isRefreshing, queryKey, refresh])

  return {
    response,
    error: currentError,
    isLoading,
    isRefreshing,
    lastUpdatedAt,
    refresh,
  }
}
