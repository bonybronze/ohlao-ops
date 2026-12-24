import { useSyncExternalStore } from "react"
import { safeStorageGet, safeStorageSet } from "@/lib/utils"

/**
 * 液态玻璃试点开关：默认关（全站 CSS 玻璃），用户在「外观与主题」里打开后
 * 才懒加载 bilalgursen/liquid-glass 引擎（components/liquid-glass，MIT）。
 * `?glass=liquid` 可临时开启（预览验收用），不落盘。
 */
export const LIQUID_GLASS_STORAGE_KEY = "ohlao-ops:liquid-glass"
const EVENT = "ohlao-ops:liquid-glass-change"

function readEnabled(): boolean {
  if (typeof window === "undefined") return false
  try {
    if (new URLSearchParams(window.location.search).get("glass") === "liquid") return true
    if (window.location.hash.includes("glass=liquid")) return true
  } catch {
    /* ignore */
  }
  return safeStorageGet(LIQUID_GLASS_STORAGE_KEY) === "1"
}

let cached: boolean | null = null

function subscribe(onChange: () => void): () => void {
  const handler = () => {
    cached = null
    onChange()
  }
  window.addEventListener(EVENT, handler)
  window.addEventListener("storage", handler)
  return () => {
    window.removeEventListener(EVENT, handler)
    window.removeEventListener("storage", handler)
  }
}

function getSnapshot(): boolean {
  if (cached === null) cached = readEnabled()
  return cached
}

export function useLiquidGlassEnabled(): boolean {
  return useSyncExternalStore(subscribe, getSnapshot, () => false)
}

export function setLiquidGlassEnabled(enabled: boolean): void {
  safeStorageSet(LIQUID_GLASS_STORAGE_KEY, enabled ? "1" : "0")
  cached = enabled
  window.dispatchEvent(new Event(EVENT))
}
