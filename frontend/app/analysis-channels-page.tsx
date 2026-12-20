"use client"

import { useCallback, useEffect, useMemo, useState } from "react"
import { Link } from "react-router-dom"
import { ArrowLeft, Download, TrendingUp } from "lucide-react"
import { toast } from "sonner"
import { Button } from "@/components/ui/button"
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card"
import { DataPagination } from "@/components/ui/data-pagination"
import { DateRangePickerPopover } from "@/components/ui/date-picker"
import { KpiMetricCard } from "@/components/ui/kpi-metric-card"
import { PageHeader } from "@/components/ui/page-header"
import { SearchInput } from "@/components/ui/search-input"
import { Segmented } from "@/components/ui/segmented"
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select"
import { Switch } from "@/components/ui/switch"
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table"
import { InstanceDataNotice } from "@/components/monitor/instance-data-notice"
import { Sub2APIRequiredNotice } from "@/components/monitor/sub2api-required-notice"
import {
  buildClosureQuery,
  percentText,
  type HistoryAnalysisRangeKey,
} from "@/features/ledger/accounting-range"
import { apiDownload } from "@/lib/api"
import type { ChannelType, OHLaoDailyAccountingSnapshot } from "@/lib/api-types"
import { shanghaiDate } from "@/lib/date"
import { channelTypeLabel, money } from "@/lib/format"
import { useOpsWorkspace } from "@/lib/ops-workspace-context"
import { useManualQuery, useOwnedSites, useSystemCapabilities } from "@/lib/queries"
import { NewAPIAnalysisWorkspace, resolveActiveNewAPISite } from "@/features/ledger/newapi-analysis-workspace"
import { useManualRefresh } from "@/lib/use-manual-refresh"
import { cn } from "@/lib/utils"

type ProfitFilter = "all" | "positive" | "negative"
type SortField = "margin" | "revenue" | "cost" | "rate" | "requests"

const RANGE_OPTIONS: ReadonlyArray<{ value: HistoryAnalysisRangeKey; label: string }> = [
  { value: "7d", label: "近7天" },
  { value: "month", label: "本月" },
  { value: "last_month", label: "上月" },
  { value: "custom", label: "自定义" },
]

export default function AnalysisChannelsPage() {
  const { isMainInstance, selectedInstanceID } = useOpsWorkspace()
  const capabilities = useSystemCapabilities()
  const ownedSites = useOwnedSites()
  const sub2Connected = capabilities.data ? capabilities.data.sub2api_connected : true

  const [range, setRange] = useState<HistoryAnalysisRangeKey>("last_month")
  const [customStart, setCustomStart] = useState(() => shanghaiDate(-14))
  const [customEnd, setCustomEnd] = useState(() => shanghaiDate(-1))

  const [searchQuery, setSearchQuery] = useState("")
  const [activeOnly, setActiveOnly] = useState(true)
  const [profitFilter, setProfitFilter] = useState<ProfitFilter>("all")
  const [sortBy, setSortBy] = useState<SortField>("margin")
  const [pageSize, setPageSize] = useState<number>(10)
  const [page, setPage] = useState<number>(1)

  const query = useMemo(() => buildClosureQuery(range, customStart, customEnd), [customEnd, customStart, range])
  const {
    data: snapshot,
    loading,
    error,
    execute,
    abort,
  } = useManualQuery<OHLaoDailyAccountingSnapshot>(null, "读取渠道毛利排行失败")

  const load = useCallback(
    () => execute(`/ohlao/daily-accounting-closures?${query}`),
    [execute, query],
  )

  useEffect(() => {
    if (!isMainInstance || !sub2Connected) {
      abort()
      return
    }
    void load()
  }, [abort, isMainInstance, load, sub2Connected])

  useEffect(() => {
    setPage(1)
  }, [activeOnly, profitFilter, range, customStart, customEnd, searchQuery, sortBy, pageSize])

  const { refreshing, triggerRefresh } = useManualRefresh({
    loading,
    successMessage: "渠道毛利排行已刷新",
    errorMessage: "读取渠道毛利排行失败",
    onRefresh: load,
  })

  async function exportExcel() {
    try {
      const params = new URLSearchParams(query)
      params.delete("include_details")
      const blob = await apiDownload(`/ohlao/daily-accounting-closures.xlsx?${params.toString()}`)
      const url = URL.createObjectURL(blob)
      const anchor = document.createElement("a")
      anchor.href = url
      anchor.download = `OPS渠道毛利排行-${snapshot?.range_label ?? range}-${shanghaiDate()}.xlsx`
      anchor.click()
      setTimeout(() => URL.revokeObjectURL(url), 1000)
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "导出 Excel 失败")
    }
  }

  const allRows = Array.isArray(snapshot?.channel_summary) ? snapshot.channel_summary : []
  const maxAbsMargin = Math.max(...allRows.map((item) => Math.abs(item.channel_margin ?? 0)), 1)

  const filteredRows = useMemo(() => {
    const keyword = searchQuery.trim().toLowerCase()
    const list = allRows.filter((item) => {
      if (activeOnly && item.days === 0 && item.requests === 0 && item.customer_revenue === 0 && item.channel_cost === 0) {
        return false
      }
      if (profitFilter === "positive" && item.channel_margin < 0) return false
      if (profitFilter === "negative" && item.channel_margin >= 0) return false
      if (keyword && !(item.channel_name ?? "").toLowerCase().includes(keyword)) return false
      return true
    })
    return list.slice().sort((a, b) => {
      if (sortBy === "revenue") return b.customer_revenue - a.customer_revenue
      if (sortBy === "cost") return b.channel_cost - a.channel_cost
      if (sortBy === "rate") return (b.profit_rate ?? -Infinity) - (a.profit_rate ?? -Infinity)
      if (sortBy === "requests") return b.requests - a.requests
      return b.channel_margin - a.channel_margin
    })
  }, [activeOnly, allRows, profitFilter, searchQuery, sortBy])

  const activeNewAPISite = resolveActiveNewAPISite(isMainInstance, selectedInstanceID, ownedSites.data, capabilities.data)
  if (activeNewAPISite) {
    return <NewAPIAnalysisWorkspace site={activeNewAPISite} mode="channels" />
  }

  if (!isMainInstance) {
    return (
      <InstanceDataNotice
        title="当前副站尚未接入独立渠道毛利分析"
        detail={`当前选择的实例（${selectedInstanceID}）不会回退展示 Sub2API 主站的渠道毛利排行。`}
      />
    )
  }
  if (capabilities.data && !capabilities.data.sub2api_connected) {
    return <Sub2APIRequiredNotice feature="渠道毛利排行" />
  }

  const totalPages = Math.max(1, Math.ceil(filteredRows.length / pageSize))
  const currentPage = Math.min(page, totalPages)
  const visibleRows = filteredRows.slice((currentPage - 1) * pageSize, currentPage * pageSize)

  const activeCount = allRows.filter((item) => item.requests > 0 || item.days > 0).length
  const totalRevenue = filteredRows.reduce((acc, item) => acc + item.customer_revenue, 0)
  const totalCost = filteredRows.reduce((acc, item) => acc + item.channel_cost, 0)
  const totalMargin = filteredRows.reduce((acc, item) => acc + item.channel_margin, 0)

  return (
    <div className="space-y-4">
      <PageHeader
        icon={<TrendingUp className="size-4" />}
        title="渠道毛利排行"
        description="按收入、成本、净毛利与毛利率排序全渠道盈利表现，定位倒挂来源"
        filters={(
          <>
            <Segmented
              value={range}
              onValueChange={setRange}
              options={RANGE_OPTIONS}
              ariaLabel="渠道排行时间范围"
            />
            {range === "custom" ? (
              <DateRangePickerPopover
                ariaLabel="排行自定义日期范围"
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
          <>
            <Button asChild variant="outline" size="sm" className="h-8 gap-1.5 rounded-[var(--ui-radius)]">
              <Link to="/analysis">
                <ArrowLeft className="size-3.5" />
                返回经营总览
              </Link>
            </Button>
            <Button
              type="button"
              variant="outline"
              size="sm"
              className="h-8 gap-1.5 rounded-[var(--ui-radius)]"
              onClick={() => void exportExcel()}
              disabled={(snapshot?.items?.length ?? 0) === 0 || loading}
            >
              <Download className="size-3.5" />
              导出 Excel
            </Button>
          </>
        )}
        onRefresh={() => void triggerRefresh()}
        refreshing={refreshing}
        refreshLoadingLabel="加载中"
      />

      {error ? (
        <div role="alert" className="rounded-[var(--ui-radius)] border border-danger/30 bg-danger/5 px-3 py-2 text-xs text-danger">
          {error}
        </div>
      ) : null}

      <div className="grid grid-cols-2 gap-2 lg:grid-cols-4">
        <KpiMetricCard
          label="统计渠道"
          value={`${filteredRows.length} 个`}
          hint={`总 ${allRows.length} 个 · 活跃 ${activeCount} 个`}
          progressPercent={allRows.length > 0 ? (activeCount / allRows.length) * 100 : null}
          progressClassName="bg-brand/75"
          active={activeOnly}
          title={activeOnly ? "点击展示含无活跃渠道在内的全部渠道" : "点击仅看当前周期有流量的活跃渠道"}
          onClick={() => setActiveOnly((prev) => !prev)}
        />
        <KpiMetricCard
          label="合计客户收入"
          value={money(totalRevenue, { precise: true })}
          hint="当前筛选合计"
          valueClassName="text-brand"
          active={sortBy === "revenue"}
          title="点击按客户收入由高到低排序"
          onClick={() => setSortBy("revenue")}
        />
        <KpiMetricCard
          label="合计渠道成本"
          value={money(totalCost, { precise: true })}
          hint="日结确认上游扣款"
          valueClassName="text-warning"
          progressPercent={totalRevenue > 0 ? (totalCost / totalRevenue) * 100 : null}
          progressClassName="bg-warning/80"
          active={sortBy === "cost"}
          title="点击按渠道成本由高到低排序"
          onClick={() => setSortBy("cost")}
        />
        <KpiMetricCard
          label="合计渠道毛利"
          value={money(totalMargin, { precise: true })}
          hint={`综合毛利率 ${percentText(totalRevenue > 0 ? totalMargin / totalRevenue : null)}`}
          valueClassName={totalMargin < 0 ? "text-danger" : "text-success"}
          progressPercent={totalRevenue > 0 ? Math.max(4, (Math.abs(totalMargin) / totalRevenue) * 100) : null}
          progressClassName={totalMargin < 0 ? "bg-danger/80" : "bg-success/80"}
          active={sortBy === "margin"}
          title="点击按渠道毛利排序"
          onClick={() => setSortBy("margin")}
        />
      </div>

      <Card className="rounded-[var(--ui-panel-radius)] border-border/70 py-0 shadow-none">
        <CardHeader className="flex flex-col gap-3 border-b border-border/70 px-4 py-3 lg:flex-row lg:items-center lg:justify-between">
          <div>
            <CardTitle className="text-sm font-semibold">渠道累计毛利排行</CardTitle>
          </div>
          <div className="flex flex-wrap items-center gap-2">
            <SearchInput
              value={searchQuery}
              onChange={setSearchQuery}
              placeholder="搜索渠道名…"
              ariaLabel="搜索渠道名"
              className="w-44"
            />
            <label className="flex items-center gap-1.5 rounded-[var(--ui-radius)] border border-border/70 bg-background px-2.5 py-1 text-xs text-muted-foreground">
              <span>仅看活跃渠道</span>
              <Switch checked={activeOnly} onCheckedChange={setActiveOnly} aria-label="仅看活跃渠道" />
            </label>
            <Select value={profitFilter} onValueChange={(v) => setProfitFilter(v as ProfitFilter)}>
              <SelectTrigger size="sm" className="h-8 min-w-24 rounded-[var(--ui-radius)] bg-background"><SelectValue /></SelectTrigger>
              <SelectContent align="end">
                <SelectItem value="all">全部盈亏</SelectItem>
                <SelectItem value="positive">盈利渠道</SelectItem>
                <SelectItem value="negative">倒挂亏损</SelectItem>
              </SelectContent>
            </Select>
            <Select value={sortBy} onValueChange={(v) => setSortBy(v as SortField)}>
              <SelectTrigger size="sm" className="h-8 min-w-28 rounded-[var(--ui-radius)] bg-background"><SelectValue /></SelectTrigger>
              <SelectContent align="end">
                <SelectItem value="margin">按渠道毛利</SelectItem>
                <SelectItem value="revenue">按客户收入</SelectItem>
                <SelectItem value="cost">按渠道成本</SelectItem>
                <SelectItem value="rate">按毛利率</SelectItem>
                <SelectItem value="requests">按请求次数</SelectItem>
              </SelectContent>
            </Select>
          </div>
        </CardHeader>
        <CardContent className="p-0">
          <div className="overflow-x-auto">
            <Table className="w-full min-w-[880px] table-fixed" ariaLabel="渠道毛利排行表">
              <colgroup>
                <col className="w-[5%]" />
                <col className="w-[25%]" />
                <col className="w-[10%]" />
                <col className="w-[11%]" />
                <col className="w-[12%]" />
                <col className="w-[12%]" />
                <col className="w-[15%]" />
                <col className="w-[10%]" />
              </colgroup>
              <TableHeader className="bg-muted/35">
                <TableRow>
                  <TableHead className="pl-4">#</TableHead>
                  <TableHead>渠道</TableHead>
                  <TableHead className="text-right">活跃天数</TableHead>
                  <TableHead className="text-right">请求次数</TableHead>
                  <TableHead className="text-right">客户收入</TableHead>
                  <TableHead className="text-right">渠道成本</TableHead>
                  <TableHead className="text-right">渠道毛利</TableHead>
                  <TableHead className="pr-4 text-right">毛利率</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {visibleRows.map((ch, idx) => (
                  <TableRow key={`${ch.channel_id}-${ch.channel_name}`}>
                    <TableCell className="pl-4 font-mono text-sm text-muted-foreground tabular-nums">
                      {(currentPage - 1) * pageSize + idx + 1}
                    </TableCell>
                    <TableCell>
                      <p className="truncate text-sm font-medium text-foreground" title={ch.channel_name || `渠道 #${ch.channel_id}`}>
                        {ch.channel_name || `渠道 #${ch.channel_id}`}
                      </p>
                      {ch.channel_type ? <p className="mt-0.5 text-xs text-muted-foreground">{channelTypeLabel(ch.channel_type as ChannelType)}</p> : null}
                    </TableCell>
                    <TableCell className="text-right font-mono text-sm tabular-nums">{ch.days ?? 0} 天</TableCell>
                    <TableCell className="text-right font-mono text-sm tabular-nums">{(ch.requests ?? 0).toLocaleString()}</TableCell>
                    <TableCell className="text-right font-mono text-sm tabular-nums">{money(ch.customer_revenue, { precise: true })}</TableCell>
                    <TableCell className="text-right font-mono text-sm tabular-nums">{money(ch.channel_cost, { precise: true })}</TableCell>
                    <TableCell className={cn("text-right font-mono text-sm font-semibold tabular-nums", ch.channel_margin < 0 ? "text-danger" : "text-success")}>
                      <div className="flex flex-col items-end gap-1.5">
                        <span>{money(ch.channel_margin, { precise: true })}</span>
                        <span className="h-[2.5px] w-24 overflow-hidden rounded-full bg-muted/55" aria-hidden="true">
                          <span
                            className={cn(
                              "block h-full rounded-full transition-[width] duration-300 ease-out",
                              ch.channel_margin < 0 ? "bg-danger/80" : "bg-success/80",
                            )}
                            style={{ width: `${Math.max(4, Math.min(100, Math.round((Math.abs(ch.channel_margin) / maxAbsMargin) * 100)))}%` }}
                          />
                        </span>
                      </div>
                    </TableCell>
                    <TableCell className={cn("pr-4 text-right font-mono text-sm font-semibold tabular-nums", ch.channel_margin < 0 ? "text-danger" : "text-success")}>
                      {percentText(ch.profit_rate)}
                    </TableCell>
                  </TableRow>
                ))}
                {!loading && visibleRows.length === 0 ? (
                  <TableRow>
                    <TableCell colSpan={8} className="py-10 text-center">
                      <p className="text-sm font-medium text-foreground">当前筛选没有匹配的渠道记录</p>
                      {(searchQuery.trim() !== "" || profitFilter !== "all" || activeOnly) ? (
                        <Button
                          type="button"
                          variant="outline"
                          size="sm"
                          className="mt-2.5 h-8 text-xs"
                          onClick={() => {
                            setSearchQuery("")
                            setProfitFilter("all")
                            setActiveOnly(false)
                          }}
                        >
                          重置全部筛选
                        </Button>
                      ) : null}
                    </TableCell>
                  </TableRow>
                ) : null}
              </TableBody>
            </Table>
          </div>
          <DataPagination
            page={currentPage}
            pageSize={pageSize}
            total={filteredRows.length}
            onPageChange={setPage}
            onPageSizeChange={setPageSize}
            itemLabel="个渠道"
          />
        </CardContent>
      </Card>
    </div>
  )
}
