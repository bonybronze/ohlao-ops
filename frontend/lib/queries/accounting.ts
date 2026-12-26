import { useApi, useForceRefetch } from "@/lib/query-engine"
import type {
  OHLaoBillingSummary,
  OHLaoBusinessExternalCostSnapshot,
  OHLaoCashflowSummary,
  OHLaoRealModelPricingSnapshot,
  OHLaoRechargeLedgerSnapshot,
  OHLaoSubscriptionLedgerSnapshot,
  OwnedSiteNewAPIAnalysisResponse,
  OwnedSiteNewAPIInstanceSnapshot,
  OwnedSiteNewAPIStatusResponse,
} from "@/lib/api-types"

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
