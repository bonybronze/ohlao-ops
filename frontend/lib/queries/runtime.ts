import { useMemo } from "react"
import { useApi, useForceRefetch } from "@/lib/query-engine"
import type {
  OHLaoGroupStatusItem,
  OHLaoOfficialTelemetryOverview,
  OHLaoRuntimeHotStateSnapshot,
  OHLaoRuntimeSnapshot,
  SecurityOverviewResponse,
} from "@/lib/api-types"

export type OHLaoGroupStatusesPayload =
  | OHLaoGroupStatusItem[]
  | { items?: OHLaoGroupStatusItem[]; generated_at?: string | null }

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

export function useOHLaoGroupStatuses(
  windowKey: "1h" | "6h" | "24h" = "6h",
  enabled = true,
  ignoreErrors?: string,
) {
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

export function useOHLaoSecurityOverview(window = "24h", enabled = true) {
  const path = enabled ? `/ohlao/security/overview?window=${encodeURIComponent(window)}` : null
  const query = useApi<SecurityOverviewResponse>(path, { staleTimeMs: 45_000 })
  const { forceLoading, forceRefetch } = useForceRefetch<SecurityOverviewResponse>(path, query.setData)

  return {
    ...query,
    fetching: query.fetching || forceLoading,
    forceRefetch,
  }
}
