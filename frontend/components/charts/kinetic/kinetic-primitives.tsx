"use client"

import {
  forwardRef,
  useEffect,
  useRef,
  useState,
  type CSSProperties,
  type HTMLAttributes,
} from "react"
import {
  monotoneCubicPath,
  sampleSmoothSeries,
  type KineticFeel,
  type KineticSurface,
} from "@ai-design-system/effects"
import { UiCraftCard, UiRollingNumber } from "@ai-design-system/react/core"
import { cn } from "@/lib/utils"

export interface Point2D {
  x: number
  y: number
}

export function prefersReducedMotion(): boolean {
  if (typeof window === "undefined" || typeof window.matchMedia !== "function") {
    return true
  }
  return window.matchMedia("(prefers-reduced-motion: reduce)").matches
}

/**
 * Fritsch-Carlson 单调三次贝塞尔曲线：复用 @ai-design-system/effects 标准引擎，2 点直连、多点平滑无过冲。
 */
export function monotoneBezierPath(pts: ReadonlyArray<Point2D>): string {
  const n = pts.length
  if (n === 0) return ""
  if (n === 1) return `M ${pts[0].x.toFixed(2)} ${pts[0].y.toFixed(2)}`
  if (n === 2) {
    return `M ${pts[0].x.toFixed(2)} ${pts[0].y.toFixed(2)} L ${pts[1].x.toFixed(2)} ${pts[1].y.toFixed(2)}`
  }
  return monotoneCubicPath(pts)
}

/**
 * 在归一化浮点下标 u ∈ [0, n-1] 上做平滑采样，复用 @ai-design-system/effects 标准采样器。
 */
export function sampleSmoothValue(values: ReadonlyArray<number>, u: number): number {
  return sampleSmoothSeries(values, u)
}

/**
 * 将任意长度序列重采样到固定槽位数，支持切换时间周期时的平滑弹簧形变。
 */
export function resampleToSlots(values: ReadonlyArray<number>, slotCount: number): number[] {
  if (slotCount <= 0) return []
  if (values.length === 0) return new Array<number>(slotCount).fill(0)
  if (values.length === 1) return new Array<number>(slotCount).fill(values[0])
  const out = new Array<number>(slotCount)
  for (let i = 0; i < slotCount; i += 1) {
    const u = (i / (slotCount - 1)) * (values.length - 1)
    out[i] = sampleSmoothValue(values, u)
  }
  return out
}

export function formatKineticAxisMoney(value: number): string {
  if (!Number.isFinite(value) || Math.abs(value) < 1e-9) return "$0"
  const abs = Math.abs(value)
  const sign = value < 0 ? "-" : ""
  if (abs >= 10000) return `${sign}$${(abs / 1000).toFixed(0)}K`
  if (abs >= 1000) return `${sign}$${(abs / 1000).toFixed(1)}K`
  if (abs >= 100) return `${sign}$${abs.toFixed(0)}`
  if (abs >= 10) return `${sign}$${abs.toFixed(0)}`
  if (abs >= 1) return `${sign}$${abs.toFixed(1)}`
  return `${sign}$${abs.toFixed(2)}`
}

export function computeSignedAxisTicks(
  minVal: number,
  maxVal: number,
  approxTicks = 4,
): { min: number; max: number; ticks: number[] } {
  const safeMin = Number.isFinite(minVal) ? Math.min(0, minVal) : 0
  const safeMax = Number.isFinite(maxVal) ? Math.max(0, maxVal) : 0
  const span = safeMax - safeMin
  if (span <= 1e-9) {
    return { min: 0, max: 10, ticks: [0, 5, 10] }
  }
  const rawStep = span / Math.max(2, approxTicks)
  const mag = Math.pow(10, Math.floor(Math.log10(rawStep)))
  const norm = rawStep / mag
  const niceNorm = norm <= 1 ? 1 : norm <= 2 ? 2 : norm <= 2.5 ? 2.5 : norm <= 5 ? 5 : 10
  const step = niceNorm * mag

  const axisMin = safeMin < 0 ? Math.floor(safeMin / step) * step : 0
  const axisMax = safeMax > 0 ? Math.ceil(safeMax / step) * step : 0
  const ticks: number[] = []
  for (let v = axisMin; v <= axisMax + step * 0.01; v += step) {
    const rounded = Math.abs(v) < step * 1e-6 ? 0 : Number(v.toFixed(6))
    ticks.push(rounded)
  }
  if (!ticks.includes(0) && axisMin < 0 && axisMax > 0) {
    ticks.push(0)
    ticks.sort((a, b) => a - b)
  }
  return { min: axisMin, max: axisMax === axisMin ? axisMin + step : axisMax, ticks }
}

/**
 * 焦点数据卡片容器：直接委托给 OHLao Craft UI v1.28.0 标准组件 UiCraftCard（光晕微雕 porcelain / 果冻双层 gelatin / 瑞士发丝 bento）。
 */
export interface KineticCardProps extends HTMLAttributes<HTMLDivElement> {
  spotlight?: boolean
  surface?: KineticSurface
  feel?: KineticFeel
}

export const KineticCard = forwardRef<HTMLDivElement, KineticCardProps>(function KineticCard(
  { spotlight = true, surface, feel = "fluid", className, children, style, ...rest },
  forwardedRef,
) {
  const resolvedSurface: KineticSurface = surface ?? (spotlight ? "porcelain" : "bento")
  return (
    <UiCraftCard
      surface={resolvedSurface}
      feel={feel}
      className={cn("text-card-foreground", className)}
      innerClassName="flex min-h-0 flex-col"
      style={style}
    >
      <div ref={forwardedRef} className="flex h-full min-h-0 flex-col" {...rest}>
        {children}
      </div>
    </UiCraftCard>
  )
})

/**
 * NumberFlow 风格垂直数字滚轮：直接委托给 OHLao Craft UI v1.28.0 标准组件 UiRollingNumber，
 * 同时保留 sr-only 干净文本确保无障碍读屏与单测精确匹配。
 */
export function RollingNumber({
  value,
  instant = false,
  className,
  style,
}: {
  value: string
  /** 指针连续划过追焦时设为 true，立即无抖动刷新，避免垂直滚轮位错 */
  instant?: boolean
  className?: string
  style?: CSSProperties
}) {
  const [reduced, setReduced] = useState(false)
  const [flash, setFlash] = useState<"up" | "down" | null>(null)
  const prevRef = useRef<string | null>(null)

  useEffect(() => {
    setReduced(prefersReducedMotion())
  }, [])

  // 增量方向提示：数字本体保持前景色，只闪小箭头徽章（涨 success / 跌 danger），克制 900ms
  useEffect(() => {
    const prev = prevRef.current
    prevRef.current = value
    if (prev === null || prev === value || instant) return
    const num = (v: string) => Number(v.replace(/[^0-9.\-]/g, ""))
    const a = num(prev)
    const b = num(value)
    if (!Number.isFinite(a) || !Number.isFinite(b) || a === b) return
    setFlash(b > a ? "up" : "down")
    const t = setTimeout(() => setFlash(null), 900)
    return () => clearTimeout(t)
  }, [value, instant])

  if (reduced || instant) {
    return (
      <span
        className={cn("ops-rolling-number relative inline-flex h-[1.12em] items-center align-top font-mono leading-[1.12] tabular-nums", className)}
        style={style}
      >
        {value}
        {flash ? (
        <span aria-hidden="true" className={cn("ops-delta-badge", flash === "up" ? "ops-delta-up" : "ops-delta-down")}>
          {flash === "up" ? "↑" : "↓"}
        </span>
      ) : null}
      </span>
    )
  }

  return (
    <span
      className={cn("ops-rolling-number relative inline-flex h-[1.12em] items-center align-top font-mono leading-[1.12] tabular-nums", className)}
      style={style}
    >
      <span className="sr-only">{value}</span>
      <UiRollingNumber value={value} />
      {flash ? (
        <span aria-hidden="true" className={cn("ops-delta-badge", flash === "up" ? "ops-delta-up" : "ops-delta-down")}>
          {flash === "up" ? "↑" : "↓"}
        </span>
      ) : null}
    </span>
  )
}
