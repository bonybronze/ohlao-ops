"use client"

import { useEffect, useMemo, useRef, useState } from "react"
import { AlertTriangle, ArrowUpRight, CheckCircle2, CircleAlert, History, ListChecks, RefreshCw, WalletCards } from "lucide-react"
import { toast } from "sonner"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Checkbox } from "@/components/ui/checkbox"
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card"
import { DataPagination } from "@/components/ui/data-pagination"
import { DateRangePickerPopover } from "@/components/ui/date-picker"
import { KpiMetricCard } from "@/components/ui/kpi-metric-card"
import { PageHeader } from "@/components/ui/page-header"
import { RouteViewTabs } from "@/components/ui/route-view-tabs"
import { SearchInput } from "@/components/ui/search-input"
import { Segmented } from "@/components/ui/segmented"
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select"
import { Switch } from "@/components/ui/switch"
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table"
import { apiFetch } from "@/lib/api"
import { formatShanghaiTime, safeRound4, shanghaiDate } from "@/lib/date"
import { money, relativeTime } from "@/lib/format"
import { useOHLaoRechargeLedger } from "@/lib/queries"
import { useManualRefresh } from "@/lib/use-manual-refresh"
import { cn, safeStorageGet, safeStorageSet } from "@/lib/utils"
import { ChannelBalanceBarChart, ChannelCompareBarChart } from "@/components/charts/finance-charts"
import type { OHLaoRechargeLedgerItem, OHLaoRechargeLedgerSyncSnapshot } from "@/lib/api-types"

type RangeKey = "today" | "yesterday" | "7d" | "30d" | "all" | "custom"
type StatusFilter = "all" | "attention" | "negative" | "pending"
type EventKindFilter = "all" | "recharge" | "correction" | "baseline"

const selectedChannelsStorageKey = "ohlao.recharge-ledger.selected-channel-ids.v1"

const RANGE_OPTIONS: ReadonlyArray<{ value: RangeKey; label: string }> = [
  { value: "today", label: "今日" },
  { value: "yesterday", label: "昨日" },
  { value: "7d", label: "近7天" },
  { value: "30d", label: "近30天" },
  { value: "all", label: "全部" },
  { value: "custom", label: "自定义" },
]

function rangeDates(key: RangeKey, customStart: string, customEnd: string) {
  switch (key) {
    case "today": return { start: shanghaiDate(0), end: shanghaiDate(0) }
    case "yesterday": return { start: shanghaiDate(-1), end: shanghaiDate(-1) }
    case "7d": return { start: shanghaiDate(-6), end: shanghaiDate(0) }
    case "30d": return { start: shanghaiDate(-29), end: shanghaiDate(0) }
    case "custom": return { start: customStart, end: customEnd }
    default: return { start: "", end: "" }
  }
}

function kindMeta(item: OHLaoRechargeLedgerItem) {
  switch (item.kind) {
    case "recharge": return { label: "新增充值", className: "border-success/30 bg-success/5 text-success" }
    case "correction": return { label: "累计修正", className: "border-warning/30 bg-warning/5 text-warning" }
    default: return { label: "累计基线", className: "border-brand/30 bg-brand/5 text-brand" }
  }
}

function sourceLabel(source?: string) {
  switch (source) {
    case "user_profile_total": return "账户累计充值"
    case "newapi_topup_logs": return "NewAPI 充值日志"
    case "redeem_history": return "兑换记录"
    case "payment_orders": return "支付订单"
    default: return source || "待同步"
  }
}

function formatFullShanghaiDateTime(value?: string | null) {
  if (!value) return "—"
  return formatShanghaiTime(value, {
    year: "numeric",
    month: "2-digit",
    day: "2-digit",
    hour: "2-digit",
    minute: "2-digit",
    second: "2-digit",
  })
}

function isNegativeBalance(balance?: number) {
  return balance != null && balance < -0.5
}

function stageBalance(item: { ending_balance?: number }) {
  return item.ending_balance
}

function isPendingChannel(item: { complete: boolean; ending_balance?: number }) {
  return !item.complete || stageBalance(item) == null
}

function isPendingConsumption(item: { consumption_complete: boolean; range_consumption?: number }) {
  return !item.consumption_complete || item.range_consumption == null
}

export function RechargeLedgerView({
  view = "summary",
  initialChannelID,
  onOpenEvents,
  onOpenChannelEvents,
}: {
  view?: "summary" | "events"
  initialChannelID?: string
  onOpenEvents?: () => void
  onOpenChannelEvents?: (channelID: number) => void
  onOpenSummary?: () => void
} = {}) {
  const [range, setRange] = useState<RangeKey>("30d")
  const [customStart, setCustomStart] = useState(() => shanghaiDate(-29))
  const [customEnd, setCustomEnd] = useState(() => shanghaiDate(0))
  const [channelID, setChannelID] = useState(() => initialChannelID || "all")

  useEffect(() => {
    if (initialChannelID) {
      setChannelID(initialChannelID)
    }
  }, [initialChannelID])
  const [includeArchived, setIncludeArchived] = useState(false)
  const [statusFilter, setStatusFilter] = useState<StatusFilter>("all")
  const [summaryQuery, setSummaryQuery] = useState("")
  const [summaryPageSize, setSummaryPageSize] = useState(10)
  const [summaryPage, setSummaryPage] = useState(1)
  const [eventKindFilter, setEventKindFilter] = useState<EventKindFilter>("all")
  const [eventQuery, setEventQuery] = useState("")
  const [eventsPageSize, setEventsPageSize] = useState(15)
  const [eventsPage, setEventsPage] = useState(1)
  const [syncing, setSyncing] = useState(false)
  const [syncProgress, setSyncProgress] = useState({ completed: 0, total: 0 })
  const [selectedChannelIDs, setSelectedChannelIDs] = useState<Set<number>>(new Set())
  const [selectionReady, setSelectionReady] = useState(false)
  const savedSelectionRef = useRef<Set<number> | null>(null)
  const selectionInitializedRef = useRef(false)
  const dates = rangeDates(range, customStart, customEnd)
  const selectedChannelID = channelID === "all" ? undefined : Number(channelID)
  const ledger = useOHLaoRechargeLedger(dates.start, dates.end, selectedChannelID, includeArchived)
  const { refreshing, triggerRefresh } = useManualRefresh({
    loading: ledger.fetching,
    successMessage: "充值核对数据已刷新",
    errorMessage: "刷新充值核对数据失败",
    onRefresh: () => ledger.refetch(),
  })
  const channelOptions = useMemo(
    () => (ledger.data?.channels ?? []).map((item) => ({ id: item.channel_id, name: item.channel_name || `渠道 #${item.channel_id}` })),
    [ledger.data?.channels],
  )

  useEffect(() => {
    const raw = safeStorageGet(selectedChannelsStorageKey)
    if (raw == null) {
      savedSelectionRef.current = null
    } else {
      try {
        const values: unknown = JSON.parse(raw)
        savedSelectionRef.current = new Set(
          Array.isArray(values) ? values.filter((value): value is number => Number.isInteger(value) && value > 0) : [],
        )
      } catch {
        savedSelectionRef.current = null
      }
    }
    setSelectionReady(true)
  }, [])

  useEffect(() => {
    if (!selectionReady || !ledger.data || selectionInitializedRef.current) return
    selectionInitializedRef.current = true
    const channels = ledger.data.channels ?? []
    const visibleIDs = new Set(channels.map((item) => item.channel_id))
    const saved = savedSelectionRef.current
    if (saved != null) {
      setSelectedChannelIDs(new Set([...saved].filter((id) => visibleIDs.has(id))))
      return
    }
    setSelectedChannelIDs(new Set(
      channels
        .filter((item) => isPendingChannel(item) || isNegativeBalance(stageBalance(item)))
        .map((item) => item.channel_id),
    ))
  }, [ledger.data, selectionReady])

  useEffect(() => {
    if (!selectionInitializedRef.current) return
    safeStorageSet(selectedChannelsStorageKey, JSON.stringify([...selectedChannelIDs].sort((a, b) => a - b)))
  }, [selectedChannelIDs])

  const snapshot = ledger.data
  const summary = snapshot?.summary
  const items = snapshot?.items ?? []
  const channelRows = snapshot?.channels ?? []
  const pendingRows = channelRows.filter((item) => isPendingChannel(item))
  const pendingConsumptionRows = channelRows.filter((item) => isPendingConsumption(item))
  const attentionRows = channelRows.filter((item) => isPendingChannel(item) || isPendingConsumption(item) || isNegativeBalance(stageBalance(item)))
  const filteredChannelRows = useMemo(() => {
    const keyword = summaryQuery.trim().toLowerCase()
    return channelRows.filter((item) => {
      if (statusFilter === "negative" && !isNegativeBalance(stageBalance(item))) return false
      if (statusFilter === "pending" && !(isPendingChannel(item) || isPendingConsumption(item))) return false
      if (statusFilter === "attention" && !(isPendingChannel(item) || isPendingConsumption(item) || isNegativeBalance(stageBalance(item)))) return false
      if (keyword && !(item.channel_name || `渠道 #${item.channel_id}`).toLowerCase().includes(keyword)) return false
      return true
    })
  }, [channelRows, statusFilter, summaryQuery])
  const changeItems = items.filter((item) => item.delta_amount !== 0)
  const filteredEventItems = useMemo(() => {
    const keyword = eventQuery.trim().toLowerCase()
    return changeItems.filter((item) => {
      if (eventKindFilter !== "all" && item.kind !== eventKindFilter) return false
      if (keyword && !(item.channel_name || `渠道 #${item.channel_id}`).toLowerCase().includes(keyword)) return false
      return true
    })
  }, [changeItems, eventKindFilter, eventQuery])

  useEffect(() => {
    setSummaryPage(1)
  }, [statusFilter, summaryQuery, summaryPageSize, range, customStart, customEnd, channelID, includeArchived])

  useEffect(() => {
    setEventsPage(1)
  }, [eventKindFilter, eventQuery, eventsPageSize, range, customStart, customEnd, channelID, includeArchived])

  const summaryTotalPages = Math.max(1, Math.ceil(filteredChannelRows.length / summaryPageSize))
  const currentSummaryPage = Math.min(summaryPage, summaryTotalPages)
  const visibleChannelRows = filteredChannelRows.slice((currentSummaryPage - 1) * summaryPageSize, currentSummaryPage * summaryPageSize)

  const eventsTotalPages = Math.max(1, Math.ceil(filteredEventItems.length / eventsPageSize))
  const currentEventsPage = Math.min(eventsPage, eventsTotalPages)
  const visibleEventItems = filteredEventItems.slice((currentEventsPage - 1) * eventsPageSize, currentEventsPage * eventsPageSize)
  const filteredEventDeltaTotal = filteredEventItems.reduce((sum, item) => sum + item.delta_amount, 0)
  const rangeNet = (summary?.range_recharge ?? 0) - (summary?.range_consumption ?? 0)

  const compareChartData = useMemo(() => {
    return channelRows
      .filter((item) => item.range_recharge > 0 || (item.range_consumption ?? 0) > 0)
      .slice()
      .sort((a, b) => (b.range_recharge + (b.range_consumption ?? 0)) - (a.range_recharge + (a.range_consumption ?? 0)))
      .slice(0, 8)
      .map((item) => {
        const consumption = item.range_consumption ?? 0
        const recharge = item.range_recharge ?? 0
        const bal = stageBalance(item)
        const net = recharge - consumption
        return {
          name: item.channel_name || `渠道 #${item.channel_id}`,
          primary: safeRound4(recharge),
          secondary: safeRound4(consumption),
          margin: safeRound4(net),
          detailNote:
            net < 0
              ? `期间消耗超出充值 ${money(Math.abs(net))}，持续消耗存量余额`
              : `期间净补仓 ${money(net)}`,
          detailMeta: bal != null ? `期末余额 ${money(bal)}` : "余额待补采",
        }
      })
  }, [channelRows])

  const balanceChartData = useMemo(() => {
    return channelRows
      .filter((item) => stageBalance(item) != null)
      .slice()
      .sort((a, b) => {
        const aNeg = isNegativeBalance(stageBalance(a)) ? 1 : 0
        const bNeg = isNegativeBalance(stageBalance(b)) ? 1 : 0
        if (aNeg !== bNeg) return bNeg - aNeg
        return Math.abs(stageBalance(b) ?? 0) - Math.abs(stageBalance(a) ?? 0)
      })
      .slice(0, 10)
      .map((item) => {
        const bal = stageBalance(item) ?? 0
        return {
          name: item.channel_name || `渠道 #${item.channel_id}`,
          balance: safeRound4(bal),
          recharge: safeRound4(item.range_recharge),
          consumption: safeRound4(item.range_consumption ?? 0),
          negative: isNegativeBalance(bal),
        }
      })
  }, [channelRows])

  const selectedVisibleCount = filteredChannelRows.reduce((count, item) => count + (selectedChannelIDs.has(item.channel_id) ? 1 : 0), 0)
  const allVisibleSelected = filteredChannelRows.length > 0 && selectedVisibleCount === filteredChannelRows.length
  const someVisibleSelected = selectedVisibleCount > 0 && !allVisibleSelected

  function toggleVisibleChannels(checked: boolean) {
    setSelectedChannelIDs((current) => {
      const next = new Set(current)
      for (const item of filteredChannelRows) {
        if (checked) next.add(item.channel_id)
        else next.delete(item.channel_id)
      }
      return next
    })
  }

  async function syncLedger() {
    const ids = [...selectedChannelIDs]
    if (ids.length === 0) {
      toast.warning("请先勾选需要重新同步的渠道")
      return
    }
    setSyncing(true)
    try {
      setSyncProgress({ completed: 0, total: ids.length })
      let cursor = 0
      let synced = 0
      let failed = 0
      let recorded = 0
      const workers = Array.from({ length: Math.min(4, ids.length) }, async () => {
        while (cursor < ids.length) {
          const id = ids[cursor]
          cursor += 1
          try {
            const result = await apiFetch<OHLaoRechargeLedgerSyncSnapshot>(`/ohlao/recharge-ledger/sync?channel_ids=${id}`, { method: "POST" })
            synced += result.synced
            failed += result.failed
            recorded += result.recorded
          } catch {
            failed += 1
          } finally {
            setSyncProgress((current) => ({ ...current, completed: current.completed + 1 }))
          }
        }
      })

      await Promise.all(workers)
      ledger.refetch()
      if (failed > 0) {
        toast.warning(`已同步 ${synced} 个渠道，${failed} 个失败`)
      } else if (recorded > 0) {
        toast.success(`同步完成，新增 ${recorded} 条充值变化`)
      } else {
        toast.success(`已核对 ${synced} 个渠道，累计充值没有变化`)
      }
    } catch (error) {
      toast.error(error instanceof Error ? error.message : "同步充值记录失败")
    } finally {
      setSyncing(false)
      setSyncProgress({ completed: 0, total: 0 })
    }
  }

  return (
    <div className="space-y-4">
      <PageHeader
        icon={<WalletCards className="size-4" />}
        title="充值台账"
        description={view === "events" ? "期间新增充值、累计修正与基线变动逐笔明细" : "按渠道汇总期间充值增量与阶段期末余额"}
        filters={(
          <>
            <RouteViewTabs
              ariaLabel="充值台账视图切换"
              activePath={view === "events" ? "/ledger/recharges/events" : "/ledger/recharges"}
              items={[
                { to: "/ledger/recharges", label: "充值汇总", icon: WalletCards },
                { to: "/ledger/recharges/events", label: `充值明细 (${changeItems.length})`, icon: ListChecks },
              ]}
            />
            <Segmented
              value={range}
              onValueChange={setRange}
              options={RANGE_OPTIONS}
              ariaLabel="充值账时间范围"
            />
            {range === "custom" ? (
              <DateRangePickerPopover
                ariaLabel="充值账自定义日期范围"
                start={customStart}
                end={customEnd}
                onChange={(nextStart, nextEnd) => {
                  setCustomStart(nextStart)
                  setCustomEnd(nextEnd)
                }}
              />
            ) : null}
          </>
        )}
        status={(
          <Badge variant="outline" className="w-fit shrink-0 border-success/30 text-success">
            自动同步已启用
          </Badge>
        )}
        actions={(
          view === "summary" ? (
            <Button
              size="sm"
              className="h-8 min-w-32 gap-1.5 rounded-[var(--ui-radius)]"
              onClick={syncLedger}
              disabled={syncing || !selectionReady || selectedChannelIDs.size === 0}
              aria-busy={syncing}
            >
              <RefreshCw className={cn("size-3.5", syncing ? "animate-spin" : "")} />
              {syncing ? `补采中 ${syncProgress.completed}/${syncProgress.total}` : `同步所选 ${selectedChannelIDs.size}`}
            </Button>
          ) : undefined
        )}
        onRefresh={() => void triggerRefresh()}
        refreshing={refreshing}
      />

      <div className="ops-surface flex flex-wrap items-center justify-between gap-2 rounded-[var(--ui-panel-radius)] border px-3 py-2">
        <span className="text-xs text-muted-foreground tabular-nums">
          {view === "summary"
            ? `展示 ${filteredChannelRows.length} / ${channelRows.length} 个渠道${includeArchived ? "（含已归档）" : "（仅活跃渠道）"}`
            : `期间变动 ${filteredEventItems.length} / ${changeItems.length} 条记录`}
        </span>
        <div className="flex flex-wrap items-center justify-end gap-2">
          <label className="flex items-center gap-1.5 rounded-[var(--ui-radius)] border border-border/70 bg-background px-2.5 py-1 text-xs text-muted-foreground">
            <span>显示已归档</span>
            <Switch
              checked={includeArchived}
              onCheckedChange={(checked) => {
                setIncludeArchived(checked)
                if (!checked) setChannelID("all")
              }}
              aria-label="显示已归档渠道"
            />
          </label>
          {view === "summary" ? (
            <Select value={statusFilter} onValueChange={(value) => setStatusFilter(value as StatusFilter)}>
              <SelectTrigger size="sm" className="h-8 min-w-32 rounded-[var(--ui-radius)] bg-background"><SelectValue /></SelectTrigger>
              <SelectContent align="end">
                <SelectItem value="all">全部状态</SelectItem>
                <SelectItem value="attention">待处理</SelectItem>
                <SelectItem value="negative">余额倒挂</SelectItem>
                <SelectItem value="pending">待核对</SelectItem>
              </SelectContent>
            </Select>
          ) : (
            <Select value={eventKindFilter} onValueChange={(value) => setEventKindFilter(value as EventKindFilter)}>
              <SelectTrigger size="sm" className="h-8 min-w-32 rounded-[var(--ui-radius)] bg-background"><SelectValue /></SelectTrigger>
              <SelectContent align="end">
                <SelectItem value="all">全部类型</SelectItem>
                <SelectItem value="recharge">新增充值</SelectItem>
                <SelectItem value="correction">累计修正</SelectItem>
                <SelectItem value="baseline">累计基线</SelectItem>
              </SelectContent>
            </Select>
          )}
          <SearchInput
            value={view === "summary" ? summaryQuery : eventQuery}
            onChange={(val) => (view === "summary" ? setSummaryQuery(val) : setEventQuery(val))}
            placeholder="搜索渠道…"
            ariaLabel="搜索渠道名称"
            className="w-48"
          />
          <Select value={channelID} onValueChange={setChannelID}>
            <SelectTrigger size="sm" className="h-8 min-w-40 rounded-[var(--ui-radius)] bg-background"><SelectValue placeholder="全部渠道" /></SelectTrigger>
            <SelectContent align="end">
              <SelectItem value="all">全部渠道</SelectItem>
              {channelOptions.map((channel) => <SelectItem key={channel.id} value={String(channel.id)}>{channel.name}</SelectItem>)}
            </SelectContent>
          </Select>
        </div>
      </div>

      {ledger.error ? (
        <div role="alert" className="rounded-[var(--ui-radius)] border border-danger/30 bg-danger/5 px-3 py-2 text-sm text-danger">
          {ledger.error}
        </div>
      ) : null}

      {view === "summary" ? (
        <>
          <div className="grid grid-cols-2 gap-2 lg:grid-cols-4">
            <KpiMetricCard
              label="区间充值"
              value={money(summary?.range_recharge ?? 0, { precise: true })}
              hint={changeItems.length > 0 ? `${changeItems.length} 条充值变化` : "当前范围没有新增充值"}
              icon={<History className={cn("size-3.5", summary?.range_recharge ? "text-success" : "text-brand")} />}
              valueClassName={summary?.range_recharge ? "text-success" : "text-brand"}
              title={onOpenEvents ? "点击查看区间充值明细流水" : undefined}
              onClick={onOpenEvents}
            />
            <KpiMetricCard
              label="区间消耗"
              value={money(summary?.range_consumption ?? 0, { precise: true })}
              hint={summary?.consumption_complete === false ? `${pendingConsumptionRows.length} 个渠道消耗待核对` : "已覆盖当前范围"}
              icon={<RefreshCw className={cn("size-3.5", summary?.consumption_complete === false ? "text-warning" : "text-brand")} />}
              valueClassName={summary?.consumption_complete === false ? "text-warning" : undefined}
              active={statusFilter === "pending"}
              title="点击筛选待核对渠道"
              onClick={() => setStatusFilter((prev) => (prev === "pending" ? "all" : "pending"))}
            />
            <KpiMetricCard
              label="阶段剩余余额"
              value={money(summary?.ending_balance ?? 0, { precise: true })}
              hint={summary?.ending_balance_complete === false ? `${pendingRows.length} 个渠道缺少结束边界余额` : "范围结束时的余额合计"}
              icon={<WalletCards className={cn("size-3.5", summary?.ending_balance_complete === false ? "text-warning" : "text-brand")} />}
              valueClassName={summary?.ending_balance_complete === false ? "text-warning" : undefined}
              active={statusFilter === "attention"}
              title="点击筛选异常/待关注渠道"
              onClick={() => setStatusFilter((prev) => (prev === "attention" ? "all" : "attention"))}
            />
            <KpiMetricCard
              label="区间净流入"
              value={money(rangeNet, { precise: true })}
              hint="区间充值 - 区间消耗"
              icon={<CircleAlert className={cn("size-3.5", summary?.consumption_complete === false ? "text-warning" : rangeNet >= 0 ? "text-success" : "text-danger")} />}
              valueClassName={summary?.consumption_complete === false ? "text-warning" : rangeNet >= 0 ? "text-success" : "text-danger"}
              active={statusFilter === "negative"}
              title="点击筛选净流出/差额为负渠道"
              onClick={() => setStatusFilter((prev) => (prev === "negative" ? "all" : "negative"))}
            />
          </div>

          {channelRows.length > 0 ? (
            <div className="grid grid-cols-1 gap-3 lg:grid-cols-2">
              <ChannelCompareBarChart
                title="渠道阶段充值 vs 消耗对比"
                subtitle="按区间资金规模展示活跃 Top 8 渠道充值注入与消耗核销"
                badgeText={compareChartData.length > 0 ? `Top ${compareChartData.length}` : undefined}
                mode="income_vs_cost"
                primaryLabel="区间充值"
                secondaryLabel="区间消耗"
                data={compareChartData}
                emptyText="当前范围各渠道均无新增充值或消耗。"
              />
              <ChannelBalanceBarChart
                title="渠道期末余额与风险分布"
                subtitle="优先聚焦负余额预警渠道，并按资金体量呈现阶段末剩余额度"
                badgeText={balanceChartData.length > 0 ? `Top ${balanceChartData.length}` : undefined}
                data={balanceChartData}
                emptyText="当前范围尚无阶段余额采样。"
              />
            </div>
          ) : null}

          <Card className="gap-0 rounded-[var(--ui-panel-radius)] border-border/70 py-0 shadow-none">
            <CardHeader className="flex flex-row items-start justify-between gap-3 px-4 py-3">
              <div>
                <CardTitle className="text-sm font-semibold">渠道期间资金核对</CardTitle>
                <p className="mt-1 text-xs text-muted-foreground">按「区间充值 - 区间消耗」看资金流；默认仅列活跃渠道（余额 &lt; -$0.50 才记为倒挂）。</p>
              </div>
              <Badge variant="outline" className={attentionRows.length > 0 ? "shrink-0 border-warning/30 text-warning" : "shrink-0 border-success/30 text-success"}>
                {attentionRows.length > 0 ? `待处理 ${attentionRows.length}` : "全部正常"}
              </Badge>
            </CardHeader>
            <CardContent className="px-0 pb-0">
              <div className="overflow-x-auto">
                <Table className="w-full min-w-[940px] table-fixed" ariaLabel="渠道充值与消耗汇总表">
                  <colgroup>
                    <col className="w-[8%]" />
                    <col className="w-[26%]" />
                    <col className="w-[12%]" />
                    <col className="w-[12%]" />
                    <col className="w-[13%]" />
                    <col className="w-[18%]" />
                    <col className="w-[11%]" />
                  </colgroup>
                  <TableHeader className="bg-muted/35">
                    <TableRow>
                      <TableHead className="pl-4">
                        <div className="flex items-center gap-2">
                          <Checkbox
                            checked={allVisibleSelected ? true : someVisibleSelected ? "indeterminate" : false}
                            aria-label="全选当前列表"
                            disabled={filteredChannelRows.length === 0}
                            onCheckedChange={(checked) => toggleVisibleChannels(checked === true)}
                          />
                          <span>同步</span>
                        </div>
                      </TableHead>
                      <TableHead>渠道 / 状态</TableHead>
                      <TableHead className="text-right">区间充值</TableHead>
                      <TableHead className="text-right">区间消耗</TableHead>
                      <TableHead className="text-right">阶段剩余余额</TableHead>
                      <TableHead>来源</TableHead>
                      <TableHead className="pr-4 text-right">余额采样</TableHead>
                    </TableRow>
                  </TableHeader>
                  <TableBody>
                    {visibleChannelRows.map((item) => {
                      const stage = stageBalance(item)
                      const negative = isNegativeBalance(stage)
                      const pending = isPendingChannel(item)
                      const pendingConsumption = isPendingConsumption(item)
                      const attention = pending || pendingConsumption
                      return (
                        <TableRow key={item.channel_id} className={negative ? "bg-danger/[0.035]" : attention ? "bg-warning/[0.025]" : undefined}>
                          <TableCell className="pl-4">
                            <Checkbox
                              checked={selectedChannelIDs.has(item.channel_id)}
                              aria-label={`选择 ${item.channel_name}`}
                              onCheckedChange={(checked) => setSelectedChannelIDs((current) => {
                                const next = new Set(current)
                                if (checked) next.add(item.channel_id)
                                else next.delete(item.channel_id)
                                return next
                              })}
                            />
                          </TableCell>
                          <TableCell className="whitespace-normal">
                            <div className="flex flex-wrap items-center gap-2 text-sm font-medium text-foreground">
                              {onOpenChannelEvents ? (
                                <button
                                  type="button"
                                  onClick={() => onOpenChannelEvents(item.channel_id)}
                                  title="点击查看该渠道的充值变动流水"
                                  className="inline-flex cursor-pointer items-center gap-1 truncate text-left hover:text-brand hover:underline"
                                >
                                  <span className="truncate">{item.channel_name || `渠道 #${item.channel_id}`}</span>
                                  <ArrowUpRight className="size-3 shrink-0 text-muted-foreground" />
                                </button>
                              ) : (
                                <span className="truncate">{item.channel_name || `渠道 #${item.channel_id}`}</span>
                              )}
                              {item.archived ? <Badge variant="outline" className="text-xs text-muted-foreground">已归档</Badge> : null}
                              <Badge variant="outline" className={cn("text-xs", negative ? "border-danger/35 text-danger" : attention ? "border-warning/35 text-warning" : "border-success/30 text-success")}>
                                {negative ? <><AlertTriangle className="size-3" />余额倒挂</> : pending ? <><AlertTriangle className="size-3" />待同步</> : pendingConsumption ? <><AlertTriangle className="size-3" />消耗待核对</> : <><CheckCircle2 className="size-3" />正常</>}
                              </Badge>
                            </div>
                            <p className="mt-1 text-xs text-muted-foreground tabular-nums">累计充值 {money(item.total_amount, { precise: true })} · {item.completed_orders} 笔上游订单</p>
                          </TableCell>
                          <TableCell className="text-right font-mono text-sm tabular-nums">{item.range_recharge > 0 ? money(item.range_recharge, { precise: true }) : "-"}</TableCell>
                          <TableCell className={cn("text-right font-mono text-sm tabular-nums", pendingConsumption ? "text-warning" : "text-foreground")}>
                            {item.range_consumption == null ? "未采集" : money(item.range_consumption, { precise: true })}
                          </TableCell>
                          <TableCell className={cn("text-right font-mono text-sm font-semibold tabular-nums", negative ? "text-danger" : stage == null ? "text-muted-foreground" : "text-foreground")}>
                            {stage == null ? "未采集" : money(stage, { precise: true })}
                          </TableCell>
                          <TableCell className="whitespace-normal">
                            <div className="text-sm text-foreground/90">{sourceLabel(item.source)}</div>
                            <div className="mt-0.5 text-xs text-muted-foreground">{item.complete ? "充值数据完整" : "充值数据不完整"} · {pendingConsumption ? "消耗待核对" : "消耗已覆盖"}</div>
                          </TableCell>
                          <TableCell className="pr-4 text-right text-xs text-muted-foreground tabular-nums">{item.ending_balance_at ? relativeTime(item.ending_balance_at) : "未采集"}</TableCell>
                        </TableRow>
                      )
                    })}
                    {!ledger.loading && visibleChannelRows.length === 0 ? (
                      <TableRow>
                        <TableCell colSpan={7} className="h-24 text-center text-sm text-muted-foreground">
                          <div className="flex flex-col items-center justify-center gap-2 py-2">
                            <span>当前筛选没有匹配的渠道。</span>
                            {statusFilter !== "all" || summaryQuery.trim() || channelID !== "all" ? (
                              <Button
                                type="button"
                                variant="outline"
                                size="sm"
                                className="h-7 text-xs"
                                onClick={() => {
                                  setStatusFilter("all")
                                  setSummaryQuery("")
                                  setChannelID("all")
                                }}
                              >
                                重置筛选
                              </Button>
                            ) : null}
                          </div>
                        </TableCell>
                      </TableRow>
                    ) : null}
                  </TableBody>
                </Table>
              </div>
              <DataPagination
                page={currentSummaryPage}
                pageSize={summaryPageSize}
                total={filteredChannelRows.length}
                onPageChange={setSummaryPage}
                onPageSizeChange={setSummaryPageSize}
                itemLabel="个渠道"
              />
            </CardContent>
          </Card>
        </>
      ) : (
        <Card className="gap-0 rounded-[var(--ui-panel-radius)] border-border/70 py-0 shadow-none">
          <CardHeader className="flex flex-row items-start justify-between gap-3 px-4 py-3">
            <div>
              <CardTitle className="text-sm font-semibold">期间充值变化</CardTitle>
              <p className="mt-1 text-xs text-muted-foreground">只显示当前范围内发生变化的充值记录；首次采集的累计基线不占用列表。</p>
            </div>
            <div className="flex items-center gap-2">
              <Badge variant="outline" className="shrink-0 font-mono text-xs text-success">
                合计 {filteredEventDeltaTotal >= 0 ? "+" : ""}{money(filteredEventDeltaTotal, { precise: true })}
              </Badge>
              <Badge variant="outline" className="shrink-0 text-muted-foreground">{filteredEventItems.length} 条</Badge>
            </div>
          </CardHeader>
          <CardContent className="px-0 pb-0">
            <div className="overflow-x-auto">
              <Table className="w-full min-w-[900px] table-fixed" ariaLabel="期间充值变化明细表">
                <colgroup>
                  <col className="w-[17%]" />
                  <col className="w-[18%]" />
                  <col className="w-[11%]" />
                  <col className="w-[13%]" />
                  <col className="w-[13%]" />
                  <col className="w-[13%]" />
                  <col className="w-[15%]" />
                </colgroup>
                <TableHeader className="bg-muted/35">
                  <TableRow>
                    <TableHead className="pl-4">时间</TableHead>
                    <TableHead>渠道</TableHead>
                    <TableHead>变化类型</TableHead>
                    <TableHead className="text-right">充值变化</TableHead>
                    <TableHead className="text-right">变化后累计</TableHead>
                    <TableHead className="text-right">记录时余额</TableHead>
                    <TableHead className="pr-4">来源</TableHead>
                  </TableRow>
                </TableHeader>
                <TableBody>
                  {visibleEventItems.map((item) => {
                    const meta = kindMeta(item)
                    const sampledText = formatFullShanghaiDateTime(item.sampled_at)
                    return (
                      <TableRow key={item.id}>
                        <TableCell className="truncate pl-4 text-xs text-muted-foreground tabular-nums" title={sampledText}>{sampledText}</TableCell>
                        <TableCell className="truncate text-sm font-medium text-foreground" title={item.channel_name || `渠道 #${item.channel_id}`}>{item.channel_name || `渠道 #${item.channel_id}`}</TableCell>
                        <TableCell><Badge variant="outline" className={cn("text-xs", meta.className)}>{meta.label}</Badge></TableCell>
                        <TableCell className={cn("text-right font-mono text-sm font-semibold tabular-nums", item.delta_amount > 0 ? "text-success" : "text-danger")}>
                          {item.delta_amount > 0 ? "+" : ""}{money(item.delta_amount, { precise: true })}
                        </TableCell>
                        <TableCell className="text-right font-mono text-sm tabular-nums">{money(item.total_amount, { precise: true })}</TableCell>
                        <TableCell className={cn("text-right font-mono text-sm tabular-nums", isNegativeBalance(item.balance) && "text-danger")}>
                          {item.balance == null ? "-" : money(item.balance, { precise: true })}
                        </TableCell>
                        <TableCell className="pr-4">
                          <div className="flex items-center gap-1.5 truncate text-xs text-muted-foreground">
                            {item.complete ? <CheckCircle2 className="size-3.5 shrink-0 text-success" /> : <AlertTriangle className="size-3.5 shrink-0 text-warning" />}
                            <span className="truncate">{sourceLabel(item.source)}</span>
                          </div>
                        </TableCell>
                      </TableRow>
                    )
                  })}
                  {!ledger.loading && visibleEventItems.length === 0 ? (
                    <TableRow>
                      <TableCell colSpan={7} className="h-24 text-center text-sm text-muted-foreground">
                        <div className="flex flex-col items-center justify-center gap-2 py-2">
                          <span>当前范围没有真实充值变化。</span>
                          {eventKindFilter !== "all" || eventQuery.trim() || channelID !== "all" ? (
                            <Button
                              type="button"
                              variant="outline"
                              size="sm"
                              className="h-7 text-xs"
                              onClick={() => {
                                setEventKindFilter("all")
                                setEventQuery("")
                                setChannelID("all")
                              }}
                            >
                              重置筛选
                            </Button>
                          ) : null}
                        </div>
                      </TableCell>
                    </TableRow>
                  ) : null}
                </TableBody>
              </Table>
            </div>
            <DataPagination
              page={currentEventsPage}
              pageSize={eventsPageSize}
              total={filteredEventItems.length}
              pageSizeOptions={[15, 30, 50]}
              onPageChange={setEventsPage}
              onPageSizeChange={setEventsPageSize}
              itemLabel="条变化记录"
            />
          </CardContent>
        </Card>
      )}
    </div>
  )
}
