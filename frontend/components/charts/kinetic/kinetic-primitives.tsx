"use client"

import {
  forwardRef,
  useCallback,
  useEffect,
  useMemo,
  useRef,
  useState,
  type HTMLAttributes,
  type PointerEvent,
} from "react"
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
 * Fritsch-Carlson 单调三次贝塞尔曲线：平滑流线且严格无过冲（不会在零点下方出现伪负数波谷）。
 */
export function monotoneBezierPath(pts: ReadonlyArray<Point2D>): string {
  const n = pts.length
  if (n === 0) return ""
  if (n === 1) return `M ${pts[0].x.toFixed(2)} ${pts[0].y.toFixed(2)}`
  if (n === 2) {
    return `M ${pts[0].x.toFixed(2)} ${pts[0].y.toFixed(2)} L ${pts[1].x.toFixed(2)} ${pts[1].y.toFixed(2)}`
  }

  const dx: number[] = []
  const dy: number[] = []
  const m: number[] = []
  for (let i = 0; i < n - 1; i += 1) {
    const stepX = pts[i + 1].x - pts[i].x
    const stepY = pts[i + 1].y - pts[i].y
    dx.push(stepX)
    dy.push(stepY)
    m.push(stepX === 0 ? 0 : stepY / stepX)
  }

  const tangents: number[] = [m[0]]
  for (let i = 1; i < n - 1; i += 1) {
    if (m[i - 1] * m[i] <= 0) {
      tangents.push(0)
    } else {
      const w1 = dx[i - 1] + 2 * dx[i]
      const w2 = 2 * dx[i - 1] + dx[i]
      tangents.push((w1 + w2) / (w1 / m[i - 1] + w2 / m[i]))
    }
  }
  tangents.push(m[n - 2])

  // Fritsch-Carlson 斜率钳制：防止局部剧烈阶跃引起轻微过冲
  for (let i = 0; i < n - 1; i += 1) {
    if (m[i] === 0) {
      tangents[i] = 0
      tangents[i + 1] = 0
    } else {
      const alpha = tangents[i] / m[i]
      const beta = tangents[i + 1] / m[i]
      const norm = Math.hypot(alpha, beta)
      if (norm > 3) {
        const tau = 3 / norm
        tangents[i] = tau * alpha * m[i]
        tangents[i + 1] = tau * beta * m[i]
      }
    }
  }

  let d = `M ${pts[0].x.toFixed(2)} ${pts[0].y.toFixed(2)}`
  for (let i = 0; i < n - 1; i += 1) {
    const h = dx[i] / 3
    const cp1x = pts[i].x + h
    const cp1y = pts[i].y + tangents[i] * h
    const cp2x = pts[i + 1].x - h
    const cp2y = pts[i + 1].y - tangents[i + 1] * h
    d += ` C ${cp1x.toFixed(2)} ${cp1y.toFixed(2)}, ${cp2x.toFixed(2)} ${cp2y.toFixed(2)}, ${pts[i + 1].x.toFixed(2)} ${pts[i + 1].y.toFixed(2)}`
  }
  return d
}

/**
 * 在归一化浮点下标 u ∈ [0, n-1] 上做平滑采样，并将结果安全钳制在相邻采样点的局部包络内。
 */
export function sampleSmoothValue(values: ReadonlyArray<number>, u: number): number {
  const n = values.length
  if (n === 0) return 0
  if (n === 1) return values[0]
  const clamped = Math.max(0, Math.min(n - 1, u))
  const i = Math.min(n - 2, Math.floor(clamped))
  const t = clamped - i
  const p0 = values[Math.max(0, i - 1)]
  const p1 = values[i]
  const p2 = values[i + 1]
  const p3 = values[Math.min(n - 1, i + 2)]
  const t2 = t * t
  const t3 = t2 * t
  const raw =
    0.5 *
    (2 * p1 +
      (-p0 + p2) * t +
      (2 * p0 - 5 * p1 + 4 * p2 - p3) * t2 +
      (-p0 + 3 * p1 - 3 * p2 + p3) * t3)
  const lo = Math.min(p1, p2)
  const hi = Math.max(p1, p2)
  return Math.max(lo, Math.min(hi, raw))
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
 * 焦点数据卡片容器：大圆角建筑面 + 极克制的指针环境光晕（仅在 hover 时显现）。
 */
export interface KineticCardProps extends HTMLAttributes<HTMLDivElement> {
  spotlight?: boolean
}

export const KineticCard = forwardRef<HTMLDivElement, KineticCardProps>(function KineticCard(
  { spotlight = true, className, onPointerMove, children, ...rest },
  forwardedRef,
) {
  const localRef = useRef<HTMLDivElement | null>(null)
  const setRef = useCallback(
    (node: HTMLDivElement | null) => {
      localRef.current = node
      if (typeof forwardedRef === "function") forwardedRef(node)
      else if (forwardedRef) forwardedRef.current = node
    },
    [forwardedRef],
  )

  const handlePointerMove = useCallback(
    (event: PointerEvent<HTMLDivElement>) => {
      if (spotlight && localRef.current) {
        const rect = localRef.current.getBoundingClientRect()
        localRef.current.style.setProperty("--mx", `${(event.clientX - rect.left).toFixed(1)}px`)
        localRef.current.style.setProperty("--my", `${(event.clientY - rect.top).toFixed(1)}px`)
      }
      onPointerMove?.(event)
    },
    [onPointerMove, spotlight],
  )

  return (
    <div
      ref={setRef}
      onPointerMove={handlePointerMove}
      className={cn(
        "ops-kinetic-card flex flex-col rounded-[var(--ui-panel-radius)] border border-border/85 bg-card text-card-foreground",
        spotlight && "ops-kinetic-spotlight",
        className,
      )}
      {...rest}
    >
      {children}
    </div>
  )
})

const DIGITS = ["0", "1", "2", "3", "4", "5", "6", "7", "8", "9"] as const

/**
 * NumberFlow 风格垂直数字滚轮：
 * - 仅对数字位执行 GPU translateY 丝滑滚动，符号/小数点/逗号保持稳定槽位
 * - 视觉滚轮带标记 aria-hidden，独立 sr-only 节点保留干净文本（无障碍读屏与单测精确匹配）
 * - 遵循 prefers-reduced-motion 自动切换为瞬时渲染
 */
export function RollingNumber({
  value,
  className,
  style,
}: {
  value: string
  className?: string
  style?: React.CSSProperties
}) {
  const [reduced, setReduced] = useState(false)

  useEffect(() => {
    setReduced(prefersReducedMotion())
  }, [])

  const tokens = useMemo(() => {
    const chars = Array.from(value)
    // 从右往左计算数字槽位键，金额从 $9.50 -> $10.50 时小数与个位保持原槽平滑滚动
    let digitFromRight = 0
    const rightKeys = new Array<string>(chars.length)
    for (let i = chars.length - 1; i >= 0; i -= 1) {
      const ch = chars[i]
      if (ch >= "0" && ch <= "9") {
        rightKeys[i] = `d-${digitFromRight}`
        digitFromRight += 1
      } else {
        rightKeys[i] = `s-${chars.length - 1 - i}-${ch}`
      }
    }
    return chars.map((ch, idx) => ({
      ch,
      isDigit: ch >= "0" && ch <= "9",
      digit: ch >= "0" && ch <= "9" ? Number(ch) : -1,
      key: rightKeys[idx],
    }))
  }, [value])

  if (reduced) {
    return (
      <span className={cn("font-mono tabular-nums", className)} style={style}>
        {value}
      </span>
    )
  }

  return (
    <span className={cn("ops-odometer font-mono tabular-nums", className)} style={style}>
      <span className="sr-only">{value}</span>
      <span aria-hidden="true" className="inline-flex items-baseline">
        {tokens.map((token) =>
          token.isDigit ? (
            <span key={token.key} className="ops-odo-slot">
              <span
                className="ops-odo-ribbon"
                style={{ transform: `translateY(-${token.digit * 10}%)` }}
              >
                {DIGITS.map((d) => (
                  <span key={d}>{d}</span>
                ))}
              </span>
            </span>
          ) : (
            <span key={token.key} className="ops-odo-static">
              {token.ch}
            </span>
          ),
        )}
      </span>
    </span>
  )
}
