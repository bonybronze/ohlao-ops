import { describe, expect, it, beforeEach } from "vitest"

import {
  MODEL_ALIAS_STORAGE_KEY,
  normalizeModelName,
  removeAliasMapping,
  resolveModelName,
  saveAliasMapping,
} from "@/features/model-plaza/media-pricing/resolver"

describe("media pricing model name resolver", () => {
  beforeEach(() => {
    window.localStorage.clear()
  })

  it("归一化数字分隔符并剔除 6 位日期快照", () => {
    const normalized = normalizeModelName("doubao-seedance-2-5-260628")
    expect(normalized.compact).toBe("doubaoseedance2.5")
    expect(normalized.compact).not.toContain("260628")
    expect(normalizeModelName("SD2.0 fast").compact).toBe("sd2.0fast")
    expect(normalizeModelName("gemini omni 1.2 flash").compact).toContain("geminiomni1.2flash")
  })

  it("识别官方完整 Seedance 2.6 Flash 名称", () => {
    const match = resolveModelName("doubao-seedance-2-6-flash-261215", { mediaType: "video" })
    expect(match.confidence).toBe("high")
    expect(match.profileId).toBe("volcengine/seedance-2.6-flash")
    expect(match.matchedVersion).toBe("2.6")
    expect(match.matchedVariant).toBe("flash")
    expect(match.candidates.length).toBeGreaterThanOrEqual(1)
  })

  it("识别官方 Seedance 2.5 标准版名称", () => {
    const match = resolveModelName("doubao-seedance-2-5-260628", { mediaType: "video" })
    expect(match.confidence).toBe("high")
    expect(match.profileId).toBe("volcengine/seedance-2.5")
  })

  it("去掉 TT / Dola 等中转前缀后识别 Seedance", () => {
    const tt = resolveModelName("TT-Seedance-2.5", { mediaType: "video" })
    expect(tt.confidence).toBe("high")
    expect(tt.profileId).toBe("volcengine/seedance-2.5")

    const dola = resolveModelName("Dola-Seedance-2.0", { mediaType: "video" })
    expect(dola.confidence).toBe("high")
    expect(dola.profileId).toBe("volcengine/seedance-2.0")
  })

  it("SD 简写在视频分类下按 Seedance 解释，但降为中置信", () => {
    const fast = resolveModelName("SD2.0 fast", { mediaType: "video" })
    expect(fast.confidence).toBe("medium")
    expect(fast.profileId).toBe("volcengine/seedance-2.0-fast")
    expect(fast.matchedVariant).toBe("fast")

    const sd25 = resolveModelName("sd2.5", { mediaType: "video" })
    expect(sd25.confidence).toBe("medium")
    expect(sd25.profileId).toBe("volcengine/seedance-2.5")
  })

  it("识别 JJ 前缀 + 空格 D 版本写法（JJS D2.0 mini）", () => {
    const match = resolveModelName("JJS D2.0 mini", { mediaType: "video" })
    expect(match.confidence).toBe("medium")
    expect(match.profileId).toBe("volcengine/seedance-2.0-mini")
    expect(match.matchedVariant).toBe("mini")
  })

  it("识别不了的名字不静默套价格", () => {
    const match = resolveModelName("TT-C2.5", { mediaType: "video" })
    expect(match.confidence).toBe("none")
    expect(match.profileId).toBeUndefined()
    expect(match.candidates).toHaveLength(0)
  })

  it("识别 Dola-seedream-5.5 与图片分类下的 SD 5.5", () => {
    const dola = resolveModelName("Dola-seedream-5.5", { mediaType: "image" })
    expect(dola.confidence).toBe("high")
    expect(dola.profileId).toBe("volcengine/seedream-5.5")

    const sd = resolveModelName("sd 5.5", { mediaType: "image" })
    expect(sd.confidence).toBe("medium")
    expect(sd.profileId).toBe("volcengine/seedream-5.5")
  })

  it("Seedream 5.0 未写 Pro/Lite 时给出同版本候选", () => {
    const match = resolveModelName("Dola-seedream-5.0", { mediaType: "image" })
    expect(match.confidence).toBe("medium")
    expect(match.candidates.map((item) => item.id)).toEqual(
      expect.arrayContaining(["volcengine/seedream-5.0-pro", "volcengine/seedream-5.0-lite"]),
    )
  })

  it("识别 Veo / Gemini Omni / Kling Turbo / GPT Image / 豆包 TTS", () => {
    expect(resolveModelName("Veo 3.1 Fast", { mediaType: "video" }).profileId).toBe(
      "google/veo-3.1-fast",
    )
    expect(resolveModelName("veo-3.1", { mediaType: "video" }).profileId).toBe("google/veo-3.1")
    expect(resolveModelName("gemini-omni-1.2-flash", { mediaType: "video" }).profileId).toBe(
      "google/gemini-omni-1.2-flash",
    )
    expect(resolveModelName("kling-3.0-turbo", { mediaType: "video" }).profileId).toBe(
      "kuaishou/kling-3.0-turbo",
    )
    expect(resolveModelName("gpt-image-2.6", { mediaType: "image" }).profileId).toBe(
      "openai/gpt-image-2.6",
    )
    expect(resolveModelName("doubao-tts", { mediaType: "audio" }).profileId).toBe(
      "volcengine/doubao-tts",
    )
  })

  it("支持人工指定覆盖自动识别", () => {
    const manual = resolveModelName("TT-C2.5", {
      mediaType: "video",
      manualProfileId: "volcengine/seedance-2.5",
    })
    expect(manual.confidence).toBe("manual")
    expect(manual.profileId).toBe("volcengine/seedance-2.5")
  })

  it("记住人工映射并按渠道命中，清除后失效", () => {
    saveAliasMapping("TT-C2.5", "volcengine/seedance-2.5", "newtoken")
    const stored = JSON.parse(window.localStorage.getItem(MODEL_ALIAS_STORAGE_KEY) || "{}")
    expect(stored["newtoken|tt-c2.5"]).toBe("volcengine/seedance-2.5")

    const hit = resolveModelName("TT-C2.5", { mediaType: "video", channelKey: "newtoken" })
    expect(hit.confidence).toBe("manual")
    expect(hit.profileId).toBe("volcengine/seedance-2.5")
    expect(hit.rule).toContain("人工映射")

    // 其他渠道不命中该渠道映射，但退回全局自动仍为未识别
    expect(
      resolveModelName("TT-C2.5", { mediaType: "video", channelKey: "other" }).confidence,
    ).toBe("none")

    removeAliasMapping("TT-C2.5", "newtoken")
    expect(
      resolveModelName("TT-C2.5", { mediaType: "video", channelKey: "newtoken" }).confidence,
    ).toBe("none")
  })
})