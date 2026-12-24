/**
 * 底色定版（2026-12-24 清理临时开关）：氛围渐变（CSS mesh + 噪点）为唯一底色，
 * 给玻璃胶囊顶栏内容可透。旧三版切换与液态玻璃试点的本地开关一并清除，
 * 避免已开启试点的浏览器继续加载卡死的折射引擎。
 */
export function initBaseSurface(): void {
  if (typeof document !== "undefined") {
    document.documentElement.dataset.opsBase = "ambient"
  }
  try {
    window.localStorage.removeItem("ohlao-ops:base-surface")
    window.localStorage.removeItem("ohlao-ops:liquid-glass")
  } catch {
    /* ignore */
  }
}
