import { relativeTime } from "@/lib/format"
import { cn } from "@/lib/utils"
import type { OHLaoSchedulerAccount, OHLaoSchedulerGroup, OwnedPoolAccountLedgerItem, OwnedSite } from "@/lib/api-types"

export type StatusTone = "success" | "warning" | "danger" | "idle"
export type StatusFilter = "all" | "attention" | "healthy" | "paused"

export interface MonitorStatusRow {
  id: string
  kind: "sub2api" | "owned"
  name: string
  subline: string
  sourceLabel: string
  statusLabel: string
  tone: StatusTone
  refreshedAt?: string | null
  groups: string[]
  availability?: number
  errorRate?: number
  ttftMs?: number | null
  latencyMs?: number | null
  requests?: number
  errors?: number
  errorText?: string
  note?: string
  account?: OHLaoSchedulerAccount
  site?: OwnedSite
}

export interface AccountGroupStatus {
  id: string
  name: string
  rateMultiplier?: number
  tone: StatusTone
  statusLabel: string
  rows: MonitorStatusRow[]
  activeRows: MonitorStatusRow[]
  pausedRows: MonitorStatusRow[]
  attentionRows: MonitorStatusRow[]
  channelGroups: AccountGroupChannel[]
  requests: number
  errors: number
  errorRate: number
  availability: number
  ttftMs?: number | null
  concurrency: number
  refreshedAt?: string | null
}

export interface AccountGroupChannel {
  name: string
  rows: MonitorStatusRow[]
  tone: StatusTone
}


export function accountErrorRatePercent(account: OHLaoSchedulerAccount) {
  if (Number.isFinite(account.error_rate_1h)) {
    return clampPercent(account.error_rate_1h > 1 ? account.error_rate_1h : account.error_rate_1h * 100)
  }
  if (account.requests_1h <= 0) return 0
  return clampPercent((account.errors_1h / account.requests_1h) * 100)
}

export function accountAvailabilityPercent(account: OHLaoSchedulerAccount) {
  if (account.requests_1h > 0) return clampPercent(100 - accountErrorRatePercent(account))
  if (account.errors_1h > 0) return 0
  if (!account.schedulable || accountCooldownText(account)) return 0
  return 100
}

export function buildMonitorStatusRows(accounts: OHLaoSchedulerAccount[], sites: OwnedSite[]) {
  return [
    ...accounts.map(sub2apiStatusRow),
    ...sites.map(ownedSiteStatusRow),
  ].sort(compareStatusRows)
}

export function sub2apiStatusRow(account: OHLaoSchedulerAccount): MonitorStatusRow {
  const coolingText = accountCooldownText(account)
  const recentErrorText = accountRecentErrorText(account)
  const currentAccountErrorText = !account.schedulable ? account.error_message : ""
  const errorRate = accountErrorRatePercent(account)
  const availability = accountAvailabilityPercent(account)
  const tone = accountOverallTone(account, availability, errorRate)
  const statusLabel = accountStatusLabel(account, tone, coolingText)
  const performanceText = accountPerformanceText(account, availability, errorRate)
  const errorText = coolingText || recentErrorText || currentAccountErrorText || performanceText
  const source = account.platform || "Sub2API"
  return {
    id: `sub2api:${account.id}`,
    kind: "sub2api",
    name: account.name,
    subline: `#${account.id} · ${source} · 并发 ${account.concurrency}`,
    sourceLabel: "Sub2API",
    statusLabel,
    tone,
    refreshedAt: account.updated_at || (isRecentTime(account.latest_error_at) ? account.latest_error_at : undefined),
    groups: account.groups.length > 0 ? account.groups : account.channels,
    availability,
    errorRate,
    ttftMs: account.ttft_p50_ms,
    requests: account.requests_1h,
    errors: account.errors_1h,
    errorText,
    note: errorText
      ? undefined
      : account.errors_1h > 0
        ? `近 1 小时记录到 ${account.errors_1h} 个错误，暂无新的错误详情`
        : "近 1 小时没有记录到异常",
    account,
  }
}

export function buildAccountGroupStatuses(accounts: OHLaoSchedulerAccount[], catalog: OHLaoSchedulerGroup[] = []): AccountGroupStatus[] {
  const grouped = new Map<string, { rows: MonitorStatusRow[]; rateMultiplier?: number }>()

  for (const group of catalog) {
    const name = group.name.trim()
    if (!name) continue
    const bucket = grouped.get(name) ?? { rows: [] }
    if (Number.isFinite(group.rate_multiplier)) bucket.rateMultiplier = group.rate_multiplier
    grouped.set(name, bucket)
  }

  for (const account of accounts) {
    const row = sub2apiStatusRow(account)
    for (const groupName of accountGroupNames(account)) {
      const bucket = grouped.get(groupName) ?? { rows: [] }
      const accountRate = account.group_rates.find((rate) => rate.name.trim() === groupName)?.rate_multiplier
      if (bucket.rateMultiplier == null && Number.isFinite(accountRate)) bucket.rateMultiplier = accountRate
      bucket.rows.push(row)
      grouped.set(groupName, bucket)
    }
  }

  return Array.from(grouped.entries())
    .map(([name, bucket]) => buildAccountGroupStatus(name, bucket.rows, bucket.rateMultiplier))
    .sort((a, b) => toneWeight(b.tone) - toneWeight(a.tone) || b.attentionRows.length - a.attentionRows.length || b.rows.length - a.rows.length || a.name.localeCompare(b.name))
}

export function buildAccountGroupStatus(name: string, rows: MonitorStatusRow[], rateMultiplier?: number): AccountGroupStatus {
  const sortedRows = [...rows].sort(compareStatusRows)
  const activeRows = sortedRows.filter(isMonitorStatusRowActive)
  const pausedRows = sortedRows.filter((row) => !isMonitorStatusRowEnabled(row))
  const attentionRows = activeRows.filter((row) => row.tone !== "success")
  const metricRows = activeRows.length > 0 ? activeRows : sortedRows
  const requests = metricRows.reduce((sum, row) => sum + (row.requests ?? 0), 0)
  const errors = metricRows.reduce((sum, row) => sum + (row.errors ?? 0), 0)
  const errorRate = requests > 0 ? clampPercent((errors / requests) * 100) : errors > 0 ? 100 : 0
  const availability = activeRows.length === 0
    ? 0
    : requests > 0
      ? clampPercent(100 - errorRate)
      : errors > 0 ? 0 : 100
  const ttftMs = maxMetric(metricRows.map((row) => row.ttftMs))
  const concurrency = activeRows
    .filter((row) => row.tone !== "danger")
    .reduce((sum, row) => sum + (row.account?.concurrency ?? 0), 0)
  const channelGroups = buildAccountGroupChannels(sortedRows)
  const tone = sortedRows.length === 0 ? "idle" : accountGroupTone({ activeRows, attentionRows, availability, errorRate, ttftMs })

  return {
    id: `group:${name}`,
    name,
    rateMultiplier,
    tone,
    statusLabel: accountGroupStatusLabel(tone, activeRows.length, attentionRows.length),
    rows: sortedRows,
    activeRows,
    pausedRows,
    attentionRows,
    channelGroups,
    requests,
    errors,
    errorRate,
    availability,
    ttftMs,
    concurrency,
    refreshedAt: newestRowTime(sortedRows),
  }
}

export function buildAccountGroupChannels(rows: MonitorStatusRow[]): AccountGroupChannel[] {
  const grouped = new Map<string, MonitorStatusRow[]>()
  for (const row of rows) {
    const channelName = row.account ? accountChannelLabel(row.account) : row.sourceLabel
    grouped.set(channelName, [...(grouped.get(channelName) ?? []), row])
  }
  return Array.from(grouped.entries())
    .map(([name, channelRows]) => {
      const sortedRows = [...channelRows].sort(compareStatusRows)
      const activeRows = sortedRows.filter(isMonitorStatusRowActive)
      const tone: StatusTone = activeRows.length > 0 ? worstTone(activeRows.map((row) => row.tone)) : "warning"
      return {
        name,
        rows: sortedRows,
        tone,
      }
    })
    .sort((a, b) => toneWeight(b.tone) - toneWeight(a.tone) || b.rows.length - a.rows.length || a.name.localeCompare(b.name))
}

export function accountGroupTone({
  activeRows,
  attentionRows,
  availability,
  errorRate,
  ttftMs,
}: {
  activeRows: MonitorStatusRow[]
  attentionRows: MonitorStatusRow[]
  availability: number
  errorRate: number
  ttftMs?: number | null
}): StatusTone {
  const dangerRows = attentionRows.filter((row) => row.tone === "danger")
  const healthyRows = activeRows.filter((row) => row.tone === "success")
  if (activeRows.length === 0) return "warning"
  if ((dangerRows.length > 0 && healthyRows.length === 0) || availability < 90 || errorRate >= 10) return "danger"
  if (dangerRows.length > 0 || attentionRows.length > 0 || availability < 98 || errorRate > 1 || (ttftMs ?? 0) > 6_000) return "warning"
  return "success"
}

export function accountGroupStatusLabel(tone: StatusTone, activeCount: number, attentionCount: number) {
  if (activeCount === 0) return "无调用"
  if (tone === "danger") return "异常"
  if (attentionCount > 0) return "有异常"
  if (tone === "warning") return "关注"
  return "正常"
}

export function accountGroupNames(account: OHLaoSchedulerAccount) {
  const names = account.groups.length > 0 ? account.groups : account.channels
  const unique = Array.from(new Set(names.map((item) => item.trim()).filter(Boolean)))
  return unique.length > 0 ? unique : ["未分组"]
}

export function accountChannelLabel(account: OHLaoSchedulerAccount) {
  if (account.channels.length > 0) return account.channels.join(" / ")
  if (account.base_url) return hostLabel(account.base_url)
  return account.platform || "OpenAI"
}

export function hostLabel(raw: string) {
  try {
    return new URL(raw).host || raw
  } catch {
    return raw
  }
}

export function accountOverallTone(account: OHLaoSchedulerAccount, availability: number, errorRate: number): StatusTone {
  const ttft = account.ttft_p50_ms ?? 0
  const coolingText = accountCooldownText(account)
  if (!account.schedulable || coolingText) return "warning"
  if (account.requests_1h === 0 && account.errors_1h > 0) return "danger"
  if (availability < 90 || errorRate >= 10 || ttft > 12_000) return "danger"
  if (availability < 98 || errorRate > 1 || ttft > 6_000) return "warning"
  return "success"
}

export function accountStatusLabel(account: OHLaoSchedulerAccount, tone: StatusTone, coolingText: string) {
  if (!account.schedulable) return "已暂停"
  if (coolingText) return "冷却中"
  if (tone === "danger") return "异常"
  if (tone === "warning") return "关注"
  return "正常"
}

export function accountPerformanceText(account: OHLaoSchedulerAccount, availability: number, errorRate: number) {
  if (!account.schedulable) return ""
  const ttft = account.ttft_p50_ms ?? 0
  if (account.requests_1h === 0 && account.errors_1h > 0) {
    return `近 1 小时没有成功请求，但记录到 ${account.errors_1h} 个错误`
  }
  if (availability < 90) return `可用性偏低：${formatPercent(availability)}`
  if (errorRate >= 10) return `错误率偏高：${formatPercent(errorRate)}`
  if (ttft > 12_000) return `首响应过慢：${formatMs(ttft)}，超过异常阈值 12000ms`
  if (ttft > 6_000) return `首响应偏慢：${formatMs(ttft)}，超过关注阈值 6000ms`
  if (errorRate > 1) return `错误率需关注：${formatPercent(errorRate)}`
  return ""
}

export function ownedSiteStatusRow(site: OwnedSite): MonitorStatusRow {
  const disabled = !site.enabled
  const statusMismatch = site.last_status != null && site.last_status !== site.expected_status
  const hasError = Boolean(site.last_error || site.last_pool_error || statusMismatch)
  const stale = isStaleStatus(site.last_checked_at || site.last_pool_checked_at || site.updated_at)
  const tone: StatusTone = hasError ? "danger" : disabled || stale ? "warning" : "success"
  const type = accountPoolTypeLabel(site)
  return {
    id: `owned:${site.id}`,
    kind: "owned",
    name: site.name,
    subline: `${type} · ${site.url}`,
    sourceLabel: type,
    statusLabel: disabled ? "已停用" : hasError ? "异常" : stale ? "待刷新" : "正常",
    tone,
    refreshedAt: site.last_pool_checked_at || site.last_checked_at || site.updated_at,
    groups: [type],
    availability: hasError || disabled ? 0 : 100,
    errorRate: hasError ? 100 : 0,
    latencyMs: site.last_latency_ms,
    errorText: site.last_pool_error || site.last_error || (statusMismatch ? `状态码 ${site.last_status}，期望 ${site.expected_status}` : undefined),
    note: hasError ? undefined : "入口检测正常",
    site,
  }
}

export function statusRowTime(row: MonitorStatusRow) {
  if (!row.refreshedAt) return 0
  const time = new Date(row.refreshedAt).getTime()
  return Number.isFinite(time) ? time : 0
}

export function compareStatusRows(a: MonitorStatusRow, b: MonitorStatusRow) {
  return toneWeight(b.tone) - toneWeight(a.tone) || statusRowTime(b) - statusRowTime(a) || a.name.localeCompare(b.name)
}

export function newestRowTime(rows: MonitorStatusRow[]) {
  let latest: string | null = null
  let latestTime = 0
  for (const row of rows) {
    const time = statusRowTime(row)
    if (time > latestTime) {
      latestTime = time
      latest = row.refreshedAt ?? null
    }
  }
  return latest
}

export function maxMetric(values: Array<number | null | undefined>) {
  const safe = values.filter((value): value is number => value != null && Number.isFinite(value))
  if (safe.length === 0) return null
  return Math.max(...safe)
}

export function worstTone(tones: StatusTone[]) {
  if (tones.includes("danger")) return "danger"
  if (tones.includes("warning")) return "warning"
  return "success"
}

export function toneWeight(tone: StatusTone) {
  if (tone === "danger") return 3
  if (tone === "warning") return 2
  if (tone === "idle") return 0
  return 1
}

export function isStaleStatus(value?: string | null) {
  if (!value) return true
  const time = new Date(value).getTime()
  if (!Number.isFinite(time)) return true
  return Date.now() - time > 30 * 60 * 1000
}

export function isFutureTime(value?: string | null) {
  const time = parseTimeMs(value)
  return time != null && time > Date.now()
}

export function isRecentTime(value?: string | null, maxAgeMs = 60 * 60 * 1000) {
  const time = parseTimeMs(value)
  if (time == null) return false
  const age = Date.now() - time
  return age >= 0 && age <= maxAgeMs
}

export function parseTimeMs(value?: string | null) {
  if (!value) return null
  const time = new Date(value).getTime()
  return Number.isFinite(time) ? time : null
}

export function toneDotClass(tone: StatusTone) {
  if (tone === "danger") return "bg-danger"
  if (tone === "warning") return "bg-warning"
  if (tone === "idle") return "bg-muted-foreground/40"
  return "bg-success"
}

export function toneBadgeClass(tone: StatusTone) {
  if (tone === "danger") return "border-danger/30 bg-danger/5 text-danger"
  if (tone === "warning") return "border-warning/30 bg-warning/5 text-warning"
  if (tone === "idle") return "border-muted-foreground/20 bg-muted/30 text-muted-foreground"
  return "border-success/30 bg-success/5 text-success"
}

export function toneTextClass(tone: StatusTone) {
  if (tone === "danger") return "text-danger"
  if (tone === "warning") return "text-warning"
  if (tone === "idle") return "text-muted-foreground"
  return "text-success"
}

export function healthCardClass(tone: StatusTone) {
  if (tone === "danger") return "border-danger/25 bg-danger/[0.03]"
  if (tone === "warning") return "border-warning/25 bg-warning/[0.03]"
  if (tone === "idle") return "border-border bg-muted/[0.18] text-muted-foreground"
  return "border-border"
}

export function healthIconClass(tone: StatusTone) {
  if (tone === "danger") return "bg-danger/10 text-danger"
  if (tone === "warning") return "bg-warning/10 text-warning"
  if (tone === "idle") return "bg-muted text-muted-foreground"
  return "bg-success/10 text-success"
}

export function healthBarsForRow(row: MonitorStatusRow): StatusTone[] {
  const bars: StatusTone[] = Array(60).fill("success")
  const errorRate = row.errorRate ?? 0
  const badCount = row.requests && row.requests > 0
    ? Math.min(24, Math.round((errorRate / 100) * 60))
    : row.tone === "danger" ? 10 : 0
  const warningCount = row.tone === "warning"
    ? Math.max(3, Math.min(14, Math.round((100 - (row.availability ?? 100)) / 100 * 60)))
    : 0

  placeBarTones(bars, "warning", warningCount)
  placeBarTones(bars, "danger", badCount)
  if (row.tone === "danger" && badCount === 0) placeBarTones(bars, "danger", 8)
  return bars
}

export function placeBarTones(bars: StatusTone[], tone: StatusTone, count: number) {
  if (count <= 0) return
  for (let i = 0; i < count; i += 1) {
    const index = Math.min(59, Math.floor(((i + 1) * bars.length) / (count + 1)))
    bars[index] = tone
  }
}

export function clampPercent(value: number) {
  if (!Number.isFinite(value)) return 0
  return Math.min(100, Math.max(0, value))
}

export function formatPercent(value: number) {
  const safe = clampPercent(value)
  if (safe >= 99.95) return "100%"
  if (safe < 10 && safe > 0) return `${safe.toFixed(1)}%`
  return `${Math.round(safe)}%`
}

export function accountCooldownText(account: OHLaoSchedulerAccount) {
  if (isFutureTime(account.temp_unschedulable_until)) {
    return `${account.temp_unschedulable_reason || "临时不可调度"} · ${relativeTime(account.temp_unschedulable_until)}`
  }
  if (isFutureTime(account.rate_limit_reset_at)) return `限流恢复 · ${relativeTime(account.rate_limit_reset_at)}`
  if (isFutureTime(account.overload_until)) return `过载保护 · ${relativeTime(account.overload_until)}`
  return ""
}

export function accountRecentErrorText(account: OHLaoSchedulerAccount) {
  if (!account.latest_error_message) return ""
  if (!isRecentTime(account.latest_error_at)) return ""
  return account.latest_error_message
}

export function formatMs(value?: number | null) {
  if (value == null || !Number.isFinite(value)) return "-"
  return `${Math.round(value)}ms`
}

export function formatRateMultiplier(value: number) {
  if (!Number.isFinite(value)) return "-"
  return value.toLocaleString("en-US", { maximumFractionDigits: 3 })
}

export function formatCompactNumber(value?: number | null) {
  if (value == null || !Number.isFinite(value)) return "0"
  return new Intl.NumberFormat("zh-CN", { notation: "compact", maximumFractionDigits: 1 }).format(value)
}

export const OPEN_SOURCE_POOL_KINDS = [
  "sub2api",
  "newapi",
  "oneapi",
  "veloera",
  "codex2api",
  "cpa",
  "claude_relay",
  "litellm",
  "gptload",
  "openai_pool",
] as const

const DEDICATED_POOL_KINDS = new Set([
  "codex2api",
  "cpa",
  "claude_relay",
  "litellm",
  "gptload",
  "openai_pool",
])

export function isAccountPoolSite(site: OwnedSite) {
  const role = String(site.site_role || "").toLowerCase()
  if (role === "pool") return true
  if (role === "site") return false
  const kind = String(site.site_kind || "").toLowerCase()
  if (DEDICATED_POOL_KINDS.has(kind)) return true
  const text = `${site.name} ${site.url}`.toLowerCase()
  if (text.includes("副站") || text.includes("主站") || text.includes("实例")) {
    return false
  }
  return (
    text.includes("号池") ||
    text.includes("pool") ||
    text.includes("codex2api") ||
    text.includes("codex2api-health") ||
    text.includes("cpa") ||
    text.includes("cli-proxy") ||
    text.includes("cliproxy") ||
    text.includes("claude-relay") ||
    text.includes("litellm") ||
    text.includes("gpt-load") ||
    text.includes("gptload") ||
    text.includes("chat2api") ||
    text.includes("voapi")
  )
}

export function accountPoolTypeLabel(site: OwnedSite) {
  const kind = String(site.site_kind || "").toLowerCase()
  switch (kind) {
    case "sub2api":
      return "Sub2API"
    case "newapi":
      return "NewAPI"
    case "oneapi":
      return "One-API / Hub"
    case "veloera":
      return "Veloera"
    case "codex2api":
      return "Codex2API"
    case "cpa":
      return "CPA / CLIProxy"
    case "claude_relay":
      return "Claude-Relay"
    case "litellm":
      return "LiteLLM"
    case "gptload":
      return "GPT-Load"
    case "openai_pool":
      return "OpenAI 兼容池"
  }
  const text = `${site.name} ${site.url}`.toLowerCase()
  if (text.includes("codex2api") || text.includes("codex2api-health")) return "Codex2API"
  if (text.includes("cpa") || text.includes("cli-proxy") || text.includes("cliproxy")) return "CPA / CLIProxy"
  if (text.includes("veloera")) return "Veloera"
  if (text.includes("one-api") || text.includes("oneapi") || text.includes("one-hub")) return "One-API / Hub"
  if (text.includes("claude-relay")) return "Claude-Relay"
  if (text.includes("litellm")) return "LiteLLM"
  if (text.includes("gpt-load") || text.includes("gptload")) return "GPT-Load"
  if (text.includes("newapi")) return "NewAPI"
  if (text.includes("sub2api")) return "Sub2API"
  return "独立号池"
}

export function isMonitorStatusRowEnabled(row: MonitorStatusRow) {
  if (row.account) return row.account.schedulable
  if (row.site) return row.site.enabled
  return true
}

export function isMonitorStatusRowActive(row: MonitorStatusRow) {
  if (!isMonitorStatusRowEnabled(row)) return false
  if (row.account) return hasMonitorStatusSample(row)
  return true
}

export function hasMonitorStatusSample(row: MonitorStatusRow) {
  if (row.account) return (row.requests ?? 0) + (row.errors ?? 0) > 0
  return true
}

export function ledgerToneClass(tone: "brand" | "success" | "warning" | "danger") {
  if (tone === "success") return "text-success"
  if (tone === "warning") return "text-warning"
  if (tone === "danger") return "text-danger"
  return "text-foreground"
}
