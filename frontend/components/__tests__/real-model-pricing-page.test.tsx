import { fireEvent, render, screen } from "@testing-library/react"
import { MemoryRouter } from "react-router-dom"
import { beforeEach, describe, expect, it, vi } from "vitest"
import { QuickBootstrapDialog } from "@/components/monitor/quick-bootstrap-dialog"
import RealModelPricingPage from "@/app/real-model-pricing-page"
import { cnyMoney, officialDiscountLabel } from "@/lib/format"
import type { OHLaoRealModelPricingSnapshot } from "@/lib/api-types"

const mockForceRefetch = vi.fn(async () => {})
const mockUseOHLaoRealModelPricing = vi.fn()
const mockUseChannels = vi.fn()
let mockIsMainInstance = true
let mockSub2Connected = true

vi.mock("@/lib/ops-workspace-context", () => ({
  useOpsWorkspace: () => ({
    selectedInstanceID: mockIsMainInstance ? "main" : "site:7",
    isMainInstance: mockIsMainInstance,
    selectInstance: vi.fn(),
  }),
}))

vi.mock("@/lib/queries", () => ({
  useSystemCapabilities: () => ({
    data: { sub2api_connected: mockSub2Connected, },
    loading: false,
  }),
  useOHLaoRealModelPricing: (...args: unknown[]) => mockUseOHLaoRealModelPricing(...args),
  useChannels: () => mockUseChannels(),
}))

vi.mock("@/components/monitor/channel-form-dialog", () => ({
  ChannelFormDialog: () => null,
}))

const SAMPLE_SNAPSHOT: OHLaoRealModelPricingSnapshot = {
  range_key: "latest_50",
  range_label: "最新倍率 · 每组近50次",
  range_start: "2026-12-03",
  range_end: "2026-12-03",
  sample_limit: 50,
  generated_at: "2026-12-03T10:30:00+08:00",
  sub2api_connected: true,
  exchange_rates: {
    default_quota_cny_rate: 1.0,
    local_quota_cny_rate: 1.0,
    official_usd_cny_rate: 7.25,
    using_custom_preview: false,
  },
  summary: {
    total_captured_upstream_quota: 50,
    total_expected_upstream_quota: 40,
    total_real_cost_cny: 42.5,
    total_expected_cost_cny: 34.0,
    total_official_cost_usd: 45,
    total_customer_billed_quota: 60,
    total_customer_billed_cny: 60,
    total_profit_cny: 17.5,
    profit_rate: 0.2917,
    avg_cny_per_official_usd: 0.94,
    avg_official_discount_ratio: 0.138,
    real_capture_channels: 2,
    nominal_fallback_channels: 0,
    drift_alert_channels: 1,
    abnormal_channels: 1,
    fluctuating_channels: 0,
    healthy_channels: 1,
  },
  channels: [
    {
      channel_id: 7,
      channel_name: "Demo上游异常",
      channel_type: "newapi",
      site_host: "demo.example.com",
      quota_cny_rate_custom: 1.0,
      base_quota_cny_rate: 1.0,
      discount_rate: 0.85,
      effective_quota_cny_rate: 0.85,
      captured_upstream_quota: 40,
      expected_upstream_quota: 32,
      real_cost_cny: 34,
      expected_cost_cny: 27.2,
      official_cost_usd: 35,
      customer_billed_quota: 46,
      customer_billed_cny: 46,
      profit_cny: 12,
      profit_rate: 0.2609,
      nominal_upstream_ratio: 0.91,
      real_upstream_ratio: 1.14,
      ratio_drift_pct: 25,
      cny_per_official_usd: 0.97,
      official_discount_ratio: 0.134,
      pricing_source: "real_capture",
      cost_source: "recent_50_sample",
      coverage_incomplete: false,
      health_status: "abnormal",
      abnormal_reasons: ["claude 实测偏高 +29.0%"],
      requests: 70,
      total_tokens: 1500000,
      model_count: 6,
      group_count: 2,
      groups: [
        {
          group_name: "codex",
          upstream_ratio: 0.1,
          real_upstream_ratio: 0.1,
          ratio_drift_pct: 0,
          captured_upstream_quota: 1,
          official_cost_usd: 10,
          expected_upstream_quota: 1,
          official_discount_ratio: 0.012,
          requests: 50,
          sample_limit: 50,
          share_pct: 28.6,
        },
        {
          group_name: "claude",
          billing_kind: "token",
          upstream_ratio: 1.24,
          real_upstream_ratio: 1.6,
          ratio_drift_pct: 29.03,
          captured_upstream_quota: 40,
          official_cost_usd: 25,
          expected_upstream_quota: 31,
          official_discount_ratio: 0.145,
          requests: 20,
          sample_limit: 50,
          rate_changed_at: "2026-12-03T08:00:00Z",
          share_pct: 71.4,
        },
        {
          group_name: "image 1K",
          billing_kind: "per_unit",
          avg_unit_cost: 0.005,
          per_unit_requests: 50,
          upstream_ratio: 0.005,
          real_upstream_ratio: null,
          ratio_drift_pct: null,
          captured_upstream_quota: 0.25,
          official_cost_usd: 5.72,
          expected_upstream_quota: 0.25,
          official_discount_ratio: null,
          requests: 50,
          sample_limit: 50,
          share_pct: 10,
        },
      ],
      daily_trend: [1.02, 1.08, 1.25],
      latest_feed: {
        channel_id: 7,
        channel_name: "Demo上游异常",
        kind: "rate_up",
        tag: "涨价",
        text: "claude · ×1.00 → ×1.24",
        occurred_at: "2026-12-03T01:00:00Z",
      },
    },
    {
      channel_id: 8,
      channel_name: "StableUpstream",
      channel_type: "sub2api",
      site_host: "stable.example.com",
      base_quota_cny_rate: 1.0,
      discount_rate: 1.0,
      effective_quota_cny_rate: 1.0,
      captured_upstream_quota: 10,
      expected_upstream_quota: 10,
      real_cost_cny: 10,
      expected_cost_cny: 10,
      official_cost_usd: 10,
      customer_billed_quota: 14,
      customer_billed_cny: 14,
      profit_cny: 4,
      profit_rate: 0.2857,
      nominal_upstream_ratio: 1.0,
      real_upstream_ratio: 1.0,
      ratio_drift_pct: 0,
      cny_per_official_usd: 1.0,
      official_discount_ratio: 0.138,
      pricing_source: "real_capture",
      cost_source: "recent_50_sample",
      coverage_incomplete: false,
      health_status: "healthy",
      requests: 30,
      total_tokens: 400000,
      model_count: 3,
      group_count: 1,
      groups: [
        {
          group_name: "default",
          upstream_ratio: 1.0,
          real_upstream_ratio: 1.0,
          ratio_drift_pct: 0,
          captured_upstream_quota: 10,
          official_cost_usd: 10,
          expected_upstream_quota: 10,
          official_discount_ratio: 0.138,
          requests: 30,
          sample_limit: 50,
          share_pct: 100,
        },
      ],
      daily_trend: [1.0, 1.0],
      latest_feed: {
        channel_id: 8,
        channel_name: "StableUpstream",
        kind: "notice",
        tag: "通知",
        text: "公告不应出现在小卡片中",
        occurred_at: "2026-12-03T02:00:00Z",
      },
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

describe("RealModelPricingPage sample-50 cards view", () => {
  beforeEach(() => {
    mockForceRefetch.mockClear()
    mockIsMainInstance = true
    mockSub2Connected = true
    mockUseOHLaoRealModelPricing.mockClear()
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

  it("renders latest-50 sample cards without duplicate tabs or full-history table columns", () => {
    render(
      <MemoryRouter>
        <RealModelPricingPage />
      </MemoryRouter>,
    )

    expect(screen.getByRole("heading", { name: "实扣成本核验" })).toBeInTheDocument()
    expect(screen.getByText("最新倍率 · 每组近 50 次")).toBeInTheDocument()
    expect(screen.getByText("默认 1 刀 = ¥1")).toBeInTheDocument()
    expect(screen.getByText("Demo上游异常")).toBeInTheDocument()
    expect(screen.getByText("StableUpstream")).toBeInTheDocument()
    expect(screen.getByText("codex")).toBeInTheDocument()
    expect(screen.getByText("claude")).toBeInTheDocument()
    expect(screen.getByText(/29\.2%/)).toBeInTheDocument()

    const abnormalCard = screen.getByText("Demo上游异常").closest('[data-slot="card"]')
    const healthyCard = screen.getByText("StableUpstream").closest('[data-slot="card"]')
    expect(abnormalCard).toHaveClass("ops-card-breathe-danger")
    expect(healthyCard).not.toHaveClass("ops-card-breathe-danger")
    expect(healthyCard).toHaveClass("ops-card-breathe-success")

    // 不应渲染重复顶部二级导航与公告
    expect(screen.queryByLabelText("渠道管理子视图")).not.toBeInTheDocument()
    expect(screen.queryByText("通知")).not.toBeInTheDocument()

    // 切换仅看异常过滤掉稳定渠道
    fireEvent.click(screen.getByRole("switch", { name: "仅看异常" }))
    expect(screen.getByText("Demo上游异常")).toBeInTheDocument()
    expect(screen.queryByText("StableUpstream")).not.toBeInTheDocument()

    // 点击异常小卡片打开分组抽样明细与专属汇率弹窗（不含改价后徽章及全量列）
    fireEvent.click(screen.getByText("Demo上游异常"))
    expect(screen.getByLabelText("Demo上游异常 专属 1 刀汇率 (¥)")).toBeInTheDocument()
    expect(screen.getAllByText("50 次").length).toBeGreaterThanOrEqual(2)
    expect(screen.getByText("20 次")).toBeInTheDocument()
    expect(screen.queryByText("改价后")).not.toBeInTheDocument()
    expect(screen.getAllByText("$0.005/次").length).toBe(2)
    expect(screen.getByText("按次/分辨率")).toBeInTheDocument()
    expect(screen.queryByText("流量占比")).not.toBeInTheDocument()
    expect(screen.queryByText("官价消耗")).not.toBeInTheDocument()
  })

  it("paginates channel cards when more than 6 channels exist", () => {
    const manyChannels = Array.from({ length: 8 }, (_, idx) => ({
      ...SAMPLE_SNAPSHOT.channels[0],
      channel_id: 100 + idx,
      channel_name: `渠道卡片-${idx + 1}`,
      site_host: `node-${idx + 1}.example.com`,
    }))
    mockUseOHLaoRealModelPricing.mockReturnValue({
      data: { ...SAMPLE_SNAPSHOT, channels: manyChannels },
      loading: false,
      fetching: false,
      error: null,
      refetch: vi.fn(),
      forceRefetch: mockForceRefetch,
    })

    render(
      <MemoryRouter>
        <RealModelPricingPage />
      </MemoryRouter>,
    )

    expect(screen.getByText("共 8 个渠道 · 第 1 / 2 页")).toBeInTheDocument()
    expect(screen.getByText("渠道卡片-1")).toBeInTheDocument()
    expect(screen.getByText("渠道卡片-6")).toBeInTheDocument()
    expect(screen.queryByText("渠道卡片-7")).not.toBeInTheDocument()

    fireEvent.click(screen.getByRole("button", { name: "下一页" }))
    expect(screen.getByText("共 8 个渠道 · 第 2 / 2 页")).toBeInTheDocument()
    expect(screen.getByText("渠道卡片-7")).toBeInTheDocument()
    expect(screen.getByText("渠道卡片-8")).toBeInTheDocument()
    expect(screen.queryByText("渠道卡片-1")).not.toBeInTheDocument()
  })

  it("gates detached instances and disconnected Sub2API with enabled=false", () => {
    mockIsMainInstance = false
    const { rerender } = render(
      <MemoryRouter>
        <RealModelPricingPage />
      </MemoryRouter>,
    )
    expect(mockUseOHLaoRealModelPricing).toHaveBeenLastCalledWith(null, undefined, false)
    expect(screen.getByText("实扣成本核验仅作用于 Sub2API 主站")).toBeInTheDocument()

    mockIsMainInstance = true
    mockSub2Connected = false
    rerender(
      <MemoryRouter>
        <RealModelPricingPage />
      </MemoryRouter>,
    )
    expect(mockUseOHLaoRealModelPricing).toHaveBeenLastCalledWith(null, undefined, false)
    expect(screen.getByText("实扣成本核验需接入主站数据源")).toBeInTheDocument()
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
