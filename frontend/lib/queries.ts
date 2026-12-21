"use client"

import { RequestInstanceContext } from "@/lib/instance-scope"
import { useContext, useCallback, useEffect, useMemo, useRef, useState } from "react"
import { apiFetch, getToken } from "@/lib/api"
import { collectRateMonitor } from "@/lib/rate-monitor"
import { useRefreshTick } from "@/lib/refresh-context"
import * as RefreshCtx from "@/lib/refresh-context"
import type {
  AppVersion,
  BalanceTrendPoint,
  CaptchaConfig,
  Channel,
  CostTrendPoint,
  DashboardSummary,
  MonitorLog,
  NotificationChannel,
  NotificationLog,
  NotificationLogPage,
  OHLaoBillingSummary,
  OHLaoBusinessExternalCostSnapshot,
  OHLaoCashflowSummary,
  OHLaoRateMonitorSnapshot,
  OHLaoRateGuardStatus,
  OHLaoRealModelPricingSnapshot,
  OHLaoRechargeLedgerSnapshot,
  OHLaoSubscriptionLedgerSnapshot,
  OHLaoAdaptiveDispatchSnapshot,
  OHLaoAIAdvisorConfig,
  OHLaoAutoPricingOverview,
  OHLaoAutopilotOverview,
  OHLaoGroupEconomicsRow,
  OHLaoGroupStatusItem,
  OHLaoKeyHubOverview,
  OHLaoOfficialTelemetryOverview,
  OHLaoRuntimeHotStateSnapshot,
  OHLaoRuntimeSnapshot,
  OHLaoSchedulerSnapshot,
  OwnedPoolAccountLedger,
  OwnedSiteNewAPIAnalysisResponse,
  OwnedSiteNewAPIInstanceSnapshot,
  OwnedSiteNewAPIStatusResponse,
  OwnedSite,
  MainInstanceConfig,
  ProxyPool,
  RateChangeLog,
  RateChangeLogPage,
  RateSnapshot,
  SystemBackupStatus,
  SystemCapabilities,
	SystemConfigResponse,
	UpstreamAnnouncementPage,
} from "@/lib/api-types"

export interface AccountingSourceStatus {
  connected: boolean
  host: string
  port: number
  database: string
  latest_usage_at?: string
  error?: string
}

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

type OHLaoRateMonitorSnapshotWithCache = OHLaoRateMonitorSnapshot & {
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
function useApi<T>(path: string | null, watchRefreshOrOptions: boolean | UseApiOptions = true): QueryState<T> {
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

export function useDashboardSummary(enabled = true) {
  return useApi<DashboardSummary>(enabled ? "/dashboard/summary" : null, { staleTimeMs: 20_000 })
}

export function useOHLaoBillingSummary(enabled = true) {
  const path = enabled ? "/ohlao/billing-summary" : null
  const query = useApi<OHLaoBillingSummary>(path, { staleTimeMs: 25_000 })
  const { forceLoading, forceRefetch } = useForceRefetch<OHLaoBillingSummary>(path, query.setData)

  return {
    ...query,
    fetching: query.fetching || forceLoading,
    forceRefetch,
  }
}

export function useOHLaoRechargeLedger(
  start: string,
  end: string,
  channelID?: number,
  includeArchived = false,
  enabled = true,
) {
  const params = new URLSearchParams()
  if (start && end) {
    params.set("start", start)
    params.set("end", end)
  }
  if (channelID != null && channelID > 0) params.set("channel_ids", String(channelID))
  if (includeArchived) params.set("include_archived", "true")
  const query = params.toString()
  return useApi<OHLaoRechargeLedgerSnapshot>(
    enabled ? `/ohlao/recharge-ledger${query ? `?${query}` : ""}` : null,
    false,
  )
}

export function useAppVersion() {
  return useApi<AppVersion>("/version", false)
}

export function useSystemCapabilities() {
  return useApi<SystemCapabilities>("/system/capabilities", { staleTimeMs: 60_000 })
}

export function useSystemBackupStatus(enabled = true) {
  return useApi<SystemBackupStatus>(enabled ? "/settings/backup/status" : null, { staleTimeMs: 120_000 })
}

export function useMainInstanceConfig(enabled = true) {
  return useApi<MainInstanceConfig>(enabled ? "/instances/main/config" : null, false)
}

export function useBalanceTrend(days = 7, enabled = true) {
  return useApi<BalanceTrendPoint[]>(enabled ? `/dashboard/balance-trend?days=${days}` : null, { staleTimeMs: 120_000 })
}

export function useCostTrend(days = 7, enabled = true) {
  return useApi<CostTrendPoint[]>(enabled ? `/dashboard/cost-trend?days=${days}` : null, { staleTimeMs: 120_000 })
}

export function useChannels() {
  return useApi<Channel[]>("/channels", { staleTimeMs: 25_000 })
}

export function useMonitorLogs(limit = 360, channelID?: number, enabled = true) {
  const q = new URLSearchParams()
  q.set("limit", String(limit))
  if (channelID != null) q.set("channel_id", String(channelID))
  return useApi<MonitorLog[]>(enabled ? `/monitor-logs?${q.toString()}` : null, { staleTimeMs: 25_000 })
}

export function useOwnedSites() {
  return useApi<OwnedSite[]>("/owned-sites", { staleTimeMs: 120_000 })
}

export function useOwnedSiteAccountLedger(siteID: number | null, enabled = true, range?: string, start?: string, end?: string, instanceID?: string) {
  const q = new URLSearchParams()
  if (instanceID) q.set("instance_id", instanceID)
  if (range) q.set("range", range)
  if (start) q.set("start", start)
  if (end) q.set("end", end)
  const suffix = q.toString()
  return useApi<OwnedPoolAccountLedger>(siteID != null && enabled ? `/owned-sites/${siteID}/account-ledger${suffix ? `?${suffix}` : ""}` : null)
}

export function useProxyPools() {
  return useApi<ProxyPool[]>("/proxy-pools", { staleTimeMs: 120_000 })
}

export function useChannelRates(channelID: number | null) {
  const query = useApi<RateSnapshot[]>(channelID == null ? null : "/channels/rates", { staleTimeMs: 30_000 })
  const data = useMemo(
    () => (query.data ? query.data.filter((rate) => rate.channel_id === channelID) : null),
    [query.data, channelID],
  )
  return { ...query, data }
}

// 单选、多选都复用同一份渠道倍率读取，选择变化只筛选已有结果。
export function useMultiChannelRates(channelIDs: number[]) {
  const query = useApi<RateSnapshot[]>(channelIDs.length > 0 ? "/channels/rates" : null, { staleTimeMs: 30_000 })
  const idKey = channelIDs.join(",")
  const data = useMemo(() => {
    if (!query.data) return null
    const selected = new Set(channelIDs)
    return query.data.filter((rate) => selected.has(rate.channel_id))
  }, [query.data, idKey])
  return { ...query, data }
}

export function useRateChanges(page = 1, pageSize = 20, channelID?: number, enabled = true) {
  const q = new URLSearchParams()
  q.set("page", String(page))
  q.set("page_size", String(pageSize))
  if (channelID != null) q.set("channel_id", String(channelID))
  return useApi<RateChangeLogPage>(enabled ? `/rate-changes?${q.toString()}` : null, { staleTimeMs: 45_000 })
}

export function useNotificationChannels() {
  return useApi<NotificationChannel[]>("/notifications/channels", { staleTimeMs: 60_000 })
}

export function useNotificationLogs(page = 1, pageSize = 20, enabled = true) {
  return useApi<NotificationLogPage>(
    enabled ? `/notifications/logs?page=${page}&page_size=${pageSize}` : null,
    { staleTimeMs: 45_000 },
  )
}

export function useAnnouncements(page = 1, pageSize = 20, enabled = true) {
  return useApi<UpstreamAnnouncementPage>(
    enabled ? `/announcements?page=${page}&page_size=${pageSize}` : null,
    { staleTimeMs: 120_000 },
  )
}

export function useCaptchaConfigs(enabled = true) {
  return useApi<CaptchaConfig[]>(enabled ? "/captcha-configs" : null, { staleTimeMs: 60_000 })
}

export function useSystemConfig() {
  // Settings are edited locally. Do not let the global dashboard refresh overwrite
  // an in-progress form; save/apply already trigger an explicit refetch.
  return useApi<SystemConfigResponse>("/settings/config", false)
}

function useForceRefetch<T>(path: string | null, setData: (data: T) => void) {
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

export function useOHLaoSubscriptionLedger(range: string, start = "", end = "", enabled = true) {
  const params = new URLSearchParams({ range })
  if (range === "custom" && start && end) {
    params.set("start", start)
    params.set("end", end)
  }
  const path = enabled ? `/ohlao/subscription-ledger?${params.toString()}` : null
  const query = useApi<OHLaoSubscriptionLedgerSnapshot>(path, false)
  const { forceLoading, forceRefetch } = useForceRefetch<OHLaoSubscriptionLedgerSnapshot>(path, query.setData)

  return {
    ...query,
    fetching: query.fetching || forceLoading,
    forceRefetch,
  }
}

export function useAccountingSourceStatus(enabled = true) {
  return useApi<AccountingSourceStatus>(enabled ? "/settings/accounting-source" : null, { staleTimeMs: 60_000 })
}

export function useOHLaoRuntimeSnapshot(
  window = "5m",
  watchRefresh = true,
  enabled = true,
  ignoreErrors?: string,
  customStart?: string,
  customEnd?: string,
) {
  const params = new URLSearchParams()
  params.set("window", window)
  if (ignoreErrors) params.set("ignore_errors", ignoreErrors)
  if (window === "custom" && customStart && customEnd) {
    params.set("start", customStart)
    params.set("end", customEnd)
  }
  const path = enabled ? `/ohlao/runtime?${params.toString()}` : null
  const query = useApi<OHLaoRuntimeSnapshot>(path, watchRefresh)
  const { forceLoading, forceRefetch } = useForceRefetch<OHLaoRuntimeSnapshot>(path, query.setData)

  return {
    ...query,
    fetching: query.fetching || forceLoading,
    forceRefetch,
  }
}

export function useOHLaoRuntimeHotState(window = "5m", watchRefresh = true, enabled = true) {
  const params = new URLSearchParams()
  params.set("window", window)
  const path = enabled ? `/ohlao/runtime-hot-state?${params.toString()}` : null
  const query = useApi<OHLaoRuntimeHotStateSnapshot>(path, watchRefresh)
  const { forceLoading, forceRefetch } = useForceRefetch<OHLaoRuntimeHotStateSnapshot>(path, query.setData)

  return {
    ...query,
    fetching: query.fetching || forceLoading,
    forceRefetch,
  }
}

export function useOHLaoSchedulerAccounts(q = "", limit = 80, enabled = true) {
  const params = new URLSearchParams()
  params.set("limit", String(limit))
  if (q.trim()) params.set("q", q.trim())
  return useApi<OHLaoSchedulerSnapshot>(
    enabled ? `/ohlao/scheduler/accounts?${params.toString()}` : null,
    { staleTimeMs: 25_000 },
  )
}

export type OHLaoGroupStatusesPayload =
  | OHLaoGroupStatusItem[]
  | { items?: OHLaoGroupStatusItem[]; generated_at?: string | null }

export function useOHLaoGroupStatuses(windowKey: "1h" | "6h" | "24h" = "6h", enabled = true, ignoreErrors?: string) {
  const params = new URLSearchParams()
  params.set("window", windowKey)
  if (ignoreErrors) params.set("ignore_errors", ignoreErrors)
  const path = enabled ? `/ohlao/admin/group-status?${params.toString()}` : null
  const query = useApi<OHLaoGroupStatusesPayload>(path, { staleTimeMs: 25_000 })
  const { forceLoading, forceRefetch } = useForceRefetch<OHLaoGroupStatusesPayload>(path, query.setData)
  const { data: raw, loading, fetching, error, refetch, setData } = query
  return useMemo(
    () => ({
      data: Array.isArray(raw) ? raw : (raw?.items ?? null),
      generatedAt: Array.isArray(raw) ? null : (raw?.generated_at ?? null),
      loading,
      fetching: fetching || forceLoading,
      error,
      refetch,
      forceRefetch,
      setData,
    }),
    [error, fetching, forceLoading, forceRefetch, loading, raw, refetch, setData],
  )
}

export function useOHLaoOfficialTelemetry(windowKey: "1h" | "6h" | "24h" = "1h", enabled = true) {
  const path = enabled ? `/ohlao/telemetry/official-status?window=${encodeURIComponent(windowKey)}` : null
  const query = useApi<OHLaoOfficialTelemetryOverview>(path, { staleTimeMs: 25_000 })
  const { forceLoading, forceRefetch } = useForceRefetch<OHLaoOfficialTelemetryOverview>(path, query.setData)
  const { data, loading, fetching, error, refetch, setData } = query
  return useMemo(
    () => ({
      data,
      loading,
      fetching: fetching || forceLoading,
      error,
      refetch,
      forceRefetch,
      setData,
    }),
    [data, error, fetching, forceLoading, forceRefetch, loading, refetch, setData],
  )
}

export function useOHLaoAdaptiveDispatch(enabled = true) {
  return useApi<OHLaoAdaptiveDispatchSnapshot>(enabled ? "/ohlao/scheduler/adaptive" : null, { staleTimeMs: 25_000 })
}

export function useOHLaoAIAdvisor(enabled = true) {
  return useApi<OHLaoAIAdvisorConfig>(enabled ? "/ohlao/scheduler/ai-advisor" : null, { staleTimeMs: 30_000 })
}

export function useOHLaoRateGuardStatus(enabled = true) {
  return useApi<OHLaoRateGuardStatus>(enabled ? "/ohlao/rate-guard/status" : null, { staleTimeMs: 25_000 })
}

export function useOHLaoAutoPricingOverview(enabled = true) {
  return useApi<OHLaoAutoPricingOverview>(enabled ? "/ohlao/auto-pricing/overview" : null, { staleTimeMs: 30_000 })
}

export function useOHLaoAutopilotOverview(enabled = true) {
  return useApi<OHLaoAutopilotOverview>(enabled ? "/ohlao/autopilot/overview" : null, { staleTimeMs: 25_000 })
}

export function useOHLaoKeyHubOverview(enabled = true) {
  return useApi<OHLaoKeyHubOverview>(enabled ? "/ohlao/key-hub/overview" : null, { staleTimeMs: 30_000 })
}

export function useOHLaoRateMonitor(
  channelIDs: number[] | null,
  range = "today",
  start?: string,
  end?: string,
  ratesOnly: boolean | "rates" | "business" = false,
  enabled = true,
) {
  const key = channelIDs?.slice().sort((a, b) => a - b).join(",") ?? ""
  const params = new URLSearchParams()
  if (key) params.set("channel_ids", key)
  params.set("range", range)
  if (ratesOnly === "business") params.set("view", "business")
  else if (ratesOnly) params.set("view", "rates")
  if (range === "custom") {
    if (start) params.set("start", start)
    if (end) params.set("end", end)
  }
  const path = !enabled || channelIDs == null ? null : `/ohlao/rate-monitor?${params.toString()}`
  const query = useApi<OHLaoRateMonitorSnapshotWithCache>(path)
  const [forceLoading, setForceLoading] = useState(false)
  const [forceError, setForceError] = useState<string | null>(null)
  const [pollCycle, setPollCycle] = useState(0)
  const forceRequestRef = useRef<Promise<OHLaoRateMonitorSnapshotWithCache> | null>(null)
  const forceTokenRef = useRef(0)
  const activePath = useRef(path)
  activePath.current = path

  useEffect(() => {
    forceTokenRef.current += 1
    forceRequestRef.current = null
    setForceLoading(false)
    setForceError(null)
  }, [path])

  const isRefreshing = Boolean(query.data?.refreshing)
  const { refetch: refetchRateMonitor } = query

  const triggerPoll = useCallback(() => {
    setPollCycle((cycle) => cycle + 1)
    refetchRateMonitor()
  }, [refetchRateMonitor])

  useEffect(() => {
    if (!isRefreshing || path == null) return
    let timer: number | undefined

    const scheduleNext = () => {
      if (document.visibilityState !== "visible" || query.fetching) return
      if (timer !== undefined) window.clearTimeout(timer)
      timer = window.setTimeout(triggerPoll, 1000)
    }

    const handleVisibilityChange = () => {
      if (document.visibilityState === "visible") {
        if (!query.fetching) {
          triggerPoll()
        }
      } else if (timer !== undefined) {
        window.clearTimeout(timer)
        timer = undefined
      }
    }

    scheduleNext()
    document.addEventListener("visibilitychange", handleVisibilityChange)
    return () => {
      if (timer !== undefined) window.clearTimeout(timer)
      document.removeEventListener("visibilitychange", handleVisibilityChange)
    }
  }, [isRefreshing, query.fetching, path, pollCycle, triggerPoll])

  function forceRefetchNow() {
    if (path == null) return Promise.reject(new Error("当前实例尚未加载完成"))
    if (forceRequestRef.current) return forceRequestRef.current

    const requestPath = path
    const requestToken = ++forceTokenRef.current
    const separator = requestPath.includes("?") ? "&" : "?"
    const token = String(Date.now())
    setForceLoading(true)
    setForceError(null)
    const request = collectRateMonitor(`${requestPath}${separator}force=1&force_token=${token}`)
      .then((data) => {
        if (forceTokenRef.current === requestToken && activePath.current === requestPath) {
          query.setData(data)
        }
        return data
      })
      .finally(() => {
        if (forceTokenRef.current === requestToken && activePath.current === requestPath) {
          forceRequestRef.current = null
          setForceLoading(false)
        }
      })
    forceRequestRef.current = request
    return request
  }

  function forceRefetch() {
    const requestToken = forceRequestRef.current ? forceTokenRef.current : forceTokenRef.current + 1
    const requestPath = path
    void forceRefetchNow().catch((error: Error) => {
      if (forceTokenRef.current === requestToken && activePath.current === requestPath) {
        setForceError(error.message)
      }
    })
  }

  return {
    ...query,
    loading: query.loading || Boolean(query.data?.refreshing && !query.data.has_snapshot),
    refreshing: forceLoading || Boolean(query.data?.refreshing),
    error: forceError || query.error || query.data?.refresh_error || null,
    forceRefetch,
    forceRefetchNow,
  }
}

export function useOwnedSiteNewAPIInstanceSnapshot(siteID: number | null, enabled = true) {
  return useApi<OwnedSiteNewAPIInstanceSnapshot>(siteID != null && enabled ? `/owned-sites/${siteID}/newapi-snapshot` : null)
}

export function useOwnedSiteNewAPIAnalysis(
  siteID: number | null,
  range = "today",
  start = "",
  end = "",
  enabled = true,
) {
  const params = new URLSearchParams({ range })
  if (range === "custom") {
    if (start) params.set("start", start)
    if (end) params.set("end", end)
  }
  return useApi<OwnedSiteNewAPIAnalysisResponse>(
    siteID != null && enabled ? `/owned-sites/${siteID}/newapi-analysis?${params.toString()}` : null,
    { staleTimeMs: 30_000 },
  )
}

export function useOwnedSiteNewAPIStatus(
  siteID: number | null,
  windowKey = "6h",
  enabled = true,
) {
  const path = siteID != null && enabled ? `/owned-sites/${siteID}/newapi-status?window=${encodeURIComponent(windowKey)}` : null
  const query = useApi<OwnedSiteNewAPIStatusResponse>(path, { staleTimeMs: 25_000 })
  const { forceLoading, forceRefetch } = useForceRefetch<OwnedSiteNewAPIStatusResponse>(path, query.setData)
  return { ...query, fetching: query.fetching || forceLoading, forceRefetch }
}

export function useOHLaoBusinessExternalCosts(range = "today", start?: string, end?: string, enabled = true) {
  const params = new URLSearchParams()
  params.set("range", range)
  if (range === "custom") {
    if (start) params.set("start", start)
    if (end) params.set("end", end)
  }
  return useApi<OHLaoBusinessExternalCostSnapshot>(
    enabled ? `/ohlao/business-external-costs?${params.toString()}` : null,
    { staleTimeMs: 45_000 },
  )
}

export function useOHLaoCashflowSummary(
  range = "today",
  start = "",
  end = "",
  month = "",
  enabled = true,
) {
  const params = new URLSearchParams({ range })
  if (range === "month" && month) {
    params.set("month", month)
  }
  if (range === "custom" && start && end) {
    params.set("start", start)
    params.set("end", end)
  }
  const path = enabled ? `/ohlao/cashflow-summary?${params.toString()}` : null
  const query = useApi<OHLaoCashflowSummary>(path, { staleTimeMs: 45_000 })
  const { forceLoading, forceRefetch } = useForceRefetch<OHLaoCashflowSummary>(path, query.setData)

  return {
    ...query,
    fetching: query.fetching || forceLoading,
    forceRefetch,
  }
}

export function useOHLaoSecurityOverview(window = "24h", enabled = true) {
  const path = enabled ? `/ohlao/security/overview?window=${encodeURIComponent(window)}` : null
  const query = useApi<import("@/lib/api-types").SecurityOverviewResponse>(path, { staleTimeMs: 45_000 })
  const { forceLoading, forceRefetch } = useForceRefetch<import("@/lib/api-types").SecurityOverviewResponse>(path, query.setData)

  return {
    ...query,
    fetching: query.fetching || forceLoading,
    forceRefetch,
  }
}

export function useOHLaoRealModelPricing(
  channelIDs: number[] | null = null,
  previewRates?: { defaultQuotaCNY?: number; localQuotaCNY?: number; officialUSDCNY?: number },
  enabled = true,
) {
  const params = new URLSearchParams()
  if (channelIDs && channelIDs.length > 0) {
    params.set("channel_ids", [...channelIDs].sort((a, b) => a - b).join(","))
  }
  if (previewRates?.defaultQuotaCNY && previewRates.defaultQuotaCNY > 0) {
    params.set("default_quota_cny", String(previewRates.defaultQuotaCNY))
  }
  if (previewRates?.localQuotaCNY && previewRates.localQuotaCNY > 0) {
    params.set("local_quota_cny", String(previewRates.localQuotaCNY))
  }
  if (previewRates?.officialUSDCNY && previewRates.officialUSDCNY > 0) {
    params.set("official_usd_cny", String(previewRates.officialUSDCNY))
  }
  const qs = params.toString()
  const path = enabled ? (qs ? `/ohlao/real-model-pricing?${qs}` : "/ohlao/real-model-pricing") : null
  const query = useApi<OHLaoRealModelPricingSnapshot>(path, { staleTimeMs: 60_000 })
  const { forceLoading, forceRefetch } = useForceRefetch<OHLaoRealModelPricingSnapshot>(path, query.setData)

  return {
    ...query,
    fetching: query.fetching || forceLoading,
    forceRefetch,
  }
}

export function useNewAPISupply(siteID: number) {
  return useApi<{
    groups: OHLaoGroupEconomicsRow[]
    can_write: boolean
    can_save_contract?: boolean
    source_mode?: string
    reason: string
  }>(`/owned-sites/${siteID}/newapi/supply/groups`)
}
