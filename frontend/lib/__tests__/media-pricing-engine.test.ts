import { describe, expect, it } from "vitest"

import { PROFILES_BY_ID } from "@/features/model-plaza/media-pricing/catalog"
import {
  computeQuote,
  dimensionsForResolution,
  type QuoteInputs,
} from "@/features/model-plaza/media-pricing/engine"

function profile(id: string) {
  const found = PROFILES_BY_ID.get(id)
  if (!found) throw new Error(`missing profile ${id}`)
  return found
}

function quote(id: string, inputs: Partial<QuoteInputs>) {
  const result = computeQuote(profile(id), { discount: 10, ...inputs })
  if (!result) throw new Error(`no quote for ${id}`)
  return result
}

describe("Seedance Token 转秒价", () => {
  it("2.6 Flash 720P 3.5 折：输出每秒 ¥0.21168，5 秒每条 ¥1.0584", () => {
    const q = quote("volcengine/seedance-2.6-flash", {
      discount: 3.5,
      resolution: "720p",
      width: 1280,
      height: 720,
      fps: 24,
      outputSeconds: 5,
      inputSeconds: 5,
      withVideo: false,
    })
    expect(q.headlineValue).toBeCloseTo(0.21168, 8)
    expect(q.total).toBeCloseTo(1.0584, 8)
    expect(q.primaryRows.find((row) => row.label === "每秒 token 数")?.value).toBe("21,600")
  })

  it("2.5 标准版 720P 3.5 折：输出 ¥0.5292/秒，5 秒 ¥2.646", () => {
    const q = quote("volcengine/seedance-2.5", {
      discount: 3.5,
      resolution: "720p",
      width: 1280,
      height: 720,
      fps: 24,
      outputSeconds: 5,
      withVideo: false,
    })
    expect(q.headlineValue).toBeCloseTo(0.5292, 8)
    expect(q.total).toBeCloseTo(2.646, 8)
  })

  it("2.5 标准版含 5 秒参考视频：按含输入视频价 42 折后 14.7，10 秒 token 总价 ¥3.1752", () => {
    const q = quote("volcengine/seedance-2.5", {
      discount: 3.5,
      resolution: "720p",
      width: 1280,
      height: 720,
      fps: 24,
      outputSeconds: 5,
      inputSeconds: 5,
      withVideo: true,
    })
    expect(q.total).toBeCloseTo(3.1752, 8)
    expect(q.primaryRows.some((row) => row.label === "参考视频合计")).toBe(true)
  })

  it("2.6 Flash 标准版与 2.5 标准版 720P 官方原价一致（均 70 元/百万 token）", () => {
    const p26 = profile("volcengine/seedance-2.6")
    const p25 = profile("volcengine/seedance-2.5")
    expect(p26.pricingKind).toBe("seedance_token")
    expect(p25.pricingKind).toBe("seedance_token")
    if (p26.pricingKind !== "seedance_token" || p25.pricingKind !== "seedance_token") return
    expect(p26.resolutions.find((row) => row.key === "720p")?.officialWithoutVideo).toBe(70)
    expect(p25.resolutions.find((row) => row.key === "720p")?.officialWithoutVideo).toBe(70)
  })

  it("2.6 Flash 1080P 官方 25 元/百万 token，10 折输出 ¥0.404/秒", () => {
    const q = quote("volcengine/seedance-2.6-flash", {
      discount: 10,
      resolution: "1080p",
      width: 1920,
      height: 1080,
      fps: 24,
      outputSeconds: 5,
    })
    // 1920*1080*24/1024 = 48600 tokens/s；25*48600/1e6 = 1.215/秒
    expect(q.headlineValue).toBeCloseTo(1.215, 8)
    expect(q.total).toBeCloseTo(6.075, 8)
  })

  it("分辨率按宽高比等效换算（含 9:16 竖屏防宽高校错）", () => {
    const landscape = dimensionsForResolution("720p", "16:9")
    const portrait = dimensionsForResolution("720p", "9:16")
    expect(landscape).toEqual({ width: 1280, height: 720 })
    expect(portrait).toEqual({ width: 720, height: 1280 })
    expect(portrait.width * portrait.height).toBe(landscape.width * landscape.height)

    const dims = dimensionsForResolution("720p", "1:1")
    expect(dims.width * dims.height).toBeGreaterThan(900000)
    expect(Math.abs(dims.width - dims.height)).toBeLessThanOrEqual(2)
  })

  it("负折扣自动归零，不产生负成本", () => {
    const q = quote("volcengine/seedance-2.5", {
      discount: -5,
      resolution: "720p",
      outputSeconds: 5,
    })
    expect(q.total).toBe(0)
    expect(q.headlineValue).toBe(0)
  })
})

describe("视频按 token / 按秒", () => {
  it("Gemini Omni 1.2 Flash 720P 按输出 token 计费", () => {
    const official = quote("google/gemini-omni-1.2-flash", {
      resolution: "720p",
      outputSeconds: 5,
      discount: 10,
    })
    // 5792 tok/s × $12/M = $0.069504/s；5 秒 $0.34752
    expect(official.headlineValue).toBeCloseTo(0.069504, 8)
    expect(official.total).toBeCloseTo(0.34752, 8)

    const discounted = quote("google/gemini-omni-1.2-flash", {
      resolution: "720p",
      outputSeconds: 5,
      discount: 3.5,
    })
    expect(discounted.headlineValue).toBeCloseTo(0.069504 * 0.35, 8)
    expect(discounted.total).toBeCloseTo(0.34752 * 0.35, 8)
  })

  it("Veo 3.1 1080P 含音频 $0.40/秒，无声 $0.20/秒", () => {
    const audio = quote("google/veo-3.1", {
      resolution: "1080p",
      outputSeconds: 8,
      withAudio: true,
    })
    expect(audio.headlineValue).toBeCloseTo(0.4, 8)
    expect(audio.total).toBeCloseTo(3.2, 8)

    const silent = quote("google/veo-3.1", {
      resolution: "1080p",
      outputSeconds: 8,
      withAudio: false,
    })
    expect(silent.headlineValue).toBeCloseTo(0.2, 8)
    expect(silent.total).toBeCloseTo(1.6, 8)
  })

  it("Veo 3.1 Fast / Lite 按各自档位", () => {
    expect(
      quote("google/veo-3.1-fast", { resolution: "4k", outputSeconds: 4, withAudio: true }).headlineValue,
    ).toBeCloseTo(0.3, 8)
    expect(
      quote("google/veo-3.1-lite", { resolution: "720p", outputSeconds: 4, withAudio: false }).headlineValue,
    ).toBeCloseTo(0.03, 8)
  })

  it("Kling 3.0 720P 无声 3.5 折 = $0.0294/秒", () => {
    const q = quote("kuaishou/kling-3.0", {
      discount: 3.5,
      resolution: "720p",
      outputSeconds: 5,
      withAudio: false,
    })
    expect(q.headlineValue).toBeCloseTo(0.0294, 8)
    expect(q.total).toBeCloseTo(0.147, 8)
  })

  it("Vidu Q4 国内按秒价（CNY）", () => {
    const q = quote("shengshu/vidu-q4", { outputSeconds: 10, discount: 10 })
    expect(q.currency).toBe("CNY")
    expect(q.total).toBeCloseTo(0.9, 8)
  })

  it("改价覆盖官方单价（不含折扣）", () => {
    const q = quote("kuaishou/kling-3.0", {
      discount: 5,
      resolution: "720p",
      outputSeconds: 4,
      withAudio: true,
      priceOverride: 0.2,
    })
    expect(q.headlineValue).toBeCloseTo(0.1, 8)
    expect(q.total).toBeCloseTo(0.4, 8)
  })
})

describe("图片", () => {
  it("Seedream 5.5 按张：0.13 × 5 折 + 输入参考图另计", () => {
    const q = quote("volcengine/seedream-5.5", {
      discount: 5,
      tierId: "p261",
      imageCount: 2,
      inputImageCount: 1,
    })
    // 输出 0.13 × 0.5 × 2 = 0.13；输入 0.05 × 0.5 × 1 = 0.025；合计 0.155
    expect(q.headlineValue).toBeCloseTo(0.065, 8)
    expect(q.total).toBeCloseTo(0.155, 8)
  })

  it("Seedream 5.0 Pro 高像素档 0.60", () => {
    const q = quote("volcengine/seedream-5.0-pro", {
      discount: 10,
      tierId: "over",
      imageCount: 1,
      inputImageCount: 0,
    })
    expect(q.total).toBeCloseTo(0.6, 8)
  })

  it("FLUX 按百万像素计费，不足保底按 1MP", () => {
    const q = quote("bfl/flux-2-klein-4b", { discount: 10, megapixels: 1.5, imageCount: 1 })
    expect(q.total).toBeCloseTo(0.021, 8)

    const min = quote("bfl/flux-2-klein-4b", { discount: 10, megapixels: 0.4, imageCount: 1 })
    expect(min.total).toBeCloseTo(0.014, 8)
  })

  it("通用 Token 图片模板：输入 + 输出 token，且支持改价覆盖输出单价", () => {
    const q = quote("custom/token-image", {
      discount: 10,
      inputTokens: 1000,
      outputTokensPerImage: 2000,
      imageCount: 2,
    })
    // 每张：1000×$8/M + 2000×$30/M = 0.008 + 0.06 = 0.068；2 张 0.136
    expect(q.headlineValue).toBeCloseTo(0.068, 8)
    expect(q.total).toBeCloseTo(0.136, 8)

    const overridden = quote("custom/token-image", {
      discount: 10,
      priceOverride: 50,
      inputTokens: 1000,
      outputTokensPerImage: 2000,
      imageCount: 1,
    })
    // 1000×$8/M + 2000×$50/M = 0.008 + 0.1 = 0.108
    expect(overridden.total).toBeCloseTo(0.108, 8)
  })

  it("GPT Image 2.6 按质量档参考整图价", () => {
    const low = quote("openai/gpt-image-2.6", { discount: 10, tierId: "low", imageCount: 1 })
    expect(low.total).toBeCloseTo(0.00588, 8)
    const high = quote("openai/gpt-image-2.6", { discount: 10, tierId: "high", imageCount: 2 })
    expect(high.total).toBeCloseTo(0.1054, 8)
  })
})

describe("音频", () => {
  it("豆包 TTS 按字符：1 万字符 ¥5，折算每分钟约 ¥0.14", () => {
    const q = quote("volcengine/doubao-tts", {
      discount: 10,
      textChars: 10000,
      charsPerMinute: 280,
    })
    expect(q.headlineValue).toBeCloseTo(5, 8)
    expect(q.total).toBeCloseTo(5, 8)
    const minutesRow = q.primaryRows.find((row) => row.label === "估算每分钟")
    expect(minutesRow?.value).toContain("¥0.1400")
  })

  it("MiniMax Speech 2.8 HD 按字符与 Token 计费等价（均为 ¥3.5 / 万字符）", () => {
    const charQuote = quote("minimax/speech-2.8-hd", { discount: 10, textChars: 10000 })
    const tokenQuote = quote("minimax/speech-2.8-hd-tokenhub", { discount: 10, textChars: 10000 })
    expect(charQuote.total).toBeCloseTo(3.5, 8)
    expect(tokenQuote.total).toBeCloseTo(3.5, 8)
    expect(tokenQuote.headlineValue).toBeCloseTo(3.5, 8)
    expect(tokenQuote.primaryRows.find((row) => row.label === "Token 总量")?.value).toBe("350,000")
  })

  it("MiniMax Speech 2.8 Turbo Token 版 20 万 token / 万字符 = ¥2", () => {
    const q = quote("minimax/speech-2.8-turbo-tokenhub", { discount: 10, textChars: 10000 })
    expect(q.total).toBeCloseTo(2, 8)
  })

  it("ElevenLabs v4 $0.08/1K 字符 = $0.80/万字符", () => {
    const q = quote("elevenlabs/eleven-v4", { discount: 10, textChars: 10000 })
    expect(q.currency).toBe("USD")
    expect(q.total).toBeCloseTo(0.8, 8)
  })

  it("Seed Audio 1.5 音频分轨按分钟 × 输出轨数", () => {
    const q = quote("volcengine/doubao-seed-audio-1.5", {
      discount: 10,
      modeId: "stem",
      minutes: 2,
      tracks: 3,
    })
    expect(q.headlineValue).toBeCloseTo(0.35, 8)
    expect(q.total).toBeCloseTo(2.1, 8)
  })

  it("Seed Audio 1.5 含视频多模态 ¥6/分钟", () => {
    const q = quote("volcengine/doubao-seed-audio-1.5", {
      discount: 10,
      modeId: "video",
      minutes: 1.5,
    })
    expect(q.total).toBeCloseTo(9, 8)
  })

  it("Suno v6 按次：2 次 $0.236，每次 2 首，折合每首 $0.059", () => {
    const q = quote("suno/suno-v6", { discount: 10, generationCount: 2 })
    expect(q.headlineValue).toBeCloseTo(0.118, 8)
    expect(q.total).toBeCloseTo(0.236, 8)
    const perOutput = q.primaryRows.find((row) => row.label === "折合每个")
    expect(perOutput?.value).toContain("$0.0590")
  })
})