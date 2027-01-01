import { memo, useEffect, useMemo, useState, type CSSProperties } from "react"
import { money } from "@/lib/format"
import { cn } from "@/lib/utils"
import { KineticCard, RollingNumber } from "./kinetic-primitives"

export interface MagneticWaffleCategory {
  name: string
  value: number
  color: string
  hint?: string
}

export interface UiShareBarProps {
  title: string
  subtitle?: string
  highlightLabel: string
  highlightValue: string
  highlightTone?: "default" | "brand" | "success" | "warning" | "danger"
  categories: ReadonlyArray<MagneticWaffleCategory>
  formatValue?: (v: number) => string
  dotMatrix?: ReadonlyArray<"success" | "warning" | "danger" | "idle">
  dotMatrixLabel?: string
  emptyText?: string
  className?: string
}

/**
 * 占比条（替代华夫饼）：2~4 类构成一眼读完。
 * 直接标签（名称+%+金额）、入场生长、悬停/锁定联动高亮、玻璃明细条。
 */
export const UiShareBar = memo(function UiShareBar({
  title,
  subtitle,
  highlightLabel,
  highlightValue,
  highlightTone = "default",
  categories,
  formatValue = (v) => money(v),
  dotMatrix,
  dotMatrixLabel,
  emptyText = "暂无构成数据",
  className,
}: UiShareBarProps) {
  const [hovered, setHovered] = useState<number | null>(null)
  const [locked, setLocked] = useState<number | null>(null)
  const [mounted, setMounted] = useState(false)
  useEffect(() => {
    const t = requestAnimationFrame(() => setMounted(true))
    return () => cancelAnimationFrame(t)
  }, [])

  const { total, rows } = useMemo(() => {
    const clean = categories.map((c, idx) => ({
      ...c,
      idx,
      value: Math.max(0, Number(c.value) || 0),
    }))
    const sum = clean.reduce((acc, c) => acc + c.value, 0)
    return {
      total: sum,
      rows: clean.map((c) => ({ ...c, pct: sum > 0 ? (c.value / sum) * 100 : 0 })),
    }
  }, [categories])

  const activeIdx = locked ?? hovered
  const active = activeIdx != null ? rows[activeIdx] ?? null : null

  return (
    <KineticCard className={cn("h-full", className)}>
      <div className="flex h-[54px] shrink-0 flex-nowrap items-center justify-between gap-2 overflow-hidden border-b border-border/65 px-4">
        <div className="min-w-0 flex-1">
          <h3 className="truncate text-[13px] font-medium tracking-[-0.01em] text-foreground">{title}</h3>
          {subtitle ? <p className="mt-0.5 truncate ops-text-2xs text-muted-foreground">{subtitle}</p> : null}
        </div>
        <div className="w-[104px] shrink-0 text-right">
          <p className="truncate ops-text-2xs leading-[15px] text-muted-foreground">
            {active ? active.name : highlightLabel}
          </p>
          <RollingNumber
            value={active ? `${active.pct.toFixed(1)}%` : highlightValue}
            className={cn(
              "mt-0.5 text-[1.15rem] font-semibold tracking-[-0.03em]",
              !active && highlightTone === "danger"
                ? "text-danger"
                : !active && highlightTone === "warning"
                  ? "text-warning"
                  : "text-foreground",
            )}
            style={active ? { color: active.color } : undefined}
          />
        </div>
      </div>

      <div className="flex flex-1 flex-col gap-3.5 px-4 py-4">
        {total <= 0 ? (
          <div className="flex flex-1 items-center justify-center ops-radius border border-dashed border-border/75 py-6 text-xs text-muted-foreground">
            {emptyText}
          </div>
        ) : (
          <>
            {/* 堆叠占比条：段内直接标签，窄段标签落到下方行 */}
            <div
              className="flex min-h-16 w-full flex-1 gap-[3px]"
              role="group"
              aria-label={`${title} 占比条`}
              onPointerLeave={() => setHovered(null)}
            >
              {rows.map((cat) => {
                const dimmed = activeIdx != null && activeIdx !== cat.idx
                return (
                  <button
                    key={cat.name}
                    type="button"
                    aria-pressed={locked === cat.idx}
                    aria-label={`${cat.name} ${cat.pct.toFixed(1)}% ${formatValue(cat.value)}`}
                    title={`${cat.name}：${formatValue(cat.value)}（${cat.pct.toFixed(1)}%）`}
                    onPointerEnter={() => {
                      if (locked == null) setHovered(cat.idx)
                    }}
                    onClick={() => setLocked((cur) => (cur === cat.idx ? null : cat.idx))}
                    className="ops-share-seg relative flex min-w-[10px] cursor-pointer items-center justify-center overflow-hidden rounded-[7px] border-0 p-0 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--ops-state-focus)]"
                    style={{
                      width: mounted ? `${cat.pct}%` : "0%",
                      "--ops-seg-color": cat.color,
                      opacity: dimmed ? 0.32 : 1,
                    } as CSSProperties}
                  >
                    {cat.pct >= 16 ? (
                      <span className="pointer-events-none truncate px-2 font-mono text-xs font-semibold text-white tabular-nums">
                        {cat.pct.toFixed(1)}%
                      </span>
                    ) : null}
                  </button>
                )
              })}
            </div>

            {/* 直接标签行：名称 / 金额 / 占比，一行一类 */}
            <div className="divide-y divide-border/55" onPointerLeave={() => setHovered(null)}>
              {rows.map((cat) => {
                const dimmed = activeIdx != null && activeIdx !== cat.idx
                return (
                  <button
                    key={cat.name}
                    type="button"
                    aria-pressed={locked === cat.idx}
                    onPointerEnter={() => {
                      if (locked == null) setHovered(cat.idx)
                    }}
                    onClick={() => setLocked((cur) => (cur === cat.idx ? null : cat.idx))}
                    className={cn(
                      "flex w-full cursor-pointer items-center gap-2 rounded-lg px-2 py-3.5 text-left transition-[background-color,opacity] duration-[var(--ops-dur-fast)]",
                      locked === cat.idx ? "bg-muted/60" : "hover:bg-[var(--ops-state-hover)]",
                      dimmed && "opacity-45",
                    )}
                  >
                    <span
                      className="size-2.5 shrink-0 rounded-[3px]"
                      style={{ backgroundColor: cat.color }}
                      aria-hidden="true"
                    />
                    <span className="min-w-0 flex-1 truncate text-[12.5px] font-medium text-foreground">
                      {cat.name}
                    </span>
                    <span className="shrink-0 font-mono text-[11.5px] text-muted-foreground tabular-nums">
                      {formatValue(cat.value)}
                    </span>
                    <span className="w-14 shrink-0 text-right font-mono text-xs font-semibold text-foreground tabular-nums">
                      {cat.pct.toFixed(1)}%
                    </span>
                  </button>
                )
              })}
            </div>

            <div className="flex items-center justify-between ops-text-2xs text-muted-foreground">
              <span>{active ? "点击锁定 / 再点取消" : "悬停或点击分段联动"}</span>
              <span className="font-mono tabular-nums">合计 {formatValue(total)}</span>
            </div>
          </>
        )}

        {dotMatrix && dotMatrix.length > 0 ? (
          <div className="mt-auto space-y-1.5 border-t border-border/60 pt-2.5">
            {dotMatrixLabel ? (
              <div className="ops-text-2xs text-muted-foreground">{dotMatrixLabel}</div>
            ) : null}
            <div className="flex items-center gap-1" aria-hidden="true">
              {dotMatrix.map((tone, idx) => (
                <span
                  key={idx}
                  className={cn(
                    "h-1.5 flex-1 rounded-[1.5px]",
                    tone === "success"
                      ? "bg-success/75"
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
      </div>
    </KineticCard>
  )
})
