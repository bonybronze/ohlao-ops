import { RequestInstanceContext } from "@/lib/instance-scope"
import { useContext, useCallback, useEffect, useRef, useState } from "react"
import { apiFetch, getToken } from "@/lib/api"
import { useRefreshTick } from "@/lib/refresh-context"
import * as RefreshCtx from "@/lib/refresh-context"
import type { OHLaoRateMonitorSnapshot } from "@/lib/api-types"


export interface QueryState<T> {
  data: T | null
  loading: boolean
  fetching: boolean
  error: string | null
  refetch: () => Promise<void>
  setData: (data: T) => void
}

function readSafeRefreshHook<T>(getter: () => (() => T) | undefined, fallback: T): () => T {
  try {
    const fn = getter()
    return typeof fn === "function" ? fn : () => fallback
  } catch {
    return () => fallback
  }
}

export type OHLaoRateMonitorSnapshotWithCache = OHLaoRateMonitorSnapshot & {
  cache_status?: string
  cache_token?: string
}

/**
 * 同一登录会话、同一 URL 的在途请求共享 Promise，手动和定时刷新也合并。
 *
 * 为什么需要：useDashboardSummary() 在 5 个组件里都被调用，没去重的话每次 mount /
 * refresh 都会发 5 个相同请求。开发环境叠加 StrictMode 翻倍后会更夸张。
 */
const inflight = new Map<string, Promise<unknown>>()

/** Cache 已完成的响应一小段时间，便于同一帧内挂载的多个组件共享结果（即使第一次的 Promise 已经 resolve）。 */
interface CacheEntry {
  data: unknown
  expiresAt: number
}
const cache = new Map<string, CacheEntry>()
const CACHE_TTL_MS = 800
const MAX_CACHE_ENTRIES = 32

/**
 * 会话级内存快照缓存：按登录态 + 主站 + URL 隔离，切页回来 0ms 立即展示上次数据再后台静默刷新，
 * 并且对比序列化签名，数据无变化时跳过 setState 避免整页与图表无意义重渲染。
 */
interface SnapshotEntry {
  data: unknown
  serialized: string | null
  at: number
}
const snapshotCache = new Map<string, SnapshotEntry>()
const MAX_SNAPSHOT_ENTRIES = 64
const ENABLE_SNAPSHOT_CACHE = !(typeof import.meta !== "undefined" && import.meta.env?.MODE === "test")

function safeSerialize(value: unknown): string | null {
  try {
    return JSON.stringify(value)
  } catch {
    return null
  }
}

function readSnapshot<T>(scope: string): SnapshotEntry | null {
  if (!ENABLE_SNAPSHOT_CACHE) return null
  const entry = snapshotCache.get(scope)
  if (!entry) return null
  // LRU 刷新位置
  snapshotCache.delete(scope)
  snapshotCache.set(scope, entry)
  return entry as SnapshotEntry & { data: T }
}

function writeSnapshot(scope: string, data: unknown, serialized?: string | null): SnapshotEntry {
  const entry: SnapshotEntry = {
    data,
    serialized: serialized !== undefined ? serialized : safeSerialize(data),
    at: Date.now(),
  }
  if (!ENABLE_SNAPSHOT_CACHE) return entry
  snapshotCache.delete(scope)
  snapshotCache.set(scope, entry)
  while (snapshotCache.size > MAX_SNAPSHOT_ENTRIES) {
    const oldestKey = snapshotCache.keys().next().value
    if (oldestKey == null) break
    snapshotCache.delete(oldestKey)
  }
  return entry
}

export function resetQuerySnapshotCache() {
  snapshotCache.clear()
  cache.clear()
  inflight.clear()
}

function pruneCache(now: number) {
  for (const [key, entry] of cache) {
    if (entry.expiresAt <= now) cache.delete(key)
  }
  while (cache.size >= MAX_CACHE_ENTRIES) {
    const oldestKey = cache.keys().next().value
    if (oldestKey == null) break
    cache.delete(oldestKey)
  }
}

function cacheKey(path: string, tick: number, bump: number) {
  return `${path}#${tick}#${bump}`
}

function fetchShared<T>(path: string, scope: string, key: string, instance: string | null, bypassInflight = false): Promise<T> {
  const now = Date.now()
  pruneCache(now)

  if (!bypassInflight) {
    const existing = inflight.get(scope) as Promise<T> | undefined
    if (existing) return existing

    const cached = cache.get(key)
    if (cached && cached.expiresAt > now) {
      return Promise.resolve(cached.data as T)
    }
  }

  const request = instance ? apiFetch<T>(path, { headers: { "X-OPS-Instance": instance } }) : apiFetch<T>(path)
  const p = request
    .then((d) => {
      cache.set(key, { data: d, expiresAt: Date.now() + CACHE_TTL_MS })
      return d
    })
    .finally(() => {
      // 仅删除当前 Promise 对应的在途记录，防止 bypassInflight 后旧请求清理掉新请求。
      if (inflight.get(scope) === p) {
        inflight.delete(scope)
      }
    })
  inflight.set(scope, p)
  return p
}

export interface UseApiOptions {
  watchRefresh?: boolean
  staleTimeMs?: number
}

/**
 * useApi 通用数据获取 hook（stale-while-revalidate）。
 * - 首次加载：loading = true，组件显示加载占位
 * - 后续刷新（refresh tick / refetch）：保留旧 data 继续展示，loading 不切回 true，后台静默拉新
 * - 同会话、同 URL 的在途读取共享一次请求；范围变化不显示上一范围的数据
 * - 配置 staleTimeMs 时，自动 globalTick 在过期窗口内不重发请求，手动 refetch 仍强制刷新
 */
export function useApi<T>(path: string | null, watchRefreshOrOptions: boolean | UseApiOptions = true): QueryState<T> {
  const watchRefresh = typeof watchRefreshOrOptions === "boolean" ? watchRefreshOrOptions : (watchRefreshOrOptions.watchRefresh ?? true)
  const staleTimeMs = typeof watchRefreshOrOptions === "boolean" ? 0 : (watchRefreshOrOptions.staleTimeMs ?? 0)
  const selected = useContext(RequestInstanceContext)
  const instance = path === "/owned-sites" || path === "/system/capabilities" || path === "/version" ? null : selected
  if (instance === "pending" || instance === "unavailable") path = null
  const scope = JSON.stringify([getToken(), instance, path])
  const initialSnapshot = path !== null ? readSnapshot<T>(scope) : null
  const [result, setResult] = useState<{ scope: string; value: T; serialized: string | null } | null>(() =>
    initialSnapshot ? { scope, value: initialSnapshot.data as T, serialized: initialSnapshot.serialized } : null,
  )
  const effectiveSnapshot = result?.scope === scope ? null : (path !== null ? readSnapshot<T>(scope) : null)
  const data = result?.scope === scope ? result.value : (effectiveSnapshot ? (effectiveSnapshot.data as T) : null)
  const [loading, setLoading] = useState<boolean>(path !== null && !initialSnapshot)
  const [fetching, setFetching] = useState<boolean>(false)
  const [error, setError] = useState<string | null>(null)
  const [bump, setBump] = useState(0)
  const refreshTick = useRefreshTick()
  const useManualTick = readSafeRefreshHook(() => RefreshCtx.useManualRefreshTick, 0)
  const manualRefreshTick = useManualTick()
  const globalTick = watchRefresh ? refreshTick : 0
  const lastFetchedRef = useRef<{ scope: string; at: number } | null>(
    initialSnapshot ? { scope, at: initialSnapshot.at } : null,
  )
  const latestSerializedRef = useRef<{ scope: string; serialized: string | null } | null>(
    initialSnapshot ? { scope, serialized: initialSnapshot.serialized } : null,
  )
  const prevTriggerRef = useRef<{ scope: string; bump: number; manualTick: number; mounted: boolean }>({
    scope,
    bump,
    manualTick: manualRefreshTick,
    mounted: false,
  })
  const pendingRefetchRef = useRef<Array<{ resolve: () => void; reject: (err: Error) => void }>>([])
  const mountedRef = useRef(true)

  useEffect(() => {
    mountedRef.current = true
    return () => {
      mountedRef.current = false
      const pending = pendingRefetchRef.current.splice(0)
      pending.forEach((waiter) => waiter.resolve())
    }
  }, [])

  const refetch = useCallback(() => {
    if (!mountedRef.current) return Promise.resolve()
    return new Promise<void>((resolve, reject) => {
      pendingRefetchRef.current.push({ resolve, reject })
      setBump((b) => b + 1)
    })
  }, [])

  const setData = useCallback((nextData: T) => {
    if (path !== null) {
      const sig = safeSerialize(nextData)
      const saved = writeSnapshot(scope, nextData, sig)
      lastFetchedRef.current = { scope, at: saved.at }
      latestSerializedRef.current = { scope, serialized: sig }
      setResult({ scope, value: nextData, serialized: sig })
    }
  }, [path, scope])

  useEffect(() => {
    const waiters = pendingRefetchRef.current.splice(0)
    const prev = prevTriggerRef.current
    const isInitialOrPathChange = !prev.mounted || prev.scope !== scope
    const isManualRefetch = prev.mounted && prev.scope === scope && prev.bump !== bump
    const isManualGlobalRefresh = prev.mounted && prev.scope === scope && prev.manualTick !== manualRefreshTick
    const isManualTrigger = isManualRefetch || isManualGlobalRefresh
    const autoTickOnly = prev.mounted && prev.scope === scope && !isManualTrigger
    prevTriggerRef.current = { scope, bump, manualTick: manualRefreshTick, mounted: true }

    if (path === null) {
      setLoading(false)
      setFetching(false)
      setError(null)
      waiters.forEach((waiter) => waiter.resolve())
      return
    }
    const cachedSnap = readSnapshot<T>(scope)
    const lastAt = lastFetchedRef.current?.scope === scope ? lastFetchedRef.current.at : (cachedSnap?.at ?? 0)
    if (staleTimeMs > 0 && lastAt > 0 && (autoTickOnly || isInitialOrPathChange) && Date.now() - lastAt < staleTimeMs) {
      if (cachedSnap) {
        setResult((prev) =>
          prev?.scope === scope ? prev : { scope, value: cachedSnap.data as T, serialized: cachedSnap.serialized },
        )
        latestSerializedRef.current = { scope, serialized: cachedSnap.serialized }
        lastFetchedRef.current = { scope, at: cachedSnap.at }
      }
      setLoading(false)
      setFetching(false)
      setError(null)
      waiters.forEach((waiter) => waiter.resolve())
      return
    }

    let cancelled = false
    let settledError: Error | null = null
    const hasWarmData = (result?.scope === scope) || Boolean(cachedSnap)
    if (!hasWarmData) {
      setLoading(true)
      setFetching(true)
    } else if (!autoTickOnly) {
      setFetching(true)
    }
    if (error !== null) setError(null)
    fetchShared<T>(path, scope, cacheKey(scope, globalTick, bump), instance, isManualTrigger)
      .then((d) => {
        if (cancelled) return
        const nextSerialized = safeSerialize(d)
        const saved = writeSnapshot(scope, d, nextSerialized)
        lastFetchedRef.current = { scope, at: saved.at }
        latestSerializedRef.current = { scope, serialized: nextSerialized }
        // 使用函数式更新读取最新 prev，避免 useEffect 闭包捕获陈旧 result 导致相同 JSON 签名反复重渲染
        setResult((prev) => {
          if (prev?.scope === scope && nextSerialized !== null && prev.serialized === nextSerialized) {
            return prev
          }
          return { scope, value: d, serialized: nextSerialized }
        })
      })
      .catch((e: Error) => {
        settledError = e
        if (cancelled) return
        setError(e.message)
      })
      .finally(() => {
        if (settledError && !cancelled) {
          const err = settledError
          waiters.forEach((waiter) => waiter.reject(err))
        } else {
          waiters.forEach((waiter) => waiter.resolve())
        }
        if (cancelled) return
        setLoading(false)
        setFetching(false)
      })
    return () => {
      cancelled = true
    }
  }, [path, scope, instance, bump, globalTick, manualRefreshTick, staleTimeMs])

  return {
    data,
    loading,
    fetching,
    error,
    refetch,
    setData,
  }
}

export function useQuery<T>(path: string | null, options: boolean | UseApiOptions = true): QueryState<T> {
  return useApi<T>(path, options)
}

export interface ManualQueryState<T> {
  data: T | null
  loading: boolean
  error: string | null
  execute: (overridePath?: string | null) => Promise<T | null>
  setData: (data: T | null) => void
  abort: () => void
  reset: () => void
}

/**
 * 手动/按需查询 hook：内置 AbortController 竞态取消与卸载保护，
 * 适用于条件触发或手动加载的数据面板。
 */
export function useManualQuery<T>(
  defaultPath: string | null = null,
  defaultErrorMessage = "请求失败",
): ManualQueryState<T> {
  const [data, setData] = useState<T | null>(null)
  const [loading, setLoading] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const abortRef = useRef<AbortController | null>(null)
  const mountedRef = useRef(true)
  const requestIdRef = useRef(0)

  const abort = useCallback(() => {
    requestIdRef.current += 1
    abortRef.current?.abort()
    abortRef.current = null
    if (mountedRef.current) {
      setLoading(false)
    }
  }, [])

  const reset = useCallback(() => {
    abort()
    if (mountedRef.current) {
      setData(null)
      setError(null)
    }
  }, [abort])

  useEffect(() => {
    mountedRef.current = true
    return () => {
      mountedRef.current = false
      abortRef.current?.abort()
      abortRef.current = null
    }
  }, [])

  const execute = useCallback(
    async (overridePath?: string | null): Promise<T | null> => {
      const targetPath = overridePath === undefined ? defaultPath : overridePath
      abortRef.current?.abort()
      const requestId = ++requestIdRef.current

      if (!targetPath) {
        abortRef.current = null
        if (mountedRef.current) {
          setLoading(false)
        }
        return null
      }

      const controller = new AbortController()
      abortRef.current = controller
      if (mountedRef.current) {
        setLoading(true)
        setError(null)
      }

      try {
        const result = await apiFetch<T>(targetPath, { signal: controller.signal })
        if (controller.signal.aborted || !mountedRef.current || requestIdRef.current !== requestId) {
          return null
        }
        setData(result)
        return result
      } catch (err) {
        if (controller.signal.aborted || !mountedRef.current || requestIdRef.current !== requestId) {
          return null
        }
        setError(err instanceof Error ? err.message : defaultErrorMessage)
        return null
      } finally {
        if (abortRef.current === controller) {
          abortRef.current = null
        }
        if (!controller.signal.aborted && mountedRef.current && requestIdRef.current === requestId) {
          setLoading(false)
        }
      }
    },
    [defaultErrorMessage, defaultPath],
  )

  return {
    data,
    loading,
    error,
    execute,
    setData,
    abort,
    reset,
  }
}

export function useForceRefetch<T>(path: string | null, setData: (data: T) => void) {
  const [forceLoading, setForceLoading] = useState(false)
  const forceRequestRef = useRef<Promise<T> | null>(null)
  const requestTokenRef = useRef(0)
  const activePath = useRef(path)
  activePath.current = path

  useEffect(() => {
    requestTokenRef.current += 1
    forceRequestRef.current = null
    setForceLoading(false)
  }, [path])

  const forceRefetch = useCallback(async () => {
    if (!path) return
    if (forceRequestRef.current) {
      await forceRequestRef.current
      return
    }
    const requestPath = path
    const token = ++requestTokenRef.current
    const separator = requestPath.includes("?") ? "&" : "?"
    setForceLoading(true)
    const request = apiFetch<T>(`${requestPath}${separator}force=1`)
      .then((data) => {
        if (requestTokenRef.current === token && activePath.current === requestPath) {
          setData(data)
        }
        return data
      })
      .finally(() => {
        if (requestTokenRef.current === token && activePath.current === requestPath) {
          forceRequestRef.current = null
          setForceLoading(false)
        }
      })
    forceRequestRef.current = request
    await request
  }, [path, setData])

  return { forceLoading, forceRefetch }
}
