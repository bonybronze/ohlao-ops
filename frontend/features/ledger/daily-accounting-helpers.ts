import { shanghaiDate, shanghaiMonth } from "@/lib/date"
import type {
  OHLaoDailyAccountingChannelDetail,
  OHLaoDailyAccountingClosure,
  OHLaoDailyAccountingRawSnapshot,
  OHLaoRateMonitorSnapshot,
} from "@/lib/api-types"

export type RangeKey = "yesterday" | "7d" | "month" | "last_month" | "30d" | "total" | "custom"
export type DraftMode = "create" | "view" | "edit"

export const accountingDifferenceEpsilon = 0.0001

export interface AccountingDraft {
  mode: DraftMode
  id?: number
  version?: number
  businessDate: string
  customerRevenue: string
  channelCost: string
  externalCost: string
  administratorCost: string
  channelDetails: OHLaoDailyAccountingChannelDetail[]
  rawChannelCosts?: Record<string, number>
  sourceGeneratedAt?: string
  note: string
}

export { shanghaiDate, shanghaiMonth }

export function rangeQuery(range: RangeKey, customStart: string, customEnd: string, selectedMonth: string) {
  const params = new URLSearchParams({ range })
  if (range === "month") params.set("month", selectedMonth)
  if (range === "custom") {
    params.set("start", customStart)
    params.set("end", customEnd)
  }
  return params.toString()
}

export function parseAmount(value: string) {
  if (value.trim() === "") return null
  const amount = Number(value.trim())
  return Number.isFinite(amount) && amount >= 0 ? amount : null
}

export function displayDate(value: string) {
  const [year, month, day] = value.split("-")
  return `${year}年${month}月${day}日`
}

export function percent(value?: number | null) {
  return value == null || !Number.isFinite(value) ? "-" : `${(value * 100).toFixed(1)}%`
}

export function supportsUpstreamCollection(item: OHLaoDailyAccountingChannelDetail) {
  return item.channel_type === "sub2api" || item.channel_type === "newapi"
}

export function hasChannelActivity(item: OHLaoDailyAccountingChannelDetail) {
  return [item.customer_revenue, item.administrator_cost, item.channel_cost, item.requests, item.upstream_requests ?? 0]
    .some((value) => Number.isFinite(value) && value > 0.0000001)
}

export function needsUpstreamCalibration(item: OHLaoDailyAccountingChannelDetail) {
  return supportsUpstreamCollection(item)
    && hasChannelActivity(item)
    && (Boolean(item.collection_error) || !item.cost_coverage_complete)
}

export function hasTrustedNewAPIDailyCost(
  item: Pick<OHLaoDailyAccountingChannelDetail, "channel_type" | "cost_source" | "collection_error"> & {
    cost_coverage_incomplete?: boolean
  },
) {
  const source = item.cost_source?.toLowerCase() ?? ""
  return item.channel_type === "newapi"
    && !item.collection_error
    && !item.cost_coverage_incomplete
    && !source.includes("unmatched")
    && (source.includes("channel_snapshot") || source === "upstream_usage_stats")
}

export function normalizeChannelDetail(item: OHLaoDailyAccountingChannelDetail) {
  return hasTrustedNewAPIDailyCost(item)
    ? { ...item, cost_coverage_complete: true }
    : item
}

export function buildChannelDetails(monitor: OHLaoRateMonitorSnapshot) {
  return (monitor.business_channels ?? []).map((item) => {
    const customerRevenue = Number(item.billed_cost ?? 0)
    const administratorCost = Number(item.internal_billed_cost ?? 0)
    const channelCost = Number(item.actual_cost ?? 0)
    const detail: OHLaoDailyAccountingChannelDetail = {
      channel_id: item.channel_id,
      channel_name: item.channel_name,
      channel_type: item.channel_type,
      customer_revenue: customerRevenue,
      administrator_cost: administratorCost,
      channel_cost: channelCost,
      channel_margin: customerRevenue - channelCost,
      requests: item.requests ?? 0,
      image_requests: item.image_requests ?? 0,
      images: item.images ?? 0,
      cost_source: item.cost_source,
      cost_coverage_complete: item.profit_comparable !== false && !item.cost_coverage_incomplete && !item.cost_disputed,
    }
    return hasTrustedNewAPIDailyCost({ ...detail, cost_coverage_incomplete: item.cost_coverage_incomplete })
      ? { ...detail, cost_coverage_complete: true }
      : detail
  })
}

export function frozenAccount(item: OHLaoDailyAccountingClosure) {
  const raw = item.raw_snapshot
  return raw?.collection_status === "failed" ? undefined : raw
}

export function canAdoptAccount(raw?: OHLaoDailyAccountingRawSnapshot) {
  return raw?.collection_status === "success" && raw.warning_channels === 0 && !raw.collection_error?.trim()
}

export function accountingValuesDiffer(item: OHLaoDailyAccountingClosure) {
  return amountsDiffer(item, frozenAccount(item))
}

export function amountsDiffer(item: OHLaoDailyAccountingClosure, raw?: OHLaoDailyAccountingRawSnapshot) {
  if (!raw) return false
  return [
    raw.customer_revenue - item.customer_revenue,
    raw.channel_cost - item.channel_cost,
    raw.external_cost - item.external_cost,
    raw.administrator_cost - item.administrator_cost,
  ].some((difference) => Math.abs(difference) > accountingDifferenceEpsilon)
}

export function closureToDraft(item: OHLaoDailyAccountingClosure): AccountingDraft {
  const raw = frozenAccount(item)
  const rawChannelCosts: Record<string, number> = {}
  for (const ch of raw?.channel_details ?? []) {
    rawChannelCosts[`${ch.channel_id}:${ch.channel_name}`] = Number(ch.channel_cost ?? 0)
  }
  return {
    mode: "view",
    id: item.id,
    version: item.version,
    businessDate: item.business_date,
    customerRevenue: String(item.customer_revenue),
    channelCost: String(item.channel_cost),
    externalCost: String(item.external_cost),
    administratorCost: String(item.administrator_cost),
    channelDetails: (item.channel_details ?? []).map(normalizeChannelDetail),
    rawChannelCosts,
    sourceGeneratedAt: item.source_generated_at,
    note: item.note ?? "",
  }
}
