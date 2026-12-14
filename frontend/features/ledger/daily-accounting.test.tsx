import { fireEvent, render, screen, within } from "@testing-library/react"
import { describe, expect, it, vi } from "vitest"
import type { OHLaoDailyAccountingClosure, OHLaoDailyAccountingRawSnapshot } from "@/lib/api-types"
import { accountingValuesDiffer, canAdoptAccount, closureToDraft } from "./daily-accounting-helpers"
import { ClosedClosuresTableCard } from "./daily-accounting-tables"

const frozen: OHLaoDailyAccountingRawSnapshot = {
  id: 1, business_date: "2025-01-01", customer_revenue: 140,
  channel_cost: 80.1251, external_cost: 3, administrator_cost: 2,
  channel_margin: 59.8749, operating_profit: 56.8749,
  channel_details: [{ channel_id: 1, channel_name: "Test upstream", channel_type: "sub2api",
    customer_revenue: 140, administrator_cost: 2, channel_cost: 80.1251, channel_margin: 59.8749,
    requests: 50, cost_coverage_complete: true }],
  verified_channels: 0, warning_channels: 1, collection_status: "partial",
  collection_error: "record count mismatch", collected_at: "2025-01-02T00:01:00+08:00",
  updated_at: "2025-01-02T00:01:00+08:00",
}
const closure: OHLaoDailyAccountingClosure = {
  ...frozen, version: 2, confirmed_at: "2025-01-02T01:00:00+08:00", raw_snapshot: frozen,
  latest_raw_snapshot: { ...frozen, channel_cost: 79.6251, operating_profit: 57.3749,
    channel_details: [{ ...frozen.channel_details[0], channel_cost: 79.6251 }],
    collection_error: "HTTP 429", collected_at: "2025-01-02T16:00:00+08:00" },
}

function show(item = closure) {
  const onAdoptRaw = vi.fn()
  render(<ClosedClosuresTableCard items={[item]} loading={false} collecting={false}
    retryingDate={null} retryPhase="" adoptingRawID={null}
    mismatchCount={accountingValuesDiffer(item) ? 1 : 0} uncollectedRawCount={0}
    manualDate={item.business_date} onManualDateChange={vi.fn()} onCollectDay={vi.fn()}
    onRetryDay={vi.fn()} onAdoptRaw={onAdoptRaw} onOpenDetails={vi.fn()} onExport={vi.fn()} />)
  return onAdoptRaw
}

describe("daily accounting frozen evidence", () => {
  it("compares the frozen evidence even when a later failed collection changes costs", () => {
    expect(accountingValuesDiffer(closure)).toBe(false)
    expect(closureToDraft(closure).rawChannelCosts).toEqual({ "1:Test upstream": 80.1251 })
    expect(canAdoptAccount(closure.latest_raw_snapshot)).toBe(false)
    show()
    expect(screen.queryByText(/差额/)).not.toBeInTheDocument()
    expect(screen.queryByText(/下次重试/)).not.toBeInTheDocument()
    expect(screen.getByText(/部分失败，待确认/)).toBeInTheDocument()
    expect(screen.getByRole("button", { name: /人工确认采用重采/ })).toBeInTheDocument()
    const cost = screen.getByRole("columnheader", { name: "渠道成本" })
    const table = cost.closest("table")!
    expect(within(table).getByText(/原始.*80\.1251/)).toBeInTheDocument()
  })

  it("only adopts a complete manual result through the separate explicit action", () => {
    const latest = { ...closure.latest_raw_snapshot!, collection_status: "success", warning_channels: 0, collection_error: "" }
    const onAdopt = show({ ...closure, latest_raw_snapshot: latest })
    expect(screen.queryByText(/差额/)).not.toBeInTheDocument()
    fireEvent.click(screen.getByText(/最新重采/))
    fireEvent.click(screen.getByRole("button", { name: "采用重采结果" }))
    expect(onAdopt).toHaveBeenCalledWith(expect.objectContaining({ id: closure.id }), "latest")
  })

  it("shows the difference as current minus original, not the reverse", () => {
    show({ ...closure, channel_cost: 90 })
    expect(screen.getByText(/较原始 \+\$9\.8749/)).toBeInTheDocument()
  })

  it("does not compare a failed first capture as zero", () => {
    const item = { ...closure, raw_snapshot: { ...frozen, collection_status: "failed", channel_cost: 0 } }
    expect(accountingValuesDiffer(item)).toBe(false)
    expect(closureToDraft(item).rawChannelCosts).toEqual({})
    show(item)
    expect(screen.getByText("首采失败")).toBeInTheDocument()
    expect(screen.queryByText(/差额/)).not.toBeInTheDocument()
  })
})
