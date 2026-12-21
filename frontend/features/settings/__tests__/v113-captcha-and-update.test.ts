import { describe, expect, it } from "vitest"
import { channelTypeLabel } from "@/lib/format"
import type { CaptchaConfig } from "@/lib/api-types"
import {
  formatCaptchaBalance,
  formatCaptchaBalanceSummary,
  formatCaptchaSpendSummary,
} from "@/features/settings/shared"

function makeCaptcha(partial: Partial<CaptchaConfig>): CaptchaConfig {
  return {
    id: 1,
    name: "cap",
    type: "2captcha",
    enabled: true,
    proxy_enabled: false,
    created_at: "2026-12-20T00:00:00Z",
    updated_at: "2026-12-20T00:00:00Z",
    ...partial,
  }
}

describe("v1.13.0 captcha currency & channel labels", () => {
  it("formats USD, CNY, and points separately without mixing currencies", () => {
    const usd = makeCaptcha({
      id: 1,
      name: "CapSolver-USD",
      type: "capsolver",
      currency: "usd",
      balance_unit: "usd",
      last_balance: 12.3,
      spend: { today_spend: 0.5, seven_day_spend: 2.1, total_spend: 5.0, spend_unit: "usd", samples: 3 },
    })
    const cny = makeCaptcha({
      id: 2,
      name: "2Captcha-RMB",
      type: "2captcha",
      currency: "cny",
      balance_unit: "cny",
      last_balance: 88.5,
      spend: { today_spend: 3.2, seven_day_spend: 12.0, total_spend: 45.0, spend_unit: "cny", samples: 4 },
    })
    const pts = makeCaptcha({
      id: 3,
      name: "YesCaptcha",
      type: "yescaptcha",
      currency: "points",
      balance_unit: "points",
      last_balance: 1200,
      spend: { today_spend: 80, seven_day_spend: 300, total_spend: 900, spend_unit: "points", samples: 5 },
    })

    expect(formatCaptchaBalance(usd)).toBe("$12.3000")
    expect(formatCaptchaBalance(cny)).toBe("¥88.500")
    expect(formatCaptchaBalance(pts)).toBe("1,200 点")
    expect(formatCaptchaBalanceSummary([cny, pts, usd])).toBe("$12.3000 / ¥88.500 / 1,200 点")
    expect(formatCaptchaSpendSummary([cny, pts, usd], "today_spend")).toBe("$0.5000 / ¥3.200 / 80 点")
  })

  it("maps Ollama Cloud and third-party channel types cleanly", () => {
    expect(channelTypeLabel("ollama")).toBe("Ollama Cloud")
    expect(channelTypeLabel("third_party_media")).toBe("第三方媒体")
    expect(channelTypeLabel("third_party_relay")).toBe("第三方中转")
    expect(channelTypeLabel("newapi")).toBe("NewAPI")
    expect(channelTypeLabel("sub2api")).toBe("Sub2API")
  })
})
