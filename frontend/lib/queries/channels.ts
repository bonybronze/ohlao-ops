import { useMemo } from "react"
import { useApi } from "@/lib/query-engine"
import type {
  BalanceTrendPoint,
  Channel,
  CostTrendPoint,
  DashboardSummary,
  OwnedPoolAccountLedger,
  OwnedSite,
  ProxyPool,
  RateChangeLogPage,
  RateSnapshot,
  UpstreamAnnouncementPage,
} from "@/lib/api-types"

export function useDashboardSummary(enabled = true) {
  return useApi<DashboardSummary>(enabled ? "/dashboard/summary" : null, { staleTimeMs: 20_000 })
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

export function useOwnedSites() {
  return useApi<OwnedSite[]>("/owned-sites", { staleTimeMs: 120_000 })
}

export function useOwnedSiteAccountLedger(
  siteID: number | null,
  enabled = true,
  range?: string,
  start?: string,
  end?: string,
  instanceID?: string,
) {
  const q = new URLSearchParams()
  if (instanceID) q.set("instance_id", instanceID)
  if (range) q.set("range", range)
  if (start) q.set("start", start)
  if (end) q.set("end", end)
  const suffix = q.toString()
  return useApi<OwnedPoolAccountLedger>(
    siteID != null && enabled ? `/owned-sites/${siteID}/account-ledger${suffix ? `?${suffix}` : ""}` : null,
  )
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

export function useAnnouncements(page = 1, pageSize = 20, enabled = true) {
  return useApi<UpstreamAnnouncementPage>(
    enabled ? `/announcements?page=${page}&page_size=${pageSize}` : null,
    { staleTimeMs: 120_000 },
  )
}
