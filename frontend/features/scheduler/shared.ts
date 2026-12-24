import { apiFetch } from "@/lib/api"
import type { useConfirm } from "@/components/ui/confirm-dialog"
import type {
  AdaptiveDispatchMode,
  AdaptiveDispatchPreset,
  AIAdvisorAuthority,
  OHLaoRateGuardExemptionUpdate,
  OHLaoSchedulerAccount,
  OHLaoSchedulerActiveUpdate,
  OHLaoSchedulerGroup,
  OHLaoSchedulerGroupAccountCheckResult,
  OHLaoSchedulerPriorityUpdate,
  OHLaoSchedulerScheduleUpdate,
  OHLaoSchedulerSnapshot,
  SchedulerPriorityPreset,
} from "@/lib/api-types"

export type GroupMode = "group" | "channel"
export type ViewMode = "cards" | "list" | "checklist"
export type SchedulerTab = "groups" | "rates"
export type GroupRiskFilter = "all" | "issues" | "single"

export const SCHEDULER_VIEW_MODE_KEY = "ohlao_ops_scheduler_view_mode_v1"
export type ConfirmFn = ReturnType<typeof useConfirm>["confirm"]
export type SchedulerBooleanField =
  | "advanced_enabled"
  | "sticky_weighted_enabled"
  | "subscription_priority_enabled"
  | "allow_ungrouped_key_scheduling"
  | "fast_policy_force_priority"
export type SchedulerNumberField = "default_concurrency" | "lb_top_k"

export interface SchedulerStrategyDraft {
  advanced_enabled: boolean
  sticky_weighted_enabled: boolean
  subscription_priority_enabled: boolean
  allow_ungrouped_key_scheduling: boolean
  fast_policy_force_priority: boolean
  default_concurrency: string
  lb_top_k: string
  weights: Record<string, string>
}

export interface AdaptiveDispatchDraft {
  enabled: boolean
  mode: AdaptiveDispatchMode
  preset: AdaptiveDispatchPreset
  priorityProfile: "performance" | "balanced" | "profit"
  enabledGroupIds: number[]
  autoPriority: boolean
  autoPause: boolean
  autoRecover: boolean
  balanceGuardEnabled: boolean
  halfOpenProbeEnabled: boolean
  minAvailablePerGroup: string
  queueGuardEnabled: boolean
  queueDepthThreshold: string
  intervalSeconds: string
  confirmationSeconds: string
  cooldownSeconds: string
  observePriority: string
  degradedPriority: string
  openPriority: string
}

export interface AIAdvisorDraft {
  enabled: boolean
  auto_schedule: boolean
  base_url: string
  model: string
  api_key: string
  authority: AIAdvisorAuthority
  interval_minutes: string
  timeout_seconds: string
  max_output_tokens: string
  daily_token_budget: string
  confidence_threshold: string
}

export const SCHEDULER_WEIGHT_LABELS = [
  { key: "load", label: "负载" },
  { key: "queue", label: "队列" },
  { key: "ttft", label: "首Token" },
  { key: "error_rate", label: "错误率" },
  { key: "priority", label: "优先级" },
  { key: "previous_response", label: "历史响应" },
  { key: "quota_headroom", label: "额度余量" },
  { key: "reset", label: "重置时间" },
  { key: "session_sticky", label: "会话粘性" },
]

export const DEFAULT_ACCOUNT_PRIORITY_PRESETS: SchedulerPriorityPreset[] = [
  { label: "保供", priority: 1 },
  { label: "高优先", priority: 20 },
  { label: "正常", priority: 100 },
  { label: "观察", priority: 300 },
  { label: "备用", priority: 999 },
]

export const SCHEDULER_PRESETS = [
  {
    id: "balanced",
    label: "均衡",
    hint: "兼顾速度、负载与错误率",
    lbTopK: "4",
    stickyWeighted: false,
    weights: {
      load: "1",
      queue: "1",
      ttft: "1",
      error_rate: "1.2",
      priority: "0.4",
      previous_response: "0.3",
      quota_headroom: "0.8",
      reset: "0.2",
      session_sticky: "0.2",
    },
  },
  {
    id: "ttft",
    label: "首Token优先",
    hint: "把首Token延迟权重拉高",
    lbTopK: "3",
    stickyWeighted: false,
    weights: {
      load: "0.7",
      queue: "1",
      ttft: "2",
      error_rate: "0.8",
      priority: "0.3",
      previous_response: "0.2",
      quota_headroom: "0.6",
      reset: "0.2",
      session_sticky: "0.1",
    },
  },
  {
    id: "stable",
    label: "稳定优先",
    hint: "错误率、额度和重置更重",
    lbTopK: "5",
    stickyWeighted: false,
    weights: {
      load: "0.8",
      queue: "0.7",
      ttft: "0.5",
      error_rate: "2",
      priority: "0.4",
      previous_response: "0.2",
      quota_headroom: "1.2",
      reset: "1",
      session_sticky: "0.1",
    },
  },
  {
    id: "sticky",
    label: "粘性优先",
    hint: "减少会话内账号切换",
    lbTopK: "4",
    stickyWeighted: true,
    weights: {
      load: "0.6",
      queue: "0.6",
      ttft: "0.8",
      error_rate: "0.8",
      priority: "0.4",
      previous_response: "1.2",
      quota_headroom: "0.6",
      reset: "0.2",
      session_sticky: "2",
    },
  },
]

export interface AccountSection {
  name: string
  group?: OHLaoSchedulerGroup
  accounts: OHLaoSchedulerAccount[]
  main: OHLaoSchedulerAccount[]
  reserve: OHLaoSchedulerAccount[]
  blocked: OHLaoSchedulerAccount[]
  attention: OHLaoSchedulerAccount[]
  requests: number
  errors: number
  errorRate: number
  schedulable: number
  paused: number
  ttftP50?: number | null
  tone: "success" | "warning" | "danger"
}

export interface GroupAccountCheckState {
  open: boolean
  group: OHLaoSchedulerGroup | null
  running: boolean
  total: number
  completed: number
  healthy: number
  failed: number
  results: Record<number, OHLaoSchedulerGroupAccountCheckResult>
  error?: string
}

export type AccountPriorityChangeHandler = (account: OHLaoSchedulerAccount, priority: number) => void
export type AccountActiveToggleHandler = (account: OHLaoSchedulerAccount) => void
export type AccountScheduleToggleHandler = (account: OHLaoSchedulerAccount) => void
export type AccountRateGuardToggleHandler = (account: OHLaoSchedulerAccount) => void
export type AccountDeleteHandler = (account: OHLaoSchedulerAccount) => void

export interface AccountViewProps {
  section: AccountSection
  mode: GroupMode
  canWrite: boolean
  priorityPresets: SchedulerPriorityPreset[]
  savingPriorityID: number | null
  activeSavingID: number | null
  scheduleSavingID: number | null
  onPriorityChange: AccountPriorityChangeHandler
  onToggleActive: AccountActiveToggleHandler
  onToggleSchedulable: AccountScheduleToggleHandler
  rateGuardSavingID: number | null
  onToggleRateGuardExemption: AccountRateGuardToggleHandler
  onDeleteAccount?: AccountDeleteHandler
  deletingAccountID?: number | null
}

export function groupAccounts(
  items: OHLaoSchedulerAccount[],
  mode: GroupMode,
  groups: OHLaoSchedulerGroup[],
  searchQuery = "",
): AccountSection[] {
  const map = new Map<string, OHLaoSchedulerAccount[]>()
  const groupsByName = new Map<string, OHLaoSchedulerGroup>()
  const normalizedGroupName = (name?: string) => (name ?? "").trim()
  const normalizedQuery = searchQuery.trim().toLowerCase()

  if (mode === "group") {
    for (const group of groups ?? []) {
      const key = normalizedGroupName(group.name)
      if (!key) continue
      groupsByName.set(key, group)
      const matchesQuery =
        !normalizedQuery
        || key.toLowerCase().includes(normalizedQuery)
        || (group.platform || "").toLowerCase().includes(normalizedQuery)
      if (matchesQuery && !map.has(key)) {
        map.set(key, [])
      }
    }
  }

  for (const item of items ?? []) {
    const itemGroups = (item.groups ?? []).map(normalizedGroupName).filter(Boolean)
    const itemChannels = item.channels ?? []
    const keys = mode === "group"
      ? (itemGroups.length > 0 ? itemGroups : ["未分组"])
      : (itemChannels.length > 0 ? itemChannels : [item.platform || "未知渠道"])
    for (const key of keys) {
      const list = map.get(key) ?? []
      list.push(item)
      map.set(key, list)
    }
  }

  return Array.from(map.entries())
    .map(([name, accounts]) => {
      const group = mode === "group"
        ? (groupsByName.get(name) ?? (name === "未分组" ? {
            id: 0,
            name: "未分组",
            platform: "",
            status: "",
            rate_multiplier: 0,
          } : undefined))
        : undefined
      return buildAccountSection(name, accounts, group)
    })
    .sort((a, b) => sectionToneRank(b) - sectionToneRank(a) || b.errors - a.errors || b.requests - a.requests || a.name.localeCompare(b.name))
}

export function relatedNames(account: OHLaoSchedulerAccount, mode: GroupMode) {
  const names = (mode === "group" ? account.channels : account.groups) ?? []
  if (names.length > 0) return names
  return [mode === "group" ? account.platform || "未知渠道" : "未分组"]
}

export function normalizePriorityPresets(raw?: SchedulerPriorityPreset[]) {
  const seen = new Set<number>()
  const presets = (raw?.length ? raw : DEFAULT_ACCOUNT_PRIORITY_PRESETS)
    .map((item) => ({
      label: item.label.trim(),
      priority: clampPriority(item.priority),
    }))
    .filter((item) => item.label.length > 0)
    .filter((item) => {
      if (seen.has(item.priority)) return false
      seen.add(item.priority)
      return true
    })
  return presets.length > 0 ? presets : DEFAULT_ACCOUNT_PRIORITY_PRESETS
}

export function priorityOptions(priority: number, presets: SchedulerPriorityPreset[]) {
  const current = clampPriority(priority)
  const exists = presets.some((item) => item.priority === current)
  if (exists) return presets
  return [{ priority: current, label: "当前" }, ...presets]
}

export function updateSchedulerAccountPriority(snapshot: OHLaoSchedulerSnapshot, accountID: number, priority: number): OHLaoSchedulerSnapshot {
  return {
    ...snapshot,
    items: (snapshot.items ?? []).map((item) => (
      item.id === accountID ? { ...item, priority } : item
    )),
  }
}

export function updateSchedulerAccountActive(snapshot: OHLaoSchedulerSnapshot, accountID: number, active: boolean): OHLaoSchedulerSnapshot {
  return {
    ...snapshot,
    items: (snapshot.items ?? []).map((item) => (
      item.id === accountID ? { ...item, status: active ? "active" : "inactive" } : item
    )),
  }
}

export function updateSchedulerAccountSchedulable(snapshot: OHLaoSchedulerSnapshot, accountID: number, schedulable: boolean): OHLaoSchedulerSnapshot {
  return {
    ...snapshot,
    items: (snapshot.items ?? []).map((item) => (
      item.id === accountID ? { ...item, schedulable } : item
    )),
  }
}

export function updateSchedulerAccountRateGuardExemption(snapshot: OHLaoSchedulerSnapshot, accountID: number, exempt: boolean): OHLaoSchedulerSnapshot {
  return {
    ...snapshot,
    items: (snapshot.items ?? []).map((item) => (
      item.id === accountID ? { ...item, rate_guard_exempt: exempt } : item
    )),
  }
}

export function clampPriority(value: number) {
  if (!Number.isFinite(value)) return 0
  return Math.max(0, Math.min(999, Math.trunc(value)))
}

export function buildAccountSection(name: string, rawAccounts: OHLaoSchedulerAccount[], group?: OHLaoSchedulerGroup): AccountSection {
  const accounts = rawAccounts.slice().sort(sortAccountsForOps)
  const main = accounts.filter(isMainCandidate)
  const reserve = accounts.filter(isReserveCandidate)
  const blocked = accounts.filter((account) => !isMainCandidate(account) && !isReserveCandidate(account))
  const attention = accounts.filter(accountNeedsAttention)
  const requests = accounts.reduce((sum, a) => sum + a.requests_1h, 0)
  const errors = accounts.reduce((sum, a) => sum + a.errors_1h, 0)
  const paused = accounts.filter((a) => !a.schedulable).length
  const tone = !main.length && blocked.length > 0 ? "danger" : attention.length > 0 ? "warning" : "success"
  return {
    name,
    group,
    accounts,
    main,
    reserve,
    blocked,
    attention,
    requests,
    errors,
    errorRate: rate(errors, requests),
    schedulable: accounts.filter((a) => a.schedulable).length,
    paused,
    ttftP50: aggregateTTFT(accounts),
    tone,
  }
}

export function sortAccountsForOps(a: OHLaoSchedulerAccount, b: OHLaoSchedulerAccount) {
  return Number(isSlowAccount(b)) - Number(isSlowAccount(a))
    || accountRank(b) - accountRank(a)
    || (b.ttft_p90_ms ?? 0) - (a.ttft_p90_ms ?? 0)
    || b.errors_1h - a.errors_1h
    || b.requests_1h - a.requests_1h
    || b.priority - a.priority
}

export function accountRank(account: OHLaoSchedulerAccount) {
  if (accountNeedsAttention(account)) return 3
  if (isMainCandidate(account)) return 2
  if (isReserveCandidate(account)) return 1
  return 0
}

export function sectionToneRank(section: AccountSection) {
  return section.tone === "danger" ? 3 : section.tone === "warning" ? 2 : 1
}

export function isMainCandidate(account: OHLaoSchedulerAccount) {
  return account.schedulable
    && !isCoolingAccount(account)
    && isActiveStatus(account)
    && !isSlowAccount(account)
    && account.errors_1h === 0
}

export function isReserveCandidate(account: OHLaoSchedulerAccount) {
  return account.schedulable && !isCoolingAccount(account) && isActiveStatus(account) && !isMainCandidate(account)
}

export function isBlockedAccount(account: OHLaoSchedulerAccount) {
  return !account.schedulable || isCoolingAccount(account) || !isActiveStatus(account)
}

export function isActiveStatus(account: OHLaoSchedulerAccount) {
  return account.status === "" || account.status === "active"
}

export function accountNeedsAttention(account: OHLaoSchedulerAccount) {
  return !account.schedulable
    || isCoolingAccount(account)
    || isSlowAccount(account)
    || account.errors_1h > 0
    || Boolean(account.latest_error_message)
    || !isActiveStatus(account)
}

export function isCoolingAccount(account: OHLaoSchedulerAccount) {
  return isFutureTime(account.temp_unschedulable_until)
    || isFutureTime(account.rate_limit_reset_at)
    || isFutureTime(account.overload_until)
}

export function isSlowAccount(account: OHLaoSchedulerAccount) {
  const streamSamples = account.stream_requests_1h ?? 0
  if (streamSamples < 5) return false
  const p90 = account.ttft_p90_ms ?? 0
  return p90 >= 12_000
}

export function isFutureTime(value?: string | null) {
  if (!value) return false
  const time = new Date(value).getTime()
  return Number.isFinite(time) && time > Date.now()
}

export function accountCardClass(account: OHLaoSchedulerAccount) {
  if (isMainCandidate(account)) return "border-success/25 bg-success/[0.03]"
  if (isReserveCandidate(account)) return "border-warning/25 bg-warning/[0.04]"
  return "border-border bg-muted/20"
}

export function aggregateTTFT(accounts: OHLaoSchedulerAccount[]) {
  const values = accounts
    .map((account) => account.ttft_p50_ms)
    .filter((value): value is number => typeof value === "number" && Number.isFinite(value))
    .sort((a, b) => a - b)
  if (!values.length) return null
  return values[Math.floor(values.length / 2)]
}

export function rate(part: number, total: number) {
  if (!total) return 0
  return part / total
}

export function percent(value: number) {
  if (!Number.isFinite(value)) return "-"
  return `${(value * 100).toFixed(value > 0 && value < 0.01 ? 2 : 1)}%`
}

export function ms(value?: number | null) {
  if (value == null || !Number.isFinite(value)) return "-"
  return `${Math.round(value)}ms`
}

export function formatOptionalNumber(value?: number | null) {
  if (value == null || !Number.isFinite(value)) return "默认"
  return Math.round(value).toLocaleString("zh-CN")
}

export function formatWeight(value: number) {
  return Number(value.toFixed(4)).toString()
}

export function adaptiveModeLabel(mode?: AdaptiveDispatchMode) {
  if (mode === "full") return "调权 + 临停"
  if (mode === "priority") return "自动调权"
  return "仅观测"
}

export function adaptiveModeTone(mode?: AdaptiveDispatchMode) {
  if (mode === "full") return "border-danger/30 text-danger"
  if (mode === "priority") return "border-warning/30 text-warning"
  return "text-muted-foreground"
}

export function rateGuardScheduleLabel(cron?: string) {
  const value = cron?.trim()
  if (!value) return "未启用"
  if (value === "45 */1 * * * *") return "每分钟"
  return value
}
