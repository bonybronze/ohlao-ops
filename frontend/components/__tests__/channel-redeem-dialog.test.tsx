import { fireEvent, render, screen, waitFor } from "@testing-library/react"
import { beforeEach, describe, expect, it, vi } from "vitest"
import { ChannelRedeemDialog } from "@/components/monitor/channel-redeem-dialog"
import type { Channel } from "@/lib/api-types"

const apiFetchMock = vi.fn()

vi.mock("@/lib/api", () => ({
  apiFetch: (...args: unknown[]) => apiFetchMock(...args),
}))

vi.mock("@/lib/refresh-context", () => ({
  useTriggerRefresh: () => vi.fn(),
}))

const sampleChannel: Channel = {
  id: 17,
  name: "Upstream-A",
  type: "sub2api",
  site_url: "https://upstream-a.example.com",
  username: "",
  credential_mode: "token",
  sort_order: 1,
  turnstile_enabled: false,
  ignore_announcements: false,
  subscription_enabled: false,
  proxy_enabled: false,
  balance_threshold: 0,
  monitor_enabled: true,
  login_extra_params: "",
  recharge_multiplier_mode: "divide",
  discount_rate: 1,
  non_beijing_day_reset: false,
  last_balance: 7.1,
  today_cost: 0,
  total_cost: 0,
  last_error: "",
  created_at: "2026-12-01T00:00:00Z",
  updated_at: "2026-12-10T00:00:00Z",
}

describe("ChannelRedeemDialog", () => {
  beforeEach(() => {
    apiFetchMock.mockReset()
  })

  it("shows edit-channel shortcut when upstream denies Personal API Key writes", async () => {
    apiFetchMock.mockRejectedValueOnce(
      new Error("上游禁止使用 Personal API Key（个人只读令牌）执行在线兑换；请编辑渠道改用「账密登录」"),
    )
    const onOpenChange = vi.fn()
    const onEditChannel = vi.fn()

    render(
      <ChannelRedeemDialog
        open
        onOpenChange={onOpenChange}
        channel={sampleChannel}
        onEditChannel={onEditChannel}
      />,
    )

    fireEvent.change(screen.getByPlaceholderText("请输入兑换码"), { target: { value: "CODE-123" } })
    fireEvent.click(screen.getByRole("button", { name: "立即兑换" }))

    expect(await screen.findByRole("alert")).toHaveTextContent(/Personal API Key/)
    const editBtn = screen.getByRole("button", { name: "去编辑渠道凭据" })
    fireEvent.click(editBtn)
    expect(onOpenChange).toHaveBeenCalledWith(false)
    expect(onEditChannel).toHaveBeenCalledWith(sampleChannel)
  })

  it("does not show edit-channel shortcut for generic redeem failures", async () => {
    apiFetchMock.mockRejectedValueOnce(new Error("sub2api redeem: status 400: 兑换码已使用"))

    render(
      <ChannelRedeemDialog
        open
        onOpenChange={vi.fn()}
        channel={sampleChannel}
        onEditChannel={vi.fn()}
      />,
    )

    fireEvent.change(screen.getByPlaceholderText("请输入兑换码"), { target: { value: "USED-CODE" } })
    fireEvent.click(screen.getByRole("button", { name: "立即兑换" }))

    await waitFor(() => {
      expect(screen.getByRole("alert")).toHaveTextContent(/兑换码已使用/)
    })
    expect(screen.queryByRole("button", { name: "去编辑渠道凭据" })).not.toBeInTheDocument()
  })
})
