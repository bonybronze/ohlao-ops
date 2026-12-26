import { useCallback, useEffect, useRef, useState } from "react"
import { collectRateMonitor } from "@/lib/rate-monitor"
import { useApi, type OHLaoRateMonitorSnapshotWithCache } from "@/lib/query-engine"
import type {
  OHLaoAdaptiveDispatchSnapshot,
  OHLaoAIAdvisorConfig,
  OHLaoAutoPricingOverview,
  OHLaoAutopilotOverview,
  OHLaoGroupEconomicsRow,
  OHLaoKeyHubOverview,
  OHLaoRateGuardStatus,
  OHLaoSchedulerSnapshot,
} from "@/lib/api-types"

export function useOHLaoSchedulerAccounts(q = "", limit = 80, enabled = true) {
  const params = new URLSearchParams()
  params.set("limit", String(limit))
  if (q.trim()) params.set("q", q.trim())
  return useApi<OHLaoSchedulerSnapshot>(
    enabled ? `/ohlao/scheduler/accounts?${params.toString()}` : null,
    { staleTimeMs: 25_000 },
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
    const requestToken = forceRequestRef.current ? forceRequestRef.current : forceTokenRef.current + 1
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

export function useNewAPISupply(siteID: number) {
  return useApi<{
    groups: OHLaoGroupEconomicsRow[]
    can_write: boolean
    can_save_contract?: boolean
    source_mode?: string
    reason: string
  }>(`/owned-sites/${siteID}/newapi/supply/groups`)
}
