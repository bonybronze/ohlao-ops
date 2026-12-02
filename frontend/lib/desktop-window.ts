import { apiFetch } from "@/lib/api"

export type DesktopResizeEdge = "n" | "s" | "w" | "e" | "nw" | "ne" | "sw" | "se"

interface DesktopWindowBridge {
  __OHLAO_DESKTOP_FRAMELESS__?: boolean
  __opsWindowMinimize?: () => Promise<void> | void
  __opsWindowToggleMaximize?: () => Promise<boolean> | boolean
  __opsWindowIsMaximized?: () => Promise<boolean> | boolean
  __opsWindowClose?: () => Promise<void> | void
  __opsWindowDrag?: () => Promise<void> | void
  __opsWindowResize?: (edge: DesktopResizeEdge) => Promise<void> | void
}

function bridge(): DesktopWindowBridge | null {
  if (typeof window === "undefined") return null
  return window as unknown as DesktopWindowBridge
}

/** 归一化左上角品牌名：旧桌面配置 "OHLao Ops Desktop" 自动收短为 "OHLao Ops" 防止侧栏截断。 */
export function normalizeBrandTitle(raw?: string | null): string {
  const trimmed = raw?.trim()
  if (!trimmed || trimmed === "OHLao Ops Desktop") {
    return "OHLao Ops"
  }
  return trimmed
}

const FRAMELESS_PREVIEW_STORAGE_KEY = "ohlao_ops_frameless_preview"

/** 判断当前是否运行于桌面端无边框窗口壳（支持 ?frameless=1 会话级预览记忆）。 */
export function isFramelessDesktopWindow(): boolean {
  const win = bridge()
  if (!win) return false
  if (win.__OHLAO_DESKTOP_FRAMELESS__) return true
  if (typeof window !== "undefined") {
    const queryVal = new URLSearchParams(window.location.search).get("frameless")
    try {
      if (queryVal === "1") {
        window.sessionStorage?.setItem(FRAMELESS_PREVIEW_STORAGE_KEY, "1")
        return true
      }
      if (queryVal === "0") {
        window.sessionStorage?.removeItem(FRAMELESS_PREVIEW_STORAGE_KEY)
        return false
      }
      return window.sessionStorage?.getItem(FRAMELESS_PREVIEW_STORAGE_KEY) === "1"
    } catch {
      return queryVal === "1"
    }
  }
  return false
}

export function startDesktopWindowDrag(): void {
  const win = bridge()
  void win?.__opsWindowDrag?.()
}

export function startDesktopWindowResize(edge: DesktopResizeEdge): void {
  const win = bridge()
  void win?.__opsWindowResize?.(edge)
}

export function minimizeDesktopWindow(): void {
  const win = bridge()
  void win?.__opsWindowMinimize?.()
}

export async function toggleMaximizeDesktopWindow(): Promise<boolean | undefined> {
  const win = bridge()
  if (!win?.__opsWindowToggleMaximize) return undefined
  return await win.__opsWindowToggleMaximize()
}

export async function isDesktopWindowMaximized(): Promise<boolean> {
  const win = bridge()
  if (!win?.__opsWindowIsMaximized) return false
  return Boolean(await win.__opsWindowIsMaximized())
}

export async function closeDesktopWindow(): Promise<void> {
  const win = bridge()
  if (win?.__opsWindowClose) {
    await win.__opsWindowClose()
    return
  }
  await apiFetch<{ ok: boolean }>("/desktop/quit", { method: "POST" })
}

export function isWindowDragInteractiveTarget(target: EventTarget | null): boolean {
  if (typeof Element === "undefined" || !(target instanceof Element)) return false
  return Boolean(
    target.closest(
      'button, a, input, select, textarea, [role="button"], [role="menuitem"], [data-slot="button"], [data-slot="dropdown-menu-trigger"]',
    ),
  )
}
