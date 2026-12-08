import { fireEvent, render, screen, waitFor } from "@testing-library/react"
import { MemoryRouter } from "react-router-dom"
import { beforeEach, describe, expect, it, vi } from "vitest"
import AutoPricingPage from "@/app/auto-pricing-page"
import type { OHLaoAutoPricingOverview } from "@/lib/api-types"

const mockApiFetch = vi.fn()
const mockRefetch = vi.fn(async () => {})
const mockSetData = vi.fn()
const mockUseOHLaoAutoPricingOverview = vi.fn()
let mockIsMainInstance = true
let mockSub2Connected = true

vi.mock("@/lib/api", () => ({
  apiFetch: (...args: unknown[]) => mockApiFetch(...args),
}))

vi.mock("@/lib/ops-workspace-context", () => ({
  useOpsWorkspace: () => ({
    selectedInstanceID: mockIsMainInstance ? "main" : "site:7",
    isMainInstance: mockIsMainInstance,
    selectInstance: vi.fn(),
  }),
}))

let mockedOverview: OHLaoAutoPricingOverview

vi.mock("@/lib/queries", () => ({
  useSystemCapabilities: () => ({
    data: { sub2api_connected: mockSub2Connected, desktop_mode: false },
    loading: false,
  }),
  useOHLaoAutoPricingOverview: (enabled = true) => {
    mockUseOHLaoAutoPricingOverview(enabled)
    return {
      data: mockedOverview,
      loading: false,
      fetching: false,
      error: null,
      refetch: mockRefetch,
      setData: mockSetData,
    }
  },
}))

const sampleOverview: OHLaoAutoPricingOverview = {
  generated_at: "2026-12-03T08:45:00Z",
  sub2api_connected: true,
  can_write: true,
  policy: {
    enabled: false,
    mode: "observe",
    min_available_accounts: 2,
    markup_percent: 10,
    min_margin: 0.05,
    max_rate_multiplier: 5,
    round_step: 0.01,
    cooldown_seconds: 300,
    auto_restore_baseline: true,
    notify_on_adjust: true,
    group_rules: [],
  },
  summary: {
    total_groups: 1,
    needs_raise_count: 1,
    elevated_groups_count: 0,
    restore_ready_count: 0,
    capped_blocked_count: 0,
    recent_recovered_total: 2,
  },
  groups: [
    {
      group_id: 10,
      group_name: "claude-main",
      platform: "anthropic",
      rule_enabled: true,
      has_custom_rule: false,
      current_rate: 0.5,
      baseline_rate: 0.5,
      elevated: false,
      min_available_target: 2,
      markup_percent: 10,
      min_margin: 0.05,
      max_rate_multiplier: 5,
      healthy_available_count: 1,
      oauth_available_count: 0,
      key_healthy_count: 1,
      guard_paused_recoverable: 1,
      shortfall: 1,
      status: "recommend_raise",
      recommended_action: "raise",
      recommended_rate: 0.66,
      recoverable_count: 1,
      projected_available: 2,
      cooldown_active: false,
      cooldown_remaining_sec: 0,
      anchor_candidate: {
        account_id: 102,
        account_name: "acc-102",
        channel_id: 2,
        channel_name: "上游B",
        upstream_ratio: 0.6,
        effective_upstream_ratio: 0.6,
        required_rate: 0.66,
        guard_paused: true,
        within_cap: true,
      },
      reason: "健康可用仅 1/2 个，跟随「上游B」上游倍率 0.6000 加价至 0.6600 可恢复 1 个账号",
    },
  ],
  events: [],
}

describe("AutoPricingPage", () => {
  beforeEach(() => {
    mockedOverview = sampleOverview
    mockIsMainInstance = true
    mockSub2Connected = true
    mockApiFetch.mockReset()
    mockRefetch.mockClear()
    mockSetData.mockClear()
    mockUseOHLaoAutoPricingOverview.mockClear()
  })

  it("renders shortfall evaluation and triggers manual apply with unwrapped {applied, overview} and policy save", async () => {
    mockApiFetch.mockResolvedValue({ applied: 1, overview: sampleOverview })

    render(
      <MemoryRouter>
        <AutoPricingPage />
      </MemoryRouter>,
    )

    expect(mockUseOHLaoAutoPricingOverview).toHaveBeenCalledWith(true)
    expect(screen.getByText("claude-main")).toBeInTheDocument()
    expect(screen.getByText("→ ×0.66")).toBeInTheDocument()
    expect(screen.getByText("建议加价保供")).toBeInTheDocument()

    fireEvent.click(screen.getByRole("button", { name: "一键加价保供" }))
    fireEvent.click(await screen.findByRole("button", { name: "确认写回线上" }))
    await waitFor(() => {
      expect(mockApiFetch).toHaveBeenCalledWith("/ohlao/auto-pricing/run", {
        method: "POST",
        body: JSON.stringify({ apply: true, group_id: 10, ignore_cooldown: true }),
      })
    })
    expect(mockSetData).toHaveBeenCalledWith(sampleOverview)
    expect(mockRefetch).not.toHaveBeenCalled()

    mockApiFetch.mockResolvedValue(sampleOverview)
    fireEvent.click(screen.getByRole("button", { name: "保存全局规则" }))
    await waitFor(() => {
      expect(mockApiFetch).toHaveBeenCalledWith(
        "/ohlao/auto-pricing/policy",
        expect.objectContaining({ method: "PUT" }),
      )
    })
  })

  it("gates detached instances with InstanceDataNotice and disables main overview query", () => {
    mockIsMainInstance = false

    render(
      <MemoryRouter>
        <AutoPricingPage />
      </MemoryRouter>,
    )

    expect(mockUseOHLaoAutoPricingOverview).toHaveBeenCalledWith(false)
    expect(screen.getByText("自动调价保供仅作用于 Sub2API 主站")).toBeInTheDocument()
    expect(screen.queryByText("claude-main")).not.toBeInTheDocument()
  })
})
