import { beforeEach, describe, expect, it, vi } from "vitest"
import { fireEvent, render, screen, waitFor } from "@testing-library/react"

import { MediaPricingCalculatorDialog } from "@/features/model-plaza/media-pricing-calculator-dialog"
import { MODEL_ALIAS_STORAGE_KEY } from "@/features/model-plaza/media-pricing/resolver"

const apiFetchMock = vi.fn()

vi.mock("@/lib/api", () => ({
  apiFetch: (...args: unknown[]) => apiFetchMock(...args),
}))

vi.mock("sonner", () => ({
  toast: {
    success: vi.fn(),
    error: vi.fn(),
    warning: vi.fn(),
  },
}))

const SOURCE = {
  id: 101,
  channelId: 4,
  channelName: "NewToken",
  groupName: "sd-官转3.5折无480p",
  modelName: "Dola-Seedance-2.5",
  pricingJson: JSON.stringify({ group_ratio: 0.35 }),
  rawJson: "{}",
  category: "video",
}

describe("MediaPricingCalculatorDialog", () => {
  beforeEach(() => {
    window.localStorage.clear()
    vi.clearAllMocks()
    apiFetchMock.mockResolvedValue({
      items: [
        {
          ID: 101,
          ChannelID: 4,
          ChannelName: "NewToken",
          GroupName: "sd-官转3.5折无480p",
          ModelName: "Dola-Seedance-2.5",
          ModelRatio: 35,
          PricingJSON: JSON.stringify({ group_ratio: 0.35 }),
          RawJSON: "{}",
        },
        {
          ID: 102,
          ChannelID: 4,
          ChannelName: "NewToken",
          GroupName: "sd-官转3.5折无480p",
          ModelName: "TT-C2.5",
          ModelRatio: 35,
          PricingJSON: JSON.stringify({ group_ratio: 0.35 }),
          RawJSON: "{}",
        },
      ],
      total: 2,
    })
  })

  it("自动识别关联行并算出 3.5 折 Seedance 2.5 秒价", async () => {
    render(
      <MediaPricingCalculatorDialog open onOpenChange={() => {}} source={SOURCE} />,
    )

    expect(screen.getByText("媒体计价换算器")).toBeInTheDocument()
    await waitFor(() => {
      expect(screen.getByText("Seedance 2.5")).toBeInTheDocument()
    })
    // 720P 24fps 3.5 折 = ¥0.5292/秒
    expect((await screen.findAllByText(/¥0\.5292/)).length).toBeGreaterThan(0)
  })

  it("识别不了时可手动纠正并记住映射", async () => {
    render(
      <MediaPricingCalculatorDialog open onOpenChange={() => {}} source={SOURCE} />,
    )

    const input = await screen.findByPlaceholderText(/TT-Seedance-2\.5/)
    fireEvent.change(input, { target: { value: "TT-C2.5" } })

    await waitFor(() => {
      expect(screen.getAllByText(/未识别/).length).toBeGreaterThan(0)
    })

    fireEvent.change(screen.getByLabelText("厂商"), {
      target: { value: "volcengine" },
    })
    fireEvent.change(screen.getByLabelText("系列"), {
      target: { value: "seedance" },
    })
    fireEvent.change(screen.getByLabelText("指定模型"), {
      target: { value: "volcengine/seedance-2.5" },
    })

    await waitFor(() => {
      const stored = JSON.parse(window.localStorage.getItem(MODEL_ALIAS_STORAGE_KEY) || "{}")
      expect(stored["4|tt-c2.5"]).toBe("volcengine/seedance-2.5")
    })

    // 手动指定后按 Seedance 2.5 计算
    expect((await screen.findAllByText(/¥0\.5292/)).length).toBeGreaterThan(0)
    expect(screen.getByText("人工指定")).toBeInTheDocument()
  })
})