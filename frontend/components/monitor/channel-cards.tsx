"use client"

import { lazy, memo, Suspense, useCallback, useEffect, useMemo, useRef, useState, type ReactNode } from "react"
import { useNavigate, useSearchParams } from "react-router-dom"
import { toast } from "sonner"
import {
  AlertTriangle,
  ArrowUpDown,
  CheckCircle2,
  ChevronDown,
  CreditCard,
  ExternalLink,
  KeyRound,
  Loader2,
  LogIn,
  MoreHorizontal,
  Pause,
  Pencil,
  Play,
  Plus,
  RefreshCw,
  Tags,
  Trash2,
  Gift,
  History,
  Wand2,
  XCircle,
} from "lucide-react"
import { Card } from "@/components/ui/card"
import { Button } from "@/components/ui/button"
import { CopyButton } from "@/components/ui/copy-button"
import { DataPagination } from "@/components/ui/data-pagination"
import { PageHeader } from "@/components/ui/page-header"
import { SearchInput } from "@/components/ui/search-input"
import { Skeleton } from "@/components/ui/skeleton"
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select"
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu"
import {
  Popover,
  PopoverContent,
  PopoverTrigger,
} from "@/components/ui/popover"
import {
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from "@/components/ui/tooltip"
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from "@/components/ui/dialog"
import { ScrollArea } from "@/components/ui/scroll-area"
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table"
import { useConfirm } from "@/components/ui/confirm-dialog"
import { useChannels, useChannelRates, useOwnedSites, useRateChanges } from "@/lib/queries"
import { apiFetch } from "@/lib/api"
import { useOpsWorkspace } from "@/lib/ops-workspace-context"
import { usePageCommands, type PageContextCommand } from "@/lib/page-context-actions"
import { toastWithUndo } from "@/lib/undo-stack"
import { useTriggerRefresh } from "@/lib/refresh-context"
import { useManualRefresh } from "@/lib/use-manual-refresh"
import { buildManagedSites } from "@/features/operations/shared"
import { channelTypeLabel, decimal, formatRatio, money, relativeTime } from "@/lib/format"
import { cn, safeExternalURL, safeStorageGet, safeStorageSet } from "@/lib/utils"
import { syncAllChannelsStream, syncChannelStream, testLoginStream, type ProgressEvent } from "@/lib/sync-stream"
import type { Channel, ChannelRedeemResult, RateChangeLog, RateSnapshot } from "@/lib/api-types"
import {
  ChannelSubscriptionUsageMetricTiles,
} from "@/components/monitor/channel-subscription-usage-dialog"

const ChannelFormDialog = lazy(() =>
  import("@/components/monitor/channel-form-dialog").then((m) => ({
    default: m.ChannelFormDialog,
  })),
)
const QuickBootstrapDialog = lazy(() =>
  import("@/components/monitor/quick-bootstrap-dialog").then((m) => ({
    default: m.QuickBootstrapDialog,
  })),
)
const ChannelRedeemDialog = lazy(() =>
  import("@/components/monitor/channel-redeem-dialog").then((m) => ({
    default: m.ChannelRedeemDialog,
  })),
)
const ChannelRechargeDialog = lazy(() =>
  import("@/components/monitor/channel-recharge-dialog").then((m) => ({
    default: m.ChannelRechargeDialog,
  })),
)
const ChannelRechargeHistoryDialog = lazy(() =>
  import("@/components/monitor/channel-recharge-history-dialog").then((m) => ({
    default: m.ChannelRechargeHistoryDialog,
  })),
)
const ChannelAPIKeysDialog = lazy(() =>
  import("@/components/monitor/channel-api-keys-dialog").then((m) => ({
    default: m.ChannelAPIKeysDialog,
  })),
)

type Status = "healthy" | "low" | "failed" | "idle"
type GroupSortMode = "channel-asc" | "channel-desc" | "ratio-asc" | "ratio-desc"
export type ChannelQuickFilter = "all" | "low" | "depleted" | "failed" | "paused" | "unfetched"
export type ChannelSortMode =
  | "risk"
  | "balance-desc"
  | "balance-asc"
  | "today-cost-desc"
  | "total-cost-desc"
  | "name-asc"
  | "manual"

const CHANNEL_PAGE_SIZE_KEY = "ohlao_ops_channel_page_size_v1"
const CHANNEL_SORT_KEY = "ohlao_ops_channel_sort_v1"
const channelPageSizeOptions = [6, 9, 12, 18, 50]
const validChannelSortModes: ChannelSortMode[] = [
  "risk",
  "balance-desc",
  "balance-asc",
  "today-cost-desc",
  "total-cost-desc",
  "name-asc",
  "manual",
]

function readChannelPageSize(): number {
  const stored = safeStorageGet(CHANNEL_PAGE_SIZE_KEY)
  if (stored === "all" || stored === "0") return 0
  const value = Number(stored)
  return channelPageSizeOptions.includes(value) ? value : 6
}

function readChannelSortMode(): ChannelSortMode {
  const stored = safeStorageGet(CHANNEL_SORT_KEY) as ChannelSortMode | null
  return stored && validChannelSortModes.includes(stored) ? stored : "risk"
}

function normalizeSearchableSite(raw: string): string {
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

function statusOf(c: Channel): Status {
  if (c.last_error) return "failed"
  if (c.last_balance == null) return c.type === "api_compat" ? "healthy" : "idle"
  if (c.balance_threshold > 0 && c.last_balance < c.balance_threshold) return "low"
  return "healthy"
}

function startOfLocalDay() {
  const value = new Date()
  value.setHours(0, 0, 0, 0)
  return value.getTime()
}

function latestChannelChanges(changes: RateChangeLog[]) {
  const start = startOfLocalDay()
  const latest = new Map<number, number>()
  for (const change of changes) {
    const changedAt = new Date(change.changed_at).getTime()
    if (!Number.isFinite(changedAt) || changedAt < start) continue
    latest.set(change.channel_id, Math.max(latest.get(change.channel_id) ?? 0, changedAt))
  }
  return latest
}

function isLowBalance(channel: Channel) {
  return channel.last_balance != null
    && channel.balance_threshold > 0
    && channel.last_balance < channel.balance_threshold
}

function formatBalanceDetailSummary(channel: Channel): string {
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

function channelSortRank(channel: Channel, changedToday: boolean) {
  if (!channel.monitor_enabled) return 5
  if (isLowBalance(channel)) return 0
  if (channel.last_error) return 4
  if (changedToday) return 1
  if (statusOf(channel) === "healthy") return 2
  return 3
}

function compareChannels(a: Channel, b: Channel, changes: Map<number, number>) {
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

const statusMap: Record<Status, { label: string; cls: string; dot: string }> = {
  healthy: { label: "正常", cls: "text-success bg-success/[0.08] ring-success/15", dot: "bg-success" },
  low: { label: "低余额", cls: "text-warning bg-warning/[0.09] ring-warning/18", dot: "bg-warning" },
  failed: { label: "异常", cls: "text-danger bg-danger/[0.09] ring-danger/18", dot: "bg-danger" },
  idle: { label: "尚未采集", cls: "text-muted-foreground bg-foreground/[0.045] ring-foreground/[0.07]", dot: "bg-muted-foreground/60" },
}

function StatTile({ label, children }: { label: string; children: React.ReactNode }) {
  return (
    <div className="flex min-h-15 min-w-0 flex-col justify-between gap-1.5 rounded-[8px] border border-border/55 bg-muted/45 px-2.5 py-2 dark:border-white/[0.06] dark:bg-white/[0.03]">
      <span className="ops-text-2xs font-medium leading-none text-muted-foreground">{label}</span>
      <div className="min-w-0 break-all text-[0.8125rem] font-semibold leading-tight tabular-nums text-foreground">
        {children}
      </div>
    </div>
  )
}

function rechargeMultiplierTip(c: Channel) {
  const mode = c.recharge_multiplier_mode === "multiply" ? "余额 × 倍率" : "余额 / 倍率"
  if (c.recharge_multiplier != null && c.recharge_multiplier > 0) {
    return `充值倍率：${decimal(c.recharge_multiplier, 4)}（${mode}）`
  }
  return `充值倍率：跟随上游（${mode}）`
}

/** ratioDotAndValue 按倍率输出克制色点与等宽数值色（单一中性芯片，避免绿框套蓝框的塑料贴纸感）。 */
function ratioToneParts(r: number): { dot: string; value: string } {
  if (r <= 0.8) return { dot: "bg-success", value: "text-success" }
  if (r > 2) return { dot: "bg-danger", value: "text-danger" }
  if (r > 1.2) return { dot: "bg-warning", value: "text-warning" }
  return { dot: "bg-muted-foreground/55", value: "text-foreground" }
}

const INLINE_RATE_PREVIEW_LIMIT = 12

/** InlineRates 在渠道卡片内固定展示 2 行倍率摘要，超长分组通过紧凑下拉浮层框浏览，避免撑高整行卡片。 */
const InlineRates = memo(function InlineRates({ channelID }: { channelID: number }) {
  const { data, loading } = useChannelRates(channelID)
  const rates = useMemo(() => [...(data ?? [])].sort((a, b) => a.ratio - b.ratio), [data])
  const previewRates = useMemo(() => rates.slice(0, INLINE_RATE_PREVIEW_LIMIT), [rates])
  const [popoverOpen, setPopoverOpen] = useState(false)
  const [measuredOverflow, setMeasuredOverflow] = useState(false)
  const chipBoxRef = useRef<HTMLDivElement>(null)
  const hasOverflow = rates.length > INLINE_RATE_PREVIEW_LIMIT || measuredOverflow

  useEffect(() => {
    if (rates.length <= 2 || rates.length > INLINE_RATE_PREVIEW_LIMIT) {
      setMeasuredOverflow(false)
      return
    }
    const el = chipBoxRef.current
    if (!el) return
    const check = () => {
      setMeasuredOverflow(el.scrollHeight > el.clientHeight + 1)
    }
    check()
    const ro = new ResizeObserver(check)
    ro.observe(el)
    return () => ro.disconnect()
  }, [rates.length])

  if (loading) return null
  if (rates.length === 0) return null

  return (
    <div className="mt-3 border-t border-border pt-2.5">
      <div className="mb-1.5 flex items-center justify-between gap-2">
        <p className="text-xs text-muted-foreground">
          {rates.length} 个分组
        </p>
        {hasOverflow ? (
          <Popover open={popoverOpen} onOpenChange={setPopoverOpen}>
            <PopoverTrigger asChild>
              <button
                type="button"
                aria-expanded={popoverOpen}
                className="inline-flex items-center gap-0.5 rounded px-1.5 py-0.5 text-xs text-muted-foreground transition-colors hover:bg-[var(--ops-state-hover)] hover:text-foreground"
              >
                {popoverOpen ? "收起" : "全部"}
                <ChevronDown
                  className={cn(
                    "size-3 transition-transform duration-[var(--ops-dur-normal)]",
                    popoverOpen && "rotate-180",
                  )}
                />
              </button>
            </PopoverTrigger>
            <PopoverContent align="end" sideOffset={6} className="w-[min(24rem,calc(100vw-2rem))] p-3 shadow-lg">
              <div className="mb-2 flex items-center justify-between gap-2">
                <span className="text-xs font-semibold text-foreground">
                  分组倍率列表（共 {rates.length} 个）
                </span>
                <span className="text-xs text-muted-foreground">按倍率升序</span>
              </div>
              <div className="max-h-64 overflow-y-auto overscroll-contain pr-1">
                <div className="flex flex-wrap gap-1.5">
                  {rates.map((r) => {
                    const tone = ratioToneParts(r.ratio)
                    return (
                      <span
                        key={r.id}
                        title={
                          r.description
                            ? `${r.model_name} · ${r.description} · 更新于 ${relativeTime(r.last_seen_at)}`
                            : `${r.model_name} · 更新于 ${relativeTime(r.last_seen_at)}`
                        }
                        className="inline-flex max-w-full items-center gap-1.5 rounded-[6px] border border-border/65 bg-background/85 px-2 py-0.5 text-[11px] leading-[1.4] dark:border-white/[0.08] dark:bg-white/[0.03]"
                      >
                        <span className={cn("size-1.5 shrink-0 rounded-full", tone.dot)} aria-hidden="true" />
                        <span className="truncate font-medium text-foreground/85">{r.model_name}</span>
                        <span className="h-2.5 w-px shrink-0 bg-border/75 dark:bg-white/[0.08]" aria-hidden="true" />
                        <span className={cn("shrink-0 font-mono font-semibold tabular-nums", tone.value)}>
                          {formatRatio(r.ratio)}
                        </span>
                      </span>
                    )
                  })}
                </div>
              </div>
            </PopoverContent>
          </Popover>
        ) : null}
      </div>

      <div className="relative min-h-12">
        <div
          ref={chipBoxRef}
          className="flex max-h-[3.25rem] flex-wrap gap-1.5 overflow-hidden"
        >
          {previewRates.map((r) => {
            const tone = ratioToneParts(r.ratio)
            return (
              <span
                key={r.id}
                title={
                  r.description
                    ? `${r.model_name} · ${r.description} · 更新于 ${relativeTime(r.last_seen_at)}`
                    : `${r.model_name} · 更新于 ${relativeTime(r.last_seen_at)}`
                }
                className="inline-flex max-w-full cursor-default items-center gap-1.5 rounded-[6px] border border-border/65 bg-background/85 px-2 py-0.5 text-[11px] leading-[1.4] transition-colors hover:border-border dark:border-white/[0.08] dark:bg-white/[0.03]"
              >
                <span className={cn("size-1.5 shrink-0 rounded-full", tone.dot)} aria-hidden="true" />
                <span className="truncate font-medium text-foreground/85">{r.model_name}</span>
                <span className="h-2.5 w-px shrink-0 bg-border/75 dark:bg-white/[0.08]" aria-hidden="true" />
                <span className={cn("shrink-0 font-mono font-semibold tabular-nums", tone.value)}>
                  {formatRatio(r.ratio)}
                </span>
              </span>
            )
          })}
        </div>
        {/* 固定 2 行预览底部淡出提示 */}
        {hasOverflow ? (
          <div className="pointer-events-none absolute inset-x-0 bottom-0 h-4 bg-linear-to-t from-card to-transparent" />
        ) : null}
      </div>
    </div>
  )
})

interface ChannelGroupRow {
  key: string
  channel: Channel
  rate: RateSnapshot
}

function ChannelGroupsDialog({
  open,
  onOpenChange,
  channels,
}: {
  open: boolean
  onOpenChange: (open: boolean) => void
  channels: Channel[]
}) {
  const [query, setQuery] = useState("")
  const [sortMode, setSortMode] = useState<GroupSortMode>("channel-asc")
  const [rows, setRows] = useState<ChannelGroupRow[]>([])
  const [loading, setLoading] = useState(false)
  const [error, setError] = useState<string | null>(null)

  useEffect(() => {
    if (!open) return
    let cancelled = false
    setLoading(true)
    setError(null)

    Promise.allSettled(
      channels.map(async (channel) => {
        const rates = await apiFetch<RateSnapshot[]>(`/channels/${channel.id}/rates`)
        return { channel, rates }
      }),
    )
      .then((results) => {
        if (cancelled) return
        const nextRows: ChannelGroupRow[] = []
        let failedCount = 0
        for (const item of results) {
          if (item.status === "fulfilled") {
            const { channel, rates } = item.value
            for (const rate of rates) {
              nextRows.push({
                key: `${channel.id}-${rate.id}`,
                channel,
                rate,
              })
            }
          } else {
            failedCount += 1
          }
        }
        setRows(nextRows)
        if (failedCount > 0 && nextRows.length === 0) {
          setError("加载分组失败")
        } else if (failedCount > 0) {
          setError(`部分渠道（${failedCount} 个）分组加载失败`)
        }
      })
      .finally(() => {
        if (!cancelled) setLoading(false)
      })

    return () => {
      cancelled = true
    }
  }, [open, channels])

  const filteredRows = useMemo(() => {
    const q = query.trim().toLowerCase()
    return rows
      .filter(({ channel, rate }) => {
        if (!q) return true
        return [
          channel.name,
          channelTypeLabel(channel.type),
          rate.model_name,
          rate.description ?? "",
          formatRatio(rate.ratio),
        ].some((value) => value.toLowerCase().includes(q))
      })
      .sort((a, b) => {
        if (sortMode === "ratio-asc" || sortMode === "ratio-desc") {
          const diff = a.rate.ratio - b.rate.ratio
          return sortMode === "ratio-asc" ? diff : -diff
        }
        const diff = a.channel.name.localeCompare(b.channel.name, "zh-CN")
          || a.rate.model_name.localeCompare(b.rate.model_name, "zh-CN")
        return sortMode === "channel-asc" ? diff : -diff
      })
  }, [query, rows, sortMode])

  const channelCount = new Set(rows.map((row) => row.channel.id)).size

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="sm:max-w-4xl">
        <DialogHeader>
          <DialogTitle className="text-base font-medium">{"分组"}</DialogTitle>
          <DialogDescription className="text-xs">
            {loading ? "正在加载全部渠道分组" : `${rows.length} 个分组 · ${channelCount} 个渠道`}
          </DialogDescription>
        </DialogHeader>

        <div className="flex flex-col gap-2 sm:flex-row sm:items-center">
          <SearchInput
            value={query}
            onChange={setQuery}
            placeholder="搜索渠道、分组或倍率"
            className="min-w-0 flex-1"
          />
          <Select value={sortMode} onValueChange={(value) => setSortMode(value as GroupSortMode)}>
            <SelectTrigger className="h-9 w-full gap-2 text-xs sm:w-40">
              <ArrowUpDown className="size-4 text-muted-foreground" />
              <SelectValue />
            </SelectTrigger>
            <SelectContent align="end">
              <SelectItem value="channel-asc">{"渠道 A-Z"}</SelectItem>
              <SelectItem value="channel-desc">{"渠道 Z-A"}</SelectItem>
              <SelectItem value="ratio-asc">{"倍率从低到高"}</SelectItem>
              <SelectItem value="ratio-desc">{"倍率从高到低"}</SelectItem>
            </SelectContent>
          </Select>
        </div>

        {error && rows.length > 0 ? (
          <div role="alert" className="rounded-md border border-warning/35 bg-warning/10 px-3 py-1.5 text-xs text-warning">
            {error}
          </div>
        ) : null}

        <ScrollArea className="h-[60vh] rounded-md border">
          <Table className="w-full min-w-[680px] table-fixed" ariaLabel="全渠道分组倍率列表">
            <colgroup>
              <col className="w-[18%]" />
              <col className="w-[13%]" />
              <col className="w-[43%]" />
              <col className="w-[13%]" />
              <col className="w-[13%]" />
            </colgroup>
            <TableHeader className="bg-muted/35">
              <TableRow>
                <TableHead>{"渠道"}</TableHead>
                <TableHead>{"类型"}</TableHead>
                <TableHead>{"分组"}</TableHead>
                <TableHead className="text-right">{"倍率"}</TableHead>
                <TableHead className="text-right">{"更新"}</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {loading ? (
                <TableRow>
                  <TableCell colSpan={5} className="h-24 text-center text-sm text-muted-foreground">
                    {"加载中…"}
                  </TableCell>
                </TableRow>
              ) : error && rows.length === 0 ? (
                <TableRow>
                  <TableCell colSpan={5} className="h-24 text-center text-sm text-danger">
                    {error}
                  </TableCell>
                </TableRow>
              ) : filteredRows.length === 0 ? (
                <TableRow>
                  <TableCell colSpan={5} className="h-24 text-center text-sm text-muted-foreground">
                    {rows.length === 0 ? "暂无分组数据" : "没有匹配的分组"}
                  </TableCell>
                </TableRow>
              ) : (
                filteredRows.map(({ key, channel, rate }) => (
                  <TableRow key={key}>
                    <TableCell className="truncate font-medium text-foreground" title={channel.name}>{channel.name}</TableCell>
                    <TableCell>
                      <span className="inline-flex items-center gap-1.5 rounded-[6px] bg-foreground/[0.045] px-1.5 py-0.5 text-[11px] font-medium text-foreground/80 ring-1 ring-inset ring-foreground/[0.07] dark:bg-white/[0.06] dark:text-foreground/85 dark:ring-white/[0.08]">
                        <span
                          className={cn(
                            "size-1.5 shrink-0 rounded-full",
                            channel.type === "newapi" ? "bg-brand" : "bg-success",
                          )}
                          aria-hidden="true"
                        />
                        {channelTypeLabel(channel.type)}
                      </span>
                    </TableCell>
                    <TableCell className="whitespace-normal">
                      <div className="text-sm font-medium text-foreground">{rate.model_name}</div>
                      {rate.description ? (
                        <div className="mt-0.5 line-clamp-2 text-xs text-muted-foreground">
                          {rate.description}
                        </div>
                      ) : null}
                    </TableCell>
                    <TableCell className="text-right tabular-nums">
                      <span className={cn("inline-flex items-center gap-1.5 rounded-[6px] border border-border/65 bg-background/85 px-2 py-0.5 font-mono text-xs font-semibold tabular-nums dark:border-white/[0.08] dark:bg-white/[0.03]", ratioToneParts(rate.ratio).value)}>
                        <span className={cn("size-1.5 shrink-0 rounded-full", ratioToneParts(rate.ratio).dot)} aria-hidden="true" />
                        {formatRatio(rate.ratio)}
                      </span>
                    </TableCell>
                    <TableCell className="text-right text-xs text-muted-foreground">
                      {relativeTime(rate.last_seen_at)}
                    </TableCell>
                  </TableRow>
                ))
              )}
            </TableBody>
          </Table>
        </ScrollArea>
      </DialogContent>
    </Dialog>
  )
}

interface ChannelSyncState {
  running: boolean
  events: ProgressEvent[]
  latest: ProgressEvent | null
  finalOk: boolean | null
  fading: boolean
}

function emptySyncState(): ChannelSyncState {
  return { running: false, events: [], latest: null, finalOk: null, fading: false }
}

interface BulkSyncState {
  running: boolean
  completed: number
  total: number
}

const stageLabel: Record<ProgressEvent["stage"], string> = {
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
function deriveSteps(events: ProgressEvent[]): ProgressEvent[] {
  const byStage = new Map<ProgressEvent["stage"], ProgressEvent>()
  for (const ev of events) byStage.set(ev.stage, ev)
  return [...byStage.values()].sort((a, b) => stageOrder[a.stage] - stageOrder[b.stage])
}

function SyncProgressStrip({ state }: { state: ChannelSyncState }) {
  if (!state.running && state.latest == null) return null
  const steps = deriveSteps(state.events)

  return (
    <div
      className={cn(
        "mt-3 rounded-lg border border-border bg-muted/30 px-3 py-2.5",
        // 入场：上方滑入 + 淡入
        "animate-in fade-in slide-in-from-top-1 duration-[var(--ops-dur-slow)]",
        // 出场：和 scheduleHide 里的 500ms 对齐
        "transition-[width,opacity] duration-[var(--ops-dur-slower)] ease-out",
        state.fading ? "-translate-y-0.5 opacity-0" : "opacity-100",
      )}
    >
      {steps.length === 0 ? (
        <div className="flex items-center gap-2 text-xs">
          <Loader2 className="size-3.5 shrink-0 animate-spin text-muted-foreground" />
          <span className="text-foreground/80">{"准备中…"}</span>
        </div>
      ) : (
        <ul className="space-y-1.5">
          {steps.map((ev) => {
            // 终止态：stage=done 或 error；显式 ok=true / false 也算
            const failed = ev.stage === "error" || ev.ok === false
            const succeeded = ev.stage === "done" || ev.ok === true
            const running = !failed && !succeeded
            const Icon = running ? Loader2 : failed ? XCircle : CheckCircle2
            const tone = running ? "text-muted-foreground" : failed ? "text-danger" : "text-success"
            return (
              <li
                key={ev.stage}
                className="flex items-start gap-2 text-xs animate-in fade-in duration-[var(--ops-dur-normal)]"
              >
                <Icon
                  className={cn("size-3.5 shrink-0", tone, running && "animate-spin")}
                />
                <span className="w-9 shrink-0 text-xs text-muted-foreground">
                  {stageLabel[ev.stage]}
                </span>
                <div className="min-w-0 flex-1 overflow-x-auto">
                  <span
                    className={cn(
                      "block whitespace-pre-wrap",
                      failed ? "text-danger" : running ? "text-foreground/80" : "text-foreground",
                    )}
                  >
                    {ev.message}
                  </span>
                </div>
              </li>
            )
          })}
        </ul>
      )}
    </div>
  )
}

const VALID_CHANNEL_QUICK_FILTERS = new Set<ChannelQuickFilter>(["all", "low", "depleted", "failed", "paused", "unfetched"])

function parseChannelQuickFilter(raw: string | null): ChannelQuickFilter {
  const val = (raw ?? "").trim() as ChannelQuickFilter
  return VALID_CHANNEL_QUICK_FILTERS.has(val) ? val : "all"
}

export interface ChannelCardsProps {
  channels?: Channel[]
  channelsLoading?: boolean
  channelsFetching?: boolean
  channelsError?: string | null
  scopeLabel?: string
  isMainScope?: boolean
  extraActions?: ReactNode
  onLocalRefresh?: () => Promise<unknown> | void
  onOptimisticChannelsChange?: (next: Channel[]) => void
}

export function ChannelCards({
  channels: propChannels,
  channelsLoading: propLoading,
  channelsFetching: propFetching,
  channelsError: propError,
  scopeLabel: propScopeLabel,
  isMainScope: propIsMainScope,
  extraActions,
  onLocalRefresh,
  onOptimisticChannelsChange,
}: ChannelCardsProps = {}) {
  const channelsQuery = useChannels()
  const ownedSitesQuery = useOwnedSites()
  const { selectedInstanceID, isMainInstance } = useOpsWorkspace()
  const recentChanges = useRateChanges(1, 100)
  const [searchParams] = useSearchParams()
  const urlQuery = searchParams.get("q") ?? ""
  const urlFilter = parseChannelQuickFilter(searchParams.get("filter"))

  const managedSites = useMemo(
    () => buildManagedSites(ownedSitesQuery.data ?? [], channelsQuery.data ?? []),
    [ownedSitesQuery.data, channelsQuery.data],
  )
  const selectedSite = managedSites.find((site) => site.id === selectedInstanceID) ?? managedSites[0]

  const rawChannels = propChannels ?? (selectedSite ? selectedSite.channels : channelsQuery.data ?? null)
  const channelsLoading = propLoading ?? channelsQuery.loading
  const channelsFetching = propFetching ?? channelsQuery.fetching
  const channelsError = propError !== undefined ? propError : channelsQuery.error
  const effectiveScopeLabel = propScopeLabel ?? selectedSite?.name
  const effectiveIsMainScope = propIsMainScope ?? isMainInstance

  const [optimisticMonitor, setOptimisticMonitor] = useState<Record<number, boolean>>({})
  const channels = useMemo(() => {
    if (!rawChannels) return null
    if (Object.keys(optimisticMonitor).length === 0) return rawChannels
    return rawChannels.map((c) =>
      optimisticMonitor[c.id] !== undefined ? { ...c, monitor_enabled: optimisticMonitor[c.id] } : c,
    )
  }, [rawChannels, optimisticMonitor])

  useEffect(() => {
    if (!rawChannels) return
    setOptimisticMonitor((prev) => {
      const ids = Object.keys(prev)
      if (ids.length === 0) return prev
      let changed = false
      const next = { ...prev }
      for (const rawID of ids) {
        const id = Number(rawID)
        const serverItem = rawChannels.find((c) => c.id === id)
        if (!serverItem || serverItem.monitor_enabled === prev[id]) {
          delete next[id]
          changed = true
        }
      }
      return changed ? next : prev
    })
  }, [rawChannels])

  const [page, setPage] = useState(1)
  const [pageSize, setPageSize] = useState<number>(readChannelPageSize)
  const [searchQuery, setSearchQuery] = useState(() => urlQuery)
  const [quickFilter, setQuickFilter] = useState<ChannelQuickFilter>(() => urlFilter)
  const prevUrlQueryRef = useRef(urlQuery)
  const prevUrlFilterRef = useRef(urlFilter)
  useEffect(() => {
    if (urlQuery !== prevUrlQueryRef.current) {
      prevUrlQueryRef.current = urlQuery
      setSearchQuery(urlQuery)
      setPage(1)
    }
    if (urlFilter !== prevUrlFilterRef.current) {
      prevUrlFilterRef.current = urlFilter
      setQuickFilter(urlFilter)
      setPage(1)
    }
  }, [urlQuery, urlFilter])
  const [sortMode, setSortMode] = useState<ChannelSortMode>(readChannelSortMode)
  const [pendingLocate, setPendingLocate] = useState<{ id: number; name: string } | null>(null)
  const [hiddenCreatedNotice, setHiddenCreatedNotice] = useState<{ id: number; name: string; reason: string } | null>(null)
  const [highlightedChannelID, setHighlightedChannelID] = useState<number | null>(null)
  const highlightTimerRef = useRef<ReturnType<typeof setTimeout> | null>(null)
  const refresh = useTriggerRefresh()
  const { refreshing: manualRefreshing, triggerRefresh: triggerLocalRefresh } = useManualRefresh({
    onRefresh: async () => {
      if (onLocalRefresh) {
        await onLocalRefresh()
      } else {
        await channelsQuery.refetch()
      }
      await recentChanges.refetch()
    },
    loading: channelsFetching,
    successMessage: "渠道列表已刷新",
  })
  const { confirm, dialog: confirmDialog } = useConfirm()
  const [editing, setEditing] = useState<Channel | null>(null)
  const [creating, setCreating] = useState(false)
  const [quickBootstrapOpen, setQuickBootstrapOpen] = useState(false)
  const [groupsOpen, setGroupsOpen] = useState(false)
  const [redeeming, setRedeeming] = useState<Channel | null>(null)
  const [recharging, setRecharging] = useState<Channel | null>(null)
  const [rechargeHistory, setRechargeHistory] = useState<Channel | null>(null)
  const navigate = useNavigate()
  const [managingKeys, setManagingKeys] = useState<Channel | null>(null)
  const [formMounted, setFormMounted] = useState(false)
  const [quickBootstrapMounted, setQuickBootstrapMounted] = useState(false)
  const [redeemMounted, setRedeemMounted] = useState(false)
  const [rechargeMounted, setRechargeMounted] = useState(false)
  const [rechargeHistoryMounted, setRechargeHistoryMounted] = useState(false)
  const [apiKeysMounted, setApiKeysMounted] = useState(false)
  useEffect(() => { if (creating) setFormMounted(true) }, [creating])
  useEffect(() => { if (quickBootstrapOpen) setQuickBootstrapMounted(true) }, [quickBootstrapOpen])
  useEffect(() => { if (redeeming != null) setRedeemMounted(true) }, [redeeming])
  useEffect(() => { if (recharging != null) setRechargeMounted(true) }, [recharging])
  useEffect(() => { if (rechargeHistory != null) setRechargeHistoryMounted(true) }, [rechargeHistory])
  useEffect(() => { if (managingKeys != null) setApiKeysMounted(true) }, [managingKeys])
  const [busyAction, setBusyAction] = useState<string | null>(null)
  // 每个渠道当前 sync 进度（最新一条事件） + 历史事件
  const [syncState, setSyncState] = useState<Record<number, ChannelSyncState>>({})
  const [bulkSync, setBulkSync] = useState<BulkSyncState>({ running: false, completed: 0, total: 0 })
  const anySyncRunning = bulkSync.running || Object.values(syncState).some((s) => s.running)
  const changesByChannel = useMemo(
    () => latestChannelChanges(recentChanges.data?.items ?? []),
    [recentChanges.data?.items],
  )
  const allChannels = useMemo(() => channels ?? [], [channels])
  const searchMatchedChannels = useMemo(
    () => allChannels.filter((c) => matchesChannelSearch(c, searchQuery)),
    [allChannels, searchQuery],
  )
  const quickFilterCounts = useMemo(() => {
    const counts: Record<ChannelQuickFilter, number> = {
      all: searchMatchedChannels.length,
      low: 0,
      depleted: 0,
      failed: 0,
      paused: 0,
      unfetched: 0,
    }
    for (const c of searchMatchedChannels) {
      if (matchesChannelQuickFilter(c, "low")) counts.low++
      if (matchesChannelQuickFilter(c, "depleted")) counts.depleted++
      if (matchesChannelQuickFilter(c, "failed")) counts.failed++
      if (matchesChannelQuickFilter(c, "paused")) counts.paused++
      if (matchesChannelQuickFilter(c, "unfetched")) counts.unfetched++
    }
    return counts
  }, [searchMatchedChannels])
  const sortedChannels = useMemo(
    () =>
      searchMatchedChannels
        .filter((c) => matchesChannelQuickFilter(c, quickFilter))
        .sort((a, b) => compareChannelsByMode(a, b, sortMode, changesByChannel)),
    [searchMatchedChannels, quickFilter, sortMode, changesByChannel],
  )
  const totalChannels = allChannels.length
  const filteredTotal = sortedChannels.length
  const showAll = pageSize === 0
  const totalPages = showAll ? 1 : Math.max(1, Math.ceil(filteredTotal / Math.max(1, pageSize)))
  const currentPage = showAll ? 1 : Math.min(page, totalPages)
  const visibleChannels = showAll
    ? sortedChannels
    : sortedChannels.slice((currentPage - 1) * pageSize, currentPage * pageSize)
  const rangeStart = filteredTotal === 0 ? 0 : showAll ? 1 : (currentPage - 1) * pageSize + 1
  const rangeEnd = showAll ? filteredTotal : Math.min(filteredTotal, currentPage * pageSize)
  const hasActiveFilter = Boolean(searchQuery.trim()) || quickFilter !== "all"

  // 成功后自动消失需要的两段定时器：先 5s 显示，再 500ms 过渡（与 strip 的 transition-opacity duration-[var(--ops-dur-slower)] 对齐）。
  const hideTimers = useRef<Map<number, ReturnType<typeof setTimeout>>>(new Map())

  useEffect(() => {
    const timers = hideTimers.current
    return () => {
      timers.forEach((t) => clearTimeout(t))
      timers.clear()
      if (highlightTimerRef.current) clearTimeout(highlightTimerRef.current)
    }
  }, [])

  useEffect(() => {
    setPage((prev) => Math.min(prev, totalPages))
  }, [totalPages])

  useEffect(() => {
    if (!pendingLocate) return
    const existsInScope = allChannels.some((c) => c.id === pendingLocate.id)
    if (!existsInScope) return
    const index = sortedChannels.findIndex((c) => c.id === pendingLocate.id)
    if (index >= 0) {
      const targetPage = pageSize === 0 ? 1 : Math.floor(index / Math.max(1, pageSize)) + 1
      setPage(targetPage)
      setHiddenCreatedNotice(null)
      setHighlightedChannelID(pendingLocate.id)
      const locateID = pendingLocate.id
      setPendingLocate(null)
      if (highlightTimerRef.current) clearTimeout(highlightTimerRef.current)
      highlightTimerRef.current = setTimeout(() => {
        setHighlightedChannelID((prev) => (prev === locateID ? null : prev))
      }, 3500)
      requestAnimationFrame(() => {
        const el = document.querySelector(`[data-channel-card-id="${locateID}"]`)
        if (el && typeof el.scrollIntoView === "function") {
          el.scrollIntoView({ behavior: "smooth", block: "nearest" })
        }
      })
    } else {
      const reasons: string[] = []
      if (searchQuery.trim()) reasons.push(`关键词「${searchQuery.trim()}」`)
      if (quickFilter !== "all") reasons.push("状态筛选")
      setHiddenCreatedNotice({
        id: pendingLocate.id,
        name: pendingLocate.name,
        reason: reasons.length > 0 ? reasons.join("与") : "当前筛选条件",
      })
      setPendingLocate(null)
    }
  }, [pendingLocate, allChannels, sortedChannels, pageSize, searchQuery, quickFilter])

  function changePageSize(next: number) {
    setPageSize(next)
    setPage(1)
    safeStorageSet(CHANNEL_PAGE_SIZE_KEY, next === 0 ? "all" : String(next))
  }

  function changeSortMode(next: ChannelSortMode) {
    setSortMode(next)
    setPage(1)
    safeStorageSet(CHANNEL_SORT_KEY, next)
  }

  function handleChannelCreated(created: Channel) {
    setPendingLocate({ id: created.id, name: created.name })
    toast.success(`已新增渠道「${created.name}」`)
  }

  function clearHideTimer(id: number) {
    const t = hideTimers.current.get(id)
    if (t != null) {
      clearTimeout(t)
      hideTimers.current.delete(id)
    }
  }

  function scheduleHide(id: number) {
    clearHideTimer(id)
    const t1 = setTimeout(() => {
      patchSync(id, (prev) => ({ ...prev, fading: true }))
      const t2 = setTimeout(() => {
        setSyncState((s) => {
          const { [id]: _gone, ...rest } = s
          void _gone
          return rest
        })
        hideTimers.current.delete(id)
      }, 500)
      hideTimers.current.set(id, t2)
    }, 5000)
    hideTimers.current.set(id, t1)
  }

  function patchSync(id: number, fn: (prev: ChannelSyncState) => ChannelSyncState) {
    setSyncState((s) => ({ ...s, [id]: fn(s[id] ?? emptySyncState()) }))
  }

  const startStream = useCallback(async (channel: Channel, action: "sync" | "test-login") => {
    clearHideTimer(channel.id)
    patchSync(channel.id, () => ({
      running: true,
      events: [],
      latest: null,
      finalOk: null,
      fading: false,
    }))
    let sawError = false
    const stream = action === "sync" ? syncChannelStream : testLoginStream
    try {
      await stream(channel.id, {
        onEvent: (ev) => {
          if (ev.stage === "error" || ev.ok === false) sawError = true
          patchSync(channel.id, (prev) => ({
            ...prev,
            events: [...prev.events, ev],
            latest: ev,
          }))
        },
      })
      const ok = !sawError
      patchSync(channel.id, (prev) => ({
        ...prev,
        running: false,
        finalOk: ok,
      }))
      if (ok) scheduleHide(channel.id)
    } catch (e) {
      const err = e as Error
      const failureLabel = action === "sync" ? "同步失败" : "测试登录失败"
      patchSync(channel.id, (prev) => ({
        ...prev,
        running: false,
        finalOk: false,
        latest: {
          stage: "error",
          message: err.message || failureLabel,
          time: new Date().toISOString(),
        },
      }))
      // 失败保留，不调度自动隐藏
    } finally {
      refresh()
    }
  }, [refresh])

  async function startBulkSync() {
    const list = (channels ?? []).filter((channel) => channel.monitor_enabled)
    if (list.length === 0) return

    for (const channel of list) {
      clearHideTimer(channel.id)
      patchSync(channel.id, () => ({
        running: true,
        events: [],
        latest: null,
        finalOk: null,
        fading: false,
      }))
    }

    setBulkSync({ running: true, completed: 0, total: list.length })
    try {
      await syncAllChannelsStream({
        onEvent: (ev) => {
          if (ev.channel_id != null) {
            patchSync(ev.channel_id, (prev) => ({
              ...prev,
              events: [...prev.events, ev],
              latest: ev,
              running: ev.stage !== "done" && ev.stage !== "error",
              finalOk: ev.stage === "done" ? true : ev.stage === "error" ? false : prev.finalOk,
              fading: false,
            }))
            if (ev.stage === "done") {
              scheduleHide(ev.channel_id)
            }
          }

          if (ev.index != null && ev.total != null) {
            setBulkSync((prev) => ({
              ...prev,
              completed: Math.max(prev.completed, ev.index ?? prev.completed),
              total: ev.total ?? prev.total,
            }))
          }

          if (ev.channel_id == null && (ev.stage === "done" || ev.stage === "error")) {
            if (ev.stage === "done") {
              toast.success(ev.message)
            } else {
              toast.error(ev.message)
            }
          }
        },
      })
    } catch (e) {
      const err = e as Error
      toast.error(err.message || "批量同步失败")
    } finally {
      setSyncState((s) => {
        const next: Record<number, ChannelSyncState> = {}
        for (const [id, state] of Object.entries(s)) {
          next[Number(id)] = { ...state, running: false }
        }
        return next
      })
      setBulkSync((prev) => ({ ...prev, running: false }))
      refresh()
    }
  }

  const withBusy = useCallback(async (key: string, fn: () => Promise<unknown>) => {
    setBusyAction(key)
    try {
      await fn()
      refresh()
    } catch (e) {
      const err = e as Error
      toast.error(err.message || "操作失败")
    } finally {
      setBusyAction(null)
    }
  }, [refresh])

  const handleEditChannel = useCallback((channel: Channel) => {
    setEditing(channel)
    setCreating(true)
  }, [])

  const startBulkSyncRef = useRef<() => Promise<void>>(startBulkSync)
  startBulkSyncRef.current = startBulkSync

  const pageCommands = useMemo<PageContextCommand[]>(
    () => [
      {
        id: "channels-create",
        title: "新增上游渠道",
        subtitle: "添加 NewAPI / Sub2API / 第三方 / Ollama Cloud 渠道监控",
        keywords: "add create channel 新增 添加 渠道",
        icon: Plus,
        action: () => {
          setEditing(null)
          setCreating(true)
        },
      },
      {
        id: "channels-quick-bootstrap",
        title: "一键导入上游渠道",
        subtitle: "批量粘贴导入多个上游站点或密钥",
        keywords: "import bootstrap 一键导入 批量 渠道",
        icon: Wand2,
        action: () => setQuickBootstrapOpen(true),
      },
      {
        id: "channels-sync-all",
        title: "同步全部已启用渠道",
        subtitle: "实时并发刷新所有已开启监控渠道的余额与订阅状态",
        keywords: "sync all 同步 全部 余额",
        icon: RefreshCw,
        action: () => void startBulkSyncRef.current(),
      },
      {
        id: "channels-filter-failed",
        title: "仅看异常 / 采集失败渠道",
        subtitle: "快速定位存在 last_error 或登录退避的异常渠道",
        keywords: "failed error 异常 失败 报错 筛选",
        icon: AlertTriangle,
        action: () => {
          setQuickFilter("failed")
          setPage(1)
        },
      },
    ],
    [],
  )
  usePageCommands("channels-cards", pageCommands)

  const applyOptimisticMonitor = useCallback(
    (channelID: number, nextEnabled: boolean) => {
      setOptimisticMonitor((prev) => ({ ...prev, [channelID]: nextEnabled }))
      if (onOptimisticChannelsChange && rawChannels) {
        onOptimisticChannelsChange(
          rawChannels.map((c) => (c.id === channelID ? { ...c, monitor_enabled: nextEnabled } : c)),
        )
      }
    },
    [onOptimisticChannelsChange, rawChannels],
  )

  const rollbackOptimisticMonitor = useCallback(
    (channelID: number, prevEnabled: boolean) => {
      setOptimisticMonitor((prev) => {
        const next = { ...prev }
        delete next[channelID]
        return next
      })
      if (onOptimisticChannelsChange && rawChannels) {
        onOptimisticChannelsChange(
          rawChannels.map((c) => (c.id === channelID ? { ...c, monitor_enabled: prevEnabled } : c)),
        )
      }
    },
    [onOptimisticChannelsChange, rawChannels],
  )

  const handleToggleMonitor = useCallback(
    (channel: Channel) => {
      const wasEnabled = channel.monitor_enabled
      const nextEnabled = !wasEnabled
      const nextAction = nextEnabled ? "enable" : "disable"
      const undoAction = wasEnabled ? "enable" : "disable"

      applyOptimisticMonitor(channel.id, nextEnabled)
      setBusyAction(`toggle-${channel.id}`)
      void apiFetch(`/channels/${channel.id}/${nextAction}`, { method: "POST" })
        .then(() => {
          refresh()
          toastWithUndo(`已${wasEnabled ? "暂停" : "开启"}渠道「${channel.name}」监控`, {
            duration: 5200,
            undo: () => {
              applyOptimisticMonitor(channel.id, wasEnabled)
              setBusyAction(`toggle-${channel.id}`)
              void apiFetch(`/channels/${channel.id}/${undoAction}`, { method: "POST" })
                .then(() => {
                  refresh()
                  toast.success(`已撤销，恢复渠道「${channel.name}」原监控状态`)
                })
                .catch((err) => {
                  rollbackOptimisticMonitor(channel.id, nextEnabled)
                  toast.error(err instanceof Error ? err.message : "撤销失败")
                })
                .finally(() => {
                  setBusyAction((cur) => (cur === `toggle-${channel.id}` ? null : cur))
                })
            },
          })
        })
        .catch((err) => {
          rollbackOptimisticMonitor(channel.id, wasEnabled)
          toast.error(err instanceof Error ? err.message : "切换监控状态失败")
        })
        .finally(() => {
          setBusyAction((cur) => (cur === `toggle-${channel.id}` ? null : cur))
        })
    },
    [applyOptimisticMonitor, rollbackOptimisticMonitor, refresh],
  )

  const handleClearLogin = useCallback(async (channel: Channel) => {
    const ok = await confirm({
      title: `清空 ${channel.name} 的登录信息？`,
      description: "将清空缓存会话；Token 模式还会清空已保存的 Access Token、Refresh Token 和 NewAPI Cookie。账号密码本身不会删除。",
      confirmLabel: "清空",
      destructive: true,
    })
    if (!ok) return
    void withBusy(`clear-login-${channel.id}`, async () => {
      await apiFetch(`/channels/${channel.id}/clear-login-info`, { method: "POST" })
      toast.success("已清空登录信息")
    })
  }, [confirm, withBusy])

  const handleDeleteChannel = useCallback(async (channel: Channel) => {
    const ok = await confirm({
      title: `删除渠道 ${channel.name}？`,
      description: "删除后该渠道的余额历史、倍率快照与登录凭据都将一并清除，且无法恢复。",
      confirmLabel: "确认删除",
      destructive: true,
      requireText: channel.name,
      requireTextHint: `此操作不可撤销，请输入渠道名称「${channel.name}」以解锁删除`,
    })
    if (!ok) return
    void withBusy(`delete-${channel.id}`, () =>
      apiFetch(`/channels/${channel.id}`, { method: "DELETE" }),
    )
  }, [confirm, withBusy])

  function renderRedeemSummary(result: ChannelRedeemResult) {
    if (result.type === "subscription") {
      const group = result.group_name ? ` · ${result.group_name}` : ""
      const days = result.validity_days ? ` · ${result.validity_days} 天` : ""
      return `${result.message || "兑换成功"}${group}${days}`
    }
    if (result.type === "concurrency") {
      const extra = result.new_concurrency != null ? ` · 当前并发 ${result.new_concurrency}` : ""
      return `${result.message || "兑换成功"}${extra}`
    }
    if (result.type === "bonus" || result.type === "subsite_bonus") {
      const bonus = result.value > 0 ? ` · +${money(result.value)}` : ""
      return `${result.message || "赠金兑换成功"}${bonus}`
    }
    const extra = result.new_balance != null ? ` · 当前余额 ${money(result.new_balance)}` : ""
    return `${result.message || "兑换成功"}${extra}`
  }

  return (
    <section className="flex h-full min-h-0 flex-col space-y-3">
      <PageHeader
        title="渠道管理"
        description={
          <span className="tabular-nums">
            {effectiveScopeLabel ? `${effectiveScopeLabel} · ` : ""}
            {channels
              ? hasActiveFilter
                ? `命中 ${filteredTotal} / 共 ${totalChannels} 个渠道`
                : totalChannels > 0
                  ? `显示 ${rangeStart}–${rangeEnd} / 共 ${totalChannels} 个渠道`
                  : "0 个渠道"
              : "渠道列表"}
          </span>
        }
        onRefresh={() => void triggerLocalRefresh()}
        refreshing={manualRefreshing}
        actions={
          <div className="flex flex-wrap items-center gap-2">
            {extraActions}
            <Button
              variant="outline"
              size="sm"
              className="h-8 gap-1.5 ops-radius text-xs"
              disabled={anySyncRunning || !(channels ?? []).some((channel) => channel.monitor_enabled)}
              onClick={() => void startBulkSync()}
            >
              <RefreshCw className={cn("size-3.5", bulkSync.running && "animate-spin")} />
              {bulkSync.running ? `同步中 ${bulkSync.completed}/${bulkSync.total}` : "同步已启用"}
            </Button>
            <Button
              variant="outline"
              size="sm"
              className="h-8 gap-1.5 ops-radius text-xs"
              disabled={channelsLoading || totalChannels === 0}
              onClick={() => setGroupsOpen(true)}
            >
              <Tags className="size-3.5" />
              {"分组"}
            </Button>
            <Button
              variant="outline"
              size="sm"
              className="h-8 gap-1.5 ops-radius text-xs"
              onClick={() => setQuickBootstrapOpen(true)}
            >
              <Wand2 className="size-3.5" />
              {"一键导入"}
            </Button>
            <Button
              size="sm"
              className="h-8 gap-1.5 ops-radius text-xs"
              onClick={() => {
                setEditing(null)
                setCreating(true)
              }}
            >
              <Plus className="size-3.5" />
              {"新增"}
            </Button>
          </div>
        }
      />

      {channelsError ? <div role="alert" className="flex flex-wrap items-center justify-between gap-2 ops-radius border border-danger/30 bg-danger/5 px-3 py-2 text-xs text-danger"><span>{channels ? "刷新失败，保留上次渠道数据。" : "渠道读取失败。"}{channelsError}</span><Button variant="outline" size="sm" onClick={() => void triggerLocalRefresh()} disabled={manualRefreshing}>重试</Button></div> : null}
      {channelsLoading && !channels ? (
        <div aria-busy="true" className="grid grid-cols-[repeat(auto-fit,minmax(min(100%,320px),1fr))] gap-3">
          <span className="sr-only">正在读取渠道</span>
          {[0, 1].map((item) => <Card key={item} className="gap-3 p-3"><Skeleton className="h-5 w-1/2" /><div className="grid grid-cols-2 gap-2">{[0, 1, 2, 3].map((tile) => <Skeleton key={tile} className="h-16" />)}</div><Skeleton className="h-16" /><Skeleton className="h-8" /></Card>)}
        </div>
      ) : !channels ? null : totalChannels === 0 ? (
        <div className="ops-panel-radius border border-dashed border-border px-4 py-10 text-center">
          <p className="text-sm text-muted-foreground">
            {effectiveIsMainScope
              ? "还没有任何渠道。"
              : `当前实例「${effectiveScopeLabel || "NewAPI"}」暂无绑定渠道。`}
          </p>
          {!effectiveIsMainScope ? (
            <p className="mt-1 text-xs text-muted-foreground">
              在当前主站添加上游渠道，渠道将归属此主站。
            </p>
          ) : null}
          <div className="mt-3 flex flex-wrap items-center justify-center gap-2">
            <Button
              size="sm"
              className="gap-1.5 ops-radius"
              onClick={() => setQuickBootstrapOpen(true)}
            >
              <Wand2 className="size-3.5" />
              {"一键登录并自动同步"}
            </Button>
            <Button
              size="sm"
              variant="outline"
              className="gap-1.5 ops-radius"
              onClick={() => {
                setEditing(null)
                setCreating(true)
              }}
            >
              <Plus className="size-3.5" />
              {"手工添加渠道"}
            </Button>
          </div>
        </div>
      ) : (
        <div className="flex flex-1 flex-col gap-3">
          <div className="ops-surface flex flex-col gap-2 ops-panel-radius border px-3 py-2.5 2xl:flex-row 2xl:items-center 2xl:justify-between">
            <div className="flex flex-wrap items-center gap-1.5" role="group" aria-label="渠道状态筛选">
              {([
                { key: "all", label: "全部" },
                { key: "low", label: "低余额" },
                { key: "depleted", label: "耗尽/为负" },
                { key: "failed", label: "采集失败" },
                { key: "paused", label: "暂停监控" },
                { key: "unfetched", label: "未获取余额" },
              ] as const).map((item) => {
                const active = quickFilter === item.key
                const count = quickFilterCounts[item.key]
                return (
                  <button
                    key={item.key}
                    type="button"
                    aria-pressed={active}
                    onClick={() => {
                      setQuickFilter(item.key)
                      setPage(1)
                    }}
                    className={cn(
                      "inline-flex cursor-pointer items-center gap-1 ops-badge-radius border px-2 py-1 text-xs font-medium transition-colors",
                      active
                        ? "border-brand/50 bg-brand/12 text-brand"
                        : "border-border/80 bg-background text-muted-foreground hover:border-[var(--ops-state-hover-border)] hover:text-foreground",
                    )}
                  >
                    <span>{item.label}</span>
                    <span className="font-mono text-[0.7rem] opacity-80 tabular-nums">{count}</span>
                  </button>
                )
              })}
            </div>
            <div className="flex flex-wrap items-center gap-2 sm:flex-nowrap">
              <SearchInput
                value={searchQuery}
                onChange={(next) => {
                  setSearchQuery(next)
                  setPage(1)
                }}
                placeholder="搜渠道 / 域名 / 账号"
                ariaLabel="搜索渠道"
                className="w-full min-w-[180px] flex-1 sm:w-52 sm:flex-none"
              />
              <Select value={sortMode} onValueChange={(v) => changeSortMode(v as ChannelSortMode)}>
                <SelectTrigger size="sm" aria-label="渠道排序方式" className="h-8 min-w-36 shrink-0 ops-radius bg-background text-xs">
                  <ArrowUpDown className="mr-1 size-3.5 text-muted-foreground" />
                  <SelectValue />
                </SelectTrigger>
                <SelectContent align="end">
                  <SelectItem value="risk">异常与风险优先</SelectItem>
                  <SelectItem value="balance-desc">余额：从高到低</SelectItem>
                  <SelectItem value="balance-asc">余额：从低到高</SelectItem>
                  <SelectItem value="today-cost-desc">今日消耗：从高到低</SelectItem>
                  <SelectItem value="total-cost-desc">累计消耗：从高到低</SelectItem>
                  <SelectItem value="name-asc">渠道名称 A–Z</SelectItem>
                  <SelectItem value="manual">手动排序值</SelectItem>
                </SelectContent>
              </Select>
              {hasActiveFilter ? (
                <Button
                  type="button"
                  variant="ghost"
                  size="sm"
                  className="h-8 px-2 text-xs text-muted-foreground hover:text-foreground"
                  onClick={() => {
                    setSearchQuery("")
                    setQuickFilter("all")
                    setPage(1)
                  }}
                >
                  清空筛选
                </Button>
              ) : null}
            </div>
          </div>

          {hiddenCreatedNotice ? (
            <div role="status" className="flex flex-wrap items-center justify-between gap-2 ops-radius border border-brand/35 bg-brand/5 px-3 py-2 text-xs">
              <span>
                已新增渠道「<strong className="font-medium text-foreground">{hiddenCreatedNotice.name}</strong>」，因当前{hiddenCreatedNotice.reason}暂未显示。
              </span>
              <div className="flex items-center gap-2">
                <Button
                  type="button"
                  size="sm"
                  variant="outline"
                  className="h-7 text-xs"
                  onClick={() => {
                    const target = hiddenCreatedNotice
                    setSearchQuery("")
                    setQuickFilter("all")
                    setHiddenCreatedNotice(null)
                    setPendingLocate({ id: target.id, name: target.name })
                  }}
                >
                  查看刚新增的渠道
                </Button>
                <Button
                  type="button"
                  size="sm"
                  variant="ghost"
                  className="h-7 px-2 text-xs text-muted-foreground"
                  onClick={() => setHiddenCreatedNotice(null)}
                >
                  关闭
                </Button>
              </div>
            </div>
          ) : null}

          {filteredTotal === 0 ? (
            <div className="ops-panel-radius border border-dashed border-border px-4 py-10 text-center">
              <p className="text-sm text-muted-foreground">当前筛选条件下没有匹配的渠道。</p>
              <Button
                type="button"
                variant="outline"
                size="sm"
                className="mt-3 text-xs"
                onClick={() => {
                  setSearchQuery("")
                  setQuickFilter("all")
                  setPage(1)
                }}
              >
                重置筛选条件
              </Button>
            </div>
          ) : (
            <>
              <div className="grid grid-cols-[repeat(auto-fit,minmax(min(100%,320px),1fr))] items-stretch gap-3">
                {visibleChannels.map((c) => (
                  <ChannelCardItem
                    key={c.id}
                    channel={c}
                    changedToday={changesByChannel.has(c.id)}
                    highlighted={highlightedChannelID === c.id}
                    syncState={syncState[c.id]}
                    anySyncRunning={anySyncRunning}
                    toggleBusy={busyAction === `toggle-${c.id}`}
                    clearLoginBusy={busyAction === `clear-login-${c.id}`}
                    deleteBusy={busyAction === `delete-${c.id}`}
                    onEdit={handleEditChannel}
                    onSync={startStream}
                    onOpenRechargeHistory={setRechargeHistory}
                    onOpenRecharge={setRecharging}
                    onOpenRedeem={setRedeeming}
                    onOpenKeys={(target) => {
                      navigate(`/channels/keys?channel_id=${target.id}`)
                    }}
                    onToggleMonitor={handleToggleMonitor}
                    onClearLogin={handleClearLogin}
                    onDelete={handleDeleteChannel}
                  />
                ))}
              </div>

              <div className="mt-auto pt-1">
                <DataPagination
                  page={currentPage}
                  pageSize={pageSize}
                  total={filteredTotal}
                  pageSizeOptions={channelPageSizeOptions}
                  allowAllOption
                  onPageChange={setPage}
                  onPageSizeChange={changePageSize}
                  itemLabel="个渠道"
                  className="ops-surface ops-panel-radius border px-3 py-2"
                />
              </div>
            </>
          )}
        </div>
      )}

      {formMounted ? (
        <Suspense fallback={null}>
          <ChannelFormDialog
            open={creating}
            onOpenChange={(v) => {
              setCreating(v)
              if (!v) setEditing(null)
            }}
            channel={editing}
            onCreated={handleChannelCreated}
          />
        </Suspense>
      ) : null}

      <ChannelGroupsDialog
        open={groupsOpen}
        onOpenChange={setGroupsOpen}
        channels={channels ?? []}
      />

      {redeemMounted ? (
        <Suspense fallback={null}>
          <ChannelRedeemDialog
            open={redeeming != null}
            onOpenChange={(v) => {
              if (!v) setRedeeming(null)
            }}
            channel={redeeming}
            onSuccess={(result) => {
              toast.success(renderRedeemSummary(result))
            }}
            onEditChannel={(ch) => {
              setRedeeming(null)
              handleEditChannel(ch)
            }}
          />
        </Suspense>
      ) : null}

      {rechargeMounted ? (
        <Suspense fallback={null}>
          <ChannelRechargeDialog
            open={recharging != null}
            onOpenChange={(v) => {
              if (!v) setRecharging(null)
            }}
            channel={recharging}
            onOpenRedeem={() => {
              const target = recharging
              setRecharging(null)
              if (target) setRedeeming(target)
            }}
          />
        </Suspense>
      ) : null}

      {rechargeHistoryMounted ? (
        <Suspense fallback={null}>
          <ChannelRechargeHistoryDialog
            open={rechargeHistory != null}
            onOpenChange={(v) => {
              if (!v) setRechargeHistory(null)
            }}
            channel={rechargeHistory}
            onOpenRecharge={(channel) => setRecharging(channel)}
          />
        </Suspense>
      ) : null}

      {apiKeysMounted ? (
        <Suspense fallback={null}>
          <ChannelAPIKeysDialog
            open={managingKeys != null}
            onOpenChange={(v) => {
              if (!v) setManagingKeys(null)
            }}
            channel={managingKeys}
          />
        </Suspense>
      ) : null}

      {quickBootstrapMounted ? (
        <Suspense fallback={null}>
          <QuickBootstrapDialog
            open={quickBootstrapOpen}
            onOpenChange={setQuickBootstrapOpen}
          />
        </Suspense>
      ) : null}

      {confirmDialog}
    </section>
  )
}

interface ChannelCardItemProps {
  channel: Channel
  changedToday: boolean
  highlighted?: boolean
  syncState?: ChannelSyncState
  anySyncRunning: boolean
  toggleBusy: boolean
  clearLoginBusy: boolean
  deleteBusy: boolean
  onEdit: (channel: Channel) => void
  onSync: (channel: Channel, action: "sync" | "test-login") => void
  onOpenRechargeHistory: (channel: Channel) => void
  onOpenRecharge: (channel: Channel) => void
  onOpenRedeem: (channel: Channel) => void
  onOpenKeys: (channel: Channel) => void
  onToggleMonitor: (channel: Channel) => void
  onClearLogin: (channel: Channel) => void
  onDelete: (channel: Channel) => void
}

const ChannelCardItem = memo(function ChannelCardItem({
  channel: c,
  changedToday,
  highlighted = false,
  syncState,
  anySyncRunning,
  toggleBusy,
  clearLoginBusy,
  deleteBusy,
  onEdit,
  onSync,
  onOpenRechargeHistory,
  onOpenRecharge,
  onOpenRedeem,
  onOpenKeys,
  onToggleMonitor,
  onClearLogin,
  onDelete,
}: ChannelCardItemProps) {
  const [errorExpanded, setErrorExpanded] = useState(false)
  const status = statusOf(c)
  const meta = statusMap[status]
  const safeSiteUrl = safeExternalURL(c.site_url)
  const syncRunning = Boolean(syncState?.running)
  const activeDupWarnings = (c.duplicate_wallet_warnings ?? []).filter((w) => w.monitor_enabled)
  const supportsSessionLogin = c.type === "newapi" || c.type === "sub2api"
  const supportsRedeem = c.type === "newapi" || c.type === "sub2api"
  const supportsKeys = c.type === "newapi" || c.type === "sub2api" || c.type === "third_party_relay"
  const isLongError = Boolean(c.last_error && (c.last_error.length > 60 || c.last_error.includes("\n")))
  const typeDotClass =
    c.type === "newapi"
      ? "bg-brand"
      : c.type === "third_party_media" || c.type === "api_compat" || c.type === "third_party_relay"
        ? "bg-info"
        : c.type === "ollama"
          ? "bg-warning"
          : "bg-success"

  return (
    <Card
      data-channel-card-id={c.id}
      data-highlighted={highlighted ? "true" : undefined}
      className={cn(
        "ops-cv-card @container/channel-card flex h-full min-w-0 flex-col gap-0 border border-border p-2.5 transition-[border-color,box-shadow] sm:p-3",
        highlighted && "border-brand ring-2 ring-brand/45",
        c.monitor_enabled && status === "failed"
          ? "border-danger/40 ops-card-breathe-danger"
          : c.monitor_enabled && status === "low"
            ? "border-warning/35 ops-card-breathe-warning"
            : c.monitor_enabled && status === "healthy"
              ? "ops-card-breathe-success"
              : "",
      )}
    >
      <div className="grid grid-cols-[minmax(0,1fr)_auto] items-start gap-x-2 gap-y-1.5">
        <span className="break-words text-sm font-semibold text-foreground">{c.name}</span>
        <div className="col-span-2 row-start-2 flex min-w-0 flex-wrap items-center gap-1.5">
          <span
            className="inline-flex items-center gap-1.5 rounded-[6px] bg-foreground/[0.045] px-1.5 py-0.5 text-[11px] font-medium text-foreground/80 ring-1 ring-inset ring-foreground/[0.07] dark:bg-white/[0.06] dark:text-foreground/85 dark:ring-white/[0.08]"
          >
            <span className={cn("size-1.5 shrink-0 rounded-full", typeDotClass)} aria-hidden="true" />
            {channelTypeLabel(c.type)}
          </span>
          {!c.monitor_enabled ? (
            <span className="inline-flex items-center gap-1 rounded-[6px] bg-warning/[0.09] px-1.5 py-0.5 text-[11px] font-medium text-warning ring-1 ring-inset ring-warning/15">
              <span className="size-1.5 shrink-0 rounded-full bg-warning" aria-hidden="true" />
              {"已暂停"}
            </span>
          ) : null}
          {isLowBalance(c) ? (
            <span className="inline-flex items-center gap-1 rounded-[6px] bg-warning/[0.09] px-1.5 py-0.5 text-[11px] font-medium text-warning ring-1 ring-inset ring-warning/15">
              <span className="size-1.5 shrink-0 rounded-full bg-warning" aria-hidden="true" />
              余额不足
            </span>
          ) : null}
          {changedToday && c.monitor_enabled && !c.last_error ? (
            <span className="inline-flex items-center gap-1 rounded-[6px] bg-brand/[0.08] px-1.5 py-0.5 text-[11px] font-medium text-brand ring-1 ring-inset ring-brand/15">
              <span className="size-1.5 shrink-0 rounded-full bg-brand" aria-hidden="true" />
              今日变价
            </span>
          ) : null}
          {c.monitor_enabled && activeDupWarnings.length > 0 ? (
            <Tooltip delayDuration={150}>
              <TooltipTrigger asChild>
                <span className="inline-flex items-center gap-1 rounded-[6px] bg-warning/[0.11] px-1.5 py-0.5 text-[11px] font-medium text-warning ring-1 ring-inset ring-warning/20">
                  <span className="size-1.5 shrink-0 rounded-full bg-warning" aria-hidden="true" />
                  {activeDupWarnings.some((w) => w.level === "confirmed") ? "重复钱包监控" : "可能同钱包"}
                </span>
              </TooltipTrigger>
              <TooltipContent side="top" className="max-w-xs text-xs">
                {activeDupWarnings.map((w) => `${w.channel_name}：${w.reason}`).join("；")}
              </TooltipContent>
            </Tooltip>
          ) : null}
        </div>
        <div className="col-start-2 row-start-1 flex shrink-0 items-center gap-1.5">
          <div className="text-right text-xs leading-4 text-muted-foreground">
            <p>{relativeTime(c.last_balance_at ?? c.updated_at)}</p>
          </div>
          <Tooltip delayDuration={150}>
            <TooltipTrigger asChild>
              <Button
                variant="ghost"
                size="icon-sm"
                className="size-7 text-muted-foreground hover:text-foreground"
                aria-label={`编辑 ${c.name} 渠道配置`}
                onClick={() => onEdit(c)}
              >
                <Pencil className="size-3.5" />
              </Button>
            </TooltipTrigger>
            <TooltipContent side="top" className="text-xs">
              {"编辑渠道配置"}
            </TooltipContent>
          </Tooltip>
          <Tooltip delayDuration={150}>
            <TooltipTrigger asChild>
              {safeSiteUrl ? (
                <Button
                  asChild
                  variant="ghost"
                  size="icon-sm"
                  className="size-7 text-muted-foreground hover:text-foreground"
                >
                  <a
                    href={safeSiteUrl}
                    target="_blank"
                    rel="noopener noreferrer"
                    aria-label={`新窗口打开 ${c.name} 站点地址`}
                  >
                    <ExternalLink className="size-3.5" />
                  </a>
                </Button>
              ) : (
                <Button
                  variant="ghost"
                  size="icon-sm"
                  className="size-7 text-muted-foreground"
                  disabled
                  aria-label={`${c.name} 站点地址不可用`}
                >
                  <ExternalLink className="size-3.5" />
                </Button>
              )}
            </TooltipTrigger>
            <TooltipContent side="top" className="text-xs">
              {safeSiteUrl ? "新窗口打开站点地址" : "站点地址无效"}
            </TooltipContent>
          </Tooltip>
        </div>
      </div>

      <div className="mt-2.5 grid grid-cols-2 gap-1.5 @min-[500px]/channel-card:grid-cols-3">
        <StatTile label="余额">
          {c.type === "api_compat" && c.last_balance == null ? (
            <span className="block text-xs font-medium text-muted-foreground">仅模型目录</span>
          ) : (
            <Tooltip delayDuration={150}>
              <TooltipTrigger asChild>
                <span tabIndex={0} className="block break-all rounded-sm font-mono outline-offset-2 focus-visible:outline-2 focus-visible:outline-ring">{money(c.last_balance)}</span>
              </TooltipTrigger>
              <TooltipContent side="top" className="text-xs">
                {rechargeMultiplierTip(c)}
              </TooltipContent>
            </Tooltip>
          )}
          {c.balance_detail ? (
            <p className="mt-0.5 truncate text-[0.7rem] leading-4 text-muted-foreground" title={formatBalanceDetailSummary(c)}>
              {formatBalanceDetailSummary(c)}
            </p>
          ) : null}
        </StatTile>
        <StatTile label="今日成本">{(c.type === "ollama" || c.type === "api_compat") && c.today_cost == null ? "不支持" : money(c.today_cost)}</StatTile>
        <StatTile label="累计成本">{(c.type === "ollama" || c.type === "api_compat" || c.type === "third_party_relay") && c.total_cost == null ? "不支持" : money(c.total_cost)}</StatTile>
        <StatTile label="阈值 / 状态">
          <div className="flex min-w-0 flex-wrap items-center gap-1.5">
            <Tooltip delayDuration={150}>
              <TooltipTrigger asChild>
                <span tabIndex={0} className="break-all rounded-sm text-xs font-medium text-foreground outline-offset-2 focus-visible:outline-2 focus-visible:outline-ring">
                  {c.balance_threshold > 0 ? money(c.balance_threshold) : "未设置"}
                </span>
              </TooltipTrigger>
              <TooltipContent side="top" className="text-xs">
                {c.balance_threshold > 0
                  ? `余额低于 ${money(c.balance_threshold)} 时通知`
                  : "未开启低余额通知"}
              </TooltipContent>
            </Tooltip>
            <span className="text-xs text-muted-foreground">/</span>
            <span className={cn("inline-flex shrink-0 items-center gap-1 rounded-[6px] px-1.5 py-0.5 ops-text-2xs font-medium ring-1 ring-inset", meta.cls)}>
              <span className={cn("size-1.5 shrink-0 rounded-full", meta.dot)} aria-hidden="true" />
              {meta.label}
            </span>
          </div>
        </StatTile>
        <ChannelSubscriptionUsageMetricTiles channel={c} />
        {c.last_error ? (
          <div className="col-span-full rounded-md border border-danger/25 bg-danger/[0.04] px-2.5 py-1.5">
            <div className="flex items-start justify-between gap-1.5">
              <p
                className={cn(
                  "min-w-0 flex-1 break-words text-xs leading-4 text-danger",
                  errorExpanded ? "max-h-28 overflow-y-auto whitespace-pre-wrap pr-1" : "line-clamp-1",
                )}
                title={c.last_error}
              >
                {c.last_error}
              </p>
              <div className="flex shrink-0 items-center gap-0.5">
                <CopyButton
                  text={c.last_error}
                  toastLabel="已复制错误详情"
                  title="复制错误详情"
                  ariaLabel={`复制 ${c.name} 错误详情`}
                  className="size-5 text-danger/80 hover:text-danger"
                />
                {isLongError ? (
                  <button
                    type="button"
                    onClick={() => setErrorExpanded((prev) => !prev)}
                    className="cursor-pointer rounded px-1 py-0.5 text-[0.7rem] font-medium text-danger/85 hover:bg-danger/10 hover:text-danger"
                  >
                    {errorExpanded ? "收起" : "展开"}
                  </button>
                ) : null}
              </div>
            </div>
          </div>
        ) : null}
      </div>

      <InlineRates channelID={c.id} />

      <div className="mt-2.5 grid grid-cols-2 gap-1.5 sm:grid-cols-3">
        <Button
          variant="outline"
          size="sm"
          className="gap-1 text-xs"
          disabled={syncRunning || anySyncRunning}
          onClick={() => onSync(c, "sync")}
        >
          <RefreshCw
            className={cn("size-3", syncRunning && "animate-spin")}
          />
          {c.monitor_enabled ? "同步" : "手动同步"}
        </Button>
        {supportsKeys ? (
          <Button
            variant="outline"
            size="sm"
            className="gap-1 text-xs"
            onClick={() => onOpenKeys(c)}
          >
            <KeyRound className="size-3" />
            {"密钥"}
          </Button>
        ) : null}
        <Button
          variant="outline"
          size="sm"
          className="gap-1 text-xs"
          onClick={() => onOpenRecharge(c)}
        >
          <CreditCard className="size-3" />
          {"打开充值"}
        </Button>
      </div>

      <SyncProgressStrip state={syncState ?? emptySyncState()} />

      <div className="mt-auto pt-3">
        <div className="flex items-center justify-between gap-2 border-t border-border pt-2.5">
          <Button
            variant="ghost"
            size="sm"
            className="gap-1 text-xs text-muted-foreground"
            disabled={toggleBusy}
            onClick={() => onToggleMonitor(c)}
          >
            {c.monitor_enabled ? (
              <Pause className="size-3" />
            ) : (
              <Play className="size-3" />
            )}
            {c.monitor_enabled ? "暂停监控" : "恢复监控"}
          </Button>
          <DropdownMenu>
            <DropdownMenuTrigger asChild>
              <Button
                variant="ghost"
                size="sm"
                className="gap-1 text-xs text-muted-foreground"
                disabled={clearLoginBusy || deleteBusy}
              >
                <MoreHorizontal className="size-3" />
                {"更多"}
              </Button>
            </DropdownMenuTrigger>
            <DropdownMenuContent align="end" className="w-44">
              {supportsRedeem ? (
                <DropdownMenuItem
                  onSelect={(e) => {
                    e.preventDefault()
                    onOpenRedeem(c)
                  }}
                >
                  <Gift className="size-3.5" />
                  {"兑换卡密"}
                </DropdownMenuItem>
              ) : null}
              <DropdownMenuItem
                onSelect={(e) => {
                  e.preventDefault()
                  onOpenRechargeHistory(c)
                }}
              >
                <History className="size-3.5" />
                {"充值记录"}
              </DropdownMenuItem>
              {supportsSessionLogin ? (
                <>
                  <DropdownMenuItem
                    disabled={syncRunning || anySyncRunning}
                    onSelect={(e) => {
                      e.preventDefault()
                      onSync(c, "test-login")
                    }}
                  >
                    <LogIn className="size-3.5" />
                    {"测试登录"}
                  </DropdownMenuItem>
                  <DropdownMenuSeparator />
                  <DropdownMenuItem
                    disabled={clearLoginBusy}
                    onSelect={(e) => {
                      e.preventDefault()
                      void onClearLogin(c)
                    }}
                  >
                    <XCircle className="size-3.5" />
                    {"清空登录信息"}
                  </DropdownMenuItem>
                </>
              ) : null}
              <DropdownMenuSeparator />
              <DropdownMenuItem
                variant="destructive"
                disabled={deleteBusy}
                onSelect={(e) => {
                  e.preventDefault()
                  void onDelete(c)
                }}
              >
                <Trash2 className="size-3.5" />
                {"删除"}
              </DropdownMenuItem>
            </DropdownMenuContent>
          </DropdownMenu>
        </div>
      </div>
    </Card>
  )
})
