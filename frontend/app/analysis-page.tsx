"use client"

import { useEffect, useMemo, useRef, useState } from "react"
import { Link } from "react-router-dom"
import { toast } from "sonner"
import { ChartNoAxesCombined, Download, ReceiptText, RefreshCw } from "lucide-react"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card"
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table"
import {
  ChannelCompareBarChart,
  FinanceBreakdownDonutCard,
  FinanceDailyTrendChart,
  type FinanceDailyPoint,
} from "@/components/charts/finance-charts"
import { InstanceDataNotice } from "@/components/monitor/instance-data-notice"
import { Sub2APIRequiredNotice } from "@/components/monitor/sub2api-required-notice"
import { apiDownload, apiFetch } from "@/lib/api"
import { useChannels, useOHLaoCashflowSummary, useOHLaoRateMonitor, useOwnedSites, useSystemCapabilities } from "@/lib/queries"
import { useTriggerRefresh } from "@/lib/refresh-context"
import { useOpsWorkspace } from "@/lib/ops-workspace-context"
import { syncChannelStream } from "@/lib/sync-stream"
import { channelTypeLabel, money, relativeTime } from "@/lib/format"
import { cn } from "@/lib/utils"
import type {
  ChannelType,
  OHLaoBusinessAnalysisItem,
  OHLaoDailyAccountingSnapshot,
} from "@/lib/api-types"
import {
  buildManagedSites,
  isBillingForSelectedRange,
  isOwnedAccountPoolSite,
  todayDateString,
} from "@/features/operations/shared"
import { TodayOperationsDashboard } from "@/features/ledger/today-dashboard"

type AnalysisRangeKey = "today" | "7d" | "month" | "last_month" | "custom"

function shanghaiDate(offsetDays = 0) {
  const d = new Date()
  d.setDate(d.getDate() + offsetDays)
  return d.toLocaleDateString("en-CA", { timeZone: "Asia/Shanghai" })
}

function shanghaiMonth() {
  return shanghaiDate(0).slice(0, 7)
}

function buildClosureQuery(range: Exclude<AnalysisRangeKey, "today">, customStart: string, customEnd: string) {
  const params = new URLSearchParams({ include_details: "false" })
  if (range === "7d") {
    params.set("range", "custom")
    params.set("start", shanghaiDate(-7))
    params.set("end", shanghaiDate(-1))
  } else if (range === "month") {
    params.set("range", "month")
    params.set("month", shanghaiMonth())
  } else if (range === "last_month") {
    params.set("range", "last_month")
  } else {
    params.set("range", "custom")
    params.set("start", customStart)
    params.set("end", customEnd)
  }
  return params.toString()
}

function percentText(value?: number) {
  if (value == null || !Number.isFinite(value)) return "—"
  return `${(value * 100).toFixed(1)}%`
}

export default function AnalysisPage() {
  const { isMainInstance, selectedInstanceID, selectInstance } = useOpsWorkspace()
  const capabilities = useSystemCapabilities()
  const channels = useChannels()
  const ownedSites = useOwnedSites()
  const refresh = useTriggerRefresh()

  const [analysisRange, setAnalysisRange] = useState<AnalysisRangeKey>("today")
  const [customStart, setCustomStart] = useState(() => shanghaiDate(-14))
  const [customEnd, setCustomEnd] = useState(() => shanghaiDate(-1))
  const [historySnapshot, setHistorySnapshot] = useState<OHLaoDailyAccountingSnapshot | null>(null)
  const [historyLoading, setHistoryLoading] = useState(false)
  const [historyError, setHistoryError] = useState<string | null>(null)
  const [manualRefreshing, setManualRefreshing] = useState(false)
  const [collectingChannelID, setCollectingChannelID] = useState<number | null>(null)
  const refreshFeedbackTimer = useRef<number | null>(null)

  const allChannels = channels.data ?? []
  const siteList = ownedSites.data ?? []
  const accountPoolSites = useMemo(() => siteList.filter(isOwnedAccountPoolSite), [siteList])
  const managedSites = useMemo(() => buildManagedSites(siteList, allChannels), [siteList, allChannels])
  const selectedSite = managedSites.find((site) => site.id === selectedInstanceID) ?? managedSites[0]
  const siteScopedChannels = selectedSite?.channels ?? []
  const siteScopedChannelIDs = useMemo(() => siteScopedChannels.map((channel) => channel.id), [siteScopedChannels])
  const sub2Connected = capabilities.data ? capabilities.data.sub2api_connected : true

  const rateMonitorChannelIDs =
    analysisRange === "today" && isMainInstance && sub2Connected
      ? selectedSite?.id === "main"
        ? []
        : siteScopedChannelIDs.length > 0
          ? siteScopedChannelIDs
          : null
      : null

  const today = todayDateString()
  const rateMonitor = useOHLaoRateMonitor(rateMonitorChannelIDs, "today", today, today, "business")
  const cashflow = useOHLaoCashflowSummary(analysisRange, customStart, customEnd, "", true)
  const isRateMonitorCurrent = rateMonitor.data
    ? isBillingForSelectedRange(rateMonitor.data.billing, "today", today, today)
    : false
  const currentRateMonitor = isRateMonitorCurrent ? rateMonitor.data : null
  const rateMonitorLoading = rateMonitor.loading || Boolean(rateMonitor.data && !isRateMonitorCurrent && !rateMonitor.error)
  const topRefreshLoading =
    analysisRange === "today"
      ? manualRefreshing || channels.loading || ownedSites.loading || rateMonitorLoading || rateMonitor.refreshing
      : manualRefreshing || historyLoading
  const billing = currentRateMonitor?.has_snapshot ? currentRateMonitor.billing : undefined

  const historyQuery = useMemo(
    () => (analysisRange === "today" ? null : buildClosureQuery(analysisRange, customStart, customEnd)),
    [analysisRange, customEnd, customStart],
  )

  async function loadHistory(query: string) {
    setHistoryLoading(true)
    setHistoryError(null)
    try {
      const data = await apiFetch<OHLaoDailyAccountingSnapshot>(`/ohlao/daily-accounting-closures?${query}`)
      setHistorySnapshot(data)
    } catch (error) {
      setHistoryError(error instanceof Error ? error.message : "读取历史经营数据失败")
    } finally {
      setHistoryLoading(false)
    }
  }

  useEffect(() => {
    if (!isMainInstance || !sub2Connected || !historyQuery) return
    void loadHistory(historyQuery)
  }, [historyQuery, isMainInstance, sub2Connected])

  useEffect(() => {
    if (ownedSites.loading || channels.loading) return
    if (!managedSites.some((site) => site.id === selectedInstanceID)) selectInstance("main")
  }, [channels.loading, managedSites, ownedSites.loading, selectInstance, selectedInstanceID])

  useEffect(() => {
    return () => {
      if (refreshFeedbackTimer.current) window.clearTimeout(refreshFeedbackTimer.current)
    }
  }, [])

  const trendPoints = useMemo<FinanceDailyPoint[]>(() => {
    const items = historySnapshot?.items ?? []
    return items
      .slice()
      .sort((a, b) => a.business_date.localeCompare(b.business_date))
      .map((item) => ({
        date: item.business_date.slice(5),
        revenue: Number(item.customer_revenue.toFixed(4)),
        cost: Number((item.channel_cost + item.external_cost).toFixed(4)),
        channelCost: Number(item.channel_cost.toFixed(4)),
        externalCost: Number(item.external_cost.toFixed(4)),
        adminCost: Number(item.administrator_cost.toFixed(4)),
        profit: Number(item.operating_profit.toFixed(4)),
        profitRate: item.profit_rate ?? null,
      }))
  }, [historySnapshot?.items])

  if (!isMainInstance) {
    return (
      <div className="space-y-3">
        <InstanceDataNotice
          title="当前副站尚未接入独立经营分析"
          detail={`当前选择的实例（${selectedInstanceID}）不会回退展示 Sub2API 主站的经营分析。接入副站账本后，这里会显示副站自己的经营利润看板。`}
        />
      </div>
    )
  }

  if (capabilities.data && !capabilities.data.sub2api_connected) {
    return <Sub2APIRequiredNotice feature="经营毛利分析" />
  }

  async function refreshAll() {
    if (manualRefreshing) return
    if (refreshFeedbackTimer.current) {
      window.clearTimeout(refreshFeedbackTimer.current)
      refreshFeedbackTimer.current = null
    }
    setManualRefreshing(true)
    try {
      if (analysisRange === "today") {
        await rateMonitor.forceRefetchNow()
        await cashflow.forceRefetch().catch(() => {})
        refresh()
      } else if (historyQuery) {
        await loadHistory(historyQuery)
        await cashflow.forceRefetch().catch(() => {})
      }
      const refreshedAt = new Date().toLocaleTimeString("zh-CN", {
        hour: "2-digit",
        minute: "2-digit",
        second: "2-digit",
        hour12: false,
        timeZone: "Asia/Shanghai",
      })
      toast.success(`经营分析已刷新 · ${refreshedAt}`)
    } catch (error) {
      toast.error(error instanceof Error ? error.message : "经营分析刷新失败")
    } finally {
      setManualRefreshing(false)
    }
  }

  async function recollectChannel(item: OHLaoBusinessAnalysisItem) {
    if (item.channel_id <= 0 || collectingChannelID != null) return
    setCollectingChannelID(item.channel_id)
    let failure = ""
    try {
      await syncChannelStream(item.channel_id, {
        onEvent: (event) => {
          if (event.stage === "error" || event.ok === false) failure = event.message || "采集失败"
        },
      })
      if (failure) throw new Error(failure)
      channels.refetch()
      await rateMonitor.forceRefetchNow()
      toast.success(`${item.channel_name} 采集完成`)
    } catch (error) {
      toast.error(`${item.channel_name} 采集失败：${error instanceof Error ? error.message : "未知错误"}`)
    } finally {
      setCollectingChannelID(null)
    }
  }

  async function exportHistoryExcel() {
    if (!historyQuery || (historySnapshot?.items.length ?? 0) === 0) return
    try {
      const blob = await apiDownload(`/ohlao/daily-accounting-closures.xlsx?${historyQuery}`)
      const url = URL.createObjectURL(blob)
      const anchor = document.createElement("a")
      anchor.href = url
      anchor.download = `OHLao经营分析-${historySnapshot?.range_label ?? analysisRange}-${shanghaiDate()}.xlsx`
      anchor.click()
      setTimeout(() => URL.revokeObjectURL(url), 1000)
    } catch (error) {
      toast.error(error instanceof Error ? error.message : "导出 Excel 失败")
    }
  }

  const summary = historySnapshot?.summary
  const channelSummary = historySnapshot?.channel_summary ?? []
  const maxChannelAbsMargin = Math.max(...channelSummary.map((item) => Math.abs(item.channel_margin)), 1)

  const accrualRevenue = analysisRange === "today"
    ? (billing?.today_user_billed_cost ?? billing?.today_billed_cost ?? 0)
    : (summary?.customer_revenue ?? 0)
  const accrualCost = analysisRange === "today"
    ? (billing?.today_actual_cost ?? 0)
    : ((summary?.channel_cost ?? 0) + (summary?.external_cost ?? 0))
  const accrualProfit = analysisRange === "today"
    ? (billing?.today_profit ?? 0)
    : (summary?.operating_profit ?? 0)
  const accrualMarginRate = accrualRevenue > 0 ? accrualProfit / accrualRevenue : null
  const cashflowData = cashflow.data
  const discountSavings = Math.max(
    (cashflowData?.cash_out.raw_channel_recharge ?? 0) - (cashflowData?.cash_out.discounted_channel_recharge ?? 0),
    0,
  )

  return (
    <div className="space-y-4">
      <div className="flex flex-wrap items-center justify-between gap-3 border-b border-border/70 pb-3">
        <div className="flex flex-wrap items-center gap-2">
          <div className="flex items-center gap-2 text-sm font-semibold text-foreground">
            <ChartNoAxesCombined className="size-4 text-brand" />
            <span>渠道经营分析</span>
          </div>
          <div className="flex flex-wrap items-center gap-1 rounded-[var(--ui-radius)] border border-border/70 bg-muted/25 p-0.5">
            {(
              [
                ["today", "今日实时"],
                ["7d", "近7天"],
                ["month", "本月"],
                ["last_month", "上月"],
                ["custom", "自定义"],
              ] as Array<[AnalysisRangeKey, string]>
            ).map(([value, label]) => (
              <Button
                key={value}
                type="button"
                size="sm"
                variant={analysisRange === value ? "default" : "ghost"}
                className="h-7 rounded-[calc(var(--ui-radius)-2px)] px-2.5 text-xs"
                onClick={() => setAnalysisRange(value)}
              >
                {label}
              </Button>
            ))}
          </div>
          {analysisRange === "custom" ? (
            <div className="flex items-center gap-1.5">
              <input
                type="date"
                aria-label="分析开始日期"
                value={customStart}
                max={customEnd}
                onChange={(e) => setCustomStart(e.target.value)}
                className="h-8 rounded-[var(--ui-radius)] border border-input bg-background px-2 text-xs"
              />
              <span className="text-xs text-muted-foreground">至</span>
              <input
                type="date"
                aria-label="分析结束日期"
                value={customEnd}
                min={customStart}
                max={shanghaiDate(-1)}
                onChange={(e) => setCustomEnd(e.target.value)}
                className="h-8 rounded-[var(--ui-radius)] border border-input bg-background px-2 text-xs"
              />
            </div>
          ) : null}
        </div>
        <div className="flex flex-wrap items-center gap-2">
          {analysisRange !== "today" ? (
            <Button
              type="button"
              variant="outline"
              size="sm"
              className="h-9 gap-1.5"
              onClick={() => void exportHistoryExcel()}
              disabled={!historySnapshot || historySnapshot.items.length === 0 || historyLoading}
            >
              <Download className="size-3.5" />
              导出 Excel
            </Button>
          ) : null}
          <Button asChild variant="outline" size="sm" className="h-9 gap-1.5">
            <Link to="/ledger">
              <ReceiptText className="size-3.5" />
              前往财务核账
            </Link>
          </Button>
          <Button variant="outline" size="sm" className="h-9 min-w-24 gap-1.5" onClick={refreshAll} disabled={topRefreshLoading} aria-busy={topRefreshLoading}>
            <RefreshCw className={cn("size-3.5", topRefreshLoading ? "animate-spin" : "")} />
            {topRefreshLoading ? "刷新中" : "刷新"}
          </Button>
        </div>
      </div>

      <section aria-label="双轨经营对照" className="grid grid-cols-1 gap-3 lg:grid-cols-2">
        <Card className="ops-dual-track-card py-0">
          <CardHeader className="flex flex-row items-center justify-between border-b border-border/70 px-4 py-2.5">
            <div>
              <CardTitle className="text-sm font-semibold">消耗核算口径</CardTitle>
              <p className="mt-0.5 text-[11px] text-muted-foreground">按实际 API 调用计费收入与上游消耗成本核算毛利</p>
            </div>
            <Badge variant="outline" className="text-[11px] whitespace-nowrap shrink-0">Accrual / Usage</Badge>
          </CardHeader>
          <CardContent className="space-y-2.5 px-4 py-3">
            <div className="grid grid-cols-3 gap-3">
              <div>
                <p className="text-[11px] text-muted-foreground">消耗计费收入</p>
                <p className="mt-1 font-mono text-base font-semibold text-brand tabular-nums">
                  {money(accrualRevenue, { precise: true })}
                </p>
              </div>
              <div>
                <p className="text-[11px] text-muted-foreground">消耗对应成本</p>
                <p className="mt-1 font-mono text-base font-semibold text-warning tabular-nums">
                  {money(accrualCost, { precise: true })}
                </p>
              </div>
              <div>
                <p className="text-[11px] text-muted-foreground">账面毛利</p>
                <p className={cn("mt-1 font-mono text-base font-semibold tabular-nums", accrualProfit < 0 ? "text-danger" : "text-success")}>
                  {money(accrualProfit, { precise: true })}
                </p>
                {accrualMarginRate != null ? (
                  <p className="text-[10px] text-muted-foreground">毛利率 {percentText(accrualMarginRate)}</p>
                ) : null}
              </div>
            </div>
            {accrualRevenue > 0 || accrualCost > 0 ? (
              <div className="flex h-1.5 w-full overflow-hidden rounded-full bg-muted/50" aria-hidden="true">
                <span
                  className="h-full bg-warning/80 transition-all"
                  style={{ width: `${Math.min(100, Math.round((accrualCost / Math.max(accrualRevenue, accrualCost, 0.01)) * 100))}%` }}
                />
                {accrualProfit > 0 ? (
                  <span
                    className="h-full bg-success/80 transition-all"
                    style={{ width: `${Math.max(0, Math.round((accrualProfit / Math.max(accrualRevenue, 0.01)) * 100))}%` }}
                  />
                ) : null}
              </div>
            ) : null}
          </CardContent>
        </Card>

        <Card className="ops-dual-track-card py-0">
          <CardHeader className="flex flex-row items-center justify-between border-b border-border/70 px-4 py-2.5">
            <div>
              <CardTitle className="text-sm font-semibold">现金收支口径</CardTitle>
              <p className="mt-0.5 text-[11px] text-muted-foreground">客户订单实收现金 vs 渠道折后实付充值与外购支出</p>
            </div>
            <Badge
              variant="outline"
              className={cn(
                "text-[11px] whitespace-nowrap shrink-0",
                cashflowData?.sub2api_connected ? "border-success/40 text-success" : "text-muted-foreground",
              )}
            >
              {cashflowData == null
                ? (cashflow.loading ? "加载中" : "待刷新")
                : cashflowData.sub2api_connected
                  ? "Cashflow · 折后实付"
                  : "Sub2API 未连 · 仅统计实付"}
            </Badge>
          </CardHeader>
          <CardContent className="space-y-2.5 px-4 py-3">
            <div className="grid grid-cols-3 gap-3">
              <div>
                <p className="text-[11px] text-muted-foreground">实收现金（含订阅）</p>
                <p className="mt-1 font-mono text-base font-semibold text-brand tabular-nums">
                  {cashflowData ? money(cashflowData.cash_in.total_revenue, { precise: true }) : "—"}
                </p>
                {cashflowData ? (
                  <p className="text-[10px] text-muted-foreground">
                    余额 {money(cashflowData.cash_in.balance_recharge_revenue)} · 订阅 {money(cashflowData.cash_in.subscription_revenue)}
                  </p>
                ) : null}
              </div>
              <div>
                <p className="text-[11px] text-muted-foreground">折后实付支出</p>
                <p className="mt-1 font-mono text-base font-semibold text-warning tabular-nums">
                  {cashflowData ? money(cashflowData.cash_out.total_paid, { precise: true }) : "—"}
                </p>
                {cashflowData ? (
                  <p className="text-[10px] text-muted-foreground">
                    折后充值 {money(cashflowData.cash_out.discounted_channel_recharge)}
                    {discountSavings > 0.005 ? `（省 ${money(discountSavings)}）` : ""}
                    {cashflowData.cash_out.external_purchase_cost > 0 ? ` + 外购 ${money(cashflowData.cash_out.external_purchase_cost)}` : ""}
                  </p>
                ) : null}
              </div>
              <div>
                <p className="text-[11px] text-muted-foreground">净现金流结余</p>
                <p
                  className={cn(
                    "mt-1 font-mono text-base font-semibold tabular-nums",
                    (cashflowData?.net_cashflow ?? 0) < 0 ? "text-danger" : "text-success",
                  )}
                >
                  {cashflowData ? money(cashflowData.net_cashflow, { precise: true }) : "—"}
                </p>
                {cashflowData ? (
                  <p className="text-[10px] text-muted-foreground">
                    收款 {cashflowData.cash_in.total_orders} 笔 · 充值 {cashflowData.cash_out.recharge_records} 笔
                  </p>
                ) : null}
              </div>
            </div>
            {cashflowData && (cashflowData.cash_in.total_revenue > 0 || cashflowData.cash_out.total_paid > 0) ? (
              <div className="flex h-1.5 w-full overflow-hidden rounded-full bg-muted/50" aria-hidden="true">
                <span
                  className="h-full bg-warning/80 transition-all"
                  style={{
                    width: `${Math.min(100, Math.round((cashflowData.cash_out.total_paid / Math.max(cashflowData.cash_in.total_revenue, cashflowData.cash_out.total_paid, 0.01)) * 100))}%`,
                  }}
                />
                {cashflowData.net_cashflow > 0 ? (
                  <span
                    className="h-full bg-success/80 transition-all"
                    style={{
                      width: `${Math.max(0, Math.round((cashflowData.net_cashflow / Math.max(cashflowData.cash_in.total_revenue, 0.01)) * 100))}%`,
                    }}
                  />
                ) : null}
              </div>
            ) : null}
          </CardContent>
        </Card>
      </section>

      {analysisRange === "today" ? (
        <>
          <div role="status" className="flex flex-wrap items-center gap-2 text-xs text-muted-foreground">
            {rateMonitor.error ? (
              <span className="text-warning">采集失败：{rateMonitor.error}</span>
            ) : rateMonitor.refreshing ? (
              <span className="inline-flex items-center gap-1.5">
                <RefreshCw className="size-3 animate-spin" />
                {currentRateMonitor?.has_snapshot ? "后台更新中" : "正在首次采集"}
              </span>
            ) : null}
            {currentRateMonitor?.has_snapshot ? <span>数据采集于 {relativeTime(currentRateMonitor.generated_at)}</span> : null}
            {rateMonitor.error ? (
              <Button variant="outline" size="sm" className="h-6 px-2 text-xs" onClick={rateMonitor.forceRefetch} disabled={rateMonitor.refreshing}>
                重试采集
              </Button>
            ) : null}
          </div>
          <TodayOperationsDashboard
            businessChannels={currentRateMonitor?.business_channels ?? []}
            billing={billing}
            ownedPoolSites={accountPoolSites}
            loading={rateMonitorLoading}
            collectingChannelID={collectingChannelID}
            onRecollect={recollectChannel}
          />
        </>
      ) : (
        <div className="space-y-4">
          {historyError ? (
            <div role="alert" className="rounded-[var(--ui-radius)] border border-danger/30 bg-danger/5 px-3 py-2 text-xs text-danger">
              {historyError}
            </div>
          ) : null}

          <div className="grid grid-cols-2 gap-2 lg:grid-cols-5">
            <Card className="rounded-[var(--ui-panel-radius)] border-border/70 py-0 shadow-none">
              <CardContent className="p-3">
                <p className="text-xs text-muted-foreground">已结账天数</p>
                <p className="mt-1.5 font-mono text-lg font-semibold tabular-nums">
                  {historyLoading && !historySnapshot ? "—" : `${summary?.confirmed_days ?? 0} 天`}
                </p>
                <p className="mt-1 text-[11px] text-muted-foreground">
                  {(historySnapshot?.pending_dates.length ?? 0) > 0
                    ? `另有 ${historySnapshot?.pending_dates.length} 天待核对`
                    : `${historySnapshot?.range_label ?? "历史周期"}完整已结`}
                </p>
              </CardContent>
            </Card>
            <Card className="rounded-[var(--ui-panel-radius)] border-border/70 py-0 shadow-none">
              <CardContent className="p-3">
                <p className="text-xs text-muted-foreground">客户收入</p>
                <p className="mt-1.5 font-mono text-lg font-semibold text-brand tabular-nums">
                  {historyLoading && !historySnapshot ? "—" : money(summary?.customer_revenue ?? 0, { precise: true })}
                </p>
                <p className="mt-1 text-[11px] text-muted-foreground">已排除管理员用量</p>
              </CardContent>
            </Card>
            <Card className="rounded-[var(--ui-panel-radius)] border-border/70 py-0 shadow-none">
              <CardContent className="p-3">
                <p className="text-xs text-muted-foreground">渠道采购成本</p>
                <p className="mt-1.5 font-mono text-lg font-semibold text-warning tabular-nums">
                  {historyLoading && !historySnapshot ? "—" : money(summary?.channel_cost ?? 0, { precise: true })}
                </p>
                <p className="mt-1 text-[11px] text-muted-foreground">日结确认上游扣款</p>
              </CardContent>
            </Card>
            <Card className="rounded-[var(--ui-panel-radius)] border-border/70 py-0 shadow-none">
              <CardContent className="p-3">
                <p className="text-xs text-muted-foreground">外购成本</p>
                <p className="mt-1.5 font-mono text-lg font-semibold tabular-nums">
                  {historyLoading && !historySnapshot ? "—" : money(summary?.external_cost ?? 0, { precise: true })}
                </p>
                <p className="mt-1 text-[11px] text-muted-foreground">人工登记月租/买号等费用</p>
              </CardContent>
            </Card>
            <Card className="rounded-[var(--ui-panel-radius)] border-border/70 py-0 shadow-none">
              <CardContent className="p-3">
                <p className="text-xs text-muted-foreground">经营净利润</p>
                <p className={cn("mt-1.5 font-mono text-lg font-semibold tabular-nums", (summary?.operating_profit ?? 0) < 0 ? "text-danger" : "text-success")}>
                  {historyLoading && !historySnapshot ? "—" : money(summary?.operating_profit ?? 0, { precise: true })}
                </p>
                <p className="mt-1 text-[11px] text-muted-foreground">综合毛利率 {percentText(summary?.profit_rate)}</p>
              </CardContent>
            </Card>
          </div>

          <div className="grid grid-cols-1 gap-3 lg:grid-cols-12">
            <div className="min-w-0 lg:col-span-8">
              <FinanceDailyTrendChart
                title="每日收入、成本与利润趋势"
                subtitle="口径基于已确认日结账本（柱为收支对照，线为净利润与日毛利率 %）。"
                badgeText={`${trendPoints.length} 个交易日`}
                points={trendPoints}
                emptyText={historyLoading ? "正在加载趋势数据..." : "所选周期内暂无已确认日结记录。"}
              />
            </div>
            <div className="min-w-0 lg:col-span-4">
              <FinanceBreakdownDonutCard
                title="账期收支与成本结构"
                subtitle="已确认日结收入构成与费用占比"
                centerLabel="综合毛利率"
                centerValue={percentText(summary?.profit_rate)}
                centerTone={(summary?.operating_profit ?? 0) < 0 ? "danger" : "success"}
                slices={[
                  { name: "经营净利润", value: Math.max(summary?.operating_profit ?? 0, 0), color: "var(--success)" },
                  { name: "渠道采购成本", value: Math.max(summary?.channel_cost ?? 0, 0), color: "var(--warning)" },
                  { name: "外购成本", value: Math.max(summary?.external_cost ?? 0, 0), color: "var(--chart-4)" },
                  { name: "管理员用量", value: Math.max(summary?.administrator_cost ?? 0, 0), color: "var(--chart-3)" },
                ]}
              />
            </div>
          </div>

          {channelSummary.length > 0 ? (
            <ChannelCompareBarChart
              title="渠道累计毛利分布"
              subtitle="按净毛利总额横向呈现盈利主力与亏损渠道（Top 10）"
              badgeText={`${channelSummary.length} 个渠道`}
              mode="margin_rank"
              primaryLabel="客户收入"
              secondaryLabel="渠道成本"
              data={channelSummary
                .slice()
                .sort((a, b) => Math.abs(b.channel_margin) - Math.abs(a.channel_margin))
                .slice(0, 10)
                .map((ch) => ({
                  name: ch.channel_name,
                  primary: Number(ch.customer_revenue.toFixed(4)),
                  secondary: Number(ch.channel_cost.toFixed(4)),
                  margin: Number(ch.channel_margin.toFixed(4)),
                  profitRate: ch.profit_rate ?? null,
                }))}
            />
          ) : null}

          <Card className="rounded-[var(--ui-panel-radius)] border-border/70 py-0 shadow-none">
            <CardHeader className="flex flex-row items-center justify-between border-b border-border/70 px-4 py-3">
              <div>
                <CardTitle className="text-sm font-semibold">渠道累计毛利排行</CardTitle>
                <p className="mt-0.5 text-xs text-muted-foreground">按渠道价差毛利从高到低排序，辅助判断高毛利主力与倒挂渠道。</p>
              </div>
              <Badge variant="outline" className="text-xs text-muted-foreground">{channelSummary.length} 个渠道</Badge>
            </CardHeader>
            <CardContent className="overflow-x-auto p-0">
              <Table className="min-w-[820px]">
                <TableHeader className="bg-muted/35">
                  <TableRow>
                    <TableHead className="pl-4">渠道</TableHead>
                    <TableHead className="text-right">活跃天数</TableHead>
                    <TableHead className="text-right">请求次数</TableHead>
                    <TableHead className="text-right">客户收入</TableHead>
                    <TableHead className="text-right">渠道成本</TableHead>
                    <TableHead className="text-right">渠道毛利</TableHead>
                    <TableHead className="pr-4 text-right">毛利率</TableHead>
                  </TableRow>
                </TableHeader>
                <TableBody>
                  {channelSummary.map((ch) => (
                    <TableRow key={`${ch.channel_id}-${ch.channel_name}`}>
                      <TableCell className="pl-4">
                        <p className="font-medium">{ch.channel_name}</p>
                        {ch.channel_type ? <p className="text-[11px] text-muted-foreground">{channelTypeLabel(ch.channel_type as ChannelType)}</p> : null}
                      </TableCell>
                      <TableCell className="text-right font-mono text-xs tabular-nums">{ch.days} 天</TableCell>
                      <TableCell className="text-right font-mono text-xs tabular-nums">{ch.requests.toLocaleString()}</TableCell>
                      <TableCell className="text-right font-mono text-xs tabular-nums">{money(ch.customer_revenue, { precise: true })}</TableCell>
                      <TableCell className="text-right font-mono text-xs tabular-nums">{money(ch.channel_cost, { precise: true })}</TableCell>
                      <TableCell className={cn("text-right font-mono text-xs font-semibold tabular-nums", ch.channel_margin < 0 ? "text-danger" : "text-success")}>
                        <div className="flex flex-col items-end gap-1">
                          <span>{money(ch.channel_margin, { precise: true })}</span>
                          <span className="h-1 w-20 overflow-hidden rounded-full bg-muted/60">
                            <span
                              className={cn("block h-full rounded-full", ch.channel_margin < 0 ? "bg-danger/70" : "bg-success/75")}
                              style={{ width: `${Math.max(Math.round((Math.abs(ch.channel_margin) / maxChannelAbsMargin) * 100), 6)}%` }}
                            />
                          </span>
                        </div>
                      </TableCell>
                      <TableCell className={cn("pr-4 text-right font-mono text-xs font-semibold tabular-nums", ch.channel_margin < 0 ? "text-danger" : "text-success")}>
                        {percentText(ch.profit_rate)}
                      </TableCell>
                    </TableRow>
                  ))}
                  {!historyLoading && channelSummary.length === 0 ? (
                    <TableRow>
                      <TableCell colSpan={7} className="h-24 text-center text-xs text-muted-foreground">当前周期没有可统计的渠道明细。</TableCell>
                    </TableRow>
                  ) : null}
                </TableBody>
              </Table>
            </CardContent>
          </Card>
        </div>
      )}
    </div>
  )
}
