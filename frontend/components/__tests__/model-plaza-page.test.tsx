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
      { id: 17, name: "SIX", type: "sub2api" },
      { id: 3, name: "XT Sub2API", type: "sub2api" },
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
    { channel_id: 17, channel_name: "SIX", group_name: "GPT 002", models: 1 },
    { channel_id: 3, channel_name: "XT Sub2API", group_name: "ChatGPT-Pro", models: 1 },
  ],
  vendors: [{ vendor: "OpenAI", models: 2, distinct_models: 1 }],
  categories: [{ key: "text", models: 2 }],
  billings: [{ key: "token", models: 2 }],
  distinctModels: 1,
  totalOffers: 2,
  linkedModels: 1,
  opportunityModels: 1,
  changeCounts: { added: 1, price_up: 1, price_down: 0, changed: 0, removed: 1 },
  lastSyncAt: "2026-12-16T14:00:00Z",
  autoSync: { enabled: true, intervalText: "每小时（第 0 分）", lastRunAt: "2026-12-16T14:00:00Z", lastSaved: 2 },
}

const SAMPLE_AGGREGATED_RESPONSE = {
  items: [
    {
      model_key: "gpt-6-astra",
      model_name: "gpt-6-astra",
      category: "text",
      vendor: "OpenAI",
      billing_kind: "token",
      channel_count: 2,
      group_count: 2,
      offer_count: 2,
      channels: ["SIX", "XT Sub2API"],
      linked_offer_count: 1,
      key_offer_count: 1,
      linkage_status: "linked",
      best_offer_unlinked: true,
      has_change: true,
      primary_change: "price_up",
      change_counts: { added: 0, price_up: 1, price_down: 0, changed: 0, removed: 0 },
      price_spread_ratio: 4.57,
      best_offer: {
        ID: 1,
        ChannelID: 17,
        ChannelName: "SIX",
        GroupName: "GPT 002",
        GroupID: 302,
        ModelName: "gpt-6-astra",
        Platform: "openai",
        Vendor: "OpenAI",
        Description: "纯福利分组",
        BillingMode: "token",
        BillingExpr: "",
        Category: "text",
        BillingKind: "token",
        Endpoints: "",
        GroupRatio: 0.035,
        InputPrice: 0.00001,
        OutputPrice: 0.00005,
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
        ChangeSummary: "分组倍率 0.03× → 0.035× (+16.7%)",
        PrevGroupRatio: 0.03,
        PrevInputPrice: 0.00001,
        PrevOutputPrice: 0.00005,
        PrevModelRatio: 0,
        PrevModelPrice: 0,
        FetchedAt: "2026-12-16T14:00:00Z",
        channel_type: "sub2api",
        channel_balance: 137.18,
        channel_discount_rate: 1,
        channel_exchange_factor: 1,
        effective_group_ratio: 0.035,
        effective_multiplier: 0.035,
        effective_input_per_1m: 0.35,
        effective_output_per_1m: 1.75,
        official_input_per_1m: 10,
        official_output_per_1m: 50,
        effective_unit_price: 0,
        price_currency: "USD",
        comparable_price: 2.1,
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
          ChannelID: 17,
          ChannelName: "SIX",
          GroupName: "GPT 002",
          GroupID: 302,
          ModelName: "gpt-6-astra",
          Platform: "openai",
          Vendor: "OpenAI",
          Description: "纯福利分组",
          BillingMode: "token",
          BillingExpr: "",
          Category: "text",
          BillingKind: "token",
          Endpoints: "",
          GroupRatio: 0.035,
          InputPrice: 0.00001,
          OutputPrice: 0.00005,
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
          ChangeSummary: "分组倍率 0.03× → 0.035× (+16.7%)",
          PrevGroupRatio: 0.03,
          PrevInputPrice: 0.00001,
          PrevOutputPrice: 0.00005,
          PrevModelRatio: 0,
          PrevModelPrice: 0,
          FetchedAt: "2026-12-16T14:00:00Z",
          channel_type: "sub2api",
          channel_balance: 137.18,
          channel_discount_rate: 1,
          channel_exchange_factor: 1,
          effective_group_ratio: 0.035,
          effective_multiplier: 0.035,
          effective_input_per_1m: 0.35,
          effective_output_per_1m: 1.75,
          official_input_per_1m: 10,
          official_output_per_1m: 50,
          effective_unit_price: 0,
          price_currency: "USD",
          comparable_price: 2.1,
          is_cheapest: true,
          key_status: "none",
          key_count: 0,
          linked_account_count: 0,
          linked_group_count: 0,
          standby_count: 0,
        },
        {
          ID: 2,
          ChannelID: 3,
          ChannelName: "XT Sub2API",
          GroupName: "ChatGPT-Pro",
          GroupID: 42,
          ModelName: "gpt-6-astra",
          Platform: "openai",
          Vendor: "OpenAI",
          Description: "企业稳定组",
          BillingMode: "token",
          BillingExpr: "",
          Category: "text",
          BillingKind: "token",
          Endpoints: "",
          GroupRatio: 0.16,
          InputPrice: 0.00001,
          OutputPrice: 0.00005,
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
          channel_balance: 6.46,
          channel_discount_rate: 1,
          channel_exchange_factor: 1,
          effective_group_ratio: 0.16,
          effective_multiplier: 0.16,
          effective_input_per_1m: 1.6,
          effective_output_per_1m: 8.0,
          official_input_per_1m: 10,
          official_output_per_1m: 50,
          effective_unit_price: 0,
          price_currency: "USD",
          comparable_price: 9.6,
          is_cheapest: false,
          key_status: "linked",
          key_count: 1,
          linked_account_count: 2,
          linked_group_count: 1,
          standby_count: 0,
          key_health_flag: "ok",
          key_names: ["XT-PRO-01"],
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
      channel_name: "SIX",
      group_id: 302,
      group_name: "GPT 002",
      model_name: "gpt-6-astra",
      vendor: "OpenAI",
      category: "text",
      change_type: "price_up",
      change_summary: "分组倍率 0.03× → 0.035× (+16.7%)",
      before_metric: "0.03× ($0.3/$1.5)",
      after_metric: "0.035× ($0.35/$1.75)",
      delta_pct: 16.7,
      detected_at: "2026-12-16T14:00:00Z",
    },
    {
      id: 12,
      channel_id: 3,
      channel_name: "XT Sub2API",
      group_id: 9,
      group_name: "Old Group",
      model_name: "legacy-model",
      vendor: "OpenAI",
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

  it("renders 上游模型广场 with design-system components, aggregated comparison rows, change colors, and key linkage", async () => {
    const { container } = render(
      <MemoryRouter>
        <ModelPlazaPage />
      </MemoryRouter>,
    )

    expect(screen.getByText("上游模型广场")).toBeTruthy()
    await waitFor(() => {
      expect(screen.getByText("gpt-6-astra")).toBeTruthy()
    })

    // 确认彻底不使用原生 <select>
    expect(container.querySelectorAll("select").length).toBe(0)
    // 确认使用了自有 Table 组件与聚合折后价
    expect(container.querySelector('[data-slot="table"]')).toBeTruthy()
    expect(screen.getAllByText("OpenAI").length).toBeGreaterThanOrEqual(2)
    expect(screen.getByText("入 $0.35 / 出 $1.75")).toBeTruthy()
    expect(screen.getByText("价差 4.6×")).toBeTruthy()

    // 展开聚合行查看跨渠道比价子表与密钥池联动按钮
    fireEvent.click(screen.getByLabelText("展开 gpt-6-astra 渠道报价"))
    await waitFor(() => {
      expect(screen.getByText("最低价")).toBeTruthy()
      expect(screen.getByText("去建 Key")).toBeTruthy()
      expect(screen.getByText("已接入 2 号")).toBeTruthy()
      expect(screen.getByText("分组倍率 0.03× → 0.035× (+16.7%)")).toBeTruthy()
    })

    // 切换到「近期异动」视图查看涨价与已下架流水
    fireEvent.click(screen.getByRole("button", { name: /近期异动/ }))
    await waitFor(() => {
      expect(screen.getByText("legacy-model")).toBeTruthy()
      expect(screen.getByText("上游分组已下架")).toBeTruthy()
    })
  })
})
