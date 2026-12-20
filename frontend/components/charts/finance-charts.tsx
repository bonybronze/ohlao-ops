"use client"

import { memo, useId, useMemo, type ReactElement } from "react"
import {
  Area,
  Bar,
  BarChart,
  CartesianGrid,
  Cell,
  ComposedChart,
  Line,
  Pie,
  PieChart,
  ReferenceLine,
  ResponsiveContainer,
  Tooltip,
  XAxis,
  YAxis,
} from "recharts"
import { Badge } from "@/components/ui/badge"
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card"
import { money } from "@/lib/format"
import { cn } from "@/lib/utils"

export interface FinanceDailyPoint {
  date: string
  revenue: number
  cost: number
  channelCost?: number
  externalCost?: number
  adminCost?: number
  profit: number
  profitRate?: number | null
  mismatch?: boolean
}

export interface FinanceDonutSlice {
  name: string
  value: number
  color: string
  hint?: string
}

export interface ChannelCompareDatum {
  name: string
  primary: number
  secondary: number
  margin: number
  profitRate?: number | null
}

export interface ChannelBalanceDatum {
  name: string
  balance: number
  recharge: number
  consumption: number
  negative?: boolean
}

export interface SubscriptionDailyDatum {
  date: string
  revenue: number
  usageCost: number
  requests: number
  orders: number
}

function formatAxisMoney(value: number) {
  if (!Number.isFinite(value) || value === 0) return "$0"
  const abs = Math.abs(value)
  const sign = value < 0 ? "-" : ""
  if (abs >= 1000) return `${sign}$${(abs / 1000).toFixed(abs >= 10000 ? 0 : 1)}K`
  if (abs >= 100) return `${sign}$${abs.toFixed(0)}`
  return `${sign}$${abs.toFixed(abs >= 10 ? 0 : 1)}`
}

function truncateLabel(text: string, max = 12) {
  if (!text) return "-"
  return text.length > max ? `${text.slice(0, max - 1)}…` : text
}

function SafeChartBox({
  heightClass = "h-64",
  children,
}: {
  heightClass?: string
  children: ReactElement
}) {
  if (typeof ResizeObserver === "undefined") {
    return (
      <div className={cn("flex w-full items-center justify-center text-xs text-muted-foreground", heightClass)}>
        图表就绪
      </div>
    )
  }
  return (
    <div className={cn("w-full min-w-0", heightClass)}>
      <ResponsiveContainer width="100%" height="100%" minWidth={0}>
        {children}
      </ResponsiveContainer>
    </div>
  )
}

function DailyTrendTooltip({
  active,
  payload,
  label,
}: {
  active?: boolean
  payload?: Array<{ payload?: FinanceDailyPoint & { profitRatePct?: number | null } }>
  label?: string
}) {
  const pt = payload?.[0]?.payload
  if (!active || !pt) return null
  return (
    <div className="min-w-44 rounded-[var(--ui-radius)] border border-border/90 bg-popover/98 px-3 py-2 text-xs shadow-[var(--ops-shadow-overlay)]">
      <div className="mb-1.5 flex items-center justify-between gap-2 border-b border-border/60 pb-1">
        <span className="font-medium text-foreground">{label}</span>
        {pt.mismatch ? (
          <span className="rounded bg-danger/15 px-1.5 py-0.5 text-[0.75rem] font-medium text-danger">两账有差</span>
        ) : null}
      </div>
      <div className="space-y-1 font-mono tabular-nums">
        <div className="flex items-center justify-between gap-4">
          <span className="inline-flex items-center gap-1.5 font-sans text-muted-foreground">
            <span className="size-1.5 rounded-full bg-brand" />客户收入
          </span>
          <span className="font-semibold text-brand">{money(pt.revenue, { precise: true })}</span>
        </div>
        <div className="flex items-center justify-between gap-4">
          <span className="inline-flex items-center gap-1.5 font-sans text-muted-foreground">
            <span className="size-1.5 rounded-full bg-warning" />总成本
          </span>
          <span className="font-semibold text-warning">{money(pt.cost, { precise: true })}</span>
        </div>
        {pt.channelCost != null || pt.externalCost != null ? (
          <p className="pl-3 text-[0.75rem] text-muted-foreground">
            渠道 {money(pt.channelCost ?? 0)} · 外购 {money(pt.externalCost ?? 0)}
          </p>
        ) : null}
        <div className="flex items-center justify-between gap-4 border-t border-border/50 pt-1">
          <span className="inline-flex items-center gap-1.5 font-sans text-muted-foreground">
            <span className={cn("size-1.5 rounded-full", pt.profit < 0 ? "bg-danger" : "bg-success")} />净利润
          </span>
          <span className={cn("font-semibold", pt.profit < 0 ? "text-danger" : "text-success")}>
            {money(pt.profit, { precise: true })}
          </span>
        </div>
        {pt.profitRatePct != null ? (
          <div className="flex items-center justify-between gap-4">
            <span className="font-sans text-muted-foreground">毛利率</span>
            <span className={cn("font-semibold", pt.profitRatePct < 0 ? "text-danger" : "text-foreground")}>
              {pt.profitRatePct.toFixed(1)}%
            </span>
          </div>
        ) : null}
      </div>
    </div>
  )
}

export const FinanceDailyTrendChart = memo(function FinanceDailyTrendChart({
  title,
  subtitle,
  badgeText,
  points,
  emptyText = "所选周期内暂无日度数据。",
}: {
  title: string
  subtitle: string
  badgeText?: string
  points: FinanceDailyPoint[]
  emptyText?: string
}) {
  const gradId = useId().replace(/:/g, "")
  const chartData = useMemo(
    () =>
      points.map((pt) => {
        const rate =
          pt.profitRate != null && Number.isFinite(pt.profitRate)
            ? pt.profitRate * 100
            : pt.revenue > 0
              ? (pt.profit / pt.revenue) * 100
              : null
        return {
          ...pt,
          profitRatePct: rate != null && Number.isFinite(rate) ? Number(rate.toFixed(1)) : null,
        }
      }),
    [points],
  )

  return (
    <Card className="ops-surface ops-card-motion flex h-full flex-col gap-0 rounded-[var(--ui-panel-radius)] py-0">
      <CardHeader className="flex flex-row items-center justify-between gap-2 border-b border-border/70 px-4 py-3">
        <div className="min-w-0">
          <CardTitle className="text-sm font-semibold">{title}</CardTitle>
          <p className="mt-0.5 truncate text-xs text-muted-foreground">{subtitle}</p>
        </div>
        {badgeText ? (
          <Badge variant="outline" className="shrink-0 text-xs text-muted-foreground">
            {badgeText}
          </Badge>
        ) : null}
      </CardHeader>
      <CardContent className="flex flex-1 flex-col justify-between px-4 py-3.5">
        <div className="mb-2 flex flex-wrap items-center gap-x-4 gap-y-1 text-[0.75rem] text-muted-foreground">
          <span className="inline-flex items-center gap-1.5">
            <span className="size-2 rounded-sm bg-brand/85" />收入
          </span>
          <span className="inline-flex items-center gap-1.5">
            <span className="size-2 rounded-sm bg-warning/85" />总成本
          </span>
          <span className="inline-flex items-center gap-1.5">
            <span className="h-0.5 w-3 rounded-full bg-success" />净利润
          </span>
          <span className="inline-flex items-center gap-1.5">
            <span className="h-0.5 w-3 border-t border-dashed border-chart-3" />毛利率 (%)
          </span>
        </div>

        {chartData.length > 0 ? (
          <SafeChartBox heightClass="h-64">
            <ComposedChart data={chartData} margin={{ top: 8, right: 6, left: -4, bottom: 0 }} barGap={3}>
              <defs>
                <linearGradient id={`${gradId}-rev`} x1="0" y1="0" x2="0" y2="1">
                  <stop offset="0%" stopColor="var(--brand)" stopOpacity={0.9} />
                  <stop offset="100%" stopColor="var(--brand)" stopOpacity={0.45} />
                </linearGradient>
                <linearGradient id={`${gradId}-cost`} x1="0" y1="0" x2="0" y2="1">
                  <stop offset="0%" stopColor="var(--warning)" stopOpacity={0.85} />
                  <stop offset="100%" stopColor="var(--warning)" stopOpacity={0.4} />
                </linearGradient>
              </defs>
              <CartesianGrid strokeDasharray="3 3" stroke="var(--border)" strokeOpacity={0.45} vertical={false} />
              <XAxis
                dataKey="date"
                tickLine={false}
                axisLine={false}
                tick={{ fill: "var(--muted-foreground)", fontSize: 11 }}
                dy={6}
              />
              <YAxis
                yAxisId="amount"
                tickLine={false}
                axisLine={false}
                width={52}
                tick={{ fill: "var(--muted-foreground)", fontSize: 11 }}
                tickFormatter={formatAxisMoney}
              />
              <YAxis
                yAxisId="rate"
                orientation="right"
                tickLine={false}
                axisLine={false}
                width={42}
                tick={{ fill: "var(--muted-foreground)", fontSize: 10 }}
                tickFormatter={(v: number) => `${v}%`}
              />
              <ReferenceLine yAxisId="amount" y={0} stroke="var(--border)" strokeOpacity={0.8} />
              <Tooltip content={<DailyTrendTooltip />} cursor={{ fill: "var(--muted)", opacity: 0.25 }} />
              <Bar
                yAxisId="amount"
                dataKey="revenue"
                name="收入"
                fill={`url(#${gradId}-rev)`}
                radius={[4, 4, 0, 0]}
                maxBarSize={26}
                isAnimationActive={false}
              />
              <Bar
                yAxisId="amount"
                dataKey="cost"
                name="总成本"
                fill={`url(#${gradId}-cost)`}
                radius={[4, 4, 0, 0]}
                maxBarSize={26}
                isAnimationActive={false}
              />
              <Line
                yAxisId="amount"
                type="monotone"
                dataKey="profit"
                name="净利润"
                stroke="var(--success)"
                strokeWidth={2.2}
                isAnimationActive={false}
                dot={(props) => {
                  const { cx, cy, payload, index } = props
                  if (cx == null || cy == null) return <g key={index} />
                  const isNeg = (payload?.profit ?? 0) < 0
                  const fill = isNeg ? "var(--danger)" : "var(--success)"
                  return (
                    <circle
                      key={`p-${index}`}
                      cx={cx}
                      cy={cy}
                      r={payload?.mismatch ? 4.5 : 3.2}
                      fill="var(--background)"
                      stroke={payload?.mismatch ? "var(--danger)" : fill}
                      strokeWidth={2}
                    />
                  )
                }}
              />
              <Line
                yAxisId="rate"
                type="monotone"
                dataKey="profitRatePct"
                name="毛利率"
                stroke="var(--chart-3)"
                strokeWidth={1.6}
                strokeDasharray="4 3"
                connectNulls
                dot={false}
                isAnimationActive={false}
              />
            </ComposedChart>
          </SafeChartBox>
        ) : (
          <div className="flex h-64 items-center justify-center text-xs text-muted-foreground">{emptyText}</div>
        )}
      </CardContent>
    </Card>
  )
})

function DonutTooltip({
  active,
  payload,
}: {
  active?: boolean
  payload?: Array<{ name?: string; value?: number }>
}) {
  const item = payload?.[0]
  if (!active || !item || item.value == null) return null
  return (
    <div className="rounded-[var(--ui-radius)] border border-border/80 bg-popover/96 px-2.5 py-1.5 text-xs shadow-md">
      <span className="text-muted-foreground">{item.name}：</span>
      <span className="font-mono font-semibold text-foreground tabular-nums">{money(item.value, { precise: true })}</span>
    </div>
  )
}

export const FinanceBreakdownDonutCard = memo(function FinanceBreakdownDonutCard({
  title,
  subtitle,
  centerLabel,
  centerValue,
  centerTone = "success",
  slices,
  dotMatrix,
  dotMatrixLabel,
}: {
  title: string
  subtitle: string
  centerLabel: string
  centerValue: string
  centerTone?: "success" | "warning" | "danger" | "brand"
  slices: FinanceDonutSlice[]
  dotMatrix?: Array<"success" | "warning" | "danger" | "idle">
  dotMatrixLabel?: string
}) {
  const { validSlices, total } = useMemo(() => {
    const valid = slices.filter((s) => Number.isFinite(s.value) && s.value > 0)
    return {
      validSlices: valid,
      total: valid.reduce((acc, s) => acc + s.value, 0),
    }
  }, [slices])
  const toneClass = {
    success: "text-success",
    warning: "text-warning",
    danger: "text-danger",
    brand: "text-brand",
  }[centerTone]

  return (
    <Card className="ops-surface ops-card-motion flex h-full flex-col gap-0 rounded-[var(--ui-panel-radius)] py-0">
      <CardHeader className="border-b border-border/70 px-4 py-3">
        <CardTitle className="text-sm font-semibold">{title}</CardTitle>
        <p className="mt-0.5 truncate text-xs text-muted-foreground">{subtitle}</p>
      </CardHeader>
      <CardContent className="flex flex-1 flex-col justify-between gap-3 px-4 py-3.5">
        <div className="relative flex h-44 items-center justify-center">
          {validSlices.length > 0 ? (
            <SafeChartBox heightClass="h-44">
              <PieChart>
                <Pie
                  data={validSlices}
                  dataKey="value"
                  nameKey="name"
                  cx="50%"
                  cy="50%"
                  innerRadius={50}
                  outerRadius={72}
                  paddingAngle={2.5}
                  cornerRadius={4}
                  stroke="none"
                  isAnimationActive={false}
                >
                  {validSlices.map((slice) => (
                    <Cell key={slice.name} fill={slice.color} />
                  ))}
                </Pie>
                <Tooltip content={<DonutTooltip />} />
              </PieChart>
            </SafeChartBox>
          ) : (
            <div className="flex size-36 items-center justify-center rounded-full border-4 border-dashed border-border/60 text-xs text-muted-foreground">
              暂无构成
            </div>
          )}
          {validSlices.length > 0 && <div className="pointer-events-none absolute inset-0 flex flex-col items-center justify-center text-center">
            <span className="text-[0.75rem] text-muted-foreground">{centerLabel}</span>
            <span className={cn("font-mono text-base font-bold tabular-nums", toneClass)}>{centerValue}</span>
          </div>}
        </div>

        <div className="space-y-1.5 border-t border-border/60 pt-2.5 text-xs">
          {slices.map((slice) => {
            const pct = total > 0 && slice.value > 0 ? (slice.value / total) * 100 : 0
            return (
              <div key={slice.name} className="flex items-center justify-between gap-2">
                <span className="inline-flex min-w-0 items-center gap-1.5 text-muted-foreground">
                  <span className="size-2 shrink-0 rounded-full" style={{ backgroundColor: slice.color }} />
                  <span className="truncate">{slice.name}</span>
                </span>
                <span className="shrink-0 font-mono font-medium text-foreground tabular-nums">
                  {money(slice.value, { precise: true })}
                  {total > 0 ? <span className="ml-1 text-[0.75rem] text-muted-foreground">({pct.toFixed(0)}%)</span> : null}
                </span>
              </div>
            )
          })}
        </div>

        {dotMatrix && dotMatrix.length > 0 ? (
          <div className="space-y-1 border-t border-border/60 pt-2">
            {dotMatrixLabel ? <p className="text-[0.75rem] text-muted-foreground">{dotMatrixLabel}</p> : null}
            <div className="flex items-center gap-1" aria-hidden="true">
              {dotMatrix.map((tone, idx) => (
                <span
                  key={idx}
                  className={cn(
                    "h-1.5 flex-1 rounded-full",
                    tone === "success"
                      ? "bg-success/80"
                      : tone === "warning"
                        ? "bg-warning/80"
                        : tone === "danger"
                          ? "bg-danger/85"
                          : "bg-muted-foreground/20",
                  )}
                />
              ))}
            </div>
          </div>
        ) : null}
      </CardContent>
    </Card>
  )
})

function CompareTooltip({
  active,
  payload,
  primaryLabel,
  secondaryLabel,
  mode,
}: {
  active?: boolean
  payload?: Array<{ payload?: ChannelCompareDatum }>
  primaryLabel: string
  secondaryLabel: string
  mode: "income_vs_cost" | "margin_rank"
}) {
  const row = payload?.[0]?.payload
  if (!active || !row) return null
  return (
    <div className="min-w-44 rounded-[var(--ui-radius)] border border-border/90 bg-popover/98 px-3 py-2 text-xs shadow-[var(--ops-shadow-overlay)]">
      <p className="mb-1 border-b border-border/60 pb-1 font-medium text-foreground">{row.name}</p>
      <div className="space-y-1 font-mono tabular-nums">
        <div className="flex items-center justify-between gap-4">
          <span className="font-sans text-muted-foreground">{primaryLabel}</span>
          <span className="font-semibold text-brand">{money(row.primary, { precise: true })}</span>
        </div>
        <div className="flex items-center justify-between gap-4">
          <span className="font-sans text-muted-foreground">{secondaryLabel}</span>
          <span className="font-semibold text-warning">{money(row.secondary, { precise: true })}</span>
        </div>
        <div className="flex items-center justify-between gap-4 border-t border-border/50 pt-1">
          <span className="font-sans text-muted-foreground">{mode === "margin_rank" ? "渠道毛利" : "净差"}</span>
          <span className={cn("font-semibold", row.margin < 0 ? "text-danger" : "text-success")}>
            {money(row.margin, { precise: true })}
          </span>
        </div>
        {row.profitRate != null ? (
          <div className="flex items-center justify-between gap-4">
            <span className="font-sans text-muted-foreground">毛利率</span>
            <span className={cn("font-semibold", row.profitRate < 0 ? "text-danger" : "text-foreground")}>
              {(row.profitRate * 100).toFixed(1)}%
            </span>
          </div>
        ) : null}
      </div>
    </div>
  )
}

export const ChannelCompareBarChart = memo(function ChannelCompareBarChart({
  title,
  subtitle,
  badgeText,
  headerExtra,
  data,
  mode,
  primaryLabel = "客户扣费",
  secondaryLabel = "渠道扣款",
  emptyText = "当前范围暂无渠道对比数据。",
}: {
  title: string
  subtitle: string
  badgeText?: string
  headerExtra?: React.ReactNode
  data: ChannelCompareDatum[]
  mode: "income_vs_cost" | "margin_rank"
  primaryLabel?: string
  secondaryLabel?: string
  emptyText?: string
}) {
  const gradId = useId().replace(/:/g, "")
  const items = useMemo(
    () =>
      data.slice(0, mode === "margin_rank" ? 10 : 8).map((item) => ({
        ...item,
        shortName: truncateLabel(item.name, mode === "margin_rank" ? 16 : 11),
      })),
    [data, mode],
  )

  return (
    <Card className="ops-surface ops-card-motion flex h-full flex-col gap-0 rounded-[var(--ui-panel-radius)] py-0">
      <CardHeader className="flex flex-row items-center justify-between gap-2 border-b border-border/70 px-4 py-3">
        <div className="min-w-0">
          <CardTitle className="text-sm font-semibold">{title}</CardTitle>
          <p className="mt-0.5 truncate text-xs text-muted-foreground">{subtitle}</p>
        </div>
        <div className="flex shrink-0 items-center gap-2">
          {headerExtra}
          {badgeText ? (
            <Badge variant="outline" className="shrink-0 text-xs text-muted-foreground">
              {badgeText}
            </Badge>
          ) : null}
        </div>
      </CardHeader>
      <CardContent className="flex flex-1 flex-col justify-between px-4 py-3.5">
        <div className="mb-2 flex flex-wrap items-center gap-x-4 gap-y-1 text-[0.75rem] text-muted-foreground">
          {mode === "income_vs_cost" ? (
            <>
              <span className="inline-flex items-center gap-1.5">
                <span className="size-2 rounded-sm bg-brand/85" />{primaryLabel}
              </span>
              <span className="inline-flex items-center gap-1.5">
                <span className="size-2 rounded-sm bg-warning/85" />{secondaryLabel}
              </span>
            </>
          ) : (
            <>
              <span className="inline-flex items-center gap-1.5">
                <span className="size-2 rounded-sm bg-success/85" />正毛利渠道
              </span>
              <span className="inline-flex items-center gap-1.5">
                <span className="size-2 rounded-sm bg-danger/85" />亏损 / 倒挂渠道
              </span>
            </>
          )}
        </div>

        {items.length > 0 ? (
          mode === "income_vs_cost" ? (
            <SafeChartBox heightClass="h-56">
              <BarChart data={items} margin={{ top: 6, right: 8, left: -4, bottom: 0 }} barGap={3}>
                <defs>
                  <linearGradient id={`${gradId}-p`} x1="0" y1="0" x2="0" y2="1">
                    <stop offset="0%" stopColor="var(--brand)" stopOpacity={0.92} />
                    <stop offset="100%" stopColor="var(--brand)" stopOpacity={0.48} />
                  </linearGradient>
                  <linearGradient id={`${gradId}-s`} x1="0" y1="0" x2="0" y2="1">
                    <stop offset="0%" stopColor="var(--warning)" stopOpacity={0.88} />
                    <stop offset="100%" stopColor="var(--warning)" stopOpacity={0.45} />
                  </linearGradient>
                </defs>
                <CartesianGrid strokeDasharray="3 3" stroke="var(--border)" strokeOpacity={0.45} vertical={false} />
                <XAxis
                  dataKey="shortName"
                  tickLine={false}
                  axisLine={false}
                  interval={0}
                  tick={{ fill: "var(--muted-foreground)", fontSize: 10 }}
                />
                <YAxis
                  tickLine={false}
                  axisLine={false}
                  width={50}
                  tick={{ fill: "var(--muted-foreground)", fontSize: 11 }}
                  tickFormatter={formatAxisMoney}
                />
                <Tooltip
                  content={
                    <CompareTooltip primaryLabel={primaryLabel} secondaryLabel={secondaryLabel} mode="income_vs_cost" />
                  }
                  cursor={{ fill: "var(--muted)", opacity: 0.22 }}
                />
                <Bar dataKey="primary" fill={`url(#${gradId}-p)`} radius={[4, 4, 0, 0]} maxBarSize={24} isAnimationActive={false} />
                <Bar dataKey="secondary" fill={`url(#${gradId}-s)`} radius={[4, 4, 0, 0]} maxBarSize={24} isAnimationActive={false} />
              </BarChart>
            </SafeChartBox>
          ) : (
            <SafeChartBox heightClass={items.length > 6 ? "h-72" : "h-56"}>
              <BarChart data={items} layout="vertical" margin={{ top: 4, right: 16, left: 6, bottom: 0 }}>
                <CartesianGrid strokeDasharray="3 3" stroke="var(--border)" strokeOpacity={0.45} horizontal={false} />
                <XAxis
                  type="number"
                  tickLine={false}
                  axisLine={false}
                  tick={{ fill: "var(--muted-foreground)", fontSize: 11 }}
                  tickFormatter={formatAxisMoney}
                />
                <YAxis
                  type="category"
                  dataKey="shortName"
                  tickLine={false}
                  axisLine={false}
                  width={118}
                  tick={{ fill: "var(--muted-foreground)", fontSize: 11 }}
                />
                <ReferenceLine x={0} stroke="var(--border)" strokeWidth={1.2} />
                <Tooltip
                  content={
                    <CompareTooltip primaryLabel={primaryLabel} secondaryLabel={secondaryLabel} mode="margin_rank" />
                  }
                  cursor={{ fill: "var(--muted)", opacity: 0.2 }}
                />
                <Bar dataKey="margin" radius={[0, 4, 4, 0]} maxBarSize={18} isAnimationActive={false}>
                  {items.map((entry) => (
                    <Cell
                      key={entry.name}
                      fill={entry.margin < 0 ? "var(--danger)" : "var(--success)"}
                      fillOpacity={0.85}
                    />
                  ))}
                </Bar>
              </BarChart>
            </SafeChartBox>
          )
        ) : (
          <div className="flex h-56 items-center justify-center text-xs text-muted-foreground">{emptyText}</div>
        )}
      </CardContent>
    </Card>
  )
})

function BalanceTooltip({
  active,
  payload,
}: {
  active?: boolean
  payload?: Array<{ payload?: ChannelBalanceDatum }>
}) {
  const row = payload?.[0]?.payload
  if (!active || !row) return null
  return (
    <div className="min-w-44 rounded-[var(--ui-radius)] border border-border/90 bg-popover/98 px-3 py-2 text-xs shadow-[var(--ops-shadow-overlay)]">
      <p className="mb-1 border-b border-border/60 pb-1 font-medium text-foreground">{row.name}</p>
      <div className="space-y-1 font-mono tabular-nums">
        <div className="flex items-center justify-between gap-4">
          <span className="font-sans text-muted-foreground">阶段余额</span>
          <span className={cn("font-semibold", row.negative ? "text-danger" : "text-success")}>
            {money(row.balance, { precise: true })}
          </span>
        </div>
        <div className="flex items-center justify-between gap-4">
          <span className="font-sans text-muted-foreground">区间充值</span>
          <span className="text-brand">{money(row.recharge, { precise: true })}</span>
        </div>
        <div className="flex items-center justify-between gap-4">
          <span className="font-sans text-muted-foreground">区间消耗</span>
          <span className="text-warning">{money(row.consumption, { precise: true })}</span>
        </div>
      </div>
    </div>
  )
}

export const ChannelBalanceBarChart = memo(function ChannelBalanceBarChart({
  title,
  subtitle,
  badgeText,
  data,
  emptyText = "当前筛选暂无余额分布数据。",
}: {
  title: string
  subtitle: string
  badgeText?: string
  data: ChannelBalanceDatum[]
  emptyText?: string
}) {
  const items = useMemo(
    () =>
      data.slice(0, 10).map((item) => ({
        ...item,
        shortName: truncateLabel(item.name, 10),
      })),
    [data],
  )

  return (
    <Card className="ops-surface ops-card-motion flex h-full flex-col gap-0 rounded-[var(--ui-panel-radius)] py-0">
      <CardHeader className="flex flex-row items-center justify-between gap-2 border-b border-border/70 px-4 py-3">
        <div className="min-w-0">
          <CardTitle className="text-sm font-semibold">{title}</CardTitle>
          <p className="mt-0.5 truncate text-xs text-muted-foreground">{subtitle}</p>
        </div>
        {badgeText ? (
          <Badge variant="outline" className="shrink-0 text-xs text-muted-foreground">
            {badgeText}
          </Badge>
        ) : null}
      </CardHeader>
      <CardContent className="flex flex-1 flex-col justify-between px-4 py-3.5">
        <div className="mb-2 flex flex-wrap items-center gap-x-4 gap-y-1 text-[0.75rem] text-muted-foreground">
          <span className="inline-flex items-center gap-1.5">
            <span className="size-2 rounded-sm bg-success/85" />结余为正
          </span>
          <span className="inline-flex items-center gap-1.5">
            <span className="size-2 rounded-sm bg-danger/85" />负余额风险
          </span>
        </div>

        {items.length > 0 ? (
          <SafeChartBox heightClass="h-56">
            <BarChart data={items} margin={{ top: 6, right: 8, left: -4, bottom: 0 }}>
              <CartesianGrid strokeDasharray="3 3" stroke="var(--border)" strokeOpacity={0.45} vertical={false} />
              <XAxis
                dataKey="shortName"
                tickLine={false}
                axisLine={false}
                interval={0}
                tick={{ fill: "var(--muted-foreground)", fontSize: 10 }}
              />
              <YAxis
                tickLine={false}
                axisLine={false}
                width={50}
                tick={{ fill: "var(--muted-foreground)", fontSize: 11 }}
                tickFormatter={formatAxisMoney}
              />
              <ReferenceLine y={0} stroke="var(--border)" strokeWidth={1.2} />
              <Tooltip content={<BalanceTooltip />} cursor={{ fill: "var(--muted)", opacity: 0.22 }} />
              <Bar dataKey="balance" radius={[4, 4, 0, 0]} maxBarSize={28} isAnimationActive={false}>
                {items.map((entry) => (
                  <Cell
                    key={entry.name}
                    fill={entry.negative ? "var(--danger)" : "var(--success)"}
                    fillOpacity={0.85}
                  />
                ))}
              </Bar>
            </BarChart>
          </SafeChartBox>
        ) : (
          <div className="flex h-56 items-center justify-center text-xs text-muted-foreground">{emptyText}</div>
        )}
      </CardContent>
    </Card>
  )
})

function SubscriptionTooltip({
  active,
  payload,
  label,
}: {
  active?: boolean
  payload?: Array<{ payload?: SubscriptionDailyDatum }>
  label?: string
}) {
  const row = payload?.[0]?.payload
  if (!active || !row) return null
  return (
    <div className="min-w-44 rounded-[var(--ui-radius)] border border-border/90 bg-popover/98 px-3 py-2 text-xs shadow-[var(--ops-shadow-overlay)]">
      <p className="mb-1 border-b border-border/60 pb-1 font-medium text-foreground">{label}</p>
      <div className="space-y-1 font-mono tabular-nums">
        <div className="flex items-center justify-between gap-4">
          <span className="font-sans text-muted-foreground">付款收入</span>
          <span className="font-semibold text-brand">{money(row.revenue, { precise: true })}</span>
        </div>
        <div className="flex items-center justify-between gap-4">
          <span className="font-sans text-muted-foreground">套餐用量</span>
          <span className="font-semibold text-warning">{money(row.usageCost, { precise: true })}</span>
        </div>
        <div className="flex items-center justify-between gap-4 border-t border-border/50 pt-1">
          <span className="font-sans text-muted-foreground">订单 / 请求</span>
          <span className="text-foreground">{row.orders} 笔 / {row.requests} 次</span>
        </div>
      </div>
    </div>
  )
}

export const SubscriptionDailyChart = memo(function SubscriptionDailyChart({
  title,
  subtitle,
  badgeText,
  days,
}: {
  title: string
  subtitle: string
  badgeText?: string
  days: SubscriptionDailyDatum[]
}) {
  const gradId = useId().replace(/:/g, "")

  return (
    <Card className="ops-surface ops-card-motion gap-0 rounded-[var(--ui-panel-radius)] py-0">
      <CardHeader className="flex flex-row items-center justify-between gap-2 border-b border-border/70 px-4 py-3">
        <div className="min-w-0">
          <CardTitle className="text-sm font-semibold">{title}</CardTitle>
          <p className="mt-0.5 truncate text-xs text-muted-foreground">{subtitle}</p>
        </div>
        {badgeText ? (
          <Badge variant="outline" className="shrink-0 text-xs text-muted-foreground">
            {badgeText}
          </Badge>
        ) : null}
      </CardHeader>
      <CardContent className="px-4 py-3.5">
        <div className="mb-2 flex flex-wrap items-center gap-x-4 gap-y-1 text-[0.75rem] text-muted-foreground">
          <span className="inline-flex items-center gap-1.5">
            <span className="size-2 rounded-sm bg-brand/85" />在线付款收入
          </span>
          <span className="inline-flex items-center gap-1.5">
            <span className="h-0.5 w-3 rounded-full bg-warning" />套餐用量折算
          </span>
          <span className="inline-flex items-center gap-1.5">
            <span className="h-0.5 w-3 border-t border-dashed border-success" />请求次数
          </span>
        </div>
        <SafeChartBox heightClass="h-60">
          <ComposedChart data={days} margin={{ top: 8, right: 8, left: -4, bottom: 0 }}>
            <defs>
              <linearGradient id={`${gradId}-sub-rev`} x1="0" y1="0" x2="0" y2="1">
                <stop offset="0%" stopColor="var(--brand)" stopOpacity={0.9} />
                <stop offset="100%" stopColor="var(--brand)" stopOpacity={0.45} />
              </linearGradient>
              <linearGradient id={`${gradId}-sub-use`} x1="0" y1="0" x2="0" y2="1">
                <stop offset="0%" stopColor="var(--warning)" stopOpacity={0.22} />
                <stop offset="100%" stopColor="var(--warning)" stopOpacity={0.02} />
              </linearGradient>
            </defs>
            <CartesianGrid strokeDasharray="3 3" stroke="var(--border)" strokeOpacity={0.45} vertical={false} />
            <XAxis
              dataKey="date"
              tickLine={false}
              axisLine={false}
              tick={{ fill: "var(--muted-foreground)", fontSize: 11 }}
              dy={6}
            />
            <YAxis
              yAxisId="money"
              tickLine={false}
              axisLine={false}
              width={50}
              tick={{ fill: "var(--muted-foreground)", fontSize: 11 }}
              tickFormatter={formatAxisMoney}
            />
            <YAxis
              yAxisId="req"
              orientation="right"
              tickLine={false}
              axisLine={false}
              width={44}
              tick={{ fill: "var(--muted-foreground)", fontSize: 10 }}
            />
            <Tooltip content={<SubscriptionTooltip />} cursor={{ fill: "var(--muted)", opacity: 0.22 }} />
            <Bar
              yAxisId="money"
              dataKey="revenue"
              fill={`url(#${gradId}-sub-rev)`}
              radius={[4, 4, 0, 0]}
              maxBarSize={26}
              isAnimationActive={false}
            />
            <Area
              yAxisId="money"
              type="monotone"
              dataKey="usageCost"
              stroke="var(--warning)"
              strokeWidth={2}
              fill={`url(#${gradId}-sub-use)`}
              fillOpacity={1}
              isAnimationActive={false}
            />
            <Line
              yAxisId="req"
              type="monotone"
              dataKey="requests"
              stroke="var(--success)"
              strokeWidth={1.6}
              strokeDasharray="4 3"
              dot={false}
              isAnimationActive={false}
            />
          </ComposedChart>
        </SafeChartBox>
      </CardContent>
    </Card>
  )
})
