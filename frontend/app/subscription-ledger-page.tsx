import { useState } from "react"
import { PackageCheck } from "lucide-react"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card"
import { DateRangePickerPopover } from "@/components/ui/date-picker"
import { KpiMetricCard } from "@/components/ui/kpi-metric-card"
import { PageHeader } from "@/components/ui/page-header"
import { Segmented } from "@/components/ui/segmented"
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table"
import { Skeleton } from "@/components/ui/skeleton"
import { InstanceDataNotice } from "@/components/monitor/instance-data-notice"
import { Sub2APIRequiredNotice } from "@/components/monitor/sub2api-required-notice"
import { useOpsWorkspace } from "@/lib/ops-workspace-context"
import { useOHLaoSubscriptionLedger, useSystemCapabilities } from "@/lib/queries"
import { useManualRefresh } from "@/lib/use-manual-refresh"
import { formatShanghaiTime, safeRound4, shanghaiDate } from "@/lib/date"
import { money } from "@/lib/format"
import { SubscriptionDailyChart } from "@/components/charts/finance-charts"

type SubscriptionRange = "today" | "yesterday" | "7d" | "30d" | "month" | "custom"
type SubscriptionTableView = "active" | "days" | "orders"

const RANGE_OPTIONS: ReadonlyArray<{ value: SubscriptionRange; label: string }> = [
  { value: "today", label: "今日" },
  { value: "yesterday", label: "昨日" },
  { value: "7d", label: "近7天" },
  { value: "30d", label: "近30天" },
  { value: "month", label: "本月" },
  { value: "custom", label: "自定义" },
]

function formatSafeDateTime(raw?: string | null, fallback = "—") {
  if (!raw) return fallback
  const formatted = formatShanghaiTime(raw, {
    year: "numeric",
    month: "2-digit",
    day: "2-digit",
    hour: "2-digit",
    minute: "2-digit",
    second: "2-digit",
  })
  return formatted === "—" ? fallback : formatted
}

export default function SubscriptionLedgerPage() {
  const { isMainInstance, selectedInstanceID } = useOpsWorkspace()
  const capabilities = useSystemCapabilities()
  const [range, setRange] = useState<SubscriptionRange>("month")
  const [tableView, setTableView] = useState<SubscriptionTableView>("active")
  const [start, setStart] = useState(() => shanghaiDate(-6))
  const [end, setEnd] = useState(() => shanghaiDate(0))
  const sub2Connected = capabilities.data ? capabilities.data.sub2api_connected : true
  const ledger = useOHLaoSubscriptionLedger(range, start, end, isMainInstance && sub2Connected)
  const { refreshing, triggerRefresh } = useManualRefresh({
    loading: ledger.fetching,
    successMessage: "套餐订阅台账已刷新",
    errorMessage: "套餐账读取失败",
    onRefresh: () => ledger.forceRefetch(),
  })
  const summary = ledger.data?.summary
  const activeSubscriptions = ledger.data?.active_subscriptions ?? []
  const activeSubscriptionCount = summary?.active_subscriptions ?? activeSubscriptions.length
  const orderCount = summary?.orders ?? 0
  const orders = ledger.data?.orders ?? []

  if (!isMainInstance) {
    return (
      <div className="space-y-3">
        <InstanceDataNotice
          title="当前副站尚未接入独立套餐账"
          detail={`当前选择的实例（${selectedInstanceID}）不会回退展示 Sub2API 主站的套餐数据。`}
        />
      </div>
    )
  }

  if (capabilities.data && !capabilities.data.sub2api_connected) {
    return <Sub2APIRequiredNotice feature="套餐与活跃订阅核账" />
  }

  return (
    <div className="space-y-4">
      <PageHeader
        icon={<PackageCheck className="size-4" />}
        title="套餐与订阅账本"
        description="套餐独立核算：在线订单按付款日计收，人工/兑换订阅仅统计消耗用量"
        filters={(
          <>
            <Segmented
              value={range}
              onValueChange={setRange}
              options={RANGE_OPTIONS}
              ariaLabel="套餐账时间范围"
            />
            {range === "custom" ? (
              <DateRangePickerPopover
                ariaLabel="套餐账自定义日期范围"
                start={start}
                end={end}
                onChange={(nextStart, nextEnd) => {
                  setStart(nextStart)
                  setEnd(nextEnd)
                }}
              />
            ) : null}
          </>
        )}
        onRefresh={() => void triggerRefresh()}
        refreshing={refreshing}
        refreshLoadingLabel="读取中"
      />

      <div className="grid grid-cols-2 gap-2 @min-[800px]:grid-cols-5" aria-busy={ledger.loading}>
        <KpiMetricCard
          label="在线付款收入"
          value={money(summary?.payment_revenue, { precise: true })}
          hint="仅含在线支付成功订单"
          valueClassName="text-brand"
          active={tableView === "orders"}
          title="点击查看在线支付订单明细"
          onClick={() => setTableView("orders")}
        />
        <KpiMetricCard
          label="套餐累计消耗"
          value={money(summary?.usage_cost, { precise: true })}
          hint="当前范围订阅消耗折算"
          active={tableView === "days"}
          title="点击查看按日订阅消耗趋势表"
          onClick={() => setTableView("days")}
        />
        <KpiMetricCard
          label="当前生效订阅"
          value={summary ? `${activeSubscriptionCount} 个` : "—"}
          hint="按状态与起止时间核算"
          active={tableView === "active"}
          title="点击查看当前生效订阅列表"
          onClick={() => setTableView("active")}
        />
        <KpiMetricCard
          label="在线订单数"
          value={summary ? `${summary.orders} 笔` : "—"}
          hint="已完成在线支付订单"
          active={tableView === "orders"}
          title="点击查看已完成在线订单列表"
          onClick={() => setTableView("orders")}
        />
        <KpiMetricCard
          label="套餐请求数"
          value={summary ? `${summary.usage_requests}` : "—"}
          hint="仅做用量追踪"
          active={tableView === "days"}
          title="点击查看每日用量与请求明细"
          onClick={() => setTableView("days")}
        />
      </div>

      {ledger.error ? (
        <div role="alert" className="flex flex-wrap items-center justify-between gap-2 rounded-[var(--ui-radius)] border border-danger/30 bg-danger/5 px-3 py-2 text-sm text-danger">
          <span>{ledger.data ? "刷新失败，保留上次结果。" : "套餐账读取失败。"}{ledger.error}</span>
          <Button variant="outline" size="sm" onClick={() => void ledger.forceRefetch()} disabled={ledger.fetching}>重试</Button>
        </div>
      ) : null}

      {(ledger.data?.days?.length ?? 0) > 0 ? (
        <SubscriptionDailyChart
          title="套餐每日付款收入与用量消耗趋势"
          subtitle="柱状统计在线售卖付款实收，面积折线追踪活跃订阅每日用量折算与请求量"
          badgeText={`${ledger.data?.days?.length ?? 0} 天`}
          days={(ledger.data?.days ?? [])
            .slice()
            .sort((a, b) => (a.date ?? "").localeCompare(b.date ?? ""))
            .map((day) => ({
              date: (day.date ?? "").slice(5),
              revenue: safeRound4(day.payment_revenue),
              usageCost: safeRound4(day.usage_cost),
              requests: day.usage_requests ?? 0,
              orders: day.orders ?? 0,
            }))}
        />
      ) : null}

      <Card className="ops-surface gap-0 rounded-[var(--ui-panel-radius)] py-0 shadow-none">
        <CardHeader className="flex flex-col gap-2.5 border-b border-border/70 px-4 py-3 sm:flex-row sm:items-center sm:justify-between">
          <div className="flex items-center gap-2">
            <CardTitle className="flex items-center gap-2 text-sm">
              <PackageCheck className="size-4 text-brand" />
              {tableView === "active"
                ? "当前活跃订阅账号"
                : tableView === "days"
                  ? "按日套餐汇总"
                  : "在线成功付款明细"}
            </CardTitle>
            <Badge variant="outline" className="font-mono text-[11px] tabular-nums">
              {tableView === "active"
                ? `${activeSubscriptionCount} 个生效`
                : tableView === "days"
                  ? `${ledger.data?.days?.length ?? 0} 天`
                  : `${orderCount} 笔`}
            </Badge>
          </div>
          <Segmented
            ariaLabel="套餐账本明细视图"
            value={tableView}
            onValueChange={setTableView}
            options={[
              {
                value: "active",
                label: (
                  <span className="inline-flex items-center gap-1.5">
                    <span>活跃订阅</span>
                    <span className="font-mono text-[11px] opacity-80 tabular-nums">{activeSubscriptionCount}</span>
                  </span>
                ),
              },
              {
                value: "days",
                label: (
                  <span className="inline-flex items-center gap-1.5">
                    <span>按日汇总</span>
                    <span className="font-mono text-[11px] opacity-80 tabular-nums">{ledger.data?.days?.length ?? 0}</span>
                  </span>
                ),
              },
              {
                value: "orders",
                label: (
                  <span className="inline-flex items-center gap-1.5">
                    <span>付款明细</span>
                    <span className="font-mono text-[11px] opacity-80 tabular-nums">{orderCount}</span>
                  </span>
                ),
              },
            ]}
          />
        </CardHeader>
        {tableView === "active" && activeSubscriptionCount > activeSubscriptions.length ? (
          <div role="status" className="border-b border-warning/30 bg-warning/5 px-4 py-2 text-xs text-warning">
            共 {activeSubscriptionCount} 个当前生效订阅，明细仅展示月用量最高的前 200 个。
          </div>
        ) : null}
        {tableView === "orders" && orderCount > orders.length ? (
          <div role="status" className="border-b border-warning/30 bg-warning/5 px-4 py-2 text-xs text-warning">
            汇总覆盖全部 {orderCount} 笔订单；明细仅展示最近 {orders.length} 笔。
          </div>
        ) : null}
        <CardContent className="overflow-x-auto p-0">
          {tableView === "active" ? (
            <Table className="w-full min-w-[880px] table-fixed" ariaLabel="生效中订阅账号表">
              <colgroup>
                <col className="w-[20%]" />
                <col className="w-[13%]" />
                <col className="w-[11%]" />
                <col className="w-[11%]" />
                <col className="w-[16%]" />
                <col className="w-[15%]" />
                <col className="w-[14%]" />
              </colgroup>
              <TableHeader className="bg-muted/35">
                <TableRow>
                  <TableHead className="pl-4">用户</TableHead>
                  <TableHead>订阅分组</TableHead>
                  <TableHead className="text-right">今日已用</TableHead>
                  <TableHead className="text-right">本周已用</TableHead>
                  <TableHead className="text-right">本月已用 / 限额</TableHead>
                  <TableHead>到期时间</TableHead>
                  <TableHead className="pr-4">备注</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {activeSubscriptions.map((sub) => (
                  <TableRow key={sub.id}>
                    <TableCell className="truncate pl-4 text-sm font-medium text-foreground" title={sub.user_email || `用户 #${sub.id}`}>
                      {sub.user_email || `用户 #${sub.id}`}
                    </TableCell>
                    <TableCell><Badge variant="outline" className="text-xs">{sub.group_name || "默认组"}</Badge></TableCell>
                    <TableCell className="text-right font-mono text-sm tabular-nums">{money(sub.daily_usage_usd, { precise: true })}</TableCell>
                    <TableCell className="text-right font-mono text-sm tabular-nums">{money(sub.weekly_usage_usd, { precise: true })}</TableCell>
                    <TableCell className="text-right font-mono text-sm tabular-nums">
                      {money(sub.monthly_usage_usd, { precise: true })}
                      {sub.monthly_limit_usd != null ? ` / ${money(sub.monthly_limit_usd)}` : " / 不限"}
                    </TableCell>
                    <TableCell className="whitespace-nowrap text-xs text-muted-foreground tabular-nums">
                      {formatSafeDateTime(sub.expires_at, "永久 / 未设置")}
                    </TableCell>
                    <TableCell className="truncate pr-4 text-xs text-muted-foreground" title={sub.notes}>{sub.notes || "-"}</TableCell>
                  </TableRow>
                ))}
                {!ledger.loading && activeSubscriptions.length === 0 ? (
                  <TableRow><TableCell colSpan={7} className="h-20 text-center text-sm text-muted-foreground">当前没有生效中的订阅账号。</TableCell></TableRow>
                ) : null}
              </TableBody>
            </Table>
          ) : tableView === "days" ? (
            <Table className="w-full min-w-[680px] table-fixed" ariaLabel="套餐按日汇总表">
              <colgroup>
                <col className="w-[22%]" />
                <col className="w-[22%]" />
                <col className="w-[22%]" />
                <col className="w-[17%]" />
                <col className="w-[17%]" />
              </colgroup>
              <TableHeader className="bg-muted/35">
                <TableRow>
                  <TableHead className="pl-4">日期</TableHead>
                  <TableHead className="text-right">付款收入</TableHead>
                  <TableHead className="text-right">套餐用量</TableHead>
                  <TableHead className="text-right">请求数</TableHead>
                  <TableHead className="pr-4 text-right">订单数</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody aria-busy={ledger.loading}>
                {ledger.loading ? <TableRow><TableCell colSpan={5} className="py-4"><span className="sr-only">正在读取套餐汇总</span><Skeleton className="h-5 w-full" /></TableCell></TableRow> : null}
                {(ledger.data?.days ?? []).map((day) => (
                  <TableRow key={day.date}>
                    <TableCell className="pl-4 font-medium">{day.date}</TableCell>
                    <TableCell className="text-right font-mono tabular-nums">{money(day.payment_revenue, { precise: true })}</TableCell>
                    <TableCell className="text-right font-mono tabular-nums">{money(day.usage_cost, { precise: true })}</TableCell>
                    <TableCell className="text-right font-mono tabular-nums">{day.usage_requests}</TableCell>
                    <TableCell className="pr-4 text-right font-mono tabular-nums">{day.orders}</TableCell>
                  </TableRow>
                ))}
                {!ledger.loading && !ledger.error && (ledger.data?.days?.length ?? 0) === 0 ? (
                  <TableRow><TableCell colSpan={5} className="h-24 text-center text-sm text-muted-foreground">当前范围没有套餐数据。</TableCell></TableRow>
                ) : null}
              </TableBody>
            </Table>
          ) : (
            <Table className="w-full min-w-[760px] table-fixed" ariaLabel="套餐付款明细表">
              <colgroup>
                <col className="w-[19%]" />
                <col className="w-[22%]" />
                <col className="w-[29%]" />
                <col className="w-[15%]" />
                <col className="w-[15%]" />
              </colgroup>
              <TableHeader className="bg-muted/35">
                <TableRow>
                  <TableHead className="pl-4">时间</TableHead>
                  <TableHead>套餐</TableHead>
                  <TableHead>用户</TableHead>
                  <TableHead className="text-right">套餐售价</TableHead>
                  <TableHead className="pr-4 text-right">退款</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody aria-busy={ledger.loading}>
                {ledger.loading ? <TableRow><TableCell colSpan={5} className="py-4"><span className="sr-only">正在读取付款明细</span><Skeleton className="h-5 w-full" /></TableCell></TableRow> : null}
                {orders.map((order) => (
                  <TableRow key={order.id}>
                    <TableCell className="pl-4 whitespace-nowrap text-xs text-muted-foreground tabular-nums">{formatSafeDateTime(order.completed_at, "-")}</TableCell>
                    <TableCell className="truncate font-medium">{order.plan_name || (order.plan_id ? `套餐 #${order.plan_id}` : "未命名套餐")}</TableCell>
                    <TableCell className="truncate" title={order.user_email || undefined}>{order.user_email || "-"}</TableCell>
                    <TableCell className="text-right font-mono tabular-nums">{money(order.amount, { precise: true })}</TableCell>
                    <TableCell className="pr-4 text-right font-mono tabular-nums">{money(order.refund_amount, { precise: true })}</TableCell>
                  </TableRow>
                ))}
                {!ledger.loading && !ledger.error && (ledger.data?.orders?.length ?? 0) === 0 ? (
                  <TableRow><TableCell colSpan={5} className="h-20 text-center text-sm text-muted-foreground">当前范围没有在线付费订阅订单。</TableCell></TableRow>
                ) : null}
              </TableBody>
            </Table>
          )}
        </CardContent>
      </Card>
    </div>
  )
}
