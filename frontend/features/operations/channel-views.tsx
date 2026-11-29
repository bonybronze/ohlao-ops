"use client"

import { useEffect, useMemo, useRef, useState, type ReactNode } from "react"
import { toast } from "sonner"
import {
  Bell,
  CheckCheck,
  CheckCircle2,
  ChevronDown,
  ChevronRight,
  ExternalLink,
  Globe2,
  PauseCircle,
  Pencil,
  PlayCircle,
  Plus,
  RefreshCw,
  Signal,
  Trash2,
  X,
} from "lucide-react"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card"
import {
  Dialog,
  DialogContent,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog"
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select"
import { Switch } from "@/components/ui/switch"
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table"
import { apiFetch } from "@/lib/api"
import { channelTypeLabel, money, relativeTime } from "@/lib/format"
import { useMonitorLogs, useOHLaoRuntimeSnapshot } from "@/lib/queries"
import { cn } from "@/lib/utils"
import type {
  Channel,
  MonitorLog,
  OHLaoRateMonitorEntry,
  OHLaoRateMonitorError,
  OwnedSite,
  RateChangeLog,
  UpstreamAnnouncement,
} from "@/lib/api-types"
import {
  ANNOUNCEMENT_DISMISSED_KEY,
  ANNOUNCEMENT_READ_KEY,
  announcementReadID,
  buildLoginBuckets,
  channelIssueLabel,
  channelStatusClass,
  formatCompactNumber,
  formatMargin,
  formatMsNumber,
  formatPercent,
  formatPercentNumber,
  formatRatio,
  formatRatioRange,
  formatTokensPerSecond,
  isLowBalanceChannel,
  isPriceAnnouncement,
  isRateGridColumnCount,
  isRateMonitorEntryActive,
  isRateMonitorEntryInverted,
  jobLabel,
  loginBucketMeta,
  loginBucketOf,
  marginToneClass,
  modelHintForChannel,
  p50,
  RATE_GRID_CLASS,
  RATE_GRID_COLUMN_OPTIONS,
  RATE_GRID_COLUMNS_KEY,
  rateEntryMarginToneClass,
  type CollapsedBuckets,
  type GroupRateMonitorCard,
  type GroupRateMonitorEntry,
  type HealthTone,
  type LoginBucketKey,
  type RateGridColumnCount,
} from "@/features/operations/shared"
import { Metric, PanelRefreshControl, usePanelAutoRefresh } from "@/features/operations/ui-controls"

import { GroupRateMonitorPanel, GroupRateStatusBadge, InlineRateBadge } from "@/features/operations/rate-monitor-panel"
import { UpstreamActivityCard } from "@/features/operations/upstream-activity-card"

export { GroupRateMonitorPanel, GroupRateStatusBadge, InlineRateBadge, UpstreamActivityCard }

export function ChannelBucketCounts({ channels, className }: { channels: Channel[]; className?: string }) {
  const buckets = (["normal", "abnormal"] as LoginBucketKey[]).map((key) => ({
    key,
    ...loginBucketMeta[key],
    count: channels.filter((channel) => loginBucketOf(channel) === key).length,
  }))

  return (
    <div className={cn("flex flex-wrap items-center gap-2", className)}>
      {buckets.map((bucket) => (
        <Badge key={bucket.key} variant="outline" className={cn("gap-1.5 px-2 py-1 text-xs", bucket.badgeClass)}>
          <span className={cn("size-1.5 rounded-full", bucket.dotClass)} />
          {bucket.title} {bucket.count}
        </Badge>
      ))}
    </div>
  )
}

export function OwnedSitePanel({
  title,
  description,
  sites,
  loading,
  checking,
  deleting,
  onAdd,
  onEdit,
  onCheck,
  onDelete,
}: {
  title: string
  description: string
  sites: OwnedSite[]
  loading: boolean
  checking: number | null
  deleting: number | null
  onAdd: () => void
  onEdit: (site: OwnedSite) => void
  onCheck: (site: OwnedSite) => void
  onDelete: (site: OwnedSite) => void
}) {
  return (
    <Card className="border border-border shadow-none">
      <CardHeader className="flex flex-col gap-3 pb-3 sm:flex-row sm:items-center sm:justify-between">
        <div>
          <CardTitle className="flex items-center gap-2 text-base font-semibold">
            <Globe2 className="size-4" />
            {title}
          </CardTitle>
          <p className="mt-1 text-xs text-muted-foreground">{description}</p>
        </div>
        <Button variant="outline" size="sm" className="h-8 gap-1.5" onClick={onAdd}>
          <Plus className="size-3.5" />
          添加站点
        </Button>
      </CardHeader>
      <CardContent>
        {sites.length > 0 ? (
          <div className="grid grid-cols-1 gap-3 md:grid-cols-2 xl:grid-cols-4">
            {sites.map((site) => {
              const ok = site.enabled && !site.last_error && site.last_status === site.expected_status
              const muted = !site.enabled
              return (
                <div key={site.id} className="rounded-lg border border-border bg-background p-3">
                  <div className="flex items-start justify-between gap-2">
                    <div className="min-w-0">
                      <p className="truncate text-sm font-semibold">{site.name}</p>
                      <a
                        href={site.url}
                        target="_blank"
                        rel="noopener noreferrer"
                        className="mt-1 block truncate text-xs text-muted-foreground hover:text-brand hover:underline"
                      >
                        {site.url}
                      </a>
                    </div>
                    <Badge
                      variant="outline"
                      className={
                        muted
                          ? "border-muted-foreground/30 text-muted-foreground"
                          : ok
                            ? "border-success/30 text-success"
                            : "border-danger/30 text-danger"
                      }
                    >
                      {muted ? "已停用" : ok ? "正常" : "异常"}
                    </Badge>
                  </div>

                  <div className="mt-3 grid grid-cols-3 gap-2">
                    <Metric label="状态码" value={site.last_status == null ? "-" : String(site.last_status)} />
                    <Metric label="期望" value={String(site.expected_status || 200)} />
                    <Metric label="延迟" value={site.last_latency_ms == null ? "-" : `${site.last_latency_ms}ms`} />
                  </div>

                  {site.last_error ? (
                    <p className="mt-2 line-clamp-2 rounded-md bg-danger/5 px-2.5 py-2 text-xs leading-5 text-danger" title={site.last_error}>
                      {site.last_error}
                    </p>
                  ) : (
                    <p className="mt-2 rounded-md bg-muted/40 px-2.5 py-2 text-xs text-muted-foreground">
                      上次检测：{relativeTime(site.last_checked_at)}
                    </p>
                  )}

                  <div className="mt-3 flex flex-wrap items-center justify-end gap-2">
                    <Button
                      variant="outline"
                      size="sm"
                      className="h-8 gap-1.5"
                      disabled={checking === site.id}
                      onClick={() => onCheck(site)}
                    >
                      <RefreshCw className={cn("size-3.5", checking === site.id ? "animate-spin" : "")} />
                      检测
                    </Button>
                    <Button variant="ghost" size="icon" className="size-8" onClick={() => onEdit(site)}>
                      <Pencil className="size-3.5" />
                    </Button>
                    <Button
                      variant="ghost"
                      size="icon"
                      className="size-8 text-danger hover:text-danger"
                      disabled={deleting === site.id}
                      onClick={() => onDelete(site)}
                    >
                      <Trash2 className="size-3.5" />
                    </Button>
                  </div>
                </div>
              )
            })}
          </div>
        ) : (
          <div className="rounded-lg border border-dashed border-border px-6 py-8 text-center">
            <p className="text-sm font-medium">{loading ? "正在读取站点..." : "暂无站点检查"}</p>
            <p className="mt-1 text-xs text-muted-foreground">添加 Sub2API / NewAPI 健康检查入口。</p>
            <Button className="mt-3 h-8 gap-1.5" size="sm" onClick={onAdd}>
              <Plus className="size-3.5" />
              添加站点
            </Button>
          </div>
        )}
      </CardContent>
    </Card>
  )
}

export function ChannelBuckets({
  channels,
  render,
}: {
  channels: Channel[]
  render: (channels: Channel[]) => ReactNode
}) {
  const [collapsed, setCollapsed] = useState<CollapsedBuckets>({
    abnormal: false,
    normal: false,
    paused: true,
  })
  const buckets = buildLoginBuckets(channels)
  if (channels.length === 0) return null
  return (
    <div>
      <div className="space-y-3">
        {buckets.map((bucket) => {
          const isCollapsed = collapsed[bucket.key]
          const Chevron = isCollapsed ? ChevronRight : ChevronDown
          return (
            <section key={bucket.key} className="overflow-hidden rounded-lg border border-border/70 bg-card/80 shadow-sm shadow-black/5 dark:bg-card/60">
              <div className="flex flex-col gap-2 border-b border-border/70 bg-muted/20 px-3 py-2.5 sm:flex-row sm:items-center sm:justify-between">
                <button
                  type="button"
                  className="flex min-w-0 flex-1 items-center gap-2 text-left"
                  onClick={() => setCollapsed((next) => ({ ...next, [bucket.key]: !next[bucket.key] }))}
                >
                  <Chevron className="size-4 shrink-0 text-muted-foreground" />
                  <span className={cn("size-2.5 shrink-0 rounded-full", bucket.dotClass)} />
                  <span className="min-w-0">
                    <span className="block truncate text-sm font-semibold text-foreground">{bucket.title}</span>
                    <span className="block truncate text-xs text-muted-foreground">{bucket.description}</span>
                  </span>
                </button>
                <Badge variant="outline" className={bucket.badgeClass}>
                  {bucket.channels.length} 个渠道
                </Badge>
              </div>
              {!isCollapsed ? (
                <div className="p-3">
                  {render(bucket.channels)}
                </div>
              ) : null}
            </section>
          )
        })}
      </div>
    </div>
  )
}

export function ChannelCards({
  channels,
  rateMonitorByChannel,
  businessCostByChannel,
  busy,
  retrying,
  deleting,
  onEdit,
  onToggle,
  onRetry,
  onDelete,
}: {
  channels: Channel[]
  rateMonitorByChannel: Map<number, OHLaoRateMonitorEntry[]>
  businessCostByChannel: Map<number, number>
  busy: number | null
  retrying: number | null
  deleting: number | null
  onEdit: (channel: Channel) => void
  onToggle: (channel: Channel) => void
  onRetry: (channel: Channel) => void
  onDelete: (channel: Channel) => void
}) {
  return (
    <div className="grid grid-cols-1 gap-3 md:grid-cols-2 2xl:grid-cols-3">
      {channels.map((c) => {
        return (
          <div key={c.id} className="rounded-lg border border-border bg-background p-4">
            <div className="flex items-start justify-between gap-3">
              <button type="button" onClick={() => onEdit(c)} className="min-w-0 text-left">
                <p className="truncate text-sm font-semibold">{c.name}</p>
                <p className="mt-1 truncate text-xs text-muted-foreground">{c.site_url}</p>
              </button>
              <div className="flex shrink-0 items-center gap-1.5">
                <Button
                  type="button"
                  size="sm"
                  variant="outline"
                  className="h-7 gap-1 px-2 text-xs"
                  onClick={() => onEdit(c)}
                >
                  <Pencil className="size-3" />
                  编辑
                </Button>
                <Button
                  type="button"
                  size="icon"
                  variant="ghost"
                  className="size-7 text-muted-foreground hover:text-danger"
                  disabled={deleting === c.id}
                  title="删除渠道"
                  onClick={() => onDelete(c)}
                >
                  <Trash2 className="size-3.5" />
                </Button>
                <Badge variant="outline" className={c.type === "newapi" ? "border-brand/30 text-brand" : "border-success/30 text-success"}>
                  {channelTypeLabel(c.type)}
                </Badge>
              </div>
            </div>
            <div className="mt-4 grid grid-cols-3 gap-2 text-xs">
              <Metric label="余额" value={money(c.last_balance)} />
          <Metric label="成本" value={money(businessCostByChannel.get(c.id) ?? 0)} />
              <Metric label="更新" value={relativeTime(c.last_balance_at)} />
            </div>
            <div className="mt-3">
              <InlineRateBadge entries={rateMonitorByChannel.get(c.id) ?? []} />
            </div>
            {c.last_error ? (
              <p className="mt-3 line-clamp-2 rounded-md bg-danger/5 px-2.5 py-2 text-xs leading-5 text-danger" title={c.last_error}>
                {c.last_error}
              </p>
            ) : (
              <p className="mt-3 rounded-md bg-success/5 px-2.5 py-2 text-xs text-success">采集正常</p>
            )}
            <div className="mt-3 flex items-center justify-between">
              <Badge variant="outline" className={channelStatusClass(c)}>
                {c.last_error || !c.monitor_enabled ? channelIssueLabel(c) : "采集中"}
              </Badge>
              <div className="flex items-center gap-2">
                {c.last_error ? (
                  <Button
                    size="sm"
                    variant="outline"
                    className="h-8 gap-1.5"
                    disabled={retrying === c.id}
                    onClick={() => onRetry(c)}
                  >
                    <RefreshCw className={cn("size-3.5", retrying === c.id ? "animate-spin" : "")} />
                    重试
                  </Button>
                ) : null}
                <Button
                  size="sm"
                  variant="outline"
                  className="h-8 gap-1.5"
                  disabled={busy === c.id}
                  onClick={() => onToggle(c)}
                >
                  {c.monitor_enabled ? <PauseCircle className="size-3.5" /> : <PlayCircle className="size-3.5" />}
                  {c.monitor_enabled ? "暂停" : "恢复"}
                </Button>
              </div>
            </div>
          </div>
        )
      })}
    </div>
  )
}

export function ChannelList({
  channels,
  rateMonitorByChannel,
  businessCostByChannel,
  busy,
  retrying,
  deleting,
  onEdit,
  onToggle,
  onRetry,
  onDelete,
}: {
  channels: Channel[]
  rateMonitorByChannel: Map<number, OHLaoRateMonitorEntry[]>
  businessCostByChannel: Map<number, number>
  busy: number | null
  retrying: number | null
  deleting: number | null
  onEdit: (channel: Channel) => void
  onToggle: (channel: Channel) => void
  onRetry: (channel: Channel) => void
  onDelete: (channel: Channel) => void
}) {
  return (
    <div className="max-h-[620px] overflow-y-auto rounded-lg border border-border">
      <Table>
        <TableHeader>
          <TableRow>
            <TableHead className="pl-4">渠道</TableHead>
            <TableHead>类型</TableHead>
            <TableHead>余额</TableHead>
                  <TableHead>成本</TableHead>
            <TableHead>分组价格</TableHead>
            <TableHead>状态</TableHead>
            <TableHead>更新时间</TableHead>
            <TableHead className="pr-4 text-right">操作</TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
          {channels.map((c) => (
            <TableRow key={c.id}>
              <TableCell className="pl-4">
                <button type="button" onClick={() => onEdit(c)} className="flex min-w-0 flex-col text-left">
                  <span className="max-w-72 truncate font-medium">{c.name}</span>
                  <span className="max-w-72 truncate text-xs text-muted-foreground">{c.site_url}</span>
                </button>
              </TableCell>
              <TableCell>{channelTypeLabel(c.type)}</TableCell>
              <TableCell>{money(c.last_balance)}</TableCell>
              <TableCell>{money(businessCostByChannel.get(c.id) ?? 0)}</TableCell>
              <TableCell>
                <InlineRateBadge entries={rateMonitorByChannel.get(c.id) ?? []} />
              </TableCell>
              <TableCell>
                <Badge variant="outline" className={channelStatusClass(c)}>
                  {c.last_error || !c.monitor_enabled ? channelIssueLabel(c) : "采集中"}
                </Badge>
              </TableCell>
              <TableCell>{relativeTime(c.last_balance_at)}</TableCell>
              <TableCell className="pr-4 text-right">
                <div className="flex justify-end gap-2">
                  <Button
                    size="sm"
                    variant="outline"
                    className="h-8 gap-1.5"
                    onClick={() => onEdit(c)}
                  >
                    <Pencil className="size-3.5" />
                    编辑
                  </Button>
                  {c.last_error ? (
                    <Button
                      size="sm"
                      variant="outline"
                      className="h-8 gap-1.5"
                      disabled={retrying === c.id}
                      onClick={() => onRetry(c)}
                    >
                      <RefreshCw className={cn("size-3.5", retrying === c.id ? "animate-spin" : "")} />
                      {channelIssueLabel(c) === "需要跳码" ? "跳码登录" : "重试"}
                    </Button>
                  ) : null}
                  <Button
                    size="sm"
                    variant="outline"
                    className="h-8 gap-1.5"
                    disabled={busy === c.id}
                    onClick={() => onToggle(c)}
                  >
                    {c.monitor_enabled ? <PauseCircle className="size-3.5" /> : <PlayCircle className="size-3.5" />}
                    {c.monitor_enabled ? "暂停" : "恢复"}
                  </Button>
                  <Button
                    size="icon"
                    variant="ghost"
                    className="size-8 text-muted-foreground hover:text-danger"
                    disabled={deleting === c.id}
                    title="删除渠道"
                    onClick={() => onDelete(c)}
                  >
                    <Trash2 className="size-3.5" />
                  </Button>
                </div>
              </TableCell>
            </TableRow>
          ))}
        </TableBody>
      </Table>
    </div>
  )
}

export function ChannelChecklist({
  channels,
  rateMonitorByChannel,
  busy,
  retrying,
  deleting,
  onEdit,
  onToggle,
  onRetry,
  onDelete,
}: {
  channels: Channel[]
  rateMonitorByChannel: Map<number, OHLaoRateMonitorEntry[]>
  businessCostByChannel: Map<number, number>
  busy: number | null
  retrying: number | null
  deleting: number | null
  onEdit: (channel: Channel) => void
  onToggle: (channel: Channel) => void
  onRetry: (channel: Channel) => void
  onDelete: (channel: Channel) => void
}) {
  return (
    <div className="max-h-[620px] space-y-2 overflow-y-auto pr-1">
      {channels.map((c) => (
        <div key={c.id} className="flex flex-col gap-3 rounded-lg border border-border px-3 py-3 sm:flex-row sm:items-center sm:justify-between">
          <div className="flex min-w-0 items-start gap-3">
            <span className={cn("mt-1 size-2.5 rounded-full", c.last_error ? "bg-danger" : c.monitor_enabled ? "bg-success" : "bg-warning")} />
            <button type="button" onClick={() => onEdit(c)} className="min-w-0 text-left">
              <p className="truncate text-sm font-medium">{c.name}</p>
              <p className="truncate text-xs text-muted-foreground">
                {channelTypeLabel(c.type)} · {c.last_error || !c.monitor_enabled ? channelIssueLabel(c) : "采集中"} · {c.site_url}
              </p>
              <div className="mt-1">
                <InlineRateBadge entries={rateMonitorByChannel.get(c.id) ?? []} />
              </div>
              {c.last_error ? <p className="mt-1 line-clamp-1 text-xs text-danger">{c.last_error}</p> : null}
            </button>
          </div>
          <div className="flex shrink-0 items-center justify-between gap-3 sm:justify-end">
            <span className="font-mono text-xs">{money(c.last_balance)}</span>
            <Button
              size="sm"
              variant="outline"
              className="h-8 min-w-16 gap-1.5"
              onClick={() => onEdit(c)}
            >
              <Pencil className="size-3.5" />
              编辑
            </Button>
            {c.last_error ? (
              <Button
                size="sm"
                variant="outline"
                className="h-8 min-w-20 gap-1.5"
                disabled={retrying === c.id}
                onClick={() => onRetry(c)}
              >
                <RefreshCw className={cn("size-3.5", retrying === c.id ? "animate-spin" : "")} />
                {channelIssueLabel(c) === "需要跳码" ? "跳码登录" : "重试"}
              </Button>
            ) : null}
            <Button
              size="sm"
              variant="outline"
              className="h-8 min-w-20 gap-1.5"
              disabled={busy === c.id}
              onClick={() => onToggle(c)}
            >
              {c.monitor_enabled ? "暂停" : "恢复"}
            </Button>
            <Button
              size="icon"
              variant="ghost"
              className="size-8 text-muted-foreground hover:text-danger"
              disabled={deleting === c.id}
              title="删除渠道"
              onClick={() => onDelete(c)}
            >
              <Trash2 className="size-3.5" />
            </Button>
          </div>
        </div>
      ))}
    </div>
  )
}


export function HealthMonitorPanel({
  channels,
  logs,
  loading,
  retrying,
  onRefresh,
  onOpen,
  onRetry,
}: {
  channels: Channel[]
  logs: MonitorLog[]
  loading: boolean
  retrying: number | null
  onRefresh: () => void
  onOpen: (channel: Channel) => void
  onRetry: (channel: Channel) => void
}) {
  const cards = useMemo(() => buildHealthCards(channels, logs), [channels, logs])
  const summary = useMemo(() => {
    const normal = cards.filter((card) => card.tone === "normal").length
    const degraded = cards.filter((card) => card.tone === "degraded").length
    const down = cards.filter((card) => card.tone === "down").length
    const availability = cards.length
      ? cards.reduce((sum, card) => sum + card.availability, 0) / cards.length
      : 0
    return { normal, degraded, down, availability }
  }, [cards])

  return (
    <Card className="border border-border shadow-none">
      <CardHeader className="flex flex-col gap-3 pb-3 sm:flex-row sm:items-center sm:justify-between">
        <div>
          <CardTitle className="flex items-center gap-2 text-base font-semibold">
            <Signal className="size-4" />
            整体状态监控
          </CardTitle>
          <p className="mt-1 text-xs text-muted-foreground">
            看最近采集整体表现，红黄只是采样波动，不再按单条异常放大。
          </p>
        </div>
        <Button variant="outline" size="sm" className="h-8 gap-1.5" onClick={onRefresh}>
          <RefreshCw className={cn("size-3.5", loading ? "animate-spin" : "")} />
          刷新
        </Button>
      </CardHeader>
      <CardContent className="space-y-3">
        <div className="grid grid-cols-3 gap-2">
          <Metric label="正常" value={`${summary.normal}`} />
          <Metric label="波动" value={`${summary.degraded}`} />
          <Metric label="异常" value={`${summary.down}`} />
        </div>
        <div className="rounded-lg border border-border bg-muted/20 px-3 py-2">
          <div className="flex items-center justify-between gap-2">
            <span className="text-xs text-muted-foreground">整体可用率</span>
            <span className={cn("text-lg font-bold tabular-nums", healthTextClass(availabilityTone(summary.availability)))}>
              {formatPercentNumber(summary.availability)}
            </span>
          </div>
        </div>
        <div className="space-y-3">
          {cards.map((card) => (
            <HealthStatusCard
              key={card.channel.id}
              card={card}
              retrying={retrying === card.channel.id}
              onOpen={() => onOpen(card.channel)}
              onRetry={() => onRetry(card.channel)}
            />
          ))}
          {!loading && cards.length === 0 ? (
            <div className="rounded-lg border border-dashed border-border px-4 py-8 text-center">
              <p className="text-sm font-medium">暂无监控对象</p>
              <p className="mt-1 text-xs text-muted-foreground">暂无可展示连接器。</p>
            </div>
          ) : null}
        </div>
      </CardContent>
    </Card>
  )
}

export interface HealthCardModel {
  channel: Channel
  logs: MonitorLog[]
  availability: number
  tone: HealthTone
  label: string
  latencyMs?: number | null
  pingMs?: number | null
  lastRefreshAt?: string | null
  modelsHint: string
  bars: HealthTone[]
}

export function HealthStatusCard({
  card,
  retrying,
  onOpen,
  onRetry,
}: {
  card: HealthCardModel
  retrying: boolean
  onOpen: () => void
  onRetry: () => void
}) {
  const { channel } = card
  const hasIssue = card.tone === "down" || card.tone === "degraded" || Boolean(channel.last_error)
  return (
    <div className={cn("rounded-xl border bg-background p-4 shadow-sm", healthBorderClass(card.tone))}>
      <div className="flex items-start justify-between gap-3">
        <button type="button" className="min-w-0 text-left" onClick={onOpen}>
          <div className="flex min-w-0 items-center gap-2">
            <span className={cn("flex size-8 shrink-0 items-center justify-center rounded-lg", healthIconClass(card.tone))}>
              <CheckCircle2 className="size-4" />
            </span>
            <div className="min-w-0">
              <p className="truncate text-sm font-semibold">{channel.name}</p>
              <p className="mt-1 flex flex-wrap items-center gap-1.5 text-[11px] text-muted-foreground">
                <span className="rounded bg-success/10 px-1.5 py-0.5 text-success">{channelTypeLabel(channel.type)}</span>
                <span className="truncate">{card.modelsHint}</span>
              </p>
            </div>
          </div>
        </button>
        <Badge variant="outline" className={cn("shrink-0", healthBadgeClass(card.tone))}>
          {card.label}
        </Badge>
      </div>

      <div className="mt-4 grid grid-cols-2 gap-2">
        <div className="rounded-lg border border-border bg-muted/20 px-3 py-2.5">
          <p className="text-[11px] font-medium text-muted-foreground">对话延迟</p>
          <p className="mt-2 text-lg font-bold tabular-nums">{formatMsNumber(card.latencyMs)}</p>
        </div>
        <div className="rounded-lg border border-border bg-muted/20 px-3 py-2.5">
          <p className="text-[11px] font-medium text-muted-foreground">端点 PING</p>
          <p className="mt-2 text-lg font-bold tabular-nums">{formatMsNumber(card.pingMs)}</p>
        </div>
      </div>

      <div className="mt-4 border-t border-border pt-3">
        <div className="flex items-end justify-between gap-3">
          <div>
            <p className="text-xs text-muted-foreground">可用性 · 7 天</p>
            <p className="mt-1 text-[11px] text-muted-foreground">近 60 次记录</p>
          </div>
          <p className={cn("text-3xl font-bold tracking-tight tabular-nums", healthTextClass(card.tone))}>
            {formatPercentNumber(card.availability)}
          </p>
        </div>
        <div className="mt-3">
          <HealthBars bars={card.bars} />
          <div className="mt-1 flex justify-between text-[10px] uppercase tracking-wide text-muted-foreground">
            <span>Past</span>
            <span>{relativeTime(card.lastRefreshAt)} 刷新</span>
            <span>Now</span>
          </div>
        </div>
      </div>

      {hasIssue ? (
        <div className="mt-3 flex items-center justify-between gap-2 rounded-lg bg-muted/25 px-3 py-2">
          <p className="line-clamp-1 text-xs text-muted-foreground" title={channel.last_error}>
            {channel.last_error || "最近采集有波动，可查看详情。"}
          </p>
          <Button size="sm" variant="outline" className="h-7 shrink-0 gap-1.5 px-2 text-xs" disabled={retrying} onClick={onRetry}>
            <RefreshCw className={cn("size-3", retrying ? "animate-spin" : "")} />
            重试
          </Button>
        </div>
      ) : null}
    </div>
  )
}

export function HealthBars({ bars }: { bars: HealthTone[] }) {
  return (
    <div className="grid h-8 grid-cols-[repeat(60,minmax(2px,1fr))] items-end gap-[2px]">
      {bars.map((tone, idx) => (
        <span
          key={`${tone}-${idx}`}
          className={cn(
            "block rounded-full transition-transform hover:scale-y-110",
            tone === "normal" && "h-5 bg-success",
            tone === "degraded" && "h-4 bg-warning",
            tone === "down" && "h-3 bg-danger",
            tone === "idle" && "h-2 bg-muted-foreground/25",
          )}
          title={healthToneLabel(tone)}
        />
      ))}
    </div>
  )
}

export function buildHealthCards(channels: Channel[], logs: MonitorLog[]): HealthCardModel[] {
  const logsByChannel = new Map<number, MonitorLog[]>()
  for (const log of logs) {
    const list = logsByChannel.get(log.channel_id) ?? []
    list.push(log)
    logsByChannel.set(log.channel_id, list)
  }
  const now = Date.now()
  return channels
    .map((channel) => {
      const channelLogs = (logsByChannel.get(channel.id) ?? []).sort(
        (a, b) => new Date(b.finished_at || b.started_at).getTime() - new Date(a.finished_at || a.started_at).getTime(),
      )
      const sevenDayLogs = channelLogs.filter((log) => now - new Date(log.finished_at || log.started_at).getTime() <= 7 * 24 * 60 * 60 * 1000)
      const baseLogs = sevenDayLogs.length > 0 ? sevenDayLogs : channelLogs
      const successCount = baseLogs.filter((log) => log.success).length
      const availability = baseLogs.length > 0
        ? (successCount / baseLogs.length) * 100
        : channel.monitor_enabled && !channel.last_error ? 100 : 0
      const latest = channelLogs[0]
      const recent = channelLogs.slice(0, 60).reverse()
      const bars = padHealthBars(recent.map((log) => log.success ? logToneByDuration(log.duration_ms) : "down"))
      const latency = p50(channelLogs.filter((log) => log.job !== "login" && log.duration_ms > 0).map((log) => log.duration_ms))
      const ping = p50(channelLogs.filter((log) => log.job === "login" && log.duration_ms > 0).map((log) => log.duration_ms))
      const tone = channel.monitor_enabled
        ? healthToneFromAvailability(availability, Boolean(channel.last_error), channelLogs.length)
        : "idle"
      return {
        channel,
        logs: channelLogs,
        availability,
        tone,
        label: healthToneLabel(tone),
        latencyMs: latency ?? latest?.duration_ms ?? null,
        pingMs: ping ?? null,
        lastRefreshAt: latest?.finished_at || channel.last_balance_at || channel.updated_at,
        modelsHint: modelHintForChannel(channel, channelLogs),
        bars,
      }
    })
    .sort((a, b) => healthToneWeight(b.tone) - healthToneWeight(a.tone) || a.channel.name.localeCompare(b.channel.name, "zh-Hans-CN"))
}

export function padHealthBars(values: HealthTone[]) {
  const clipped = values.slice(-60)
  if (clipped.length >= 60) return clipped
  return [...Array<HealthTone>(60 - clipped.length).fill("idle"), ...clipped]
}

export function logToneByDuration(durationMs: number): HealthTone {
  if (!durationMs || durationMs < 8_000) return "normal"
  if (durationMs < 20_000) return "degraded"
  return "down"
}

export function healthToneFromAvailability(availability: number, hasCurrentError: boolean, sampleCount: number): HealthTone {
  if (sampleCount === 0) return hasCurrentError ? "down" : "normal"
  if (availability >= 98) return hasCurrentError ? "degraded" : "normal"
  if (availability >= 90) return "degraded"
  return "down"
}

export function availabilityTone(value: number): HealthTone {
  if (value >= 98) return "normal"
  if (value >= 90) return "degraded"
  return "down"
}

export function healthToneWeight(tone: HealthTone) {
  return { down: 4, degraded: 3, idle: 2, normal: 1 }[tone]
}

export function healthToneLabel(tone: HealthTone) {
  return {
    normal: "正常",
    degraded: "波动",
    down: "异常",
    idle: "暂停",
  }[tone]
}

export function healthBadgeClass(tone: HealthTone) {
  return {
    normal: "border-success/30 bg-success/10 text-success",
    degraded: "border-warning/30 bg-warning/10 text-warning",
    down: "border-danger/30 bg-danger/10 text-danger",
    idle: "border-muted-foreground/30 bg-muted/30 text-muted-foreground",
  }[tone]
}

export function healthIconClass(tone: HealthTone) {
  return {
    normal: "bg-success/10 text-success",
    degraded: "bg-warning/10 text-warning",
    down: "bg-danger/10 text-danger",
    idle: "bg-muted text-muted-foreground",
  }[tone]
}

export function healthBorderClass(tone: HealthTone) {
  return {
    normal: "border-border",
    degraded: "border-warning/30",
    down: "border-danger/30",
    idle: "border-border opacity-80",
  }[tone]
}

export function healthTextClass(tone: HealthTone) {
  return {
    normal: "text-success",
    degraded: "text-warning",
    down: "text-danger",
    idle: "text-muted-foreground",
  }[tone]
}

