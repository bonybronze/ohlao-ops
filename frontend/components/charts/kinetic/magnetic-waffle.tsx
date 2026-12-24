"use client"

import { memo, useCallback, useMemo, useRef, useState, type PointerEvent } from "react"
import { money } from "@/lib/format"
import { cn } from "@/lib/utils"
import { KineticCard, prefersReducedMotion, RollingNumber } from "./kinetic-primitives"

export interface MagneticWaffleCategory {
  name: string
  value: number
  color: string
  hint?: string
}

export interface UiMagneticWaffleProps {
  title: string
  subtitle?: string
  /** 默认顶部主指标文案（如 "管理员占比"） */
  highlightLabel: string
  /** 默认顶部主指标值（若未悬停/锁定分类时显示） */
  highlightValue: string
  highlightTone?: "default" | "brand" | "success" | "warning" | "danger"
  categories: ReadonlyArray<MagneticWaffleCategory>
  formatValue?: (v: number) => string
  /** 底部状态微格条（如渠道健康分布） */
  dotMatrix?: ReadonlyArray<"success" | "warning" | "danger" | "idle">
  dotMatrixLabel?: string
  emptyText?: string
  className?: string
}

/**
 * 最大余数法将任意类别精确分配为 100 颗点阵微格（每颗严格代表 1%），确保总格数恒为 100。
 */
function allocate100Cells(categories: ReadonlyArray<{ value: number }>): number[] {
  const sum = categories.reduce((acc, c) => acc + Math.max(0, c.value), 0)
  if (sum <= 0 || categories.length === 0) return []

  const exact = categories.map((c, idx) => {
    const raw = (Math.max(0, c.value) / sum) * 100
    const floor = Math.floor(raw)
    return { idx, floor, rem: raw - floor, hasVal: c.value > 0 }
  })

  // 非零分类至少保底 1 格（避免 0.3% 的分类在 100 格里彻底消失）
  for (const item of exact) {
    if (item.hasVal && item.floor === 0) {
      item.floor = 1
      item.rem = -1
    }
  }

  let allocated = exact.reduce((acc, x) => acc + x.floor, 0)
  if (allocated < 100) {
    const sorted = [...exact].sort((a, b) => b.rem - a.rem)
    let cursor = 0
    while (allocated < 100 && sorted.length > 0) {
      sorted[cursor % sorted.length].floor += 1
      allocated += 1
      cursor += 1
    }
  } else if (allocated > 100) {
    const sorted = [...exact].sort((a, b) => b.floor - a.floor)
    let cursor = 0
    while (allocated > 100 && sorted.length > 0) {
      const target = sorted[cursor % sorted.length]
      if (target.floor > 1) {
        target.floor -= 1
        allocated -= 1
      }
      cursor += 1
      if (cursor > 200) break
    }
  }

  const cells: number[] = []
  for (const item of exact) {
    for (let i = 0; i < item.floor; i += 1) {
      cells.push(item.idx)
    }
  }
  return cells.slice(0, 100)
}

export const UiMagneticWaffle = memo(function UiMagneticWaffle({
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
}: UiMagneticWaffleProps) {
  const gridRef = useRef<HTMLDivElement | null>(null)
  const cellRefs = useRef<Array<HTMLButtonElement | null>>([])
  const [hoveredCat, setHoveredCat] = useState<number | null>(null)
  const [lockedCat, setLockedCat] = useState<number | null>(null)

  const { total, rows, cells } = useMemo(() => {
    const clean = categories.map((c) => ({
      ...c,
      value: Math.max(0, Number(c.value) || 0),
    }))
    const sum = clean.reduce((acc, c) => acc + c.value, 0)
    const enriched = clean.map((c, idx) => ({
      ...c,
      idx,
      pct: sum > 0 ? (c.value / sum) * 100 : 0,
    }))
    return {
      total: sum,
      rows: enriched,
      cells: allocate100Cells(enriched),
    }
  }, [categories])

  const activeCatIdx = lockedCat ?? hoveredCat
  const activeCat = activeCatIdx != null ? rows[activeCatIdx] ?? null : null

  const handleGridPointerMove = useCallback((event: PointerEvent<HTMLDivElement>) => {
    if (prefersReducedMotion()) return
    const grid = gridRef.current
    if (!grid) return
    const rect = grid.getBoundingClientRect()
    if (rect.width <= 0) return
    const mx = event.clientX - rect.left
    const my = event.clientY - rect.top
    const step = rect.width / 10
    const sigmaSq = 2 * 34 * 34

    for (let idx = 0; idx < 100; idx += 1) {
      const node = cellRefs.current[idx]
      if (!node) continue
      const col = idx % 10
      const row = Math.floor(idx / 10)
      const cx = (col + 0.5) * step
      const cy = (row + 0.5) * step
      const dx = mx - cx
      const dy = my - cy
      const influence = Math.exp(-(dx * dx + dy * dy) / sigmaSq)
      const scale = 1 + influence * 0.22
      const radius = 3 + influence * 2.2
      node.style.transform = `scale(${scale.toFixed(3)})`
      node.style.borderRadius = `${radius.toFixed(1)}px`
    }
  }, [])

  const handleGridPointerLeave = useCallback(() => {
    for (let idx = 0; idx < 100; idx += 1) {
      const node = cellRefs.current[idx]
      if (!node) continue
      node.style.transform = "scale(1)"
      node.style.borderRadius = "3px"
    }
    setHoveredCat(null)
  }, [])

  const headerLabel = activeCat ? activeCat.name : highlightLabel
  const headerVal = activeCat ? `${activeCat.pct.toFixed(1)}%` : highlightValue

  return (
    <KineticCard className={cn("h-full", className)}>
      <div className="flex h-[54px] shrink-0 flex-nowrap items-center justify-between gap-2 overflow-hidden border-b border-border/65 px-4">
        <div className="min-w-0 flex-1">
          <h3 className="truncate text-[13px] font-medium tracking-[-0.01em] text-foreground">{title}</h3>
          {subtitle ? <p className="mt-0.5 truncate ops-text-2xs text-muted-foreground">{subtitle}</p> : null}
        </div>
        <div className="w-[104px] shrink-0 text-right">
          <p className="truncate ops-text-2xs leading-[15px] text-muted-foreground">{headerLabel}</p>
          <RollingNumber
            value={headerVal}
            className={cn(
              "mt-0.5 text-[1.15rem] font-semibold tracking-[-0.03em]",
              !activeCat && highlightTone === "danger"
                ? "text-danger"
                : !activeCat && highlightTone === "warning"
                  ? "text-warning"
                  : "text-foreground",
            )}
            style={activeCat ? { color: activeCat.color } : undefined}
          />
        </div>
      </div>

      <div className="@container flex flex-1 flex-col justify-between gap-3.5 px-4 py-4">
        {total <= 0 || cells.length === 0 ? (
          <div className="flex flex-1 items-center justify-center ops-radius border border-dashed border-border/75 py-8 text-xs text-muted-foreground">
            {emptyText}
          </div>
        ) : (
          <div className="flex flex-col items-center gap-4 @[340px]:flex-row @[340px]:items-center">
            {/* 10×10 磁力近场点阵（每颗微格 = 1%） */}
            <div
              ref={gridRef}
              onPointerMove={handleGridPointerMove}
              onPointerLeave={handleGridPointerLeave}
              className="grid w-[144px] shrink-0 grid-cols-10 gap-[4px] p-0.5"
              role="group"
              aria-label={`${title} 100 格占比矩阵，每格代表 1%`}
            >
              {cells.map((catIdx, i) => {
                const cat = rows[catIdx]
                const dimmed = activeCatIdx != null && activeCatIdx !== catIdx
                return (
                  <button
                    key={i}
                    ref={(el) => {
                      cellRefs.current[i] = el
                    }}
                    type="button"
                    onPointerEnter={() => {
                      if (lockedCat == null) setHoveredCat(catIdx)
                    }}
                    onClick={() => setLockedCat((cur) => (cur === catIdx ? null : catIdx))}
                    aria-label={`格 ${i + 1}：${cat.name}`}
                    className="ops-mag-cell aspect-square w-full border-0 p-0 focus-visible:outline-none focus-visible:ring-1 focus-visible:ring-[var(--ops-state-focus)]"
                    style={{
                      backgroundColor: cat.color,
                      opacity: dimmed ? 0.18 : 0.88,
                    }}
                  />
                )
              })}
            </div>

            {/* 分类聚焦控制器（双行清晰排版，零盒中套盒、零截断） */}
            <div className="w-full min-w-0 flex-1 space-y-2.5">
              <div className="divide-y divide-border/55" onPointerLeave={() => setHoveredCat(null)}>
                {rows.map((cat) => {
                  const locked = lockedCat === cat.idx
                  const dimmed = activeCatIdx != null && activeCatIdx !== cat.idx
                  return (
                    <button
                      key={cat.name}
                      type="button"
                      aria-pressed={locked}
                      onPointerEnter={() => {
                        if (lockedCat == null) setHoveredCat(cat.idx)
                      }}
                      onClick={() => setLockedCat((cur) => (cur === cat.idx ? null : cat.idx))}
                      title={`${cat.name}：${money(cat.value, { precise: true })}（${cat.pct.toFixed(1)}%）`}
                      className={cn(
                        "flex w-full cursor-pointer flex-col gap-0.5 rounded-[8px] px-2 py-2 text-left transition-[background-color,opacity] duration-[var(--ops-dur-fast)]",
                        locked ? "bg-muted/60" : "hover:bg-[var(--ops-state-hover)]",
                        dimmed && "opacity-45",
                      )}
                    >
                      <div className="flex items-center justify-between gap-2 text-[12.5px]">
                        <span className="inline-flex min-w-0 items-center gap-2">
                          <span
                            className="size-2.5 shrink-0 rounded-[3px]"
                            style={{ backgroundColor: cat.color }}
                            aria-hidden="true"
                          />
                          <span className="truncate font-medium text-foreground">{cat.name}</span>
                        </span>
                        <span className="shrink-0 font-mono text-[12px] font-semibold text-foreground tabular-nums">
                          {cat.pct.toFixed(1)}%
                        </span>
                      </div>
                      <div className="pl-[18px] font-mono text-[11.5px] text-muted-foreground tabular-nums">
                        {formatValue(cat.value)}
                      </div>
                    </button>
                  )
                })}
              </div>

              <div className="flex flex-wrap items-center justify-between gap-2 border-t border-border/55 pt-2 ops-text-2xs text-muted-foreground">
                <span className="whitespace-nowrap">每格 = 1% 占比</span>
                <span className="whitespace-nowrap font-mono tabular-nums">合计 {formatValue(total)}</span>
              </div>
            </div>
          </div>
        )}

        {dotMatrix && dotMatrix.length > 0 ? (
          <div className="space-y-1.5 border-t border-border/60 pt-2.5">
            {dotMatrixLabel ? (
              <div className="flex items-center justify-between ops-text-2xs text-muted-foreground">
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
