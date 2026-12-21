import { fireEvent, render, screen, waitFor } from "@testing-library/react"
import { describe, expect, it, vi } from "vitest"
import { SupplyDialog } from "@/features/channel-keys/supply-dialog"
import type { OHLaoGroupEconomicsRow } from "@/lib/api-types"

const mockApiFetch = vi.fn()

vi.mock("@/lib/api", () => ({
  apiFetch: (...args: unknown[]) => mockApiFetch(...args),
}))

describe("SupplyDialog NewAPI PG read-only mode", () => {
  it("prefills GroupRatio sell_rate and allows saving local contract while showing read-only hint with shortcut", async () => {
    mockApiFetch.mockResolvedValueOnce(true)
    const refresh = vi.fn(async () => {})
    const onConfigureAccess = vi.fn()

    const row: OHLaoGroupEconomicsRow = {
      group_id: 101,
      group_name: "vip",
      platform: "newapi",
      sell_rate: 1.35,
      min_unique_providers: 2,
      min_margin_pct: 5,
      active_accounts: 1,
      unique_providers: 1,
      single_provider_risk: true,
      worst_net_margin_pct: null,
      conservative_margin_pct: null,
      accounts: [],
      pricing: {
        mode: "manual",
        manual_rate: 0,
        effective_rate: 0,
        conservative_rate: 0,
        active_overrides: 0,
        configured: 0,
        reason: "已读取 NewAPI 组默认倍率 1.35×；请核对是否含客户专属折扣后点击保存规则",
      },
      coverage: {
        models: ["glm-5"],
        providers: { "glm-5": 1 },
        missing: ["glm-5"],
        pending: false,
        source: "channels",
      },
    }

    render(
      <SupplyDialog
        row={row}
        newAPIBase="/owned-sites/10/newapi/supply"
        readOnly={true}
        canSaveContract={true}
        readOnlyReason="当前仅配置了 PostgreSQL 只读直连"
        onConfigureAccess={onConfigureAccess}
        refresh={refresh}
        autoOpen={true}
      />,
    )

    const rateInput = screen.getByLabelText("保底倍率") as HTMLInputElement
    expect(rateInput.value).toBe("1.35")

    const saveBtn = screen.getByRole("button", { name: "保存规则" })
    expect(saveBtn).toBeEnabled()

    const configBtn = screen.getByRole("button", { name: "补充 Admin API" })
    fireEvent.click(configBtn)
    expect(onConfigureAccess).toHaveBeenCalledTimes(1)

    fireEvent.click(saveBtn)
    await waitFor(() => {
      expect(mockApiFetch).toHaveBeenCalledWith(
        "/owned-sites/10/newapi/supply/contract",
        expect.objectContaining({ method: "POST" }),
      )
      expect(refresh).toHaveBeenCalledTimes(1)
    })
  })
})
