"use client"

import { lazy, Suspense, useEffect, useMemo, useRef, useState } from "react"
import {
  AlertTriangle,
  ArrowRightLeft,
  Calculator,
  CalendarDays,
  CheckCircle2,
  ChevronDown,
  ChevronRight,
  CloudDownload,
  Download,
  Eye,
  ExternalLink,
  LoaderCircle,
  Pencil,
  ReceiptText,
  RefreshCw,
  Save,
} from "lucide-react"
import { toast } from "sonner"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card"
import { Collapsible, CollapsibleContent, CollapsibleTrigger } from "@/components/ui/collapsible"
import { useConfirm } from "@/components/ui/confirm-dialog"
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from "@/components/ui/dialog"
import { DateRangePickerPopover, MonthPickerPopover, SingleDatePickerPopover } from "@/components/ui/date-picker"
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table"

const ExternalCostsDrawer = lazy(() =>
  import("@/features/ledger/external-costs-drawer").then((m) => ({
    default: m.ExternalCostsDrawer,
  })),
)
import {
  FinanceBreakdownDonutCard,
  FinanceDailyTrendChart,
  type FinanceDailyPoint,
} from "@/components/charts/finance-charts"
import { apiDownload, apiFetch } from "@/lib/api"
import { collectRateMonitor } from "@/lib/rate-monitor"
import { retryDailyAccountingStream } from "@/lib/sync-stream"
import { money, relativeTime } from "@/lib/format"
import { cn, safeExternalURL } from "@/lib/utils"
import type {
  OHLaoBusinessExternalCostSnapshot,
  OHLaoDailyAccountingChannelDetail,
  OHLaoDailyAccountingClosure,
  OHLaoDailyAccountingSnapshot,
  OHLaoDailyAccountingUpstreamStats,
  OHLaoRateMonitorSnapshot,
} from "@/lib/api-types"

type RangeKey = "yesterday" | "7d" | "month" | "last_month" | "30d" | "total" | "custom"
type DraftMode = "create" | "view" | "edit"

const accountingDifferenceEpsilon = 0.0001

interface AccountingDraft {
  mode: DraftMode
  id?: number
  version?: number
  businessDate: string
  customerRevenue: string
  channelCost: string
  externalCost: string
  administratorCost: string
  channelDetails: OHLaoDailyAccountingChannelDetail[]
  rawChannelCosts?: Record<string, number>
  sourceGeneratedAt?: string
  note: string
}

function localDate(offset = 0) {
  const date = new Date()
  date.setDate(date.getDate() + offset)
  return date.toLocaleDateString("en-CA", { timeZone: "Asia/Shanghai" })
}

function localMonth(offset = 0) {
  const date = new Date()
  date.setDate(1)
  date.setMonth(date.getMonth() + offset)
  return date.toLocaleDateString("en-CA", { timeZone: "Asia/Shanghai" }).slice(0, 7)
}

function rangeQuery(range: RangeKey, customStart: string, customEnd: string, selectedMonth: string) {
  const params = new URLSearchParams({ range })
  if (range === "month") params.set("month", selectedMonth)
  if (range === "custom") {
    params.set("start", customStart)
    params.set("end", customEnd)
  }
  return params.toString()
}

function parseAmount(value: string) {
  if (value.trim() === "") return null
  const amount = Number(value.trim())
  return Number.isFinite(amount) && amount >= 0 ? amount : null
}

function displayDate(value: string) {
  const [year, month, day] = value.split("-")
  return `${year}年${month}月${day}日`
}

function percent(value?: number | null) {
  return value == null || !Number.isFinite(value) ? "-" : `${(value * 100).toFixed(1)}%`
}

function supportsUpstreamCollection(item: OHLaoDailyAccountingChannelDetail) {
  return item.channel_type === "sub2api" || item.channel_type === "newapi"
}

function hasChannelActivity(item: OHLaoDailyAccountingChannelDetail) {
  return [item.customer_revenue, item.administrator_cost, item.channel_cost, item.requests, item.upstream_requests ?? 0]
    .some((value) => Number.isFinite(value) && value > 0.0000001)
}

function needsUpstreamCalibration(item: OHLaoDailyAccountingChannelDetail) {
  return supportsUpstreamCollection(item)
    && hasChannelActivity(item)
    && (Boolean(item.collection_error) || !item.cost_coverage_complete)
}

function hasTrustedNewAPIDailyCost(item: Pick<OHLaoDailyAccountingChannelDetail, "channel_type" | "cost_source" | "collection_error"> & { cost_coverage_incomplete?: boolean }) {
  const source = item.cost_source?.toLowerCase() ?? ""
  return item.channel_type === "newapi"
    && !item.collection_error
    && !item.cost_coverage_incomplete
    && !source.includes("unmatched")
    && (source.includes("channel_snapshot") || source === "upstream_usage_stats")
}

function normalizeChannelDetail(item: OHLaoDailyAccountingChannelDetail) {
  return hasTrustedNewAPIDailyCost(item)
    ? { ...item, cost_coverage_complete: true }
    : item
}

function buildChannelDetails(monitor: OHLaoRateMonitorSnapshot) {
  return (monitor.business_channels ?? []).map((item) => {
    const customerRevenue = Number(item.billed_cost ?? 0)
    const administratorCost = Number(item.internal_billed_cost ?? 0)
    const channelCost = Number(item.actual_cost ?? 0)
    const detail: OHLaoDailyAccountingChannelDetail = {
      channel_id: item.channel_id,
      channel_name: item.channel_name,
      channel_type: item.channel_type,
      customer_revenue: customerRevenue,
      administrator_cost: administratorCost,
      channel_cost: channelCost,
      channel_margin: customerRevenue - channelCost,
      requests: item.requests ?? 0,
      image_requests: item.image_requests ?? 0,
      images: item.images ?? 0,
      cost_source: item.cost_source,
      cost_coverage_complete: item.profit_comparable !== false && !item.cost_coverage_incomplete && !item.cost_disputed,
    }
    return hasTrustedNewAPIDailyCost({ ...detail, cost_coverage_incomplete: item.cost_coverage_incomplete })
      ? { ...detail, cost_coverage_complete: true }
      : detail
  })
}

function accountingValuesDiffer(item: OHLaoDailyAccountingClosure) {
  const raw = item.latest_raw_snapshot ?? item.raw_snapshot
  if (!raw) return false
  return [
    raw.customer_revenue - item.customer_revenue,
    raw.channel_cost - item.channel_cost,
    raw.external_cost - item.external_cost,
    raw.administrator_cost - item.administrator_cost,
  ].some((difference) => Math.abs(difference) > accountingDifferenceEpsilon)
}

function closureToDraft(item: OHLaoDailyAccountingClosure): AccountingDraft {
  const raw = item.latest_raw_snapshot ?? item.raw_snapshot
  const rawChannelCosts: Record<string, number> = {}
  for (const ch of raw?.channel_details ?? []) {
    rawChannelCosts[`${ch.channel_id}:${ch.channel_name}`] = Number(ch.channel_cost ?? 0)
  }
  return {
    mode: "view",
    id: item.id,
    version: item.version,
    businessDate: item.business_date,
    customerRevenue: String(item.customer_revenue),
    channelCost: String(item.channel_cost),
    externalCost: String(item.external_cost),
    administratorCost: String(item.administrator_cost),
    channelDetails: (item.channel_details ?? []).map(normalizeChannelDetail),
    rawChannelCosts,
    sourceGeneratedAt: item.source_generated_at,
    note: item.note ?? "",
  }
}

export default function DailyAccountingView() {
  const [range, setRange] = useState<RangeKey>("month")
  const [selectedMonth, setSelectedMonth] = useState(localMonth())
  const [customStart, setCustomStart] = useState(localDate(-30))
  const [customEnd, setCustomEnd] = useState(localDate(-1))
  const [snapshot, setSnapshot] = useState<OHLaoDailyAccountingSnapshot | null>(null)
  const [loading, setLoading] = useState(true)
  const [draft, setDraft] = useState<AccountingDraft | null>(null)
  const [collecting, setCollecting] = useState(false)
  const [collectingChannelID, setCollectingChannelID] = useState<number | null>(null)
  const [editingChannelID, setEditingChannelID] = useState<number | null>(null)
  const [editingChannelCost, setEditingChannelCost] = useState("")
  const [saving, setSaving] = useState(false)
  const [adoptingRawID, setAdoptingRawID] = useState<number | null>(null)
  const [manualDate, setManualDate] = useState(localDate(-1))
  const [detailsOpen, setDetailsOpen] = useState(false)
  const [externalCostsOpen, setExternalCostsOpen] = useState(false)
  const [externalCostsMounted, setExternalCostsMounted] = useState(false)
  useEffect(() => {
    if (externalCostsOpen) setExternalCostsMounted(true)
  }, [externalCostsOpen])
  const [chartsExpanded, setChartsExpanded] = useState(true)
  const [retryingDate, setRetryingDate] = useState<string | null>(null)
  const [retryPhase, setRetryPhase] = useState("")
  const { confirm, dialog: confirmDialog } = useConfirm()

  async function retryDay(date: string) {
    setRetryingDate(date)
    setRetryPhase("开始补采")
    let terminal = false
    try {
      await retryDailyAccountingStream(date, { onEvent: (event) => {
        setRetryPhase(event.message)
        if (event.stage === "done" || event.stage === "error") {
          terminal = true
          if (event.stage === "done") toast.success(event.message)
          else toast.warning(event.message)
        }
      } })
      if (!terminal) toast.warning("连接已结束，请查看采集结果后重试")
    } catch (error) {
      toast.error(error instanceof Error ? error.message : "补采连接失败")
    } finally {
      setRetryingDate(null)
      await loadClosures()
    }
  }

  const query = useMemo(() => rangeQuery(range, customStart, customEnd, selectedMonth), [range, customStart, customEnd, selectedMonth])
  const closuresAbortRef = useRef<AbortController | null>(null)
  const mountedRef = useRef(true)

  useEffect(() => {
    mountedRef.current = true
    return () => {
      mountedRef.current = false
      closuresAbortRef.current?.abort()
    }
  }, [])

  async function loadClosures() {
    closuresAbortRef.current?.abort()
    const controller = new AbortController()
    closuresAbortRef.current = controller
    setLoading(true)
    try {
      const data = await apiFetch<OHLaoDailyAccountingSnapshot>(
        `/ohlao/daily-accounting-closures?${query}&include_details=false`,
        { signal: controller.signal },
      )
      if (controller.signal.aborted || !mountedRef.current) return
      setSnapshot(data)
    } catch (error) {
      if (controller.signal.aborted || !mountedRef.current) return
      toast.error(error instanceof Error ? error.message : "读取历史结账失败")
    } finally {
      if (!controller.signal.aborted && mountedRef.current) {
        setLoading(false)
      }
    }
  }

  useEffect(() => {
    void loadClosures()
    return () => {
      closuresAbortRef.current?.abort()
    }
  }, [query])

  async function collectDay(businessDate: string, recompute = false) {
    if (!businessDate || businessDate >= localDate()) {
      toast.warning("只能核对今天之前的历史账")
      return
    }
    setEditingChannelID(null)
    setEditingChannelCost("")
    const existing = (snapshot?.items ?? []).find((item) => item.business_date === businessDate)
    if (existing && !recompute) {
      setDraft(closureToDraft(existing))
      setDetailsOpen(false)
      return
    }
    setCollecting(true)
    setDetailsOpen(false)
      setDraft({
        mode: existing ? "edit" : "create",
        id: existing?.id,
        version: existing?.version,
        businessDate,
        customerRevenue: "",
        channelCost: "",
      externalCost: "",
        administratorCost: "",
        channelDetails: [],
        note: existing?.note ?? "",
      })
    const params = new URLSearchParams({ range: "custom", start: businessDate, end: businessDate })
    if (recompute) params.set("recompute", "true")
    try {
      const [monitor, external] = await Promise.all([
        collectRateMonitor(`/ohlao/rate-monitor?${params.toString()}`),
        apiFetch<OHLaoBusinessExternalCostSnapshot>(`/ohlao/business-external-costs?${params.toString()}`),
      ])
      const channelDetails = buildChannelDetails(monitor)
      const channelCost = channelDetails.length > 0
        ? channelDetails.reduce((sum, item) => sum + item.channel_cost, 0)
        : Number(monitor.billing.total_upstream_cost ?? 0)
      setDraft({
        mode: existing ? "edit" : "create",
        id: existing?.id,
        version: existing?.version,
        businessDate,
        customerRevenue: String(Number(monitor.billing.total_user_billed_cost ?? 0)),
        channelCost: String(channelCost),
        externalCost: String(Number(external.total ?? 0)),
        administratorCost: String(Number(monitor.billing.total_internal_billed_cost ?? 0)),
        channelDetails,
        sourceGeneratedAt: monitor.generated_at,
        note: existing?.note ?? "",
      })
    } catch (error) {
      setDraft(null)
      toast.error(error instanceof Error ? error.message : "采集当日账目失败")
    } finally {
      setCollecting(false)
    }
  }

  async function openClosureDetails(item: OHLaoDailyAccountingClosure) {
    setEditingChannelID(null)
    setEditingChannelCost("")
    setDetailsOpen(true)
    setDraft(closureToDraft(item))
    if ((item.channel_details?.length ?? 0) > 0) return
    setCollecting(true)
    try {
      const full = await apiFetch<OHLaoDailyAccountingClosure>(`/ohlao/daily-accounting-closures/${item.id}`)
      setDraft(closureToDraft(full))
    } catch (error) {
      toast.error(error instanceof Error ? error.message : "读取单日渠道明细失败")
    } finally {
      setCollecting(false)
    }
  }

  async function adoptRawSnapshot(item: OHLaoDailyAccountingClosure) {
    const raw = item.latest_raw_snapshot ?? item.raw_snapshot
    if (!raw) return
    const warning = raw.warning_channels > 0
      ? `原始账仍有 ${raw.warning_channels} 个渠道采集不完整。确定仍然用原始账替换核对账吗？`
      : "确定用当前原始账替换这一天的核对账吗？"
    const ok = await confirm({
      title: `将 ${displayDate(item.business_date)} 替换为原始账？`,
      description: warning,
      confirmLabel: "采用原始账",
      destructive: raw.warning_channels > 0,
    })
    if (!ok) return
    setAdoptingRawID(item.id)
    try {
      await apiFetch(`/ohlao/daily-accounting-closures/${item.id}/adopt-raw`, {
        method: "POST",
        body: JSON.stringify({ version: item.version }),
      })
      toast.success(`${displayDate(item.business_date)} 已采用原始账`)
      await loadClosures()
    } catch (error) {
      toast.error(error instanceof Error ? error.message : "采用原始账失败")
    } finally {
      setAdoptingRawID(null)
    }
  }

  async function collectUpstreamChannel(channelID: number, force = false) {
    if (!draft || draft.businessDate >= localDate()) {
      toast.warning("只能采集今天之前的上游使用记录")
      return
    }
    const channel = draft.channelDetails.find((item) => item.channel_id === channelID)
    if (!channel || (!force && !needsUpstreamCalibration(channel)) || (force && (!supportsUpstreamCollection(channel) || !hasChannelActivity(channel)))) {
      toast.info("该渠道当前不需要上游校准")
      return
    }

    setCollectingChannelID(channelID)
    try {
      const result = await apiFetch<OHLaoDailyAccountingUpstreamStats>("/ohlao/daily-accounting/upstream-stats", {
        method: "POST",
        body: JSON.stringify({ business_date: draft.businessDate, channel_ids: [channelID] }),
      })
      const collected = result.items.find((item) => item.channel_id === channelID)
      if (!collected) throw new Error("上游没有返回该渠道的采集结果")
      setDraft((current) => {
        if (!current || current.businessDate !== result.business_date) return current
        const channelDetails = current.channelDetails.map((item) => {
          if (item.channel_id !== channelID) return item
          if (!collected.success) {
            return {
              ...item,
              upstream_usage_url: collected.usage_url || item.upstream_usage_url,
              collection_error: collected.error || "上游统计采集失败",
            }
          }
          return {
            ...item,
            channel_cost: collected.cost,
            channel_margin: item.customer_revenue - collected.cost,
            cost_source: "upstream_usage_stats",
            cost_coverage_complete: true,
            upstream_requests: collected.requests > 0 ? collected.requests : item.upstream_requests,
            upstream_usage_url: collected.usage_url,
            upstream_collected_at: collected.collected_at || result.collected_at,
            collection_error: undefined,
          }
        })
        return {
          ...current,
          mode: current.mode === "view" ? "edit" : current.mode,
          channelCost: String(channelDetails.reduce((sum, item) => sum + item.channel_cost, 0)),
          channelDetails,
          sourceGeneratedAt: result.collected_at,
        }
      })
      if (!collected.success) {
        toast.error(`${channel.channel_name} 校准失败：${collected.error || "上游统计采集失败"}`)
      } else {
        if (force) setEditingChannelCost(String(collected.cost))
        toast.success(`${channel.channel_name} 已完成上游校准，请确认后保存`)
      }
    } catch (error) {
      toast.error(error instanceof Error ? error.message : "采集上游使用记录失败")
    } finally {
      setCollectingChannelID(null)
    }
  }

  function startEditingChannel(channel: OHLaoDailyAccountingChannelDetail) {
    setEditingChannelID(channel.channel_id)
    setEditingChannelCost(String(channel.channel_cost))
  }

  function confirmChannelDetail(channelID: number, costValue?: string) {
    const channel = draft?.channelDetails.find((item) => item.channel_id === channelID)
    if (!channel || !hasChannelActivity(channel)) return
    const channelCost = costValue == null ? channel.channel_cost : parseAmount(costValue)
    if (channelCost == null) {
      toast.warning("渠道成本必须是大于或等于 0 的数字")
      return
    }
    setDraft((current) => {
      if (!current) return current
      const channelDetails = current.channelDetails.map((item) => item.channel_id === channelID ? {
        ...item,
        channel_cost: channelCost,
        channel_margin: item.customer_revenue - channelCost,
        cost_source: "manual_confirmed",
        cost_coverage_complete: true,
        collection_error: undefined,
      } : item)
      return {
        ...current,
        mode: current.mode === "view" ? "edit" : current.mode,
        channelCost: String(channelDetails.reduce((sum, item) => sum + item.channel_cost, 0)),
        channelDetails,
      }
    })
    setEditingChannelID(null)
    setEditingChannelCost("")
    toast.success(`${channel.channel_name} 已确认当前成本`)
  }

  async function saveDraft() {
    if (!draft || draft.mode === "view") return
    if (editingChannelID != null) {
      toast.warning("请先确认正在修改的渠道成本")
      return
    }
    const customerRevenue = parseAmount(draft.customerRevenue)
    const channelCost = parseAmount(draft.channelCost)
    const externalCost = parseAmount(draft.externalCost)
    const administratorCost = parseAmount(draft.administratorCost)
    if ([customerRevenue, channelCost, externalCost, administratorCost].some((value) => value == null)) {
      toast.warning("金额必须是大于或等于 0 的数字")
      return
    }
    setSaving(true)
    try {
      const payload = {
        business_date: draft.businessDate,
        customer_revenue: customerRevenue,
        channel_cost: channelCost,
        external_cost: externalCost,
        administrator_cost: administratorCost,
        channel_details: draft.channelDetails,
        source_generated_at: draft.sourceGeneratedAt,
        note: draft.note.trim(),
        version: draft.version,
      }
      if (draft.mode === "edit" && draft.id) {
        await apiFetch(`/ohlao/daily-accounting-closures/${draft.id}`, { method: "PUT", body: JSON.stringify(payload) })
        toast.success(`${displayDate(draft.businessDate)} 已更新`)
      } else {
        await apiFetch("/ohlao/daily-accounting-closures", { method: "POST", body: JSON.stringify(payload) })
        toast.success(`${displayDate(draft.businessDate)} 已确认入账`)
      }
      setDraft(null)
      setEditingChannelID(null)
      setEditingChannelCost("")
      await loadClosures()
    } catch (error) {
      toast.error(error instanceof Error ? error.message : "保存历史结账失败")
    } finally {
      setSaving(false)
    }
  }

  async function exportClosedRows() {
    if ((snapshot?.items?.length ?? 0) === 0) return
    try {
      const blob = await apiDownload(`/ohlao/daily-accounting-closures.xlsx?${query}`)
      const url = URL.createObjectURL(blob)
      const anchor = document.createElement("a")
      anchor.href = url
      anchor.download = `OHLao历史结账-${snapshot?.range_label ?? "导出"}-${localDate()}.xlsx`
      anchor.click()
      setTimeout(() => URL.revokeObjectURL(url), 1000)
    } catch (error) {
      toast.error(error instanceof Error ? error.message : "导出 Excel 失败")
    }
  }

  const summary = snapshot?.summary
  const draftRevenue = parseAmount(draft?.customerRevenue ?? "")
  const draftChannelCost = parseAmount(draft?.channelCost ?? "")
  const draftExternalCost = parseAmount(draft?.externalCost ?? "")
  const draftAdministratorCost = parseAmount(draft?.administratorCost ?? "")
  const draftChannelMargin = draftRevenue != null && draftChannelCost != null
    ? draftRevenue - draftChannelCost
    : null
  const draftProfit = draftRevenue != null && draftChannelCost != null && draftExternalCost != null
    ? draftRevenue - draftChannelCost - draftExternalCost
    : null
  const upstreamCollecting = collectingChannelID != null
  const inputDisabled = collecting || upstreamCollecting || saving || draft?.mode === "view"
  const pendingChannelCount = draft?.channelDetails.filter((item) => hasChannelActivity(item) && (Boolean(item.collection_error) || !item.cost_coverage_complete)).length ?? 0
  const mismatchCount = (snapshot?.items ?? []).filter(accountingValuesDiffer).length
  const uncollectedRawCount = (snapshot?.items ?? []).filter((item) => !item.raw_snapshot).length
  const pendingRawByDate = new Map((snapshot?.unconfirmed_raw_attempts ?? []).map((attempt) => [attempt.business_date, attempt]))
  const chartTrendPoints = useMemo<FinanceDailyPoint[]>(() => {
    const safeFixed4 = (value?: number | null) => (Number.isFinite(value) ? Number((value as number).toFixed(4)) : 0)
    const items = Array.isArray(snapshot?.items) ? snapshot.items : []
    return items
      .slice()
      .sort((a, b) => (a.business_date ?? "").localeCompare(b.business_date ?? ""))
      .map((item) => ({
        date: (item.business_date ?? "").slice(5),
        revenue: safeFixed4(item.customer_revenue),
        cost: safeFixed4((item.channel_cost ?? 0) + (item.external_cost ?? 0)),
        channelCost: safeFixed4(item.channel_cost),
        externalCost: safeFixed4(item.external_cost),
        adminCost: safeFixed4(item.administrator_cost),
        profit: safeFixed4(item.operating_profit),
        profitRate: item.profit_rate ?? null,
        mismatch: accountingValuesDiffer(item),
      }))
  }, [snapshot?.items])
  const reconciliationDots = useMemo<Array<"success" | "warning" | "danger" | "idle">>(() => {
    const rows = (snapshot?.items ?? []).slice().sort((a, b) => a.business_date.localeCompare(b.business_date))
    if (rows.length === 0) return []
    return rows.slice(-12).map((item) => {
      const hasRaw = Boolean(item.latest_raw_snapshot ?? item.raw_snapshot)
      if (!hasRaw) return "warning"
      return accountingValuesDiffer(item) ? "danger" : "success"
    })
  }, [snapshot?.items])

  return (
    <div className="space-y-4">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex min-w-0 flex-wrap items-center gap-2">
          <div
            role="group"
            aria-label="历史账本时间范围"
            className="flex flex-wrap items-center gap-1 rounded-xl border border-border/70 bg-background/60 p-0.5"
          >
            {([
              ["yesterday", "昨日"],
              ["7d", "近7天"],
              ["month", "单月"],
              ["last_month", "上月"],
              ["30d", "近30天"],
              ["total", "全部"],
              ["custom", "自定义"],
            ] as Array<[RangeKey, string]>).map(([value, label]) => (
              <Button
                key={value}
                type="button"
                size="sm"
                variant={range === value ? "default" : "ghost"}
                className="h-7 rounded-lg px-2.5 text-xs"
                onClick={() => setRange(value)}
              >
                {label}
              </Button>
            ))}
          </div>
          {range === "month" ? (
            <MonthPickerPopover
              ariaLabel="核账月份"
              value={selectedMonth}
              maxMonth={localMonth()}
              onChange={setSelectedMonth}
            />
          ) : null}
          {range === "custom" ? (
            <DateRangePickerPopover
              ariaLabel="历史账本自定义日期"
              start={customStart}
              end={customEnd}
              maxDate={localDate(-1)}
              onChange={(nextStart, nextEnd) => {
                setCustomStart(nextStart)
                setCustomEnd(nextEnd)
              }}
            />
          ) : null}
        </div>
        <div className="flex shrink-0 flex-wrap items-center gap-2">
          <Button variant="outline" size="sm" className="h-9 gap-1.5 rounded-xl" onClick={() => setExternalCostsOpen(true)}>
            <ReceiptText className="size-3.5" />外购成本流水
          </Button>
          <Button variant="outline" size="sm" className="h-9 min-w-28 gap-1.5 rounded-xl" onClick={() => void loadClosures()} disabled={loading} aria-busy={loading}>
            <RefreshCw className={cn("size-3.5", loading && "animate-spin")} />{loading ? "读取中" : "刷新账本"}
          </Button>
        </div>
      </div>

      <div className="grid grid-cols-2 gap-2 @min-[800px]:grid-cols-3 @min-[1320px]:grid-cols-6">
        <AccountingMetric label="已结账" value={`${summary?.confirmed_days ?? 0} 天`} hint={snapshot?.range_label ?? "当前范围"} icon={CheckCircle2} />
        <AccountingMetric label="客户收入" value={money(summary?.customer_revenue ?? 0, { precise: true })} hint="已排除管理员" icon={Calculator} tone="brand" />
        <AccountingMetric label="渠道成本" value={money(summary?.channel_cost ?? 0, { precise: true })} hint="确认后的上游扣款" icon={CalendarDays} tone="warning" />
        <AccountingMetric label="外购成本" value={money(summary?.external_cost ?? 0, { precise: true })} hint="手工成本流水" icon={CalendarDays} />
        <AccountingMetric label="管理员成本" value={money(summary?.administrator_cost ?? 0, { precise: true })} hint="单独列示，不分摊" icon={CalendarDays} />
        <AccountingMetric label="最终利润" value={money(summary?.operating_profit ?? 0, { precise: true })} hint={`毛利率 ${percent(summary?.profit_rate)}`} icon={Calculator} tone={(summary?.operating_profit ?? 0) < 0 ? "danger" : "success"} />
      </div>

      {(snapshot?.items?.length ?? 0) > 0 ? (
        <section className="space-y-2.5">
          <div className="flex items-center justify-between gap-2">
            <div className="flex items-center gap-2 text-xs text-muted-foreground">
              <span className="font-medium text-foreground">历史日结可视化总览</span>
              <span>已结账 {snapshot?.items?.length ?? 0} 天 · 一致 {Math.max((snapshot?.items?.length ?? 0) - mismatchCount - uncollectedRawCount, 0)} · 不一致 {mismatchCount}</span>
            </div>
            <Button
              type="button"
              variant="ghost"
              size="sm"
              className="h-7 gap-1 px-2 text-xs text-muted-foreground"
              onClick={() => setChartsExpanded((prev) => !prev)}
            >
              {chartsExpanded ? <ChevronDown className="size-3.5" /> : <ChevronRight className="size-3.5" />}
              {chartsExpanded ? "收起图表" : "展开图表"}
            </Button>
          </div>
          {chartsExpanded ? (
            <div className="grid grid-cols-1 gap-3 lg:grid-cols-12">
              <div className="min-w-0 lg:col-span-8">
                <FinanceDailyTrendChart
                  title="日结收入、成本与利润趋势"
                  subtitle="柱状对比客户收入与总成本，折线追踪净利润及毛利率，红点提示两账不一致日。"
                  badgeText={`${chartTrendPoints.length} 个交易日`}
                  points={chartTrendPoints}
                />
              </div>
              <div className="min-w-0 lg:col-span-4">
                <FinanceBreakdownDonutCard
                  title="账期资金拆解与对账健康"
                  subtitle="利润、成本构成及近 12 个已结账日两账校验分布"
                  centerLabel="账期毛利率"
                  centerValue={percent(summary?.profit_rate)}
                  centerTone={(summary?.operating_profit ?? 0) < 0 ? "danger" : mismatchCount > 0 ? "warning" : "success"}
                  slices={[
                    { name: "最终利润", value: Math.max(summary?.operating_profit ?? 0, 0), color: "var(--success)" },
                    { name: "渠道成本", value: Math.max(summary?.channel_cost ?? 0, 0), color: "var(--warning)" },
                    { name: "外购成本", value: Math.max(summary?.external_cost ?? 0, 0), color: "var(--chart-4)" },
                    { name: "管理员成本", value: Math.max(summary?.administrator_cost ?? 0, 0), color: "var(--chart-3)" },
                  ]}
                  dotMatrix={reconciliationDots}
                  dotMatrixLabel={`近期对账健康：绿=一致 · 红=有差 (${mismatchCount}) · 黄=待采 (${uncollectedRawCount})`}
                />
              </div>
            </div>
          ) : null}
        </section>
      ) : null}

      {(snapshot?.pending_dates?.length ?? 0) > 0 ? (
        <Card className="gap-0 rounded-[var(--ui-panel-radius)] border-warning/40 bg-warning/[0.03] py-0 shadow-none">
          <CardHeader className="flex flex-row items-center justify-between border-b border-warning/20 px-4 py-2.5">
            <div className="flex items-center gap-2">
              <AlertTriangle className="size-4 text-warning" />
              <CardTitle className="text-sm">待核对日期（{snapshot?.pending_dates?.length ?? 0} 天）</CardTitle>
            </div>
            <span className="text-xs text-muted-foreground">补采或手工核对确认后自动转入下方已结账</span>
          </CardHeader>
          <CardContent className="p-0">
            <Table className="min-w-[640px] table-fixed">
              <TableBody>
                {(snapshot?.pending_dates ?? []).map((date) => {
                  const failedAttempt = pendingRawByDate.get(date)
                  return (
                    <TableRow key={date}>
                      <TableCell className="w-36 align-top pl-4 font-medium">{displayDate(date)}</TableCell>
                      <TableCell className="whitespace-normal align-top">
                        <Badge variant="outline" className="border-warning/40 bg-warning/5 text-warning">
                          {failedAttempt ? "等待补采核对" : "待确认"}
                        </Badge>
                        {failedAttempt ? <details className="mt-1 text-xs text-muted-foreground"><summary className="cursor-pointer">{relativeTime(failedAttempt.collected_at)} · 查看失败详情</summary><p className="mt-1 break-words">{failedAttempt.collection_error || "原始账采集失败"}</p></details> : null}
                        {failedAttempt?.next_retry_at ? <p className="mt-1 text-xs text-muted-foreground">后台下次补采：{new Date(failedAttempt.next_retry_at).toLocaleString()}</p> : null}
                      </TableCell>
                      <TableCell className="w-48 pr-4 text-right align-top">
                        <div className="flex justify-end gap-2">
                          <Button variant="outline" size="sm" className="h-7" onClick={() => void retryDay(date)} disabled={retryingDate != null}>
                            {retryingDate === date ? "补采中" : "立即补采"}
                          </Button>
                          <Button variant="outline" size="sm" className="h-7" onClick={() => void collectDay(date)} disabled={collecting}>
                            开始核对
                          </Button>
                        </div>
                        {retryingDate === date ? <p className="mt-1 whitespace-normal break-words text-xs text-muted-foreground">{retryPhase}</p> : null}
                      </TableCell>
                    </TableRow>
                  )
                })}
              </TableBody>
            </Table>
          </CardContent>
        </Card>
      ) : null}

      <Card className="gap-0 rounded-[var(--ui-panel-radius)] py-0 shadow-none">
        <CardHeader className="flex flex-col gap-2 border-b border-border/70 px-4 py-3 sm:flex-row sm:items-center sm:justify-between">
          <div className="flex flex-wrap items-center gap-2">
            <CardTitle className="text-sm">已结账日账（{snapshot?.items?.length ?? 0} 天）</CardTitle>
            {mismatchCount > 0 ? <Badge variant="outline" className="border-danger/40 bg-danger/5 text-danger"><AlertTriangle className="mr-1 size-3" />不一致 {mismatchCount}</Badge> : null}
            {uncollectedRawCount > 0 ? <Badge variant="outline" className="text-muted-foreground">未采集原始账 {uncollectedRawCount}</Badge> : null}
          </div>
          <div className="flex flex-wrap items-center gap-2">
            <SingleDatePickerPopover
              ariaLabel="指定手工核对日期"
              value={manualDate}
              maxDate={localDate(-1)}
              onChange={setManualDate}
            />
            <Button variant="outline" size="sm" className="h-8 gap-1.5" onClick={() => void collectDay(manualDate)} disabled={collecting}>
              <Calculator className="size-3.5" />核对日期
            </Button>
            <Button variant="outline" size="sm" className="h-8 gap-1.5" onClick={() => void exportClosedRows()} disabled={(snapshot?.items?.length ?? 0) === 0 || loading}>
              <Download className="size-3.5" />导出 Excel
            </Button>
          </div>
        </CardHeader>
        <CardContent className="overflow-x-auto p-0">
          <Table className="w-full">
            <TableHeader>
              <TableRow>
                <TableHead className="px-2.5 pl-3.5">日期</TableHead>
                <TableHead className="px-2.5 text-right">客户收入</TableHead>
                <TableHead className="px-2.5 text-right">渠道成本</TableHead>
                <TableHead className="px-2.5 text-right">外购成本</TableHead>
                <TableHead className="px-2.5 text-right">管理员使用</TableHead>
                <TableHead className="px-2.5 text-right">最终利润</TableHead>
                <TableHead className="px-2.5 text-right">毛利率</TableHead>
                <TableHead className="w-[236px] whitespace-normal px-2.5 pr-3.5 text-right">操作</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {(snapshot?.items ?? []).map((item) => {
                const mismatch = accountingValuesDiffer(item)
                const frozenRaw = item.raw_snapshot
                const latestRaw = item.latest_raw_snapshot
                const raw = latestRaw ?? frozenRaw
                const collectingThisRaw = retryingDate === item.business_date
                const adoptingThisRaw = adoptingRawID === item.id
                return (
                  <TableRow key={item.id} className={cn(mismatch && "bg-danger/[0.035]")}>
                    <TableCell className="px-2.5 pl-3.5">
                      <p className="font-medium">{item.business_date}</p>
                      <p className="text-xs text-muted-foreground">核对账 {relativeTime(item.updated_at)}</p>
                      {!raw ? <Badge variant="outline" className="mt-1 h-5 text-[0.75rem] text-muted-foreground">待采原始账</Badge>
                        : mismatch ? <Badge variant="outline" className="mt-1 h-5 border-danger/40 bg-danger/5 text-[0.75rem] text-danger"><AlertTriangle className="mr-1 size-3" />数据不一致</Badge>
                          : <Badge variant="outline" className="mt-1 h-5 border-success/30 text-[0.75rem] text-success"><CheckCircle2 className="mr-1 size-3" />两账一致</Badge>}
                      {latestRaw ? <p className="mt-1 text-[0.75rem] text-brand">冻结 {frozenRaw ? relativeTime(frozenRaw.collected_at) : "-"} · 最新重采 {relativeTime(latestRaw.collected_at)}</p> : null}
                    </TableCell>
                    <AccountingComparisonCell confirmed={item.customer_revenue} raw={raw?.customer_revenue} tone="brand" />
                    <AccountingComparisonCell confirmed={item.channel_cost} raw={raw?.channel_cost} />
                    <AccountingComparisonCell confirmed={item.external_cost} raw={raw?.external_cost} />
                    <AccountingComparisonCell confirmed={item.administrator_cost} raw={raw?.administrator_cost} />
                    <AccountingComparisonCell confirmed={item.operating_profit} raw={raw?.operating_profit} tone={item.operating_profit < 0 ? "danger" : "success"} strong />
                    <TableCell className="px-2.5 text-right font-mono align-top">
                      <p>{percent(item.profit_rate)}</p>
                      {raw ? <p className="mt-1 text-[0.75rem] text-muted-foreground">原始 {percent(raw.profit_rate)}</p> : <p className="mt-1 text-[0.75rem] text-muted-foreground">原始 -</p>}
                    </TableCell>
                    <TableCell className="w-[236px] whitespace-normal px-2.5 pr-3.5 text-right align-top">
                      <div className="flex flex-wrap justify-end gap-1">
                        <Button variant="outline" size="sm" className="h-7 gap-1 px-2 text-xs" onClick={() => void retryDay(item.business_date)} disabled={retryingDate != null || adoptingRawID != null} title={raw ? "重采原始账：补采明细并校验完整性；保留已确认账目，差异由管理员核对" : "采集原始账：补充原始渠道数据并校验完整性"}>
                          {collectingThisRaw ? <LoaderCircle className="size-3.5 animate-spin" /> : <RefreshCw className="size-3.5" />}{collectingThisRaw ? "采集中" : raw ? "重采" : "采集"}
                        </Button>
                        <Button variant="outline" size="sm" className="h-7 gap-1 px-2 text-xs" onClick={() => void collectDay(item.business_date, true)} disabled={collecting || retryingDate != null || adoptingRawID != null} title="重算本地账：按当前本地账务口径重算；结果需管理员确认后保存">
                          <Calculator className="size-3.5" />重算
                        </Button>
                        {raw && mismatch ? <Button variant="outline" size="sm" className="h-7 gap-1 border-danger/30 px-2 text-xs text-danger hover:text-danger" onClick={() => void adoptRawSnapshot(item)} disabled={retryingDate != null || adoptingRawID != null} title="采用原始账替换当前已确认日账"><ArrowRightLeft className="size-3.5" />{adoptingThisRaw ? "替换中" : "采用"}</Button> : null}
                        <Button variant="outline" size="sm" className="h-7 gap-1 px-2 text-xs" onClick={() => void openClosureDetails(item)} disabled={retryingDate != null || adoptingRawID != null} title="查看或手动调整当天各渠道日结明细"><Eye className="size-3.5" />详情</Button>
                      </div>
                      {collectingThisRaw ? <p className="mt-1 break-words text-right text-xs text-muted-foreground">{retryPhase}</p> : null}
                      {raw?.next_retry_at && raw.collection_status !== "success" ? <p className="mt-1 break-words text-right text-xs text-muted-foreground">后台下次补采：{new Date(raw.next_retry_at).toLocaleString()}</p> : null}
                      {raw ? (
                        <p
                          className={cn("mt-1.5 line-clamp-2 break-words text-right text-[0.75rem]", raw.warning_channels > 0 || raw.collection_status === "failed" ? "text-warning" : "text-muted-foreground")}
                          title={`${latestRaw ? "最新重采" : "冻结原始账"} ${relativeTime(raw.collected_at)} · 校验 ${raw.verified_channels} · 注意 ${raw.warning_channels}${raw.collection_status === "failed" ? " · 失败" : raw.collection_status === "partial" ? " · 部分失败" : ""}`}
                        >
                          {latestRaw ? "最新重采" : "冻结原始账"} {relativeTime(raw.collected_at)} · 校验 {raw.verified_channels} · 注意 {raw.warning_channels}{raw.collection_status === "failed" ? " · 失败" : raw.collection_status === "partial" ? " · 部分失败" : ""}
                        </p>
                      ) : null}
                      {latestRaw?.collection_error ? (
                        <p className="mt-1 line-clamp-2 break-words text-right text-[0.75rem] text-warning" title={latestRaw.collection_error}>
                          {latestRaw.collection_error}
                        </p>
                      ) : null}
                    </TableCell>
                  </TableRow>
                )
              })}
              {!loading && (snapshot?.items?.length ?? 0) === 0 ? <TableRow><TableCell colSpan={8} className="h-24 text-center text-sm text-muted-foreground">当前范围还没有已结账记录。</TableCell></TableRow> : null}
            </TableBody>
          </Table>
        </CardContent>
      </Card>

      <Dialog open={Boolean(draft)} onOpenChange={(open) => { if (!open && !saving) { setDraft(null); setEditingChannelID(null); setEditingChannelCost("") } }}>
        <DialogContent className="w-[calc(100vw-2rem)] max-w-[calc(100vw-2rem)] overflow-x-hidden sm:max-w-6xl">
          <DialogHeader>
            <DialogTitle>{draft?.mode === "create" ? "确认每日账目" : draft?.mode === "edit" ? "修改已结账日账" : "查看已结账日账"}</DialogTitle>
            <DialogDescription className="sr-only">核对并确认单日客户收入、渠道成本、外购成本、管理员成本和渠道明细。</DialogDescription>
          </DialogHeader>
          {draft ? (
            <div className="min-w-0 space-y-4">
              <div className="flex flex-wrap items-center justify-between gap-2 border-b border-border pb-3">
                <div><p className="font-semibold">{displayDate(draft.businessDate)}</p><p className="text-xs text-muted-foreground">{collecting ? "正在重算本地账目..." : upstreamCollecting ? "正在读取单个渠道的上游使用记录..." : draft.sourceGeneratedAt ? `采集于 ${relativeTime(draft.sourceGeneratedAt)}` : "手工核对"}</p></div>
                <Badge variant="outline" className={draft.mode === "view" ? "border-success/30 text-success" : "border-warning/30 text-warning"}>{draft.mode === "view" ? "已结账" : draft.mode === "edit" ? "修改中" : "待确认"}</Badge>
              </div>

              {collecting ? <div className="flex h-36 items-center justify-center gap-2 text-sm text-muted-foreground"><LoaderCircle className="size-4 animate-spin" />正在读取当天收入、成本和渠道明细</div> : (
                <>
                  <div className="grid grid-cols-1 gap-3 sm:grid-cols-2 lg:grid-cols-4">
                    <AmountField label="客户收入" value={draft.customerRevenue} disabled={inputDisabled} onChange={(value) => setDraft({ ...draft, customerRevenue: value })} />
                    <AmountField label="渠道成本" value={draft.channelCost} disabled={inputDisabled} onChange={(value) => setDraft({ ...draft, channelCost: value })} />
                    <AmountField label="外购成本" value={draft.externalCost} disabled={inputDisabled} onChange={(value) => setDraft({ ...draft, externalCost: value })} />
                    <AmountField label="管理员成本" value={draft.administratorCost} disabled={inputDisabled} onChange={(value) => setDraft({ ...draft, administratorCost: value })} />
                  </div>

                  <div className="grid grid-cols-2 gap-2 border-y border-border py-3 text-sm lg:grid-cols-4">
                    <ResultMetric label="渠道价差毛利" value={draftChannelMargin} />
                    <ResultMetric label="管理员使用（单列）" value={draftAdministratorCost} muted />
                    <ResultMetric label="外购成本核减" value={draftExternalCost == null ? null : -draftExternalCost} muted />
                    <ResultMetric label="最终利润" value={draftProfit} strong />
                  </div>

                  <Collapsible open={detailsOpen} onOpenChange={setDetailsOpen} className="min-w-0 max-w-full">
                    <CollapsibleTrigger asChild>
                      <Button variant="ghost" className="h-8 w-full justify-between px-2 text-sm"><span className="flex items-center gap-2">渠道明细（{draft.channelDetails.length}）{pendingChannelCount > 0 ? <Badge variant="outline" className="h-5 border-warning/30 px-1.5 text-[0.75rem] text-warning">待核对 {pendingChannelCount}</Badge> : <Badge variant="outline" className="h-5 border-success/30 px-1.5 text-[0.75rem] text-success">已核对</Badge>}</span>{detailsOpen ? <ChevronDown className="size-4" /> : <ChevronRight className="size-4" />}</Button>
                    </CollapsibleTrigger>
                    <CollapsibleContent className="max-h-[55vh] min-w-0 max-w-full overflow-auto border-y border-border">
                      <Table className="min-w-[1120px]">
                        <TableHeader><TableRow><TableHead>渠道</TableHead><TableHead className="text-right">客户收入</TableHead><TableHead className="text-right">管理员使用</TableHead><TableHead className="text-right">渠道成本</TableHead><TableHead className="text-right">渠道毛利</TableHead><TableHead className="text-right" title="渠道毛利 ÷ 客户收入">毛利率</TableHead><TableHead className="text-right">上游请求</TableHead><TableHead className="w-[190px] pr-4 text-right">操作</TableHead></TableRow></TableHeader>
                        <TableBody>
                          {draft.channelDetails.map((item) => {
                            const active = hasChannelActivity(item)
                            const needsCalibration = needsUpstreamCalibration(item)
                            const needsConfirmation = active && !item.cost_coverage_complete
                            const editing = editingChannelID === item.channel_id
                            const marginRate = item.customer_revenue > accountingDifferenceEpsilon
                              ? item.channel_margin / item.customer_revenue
                              : null
                            const sourceLabel = hasTrustedNewAPIDailyCost(item)
                              ? "NewAPI 日账接口"
                              : item.cost_source === "upstream_usage_stats"
                                ? "上游使用记录统计"
                                : item.cost_source === "manual_confirmed"
                                  ? "人工已确认"
                                  : item.cost_coverage_complete
                                    ? item.cost_source || "已采集"
                                    : active
                                      ? "成本待人工确认"
                                      : "无活动，已跳过"
                            return (
                              <TableRow key={`${item.channel_id}:${item.channel_name}`}>
                                <TableCell>
                                  <div className="flex items-center gap-1.5">
                                    <p className="font-medium">{item.channel_name}</p>
                                    {item.image_requests ? <Badge variant="outline" className="h-5 border-brand/30 px-1.5 text-[0.75rem] text-brand">生图 {item.images ?? item.image_requests}</Badge> : null}
                                    {(() => {
                                      const safeUsageURL = safeExternalURL(item.upstream_usage_url)
                                      return safeUsageURL ? <a href={safeUsageURL} target="_blank" rel="noopener noreferrer" className="inline-flex text-muted-foreground hover:text-foreground" title="打开上游使用记录"><ExternalLink className="size-3.5" /></a> : null
                                    })()}
                                  </div>
                                  <p className={cn("text-xs", item.collection_error ? "text-danger" : "text-muted-foreground")}>{item.collection_error || sourceLabel}</p>
                                </TableCell>
                                <TableCell className="text-right font-mono">{money(item.customer_revenue, { precise: true })}</TableCell>
                                <TableCell className="text-right font-mono">{money(item.administrator_cost, { precise: true })}</TableCell>
                                <TableCell className="text-right font-mono">
                                  {editing ? <input type="number" min="0" step="0.000001" inputMode="decimal" value={editingChannelCost} onChange={(event) => setEditingChannelCost(event.target.value)} disabled={collectingChannelID != null} aria-label={`${item.channel_name} 渠道成本`} className="h-8 w-28 rounded-[var(--ui-radius)] border border-input bg-background px-2 text-right font-mono text-sm" /> : (
                                    <div>
                                      <p>{money(item.channel_cost, { precise: true })}</p>
                                      {(() => {
                                        const rawCost = draft.rawChannelCosts?.[`${item.channel_id}:${item.channel_name}`]
                                        if (rawCost == null || Math.abs(rawCost - item.channel_cost) <= accountingDifferenceEpsilon) return null
                                        const diff = rawCost - item.channel_cost
                                        return (
                                          <p className="text-[0.75rem] font-medium text-danger">
                                            原始 {money(rawCost, { precise: true })} ({diff > 0 ? "+" : ""}{money(diff, { precise: true })})
                                          </p>
                                        )
                                      })()}
                                    </div>
                                  )}
                                </TableCell>
                                <TableCell className={cn("text-right font-mono", item.channel_margin < 0 ? "text-danger" : "text-success")}>{money(item.channel_margin, { precise: true })}</TableCell>
                                <TableCell className={cn(
                                  "text-right font-mono",
                                  !active ? "text-muted-foreground" : needsConfirmation ? "text-warning" : item.channel_margin < 0 ? "text-danger" : "text-success",
                                )} title="渠道毛利 ÷ 客户收入">{percent(marginRate)}</TableCell>
                                <TableCell className="text-right">{item.upstream_requests ?? item.requests}</TableCell>
                                <TableCell className="pr-4 text-right">
                                  {editing ? (
                                    <div className="flex items-center justify-end gap-1.5">
                                      <Button variant="outline" size="sm" className="h-7 gap-1 px-2 text-xs" onClick={() => void collectUpstreamChannel(item.channel_id, true)} disabled={collectingChannelID != null}>
                                        {collectingChannelID === item.channel_id ? <LoaderCircle className="size-3 animate-spin" /> : <RefreshCw className="size-3" />}
                                        {collectingChannelID === item.channel_id ? "采集中" : "重采"}
                                      </Button>
                                      <Button size="sm" className="h-7 px-2 text-xs" onClick={() => confirmChannelDetail(item.channel_id, editingChannelCost)} disabled={collectingChannelID != null}>确认修改</Button>
                                    </div>
                                  ) : !active ? <span className="text-xs text-muted-foreground">无需采集</span> : needsCalibration ? (
                                    <div className="flex items-center justify-end gap-1.5">
                                      <Button variant="ghost" size="sm" className="h-7 px-2 text-xs" onClick={() => confirmChannelDetail(item.channel_id)} disabled={collectingChannelID != null}>确认</Button>
                                      <Button variant="outline" size="sm" className="h-7 gap-1 px-2 text-xs" onClick={() => void collectUpstreamChannel(item.channel_id)} disabled={collectingChannelID != null}>
                                        {collectingChannelID === item.channel_id ? <LoaderCircle className="size-3 animate-spin" /> : item.collection_error ? <RefreshCw className="size-3" /> : <CloudDownload className="size-3" />}
                                        {collectingChannelID === item.channel_id ? "采集中" : item.collection_error ? "重试" : "校准"}
                                      </Button>
                                    </div>
                                  ) : needsConfirmation ? <Button variant="ghost" size="sm" className="h-7 px-2 text-xs" onClick={() => confirmChannelDetail(item.channel_id)} disabled={collectingChannelID != null}>确认</Button> : (
                                    <div className="flex items-center justify-end gap-1.5">
                                      <span className="inline-flex items-center gap-1 text-xs text-success"><CheckCircle2 className="size-3" />已确认</span>
                                      <Button variant="ghost" size="sm" className="h-7 gap-1 px-2 text-xs" onClick={() => startEditingChannel(item)} disabled={collectingChannelID != null}><Pencil className="size-3" />修改</Button>
                                    </div>
                                  )}
                                </TableCell>
                              </TableRow>
                            )
                          })}
                          {draft.channelDetails.length === 0 ? <TableRow><TableCell colSpan={8} className="h-20 text-center text-sm text-muted-foreground">当天没有可归属的渠道明细。</TableCell></TableRow> : null}
                        </TableBody>
                      </Table>
                    </CollapsibleContent>
                  </Collapsible>

                  <label className="grid gap-1.5 text-sm font-medium">结账备注<textarea value={draft.note} onChange={(event) => setDraft({ ...draft, note: event.target.value })} disabled={inputDisabled} placeholder="记录人工补正或核对依据" className="min-h-16 resize-y rounded-[var(--ui-radius)] border border-input bg-background px-2 py-2 text-sm disabled:opacity-70" /></label>

                  <div className="flex min-w-0 flex-col gap-2 pt-1 sm:flex-row sm:items-center sm:justify-between">
                    <p className="text-xs text-muted-foreground">仅对有活动且成本待确认的渠道逐条校准；0 成本无活动渠道不会发起采集。确认入账后数据不会自动改写。</p>
                    <div className="flex w-full flex-wrap items-center justify-end gap-2 sm:w-auto sm:shrink-0">
                      {draft.mode === "view" ? <Button variant="outline" size="sm" className="gap-1.5" onClick={() => setDraft({ ...draft, mode: "edit" })} disabled={upstreamCollecting}><Pencil className="size-3.5" />手动调整</Button> : null}
                      {draft.mode !== "view" ? <Button size="sm" className="gap-1.5" onClick={() => void saveDraft()} disabled={saving || upstreamCollecting || editingChannelID != null}><Save className="size-3.5" />{saving ? "保存中" : draft.mode === "edit" ? "保存修改" : "确认入账"}</Button> : null}
                    </div>
                  </div>
                </>
              )}
            </div>
          ) : null}
        </DialogContent>
      </Dialog>

      {externalCostsOpen || externalCostsMounted ? (
        <Suspense fallback={null}>
          <ExternalCostsDrawer
            open={externalCostsOpen}
            onOpenChange={setExternalCostsOpen}
            range={range === "total" ? "total" : range === "month" ? "month" : range === "last_month" ? "last_month" : range === "yesterday" ? "yesterday" : "custom"}
            start={snapshot?.range_start}
            end={snapshot?.range_end}
            rangeLabel={snapshot?.range_label}
            onChanged={() => void loadClosures()}
          />
        </Suspense>
      ) : null}
      {confirmDialog}
    </div>
  )
}

function AmountField({ label, value, disabled, onChange }: { label: string; value: string; disabled: boolean; onChange: (value: string) => void }) {
  return <label className="grid gap-1.5 text-xs font-medium text-muted-foreground">{label}<input type="number" min="0" step="0.000001" inputMode="decimal" value={value} onChange={(event) => onChange(event.target.value)} disabled={disabled} className="h-9 rounded-[var(--ui-radius)] border border-input bg-background px-2 font-mono text-sm text-foreground disabled:opacity-70" /></label>
}

function AccountingComparisonCell({ confirmed, raw, tone = "default", strong = false }: {
  confirmed: number
  raw?: number
  tone?: "default" | "brand" | "success" | "danger"
  strong?: boolean
}) {
  const difference = raw == null ? null : raw - confirmed
  const differs = difference != null && Math.abs(difference) > accountingDifferenceEpsilon
  return (
    <TableCell className="px-2.5 text-right align-top font-mono">
      <p className={cn(strong && "font-semibold", tone === "brand" && "text-brand", tone === "success" && "text-success", tone === "danger" && "text-danger")}>{money(confirmed, { precise: true })}</p>
      <p className="mt-1 text-[0.75rem] text-muted-foreground">原始 {raw == null ? "-" : money(raw, { precise: true })}</p>
      {differs ? <p className="text-[0.75rem] font-semibold text-danger">差额 {difference > 0 ? "+" : ""}{money(difference, { precise: true })}</p> : raw != null ? <p className="text-[0.75rem] text-success">一致</p> : null}
    </TableCell>
  )
}

function AccountingMetric({ label, value, hint, icon: Icon, tone = "default" }: { label: string; value: string; hint: string; icon: typeof Calculator; tone?: "default" | "brand" | "warning" | "success" | "danger" }) {
  return <Card className="min-w-0 py-0"><CardContent className="p-3"><div className="flex items-center justify-between text-xs text-muted-foreground"><span>{label}</span><Icon className="size-3.5" /></div><p className={cn("mt-2 break-all font-mono text-base font-semibold", tone === "brand" && "text-brand", tone === "warning" && "text-warning", tone === "success" && "text-success", tone === "danger" && "text-danger")}>{value}</p><p className="mt-1 text-[0.75rem] text-muted-foreground">{hint}</p></CardContent></Card>
}

function ResultMetric({ label, value, muted = false, strong = false }: { label: string; value: number | null; muted?: boolean; strong?: boolean }) {
  return <div className="px-2"><p className="text-xs text-muted-foreground">{label}</p><p className={cn("mt-1 font-mono tabular-nums", strong && "font-semibold", muted ? "text-muted-foreground" : value != null && value < 0 ? "text-danger" : "text-success")}>{value == null ? "-" : money(value, { precise: true })}</p></div>
}
