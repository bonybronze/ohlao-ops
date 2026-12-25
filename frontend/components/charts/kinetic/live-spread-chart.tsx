"use client"

import {
  memo,
  useCallback,
  useEffect,
  useId,
  useMemo,
  useRef,
  useState,
  type KeyboardEvent,
  type PointerEvent,
  type ReactNode,
} from "react"
import { computeNiceAxisTicks } from "@ai-design-system/effects"
import { money } from "@/lib/format"
import { cn } from "@/lib/utils"
import {
  formatKineticAxisMoney,
  KineticCard,
  monotoneBezierPath,
  prefersReducedMotion,
  resampleToSlots,
  RollingNumber,
  sampleSmoothValue,
} from "./kinetic-primitives"

export interface LiveSpreadPoint {
  label: string
  primary: number
  secondary: number
  /** 可选：该点对应的净值（默认 primary - secondary） */
  spread?: number
  /** 可选：该点毛利率（0..1） */
  marginRate?: number | null
  /** 可选：是否标注异常/两账有差红环 */
  alert?: boolean
  /** 可选：副注（如渠道/外购拆分） */
  hint?: string
}

export interface LiveSpreadSummaryStat {
  label: string
  value: string
  hint?: string
  tone?: "default" | "success" | "danger" | "warning" | "muted"
}

export interface UiLiveSpreadChartProps {
  title: string
  subtitle?: string
  badgeText?: string
  headerExtra?: ReactNode
  points: ReadonlyArray<LiveSpreadPoint>
  /**
   * - `spread`：同量纲双线差值带（绿色盈利带 + 红色倒挂带 + 顶栏实时滚动报数）
   * - `dual-axis`：异量纲双轴平滑曲线（各自独立缩放，不强行夹差值带；适合首页余额 vs 日成本）
   */
  mode?: "spread" | "dual-axis"
  primaryLabel?: string
  secondaryLabel?: string
  spreadLabel?: string
  primaryColor?: string
  secondaryColor?: string
  /** 静息态（未悬停）的顶部汇总统计，覆盖默认计算 */
  restStats?: ReadonlyArray<LiveSpreadSummaryStat>
  /** 悬停态自定义统计生成器（dual-axis 模式尤其适用） */
  formatScrubStats?: (point: {
    label: string
    primary: number
    secondary: number
    nearest: LiveSpreadPoint
  }) => ReadonlyArray<LiveSpreadSummaryStat>
  showToggles?: boolean
  emptyText?: string
  heightClass?: string
  className?: string
}

const SAMPLE_N = 28
const DEFAULT_VB_W = 720
const DEFAULT_VB_H = 216
const PAD = { l: 48, r: 12, t: 16, b: 28 }
const DUAL_PAD_R = 48

function toneColorClass(tone?: LiveSpreadSummaryStat["tone"]) {
  switch (tone) {
    case "success":
      return "text-success "
    case "danger":
      return "text-danger"
    case "warning":
      return "text-warning"
    case "muted":
      return "text-muted-foreground"
    default:
      return "text-foreground"
  }
}

export const UiLiveSpreadChart = memo(function UiLiveSpreadChart({
  title,
  subtitle,
  badgeText,
  headerExtra,
  points,
  mode = "spread",
  primaryLabel = "客户收入",
  secondaryLabel = "总成本",
  spreadLabel = "净毛利",
  primaryColor = "var(--brand)",
  secondaryColor = "var(--muted-foreground)",
  restStats,
  formatScrubStats,
  showToggles = true,
  emptyText = "所选周期内暂无趋势数据。",
  heightClass = "h-[168px]",
  className,
}: UiLiveSpreadChartProps) {
  const uid = useId().replace(/:/g, "")
  const stageRef = useRef<HTMLDivElement | null>(null)
  const [stageSize, setStageSize] = useState({ width: DEFAULT_VB_W, height: DEFAULT_VB_H })
  const [showRibbon, setShowRibbon] = useState(true)
  const [showSecondary, setShowSecondary] = useState(true)

  useEffect(() => {
    const el = stageRef.current
    if (!el || typeof ResizeObserver === "undefined") return
    const sync = () => {
      const w = Math.round(el.clientWidth)
      const h = Math.round(el.clientHeight)
      if (w >= 120 && h >= 80) {
        setStageSize((prev) => (prev.width === w && prev.height === h ? prev : { width: w, height: h }))
      }
    }
    sync()
    const ro = new ResizeObserver(sync)
    ro.observe(el)
    return () => ro.disconnect()
  }, [points.length])

  const svgW = stageSize.width
  const svgH = stageSize.height

  const [scrubState, setScrubState] = useState<{
    active: boolean
    u: number
    primary: number
    secondary: number
    nearestIdx: number
  }>({
    active: false,
    u: 0,
    primary: 0,
    secondary: 0,
    nearestIdx: 0,
  })

  const padR = mode === "dual-axis" ? DUAL_PAD_R : PAD.r
  const plotW = Math.max(80, svgW - PAD.l - padR)
  const plotH = Math.max(60, svgH - PAD.t - PAD.b)

  const rawPrimary = useMemo(() => points.map((p) => (Number.isFinite(p.primary) ? p.primary : 0)), [points])
  const rawSecondary = useMemo(() => points.map((p) => (Number.isFinite(p.secondary) ? p.secondary : 0)), [points])

  // 计算干净的 Y 轴刻度域
  const { primaryDomain, secondaryDomain } = useMemo(() => {
    if (points.length === 0) {
      return {
        primaryDomain: { min: 0, max: 10, ticks: [0, 5, 10] },
        secondaryDomain: { min: 0, max: 10, ticks: [0, 5, 10] },
      }
    }
    if (mode === "spread") {
      const peak = Math.max(0, ...rawPrimary, ...rawSecondary)
      const axis = computeNiceAxisTicks(peak > 0 ? peak * 1.08 : 10, 0, 4)
      return { primaryDomain: axis, secondaryDomain: axis }
    }
    const pPeak = Math.max(0, ...rawPrimary)
    const sPeak = Math.max(0, ...rawSecondary)
    return {
      primaryDomain: computeNiceAxisTicks(pPeak > 0 ? pPeak * 1.08 : 10, 0, 4),
      secondaryDomain: computeNiceAxisTicks(sPeak > 0 ? sPeak * 1.12 : 10, 0, 4),
    }
  }, [mode, points.length, rawPrimary, rawSecondary])

  const targetSlots = useMemo(
    () => ({
      p: resampleToSlots(rawPrimary, SAMPLE_N),
      s: resampleToSlots(rawSecondary, SAMPLE_N),
    }),
    [rawPrimary, rawSecondary],
  )

  // 按需驱动的阻尼弹簧曲线形变 + 磁吸游标（稳态 0% CPU 空转）
  const [renderedSlots, setRenderedSlots] = useState(targetSlots)
  const animRef = useRef<{
    currP: number[]
    currS: number[]
    velP: number[]
    velS: number[]
    targetP: number[]
    targetS: number[]
    scrubActive: boolean
    scrubTargetU: number
    scrubCurrU: number
    scrubVelU: number
    rafId: number
  }>({
    currP: [...targetSlots.p],
    currS: [...targetSlots.s],
    velP: new Array(SAMPLE_N).fill(0),
    velS: new Array(SAMPLE_N).fill(0),
    targetP: [...targetSlots.p],
    targetS: [...targetSlots.s],
    scrubActive: false,
    scrubTargetU: 0,
    scrubCurrU: 0,
    scrubVelU: 0,
    rafId: 0,
  })

  const scrubLineRef = useRef<SVGLineElement | null>(null)
  const scrubSpanRef = useRef<SVGLineElement | null>(null)
  const scrubPrimaryDotRef = useRef<SVGCircleElement | null>(null)
  const scrubPrimaryHaloRef = useRef<SVGCircleElement | null>(null)
  const scrubSecondaryDotRef = useRef<SVGCircleElement | null>(null)
  const scrubGroupRef = useRef<SVGGElement | null>(null)

  const syPrimary = useCallback(
    (v: number) => {
      const span = primaryDomain.max - primaryDomain.min || 1
      const ratio = (v - primaryDomain.min) / span
      return PAD.t + plotH - Math.max(0, Math.min(1.02, ratio)) * plotH
    },
    [plotH, primaryDomain.max, primaryDomain.min],
  )

  const sySecondary = useCallback(
    (v: number) => {
      const span = secondaryDomain.max - secondaryDomain.min || 1
      const ratio = (v - secondaryDomain.min) / span
      return PAD.t + plotH - Math.max(0, Math.min(1.02, ratio)) * plotH
    },
    [plotH, secondaryDomain.max, secondaryDomain.min],
  )

  const paintScrubberDom = useCallback(
    (u: number, pArr: ReadonlyArray<number>, sArr: ReadonlyArray<number>) => {
      const g = scrubGroupRef.current
      if (!g) return
      const clampedU = Math.max(0, Math.min(1, u))
      const x = PAD.l + clampedU * plotW
      const idxFloat = clampedU * (SAMPLE_N - 1)
      const pVal = sampleSmoothValue(pArr, idxFloat)
      const sVal = sampleSmoothValue(sArr, idxFloat)
      const yp = syPrimary(pVal)
      const ys = sySecondary(sVal)
      const isNeg = mode === "spread" && pVal < sVal - 1e-6

      g.setAttribute("opacity", "1")
      if (scrubLineRef.current) {
        scrubLineRef.current.setAttribute("x1", x.toFixed(1))
        scrubLineRef.current.setAttribute("x2", x.toFixed(1))
      }
      if (scrubSpanRef.current) {
        if (mode === "spread") {
          scrubSpanRef.current.setAttribute("opacity", "1")
          scrubSpanRef.current.setAttribute("x1", x.toFixed(1))
          scrubSpanRef.current.setAttribute("x2", x.toFixed(1))
          scrubSpanRef.current.setAttribute("y1", yp.toFixed(1))
          scrubSpanRef.current.setAttribute("y2", ys.toFixed(1))
          scrubSpanRef.current.setAttribute("stroke", isNeg ? "var(--danger)" : "var(--success)")
        } else {
          scrubSpanRef.current.setAttribute("opacity", "0")
        }
      }
      if (scrubPrimaryDotRef.current) {
        scrubPrimaryDotRef.current.setAttribute("cx", x.toFixed(1))
        scrubPrimaryDotRef.current.setAttribute("cy", yp.toFixed(1))
        scrubPrimaryDotRef.current.setAttribute("fill", isNeg ? "var(--danger)" : primaryColor)
      }
      if (scrubPrimaryHaloRef.current) {
        scrubPrimaryHaloRef.current.setAttribute("cx", x.toFixed(1))
        scrubPrimaryHaloRef.current.setAttribute("cy", yp.toFixed(1))
        scrubPrimaryHaloRef.current.setAttribute("fill", isNeg ? "var(--danger)" : primaryColor)
      }
      if (scrubSecondaryDotRef.current) {
        scrubSecondaryDotRef.current.setAttribute("cx", x.toFixed(1))
        scrubSecondaryDotRef.current.setAttribute("cy", ys.toFixed(1))
        scrubSecondaryDotRef.current.setAttribute("opacity", showSecondary ? "1" : "0")
      }
    },
    [mode, plotW, primaryColor, showSecondary, syPrimary, sySecondary],
  )

  const startPhysicsLoop = useCallback(() => {
    const st = animRef.current
    if (st.rafId || typeof requestAnimationFrame !== "function") return

    const step = () => {
      st.rafId = 0
      const stiffness = 0.16
      const damping = 0.72
      let curveMoving = false

      for (let i = 0; i < SAMPLE_N; i += 1) {
        const dp = st.targetP[i] - st.currP[i]
        st.velP[i] = (st.velP[i] + dp * stiffness) * damping
        st.currP[i] += st.velP[i]

        const ds = st.targetS[i] - st.currS[i]
        st.velS[i] = (st.velS[i] + ds * stiffness) * damping
        st.currS[i] += st.velS[i]

        if (
          Math.abs(st.velP[i]) > 0.004 ||
          Math.abs(dp) > 0.008 ||
          Math.abs(st.velS[i]) > 0.004 ||
          Math.abs(ds) > 0.008
        ) {
          curveMoving = true
        }
      }

      if (!curveMoving) {
        for (let i = 0; i < SAMPLE_N; i += 1) {
          st.currP[i] = st.targetP[i]
          st.currS[i] = st.targetS[i]
          st.velP[i] = 0
          st.velS[i] = 0
        }
      }

      setRenderedSlots({ p: [...st.currP], s: [...st.currS] })

      let scrubMoving = false
      if (st.scrubActive) {
        const force = (st.scrubTargetU - st.scrubCurrU) * 0.28
        st.scrubVelU = (st.scrubVelU + force) * 0.64
        st.scrubCurrU += st.scrubVelU
        if (Math.abs(st.scrubVelU) > 0.0005 || Math.abs(st.scrubTargetU - st.scrubCurrU) > 0.0008) {
          scrubMoving = true
        } else {
          st.scrubCurrU = st.scrubTargetU
          st.scrubVelU = 0
        }
        paintScrubberDom(st.scrubCurrU, st.currP, st.currS)
      }

      if (curveMoving || scrubMoving) {
        st.rafId = requestAnimationFrame(step)
      }
    }

    st.rafId = requestAnimationFrame(step)
  }, [paintScrubberDom])

  // 当数据变化时平滑弹簧形变到新曲线（reduced motion / jsdom 直接落位）
  useEffect(() => {
    const st = animRef.current
    st.targetP = [...targetSlots.p]
    st.targetS = [...targetSlots.s]

    if (prefersReducedMotion() || typeof requestAnimationFrame !== "function" || points.length <= 1) {
      st.currP = [...targetSlots.p]
      st.currS = [...targetSlots.s]
      st.velP.fill(0)
      st.velS.fill(0)
      setRenderedSlots({ p: [...targetSlots.p], s: [...targetSlots.s] })
      return
    }
    startPhysicsLoop()
  }, [points.length, startPhysicsLoop, targetSlots])

  useEffect(() => {
    const st = animRef.current
    return () => {
      if (st.rafId && typeof cancelAnimationFrame === "function") {
        cancelAnimationFrame(st.rafId)
        st.rafId = 0
      }
    }
  }, [])

  const updateScrubTarget = useCallback(
    (u: number, snap = false) => {
      if (points.length === 0) return
      const clampedU = Math.max(0, Math.min(1, u))
      const st = animRef.current
      if (!st.scrubActive || snap || prefersReducedMotion()) {
        st.scrubCurrU = clampedU
        st.scrubVelU = 0
      }
      st.scrubActive = true
      st.scrubTargetU = clampedU

      const nearestIdx =
        points.length === 1 ? 0 : Math.round(clampedU * (points.length - 1))
      const nearest = points[nearestIdx]
      const primary =
        points.length <= 2
          ? nearest.primary
          : sampleSmoothValue(rawPrimary, clampedU * (points.length - 1))
      const secondary =
        points.length <= 2
          ? nearest.secondary
          : sampleSmoothValue(rawSecondary, clampedU * (points.length - 1))

      paintScrubberDom(st.scrubCurrU, st.currP, st.currS)
      if (!snap && !prefersReducedMotion()) {
        startPhysicsLoop()
      }

      setScrubState((prev) => {
        if (
          prev.active &&
          prev.nearestIdx === nearestIdx &&
          Math.abs(prev.primary - primary) < 0.0005 &&
          Math.abs(prev.secondary - secondary) < 0.0005
        ) {
          return prev
        }
        return {
          active: true,
          u: clampedU,
          primary,
          secondary,
          nearestIdx,
        }
      })
    },
    [paintScrubberDom, points, rawPrimary, rawSecondary, startPhysicsLoop],
  )

  const handlePointerMove = useCallback(
    (event: PointerEvent<HTMLDivElement>) => {
      const box = stageRef.current?.getBoundingClientRect()
      if (!box || box.width <= 0 || points.length === 0) return
      const svgX = ((event.clientX - box.left) / box.width) * svgW
      const u = (svgX - PAD.l) / plotW
      updateScrubTarget(u)
    },
    [plotW, points.length, svgW, updateScrubTarget],
  )

  const handlePointerLeave = useCallback(() => {
    animRef.current.scrubActive = false
    if (scrubGroupRef.current) {
      scrubGroupRef.current.setAttribute("opacity", "0")
    }
    setScrubState((prev) => (prev.active ? { ...prev, active: false } : prev))
  }, [])

  const handleKeyDown = useCallback(
    (event: KeyboardEvent<HTMLDivElement>) => {
      if (points.length === 0) return
      if (event.key === "Escape") {
        handlePointerLeave()
        return
      }
      if (event.key !== "ArrowLeft" && event.key !== "ArrowRight") return
      event.preventDefault()
      const currentIdx = scrubState.active ? scrubState.nearestIdx : points.length - 1
      const delta = event.key === "ArrowRight" ? 1 : -1
      const nextIdx = Math.max(0, Math.min(points.length - 1, currentIdx + delta))
      const u = points.length === 1 ? 0.5 : nextIdx / (points.length - 1)
      updateScrubTarget(u, true)
    },
    [handlePointerLeave, points.length, scrubState.active, scrubState.nearestIdx, updateScrubTarget],
  )

  // 计算平滑曲线与双裁剪毛利差值带路径
  const geometry = useMemo(() => {
    if (points.length === 0) {
      return {
        primaryPath: "",
        secondaryPath: "",
        primaryAreaPath: "",
        bandPath: "",
        clipAbovePath: "",
        clipBelowPath: "",
        singlePoint: null as { x: number; yp: number; ys: number } | null,
        alertMarkers: [] as Array<{ x: number; y: number; label: string }>,
      }
    }

    if (points.length === 1) {
      const cx = PAD.l + plotW / 2
      const yp = syPrimary(points[0].primary)
      const ys = sySecondary(points[0].secondary)
      return {
        primaryPath: "",
        secondaryPath: "",
        primaryAreaPath: "",
        bandPath: "",
        clipAbovePath: "",
        clipBelowPath: "",
        singlePoint: { x: cx, yp, ys },
        alertMarkers: points[0].alert ? [{ x: cx, y: yp, label: points[0].label }] : [],
      }
    }

    const pPts = renderedSlots.p.map((v, i) => ({
      x: PAD.l + (i / (SAMPLE_N - 1)) * plotW,
      y: syPrimary(v),
    }))
    const sPts = renderedSlots.s.map((v, i) => ({
      x: PAD.l + (i / (SAMPLE_N - 1)) * plotW,
      y: sySecondary(v),
    }))

    const primaryPath = monotoneBezierPath(pPts)
    const secondaryPath = monotoneBezierPath(sPts)
    const xEnd = PAD.l + plotW
    const yBottom = PAD.t + plotH

    const primaryAreaPath = `${primaryPath} L ${xEnd.toFixed(2)} ${yBottom.toFixed(2)} L ${PAD.l.toFixed(2)} ${yBottom.toFixed(2)} Z`

    const sRevPath = monotoneBezierPath([...sPts].reverse()).replace(/^M/, "L")
    const bandPath = `${primaryPath} ${sRevPath} Z`
    const clipAbovePath = `${secondaryPath} L ${xEnd.toFixed(2)} ${PAD.t.toFixed(2)} L ${PAD.l.toFixed(2)} ${PAD.t.toFixed(2)} Z`
    const clipBelowPath = `${secondaryPath} L ${xEnd.toFixed(2)} ${yBottom.toFixed(2)} L ${PAD.l.toFixed(2)} ${yBottom.toFixed(2)} Z`

    const alertMarkers: Array<{ x: number; y: number; label: string }> = []
    points.forEach((pt, idx) => {
      if (!pt.alert) return
      const x = PAD.l + (idx / (points.length - 1)) * plotW
      alertMarkers.push({ x, y: syPrimary(pt.primary), label: pt.label })
    })

    return {
      primaryPath,
      secondaryPath,
      primaryAreaPath,
      bandPath,
      clipAbovePath,
      clipBelowPath,
      singlePoint: null,
      alertMarkers,
    }
  }, [plotH, plotW, points, renderedSlots.p, renderedSlots.s, syPrimary, sySecondary])

  // 默认周期汇总读数 vs 实时游标追焦读数
  const headerDisplay = useMemo(() => {
    if (points.length === 0) {
      return {
        pill: subtitle || "暂无数据",
        stats: restStats ?? [],
      }
    }

    if (scrubState.active) {
      const nearest = points[scrubState.nearestIdx] ?? points[0]
      if (formatScrubStats) {
        return {
          pill: `${nearest.label} · 游标追焦`,
          stats: formatScrubStats({
            label: nearest.label,
            primary: scrubState.primary,
            secondary: scrubState.secondary,
            nearest,
          }),
        }
      }
      const pVal = points.length <= 2 ? nearest.primary : scrubState.primary
      const sVal = points.length <= 2 ? nearest.secondary : scrubState.secondary
      const net = pVal - sVal
      const marginPct = pVal > 0 ? (net / pVal) * 100 : null
      return {
        pill: `${nearest.label}${nearest.alert ? " · 两账有差" : " · 实时追焦"}`,
        stats: [
          { label: primaryLabel, value: money(pVal), tone: "default" as const },
          {
            label: secondaryLabel,
            value: money(sVal),
            hint: nearest.hint,
            tone: "muted" as const,
          },
          {
            label: spreadLabel,
            value: `${net >= 0 ? "+" : ""}${money(net)}`,
            hint: marginPct != null ? `毛利率 ${marginPct.toFixed(1)}%` : undefined,
            tone: net < 0 ? ("danger" as const) : ("success" as const),
          },
        ],
      }
    }

    if (restStats) {
      return {
        pill: subtitle || "划过曲线追焦单日",
        stats: restStats,
      }
    }

    const totalP = points.reduce((sum, pt) => sum + pt.primary, 0)
    const totalS = points.reduce((sum, pt) => sum + pt.secondary, 0)
    const totalNet = points.reduce((sum, pt) => sum + (pt.spread ?? pt.primary - pt.secondary), 0)
    const rate = totalP > 0 ? (totalNet / totalP) * 100 : null
    return {
      pill: points.length > 1 ? `累计 ${points.length} 日 · 划过曲线追焦` : `${points[0].label} 单日快照`,
      stats: [
        { label: primaryLabel, value: money(totalP), tone: "default" as const },
        { label: secondaryLabel, value: money(totalS), tone: "muted" as const },
        {
          label: spreadLabel,
          value: `${totalNet >= 0 ? "+" : ""}${money(totalNet)}`,
          hint: rate != null ? `毛利率 ${rate.toFixed(1)}%` : undefined,
          tone: totalNet < 0 ? ("danger" as const) : ("success" as const),
        },
      ],
    }
  }, [
    formatScrubStats,
    points,
    primaryLabel,
    restStats,
    scrubState.active,
    scrubState.nearestIdx,
    scrubState.primary,
    scrubState.secondary,
    secondaryLabel,
    spreadLabel,
    subtitle,
  ])

  const xLabels = useMemo(() => {
    if (points.length === 0) return []
    if (points.length === 1) {
      return [{ x: PAD.l + plotW / 2, label: points[0].label }]
    }
    const minMidGap = 92
    const minEdgeGap = 118
    const maxLabels = Math.max(2, Math.min(7, Math.floor(plotW / minMidGap) + 1))
    const step = Math.max(1, Math.ceil((points.length - 1) / (maxLabels - 1)))
    const lastX = PAD.l + plotW
    const items: Array<{ x: number; label: string }> = []
    for (let i = 0; i < points.length; i += 1) {
      const x = PAD.l + (i / (points.length - 1)) * plotW
      const isLast = i === points.length - 1
      if (i === 0) {
        items.push({ x, label: points[i].label })
        continue
      }
      if (isLast) {
        while (items.length > 1 && lastX - items[items.length - 1].x < minEdgeGap) {
          items.pop()
        }
        items.push({ x, label: points[i].label })
        continue
      }
      const prevX = items[items.length - 1].x
      const requiredPrevGap = items.length === 1 ? minEdgeGap : minMidGap
      if (i % step === 0 && x - prevX >= requiredPrevGap && lastX - x >= minEdgeGap) {
        items.push({ x, label: points[i].label })
      }
    }
    return items
  }, [plotW, points])

  return (
    <KineticCard className={cn("h-full min-h-0", className)}>
      <div className="flex h-11 shrink-0 flex-nowrap items-center justify-between gap-2 overflow-hidden border-b border-border/65 px-5">
        <div className="flex min-w-0 flex-1 items-baseline gap-2">
          <h3 className="shrink-0 text-[13px] font-medium tracking-[-0.01em] text-foreground">{title}</h3>
          <span className="hidden truncate ops-text-2xs text-muted-foreground sm:inline">
            {headerDisplay.pill}
          </span>
        </div>
        <div className="flex shrink-0 flex-nowrap items-center gap-1.5">
          {showToggles && points.length > 1 ? (
            <>
              {mode === "spread" ? (
                <button
                  type="button"
                  aria-pressed={showRibbon}
                  onClick={() => setShowRibbon((v) => !v)}
                  className={cn(
                    "ops-tactile-chip inline-flex items-center gap-1 ops-radius border px-2 py-0.5 ops-text-2xs transition-colors",
                    showRibbon
                      ? "border-border/80 bg-muted/45 text-foreground"
                      : "border-border/50 bg-transparent text-muted-foreground/75 hover:border-border/80 hover:text-foreground",
                  )}
                >
                  <span className="size-1.5 rounded-full bg-success/80" aria-hidden="true" />
                  差值带
                </button>
              ) : null}
              <button
                type="button"
                aria-pressed={showSecondary}
                onClick={() => setShowSecondary((v) => !v)}
                className={cn(
                  "ops-tactile-chip inline-flex items-center gap-1 ops-radius border px-2 py-0.5 ops-text-2xs transition-colors",
                  showSecondary
                    ? "border-border/80 bg-muted/45 text-foreground"
                    : "border-border/50 bg-transparent text-muted-foreground/75 hover:border-border/80 hover:text-foreground",
                )}
              >
                <span
                  className="h-[1.5px] w-2.5 rounded-full"
                  style={{ background: secondaryColor }}
                  aria-hidden="true"
                />
                {secondaryLabel}
              </button>
            </>
          ) : null}
          {badgeText ? (
            <span className="font-mono ops-text-2xs text-muted-foreground tabular-nums">{badgeText}</span>
          ) : null}
          {headerExtra}
        </div>
      </div>

      <div className="flex min-h-0 flex-1 flex-col justify-between gap-2 px-5 py-3">
        {headerDisplay.stats.length > 0 ? (
          <div className="flex h-[42px] shrink-0 flex-nowrap items-end gap-x-5 overflow-hidden">
            {headerDisplay.stats.map((stat, idx) => (
              <div key={stat.label} className={cn("min-w-0", idx === 0 && "shrink-0")}>
                <p className="truncate whitespace-nowrap ops-text-2xs leading-[15px] text-muted-foreground">
                  {stat.label}
                </p>
                <div className="mt-1 flex h-[22px] items-center gap-1.5 whitespace-nowrap">
                  <RollingNumber
                    value={stat.value}
                    instant={scrubState.active}
                    className={cn(
                      "shrink-0 tracking-[-0.03em]",
                      idx === 0 ? "text-[1.15rem] font-semibold" : "text-base font-medium",
                      toneColorClass(stat.tone),
                    )}
                  />
                  {stat.hint ? (
                    <span className="max-w-[180px] truncate font-mono ops-text-2xs leading-none text-muted-foreground tabular-nums">
                      {stat.hint}
                    </span>
                  ) : null}
                </div>
              </div>
            ))}
          </div>
        ) : null}

        {points.length === 0 ? (
          <div className={cn("flex w-full items-center justify-center text-xs text-muted-foreground", heightClass)}>
            {emptyText}
          </div>
        ) : (
          <div
            ref={stageRef}
            tabIndex={0}
            role="region"
            aria-label={`${title} 交互趋势图，支持指针划过或方向键逐日查看`}
            onPointerMove={handlePointerMove}
            onPointerLeave={handlePointerLeave}
            onKeyDown={handleKeyDown}
            className={cn(
              "relative w-full min-h-0 flex-1 select-none touch-none cursor-crosshair focus-visible:outline-none focus-visible:ring-1 focus-visible:ring-[var(--ops-state-focus)] rounded-md",
              heightClass,
            )}
          >
            <svg
              viewBox={`0 0 ${svgW} ${svgH}`}
              className="block h-full w-full overflow-visible"
            >
              <defs>
                <linearGradient id={`${uid}-pos`} x1="0" y1="0" x2="0" y2="1">
                  <stop offset="0%" stopColor="var(--success)" stopOpacity="0.24" />
                  <stop offset="100%" stopColor="var(--success)" stopOpacity="0.03" />
                </linearGradient>
                <linearGradient id={`${uid}-neg`} x1="0" y1="0" x2="0" y2="1">
                  <stop offset="0%" stopColor="var(--danger)" stopOpacity="0.28" />
                  <stop offset="100%" stopColor="var(--danger)" stopOpacity="0.05" />
                </linearGradient>
                <linearGradient id={`${uid}-area`} x1="0" y1="0" x2="0" y2="1">
                  <stop offset="0%" stopColor={primaryColor} stopOpacity="0.16" />
                  <stop offset="100%" stopColor={primaryColor} stopOpacity="0.01" />
                </linearGradient>
                {mode === "spread" ? (
                  <>
                    <clipPath id={`${uid}-clip-above`}>
                      <path d={geometry.clipAbovePath} />
                    </clipPath>
                    <clipPath id={`${uid}-clip-below`}>
                      <path d={geometry.clipBelowPath} />
                    </clipPath>
                  </>
                ) : null}
              </defs>

              {/* 水平发丝网格与左 Y 轴刻度 */}
              {primaryDomain.ticks.map((tick) => {
                const y = syPrimary(tick)
                return (
                  <g key={`py-${tick}`}>
                    <line
                      x1={PAD.l}
                      y1={y}
                      x2={svgW - padR}
                      y2={y}
                      stroke="var(--border)"
                      strokeOpacity={tick === 0 ? 0.85 : 0.55}
                      strokeDasharray={tick === 0 ? undefined : "2 4"}
                    />
                    <text
                      x={0}
                      y={y + 3.5}
                      textAnchor="start"
                      fontSize="12"
                      fontFamily="var(--font-mono, monospace)"
                      fill="var(--muted-foreground)"
                    >
                      {formatKineticAxisMoney(tick)}
                    </text>
                  </g>
                )
              })}

              {/* dual-axis 模式下的右 Y 轴刻度 */}
              {mode === "dual-axis" && showSecondary
                ? secondaryDomain.ticks.map((tick) => {
                    const y = sySecondary(tick)
                    return (
                      <text
                        key={`sy-${tick}`}
                        x={svgW}
                        y={y + 3.5}
                        textAnchor="end"
                        fontSize="12"
                        fontFamily="var(--font-mono, monospace)"
                        fill="var(--muted-foreground)"
                        opacity="0.8"
                      >
                        {formatKineticAxisMoney(tick)}
                      </text>
                    )
                  })
                : null}

              {/* 曲线主体 */}
              {geometry.singlePoint ? (
                <g>
                  <line
                    x1={geometry.singlePoint.x}
                    y1={geometry.singlePoint.yp}
                    x2={geometry.singlePoint.x}
                    y2={geometry.singlePoint.ys}
                    stroke={
                      mode === "spread" && points[0].primary < points[0].secondary
                        ? "var(--danger)"
                        : "var(--success)"
                    }
                    strokeWidth="3"
                    strokeLinecap="round"
                  />
                  {showSecondary ? (
                    <circle
                      cx={geometry.singlePoint.x}
                      cy={geometry.singlePoint.ys}
                      r="4.5"
                      fill="var(--card)"
                      stroke={secondaryColor}
                      strokeWidth="2"
                    />
                  ) : null}
                  <circle
                    cx={geometry.singlePoint.x}
                    cy={geometry.singlePoint.yp}
                    r="5.5"
                    fill={primaryColor}
                    stroke="var(--card)"
                    strokeWidth="2"
                  />
                </g>
              ) : (
                <>
                  {mode === "spread" ? (
                    <g style={{ opacity: showRibbon ? 1 : 0, transition: "opacity 220ms ease" }}>
                      <path
                        d={geometry.bandPath}
                        fill={`url(#${uid}-pos)`}
                        clipPath={`url(#${uid}-clip-above)`}
                      />
                      <path
                        d={geometry.bandPath}
                        fill={`url(#${uid}-neg)`}
                        clipPath={`url(#${uid}-clip-below)`}
                      />
                    </g>
                  ) : (
                    <path d={geometry.primaryAreaPath} fill={`url(#${uid}-area)`} />
                  )}

                  <path
                    d={geometry.secondaryPath}
                    fill="none"
                    stroke={secondaryColor}
                    strokeWidth={mode === "dual-axis" ? 1.8 : 1.5}
                    strokeDasharray={mode === "dual-axis" ? "4 3" : "4 4"}
                    strokeOpacity={showSecondary ? (mode === "dual-axis" ? 0.85 : 0.72) : 0}
                    strokeLinecap="round"
                    style={{ transition: "stroke-opacity 220ms ease" }}
                  />

                  <path
                    className="ops-trend-line"
                    pathLength={1}
                    d={geometry.primaryPath}
                    fill="none"
                    stroke={primaryColor}
                    strokeWidth="2.3"
                    strokeLinecap="round"
                  />
                </>
              )}

              {/* 两账有差 / 异常日精准红环 */}
              {geometry.alertMarkers.map((m) => (
                <circle
                  key={`alert-${m.label}`}
                  cx={m.x}
                  cy={m.y}
                  r="4"
                  fill="var(--card)"
                  stroke="var(--danger)"
                  strokeWidth="2"
                />
              ))}

              {/* 磁吸弹簧滑标 */}
              <g ref={scrubGroupRef} opacity="0" style={{ pointerEvents: "none" }}>
                <line
                  ref={scrubLineRef}
                  x1={PAD.l}
                  y1={PAD.t}
                  x2={PAD.l}
                  y2={PAD.t + plotH}
                  stroke="var(--foreground)"
                  strokeOpacity="0.22"
                  strokeWidth="1"
                />
                <line
                  ref={scrubSpanRef}
                  x1={PAD.l}
                  y1={PAD.t}
                  x2={PAD.l}
                  y2={PAD.t}
                  stroke="var(--success)"
                  strokeWidth="3.2"
                  strokeLinecap="round"
                />
                <circle
                  ref={scrubSecondaryDotRef}
                  cx={PAD.l}
                  cy={PAD.t}
                  r="4.2"
                  fill="var(--card)"
                  stroke={secondaryColor}
                  strokeWidth="2"
                />
                <circle
                  ref={scrubPrimaryHaloRef}
                  cx={PAD.l}
                  cy={PAD.t}
                  r="9.5"
                  fill={primaryColor}
                  className="ops-scrub-halo"
                />
                <circle
                  ref={scrubPrimaryDotRef}
                  cx={PAD.l}
                  cy={PAD.t}
                  r="5"
                  fill={primaryColor}
                  stroke="var(--card)"
                  strokeWidth="2"
                />
              </g>

              {/* X 轴日期标签 */}
              {xLabels.map((item, idx) => (
                <text
                  key={`xl-${idx}-${item.label}`}
                  x={item.x}
                  y={svgH - 6}
                  textAnchor={
                    xLabels.length > 1 && idx === 0
                      ? "start"
                      : xLabels.length > 1 && idx === xLabels.length - 1
                        ? "end"
                        : "middle"
                  }
                  fontSize="12"
                  fontFamily="var(--font-mono, monospace)"
                  fill="var(--muted-foreground)"
                >
                  {item.label}
                </text>
              ))}
            </svg>
          </div>
        )}
      </div>
    </KineticCard>
  )
})
