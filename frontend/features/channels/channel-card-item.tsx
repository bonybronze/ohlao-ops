import { memo, useEffect, useMemo, useRef, useState } from "react"
import {
  CheckCircle2,
  ChevronDown,
  CreditCard,
  ExternalLink,
  Gift,
  History,
  KeyRound,
  Loader2,
  LogIn,
  MoreHorizontal,
  Pause,
  Pencil,
  Play,
  RefreshCw,
  Trash2,
  XCircle,
} from "lucide-react"
import { UiBadge } from "@ai-design-system/react/core"
import { Card } from "@/components/ui/card"
import { Button } from "@/components/ui/button"
import { CopyButton } from "@/components/ui/copy-button"
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu"
import { Popover, PopoverContent, PopoverTrigger } from "@/components/ui/popover"
import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/ui/tooltip"
import { useChannelRates } from "@/lib/queries"
import { channelSupportsKeyManagement, channelTypeLabel, formatRatio, money, relativeTime } from "@/lib/format"
import { cn, safeExternalURL } from "@/lib/utils"
import type { Channel } from "@/lib/api-types"
import { ChannelSubscriptionUsageMetricTiles } from "@/features/channels/channel-subscription-usage-dialog"
import {
  deriveSteps,
  emptySyncState,
  formatBalanceDetailSummary,
  isLowBalance,
  ratioToneParts,
  rechargeMultiplierTip,
  stageLabel,
  statusMap,
  statusOf,
  type ChannelSyncState,
} from "./channel-cards-helpers"

function StatTile({ label, children }: { label: string; children: React.ReactNode }) {
  return (
    <div className="ops-inset-tile flex min-h-15 min-w-0 flex-col justify-between gap-1.5 px-3 py-2">
      <span className="text-xs font-medium leading-none text-muted-foreground">{label}</span>
      <div className="min-w-0 break-all text-sm font-semibold leading-tight tabular-nums text-foreground">
        {children}
      </div>
    </div>
  )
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
                        className="inline-flex max-w-full items-center gap-1.5 ops-badge-radius border border-border/65 bg-background/85 px-2.5 py-0.5 text-xs leading-[1.4] dark:border-white/[0.08] dark:bg-white/[0.03]"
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

      <div className="relative min-h-14">
        <div
          ref={chipBoxRef}
          className="flex max-h-[3.75rem] flex-wrap gap-1.5 overflow-hidden"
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
                className="inline-flex max-w-full cursor-default items-center gap-1.5 ops-badge-radius border border-border/65 bg-background/85 px-2.5 py-0.5 text-xs leading-[1.4] transition-colors hover:border-border dark:border-white/[0.08] dark:bg-white/[0.03]"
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


export interface ChannelCardItemProps {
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

export const ChannelCardItem = memo(function ChannelCardItem({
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
  const supportsKeys = channelSupportsKeyManagement(c.type)
  const isLongError = Boolean(c.last_error && (c.last_error.length > 60 || c.last_error.includes("\n")))
  const typeTone: "accent" | "info" | "warning" | "success" =
    c.type === "newapi"
      ? "accent"
      : c.type === "third_party_media" || c.type === "api_compat" || c.type === "third_party_relay"
        ? "info"
        : c.type === "ollama"
          ? "warning"
          : "success"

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
        <span className="break-words text-base font-semibold text-foreground">{c.name}</span>
        <div className="col-span-2 row-start-2 flex min-w-0 flex-wrap items-center gap-2">
          <UiBadge variant="dot" tone={typeTone}>
            {channelTypeLabel(c.type)}
          </UiBadge>
          {!c.monitor_enabled ? (
            <UiBadge variant="dot" tone="warning">
              {"已暂停"}
            </UiBadge>
          ) : null}
          {isLowBalance(c) ? (
            <UiBadge variant="dot" tone="warning">
              余额不足
            </UiBadge>
          ) : null}
          {changedToday && c.monitor_enabled && !c.last_error ? (
            <UiBadge variant="dot" tone="accent">
              今日变价
            </UiBadge>
          ) : null}
          {c.monitor_enabled && activeDupWarnings.length > 0 ? (
            <Tooltip delayDuration={150}>
              <TooltipTrigger asChild>
                <span className="inline-flex">
                  <UiBadge variant="dot" tone="warning">
                    {activeDupWarnings.some((w) => w.level === "confirmed") ? "重复钱包监控" : "可能同钱包"}
                  </UiBadge>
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
            <UiBadge variant="dot" tone={meta.tone} className="shrink-0">
              {meta.label}
            </UiBadge>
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
