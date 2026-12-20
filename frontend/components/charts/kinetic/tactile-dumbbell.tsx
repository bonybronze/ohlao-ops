"use client"

import { memo, useMemo, useState, type KeyboardEvent, type ReactNode } from "react"
import { computeNiceAxisTicks } from "@ai-design-system/effects"
import { money } from "@/lib/format"
import { cn } from "@/lib/utils"
import { formatKineticAxisMoney, KineticCard } from "./kinetic-primitives"

export interface DumbbellRowDatum {
  id: string
  name: string
  shortName?: string
  /** 实心圆点（如客户扣费 / 区间充值 / P90 长尾） */
  primary: number
  /** 空心圆点（如渠道扣款 / 区间消耗 / P50 中位） */
  secondary: number
  /** 净差（默认 primary - secondary） */
  margin?: number
  /** 可选毛利率（0..1） */
  profitRate?: number | null
  /** 副标（若省略则按倒挂/毛利率自动生成） */
  subLabel?: string
  /** 点击锁行后在底部归因条展示的详情 */
  detailNote?: string
  /** 底部归因条右侧补充信息（如请求数/状态） */
  detailMeta?: string
  /** 是否视为倒挂/异常态 */
  inverted?: boolean
  /** 行尾附加动作（例如重新采集按钮） */
  action?: ReactNode
}

export interface UiTactileDumbbellProps {
  title: string
  subtitle?: string
  badgeText?: string
  headerExtra?: ReactNode
  rows: ReadonlyArray<DumbbellRowDatum>
  primaryLabel?: string
  secondaryLabel?: string
  invertedLabel?: string
  emptyText?: string
  /** 数值格式化函数，默认 USD money */
  formatValue?: (v: number) => string
  formatAxisTick?: (v: number) => string
  showFooterTotals?: boolean
  showDetailDrawer?: boolean
  className?: string
}

export const UiTactileDumbbell = memo(function UiTactileDumbbell({
  title,
  subtitle,
  badgeText,
  headerExtra,
  rows,
  primaryLabel = "客户扣费",
  secondaryLabel = "渠道扣款",
  invertedLabel = "倒挂",
  emptyText = "当前范围暂无渠道对比数据。",
  formatValue = (v) => money(v),
  formatAxisTick = formatKineticAxisMoney,
  showFooterTotals = true,
  showDetailDrawer = true,
  className,
}: UiTactileDumbbellProps) {
  const [hoveredId, setHoveredId] = useState<string | null>(null)
  const [pinnedId, setPinnedId] = useState<string | null>(null)

  const normalizedRows = useMemo(
    () =>
      rows.map((row) => {
        const margin = row.margin ?? row.primary - row.secondary
        const inverted = row.inverted ?? row.secondary > row.primary + 0.0001
        return { ...row, margin, inverted }
      }),
    [rows],
  )

  const axis = useMemo(() => {
    const peak = normalizedRows.reduce((m, r) => Math.max(m, r.primary, r.secondary), 0)
    return computeNiceAxisTicks(peak > 0 ? peak : 1, 0, 4)
  }, [normalizedRows])

  const totals = useMemo(
    () =>
      normalizedRows.reduce(
        (acc, r) => ({
          primary: acc.primary + r.primary,
          secondary: acc.secondary + r.secondary,
          margin: acc.margin + r.margin,
        }),
        { primary: 0, secondary: 0, margin: 0 },
      ),
    [normalizedRows],
  )

  const activeRow = useMemo(() => {
    if (normalizedRows.length === 0) return null
    if (hoveredId) {
      return normalizedRows.find((r) => r.id === hoveredId) ?? null
    }
    if (pinnedId) {
      return normalizedRows.find((r) => r.id === pinnedId) ?? null
    }
    return null
  }, [hoveredId, normalizedRows, pinnedId])

  function handleRowKeyDown(event: KeyboardEvent<HTMLDivElement>, idx: number) {
    if (event.key === "Enter" || event.key === " ") {
      event.preventDefault()
      const row = normalizedRows[idx]
      if (row) setPinnedId((cur) => (cur === row.id ? null : row.id))
      return
    }
    if (event.key === "ArrowDown" || event.key === "ArrowUp") {
      event.preventDefault()
      const nextIdx =
        event.key === "ArrowDown"
          ? (idx + 1) % normalizedRows.length
          : (idx - 1 + normalizedRows.length) % normalizedRows.length
      const nextRow = normalizedRows[nextIdx]
      if (nextRow) setPinnedId(nextRow.id)
      const list = event.currentTarget.parentElement
      const nextEl = list?.querySelector<HTMLElement>(`[data-db-idx="${nextIdx}"]`)
      nextEl?.focus()
    }
  }

  return (
    <KineticCard className={cn("h-full", className)}>
      <div className="flex h-11 shrink-0 flex-nowrap items-center justify-between gap-2 overflow-hidden border-b border-border/65 px-4">
        <div className="flex min-w-0 flex-1 items-baseline gap-2.5">
          <h3 className="shrink-0 text-[13px] font-medium tracking-[-0.01em] text-foreground">{title}</h3>
          {subtitle ? (
            <span className="hidden truncate text-[11px] text-muted-foreground sm:inline">{subtitle}</span>
          ) : null}
        </div>
        <div className="flex shrink-0 items-center gap-2">
          {headerExtra}
          {badgeText ? (
            <span className="font-mono text-[11px] text-muted-foreground tabular-nums">{badgeText}</span>
          ) : null}
        </div>
      </div>

      <div className="flex flex-1 flex-col justify-between gap-3 px-4 py-3.5">
        {normalizedRows.length === 0 ? (
          <div className="flex h-48 items-center justify-center text-xs text-muted-foreground">{emptyText}</div>
        ) : (
          <>
            <div className="space-y-2.5" onPointerLeave={() => setHoveredId(null)}>
              {/* 顶部紧凑图例 */}
              <div className="flex flex-wrap items-center justify-between gap-2 text-[11px] text-muted-foreground">
                <div className="flex flex-wrap items-center gap-x-4 gap-y-1">
                  <span className="inline-flex items-center gap-1.5">
                    <span className="size-2.5 rounded-full border-[1.75px] border-muted-foreground bg-card" />
                    {secondaryLabel}
                  </span>
                  <span className="inline-flex items-center gap-1.5">
                    <span className="size-2.5 rounded-full bg-brand" />
                    {primaryLabel}
                  </span>
                  <span className="inline-flex items-center gap-1.5 text-emerald-600 dark:text-emerald-400">
                    <span className="h-[3px] w-3 rounded-full bg-emerald-500" />
                    正向毛利
                  </span>
                  <span className="inline-flex items-center gap-1.5 text-danger">
                    <span className="h-[3px] w-3 rounded-full bg-danger" />
                    {invertedLabel}
                  </span>
                </div>
                <span className="font-mono text-[10.5px] text-muted-foreground/80 tabular-nums">
                  刻度上限 {formatAxisTick(axis.max)}
                </span>
              </div>

              {/* 共享金额标尺头 */}
              <div className="grid grid-cols-[minmax(96px,132px)_minmax(0,1fr)_minmax(108px,auto)] items-end gap-3 border-b border-border/70 px-2 pb-1.5 text-[10.5px] text-muted-foreground">
                <span>渠道</span>
                <div className="relative h-3.5 font-mono tabular-nums">
                  {axis.ticks.map((tick, idx) => {
                    const pct = axis.max > 0 ? (tick / axis.max) * 100 : 0
                    const align =
                      idx === 0
                        ? "translate-x-0"
                        : idx === axis.ticks.length - 1
                          ? "-translate-x-full"
                          : "-translate-x-1/2"
                    return (
                      <span
                        key={tick}
                        className={cn("absolute top-0 whitespace-nowrap text-muted-foreground/80", align)}
                        style={{ left: `${pct}%` }}
                      >
                        {formatAxisTick(tick)}
                      </span>
                    )
                  })}
                </div>
                <span className="text-right">主值 / 净差</span>
              </div>

              {/* 哑铃向量行 + 贯穿纵标尺线 */}
              <div className="relative">
                <div
                  className="pointer-events-none absolute inset-0 grid grid-cols-[minmax(96px,132px)_minmax(0,1fr)_minmax(108px,auto)] gap-3 px-2"
                  aria-hidden="true"
                >
                  <span />
                  <div className="relative">
                    {axis.ticks.map((tick, idx) => {
                      const pct = axis.max > 0 ? (tick / axis.max) * 100 : 0
                      return (
                        <span
                          key={tick}
                          className={cn("absolute inset-y-0 w-px", idx === 0 ? "bg-border/75" : "bg-border/50")}
                          style={{ left: `${pct}%` }}
                        />
                      )
                    })}
                  </div>
                  <span />
                </div>

                <div className="relative space-y-0.5">
                  {normalizedRows.map((row, idx) => {
                    const pPct = axis.max > 0 ? Math.min(100, Math.max(0, (row.primary / axis.max) * 100)) : 0
                    const sPct = axis.max > 0 ? Math.min(100, Math.max(0, (row.secondary / axis.max) * 100)) : 0
                    const leftPct = Math.min(pPct, sPct)
                    const widthPct = Math.max(0.8, Math.abs(pPct - sPct))
                    const bridgeColor = row.inverted ? "var(--danger)" : "var(--success)"
                    const isPinned = pinnedId === row.id
                    const isDimmed = hoveredId !== null && hoveredId !== row.id

                    const subText =
                      row.subLabel ??
                      (row.inverted
                        ? `${invertedLabel}${row.profitRate != null ? ` ${(row.profitRate * 100).toFixed(1)}%` : ""}`
                        : row.profitRate != null
                          ? `毛利 ${(row.profitRate * 100).toFixed(1)}%`
                          : "实时对照")

                    return (
                      <div
                        key={row.id}
                        data-db-idx={idx}
                        data-pinned={isPinned ? "true" : "false"}
                        role="button"
                        tabIndex={0}
                        onPointerEnter={() => setHoveredId(row.id)}
                        onClick={() => setPinnedId((cur) => (cur === row.id ? null : row.id))}
                        onKeyDown={(e) => handleRowKeyDown(e, idx)}
                        className={cn(
                          "ops-db-row grid grid-cols-[minmax(96px,132px)_minmax(0,1fr)_minmax(108px,auto)] items-center gap-3 rounded-[var(--ui-radius)] px-2 py-2 outline-none focus-visible:ring-1 focus-visible:ring-ring",
                          isDimmed && "opacity-55",
                        )}
                      >
                        <div className="min-w-0">
                          <p className="truncate text-[12.5px] font-medium text-foreground" title={row.name}>
                            {row.shortName ?? row.name}
                          </p>
                          <p
                            className={cn(
                              "mt-0.5 truncate font-mono text-[10.5px] tabular-nums",
                              row.inverted ? "text-danger" : "text-muted-foreground",
                            )}
                          >
                            {subText}
                          </p>
                        </div>

                        <div
                          className="relative flex h-6 items-center"
                          title={`${row.name} · ${primaryLabel} ${formatValue(row.primary)} / ${secondaryLabel} ${formatValue(row.secondary)}`}
                        >
                          <span className="h-px w-full bg-border/60" aria-hidden="true" />
                          {/* 弹性向量桥 */}
                          <span
                            className="ops-db-bridge absolute top-1/2 h-[3.5px] -translate-y-1/2 rounded-full"
                            style={{
                              left: `${leftPct}%`,
                              width: `${widthPct}%`,
                              backgroundColor: bridgeColor,
                              color: bridgeColor,
                            }}
                          />
                          {/* 空心副值圆点（扣款/消耗） */}
                          <span
                            className="ops-db-dot absolute top-1/2 size-[9px] rounded-full border-2 bg-card"
                            style={{
                              left: `${sPct}%`,
                              transform: "translate(-50%, -50%)",
                              borderColor: row.inverted ? "var(--danger)" : "var(--muted-foreground)",
                            }}
                          />
                          {/* 实心主值圆点（收入/充值） */}
                          <span
                            className="ops-db-dot absolute top-1/2 size-[10px] rounded-full"
                            style={{
                              left: `${pPct}%`,
                              transform: "translate(-50%, -50%)",
                              backgroundColor: row.inverted ? "var(--danger)" : "var(--brand)",
                              boxShadow: "0 0 0 2px var(--card)",
                            }}
                          />
                        </div>

                        <div className="text-right font-mono tabular-nums">
                          <p className="text-[12px] font-medium text-foreground">{formatValue(row.primary)}</p>
                          <p
                            className={cn(
                              "mt-0.5 text-[11px] font-medium",
                              row.margin < 0
                                ? "text-danger"
                                : row.margin > 0
                                  ? "text-emerald-600 dark:text-emerald-400"
                                  : "text-muted-foreground",
                            )}
                          >
                            {row.margin > 0 ? "+" : ""}
                            {formatValue(row.margin)}
                          </p>
                        </div>
                      </div>
                    )
                  })}
                </div>
              </div>
            </div>

            <div className="space-y-2">
              {showDetailDrawer ? (
                <div
                  data-slot="dumbbell-detail-bar"
                  className={cn(
                    "flex h-9 flex-nowrap items-center justify-between gap-2 overflow-hidden rounded-[var(--ui-radius)] border px-3 transition-colors",
                    activeRow
                      ? "border-border/65 bg-muted/25 text-[11.5px]"
                      : "border-border/55 bg-muted/15 text-[11px] text-muted-foreground",
                  )}
                >
                  {activeRow ? (
                    <>
                      <div className="flex min-w-0 flex-1 items-center gap-2">
                        <span
                          className="size-1.5 shrink-0 rounded-full"
                          style={{ backgroundColor: activeRow.inverted ? "var(--danger)" : "var(--success)" }}
                        />
                        <span className="max-w-[136px] shrink-0 truncate font-medium text-foreground" title={activeRow.name}>
                          {activeRow.shortName ?? activeRow.name}
                        </span>
                        <span className="min-w-0 truncate text-muted-foreground">
                          {activeRow.detailNote ??
                            `${primaryLabel} ${formatValue(activeRow.primary)} · ${secondaryLabel} ${formatValue(activeRow.secondary)}`}
                        </span>
                      </div>
                      <div className="flex shrink-0 items-center gap-2 whitespace-nowrap font-mono text-[11px] text-muted-foreground tabular-nums">
                        {activeRow.detailMeta ? <span>{activeRow.detailMeta}</span> : null}
                        {activeRow.action}
                      </div>
                    </>
                  ) : (
                    <>
                      <span className="min-w-0 truncate">悬停或点击任意渠道行可锁焦查看毛利归因</span>
                      <span className="shrink-0 whitespace-nowrap font-mono">支持 ↑ ↓ 切换</span>
                    </>
                  )}
                </div>
              ) : null}

              {showFooterTotals ? (
                <div className="flex items-center justify-between border-t border-border/60 pt-2 text-[11px] text-muted-foreground">
                  <span>展示渠道合计（{normalizedRows.length} 个）</span>
                  <span className="font-mono tabular-nums">
                    <span className="text-foreground">{formatValue(totals.primary)}</span>
                    <span className="mx-1.5 text-muted-foreground/50">/</span>
                    <span>{formatValue(totals.secondary)}</span>
                    <span className="mx-1.5 text-muted-foreground/50">/</span>
                    <span
                      className={cn(
                        "font-medium",
                        totals.margin < 0
                          ? "text-danger"
                          : totals.margin > 0
                            ? "text-emerald-600 dark:text-emerald-400"
                            : "text-foreground",
                      )}
                    >
                      {totals.margin > 0 ? "+" : ""}
                      {formatValue(totals.margin)}
                    </span>
                  </span>
                </div>
              ) : null}
            </div>
          </>
        )}
      </div>
    </KineticCard>
  )
})
