"use client"

import { memo, useMemo, type ReactElement, type ReactNode } from "react"
import {
  Bar,
  BarChart,
  CartesianGrid,
  Cell,
  ReferenceLine,
  ResponsiveContainer,
  Tooltip,
  XAxis,
  YAxis,
} from "recharts"
import {
  KineticCard,
  UiKineticRing,
  UiLiveSpreadChart,
  UiTactileDumbbell,
  type DumbbellRowDatum,
  type LiveSpreadPoint,
} from "@/components/charts/kinetic"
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
  detailNote?: string
  detailMeta?: string
  action?: ReactNode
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

function truncateLabel(text: string, max = 14) {
  if (!text) return "-"
  return text.length > max ? `${text.slice(0, max - 1)}…` : text
}

function SafeChartBox({
  heightClass = "h-56",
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

/**
 * 每日收入、成本与利润趋势：
 * 同量纲（USD）双线耦合对比 -> 采用平滑单调贝塞尔差值带 + 磁吸滑标 + 顶栏滚动数字。
 */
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
  const spreadPoints = useMemo<LiveSpreadPoint[]>(
    () =>
      points.map((pt) => {
        const hasBreakdown = pt.channelCost != null || pt.externalCost != null
        return {
          label: pt.date,
          primary: pt.revenue,
          secondary: pt.cost,
          spread: pt.profit,
          marginRate: pt.profitRate ?? (pt.revenue > 0 ? pt.profit / pt.revenue : null),
          alert: Boolean(pt.mismatch),
          hint: hasBreakdown
            ? `渠道 ${money(pt.channelCost ?? 0)} / 外购 ${money(pt.externalCost ?? 0)}`
            : undefined,
        }
      }),
    [points],
  )

  return (
    <UiLiveSpreadChart
      title={title}
      subtitle={subtitle}
      badgeText={badgeText}
      points={spreadPoints}
      mode="spread"
      primaryLabel="客户收入"
      secondaryLabel="总成本"
      spreadLabel="净利润"
      primaryColor="var(--foreground)"
      secondaryColor="var(--muted-foreground)"
      emptyText={emptyText}
      heightClass="h-[228px]"
    />
  )
})

/**
 * 账期收支与成本结构：
 * 3~5 类资金去向部分-整体拆解 -> 采用纤细弹性发光弧环 + 中心滚动读数 + 底部对账健康微条。
 */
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
  return (
    <UiKineticRing
      title={title}
      subtitle={subtitle}
      centerLabel={centerLabel}
      centerValue={centerValue}
      centerTone={centerTone}
      slices={slices}
      dotMatrix={dotMatrix}
      dotMatrixLabel={dotMatrixLabel}
      totalLabel="统计总额"
    />
  )
})

/**
 * 渠道收支对照 & 累计毛利分布：
 * 同一金额标尺上的两点跨度 + 盈亏/倒挂方向 -> 采用弹性哑铃向量 + 点击锁行归因。
 */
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
  headerExtra?: ReactNode
  data: ChannelCompareDatum[]
  mode: "income_vs_cost" | "margin_rank"
  primaryLabel?: string
  secondaryLabel?: string
  emptyText?: string
}) {
  const rows = useMemo<DumbbellRowDatum[]>(
    () =>
      data.slice(0, mode === "margin_rank" ? 10 : 8).map((item, idx) => ({
        id: `${item.name}-${idx}`,
        name: item.name,
        shortName: truncateLabel(item.name, 16),
        primary: item.primary,
        secondary: item.secondary,
        margin: item.margin,
        profitRate: item.profitRate,
        detailNote: item.detailNote,
        detailMeta: item.detailMeta,
        action: item.action,
      })),
    [data, mode],
  )

  return (
    <UiTactileDumbbell
      title={title}
      subtitle={subtitle}
      badgeText={badgeText}
      headerExtra={headerExtra}
      rows={rows}
      primaryLabel={primaryLabel}
      secondaryLabel={secondaryLabel}
      invertedLabel={mode === "margin_rank" ? "亏损倒挂" : "成本倒挂"}
      emptyText={emptyText}
      showFooterTotals
      showDetailDrawer
    />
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
          <span className={cn("font-semibold", row.negative ? "text-danger" : "text-emerald-600 dark:text-emerald-400")}>
            {money(row.balance, { precise: true })}
          </span>
        </div>
        <div className="flex items-center justify-between gap-4">
          <span className="font-sans text-muted-foreground">区间充值</span>
          <span className="text-foreground">{money(row.recharge, { precise: true })}</span>
        </div>
        <div className="flex items-center justify-between gap-4">
          <span className="font-sans text-muted-foreground">区间消耗</span>
          <span className="text-muted-foreground">{money(row.consumption, { precise: true })}</span>
        </div>
      </div>
    </div>
  )
}

/**
 * 渠道期末余额与风险分布：
 * 带正负号的单值（可用余粮 vs 负余额欠费）-> 克制保留零轴发散柱，不做强行变型。
 */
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
    <KineticCard className="h-full">
      <div className="flex items-center justify-between gap-2 border-b border-border/65 px-4 py-3">
        <div className="flex min-w-0 items-baseline gap-2.5">
          <h3 className="shrink-0 text-[13px] font-medium tracking-[-0.01em] text-foreground">{title}</h3>
          <span className="hidden truncate text-[11px] text-muted-foreground sm:inline">{subtitle}</span>
        </div>
        {badgeText ? (
          <span className="shrink-0 font-mono text-[11px] text-muted-foreground tabular-nums">{badgeText}</span>
        ) : null}
      </div>

      <div className="flex flex-1 flex-col justify-between px-4 py-3.5">
        <div className="mb-2 flex flex-wrap items-center gap-x-4 gap-y-1 text-[11px] text-muted-foreground">
          <span className="inline-flex items-center gap-1.5">
            <span className="size-2 rounded-[2px] bg-foreground/80" />结余为正
          </span>
          <span className="inline-flex items-center gap-1.5">
            <span className="size-2 rounded-[2px] bg-danger/85" />负余额风险
          </span>
        </div>

        {items.length > 0 ? (
          <SafeChartBox heightClass="h-56">
            <BarChart data={items} margin={{ top: 6, right: 8, left: -4, bottom: 0 }}>
              <CartesianGrid strokeDasharray="2 4" stroke="var(--border)" strokeOpacity={0.5} vertical={false} />
              <XAxis
                dataKey="shortName"
                tickLine={false}
                axisLine={false}
                interval={0}
                tick={{ fill: "var(--muted-foreground)", fontSize: 10.5 }}
              />
              <YAxis
                tickLine={false}
                axisLine={false}
                width={50}
                tick={{ fill: "var(--muted-foreground)", fontSize: 11 }}
                tickFormatter={formatAxisMoney}
              />
              <ReferenceLine y={0} stroke="var(--foreground)" strokeOpacity={0.42} strokeWidth={1.1} />
              <Tooltip content={<BalanceTooltip />} cursor={{ fill: "var(--muted)", opacity: 0.28 }} />
              <Bar dataKey="balance" radius={[2.5, 2.5, 0, 0]} maxBarSize={24} isAnimationActive={false}>
                {items.map((entry) => (
                  <Cell
                    key={entry.name}
                    fill={entry.negative ? "var(--danger)" : "var(--foreground)"}
                    fillOpacity={entry.negative ? 0.85 : 0.82}
                  />
                ))}
              </Bar>
            </BarChart>
          </SafeChartBox>
        ) : (
          <div className="flex h-56 items-center justify-center text-xs text-muted-foreground">{emptyText}</div>
        )}
      </div>
    </KineticCard>
  )
})

/**
 * 套餐每日付款收入与用量消耗趋势：
 * 同单位（USD）付款实收 vs 用量折算 -> 采用平滑差值带直观展示套餐盈余与亏穿日。
 */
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
  const spreadPoints = useMemo<LiveSpreadPoint[]>(
    () =>
      days.map((day) => ({
        label: day.date,
        primary: day.revenue,
        secondary: day.usageCost,
        spread: day.revenue - day.usageCost,
        hint: `${day.orders} 笔订单 · ${day.requests.toLocaleString()} 次请求`,
      })),
    [days],
  )

  return (
    <UiLiveSpreadChart
      title={title}
      subtitle={subtitle}
      badgeText={badgeText}
      points={spreadPoints}
      mode="spread"
      primaryLabel="在线付款收入"
      secondaryLabel="套餐用量折算"
      spreadLabel="套餐盈余"
      primaryColor="var(--foreground)"
      secondaryColor="var(--warning)"
      emptyText="当前范围暂无套餐日度趋势。"
      heightClass="h-[224px]"
    />
  )
})
