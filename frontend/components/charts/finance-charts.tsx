"use client"

import { memo, useId, useMemo, useState, type ReactElement } from "react"
import {
  Area,
  Bar,
  BarChart,
  CartesianGrid,
  Cell,
  ComposedChart,
  Line,
  ReferenceLine,
  ResponsiveContainer,
  Tooltip,
  XAxis,
  YAxis,
} from "recharts"
import { computeNiceAxisTicks } from "@ai-design-system/effects"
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
            <span className="size-1.5 rounded-[1px] bg-foreground/80" />客户收入
          </span>
          <span className="font-medium text-foreground">{money(pt.revenue, { precise: true })}</span>
        </div>
        <div className="flex items-center justify-between gap-4">
          <span className="inline-flex items-center gap-1.5 font-sans text-muted-foreground">
            <span className="size-1.5 rounded-[1px] bg-foreground/28" />总成本
          </span>
          <span className="font-medium text-foreground">{money(pt.cost, { precise: true })}</span>
        </div>
        {pt.channelCost != null || pt.externalCost != null ? (
          <p className="pl-3 text-[11px] text-muted-foreground">
            渠道 {money(pt.channelCost ?? 0)} / 外购 {money(pt.externalCost ?? 0)}
          </p>
        ) : null}
        <div className="flex items-center justify-between gap-4 border-t border-border/50 pt-1">
          <span className="inline-flex items-center gap-1.5 font-sans text-muted-foreground">
            <span className={cn("h-[1.5px] w-2.5", pt.profit < 0 ? "bg-danger" : "bg-foreground")} />净利润
          </span>
          <span className={cn("font-medium", pt.profit < 0 ? "text-danger" : "text-foreground")}>
            {money(pt.profit, { precise: true })}
          </span>
        </div>
        {pt.profitRatePct != null ? (
          <div className="flex items-center justify-between gap-4">
            <span className="font-sans text-muted-foreground">毛利率</span>
            <span className={cn("font-medium", pt.profitRatePct < 0 ? "text-danger" : "text-foreground")}>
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
    <Card className="flex h-full flex-col gap-0 rounded-[var(--ui-panel-radius)] border border-border/80 bg-card py-0 shadow-none">
      <CardHeader className="flex flex-row items-center justify-between gap-2 border-b border-border/65 px-4 py-3">
        <div className="flex min-w-0 items-baseline gap-2.5">
          <CardTitle className="shrink-0 text-[13px] font-medium tracking-[-0.01em] text-foreground">{title}</CardTitle>
          {subtitle ? <span className="hidden truncate text-[11px] text-muted-foreground sm:inline">{subtitle}</span> : null}
        </div>
        {badgeText ? (
          <span className="shrink-0 font-mono text-[11px] text-muted-foreground tabular-nums">
            {badgeText}
          </span>
        ) : null}
      </CardHeader>
      <CardContent className="flex flex-1 flex-col justify-between px-4 py-3.5">
        <div className="mb-2.5 flex flex-wrap items-center gap-x-4 gap-y-1 text-[11.5px] text-muted-foreground">
          <span className="inline-flex items-center gap-1.5">
            <span className="size-2 rounded-[1.5px] bg-foreground/78" />收入
          </span>
          <span className="inline-flex items-center gap-1.5">
            <span className="size-2 rounded-[1.5px] bg-foreground/22" />总成本
          </span>
          <span className="inline-flex items-center gap-1.5">
            <span className="h-[1.5px] w-3 bg-emerald-600 dark:bg-emerald-400" />净利润
          </span>
          <span className="inline-flex items-center gap-1.5">
            <span className="h-0 w-3 border-t border-dashed border-muted-foreground/65" />毛利率 (%)
          </span>
        </div>

        {chartData.length > 0 ? (
          <SafeChartBox heightClass="h-64">
            <ComposedChart data={chartData} margin={{ top: 8, right: 6, left: -4, bottom: 0 }} barGap={2}>
              <CartesianGrid strokeDasharray="2 3" stroke="var(--border)" strokeOpacity={0.65} vertical={false} />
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
              <ReferenceLine yAxisId="amount" y={0} stroke="var(--border)" strokeOpacity={0.9} />
              <Tooltip content={<DailyTrendTooltip />} cursor={{ fill: "var(--muted)", opacity: 0.35 }} />
              <Bar
                yAxisId="amount"
                dataKey="revenue"
                name="收入"
                fill="color-mix(in srgb, var(--foreground) 78%, transparent)"
                radius={[1.5, 1.5, 0, 0]}
                maxBarSize={14}
                isAnimationActive={false}
              />
              <Bar
                yAxisId="amount"
                dataKey="cost"
                name="总成本"
                fill="color-mix(in srgb, var(--foreground) 20%, transparent)"
                radius={[1.5, 1.5, 0, 0]}
                maxBarSize={14}
                isAnimationActive={false}
              />
              <Line
                yAxisId="amount"
                type="linear"
                dataKey="profit"
                name="净利润"
                stroke="#059669"
                strokeWidth={1.75}
                isAnimationActive={false}
                activeDot={{ r: 3.5, fill: "var(--card)", stroke: "#059669", strokeWidth: 1.75 }}
                dot={(props) => {
                  const { cx, cy, payload, index } = props
                  if (cx == null || cy == null) return <g key={index} />
                  const isNeg = (payload?.profit ?? 0) < 0
                  if (!payload?.mismatch && !isNeg) return <g key={`p-${index}`} />
                  return (
                    <circle
                      key={`p-${index}`}
                      cx={cx}
                      cy={cy}
                      r={3.2}
                      fill="var(--card)"
                      stroke="var(--danger)"
                      strokeWidth={1.75}
                    />
                  )
                }}
              />
              <Line
                yAxisId="rate"
                type="linear"
                dataKey="profitRatePct"
                name="毛利率"
                stroke="var(--muted-foreground)"
                strokeOpacity={0.45}
                strokeWidth={1.1}
                strokeDasharray="3 3"
                connectNulls
                dot={false}
                activeDot={{ r: 2.5, fill: "var(--card)", stroke: "var(--muted-foreground)", strokeWidth: 1.5 }}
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

const MONOCHROME_SLICE_FILLS = [
  "color-mix(in srgb, var(--foreground) 85%, transparent)",
  "color-mix(in srgb, var(--foreground) 38%, transparent)",
  "color-mix(in srgb, var(--foreground) 20%, transparent)",
  "color-mix(in srgb, var(--foreground) 11%, transparent)",
] as const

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
  const [hovered, setHovered] = useState<string | null>(null)
  const { total, rows } = useMemo(() => {
    const sum = slices.reduce((acc, s) => acc + Math.max(0, Number(s.value) || 0), 0)
    return {
      total: sum,
      rows: slices.map((slice, idx) => {
        const val = Math.max(0, Number(slice.value) || 0)
        const pct = sum > 0 ? (val / sum) * 100 : 0
        return {
          name: slice.name,
          value: val,
          pct,
          hint: slice.hint,
          fill: MONOCHROME_SLICE_FILLS[idx % MONOCHROME_SLICE_FILLS.length],
        }
      }),
    }
  }, [slices])

  return (
    <Card className="flex h-full flex-col gap-0 rounded-[var(--ui-panel-radius)] border border-border/80 bg-card py-0 shadow-none">
      <CardHeader className="flex flex-row items-center justify-between gap-2 border-b border-border/65 px-4 py-3">
        <CardTitle className="shrink-0 text-[13px] font-medium tracking-[-0.01em] text-foreground">{title}</CardTitle>
        <span className="truncate text-[11px] text-muted-foreground">{subtitle}</span>
      </CardHeader>
      <CardContent className="flex flex-1 flex-col justify-between gap-4 px-4 py-4">
        <div className="space-y-3">
          <div className="flex items-end justify-between gap-3">
            <div>
              <p className="text-[11.5px] text-muted-foreground">{centerLabel}</p>
              <p
                className={cn(
                  "mt-1 font-mono text-[1.65rem] font-medium leading-none tracking-[-0.03em] tabular-nums",
                  centerTone === "danger" ? "text-danger" : "text-foreground",
                )}
              >
                {centerValue}
              </p>
            </div>
            {total > 0 ? (
              <div className="text-right">
                <p className="text-[11px] text-muted-foreground">统计总额</p>
                <p className="mt-0.5 font-mono text-[13px] font-medium text-foreground tabular-nums">
                  {money(total, { precise: true })}
                </p>
              </div>
            ) : null}
          </div>

          {total > 0 ? (
            <div className="space-y-1.5" onPointerLeave={() => setHovered(null)}>
              <div
                className="flex h-2.5 w-full gap-[2px] overflow-hidden rounded-[2px] bg-muted/60"
                role="img"
                aria-label={`${title} 比例条`}
              >
                {rows
                  .filter((r) => r.value > 0)
                  .map((r) => (
                    <button
                      key={r.name}
                      type="button"
                      className="h-full min-w-[3px] border-0 p-0 transition-opacity duration-150"
                      style={{
                        width: `${r.pct}%`,
                        background: r.fill,
                        opacity: hovered && hovered !== r.name ? 0.3 : 1,
                      }}
                      title={`${r.name}：${money(r.value, { precise: true })}（${r.pct.toFixed(1)}%）`}
                      aria-label={`${r.name} ${r.pct.toFixed(1)}%`}
                      onPointerEnter={() => setHovered(r.name)}
                      onFocus={() => setHovered(r.name)}
                      onBlur={() => setHovered(null)}
                    />
                  ))}
              </div>
              <div className="flex items-center justify-between font-mono text-[10px] text-muted-foreground/70 tabular-nums" aria-hidden="true">
                <span>0%</span>
                <span>25%</span>
                <span>50%</span>
                <span>75%</span>
                <span>100%</span>
              </div>
            </div>
          ) : (
            <div className="flex h-10 items-center justify-center rounded-[var(--ui-radius)] border border-dashed border-border/75 text-xs text-muted-foreground">
              暂无构成
            </div>
          )}

          <ul className="divide-y divide-border/55 border-t border-border/60" onPointerLeave={() => setHovered(null)}>
            {rows.map((row) => (
              <li
                key={row.name}
                className="grid grid-cols-[8px_minmax(0,1fr)_auto_48px] items-center gap-2.5 py-2 text-[12.5px] transition-opacity duration-150"
                style={{ opacity: hovered && hovered !== row.name ? 0.38 : 1 }}
                onPointerEnter={() => setHovered(row.name)}
              >
                <span className="size-2 rounded-[1.5px]" style={{ background: row.fill }} aria-hidden="true" />
                <span className="truncate text-foreground">{row.name}</span>
                <span className="font-mono text-[12px] font-medium text-foreground tabular-nums">
                  {money(row.value, { precise: true })}
                </span>
                <span className="text-right font-mono text-[11.5px] text-muted-foreground tabular-nums">
                  {total > 0 ? `${row.pct.toFixed(1)}%` : "—"}
                </span>
              </li>
            ))}
          </ul>
        </div>

        {dotMatrix && dotMatrix.length > 0 ? (
          <div className="space-y-2 border-t border-border/60 pt-3">
            {dotMatrixLabel ? (
              <div className="flex items-center justify-between text-[11px] text-muted-foreground">
                <span>{dotMatrixLabel}</span>
              </div>
            ) : null}
            <div className="flex items-center gap-1" aria-hidden="true">
              {dotMatrix.map((tone, idx) => (
                <span
                  key={idx}
                  className={cn(
                    "h-1.5 flex-1 rounded-[1.5px]",
                    tone === "success"
                      ? "bg-emerald-500/75"
                      : tone === "warning"
                        ? "bg-amber-500/80"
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
          <span className="font-medium text-foreground">{money(row.primary, { precise: true })}</span>
        </div>
        <div className="flex items-center justify-between gap-4">
          <span className="font-sans text-muted-foreground">{secondaryLabel}</span>
          <span className="font-medium text-foreground">{money(row.secondary, { precise: true })}</span>
        </div>
        <div className="flex items-center justify-between gap-4 border-t border-border/50 pt-1">
          <span className="font-sans text-muted-foreground">{mode === "margin_rank" ? "渠道毛利" : "净差"}</span>
          <span className={cn("font-medium", row.margin < 0 ? "text-danger" : "text-foreground")}>
            {money(row.margin, { precise: true })}
          </span>
        </div>
        {row.profitRate != null ? (
          <div className="flex items-center justify-between gap-4">
            <span className="font-sans text-muted-foreground">毛利率</span>
            <span className={cn("font-medium", row.profitRate < 0 ? "text-danger" : "text-foreground")}>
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
  const [hoveredRow, setHoveredRow] = useState<string | null>(null)
  const items = useMemo(
    () =>
      data.slice(0, mode === "margin_rank" ? 10 : 8).map((item) => ({
        ...item,
        shortName: truncateLabel(item.name, mode === "margin_rank" ? 16 : 16),
      })),
    [data, mode],
  )

  const compareAxis = useMemo(() => {
    const peak = items.reduce((m, row) => Math.max(m, row.primary, row.secondary), 0)
    return computeNiceAxisTicks(peak > 0 ? peak : 1, 0, 4)
  }, [items])

  const compareTotals = useMemo(
    () =>
      items.reduce(
        (acc, row) => ({
          primary: acc.primary + row.primary,
          secondary: acc.secondary + row.secondary,
          margin: acc.margin + row.margin,
        }),
        { primary: 0, secondary: 0, margin: 0 },
      ),
    [items],
  )

  return (
    <Card className="flex h-full flex-col gap-0 rounded-[var(--ui-panel-radius)] border border-border/80 bg-card py-0 shadow-none">
      <CardHeader className="flex flex-row items-center justify-between gap-2 border-b border-border/65 px-4 py-3">
        <div className="flex min-w-0 items-baseline gap-2.5">
          <CardTitle className="shrink-0 text-[13px] font-medium tracking-[-0.01em] text-foreground">{title}</CardTitle>
          <span className="hidden truncate text-[11px] text-muted-foreground sm:inline">{subtitle}</span>
        </div>
        <div className="flex shrink-0 items-center gap-2">
          {headerExtra}
          {badgeText ? (
            <span className="font-mono text-[11px] text-muted-foreground tabular-nums">{badgeText}</span>
          ) : null}
        </div>
      </CardHeader>
      <CardContent className="flex flex-1 flex-col justify-between px-4 py-3.5">
        {mode === "margin_rank" ? (
          <div className="mb-2 flex flex-wrap items-center gap-x-4 gap-y-1 text-[11.5px] text-muted-foreground">
            <span className="inline-flex items-center gap-1.5">
              <span className="size-2 rounded-[1.5px] bg-foreground/82" />正毛利渠道
            </span>
            <span className="inline-flex items-center gap-1.5">
              <span className="size-2 rounded-[1.5px] bg-danger/85" />亏损 / 倒挂渠道
            </span>
          </div>
        ) : null}

        {items.length > 0 ? (
          mode === "income_vs_cost" ? (
            <div className="flex flex-1 flex-col justify-between gap-3" onPointerLeave={() => setHoveredRow(null)}>
              <div className="space-y-3">
                <div className="flex flex-wrap items-center justify-between gap-2 text-[11.5px] text-muted-foreground">
                  <div className="flex flex-wrap items-center gap-x-4 gap-y-1">
                    <span className="inline-flex items-center gap-1.5">
                      <span className="h-2 w-2.5 rounded-[1.5px] bg-foreground/85" />
                      {primaryLabel}
                    </span>
                    <span className="inline-flex items-center gap-1.5">
                      <span className="h-1.5 w-2.5 rounded-[1.5px] bg-foreground/24" />
                      {secondaryLabel}
                    </span>
                    <span className="inline-flex items-center gap-1.5">
                      <span className="h-1.5 w-2.5 rounded-[1.5px] bg-danger/85" />
                      成本倒挂
                    </span>
                  </div>
                  <span className="font-mono text-[10.5px] text-muted-foreground/80 tabular-nums">
                    刻度上限 {formatAxisMoney(compareAxis.max)}
                  </span>
                </div>

                <div>
                  {/* 共享横向金额标尺 */}
                  <div className="grid grid-cols-[minmax(96px,136px)_minmax(0,1fr)_auto] items-end gap-3 border-b border-border/70 pb-1.5 text-[10.5px] text-muted-foreground">
                    <span>渠道</span>
                    <div className="relative h-3.5 font-mono tabular-nums">
                      {compareAxis.ticks.map((tick, idx) => {
                        const pct = compareAxis.max > 0 ? (tick / compareAxis.max) * 100 : 0
                        const align =
                          idx === 0
                            ? "translate-x-0"
                            : idx === compareAxis.ticks.length - 1
                              ? "-translate-x-full"
                              : "-translate-x-1/2"
                        return (
                          <span
                            key={tick}
                            className={cn("absolute top-0 whitespace-nowrap text-muted-foreground/80", align)}
                            style={{ left: `${pct}%` }}
                          >
                            {formatAxisMoney(tick)}
                          </span>
                        )
                      })}
                    </div>
                    <span className="min-w-[120px] text-right">扣费 / 扣款 / 净差</span>
                  </div>

                  {/* 渠道精密对照行 + 贯穿整表的连续竖向发丝标尺线 */}
                  <div className="relative">
                    <div className="pointer-events-none absolute inset-0 grid grid-cols-[minmax(96px,136px)_minmax(0,1fr)_auto] gap-3" aria-hidden="true">
                      <span />
                      <div className="relative">
                        {compareAxis.ticks.map((tick, idx) => {
                          const pct = compareAxis.max > 0 ? (tick / compareAxis.max) * 100 : 0
                          return (
                            <span
                              key={tick}
                              className={cn(
                                "absolute inset-y-0 w-px",
                                idx === 0 ? "bg-border/75" : "bg-border/60",
                              )}
                              style={{ left: `${pct}%` }}
                            />
                          )
                        })}
                      </div>
                      <span className="min-w-[120px]" />
                    </div>

                    <div className="relative divide-y divide-border/50">
                      {items.map((item) => {
                        const pPct = compareAxis.max > 0 ? Math.min(100, (item.primary / compareAxis.max) * 100) : 0
                        const sPct = compareAxis.max > 0 ? Math.min(100, (item.secondary / compareAxis.max) * 100) : 0
                        const inverted = item.secondary > item.primary + 0.0001
                        const isDim = hoveredRow !== null && hoveredRow !== item.name
                        return (
                          <div
                            key={item.name}
                            className={cn(
                              "grid grid-cols-[minmax(96px,136px)_minmax(0,1fr)_auto] items-center gap-3 py-2.5 transition-opacity duration-150",
                              isDim && "opacity-45",
                            )}
                            onPointerEnter={() => setHoveredRow(item.name)}
                          >
                            <div className="min-w-0">
                              <p className="truncate text-[12.5px] font-medium text-foreground" title={item.name}>
                                {item.shortName}
                              </p>
                              <p className={cn("mt-0.5 font-mono text-[10.5px] tabular-nums", inverted ? "text-danger" : "text-muted-foreground")}>
                                {inverted
                                  ? "倒挂"
                                  : item.profitRate != null
                                    ? `毛利 ${(item.profitRate * 100).toFixed(1)}%`
                                    : "实时对照"}
                              </p>
                            </div>

                            <div className="flex flex-col justify-center gap-[5px] py-0.5">
                              <div
                                className="h-[7px] w-full overflow-hidden rounded-[1.5px] bg-muted/40"
                                title={`${item.name} ${primaryLabel}：${money(item.primary, { precise: true })}`}
                              >
                                <span
                                  className={cn("block h-full rounded-[1.5px] bg-foreground/85", item.primary > 0 && "min-w-[6px]")}
                                  style={{ width: `${pPct}%` }}
                                />
                              </div>
                              <div
                                className="h-[5px] w-full overflow-hidden rounded-[1.5px] bg-muted/30"
                                title={`${item.name} ${secondaryLabel}：${money(item.secondary, { precise: true })}`}
                              >
                                <span
                                  className={cn(
                                    "block h-full rounded-[1.5px]",
                                    item.secondary > 0 && "min-w-[6px]",
                                    inverted ? "bg-danger/85" : "bg-foreground/25",
                                  )}
                                  style={{ width: `${sPct}%` }}
                                />
                              </div>
                            </div>

                            <div className="min-w-[120px] text-right font-mono tabular-nums">
                              <p className="text-[12px] font-medium text-foreground">
                                {money(item.primary)}
                                <span className="mx-1 text-muted-foreground/50">/</span>
                                <span className="text-muted-foreground">{money(item.secondary)}</span>
                              </p>
                              <p className={cn("mt-0.5 text-[11px] font-medium", item.margin < 0 ? "text-danger" : "text-muted-foreground")}>
                                {item.margin > 0 ? "+" : ""}
                                {money(item.margin)}
                              </p>
                            </div>
                          </div>
                        )
                      })}
                    </div>
                  </div>
                </div>
              </div>

              {/* 底部合计脚栏：与右侧卡片底部健康条自然对齐，消除底部空洞 */}
              <div className="flex items-center justify-between border-t border-border/60 pt-2.5 text-[11px] text-muted-foreground">
                <span>展示渠道合计（{items.length} 个）</span>
                <span className="font-mono tabular-nums">
                  <span className="text-foreground">{money(compareTotals.primary)}</span>
                  <span className="mx-1.5 text-muted-foreground/50">/</span>
                  <span>{money(compareTotals.secondary)}</span>
                  <span className="mx-1.5 text-muted-foreground/50">/</span>
                  <span className={cn("font-medium", compareTotals.margin < 0 ? "text-danger" : "text-foreground")}>
                    {compareTotals.margin > 0 ? "+" : ""}
                    {money(compareTotals.margin)}
                  </span>
                </span>
              </div>
            </div>
          ) : (
            <SafeChartBox heightClass={items.length > 6 ? "h-72" : "h-56"}>
              <BarChart data={items} layout="vertical" margin={{ top: 4, right: 16, left: 6, bottom: 0 }}>
                <CartesianGrid strokeDasharray="2 3" stroke="var(--border)" strokeOpacity={0.55} horizontal={false} />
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
                  cursor={{ fill: "var(--muted)", opacity: 0.25 }}
                />
                <Bar dataKey="margin" radius={[0, 1.5, 1.5, 0]} maxBarSize={14} isAnimationActive={false}>
                  {items.map((entry) => (
                    <Cell
                      key={entry.name}
                      fill={entry.margin < 0 ? "var(--danger)" : "var(--foreground)"}
                      fillOpacity={entry.margin < 0 ? 0.85 : 0.88}
                    />
                  ))}
                </Bar>
              </BarChart>
            </SafeChartBox>
          )
        ) : (
          <div className="flex h-48 items-center justify-center text-xs text-muted-foreground">{emptyText}</div>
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
              <linearGradient id={`${gradId}-sub-use`} x1="0" y1="0" x2="0" y2="1">
                <stop offset="0%" stopColor="var(--warning)" stopOpacity={0.14} />
                <stop offset="100%" stopColor="var(--warning)" stopOpacity={0} />
              </linearGradient>
            </defs>
            <CartesianGrid strokeDasharray="2 3" stroke="var(--border)" strokeOpacity={0.5} vertical={false} />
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
              fill="var(--ui-text, var(--brand))"
              radius={[2, 2, 0, 0]}
              maxBarSize={22}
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
