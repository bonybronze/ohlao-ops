import { beforeEach, describe, expect, it, vi } from "vitest"
import { fireEvent, render, screen, waitFor } from "@testing-library/react"
import { MemoryRouter } from "react-router-dom"

import { ModelPlazaPage } from "@/app/model-plaza-page"

const apiFetchMock = vi.fn()

vi.mock("@/lib/api", () => ({
  apiFetch: (...args: unknown[]) => apiFetchMock(...args),
}))

vi.mock("@/lib/queries", () => ({
  useChannels: () => ({
    data: [
      { id: 17, name: "Upstream-A", type: "sub2api" },
      { id: 15, name: "Upstream-B", type: "sub2api" },
    ],
  }),
}))

vi.mock("sonner", () => ({
  toast: {
    success: vi.fn(),
    error: vi.fn(),
    warning: vi.fn(),
  },
}))

const SAMPLE_GROUPS_RESPONSE = {
  groups: [
    { channel_id: 17, channel_name: "Upstream-A", group_name: "Gemini【企业稳定】", models: 1 },
    { channel_id: 15, channel_name: "Upstream-B", group_name: "【G】gemini-逆向", models: 1 },
  ],
  vendors: [{ vendor: "Google", models: 2, distinct_models: 1 }],
  categories: [{ key: "text", models: 2 }],
  billings: [{ key: "token", models: 2 }],
  distinctModels: 1,
  totalOffers: 2,
  linkedModels: 1,
  opportunityModels: 1,
  mismatchModels: 1,
  mismatchOffers: 1,
  localRefCount: 177,
  changeCounts: { added: 0, price_up: 1, price_down: 0, changed: 0, removed: 1 },
  lastSyncAt: "2026-12-16T14:00:00Z",
  autoSync: { enabled: true, intervalText: "每小时（第 41 分）", lastRunAt: "2026-12-16T14:00:00Z", lastSaved: 2 },
}

const SAMPLE_AGGREGATED_RESPONSE = {
  items: [
    {
      model_key: "gemini-4-neon",
      model_name: "gemini-4-neon",
      category: "text",
      vendor: "Google",
      billing_kind: "token",
      is_cn_model: false,
      reference_input_per_1m: 3,
      reference_output_per_1m: 15,
      reference_source: "local_sub2api",
      has_price_mismatch: true,
      mismatch_offer_count: 1,
      mismatch_channels: ["Upstream-A"],
      channel_count: 2,
      group_count: 2,
      offer_count: 2,
      channels: ["Upstream-A", "Upstream-B"],
      linked_offer_count: 1,
      key_offer_count: 1,
      linkage_status: "linked",
      best_offer_unlinked: true,
      has_change: true,
      primary_change: "price_up",
      change_counts: { added: 0, price_up: 1, price_down: 0, changed: 0, removed: 0 },
      price_spread_ratio: 2.22,
      best_offer: {
        ID: 1,
        ChannelID: 15,
        ChannelName: "Upstream-B",
        GroupName: "【G】gemini-逆向",
        GroupID: 201,
        ModelName: "gemini-4-neon",
        Platform: "gemini",
        Vendor: "Google",
        Description: "逆向组",
        BillingMode: "token",
        BillingExpr: "",
        Category: "text",
        BillingKind: "token",
        Endpoints: "",
        GroupRatio: 0.3,
        InputPrice: 0,
        OutputPrice: 0,
        CacheReadPrice: 0,
        CacheWritePrice: 0,
        PerRequestPrice: 0,
        ModelRatio: 0,
        CompletionRatio: 0,
        ModelPrice: 0,
        QuotaType: 0,
        PricingJSON: "{}",
        OfficialJSON: "{}",
        RawJSON: "{}",
        ChangeStatus: "",
        ChangeSummary: "",
        PrevGroupRatio: 0,
        PrevInputPrice: 0,
        PrevOutputPrice: 0,
        PrevModelRatio: 0,
        PrevModelPrice: 0,
        FetchedAt: "2026-12-16T14:00:00Z",
        channel_type: "sub2api",
        channel_balance: 12,
        channel_discount_rate: 1,
        channel_exchange_factor: 1,
        effective_group_ratio: 0.3,
        effective_multiplier: 0.3,
        standard_input_per_1m: 0,
        standard_output_per_1m: 0,
        is_default_official: true,
        reference_input_per_1m: 3,
        reference_output_per_1m: 15,
        reference_source: "local_sub2api",
        price_vs_official_status: "default_official",
        price_vs_official_delta_pct: 0,
        price_vs_official_note: "未单标价格，默认按官价计",
        standard_price_multiplier: 1,
        effective_official_ratio: 0.3,
        is_cn_model: false,
        effective_input_per_1m: 0,
        effective_output_per_1m: 0,
        official_input_per_1m: 0,
        official_output_per_1m: 0,
        effective_unit_price: 0,
        price_currency: "USD",
        comparable_price: 0,
        is_cheapest: true,
        key_status: "none",
        key_count: 0,
        linked_account_count: 0,
        linked_group_count: 0,
        standby_count: 0,
      },
      offers: [
        {
          ID: 1,
          ChannelID: 15,
          ChannelName: "Upstream-B",
          GroupName: "【G】gemini-逆向",
          GroupID: 201,
          ModelName: "gemini-4-neon",
          Platform: "gemini",
          Vendor: "Google",
          Description: "逆向组",
          BillingMode: "token",
          BillingExpr: "",
          Category: "text",
          BillingKind: "token",
          Endpoints: "",
          GroupRatio: 0.3,
          InputPrice: 0,
          OutputPrice: 0,
          CacheReadPrice: 0,
          CacheWritePrice: 0,
          PerRequestPrice: 0,
          ModelRatio: 0,
          CompletionRatio: 0,
          ModelPrice: 0,
          QuotaType: 0,
          PricingJSON: "{}",
          OfficialJSON: "{}",
          RawJSON: "{}",
          ChangeStatus: "",
          ChangeSummary: "",
          PrevGroupRatio: 0,
          PrevInputPrice: 0,
          PrevOutputPrice: 0,
          PrevModelRatio: 0,
          PrevModelPrice: 0,
          FetchedAt: "2026-12-16T14:00:00Z",
          channel_type: "sub2api",
          channel_balance: 12,
          channel_discount_rate: 1,
          channel_exchange_factor: 1,
          effective_group_ratio: 0.3,
          effective_multiplier: 0.3,
          standard_input_per_1m: 0,
          standard_output_per_1m: 0,
          is_default_official: true,
          reference_input_per_1m: 3,
          reference_output_per_1m: 15,
          reference_source: "local_sub2api",
          price_vs_official_status: "default_official",
          price_vs_official_delta_pct: 0,
          price_vs_official_note: "未单标价格，默认按官价计",
          standard_price_multiplier: 1,
          effective_official_ratio: 0.3,
          is_cn_model: false,
          effective_input_per_1m: 0,
          effective_output_per_1m: 0,
          official_input_per_1m: 0,
          official_output_per_1m: 0,
          effective_unit_price: 0,
          price_currency: "USD",
          comparable_price: 0,
          is_cheapest: true,
          key_status: "none",
          key_count: 0,
          linked_account_count: 0,
          linked_group_count: 0,
          standby_count: 0,
        },
        {
          ID: 2,
          ChannelID: 17,
          ChannelName: "Upstream-A",
          GroupName: "Gemini【企业稳定】",
          GroupID: 101,
          ModelName: "gemini-4-neon",
          Platform: "gemini",
          Vendor: "Google",
          Description: "企业稳定组",
          BillingMode: "token",
          BillingExpr: "",
          Category: "text",
          BillingKind: "token",
          Endpoints: "",
          GroupRatio: 0.5,
          InputPrice: 0.000004,
          OutputPrice: 0.00002,
          CacheReadPrice: 0,
          CacheWritePrice: 0,
          PerRequestPrice: 0,
          ModelRatio: 0,
          CompletionRatio: 0,
          ModelPrice: 0,
          QuotaType: 0,
          PricingJSON: "{}",
          OfficialJSON: "{}",
          RawJSON: "{}",
          ChangeStatus: "price_up",
          ChangeSummary: "分组倍率 0.4× → 0.5× (+25.0%)",
          PrevGroupRatio: 0.4,
          PrevInputPrice: 0.000004,
          PrevOutputPrice: 0.00002,
          PrevModelRatio: 0,
          PrevModelPrice: 0,
          FetchedAt: "2026-12-16T14:00:00Z",
          channel_type: "sub2api",
          channel_balance: 137.18,
          channel_discount_rate: 1,
          channel_exchange_factor: 1,
          effective_group_ratio: 0.5,
          effective_multiplier: 0.5,
          standard_input_per_1m: 4,
          standard_output_per_1m: 20,
          is_default_official: false,
          reference_input_per_1m: 3,
          reference_output_per_1m: 15,
          reference_source: "local_sub2api",
          price_vs_official_status: "mismatch_high",
          price_vs_official_delta_pct: 33.3,
          price_vs_official_note: "高于官价 +33.3%",
          standard_price_multiplier: 1.3333,
          effective_official_ratio: 0.6667,
          is_cn_model: false,
          effective_input_per_1m: 2,
          effective_output_per_1m: 10,
          official_input_per_1m: 4,
          official_output_per_1m: 20,
          effective_unit_price: 0,
          price_currency: "USD",
          comparable_price: 12,
          is_cheapest: false,
          key_status: "linked",
          key_count: 1,
          linked_account_count: 2,
          linked_group_count: 1,
          standby_count: 0,
          key_health_flag: "ok",
          key_names: ["UPA-GEM-01"],
        },
      ],
    },
  ],
  total: 1,
  total_offers: 2,
}

const SAMPLE_CHANGES_RESPONSE = {
  items: [
    {
      id: 11,
      channel_id: 17,
      channel_name: "Upstream-A",
      group_id: 101,
      group_name: "Gemini【企业稳定】",
      model_name: "gemini-4-neon",
      vendor: "Google",
      category: "text",
      change_type: "price_up",
      change_summary: "分组倍率 0.4× → 0.5× (+25.0%)",
      before_metric: "0.4×",
      after_metric: "0.5×",
      delta_pct: 25,
      detected_at: "2026-12-16T14:00:00Z",
    },
    {
      id: 12,
      channel_id: 15,
      channel_name: "Upstream-B",
      group_id: 9,
      group_name: "Old Group",
      model_name: "legacy-model",
      vendor: "Google",
      category: "text",
      change_type: "removed",
      change_summary: "上游分组已下架",
      before_metric: "$1 / $3",
      after_metric: "",
      delta_pct: 0,
      detected_at: "2026-12-16T13:55:00Z",
    },
  ],
  total: 2,
  counts: { added: 0, price_up: 1, price_down: 0, changed: 0, removed: 1 },
}

describe("ModelPlazaPage (上游模型广场)", () => {
  beforeEach(() => {
    apiFetchMock.mockReset()
    apiFetchMock.mockImplementation((path: string) => {
      if (path.startsWith("/ohlao/upstream-models/groups")) {
        return Promise.resolve(SAMPLE_GROUPS_RESPONSE)
      }
      if (path.startsWith("/ohlao/upstream-models/aggregated")) {
        return Promise.resolve(SAMPLE_AGGREGATED_RESPONSE)
      }
      if (path.startsWith("/ohlao/upstream-models/changes")) {
        return Promise.resolve(SAMPLE_CHANGES_RESPONSE)
      }
      if (path.startsWith("/ohlao/upstream-models?")) {
        return Promise.resolve({
          items: SAMPLE_AGGREGATED_RESPONSE.items[0].offers,
          total: 2,
        })
      }
      return Promise.resolve({})
    })
  })

  it("displays standard prices vs official benchmark, flags mismatches in red, marks unpriced as 默认官价, and uses design-system components", async () => {
    const { container } = render(
      <MemoryRouter>
        <ModelPlazaPage />
      </MemoryRouter>,
    )

    expect(screen.getByText("上游模型广场")).toBeTruthy()
    await waitFor(() => {
      expect(screen.getByText("gemini-4-neon")).toBeTruthy()
    })

    // 确认无原生 <select>、使用自有 Table 组件
    expect(container.querySelectorAll("select").length).toBe(0)
    expect(container.querySelector('[data-slot="table"]')).toBeTruthy()
    // 确认顶部导航链接按钮去重（实扣倍率核验已在 RouteViewTabs 中）且完整透传 Radix Slot (<Button asChild>) 样式与属性
    for (const label of ["全网密钥池", "倍率守护"]) {
      const linkBtn = screen.getByRole("link", { name: label })
      expect(linkBtn.getAttribute("data-slot")).toBe("button")
      expect(linkBtn.className).toContain("inline-flex")
      expect(linkBtn.className).toContain("border")
      expect(linkBtn.className).toContain("h-8")
    }
    expect(screen.queryByRole("link", { name: "倍率核验" })).toBeNull()
    expect(screen.getByRole("link", { name: "实扣倍率核验" })).toBeTruthy()
    // 确认主表展示基准官价、偏离官价告警与等效倍率
    expect(screen.getByText("入 $3 / 出 $15")).toBeTruthy()
    expect(screen.getByText("1 组偏离官价")).toBeTruthy()
    expect(screen.getByText("0.3×")).toBeTruthy()
    expect(screen.getByText("官价尺：我方主站 177 模型（国模 1:1）")).toBeTruthy()

    // 展开聚合行核查：Upstream-B 显「默认官价」，Upstream-A 显标红「入 $4 / 出 $20」+「高于官价 +33.3%」+「折合 0.6667×」
    fireEvent.click(screen.getByLabelText("展开 gemini-4-neon 渠道报价"))
    await waitFor(() => {
      expect(screen.getByText("默认官价")).toBeTruthy()
      const mismatchPrice = screen.getByText("入 $4 / 出 $20")
      expect(mismatchPrice.className).toContain("text-danger")
      expect(screen.getByText("高于官价 +33.3%")).toBeTruthy()
      expect(screen.getByText("折合 0.6667×")).toBeTruthy()
      expect(screen.getByText("去建 Key")).toBeTruthy()
      expect(screen.getByText("已接入 2 号")).toBeTruthy()
    })

    // 切换到「近期异动」视图检查下架记录
    fireEvent.click(screen.getByRole("button", { name: /近期异动/ }))
    await waitFor(() => {
      expect(screen.getByText("legacy-model")).toBeTruthy()
      expect(screen.getByText("上游分组已下架")).toBeTruthy()
    })

    // 确认全部 6 张 KPI 卡片均可点击联动
    const kpiButtons = Array.from(container.querySelectorAll<HTMLButtonElement>('button[data-slot="card"][data-interactive="true"]'))
    expect(kpiButtons.length).toBe(6)

    apiFetchMock.mockClear()
    fireEvent.click(screen.getByTitle("点击筛选标准价与基准官价不一致的模型"))
    await waitFor(() => {
      expect(
        apiFetchMock.mock.calls.some(
          ([path]) => typeof path === "string" && path.includes("/ohlao/upstream-models/aggregated") && path.includes("price_check=mismatch"),
        ),
      ).toBe(true)
    })

    apiFetchMock.mockClear()
    fireEvent.click(screen.getByTitle("点击按渠道与分组明细查看全部报价"))
    await waitFor(() => {
      expect(
        apiFetchMock.mock.calls.some(
          ([path]) => typeof path === "string" && path.startsWith("/ohlao/upstream-models?"),
        ),
      ).toBe(true)
    })

    apiFetchMock.mockClear()
    fireEvent.click(screen.getByTitle("点击查看全部聚合模型并重置筛选"))
    await waitFor(() => {
      expect(
        apiFetchMock.mock.calls.some(
          ([path]) => typeof path === "string" && path.includes("/ohlao/upstream-models/aggregated") && !path.includes("price_check="),
        ),
      ).toBe(true)
    })
  }, 15000)

  it("renders peak_valley offers with non-mismatch badge instead of red official deviation", async () => {
    const { formatStandardOfferPrice } = await import("@/features/model-plaza/pricing")
    const formatted = formatStandardOfferPrice({
      ...(SAMPLE_AGGREGATED_RESPONSE.items[0].offers[0] as unknown as import("@/features/model-plaza/types").EnrichedUpstreamModelOffer),
      ModelName: "deepseek-v4.1-flash",
      Vendor: "DeepSeek",
      GroupName: "deepseek 官key",
      GroupRatio: 0.3,
      is_default_official: false,
      standard_input_per_1m: 1,
      standard_output_per_1m: 4,
      reference_input_per_1m: 2,
      reference_output_per_1m: 8,
      reference_source: "local_sub2api",
      price_vs_official_status: "peak_valley",
      price_vs_official_note: "峰谷官价 · 谷时 0.50×（峰 2/8）",
      standard_price_multiplier: 0.5,
      effective_official_ratio: 0.15,
      is_cn_model: true,
      cn_conversion_mode: "cny_1to1",
    })
    expect(formatted.isMismatch).toBe(false)
    expect(formatted.isPeakValley).toBe(true)
    expect(formatted.peakValleyLabel).toBe("峰谷官价")
    expect(formatted.primary).toBe("入 1 / 出 4")
  })

  it("shows interactive partial-failure popover with retry-failed-channel action", async () => {
    apiFetchMock.mockImplementation((path: string) => {
      if (path.startsWith("/ohlao/upstream-models/groups")) {
        return Promise.resolve({
          ...SAMPLE_GROUPS_RESPONSE,
          autoSync: {
            ...SAMPLE_GROUPS_RESPONSE.autoSync,
            lastError: "Upstream-A: HTTP 502 bad gateway",
            notEnabledChannels: ["Legacy-Relay"],
          },
        })
      }
      if (path.startsWith("/ohlao/upstream-models/aggregated")) {
        return Promise.resolve(SAMPLE_AGGREGATED_RESPONSE)
      }
      if (path.startsWith("/ohlao/upstream-models/sync")) {
        return Promise.resolve({ ok: 1, failed: 0, saved: 2, elapsed: "120ms", items: [] })
      }
      return Promise.resolve({})
    })

    render(
      <MemoryRouter>
        <ModelPlazaPage />
      </MemoryRouter>,
    )

    const failTrigger = await screen.findByRole("button", { name: /部分失败（1）· 查看详情/ })
    fireEvent.click(failTrigger)
    expect(await screen.findByText("Upstream-A: HTTP 502 bad gateway")).toBeTruthy()
    const retryFailedBtn = screen.getByRole("button", { name: /仅重抓失败渠道（1）/ })
    fireEvent.click(retryFailedBtn)
    await waitFor(() => {
      expect(
        apiFetchMock.mock.calls.some(
          ([path]) => typeof path === "string" && path === "/ohlao/upstream-models/sync?channel_ids=17",
        ),
      ).toBe(true)
    })
  })
})
