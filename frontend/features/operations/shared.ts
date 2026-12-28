import {
  businessProfitTextClass,
  formatCompactNumber,
  formatPercent,
  isBusinessCostUnverified,
  todayMargin,
  type BillingRangeKey,
} from "@/entities/accounting"
import {
  buildManagedSites,
  channelBelongsToSite,
  inferSiteType,
  isAccountPoolSite,
  isOwnedAccountPoolSite,
  isPlatformSite,
  ownedPoolKindLabel,
  type ManagedSiteKind,
  type ManagedSiteType,
  type ManagedSiteView,
} from "@/entities/workspace"
import type {
  OHLaoRateMonitorBilling,
  OHLaoRateMonitorEntry,
  UpstreamAnnouncement,
} from "@/lib/api-types"

export {
  buildManagedSites,
  businessProfitTextClass,
  channelBelongsToSite,
  formatCompactNumber,
  formatPercent,
  inferSiteType,
  isAccountPoolSite,
  isBusinessCostUnverified,
  isOwnedAccountPoolSite,
  isPlatformSite,
  ownedPoolKindLabel,
  todayMargin,
  type BillingRangeKey,
  type ManagedSiteKind,
  type ManagedSiteType,
  type ManagedSiteView,
}

export type RateGridColumnCount = "2" | "3" | "4" | "5" | "6"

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

export function formatRatio(value: number | null | undefined) {
  if (value == null || Number.isNaN(value)) return "-"
  return Number(value).toFixed(4).replace(/\.?0+$/, "")
}

export function formatRatioRange(values: number[]) {
  if (values.length === 0) return "-"
  if (values.length === 1) return formatRatio(values[0])
  return `${formatRatio(values[0])}~${formatRatio(values[values.length - 1])}`
}

export function formatMargin(value: number | null | undefined) {
  if (value == null || Number.isNaN(value)) return "未匹配"
  if (Math.abs(value) < 0.0001) return "持平"
  return `${value > 0 ? "+" : ""}${formatRatio(value)}`
}

export function marginToneClass(value: number | null | undefined) {
  if (value == null || Number.isNaN(value)) return "border border-border/60 bg-muted text-muted-foreground"
  if (value < -0.0001) return "border border-[var(--ops-status-danger-border)] bg-[var(--ops-status-danger-bg)] text-[var(--ops-status-danger-fg)]"
  if (Math.abs(value) < 0.0001) return "border border-[var(--ui-accent-border)] bg-[var(--ui-accent-soft)] text-brand"
  return "border border-[var(--ops-status-success-border)] bg-[var(--ops-status-success-bg)] text-[var(--ops-status-success-fg)]"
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
