import { useSyncExternalStore } from "react"
import { safeStorageGet, safeStorageSet } from "@/lib/utils"

/**
 * 底色三版对比（2026-12-24）：A 中性暖灰 / B 冷灰去蓝 / C 氛围渐变底。
 * 默认 C（CSS mesh + 噪点，给玻璃胶囊顶栏内容可透）；外观面板可切换，
 * `?base=warm|cool|ambient` 临时指定（预览验收用），不落盘。
 * Paper Shaders 为可选试点，未引入依赖——C 版先用纯 CSS 实现同等氛围层。
 */
export type OpsBaseSurface = "warm" | "cool" | "ambient"

export const BASE_SURFACE_STORAGE_KEY = "ohlao-ops:base-surface"
export const BASE_SURFACE_OPTIONS: readonly { id: OpsBaseSurface; label: string; hint: string }[] = [
  { id: "warm", label: "A · 中性暖灰", hint: "带一点米，耐看衬玻璃" },
  { id: "cool", label: "B · 冷灰去蓝", hint: "蓝只留状态与选中" },
  { id: "ambient", label: "C · 氛围渐变", hint: "mesh+噪点，玻璃有东西可透" },
]

const EVENT = "ohlao-ops:base-surface-change"
const VALID: readonly OpsBaseSurface[] = ["warm", "cool", "ambient"]

function isValid(v: string | null | undefined): v is OpsBaseSurface {
  return !!v && (VALID as readonly string[]).includes(v)
}

function readBaseSurface(): OpsBaseSurface {
  if (typeof window === "undefined") return "ambient"
  try {
    const q = new URLSearchParams(window.location.search).get("base")
    if (isValid(q)) return q
    const m = window.location.hash.match(/base=(warm|cool|ambient)/)
    if (m) return m[1] as OpsBaseSurface
  } catch {
    /* ignore */
  }
  const stored = safeStorageGet(BASE_SURFACE_STORAGE_KEY)
  return isValid(stored) ? stored : "ambient"
}

let cached: OpsBaseSurface | null = null

function apply(value: OpsBaseSurface): void {
  if (typeof document !== "undefined") {
    document.documentElement.dataset.opsBase = value
  }
}

/** 首帧前调用，避免底色闪烁。 */
export function initBaseSurface(): OpsBaseSurface {
  cached = readBaseSurface()
  apply(cached)
  return cached
}

function subscribe(onChange: () => void): () => void {
  const handler = () => {
    cached = null
    apply(readBaseSurface())
    onChange()
  }
  window.addEventListener(EVENT, handler)
  window.addEventListener("storage", handler)
  return () => {
    window.removeEventListener(EVENT, handler)
    window.removeEventListener("storage", handler)
  }
}

function getSnapshot(): OpsBaseSurface {
  if (cached === null) {
    cached = readBaseSurface()
    apply(cached)
  }
  return cached
}

export function useBaseSurface(): OpsBaseSurface {
  return useSyncExternalStore(subscribe, getSnapshot, () => "ambient")
}

export function setBaseSurface(value: OpsBaseSurface): void {
  safeStorageSet(BASE_SURFACE_STORAGE_KEY, value)
  cached = value
  apply(value)
  window.dispatchEvent(new Event(EVENT))
}
