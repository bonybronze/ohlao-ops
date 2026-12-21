"use client"

import { useMemo, useState } from "react"
import {
  ArrowLeft,
  ArrowUpRight,
  ChartNoAxesCombined,
  Coins,
  Download,
  ReceiptText,
  TrendingUp,
  WalletCards,
} from "lucide-react"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card"
import { DateRangePickerPopover } from "@/components/ui/date-picker"
import { KpiMetricCard } from "@/components/ui/kpi-metric-card"
import { PageHeader } from "@/components/ui/page-header"
import { RouterSafeLink } from "@/components/ui/router-safe-link"
import { SearchInput } from "@/components/ui/search-input"
import { Segmented } from "@/components/ui/segmented"
import { EmptyState, ErrorAlert, PageLoading } from "@/components/ui/state-feedback"
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table"
import {
  ChannelCompareBarChart,
  FinanceDailyTrendChart,
  type ChannelCompareDatum,
  type FinanceDailyPoint,
} from "@/components/charts/finance-charts"
import { shanghaiDate } from "@/lib/date"
import { money } from "@/lib/format"
import { useOwnedSiteNewAPIAnalysis } from "@/lib/queries"
import { useManualRefresh } from "@/lib/use-manual-refresh"
import { cn } from "@/lib/utils"
import type { OwnedSite, SystemCapabilities } from "@/lib/api-types"

import { OwnedPoolFinancePanel } from "./today-dashboard"
import { isActiveNewAPI } from "@/lib/instance-scope"

export function resolveActiveNewAPISite(
  isMainInstance: boolean,
  selectedInstanceID: string,
  sites: OwnedSite[] | null | undefined,
  capabilities: SystemCapabilities | null | undefined,
): OwnedSite | null {
  const active = (sites ?? []).filter(isActiveNewAPI)
  if (!isMainInstance) return active.find(site => `site:${site.id}` === selectedInstanceID) ?? null
  if (!capabilities || capabilities.sub2api_configured || capabilities.sub2api_connected) return null
  return active.find(site => site.id === capabilities.newapi_primary_site_id) ?? active[0] ?? null
}

type NewAPIRangeKey = "today" | "7d" | "30d" | "month" | "last_month" | "custom"

const OVERVIEW_RANGES: ReadonlyArray<{ value: NewAPIRangeKey; label: string }> = [
  { value: "today", label: "今日实时" },
  { value: "7d", label: "近7天" },
  { value: "month", label: "本月" },
  { value: "last_month", label: "上月" },
  { value: "custom", label: "自定义" },
]

const LEDGER_RANGES: ReadonlyArray<{ value: NewAPIRangeKey; label: string }> = [
  { value: "7d", label: "近7天" },
  { value: "30d", label: "近30天" },
  { value: "month", label: "本月" },
  { value: "last_month", label: "上月" },
  { value: "custom", label: "自定义" },
]

function downloadCSV(filename: string, headers: string[], rows: Array<Array<string | number>>) {
  const escapeCell = (val: string | number) => {
    const str = String(val ?? "")
    if (/[",\n\r]/.test(str)) return `"${str.replace(/"/g, '""')}"`
    return str
  }
  const lines = [headers.map(escapeCell).join(","), ...rows.map((r) => r.map(escapeCell).join(","))]
  const blob = new Blob(["\uFEFF" + lines.join("\r\n")], { type: "text/csv;charset=utf-8" })
  const url = URL.createObjectURL(blob)
  const anchor = document.createElement("a")
  anchor.href = url
  anchor.download = filename
  anchor.click()
  window.setTimeout(() => URL.revokeObjectURL(url), 1000)
}

export function NewAPIAnalysisWorkspace({
  site,
  mode,
  pools = [],
}: {
  pools?: OwnedSite[]
  site: OwnedSite
  mode: "overview" | "channels" | "ledger"
}) {
  const [range, setRange] = useState<NewAPIRangeKey>(() => (mode === "overview" ? "today" : "7d"))
  const [customStart, setCustomStart] = useState(() => shanghaiDate(-13))
  const [customEnd, setCustomEnd] = useState(() => shanghaiDate(0))
  const [search, setSearch] = useState("")

  const query = useOwnedSiteNewAPIAnalysis(site.id, range, customStart, customEnd, true)
  const data = query.data
  const { refreshing, triggerRefresh } = useManualRefresh({
    onRefresh: async () => {
      await query.refetch()
    },
    loading: query.fetching,
    successMessage: "NewAPI 经营数据已刷新",
  })

  const dailyPoints = useMemo<FinanceDailyPoint[]>(
    () =>
      (data?.daily ?? []).map((row) => ({
        date: row.date,
        revenue: row.customer_revenue,
        cost: row.upstream_cost + row.external_cost,
        channelCost: row.upstream_cost,
        externalCost: row.external_cost,
        adminCost: row.internal_usage,
        profit: row.operating_profit,
        profitRate: row.customer_revenue > 0 ? row.operating_profit / row.customer_revenue : null,
      })),
    [data?.daily],
  )

  const channelChartData = useMemo<ChannelCompareDatum[]>(
    () =>
      (data?.channels ?? [])
        .filter((ch) => ch.total_usage > 0 || ch.requests > 0)
        .map((ch) => ({
          name: ch.channel_name || `#${ch.channel_id}`,
          primary: ch.customer_revenue,
          secondary: ch.upstream_cost,
          margin: ch.channel_margin,
          profitRate: ch.customer_revenue > 0 ? ch.channel_margin / ch.customer_revenue : null,
        })),
    [data?.channels],
  )

  const filteredChannels = useMemo(() => {
    const q = search.trim().toLowerCase()
    const list = data?.channels ?? []
    if (!q) return list
    return list.filter(
      (ch) =>
        ch.channel_name.toLowerCase().includes(q) ||
        ch.group.toLowerCase().includes(q) ||
        (ch.matched_ops_channel_name || "").toLowerCase().includes(q),
    )
  }, [data?.channels, search])

  const rangeOptions = mode === "overview" ? OVERVIEW_RANGES : LEDGER_RANGES
  const modeMeta =
    mode === "overview"
      ? {
          icon: <ChartNoAxesCombined className="size-4" />,
          title: `${site.name} · 经营总览`,
          desc: "NewAPI 客户营收、管理员自用隔离、上游折扣成本与站内充值现金流",
        }
      : mode === "channels"
        ? {
            icon: <TrendingUp className="size-4" />,
            title: `${site.name} · 渠道毛利排行`,
            desc: "按 NewAPI 渠道核对客户营收、上游折后成本、毛利率与 OPS 渠道折扣映射",
          }
        : {
            icon: <ReceiptText className="size-4" />,
            title: `${site.name} · 历史日结账本`,
            desc: "按自然日汇总 NewAPI 消耗营收、上游成本、手动外购与站内充值现金流，支持一键导出 CSV",
          }

  const sourceBadge = data ? (
    <Badge variant="outline" className="border-brand/30 bg-brand/10 text-brand">
      NewAPI · {data.source_mode === "hybrid" ? "API + PG 双通道" : data.source_mode === "api" ? "Admin API" : "PG 只读"}
      {data.version ? ` (${data.version})` : ""}
    </Badge>
  ) : null

  return (
    <div className="space-y-4">
      <PageHeader
        icon={modeMeta.icon}
        title={modeMeta.title}
        description={modeMeta.desc}
        filters={
          <div className="flex flex-wrap items-center gap-2">
            <Segmented
              ariaLabel="经营时间范围"
              value={range}
              onValueChange={(v) => setRange(v as NewAPIRangeKey)}
              options={rangeOptions.map((item) => ({ value: item.value, label: item.label }))}
            />
            {range === "custom" ? (
              <DateRangePickerPopover
                ariaLabel="自定义日期范围"
                start={customStart}
                end={customEnd}
                maxDate={shanghaiDate(0)}
                onChange={(nextStart, nextEnd) => {
                  setCustomStart(nextStart)
                  setCustomEnd(nextEnd)
                }}
              />
            ) : null}
          </div>
        }
        status={sourceBadge}
        actions={
          <div className="flex flex-wrap items-center gap-1.5">
            {mode === "overview" ? (
              <>
                <Button asChild variant="outline" size="sm" className="h-8 gap-1 text-xs">
                  <RouterSafeLink to="/analysis/channels">
                    渠道排行
                    <ArrowUpRight className="size-3.5" />
                  </RouterSafeLink>
                </Button>
                <Button asChild variant="outline" size="sm" className="h-8 gap-1 text-xs">
                  <RouterSafeLink to="/ledger">
                    历史日结
                    <ArrowUpRight className="size-3.5" />
                  </RouterSafeLink>
                </Button>
              </>
            ) : (
              <Button asChild variant="outline" size="sm" className="h-8 gap-1 text-xs">
                <RouterSafeLink to="/analysis">
                  <ArrowLeft className="size-3.5" />
                  经营总览
                </RouterSafeLink>
              </Button>
            )}
            {data && (mode === "ledger" || mode === "channels") ? (
              <Button
                type="button"
                variant="outline"
                size="sm"
                className="h-8 gap-1 text-xs"
                onClick={() => {
                  if (mode === "ledger") {
                    downloadCSV(
                      `OPS-NewAPI-历史日结-${data.start_date}-${data.end_date}.csv`,
                      ["日期", "请求数", "错误数", "客户营收(USD)", "管理员自用(USD)", "上游成本(USD)", "手动外购(USD)", "经营利润(USD)", "毛利率(%)", "站内充值(USD)"],
                      data.daily.map((r) => [
                        r.date,
                        r.requests,
                        r.errors,
                        r.customer_revenue,
                        r.internal_usage,
                        r.upstream_cost,
                        r.external_cost,
                        r.operating_profit,
                        r.margin_rate,
                        r.topup_inflow,
                      ]),
                    )
                  } else {
                    downloadCSV(
                      `OPS-NewAPI-渠道毛利-${data.start_date}-${data.end_date}.csv`,
                      ["渠道ID", "渠道名", "分组", "请求数", "错误数", "客户营收(USD)", "管理员自用(USD)", "上游成本(USD)", "渠道毛利(USD)", "毛利率(%)", "成本依据"],
                      data.channels.map((ch) => [
                        ch.channel_id,
                        ch.channel_name,
                        ch.group,
                        ch.requests,
                        ch.errors,
                        ch.customer_revenue,
                        ch.internal_usage,
                        ch.upstream_cost,
                        ch.channel_margin,
                        ch.margin_rate,
                        ch.cost_basis,
                      ]),
                    )
                  }
                }}
              >
                <Download className="size-3.5" />
                导出 CSV
              </Button>
            ) : null}
          </div>
        }
        onRefresh={() => void triggerRefresh()}
        refreshing={refreshing}
      />

      {query.loading && !data ? <PageLoading /> : null}
      {query.error && !data ? (
        <ErrorAlert title={`读取 ${site.name} 经营数据失败`} message={query.error} onRetry={() => void triggerRefresh()} />
      ) : null}

      {data ? (
        <>
          <div className="rounded-[var(--ui-radius)] border border-border/75 bg-muted/20 px-3 py-2 text-xs text-muted-foreground">
            <span>{data.cost_basis_note}</span>
            {data.sampled ? (
              <span className="ml-2 font-medium text-warning">
                （数据不完整，本页仅供参考，未计入已核收入）
              </span>
            ) : null}
          </div>

          <div className="grid grid-cols-2 gap-2.5 sm:grid-cols-3 xl:grid-cols-6">
            <KpiMetricCard
              label="客户营收"
              value={money(data.summary.customer_revenue)}
              hint={`${data.summary.requests} 次请求 · 异常 ${data.summary.errors}`}
              icon={<Coins className="size-3.5 text-brand" />}
            />
            <KpiMetricCard
              label="管理员自用"
              value={money(data.summary.internal_usage)}
              hint={`总消耗 ${money(data.summary.total_usage)}`}
            />
            <KpiMetricCard
              label="上游渠道成本"
              value={money(data.summary.upstream_cost)}
              hint={data.summary.external_cost > 0 ? `另含外购 ${money(data.summary.external_cost)}` : "按关联折扣折算"}
            />
            <KpiMetricCard
              label="经营利润"
              value={money(data.summary.operating_profit)}
              tone={data.summary.operating_profit < 0 ? "danger" : "success"}
              hint={`毛利率 ${data.summary.customer_revenue > 0 ? `${data.summary.margin_rate.toFixed(1)}%` : "—"}`}
              icon={<TrendingUp className="size-3.5 text-success" />}
            />
            <KpiMetricCard
              label="站内充值入账"
              value={money(data.summary.topup_inflow)}
              hint={`区间 ${data.start_date} ~ ${data.end_date}`}
              icon={<WalletCards className="size-3.5 text-brand" />}
            />
            <KpiMetricCard
              label="净现金流"
              value={money(data.summary.net_cashflow)}
              tone={data.summary.net_cashflow < 0 ? "warning" : "success"}
              hint={`上游充值 ${money(data.summary.upstream_recharge_outflow)}`}
            />
          </div>

          {mode === "overview" ? (
            <div className="grid grid-cols-1 gap-3 xl:grid-cols-2">
              <FinanceDailyTrendChart
                title="日度营收与经营利润趋势"
                subtitle={`${data.range_label} · 活跃 ${data.summary.active_days} 天`}
                badgeText={`${data.daily.length} 天`}
                points={dailyPoints}
              />
              <ChannelCompareBarChart
                title="渠道营收 vs 上游成本对比"
                subtitle="按消耗量展示主力 NewAPI 渠道"
                badgeText={`${data.channels.length} 渠道`}
                data={channelChartData}
                mode="income_vs_cost"
                primaryLabel="客户营收"
                secondaryLabel="上游成本"
              />
            </div>
          ) : null}

          {mode === "overview" && pools.length > 0 && (
            <OwnedPoolFinancePanel sites={pools} range="custom" customStart={data.start_date} customEnd={data.end_date} rangeLabel={data.range_label} compact />
          )}

          {mode === "channels" ? (
            <Card className="ops-surface rounded-[var(--ui-panel-radius)] border shadow-none">
              <CardHeader className="flex flex-row flex-wrap items-center justify-between gap-2 pb-2">
                <CardTitle className="text-sm">NewAPI 渠道毛利排行</CardTitle>
                <SearchInput
                  value={search}
                  onChange={setSearch}
                  placeholder="搜索渠道名 / 分组 / 关联 OPS 渠道"
                  className="w-64"
                />
              </CardHeader>
              <CardContent className="px-0">
                {filteredChannels.length === 0 ? (
                  <EmptyState
                    title="暂无匹配渠道"
                    description="调整搜索关键词或切换统计周期重试。"
                    action={
                      search.trim() ? (
                        <Button type="button" variant="outline" size="sm" onClick={() => setSearch("")}>
                          重置筛选
                        </Button>
                      ) : undefined
                    }
                  />
                ) : (
                  <div className="overflow-x-auto">
                    <Table className="table-fixed">
                      <colgroup>
                        <col className="w-[22%]" />
                        <col className="w-[10%]" />
                        <col className="w-[11%]" />
                        <col className="w-[12%]" />
                        <col className="w-[12%]" />
                        <col className="w-[12%]" />
                        <col className="w-[9%]" />
                        <col className="w-[12%]" />
                      </colgroup>
                      <TableHeader className="bg-muted/35">
                        <TableRow>
                          <TableHead className="pl-4">渠道 / 成本映射</TableHead>
                          <TableHead>状态</TableHead>
                          <TableHead className="text-right">请求 / 错误</TableHead>
                          <TableHead className="text-right">客户营收</TableHead>
                          <TableHead className="text-right">上游成本</TableHead>
                          <TableHead className="text-right">渠道毛利</TableHead>
                          <TableHead className="text-right">毛利率</TableHead>
                          <TableHead className="pr-4 text-right">渠道余额</TableHead>
                        </TableRow>
                      </TableHeader>
                      <TableBody>
                        {filteredChannels.map((ch) => (
                          <TableRow key={ch.channel_id}>
                            <TableCell className="pl-4">
                              <p className="truncate font-medium text-foreground">{ch.channel_name || `#${ch.channel_id}`}</p>
                              <p className="truncate text-xs text-muted-foreground" title={ch.cost_basis}>
                                {ch.group ? `${ch.group} · ` : ""}
                                {ch.matched_ops_channel_name ? `关联 ${ch.matched_ops_channel_name}` : "标称 1:1 估算"}
                              </p>
                            </TableCell>
                            <TableCell>
                              <Badge
                                variant="outline"
                                className={ch.status === 1 ? "border-success/30 text-success" : "border-danger/30 text-danger"}
                              >
                                {ch.status === 0 ? "历史渠道" : ch.status === 1 ? "启用" : ch.status === 3 ? "自动禁用" : "停用"}
                              </Badge>
                            </TableCell>
                            <TableCell className="text-right font-mono text-xs tabular-nums">
                              {ch.requests}
                              {ch.errors > 0 ? <span className="text-danger"> / {ch.errors}</span> : null}
                            </TableCell>
                            <TableCell className="text-right font-mono text-xs tabular-nums">{money(ch.customer_revenue)}</TableCell>
                            <TableCell className="text-right font-mono text-xs tabular-nums">{money(ch.upstream_cost)}</TableCell>
                            <TableCell
                              className={cn(
                                "text-right font-mono text-xs font-medium tabular-nums",
                                ch.channel_margin < 0 ? "text-danger" : "text-success",
                              )}
                            >
                              {money(ch.channel_margin)}
                            </TableCell>
                            <TableCell className="text-right font-mono text-xs tabular-nums">
                              {ch.customer_revenue > 0 ? `${ch.margin_rate.toFixed(1)}%` : "—"}
                            </TableCell>
                            <TableCell className="pr-4 text-right font-mono text-xs tabular-nums">{money(ch.balance)}</TableCell>
                          </TableRow>
                        ))}
                      </TableBody>
                    </Table>
                  </div>
                )}
              </CardContent>
            </Card>
          ) : null}

          {mode === "ledger" ? (
            <Card className="ops-surface rounded-[var(--ui-panel-radius)] border shadow-none">
              <CardHeader className="pb-2">
                <CardTitle className="text-sm">NewAPI 自然日经营日结明细</CardTitle>
              </CardHeader>
              <CardContent className="px-0">
                {data.daily.length === 0 ? (
                  <EmptyState title="暂无日结数据" description="所选周期内没有 NewAPI 消耗或充值记录。" />
                ) : (
                  <div className="overflow-x-auto">
                    <Table className="table-fixed">
                      <colgroup>
                        <col className="w-[12%]" />
                        <col className="w-[12%]" />
                        <col className="w-[12%]" />
                        <col className="w-[11%]" />
                        <col className="w-[12%]" />
                        <col className="w-[10%]" />
                        <col className="w-[12%]" />
                        <col className="w-[8%]" />
                        <col className="w-[11%]" />
                      </colgroup>
                      <TableHeader className="bg-muted/35">
                        <TableRow>
                          <TableHead className="pl-4">日期</TableHead>
                          <TableHead className="text-right">请求 / 错误</TableHead>
                          <TableHead className="text-right">客户营收</TableHead>
                          <TableHead className="text-right">管理员自用</TableHead>
                          <TableHead className="text-right">上游成本</TableHead>
                          <TableHead className="text-right">手动外购</TableHead>
                          <TableHead className="text-right">经营利润</TableHead>
                          <TableHead className="text-right">毛利率</TableHead>
                          <TableHead className="pr-4 text-right">站内充值</TableHead>
                        </TableRow>
                      </TableHeader>
                      <TableBody>
                        {[...data.daily].reverse().map((row) => (
                          <TableRow key={row.date}>
                            <TableCell className="pl-4 font-mono text-xs font-medium">{row.date}</TableCell>
                            <TableCell className="text-right font-mono text-xs tabular-nums">
                              {row.requests}
                              {row.errors > 0 ? <span className="text-danger"> / {row.errors}</span> : null}
                            </TableCell>
                            <TableCell className="text-right font-mono text-xs tabular-nums">{money(row.customer_revenue)}</TableCell>
                            <TableCell className="text-right font-mono text-xs tabular-nums text-muted-foreground">
                              {money(row.internal_usage)}
                            </TableCell>
                            <TableCell className="text-right font-mono text-xs tabular-nums">{money(row.upstream_cost)}</TableCell>
                            <TableCell className="text-right font-mono text-xs tabular-nums">{money(row.external_cost)}</TableCell>
                            <TableCell
                              className={cn(
                                "text-right font-mono text-xs font-medium tabular-nums",
                                row.operating_profit < 0 ? "text-danger" : "text-success",
                              )}
                            >
                              {money(row.operating_profit)}
                            </TableCell>
                            <TableCell className="text-right font-mono text-xs tabular-nums">
                              {row.customer_revenue > 0 ? `${row.margin_rate.toFixed(1)}%` : "—"}
                            </TableCell>
                            <TableCell className="pr-4 text-right font-mono text-xs tabular-nums">{money(row.topup_inflow)}</TableCell>
                          </TableRow>
                        ))}
                      </TableBody>
                    </Table>
                  </div>
                )}
              </CardContent>
            </Card>
          ) : null}
        </>
      ) : null}
    </div>
  )
}
