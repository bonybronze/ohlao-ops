import { fireEvent, render, screen } from "@testing-library/react"
import { MemoryRouter } from "react-router-dom"
import { beforeEach, describe, expect, it, vi } from "vitest"
import { TooltipProvider } from "@/components/ui/tooltip"
import {
  ChannelCards,
  compareChannelsByMode,
  matchesChannelQuickFilter,
  matchesChannelSearch,
} from "@/features/channels/channel-cards"
import { ChannelFormDialog, formatRatePreviewValue } from "@/features/channels/channel-form-dialog"
import type { Channel } from "@/lib/api-types"

if (typeof globalThis.ResizeObserver === "undefined") {
  globalThis.ResizeObserver = class ResizeObserver {
    observe() {}
    unobserve() {}
    disconnect() {}
  } as unknown as typeof globalThis.ResizeObserver
}

vi.mock("@/lib/queries", () => ({
  useChannels: () => ({ data: [], loading: false, fetching: false, error: null, refetch: vi.fn() }),
  useChannelRates: () => ({ data: [], loading: false, fetching: false, error: null, refetch: vi.fn() }),
  useOwnedSites: () => ({ data: [], loading: false, fetching: false, error: null, refetch: vi.fn() }),
  useRateChanges: () => ({ data: { items: [], total: 0 }, loading: false, fetching: false, error: null, refetch: vi.fn() }),
  useCaptchaConfigs: () => ({ data: [], loading: false, fetching: false, error: null, refetch: vi.fn() }),
}))

vi.mock("@/lib/ops-workspace-context", () => ({
  useOpsWorkspace: () => ({
    selectedInstanceID: "main",
    isMainInstance: true,
    isDual: false,
  }),
}))

vi.mock("@/lib/refresh-context", () => ({
  useTriggerRefresh: () => vi.fn(),
}))

function makeChannel(overrides: Partial<Channel> & { id: number; name: string }): Channel {
  return {
    type: "sub2api",
    site_url: `https://vendor-${overrides.id}.example`,
    username: `user_${overrides.id}`,
    sort_order: overrides.id,
    credential_mode: "password",
    login_extra_params: "",
    turnstile_enabled: false,
    ignore_announcements: false,
    subscription_enabled: false,
    proxy_enabled: false,
    balance_threshold: 0,
    recharge_multiplier_mode: "divide",
    discount_rate: 1,
    non_beijing_day_reset: false,
    monitor_enabled: true,
    last_balance: 50,
    today_cost: 5,
    total_cost: 100,
    created_at: "2026-12-01T00:00:00Z",
    updated_at: "2026-12-18T00:00:00Z",
    ...overrides,
  }
}

describe("Channel rate precision & step validation (#24, #25)", () => {
  it("formats rate preview with min 2 decimals and preserves significant precision", () => {
    expect(formatRatePreviewValue(1)).toBe("1.00")
    expect(formatRatePreviewValue(1.001)).toBe("1.001")
    expect(formatRatePreviewValue(0.001)).toBe("0.001")
    expect(formatRatePreviewValue(1.001 * 0.85)).toBe("0.85085")
  })

  it("allows 1, 0.85, 1.001, 0.001, 100 and rejects out-of-range in quota_cny_rate input", () => {
    render(
      <TooltipProvider>
        <ChannelFormDialog open onOpenChange={vi.fn()} />
      </TooltipProvider>,
    )
    const input = screen.getByLabelText(/1 刀换算人民币/) as HTMLInputElement
    expect(input.getAttribute("step")).toBe("any")

    for (const valid of ["1", "1.00", "0.85", "1.001", "0.001", "100"]) {
      fireEvent.change(input, { target: { value: valid } })
      expect(input.checkValidity(), `expected ${valid} to be valid`).toBe(true)
    }
    for (const invalid of ["0.0009", "100.001"]) {
      fireEvent.change(input, { target: { value: invalid } })
      expect(input.checkValidity(), `expected ${invalid} to be invalid`).toBe(false)
    }

    fireEvent.change(input, { target: { value: "0.001" } })
    expect(screen.getByText(/实付 ¥0\.001 \/ 刀/)).toBeInTheDocument()
  })
})

describe("ChannelCards search, quick filters, sort, and true All pagination (#19, #21, #23, #26)", () => {
  beforeEach(() => {
    localStorage.clear()
  })

  it("sorts balances numerically with null values pinned to the end in both directions", () => {
    const items = [
      makeChannel({ id: 1, name: "c1", last_balance: 1 }),
      makeChannel({ id: 2, name: "c2", last_balance: 100 }),
      makeChannel({ id: 3, name: "c3", last_balance: -2 }),
      makeChannel({ id: 4, name: "c4", last_balance: null }),
      makeChannel({ id: 5, name: "c5", last_balance: 0 }),
      makeChannel({ id: 6, name: "c6", last_balance: 10 }),
      makeChannel({ id: 7, name: "c7", last_balance: 500 }),
    ]
    const emptyChanges = new Map<number, number>()
    const desc = [...items].sort((a, b) => compareChannelsByMode(a, b, "balance-desc", emptyChanges))
    expect(desc.map((c) => c.last_balance)).toEqual([500, 100, 10, 1, 0, -2, null])

    const asc = [...items].sort((a, b) => compareChannelsByMode(a, b, "balance-asc", emptyChanges))
    expect(asc.map((c) => c.last_balance)).toEqual([-2, 0, 1, 10, 100, 500, null])
  })

  it("matches normalized site URLs and distinguishes depleted, unfetched, failed, and paused", () => {
    const depleted = makeChannel({ id: 1, name: "Zero", site_url: "https://API.Foo.Example/", username: "alice", last_balance: 0, balance_threshold: 0 })
    const unfetched = makeChannel({ id: 2, name: "Idle", site_url: "https://api.foo.example", username: "bob", last_balance: null })
    const paused = makeChannel({ id: 3, name: "Paused", monitor_enabled: false, last_error: "timeout", last_balance: -1 })

    expect(matchesChannelSearch(depleted, "api.foo.example")).toBe(true)
    expect(matchesChannelSearch(depleted, "https://api.foo.example/")).toBe(true)
    expect(matchesChannelSearch(depleted, "alice")).toBe(true)
    expect(matchesChannelSearch(depleted, "bob")).toBe(false)

    expect(matchesChannelQuickFilter(depleted, "depleted")).toBe(true)
    expect(matchesChannelQuickFilter(unfetched, "depleted")).toBe(false)
    expect(matchesChannelQuickFilter(unfetched, "unfetched")).toBe(true)
    expect(matchesChannelQuickFilter(paused, "paused")).toBe(true)
    expect(matchesChannelQuickFilter(paused, "failed")).toBe(false)
  })

  it("renders all 52 channels when true All pagination preference is active and filters across pages", () => {
    localStorage.setItem("ohlao_ops_channel_page_size_v1", "all")
    const list: Channel[] = Array.from({ length: 52 }, (_, i) =>
      makeChannel({
        id: i + 1,
        name: `Channel-${String(i + 1).padStart(2, "0")}`,
        site_url: i === 50 ? "https://special-51.example" : `https://vendor-${i + 1}.example`,
        last_balance: i === 51 ? -5 : 100 + i,
      }),
    )

    render(
      <MemoryRouter>
        <TooltipProvider>
          <ChannelCards channels={list} channelsLoading={false} channelsFetching={false} channelsError={null} />
        </TooltipProvider>
      </MemoryRouter>,
    )

    expect(screen.getByText("Channel-51")).toBeInTheDocument()
    expect(screen.getByText("Channel-52")).toBeInTheDocument()

    // Filter by depleted (should show only Channel-52 with -5 balance)
    fireEvent.click(screen.getByRole("button", { name: /耗尽\/为负/ }))
    expect(screen.getByText("Channel-52")).toBeInTheDocument()
    expect(screen.queryByText("Channel-51")).not.toBeInTheDocument()

    // Reset filter and search by normalized domain
    fireEvent.click(screen.getByRole("button", { name: "清空筛选" }))
    const search = screen.getByLabelText("搜索渠道")
    fireEvent.change(search, { target: { value: "special-51.example" } })
    expect(screen.getByText("Channel-51")).toBeInTheDocument()
    expect(screen.queryByText("Channel-52")).not.toBeInTheDocument()

    // 分页条紧跟渠道卡片，不得用 mt-auto 拉伸出大块底部留白
    const section = document.querySelector("section")
    expect(section?.className).not.toContain("h-full")
    const cardsGrid = section?.querySelector("[data-channel-card-id]")?.parentElement
    expect(cardsGrid?.nextElementSibling?.className ?? "").not.toContain("mt-auto")
  }, 20_000)

  it("hides unsupported actions on ollama/third_party_media while preserving redeem on newapi/sub2api", () => {
    const list: Channel[] = [
      makeChannel({ id: 1, name: "OllamaCloud", type: "ollama", last_balance: 25 }),
      makeChannel({ id: 2, name: "ThirdPartyMediaOne", type: "third_party_media", last_balance: 40 }),
      makeChannel({ id: 3, name: "Sub2Main", type: "sub2api", last_balance: 80 }),
      makeChannel({ id: 4, name: "NewAPIMain", type: "newapi", last_balance: 60 }),
    ]

    const { container } = render(
      <MemoryRouter>
        <TooltipProvider>
          <ChannelCards channels={list} channelsLoading={false} channelsFetching={false} channelsError={null} />
        </TooltipProvider>
      </MemoryRouter>,
    )

    const ollamaCard = container.querySelector('[data-channel-card-id="1"]')!
    const thirdPartyCard = container.querySelector('[data-channel-card-id="2"]')!
    const sub2Card = container.querySelector('[data-channel-card-id="3"]')!
    const newapiCard = container.querySelector('[data-channel-card-id="4"]')!

    for (const card of [ollamaCard, thirdPartyCard]) {
      expect(card.textContent).not.toContain("密钥")
      expect(card.textContent).toContain("同步")
      expect(card.textContent).toContain("打开充值")
      const moreBtn = card.querySelector('button[aria-haspopup="menu"]')!
      fireEvent.keyDown(moreBtn, { key: "Enter" })
      expect(document.body.textContent).not.toContain("测试登录")
      expect(document.body.textContent).not.toContain("兑换卡密")
      fireEvent.keyDown(document.activeElement ?? moreBtn, { key: "Escape" })
    }
    for (const card of [sub2Card, newapiCard]) {
      expect(card.textContent).toContain("密钥")
      expect(card.textContent).toContain("同步")
      expect(card.textContent).toContain("打开充值")
      const moreBtn = card.querySelector('button[aria-haspopup="menu"]')!
      fireEvent.keyDown(moreBtn, { key: "Enter" })
      expect(document.body.textContent).toContain("测试登录")
      expect(document.body.textContent).toContain("兑换卡密")
      fireEvent.keyDown(document.activeElement ?? moreBtn, { key: "Escape" })
    }
  })
})
