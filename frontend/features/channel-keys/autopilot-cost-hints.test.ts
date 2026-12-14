import { describe, expect, it } from "vitest"
import { costHintCategory, costHintSampleTime } from "./autopilot-cost-hints"

describe("autopilot cost hints", () => {
  it("separates loss, low margin, price increases and legacy evidence", () => {
    expect(costHintCategory({ kind: "sample_loss" })).toBe("loss")
    expect(costHintCategory({ kind: "sample_low_margin" })).toBe("low_margin")
    expect(costHintCategory({ kind: "sample_margin_observation" })).toBe("margin_observation")
    expect(costHintCategory({ kind: "upstream_price_increase" })).toBe("price_increase")
    expect(costHintCategory({ kind: "real_cost_surge" })).toBe("legacy_cost")
    expect(costHintCategory({ kind: "priority_inverted" })).toBeNull()
  })

  it("uses the evidence timestamp and tolerates legacy or malformed payloads", () => {
    const time = "2026-12-13T16:47:15+08:00"
    expect(costHintSampleTime({ action_payload_json: JSON.stringify({ sample_latest_at: time }) })).toBe(time)
    for (const value of ["{", "null", "{}", '{"sample_latest_at":"bad"}', '{"sample_latest_at":123}']) {
      expect(costHintSampleTime({ action_payload_json: value })).toBeNull()
    }
  })
})
