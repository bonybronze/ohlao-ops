/**
 * 轻量主题切换过渡包装器：优先使用 View Transitions API，不支持或开启减弱动态效果时回退为瞬时无闪烁切换。
 * 独立于 @ai-design-system/effects，避免首屏静态入口拉入整个设计系统运行时包。
 */
export function withThemeTransition(applyTheme: () => void): void {
  if (typeof applyTheme !== "function") return
  if (typeof document === "undefined") {
    applyTheme()
    return
  }
  const root = document.documentElement
  const reduce = window.matchMedia?.("(prefers-reduced-motion: reduce)")
  if (typeof document.startViewTransition === "function" && !reduce?.matches) {
    const transition = document.startViewTransition(() => applyTheme())
    transition?.ready?.catch?.(() => {})
    transition?.finished?.catch?.(() => {})
    return
  }
  root.dataset.uiThemeSwitching = "true"
  try {
    applyTheme()
    void root.offsetHeight
  } finally {
    if (typeof requestAnimationFrame === "function") {
      requestAnimationFrame(() => {
        delete root.dataset.uiThemeSwitching
      })
    } else {
      delete root.dataset.uiThemeSwitching
    }
  }
}
