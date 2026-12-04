"use client"

import { useEffect, useMemo, useRef, useState } from "react"
import { Link } from "react-router-dom"
import { toast } from "sonner"
import { ArrowUpRight, ChartNoAxesCombined, Check, Download, ReceiptText, RefreshCw } from "lucide-react"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card"
import { DateRangePickerPopover } from "@/components/ui/date-picker"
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
import { money, relativeTime } from "@/lib/format"
import { cn } from "@/lib/utils"
import type { OHLaoBusinessAnalysisItem, OHLaoDailyAccountingSnapshot } from "@/lib/api-types"
import {
  buildClosureQuery,
  percentText,
  shanghaiDate,
  type AnalysisRangeKey,
} from "@/features/ledger/accounting-range"
import {
  buildManagedSites,
  isBillingForSelectedRange,
  isOwnedAccountPoolSite,
  todayDateString,
} from "@/features/operations/shared"
import { TodayOperationsDashboard } from "@/features/ledger/today-dashboard"

const CASHFLOW_INCLUSIONS_STORAGE_KEY = "ohlao.cashflow.inclusions.v1"

interface CashflowInclusions {
  includeCDK: boolean
  includeAdminManual: boolean
  includeBonus: boolean
}

function safeRound4(value?: number | null) {
  return Number.isFinite(value) ? Number((value as number).toFixed(4)) : 0
}

const DEFAULT_CASHFLOW_INCLUSIONS: CashflowInclusions = {
  includeCDK: true,
  includeAdminManual: true,
  includeBonus: false,
}

function readCashflowInclusions(): CashflowInclusions {
  if (typeof window === "undefined") return DEFAULT_CASHFLOW_INCLUSIONS
  try {
    const raw = window.localStorage.getItem(CASHFLOW_INCLUSIONS_STORAGE_KEY)
    if (!raw) return DEFAULT_CASHFLOW_INCLUSIONS
    const parsed = JSON.parse(raw) as Partial<CashflowInclusions>
    return {
      includeCDK: typeof parsed.includeCDK === "boolean" ? parsed.includeCDK : true,
      includeAdminManual: typeof parsed.includeAdminManual === "boolean" ? parsed.includeAdminManual : true,
      includeBonus: typeof parsed.includeBonus === "boolean" ? parsed.includeBonus : false,
    }
  } catch {
    return DEFAULT_CASHFLOW_INCLUSIONS
  }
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
  const [cashflowInclusions, setCashflowInclusions] = useState<CashflowInclusions>(readCashflowInclusions)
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

  const historyAbortRef = useRef<AbortController | null>(null)
  const mountedRef = useRef(true)

  async function loadHistory(query: string) {
    historyAbortRef.current?.abort()
    const controller = new AbortController()
    historyAbortRef.current = controller
    setHistoryLoading(true)
    setHistoryError(null)
    try {
      const data = await apiFetch<OHLaoDailyAccountingSnapshot>(
        `/ohlao/daily-accounting-closures?${query}`,
        { signal: controller.signal },
      )
      if (controller.signal.aborted || !mountedRef.current) return
      setHistorySnapshot(data)
    } catch (error) {
      if (controller.signal.aborted || !mountedRef.current) return
      setHistoryError(error instanceof Error ? error.message : "读取历史经营数据失败")
    } finally {
      if (!controller.signal.aborted && mountedRef.current) {
        setHistoryLoading(false)
      }
    }
  }

  useEffect(() => {
    if (!isMainInstance || !sub2Connected || !historyQuery) return
    void loadHistory(historyQuery)
    return () => {
      historyAbortRef.current?.abort()
    }
  }, [historyQuery, isMainInstance, sub2Connected])

  useEffect(() => {
    if (ownedSites.loading || channels.loading) return
    if (!managedSites.some((site) => site.id === selectedInstanceID)) selectInstance("main")
  }, [channels.loading, managedSites, ownedSites.loading, selectInstance, selectedInstanceID])

  useEffect(() => {
    mountedRef.current = true
    return () => {
      mountedRef.current = false
      historyAbortRef.current?.abort()
      if (refreshFeedbackTimer.current) window.clearTimeout(refreshFeedbackTimer.current)
    }
  }, [])

  const trendPoints = useMemo<FinanceDailyPoint[]>(() => {
    const items = Array.isArray(historySnapshot?.items) ? historySnapshot.items : []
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
    if (!historyQuery || (historySnapshot?.items?.length ?? 0) === 0) return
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
  const channelSummary = Array.isArray(historySnapshot?.channel_summary) ? historySnapshot.channel_summary : []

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
  const cashIn = cashflowData?.cash_in
  const onlineRevenue = cashIn
    ? (cashIn.online_revenue ?? (cashIn.balance_recharge_revenue + cashIn.subscription_revenue))
    : 0
  const onlineOrders = cashIn
    ? (cashIn.online_orders ?? (cashIn.balance_orders + cashIn.subscription_orders))
    : 0
  const cdkRevenue = cashIn?.cdk_redeem_revenue ?? 0
  const cdkOrders = cashIn?.cdk_redeem_orders ?? 0
  const adminManualRevenue = cashIn?.admin_manual_revenue ?? 0
  const adminManualOrders = cashIn?.admin_manual_orders ?? 0
  const bonusCreditTotal = cashIn?.bonus_credit_total ?? 0
  const bonusCreditRecords = cashIn?.bonus_credit_records ?? 0
  const effectiveCashIn =
    onlineRevenue +
    (cashflowInclusions.includeCDK ? cdkRevenue : 0) +
    (cashflowInclusions.includeAdminManual ? adminManualRevenue : 0) +
    (cashflowInclusions.includeBonus ? bonusCreditTotal : 0)
  const effectiveCashInOrders =
    onlineOrders +
    (cashflowInclusions.includeCDK ? cdkOrders : 0) +
    (cashflowInclusions.includeAdminManual ? adminManualOrders : 0) +
    (cashflowInclusions.includeBonus ? bonusCreditRecords : 0)
  const totalCashOut = cashflowData?.cash_out?.total_paid ?? 0
  const effectiveNetCashflow = effectiveCashIn - totalCashOut
  const discountSavings = Math.max(
    (cashflowData?.cash_out?.raw_channel_recharge ?? 0) - (cashflowData?.cash_out?.discounted_channel_recharge ?? 0),
    0,
  )

  function toggleCashflowInclusion(key: keyof CashflowInclusions) {
    setCashflowInclusions((current) => {
      const next = { ...current, [key]: !current[key] }
      try {
        window.localStorage.setItem(CASHFLOW_INCLUSIONS_STORAGE_KEY, JSON.stringify(next))
      } catch {
        // Ignore storage write errors in restricted privacy contexts.
      }
      return next
    })
  }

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
            <DateRangePickerPopover
              ariaLabel="分析自定义日期范围"
              start={customStart}
              end={customEnd}
              maxDate={shanghaiDate(-1)}
              onChange={(nextStart, nextEnd) => {
                setCustomStart(nextStart)
                setCustomEnd(nextEnd)
              }}
            />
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
              disabled={(historySnapshot?.items?.length ?? 0) === 0 || historyLoading}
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
            </div>
            <Badge variant="outline" className="text-[0.75rem] whitespace-nowrap shrink-0">Accrual / Usage</Badge>
          </CardHeader>
          <CardContent className="space-y-2.5 px-4 py-3">
            <div className="grid grid-cols-3 gap-3">
              <div>
                <p className="text-[0.75rem] text-muted-foreground">消耗计费收入</p>
                <p className="mt-1 font-mono text-base font-semibold text-brand tabular-nums">
                  {money(accrualRevenue, { precise: true })}
                </p>
              </div>
              <div>
                <p className="text-[0.75rem] text-muted-foreground">消耗对应成本</p>
                <p className="mt-1 font-mono text-base font-semibold text-warning tabular-nums">
                  {money(accrualCost, { precise: true })}
                </p>
              </div>
              <div>
                <p className="text-[0.75rem] text-muted-foreground">账面毛利</p>
                <p className={cn("mt-1 font-mono text-base font-semibold tabular-nums", accrualProfit < 0 ? "text-danger" : "text-success")}>
                  {money(accrualProfit, { precise: true })}
                </p>
                {accrualMarginRate != null ? (
                  <p className="text-[0.75rem] text-muted-foreground">毛利率 {percentText(accrualMarginRate)}</p>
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
          <CardHeader className="flex flex-col gap-2 border-b border-border/70 px-4 py-2.5 sm:flex-row sm:items-center sm:justify-between">
            <div>
              <CardTitle className="text-sm font-semibold">现金收支口径</CardTitle>
              <p className="mt-0.5 text-[0.75rem] text-muted-foreground">客户订单/CDK/手动实收 vs 渠道折后实付充值与外购支出</p>
            </div>
            <div className="flex flex-wrap items-center gap-1.5">
              {(
                [
                  { key: "includeCDK", label: "CDK 兑换", amount: cdkRevenue },
                  { key: "includeAdminManual", label: "管理员手动", amount: adminManualRevenue },
                  { key: "includeBonus", label: "赠金", amount: bonusCreditTotal },
                ] as const
              ).map((toggle) => {
                const active = cashflowInclusions[toggle.key]
                return (
                  <button
                    key={toggle.key}
                    type="button"
                    aria-pressed={active}
                    onClick={() => toggleCashflowInclusion(toggle.key)}
                    className={cn(
                      "inline-flex items-center gap-1 rounded-full border px-2 py-0.5 text-[0.75rem] font-medium transition-colors",
                      active
                        ? "border-brand/40 bg-brand/10 text-brand"
                        : "border-dashed border-border bg-transparent text-muted-foreground hover:text-foreground",
                    )}
                  >
                    <Check className={cn("size-3", active ? "opacity-100" : "opacity-30")} />
                    <span>{toggle.label}</span>
                  </button>
                )
              })}
              <Badge
                variant="outline"
                className={cn(
                  "text-[0.75rem] whitespace-nowrap shrink-0",
                  cashflowData?.sub2api_connected ? "border-success/40 text-success" : "text-muted-foreground",
                )}
              >
                {cashflowData == null
                  ? (cashflow.loading ? "加载中" : "待刷新")
                  : cashflowData.sub2api_connected
                    ? "Cashflow · 折后实付"
                    : "Sub2API 未连 · 仅统计实付"}
              </Badge>
            </div>
          </CardHeader>
          <CardContent className="space-y-2.5 px-4 py-3">
            <div className="grid grid-cols-3 gap-3">
              <div>
                <p className="text-[0.75rem] text-muted-foreground">实收现金（含已选入账）</p>
                <p className="mt-1 font-mono text-base font-semibold text-brand tabular-nums">
                  {cashflowData ? money(effectiveCashIn, { precise: true }) : "—"}
                </p>
                {cashflowData ? (
                  <p className="text-[0.75rem] text-muted-foreground">
                    余额 {money(cashflowData.cash_in.balance_recharge_revenue)} · 订阅 {money(cashflowData.cash_in.subscription_revenue)}
                  </p>
                ) : null}
              </div>
              <div>
                <p className="text-[0.75rem] text-muted-foreground">折后实付支出</p>
                <p className="mt-1 font-mono text-base font-semibold text-warning tabular-nums">
                  {cashflowData ? money(totalCashOut, { precise: true }) : "—"}
                </p>
                {cashflowData ? (
                  <p className="text-[0.75rem] text-muted-foreground">
                    折后充值 {money(cashflowData.cash_out.discounted_channel_recharge)}
                    {discountSavings > 0.005 ? `（省 ${money(discountSavings)}）` : ""}
                    {cashflowData.cash_out.external_purchase_cost > 0 ? ` + 外购 ${money(cashflowData.cash_out.external_purchase_cost)}` : ""}
                  </p>
                ) : null}
              </div>
              <div>
                <p className="text-[0.75rem] text-muted-foreground">净现金流结余</p>
                <p
                  className={cn(
                    "mt-1 font-mono text-base font-semibold tabular-nums",
                    effectiveNetCashflow < 0 ? "text-danger" : "text-success",
                  )}
                >
                  {cashflowData ? money(effectiveNetCashflow, { precise: true }) : "—"}
                </p>
                {cashflowData ? (
                  <p className="text-[0.75rem] text-muted-foreground">
                    入账 {effectiveCashInOrders} 笔 · 充值 {cashflowData.cash_out.recharge_records} 笔
                  </p>
                ) : null}
              </div>
            </div>
            {cashflowData ? (
              <div className="grid grid-cols-2 gap-1.5 rounded-md border border-border/60 bg-muted/20 px-2.5 py-1.5 text-[0.75rem] text-muted-foreground sm:grid-cols-4">
                <span>在线支付 {money(onlineRevenue)}（{onlineOrders} 笔）</span>
                <span className={cashflowInclusions.includeCDK ? "text-foreground" : "opacity-60"}>
                  CDK 兑换 {money(cdkRevenue)}（{cdkOrders} 笔）{cashflowInclusions.includeCDK ? "" : "· 未计入"}
                </span>
                <span className={cashflowInclusions.includeAdminManual ? "text-foreground" : "opacity-60"}>
                  管理员手动 {money(adminManualRevenue)}（{adminManualOrders} 笔）{cashflowInclusions.includeAdminManual ? "" : "· 未计入"}
                </span>
                <span
                  className={cashflowInclusions.includeBonus ? "text-foreground" : "opacity-75"}
                  title={`含返现转入 ${money(cashIn?.affiliate_transfer_amount ?? 0)}、满赠 ${money(cashIn?.order_bonus_amount ?? 0)}、优惠码 ${money(cashIn?.promo_bonus_amount ?? 0)}`}
                >
                  赠金 {money(bonusCreditTotal)}（{bonusCreditRecords} 笔）{cashflowInclusions.includeBonus ? "· 已计入" : "· 仅展示"}
                </span>
              </div>
            ) : null}
            {cashflowData && (effectiveCashIn > 0 || totalCashOut > 0) ? (
              <div className="flex h-1.5 w-full overflow-hidden rounded-full bg-muted/50" aria-hidden="true">
                <span
                  className="h-full bg-warning/80 transition-all"
                  style={{
                    width: `${Math.min(100, Math.round((totalCashOut / Math.max(effectiveCashIn, totalCashOut, 0.01)) * 100))}%`,
                  }}
                />
                {effectiveNetCashflow > 0 ? (
                  <span
                    className="h-full bg-success/80 transition-all"
                    style={{
                      width: `${Math.max(0, Math.round((effectiveNetCashflow / Math.max(effectiveCashIn, 0.01)) * 100))}%`,
                    }}
                  />
                ) : null}
              </div>
            ) : null}
          </CardContent>
        </Card>
      </section>

      {analysisRange === "today" ? (
        <div className="space-y-3">
          {rateMonitor.error || rateMonitor.refreshing || currentRateMonitor?.has_snapshot ? (
            <div role="status" className="flex flex-wrap items-center justify-between gap-2 px-0.5 text-xs text-muted-foreground">
              <div className="flex flex-wrap items-center gap-2">
                {rateMonitor.error ? (
                  <span className="text-warning">采集失败：{rateMonitor.error}</span>
                ) : rateMonitor.refreshing ? (
                  <span className="inline-flex items-center gap-1.5">
                    <RefreshCw className="size-3 animate-spin" />
                    {currentRateMonitor?.has_snapshot ? "后台更新中" : "正在首次采集"}
                  </span>
                ) : null}
                {currentRateMonitor?.has_snapshot ? (
                  <span title="实时数据持续变化，不含外购号池/月度分摊成本；正式入账请以财务核账日结为准">
                    实时看板 · 数据采集于 {relativeTime(currentRateMonitor.generated_at)}
                  </span>
                ) : null}
              </div>
              {rateMonitor.error ? (
                <Button variant="outline" size="sm" className="h-6 px-2 text-xs" onClick={rateMonitor.forceRefetch} disabled={rateMonitor.refreshing}>
                  重试采集
                </Button>
              ) : null}
            </div>
          ) : null}
          <TodayOperationsDashboard
            businessChannels={currentRateMonitor?.business_channels ?? []}
            billing={billing}
            ownedPoolSites={accountPoolSites}
            loading={rateMonitorLoading}
            collectingChannelID={collectingChannelID}
            onRecollect={recollectChannel}
          />
        </div>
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
                <p className="mt-1 text-[0.75rem] text-muted-foreground">
                  {(historySnapshot?.pending_dates?.length ?? 0) > 0
                    ? `另有 ${historySnapshot?.pending_dates?.length ?? 0} 天待核对`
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
                <p className="mt-1 text-[0.75rem] text-muted-foreground">已排除管理员用量</p>
              </CardContent>
            </Card>
            <Card className="rounded-[var(--ui-panel-radius)] border-border/70 py-0 shadow-none">
              <CardContent className="p-3">
                <p className="text-xs text-muted-foreground">渠道采购成本</p>
                <p className="mt-1.5 font-mono text-lg font-semibold text-warning tabular-nums">
                  {historyLoading && !historySnapshot ? "—" : money(summary?.channel_cost ?? 0, { precise: true })}
                </p>
                <p className="mt-1 text-[0.75rem] text-muted-foreground">日结确认上游扣款</p>
              </CardContent>
            </Card>
            <Card className="rounded-[var(--ui-panel-radius)] border-border/70 py-0 shadow-none">
              <CardContent className="p-3">
                <p className="text-xs text-muted-foreground">外购成本</p>
                <p className="mt-1.5 font-mono text-lg font-semibold tabular-nums">
                  {historyLoading && !historySnapshot ? "—" : money(summary?.external_cost ?? 0, { precise: true })}
                </p>
                <p className="mt-1 text-[0.75rem] text-muted-foreground">人工登记月租/买号等费用</p>
              </CardContent>
            </Card>
            <Card className="rounded-[var(--ui-panel-radius)] border-border/70 py-0 shadow-none">
              <CardContent className="p-3">
                <p className="text-xs text-muted-foreground">经营净利润</p>
                <p className={cn("mt-1.5 font-mono text-lg font-semibold tabular-nums", (summary?.operating_profit ?? 0) < 0 ? "text-danger" : "text-success")}>
                  {historyLoading && !historySnapshot ? "—" : money(summary?.operating_profit ?? 0, { precise: true })}
                </p>
                <p className="mt-1 text-[0.75rem] text-muted-foreground">综合毛利率 {percentText(summary?.profit_rate)}</p>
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
              headerExtra={(
                <Button asChild variant="outline" size="sm" className="h-7 gap-1 px-2.5 text-xs">
                  <Link to="/analysis/channels">
                    查看全部渠道排行
                    <ArrowUpRight className="size-3.5" />
                  </Link>
                </Button>
              )}
              mode="margin_rank"
              primaryLabel="客户收入"
              secondaryLabel="渠道成本"
              data={channelSummary
                .slice()
                .sort((a, b) => Math.abs(b.channel_margin) - Math.abs(a.channel_margin))
                .slice(0, 10)
                .map((ch) => ({
                  name: ch.channel_name || `渠道 #${ch.channel_id}`,
                  primary: safeRound4(ch.customer_revenue),
                  secondary: safeRound4(ch.channel_cost),
                  margin: safeRound4(ch.channel_margin),
                  profitRate: ch.profit_rate ?? null,
                }))}
            />
          ) : null}
        </div>
      )}
    </div>
  )
}
