import type { AdaptiveDispatchMode } from "@/lib/api-types"

export function adaptiveModeLabel(mode?: AdaptiveDispatchMode) {
  if (mode === "full") return "调权 + 临停"
  if (mode === "priority") return "自动调权"
  return "仅观测"
}

export function adaptiveModeUiTone(mode?: AdaptiveDispatchMode): "danger" | "warning" | "neutral" {
  if (mode === "full") return "danger"
  if (mode === "priority") return "warning"
  return "neutral"
}
