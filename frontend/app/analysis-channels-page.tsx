"use client"

import { useEffect, useMemo, useRef, useState } from "react"
import { Link } from "react-router-dom"
import { ArrowLeft, Download, RefreshCw, Search, TrendingUp } from "lucide-react"
import { toast } from "sonner"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card"
import { Input } from "@/components/ui/input"
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select"
import { Switch } from "@/components/ui/switch"
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table"
import { InstanceDataNotice } from "@/components/monitor/instance-data-notice"
import { Sub2APIRequiredNotice } from "@/components/monitor/sub2api-required-notice"
import {
  buildClosureQuery,
  percentText,
  shanghaiDate,
  type HistoryAnalysisRangeKey,
} from "@/features/ledger/accounting-range"
import { apiDownload, apiFetch } from "@/lib/api"
import type { ChannelType, OHLaoDailyAccountingSnapshot } from "@/lib/api-types"
import { channelTypeLabel, money } from "@/lib/format"
import { useOpsWorkspace } from "@/lib/ops-workspace-context"
import { useSystemCapabilities } from "@/lib/queries"
import { cn } from "@/lib/utils"

type ProfitFilter = "all" | "positive" | "negative"
type SortField = "margin" | "revenue" | "cost" | "rate" | "requests"

export default function AnalysisChannelsPage() {
  const { isMainInstance, selectedInstanceID } = useOpsWorkspace()
  const capabilities = useSystemCapabilities()
  const sub2Connected = capabilities.data ? capabilities.data.sub2api_connected : true

  const [range, setRange] = useState<HistoryAnalysisRangeKey>("last_month")
  const [customStart, setCustomStart] = useState(() => shanghaiDate(-14))
  const [customEnd, setCustomEnd] = useState(() => shanghaiDate(-1))
  const [snapshot, setSnapshot] = useState<OHLaoDailyAccountingSnapshot | null>(null)
  const [loading, setLoading] = useState(false)
  const [error, setError] = useState<string | null>(null)

  const [searchQuery, setSearchQuery] = useState("")
  const [activeOnly, setActiveOnly] = useState(true)
  const [profitFilter, setProfitFilter] = useState<ProfitFilter>("all")
  const [sortBy, setSortBy] = useState<SortField>("margin")
  const [pageSize, setPageSize] = useState<number>(10)
  const [page, setPage] = useState<number>(1)

  const query = useMemo(() => buildClosureQuery(range, customStart, customEnd), [customEnd, customStart, range])
  const abortRef = useRef<AbortController | null>(null)
  const mountedRef = useRef(true)

  useEffect(() => {
    mountedRef.current = true
    return () => {
      mountedRef.current = false
      abortRef.current?.abort()
    }
  }, [])

  async function load(q: string) {
    abortRef.current?.abort()
    const controller = new AbortController()
    abortRef.current = controller
    setLoading(true)
    setError(null)
    try {
      const data = await apiFetch<OHLaoDailyAccountingSnapshot>(
        `/ohlao/daily-accounting-closures?${q}`,
        { signal: controller.signal },
      )
      if (controller.signal.aborted || !mountedRef.current) return
      setSnapshot(data)
    } catch (err) {
      if (controller.signal.aborted || !mountedRef.current) return
      setError(err instanceof Error ? err.message : "读取渠道毛利排行失败")
    } finally {
      if (!controller.signal.aborted && mountedRef.current) {
        setLoading(false)
      }
    }
  }

  useEffect(() => {
    if (!isMainInstance || !sub2Connected) return
    void load(query)
    return () => {
      abortRef.current?.abort()
    }
  }, [isMainInstance, query, sub2Connected])

  useEffect(() => {
    setPage(1)
  }, [activeOnly, profitFilter, range, customStart, customEnd, searchQuery, sortBy, pageSize])

  async function exportExcel() {
    try {
      const params = new URLSearchParams(query)
      params.delete("include_details")
      const blob = await apiDownload(`/ohlao/daily-accounting-closures.xlsx?${params.toString()}`)
      const url = URL.createObjectURL(blob)
      const anchor = document.createElement("a")
      anchor.href = url
      anchor.download = `OHLao渠道毛利排行-${snapshot?.range_label ?? range}-${shanghaiDate()}.xlsx`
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
      <div className="flex flex-wrap items-center justify-between gap-3 border-b border-border/70 pb-3">
        <div className="flex flex-wrap items-center gap-2">
          <div className="flex items-center gap-2 text-sm font-semibold text-foreground">
            <TrendingUp className="size-4 text-brand" />
            <span>渠道毛利排行</span>
          </div>
          <div className="flex flex-wrap items-center gap-1 rounded-[var(--ui-radius)] border border-border/70 bg-muted/25 p-0.5">
            {([
              ["7d", "近7天"],
              ["month", "本月"],
              ["last_month", "上月"],
              ["custom", "自定义"],
            ] as Array<[HistoryAnalysisRangeKey, string]>).map(([value, label]) => (
              <Button
                key={value}
                type="button"
                size="sm"
                variant={range === value ? "default" : "ghost"}
                className="h-7 rounded-[calc(var(--ui-radius)-2px)] px-2.5 text-xs"
                onClick={() => setRange(value)}
              >
                {label}
              </Button>
            ))}
          </div>
          {range === "custom" ? (
            <div className="flex items-center gap-1.5">
              <input
                type="date"
                aria-label="排行开始日期"
                value={customStart}
                max={customEnd}
                onChange={(e) => setCustomStart(e.target.value)}
                className="h-8 rounded-[var(--ui-radius)] border border-input bg-background px-2 text-xs"
              />
              <span className="text-xs text-muted-foreground">至</span>
              <input
                type="date"
                aria-label="排行结束日期"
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
          <Button asChild variant="outline" size="sm" className="h-9 gap-1.5">
            <Link to="/analysis">
              <ArrowLeft className="size-3.5" />
              返回经营总览
            </Link>
          </Button>
          <Button
            type="button"
            variant="outline"
            size="sm"
            className="h-9 gap-1.5"
            onClick={() => void exportExcel()}
            disabled={(snapshot?.items?.length ?? 0) === 0 || loading}
          >
            <Download className="size-3.5" />
            导出 Excel
          </Button>
          <Button variant="outline" size="sm" className="h-9 min-w-24 gap-1.5" onClick={() => void load(query)} disabled={loading}>
            <RefreshCw className={cn("size-3.5", loading && "animate-spin")} />
            {loading ? "加载中" : "刷新"}
          </Button>
        </div>
      </div>

      {error ? (
        <div role="alert" className="rounded-[var(--ui-radius)] border border-danger/30 bg-danger/5 px-3 py-2 text-xs text-danger">
          {error}
        </div>
      ) : null}

      <div className="grid grid-cols-2 gap-2 lg:grid-cols-4">
        <Card className="rounded-[var(--ui-panel-radius)] border-border/70 py-0 shadow-none">
          <CardContent className="space-y-1 px-3 py-2.5">
            <p className="text-[0.75rem] text-muted-foreground">统计渠道</p>
            <p className="font-mono text-lg font-bold leading-tight tabular-nums">{filteredRows.length} 个</p>
            <div className="flex items-center justify-between gap-2 text-[0.75rem] text-muted-foreground">
              <span className="truncate">总 {allRows.length} 个 · 活跃 {activeCount} 个</span>
              {allRows.length > 0 ? (
                <span className="h-1 w-14 shrink-0 overflow-hidden rounded-full bg-muted/60" aria-hidden="true">
                  <span
                    className="block h-full rounded-full bg-brand/75"
                    style={{ width: `${Math.min(100, Math.round((activeCount / allRows.length) * 100))}%` }}
                  />
                </span>
              ) : null}
            </div>
          </CardContent>
        </Card>
        <Card className="rounded-[var(--ui-panel-radius)] border-border/70 py-0 shadow-none">
          <CardContent className="space-y-1 px-3 py-2.5">
            <p className="text-[0.75rem] text-muted-foreground">合计客户收入</p>
            <p className="font-mono text-lg font-bold leading-tight text-brand tabular-nums">{money(totalRevenue, { precise: true })}</p>
            <p className="text-[0.75rem] text-muted-foreground">当前筛选合计</p>
          </CardContent>
        </Card>
        <Card className="rounded-[var(--ui-panel-radius)] border-border/70 py-0 shadow-none">
          <CardContent className="space-y-1 px-3 py-2.5">
            <p className="text-[0.75rem] text-muted-foreground">合计渠道成本</p>
            <p className="font-mono text-lg font-bold leading-tight text-warning tabular-nums">{money(totalCost, { precise: true })}</p>
            <div className="flex items-center justify-between gap-2 text-[0.75rem] text-muted-foreground">
              <span>日结确认上游扣款</span>
              {totalRevenue > 0 ? (
                <span className="h-1 w-14 shrink-0 overflow-hidden rounded-full bg-muted/60" aria-hidden="true">
                  <span
                    className="block h-full rounded-full bg-warning/80"
                    style={{ width: `${Math.min(100, Math.round((totalCost / totalRevenue) * 100))}%` }}
                  />
                </span>
              ) : null}
            </div>
          </CardContent>
        </Card>
        <Card className="rounded-[var(--ui-panel-radius)] border-border/70 py-0 shadow-none">
          <CardContent className="space-y-1 px-3 py-2.5">
            <p className="text-[0.75rem] text-muted-foreground">合计渠道毛利</p>
            <p className={cn("font-mono text-lg font-bold leading-tight tabular-nums", totalMargin < 0 ? "text-danger" : "text-success")}>
              {money(totalMargin, { precise: true })}
            </p>
            <div className="flex items-center justify-between gap-2 text-[0.75rem] text-muted-foreground">
              <span>综合毛利率 {percentText(totalRevenue > 0 ? totalMargin / totalRevenue : null)}</span>
              {totalRevenue > 0 ? (
                <span className="h-1 w-14 shrink-0 overflow-hidden rounded-full bg-muted/60" aria-hidden="true">
                  <span
                    className={cn("block h-full rounded-full", totalMargin < 0 ? "bg-danger/80" : "bg-success/80")}
                    style={{ width: `${Math.max(4, Math.min(100, Math.round((Math.abs(totalMargin) / totalRevenue) * 100)))}%` }}
                  />
                </span>
              ) : null}
            </div>
          </CardContent>
        </Card>
      </div>

      <Card className="rounded-[var(--ui-panel-radius)] border-border/70 py-0 shadow-none">
        <CardHeader className="flex flex-col gap-3 border-b border-border/70 px-4 py-3 lg:flex-row lg:items-center lg:justify-between">
          <div>
            <CardTitle className="text-sm font-semibold">渠道累计毛利排行</CardTitle>
          </div>
          <div className="flex flex-wrap items-center gap-2">
            <div className="relative w-44">
              <Search className="pointer-events-none absolute left-2.5 top-2 size-3.5 text-muted-foreground" />
              <Input
                value={searchQuery}
                onChange={(e) => setSearchQuery(e.target.value)}
                placeholder="搜索渠道名…"
                aria-label="搜索渠道名"
                className="h-8 pl-8 text-xs"
              />
            </div>
            <label className="flex items-center gap-1.5 rounded-[var(--ui-radius)] border border-border/70 bg-background px-2.5 py-1 text-xs text-muted-foreground">
              <span>仅看活跃渠道</span>
              <Switch checked={activeOnly} onCheckedChange={setActiveOnly} aria-label="仅看活跃渠道" />
            </label>
            <Select value={profitFilter} onValueChange={(v) => setProfitFilter(v as ProfitFilter)}>
              <SelectTrigger size="sm" className="h-8 min-w-24 bg-background"><SelectValue /></SelectTrigger>
              <SelectContent align="end">
                <SelectItem value="all">全部盈亏</SelectItem>
                <SelectItem value="positive">盈利渠道</SelectItem>
                <SelectItem value="negative">倒挂亏损</SelectItem>
              </SelectContent>
            </Select>
            <Select value={sortBy} onValueChange={(v) => setSortBy(v as SortField)}>
              <SelectTrigger size="sm" className="h-8 min-w-28 bg-background"><SelectValue /></SelectTrigger>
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
            <Table className="min-w-[820px]">
              <TableHeader className="bg-muted/35">
                <TableRow>
                  <TableHead className="w-12 pl-4">#</TableHead>
                  <TableHead className="min-w-[220px]">渠道</TableHead>
                  <TableHead className="w-24 text-right">活跃天数</TableHead>
                  <TableHead className="w-28 text-right">请求次数</TableHead>
                  <TableHead className="w-28 text-right">客户收入</TableHead>
                  <TableHead className="w-28 text-right">渠道成本</TableHead>
                  <TableHead className="w-32 text-right">渠道毛利</TableHead>
                  <TableHead className="w-24 pr-4 text-right">毛利率</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {visibleRows.map((ch, idx) => (
                  <TableRow key={`${ch.channel_id}-${ch.channel_name}`}>
                    <TableCell className="pl-4 font-mono text-xs text-muted-foreground tabular-nums">
                      {(currentPage - 1) * pageSize + idx + 1}
                    </TableCell>
                    <TableCell>
                      <p className="font-medium">{ch.channel_name || `渠道 #${ch.channel_id}`}</p>
                      {ch.channel_type ? <p className="text-[0.75rem] text-muted-foreground">{channelTypeLabel(ch.channel_type as ChannelType)}</p> : null}
                    </TableCell>
                    <TableCell className="text-right font-mono text-xs tabular-nums">{ch.days ?? 0} 天</TableCell>
                    <TableCell className="text-right font-mono text-xs tabular-nums">{(ch.requests ?? 0).toLocaleString()}</TableCell>
                    <TableCell className="text-right font-mono text-xs tabular-nums">{money(ch.customer_revenue, { precise: true })}</TableCell>
                    <TableCell className="text-right font-mono text-xs tabular-nums">{money(ch.channel_cost, { precise: true })}</TableCell>
                    <TableCell className={cn("text-right font-mono text-xs font-semibold tabular-nums", ch.channel_margin < 0 ? "text-danger" : "text-success")}>
                      <div className="flex flex-col items-end gap-1">
                        <span>{money(ch.channel_margin, { precise: true })}</span>
                        <span className="h-1 w-20 overflow-hidden rounded-full bg-muted/60">
                          <span
                            className={cn("block h-full rounded-full", ch.channel_margin < 0 ? "bg-danger/70" : "bg-success/75")}
                            style={{ width: `${Math.max(Math.round((Math.abs(ch.channel_margin) / maxAbsMargin) * 100), 6)}%` }}
                          />
                        </span>
                      </div>
                    </TableCell>
                    <TableCell className={cn("pr-4 text-right font-mono text-xs font-semibold tabular-nums", ch.channel_margin < 0 ? "text-danger" : "text-success")}>
                      {percentText(ch.profit_rate)}
                    </TableCell>
                  </TableRow>
                ))}
                {!loading && visibleRows.length === 0 ? (
                  <TableRow>
                    <TableCell colSpan={8} className="h-24 text-center text-xs text-muted-foreground">当前筛选没有匹配的渠道记录。</TableCell>
                  </TableRow>
                ) : null}
              </TableBody>
            </Table>
          </div>
          <div className="flex flex-wrap items-center justify-between gap-3 border-t border-border/70 px-4 py-2.5 text-xs text-muted-foreground">
            <span>共 {filteredRows.length} 个渠道 · 第 {currentPage} / {totalPages} 页</span>
            <div className="flex items-center gap-2">
              <Badge variant="outline" className="text-[0.75rem] font-normal">每页</Badge>
              <Select value={String(pageSize)} onValueChange={(v) => setPageSize(Number(v))}>
                <SelectTrigger size="sm" className="h-7 w-16 bg-background text-xs"><SelectValue /></SelectTrigger>
                <SelectContent align="end">
                  <SelectItem value="10">10</SelectItem>
                  <SelectItem value="20">20</SelectItem>
                  <SelectItem value="50">50</SelectItem>
                </SelectContent>
              </Select>
              <Button variant="outline" size="sm" className="h-7 px-2.5 text-xs" disabled={currentPage <= 1} onClick={() => setPage((p) => Math.max(1, p - 1))}>
                上一页
              </Button>
              <Button variant="outline" size="sm" className="h-7 px-2.5 text-xs" disabled={currentPage >= totalPages} onClick={() => setPage((p) => Math.min(totalPages, p + 1))}>
                下一页
              </Button>
            </div>
          </div>
        </CardContent>
      </Card>
    </div>
  )
}
