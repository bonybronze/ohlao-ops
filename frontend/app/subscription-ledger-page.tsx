import { useState } from "react"
import { PackageCheck, RefreshCw } from "lucide-react"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card"
import { DateRangePickerPopover } from "@/components/ui/date-picker"
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table"
import { Skeleton } from "@/components/ui/skeleton"
import { InstanceDataNotice } from "@/components/monitor/instance-data-notice"
import { Sub2APIRequiredNotice } from "@/components/monitor/sub2api-required-notice"
import { useOpsWorkspace } from "@/lib/ops-workspace-context"
import { useOHLaoSubscriptionLedger, useSystemCapabilities } from "@/lib/queries"
import { money } from "@/lib/format"
import { SubscriptionDailyChart } from "@/components/charts/finance-charts"

type SubscriptionRange = "today" | "yesterday" | "7d" | "30d" | "month" | "custom"

function localDate(offset = 0) {
  const date = new Date()
  date.setDate(date.getDate() + offset)
  return date.toLocaleDateString("en-CA", { timeZone: "Asia/Shanghai" })
}

function formatSafeDateTime(raw?: string | null, fallback = "—") {
  if (!raw) return fallback
  const d = new Date(raw)
  if (Number.isNaN(d.getTime())) return fallback
  return d.toLocaleString("zh-CN", { timeZone: "Asia/Shanghai" })
}

function safeRound4(value?: number | null) {
  return Number.isFinite(value) ? Number((value as number).toFixed(4)) : 0
}

export default function SubscriptionLedgerPage() {
  const { isMainInstance, selectedInstanceID } = useOpsWorkspace()
  const capabilities = useSystemCapabilities()
  const [range, setRange] = useState<SubscriptionRange>("month")
  const [start, setStart] = useState(localDate(-6))
  const [end, setEnd] = useState(localDate())
  const sub2Connected = capabilities.data ? capabilities.data.sub2api_connected : true
  const ledger = useOHLaoSubscriptionLedger(range, start, end, isMainInstance && sub2Connected)
  const summary = ledger.data?.summary
  const activeSubscriptions = ledger.data?.active_subscriptions ?? []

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
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex min-w-0 flex-wrap items-center gap-2">
          <div
            role="group"
            aria-label="套餐账时间范围"
            className="flex flex-wrap items-center gap-1 rounded-xl border border-border/70 bg-background/60 p-0.5"
          >
            {([
              ["today", "今日"],
              ["yesterday", "昨日"],
              ["7d", "近7天"],
              ["30d", "近30天"],
              ["month", "本月"],
              ["custom", "自定义"],
            ] as Array<[SubscriptionRange, string]>).map(([value, label]) => (
              <Button
                key={value}
                type="button"
                size="sm"
                variant={range === value ? "default" : "ghost"}
                className="h-7 rounded-lg px-2.5 text-xs"
                onClick={() => setRange(value)}
              >
                {label}
              </Button>
            ))}
          </div>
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
        </div>
        <Button variant="outline" size="sm" className="h-9 min-w-24 gap-1.5 rounded-xl" onClick={() => void ledger.forceRefetch()} disabled={ledger.fetching} aria-busy={ledger.fetching}>
          <RefreshCw className={ledger.fetching ? "size-3.5 animate-spin motion-reduce:animate-none" : "size-3.5"} />{ledger.fetching ? "读取中" : "刷新"}
        </Button>
      </div>

      <div className="rounded-[var(--ui-radius)] border border-brand/20 bg-brand/5 px-3 py-1.5 text-xs text-brand">
        套餐独立核算：在线订单按付款日计收，人工/兑换订阅仅统计消耗用量。
      </div>

      <div className="grid grid-cols-2 gap-2 @min-[800px]:grid-cols-5" aria-busy={ledger.loading}>
        <Metric label="在线付款收入" value={money(summary?.payment_revenue, { precise: true })} hint="仅含在线支付成功订单" tone="brand" />
        <Metric label="套餐累计消耗" value={money(summary?.usage_cost, { precise: true })} hint="当前范围订阅消耗折算" />
        <Metric label="当前生效订阅" value={summary ? `${summary.active_subscriptions ?? activeSubscriptions.length} 个` : "—"} hint="含人工分配与兑换订阅" />
        <Metric label="在线订单数" value={summary ? `${summary.orders} 笔` : "—"} hint="payment_orders" />
        <Metric label="套餐请求数" value={summary ? `${summary.usage_requests}` : "—"} hint="仅做用量追踪" />
      </div>

      {ledger.error ? <div role="alert" className="flex flex-wrap items-center justify-between gap-2 rounded-[var(--ui-radius)] border border-danger/30 bg-danger/5 px-3 py-2 text-sm text-danger"><span>{ledger.data ? "刷新失败，保留上次结果。" : "套餐账读取失败。"}{ledger.error}</span><Button variant="outline" size="sm" onClick={() => void ledger.forceRefetch()} disabled={ledger.fetching}>重试</Button></div> : null}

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

      <Card className="gap-0 rounded-[var(--ui-panel-radius)] py-0 shadow-none">
        <CardHeader className="border-b border-border/70 px-4 py-3">
          <div className="flex items-center justify-between gap-2">
            <CardTitle className="flex items-center gap-2 text-sm"><PackageCheck className="size-4 text-brand" />当前活跃订阅账号</CardTitle>
            <Badge variant="outline">{activeSubscriptions.length} 个生效</Badge>
          </div>
        </CardHeader>
        <CardContent className="overflow-x-auto p-0">
          <Table className="min-w-[820px]">
            <TableHeader className="bg-muted/30">
              <TableRow>
                <TableHead className="min-w-[180px] pl-4">用户</TableHead>
                <TableHead className="w-32">订阅分组</TableHead>
                <TableHead className="w-24 text-right">今日已用</TableHead>
                <TableHead className="w-24 text-right">本周已用</TableHead>
                <TableHead className="w-36 text-right">本月已用 / 限额</TableHead>
                <TableHead className="w-40">到期时间</TableHead>
                <TableHead className="min-w-[140px] pr-4">备注</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {activeSubscriptions.map((sub) => (
                <TableRow key={sub.id}>
                  <TableCell className="pl-4 font-medium text-xs">{sub.user_email || `用户 #${sub.id}`}</TableCell>
                  <TableCell className="text-xs"><Badge variant="outline">{sub.group_name || "默认组"}</Badge></TableCell>
                  <TableCell className="text-right font-mono text-xs tabular-nums">{money(sub.daily_usage_usd, { precise: true })}</TableCell>
                  <TableCell className="text-right font-mono text-xs tabular-nums">{money(sub.weekly_usage_usd, { precise: true })}</TableCell>
                  <TableCell className="text-right font-mono text-xs tabular-nums">
                    {money(sub.monthly_usage_usd, { precise: true })}
                    {sub.monthly_limit_usd != null ? ` / ${money(sub.monthly_limit_usd)}` : " / 不限"}
                  </TableCell>
                  <TableCell className="whitespace-nowrap text-xs text-muted-foreground">
                    {formatSafeDateTime(sub.expires_at, "永久 / 未设置")}
                  </TableCell>
                  <TableCell className="max-w-44 truncate pr-4 text-xs text-muted-foreground" title={sub.notes}>{sub.notes || "-"}</TableCell>
                </TableRow>
              ))}
              {!ledger.loading && activeSubscriptions.length === 0 ? (
                <TableRow><TableCell colSpan={7} className="h-20 text-center text-xs text-muted-foreground">当前没有生效中的订阅账号。</TableCell></TableRow>
              ) : null}
            </TableBody>
          </Table>
        </CardContent>
      </Card>

      <Card className="gap-0 rounded-[var(--ui-panel-radius)] py-0 shadow-none">
        <CardHeader className="border-b border-border/70 px-4 py-3"><CardTitle className="flex items-center gap-2 text-sm"><PackageCheck className="size-4" />按日套餐汇总</CardTitle></CardHeader>
        <CardContent className="overflow-x-auto p-0">
          <Table>
            <TableHeader><TableRow><TableHead>日期</TableHead><TableHead className="text-right">付款收入</TableHead><TableHead className="text-right">套餐用量</TableHead><TableHead className="text-right">请求数</TableHead><TableHead className="text-right">订单数</TableHead></TableRow></TableHeader>
            <TableBody aria-busy={ledger.loading}>
              {ledger.loading ? <TableRow><TableCell colSpan={5} className="py-4"><span className="sr-only">正在读取套餐汇总</span><Skeleton className="h-5 w-full" /></TableCell></TableRow> : null}
              {(ledger.data?.days ?? []).map((day) => (
                <TableRow key={day.date}>
                  <TableCell className="font-medium">{day.date}</TableCell>
                  <TableCell className="text-right font-mono">{money(day.payment_revenue, { precise: true })}</TableCell>
                  <TableCell className="text-right font-mono">{money(day.usage_cost, { precise: true })}</TableCell>
                  <TableCell className="text-right font-mono">{day.usage_requests}</TableCell>
                  <TableCell className="text-right font-mono">{day.orders}</TableCell>
                </TableRow>
              ))}
              {!ledger.loading && !ledger.error && (ledger.data?.days?.length ?? 0) === 0 ? <TableRow><TableCell colSpan={5} className="h-24 text-center text-sm text-muted-foreground">当前范围没有套餐数据。</TableCell></TableRow> : null}
            </TableBody>
          </Table>
        </CardContent>
      </Card>

      <Card className="gap-0 rounded-[var(--ui-panel-radius)] py-0 shadow-none">
        <CardHeader className="border-b border-border/70 px-4 py-3"><div className="flex items-center justify-between gap-2"><CardTitle className="text-sm">在线成功付款明细</CardTitle><Badge variant="outline">{ledger.data ? `${ledger.data.orders?.length ?? 0} 笔` : "—"}</Badge></div></CardHeader>
        <CardContent className="overflow-x-auto p-0">
          <Table>
            <TableHeader><TableRow><TableHead>时间</TableHead><TableHead>套餐</TableHead><TableHead>用户</TableHead><TableHead className="text-right">套餐售价</TableHead><TableHead className="text-right">退款</TableHead></TableRow></TableHeader>
            <TableBody aria-busy={ledger.loading}>
              {ledger.loading ? <TableRow><TableCell colSpan={5} className="py-4"><span className="sr-only">正在读取付款明细</span><Skeleton className="h-5 w-full" /></TableCell></TableRow> : null}
              {(ledger.data?.orders ?? []).map((order) => (
                <TableRow key={order.id}>
                  <TableCell className="whitespace-nowrap text-xs text-muted-foreground">{formatSafeDateTime(order.completed_at, "-")}</TableCell>
                  <TableCell>{order.plan_name || (order.plan_id ? `套餐 #${order.plan_id}` : "未命名套餐")}</TableCell>
                  <TableCell className="max-w-56 truncate">{order.user_email || "-"}</TableCell>
                  <TableCell className="text-right font-mono">{money(order.amount, { precise: true })}</TableCell>
                  <TableCell className="text-right font-mono">{money(order.refund_amount, { precise: true })}</TableCell>
                </TableRow>
              ))}
              {!ledger.loading && !ledger.error && (ledger.data?.orders?.length ?? 0) === 0 ? <TableRow><TableCell colSpan={5} className="h-20 text-center text-sm text-muted-foreground">当前范围没有在线付费订阅订单。</TableCell></TableRow> : null}
            </TableBody>
          </Table>
        </CardContent>
      </Card>
    </div>
  )
}

function Metric({ label, value, hint, tone = "default" }: { label: string; value: string; hint: string; tone?: "default" | "brand" }) {
  return <Card className="min-w-0 rounded-[var(--ui-panel-radius)] py-0 shadow-none"><CardContent className="p-3"><p className="text-xs text-muted-foreground">{label}</p><p className={`mt-2 break-all font-mono text-sm font-semibold tabular-nums @min-[480px]:text-base ${tone === "brand" ? "text-brand" : ""}`}>{value}</p><p className="mt-1 text-[0.75rem] text-muted-foreground">{hint}</p></CardContent></Card>
}
