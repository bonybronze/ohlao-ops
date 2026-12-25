import { render, screen } from "@testing-library/react"
import { describe, expect, it } from "vitest"
import { PlatformBadge } from "@/components/ui/platform-badge"
import { groupAccounts } from "@/features/scheduler/shared"
import type { OHLaoSchedulerAccount, OHLaoSchedulerGroup } from "@/lib/api-types"

function makeAccount(partial: Partial<OHLaoSchedulerAccount> & { id: number; name: string }): OHLaoSchedulerAccount {
  return {
    platform: "openai",
    base_url: "https://example.com",
    status: "active",
    schedulable: true,
    concurrency: 5,
    priority: 10,
    rate_guard_exempt: false,
    groups: [],
    group_rates: [],
    channels: [],
    requests_1h: 0,
    errors_1h: 0,
    error_rate_1h: 0,
    stream_requests_1h: 0,
    slow_ttft_1h: 0,
    updated_at: "2026-12-24T00:00:00Z",
    ...partial,
  }
}

describe("Scheduler empty/ungrouped grouping and PlatformBadge", () => {
  const groups: OHLaoSchedulerGroup[] = [
    { id: 1, name: " Kimi ", platform: "openai", status: "active", rate_multiplier: 0.15 },
    { id: 2, name: "EmptyAnthropic", platform: "anthropic", status: "active", rate_multiplier: 0.2 },
  ]

  it("includes empty local groups, trims whitespace names, and creates synthetic ungrouped section (id=0)", () => {
    const accounts = [
      makeAccount({ id: 10, name: "kimi-1", groups: ["Kimi"] }),
      makeAccount({ id: 11, name: "orphan-1", groups: [] }),
    ]

    const sections = groupAccounts(accounts, "group", groups)
    const byName = new Map(sections.map((s) => [s.name, s]))

    expect(byName.get("Kimi")?.group?.id).toBe(1)
    expect(byName.get("Kimi")?.accounts).toHaveLength(1)
    expect(byName.get("EmptyAnthropic")?.group?.id).toBe(2)
    expect(byName.get("EmptyAnthropic")?.accounts).toHaveLength(0)
    expect(byName.get("未分组")?.group?.id).toBe(0)
    expect(byName.get("未分组")?.accounts).toHaveLength(1)
  })

  it("omits unrelated empty groups when searchQuery is active while matching empty groups by name or platform", () => {
    const accounts = [makeAccount({ id: 10, name: "kimi-1", groups: ["Kimi"] })]

    const filteredByKimi = groupAccounts(accounts, "group", groups, "kimi")
    expect(filteredByKimi.map((s) => s.name)).toEqual(["Kimi"])

    const filteredByPlatform = groupAccounts([], "group", groups, "anthropic")
    expect(filteredByPlatform.map((s) => s.name)).toEqual(["EmptyAnthropic"])
  })

  it("renders distinct PlatformBadge icons and labels per platform", () => {
    const { container } = render(
      <div>
        <PlatformBadge platform="openai" />
        <PlatformBadge platform="anthropic" />
        <PlatformBadge platform="gemini" />
        <PlatformBadge platform="antigravity" />
      </div>,
    )

    expect(screen.getByText("OpenAI")).toBeInTheDocument()
    expect(screen.getByText("Anthropic")).toBeInTheDocument()
    expect(screen.getByText("Gemini")).toBeInTheDocument()
    expect(screen.getByText("Antigravity")).toBeInTheDocument()
    expect(container.querySelectorAll("svg")).toHaveLength(4)
  })

  it("plain PlatformBadge is icon + text with no capsule border or background", () => {
    const { container } = render(<PlatformBadge platform="openai" compact plain />)
    const badge = container.querySelector('[data-platform="openai"]')
    expect(badge).toBeTruthy()
    expect(badge?.className).not.toMatch(/border|bg-|ops-badge-radius/)
    expect(screen.getByText("OpenAI")).toBeInTheDocument()
  })
})
