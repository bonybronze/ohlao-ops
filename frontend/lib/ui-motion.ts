import { useEffect, type RefObject } from "react"

export interface DualSpringIndicatorOptions {
  selector?: string
  leadingStiffness?: number
  leadingDamping?: number
  trailingStiffness?: number
  trailingDamping?: number
  syncKey?: unknown
}

const indicatorMeasureMap = new WeakMap<HTMLElement, () => void>()

const DEFAULT_SELECTOR =
  '[data-state="active"], [aria-selected="true"], [aria-pressed="true"], [aria-current="page"]'

function clamp(v: number, a: number, b: number, fallback: number): number {
  return Number.isFinite(v) ? Math.min(b, Math.max(a, v)) : fallback
}

function springStep(
  pos: number,
  vel: number,
  target: number,
  stiffness: number,
  damping: number,
  dt: number,
): [number, number] {
  const acc = (target - pos) * stiffness - vel * damping
  const nextVel = vel + acc * dt
  return [pos + nextVel * dt, nextVel]
}

/**
 * 复用 @ai-design-system/effects v1.6.1 双弹簧物理滑块跟踪算法：
 * 移动方向前沿更刚性（420/28），后沿略缓跟（185/22），形成自然的微拉伸果冻惯性。
 * 在 prefers-reduced-motion 或无布局尺寸环境（如 jsdom）中安全降级。
 */
export function trackDualSpringIndicator(
  host: HTMLElement | null | undefined,
  options: DualSpringIndicatorOptions = {},
): () => void {
  if (!host || typeof window === "undefined") return () => {}

  const {
    selector = DEFAULT_SELECTOR,
    leadingStiffness = 420,
    leadingDamping = 28,
    trailingStiffness = 185,
    trailingDamping = 22,
  } = options

  const reduce = window.matchMedia?.("(prefers-reduced-motion: reduce)")
  let left = 0
  let right = 0
  let vLeft = 0
  let vRight = 0
  let targetLeft = 0
  let targetRight = 0
  let initialized = false
  let movingRight = true
  let rafId = 0
  let lastStamp = 0

  const paint = (x: number, y: number, w: number, h: number, visible: boolean) => {
    host.style.setProperty("--ui-tab-indicator-x", `${x.toFixed(2)}px`)
    host.style.setProperty("--ui-tab-indicator-y", `${y.toFixed(2)}px`)
    host.style.setProperty("--ui-tab-indicator-w", `${Math.max(0, w).toFixed(2)}px`)
    host.style.setProperty("--ui-tab-indicator-h", `${Math.max(0, h).toFixed(2)}px`)
    host.style.setProperty("--ui-tab-indicator-opacity", visible ? "1" : "0")
    if (visible) {
      host.dataset.indicatorReady = "true"
    } else {
      delete host.dataset.indicatorReady
    }
  }

  let currentY = 0
  let currentH = 0

  const snap = (l: number, r: number, y = currentY, h = currentH, visible = true) => {
    if (typeof cancelAnimationFrame === "function" && rafId) {
      cancelAnimationFrame(rafId)
    }
    rafId = 0
    lastStamp = 0
    left = targetLeft = l
    right = targetRight = r
    currentY = y
    currentH = h
    vLeft = 0
    vRight = 0
    paint(left, currentY, right - left, currentH, visible)
  }

  const tick = (stamp: number) => {
    rafId = 0
    const rawDt = lastStamp ? (stamp - lastStamp) / 1000 : 1 / 60
    const dt = clamp(rawDt, 0.001, 0.032, 1 / 60)
    lastStamp = stamp
    const substeps = dt > 0.016 ? 2 : 1
    const h = dt / substeps
    const kL = movingRight ? trailingStiffness : leadingStiffness
    const dL = movingRight ? trailingDamping : leadingDamping
    const kR = movingRight ? leadingStiffness : trailingStiffness
    const dR = movingRight ? leadingDamping : trailingDamping
    for (let i = 0; i < substeps; i++) {
      ;[left, vLeft] = springStep(left, vLeft, targetLeft, kL, dL, h)
      ;[right, vRight] = springStep(right, vRight, targetRight, kR, dR, h)
    }
    const settled =
      Math.abs(left - targetLeft) < 0.25 &&
      Math.abs(right - targetRight) < 0.25 &&
      Math.abs(vLeft) < 0.5 &&
      Math.abs(vRight) < 0.5
    if (settled) {
      snap(targetLeft, targetRight, currentY, currentH, true)
      return
    }
    paint(Math.min(left, right), currentY, Math.abs(right - left), currentH, true)
    if (typeof requestAnimationFrame === "function") {
      rafId = requestAnimationFrame(tick)
    }
  }

  const measure = () => {
    const selected = host.querySelector(selector) as HTMLElement | null
    if (!selected) {
      snap(0, 0, 0, 0, false)
      return
    }
    const rect = selected.getBoundingClientRect()
    const box = host.getBoundingClientRect()
    if (!Number.isFinite(rect.width) || rect.width <= 0 || !Number.isFinite(box.width) || box.width <= 0) {
      snap(0, 0, 0, 0, false)
      return
    }
    const nextLeft =
      selected.offsetParent === host
        ? selected.offsetLeft
        : rect.left - box.left + host.scrollLeft
    const nextTop =
      selected.offsetParent === host
        ? selected.offsetTop
        : rect.top - box.top + host.scrollTop
    const nextRight = nextLeft + rect.width
    const nextHeight = rect.height

    if (!initialized || reduce?.matches || typeof requestAnimationFrame !== "function") {
      initialized = true
      snap(nextLeft, nextRight, nextTop, nextHeight, true)
      return
    }
    currentY = nextTop
    currentH = nextHeight
    if (
      Math.abs(nextLeft - targetLeft) < 0.2 &&
      Math.abs(nextRight - targetRight) < 0.2
    ) {
      paint(left, currentY, right - left, currentH, true)
      return
    }
    movingRight = nextLeft + nextRight >= targetLeft + targetRight
    targetLeft = nextLeft
    targetRight = nextRight
    if (!rafId) {
      lastStamp = 0
      rafId = requestAnimationFrame(tick)
    }
  }

  const resize =
    typeof ResizeObserver === "function" ? new ResizeObserver(measure) : null
  const observeTargets = () => {
    if (!resize) return
    resize.disconnect()
    resize.observe(host)
    host.querySelectorAll('[role="tab"], button, a').forEach((el) => {
      resize.observe(el)
    })
  }

  const mutation =
    typeof MutationObserver === "function"
      ? new MutationObserver(() => {
          observeTargets()
          measure()
        })
      : null

  const scheduleMeasure = () => {
    if (typeof requestAnimationFrame === "function") {
      requestAnimationFrame(measure)
    } else {
      measure()
    }
  }

  const onKeyUp = (event: KeyboardEvent) => {
    if (
      event.key === "ArrowRight" ||
      event.key === "ArrowLeft" ||
      event.key === "ArrowUp" ||
      event.key === "ArrowDown" ||
      event.key === "Home" ||
      event.key === "End" ||
      event.key === "Enter" ||
      event.key === " "
    ) {
      scheduleMeasure()
    }
  }

  observeTargets()
  mutation?.observe(host, {
    subtree: true,
    attributes: true,
    attributeFilter: ["data-state", "aria-selected", "aria-pressed", "aria-current"],
    childList: true,
  })
  indicatorMeasureMap.set(host, scheduleMeasure)
  host.addEventListener("scroll", measure, { passive: true })
  host.addEventListener("focusin", scheduleMeasure, { passive: true })
  host.addEventListener("click", scheduleMeasure, { passive: true })
  host.addEventListener("keyup", onKeyUp)
  reduce?.addEventListener?.("change", measure)
  measure()

  return () => {
    if (typeof cancelAnimationFrame === "function" && rafId) {
      cancelAnimationFrame(rafId)
    }
    indicatorMeasureMap.delete(host)
    resize?.disconnect()
    mutation?.disconnect()
    host.removeEventListener("scroll", measure)
    host.removeEventListener("focusin", scheduleMeasure)
    host.removeEventListener("click", scheduleMeasure)
    host.removeEventListener("keyup", onKeyUp)
    reduce?.removeEventListener?.("change", measure)
    delete host.dataset.indicatorReady
    host.style.removeProperty("--ui-tab-indicator-x")
    host.style.removeProperty("--ui-tab-indicator-y")
    host.style.removeProperty("--ui-tab-indicator-w")
    host.style.removeProperty("--ui-tab-indicator-h")
    host.style.removeProperty("--ui-tab-indicator-opacity")
  }
}

/**
 * 在 React 容器引用上挂载双弹簧物理滑块跟踪器，并在卸载时自动清理观察器。
 */
export function useDualSpringIndicator(
  ref: RefObject<HTMLElement | null>,
  options?: DualSpringIndicatorOptions,
) {
  const selector = options?.selector
  const leadingStiffness = options?.leadingStiffness
  const leadingDamping = options?.leadingDamping
  const trailingStiffness = options?.trailingStiffness
  const trailingDamping = options?.trailingDamping
  const syncKey = options?.syncKey

  useEffect(() => {
    const el = ref.current
    if (!el) return
    return trackDualSpringIndicator(el, {
      selector,
      leadingStiffness,
      leadingDamping,
      trailingStiffness,
      trailingDamping,
    })
  }, [ref, selector, leadingStiffness, leadingDamping, trailingStiffness, trailingDamping])

  useEffect(() => {
    const el = ref.current
    if (!el) return
    indicatorMeasureMap.get(el)?.()
  }, [ref, syncKey])
}
