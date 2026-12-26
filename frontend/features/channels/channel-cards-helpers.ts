import { decimal, money } from "@/lib/format"
import { safeStorageGet } from "@/lib/utils"
import type { ProgressEvent } from "@/lib/sync-stream"
import type { Channel, RateChangeLog } from "@/lib/api-types"

export type Status = "healthy" | "low" | "failed" | "idle"
export type GroupSortMode = "channel-asc" | "channel-desc" | "ratio-asc" | "ratio-desc"
export type ChannelQuickFilter = "all" | "low" | "depleted" | "failed" | "paused" | "unfetched"
export type ChannelSortMode =
  | "risk"
  | "balance-desc"
  | "balance-asc"
  | "today-cost-desc"
  | "total-cost-desc"
  | "name-asc"
  | "manual"

export const CHANNEL_PAGE_SIZE_KEY = "ohlao_ops_channel_page_size_v1"
export const CHANNEL_SORT_KEY = "ohlao_ops_channel_sort_v1"
export const channelPageSizeOptions = [6, 9, 12, 18, 50]
const validChannelSortModes: ChannelSortMode[] = [
  "risk",
  "balance-desc",
  "balance-asc",
  "today-cost-desc",
  "total-cost-desc",
  "name-asc",
  "manual",
]

export function readChannelPageSize(): number {
  const stored = safeStorageGet(CHANNEL_PAGE_SIZE_KEY)
  if (stored === "all" || stored === "0") return 0
  const value = Number(stored)
  return channelPageSizeOptions.includes(value) ? value : 6
}

export function readChannelSortMode(): ChannelSortMode {
  const stored = safeStorageGet(CHANNEL_SORT_KEY) as ChannelSortMode | null
  return stored && validChannelSortModes.includes(stored) ? stored : "risk"
}

export function normalizeSearchableSite(raw: string): string {
  return raw
    .trim()
    .toLowerCase()
    .replace(/^https?:\/\//, "")
    .replace(/\/+$/, "")
}

export function matchesChannelSearch(channel: Channel, rawQuery: string): boolean {
  const q = rawQuery.trim().toLowerCase()
  if (!q) return true
  const normalizedQ = normalizeSearchableSite(q)
  if (channel.name.toLowerCase().includes(q)) return true
  if (channel.username && channel.username.toLowerCase().includes(q)) return true
  if (channel.user_id && channel.user_id.toLowerCase().includes(q)) return true
  const targets = [channel.site_url, ...(channel.url_aliases ?? [])]
  for (const raw of targets) {
    if (!raw) continue
    const lower = raw.toLowerCase()
    if (lower.includes(q)) return true
    if (normalizedQ && normalizeSearchableSite(raw).includes(normalizedQ)) return true
  }
  return false
}

export function matchesChannelQuickFilter(channel: Channel, filter: ChannelQuickFilter): boolean {
  switch (filter) {
    case "all":
      return true
    case "low":
      return channel.monitor_enabled && isLowBalance(channel)
    case "depleted":
      return channel.monitor_enabled && channel.last_balance != null && channel.last_balance <= 0
    case "failed":
      return channel.monitor_enabled && Boolean(channel.last_error)
    case "paused":
      return !channel.monitor_enabled
    case "unfetched":
      return channel.monitor_enabled && !channel.last_error && channel.last_balance == null && channel.type !== "api_compat"
  }
}

function compareNullableNumber(a: number | null | undefined, b: number | null | undefined, dir: "asc" | "desc"): number {
  const aMissing = a == null || !Number.isFinite(a)
  const bMissing = b == null || !Number.isFinite(b)
  if (aMissing && bMissing) return 0
  if (aMissing) return 1
  if (bMissing) return -1
  return dir === "desc" ? b - a : a - b
}

function compareStableTail(a: Channel, b: Channel): number {
  return a.name.localeCompare(b.name, "zh-CN") || a.id - b.id
}

export function compareChannelsByMode(
  a: Channel,
  b: Channel,
  mode: ChannelSortMode,
  changes: Map<number, number>,
): number {
  switch (mode) {
    case "balance-desc":
      return compareNullableNumber(a.last_balance, b.last_balance, "desc") || compareStableTail(a, b)
    case "balance-asc":
      return compareNullableNumber(a.last_balance, b.last_balance, "asc") || compareStableTail(a, b)
    case "today-cost-desc":
      return compareNullableNumber(a.today_cost, b.today_cost, "desc") || compareStableTail(a, b)
    case "total-cost-desc":
      return compareNullableNumber(a.total_cost, b.total_cost, "desc") || compareStableTail(a, b)
    case "name-asc":
      return compareStableTail(a, b)
    case "manual":
      return a.sort_order - b.sort_order || compareStableTail(a, b)
    case "risk":
    default:
      return compareChannels(a, b, changes) || a.id - b.id
  }
}

export function statusOf(c: Channel): Status {
  if (c.last_error) return "failed"
  if (c.last_balance == null) return c.type === "api_compat" ? "healthy" : "idle"
  if (c.balance_threshold > 0 && c.last_balance < c.balance_threshold) return "low"
  return "healthy"
}

export function startOfLocalDay() {
  const value = new Date()
  value.setHours(0, 0, 0, 0)
  return value.getTime()
}

export function latestChannelChanges(changes: RateChangeLog[]) {
  const start = startOfLocalDay()
  const latest = new Map<number, number>()
  for (const change of changes) {
    const changedAt = new Date(change.changed_at).getTime()
    if (!Number.isFinite(changedAt) || changedAt < start) continue
    latest.set(change.channel_id, Math.max(latest.get(change.channel_id) ?? 0, changedAt))
  }
  return latest
}

export function isLowBalance(channel: Channel) {
  return channel.last_balance != null
    && channel.balance_threshold > 0
    && channel.last_balance < channel.balance_threshold
}

export function formatBalanceDetailSummary(channel: Channel): string {
  const detail = channel.balance_detail
  if (!detail) return ""
  const parts: string[] = []
  if (detail.included_usd != null) {
    parts.push(
      detail.allowance_usd != null && detail.allowance_usd > 0
        ? `套餐 ${money(detail.included_usd)}/${money(detail.allowance_usd)}`
        : `套餐 ${money(detail.included_usd)}`,
    )
  }
  if (detail.purchased_usd != null) {
    parts.push(`充值 ${money(detail.purchased_usd)}`)
  }
  if (detail.session_remaining_pct != null) {
    parts.push(`会话余 ${Math.round(detail.session_remaining_pct)}%`)
  }
  if (detail.weekly_remaining_pct != null) {
    parts.push(`周余 ${Math.round(detail.weekly_remaining_pct)}%`)
  }
  return parts.join(" · ")
}

export function channelSortRank(channel: Channel, changedToday: boolean) {
  if (!channel.monitor_enabled) return 5
  if (isLowBalance(channel)) return 0
  if (channel.last_error) return 4
  if (changedToday) return 1
  if (statusOf(channel) === "healthy") return 2
  return 3
}

export function compareChannels(a: Channel, b: Channel, changes: Map<number, number>) {
  const aChanged = changes.has(a.id)
  const bChanged = changes.has(b.id)
  const rankDiff = channelSortRank(a, aChanged) - channelSortRank(b, bChanged)
  if (rankDiff !== 0) return rankDiff

  const changeDiff = (changes.get(b.id) ?? 0) - (changes.get(a.id) ?? 0)
  if (changeDiff !== 0) return changeDiff

  if (isLowBalance(a) && isLowBalance(b)) {
    const aRatio = (a.last_balance ?? 0) / Math.max(a.balance_threshold, 0.000001)
    const bRatio = (b.last_balance ?? 0) / Math.max(b.balance_threshold, 0.000001)
    if (aRatio !== bRatio) return aRatio - bRatio
  }

  return a.sort_order - b.sort_order || a.name.localeCompare(b.name, "zh-CN")
}

export const statusMap: Record<Status, { label: string; tone: "success" | "warning" | "danger" | "neutral" }> = {
  healthy: { label: "正常", tone: "success" },
  low: { label: "低余额", tone: "warning" },
  failed: { label: "异常", tone: "danger" },
  idle: { label: "尚未采集", tone: "neutral" },
}


export function rechargeMultiplierTip(c: Channel) {
  const mode = c.recharge_multiplier_mode === "multiply" ? "余额 × 倍率" : "余额 / 倍率"
  if (c.recharge_multiplier != null && c.recharge_multiplier > 0) {
    return `充值倍率：${decimal(c.recharge_multiplier, 4)}（${mode}）`
  }
  return `充值倍率：跟随上游（${mode}）`
}

/** ratioDotAndValue 按倍率输出克制色点与等宽数值色（单一中性芯片，避免绿框套蓝框的塑料贴纸感）。 */
export function ratioToneParts(r: number): { dot: string; value: string } {
  if (r <= 0.8) return { dot: "bg-success", value: "text-success" }
  if (r > 2) return { dot: "bg-danger", value: "text-danger" }
  if (r > 1.2) return { dot: "bg-warning", value: "text-warning" }
  return { dot: "bg-muted-foreground/55", value: "text-foreground" }
}


export interface ChannelSyncState {
  running: boolean
  events: ProgressEvent[]
  latest: ProgressEvent | null
  finalOk: boolean | null
  fading: boolean
}

export function emptySyncState(): ChannelSyncState {
  return { running: false, events: [], latest: null, finalOk: null, fading: false }
}

export interface BulkSyncState {
  running: boolean
  completed: number
  total: number
}

export const stageLabel: Record<ProgressEvent["stage"], string> = {
  captcha: "打码",
  session: "会话",
  login: "登录",
  balance: "余额",
  cost: "成本",
  subscription: "订阅",
  rates: "倍率",
  health: "检查",
  done: "完成",
  error: "失败",
}

const stageOrder: Record<ProgressEvent["stage"], number> = {
  captcha: 1,
  session: 2,
  login: 3,
  balance: 4,
  cost: 5,
  subscription: 6,
  rates: 7,
  health: 8,
  done: 9,
  error: 9,
}

/** 按 stage 去重，每个 stage 只留最后一条事件（"在做中→完成"会被覆盖成完成态）。 */
export function deriveSteps(events: ProgressEvent[]): ProgressEvent[] {
  const byStage = new Map<ProgressEvent["stage"], ProgressEvent>()
  for (const ev of events) byStage.set(ev.stage, ev)
  return [...byStage.values()].sort((a, b) => stageOrder[a.stage] - stageOrder[b.stage])
}


const VALID_CHANNEL_QUICK_FILTERS = new Set<ChannelQuickFilter>(["all", "low", "depleted", "failed", "paused", "unfetched"])

export function parseChannelQuickFilter(raw: string | null): ChannelQuickFilter {
  const val = (raw ?? "").trim() as ChannelQuickFilter
  return VALID_CHANNEL_QUICK_FILTERS.has(val) ? val : "all"
}

