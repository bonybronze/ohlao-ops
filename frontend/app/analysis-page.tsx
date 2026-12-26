import { useCallback, useEffect, useMemo, useState } from "react"
import { Link, useNavigate } from "react-router-dom"
import { toast } from "sonner"
import { ArrowUpRight, Download, ReceiptText, RefreshCw } from "lucide-react"
import { Button } from "@/components/ui/button"
import { DateRangePickerPopover } from "@/components/ui/date-picker"
import { PageHeader } from "@/components/ui/page-header"
import { Segmented } from "@/components/ui/segmented"
import {
  ChannelCompareBarChart,
  FinanceBreakdownDonutCard,
  FinanceDailyTrendChart,
  type FinanceDailyPoint,
} from "@/components/charts/finance-charts"
import { RollingNumber, UiWaterfallBridge, type WaterfallStepInput } from "@/components/charts/kinetic"
import { InstanceDataNotice } from "@/entities/workspace/instance-data-notice"
import { Sub2APIRequiredNotice } from "@/entities/workspace/sub2api-required-notice"
import { apiDownload } from "@/lib/api"
import { safeRound4, shanghaiDate } from "@/lib/date"
import { useChannels, useManualQuery, useOHLaoCashflowSummary, useOHLaoRateMonitor, useOwnedSites, useSystemCapabilities } from "@/lib/queries"
import { useManualRefresh } from "@/lib/use-manual-refresh"
import { useOpsWorkspace } from "@/lib/ops-workspace-context"
import { syncChannelStream } from "@/lib/sync-stream"
import { money, relativeTime } from "@/lib/format"
import { cn, safeStorageGet, safeStorageSet } from "@/lib/utils"
import type { OHLaoBusinessAnalysisItem, OHLaoDailyAccountingSnapshot } from "@/lib/api-types"
import {
  buildClosureQuery,
  percentText,
  type AnalysisRangeKey,
} from "@/features/ledger/accounting-range"
import {
  buildManagedSites,
  isBillingForSelectedRange,
  isOwnedAccountPoolSite,
  todayDateString,
  todayMargin,
} from "@/features/operations/shared"
import { TodayOperationsDashboard } from "@/features/ledger/today-dashboard"
import { NewAPIAnalysisWorkspace, resolveActiveNewAPISite } from "@/features/ledger/newapi-analysis-workspace"

const CASHFLOW_INCLUSIONS_STORAGE_KEY = "ohlao.cashflow.inclusions.v1"

interface CashflowInclusions {
  includeCDK: boolean
  includeAdminManual: boolean
  includeBonus: boolean
}

const DEFAULT_CASHFLOW_INCLUSIONS: CashflowInclusions = {
  includeCDK: true,
  includeAdminManual: true,
  includeBonus: false,
}

const ANALYSIS_RANGE_OPTIONS: ReadonlyArray<{ value: AnalysisRangeKey; label: string }> = [
  { value: "today", label: "今日实时" },
  { value: "7d", label: "近7天" },
  { value: "month", label: "本月" },
  { value: "last_month", label: "上月" },
  { value: "custom", label: "自定义" },
]

function readCashflowInclusions(): CashflowInclusions {
  const raw = safeStorageGet(CASHFLOW_INCLUSIONS_STORAGE_KEY)
  if (!raw) return DEFAULT_CASHFLOW_INCLUSIONS
  try {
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
  const navigate = useNavigate()
  const { isMainInstance, selectedInstanceID } = useOpsWorkspace()
  const capabilities = useSystemCapabilities()
  const channels = useChannels()
  const ownedSites = useOwnedSites()

  const [analysisRange, setAnalysisRange] = useState<AnalysisRangeKey>("today")
  const [customStart, setCustomStart] = useState(() => shanghaiDate(-14))
  const [customEnd, setCustomEnd] = useState(() => shanghaiDate(-1))
  const [collectingChannelID, setCollectingChannelID] = useState<number | null>(null)
  const [cashflowInclusions, setCashflowInclusions] = useState<CashflowInclusions>(readCashflowInclusions)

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
  const cashflow = useOHLaoCashflowSummary(analysisRange, customStart, customEnd, "", isMainInstance && sub2Connected)
  const isRateMonitorCurrent = rateMonitor.data
    ? isBillingForSelectedRange(rateMonitor.data.billing, "today", today, today)
    : false
  const currentRateMonitor = isRateMonitorCurrent ? rateMonitor.data : null
  const rateMonitorLoading = rateMonitor.loading || Boolean(rateMonitor.data && !isRateMonitorCurrent && !rateMonitor.error)
  const billing = currentRateMonitor?.has_snapshot ? currentRateMonitor.billing : undefined

  const historyQuery = useMemo(
    () => (analysisRange === "today" ? null : buildClosureQuery(analysisRange, customStart, customEnd)),
    [analysisRange, customEnd, customStart],
  )
  const {
    data: historySnapshot,
    loading: historyLoading,
    error: historyError,
    execute: executeHistory,
    abort: abortHistory,
  } = useManualQuery<OHLaoDailyAccountingSnapshot>(null, "读取历史经营数据失败")

  const loadHistory = useCallback(
    (query: string) => executeHistory(`/ohlao/daily-accounting-closures?${query}`),
    [executeHistory],
  )

  useEffect(() => {
    if (!isMainInstance || !sub2Connected || !historyQuery) {
      abortHistory()
      return
    }
    void loadHistory(historyQuery)
  }, [abortHistory, historyQuery, isMainInstance, loadHistory, sub2Connected])

  const baseRefreshLoading =
    analysisRange === "today"
      ? channels.loading || ownedSites.loading || rateMonitorLoading || rateMonitor.refreshing
      : historyLoading

  const { refreshing: topRefreshLoading, triggerRefresh } = useManualRefresh({
    loading: baseRefreshLoading,
    successMessage: "经营分析已刷新",
    errorMessage: "经营分析刷新失败",
    onRefresh: async () => {
      if (analysisRange === "today") {
        await rateMonitor.forceRefetchNow()
        await cashflow.forceRefetch().catch(() => {})
      } else if (historyQuery) {
        await loadHistory(historyQuery)
        await cashflow.forceRefetch().catch(() => {})
      }
    },
  })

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

  const activeNewAPISite = resolveActiveNewAPISite(isMainInstance, selectedInstanceID, ownedSites.data, capabilities.data)
  if (activeNewAPISite) {
    return <NewAPIAnalysisWorkspace site={activeNewAPISite} mode="overview" pools={accountPoolSites} />
  }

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
      anchor.download = `OPS经营分析-${historySnapshot?.range_label ?? analysisRange}-${shanghaiDate()}.xlsx`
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
  const accrualReady = analysisRange === "today" ? Boolean(billing) : Boolean(summary)
  const accrualChannelCost = analysisRange === "today"
    ? (billing?.today_actual_cost ?? 0)
    : (summary?.channel_cost ?? 0)
  const accrualExternalCost = analysisRange === "today"
    ? null
    : (summary?.external_cost ?? 0)
  const accrualAdminUsage = analysisRange === "today"
    ? (billing?.today_internal_billed_cost ?? 0)
    : (summary?.administrator_cost ?? 0)
  const accrualRequests = analysisRange === "today"
    ? (billing?.today_requests ?? 0)
    : channelSummary.reduce((sum, item) => sum + (item.requests ?? 0), 0)
  const { costNotice, profitRate: accrualMarginRate } = analysisRange === "today"
    ? todayMargin(billing, currentRateMonitor?.business_channels ?? [])
    : { costNotice: null, profitRate: summary?.profit_rate }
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
  const cashflowChannels = Array.isArray(cashflowData?.channels) ? cashflowData.channels : []
  const totalCashOut = cashflowData?.cash_out?.total_paid ?? 0
  const effectiveNetCashflow = effectiveCashIn - totalCashOut
  const discountSavings = Math.max(
    (cashflowData?.cash_out?.raw_channel_recharge ?? 0) - (cashflowData?.cash_out?.discounted_channel_recharge ?? 0),
    0,
  )

  function toggleCashflowInclusion(key: keyof CashflowInclusions) {
    setCashflowInclusions((current) => {
      const next = { ...current, [key]: !current[key] }
      safeStorageSet(CASHFLOW_INCLUSIONS_STORAGE_KEY, JSON.stringify(next))
      return next
    })
  }

  const showRealtimeStatus =
    analysisRange === "today" && (Boolean(rateMonitor.error) || rateMonitor.refreshing || Boolean(currentRateMonitor?.has_snapshot))

  const caliberStatus = analysisRange === "today" ? (
    <span
      className="inline-flex items-center gap-1.5"
      title="实时口径，不含外购/分摊；入账看历史/核账。"
    >
      <span className="size-1.5 shrink-0 rounded-full bg-muted-foreground/65" aria-hidden="true" />
      <span>实时估值（未含外购分摊）</span>
    </span>
  ) : (
    <span
      className="inline-flex items-center gap-1.5"
      title="基于已冻结/可复核的日结账本汇总，含渠道采购与外购分摊成本"
    >
      <span className="size-1.5 shrink-0 rounded-full bg-foreground/65" aria-hidden="true" />
      <span>已确认日结账本口径</span>
    </span>
  )

  const headerStatus = (
    <>
      {caliberStatus}
      {showRealtimeStatus ? (
        <>
          {rateMonitor.error ? (
            <span className="text-warning">采集失败：{rateMonitor.error}</span>
          ) : rateMonitor.refreshing ? (
            <span className="inline-flex items-center gap-1.5">
              <RefreshCw className="size-3 animate-spin" />
              {currentRateMonitor?.has_snapshot ? "后台更新中" : "正在首次采集"}
            </span>
          ) : null}
          {currentRateMonitor?.has_snapshot ? (
            <>
              <span aria-hidden="true" className="hidden text-muted-foreground/45 @min-[28rem]/page-header:inline">·</span>
              <span title="实时数据持续变化，不含外购号池/月度分摊成本；正式入账请以财务核账日结为准">
                实时看板 · 数据采集于 {relativeTime(currentRateMonitor.generated_at)}
              </span>
            </>
          ) : null}
          {rateMonitor.error ? (
            <Button
              type="button"
              variant="outline"
              size="sm"
              className="h-7 ops-radius px-2 text-xs"
              onClick={rateMonitor.forceRefetch}
              disabled={rateMonitor.refreshing}
            >
              重试采集
            </Button>
          ) : null}
        </>
      ) : null}
    </>
  )

  return (
    <div className="space-y-4">
      <PageHeader
        title="渠道经营分析"
        filters={(
          <>
            <Segmented
              value={analysisRange}
              onValueChange={setAnalysisRange}
              options={ANALYSIS_RANGE_OPTIONS}
              ariaLabel="经营分析时间范围"
            />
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
          </>
        )}
        status={headerStatus}
        actions={(
          <>
            {analysisRange !== "today" ? (
              <Button
                type="button"
                variant="outline"
                size="sm"
                className="h-8 gap-1.5 ops-radius"
                onClick={() => void exportHistoryExcel()}
                disabled={(historySnapshot?.items?.length ?? 0) === 0 || historyLoading}
              >
                <Download className="size-3.5" />
                导出 Excel
              </Button>
            ) : null}
            <Button asChild variant="outline" size="sm" className="h-8 gap-1.5 ops-radius">
              <Link to="/ledger">
                <ReceiptText className="size-3.5" />
                前往财务核账
              </Link>
            </Button>
          </>
        )}
        onRefresh={() => void triggerRefresh()}
        refreshing={topRefreshLoading}
      />

      {/* 双轨一体发丝账本：左右严格同基线对齐，融合 Liquid Glass 晶透层与精密财务排版 */}
      <section
        aria-label="双轨经营对照"
        className="ops-surface grid grid-cols-1 divide-y divide-border/75 overflow-hidden ops-panel-radius border lg:grid-cols-2 lg:divide-x lg:divide-y-0"
      >
        <div className="flex flex-col gap-5 p-5">
          <div className="flex min-h-[24px] items-center justify-between gap-2">
            <h3 className="text-[13px] font-medium tracking-[-0.01em] text-foreground">消耗核算口径</h3>
            <span className="font-mono ops-text-2xs text-muted-foreground">
              {analysisRange === "today" ? "实时估值" : "已结账本"}
            </span>
          </div>

          <div className="ops-track-metrics">
            <div className="min-w-0">
              <p className="text-[11.5px] text-muted-foreground">消耗计费收入</p>
              <p className="mt-1.5 font-mono text-[1.4rem] font-medium leading-none tracking-[-0.03em] text-foreground tabular-nums">
                {accrualReady ? <RollingNumber value={money(accrualRevenue, { precise: true })} /> : "—"}
              </p>
              <p className="mt-1.5 truncate ops-text-2xs text-muted-foreground">
                外部客户按量计费
              </p>
            </div>
            <div className="min-w-0">
              <p className="text-[11.5px] text-muted-foreground">消耗对应成本</p>
              <p className="mt-1.5 font-mono text-[1.4rem] font-medium leading-none tracking-[-0.03em] text-foreground tabular-nums">
                {accrualReady ? <RollingNumber value={money(accrualCost, { precise: true })} /> : "—"}
              </p>
              <p className="mt-1.5 truncate ops-text-2xs text-muted-foreground">
                {analysisRange === "today" ? "上游渠道实时扣减" : "渠道采购与外购合计"}
              </p>
            </div>
            <div className="min-w-0">
              <p className="text-[11.5px] text-muted-foreground">{costNotice ? "预估毛利" : "账面毛利"}</p>
              <p
                className={cn(
                  "mt-1.5 font-mono text-[1.4rem] font-medium leading-none tracking-[-0.03em] tabular-nums",
                  costNotice ? "text-warning" : accrualProfit < 0 ? "text-danger" : "text-foreground",
                )}
              >
                {accrualReady ? <RollingNumber value={money(accrualProfit, { precise: true })} /> : "—"}
              </p>
              {costNotice ? (
                <p className="mt-1.5 ops-text-2xs text-warning">{costNotice}</p>
              ) : accrualMarginRate != null ? (
                <p className="mt-1.5 truncate font-mono ops-text-2xs text-muted-foreground tabular-nums">
                  毛利率 {percentText(accrualMarginRate)}
                </p>
              ) : null}
            </div>
          </div>

          <div className="flex flex-1 flex-col justify-between gap-3 border-t border-border/55 pt-3.5">
            {!costNotice && (accrualRevenue > 0 || accrualCost > 0) ? (() => {
              const denom = Math.max(accrualRevenue, accrualCost, 0.01)
              const costPct = Math.min(100, (accrualCost / denom) * 100)
              const profitPct = accrualProfit > 0 ? Math.max(0, 100 - costPct) : 0
              return (
                <div className="space-y-2">
                  <div
                    className="flex h-[3px] w-full gap-[1.5px] overflow-hidden rounded-full bg-muted/55"
                    role="img"
                    aria-label={`成本占营收 ${costPct.toFixed(1)}%，${accrualProfit >= 0 ? `留存毛利 ${profitPct.toFixed(1)}%` : "成本倒挂"}`}
                  >
                    <span
                      className={cn(
                        "h-full rounded-full transition-[width] duration-[var(--ops-dur-slow)] ease-out",
                        accrualProfit < 0 ? "bg-danger/85" : "bg-muted-foreground/45",
                      )}
                      style={{ width: `${costPct}%` }}
                    />
                    {profitPct > 0 ? (
                      <span
                        className="h-full rounded-full bg-success/85 transition-[width] duration-[var(--ops-dur-slow)] ease-out"
                        style={{ width: `${profitPct}%` }}
                      />
                    ) : null}
                  </div>
                  <div className="flex items-center justify-between font-mono ops-text-2xs text-muted-foreground tabular-nums">
                    <span className="inline-flex items-baseline gap-1">
                      <span>成本占营收</span>
                      <RollingNumber value={`${costPct.toFixed(1)}%`} className="text-foreground" />
                    </span>
                    <span className={cn("inline-flex items-baseline gap-1", accrualProfit < 0 ? "text-danger" : "text-success")}>
                      {accrualProfit >= 0 ? (
                        <>
                          <span>留存毛利</span>
                          <RollingNumber value={`${profitPct.toFixed(1)}%`} />
                        </>
                      ) : (
                        "成本倒挂"
                      )}
                    </span>
                  </div>
                </div>
              )
            })() : costNotice ? (
              <div className="space-y-2">
                <div className="flex h-[3px] w-full overflow-hidden rounded-full bg-muted/55" aria-hidden="true">
                  <span className="h-full w-full rounded-full bg-warning/35" />
                </div>
                <div className="flex items-center justify-between font-mono ops-text-2xs text-muted-foreground tabular-nums">
                  <span>待全部渠道补采后计算完整成本占比</span>
                  <span className="text-warning">实时校验中</span>
                </div>
              </div>
            ) : accrualReady ? (
              <div className="space-y-2">
                <div className="flex h-[3px] w-full overflow-hidden rounded-full bg-muted/55" aria-hidden="true" />
                <div className="flex items-center justify-between font-mono ops-text-2xs text-muted-foreground tabular-nums">
                  <span>当前时段暂无客户按量扣费</span>
                  <span>等待请求产生</span>
                </div>
              </div>
            ) : null}

            {accrualReady ? (
              <dl className="divide-y divide-border/50 border-y border-border/50 text-[11.5px]">
                <div className="flex items-center justify-between gap-3 py-2">
                  <dt className="text-muted-foreground">上游渠道扣减</dt>
                  <dd className="flex items-baseline gap-2 font-mono tabular-nums">
                    <span className="font-medium text-foreground">{money(accrualChannelCost)}</span>
                    <span className="ops-text-2xs text-muted-foreground">
                      {!costNotice && accrualRevenue > 0
                        ? `占营收 ${((accrualChannelCost / accrualRevenue) * 100).toFixed(1)}%`
                        : analysisRange === "today"
                          ? "实时扣减"
                          : "已结渠道"}
                    </span>
                  </dd>
                </div>
                <div className="flex items-center justify-between gap-3 py-2">
                  <dt className="text-muted-foreground">外购与固定分摊</dt>
                  <dd className="flex items-baseline gap-2 font-mono tabular-nums">
                    <span className={cn("font-medium", accrualExternalCost == null ? "text-muted-foreground" : "text-foreground")}>
                      {accrualExternalCost == null ? "实时口径不含" : money(accrualExternalCost)}
                    </span>
                    <span className="ops-text-2xs text-muted-foreground">
                      {accrualExternalCost == null
                        ? "日结账本计入"
                        : accrualRevenue > 0
                          ? `占营收 ${((accrualExternalCost / accrualRevenue) * 100).toFixed(1)}%`
                          : "本账期无分摊"}
                    </span>
                  </dd>
                </div>
                <div className="flex items-center justify-between gap-3 py-2">
                  <dt className="text-muted-foreground">管理员内部用量</dt>
                  <dd className="flex items-baseline gap-2 font-mono tabular-nums">
                    <span className="font-medium text-foreground">{money(accrualAdminUsage)}</span>
                    <span className="ops-text-2xs text-muted-foreground">
                      {accrualRequests > 0 ? `${accrualRequests.toLocaleString()} 次客户请求` : "独立于客户收入"}
                    </span>
                  </dd>
                </div>
              </dl>
            ) : null}

            <div className="mt-auto grid grid-cols-2 divide-x divide-border/55 ops-radius border border-border/60 bg-muted/20 py-2.5 ops-text-2xs">
              <div className="px-3">
                <p className="text-muted-foreground">核算口径</p>
                <p className="mt-0.5 font-medium text-foreground">
                  {analysisRange === "today" ? "实时调用权责估值" : "已冻结自然日结账本"}
                </p>
              </div>
              <div className="px-3">
                <p className="text-muted-foreground">费用覆盖</p>
                <p className="mt-0.5 font-medium text-foreground">
                  {analysisRange === "today"
                    ? "含上游渠道扣款 · 不含外购"
                    : `渠道 ${money(summary?.channel_cost ?? 0)} + 外购 ${money(summary?.external_cost ?? 0)}`}
                </p>
              </div>
            </div>
          </div>
        </div>

        <div className="flex flex-col gap-5 p-5">
          <div className="flex min-h-[24px] flex-wrap items-center justify-between gap-2">
            <h3 className="text-[13px] font-medium tracking-[-0.01em] text-foreground">现金收支口径</h3>
            <div className="flex flex-wrap items-center gap-1.5">
              {(
                [
                  { key: "includeCDK", label: "CDK 兑换" },
                  { key: "includeAdminManual", label: "管理员手动" },
                  { key: "includeBonus", label: "赠金" },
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
                      "ops-tactile-chip ops-radius border px-2 py-0.5 ops-text-2xs font-medium transition-colors",
                      active
                        ? "border-brand/35 bg-brand/12 text-brand"
                        : "border-border/75 bg-transparent text-muted-foreground hover:border-[var(--ops-state-hover-border)] hover:text-foreground",
                    )}
                  >
                    {toggle.label}
                  </button>
                )
              })}
              {cashflowData == null || !cashflowData.sub2api_connected ? (
                <span className="ml-1 font-mono ops-text-2xs text-muted-foreground">
                  {cashflowData == null ? (cashflow.loading ? "加载中" : "待刷新") : "未连 Sub2API"}
                </span>
              ) : null}
            </div>
          </div>

          <div className="ops-track-metrics">
            <div className="min-w-0">
              <p className="text-[11.5px] text-muted-foreground">实收现金（含已选入账）</p>
              <p className="mt-1.5 font-mono text-[1.4rem] font-medium leading-none tracking-[-0.03em] text-foreground tabular-nums">
                {cashflowData ? <RollingNumber value={money(effectiveCashIn, { precise: true })} /> : "—"}
              </p>
              {cashflowData ? (
                <p className="mt-1.5 flex flex-wrap items-center gap-x-2 gap-y-0.5 font-mono ops-text-2xs text-muted-foreground tabular-nums">
                  <span className="whitespace-nowrap">余额 {money(cashflowData.cash_in?.balance_recharge_revenue ?? 0)}</span>
                  <span className="whitespace-nowrap">订阅 {money(cashflowData.cash_in?.subscription_revenue ?? 0)}</span>
                </p>
              ) : null}
            </div>
            <div className="min-w-0">
              <p className="text-[11.5px] text-muted-foreground">折后实付支出</p>
              <p className="mt-1.5 font-mono text-[1.4rem] font-medium leading-none tracking-[-0.03em] text-foreground tabular-nums">
                {cashflowData ? <RollingNumber value={money(totalCashOut, { precise: true })} /> : "—"}
              </p>
              {cashflowData ? (
                <p
                  className="mt-1.5 flex flex-wrap items-center gap-x-2 gap-y-0.5 font-mono ops-text-2xs text-muted-foreground tabular-nums"
                  title={
                    cashflowChannels.length > 0
                      ? `${cashflowChannels.map((ch) => `${ch.channel_name} ${money(ch.discounted_paid)}`).join(" / ")}${
                          (cashflowData.cash_out?.external_purchase_cost ?? 0) > 0.005
                            ? ` / 手动支出 ${money(cashflowData.cash_out?.external_purchase_cost ?? 0)}`
                            : ""
                        }`
                      : "当前区间暂无上游充值变动"
                  }
                >
                  <span className="whitespace-nowrap">充值 {money(cashflowData.cash_out?.discounted_channel_recharge ?? 0)}</span>
                  {discountSavings > 0.005 ? <span className="whitespace-nowrap">省 {money(discountSavings)}</span> : null}
                  {(cashflowData.cash_out?.external_purchase_cost ?? 0) > 0.005 ? (
                    <span className="whitespace-nowrap">手动 {money(cashflowData.cash_out?.external_purchase_cost ?? 0)}</span>
                  ) : null}
                </p>
              ) : null}
            </div>
            <div className="min-w-0">
              <p className="text-[11.5px] text-muted-foreground">净现金流结余</p>
              <p
                className={cn(
                  "mt-1.5 font-mono text-[1.4rem] font-medium leading-none tracking-[-0.03em] tabular-nums",
                  effectiveNetCashflow < 0 ? "text-danger" : "text-success ",
                )}
              >
                {cashflowData ? <RollingNumber value={money(effectiveNetCashflow, { precise: true })} /> : "—"}
              </p>
              {cashflowData ? (
                <p className="mt-1.5 flex flex-wrap items-center gap-x-2 gap-y-0.5 font-mono ops-text-2xs text-muted-foreground tabular-nums">
                  <span className="whitespace-nowrap">{effectiveCashInOrders} 笔入账</span>
                  <span className="whitespace-nowrap">{cashflowData.cash_out?.recharge_records ?? 0} 笔充值</span>
                </p>
              ) : null}
            </div>
          </div>

          {cashflowData ? (
            <div className="mt-auto space-y-2.5 border-t border-border/55 pt-3">
              {(() => {
                const waterfallSteps: WaterfallStepInput[] = [
                  {
                    id: "online",
                    label: "在线支付",
                    delta: onlineRevenue,
                    kind: "inflow",
                    active: true,
                    color: "var(--brand)",
                  },
                  {
                    id: "cdk",
                    label: "CDK",
                    delta: cdkRevenue,
                    kind: "inflow",
                    active: cashflowInclusions.includeCDK,
                    color: "var(--chart-2)",
                  },
                  {
                    id: "manual",
                    label: "手动入账",
                    delta: adminManualRevenue,
                    kind: "inflow",
                    active: cashflowInclusions.includeAdminManual,
                    color: "var(--chart-3)",
                  },
                  {
                    id: "bonus",
                    label: "赠金",
                    delta: bonusCreditTotal,
                    kind: "inflow",
                    active: cashflowInclusions.includeBonus,
                    color: "var(--chart-4)",
                  },
                  {
                    id: "cashout",
                    label: "实付支出",
                    delta: -totalCashOut,
                    kind: "outflow",
                    active: true,
                    color: "var(--danger)",
                  },
                  {
                    id: "net",
                    label: "净结余",
                    delta: 0,
                    kind: "total",
                    color: effectiveNetCashflow < 0 ? "var(--danger)" : "var(--success)",
                  },
                ]
                return <UiWaterfallBridge steps={waterfallSteps} ariaLabel="现金收支递进瀑布桥" heightClass="h-[146px]" />
              })()}
              <div className="flex flex-wrap items-center gap-x-3.5 gap-y-1 font-mono ops-text-2xs text-muted-foreground tabular-nums">
                <span className="whitespace-nowrap">在线支付 {money(onlineRevenue)}（{onlineOrders} 笔）</span>
                <span className={cn("whitespace-nowrap", cashflowInclusions.includeCDK ? "text-foreground" : "text-muted-foreground/75")}>
                  CDK 兑换 {money(cdkRevenue)}（{cdkOrders} 笔）{cashflowInclusions.includeCDK ? "" : "未计入"}
                </span>
                <span className={cn("whitespace-nowrap", cashflowInclusions.includeAdminManual ? "text-foreground" : "text-muted-foreground/75")}>
                  管理员手动 {money(adminManualRevenue)}（{adminManualOrders} 笔）{cashflowInclusions.includeAdminManual ? "" : "未计入"}
                </span>
                <span
                  className={cn("whitespace-nowrap", cashflowInclusions.includeBonus ? "text-foreground" : "text-muted-foreground/75")}
                  title={`含返现转入 ${money(cashIn?.affiliate_transfer_amount ?? 0)}、满赠 ${money(cashIn?.order_bonus_amount ?? 0)}、优惠码 ${money(cashIn?.promo_bonus_amount ?? 0)}`}
                >
                  赠金 {money(bonusCreditTotal)}（{bonusCreditRecords} 笔）{cashflowInclusions.includeBonus ? "已计入" : "仅展示"}
                </span>
              </div>
            </div>
          ) : null}
        </div>
      </section>

      {analysisRange === "today" ? (
        <TodayOperationsDashboard
          businessChannels={currentRateMonitor?.business_channels ?? []}
          billing={billing}
          ownedPoolSites={accountPoolSites}
          loading={rateMonitorLoading}
          collectingChannelID={collectingChannelID}
          onRecollect={recollectChannel}
        />
      ) : (
        <div className="space-y-4">
          {historyError ? (
            <div role="alert" className="ops-radius border border-danger/30 bg-danger/5 px-3 py-2 text-xs text-danger">
              {historyError}
            </div>
          ) : null}

          <div className="grid grid-cols-2 divide-x divide-y divide-border/65 overflow-hidden ops-panel-radius border border-border/75 bg-muted/25 lg:grid-cols-5 lg:divide-y-0">
            {[
              {
                label: "已结账天数",
                value: historyLoading && !historySnapshot ? "—" : `${summary?.confirmed_days ?? 0} 天`,
                hint:
                  (historySnapshot?.pending_dates?.length ?? 0) > 0
                    ? `另有 ${historySnapshot?.pending_dates?.length ?? 0} 天待核对`
                    : `${historySnapshot?.range_label ?? "历史周期"}完整已结`,
                onClick: () => navigate("/ledger"),
                danger: false,
              },
              {
                label: "客户收入",
                value: historyLoading && !historySnapshot ? "—" : money(summary?.customer_revenue ?? 0, { precise: true }),
                hint: "已排除管理员用量",
                danger: false,
              },
              {
                label: "渠道采购成本",
                value: historyLoading && !historySnapshot ? "—" : money(summary?.channel_cost ?? 0, { precise: true }),
                hint: "日结确认上游扣款",
                danger: false,
              },
              {
                label: "外购成本",
                value: historyLoading && !historySnapshot ? "—" : money(summary?.external_cost ?? 0, { precise: true }),
                hint: "月租/买号登记费用",
                danger: false,
              },
              {
                label: "经营净利润",
                value: historyLoading && !historySnapshot ? "—" : money(summary?.operating_profit ?? 0, { precise: true }),
                hint: `综合毛利率 ${percentText(summary?.profit_rate)}`,
                danger: (summary?.operating_profit ?? 0) < 0,
              },
            ].map((item) => (
              <div
                key={item.label}
                onClick={item.onClick}
                role={item.onClick ? "button" : undefined}
                tabIndex={item.onClick ? 0 : undefined}
                className={cn(
                  "px-4 py-2.5",
                  item.onClick && "cursor-pointer transition-colors hover:bg-[var(--ops-state-hover)]",
                )}
              >
                <p className="ops-text-2xs text-muted-foreground">{item.label}</p>
                <p
                  className={cn(
                    "mt-1 font-mono text-[15px] font-medium leading-tight tracking-[-0.02em] tabular-nums",
                    item.danger ? "text-danger" : "text-foreground",
                  )}
                >
                  {item.value}
                </p>
                <p className="mt-0.5 truncate ops-text-2xs text-muted-foreground">{item.hint}</p>
              </div>
            ))}
          </div>

          <div className="grid grid-cols-1 gap-3 lg:grid-cols-12">
            <div className="min-w-0 lg:col-span-8">
              <FinanceDailyTrendChart
                title="每日收入、成本与利润趋势"
                subtitle="已确认日结账本"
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
                  detailNote:
                    ch.channel_margin < 0
                      ? `累计倒挂 ${money(Math.abs(ch.channel_margin))}，建议核查倍率与上游折扣`
                      : `累计贡献正毛利 ${money(ch.channel_margin)}`,
                  detailMeta: `${ch.days} 天 · ${ch.requests.toLocaleString()} 请求`,
                }))}
            />
          ) : null}
        </div>
      )}
    </div>
  )
}
