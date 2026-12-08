/**
 * 空间连续性过渡工具：优先调用原生 View Transitions API，不支持或开启减弱动效时零成本降级，
 * 并在过渡完成后按无障碍规范路由焦点，防止焦点遗失。
 */
export function runViewTransition(
  update: () => void,
  options?: { focusSelector?: string },
): void {
  const focusNext = () => {
    if (!options?.focusSelector || typeof document === "undefined") return
    const target = document.querySelector<HTMLElement>(options.focusSelector)
    if (target && typeof target.focus === "function") {
      target.focus({ preventScroll: true })
    }
  }

  if (typeof document === "undefined") {
    update()
    return
  }

  const reduce = window.matchMedia?.("(prefers-reduced-motion: reduce)")?.matches
  if (typeof document.startViewTransition !== "function" || reduce) {
    update()
    focusNext()
    return
  }

  try {
    const transition = document.startViewTransition(() => {
      update()
    })
    transition?.ready?.catch?.(() => {})
    if (transition?.finished) {
      transition.finished.catch(() => {}).finally(focusNext)
    } else {
      focusNext()
    }
  } catch {
    update()
    focusNext()
  }
}
