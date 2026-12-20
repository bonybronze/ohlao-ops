"use client"

import { memo, useId, useMemo, useState } from "react"
import { Area, AreaChart, ResponsiveContainer, Tooltip, XAxis, YAxis, CartesianGrid } from "recharts"
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card"
import { Segmented } from "@/components/ui/segmented"
import { useIsMobile } from "@/hooks/use-mobile"
import { useBalanceTrend, useCostTrend, useDashboardSummary } from "@/lib/queries"
import { money } from "@/lib/format"
import { cn } from "@/lib/utils"

function formatY(n: number) {
  if (n === 0) return "$0"
  if (n >= 1000) return `$${(n / 1000).toFixed(n >= 10000 ? 0 : 1)}K`
  if (n >= 100) return `$${n.toFixed(0)}`
  return `$${n.toFixed(n >= 10 ? 1 : 2)}`
}

function niceCeil(n: number): number {
  if (!Number.isFinite(n) || n <= 0) return 10
  const padded = n * 1.12
  const mag = Math.pow(10, Math.floor(Math.log10(padded)))
  const norm = padded / mag
  const steps = [1, 1.2, 1.5, 2, 2.5, 3, 4, 5, 6, 8, 10]
  const step = steps.find((s) => norm <= s) ?? 10
  return step * mag
}

function formatDay(iso: string) {
  const d = new Date(iso)
  if (Number.isNaN(d.getTime())) return iso
  return `${d.getMonth() + 1}月${d.getDate()}日`
}

interface ChartPoint {
  day: string
  balance: number | null
  cost: number | null
}

interface TooltipPayloadItem {
  dataKey?: string
  value: number
}

function ChartTooltip({ active, payload, label }: { active?: boolean; payload?: TooltipPayloadItem[]; label?: string }) {
  if (!active || !payload?.length) return null
  const balance = payload.find((p) => p.dataKey === "balance")?.value
  const cost = payload.find((p) => p.dataKey === "cost")?.value
  return (
    <div className="rounded-lg border border-border/80 bg-popover/96 px-3 py-2 shadow-md">
      <p className="text-[0.75rem] text-muted-foreground">{label}</p>
      {balance != null ? (
        <p className="mt-1 flex items-center gap-1.5 font-mono text-xs font-semibold text-foreground tabular-nums">
          <span className="size-1.5 rounded-full bg-brand" />
          <span className="text-muted-foreground">余额</span>
          <span className="text-brand">{money(balance)}</span>
        </p>
      ) : null}
      {cost != null ? (
        <p className="mt-1 flex items-center gap-1.5 font-mono text-xs font-semibold text-foreground tabular-nums">
          <span className="size-1.5 rounded-full bg-warning" />
          <span className="text-muted-foreground">消费</span>
          <span className="text-warning">{money(cost)}</span>
        </p>
      ) : null}
    </div>
  )
}

export const BalanceOverview = memo(function BalanceOverview() {
  const isMobile = useIsMobile()
  const gradPrefix = useId().replace(/:/g, "")
  const [days, setDays] = useState<"7" | "30">("7")
  const numericDays = days === "30" ? 30 : 7
  const trend = useBalanceTrend(numericDays)
  const costTrend = useCostTrend(numericDays)
  const summary = useDashboardSummary()

  const channels = summary.data?.channels ?? []
  const { data, yMax, costMax, periodCost, averageCost, latestBalance, balanceDelta } = useMemo(() => {
    const trendMap = new Map<string, ChartPoint>()

    for (const point of trend.data ?? []) {
      const key = point.day
      const existing = trendMap.get(key)
      trendMap.set(key, {
        day: formatDay(point.day),
        balance: point.balance,
        cost: existing?.cost ?? null,
      })
    }
    for (const point of costTrend.data ?? []) {
      const key = point.day
      const existing = trendMap.get(key)
      trendMap.set(key, {
        day: existing?.day ?? formatDay(point.day),
        balance: existing?.balance ?? null,
        cost: point.cost,
      })
    }

    const sorted = Array.from(trendMap.entries())
      .sort(([a], [b]) => new Date(a).getTime() - new Date(b).getTime())
      .map(([, value]) => value)
    const balanceValues = sorted.map((d) => d.balance ?? 0)
    const costValues = sorted.map((d) => d.cost ?? 0)
    const computedYMax = sorted.length > 0 ? niceCeil(Math.max(...balanceValues)) : 10
    const computedCostMax = sorted.length > 0 ? niceCeil(Math.max(...costValues)) : 10
    const computedPeriodCost = sorted.reduce((sum, point) => sum + (point.cost ?? 0), 0)
    const computedAverageCost = sorted.length > 0 ? Math.round((computedPeriodCost / sorted.length) * 100) / 100 : 0
    const latest = sorted.at(-1)?.balance ?? null
    const first = sorted[0]?.balance ?? null
    const delta =
      latest != null && first != null
        ? Math.round((latest - first) * 10000) / 10000
        : null

    return {
      data: sorted,
      yMax: computedYMax,
      costMax: computedCostMax,
      periodCost: computedPeriodCost,
      averageCost: computedAverageCost,
      latestBalance: latest,
      balanceDelta: delta,
    }
  }, [costTrend.data, trend.data])
  const isLoading = trend.loading || costTrend.loading
  const xInterval = Math.max(0, Math.ceil(data.length / (isMobile ? 4 : 8)) - 1)
  const chartMargin = isMobile
    ? { top: 6, right: 6, left: 4, bottom: 0 }
    : { top: 8, right: 12, left: 4, bottom: 0 }
  const dot = isMobile ? false : { r: 4, fill: "var(--background)", strokeWidth: 2 }
  const activeDot = isMobile ? { r: 4, strokeWidth: 0 } : { r: 5, strokeWidth: 0 }

  return (
    <Card className="ops-surface ops-card-motion flex h-full min-h-0 flex-col rounded-[var(--ui-panel-radius)] border py-0">
      <CardHeader className="flex min-h-12 shrink-0 flex-row items-center justify-between px-5 pb-2.5 pt-3.5">
        <CardTitle className="text-[0.875rem] font-semibold tracking-[-0.015em]">资金与成本趋势</CardTitle>
        <Segmented
          ariaLabel="趋势周期"
          value={days}
          onValueChange={setDays}
          options={[
            { value: "7", label: "7天" },
            { value: "30", label: "30天" },
          ]}
        />
      </CardHeader>
      <CardContent className="flex min-h-0 flex-1 flex-col px-5 pb-4">
        <div className="mb-3 grid grid-cols-3 divide-x divide-border/70 border-y border-border/70 py-2">
          <TrendMetric label="期末余额" value={money(latestBalance)} />
          <TrendMetric label={`${numericDays}天渠道成本`} value={money(periodCost)} />
          <TrendMetric label="日均成本" value={money(averageCost)} hint={balanceDelta == null ? undefined : `余额 ${balanceDelta >= 0 ? "+" : ""}${money(balanceDelta)}`} />
        </div>
        <div className="mb-2 flex flex-wrap items-center gap-x-4 gap-y-1 text-xs">
          <span className="inline-flex items-center gap-1.5">
            <span className="size-2 rounded-full bg-brand" />
            <span className="text-muted-foreground">{"余额"}</span>
          </span>
          <span className="inline-flex items-center gap-1.5">
            <span className="size-2 rounded-full bg-warning" />
            <span className="text-muted-foreground">
              {"消费趋势"}
            </span>
          </span>
        </div>
        <div className="h-52 min-h-0 w-full sm:h-56 lg:h-auto lg:flex-1">
          {isLoading ? (
            <div className="flex h-full flex-col justify-end gap-2.5 pt-4" aria-busy="true">
              <div className="flex flex-1 items-end gap-2.5 px-2">
                <div className="h-[38%] flex-1 animate-pulse rounded-sm bg-muted/65" />
                <div className="h-[62%] flex-1 animate-pulse rounded-sm bg-muted/65" />
                <div className="h-[48%] flex-1 animate-pulse rounded-sm bg-muted/65" />
                <div className="h-[74%] flex-1 animate-pulse rounded-sm bg-muted/65" />
                <div className="h-[55%] flex-1 animate-pulse rounded-sm bg-muted/65" />
                <div className="h-[82%] flex-1 animate-pulse rounded-sm bg-muted/65" />
                <div className="h-[64%] flex-1 animate-pulse rounded-sm bg-muted/65" />
              </div>
              <div className="h-px w-full bg-border/60" />
            </div>
          ) : data.length === 0 ? (
            <div className="flex h-full items-center justify-center text-xs text-muted-foreground">
              {"暂无趋势采样，等待下次扫描或手动刷新"}
            </div>
          ) : (
            <ResponsiveContainer width="100%" height="100%" minWidth={0}>
              <AreaChart data={data} margin={chartMargin}>
                <defs>
                  <linearGradient id={`${gradPrefix}-balance`} x1="0" y1="0" x2="0" y2="1">
                    <stop offset="0%" stopColor="var(--brand)" stopOpacity={0.22} />
                    <stop offset="100%" stopColor="var(--brand)" stopOpacity={0.01} />
                  </linearGradient>
                  <linearGradient id={`${gradPrefix}-cost`} x1="0" y1="0" x2="0" y2="1">
                    <stop offset="0%" stopColor="var(--warning)" stopOpacity={0.18} />
                    <stop offset="100%" stopColor="var(--warning)" stopOpacity={0.01} />
                  </linearGradient>
                </defs>
                <CartesianGrid strokeDasharray="3 3" stroke="var(--border)" strokeOpacity={0.45} vertical={false} />
                <XAxis
                  dataKey="day"
                  tickLine={false}
                  axisLine={false}
                  interval={xInterval}
                  minTickGap={isMobile ? 8 : 5}
                  tick={{ fill: "var(--muted-foreground)", fontSize: isMobile ? 10 : 11 }}
                  dy={isMobile ? 6 : 8}
                />
                <YAxis
                  tickLine={false}
                  axisLine={false}
                  width={isMobile ? 48 : 50}
                  tick={{ fill: "var(--muted-foreground)", fontSize: isMobile ? 10 : 11 }}
                  tickFormatter={formatY}
                  domain={[0, yMax]}
                />
                <YAxis
                  yAxisId="cost"
                  orientation="right"
                  tickLine={false}
                  axisLine={false}
                  width={isMobile ? 0 : 52}
                  tick={isMobile ? false : { fill: "var(--muted-foreground)", fontSize: 11 }}
                  tickFormatter={formatY}
                  domain={[0, costMax]}
                />
                <Tooltip content={<ChartTooltip />} cursor={{ stroke: "var(--border)", strokeDasharray: "4 4" }} />
                <Area
                  type="monotone"
                  dataKey="balance"
                  stroke="var(--brand)"
                  strokeWidth={2}
                  fill={`url(#${gradPrefix}-balance)`}
                  fillOpacity={1}
                  dot={dot}
                  activeDot={{ ...activeDot, fill: "var(--brand)" }}
                  isAnimationActive={false}
                />
                <Area
                  yAxisId="cost"
                  type="monotone"
                  dataKey="cost"
                  stroke="var(--warning)"
                  strokeWidth={2}
                  fill={`url(#${gradPrefix}-cost)`}
                  fillOpacity={1}
                  connectNulls={false}
                  dot={dot}
                  activeDot={{ ...activeDot, fill: "var(--warning)" }}
                  isAnimationActive={false}
                />
              </AreaChart>
            </ResponsiveContainer>
          )}
        </div>

        {channels.length > 0 ? (
          <div className="mt-2 flex shrink-0 flex-wrap items-center gap-x-4 gap-y-1.5 border-t border-border pt-2">
            {channels.slice(0, 8).map((c) => {
              const isFailed = !!c.last_error
              const isUnknown = c.last_balance == null
              return (
                <span key={c.id} className="inline-flex max-w-full items-center gap-1.5 text-xs">
                  <span
                    className={cn(
                      "size-2 rounded-full",
                      isFailed ? "bg-danger" : isUnknown ? "bg-muted-foreground/40" : "bg-success",
                    )}
                  />
                  <span className="max-w-32 truncate font-medium text-foreground sm:max-w-none">{c.name}</span>
                  <span className="min-w-0 tabular-nums text-muted-foreground">
                    {money(c.last_balance)}
                    {" · 今日 "}
                    {money(c.today_cost)}
                  </span>
                </span>
              )
            })}
            {channels.length > 8 ? <span className="text-xs text-muted-foreground">+{channels.length - 8} 个渠道</span> : null}
          </div>
        ) : null}
      </CardContent>
    </Card>
  )
})

function TrendMetric({ label, value, hint }: { label: string; value: string; hint?: string }) {
  return (
    <div className="min-w-0 px-3 first:pl-0 last:pr-0">
      <p className="truncate text-[0.6875rem] font-medium text-muted-foreground">{label}</p>
      <p className="mt-1 truncate font-mono text-[0.9375rem] font-semibold leading-tight tracking-[-0.02em] text-foreground tabular-nums" title={value}>{value}</p>
      {hint ? (
        <p className="mt-0.5 hidden truncate text-[0.6875rem] text-muted-foreground/85 tabular-nums xl:block" title={hint}>
          {hint}
        </p>
      ) : null}
    </div>
  )
}
