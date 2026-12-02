import { useEffect, useMemo, useState } from "react"
import { Link } from "react-router-dom"
import {
  AlertTriangle,
  ArrowLeft,
  Calculator,
  Check,
  Coins,
  Pencil,
  RefreshCw,
  RotateCcw,
  Save,
  Search,
  Sparkles,
  TrendingUp,
} from "lucide-react"
import { toast } from "sonner"
import { ChannelFormDialog } from "@/components/monitor/channel-form-dialog"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card"
import { DateRangePickerPopover, shanghaiToday } from "@/components/ui/date-picker"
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
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs"
import { apiFetch } from "@/lib/api"
import type {
  Channel,
  OHLaoRealChannelPricingSummary,
  OHLaoRealModelPricingRow,
  SystemConfigResponse,
} from "@/lib/api-types"
import {
  channelTypeLabel,
  cnyMoney,
  decimal,
  formatRatio,
  officialDiscountLabel,
} from "@/lib/format"
import { percentText } from "@/features/ledger/accounting-range"
import { useChannels, useOHLaoRealModelPricing } from "@/lib/queries"
import { useTriggerRefresh } from "@/lib/refresh-context"
import { cn } from "@/lib/utils"

type RangeOptionId = "today" | "yesterday" | "7d" | "30d" | "custom"
type ModelSortId = "blended_asc" | "cost_desc" | "requests_desc" | "drift_desc"

const RANGE_OPTIONS: Array<{ id: RangeOptionId; label: string }> = [
  { id: "today", label: "今日实时" },
  { id: "yesterday", label: "昨日" },
  { id: "7d", label: "近 7 天" },
  { id: "30d", label: "近 30 天" },
  { id: "custom", label: "自定义" },
]

function formatCompactTokens(tokens: number): string {
  if (!Number.isFinite(tokens) || tokens <= 0) return "0"
  if (tokens >= 1_000_000_000) return `${(tokens / 1_000_000_000).toFixed(2)}B`
  if (tokens >= 1_000_000) return `${(tokens / 1_000_000).toFixed(2)}M`
  if (tokens >= 1_000) return `${(tokens / 1_000).toFixed(1)}K`
  return String(Math.round(tokens))
}

function formatRatioDrift(driftPct: number | null | undefined): string {
  if (driftPct == null || !Number.isFinite(driftPct)) return "—"
  const sign = driftPct > 0 ? "+" : ""
  return `${sign}${driftPct.toFixed(1)}%`
}

function formatUSDPer1M(value: number | null | undefined): string {
  if (value == null || !Number.isFinite(value)) return "—"
  return `$${decimal(value, value >= 10 ? 2 : 3)}`
}

export function RealModelPricingPage() {
  const refresh = useTriggerRefresh()
  const { data: channelsList } = useChannels()

  const [rangeId, setRangeId] = useState<RangeOptionId>("today")
  const [customStart, setCustomStart] = useState(() => shanghaiToday(-6))
  const [customEnd, setCustomEnd] = useState(() => shanghaiToday(0))

  // 汇率输入框与试算预览状态
  const [draftDefaultRate, setDraftDefaultRate] = useState("1")
  const [draftLocalRate, setDraftLocalRate] = useState("1")
  const [draftOfficialRate, setDraftOfficialRate] = useState("7.25")
  const [previewRates, setPreviewRates] = useState<{
    defaultQuotaCNY?: number
    localQuotaCNY?: number
    officialUSDCNY?: number
  } | undefined>(undefined)
  const [savingGlobalRates, setSavingGlobalRates] = useState(false)

  // 筛选与视图状态
  const [activeTab, setActiveTab] = useState<"models" | "channels">("models")
  const [searchTerm, setSearchTerm] = useState("")
  const [onlyRealCapture, setOnlyRealCapture] = useState(false)
  const [modelSort, setModelSort] = useState<ModelSortId>("cost_desc")

  // 单渠道汇率行内快改状态
  const [channelRateDrafts, setChannelRateDrafts] = useState<Record<number, string>>({})
  const [savingChannelId, setSavingChannelId] = useState<number | null>(null)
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

  // 当后端返回当前生效汇率且未开启试算预览时，同步顶部输入框默认值
  useEffect(() => {
    if (!snapshot?.exchange_rates || previewRates) return
    setDraftDefaultRate(String(snapshot.exchange_rates.default_quota_cny_rate ?? 1))
    setDraftLocalRate(String(snapshot.exchange_rates.local_quota_cny_rate ?? 1))
    setDraftOfficialRate(String(snapshot.exchange_rates.official_usd_cny_rate ?? 7.25))
  }, [snapshot?.exchange_rates, previewRates])

  // 当渠道列表更新时初始化行内草稿值
  useEffect(() => {
    if (!snapshot?.channels) return
    setChannelRateDrafts((prev) => {
      const next: Record<number, string> = {}
      for (const ch of snapshot.channels) {
        if (prev[ch.channel_id] !== undefined && savingChannelId === ch.channel_id) {
          next[ch.channel_id] = prev[ch.channel_id]
        } else {
          next[ch.channel_id] = ch.quota_cny_rate_custom != null ? String(ch.quota_cny_rate_custom) : ""
        }
      }
      return next
    })
  }, [snapshot?.channels, savingChannelId])

  const channelsMap = useMemo(() => {
    const map = new Map<number, Channel>()
    for (const ch of channelsList ?? []) {
      map.set(ch.id, ch)
    }
    return map
  }, [channelsList])

  function validateExchangeDrafts(): {
    defaultQuotaCNY: number
    localQuotaCNY: number
    officialUSDCNY: number
  } | null {
    const defaultVal = Number(draftDefaultRate.trim())
    const localVal = Number(draftLocalRate.trim())
    const officialVal = Number(draftOfficialRate.trim())

    if (!Number.isFinite(defaultVal) || defaultVal < 0.001 || defaultVal > 100) {
      toast.error("上游默认 1 刀人民币汇率必须在 0.001 ~ 100 之间")
      return null
    }
    if (!Number.isFinite(localVal) || localVal < 0.001 || localVal > 100) {
      toast.error("我方售卖 1 刀人民币汇率必须在 0.001 ~ 100 之间")
      return null
    }
    if (!Number.isFinite(officialVal) || officialVal < 1 || officialVal > 50) {
      toast.error("官方美金参考汇率必须在 1 ~ 50 RMB 之间")
      return null
    }
    return {
      defaultQuotaCNY: defaultVal,
      localQuotaCNY: localVal,
      officialUSDCNY: officialVal,
    }
  }

  function handleApplyPreview() {
    const parsed = validateExchangeDrafts()
    if (!parsed) return
    setPreviewRates(parsed)
    toast.success("已切换至试算预览模式，表格按新汇率即时重算")
  }

  function handleResetPreview() {
    setPreviewRates(undefined)
    if (snapshot?.exchange_rates && !snapshot.exchange_rates.using_custom_preview) {
      setDraftDefaultRate(String(snapshot.exchange_rates.default_quota_cny_rate ?? 1))
      setDraftLocalRate(String(snapshot.exchange_rates.local_quota_cny_rate ?? 1))
      setDraftOfficialRate(String(snapshot.exchange_rates.official_usd_cny_rate ?? 7.25))
    }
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
      toast.success("全局汇率基准已保存并立即生效")
      await pricingQuery.forceRefetch()
      refresh()
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "保存全局汇率失败")
    } finally {
      setSavingGlobalRates(false)
    }
  }

  async function handleSaveChannelQuotaRate(channelSummary: OHLaoRealChannelPricingSummary) {
    const raw = (channelRateDrafts[channelSummary.channel_id] ?? "").trim()
    let payloadRate = 0
    if (raw !== "") {
      const parsed = Number(raw)
      if (!Number.isFinite(parsed) || parsed < 0.001 || parsed > 100) {
        toast.error("单渠道 1 刀人民币汇率必须在 0.001 ~ 100 之间（留空恢复默认）")
        return
      }
      payloadRate = parsed
    }

    setSavingChannelId(channelSummary.channel_id)
    try {
      await apiFetch(`/channels/${channelSummary.channel_id}`, {
        method: "PUT",
        body: JSON.stringify({ quota_cny_rate: payloadRate }),
      })
      toast.success(
        payloadRate > 0
          ? `已将「${channelSummary.channel_name}」设为 1 刀 = ¥${payloadRate}`
          : `「${channelSummary.channel_name}」已恢复跟随全局默认汇率`,
      )
      await pricingQuery.forceRefetch()
      refresh()
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "更新渠道汇率失败")
    } finally {
      setSavingChannelId(null)
    }
  }

  async function handleForceSync() {
    try {
      await pricingQuery.forceRefetch()
      refresh()
      toast.success("已同步最新上游实测消费并完成重算")
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "同步上游真实消费失败")
    }
  }

  const filteredModels = useMemo(() => {
    const keyword = searchTerm.trim().toLowerCase()
    const rows = (snapshot?.models ?? []).filter((row) => {
      if (onlyRealCapture && row.pricing_source !== "real_capture") return false
      if (!keyword) return true
      return (
        row.model_name.toLowerCase().includes(keyword) ||
        row.channel_name.toLowerCase().includes(keyword)
      )
    })

    const sorted = [...rows]
    sorted.sort((a: OHLaoRealModelPricingRow, b: OHLaoRealModelPricingRow) => {
      switch (modelSort) {
        case "blended_asc": {
          const av = a.blended_cny_per_1m ?? Number.POSITIVE_INFINITY
          const bv = b.blended_cny_per_1m ?? Number.POSITIVE_INFINITY
          return av - bv
        }
        case "requests_desc":
          return b.requests - a.requests
        case "drift_desc":
          return Math.abs(b.ratio_drift_pct ?? 0) - Math.abs(a.ratio_drift_pct ?? 0)
        case "cost_desc":
        default:
          return b.real_cost_cny - a.real_cost_cny
      }
    })
    return sorted
  }, [snapshot?.models, searchTerm, onlyRealCapture, modelSort])

  const filteredChannels = useMemo(() => {
    const keyword = searchTerm.trim().toLowerCase()
    return (snapshot?.channels ?? []).filter((ch) => {
      if (onlyRealCapture && ch.pricing_source !== "real_capture") return false
      if (!keyword) return true
      return ch.channel_name.toLowerCase().includes(keyword)
    })
  }, [snapshot?.channels, searchTerm, onlyRealCapture])

  const summary = snapshot?.summary
  const exchangeRates = snapshot?.exchange_rates
  const isPreviewActive = Boolean(previewRates) || Boolean(exchangeRates?.using_custom_preview)

  return (
    <div className="space-y-4">
      {/* 顶部标题与时间窗口工具栏 */}
      <div className="ops-surface flex flex-col gap-3 rounded-lg border p-3.5 lg:flex-row lg:items-center lg:justify-between">
        <div className="space-y-1">
          <div className="flex flex-wrap items-center gap-2">
            <h1 className="text-base font-semibold tracking-tight text-foreground">
              真实模型价格与中转成本比价
            </h1>
            <Badge variant="outline" className="font-mono text-[11px]">
              {`默认 1 刀 = ¥${decimal(exchangeRates?.default_quota_cny_rate ?? 1, 2)} RMB`}
            </Badge>
            {isPreviewActive ? (
              <Badge className="bg-amber-500/15 text-amber-700 hover:bg-amber-500/20 dark:text-amber-300">
                试算预览模式
              </Badge>
            ) : null}
          </div>
          <p className="text-xs text-muted-foreground">
            结合上游真实消费抓取与 Sub2API 调用明细，按「1 刀 = ¥X RMB × 折扣」反推实付单价、官价几折与掺水偏差。
          </p>
        </div>

        <div className="flex flex-wrap items-center gap-2">
          <Button variant="outline" size="sm" asChild className="h-8 gap-1.5 text-xs">
            <Link to="/rates">
              <ArrowLeft className="size-3.5" />
              倍率守护
            </Link>
          </Button>

          <div className="inline-flex flex-wrap items-center rounded-md border bg-background p-0.5">
            {RANGE_OPTIONS.map((opt) => (
              <button
                key={opt.id}
                type="button"
                onClick={() => setRangeId(opt.id)}
                className={cn(
                  "rounded px-2.5 py-1 text-xs font-medium transition-colors",
                  rangeId === opt.id
                    ? "bg-primary text-primary-foreground"
                    : "text-muted-foreground hover:text-foreground",
                )}
              >
                {opt.label}
              </button>
            ))}
          </div>

          {rangeId === "custom" ? (
            <DateRangePickerPopover
              ariaLabel="真实模型价格统计日期范围"
              start={customStart}
              end={customEnd}
              maxDate={shanghaiToday(0)}
              onChange={(nextStart, nextEnd) => {
                setCustomStart(nextStart)
                setCustomEnd(nextEnd)
              }}
            />
          ) : null}

          <Button
            size="sm"
            variant="default"
            className="h-8 gap-1.5 text-xs"
            disabled={pricingQuery.fetching}
            onClick={() => void handleForceSync()}
          >
            <RefreshCw className={cn("size-3.5", pricingQuery.fetching && "animate-spin")} />
            同步上游真实消费并重算
          </Button>
        </div>
      </div>

      {/* 全局汇率快捷设置条 */}
      <Card>
        <CardContent className="flex flex-col gap-3 pt-0 lg:flex-row lg:items-end lg:justify-between">
          <div className="grid flex-1 gap-3 sm:grid-cols-3">
            <div className="space-y-1.5">
              <Label htmlFor="pricing-default-quota-cny" className="text-xs font-medium">
                上游默认 1 刀 = ¥ (RMB)
              </Label>
              <Input
                id="pricing-default-quota-cny"
                type="number"
                step="0.01"
                min="0.001"
                max="100"
                value={draftDefaultRate}
                onChange={(e) => setDraftDefaultRate(e.target.value)}
                className="h-8 font-mono text-xs"
              />
            </div>

            <div className="space-y-1.5">
              <Label htmlFor="pricing-local-quota-cny" className="text-xs font-medium">
                我方售卖 1 刀 = ¥ (RMB)
              </Label>
              <Input
                id="pricing-local-quota-cny"
                type="number"
                step="0.01"
                min="0.001"
                max="100"
                value={draftLocalRate}
                onChange={(e) => setDraftLocalRate(e.target.value)}
                className="h-8 font-mono text-xs"
              />
            </div>

            <div className="space-y-1.5">
              <Label htmlFor="pricing-official-usd-cny" className="text-xs font-medium">
                官方美金 $1 = ¥ (RMB)
              </Label>
              <Input
                id="pricing-official-usd-cny"
                type="number"
                step="0.01"
                min="1"
                max="50"
                value={draftOfficialRate}
                onChange={(e) => setDraftOfficialRate(e.target.value)}
                className="h-8 font-mono text-xs"
              />
            </div>
          </div>

          <div className="flex flex-wrap items-center gap-2">
            <Button
              type="button"
              variant="outline"
              size="sm"
              className="h-8 gap-1.5 text-xs"
              onClick={handleApplyPreview}
            >
              <Calculator className="size-3.5" />
              试算预览
            </Button>
            {isPreviewActive ? (
              <Button
                type="button"
                variant="ghost"
                size="sm"
                className="h-8 gap-1.5 text-xs text-muted-foreground"
                onClick={handleResetPreview}
              >
                <RotateCcw className="size-3.5" />
                恢复默认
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
              {savingGlobalRates ? "保存中..." : "保存为全局默认"}
            </Button>
          </div>
        </CardContent>
      </Card>

      {/* 状态提示条（主库离线或请求报错时提醒但不阻塞纯上游预估） */}
      {pricingQuery.error ? (
        <div className="rounded-lg border border-destructive/40 bg-destructive/10 px-3.5 py-2.5 text-xs text-destructive">
          加载真实模型价格快照失败：{pricingQuery.error}
        </div>
      ) : null}
      {snapshot && !snapshot.sub2api_connected ? (
        <div className="flex items-center gap-2 rounded-lg border border-amber-500/35 bg-amber-500/10 px-3.5 py-2 text-xs text-amber-800 dark:text-amber-300">
          <AlertTriangle className="size-4 shrink-0" />
          <span>
            当前未连接主站 Sub2API 数据库（{snapshot.sub2api_error || "纯上游监控模式"}），下表按上游渠道折扣与参考汇率自动展示「标称预估」单价。
          </span>
        </div>
      ) : null}

      {/* 4 张核心 KPI 卡 */}
      <div className="grid gap-3 sm:grid-cols-2 xl:grid-cols-4">
        <Card>
          <CardHeader className="pb-1">
            <CardDescription className="flex items-center justify-between text-xs">
              <span>真实上游总成本 (RMB)</span>
              <Coins className="size-3.5 text-muted-foreground" />
            </CardDescription>
            <CardTitle className="font-mono text-xl tabular-nums">
              {cnyMoney(summary?.total_real_cost_cny, { precise: true })}
            </CardTitle>
          </CardHeader>
          <CardContent className="pt-0 text-xs text-muted-foreground">
            {summary && summary.total_captured_upstream_quota > 0 ? (
              <span>
                捕获上游扣费 ${decimal(summary.total_captured_upstream_quota, 2)} · 官方等值 $
                {decimal(summary.total_official_cost_usd, 2)}
              </span>
            ) : (
              <span>当前时间窗暂无上游实测扣费，以下优先展示标称折算</span>
            )}
          </CardContent>
        </Card>

        <Card>
          <CardHeader className="pb-1">
            <CardDescription className="flex items-center justify-between text-xs">
              <span>全场实测折合官价</span>
              <Sparkles className="size-3.5 text-muted-foreground" />
            </CardDescription>
            <CardTitle className="font-mono text-xl tabular-nums">
              {officialDiscountLabel(summary?.avg_official_discount_ratio)}
            </CardTitle>
          </CardHeader>
          <CardContent className="pt-0 text-xs text-muted-foreground">
            {summary?.avg_cny_per_official_usd != null ? (
              <span>相当于官方每 $1 实付 ¥{decimal(summary.avg_cny_per_official_usd, 2)} RMB</span>
            ) : (
              <span>需命中含实测流量的主流模型后自动计算综合折扣</span>
            )}
          </CardContent>
        </Card>

        <Card>
          <CardHeader className="pb-1">
            <CardDescription className="flex items-center justify-between text-xs">
              <span>我方实收与真实 RMB 毛利</span>
              <TrendingUp className="size-3.5 text-muted-foreground" />
            </CardDescription>
            <CardTitle
              className={cn(
                "font-mono text-xl tabular-nums",
                (summary?.total_profit_cny ?? 0) > 0
                  ? "text-emerald-600 dark:text-emerald-400"
                  : (summary?.total_profit_cny ?? 0) < 0
                    ? "text-destructive"
                    : "",
              )}
            >
              {cnyMoney(summary?.total_profit_cny, { precise: true })}
            </CardTitle>
          </CardHeader>
          <CardContent className="pt-0 text-xs text-muted-foreground">
            <span>
              客户实收 {cnyMoney(summary?.total_customer_billed_cny, { precise: true })}
              {summary?.profit_rate != null ? ` · 毛利率 ${percentText(summary.profit_rate)}` : ""}
            </span>
          </CardContent>
        </Card>

        <Card>
          <CardHeader className="pb-1">
            <CardDescription className="flex items-center justify-between text-xs">
              <span>倍率掺水预警渠道</span>
              <AlertTriangle
                className={cn(
                  "size-3.5",
                  (summary?.drift_alert_channels ?? 0) > 0
                    ? "text-destructive"
                    : "text-muted-foreground",
                )}
              />
            </CardDescription>
            <CardTitle
              className={cn(
                "font-mono text-xl tabular-nums",
                (summary?.drift_alert_channels ?? 0) > 0 ? "text-destructive" : "",
              )}
            >
              {summary?.drift_alert_channels ?? 0} 家
            </CardTitle>
          </CardHeader>
          <CardContent className="pt-0 text-xs text-muted-foreground">
            <span>
              实测 {summary?.real_capture_channels ?? 0} 家 / 预估{" "}
              {summary?.nominal_fallback_channels ?? 0} 家（偏差超 +15% 告警）
            </span>
          </CardContent>
        </Card>
      </div>

      {/* 双视图切换与筛选工具栏 */}
      <Tabs value={activeTab} onValueChange={(v) => setActiveTab(v as "models" | "channels")}>
        <div className="ops-surface flex flex-col gap-3 rounded-lg border p-3 sm:flex-row sm:items-center sm:justify-between">
          <TabsList>
            <TabsTrigger value="models">
              模型真实价格比价 ({filteredModels.length})
            </TabsTrigger>
            <TabsTrigger value="channels">
              渠道 1 刀汇率与实测核验 ({filteredChannels.length})
            </TabsTrigger>
          </TabsList>

          <div className="flex flex-wrap items-center gap-3">
            <div className="relative w-56">
              <Search className="pointer-events-none absolute top-2 left-2.5 size-3.5 text-muted-foreground" />
              <Input
                value={searchTerm}
                onChange={(e) => setSearchTerm(e.target.value)}
                placeholder="筛选模型或渠道名..."
                className="h-8 pl-8 text-xs"
              />
            </div>

            <div className="flex items-center gap-2">
              <Switch
                id="only-real-capture"
                checked={onlyRealCapture}
                onCheckedChange={setOnlyRealCapture}
              />
              <Label htmlFor="only-real-capture" className="cursor-pointer text-xs">
                仅看实测抓取
              </Label>
            </div>

            {activeTab === "models" ? (
              <Select value={modelSort} onValueChange={(v) => setModelSort(v as ModelSortId)}>
                <SelectTrigger className="h-8 w-44 text-xs">
                  <SelectValue placeholder="排序方式" />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="cost_desc">按真实成本降序</SelectItem>
                  <SelectItem value="blended_asc">按综合单价升序</SelectItem>
                  <SelectItem value="requests_desc">按请求次数降序</SelectItem>
                  <SelectItem value="drift_desc">按掺水偏差降序</SelectItem>
                </SelectContent>
              </Select>
            ) : null}
          </div>
        </div>

        {/* 视图 A：模型真实价格横向比价表 */}
        <TabsContent value="models" className="mt-3">
          <Card>
            <CardContent className="p-0">
              {pricingQuery.loading && !snapshot ? (
                <div className="p-8 text-center text-xs text-muted-foreground">
                  正在汇总上游消费抓取与模型真实单价...
                </div>
              ) : filteredModels.length === 0 ? (
                <div className="p-8 text-center text-xs text-muted-foreground">
                  暂无符合条件的模型价格记录。可取消「仅看实测抓取」或先添加上游渠道并同步消费。
                </div>
              ) : (
                <div className="overflow-x-auto">
                  <Table>
                    <TableHeader>
                      <TableRow>
                        <TableHead>模型 / 来源</TableHead>
                        <TableHead>渠道 (有效 ¥/刀)</TableHead>
                        <TableHead className="text-right">官价 ($ / 1M)</TableHead>
                        <TableHead className="text-right">实付 Input (¥/1M)</TableHead>
                        <TableHead className="text-right">实付 Output (¥/1M)</TableHead>
                        <TableHead className="text-right">实付综合 / 官价折扣</TableHead>
                        <TableHead className="text-right">实测倍率 vs 标称</TableHead>
                        <TableHead className="text-right">用量 / 成本 / RMB 毛利</TableHead>
                      </TableRow>
                    </TableHeader>
                    <TableBody>
                      {filteredModels.map((row) => {
                        const rowId = `${row.channel_id}-${row.model_name}`
                        const isReal = row.pricing_source === "real_capture"
                        const driftWarn = isReal && (row.ratio_drift_pct ?? 0) > 15
                        const linkedChannel = channelsMap.get(row.channel_id)

                        return (
                          <TableRow key={rowId}>
                            <TableCell className="min-w-[200px]">
                              <div className="flex flex-col gap-1">
                                <span className="font-mono text-xs font-medium text-foreground">
                                  {row.model_name}
                                </span>
                                <div className="flex items-center gap-1.5">
                                  <Badge
                                    variant={isReal ? "default" : "secondary"}
                                    className={cn(
                                      "h-4 px-1.5 text-[10px]",
                                      isReal
                                        ? "bg-emerald-500/15 text-emerald-700 hover:bg-emerald-500/20 dark:text-emerald-300"
                                        : "bg-slate-500/15 text-slate-600 dark:text-slate-300",
                                    )}
                                  >
                                    {isReal ? "实测抓取" : "标称预估"}
                                  </Badge>
                                  <span className="text-[11px] text-muted-foreground">
                                    {channelTypeLabel(row.channel_type)}
                                  </span>
                                </div>
                              </div>
                            </TableCell>

                            <TableCell className="min-w-[140px]">
                              <div className="flex items-center gap-1.5">
                                <span className="text-xs font-medium">{row.channel_name}</span>
                                {linkedChannel ? (
                                  <button
                                    type="button"
                                    title="编辑该渠道配置"
                                    onClick={() => setEditingChannel(linkedChannel)}
                                    className="rounded p-1 text-muted-foreground transition-colors hover:bg-muted hover:text-foreground"
                                  >
                                    <Pencil className="size-3" />
                                  </button>
                                ) : null}
                              </div>
                              <div className="font-mono text-[11px] text-muted-foreground">
                                ¥{decimal(row.effective_quota_cny_rate, 3)} / 上游$1
                              </div>
                            </TableCell>

                            <TableCell className="text-right font-mono text-xs tabular-nums text-muted-foreground">
                              <div>In {formatUSDPer1M(row.official_input_usd_per_1m)}</div>
                              <div>Out {formatUSDPer1M(row.official_output_usd_per_1m)}</div>
                            </TableCell>

                            <TableCell className="text-right font-mono text-xs tabular-nums">
                              <div className="font-medium text-foreground">
                                {cnyMoney(row.real_input_cny_per_1m, { digits: 2 })}
                              </div>
                              <div className="text-[11px] text-muted-foreground">
                                折 {formatUSDPer1M(row.real_input_usd_per_1m)}
                              </div>
                            </TableCell>

                            <TableCell className="text-right font-mono text-xs tabular-nums">
                              <div className="font-medium text-foreground">
                                {cnyMoney(row.real_output_cny_per_1m, { digits: 2 })}
                              </div>
                              <div className="text-[11px] text-muted-foreground">
                                折 {formatUSDPer1M(row.real_output_usd_per_1m)}
                              </div>
                            </TableCell>

                            <TableCell className="text-right font-mono text-xs tabular-nums">
                              <div className="font-semibold text-foreground">
                                {cnyMoney(row.blended_cny_per_1m, { digits: 2 })} / 1M
                              </div>
                              <div className="text-[11px] text-emerald-600 dark:text-emerald-400">
                                {officialDiscountLabel(row.official_discount_ratio)}
                              </div>
                            </TableCell>

                            <TableCell className="text-right font-mono text-xs tabular-nums">
                              <div>
                                {row.real_upstream_ratio != null
                                  ? formatRatio(row.real_upstream_ratio)
                                  : "—"}{" "}
                                / {formatRatio(row.nominal_upstream_ratio)}
                              </div>
                              <div
                                className={cn(
                                  "text-[11px]",
                                  driftWarn
                                    ? "font-semibold text-destructive"
                                    : "text-muted-foreground",
                                )}
                              >
                                偏差 {formatRatioDrift(row.ratio_drift_pct)}
                                {driftWarn ? " ⚠" : ""}
                              </div>
                            </TableCell>

                            <TableCell className="min-w-[160px] text-right font-mono text-xs tabular-nums">
                              <div className="text-muted-foreground">
                                {row.requests} 次 · {formatCompactTokens(row.total_tokens)} tok
                              </div>
                              <div>
                                成本 {cnyMoney(row.real_cost_cny, { precise: true })} · 毛利{" "}
                                <span
                                  className={cn(
                                    row.profit_cny > 0
                                      ? "text-emerald-600 dark:text-emerald-400"
                                      : row.profit_cny < 0
                                        ? "text-destructive"
                                        : "",
                                  )}
                                >
                                  {cnyMoney(row.profit_cny, { precise: true })}
                                </span>
                              </div>
                            </TableCell>
                          </TableRow>
                        )
                      })}
                    </TableBody>
                  </Table>
                </div>
              )}
            </CardContent>
          </Card>
        </TabsContent>

        {/* 视图 B：各渠道 1 刀汇率行内快改与实测核验表 */}
        <TabsContent value="channels" className="mt-3">
          <Card>
            <CardContent className="p-0">
              {filteredChannels.length === 0 ? (
                <div className="p-8 text-center text-xs text-muted-foreground">
                  暂无匹配的上游渠道。
                </div>
              ) : (
                <div className="overflow-x-auto">
                  <Table>
                    <TableHeader>
                      <TableRow>
                        <TableHead>上游渠道</TableHead>
                        <TableHead>状态 / 抓数来源</TableHead>
                        <TableHead>1 刀人民币基准 (¥/刀)</TableHead>
                        <TableHead className="text-right">充值折扣 / 综合成本系数</TableHead>
                        <TableHead className="text-right">等效官价 ($1=¥ / 折数)</TableHead>
                        <TableHead className="text-right">实测倍率 vs 标称</TableHead>
                        <TableHead className="text-right">实付成本 / 客户实收 / 毛利</TableHead>
                      </TableRow>
                    </TableHeader>
                    <TableBody>
                      {filteredChannels.map((ch) => {
                        const isReal = ch.pricing_source === "real_capture"
                        const driftWarn = isReal && (ch.ratio_drift_pct ?? 0) > 15
                        const draftVal = channelRateDrafts[ch.channel_id] ?? ""
                        const savedVal =
                          ch.quota_cny_rate_custom != null ? String(ch.quota_cny_rate_custom) : ""
                        const dirty = draftVal.trim() !== savedVal
                        const saving = savingChannelId === ch.channel_id

                        return (
                          <TableRow key={ch.channel_id}>
                            <TableCell className="min-w-[150px]">
                              <div className="font-medium text-xs text-foreground">
                                {ch.channel_name}
                              </div>
                              <div className="text-[11px] text-muted-foreground">
                                {channelTypeLabel(ch.channel_type)} · {ch.requests} 次请求 ·{" "}
                                {formatCompactTokens(ch.total_tokens)} tok
                              </div>
                            </TableCell>

                            <TableCell>
                              <div className="flex flex-col gap-1">
                                <Badge
                                  variant={isReal ? "default" : "secondary"}
                                  className={cn(
                                    "w-fit text-[10px]",
                                    isReal
                                      ? "bg-emerald-500/15 text-emerald-700 hover:bg-emerald-500/20 dark:text-emerald-300"
                                      : "bg-slate-500/15 text-slate-600 dark:text-slate-300",
                                  )}
                                >
                                  {isReal ? "实测抓取" : "标称预估"}
                                </Badge>
                                <span className="text-[11px] text-muted-foreground">
                                  {ch.cost_source || "未捕获记录"}
                                  {ch.coverage_incomplete ? "（部分不完整）" : ""}
                                </span>
                              </div>
                            </TableCell>

                            <TableCell className="min-w-[230px]">
                              <div className="flex items-center gap-1.5">
                                <Input
                                  type="number"
                                  step="0.01"
                                  min="0.001"
                                  max="100"
                                  placeholder={`默认 ${decimal(exchangeRates?.default_quota_cny_rate ?? 1, 2)}`}
                                  aria-label={`${ch.channel_name} 1 刀人民币汇率`}
                                  value={draftVal}
                                  onChange={(e) =>
                                    setChannelRateDrafts((prev) => ({
                                      ...prev,
                                      [ch.channel_id]: e.target.value,
                                    }))
                                  }
                                  className="h-7 w-28 font-mono text-xs"
                                />
                                <Button
                                  type="button"
                                  size="sm"
                                  variant={dirty ? "default" : "outline"}
                                  className="h-7 px-2 text-xs"
                                  disabled={saving || !dirty}
                                  onClick={() => void handleSaveChannelQuotaRate(ch)}
                                >
                                  <Check className="mr-1 size-3" />
                                  {saving ? "..." : "保存"}
                                </Button>
                              </div>
                            </TableCell>

                            <TableCell className="text-right font-mono text-xs tabular-nums">
                              <div>折扣 {decimal(ch.discount_rate, 2)}</div>
                              <div className="text-[11px] text-muted-foreground">
                                实付 ¥{decimal(ch.effective_quota_cny_rate, 3)} / 上游$1
                              </div>
                            </TableCell>

                            <TableCell className="text-right font-mono text-xs tabular-nums">
                              <div>
                                {ch.cny_per_official_usd != null
                                  ? `¥${decimal(ch.cny_per_official_usd, 2)}`
                                  : "—"}
                              </div>
                              <div className="text-[11px] text-emerald-600 dark:text-emerald-400">
                                {officialDiscountLabel(ch.official_discount_ratio)}
                              </div>
                            </TableCell>

                            <TableCell className="text-right font-mono text-xs tabular-nums">
                              <div>
                                {ch.real_upstream_ratio != null
                                  ? formatRatio(ch.real_upstream_ratio)
                                  : "—"}{" "}
                                / {formatRatio(ch.nominal_upstream_ratio)}
                              </div>
                              <div
                                className={cn(
                                  "text-[11px]",
                                  driftWarn
                                    ? "font-semibold text-destructive"
                                    : "text-muted-foreground",
                                )}
                              >
                                偏差 {formatRatioDrift(ch.ratio_drift_pct)}
                                {driftWarn ? " ⚠" : ""}
                              </div>
                            </TableCell>

                            <TableCell className="min-w-[175px] text-right font-mono text-xs tabular-nums">
                              <div>
                                成本 {cnyMoney(ch.real_cost_cny, { precise: true })} · 实收{" "}
                                {cnyMoney(ch.customer_billed_cny, { precise: true })}
                              </div>
                              <div
                                className={cn(
                                  "text-[11px]",
                                  ch.profit_cny > 0
                                    ? "text-emerald-600 dark:text-emerald-400"
                                    : ch.profit_cny < 0
                                      ? "text-destructive"
                                      : "text-muted-foreground",
                                )}
                              >
                                毛利 {cnyMoney(ch.profit_cny, { precise: true })}
                                {ch.profit_rate != null ? ` (${percentText(ch.profit_rate)})` : ""}
                              </div>
                            </TableCell>
                          </TableRow>
                        )
                      })}
                    </TableBody>
                  </Table>
                </div>
              )}
            </CardContent>
          </Card>
        </TabsContent>
      </Tabs>

      {/* 点击模型行编辑按钮时复用 ChannelFormDialog */}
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
