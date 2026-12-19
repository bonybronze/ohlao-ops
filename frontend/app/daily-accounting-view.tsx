"use client"

import { lazy, Suspense, useCallback, useEffect, useMemo, useRef, useState } from "react"
import { Calculator, ChevronDown, ChevronRight, ReceiptText } from "lucide-react"
import { toast } from "sonner"
import { Button } from "@/components/ui/button"
import { useConfirm } from "@/components/ui/confirm-dialog"
import { DateRangePickerPopover, MonthPickerPopover } from "@/components/ui/date-picker"
import { PageHeader } from "@/components/ui/page-header"
import { Segmented } from "@/components/ui/segmented"
import {
  FinanceBreakdownDonutCard,
  FinanceDailyTrendChart,
  type FinanceDailyPoint,
} from "@/components/charts/finance-charts"
import { apiDownload, apiFetch } from "@/lib/api"
import { safeRound4, shanghaiDate, shanghaiMonth } from "@/lib/date"
import { money } from "@/lib/format"
import { useManualQuery } from "@/lib/queries"
import { useManualRefreshTick } from "@/lib/refresh-context"
import { useManualRefresh } from "@/lib/use-manual-refresh"
import { collectRateMonitor } from "@/lib/rate-monitor"
import { retryDailyAccountingStream } from "@/lib/sync-stream"
import type {
  OHLaoBusinessExternalCostSnapshot,
  OHLaoDailyAccountingChannelDetail,
  OHLaoDailyAccountingClosure,
  OHLaoDailyAccountingSnapshot,
  OHLaoDailyAccountingUpstreamStats,
} from "@/lib/api-types"
import {
  accountingValuesDiffer,
  buildChannelDetails,
  canAdoptAccount,
  canManuallyAdoptRaw,
  closureToDraft,
  displayDate,
  frozenAccount,
  hasChannelActivity,
  humanizeCollectionError,
  needsUpstreamCalibration,
  parseAmount,
  percent,
  rangeQuery,
  supportsUpstreamCollection,
  type AccountingDraft,
  type RangeKey,
} from "@/features/ledger/daily-accounting-helpers"
import { DailyAccountingKpiRow } from "@/features/ledger/daily-accounting-kpi-row"
import { ClosedClosuresTableCard, PendingDatesCard } from "@/features/ledger/daily-accounting-tables"
import { DailyAccountingDraftDialog } from "@/features/ledger/daily-accounting-draft-dialog"

const ExternalCostsDrawer = lazy(() =>
  import("@/features/ledger/external-costs-drawer").then((m) => ({
    default: m.ExternalCostsDrawer,
  })),
)

const RANGE_OPTIONS: ReadonlyArray<{ value: RangeKey; label: string }> = [
  { value: "yesterday", label: "昨日" },
  { value: "7d", label: "近7天" },
  { value: "month", label: "单月" },
  { value: "last_month", label: "上月" },
  { value: "30d", label: "近30天" },
  { value: "total", label: "全部" },
  { value: "custom", label: "自定义" },
]

export default function DailyAccountingView() {
  const [range, setRange] = useState<RangeKey>("month")
  const [selectedMonth, setSelectedMonth] = useState(() => shanghaiMonth(0))
  const [customStart, setCustomStart] = useState(() => shanghaiDate(-30))
  const [customEnd, setCustomEnd] = useState(() => shanghaiDate(-1))
  const [draft, setDraft] = useState<AccountingDraft | null>(null)
  const [collecting, setCollecting] = useState(false)
  const [collectingChannelID, setCollectingChannelID] = useState<number | null>(null)
  const [editingChannelID, setEditingChannelID] = useState<number | null>(null)
  const [editingChannelCost, setEditingChannelCost] = useState("")
  const [saving, setSaving] = useState(false)
  const [adoptingRawID, setAdoptingRawID] = useState<number | null>(null)
  const [manualDate, setManualDate] = useState(() => shanghaiDate(-1))
  const [detailsOpen, setDetailsOpen] = useState(false)
  const [externalCostsOpen, setExternalCostsOpen] = useState(false)
  const [externalCostsMounted, setExternalCostsMounted] = useState(false)
  const [chartsExpanded, setChartsExpanded] = useState(true)
  const [retryingDate, setRetryingDate] = useState<string | null>(null)
  const [retryPhase, setRetryPhase] = useState("")
  const detailReqSeqRef = useRef(0)
  const { confirm, dialog: confirmDialog } = useConfirm()

  useEffect(() => {
    if (externalCostsOpen) setExternalCostsMounted(true)
  }, [externalCostsOpen])

  const query = useMemo(
    () => rangeQuery(range, customStart, customEnd, selectedMonth),
    [range, customStart, customEnd, selectedMonth],
  )
  const closuresPath = `/ohlao/daily-accounting-closures?${query}&include_details=false`
  const {
    data: snapshot,
    loading,
    error: closuresError,
    execute: executeClosures,
  } = useManualQuery<OHLaoDailyAccountingSnapshot>(null, "读取历史结账失败")

  const loadClosures = useCallback(() => executeClosures(closuresPath), [closuresPath, executeClosures])

  const manualRefreshTick = useManualRefreshTick()
  const lastManualTickRef = useRef(manualRefreshTick)

  useEffect(() => {
    void loadClosures()
  }, [loadClosures])

  useEffect(() => {
    if (manualRefreshTick === lastManualTickRef.current) return
    lastManualTickRef.current = manualRefreshTick
    void loadClosures()
  }, [manualRefreshTick, loadClosures])

  const { refreshing: headerRefreshing, triggerRefresh } = useManualRefresh({
    onRefresh: loadClosures,
    loading,
    successMessage: "历史日结已刷新",
    errorMessage: "读取历史结账失败",
  })

  async function retryDay(date: string) {
    setRetryingDate(date)
    setRetryPhase("开始补采")
    let terminal = false
    try {
      await retryDailyAccountingStream(date, {
        onEvent: (event) => {
          setRetryPhase(event.message)
          if (event.stage === "done" || event.stage === "error") {
            terminal = true
            if (event.stage === "done") toast.success(event.message)
            else toast.warning(event.message)
          }
        },
      })
      if (!terminal) toast.warning("连接已结束，请查看采集结果后重试")
    } catch (error) {
      toast.error(error instanceof Error ? error.message : "补采连接失败")
    } finally {
      setRetryingDate(null)
      await loadClosures()
    }
  }

  async function collectDay(businessDate: string, recompute = false) {
    if (!businessDate || businessDate >= shanghaiDate(0)) {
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
    const reqSeq = ++detailReqSeqRef.current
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
      if (reqSeq !== detailReqSeqRef.current) return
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
      if (reqSeq !== detailReqSeqRef.current) return
      setDraft(null)
      toast.error(error instanceof Error ? error.message : "采集当日账目失败")
    } finally {
      if (reqSeq === detailReqSeqRef.current) setCollecting(false)
    }
  }

  async function openClosureDetails(item: OHLaoDailyAccountingClosure) {
    setEditingChannelID(null)
    setEditingChannelCost("")
    setDetailsOpen(true)
    setDraft(closureToDraft(item))
    const reqSeq = ++detailReqSeqRef.current
    if ((item.channel_details?.length ?? 0) > 0) return
    setCollecting(true)
    try {
      const full = await apiFetch<OHLaoDailyAccountingClosure>(`/ohlao/daily-accounting-closures/${item.id}`)
      if (reqSeq !== detailReqSeqRef.current) return
      setDraft(closureToDraft(full))
    } catch (error) {
      if (reqSeq !== detailReqSeqRef.current) return
      toast.error(error instanceof Error ? error.message : "读取单日渠道明细失败")
    } finally {
      if (reqSeq === detailReqSeqRef.current) setCollecting(false)
    }
  }

  async function adoptRawSnapshot(item: OHLaoDailyAccountingClosure, source: "frozen" | "latest") {
    const raw = source === "frozen" ? item.raw_snapshot : item.latest_raw_snapshot
    if (!raw || (!canAdoptAccount(raw) && !canManuallyAdoptRaw(raw))) return
    const label = source === "frozen" ? "冻结原始账" : "重采结果"
    const partial = !canAdoptAccount(raw)
    const amount = (value: number) => money(value, { precise: true })
    const warning = partial
      ? `本次采集不完整（已校验 ${raw.verified_channels} 个渠道，${raw.warning_channels} 个渠道有告警）。${humanizeCollectionError(raw.collection_error)}。如已人工核对，可确认采用。`
      : ""
    const ok = await confirm({
      title: `用${label}替换 ${displayDate(item.business_date)} 的核对账？`,
      description: `${warning ? `${warning} ` : ""}客户收入 ${amount(item.customer_revenue)} → ${amount(raw.customer_revenue)}，渠道成本 ${amount(item.channel_cost)} → ${amount(raw.channel_cost)}，外购成本 ${amount(item.external_cost)} → ${amount(raw.external_cost)}，管理员使用 ${amount(item.administrator_cost)} → ${amount(raw.administrator_cost)}，最终利润 ${amount(item.operating_profit)} → ${amount(raw.operating_profit)}。冻结原始账保持不变。`,
      confirmLabel: partial ? `人工确认采用${label}` : `采用${label}`,
      destructive: true,
    })
    if (!ok) return
    setAdoptingRawID(item.id)
    try {
      await apiFetch(`/ohlao/daily-accounting-closures/${item.id}/adopt-raw`, {
        method: "POST",
        body: JSON.stringify({ version: item.version, source, collected_at: raw.collected_at, confirm_partial: partial }),
      })
      toast.success(`${displayDate(item.business_date)} 已采用${label}`)
      await loadClosures()
    } catch (error) {
      toast.error(error instanceof Error ? error.message : `采用${label}失败`)
      await loadClosures()
    } finally {
      setAdoptingRawID(null)
    }
  }

  async function collectUpstreamChannel(channelID: number, force = false) {
    if (!draft || draft.businessDate >= shanghaiDate(0)) {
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
      const collected = (result.items ?? []).find((item) => item.channel_id === channelID)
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
        toast.error(`${channel.channel_name} 校准失败：${humanizeCollectionError(collected.error) || "上游统计采集失败"}`)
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
      const channelDetails = current.channelDetails.map((item) => (
        item.channel_id === channelID
          ? {
              ...item,
              channel_cost: channelCost,
              channel_margin: item.customer_revenue - channelCost,
              cost_source: "manual_confirmed",
              cost_coverage_complete: true,
              collection_error: undefined,
            }
          : item
      ))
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
      anchor.download = `OHLao历史结账-${snapshot?.range_label ?? "导出"}-${shanghaiDate()}.xlsx`
      anchor.click()
      setTimeout(() => URL.revokeObjectURL(url), 1000)
    } catch (error) {
      toast.error(error instanceof Error ? error.message : "导出 Excel 失败")
    }
  }

  const summary = snapshot?.summary
  const closureItems = snapshot?.items ?? []
  const mismatchCount = closureItems.filter(accountingValuesDiffer).length
  const uncollectedRawCount = closureItems.filter((item) => !item.raw_snapshot).length
  const pendingRawByDate = new Map((snapshot?.unconfirmed_raw_attempts ?? []).map((attempt) => [attempt.business_date, attempt]))

  const chartTrendPoints = useMemo<FinanceDailyPoint[]>(() => {
    const items = Array.isArray(snapshot?.items) ? snapshot.items : []
    return items
      .slice()
      .sort((a, b) => (a.business_date ?? "").localeCompare(b.business_date ?? ""))
      .map((item) => ({
        date: (item.business_date ?? "").slice(5),
        revenue: safeRound4(item.customer_revenue),
        cost: safeRound4((item.channel_cost ?? 0) + (item.external_cost ?? 0)),
        channelCost: safeRound4(item.channel_cost),
        externalCost: safeRound4(item.external_cost),
        adminCost: safeRound4(item.administrator_cost),
        profit: safeRound4(item.operating_profit),
        profitRate: item.profit_rate ?? null,
        mismatch: accountingValuesDiffer(item),
      }))
  }, [snapshot?.items])

  const reconciliationDots = useMemo<Array<"success" | "warning" | "danger" | "idle">>(() => {
    const rows = (snapshot?.items ?? []).slice().sort((a, b) => a.business_date.localeCompare(b.business_date))
    if (rows.length === 0) return []
    return rows.slice(-12).map((item) => {
      if (!frozenAccount(item)) return "warning"
      return accountingValuesDiffer(item) ? "danger" : "success"
    })
  }, [snapshot?.items])

  return (
    <div className="space-y-4">
      <PageHeader
        icon={<Calculator className="size-4" />}
        title="历史日结对账"
        description="核对已确认日账、冻结原始账与外购成本"
        filters={(
          <>
            <Segmented
              value={range}
              onValueChange={setRange}
              options={RANGE_OPTIONS}
              ariaLabel="历史账本时间范围"
            />
            {range === "month" ? (
              <MonthPickerPopover
                ariaLabel="核账月份"
                value={selectedMonth}
                maxMonth={shanghaiMonth(0)}
                onChange={setSelectedMonth}
              />
            ) : null}
            {range === "custom" ? (
              <DateRangePickerPopover
                ariaLabel="历史账本自定义日期"
                start={customStart}
                end={customEnd}
                maxDate={shanghaiDate(-1)}
                onChange={(nextStart, nextEnd) => {
                  setCustomStart(nextStart)
                  setCustomEnd(nextEnd)
                }}
              />
            ) : null}
          </>
        )}
        actions={(
          <Button
            type="button"
            variant="outline"
            size="sm"
            className="h-8 gap-1.5 rounded-[var(--ui-radius)]"
            onClick={() => setExternalCostsOpen(true)}
          >
            <ReceiptText className="size-3.5" />外购成本流水
          </Button>
        )}
        onRefresh={() => void triggerRefresh()}
        refreshing={headerRefreshing}
        refreshLabel="刷新账本"
        refreshLoadingLabel="读取中"
      />

      {closuresError ? (
        <div role="alert" className="rounded-[var(--ui-radius)] border border-danger/30 bg-danger/5 px-3 py-2 text-xs text-danger">
          {closuresError}
        </div>
      ) : null}

      <DailyAccountingKpiRow
        summary={summary}
        rangeLabel={snapshot?.range_label}
        onOpenExternalCosts={() => setExternalCostsOpen(true)}
      />

      {closureItems.length > 0 ? (
        <section className="space-y-2.5">
          <div className="flex items-center justify-between gap-2">
            <div className="flex items-center gap-2 text-xs text-muted-foreground">
              <span className="font-medium text-foreground">历史日结可视化总览</span>
              <span>已结账 {closureItems.length} 天 · 一致 {Math.max(closureItems.length - mismatchCount - uncollectedRawCount, 0)} · 不一致 {mismatchCount}</span>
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

      <PendingDatesCard
        pendingDates={snapshot?.pending_dates ?? []}
        pendingRawByDate={pendingRawByDate}
        retryingDate={retryingDate}
        retryPhase={retryPhase}
        collecting={collecting}
        onRetryDay={(date) => void retryDay(date)}
        onCollectDay={(date) => void collectDay(date)}
      />

      <ClosedClosuresTableCard
        items={closureItems}
        loading={loading}
        collecting={collecting}
        retryingDate={retryingDate}
        retryPhase={retryPhase}
        adoptingRawID={adoptingRawID}
        mismatchCount={mismatchCount}
        uncollectedRawCount={uncollectedRawCount}
        manualDate={manualDate}
        onManualDateChange={setManualDate}
        onCollectDay={(date, recompute) => void collectDay(date, recompute)}
        onRetryDay={(date) => void retryDay(date)}
        onAdoptRaw={(item, source) => void adoptRawSnapshot(item, source)}
        onOpenDetails={(item) => void openClosureDetails(item)}
        onExport={() => void exportClosedRows()}
      />

      <DailyAccountingDraftDialog
        draft={draft}
        collecting={collecting}
        saving={saving}
        detailsOpen={detailsOpen}
        collectingChannelID={collectingChannelID}
        editingChannelID={editingChannelID}
        editingChannelCost={editingChannelCost}
        onDetailsOpenChange={setDetailsOpen}
        onDraftChange={setDraft}
        onEditingChannelCostChange={setEditingChannelCost}
        onStartEditingChannel={startEditingChannel}
        onConfirmChannelDetail={confirmChannelDetail}
        onCollectUpstreamChannel={(id, force) => void collectUpstreamChannel(id, force)}
        onSaveDraft={() => void saveDraft()}
        onClose={() => {
          setDraft(null)
          setEditingChannelID(null)
          setEditingChannelCost("")
        }}
      />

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
