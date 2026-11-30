"use client"

import { useEffect, useMemo, useRef, useState } from "react"
import { AlertTriangle, ArrowLeft, ArrowUpRight, CheckCircle2, CircleAlert, History, RefreshCw, Search, WalletCards } from "lucide-react"
import { toast } from "sonner"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Checkbox } from "@/components/ui/checkbox"
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card"
import { Input } from "@/components/ui/input"
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select"
import { Switch } from "@/components/ui/switch"
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table"
import { apiFetch } from "@/lib/api"
import { money, relativeTime } from "@/lib/format"
import { useOHLaoRechargeLedger } from "@/lib/queries"
import { cn } from "@/lib/utils"
import { ChannelBalanceBarChart, ChannelCompareBarChart } from "@/components/charts/finance-charts"
import type { OHLaoRechargeLedgerItem, OHLaoRechargeLedgerSyncSnapshot } from "@/lib/api-types"

type RangeKey = "today" | "yesterday" | "7d" | "30d" | "all" | "custom"
type StatusFilter = "all" | "attention" | "negative" | "pending"
type EventKindFilter = "all" | "recharge" | "correction" | "baseline"

const selectedChannelsStorageKey = "ohlao.recharge-ledger.selected-channel-ids.v1"

function localDate(offset = 0) {
  const date = new Date()
  date.setDate(date.getDate() + offset)
  return date.toLocaleDateString("en-CA", { timeZone: "Asia/Shanghai" })
}

function rangeDates(key: RangeKey, customStart: string, customEnd: string) {
  switch (key) {
    case "today": return { start: localDate(), end: localDate() }
    case "yesterday": return { start: localDate(-1), end: localDate(-1) }
    case "7d": return { start: localDate(-6), end: localDate() }
    case "30d": return { start: localDate(-29), end: localDate() }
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
    case "redeem_history": return "兑换记录"
    case "payment_orders": return "支付订单"
    default: return source || "待同步"
  }
}

function dateTime(value: string) {
  return new Intl.DateTimeFormat("zh-CN", {
    timeZone: "Asia/Shanghai",
    year: "numeric",
    month: "2-digit",
    day: "2-digit",
    hour: "2-digit",
    minute: "2-digit",
    second: "2-digit",
    hour12: false,
  }).format(new Date(value))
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
  onOpenEvents,
  onOpenSummary,
}: {
  view?: "summary" | "events"
  onOpenEvents?: () => void
  onOpenSummary?: () => void
} = {}) {
  const [range, setRange] = useState<RangeKey>("30d")
  const [customStart, setCustomStart] = useState(localDate(-29))
  const [customEnd, setCustomEnd] = useState(localDate())
  const [channelID, setChannelID] = useState("all")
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
  const channelOptions = useMemo(
    () => (ledger.data?.channels ?? []).map((item) => ({ id: item.channel_id, name: item.channel_name || `渠道 #${item.channel_id}` })),
    [ledger.data?.channels],
  )

  useEffect(() => {
    try {
      const raw = window.localStorage.getItem(selectedChannelsStorageKey)
      if (raw == null) {
        savedSelectionRef.current = null
      } else {
        const values: unknown = JSON.parse(raw)
        savedSelectionRef.current = new Set(
          Array.isArray(values) ? values.filter((value): value is number => Number.isInteger(value) && value > 0) : [],
        )
      }
    } catch {
      savedSelectionRef.current = null
    }
    setSelectionReady(true)
  }, [])

  useEffect(() => {
    if (!selectionReady || !ledger.data || selectionInitializedRef.current) return
    selectionInitializedRef.current = true
    const visibleIDs = new Set(ledger.data.channels.map((item) => item.channel_id))
    const saved = savedSelectionRef.current
    if (saved != null) {
      setSelectedChannelIDs(new Set([...saved].filter((id) => visibleIDs.has(id))))
      return
    }
    setSelectedChannelIDs(new Set(
      ledger.data.channels
        .filter((item) => isPendingChannel(item) || isNegativeBalance(stageBalance(item)))
        .map((item) => item.channel_id),
    ))
  }, [ledger.data, selectionReady])

  useEffect(() => {
    if (!selectionInitializedRef.current) return
    try {
      window.localStorage.setItem(selectedChannelsStorageKey, JSON.stringify([...selectedChannelIDs].sort((a, b) => a - b)))
    } catch {
      // A private browsing policy may make localStorage unavailable.
    }
  }, [selectedChannelIDs])

  const snapshot = ledger.data
  const summary = snapshot?.summary
  const items = snapshot?.items ?? []
  const channelRows = snapshot?.channels ?? []
  const negativeRows = channelRows.filter((item) => isNegativeBalance(stageBalance(item)))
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
        return {
          name: item.channel_name || `渠道 #${item.channel_id}`,
          primary: Number(item.range_recharge.toFixed(4)),
          secondary: Number(consumption.toFixed(4)),
          margin: Number((item.range_recharge - consumption).toFixed(4)),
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
          balance: Number(bal.toFixed(4)),
          recharge: Number(item.range_recharge.toFixed(4)),
          consumption: Number((item.range_consumption ?? 0).toFixed(4)),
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
    <div className="space-y-3">
      <div className="flex flex-col gap-2 rounded-md border border-border/70 bg-muted/15 px-3 py-2.5 lg:flex-row lg:items-center lg:justify-between">
        <div className="min-w-0">
          <p className="text-sm font-medium">{view === "events" ? "期间充值明细" : "渠道资金核对"}</p>
          <p className="mt-0.5 text-xs text-muted-foreground">
            {view === "events"
              ? "逐笔核对区间内发生的新增充值与累计修正，首次基线不混入变化流。"
              : "看清这段时间充了多少、消耗多少，以及结束时还剩多少；每日边界自动采集。"}
          </p>
        </div>
        <div className="flex flex-wrap items-center gap-2">
          {view === "events" && onOpenSummary ? (
            <Button variant="outline" size="sm" className="h-7 gap-1 px-2.5 text-xs" onClick={onOpenSummary}>
              <ArrowLeft className="size-3.5" />
              返回充值汇总
            </Button>
          ) : null}
          {view === "summary" && onOpenEvents ? (
            <Button variant="outline" size="sm" className="h-7 gap-1 px-2.5 text-xs" onClick={onOpenEvents}>
              查看期间充值明细（{changeItems.length} 条）
              <ArrowUpRight className="size-3.5" />
            </Button>
          ) : null}
          <Badge variant="outline" className="w-fit shrink-0 border-success/30 text-success">自动同步已启用</Badge>
        </div>
      </div>

      <div className="flex flex-col gap-2 lg:flex-row lg:items-center lg:justify-between">
        <div className="flex flex-wrap items-center gap-1.5">
          {([
            ["today", "今日"],
            ["yesterday", "昨日"],
            ["7d", "近7天"],
            ["30d", "近30天"],
            ["all", "全部"],
            ["custom", "自定义"],
          ] as Array<[RangeKey, string]>).map(([value, label]) => (
            <Button key={value} type="button" size="sm" variant={range === value ? "default" : "outline"} className="h-8 px-2.5 text-xs" onClick={() => setRange(value)}>
              {label}
            </Button>
          ))}
          {range === "custom" ? (
            <div className="flex items-center gap-1 rounded-md border border-border bg-muted/25 p-1">
              <input type="date" value={customStart} max={customEnd} onChange={(event) => setCustomStart(event.target.value)} className="h-7 rounded border border-border bg-background px-2 text-xs outline-none" />
              <span className="px-1 text-xs text-muted-foreground">至</span>
              <input type="date" value={customEnd} min={customStart} onChange={(event) => setCustomEnd(event.target.value)} className="h-7 rounded border border-border bg-background px-2 text-xs outline-none" />
            </div>
          ) : null}
        </div>
        <div className="flex flex-wrap items-center gap-2">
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
              <SelectTrigger size="sm" className="h-8 min-w-32 bg-background"><SelectValue /></SelectTrigger>
              <SelectContent align="end">
                <SelectItem value="all">全部状态</SelectItem>
                <SelectItem value="attention">待处理</SelectItem>
                <SelectItem value="negative">余额倒挂</SelectItem>
                <SelectItem value="pending">待核对</SelectItem>
              </SelectContent>
            </Select>
          ) : (
            <Select value={eventKindFilter} onValueChange={(value) => setEventKindFilter(value as EventKindFilter)}>
              <SelectTrigger size="sm" className="h-8 min-w-32 bg-background"><SelectValue /></SelectTrigger>
              <SelectContent align="end">
                <SelectItem value="all">全部类型</SelectItem>
                <SelectItem value="recharge">新增充值</SelectItem>
                <SelectItem value="correction">累计修正</SelectItem>
                <SelectItem value="baseline">累计基线</SelectItem>
              </SelectContent>
            </Select>
          )}
          <div className="relative w-36">
            <Search className="pointer-events-none absolute left-2.5 top-2 size-3.5 text-muted-foreground" />
            <Input
              value={view === "summary" ? summaryQuery : eventQuery}
              onChange={(event) => (view === "summary" ? setSummaryQuery(event.target.value) : setEventQuery(event.target.value))}
              placeholder="搜索渠道…"
              aria-label="搜索渠道名称"
              className="h-8 pl-8 text-xs"
            />
          </div>
          <Select value={channelID} onValueChange={setChannelID}>
            <SelectTrigger size="sm" className="h-8 min-w-40 bg-background"><SelectValue placeholder="全部渠道" /></SelectTrigger>
            <SelectContent align="end">
              <SelectItem value="all">全部渠道</SelectItem>
              {channelOptions.map((channel) => <SelectItem key={channel.id} value={String(channel.id)}>{channel.name}</SelectItem>)}
            </SelectContent>
          </Select>
          {view === "summary" ? (
            <Button size="sm" className="h-8 min-w-32 gap-1.5" onClick={syncLedger} disabled={syncing || !selectionReady || selectedChannelIDs.size === 0} aria-busy={syncing}>
              <RefreshCw className={cn("size-3.5", syncing ? "animate-spin" : "")} />
              {syncing ? `补采中 ${syncProgress.completed}/${syncProgress.total}` : `同步所选 ${selectedChannelIDs.size}`}
            </Button>
          ) : (
            <Button variant="outline" size="sm" className="h-8 gap-1.5" onClick={() => ledger.refetch()} disabled={ledger.fetching}>
              <RefreshCw className={cn("size-3.5", ledger.fetching ? "animate-spin" : "")} />
              刷新
            </Button>
          )}
        </div>
      </div>

      {ledger.error ? <div className="rounded-[var(--ui-radius)] border border-danger/30 bg-danger/5 px-3 py-2 text-sm text-danger">{ledger.error}</div> : null}

      {view === "summary" ? (
        <>
          <div className="grid grid-cols-2 gap-2 lg:grid-cols-4">
            <LedgerMetric label="区间充值" value={money(summary?.range_recharge ?? 0, { precise: true })} hint={changeItems.length > 0 ? `${changeItems.length} 条充值变化` : "当前范围没有新增充值"} icon={History} tone={summary?.range_recharge ? "success" : "brand"} />
            <LedgerMetric label="区间消耗" value={money(summary?.range_consumption ?? 0, { precise: true })} hint={summary?.consumption_complete === false ? `${pendingConsumptionRows.length} 个渠道消耗待核对` : "已覆盖当前范围"} icon={RefreshCw} tone={summary?.consumption_complete === false ? "warning" : "brand"} />
            <LedgerMetric label="阶段剩余余额" value={money(summary?.ending_balance ?? 0, { precise: true })} hint={summary?.ending_balance_complete === false ? `${pendingRows.length} 个渠道缺少结束边界余额` : "范围结束时的余额合计"} icon={WalletCards} tone={summary?.ending_balance_complete === false ? "warning" : "brand"} />
            <LedgerMetric label="区间净流入" value={money(rangeNet, { precise: true })} hint="区间充值 - 区间消耗" icon={CircleAlert} tone={summary?.consumption_complete === false ? "warning" : rangeNet >= 0 ? "success" : "danger"} />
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
                <p className="mt-1 text-xs text-muted-foreground">按“区间充值 - 区间消耗”看资金流；默认仅列活跃渠道（余额 &lt; -$0.50 才记为倒挂）。</p>
              </div>
              <Badge variant="outline" className={attentionRows.length > 0 ? "shrink-0 border-warning/30 text-warning" : "shrink-0 border-success/30 text-success"}>{attentionRows.length > 0 ? `待处理 ${attentionRows.length}` : "全部正常"}</Badge>
            </CardHeader>
            <CardContent className="px-0 pb-0">
              <div className="overflow-x-auto">
                <Table className="min-w-[960px]">
                  <TableHeader>
                    <TableRow>
                      <TableHead className="w-20 pl-4"><div className="flex items-center gap-2"><Checkbox checked={allVisibleSelected ? true : someVisibleSelected ? "indeterminate" : false} aria-label="全选当前列表" disabled={filteredChannelRows.length === 0} onCheckedChange={(checked) => toggleVisibleChannels(checked === true)} /><span>同步</span></div></TableHead>
                      <TableHead>渠道 / 状态</TableHead>
                      <TableHead className="text-right">区间充值</TableHead>
                      <TableHead className="text-right">区间消耗</TableHead>
                      <TableHead className="text-right">阶段剩余余额</TableHead>
                      <TableHead>来源</TableHead>
                      <TableHead className="text-right">余额采样</TableHead>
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
                          <TableCell className="pl-4"><Checkbox checked={selectedChannelIDs.has(item.channel_id)} aria-label={`选择 ${item.channel_name}`} onCheckedChange={(checked) => setSelectedChannelIDs((current) => { const next = new Set(current); if (checked) next.add(item.channel_id); else next.delete(item.channel_id); return next })} /></TableCell>
                          <TableCell>
                            <div className="flex flex-wrap items-center gap-2 font-medium">
                              <span>{item.channel_name || `渠道 #${item.channel_id}`}</span>
                              {item.archived ? <Badge variant="outline" className="text-muted-foreground">已归档</Badge> : null}
                              <Badge variant="outline" className={negative ? "border-danger/35 text-danger" : attention ? "border-warning/35 text-warning" : "border-success/30 text-success"}>
                                {negative ? <><AlertTriangle className="size-3" />余额倒挂</> : pending ? <><AlertTriangle className="size-3" />待同步</> : pendingConsumption ? <><AlertTriangle className="size-3" />消耗待核对</> : <><CheckCircle2 className="size-3" />正常</>}
                              </Badge>
                            </div>
                            <p className="mt-1 text-[11px] text-muted-foreground">累计充值 {money(item.total_amount, { precise: true })} · {item.completed_orders} 笔上游订单</p>
                          </TableCell>
                          <TableCell className="text-right font-mono tabular-nums">{item.range_recharge > 0 ? money(item.range_recharge, { precise: true }) : "-"}</TableCell>
                          <TableCell className={cn("text-right font-mono tabular-nums", pendingConsumption ? "text-warning" : "text-foreground")}>
                            {item.range_consumption == null ? "未采集" : money(item.range_consumption, { precise: true })}
                          </TableCell>
                          <TableCell className={cn("text-right font-mono font-semibold tabular-nums", negative ? "text-danger" : stage == null ? "text-muted-foreground" : "text-foreground")}>
                            {stage == null ? "未采集" : money(stage, { precise: true })}
                          </TableCell>
                          <TableCell><div className="text-xs text-muted-foreground">{sourceLabel(item.source)}</div><div className="mt-1 text-[11px] text-muted-foreground">{item.complete ? "充值数据完整" : "充值数据不完整"} · {pendingConsumption ? "消耗待核对" : "消耗已覆盖"}</div></TableCell>
                          <TableCell className="text-right text-xs text-muted-foreground">{item.ending_balance_at ? relativeTime(item.ending_balance_at) : "未采集"}</TableCell>
                        </TableRow>
                      )
                    })}
                    {!ledger.loading && visibleChannelRows.length === 0 ? <TableRow><TableCell colSpan={7} className="h-24 text-center text-sm text-muted-foreground">当前筛选没有渠道。</TableCell></TableRow> : null}
                  </TableBody>
                </Table>
              </div>
              <div className="flex flex-wrap items-center justify-between gap-3 border-t border-border/70 px-4 py-2.5 text-xs text-muted-foreground">
                <span>共 {filteredChannelRows.length} 个渠道 · 第 {currentSummaryPage} / {summaryTotalPages} 页</span>
                <div className="flex items-center gap-2">
                  <Badge variant="outline" className="text-[11px] font-normal">每页</Badge>
                  <Select value={String(summaryPageSize)} onValueChange={(value) => setSummaryPageSize(Number(value))}>
                    <SelectTrigger size="sm" className="h-7 w-16 bg-background text-xs"><SelectValue /></SelectTrigger>
                    <SelectContent align="end">
                      <SelectItem value="10">10</SelectItem>
                      <SelectItem value="20">20</SelectItem>
                      <SelectItem value="50">50</SelectItem>
                    </SelectContent>
                  </Select>
                  <Button variant="outline" size="sm" className="h-7 px-2.5 text-xs" disabled={currentSummaryPage <= 1} onClick={() => setSummaryPage((p) => Math.max(1, p - 1))}>
                    上一页
                  </Button>
                  <Button variant="outline" size="sm" className="h-7 px-2.5 text-xs" disabled={currentSummaryPage >= summaryTotalPages} onClick={() => setSummaryPage((p) => Math.min(summaryTotalPages, p + 1))}>
                    下一页
                  </Button>
                </div>
              </div>
            </CardContent>
          </Card>
        </>
      ) : (
        <Card className="gap-0 border-border/70 py-0 shadow-none">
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
              <Table className="min-w-[900px]">
                <TableHeader><TableRow><TableHead className="pl-4">时间</TableHead><TableHead>渠道</TableHead><TableHead>变化类型</TableHead><TableHead className="text-right">充值变化</TableHead><TableHead className="text-right">变化后累计</TableHead><TableHead className="text-right">记录时余额</TableHead><TableHead>来源</TableHead></TableRow></TableHeader>
                <TableBody>
                  {visibleEventItems.map((item) => {
                    const meta = kindMeta(item)
                    return (
                      <TableRow key={item.id}>
                        <TableCell className="pl-4 text-xs text-muted-foreground" title={dateTime(item.sampled_at)}>{dateTime(item.sampled_at)}</TableCell>
                        <TableCell className="font-medium">{item.channel_name || `渠道 #${item.channel_id}`}</TableCell>
                        <TableCell><Badge variant="outline" className={meta.className}>{meta.label}</Badge></TableCell>
                        <TableCell className={cn("text-right font-mono font-semibold tabular-nums", item.delta_amount > 0 ? "text-success" : "text-danger")}>{item.delta_amount > 0 ? "+" : ""}{money(item.delta_amount, { precise: true })}</TableCell>
                        <TableCell className="text-right font-mono tabular-nums">{money(item.total_amount, { precise: true })}</TableCell>
                        <TableCell className={cn("text-right font-mono tabular-nums", isNegativeBalance(item.balance) && "text-danger")}>{item.balance == null ? "-" : money(item.balance, { precise: true })}</TableCell>
                        <TableCell><div className="flex items-center gap-1.5 text-xs text-muted-foreground">{item.complete ? <CheckCircle2 className="size-3.5 text-success" /> : <AlertTriangle className="size-3.5 text-warning" />}{sourceLabel(item.source)}</div></TableCell>
                      </TableRow>
                    )
                  })}
                  {!ledger.loading && visibleEventItems.length === 0 ? <TableRow><TableCell colSpan={7} className="h-24 text-center text-sm text-muted-foreground">当前范围没有真实充值变化。</TableCell></TableRow> : null}
                </TableBody>
              </Table>
            </div>
            <div className="flex flex-wrap items-center justify-between gap-3 border-t border-border/70 px-4 py-2.5 text-xs text-muted-foreground">
              <span>共 {filteredEventItems.length} 条变化记录 · 第 {currentEventsPage} / {eventsTotalPages} 页</span>
              <div className="flex items-center gap-2">
                <Badge variant="outline" className="text-[11px] font-normal">每页</Badge>
                <Select value={String(eventsPageSize)} onValueChange={(value) => setEventsPageSize(Number(value))}>
                  <SelectTrigger size="sm" className="h-7 w-16 bg-background text-xs"><SelectValue /></SelectTrigger>
                  <SelectContent align="end">
                    <SelectItem value="15">15</SelectItem>
                    <SelectItem value="30">30</SelectItem>
                    <SelectItem value="50">50</SelectItem>
                  </SelectContent>
                </Select>
                <Button variant="outline" size="sm" className="h-7 px-2.5 text-xs" disabled={currentEventsPage <= 1} onClick={() => setEventsPage((p) => Math.max(1, p - 1))}>
                  上一页
                </Button>
                <Button variant="outline" size="sm" className="h-7 px-2.5 text-xs" disabled={currentEventsPage >= eventsTotalPages} onClick={() => setEventsPage((p) => Math.min(eventsTotalPages, p + 1))}>
                  下一页
                </Button>
              </div>
            </div>
          </CardContent>
        </Card>
      )}
    </div>
  )
}

function LedgerMetric({ label, value, hint, icon: Icon, tone = "brand" }: { label: string; value: string; hint: string; icon: typeof WalletCards; tone?: "brand" | "success" | "warning" | "danger" }) {
  const tones = { brand: "bg-brand/10 text-brand", success: "bg-success/10 text-success", warning: "bg-warning/10 text-warning", danger: "bg-danger/10 text-danger" }
  return (
    <Card className="min-w-0 border-border/70 py-0 shadow-none">
      <CardContent className="flex h-full items-start justify-between gap-3 p-3">
        <div className="min-w-0"><p className="text-xs text-muted-foreground">{label}</p><p className="mt-1 break-all font-mono text-base font-semibold tabular-nums">{value}</p><p className="mt-1 text-[11px] text-muted-foreground">{hint}</p></div>
        <span className={cn("flex size-8 shrink-0 items-center justify-center rounded-md", tones[tone])}><Icon className="size-4" /></span>
      </CardContent>
    </Card>
  )
}
