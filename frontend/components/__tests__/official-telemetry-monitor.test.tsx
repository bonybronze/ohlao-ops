import { describe, expect, it, vi } from "vitest"
import { render, screen, fireEvent } from "@testing-library/react"
import { OfficialStatusStrip } from "@/features/pools/official-telemetry-widgets"
import { GroupStatusCards } from "@/features/pools/group-status-cards"
import type { OHLaoGroupStatusItem, OHLaoOfficialProviderStatus } from "@/lib/api-types"

const OFFICIAL_ITEMS: OHLaoOfficialProviderStatus[] = [
  {
    provider: "openai",
    display_name: "OpenAI",
    official_status: "degraded",
    official_description: "Elevated API error rates",
    official_page_url: "https://status.openai.com",
    official_checked_at: "2026-12-09T01:00:00Z",
    local_status: "healthy",
    local_success_rate: 99.6,
    avg_ttft_ms: 410,
    avg_tps: 136.4,
    cache_hit_rate: 79.2,
    sample_count: 250,
    error_count: 1,
    verdict: "official_issue_routed",
    verdict_label: "官方异常 · 本站稳定",
    verdict_detail: "OpenAI 官方状态页报告异常，本站多池可用率 99.6%；Autopilot 已开启官方故障防误杀保护。",
    autopilot_guard_active: true,
  },
  {
    provider: "anthropic",
    display_name: "Anthropic",
    official_status: "operational",
    official_description: "All Systems Operational",
    official_page_url: "https://status.anthropic.com",
    official_checked_at: "2026-12-09T01:00:00Z",
    local_status: "healthy",
    local_success_rate: 99.9,
    avg_ttft_ms: 520,
    avg_tps: 78.2,
    cache_hit_rate: 84.5,
    sample_count: 180,
    error_count: 0,
    verdict: "both_healthy",
    verdict_label: "双轨正常",
    verdict_detail: "Anthropic 官方与本站网关均运行平稳。",
    autopilot_guard_active: false,
  },
  {
    provider: "gemini",
    display_name: "Google (Gemini)",
    official_status: "operational",
    official_description: "All Vertex / Gemini Systems Operational",
    official_page_url: "https://status.cloud.google.com",
    official_checked_at: "2026-12-09T01:00:00Z",
    local_status: "healthy",
    local_success_rate: 100,
    avg_ttft_ms: 460,
    avg_tps: 112.0,
    cache_hit_rate: 62.0,
    sample_count: 90,
    error_count: 0,
    verdict: "both_healthy",
    verdict_label: "双轨正常",
    verdict_detail: "Google (Gemini) 官方与本站网关均运行平稳。",
    autopilot_guard_active: false,
  },
]

const GROUP_STATUSES: OHLaoGroupStatusItem[] = [
  {
    group_id: 168,
    group_name: "ChatGPT 免费UltraFast",
    platform: "openai",
    rate_multiplier: 0.16,
    total_accounts: 2,
    available_accounts: 2,
    status: "operational",
    status_source: "usage_window",
    monitor_requests: 320,
    window_errors: 1,
    monitor_error_rate: 0.0031,
    p90_ttft_ms: 460,
    avg_tps: 138.4,
    timeline: [
      { status: "operational", bucket_start: "2026-12-09T00:00:00Z", checked_at: "2026-12-09T00:15:00Z", requests: 80, errors: 0, p90_ttft_ms: 420, avg_ttft_ms: 360, avg_tps: 132.5 },
      { status: "operational", bucket_start: "2026-12-09T00:15:00Z", checked_at: "2026-12-09T00:30:00Z", requests: 90, errors: 0, p90_ttft_ms: 450, avg_ttft_ms: 380, avg_tps: 141.0 },
      { status: "operational", bucket_start: "2026-12-09T00:30:00Z", checked_at: "2026-12-09T00:45:00Z", requests: 150, errors: 1, p90_ttft_ms: 460, avg_ttft_ms: 390, avg_tps: 138.4 },
    ],
    fingerprint: {
      sample_count: 320,
      checked_count: 320,
      mismatch_count: 0,
      model_match_rate: 100,
      cache_hit_rate: 79.4,
      ultrafast_rate: 96.5,
      stream_complete_rate: 99.7,
      avg_ttft_ms: 380,
      p90_ttft_ms: 460,
      avg_tps: 138.4,
      verified: true,
      status: "verified",
      status_label: "指纹一致",
    },
    observed_at: "2026-12-09T01:00:00Z",
  },
]

describe("OfficialStatusStrip & GroupStatusCards heartbeat/fingerprint upgrade", () => {
  it("renders official status comparison labeled '官方状态' with outage guard badge", () => {
    render(<OfficialStatusStrip items={OFFICIAL_ITEMS} guardActiveVendors={["openai"]} />)
    expect(screen.getByText("官方状态")).toBeTruthy()
    expect(screen.getByText("官方故障防误杀保护已启用")).toBeTruthy()
    expect(screen.getByText("官方异常 · 本站稳定")).toBeTruthy()
    expect(screen.queryByText(/甩锅/)).toBeNull()
  })

  it("switches group cards to TPS/TTFT heartbeat waveforms and displays account-level fingerprints in detail dialog", () => {
    render(
      <GroupStatusCards
        apiStatuses={GROUP_STATUSES}
        groupRows={[]}
        windowKey="1h"
        onWindowChange={vi.fn()}
        loading={false}
      />,
    )

    expect(screen.getByText("ChatGPT 免费UltraFast")).toBeTruthy()
    expect(screen.getByText("指纹一致")).toBeTruthy()

    // Switch to TPS heartbeat view
    fireEvent.click(screen.getByRole("button", { name: "吐字心电" }))
    expect(screen.getByLabelText("吐字速率心电图")).toBeTruthy()

    // Switch to TTFT heartbeat view
    fireEvent.click(screen.getByRole("button", { name: "首字心电" }))
    expect(screen.getByLabelText("首字延迟心电图")).toBeTruthy()

    // Open group detail dialog and verify group-level fingerprint summary
    fireEvent.click(screen.getByText("ChatGPT 免费UltraFast"))
    expect(screen.getByText(/协议硬特征被动核验/)).toBeTruthy()
    expect(screen.getByText("100.0%")).toBeTruthy()
    expect(screen.getByText("79.4%")).toBeTruthy()
  })
})
