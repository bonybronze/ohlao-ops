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

/**
 * 返回用于与已结账日账比对的权威基准：
 * - 首采完整（success）时始终以首采冻结账为准，避免上游后续清理历史日志导致重采倒退。
 * - 首采残缺（partial / failed）且最新重采完整（success），并且渠道成本未低于残缺首采时，
 *   以完整重采作为比对基准，避免已补齐的日期被永久标红为“数据不一致”。
 */
export function comparisonAccount(item: OHLaoDailyAccountingClosure) {
  const frozen = frozenAccount(item)
  const latest = item.latest_raw_snapshot
  if (frozen?.collection_status === "success") return frozen
  if (
    latest &&
    canAdoptAccount(latest) &&
    (!frozen || latest.channel_cost + accountingDifferenceEpsilon >= frozen.channel_cost)
  ) {
    return latest
  }
  return frozen
}

export function canAdoptAccount(raw?: OHLaoDailyAccountingRawSnapshot) {
  return raw?.collection_status === "success" && raw.warning_channels === 0 && !raw.collection_error?.trim()
}

/** 部分失败的结果不能自动采用，但允许管理员人工核对后最终确认。 */
export function canManuallyAdoptRaw(raw?: OHLaoDailyAccountingRawSnapshot) {
  return Boolean(raw) && raw?.collection_status !== "failed"
}

function translateCollectionMessage(message: string): string {
  const lower = message.toLowerCase()
  if (/status\s*429|too many requests/.test(lower)) return "上游接口限流（429）"
  if (/status\s*401|unauthori[sz]ed/.test(lower)) return "上游认证失败（401）"
  if (/status\s*403|forbidden/.test(lower)) return "上游拒绝访问（403）"
  if (/status\s*5\d\d|service temporarily unavailable|bad gateway|internal server error/.test(lower)) return "上游服务暂时不可用"
  if (/timeout|deadline exceeded|timed out/.test(lower)) return "上游接口超时"
  if (/connection refused|connection reset|dial tcp|no such host/.test(lower)) return "上游连接失败"
  if (/missing an immutable identifier/.test(lower)) return "上游缺少不可变记录标识"
  if (/record count mismatch/.test(lower)) return "上游记录数量不一致"
  if (/零消费|本地消费证据不符/.test(message)) return "上游返回零消费，与本地账目不一致"
  const cjk = (message.match(/[\u4e00-\u9fff]/g) ?? []).length
  if (cjk >= 4) return message.replace(/[.。]+$/, "")
  return "采集失败"
}

const COLLECTION_ERROR_LABELS: Record<string, string> = {
  "sub2api usage page stats": "Sub2API 使用页",
  "sub2api usage records": "Sub2API 使用记录",
  "sub2api dashboard stats": "Sub2API 日账面板",
  "sub2api api keys": "Sub2API Key 列表",
  "sub2api usage stats": "Sub2API 使用统计",
}

/** 把上游返回的英文技术报错转成给运营看的中文摘要；同类错误合并计数。 */
export function humanizeCollectionError(raw?: string): string {
  const text = (raw ?? "").trim()
  if (!text) return ""
  const groups = new Map<string, Map<string, number>>()
  for (const part of text.split(/[;；]\s*/).map((item) => item.trim()).filter(Boolean)) {
    let label = ""
    let message = part
    const colon = part.search(/[:：]/)
    if (colon > 0) {
      label = part.slice(0, colon).trim()
      message = part.slice(colon + 1).trim()
    }
    // "SIX：sub2api usage page stats：status 429..." 这类两层前缀，把内层英文组件名也收进标签。
    const innerColon = message.search(/[:：]/)
    if (innerColon > 0) {
      const innerLabel = message.slice(0, innerColon).trim().toLowerCase()
      const mappedInner = COLLECTION_ERROR_LABELS[innerLabel]
      if (mappedInner) {
        label = label ? `${label} · ${mappedInner}` : mappedInner
        message = message.slice(innerColon + 1).trim()
      }
    }
    const key = label || "采集"
    const notes = groups.get(key) ?? new Map<string, number>()
    const summary = translateCollectionMessage(message)
    notes.set(summary, (notes.get(summary) ?? 0) + 1)
    groups.set(key, notes)
  }
  return [...groups.entries()]
    .map(([label, notes]) => `${label}：${[...notes.entries()].map(([msg, count]) => (count > 1 ? `${msg}（${count} 次）` : msg)).join("、")}`)
    .join("；")
}

export function accountingValuesDiffer(item: OHLaoDailyAccountingClosure) {
  return amountsDiffer(item, comparisonAccount(item))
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
