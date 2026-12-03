"use client"

import { useEffect, useMemo, useState } from "react"
import { Link } from "react-router-dom"
import {
  AlertTriangle,
  ArrowLeft,
  Calculator,
  ChevronRight,
  Coins,
  ExternalLink,
  Pencil,
  RefreshCw,
  RotateCcw,
  Save,
  Search,
  SlidersHorizontal,
  Sparkles,
  TrendingUp,
} from "lucide-react"
import { toast } from "sonner"
import { ChannelFormDialog } from "@/components/monitor/channel-form-dialog"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Card, CardContent } from "@/components/ui/card"
import { DateRangePickerPopover, shanghaiToday } from "@/components/ui/date-picker"
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog"
import { Input } from "@/components/ui/input"
import { Label } from "@/components/ui/label"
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
import type {
  Channel,
  OHLaoChannelLatestFeed,
  OHLaoRealChannelPricingSummary,
  SystemConfigResponse,
} from "@/lib/api-types"
import {
  cnyMoney,
  decimal,
  formatRatio,
  money,
  officialDiscountLabel,
  relativeTime,
} from "@/lib/format"
import { percentText } from "@/features/ledger/accounting-range"
import { useChannels, useOHLaoRealModelPricing } from "@/lib/queries"
import { useTriggerRefresh } from "@/lib/refresh-context"
import { cn } from "@/lib/utils"

type RangeOptionId = "yesterday" | "7d" | "30d" | "custom"

const RANGE_OPTIONS: Array<{ id: RangeOptionId; label: string }> = [
  { id: "yesterday", label: "昨日" },
  { id: "7d", label: "近 7 天" },
  { id: "30d", label: "近 30 天" },
  { id: "custom", label: "自定义" },
]

function formatDriftPct(drift?: number | null): string {
  if (drift == null || !Number.isFinite(drift)) return "—"
  const sign = drift > 0 ? "+" : ""
  return `${sign}${drift.toFixed(1)}%`
}

function compactRatio(val?: number | null): string {
  if (val == null || !Number.isFinite(val)) return "—"
  const digits = val > 0 && val < 0.01 ? 4 : 3
  return Number(val.toFixed(digits)).toString()
}

function statusMeta(status: OHLaoRealChannelPricingSummary["health_status"]) {
  switch (status) {
    case "abnormal":
      return {
        label: "异常",
        dot: "bg-danger",
        badge: "border-danger/35 bg-danger/10 text-danger",
        cardBorder: "border-danger/45",
        sparkColor: "var(--color-danger, #ef4444)",
      }
    case "fluctuating":
      return {
        label: "有波动",
        dot: "bg-warning",
        badge: "border-warning/35 bg-warning/10 text-warning",
        cardBorder: "border-warning/40",
        sparkColor: "var(--color-warning, #f59e0b)",
      }
    case "healthy":
      return {
        label: "稳定",
        dot: "bg-success",
        badge: "border-success/35 bg-success/10 text-success",
        cardBorder: "border-border/80",
        sparkColor: "var(--color-success, #10b981)",
      }
    default:
      return {
        label: "无流量",
        dot: "bg-muted-foreground/50",
        badge: "border-border bg-muted/40 text-muted-foreground",
        cardBorder: "border-border/70",
        sparkColor: "var(--color-muted-foreground, #64748b)",
      }
  }
}

function feedTagClass(kind: string) {
  if (kind === "rate_up") return "border-danger/30 bg-danger/10 text-danger"
  if (kind === "rate_down") return "border-success/30 bg-success/10 text-success"
  return "border-border bg-muted/50 text-muted-foreground"
}

function channelMonogram(name: string) {
  const ch = (name.trim()[0] || "U").toUpperCase()
  const palette = [
    "from-sky-500/20 to-blue-600/20 text-sky-700 dark:text-sky-300 border-sky-500/30",
    "from-emerald-500/20 to-teal-600/20 text-emerald-700 dark:text-emerald-300 border-emerald-500/30",
    "from-amber-500/20 to-orange-600/20 text-amber-700 dark:text-amber-300 border-amber-500/30",
    "from-indigo-500/20 to-violet-600/20 text-indigo-700 dark:text-indigo-300 border-indigo-500/30",
  ]
  let hash = 0
  for (let i = 0; i < name.length; i += 1) {
    hash = (hash * 31 + name.charCodeAt(i)) >>> 0
  }
  return { letter: ch, cls: palette[hash % palette.length] }
}

function MiniTrendSparkline({
  points,
  stroke,
}: {
  points?: number[]
  stroke: string
}) {
  const valid = (points ?? []).filter((v) => Number.isFinite(v) && v > 0)
  if (valid.length < 2) {
    return (
      <div className="mt-2 flex h-7 items-center text-[10px] text-muted-foreground/70">
        近 7 日样本不足
      </div>
    )
  }
  const w = 128
  const h = 28
  const pad = 3
  const min = Math.min(...valid)
  const max = Math.max(...valid)
  const span = Math.max(max - min, 0.02)
  const coords = valid.map((val, idx) => {
    const x = pad + (idx / (valid.length - 1)) * (w - pad * 2)
    const y = h - pad - ((val - min) / span) * (h - pad * 2)
    return { x, y }
  })
  const d = coords.map((p, idx) => `${idx === 0 ? "M" : "L"}${p.x.toFixed(1)},${p.y.toFixed(1)}`).join(" ")
  const area = `${d} L${coords[coords.length - 1].x.toFixed(1)},${h} L${coords[0].x.toFixed(1)},${h} Z`

  return (
    <svg viewBox={`0 0 ${w} ${h}`} className="mt-1.5 h-7 w-full overflow-visible" aria-hidden="true">
      <path d={area} fill={stroke} fillOpacity="0.12" />
      <path d={d} fill="none" stroke={stroke} strokeWidth="1.75" strokeLinecap="round" strokeLinejoin="round" />
    </svg>
  )
}

export function RealModelPricingPage() {
  const refresh = useTriggerRefresh()
  const { data: channelsList } = useChannels()

  const [rangeId, setRangeId] = useState<RangeOptionId>("7d")
  const [customStart, setCustomStart] = useState(() => shanghaiToday(-7))
  const [customEnd, setCustomEnd] = useState(() => shanghaiToday(-1))

  const [showRatesConfig, setShowRatesConfig] = useState(false)
  const [draftDefaultRate, setDraftDefaultRate] = useState("1")
  const [draftLocalRate, setDraftLocalRate] = useState("1")
  const [draftOfficialRate, setDraftOfficialRate] = useState("7.25")
  const [previewRates, setPreviewRates] = useState<
    { defaultQuotaCNY?: number; localQuotaCNY?: number; officialUSDCNY?: number } | undefined
  >(undefined)
  const [savingGlobalRates, setSavingGlobalRates] = useState(false)

  const [searchTerm, setSearchTerm] = useState("")
  const [onlyAbnormal, setOnlyAbnormal] = useState(false)

  const [detailChannelId, setDetailChannelId] = useState<number | null>(null)
  const [channelRateDraft, setChannelRateDraft] = useState("")
  const [savingChannelRate, setSavingChannelRate] = useState(false)
  const [editingChannel, setEditingChannel] = useState<Channel | null>(null)

  const customRangeReady = rangeId !== "custom" || (Boolean(customStart) && Boolean(customEnd))
  const pricingQuery = useOHLaoRealModelPricing(
    rangeId,
    customStart,
    customEnd,
    null,
    previewRates,
    customRangeReady,
  )
  const snapshot = pricingQuery.data

  useEffect(() => {
    if (!snapshot?.exchange_rates || previewRates) return
    setDraftDefaultRate(String(snapshot.exchange_rates.default_quota_cny_rate ?? 1))
    setDraftLocalRate(String(snapshot.exchange_rates.local_quota_cny_rate ?? 1))
    setDraftOfficialRate(String(snapshot.exchange_rates.official_usd_cny_rate ?? 7.25))
  }, [snapshot?.exchange_rates, previewRates])

  const channelsMap = useMemo(() => {
    const map = new Map<number, Channel>()
    for (const ch of channelsList ?? []) {
      map.set(ch.id, ch)
    }
    return map
  }, [channelsList])

  const detailChannel = useMemo(
    () => (snapshot?.channels ?? []).find((c) => c.channel_id === detailChannelId) ?? null,
    [snapshot?.channels, detailChannelId],
  )

  useEffect(() => {
    if (!detailChannel) return
    setChannelRateDraft(detailChannel.quota_cny_rate_custom != null ? String(detailChannel.quota_cny_rate_custom) : "")
  }, [detailChannel])

  function validateExchangeDrafts() {
    const defaultVal = Number(draftDefaultRate.trim())
    const localVal = Number(draftLocalRate.trim())
    const officialVal = Number(draftOfficialRate.trim())
    if (!Number.isFinite(defaultVal) || defaultVal < 0.001 || defaultVal > 100) {
      toast.error("上游默认 1 刀汇率必须在 0.001 ~ 100 之间")
      return null
    }
    if (!Number.isFinite(localVal) || localVal < 0.001 || localVal > 100) {
      toast.error("我方售卖 1 刀汇率必须在 0.001 ~ 100 之间")
      return null
    }
    if (!Number.isFinite(officialVal) || officialVal < 1 || officialVal > 50) {
      toast.error("官方美金参考汇率必须在 1 ~ 50 之间")
      return null
    }
    return { defaultQuotaCNY: defaultVal, localQuotaCNY: localVal, officialUSDCNY: officialVal }
  }

  function handleApplyPreview() {
    const parsed = validateExchangeDrafts()
    if (!parsed) return
    setPreviewRates(parsed)
    toast.success("已应用试算汇率")
  }

  function handleResetPreview() {
    setPreviewRates(undefined)
  }

  async function handleSaveGlobalRates() {
    const parsed = validateExchangeDrafts()
    if (!parsed) return
    setSavingGlobalRates(true)
    try {
      const current = await apiFetch<SystemConfigResponse>("/settings/config")
      await apiFetch("/settings/config", {
        method: "PUT",
        body: JSON.stringify({
          ...current.config,
          accounting: {
            ...current.config.accounting,
            defaultQuotaCNYRate: parsed.defaultQuotaCNY,
            localQuotaCNYRate: parsed.localQuotaCNY,
            officialUSDCNYRate: parsed.officialUSDCNY,
          },
        }),
      })
      setPreviewRates(undefined)
      toast.success("全局 1 刀汇率已保存")
      await pricingQuery.forceRefetch()
      refresh()
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "保存汇率失败")
    } finally {
      setSavingGlobalRates(false)
    }
  }

  async function handleSaveChannelQuotaRate(target: OHLaoRealChannelPricingSummary) {
    const raw = channelRateDraft.trim()
    let payloadRate = 0
    if (raw !== "") {
      const parsed = Number(raw)
      if (!Number.isFinite(parsed) || parsed < 0.001 || parsed > 100) {
        toast.error("渠道 1 刀汇率需在 0.001 ~ 100 之间（留空恢复全局）")
        return
      }
      payloadRate = parsed
    }
    setSavingChannelRate(true)
    try {
      await apiFetch(`/channels/${target.channel_id}`, {
        method: "PUT",
        body: JSON.stringify({ quota_cny_rate: payloadRate }),
      })
      toast.success(
        payloadRate > 0 ? `已将「${target.channel_name}」设为 ¥${payloadRate}/刀` : `已恢复「${target.channel_name}」跟随全局汇率`,
      )
      await pricingQuery.forceRefetch()
      refresh()
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "更新渠道汇率失败")
    } finally {
      setSavingChannelRate(false)
    }
  }

  async function handleForceSync() {
    try {
      await pricingQuery.forceRefetch()
      refresh()
      toast.success("已同步闭合日账并完成重算")
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "同步上游账单失败")
    }
  }

  const filteredChannels = useMemo(() => {
    const keyword = searchTerm.trim().toLowerCase()
    return (snapshot?.channels ?? []).filter((ch) => {
      if (onlyAbnormal && ch.health_status !== "abnormal" && ch.health_status !== "fluctuating") {
        return false
      }
      if (!keyword) return true
      return (
        ch.channel_name.toLowerCase().includes(keyword) ||
        (ch.site_host ?? "").toLowerCase().includes(keyword) ||
        ch.groups.some((g) => g.group_name.toLowerCase().includes(keyword))
      )
    })
  }, [snapshot?.channels, searchTerm, onlyAbnormal])

  const summary = snapshot?.summary
  const exchangeRates = snapshot?.exchange_rates
  const isPreviewActive = Boolean(previewRates) || Boolean(exchangeRates?.using_custom_preview)
  const recentFeeds: OHLaoChannelLatestFeed[] = snapshot?.recent_feeds ?? []

  return (
    <div className="space-y-3.5">
      {/* 顶部工具栏 */}
      <div className="ops-surface flex flex-col gap-2.5 rounded-xl border p-3 lg:flex-row lg:items-center lg:justify-between">
        <div className="flex flex-wrap items-center gap-2">
          <Button variant="outline" size="sm" asChild className="h-8 gap-1.5 text-xs">
            <Link to="/rates">
              <ArrowLeft className="size-3.5" />
              倍率守护
            </Link>
          </Button>
          <h1 className="text-sm font-semibold tracking-tight text-foreground">上游倍率核验</h1>
          <Badge variant="outline" className="font-mono text-[11px] tabular-nums">
            {snapshot ? `${snapshot.range_start} ~ ${snapshot.range_end}` : "已结自然日"}
          </Badge>
          <Badge variant="outline" className="font-mono text-[11px]">
            {`默认 1 刀 = ¥${decimal(exchangeRates?.default_quota_cny_rate ?? 1, 2)}`}
          </Badge>
          {isPreviewActive ? (
            <Badge className="bg-amber-500/15 text-amber-700 dark:text-amber-300">试算中</Badge>
          ) : null}
        </div>

        <div className="flex flex-wrap items-center gap-2">
          <div className="inline-flex flex-wrap items-center rounded-md border bg-background p-0.5">
            {RANGE_OPTIONS.map((opt) => (
              <button
                key={opt.id}
                type="button"
                onClick={() => setRangeId(opt.id)}
                className={cn(
                  "rounded px-2.5 py-1 text-xs font-medium transition-colors",
                  rangeId === opt.id ? "bg-primary text-primary-foreground" : "text-muted-foreground hover:text-foreground",
                )}
              >
                {opt.label}
              </button>
            ))}
          </div>

          {rangeId === "custom" ? (
            <DateRangePickerPopover
              ariaLabel="上游倍率核验日期范围"
              start={customStart}
              end={customEnd}
              maxDate={shanghaiToday(-1)}
              onChange={(nextStart, nextEnd) => {
                setCustomStart(nextStart)
                setCustomEnd(nextEnd)
              }}
            />
          ) : null}

          <div className="relative w-44">
            <Search className="pointer-events-none absolute top-2 left-2.5 size-3.5 text-muted-foreground" />
            <Input
              value={searchTerm}
              onChange={(e) => setSearchTerm(e.target.value)}
              placeholder="搜上游 / 分组..."
              className="h-8 pl-8 text-xs"
            />
          </div>

          <label className="flex cursor-pointer items-center gap-1.5 rounded-md border bg-background px-2.5 py-1 text-xs">
            <Switch id="only-abnormal-channels" checked={onlyAbnormal} onCheckedChange={setOnlyAbnormal} />
            <span>仅看异常</span>
          </label>

          <Button
            type="button"
            variant="outline"
            size="sm"
            className="h-8 gap-1.5 text-xs"
            onClick={() => setShowRatesConfig((v) => !v)}
          >
            <SlidersHorizontal className="size-3.5" />
            汇率
          </Button>

          <Button
            size="sm"
            variant="default"
            className="h-8 gap-1.5 text-xs"
            disabled={pricingQuery.fetching}
            onClick={() => void handleForceSync()}
          >
            <RefreshCw className={cn("size-3.5", pricingQuery.fetching && "animate-spin")} />
            同步重算
          </Button>
        </div>
      </div>

      {/* 按需折叠的全局 1 刀汇率设置面板 */}
      {showRatesConfig ? (
        <Card className="ops-surface border shadow-none">
          <CardContent className="flex flex-col gap-3 p-3.5 lg:flex-row lg:items-end lg:justify-between">
            <div className="grid flex-1 gap-3 sm:grid-cols-3">
              <div className="space-y-1">
                <Label htmlFor="pricing-default-quota-cny" className="text-xs">
                  上游默认 1 刀 = ¥
                </Label>
                <Input
                  id="pricing-default-quota-cny"
                  type="number"
                  step="0.01"
                  value={draftDefaultRate}
                  onChange={(e) => setDraftDefaultRate(e.target.value)}
                  className="h-8 font-mono text-xs"
                />
              </div>
              <div className="space-y-1">
                <Label htmlFor="pricing-local-quota-cny" className="text-xs">
                  我方售卖 1 刀 = ¥
                </Label>
                <Input
                  id="pricing-local-quota-cny"
                  type="number"
                  step="0.01"
                  value={draftLocalRate}
                  onChange={(e) => setDraftLocalRate(e.target.value)}
                  className="h-8 font-mono text-xs"
                />
              </div>
              <div className="space-y-1">
                <Label htmlFor="pricing-official-usd-cny" className="text-xs">
                  官方美金 $1 = ¥
                </Label>
                <Input
                  id="pricing-official-usd-cny"
                  type="number"
                  step="0.01"
                  value={draftOfficialRate}
                  onChange={(e) => setDraftOfficialRate(e.target.value)}
                  className="h-8 font-mono text-xs"
                />
              </div>
            </div>
            <div className="flex flex-wrap items-center gap-2">
              <Button type="button" variant="outline" size="sm" className="h-8 gap-1.5 text-xs" onClick={handleApplyPreview}>
                <Calculator className="size-3.5" />
                试算预览
              </Button>
              {isPreviewActive ? (
                <Button type="button" variant="ghost" size="sm" className="h-8 gap-1 text-xs" onClick={handleResetPreview}>
                  <RotateCcw className="size-3.5" />
                  重置
                </Button>
              ) : null}
              <Button
                type="button"
                variant="secondary"
                size="sm"
                className="h-8 gap-1.5 text-xs"
                disabled={savingGlobalRates}
                onClick={() => void handleSaveGlobalRates()}
              >
                <Save className="size-3.5" />
                {savingGlobalRates ? "保存中..." : "设为全局默认"}
              </Button>
            </div>
          </CardContent>
        </Card>
      ) : null}

      {/* 最近上游变价 / 通知胶囊条 */}
      {recentFeeds.length > 0 ? (
        <div className="flex flex-wrap items-center gap-2 rounded-lg border border-border/70 bg-background/50 px-3 py-1.5 text-xs">
          <span className="shrink-0 font-medium text-muted-foreground">上游动态</span>
          <div className="flex min-w-0 flex-1 flex-wrap items-center gap-2">
            {recentFeeds.slice(0, 3).map((feed, idx) => (
              <button
                key={`${feed.channel_id}-${idx}`}
                type="button"
                onClick={() => setDetailChannelId(feed.channel_id)}
                className="inline-flex min-w-0 items-center gap-1.5 rounded-md border border-border/60 bg-background/80 px-2 py-0.5 text-[11px] hover:border-brand/45"
              >
                <span className={cn("rounded border px-1 py-px text-[10px] font-medium", feedTagClass(feed.kind))}>
                  {feed.tag}
                </span>
                <span className="font-medium text-foreground">{feed.channel_name}</span>
                <span className="max-w-52 truncate text-muted-foreground">{feed.text}</span>
                <span className="text-[10px] text-muted-foreground/80">{relativeTime(feed.occurred_at)}</span>
              </button>
            ))}
          </div>
        </div>
      ) : null}

      {pricingQuery.error ? (
        <div className="rounded-lg border border-destructive/40 bg-destructive/10 px-3.5 py-2 text-xs text-destructive">
          加载失败：{pricingQuery.error}
        </div>
      ) : null}

      {/* 4 张核心汇总 KPI */}
      <div className="grid gap-3 sm:grid-cols-2 xl:grid-cols-4">
        <Card className="ops-surface border shadow-none">
          <CardContent className="p-3.5">
            <div className="flex items-center justify-between text-xs text-muted-foreground">
              <span>异常 / 波动上游</span>
              <AlertTriangle className={cn("size-3.5", (summary?.abnormal_channels ?? 0) > 0 ? "text-danger" : "text-muted-foreground")} />
            </div>
            <p className="mt-1 font-mono text-xl font-semibold tabular-nums">
              <span className={(summary?.abnormal_channels ?? 0) > 0 ? "text-danger" : "text-foreground"}>
                {summary?.abnormal_channels ?? 0}
              </span>
              <span className="ml-1.5 text-xs font-normal text-muted-foreground">
                异常 · {summary?.fluctuating_channels ?? 0} 波动 · {summary?.healthy_channels ?? 0} 稳定
              </span>
            </p>
          </CardContent>
        </Card>

        <Card className="ops-surface border shadow-none">
          <CardContent className="p-3.5">
            <div className="flex items-center justify-between text-xs text-muted-foreground">
              <span>上游实扣 vs 理论应扣</span>
              <Coins className="size-3.5 text-muted-foreground" />
            </div>
            <p className="mt-1 font-mono text-xl font-semibold tabular-nums">
              {cnyMoney(summary?.total_real_cost_cny, { precise: true })}
              <span className="ml-2 text-xs font-normal text-muted-foreground">
                / 应扣 {cnyMoney(summary?.total_expected_cost_cny, { precise: true })}
              </span>
            </p>
          </CardContent>
        </Card>

        <Card className="ops-surface border shadow-none">
          <CardContent className="p-3.5">
            <div className="flex items-center justify-between text-xs text-muted-foreground">
              <span>实测折合官价</span>
              <Sparkles className="size-3.5 text-muted-foreground" />
            </div>
            <p className="mt-1 font-mono text-xl font-semibold tabular-nums">
              {officialDiscountLabel(summary?.avg_official_discount_ratio)}
              {summary?.avg_cny_per_official_usd != null ? (
                <span className="ml-2 text-xs font-normal text-muted-foreground">
                  每$1实付 ¥{decimal(summary.avg_cny_per_official_usd, 2)}
                </span>
              ) : null}
            </p>
          </CardContent>
        </Card>

        <Card className="ops-surface border shadow-none">
          <CardContent className="p-3.5">
            <div className="flex items-center justify-between text-xs text-muted-foreground">
              <span>周期真实 RMB 毛利</span>
              <TrendingUp className="size-3.5 text-muted-foreground" />
            </div>
            <p
              className={cn(
                "mt-1 font-mono text-xl font-semibold tabular-nums",
                (summary?.total_profit_cny ?? 0) > 0
                  ? "text-success"
                  : (summary?.total_profit_cny ?? 0) < 0
                    ? "text-danger"
                    : "text-foreground",
              )}
            >
              {cnyMoney(summary?.total_profit_cny, { precise: true })}
              <span className="ml-2 text-xs font-normal text-muted-foreground">
                实收 {cnyMoney(summary?.total_customer_billed_cny, { precise: true })}
                {summary?.profit_rate != null ? ` (${percentText(summary.profit_rate)})` : ""}
              </span>
            </p>
          </CardContent>
        </Card>
      </div>

      {/* 小卡片网格 */}
      {pricingQuery.loading && !snapshot ? (
        <Card className="ops-surface border shadow-none">
          <CardContent className="p-8 text-center text-xs text-muted-foreground">正在汇总各上游分组倍率与闭合账单...</CardContent>
        </Card>
      ) : filteredChannels.length === 0 ? (
        <Card className="ops-surface border shadow-none">
          <CardContent className="p-8 text-center text-xs text-muted-foreground">
            {onlyAbnormal ? "当前周期未检测到异常或波动上游。" : "暂无匹配的上游渠道。"}
          </CardContent>
        </Card>
      ) : (
        <div className="grid grid-cols-1 gap-3.5 md:grid-cols-2 xl:grid-cols-3">
          {filteredChannels.map((ch) => {
            const meta = statusMeta(ch.health_status)
            const mono = channelMonogram(ch.channel_name)
            const topGroups = ch.groups.slice(0, 5)
            const moreGroups = Math.max(0, ch.groups.length - topGroups.length)
            const activeHeadline =
              ch.ratio_drift_pct != null
                ? formatDriftPct(ch.ratio_drift_pct)
                : officialDiscountLabel(ch.official_discount_ratio)

            return (
              <Card
                key={ch.channel_id}
                onClick={() => setDetailChannelId(ch.channel_id)}
                className={cn(
                  "ops-surface ops-card-motion group flex cursor-pointer flex-col justify-between border shadow-none transition-all hover:border-brand/50",
                  meta.cardBorder,
                )}
              >
                <CardContent className="flex h-full flex-col justify-between gap-3 p-4">
                  {/* 卡片头部：图标 + 站点 + 状态角标 */}
                  <div className="flex items-start justify-between gap-2.5">
                    <div className="flex min-w-0 items-center gap-2.5">
                      <div
                        className={cn(
                          "flex size-10 shrink-0 items-center justify-center rounded-xl border bg-gradient-to-br font-mono text-sm font-bold",
                          mono.cls,
                        )}
                      >
                        {mono.letter}
                      </div>
                      <div className="min-w-0">
                        <h2 className="truncate text-sm font-semibold text-foreground">{ch.channel_name}</h2>
                        <p className="mt-0.5 truncate font-mono text-[11px] text-muted-foreground">
                          {ch.site_host || ch.channel_type} · ¥{decimal(ch.effective_quota_cny_rate, 2)}/刀
                        </p>
                      </div>
                    </div>

                    <Badge variant="outline" className={cn("shrink-0 gap-1.5 text-[11px]", meta.badge)}>
                      <span className={cn("size-1.5 rounded-full", meta.dot)} />
                      {meta.label}
                    </Badge>
                  </div>

                  {ch.abnormal_reasons && ch.abnormal_reasons.length > 0 ? (
                    <p
                      title={ch.abnormal_reasons.join("；")}
                      className={cn("truncate rounded-md border px-2 py-0.5 text-[10.5px] leading-tight", meta.badge)}
                    >
                      {ch.abnormal_reasons[0]}
                    </p>
                  ) : null}

                  {/* 中部左右内嵌面板：加权倍率趋势 vs 实付成本毛利 */}
                  <div className="grid grid-cols-2 divide-x divide-border/70 rounded-xl border border-border/60 bg-muted/30 p-3">
                    <div className="min-w-0 pr-3">
                      <p className="text-[11px] text-muted-foreground">
                        {ch.ratio_drift_pct != null ? "实扣偏差 (vs 加权标称)" : "标称折合官价"}
                      </p>
                      <div className="mt-0.5 flex items-baseline gap-1.5">
                        <span
                          className={cn(
                            "font-mono text-lg font-bold leading-tight tabular-nums",
                            ch.health_status === "abnormal"
                              ? "text-danger"
                              : ch.health_status === "fluctuating"
                                ? "text-warning"
                                : "text-foreground",
                          )}
                        >
                          {activeHeadline}
                        </span>
                        {ch.ratio_drift_pct != null && ch.official_discount_ratio != null ? (
                          <span className="font-mono text-[11px] text-muted-foreground">
                            {officialDiscountLabel(ch.official_discount_ratio)}
                          </span>
                        ) : null}
                      </div>
                      <p className="mt-0.5 truncate font-mono text-[11px] text-muted-foreground tabular-nums">
                        实测 {ch.real_upstream_ratio != null ? `×${compactRatio(ch.real_upstream_ratio)}` : "—"} · 标称{" "}
                        {ch.nominal_upstream_ratio != null ? `×${compactRatio(ch.nominal_upstream_ratio)}` : "—"}
                      </p>
                      <MiniTrendSparkline points={ch.daily_trend} stroke={meta.sparkColor} />
                    </div>

                    <div className="flex min-w-0 flex-col justify-between pl-3">
                      <div>
                        <p className="text-[11px] text-muted-foreground">实付成本 · 真实毛利</p>
                        <p className="mt-0.5 truncate font-mono text-lg font-bold leading-tight text-foreground tabular-nums">
                          {cnyMoney(ch.real_cost_cny)}
                        </p>
                        <p
                          className={cn(
                            "mt-0.5 font-mono text-[11px] font-medium tabular-nums",
                            ch.profit_cny > 0 ? "text-success" : ch.profit_cny < 0 ? "text-danger" : "text-muted-foreground",
                          )}
                        >
                          毛利 {ch.profit_cny >= 0 ? "+" : ""}
                          {cnyMoney(ch.profit_cny)}
                          {ch.profit_rate != null ? ` · ${percentText(ch.profit_rate)}` : ""}
                        </p>
                      </div>
                      <div className="mt-2 space-y-0.5 font-mono text-[10.5px] leading-tight text-muted-foreground tabular-nums">
                        <p className="truncate">
                          实扣 ${decimal(ch.captured_upstream_quota, 2)} / 应扣 ${decimal(ch.expected_upstream_quota, 2)}
                        </p>
                        <p className="truncate">
                          {ch.model_count} 模型 · {ch.group_count} 分组 · {decimal(ch.requests, 0)} 次
                        </p>
                      </div>
                    </div>
                  </div>

                  {/* 上游多分组各自倍率胶囊 */}
                  <div className="flex flex-wrap items-center justify-between gap-1.5">
                    <div className="flex min-w-0 flex-1 flex-wrap items-center gap-1">
                      {topGroups.length === 0 ? (
                        <span className="text-[11px] text-muted-foreground">暂无分组倍率快照</span>
                      ) : (
                        topGroups.map((g) => (
                          <span
                            key={`${ch.channel_id}-${g.group_name}-${g.upstream_ratio}`}
                            className={cn(
                              "inline-flex items-center gap-1 rounded-md border px-1.5 py-0.5 font-mono text-[10px] tabular-nums",
                              g.official_cost_usd > 0
                                ? "border-brand/35 bg-brand/8 text-foreground"
                                : "border-border/70 bg-background/60 text-muted-foreground",
                            )}
                          >
                            <span className="max-w-20 truncate">{g.group_name}</span>
                            <span className="font-semibold">×{formatRatio(g.upstream_ratio)}</span>
                          </span>
                        ))
                      )}
                      {moreGroups > 0 ? (
                        <span className="text-[10px] text-muted-foreground">+{moreGroups}</span>
                      ) : null}
                    </div>
                    <span className="inline-flex shrink-0 items-center gap-0.5 text-[11px] text-muted-foreground group-hover:text-brand">
                      核验明细
                      <ChevronRight className="size-3" />
                    </span>
                  </div>

                  {/* 底部虚线动态栏 */}
                  <div className="flex items-center justify-between gap-2 border-t border-dashed border-border/75 pt-2.5 text-[11px] text-muted-foreground">
                    {ch.latest_feed ? (
                      <>
                        <div className="flex min-w-0 items-center gap-1.5">
                          <span className={cn("shrink-0 rounded border px-1 py-px text-[10px] font-medium", feedTagClass(ch.latest_feed.kind))}>
                            {ch.latest_feed.tag}
                          </span>
                          <span className="truncate">{ch.latest_feed.text}</span>
                        </div>
                        <span className="shrink-0 text-[10px]">{relativeTime(ch.latest_feed.occurred_at)}</span>
                      </>
                    ) : (
                      <>
                        <span className="truncate">
                          {ch.last_balance != null ? `当前余额 ${money(ch.last_balance)}` : "余额待采样"}
                        </span>
                        <span className="shrink-0 font-mono tabular-nums">{ch.requests} 次请求</span>
                      </>
                    )}
                  </div>
                </CardContent>
              </Card>
            )
          })}
        </div>
      )}

      {/* 单上游分组倍率拆解 & 单刀汇率快改弹窗 */}
      <Dialog open={detailChannel !== null} onOpenChange={(open) => !open && setDetailChannelId(null)}>
        <DialogContent className="max-h-[88vh] w-[calc(100vw-2rem)] overflow-y-auto sm:max-w-2xl">
          {detailChannel ? (
            <>
              <DialogHeader>
                <div className="flex flex-wrap items-center justify-between gap-2 pr-6">
                  <div>
                    <DialogTitle className="flex items-center gap-2">
                      <span>{detailChannel.channel_name}</span>
                      <Badge variant="outline" className={cn("text-[11px]", statusMeta(detailChannel.health_status).badge)}>
                        {statusMeta(detailChannel.health_status).label}
                      </Badge>
                    </DialogTitle>
                    <DialogDescription className="mt-1 font-mono text-xs">
                      {detailChannel.site_host || detailChannel.channel_type} · 折后 ¥{decimal(detailChannel.effective_quota_cny_rate, 3)}/刀 ·{" "}
                      {detailChannel.requests} 次请求
                    </DialogDescription>
                  </div>
                  <div className="flex items-center gap-1.5">
                    {detailChannel.external_recharge_url ? (
                      <Button asChild size="sm" variant="outline" className="h-7 gap-1 text-xs">
                        <a href={detailChannel.external_recharge_url} target="_blank" rel="noreferrer">
                          买卡密
                          <ExternalLink className="size-3" />
                        </a>
                      </Button>
                    ) : null}
                    {channelsMap.get(detailChannel.channel_id) ? (
                      <Button
                        type="button"
                        size="sm"
                        variant="outline"
                        className="h-7 gap-1 text-xs"
                        onClick={() => setEditingChannel(channelsMap.get(detailChannel.channel_id) ?? null)}
                      >
                        <Pencil className="size-3" />
                        编辑渠道
                      </Button>
                    ) : null}
                  </div>
                </div>
              </DialogHeader>

              <div className="space-y-4 text-xs">
                {/* 整体核验摘要 */}
                <div className="grid grid-cols-2 gap-2.5 sm:grid-cols-4">
                  <div className="rounded-lg border border-border/70 bg-muted/25 p-2.5">
                    <p className="text-[11px] text-muted-foreground">上游实扣</p>
                    <p className="mt-0.5 font-mono text-sm font-semibold tabular-nums">
                      ${decimal(detailChannel.captured_upstream_quota, 2)}
                    </p>
                    <p className="font-mono text-[10px] text-muted-foreground">{cnyMoney(detailChannel.real_cost_cny)}</p>
                  </div>
                  <div className="rounded-lg border border-border/70 bg-muted/25 p-2.5">
                    <p className="text-[11px] text-muted-foreground">按分组应扣</p>
                    <p className="mt-0.5 font-mono text-sm font-semibold tabular-nums">
                      ${decimal(detailChannel.expected_upstream_quota, 2)}
                    </p>
                    <p className="font-mono text-[10px] text-muted-foreground">{cnyMoney(detailChannel.expected_cost_cny)}</p>
                  </div>
                  <div className="rounded-lg border border-border/70 bg-muted/25 p-2.5">
                    <p className="text-[11px] text-muted-foreground">加权偏差</p>
                    <p
                      className={cn(
                        "mt-0.5 font-mono text-sm font-semibold tabular-nums",
                        detailChannel.health_status === "abnormal" ? "text-danger" : "text-foreground",
                      )}
                    >
                      {formatDriftPct(detailChannel.ratio_drift_pct)}
                    </p>
                    <p className="font-mono text-[10px] text-muted-foreground">
                      {officialDiscountLabel(detailChannel.official_discount_ratio)}
                    </p>
                  </div>
                  <div className="rounded-lg border border-border/70 bg-muted/25 p-2.5">
                    <p className="text-[11px] text-muted-foreground">周期毛利</p>
                    <p
                      className={cn(
                        "mt-0.5 font-mono text-sm font-semibold tabular-nums",
                        detailChannel.profit_cny >= 0 ? "text-success" : "text-danger",
                      )}
                    >
                      {cnyMoney(detailChannel.profit_cny)}
                    </p>
                    <p className="font-mono text-[10px] text-muted-foreground">
                      实收 {cnyMoney(detailChannel.customer_billed_cny)}
                    </p>
                  </div>
                </div>

                {/* 单渠道 1 刀人民币汇率快捷覆盖 */}
                <div className="flex flex-wrap items-end justify-between gap-2 rounded-lg border border-border/70 bg-background/60 p-3">
                  <div className="space-y-1">
                    <Label htmlFor={`channel-quota-cny-${detailChannel.channel_id}`} className="text-xs">
                      {detailChannel.channel_name} 专属 1 刀汇率 (¥)
                    </Label>
                    <div className="flex items-center gap-2">
                      <Input
                        id={`channel-quota-cny-${detailChannel.channel_id}`}
                        type="number"
                        step="0.01"
                        placeholder={`跟随全局 (¥${exchangeRates?.default_quota_cny_rate ?? 1})`}
                        value={channelRateDraft}
                        onChange={(e) => setChannelRateDraft(e.target.value)}
                        className="h-8 w-44 font-mono text-xs"
                      />
                      <Button
                        type="button"
                        size="sm"
                        className="h-8 gap-1 text-xs"
                        disabled={savingChannelRate}
                        onClick={() => void handleSaveChannelQuotaRate(detailChannel)}
                      >
                        <Save className="size-3.5" />
                        保存汇率
                      </Button>
                    </div>
                  </div>
                  <p className="font-mono text-[11px] text-muted-foreground">
                    采购折扣 ×{decimal(detailChannel.discount_rate, 3)}
                  </p>
                </div>

                {/* 该上游所有分组各自倍率与占比拆解 */}
                <div className="overflow-x-auto rounded-lg border border-border/70">
                  <Table>
                    <TableHeader>
                      <TableRow>
                        <TableHead>上游分组</TableHead>
                        <TableHead className="text-right">分组倍率</TableHead>
                        <TableHead className="text-right">官价折合</TableHead>
                        <TableHead className="text-right">官价消耗</TableHead>
                        <TableHead className="text-right">理论应扣</TableHead>
                        <TableHead className="text-right">流量占比</TableHead>
                      </TableRow>
                    </TableHeader>
                    <TableBody>
                      {detailChannel.groups.length === 0 ? (
                        <TableRow>
                          <TableCell colSpan={6} className="py-6 text-center text-muted-foreground">
                            暂无分组倍率明细
                          </TableCell>
                        </TableRow>
                      ) : (
                        detailChannel.groups.map((g) => (
                          <TableRow key={`${detailChannel.channel_id}-${g.group_name}-${g.upstream_ratio}`}>
                            <TableCell className="font-medium">{g.group_name}</TableCell>
                            <TableCell className="text-right font-mono tabular-nums">×{formatRatio(g.upstream_ratio)}</TableCell>
                            <TableCell className="text-right font-mono tabular-nums text-emerald-600 dark:text-emerald-400">
                              {officialDiscountLabel(g.official_discount_ratio)}
                            </TableCell>
                            <TableCell className="text-right font-mono tabular-nums">
                              ${decimal(g.official_cost_usd, 2)}
                            </TableCell>
                            <TableCell className="text-right font-mono tabular-nums">
                              ${decimal(g.expected_upstream_quota, 2)}
                            </TableCell>
                            <TableCell className="text-right font-mono tabular-nums text-muted-foreground">
                              {g.share_pct > 0 ? `${g.share_pct.toFixed(1)}%` : "—"}
                            </TableCell>
                          </TableRow>
                        ))
                      )}
                    </TableBody>
                  </Table>
                </div>
              </div>
            </>
          ) : null}
        </DialogContent>
      </Dialog>

      <ChannelFormDialog
        open={editingChannel !== null}
        onOpenChange={(open) => {
          if (!open) setEditingChannel(null)
        }}
        channel={editingChannel}
      />
    </div>
  )
}

export default RealModelPricingPage
