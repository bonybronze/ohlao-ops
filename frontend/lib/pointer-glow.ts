const GLOW_SELECTOR =
  ".ops-navigation-link,.ops-navigation-sublink,.ops-workspace-header,.ops-sidebar-dock,.ops-login-card,.ops-login-feature,.ops-chart-detail,[data-slot='card']"

interface GlowTrackState {
  x: number
  y: number
  tx: number
  ty: number
  lastMoveAt: number
}

const DAMP_RATE = 14 // rad/s (~70ms optical inertia)
const SETTLE_EPSILON = 0.25
const RESNAP_IDLE_MS = 140
const MAX_DT = 0.05

/**
 * 液态玻璃光学聚光阻尼跟随器：
 * - 首次划入或静置超过 140ms 后瞬时对齐入点，杜绝光斑从 50%/旧坐标跳飞；
 * - 移动过程中使用帧率无关的指数阻尼平滑追随（0.1px 亚像素精度）；
 * - 收敛后自动停表零空闲开销，页面滚动期间暂停写入避免重排抖动。
 */
export function initPointerGlow(): () => void {
  if (
    typeof window === 'undefined' ||
    typeof window.matchMedia !== 'function' ||
    !window.matchMedia('(hover: hover) and (pointer: fine) and (prefers-reduced-motion: no-preference)').matches
  ) {
    return () => {}
  }

  const active = new Map<HTMLElement, GlowTrackState>()
  let rafId = 0
  let lastFrameAt = 0

  const writeVars = (el: HTMLElement, x: number, y: number) => {
    el.style.setProperty('--ops-mx', `${x.toFixed(1)}px`)
    el.style.setProperty('--ops-my', `${y.toFixed(1)}px`)
  }

  const tick = (now: number) => {
    rafId = 0
    if (document.documentElement.dataset.opsScrolling === 'true') {
      active.clear()
      lastFrameAt = 0
      return
    }
    const dt = lastFrameAt > 0 ? Math.min(MAX_DT, Math.max(0.001, (now - lastFrameAt) / 1000)) : 1 / 60
    lastFrameAt = now
    const factor = 1 - Math.exp(-DAMP_RATE * dt)

    for (const [el, state] of active) {
      if (!el.isConnected) {
        active.delete(el)
        continue
      }
      const dx = state.tx - state.x
      const dy = state.ty - state.y
      if (Math.hypot(dx, dy) <= SETTLE_EPSILON) {
        state.x = state.tx
        state.y = state.ty
        writeVars(el, state.x, state.y)
        active.delete(el)
        continue
      }
      state.x += dx * factor
      state.y += dy * factor
      writeVars(el, state.x, state.y)
    }

    if (active.size > 0) {
      rafId = requestAnimationFrame(tick)
    } else {
      lastFrameAt = 0
    }
  }

  const onPointerMove = (ev: PointerEvent) => {
    if (document.documentElement.dataset.opsScrolling === 'true') return
    const now = performance.now()
    let node: Element | null =
      ev.target instanceof Element ? ev.target : (ev.target as Node | null)?.parentElement ?? null
    let depth = 0
    let needsFrame = false

    while (node && depth < 3) {
      const hit: HTMLElement | null = node.closest(GLOW_SELECTOR)
      if (!hit) break
      const r = hit.getBoundingClientRect()
      if (r.width > 0 && r.height > 0) {
        const tx = Math.max(0, Math.min(r.width, ev.clientX - r.left))
        const ty = Math.max(0, Math.min(r.height, ev.clientY - r.top))
        const existing = active.get(hit)
        if (!existing || now - existing.lastMoveAt > RESNAP_IDLE_MS) {
          const prevX = parseFloat(hit.style.getPropertyValue('--ops-mx'))
          const prevY = parseFloat(hit.style.getPropertyValue('--ops-my'))
          const shouldSnap = !Number.isFinite(prevX) || !Number.isFinite(prevY) || !existing
          if (shouldSnap) {
            writeVars(hit, tx, ty)
            active.set(hit, { x: tx, y: ty, tx, ty, lastMoveAt: now })
          } else {
            existing.tx = tx
            existing.ty = ty
            existing.lastMoveAt = now
            needsFrame = true
          }
        } else {
          existing.tx = tx
          existing.ty = ty
          existing.lastMoveAt = now
          needsFrame = true
        }
      }
      node = hit.parentElement
      depth += 1
    }

    if (needsFrame && !rafId) {
      lastFrameAt = now
      rafId = requestAnimationFrame(tick)
    }
  }

  window.addEventListener('pointermove', onPointerMove, { passive: true })
  return () => {
    window.removeEventListener('pointermove', onPointerMove)
    if (rafId) cancelAnimationFrame(rafId)
    active.clear()
  }
}
