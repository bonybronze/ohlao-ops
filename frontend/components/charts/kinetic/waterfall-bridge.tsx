import { memo, useEffect, useMemo, useRef, useState } from "react"
import { money } from "@/lib/format"
import { cn } from "@/lib/utils"
import { computeSignedAxisTicks, formatKineticAxisMoney } from "./kinetic-primitives"

export interface WaterfallStepInput {
  id: string
  label: string
  /** 金额变化量：正数向上累加，负数向下扣减；total 类型忽略此值并自动从 0 绘至当前累计结余 */
  delta: number
  kind: "inflow" | "outflow" | "total"
  /** 是否在当前口径中生效（未勾选时仍占位为 $0 扁平基线，便于切换开关时弹簧弹起） */
  active?: boolean
  color?: string
  hint?: string
}

export interface UiWaterfallBridgeProps {
  steps: ReadonlyArray<WaterfallStepInput>
  ariaLabel?: string
  heightClass?: string
  className?: string
}

const DEFAULT_VB_W = 500
const DEFAULT_VB_H = 160
const PAD = { l: 46, r: 10, t: 24, b: 34 }

function formatSignedShort(value: number): string {
  if (!Number.isFinite(value) || Math.abs(value) < 0.005) return "$0"
  const abs = Math.abs(value)
  const sign = value > 0 ? "+" : "-"
  if (abs >= 10000) return `${sign}$${(abs / 1000).toFixed(0)}K`
  if (abs >= 1000) return `${sign}$${(abs / 1000).toFixed(1)}K`
  if (abs >= 100) return `${sign}$${abs.toFixed(0)}`
  return `${sign}$${abs.toFixed(abs >= 10 ? 1 : 2)}`
}

/**
 * 现金收支弹性瀑布桥：
 * - 清晰呈现每一笔入账如何叠高、上游支出如何回落并穿越 $0 水位线
 * - 切换 CDK / 管理员手动 / 赠金开关时，SVG 矩形 y 与 height 以弹簧曲线丝滑伸缩
 */
export const UiWaterfallBridge = memo(function UiWaterfallBridge({
  steps,
  ariaLabel = "现金流递进瀑布桥",
  heightClass = "h-[156px]",
  className,
}: UiWaterfallBridgeProps) {
  const [hoveredIdx, setHoveredIdx] = useState<number | null>(null)
  const hostRef = useRef<HTMLDivElement | null>(null)
  const [boxSize, setBoxSize] = useState({ width: DEFAULT_VB_W, height: DEFAULT_VB_H })

  useEffect(() => {
    const el = hostRef.current
    if (!el || typeof ResizeObserver === "undefined") return
    const sync = () => {
      const w = Math.round(el.clientWidth)
      const h = Math.round(el.clientHeight)
      if (w >= 120 && h >= 80) {
        setBoxSize((prev) => (prev.width === w && prev.height === h ? prev : { width: w, height: h }))
      }
    }
    sync()
    const ro = new ResizeObserver(sync)
    ro.observe(el)
    return () => ro.disconnect()
  }, [])

  const svgW = boxSize.width
  const svgH = boxSize.height

  const computed = useMemo(() => {
    let running = 0
    let minV = 0
    let maxV = 0

    const items = steps.map((step) => {
      const enabled = step.active !== false
      if (step.kind === "total") {
        const start = 0
        const end = running
        minV = Math.min(minV, start, end)
        maxV = Math.max(maxV, start, end)
        return {
          ...step,
          enabled: true,
          start,
          end,
          effectiveDelta: end,
          fill: step.color ?? (end < 0 ? "var(--danger)" : "var(--success)"),
        }
      }

      const eff = enabled ? step.delta : 0
      const start = running
      const end = running + eff
      running = end
      minV = Math.min(minV, start, end)
      maxV = Math.max(maxV, start, end)
      return {
        ...step,
        enabled,
        start,
        end,
        effectiveDelta: eff,
        fill:
          step.color ??
          (step.kind === "outflow"
            ? "var(--danger)"
            : "var(--foreground)"),
      }
    })

    // 给顶部/底部数值标签留出安全余量
    const paddedMin = minV < 0 ? minV * 1.18 : 0
    const paddedMax = maxV > 0 ? maxV * 1.18 : 10
    const axis = computeSignedAxisTicks(paddedMin, paddedMax, 3)

    return { items, axis }
  }, [steps])

  const plotW = Math.max(80, svgW - PAD.l - PAD.r)
  const plotH = Math.max(60, svgH - PAD.t - PAD.b)
  const span = computed.axis.max - computed.axis.min || 1
  const sy = (v: number) => PAD.t + plotH - ((v - computed.axis.min) / span) * plotH

  const colW = computed.items.length > 0 ? plotW / computed.items.length : plotW
  const barW = Math.min(46, Math.max(18, colW * 0.5))
  const hovered = hoveredIdx != null ? computed.items[hoveredIdx] ?? null : null

  return (
    <div className={cn("space-y-1.5", className)}>
      <div
        ref={hostRef}
        className={cn("w-full select-none", heightClass)}
        onPointerLeave={() => setHoveredIdx(null)}
      >
        <svg
          viewBox={`0 0 ${svgW} ${svgH}`}
          className="block size-full overflow-visible"
          role="img"
          aria-label={ariaLabel}
        >
          {/* 水平标尺线与粗 $0 水位线 */}
          {computed.axis.ticks.map((tick) => {
            const y = sy(tick)
            const isZero = Math.abs(tick) < 1e-6
            return (
              <g key={`wf-t-${tick}`}>
                <line
                  x1={PAD.l}
                  y1={y}
                  x2={svgW - PAD.r}
                  y2={y}
                  stroke={isZero ? "var(--foreground)" : "var(--border)"}
                  strokeOpacity={isZero ? 0.48 : 0.5}
                  strokeWidth={isZero ? 1.1 : 1}
                  strokeDasharray={isZero ? undefined : "2 4"}
                />
                <text
                  x={PAD.l - 7}
                  y={y + 3.5}
                  textAnchor="end"
                  fontSize="10.5"
                  fontFamily="var(--font-mono, monospace)"
                  fill={tick < 0 ? "var(--danger)" : "var(--muted-foreground)"}
                >
                  {formatKineticAxisMoney(tick)}
                </text>
              </g>
            )
          })}

          {/* 阶梯虚线引导桥 */}
          {computed.items.map((item, idx) => {
            if (idx >= computed.items.length - 1) return null
            const cx = PAD.l + idx * colW + colW / 2
            const nextLeft = PAD.l + (idx + 1) * colW + colW / 2 - barW / 2
            const yEnd = sy(item.end)
            return (
              <line
                key={`wf-c-${item.id}`}
                x1={cx + barW / 2}
                y1={yEnd}
                x2={nextLeft}
                y2={yEnd}
                stroke="var(--muted-foreground)"
                strokeOpacity="0.42"
                strokeDasharray="2 3"
              />
            )
          })}

          {/* 弹性瀑布柱 */}
          {computed.items.map((item, idx) => {
            const cx = PAD.l + idx * colW + colW / 2
            const yTop = sy(Math.max(item.start, item.end))
            const yBot = sy(Math.min(item.start, item.end))
            const isZeroStep = Math.abs(item.effectiveDelta) < 0.005
            const h = Math.max(isZeroStep ? 2.5 : 4.5, yBot - yTop)
            const hot = hoveredIdx === idx
            const dimmed = hoveredIdx != null && !hot
            const placeBelow = item.effectiveDelta < 0 && yBot + 18 <= svgH - 18
            const valY =
              item.effectiveDelta >= 0
                ? Math.max(13, yTop - 6)
                : placeBelow
                  ? yBot + 6
                  : Math.max(13, yTop - 6)

            return (
              <g
                key={item.id}
                onPointerEnter={() => setHoveredIdx(idx)}
                style={{ cursor: "pointer" }}
              >
                <rect
                  className="ops-wf-bar"
                  x={cx - barW / 2}
                  y={isZeroStep ? yTop - 1.25 : yTop}
                  width={barW}
                  height={h}
                  rx={4.5}
                  fill={isZeroStep ? "var(--border)" : item.fill}
                  fillOpacity={
                    dimmed
                      ? 0.35
                      : isZeroStep
                        ? 0.65
                        : item.kind === "outflow"
                          ? 0.8
                          : 0.9
                  }
                  style={{
                    filter: hot && !isZeroStep ? `drop-shadow(0 0 6px ${item.fill})` : "none",
                  }}
                />
                <text
                  x={cx}
                  y={valY}
                  textAnchor="middle"
                  dominantBaseline={placeBelow ? "hanging" : "auto"}
                  fontSize="10.5"
                  fontFamily="var(--font-mono, monospace)"
                  fontWeight={hot || item.kind === "total" ? "600" : "500"}
                  fill={
                    isZeroStep
                      ? "var(--muted-foreground)"
                      : item.effectiveDelta < 0
                        ? "var(--ops-status-danger-fg, var(--danger))"
                        : item.kind === "total"
                          ? "var(--ops-status-success-fg, var(--success))"
                          : "var(--foreground)"
                  }
                  opacity={dimmed ? 0.45 : isZeroStep ? 0.65 : 1}
                >
                  {formatSignedShort(item.effectiveDelta)}
                </text>
                <text
                  x={cx}
                  y={svgH - 5}
                  textAnchor="middle"
                  fontSize="10.5"
                  fill={hot ? "var(--foreground)" : "var(--muted-foreground)"}
                  fontWeight={hot ? "500" : "400"}
                >
                  {item.label}
                </text>
              </g>
            )
          })}
        </svg>
      </div>

      {/* 固定高度单步明细微行：静息/悬停严格等高 28px，零卡片跳动、无浮窗遮挡 */}
      <div
        data-slot="waterfall-footer"
        className={cn(
          "ops-chart-detail flex h-10 items-center justify-between gap-3 overflow-hidden px-3.5 ops-text-2xs",
          hovered ? "ops-chart-detail-active" : "text-muted-foreground",
        )}
        data-ui-spotlight="soft"
      >
        {hovered ? (
          <>
            <span className="min-w-0 truncate text-[12.5px] font-semibold tracking-[-0.01em] text-foreground">
              {hovered.label}
              {!hovered.enabled ? <span className="ml-1.5 text-muted-foreground">（当前口径未计入）</span> : null}
            </span>
            <span className="shrink-0 whitespace-nowrap font-mono text-muted-foreground tabular-nums">
              {hovered.kind === "total"
                ? `最终净结余 ${money(hovered.end, { precise: true })}`
                : `${hovered.effectiveDelta >= 0 ? "+" : ""}${money(hovered.effectiveDelta, { precise: true })} → 累计 ${money(hovered.end, { precise: true })}`}
            </span>
          </>
        ) : (
          <>
            <span className="min-w-0 truncate">悬停柱体查看分步累计</span>
            <span className="shrink-0 whitespace-nowrap font-mono tabular-nums">点击上方口径即时联动</span>
          </>
        )}
      </div>
    </div>
  )
})
