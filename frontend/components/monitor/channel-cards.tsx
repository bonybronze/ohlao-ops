"use client"

import { lazy, memo, Suspense, useCallback, useEffect, useMemo, useRef, useState } from "react"
import { toast } from "sonner"
import {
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
  Search,
  Tags,
  Trash2,
  Gift,
  ChevronsLeft,
  ChevronsRight,
  History,
  Wand2,
  XCircle,
} from "lucide-react"
import { Card } from "@/components/ui/card"
import { Button } from "@/components/ui/button"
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
import { Input } from "@/components/ui/input"
import { ScrollArea } from "@/components/ui/scroll-area"
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table"
import { useConfirm } from "@/components/ui/confirm-dialog"
import { useChannels, useChannelRates, useRateChanges } from "@/lib/queries"
import { apiFetch } from "@/lib/api"
import { useTriggerRefresh } from "@/lib/refresh-context"
import { channelTypeLabel, decimal, formatRatio, money, relativeTime } from "@/lib/format"
import { cn, safeStorageGet, safeStorageSet } from "@/lib/utils"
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
type ChannelPageSize = 6 | 9 | 12 | 18 | "all"
type GroupSortMode = "channel-asc" | "channel-desc" | "ratio-asc" | "ratio-desc"

const CHANNEL_PAGE_SIZE_KEY = "ohlao_ops_channel_page_size_v1"
const channelPageSizeOptions: ChannelPageSize[] = [6, 9, 12, 18, "all"]

function readChannelPageSize(): ChannelPageSize {
  const stored = safeStorageGet(CHANNEL_PAGE_SIZE_KEY)
  if (stored === "all") return "all"
  const value = Number(stored)
  return channelPageSizeOptions.includes(value as ChannelPageSize) ? value as ChannelPageSize : 6
}

function pageNumbers(currentPage: number, totalPages: number) {
  const first = Math.max(1, currentPage - 3)
  const last = Math.min(totalPages, currentPage + 3)
  return Array.from({ length: last - first + 1 }, (_, i) => first + i)
}

function statusOf(c: Channel): Status {
  if (c.last_error) return "failed"
  if (c.last_balance == null) return "idle"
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

const statusMap: Record<Status, { label: string; cls: string }> = {
  healthy: { label: "正常", cls: "text-success bg-success/10" },
  low: { label: "低余额", cls: "text-warning bg-warning/10" },
  failed: { label: "异常", cls: "text-danger bg-danger/10" },
  idle: { label: "尚未采集", cls: "text-muted-foreground bg-muted/40" },
}

function StatTile({ label, children }: { label: string; children: React.ReactNode }) {
  return (
    <div className="flex min-h-16 min-w-0 flex-col justify-between gap-2 rounded-md border border-border bg-muted/20 px-2.5 py-2">
      <span className="text-[11px] leading-none text-muted-foreground">{label}</span>
      <div className="min-w-0 break-all text-[13px] font-semibold leading-tight tabular-nums text-foreground">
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

/** ratioTone 按倍率给 chip 上色，与 ChannelRatesPanel 共用同一套规则。 */
function ratioTone(r: number): string {
  if (r <= 0.8) return "bg-success/10 text-success ring-success/20"
  if (r > 2) return "bg-danger/10 text-danger ring-danger/20"
  if (r > 1.2) return "bg-warning/10 text-warning ring-warning/20"
  return "bg-muted text-foreground ring-border"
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
        <p className="text-[11px] text-muted-foreground">
          {rates.length} 个分组
        </p>
        {hasOverflow ? (
          <Popover open={popoverOpen} onOpenChange={setPopoverOpen}>
            <PopoverTrigger asChild>
              <button
                type="button"
                aria-expanded={popoverOpen}
                className="inline-flex items-center gap-0.5 rounded px-1.5 py-0.5 text-[11px] text-muted-foreground transition-colors hover:bg-muted/60 hover:text-foreground"
              >
                {popoverOpen ? "收起" : "全部"}
                <ChevronDown
                  className={cn(
                    "size-3 transition-transform duration-200",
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
                <span className="text-[10px] text-muted-foreground">按倍率升序</span>
              </div>
              <div className="max-h-64 overflow-y-auto overscroll-contain pr-1">
                <div className="flex flex-wrap gap-1">
                  {rates.map((r) => (
                      <span
                        key={r.id}
                        title={
                          r.description
                            ? `${r.model_name} · ${r.description} · 更新于 ${relativeTime(r.last_seen_at)}`
                            : `${r.model_name} · 更新于 ${relativeTime(r.last_seen_at)}`
                        }
                        className={cn(
                          "inline-flex items-center gap-1 rounded px-1.5 py-0.5 text-[11px] ring-1 ring-inset",
                          ratioTone(r.ratio),
                        )}
                      >
                        <span className="font-medium">{r.model_name}</span>
                        <span className="rounded bg-primary/10 px-1 font-semibold tabular-nums text-primary ring-1 ring-inset ring-primary/15">
                          {formatRatio(r.ratio)}
                        </span>
                      </span>
                    ))}
                </div>
              </div>
            </PopoverContent>
          </Popover>
        ) : null}
      </div>

      <div className="relative min-h-12">
        <div
          ref={chipBoxRef}
          className="flex max-h-12 flex-wrap gap-1 overflow-hidden"
        >
          {previewRates.map((r) => (
            <span
              key={r.id}
              title={
                r.description
                  ? `${r.model_name} · ${r.description} · 更新于 ${relativeTime(r.last_seen_at)}`
                  : `${r.model_name} · 更新于 ${relativeTime(r.last_seen_at)}`
              }
              className={cn(
                "inline-flex cursor-default items-center gap-1 rounded px-1.5 py-0.5 text-[11px] ring-1 ring-inset transition-colors hover:bg-muted/60",
                ratioTone(r.ratio),
              )}
            >
              <span className="font-medium">{r.model_name}</span>
              <span className="rounded bg-primary/10 px-1 font-semibold tabular-nums text-primary ring-1 ring-inset ring-primary/15">
                {formatRatio(r.ratio)}
              </span>
            </span>
          ))}
        </div>
        {/* 固定 2 行预览底部淡出提示 */}
        {hasOverflow ? (
          <div className="pointer-events-none absolute inset-x-0 bottom-0 h-4 bg-linear-to-t from-card to-transparent" />
        ) : null}
      </div>
    </div>
  )
})

export function safeExternalURL(raw?: string | null): string | null {
  const value = (raw ?? "").trim()
  if (!value) return null
  try {
    const u = new URL(value)
    if (u.protocol === "http:" || u.protocol === "https:") return u.toString()
  } catch {
    return null
  }
  return null
}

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
          <div className="relative min-w-0 flex-1">
            <Search className="pointer-events-none absolute left-2.5 top-1/2 size-4 -translate-y-1/2 text-muted-foreground" />
            <Input
              value={query}
              onChange={(e) => setQuery(e.target.value)}
              placeholder="搜索渠道、分组或倍率"
              className="h-9 pl-8 text-xs"
            />
          </div>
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
          <Table className="text-xs">
            <TableHeader>
              <TableRow>
                <TableHead className="h-9 font-medium text-muted-foreground">{"渠道"}</TableHead>
                <TableHead className="h-9 font-medium text-muted-foreground">{"类型"}</TableHead>
                <TableHead className="h-9 font-medium text-muted-foreground">{"分组"}</TableHead>
                <TableHead className="h-9 text-right font-medium text-muted-foreground">{"倍率"}</TableHead>
                <TableHead className="h-9 text-right font-medium text-muted-foreground">{"更新"}</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {loading ? (
                <TableRow>
                  <TableCell colSpan={5} className="h-24 text-center text-xs text-muted-foreground">
                    {"加载中…"}
                  </TableCell>
                </TableRow>
              ) : error && rows.length === 0 ? (
                <TableRow>
                  <TableCell colSpan={5} className="h-24 text-center text-xs text-danger">
                    {error}
                  </TableCell>
                </TableRow>
              ) : filteredRows.length === 0 ? (
                <TableRow>
                  <TableCell colSpan={5} className="h-24 text-center text-xs text-muted-foreground">
                    {rows.length === 0 ? "暂无分组数据" : "没有匹配的分组"}
                  </TableCell>
                </TableRow>
              ) : (
                filteredRows.map(({ key, channel, rate }) => (
                  <TableRow key={key}>
                    <TableCell>{channel.name}</TableCell>
                    <TableCell>
                      <span
                        className={cn(
                          "inline-flex items-center rounded px-1.5 py-0.5 text-[10px] font-normal ring-1 ring-inset",
                          channel.type === "newapi"
                            ? "bg-brand/10 text-brand ring-brand/20"
                            : "bg-sky-500/10 text-sky-700 ring-sky-500/25 dark:text-sky-300",
                        )}
                      >
                        {channelTypeLabel(channel.type)}
                      </span>
                    </TableCell>
                    <TableCell className="min-w-60 whitespace-normal">
                      <div>{rate.model_name}</div>
                      {rate.description ? (
                        <div className="mt-0.5 line-clamp-2 text-xs text-muted-foreground">
                          {rate.description}
                        </div>
                      ) : null}
                    </TableCell>
                    <TableCell className="text-right tabular-nums">
                      <span className={cn("rounded px-1.5 py-0.5 ring-1 ring-inset", ratioTone(rate.ratio))}>
                        {formatRatio(rate.ratio)}
                      </span>
                    </TableCell>
                    <TableCell className="text-right text-muted-foreground">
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
        "animate-in fade-in slide-in-from-top-1 duration-300",
        // 出场：和 scheduleHide 里的 500ms 对齐
        "transition-all duration-500 ease-out",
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
                className="flex items-start gap-2 text-xs animate-in fade-in duration-200"
              >
                <Icon
                  className={cn("size-3.5 shrink-0", tone, running && "animate-spin")}
                />
                <span className="w-9 shrink-0 text-[11px] text-muted-foreground">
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

export function ChannelCards() {
  const { data: channels, loading: channelsLoading, fetching: channelsFetching, error: channelsError } = useChannels()
  const recentChanges = useRateChanges(1, 100)
  const [page, setPage] = useState(1)
  const [pageSize, setPageSize] = useState<ChannelPageSize>(readChannelPageSize)
  const refresh = useTriggerRefresh()
  const { confirm, dialog: confirmDialog } = useConfirm()
  const [editing, setEditing] = useState<Channel | null>(null)
  const [creating, setCreating] = useState(false)
  const [quickBootstrapOpen, setQuickBootstrapOpen] = useState(false)
  const [groupsOpen, setGroupsOpen] = useState(false)
  const [redeeming, setRedeeming] = useState<Channel | null>(null)
  const [recharging, setRecharging] = useState<Channel | null>(null)
  const [rechargeHistory, setRechargeHistory] = useState<Channel | null>(null)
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
  const sortedChannels = useMemo(
    () => [...(channels ?? [])].sort((a, b) => compareChannels(a, b, changesByChannel)),
    [channels, changesByChannel],
  )
  const totalChannels = sortedChannels.length
  const pageSizeAll = pageSize === "all"
  const totalPages = pageSizeAll ? 1 : Math.max(1, Math.ceil(totalChannels / pageSize))
  const currentPage = pageSizeAll ? 1 : Math.min(page, totalPages)
  const effectivePageSize = pageSizeAll ? Math.max(totalChannels, 1) : pageSize
  const visibleChannels = pageSizeAll
    ? sortedChannels
    : sortedChannels.slice((currentPage - 1) * effectivePageSize, currentPage * effectivePageSize)
  const rangeStart = totalChannels === 0 ? 0 : (currentPage - 1) * effectivePageSize + 1
  const rangeEnd = Math.min((currentPage - 1) * effectivePageSize + visibleChannels.length, totalChannels)
  const pagerNumbers = pageNumbers(currentPage, totalPages)

  // 成功后自动消失需要的两段定时器：先 5s 显示，再 500ms 过渡（与 strip 的 transition-opacity duration-500 对齐）。
  const hideTimers = useRef<Map<number, ReturnType<typeof setTimeout>>>(new Map())

  useEffect(() => {
    const timers = hideTimers.current
    return () => {
      timers.forEach((t) => clearTimeout(t))
      timers.clear()
    }
  }, [])

  useEffect(() => {
    setPage((prev) => Math.min(prev, totalPages))
  }, [totalPages])

  function changePageSize(value: string) {
    const next = value === "all" ? "all" : Number(value) as ChannelPageSize
    setPageSize(next)
    setPage(1)
    safeStorageSet(CHANNEL_PAGE_SIZE_KEY, String(next))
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

  const handleToggleMonitor = useCallback((channel: Channel) => {
    void withBusy(`toggle-${channel.id}`, () =>
      apiFetch(`/channels/${channel.id}/${channel.monitor_enabled ? "disable" : "enable"}`, {
        method: "POST",
      }),
    )
  }, [withBusy])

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
      confirmLabel: "删除",
      destructive: true,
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
    const extra = result.new_balance != null ? ` · 当前余额 ${money(result.new_balance)}` : ""
    return `${result.message || "兑换成功"}${extra}`
  }

  return (
    <section className="flex h-full min-h-0 flex-col">
      <div className="mb-3 flex flex-col gap-2 sm:flex-row sm:items-center sm:justify-between">
        <div className="flex flex-wrap items-center gap-2 sm:gap-3">
          <span className="text-xs text-muted-foreground">
            {channels ? `${totalChannels} 个渠道` : "渠道列表"}
          </span>
          <Button
            variant="outline"
            size="sm"
            className="gap-1.5 text-xs"
            disabled={anySyncRunning || !(channels ?? []).some((channel) => channel.monitor_enabled)}
            onClick={() => void startBulkSync()}
          >
            <RefreshCw className={cn("size-3.5", bulkSync.running && "animate-spin")} />
            {bulkSync.running ? `同步中 ${bulkSync.completed}/${bulkSync.total}` : "同步已启用"}
          </Button>
          <Button
            variant="outline"
            size="sm"
            className="gap-1.5 text-xs"
            disabled={channelsLoading || totalChannels === 0}
            onClick={() => setGroupsOpen(true)}
          >
            <Tags className="size-3.5" />
            {"分组"}
          </Button>
          <Button
            variant="outline"
            size="sm"
            className="gap-1.5 text-xs"
            onClick={() => setQuickBootstrapOpen(true)}
          >
            <Wand2 className="size-3.5" />
            {"一键导入"}
          </Button>
          <Button
            size="sm"
            className="gap-1.5 text-xs"
            onClick={() => {
              setEditing(null)
              setCreating(true)
            }}
          >
            <Plus className="size-3.5" />
            {"新增"}
          </Button>
        </div>
      </div>

      {channelsError ? <div role="alert" className="mb-3 flex flex-wrap items-center justify-between gap-2 rounded-md border border-danger/30 bg-danger/5 px-3 py-2 text-xs text-danger"><span>{channels ? "刷新失败，保留上次渠道数据。" : "渠道读取失败。"}{channelsError}</span><Button variant="outline" size="sm" onClick={refresh} disabled={channelsFetching}>重试</Button></div> : null}
      {channelsLoading && !channels ? (
        <div aria-busy="true" className="grid grid-cols-[repeat(auto-fit,minmax(min(100%,320px),1fr))] gap-3">
          <span className="sr-only">正在读取渠道</span>
          {[0, 1].map((item) => <Card key={item} className="gap-3 p-3 shadow-none"><Skeleton className="h-5 w-1/2" /><div className="grid grid-cols-2 gap-2">{[0, 1, 2, 3].map((tile) => <Skeleton key={tile} className="h-16" />)}</div><Skeleton className="h-16" /><Skeleton className="h-8" /></Card>)}
        </div>
      ) : !channels ? null : totalChannels === 0 ? (
        <div className="rounded-lg border border-dashed border-border px-4 py-10 text-center">
          <p className="text-sm text-muted-foreground">{"还没有任何渠道。"}</p>
          <div className="mt-3 flex flex-wrap items-center justify-center gap-2">
            <Button
              size="sm"
              className="gap-1.5"
              onClick={() => setQuickBootstrapOpen(true)}
            >
              <Wand2 className="size-3.5" />
              {"一键登录并自动同步"}
            </Button>
            <Button
              size="sm"
              variant="outline"
              className="gap-1.5"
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
        <div className="flex flex-1 flex-col">
          <div className="grid grid-cols-[repeat(auto-fit,minmax(min(100%,320px),1fr))] items-stretch gap-3">
            {visibleChannels.map((c) => (
              <ChannelCardItem
                key={c.id}
                channel={c}
                changedToday={changesByChannel.has(c.id)}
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
                onOpenKeys={setManagingKeys}
                onToggleMonitor={handleToggleMonitor}
                onClearLogin={handleClearLogin}
                onDelete={handleDeleteChannel}
              />
            ))}
          </div>

          <div className="mt-auto pt-3">
            <div className="flex flex-col gap-2 rounded-lg border border-border bg-muted/10 px-3 py-2 sm:flex-row sm:items-center sm:justify-between">
            <div className="text-xs text-muted-foreground">
              {pageSizeAll
                ? `显示全部 ${totalChannels} 个渠道`
                : `显示 ${rangeStart}-${rangeEnd} / ${totalChannels} 个渠道`}
            </div>
            <div className="flex flex-wrap items-center gap-2 sm:justify-end">
              <div className="flex items-center gap-1.5 text-xs text-muted-foreground">
                <span>{"每页"}</span>
                <Select value={String(pageSize)} onValueChange={changePageSize}>
                  <SelectTrigger aria-label="每页渠道数" size="sm" className="h-8 w-20 text-xs">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent align="end">
                    {channelPageSizeOptions.map((value) => (
                      <SelectItem key={value} value={String(value)}>
                        {value === "all" ? "全部" : `${value} 个`}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
              </div>
              <div className="flex flex-wrap items-center gap-1.5">
                <Button
                  variant="outline"
                  size="sm"
                  className="h-8 px-2 text-xs"
                  disabled={pageSizeAll || currentPage <= 1}
                  onClick={() => setPage(1)}
                >
                  <ChevronsLeft className="size-3.5" />
                  <span className="hidden sm:inline">{"首页"}</span>
                </Button>
                <Button
                  variant="outline"
                  size="sm"
                  className="h-8 px-2 text-xs"
                  disabled={pageSizeAll || currentPage <= 1}
                  onClick={() => setPage((prev) => Math.max(1, prev - 1))}
                >
                  {"上一页"}
                </Button>
                {pageSizeAll ? (
                  <span className="min-w-12 text-center text-xs text-muted-foreground">
                    {"全部"}
                  </span>
                ) : (
                  pagerNumbers.map((pageNumber) => (
                    <Button
                      key={pageNumber}
                      variant={pageNumber === currentPage ? "default" : "outline"}
                      size="sm"
                      className="h-8 min-w-8 px-2 text-xs"
                      onClick={() => setPage(pageNumber)}
                    >
                      {pageNumber}
                    </Button>
                  ))
                )}
                <Button
                  variant="outline"
                  size="sm"
                  className="h-8 px-2 text-xs"
                  disabled={pageSizeAll || currentPage >= totalPages}
                  onClick={() => setPage((prev) => Math.min(totalPages, prev + 1))}
                >
                  {"下一页"}
                </Button>
                <Button
                  variant="outline"
                  size="sm"
                  className="h-8 px-2 text-xs"
                  disabled={pageSizeAll || currentPage >= totalPages}
                  onClick={() => setPage(totalPages)}
                >
                  <span className="hidden sm:inline">{"末页"}</span>
                  <ChevronsRight className="size-3.5" />
                </Button>
              </div>
            </div>
            </div>
          </div>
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
  const status = statusOf(c)
  const meta = statusMap[status]
  const safeSiteUrl = safeExternalURL(c.site_url)
  const syncRunning = Boolean(syncState?.running)

  return (
    <Card
      className={cn(
        "@container/channel-card flex h-full min-w-0 flex-col gap-0 border border-border p-2.5 shadow-none sm:p-3",
        c.monitor_enabled && status === "failed"
          ? "border-danger/40 ops-card-breathe-danger"
          : c.monitor_enabled && status === "low"
            ? "border-amber-500/35 ops-card-breathe-warning"
            : c.monitor_enabled && status === "healthy"
              ? "ops-card-breathe-success"
              : "",
      )}
    >
      <div className="grid grid-cols-[minmax(0,1fr)_auto] items-start gap-x-2 gap-y-1.5">
        <span className="break-words text-sm font-semibold text-foreground">{c.name}</span>
        <div className="col-span-2 row-start-2 flex min-w-0 flex-wrap items-center gap-1">
          <span
            className={cn(
              "inline-flex items-center rounded px-1.5 py-0.5 text-[10px] font-medium ring-1 ring-inset",
              c.type === "newapi"
                ? "bg-brand/10 text-brand ring-brand/20"
                : "bg-sky-500/10 text-sky-700 ring-sky-500/25 dark:text-sky-300",
            )}
          >
            {channelTypeLabel(c.type)}
          </span>
          {!c.monitor_enabled ? (
            <span className="inline-flex items-center rounded bg-warning/10 px-1.5 py-0.5 text-[10px] font-medium text-warning ring-1 ring-inset ring-warning/20">
              {"已暂停"}
            </span>
          ) : null}
          {isLowBalance(c) ? (
            <span className="inline-flex items-center rounded bg-warning/10 px-1.5 py-0.5 text-[10px] font-medium text-warning ring-1 ring-inset ring-warning/20">
              余额不足
            </span>
          ) : null}
          {changedToday && c.monitor_enabled && !c.last_error ? (
            <span className="inline-flex items-center rounded bg-brand/10 px-1.5 py-0.5 text-[10px] font-medium text-brand ring-1 ring-inset ring-brand/20">
              今日变价
            </span>
          ) : null}
        </div>
        <div className="col-start-2 row-start-1 flex shrink-0 items-center gap-1.5">
          <div className="text-right text-[10px] leading-4 text-muted-foreground">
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
          <Tooltip delayDuration={150}>
            <TooltipTrigger asChild>
              <span tabIndex={0} className="block break-all rounded-sm font-mono outline-offset-2 focus-visible:outline-2 focus-visible:outline-ring">{money(c.last_balance)}</span>
            </TooltipTrigger>
            <TooltipContent side="top" className="text-xs">
              {rechargeMultiplierTip(c)}
            </TooltipContent>
          </Tooltip>
        </StatTile>
        <StatTile label="今日成本">{money(c.today_cost)}</StatTile>
        <StatTile label="累计成本">{money(c.total_cost)}</StatTile>
        <StatTile label="阈值 / 状态">
          <div className="flex min-w-0 flex-wrap items-center gap-1.5">
            <Tooltip delayDuration={150}>
              <TooltipTrigger asChild>
                <span tabIndex={0} className="break-all rounded-sm text-[11px] font-medium text-foreground outline-offset-2 focus-visible:outline-2 focus-visible:outline-ring">
                  {c.balance_threshold > 0 ? money(c.balance_threshold) : "未设置"}
                </span>
              </TooltipTrigger>
              <TooltipContent side="top" className="text-xs">
                {c.balance_threshold > 0
                  ? `余额低于 ${money(c.balance_threshold)} 时通知`
                  : "未开启低余额通知"}
              </TooltipContent>
            </Tooltip>
            <span className="text-[10px] text-muted-foreground">/</span>
            <span className={cn("inline-flex shrink-0 items-center rounded-full px-1.5 py-0.5 text-[10px] font-medium ring-1 ring-inset", meta.cls)}>
              {meta.label}
            </span>
          </div>
        </StatTile>
        <ChannelSubscriptionUsageMetricTiles channel={c} />
        {c.last_error ? (
          <div className="col-span-full rounded-md border border-border bg-muted/20 px-2.5 py-2">
            <p className="max-h-16 overflow-y-auto whitespace-pre-wrap break-words pr-1 text-[11px] leading-4 text-danger" title={c.last_error}>
              {c.last_error}
            </p>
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
        <Button
          variant="outline"
          size="sm"
          className="gap-1 text-xs"
          disabled={syncRunning || anySyncRunning}
          onClick={() => onSync(c, "test-login")}
        >
          <LogIn className="size-3" />
          {"测试登录"}
        </Button>
        <Button
          variant="outline"
          size="sm"
          className="gap-1 text-xs"
          onClick={() => onOpenRechargeHistory(c)}
        >
          <History className="size-3" />
          {"记录"}
        </Button>
        <Button
          variant="outline"
          size="sm"
          className="gap-1 text-xs"
          onClick={() => onOpenRecharge(c)}
        >
          <CreditCard className="size-3" />
          {"打开充值"}
        </Button>
        <Button
          variant="outline"
          size="sm"
          className="gap-1 text-xs"
          onClick={() => onOpenRedeem(c)}
        >
          <Gift className="size-3" />
          {"兑换"}
        </Button>
        <Button
          variant="outline"
          size="sm"
          className="gap-1 text-xs"
          onClick={() => onOpenKeys(c)}
        >
          <KeyRound className="size-3" />
          {"密钥"}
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
