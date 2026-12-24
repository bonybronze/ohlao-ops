"use client"

import { memo, useMemo, useState, type ReactNode } from "react"
import type { DumbbellItemInput } from "@ai-design-system/effects"
import {
  UiCraftCard,
  UiTactileDumbbell as CoreUiTactileDumbbell,
} from "@ai-design-system/react/core"
import {
  UiKineticRing,
  UiLiveSpreadChart,
  UiTactileDumbbell,
  type DumbbellRowDatum,
  type LiveSpreadPoint,
} from "@/components/charts/kinetic"
import { money } from "@/lib/format"
import { setChartHighlight, useChartHighlight } from "@/lib/chart-highlight"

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
  /**
   * 成本待核定（如 cost_coverage_incomplete / cost_disputed / profit_comparable=false，
   * issue #46）：仍展示已采集的 primary/secondary，但不判盈亏——状态显示
   * unverifiedLabel、尾段不标红/绿、净差不展示、合计净差不计入。
   */
  unverified?: boolean
  unverifiedLabel?: string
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
      primaryColor="var(--brand)"
      secondaryColor="var(--muted-foreground)"
      emptyText={emptyText}
      heightClass="h-[172px]"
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
 * 渠道收支对照：紧凑子弹排行条（不用哑铃，渠道多不拉长）。
 * 条=客户扣费，刻度=渠道扣款，尾段=毛利（绿）/倒挂（红）；Top 6 + 展开。
 */
export const ChannelCompareBarChart = memo(function ChannelCompareBarChart({
  title, subtitle, badgeText, headerExtra, data, mode,
  primaryLabel = "客户扣费", secondaryLabel = "渠道扣款",
  emptyText = "当前范围暂无渠道对比数据。",
}: {
  title: string; subtitle: string; badgeText?: string; headerExtra?: ReactNode
  data: ChannelCompareDatum[]; mode: "income_vs_cost" | "margin_rank"
  primaryLabel?: string; secondaryLabel?: string; emptyText?: string
}) {
  const [expanded, setExpanded] = useState(false)
  const [active, setActive] = useState<number | null>(null)
  const highlighted = useChartHighlight()
  const limit = 6
  const visible = expanded ? data : data.slice(0, limit)
  const max = Math.max(1, ...data.map((d) => Math.max(d.primary, d.secondary)))
  const totals = data.reduce((a, d) => ({ p: a.p + d.primary, s: a.s + d.secondary }), { p: 0, s: 0 })
  // 合计净差只判已核定渠道；待核定渠道的已采集金额仍计入 p/s 合计（issue #46）
  const verified = data.filter((d) => !d.unverified)
  const unverifiedCount = data.length - verified.length
  const verifiedNet = verified.reduce((sum, d) => sum + d.primary - d.secondary, 0)
  return (
    <UiCraftCard surface="porcelain" feel="fluid" className="text-card-foreground" innerClassName="flex flex-col">
      <div className="flex h-11 shrink-0 flex-nowrap items-center justify-between gap-2 overflow-hidden border-b border-border/65 px-4">
        <div className="flex min-w-0 flex-1 items-baseline gap-2.5">
          <h3 className="shrink-0 text-[13px] font-medium tracking-[-0.01em] text-foreground">{title}</h3>
          <span className="hidden truncate ops-text-2xs text-muted-foreground sm:inline">{subtitle}</span>
        </div>
        {headerExtra}
        {badgeText ? <span className="shrink-0 font-mono ops-text-2xs text-muted-foreground tabular-nums">{badgeText}</span> : null}
      </div>
      <div className="px-4 py-3">
        <div className="mb-2 flex flex-wrap items-center gap-x-4 gap-y-1 ops-text-2xs text-muted-foreground">
          <span className="inline-flex items-center gap-1.5"><span className="h-2 w-4 rounded-full bg-[var(--brand)]" />{primaryLabel}</span>
          <span className="inline-flex items-center gap-1.5"><span className="h-3 w-0.5 bg-foreground/70" />{secondaryLabel}刻度</span>
          {verified.length > 0 ? (
            <>
              <span className="inline-flex items-center gap-1.5"><span className="h-2 w-4 rounded-full bg-[var(--success)]" />正向毛利</span>
              <span className="inline-flex items-center gap-1.5"><span className="h-2 w-4 rounded-full bg-[var(--danger)]" />{mode === "margin_rank" ? "亏损倒挂" : "成本倒挂"}</span>
            </>
          ) : null}
          {unverifiedCount > 0 ? (
            <span className="inline-flex items-center gap-1.5"><span className="h-2 w-4 rounded-full bg-[var(--warning)]/60" />待核定（不判盈亏）</span>
          ) : null}
          <span className="ml-auto font-mono tabular-nums">刻度上限 {formatAxisMoney(max)}</span>
        </div>
        {visible.length === 0 ? (
          <div className="flex h-32 items-center justify-center text-xs text-muted-foreground">{emptyText}</div>
        ) : (
          <ul className="divide-y divide-border/45">
            {visible.map((d, i) => {
              const unverified = Boolean(d.unverified)
              const inverted = !unverified && d.secondary > d.primary + 0.000001
              const barW = Math.max(1.5, (d.primary / max) * 100)
              const tickL = Math.min(100, (d.secondary / max) * 100)
              const marginL = Math.min(barW, tickL)
              const marginW = Math.abs(barW - tickL)
              return (
                <li key={`${d.name}-${i}`} style={{ opacity: highlighted && highlighted !== d.name ? 0.38 : 1 }} className="transition-opacity">
                  <button type="button" onClick={() => setActive(active === i ? null : i)}
                    onPointerEnter={() => setChartHighlight(d.name)}
                    onPointerLeave={() => setChartHighlight(null)}
                    onFocus={() => setChartHighlight(d.name)}
                    onBlur={() => setChartHighlight(null)}
                    className="grid w-full grid-cols-[minmax(96px,150px)_1fr_auto] items-center gap-3 py-2 text-left">
                    <span className="min-w-0">
                      <span className="block truncate text-xs font-medium text-foreground">{d.name}</span>
                      <span className={`block ops-text-2xs ${inverted ? "text-danger" : unverified ? "text-warning" : "text-muted-foreground"}`}>
                        {unverified
                          ? (d.unverifiedLabel ?? "待核定")
                          : d.profitRate == null
                            ? (inverted ? "成本倒挂" : "毛利待核")
                            : `毛利 ${(d.profitRate * 100).toFixed(1)}%`}
                      </span>
                    </span>
                    <span className="relative block h-2.5 rounded-full bg-muted/60">
                      <span className="absolute inset-y-0 left-0 rounded-full bg-[var(--brand)]/85 transition-[width] duration-700" style={{ width: `${barW}%` }} />
                      {marginW > 0.4 ? <span className={`absolute inset-y-0 rounded-full ${unverified ? "bg-[var(--warning)]/60" : inverted ? "bg-[var(--danger)]" : "bg-[var(--success)]"}`} style={{ left: `${marginL}%`, width: `${marginW}%` }} /> : null}
                      <span className="absolute -inset-y-0.5 w-0.5 rounded bg-foreground/75" style={{ left: `calc(${tickL}% - 1px)` }} />
                    </span>
                    <span className="text-right font-mono text-xs tabular-nums">
                      <span className="block text-foreground">{money(d.primary)}</span>
                      {unverified ? (
                        <span className="block ops-text-2xs text-warning">{secondaryLabel} {money(d.secondary)} · 待核</span>
                      ) : (
                        <span className={`block ops-text-2xs ${d.margin < 0 ? "text-danger" : "text-success"}`}>{d.margin >= 0 ? "+" : ""}{money(d.margin)}</span>
                      )}
                    </span>
                  </button>
                  {active === i && (d.detailNote || d.action) ? (
                    <div className="flex items-center gap-2 pb-2 pl-1 ops-text-2xs text-muted-foreground">
                      <span className="min-w-0 flex-1 truncate">{d.detailNote}{d.detailMeta ? ` · ${d.detailMeta}` : ""}</span>{d.action}
                    </div>
                  ) : null}
                </li>
              )
            })}
          </ul>
        )}
        <div className="mt-2 flex items-center justify-between border-t border-border/55 pt-2 ops-text-2xs text-muted-foreground">
          <span>
            合计（{data.length} 个）{" "}
            <span className="font-mono tabular-nums text-foreground">
              {money(totals.p)} / {money(totals.s)} /{" "}
              {verified.length > 0 ? `${verifiedNet >= 0 ? "+" : ""}${money(verifiedNet)}` : "净差待核定"}
            </span>
            {unverifiedCount > 0 ? (
              <span className="text-warning">（待核定 {unverifiedCount} 个未计入净差）</span>
            ) : null}
          </span>
          {data.length > limit ? (
            <button type="button" onClick={() => setExpanded(!expanded)} className="font-medium text-foreground">
              {expanded ? "收起" : `展开全部 ${data.length} 个`}
            </button>
          ) : null}
        </div>
      </div>
    </UiCraftCard>
  )
})

/**
 * 渠道期末余额与风险分布：
 * 基于 OHLao Craft UI UiTactileDumbbell(feel="fluid") 呈现正余额余粮 vs 负余额缺口跨度，
 * 包裹于 UiCraftCard(surface="porcelain", feel="fluid") 瓷釉卡内。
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
  const dumbbellItems = useMemo<DumbbellItemInput[]>(
    () =>
      data.slice(0, 10).map((item, idx) => {
        const isDeficit = item.balance < 0
        const positiveVal = item.balance > 0 ? item.balance : 0
        const deficitVal = isDeficit ? Math.abs(item.balance) : 0
        const sublabel = item.negative
          ? "负余额风险"
          : isDeficit
            ? "微额负尾差"
            : "结余为正"
        return {
          id: `${item.name}-${idx}`,
          label: truncateLabel(item.name, 14),
          sublabel,
          detail: `${item.name} · 区间充值 ${money(item.recharge, { precise: true })} / 区间消耗 ${money(item.consumption, { precise: true })}`,
          meta: `阶段余额 ${money(item.balance, { precise: true })}`,
          actual: positiveVal,
          baseline: deficitVal,
        }
      }),
    [data],
  )

  return (
    <UiCraftCard
      surface="porcelain"
      feel="fluid"
      className="h-full text-card-foreground"
      innerClassName="flex min-h-0 flex-col"
    >
      <div className="flex h-11 shrink-0 flex-nowrap items-center justify-between gap-2 overflow-hidden border-b border-border/65 px-4">
        <div className="flex min-w-0 flex-1 items-baseline gap-2.5">
          <h3 className="shrink-0 text-[13px] font-medium tracking-[-0.01em] text-foreground">{title}</h3>
          <span className="hidden truncate ops-text-2xs text-muted-foreground sm:inline">{subtitle}</span>
        </div>
        {badgeText ? (
          <span className="shrink-0 font-mono ops-text-2xs text-muted-foreground tabular-nums">{badgeText}</span>
        ) : null}
      </div>

      <div className="flex flex-1 flex-col justify-between px-4 py-3.5">
        {dumbbellItems.length > 0 ? (
          <CoreUiTactileDumbbell
            items={dumbbellItems}
            actualLabel="结余为正"
            baselineLabel="负余额缺口"
            inversionLabel="负余额风险"
            columnLabel="渠道"
            rightColumnLabel="余粮 / 缺口 · 净额"
            formatValue={(v) => money(v)}
            formatAxis={formatAxisMoney}
            showTotals
            feel="fluid"
            emptyText={emptyText}
          />
        ) : (
          <div className="flex h-56 items-center justify-center text-xs text-muted-foreground">{emptyText}</div>
        )}
      </div>
    </UiCraftCard>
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
      primaryColor="var(--brand)"
      secondaryColor="var(--warning)"
      emptyText="当前范围暂无套餐日度趋势。"
      heightClass="h-[168px]"
    />
  )
})
