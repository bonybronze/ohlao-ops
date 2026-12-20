"use client"

import { memo, useMemo, useState, type ReactNode } from "react"
import { money } from "@/lib/format"
import { cn } from "@/lib/utils"
import { KineticCard, RollingNumber } from "./kinetic-primitives"

export interface KineticRingSlice {
  name: string
  value: number
  color: string
  hint?: string
}

export interface UiKineticRingProps {
  title?: string
  subtitle?: string
  badgeText?: string
  headerExtra?: ReactNode
  centerLabel: string
  centerValue: string
  centerSubValue?: string
  centerTone?: "default" | "success" | "warning" | "danger" | "brand"
  slices: ReadonlyArray<KineticRingSlice>
  /** 单项数值格式化函数，默认 USD 金额 */
  formatValue?: (v: number) => string
  /** 右上角/总量标签（默认 "统计总额"） */
  totalLabel?: string
  /** 底部状态微格条（如日结对账健康度） */
  dotMatrix?: ReadonlyArray<"success" | "warning" | "danger" | "idle">
  dotMatrixLabel?: string
  /** 是否嵌入父卡片内（不重复套 KineticCard 外框） */
  embedded?: boolean
  /** 紧凑环尺寸（如嵌入 /runtime 面板） */
  size?: "md" | "sm"
  emptyText?: string
  className?: string
}

function centerToneClass(tone: UiKineticRingProps["centerTone"]) {
  switch (tone) {
    case "danger":
      return "text-danger"
    case "warning":
      return "text-warning"
    case "success":
      return "text-emerald-600 dark:text-emerald-400"
    default:
      return "text-foreground"
  }
}

export const UiKineticRing = memo(function UiKineticRing({
  title,
  subtitle,
  badgeText,
  headerExtra,
  centerLabel,
  centerValue,
  centerSubValue,
  centerTone = "default",
  slices,
  formatValue = (v) => money(v),
  totalLabel = "统计总额",
  dotMatrix,
  dotMatrixLabel,
  embedded = false,
  size = "md",
  emptyText = "暂无构成",
  className,
}: UiKineticRingProps) {
  const [focusedIdx, setFocusedIdx] = useState<number | null>(null)

  const { total, rows, arcs } = useMemo(() => {
    const clean = slices.map((s) => ({
      ...s,
      value: Math.max(0, Number(s.value) || 0),
    }))
    const sum = clean.reduce((acc, s) => acc + s.value, 0)
    const computedRows = clean.map((s, idx) => ({
      ...s,
      idx,
      pct: sum > 0 ? (s.value / sum) * 100 : 0,
    }))

    const r = size === "sm" ? 56 : 68
    const circ = 2 * Math.PI * r
    const nonZeroCount = computedRows.filter((x) => x.value > 0).length
    const gap = nonZeroCount > 1 ? (size === "sm" ? 5 : 6.5) : 0

    let offset = 0
    const computedArcs = computedRows.map((row) => {
      if (row.value <= 0 || sum <= 0) {
        return { ...row, len: 0, offset: 0, r, circ }
      }
      const rawLen = (row.pct / 100) * circ
      const len = Math.max(2.5, rawLen - gap)
      const curOffset = offset
      offset += rawLen
      return { ...row, len, offset: curOffset, r, circ }
    })

    return { total: sum, rows: computedRows, arcs: computedArcs }
  }, [size, slices])

  const activeSlice = focusedIdx != null ? rows[focusedIdx] ?? null : null
  const vb = size === "sm" ? 148 : 176
  const cx = vb / 2
  const ringR = size === "sm" ? 56 : 68
  const baseStroke = size === "sm" ? 6.5 : 7.5
  const hotStroke = size === "sm" ? 10.5 : 12.5

  const displayCenterLabel = activeSlice ? activeSlice.name : centerLabel
  const displayCenterVal = activeSlice ? `${activeSlice.pct.toFixed(1)}%` : centerValue
  const displayCenterSub = activeSlice
    ? formatValue(activeSlice.value)
    : centerSubValue !== undefined
      ? centerSubValue || undefined
      : total > 0
        ? formatValue(total)
        : undefined

  const body = (
    <div
      className={cn(
        "@container flex flex-1 flex-col justify-between gap-3.5",
        embedded ? "p-3" : "px-4 py-4",
      )}
      onPointerLeave={() => setFocusedIdx(null)}
    >
      {embedded && title ? (
        <div className="flex items-center justify-between gap-2 text-xs">
          <span className="font-medium text-foreground">{title}</span>
          {badgeText ? (
            <span className="font-mono text-[11px] text-muted-foreground tabular-nums">{badgeText}</span>
          ) : null}
        </div>
      ) : null}

      <div
        className={cn(
          "my-auto flex flex-col items-center gap-4",
          size === "sm" ? "@[330px]:flex-row @[330px]:items-center" : "@[420px]:flex-row @[420px]:items-center",
        )}
      >
        {/* 纤细圆头弹性弧环 */}
        <div
          className={cn(
            "relative flex shrink-0 items-center justify-center",
            size === "sm" ? "size-[132px]" : "size-[164px]",
          )}
        >
          <svg
            viewBox={`0 0 ${vb} ${vb}`}
            className="block size-full overflow-visible"
            role="img"
            aria-label={`${title ?? centerLabel} 构成弧环`}
          >
            <circle
              cx={cx}
              cy={cx}
              r={ringR}
              fill="none"
              stroke="var(--border)"
              strokeWidth={baseStroke - 1}
              strokeOpacity="0.45"
            />
            <g transform={`rotate(-90 ${cx} ${cx})`}>
              {total > 0
                ? arcs.map((arc) => {
                    if (arc.len <= 0) return null
                    const hot = focusedIdx === arc.idx
                    const dimmed = focusedIdx != null && !hot
                    return (
                      <circle
                        key={arc.name}
                        cx={cx}
                        cy={cx}
                        r={arc.r}
                        fill="none"
                        stroke={arc.color}
                        strokeWidth={hot ? hotStroke : baseStroke}
                        strokeLinecap="round"
                        strokeDasharray={`${arc.len.toFixed(2)} ${(arc.circ - arc.len).toFixed(2)}`}
                        strokeDashoffset={(-arc.offset).toFixed(2)}
                        className="ops-ring-arc"
                        style={{
                          transformOrigin: `${cx}px ${cx}px`,
                          opacity: dimmed ? 0.24 : 1,
                          filter: hot ? `drop-shadow(0 0 7px ${arc.color})` : "none",
                          transform: hot ? "scale(1.035)" : "scale(1)",
                        }}
                        onPointerEnter={() => setFocusedIdx(arc.idx)}
                      />
                    )
                  })
                : null}
            </g>
          </svg>

          <div className="pointer-events-none absolute inset-0 flex flex-col items-center justify-center px-6 text-center">
            <span className="max-w-[96px] truncate text-[10.5px] text-muted-foreground">
              {displayCenterLabel}
            </span>
            <RollingNumber
              value={displayCenterVal}
              className={cn(
                "mt-0.5 leading-none font-semibold tracking-[-0.03em]",
                size === "sm" ? "text-[1.1rem]" : "text-[1.28rem]",
                activeSlice ? "text-foreground" : centerToneClass(centerTone),
              )}
              style={activeSlice ? { color: activeSlice.color } : undefined}
            />
            {displayCenterSub ? (
              <span
                className="mt-1 max-w-[96px] truncate font-mono text-[10px] text-muted-foreground tabular-nums"
                title={`${totalLabel} ${displayCenterSub}`}
              >
                {displayCenterSub}
              </span>
            ) : null}
          </div>
        </div>

        {/* 联动明细列表 */}
        {total > 0 || rows.length > 0 ? (
          <ul className="w-full min-w-0 flex-1 divide-y divide-border/50">
            {rows.map((row) => {
              const hot = focusedIdx === row.idx
              const dimmed = focusedIdx != null && !hot
              return (
                <li
                  key={row.name}
                  className={cn(
                    "cursor-pointer space-y-1.5 rounded-[6px] px-1.5 py-2 text-[12px] transition-[background-color,opacity] duration-150",
                    hot && "bg-muted/55",
                    dimmed && "opacity-45",
                  )}
                  onPointerEnter={() => setFocusedIdx(row.idx)}
                  title={`${row.name}：${money(row.value, { precise: true })}（${row.pct.toFixed(1)}%）`}
                >
                  <div className="flex items-center justify-between gap-2">
                    <span className="inline-flex min-w-0 flex-1 items-center gap-2">
                      <span
                        className={cn(
                          "size-2 shrink-0 rounded-full transition-transform duration-200",
                          hot && "scale-125",
                        )}
                        style={{ backgroundColor: row.color }}
                        aria-hidden="true"
                      />
                      <span className="truncate text-foreground">{row.name}</span>
                    </span>
                    <span className="shrink-0 whitespace-nowrap font-mono tabular-nums">
                      <span className="font-medium text-foreground">{formatValue(row.value)}</span>
                      <span className="ml-1.5 text-[11px] text-muted-foreground">
                        {total > 0 ? `${row.pct.toFixed(1)}%` : "—"}
                      </span>
                    </span>
                  </div>
                  <div className="h-[2.5px] w-full overflow-hidden rounded-full bg-muted/55" aria-hidden="true">
                    <span
                      className="block h-full rounded-full transition-opacity duration-150"
                      style={{
                        width: `${Math.max(row.value > 0 ? 2 : 0, Math.min(100, row.pct))}%`,
                        backgroundColor: row.color,
                        opacity: hot ? 1 : 0.78,
                      }}
                    />
                  </div>
                </li>
              )
            })}
          </ul>
        ) : (
          <div className="flex flex-1 items-center justify-center rounded-[var(--ui-radius)] border border-dashed border-border/75 py-6 text-xs text-muted-foreground">
            {emptyText}
          </div>
        )}
      </div>

      {dotMatrix && dotMatrix.length > 0 ? (
        <div className="space-y-1.5 border-t border-border/60 pt-2.5">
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
    </div>
  )

  if (embedded) {
    return (
      <div className={cn("rounded-[var(--ui-radius)] border border-border/75 bg-muted/15", className)}>
        {body}
      </div>
    )
  }

  return (
    <KineticCard className={cn("h-full", className)}>
      {title ? (
        <div className="flex h-11 shrink-0 flex-nowrap items-center justify-between gap-2 overflow-hidden border-b border-border/65 px-4">
          <h3 className="shrink-0 text-[13px] font-medium tracking-[-0.01em] text-foreground">{title}</h3>
          <div className="flex min-w-0 items-center gap-2">
            {subtitle ? <span className="truncate text-[11px] text-muted-foreground">{subtitle}</span> : null}
            {badgeText ? (
              <span className="shrink-0 font-mono text-[11px] text-muted-foreground tabular-nums">{badgeText}</span>
            ) : null}
            {headerExtra}
          </div>
        </div>
      ) : null}
      {body}
    </KineticCard>
  )
})
