import { formatCompactNumber } from "@/lib/format"
import { isAccountPoolSite } from "@/features/pools/shared"
import type {
  Channel,
  ChannelType,
  OHLaoBusinessAnalysisItem,
  OHLaoRateMonitorBilling,
  OHLaoRateMonitorEntry,
  OwnedSite,
  UpstreamAnnouncement,
} from "@/lib/api-types"

export { formatCompactNumber }

export type ManagedSiteKind = "main" | "owned"
export type ManagedSiteType = ChannelType | "mixed"
export type BillingRangeKey = "today" | "yesterday" | "month" | "last_month" | "total" | "7d" | "30d" | "custom"
export type RateGridColumnCount = "2" | "3" | "4" | "5" | "6"

export interface ManagedSiteView {
  id: string
  name: string
  kind: ManagedSiteKind
  type: ManagedSiteType
  site?: OwnedSite
  channels: Channel[]
  healthSites: OwnedSite[]
}

export type GroupRateMonitorEntry = OHLaoRateMonitorEntry

export interface GroupRateMonitorCard {
  group_name: string
  local_ratios: number[]
  upstream_ratios: number[]
  entries: OHLaoRateMonitorEntry[]
  channel_count: number
  inverted_count: number
  inactive_inverted_count: number
  exempt_inverted_count: number
  unmatched_count: number
  min_margin?: number
}

export const ANNOUNCEMENT_READ_KEY = "ohlao_ops_read_announcements_v1"
export const ANNOUNCEMENT_DISMISSED_KEY = "ohlao_ops_dismissed_announcements_v1"
export const RATE_GRID_COLUMNS_KEY = "ohlao_ops_rate_grid_columns_v2"
export const RATE_GRID_COLUMN_OPTIONS: { value: RateGridColumnCount; label: string }[] = [
  { value: "3", label: "3列" },
  { value: "4", label: "4列" },
  { value: "5", label: "5列" },
  { value: "6", label: "6列" },
]
export const RATE_GRID_CLASS: Record<RateGridColumnCount, string> = {
  "2": "grid-cols-1 xl:grid-cols-2",
  "3": "grid-cols-1 sm:grid-cols-2 xl:grid-cols-3",
  "4": "grid-cols-1 sm:grid-cols-2 lg:grid-cols-3 2xl:grid-cols-4",
  "5": "grid-cols-1 sm:grid-cols-2 md:grid-cols-3 xl:grid-cols-4 2xl:grid-cols-5",
  "6": "grid-cols-2 sm:grid-cols-3 lg:grid-cols-4 xl:grid-cols-5 2xl:grid-cols-6",
}
export const PANEL_REFRESH_INTERVALS = [
  { key: "0", label: "手动", ms: 0 },
  { key: "30", label: "30秒", ms: 30_000 },
  { key: "60", label: "1分钟", ms: 60_000 },
  { key: "300", label: "5分钟", ms: 300_000 },
] as const

export type PanelRefreshIntervalKey = (typeof PANEL_REFRESH_INTERVALS)[number]["key"]

export function isRateGridColumnCount(value: string | null): value is RateGridColumnCount {
  return value === "2" || value === "3" || value === "4" || value === "5" || value === "6"
}

export function announcementReadID(item: UpstreamAnnouncement) {
  return `${item.channel_id}:${item.id}`
}

export function isPriceAnnouncement(item: UpstreamAnnouncement) {
  const text = `${item.title || ""}\n${item.content || ""}`.toLowerCase()
  return ["价格", "倍率", "分组", "限时", "上新", "price", "rate", "ratio"].some((keyword) => text.includes(keyword))
}

export function buildManagedSites(sites: OwnedSite[], channels: Channel[]): ManagedSiteView[] {
  const platformSites = sites.filter(isPlatformSite)
  const healthSites = sites.filter((site) => !isPlatformSite(site))
  const ownedViews = platformSites.map((site) => {
    const matched = channels.filter((channel) => channelBelongsToSite(channel, site))
    return {
      id: `site:${site.id}`,
      name: site.name,
      kind: "owned" as const,
      type: inferSiteType(site, matched),
      site,
      channels: matched,
      healthSites: [site],
    }
  })

  return [
    {
      id: "main",
      name: "Sub2API 主站",
      kind: "main",
      type: "sub2api",
      channels: channels.filter((channel) => !channel.instance_id || channel.instance_id === "main"),
      healthSites,
    },
    ...ownedViews,
  ]
}

export function todayDateString() {
  return formatLocalDate(new Date())
}

export function formatLocalDate(date: Date) {
  const localTime = date.getTime() - date.getTimezoneOffset() * 60_000
  return new Date(localTime).toISOString().slice(0, 10)
}

export function isBillingForSelectedRange(
  billing: OHLaoRateMonitorBilling | undefined,
  range: BillingRangeKey,
  customStart: string,
  customEnd: string,
) {
  if (!billing) return false
  if ((billing.range_key ?? "today") !== range) return false
  if (range !== "custom") return true
  return billing.range_start === customStart && billing.range_end === customEnd
}

export function inferSiteType(site: OwnedSite, channels: Channel[]): ManagedSiteView["type"] {
  const kind = String(site.site_kind || "").toLowerCase()
  if (kind === "newapi" || kind === "oneapi" || kind === "veloera") return "newapi"
  if (kind === "sub2api") return "sub2api"
  if (channels.length > 0) {
    const types = new Set(channels.map((channel) => channel.type))
    if (types.size === 1) return channels[0].type
    return "mixed"
  }
  const text = `${site.name} ${site.url}`.toLowerCase()
  if (text.includes("newapi")) return "newapi"
  if (text.includes("sub2")) return "sub2api"
  return "mixed"
}

export function isPlatformSite(site: OwnedSite) {
  if (isAccountPoolSite(site)) return false
  const role = String(site.site_role || "").toLowerCase()
  if (role === "site") return true
  const kind = String(site.site_kind || "").toLowerCase()
  if (["sub2api", "newapi", "oneapi", "veloera"].includes(kind)) return true
  const text = `${site.name} ${site.url}`.toLowerCase()
  return (
    text.includes("newapi") ||
    text.includes("sub2api") ||
    text.includes("oneapi") ||
    text.includes("veloera") ||
    text.includes("副站")
  )
}

export function isOwnedAccountPoolSite(site: OwnedSite) {
  return site.enabled && isAccountPoolSite(site)
}

export function ownedPoolKindLabel(site: OwnedSite) {
  const kind = String(site.site_kind || "").toLowerCase()
  if (kind === "cpa") return "CPA"
  if (kind === "codex2api") return "Codex2API"
  return kind ? kind.toUpperCase() : "自建号池"
}

export function channelBelongsToSite(channel: Channel, site: OwnedSite) {
  return channel.instance_id === `site:${site.id}`
}

export function isBusinessCostUnverified(item: OHLaoBusinessAnalysisItem) {
  return item.profit_comparable === false || Boolean(item.cost_disputed) || Boolean(item.cost_coverage_incomplete)
}

export function todayMargin(billing: OHLaoRateMonitorBilling | undefined, channels: OHLaoBusinessAnalysisItem[] | null | undefined) {
  // Older snapshots only carry the per-channel verification flags.
  const safeChannels = Array.isArray(channels) ? channels : []
  const count = billing?.unverified_cost_channels ?? safeChannels.filter(isBusinessCostUnverified).length
  const costNotice = count > 0 ? `${count} 个渠道成本未齐` : billing?.profit_verified === false ? "成本未核定" : null
  return { costNotice, profitRate: costNotice ? null : billing?.today_profit_rate ?? null }
}

export function businessProfitTextClass(value: number) {
  if (value < -0.000001) return "text-danger"
  if (value > 0.000001) return "text-success"
  return "text-muted-foreground"
}

export function formatRatio(value: number | null | undefined) {
  if (value == null || Number.isNaN(value)) return "-"
  return Number(value).toFixed(4).replace(/\.?0+$/, "")
}

export function formatRatioRange(values: number[]) {
  if (values.length === 0) return "-"
  if (values.length === 1) return formatRatio(values[0])
  return `${formatRatio(values[0])}~${formatRatio(values[values.length - 1])}`
}

export function formatPercent(value: number | null | undefined) {
  if (value == null || Number.isNaN(value)) return "-"
  return `${(value * 100).toFixed(1)}%`
}

export function formatMargin(value: number | null | undefined) {
  if (value == null || Number.isNaN(value)) return "未匹配"
  if (Math.abs(value) < 0.0001) return "持平"
  return `${value > 0 ? "+" : ""}${formatRatio(value)}`
}

export function marginToneClass(value: number | null | undefined) {
  if (value == null || Number.isNaN(value)) return "bg-muted text-muted-foreground"
  if (value < -0.0001) return "bg-danger/10 text-danger"
  if (Math.abs(value) < 0.0001) return "bg-brand/10 text-brand"
  return "bg-success/10 text-success"
}

export function isRateMonitorEntryActive(entry: OHLaoRateMonitorEntry) {
  return entry.schedulable && entry.channel_monitor_enabled !== false && entry.rate_guard_exempt !== true
}

export function isRateMonitorEntryInverted(entry: OHLaoRateMonitorEntry) {
  return entry.margin != null && entry.margin < -0.0001
}

export function rateEntryMarginToneClass(entry: OHLaoRateMonitorEntry) {
  if (isRateMonitorEntryInverted(entry) && !isRateMonitorEntryActive(entry)) {
    return "bg-muted text-muted-foreground"
  }
  return marginToneClass(entry.margin)
}
