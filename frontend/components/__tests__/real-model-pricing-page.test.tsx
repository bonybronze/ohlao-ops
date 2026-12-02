import { fireEvent, render, screen } from "@testing-library/react"
import { MemoryRouter } from "react-router-dom"
import { beforeEach, describe, expect, it, vi } from "vitest"
import { QuickBootstrapDialog } from "@/components/monitor/quick-bootstrap-dialog"
import RealModelPricingPage from "@/app/real-model-pricing-page"
import { cnyMoney, officialDiscountLabel } from "@/lib/format"
import type { OHLaoRealModelPricingSnapshot } from "@/lib/api-types"

const mockForceRefetch = vi.fn(async () => {})
const mockRefresh = vi.fn()
const mockUseOHLaoRealModelPricing = vi.fn()
const mockUseChannels = vi.fn()

vi.mock("@/lib/queries", () => ({
  useOHLaoRealModelPricing: (...args: unknown[]) => mockUseOHLaoRealModelPricing(...args),
  useChannels: () => mockUseChannels(),
}))

vi.mock("@/lib/refresh-context", () => ({
  useTriggerRefresh: () => mockRefresh,
}))

vi.mock("@/components/monitor/channel-form-dialog", () => ({
  ChannelFormDialog: () => null,
}))

const SAMPLE_SNAPSHOT: OHLaoRealModelPricingSnapshot = {
  range_key: "today",
  range_label: "今日实时",
  range_start: "2026-12-03",
  range_end: "2026-12-03",
  generated_at: "2026-12-03T03:00:00+08:00",
  sub2api_connected: true,
  exchange_rates: {
    default_quota_cny_rate: 1.0,
    local_quota_cny_rate: 1.0,
    official_usd_cny_rate: 7.25,
    using_custom_preview: false,
  },
  summary: {
    total_captured_upstream_quota: 50,
    total_real_cost_cny: 42.5,
    total_official_cost_usd: 45,
    total_customer_billed_quota: 60,
    total_customer_billed_cny: 60,
    total_profit_cny: 17.5,
    profit_rate: 0.2917,
    avg_cny_per_official_usd: 0.94,
    avg_official_discount_ratio: 0.138,
    real_capture_channels: 1,
    nominal_fallback_channels: 0,
    drift_alert_channels: 1,
    model_row_count: 1,
  },
  channels: [
    {
      channel_id: 7,
      channel_name: "Demo上游",
      channel_type: "newapi",
      quota_cny_rate_custom: 1.0,
      base_quota_cny_rate: 1.0,
      discount_rate: 0.85,
      effective_quota_cny_rate: 0.85,
      captured_upstream_quota: 50,
      real_cost_cny: 42.5,
      official_cost_usd: 45,
      customer_billed_quota: 60,
      customer_billed_cny: 60,
      profit_cny: 17.5,
      profit_rate: 0.2917,
      nominal_upstream_ratio: 1.0,
      real_upstream_ratio: 1.25,
      ratio_drift_pct: 25,
      cny_per_official_usd: 0.94,
      official_discount_ratio: 0.138,
      pricing_source: "real_capture",
      cost_source: "upstream_usage_log",
      coverage_incomplete: false,
      requests: 120,
      total_tokens: 1500000,
    },
  ],
  models: [
    {
      channel_id: 7,
      channel_name: "Demo上游",
      channel_type: "newapi",
      model_name: "claude-sonnet-4-5",
      pricing_source: "real_capture",
      effective_quota_cny_rate: 0.85,
      nominal_upstream_ratio: 1.0,
      real_upstream_ratio: 1.25,
      ratio_drift_pct: 25,
      official_input_usd_per_1m: 3,
      official_output_usd_per_1m: 15,
      real_input_cny_per_1m: 3.19,
      real_output_cny_per_1m: 15.94,
      real_input_usd_per_1m: 0.44,
      real_output_usd_per_1m: 2.199,
      official_discount_ratio: 0.138,
      blended_cny_per_1m: 5.12,
      requests: 120,
      input_tokens: 1000000,
      output_tokens: 500000,
      cache_read_tokens: 0,
      cache_create_tokens: 0,
      total_tokens: 1500000,
      allocated_upstream_quota: 50,
      real_cost_cny: 42.5,
      official_total_cost_usd: 45,
      customer_billed_cny: 60,
      profit_cny: 17.5,
      profit_rate: 0.2917,
    },
  ],
}

describe("format helpers for real pricing", () => {
  it("formats cnyMoney and officialDiscountLabel accurately", () => {
    expect(cnyMoney(42.5)).toBe("¥42.50")
    expect(cnyMoney(42.5, { precise: true })).toBe("¥42.500")
    expect(cnyMoney(null)).toBe("—")
    expect(officialDiscountLabel(0.138)).toBe("1.38 折")
    expect(officialDiscountLabel(1.2)).toBe("原价 ×1.20")
    expect(officialDiscountLabel(null)).toBe("—")
  })
})

describe("RealModelPricingPage", () => {
  beforeEach(() => {
    mockForceRefetch.mockClear()
    mockRefresh.mockClear()
    mockUseOHLaoRealModelPricing.mockReturnValue({
      data: SAMPLE_SNAPSHOT,
      loading: false,
      fetching: false,
      error: null,
      refetch: vi.fn(),
      forceRefetch: mockForceRefetch,
    })
    mockUseChannels.mockReturnValue({
      data: [],
    })
  })

  it("renders KPI cards, model comparison rows and switches to channel quota rate tab", () => {
    render(
      <MemoryRouter>
        <RealModelPricingPage />
      </MemoryRouter>,
    )

    expect(screen.getByText("真实模型价格与中转成本比价")).toBeInTheDocument()
    expect(screen.getByText("默认 1 刀 = ¥1 RMB")).toBeInTheDocument()
    expect(screen.getByText("claude-sonnet-4-5")).toBeInTheDocument()
    expect(screen.getAllByText("1.38 折").length).toBeGreaterThanOrEqual(2)
    expect(screen.getByText(/毛利率 29\.2%/)).toBeInTheDocument()
    expect(screen.getByText("1 家")).toBeInTheDocument()

    const channelTab = screen.getByRole("tab", { name: /渠道 1 刀汇率与实测核验/ })
    fireEvent.mouseDown(channelTab)
    fireEvent.click(channelTab)

    expect(screen.getByLabelText("Demo上游 1 刀人民币汇率")).toBeInTheDocument()
  })
})

describe("QuickBootstrapDialog", () => {
  it("validates required site url before submitting", () => {
    render(<QuickBootstrapDialog open={true} onOpenChange={() => {}} />)

    expect(screen.getByText("开箱一键登录并自动同步")).toBeInTheDocument()
    fireEvent.click(screen.getByRole("button", { name: "登录并自动同步" }))
    expect(screen.getByText("请输入站点 URL（例如 https://api.example.com）")).toBeInTheDocument()
  })
})
