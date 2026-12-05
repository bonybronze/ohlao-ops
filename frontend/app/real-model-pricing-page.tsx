"use client"

import { lazy, Suspense, useEffect, useMemo, useState } from "react"
import {
  AlertTriangle,
  Calculator,
  ChevronRight,
  ChevronsLeft,
  ChevronsRight,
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

const ChannelFormDialog = lazy(() =>
  import("@/components/monitor/channel-form-dialog").then((m) => ({
    default: m.ChannelFormDialog,
  })),
)
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Card, CardContent } from "@/components/ui/card"
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog"
import { Input } from "@/components/ui/input"
import { Label } from "@/components/ui/label"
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
import type {
  Channel,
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
import { cn, safeExternalURL } from "@/lib/utils"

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
        label: "无样本",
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
      <div className="mt-2 flex h-7 items-center text-[0.75rem] text-muted-foreground/70">
        近 50 次样本待累积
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

type PricingPageSize = 6 | 12 | 24 | "all"

const PRICING_PAGE_SIZE_OPTIONS: PricingPageSize[] = [6, 12, 24, "all"]

export function RealModelPricingPage() {
  const refresh = useTriggerRefresh()
  const { data: channelsList } = useChannels()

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
  const [page, setPage] = useState(1)
  const [pageSize, setPageSize] = useState<PricingPageSize>(6)

  const [detailChannelId, setDetailChannelId] = useState<number | null>(null)
  const [channelRateDraft, setChannelRateDraft] = useState("")
  const [savingChannelRate, setSavingChannelRate] = useState(false)
  const [editingChannel, setEditingChannel] = useState<Channel | null>(null)

  const pricingQuery = useOHLaoRealModelPricing(null, previewRates, true)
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
      toast.success("已按最新倍率完成近 50 次抽样重算")
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "抽样重算失败")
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

  useEffect(() => {
    setPage(1)
  }, [searchTerm, onlyAbnormal])

  const totalFiltered = filteredChannels.length
  const pageSizeAll = pageSize === "all"
  const totalPages = pageSizeAll ? 1 : Math.max(1, Math.ceil(totalFiltered / pageSize))
  const currentPage = Math.min(page, totalPages)
  const visibleChannels = pageSizeAll
    ? filteredChannels
    : filteredChannels.slice((currentPage - 1) * pageSize, currentPage * pageSize)
  const rangeStart = totalFiltered === 0 ? 0 : pageSizeAll ? 1 : (currentPage - 1) * pageSize + 1
  const rangeEnd = pageSizeAll ? totalFiltered : Math.min(totalFiltered, currentPage * pageSize)
  const pagerNumbers = useMemo(() => {
    const count = Math.min(5, totalPages)
    const half = Math.floor(count / 2)
    let start = Math.max(1, currentPage - half)
    const end = Math.min(totalPages, start + count - 1)
    start = Math.max(1, end - count + 1)
    return Array.from({ length: end - start + 1 }, (_, i) => start + i)
  }, [currentPage, totalPages])

  const summary = snapshot?.summary
  const exchangeRates = snapshot?.exchange_rates
  const isPreviewActive = Boolean(previewRates) || Boolean(exchangeRates?.using_custom_preview)
  const sampleLimit = snapshot?.sample_limit ?? 50

  return (
    <div className="space-y-3.5">
      {/* 顶部工具栏（导航统一在左侧边栏） */}
      <div className="ops-surface flex flex-col gap-2.5 rounded-xl border p-3 lg:flex-row lg:items-center lg:justify-between">
        <div className="flex flex-wrap items-center gap-2">
          <h1 className="text-sm font-semibold tracking-tight text-foreground">上游倍率核验</h1>
          <Badge variant="outline" className="font-mono text-[0.75rem] tabular-nums">
            最新倍率 · 每组近 {sampleLimit} 次
          </Badge>
          <Badge variant="outline" className="font-mono text-[0.75rem]">
            {`默认 1 刀 = ¥${decimal(exchangeRates?.default_quota_cny_rate ?? 1, 2)}`}
          </Badge>
          {isPreviewActive ? (
            <Badge className="bg-amber-500/15 text-amber-700 dark:text-amber-300">试算中</Badge>
          ) : null}
        </div>

        <div className="flex flex-wrap items-center gap-2">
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
            variant={showRatesConfig ? "secondary" : "outline"}
            size="sm"
            className="h-8 gap-1.5 text-xs"
            onClick={() => setShowRatesConfig((v) => !v)}
          >
            <SlidersHorizontal className="size-3.5" />
            汇率
          </Button>

          <Button
            type="button"
            size="sm"
            className="h-8 gap-1.5 text-xs"
            disabled={pricingQuery.fetching}
            onClick={() => void handleForceSync()}
          >
            <RefreshCw className={cn("size-3.5", pricingQuery.fetching && "animate-spin")} />
            重新抽样
          </Button>
        </div>
      </div>

      {/* 可折叠全局 1 刀汇率设置 / 试算面板 */}
      {showRatesConfig ? (
        <Card className="ops-surface border shadow-none">
          <CardContent className="flex flex-wrap items-end justify-between gap-3 p-3.5">
            <div className="grid grid-cols-1 gap-3 sm:grid-cols-3">
              <div className="space-y-1">
                <Label htmlFor="rate-default-cny" className="text-xs text-muted-foreground">
                  上游默认 1 刀 = ¥
                </Label>
                <Input
                  id="rate-default-cny"
                  type="number"
                  step="0.01"
                  value={draftDefaultRate}
                  onChange={(e) => setDraftDefaultRate(e.target.value)}
                  className="h-8 w-40 font-mono text-xs"
                />
              </div>
              <div className="space-y-1">
                <Label htmlFor="rate-local-cny" className="text-xs text-muted-foreground">
                  我方售卖 1 刀 = ¥
                </Label>
                <Input
                  id="rate-local-cny"
                  type="number"
                  step="0.01"
                  value={draftLocalRate}
                  onChange={(e) => setDraftLocalRate(e.target.value)}
                  className="h-8 w-40 font-mono text-xs"
                />
              </div>
              <div className="space-y-1">
                <Label htmlFor="rate-official-usd" className="text-xs text-muted-foreground">
                  官方美元参考价 = ¥
                </Label>
                <Input
                  id="rate-official-usd"
                  type="number"
                  step="0.01"
                  value={draftOfficialRate}
                  onChange={(e) => setDraftOfficialRate(e.target.value)}
                  className="h-8 w-40 font-mono text-xs"
                />
              </div>
            </div>

            <div className="flex flex-wrap items-center gap-2">
              <Button type="button" variant="outline" size="sm" className="h-8 gap-1 text-xs" onClick={handleApplyPreview}>
                <Calculator className="size-3.5" />
                仅试算
              </Button>
              {isPreviewActive ? (
                <Button type="button" variant="ghost" size="sm" className="h-8 gap-1 text-xs" onClick={handleResetPreview}>
                  <RotateCcw className="size-3.5" />
                  重置
                </Button>
              ) : null}
              <Button
                type="button"
                size="sm"
                className="h-8 gap-1 text-xs"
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

      {snapshot && !snapshot.sub2api_connected && snapshot.sub2api_error && !snapshot.sub2api_error.includes("not configured") ? (
        <div className="flex flex-wrap items-center justify-between gap-2 rounded-lg border border-warning/40 bg-warning/10 px-3.5 py-2 text-xs text-warning">
          <span>主站样本读取未完成（{snapshot.sub2api_error}），可点击右上角「重新抽样」重试。</span>
        </div>
      ) : null}

      {pricingQuery.error ? (
        <div className="rounded-lg border border-destructive/40 bg-destructive/10 px-3.5 py-2 text-xs text-destructive">
          加载失败：{pricingQuery.error}
        </div>
      ) : null}

      {/* 4 张核心汇总 KPI */}
      <div className="grid gap-2.5 sm:grid-cols-2 xl:grid-cols-4">
        <Card className="ops-surface border shadow-none">
          <CardContent className="space-y-1.5 px-3 py-2.5">
            <div className="flex items-center justify-between text-xs text-muted-foreground">
              <span>异常 / 波动上游</span>
              <AlertTriangle className={cn("size-3.5", (summary?.abnormal_channels ?? 0) > 0 ? "text-danger" : "text-muted-foreground")} />
            </div>
            <p className="font-mono text-lg font-bold leading-tight tabular-nums">
              <span className={(summary?.abnormal_channels ?? 0) > 0 ? "text-danger" : "text-foreground"}>
                {summary?.abnormal_channels ?? 0}
              </span>
              <span className="ml-1.5 font-sans text-xs font-normal text-muted-foreground">
                异常 · {summary?.fluctuating_channels ?? 0} 波动 · {summary?.healthy_channels ?? 0} 稳定
              </span>
            </p>
            {(() => {
              const totalCh = Math.max(
                1,
                (summary?.abnormal_channels ?? 0) + (summary?.fluctuating_channels ?? 0) + (summary?.healthy_channels ?? 0),
              )
              const abnPct = Math.round(((summary?.abnormal_channels ?? 0) / totalCh) * 100)
              const flucPct = Math.round(((summary?.fluctuating_channels ?? 0) / totalCh) * 100)
              const okPct = Math.max(0, 100 - abnPct - flucPct)
              return (
                <div className="flex h-1 w-full overflow-hidden rounded-full bg-muted/60" aria-hidden="true">
                  {okPct > 0 ? <span className="h-full bg-success/75" style={{ width: `${okPct}%` }} /> : null}
                  {flucPct > 0 ? <span className="h-full bg-warning/80" style={{ width: `${flucPct}%` }} /> : null}
                  {abnPct > 0 ? <span className="h-full bg-danger/80" style={{ width: `${abnPct}%` }} /> : null}
                </div>
              )
            })()}
          </CardContent>
        </Card>

        <Card className="ops-surface border shadow-none">
          <CardContent className="space-y-1.5 px-3 py-2.5">
            <div className="flex items-center justify-between text-xs text-muted-foreground">
              <span>样本实扣 vs 理论应扣</span>
              <Coins className="size-3.5 text-muted-foreground" />
            </div>
            <p className="font-mono text-lg font-bold leading-tight tabular-nums">
              {cnyMoney(summary?.total_real_cost_cny, { precise: true })}
              <span className="ml-2 text-xs font-normal text-muted-foreground">
                / 应扣 {cnyMoney(summary?.total_expected_cost_cny, { precise: true })}
              </span>
            </p>
          </CardContent>
        </Card>

        <Card className="ops-surface border shadow-none">
          <CardContent className="space-y-1.5 px-3 py-2.5">
            <div className="flex items-center justify-between text-xs text-muted-foreground">
              <span>实测折合官价</span>
              <Sparkles className="size-3.5 text-muted-foreground" />
            </div>
            <p className="font-mono text-lg font-bold leading-tight tabular-nums">
              {officialDiscountLabel(summary?.avg_official_discount_ratio)}
              {summary?.avg_cny_per_official_usd != null ? (
                <span className="ml-2 font-sans text-xs font-normal text-muted-foreground">
                  每$1实付 ¥{decimal(summary.avg_cny_per_official_usd, 2)}
                </span>
              ) : null}
            </p>
          </CardContent>
        </Card>

        <Card className="ops-surface border shadow-none">
          <CardContent className="space-y-1.5 px-3 py-2.5">
            <div className="flex items-center justify-between text-xs text-muted-foreground">
              <span>最新样本毛利率</span>
              <TrendingUp className="size-3.5 text-muted-foreground" />
            </div>
            <p
              className={cn(
                "font-mono text-lg font-bold leading-tight tabular-nums",
                (summary?.total_profit_cny ?? 0) > 0
                  ? "text-success"
                  : (summary?.total_profit_cny ?? 0) < 0
                    ? "text-danger"
                    : "text-foreground",
              )}
            >
              {summary?.profit_rate != null ? percentText(summary.profit_rate) : cnyMoney(summary?.total_profit_cny, { precise: true })}
              <span className="ml-2 font-sans text-xs font-normal text-muted-foreground">
                样本净利 {cnyMoney(summary?.total_profit_cny, { precise: true })}
              </span>
            </p>
            {summary?.profit_rate != null ? (
              <div className="h-1 w-full overflow-hidden rounded-full bg-muted/60" aria-hidden="true">
                <div
                  className={cn("h-full rounded-full", summary.profit_rate < 0 ? "bg-danger/80" : "bg-success/80")}
                  style={{ width: `${Math.max(4, Math.min(100, Math.abs(summary.profit_rate) * 100))}%` }}
                />
              </div>
            ) : null}
          </CardContent>
        </Card>
      </div>

      {/* 小卡片网格 */}
      {pricingQuery.loading && !snapshot ? (
        <Card className="ops-surface border shadow-none">
          <CardContent className="p-8 text-center text-xs text-muted-foreground">正在按各分组最新倍率抽取近 50 次样本...</CardContent>
        </Card>
      ) : filteredChannels.length === 0 ? (
        <Card className="ops-surface border shadow-none">
          <CardContent className="p-8 text-center text-xs text-muted-foreground">
            {onlyAbnormal ? "当前未检测到异常或波动上游。" : "暂无匹配的上游渠道。"}
          </CardContent>
        </Card>
      ) : (
        <div className="space-y-3">
        <div className="grid grid-cols-1 gap-3 md:grid-cols-2 xl:grid-cols-3 @min-[1440px]:grid-cols-4">
          {visibleChannels.map((ch) => {
            const meta = statusMeta(ch.health_status)
            const mono = channelMonogram(ch.channel_name)
            const topGroups = ch.groups.slice(0, 5)
            const moreGroups = Math.max(0, ch.groups.length - topGroups.length)
            const activeHeadline =
              ch.ratio_drift_pct != null
                ? formatDriftPct(ch.ratio_drift_pct)
                : officialDiscountLabel(ch.official_discount_ratio)
            const priceFeed =
              ch.latest_feed && (ch.latest_feed.kind === "rate_up" || ch.latest_feed.kind === "rate_down")
                ? ch.latest_feed
                : null

            return (
              <Card
                key={ch.channel_id}
                onClick={() => setDetailChannelId(ch.channel_id)}
                className={cn(
                  "ops-surface ops-card-motion ops-cv-card group flex cursor-pointer flex-col justify-between border shadow-none transition-colors hover:border-brand/50",
                  meta.cardBorder,
                  ch.health_status === "abnormal"
                    ? "ops-card-breathe-danger"
                    : ch.health_status === "fluctuating"
                      ? "ops-card-breathe-warning"
                      : ch.health_status === "healthy"
                        ? "ops-card-breathe-success"
                        : "",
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
                        <p className="mt-0.5 truncate font-mono text-[0.75rem] text-muted-foreground">
                          {ch.site_host || ch.channel_type} · ¥{decimal(ch.effective_quota_cny_rate, 2)}/刀
                        </p>
                      </div>
                    </div>

                    <Badge variant="outline" className={cn("shrink-0 gap-1.5 text-[0.75rem]", meta.badge)}>
                      <span
                        className={cn(
                          "size-1.5 rounded-full",
                          meta.dot,
                          ch.health_status !== "idle" && "ops-dot-breathe",
                        )}
                      />
                      {meta.label}
                    </Badge>
                  </div>

                  {ch.abnormal_reasons && ch.abnormal_reasons.length > 0 ? (
                    <p
                      title={ch.abnormal_reasons.join("；")}
                      className={cn("truncate rounded-md border px-2 py-0.5 text-[0.75rem] leading-tight", meta.badge)}
                    >
                      {ch.abnormal_reasons[0]}
                    </p>
                  ) : null}

                  {/* 中部左右内嵌面板：近50次加权倍率趋势 vs 样本成本毛利 */}
                  <div className="grid grid-cols-2 divide-x divide-border/70 rounded-xl border border-border/60 bg-muted/30 p-3">
                    <div className="min-w-0 pr-3">
                      <p className="text-[0.75rem] text-muted-foreground">
                        {ch.ratio_drift_pct != null ? "样本偏差 (vs 标称)" : "标称折合官价"}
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
                          <span className="font-mono text-[0.75rem] text-muted-foreground">
                            {officialDiscountLabel(ch.official_discount_ratio)}
                          </span>
                        ) : null}
                      </div>
                      <p className="mt-0.5 truncate font-mono text-[0.75rem] text-muted-foreground tabular-nums">
                        实测 {ch.real_upstream_ratio != null ? `×${compactRatio(ch.real_upstream_ratio)}` : "—"} · 标称{" "}
                        {ch.nominal_upstream_ratio != null ? `×${compactRatio(ch.nominal_upstream_ratio)}` : "—"}
                      </p>
                      <MiniTrendSparkline points={ch.daily_trend} stroke={meta.sparkColor} />
                    </div>

                    <div className="flex min-w-0 flex-col justify-between pl-3">
                      <div>
                        <p className="text-[0.75rem] text-muted-foreground">样本实付 · 净毛利</p>
                        <p className="mt-0.5 truncate font-mono text-lg font-bold leading-tight text-foreground tabular-nums">
                          {cnyMoney(ch.real_cost_cny)}
                        </p>
                        <p
                          className={cn(
                            "mt-0.5 font-mono text-[0.75rem] font-medium tabular-nums",
                            ch.profit_cny > 0 ? "text-success" : ch.profit_cny < 0 ? "text-danger" : "text-muted-foreground",
                          )}
                        >
                          毛利 {ch.profit_cny >= 0 ? "+" : ""}
                          {cnyMoney(ch.profit_cny)}
                          {ch.profit_rate != null ? ` · ${percentText(ch.profit_rate)}` : ""}
                        </p>
                      </div>
                      <div className="mt-2 space-y-0.5 font-mono text-[0.75rem] leading-tight text-muted-foreground tabular-nums">
                        <p className="truncate">
                          实扣 ${decimal(ch.captured_upstream_quota, 2)} / 应扣 ${decimal(ch.expected_upstream_quota, 2)}
                        </p>
                        <p className="truncate">
                          {ch.requests} 次样本 · {ch.group_count} 分组
                        </p>
                      </div>
                    </div>
                  </div>

                  {/* 上游多分组各自倍率胶囊 */}
                  <div className="flex flex-wrap items-center justify-between gap-1.5">
                    <div className="flex min-w-0 flex-1 flex-wrap items-center gap-1">
                      {topGroups.length === 0 ? (
                        <span className="text-[0.75rem] text-muted-foreground">暂无分组倍率快照</span>
                      ) : (
                        topGroups.map((g) => {
                          const groupAbnormal = g.billing_kind !== "per_unit" && g.requests >= 10 && g.ratio_drift_pct != null && g.ratio_drift_pct > 38
                          return (
                            <span
                              key={`${ch.channel_id}-${g.group_name}-${g.upstream_ratio}`}
                              className={cn(
                                "inline-flex items-center gap-1 rounded-md border px-1.5 py-0.5 font-mono text-[0.75rem] tabular-nums",
                                groupAbnormal
                                  ? "border-danger/50 bg-danger/10 text-danger"
                                  : g.requests > 0
                                    ? "border-brand/35 bg-brand/8 text-foreground"
                                    : "border-border/70 bg-background/60 text-muted-foreground",
                              )}
                            >
                              <span className="max-w-20 truncate">{g.group_name}</span>
                              <span className="font-semibold">×{formatRatio(g.upstream_ratio)}</span>
                            </span>
                          )
                        })
                      )}
                      {moreGroups > 0 ? (
                        <span className="text-[0.75rem] text-muted-foreground">+{moreGroups}</span>
                      ) : null}
                    </div>
                    <span className="inline-flex shrink-0 items-center gap-0.5 text-[0.75rem] text-muted-foreground group-hover:text-brand">
                      核验明细
                      <ChevronRight className="size-3" />
                    </span>
                  </div>

                  {/* 底部虚线状态栏（只显示涨跌价或余额统计，不放公告） */}
                  <div className="flex items-center justify-between gap-2 border-t border-dashed border-border/75 pt-2.5 text-[0.75rem] text-muted-foreground">
                    {priceFeed ? (
                      <>
                        <div className="flex min-w-0 items-center gap-1.5">
                          <span className={cn("shrink-0 rounded border px-1 py-px text-[0.75rem] font-medium", feedTagClass(priceFeed.kind))}>
                            {priceFeed.tag}
                          </span>
                          <span className="truncate">{priceFeed.text}</span>
                        </div>
                        <span className="shrink-0 text-[0.75rem]">{relativeTime(priceFeed.occurred_at)}</span>
                      </>
                    ) : (
                      <>
                        <span className="truncate">
                          {ch.last_balance != null ? `当前余额 ${money(ch.last_balance)}` : "余额待采样"}
                        </span>
                        <span className="shrink-0 font-mono tabular-nums">{ch.requests} 次样本</span>
                      </>
                    )}
                  </div>
                </CardContent>
              </Card>
            )
          })}
        </div>

        <div className="ops-surface flex flex-col gap-2 rounded-xl border px-3 py-2 sm:flex-row sm:items-center sm:justify-between">
          <div className="text-xs text-muted-foreground">
            {pageSizeAll
              ? `显示全部 ${totalFiltered} 个渠道`
              : `显示 ${rangeStart}-${rangeEnd} / 共 ${totalFiltered} 个渠道`}
          </div>
          <div className="flex flex-wrap items-center gap-2 sm:justify-end">
            <div className="flex items-center gap-1.5 text-xs text-muted-foreground">
              <span>每页</span>
              <Select
                value={String(pageSize)}
                onValueChange={(val) => {
                  const next: PricingPageSize = val === "all" ? "all" : (Number(val) as PricingPageSize)
                  setPageSize(next)
                  setPage(1)
                }}
              >
                <SelectTrigger aria-label="每页核验渠道数" size="sm" className="h-8 w-20 text-xs">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent align="end">
                  {PRICING_PAGE_SIZE_OPTIONS.map((opt) => (
                    <SelectItem key={opt} value={String(opt)}>
                      {opt === "all" ? "全部" : `${opt} 个`}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </div>
            <div className="flex flex-wrap items-center gap-1.5">
              <Button
                type="button"
                variant="outline"
                size="sm"
                className="h-8 px-2 text-xs"
                disabled={pageSizeAll || currentPage <= 1}
                onClick={() => setPage(1)}
              >
                <ChevronsLeft className="size-3.5" />
                <span className="hidden sm:inline">首页</span>
              </Button>
              <Button
                type="button"
                variant="outline"
                size="sm"
                className="h-8 px-2 text-xs"
                disabled={pageSizeAll || currentPage <= 1}
                onClick={() => setPage((prev) => Math.max(1, prev - 1))}
              >
                上一页
              </Button>
              {pageSizeAll ? (
                <span className="min-w-12 text-center text-xs text-muted-foreground">全部</span>
              ) : (
                pagerNumbers.map((pageNum) => (
                  <Button
                    key={pageNum}
                    type="button"
                    variant={pageNum === currentPage ? "default" : "outline"}
                    size="sm"
                    className="h-8 min-w-8 px-2 text-xs"
                    onClick={() => setPage(pageNum)}
                  >
                    {pageNum}
                  </Button>
                ))
              )}
              <Button
                type="button"
                variant="outline"
                size="sm"
                className="h-8 px-2 text-xs"
                disabled={pageSizeAll || currentPage >= totalPages}
                onClick={() => setPage((prev) => Math.min(totalPages, prev + 1))}
              >
                下一页
              </Button>
              <Button
                type="button"
                variant="outline"
                size="sm"
                className="h-8 px-2 text-xs"
                disabled={pageSizeAll || currentPage >= totalPages}
                onClick={() => setPage(totalPages)}
              >
                <span className="hidden sm:inline">末页</span>
                <ChevronsRight className="size-3.5" />
              </Button>
            </div>
          </div>
        </div>
        </div>
      )}

      {/* 单上游各分组近 50 次抽样核验明细 & 单刀汇率快改弹窗 */}
      <Dialog open={detailChannel !== null} onOpenChange={(open) => !open && setDetailChannelId(null)}>
        <DialogContent className="grid-cols-1 max-h-[88vh] w-[calc(100vw-2rem)] overflow-x-hidden overflow-y-auto sm:max-w-3xl">
          {detailChannel ? (
            <>
              <DialogHeader className="min-w-0 pr-8">
                <div className="flex min-w-0 flex-wrap items-start justify-between gap-2">
                  <div>
                    <DialogTitle className="flex items-center gap-2">
                      <span>{detailChannel.channel_name}</span>
                      <Badge variant="outline" className={cn("text-[0.75rem]", statusMeta(detailChannel.health_status).badge)}>
                        {statusMeta(detailChannel.health_status).label}
                      </Badge>
                    </DialogTitle>
                    <DialogDescription className="mt-0.5 font-mono text-xs">
                      {detailChannel.site_host || detailChannel.channel_type} · 有效汇率 ¥{decimal(detailChannel.effective_quota_cny_rate, 2)}/刀 · 每组最新倍率近 {sampleLimit} 次抽样
                    </DialogDescription>
                  </div>
                  <div className="flex items-center gap-2">
                    {(() => {
                      const safeRechargeURL = safeExternalURL(detailChannel.external_recharge_url)
                      return safeRechargeURL ? (
                        <Button variant="outline" size="sm" asChild className="h-8 gap-1 text-xs">
                          <a href={safeRechargeURL} target="_blank" rel="noopener noreferrer">
                            <ExternalLink className="size-3.5" />
                            外部充值
                          </a>
                        </Button>
                      ) : null
                    })()}
                    {channelsMap.has(detailChannel.channel_id) ? (
                      <Button
                        variant="outline"
                        size="sm"
                        className="h-8 gap-1 text-xs"
                        onClick={() => {
                          const target = channelsMap.get(detailChannel.channel_id) ?? null
                          setDetailChannelId(null)
                          setEditingChannel(target)
                        }}
                      >
                        <Pencil className="size-3.5" />
                        编辑渠道
                      </Button>
                    ) : null}
                  </div>
                </div>
              </DialogHeader>

              <div className="min-w-0 space-y-4">
                <div className="grid grid-cols-2 gap-2.5 sm:grid-cols-4">
                  <div className="rounded-lg border border-border/70 bg-muted/25 p-2.5">
                    <p className="text-[0.75rem] text-muted-foreground">加权标称倍率</p>
                    <p className="mt-0.5 font-mono text-sm font-semibold tabular-nums">
                      {detailChannel.nominal_upstream_ratio != null ? `×${formatRatio(detailChannel.nominal_upstream_ratio)}` : "—"}
                    </p>
                  </div>
                  <div className="rounded-lg border border-border/70 bg-muted/25 p-2.5">
                    <p className="text-[0.75rem] text-muted-foreground">近50次实测倍率</p>
                    <p className="mt-0.5 font-mono text-sm font-semibold tabular-nums">
                      {detailChannel.real_upstream_ratio != null ? `×${formatRatio(detailChannel.real_upstream_ratio)}` : "—"}
                    </p>
                    {detailChannel.ratio_drift_pct != null ? (
                      <p className="font-mono text-[0.75rem] text-muted-foreground">偏差 {formatDriftPct(detailChannel.ratio_drift_pct)}</p>
                    ) : null}
                  </div>
                  <div className="rounded-lg border border-border/70 bg-muted/25 p-2.5">
                    <p className="text-[0.75rem] text-muted-foreground">折合官价</p>
                    <p className="mt-0.5 font-mono text-sm font-semibold text-emerald-600 dark:text-emerald-400">
                      {officialDiscountLabel(detailChannel.official_discount_ratio)}
                    </p>
                  </div>
                  <div className="rounded-lg border border-border/70 bg-muted/25 p-2.5">
                    <p className="text-[0.75rem] text-muted-foreground">样本毛利率</p>
                    <p
                      className={cn(
                        "mt-0.5 font-mono text-sm font-semibold tabular-nums",
                        detailChannel.profit_cny >= 0 ? "text-success" : "text-danger",
                      )}
                    >
                      {detailChannel.profit_rate != null ? percentText(detailChannel.profit_rate) : cnyMoney(detailChannel.profit_cny)}
                    </p>
                    <p className="font-mono text-[0.75rem] text-muted-foreground">
                      样本净利 {cnyMoney(detailChannel.profit_cny)}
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
                  <p className="font-mono text-[0.75rem] text-muted-foreground">
                    采购折扣 ×{decimal(detailChannel.discount_rate, 3)}
                  </p>
                </div>

                {/* 精简分组抽样核验明细（去掉全量金额与流量占比） */}
                <div className="overflow-x-auto rounded-lg border border-border/70">
                  <Table>
                    <TableHeader>
                      <TableRow>
                        <TableHead>上游分组</TableHead>
                        <TableHead className="text-right">近50次样本</TableHead>
                        <TableHead className="text-right">标称倍率</TableHead>
                        <TableHead className="text-right">实测倍率</TableHead>
                        <TableHead className="text-right">实测偏差</TableHead>
                        <TableHead className="text-right">折合官价</TableHead>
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
                        detailChannel.groups.map((g) => {
                          const isPerUnit = g.billing_kind === "per_unit"
                          const driftVal = g.ratio_drift_pct
                          const driftCls =
                            driftVal == null
                              ? "text-muted-foreground"
                              : driftVal > 38
                                ? "text-danger font-semibold"
                                : driftVal > 25
                                  ? "text-warning font-medium"
                                  : "text-success"
                          const nominalText = isPerUnit
                            ? g.upstream_ratio > 0
                              ? g.upstream_ratio >= 0.5
                                ? `按次 · ×${formatRatio(g.upstream_ratio)}`
                                : `$${formatRatio(g.upstream_ratio)}/次`
                              : "按次"
                            : `×${formatRatio(g.upstream_ratio)}`
                          const actualText = isPerUnit
                            ? g.avg_unit_cost != null
                              ? `$${formatRatio(g.avg_unit_cost)}/次`
                              : "—"
                            : g.real_upstream_ratio != null
                              ? `×${formatRatio(g.real_upstream_ratio)}`
                              : "—"
                          return (
                            <TableRow key={`${detailChannel.channel_id}-${g.group_name}-${g.upstream_ratio}`}>
                              <TableCell className="font-medium">
                                <span className="block max-w-52 truncate" title={g.group_name}>
                                  {g.group_name}
                                </span>
                              </TableCell>
                              <TableCell className="text-right font-mono tabular-nums text-muted-foreground">
                                {g.requests > 0 ? `${g.requests} 次` : "—"}
                              </TableCell>
                              <TableCell className="text-right font-mono tabular-nums">{nominalText}</TableCell>
                              <TableCell className="text-right font-mono tabular-nums">{actualText}</TableCell>
                              <TableCell className={cn("text-right font-mono tabular-nums", driftCls)}>
                                {isPerUnit ? <span className="text-xs text-muted-foreground">按次/分辨率</span> : formatDriftPct(driftVal)}
                              </TableCell>
                              <TableCell className="text-right font-mono tabular-nums text-emerald-600 dark:text-emerald-400">
                                {officialDiscountLabel(g.official_discount_ratio)}
                              </TableCell>
                            </TableRow>
                          )
                        })
                      )}
                    </TableBody>
                  </Table>
                </div>
              </div>
            </>
          ) : null}
        </DialogContent>
      </Dialog>

      {editingChannel !== null ? (
        <Suspense fallback={null}>
          <ChannelFormDialog
            open
            onOpenChange={(open) => {
              if (!open) setEditingChannel(null)
            }}
            channel={editingChannel}
          />
        </Suspense>
      ) : null}
    </div>
  )
}

export default RealModelPricingPage
