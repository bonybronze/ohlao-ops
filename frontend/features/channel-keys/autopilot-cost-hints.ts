import type { OHLaoAutopilotAction } from "@/lib/api-types"

export type CostHintCategory = "loss" | "low_margin" | "margin_observation" | "price_increase" | "legacy_cost"

export function costHintCategory(action: Pick<OHLaoAutopilotAction, "kind">): CostHintCategory | null {
  switch (action.kind) {
    case "sample_loss": return "loss"
    case "sample_low_margin": return "low_margin"
    case "sample_margin_observation": return "margin_observation"
    case "upstream_price_increase": return "price_increase"
    case "real_cost_surge": return "legacy_cost"
    default: return null
  }
}

export function costHintSampleTime(action: Pick<OHLaoAutopilotAction, "action_payload_json">): string | null {
  try {
    const payload: unknown = JSON.parse(action.action_payload_json)
    if (!payload || typeof payload !== "object" || !("sample_latest_at" in payload)) return null
    const value = payload.sample_latest_at
    return typeof value === "string" && Number.isFinite(Date.parse(value)) ? value : null
  } catch {
    return null
  }
}
