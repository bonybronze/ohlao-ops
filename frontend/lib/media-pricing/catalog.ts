export type MediaType = "video" | "image" | "audio"
export type MoneyCurrency = "CNY" | "USD"

export type SeedanceResolutionPrice = {
  key: string
  label: string
  officialWithoutVideo: number
  officialWithVideo: number
}

export type PerSecondResolutionPrice = {
  key: string
  label: string
  price: number
  silentPrice?: number
}

export type PerImageTier = {
  id: string
  label: string
  price: number
  note?: string
}

export type PerMinuteMode = {
  id: string
  label: string
  pricePerMinute: number
  perTrack?: boolean
}

type BaseProfile = {
  id: string
  vendor: string
  vendorLabel: string
  family: string
  familyLabel: string
  modelLabel: string
  mediaType: MediaType
  aliases: string[]
  excludeAliases?: string[]
  sourceUrl: string
  verifiedAt: string
  sourceNote?: string
  /** Seedance / Seedream 家族由专用解析器按 版本 + 变体 识别 */
  matchFamily?: "seedance" | "seedream"
  matchVersion?: string
  matchVariant?: string
}

export type ModelProfile = BaseProfile &
  (
    | {
        pricingKind: "seedance_token"
        currency: "CNY"
        resolutions: SeedanceResolutionPrice[]
      }
    | {
        pricingKind: "token_video_per_second"
        currency: MoneyCurrency
        outputPricePerMillion: number
        inputPricePerMillion?: number
        resolutions: { key: string; label: string; tokensPerSecond: number }[]
      }
    | {
        pricingKind: "per_second"
        currency: MoneyCurrency
        resolutions: PerSecondResolutionPrice[]
        minSeconds?: number
      }
    | {
        pricingKind: "per_image"
        currency: MoneyCurrency
        tiers: PerImageTier[]
        inputImagePrice?: number
        note?: string
      }
    | {
        pricingKind: "per_megapixel"
        currency: MoneyCurrency
        pricePerMegapixel: number
        minMegapixels?: number
        note?: string
      }
    | {
        pricingKind: "token_image"
        currency: MoneyCurrency
        inputPricePerMillion: number
        outputPricePerMillion: number
        defaultInputTokens: number
        defaultOutputTokensPerImage: number
        note?: string
      }
    | {
        pricingKind: "per_char"
        currency: MoneyCurrency
        pricePer10kChars: number
        defaultCharsPerMinute: number
        note?: string
      }
    | {
        pricingKind: "token_tts"
        currency: MoneyCurrency
        pricePerMillionTokens: number
        tokensPer10kChars: number
        defaultCharsPerMinute: number
        note?: string
      }
    | {
        pricingKind: "per_minute"
        currency: MoneyCurrency
        pricePerMinute?: number
        modes?: PerMinuteMode[]
        defaultModeId?: string
        defaultTracks?: number
        note?: string
      }
    | {
        pricingKind: "per_generation"
        currency: MoneyCurrency
        pricePerGeneration: number
        outputsPerGeneration: number
        note?: string
      }
  )

const VERIFIED = "2026-12-20"
const ARK_DOC = "https://docs.volcengine.com/docs/ark/model-pricing?lang=zh"
const GOOGLE_DOC = "https://ai.google.dev/gemini-api/docs/pricing"
const AICOST_VIDEO = "https://aicost.tools/calculator/video-generation/"
const AICOST_IMAGE = "https://aicost.tools/calculator/image-generation/"
const MINIMAX_DOC = "https://platform.minimaxi.com/docs/guides/pricing-paygo"

const SEEDANCE_COMMON_NOTE = "公式：tokens =（输入视频秒数 + 输出视频秒数）× 宽 × 高 × fps ÷ 1024；最终以 usage.completion_tokens 为准。"

export const MODEL_PROFILES: ModelProfile[] = [
  // ───────────────────────── 视频：火山 Seedance ─────────────────────────
  {
    id: "volcengine/seedance-2.6",
    vendor: "volcengine",
    vendorLabel: "火山引擎",
    family: "seedance",
    familyLabel: "Seedance",
    modelLabel: "Seedance 2.6",
    mediaType: "video",
    matchFamily: "seedance",
    matchVersion: "2.6",
    matchVariant: "standard",
    aliases: ["seedance 2.6", "sd 2.6", "doubao-seedance-2-6"],
    excludeAliases: ["flash"],
    pricingKind: "seedance_token",
    currency: "CNY",
    resolutions: [
      { key: "720p", label: "720P", officialWithoutVideo: 70, officialWithVideo: 42 },
      { key: "1080p", label: "1080P", officialWithoutVideo: 77, officialWithVideo: 46 },
      { key: "4k", label: "4K", officialWithoutVideo: 31, officialWithVideo: 19 },
    ],
    sourceUrl: ARK_DOC,
    verifiedAt: VERIFIED,
    sourceNote: SEEDANCE_COMMON_NOTE,
  },
  {
    id: "volcengine/seedance-2.6-flash",
    vendor: "volcengine",
    vendorLabel: "火山引擎",
    family: "seedance",
    familyLabel: "Seedance",
    modelLabel: "Seedance 2.6 Flash",
    mediaType: "video",
    matchFamily: "seedance",
    matchVersion: "2.6",
    matchVariant: "flash",
    aliases: ["seedance 2.6 flash", "sd 2.6 flash", "doubao-seedance-2-6-flash"],
    pricingKind: "seedance_token",
    currency: "CNY",
    resolutions: [
      { key: "720p", label: "720P", officialWithoutVideo: 28, officialWithVideo: 17 },
      { key: "1080p", label: "1080P", officialWithoutVideo: 25, officialWithVideo: 15 },
    ],
    sourceUrl: ARK_DOC,
    verifiedAt: VERIFIED,
    sourceNote: SEEDANCE_COMMON_NOTE,
  },
  {
    id: "volcengine/seedance-2.5",
    vendor: "volcengine",
    vendorLabel: "火山引擎",
    family: "seedance",
    familyLabel: "Seedance",
    modelLabel: "Seedance 2.5",
    mediaType: "video",
    matchFamily: "seedance",
    matchVersion: "2.5",
    matchVariant: "standard",
    aliases: ["seedance 2.5", "sd 2.5", "doubao-seedance-2-5"],
    excludeAliases: ["flash"],
    pricingKind: "seedance_token",
    currency: "CNY",
    resolutions: [
      { key: "480p", label: "480P", officialWithoutVideo: 70, officialWithVideo: 42 },
      { key: "720p", label: "720P", officialWithoutVideo: 70, officialWithVideo: 42 },
      { key: "1080p", label: "1080P", officialWithoutVideo: 77, officialWithVideo: 46 },
      { key: "4k", label: "4K", officialWithoutVideo: 31, officialWithVideo: 19 },
    ],
    sourceUrl: ARK_DOC,
    verifiedAt: VERIFIED,
    sourceNote: SEEDANCE_COMMON_NOTE,
  },
  {
    id: "volcengine/seedance-2.5-flash",
    vendor: "volcengine",
    vendorLabel: "火山引擎",
    family: "seedance",
    familyLabel: "Seedance",
    modelLabel: "Seedance 2.5 Flash",
    mediaType: "video",
    matchFamily: "seedance",
    matchVersion: "2.5",
    matchVariant: "flash",
    aliases: ["seedance 2.5 flash", "sd 2.5 flash", "doubao-seedance-2-5-flash"],
    pricingKind: "seedance_token",
    currency: "CNY",
    resolutions: [
      { key: "480p", label: "480P", officialWithoutVideo: 46, officialWithVideo: 28 },
      { key: "720p", label: "720P", officialWithoutVideo: 46, officialWithVideo: 28 },
      { key: "1080p", label: "1080P", officialWithoutVideo: 51, officialWithVideo: 31 },
    ],
    sourceUrl: ARK_DOC,
    verifiedAt: VERIFIED,
    sourceNote: SEEDANCE_COMMON_NOTE,
  },
  {
    id: "volcengine/seedance-2.0",
    vendor: "volcengine",
    vendorLabel: "火山引擎",
    family: "seedance",
    familyLabel: "Seedance",
    modelLabel: "Seedance 2.0",
    mediaType: "video",
    matchFamily: "seedance",
    matchVersion: "2.0",
    matchVariant: "standard",
    aliases: ["seedance 2.0", "sd 2.0", "doubao-seedance-2-0"],
    excludeAliases: ["fast", "mini"],
    pricingKind: "seedance_token",
    currency: "CNY",
    resolutions: [
      { key: "480p", label: "480P", officialWithoutVideo: 46, officialWithVideo: 28 },
      { key: "720p", label: "720P", officialWithoutVideo: 46, officialWithVideo: 28 },
      { key: "1080p", label: "1080P", officialWithoutVideo: 51, officialWithVideo: 31 },
      { key: "4k", label: "4K", officialWithoutVideo: 26, officialWithVideo: 16 },
    ],
    sourceUrl: ARK_DOC,
    verifiedAt: VERIFIED,
    sourceNote: SEEDANCE_COMMON_NOTE,
  },
  {
    id: "volcengine/seedance-2.0-fast",
    vendor: "volcengine",
    vendorLabel: "火山引擎",
    family: "seedance",
    familyLabel: "Seedance",
    modelLabel: "Seedance 2.0 Fast",
    mediaType: "video",
    matchFamily: "seedance",
    matchVersion: "2.0",
    matchVariant: "fast",
    aliases: ["seedance 2.0 fast", "sd 2.0 fast", "sd2.0fast", "doubao-seedance-2-0-fast"],
    pricingKind: "seedance_token",
    currency: "CNY",
    resolutions: [
      { key: "480p", label: "480P", officialWithoutVideo: 37, officialWithVideo: 22 },
      { key: "720p", label: "720P", officialWithoutVideo: 37, officialWithVideo: 22 },
    ],
    sourceUrl: ARK_DOC,
    verifiedAt: VERIFIED,
    sourceNote: SEEDANCE_COMMON_NOTE,
  },
  {
    id: "volcengine/seedance-2.0-mini",
    vendor: "volcengine",
    vendorLabel: "火山引擎",
    family: "seedance",
    familyLabel: "Seedance",
    modelLabel: "Seedance 2.0 Mini",
    mediaType: "video",
    matchFamily: "seedance",
    matchVersion: "2.0",
    matchVariant: "mini",
    aliases: ["seedance 2.0 mini", "sd 2.0 mini", "sd2.0mini", "doubao-seedance-2-0-mini"],
    pricingKind: "seedance_token",
    currency: "CNY",
    resolutions: [
      { key: "480p", label: "480P", officialWithoutVideo: 23, officialWithVideo: 14 },
      { key: "720p", label: "720P", officialWithoutVideo: 23, officialWithVideo: 14 },
    ],
    sourceUrl: ARK_DOC,
    verifiedAt: VERIFIED,
    sourceNote: SEEDANCE_COMMON_NOTE,
  },
  {
    id: "volcengine/seedance-1.0-pro",
    vendor: "volcengine",
    vendorLabel: "火山引擎",
    family: "seedance",
    familyLabel: "Seedance",
    modelLabel: "Seedance 1.0 Pro",
    mediaType: "video",
    matchFamily: "seedance",
    matchVersion: "1.0",
    matchVariant: "pro",
    aliases: ["seedance 1.0 pro", "sd 1.0 pro", "doubao-seedance-1-0-pro"],
    excludeAliases: ["fast"],
    pricingKind: "seedance_token",
    currency: "CNY",
    resolutions: [
      { key: "480p", label: "480P", officialWithoutVideo: 15, officialWithVideo: 7.5 },
      { key: "720p", label: "720P", officialWithoutVideo: 15, officialWithVideo: 7.5 },
      { key: "1080p", label: "1080P", officialWithoutVideo: 15, officialWithVideo: 7.5 },
      { key: "4k", label: "4K", officialWithoutVideo: 15, officialWithVideo: 7.5 },
    ],
    sourceUrl: ARK_DOC,
    verifiedAt: VERIFIED,
    sourceNote: `${SEEDANCE_COMMON_NOTE} 1.0 Pro 官方按统一 token 单价计费，不随分辨率分档。`,
  },
  {
    id: "volcengine/seedance-1.0-pro-fast",
    vendor: "volcengine",
    vendorLabel: "火山引擎",
    family: "seedance",
    familyLabel: "Seedance",
    modelLabel: "Seedance 1.0 Pro Fast",
    mediaType: "video",
    matchFamily: "seedance",
    matchVersion: "1.0",
    matchVariant: "pro-fast",
    aliases: ["seedance 1.0 pro fast", "sd 1.0 pro fast", "doubao-seedance-1-0-pro-fast"],
    pricingKind: "seedance_token",
    currency: "CNY",
    resolutions: [
      { key: "480p", label: "480P", officialWithoutVideo: 4.2, officialWithVideo: 2.1 },
      { key: "720p", label: "720P", officialWithoutVideo: 4.2, officialWithVideo: 2.1 },
      { key: "1080p", label: "1080P", officialWithoutVideo: 4.2, officialWithVideo: 2.1 },
      { key: "4k", label: "4K", officialWithoutVideo: 4.2, officialWithVideo: 2.1 },
    ],
    sourceUrl: ARK_DOC,
    verifiedAt: VERIFIED,
    sourceNote: `${SEEDANCE_COMMON_NOTE} 1.0 Pro Fast 官方按统一 token 单价计费，不随分辨率分档。`,
  },

  // ───────────────────────── 视频：其他厂商 ─────────────────────────
  {
    id: "google/gemini-omni-1.2-flash",
    vendor: "google",
    vendorLabel: "Google",
    family: "gemini-omni",
    familyLabel: "Gemini Omni",
    modelLabel: "Gemini Omni 1.2 Flash",
    mediaType: "video",
    aliases: [
      "gemini omni 1.2 flash",
      "gemini-omni-1.2-flash",
      "omni 1.2 flash",
      "gemini omni flash",
    ],
    pricingKind: "token_video_per_second",
    currency: "USD",
    outputPricePerMillion: 12,
    inputPricePerMillion: 1.5,
    resolutions: [
      { key: "360p", label: "360P", tokensPerSecond: 1931 },
      { key: "720p", label: "720P", tokensPerSecond: 5792 },
      { key: "1080p", label: "1080P", tokensPerSecond: 8688 },
      { key: "4k", label: "4K", tokensPerSecond: 17376 },
    ],
    sourceUrl: GOOGLE_DOC,
    verifiedAt: VERIFIED,
    sourceNote: "官方按视频输出 Token 计费：输出 $12/M、输入 $1.50/M；每秒 Token 为 24fps 含音频参考值，时长 3–15 秒。本计算只含输出，文字/图片/参考视频输入费用另计。",
  },
  {
    id: "google/veo-3.1",
    vendor: "google",
    vendorLabel: "Google",
    family: "veo",
    familyLabel: "Veo",
    modelLabel: "Veo 3.1",
    mediaType: "video",
    aliases: ["veo 3.1", "veo3.1", "veo-3.1"],
    excludeAliases: ["fast", "lite"],
    pricingKind: "per_second",
    currency: "USD",
    resolutions: [
      { key: "720p", label: "720P", price: 0.4, silentPrice: 0.2 },
      { key: "1080p", label: "1080P", price: 0.4, silentPrice: 0.2 },
      { key: "4k", label: "4K", price: 0.6, silentPrice: 0.4 },
    ],
    sourceUrl: GOOGLE_DOC,
    verifiedAt: VERIFIED,
    sourceNote: "含音频为 $0.40/秒（720P/1080P）、$0.60/秒（4K）；无声为 $0.20 / $0.40。支持 4/6/8 秒。",
  },
  {
    id: "google/veo-3.1-fast",
    vendor: "google",
    vendorLabel: "Google",
    family: "veo",
    familyLabel: "Veo",
    modelLabel: "Veo 3.1 Fast",
    mediaType: "video",
    aliases: ["veo 3.1 fast", "veo3.1fast", "veo-3.1-fast", "veo 3.1 fast"],
    pricingKind: "per_second",
    currency: "USD",
    resolutions: [
      { key: "720p", label: "720P", price: 0.1, silentPrice: 0.08 },
      { key: "1080p", label: "1080P", price: 0.12, silentPrice: 0.1 },
      { key: "4k", label: "4K", price: 0.3, silentPrice: 0.25 },
    ],
    sourceUrl: GOOGLE_DOC,
    verifiedAt: VERIFIED,
    sourceNote: "Fast 含音频 $0.10 / $0.12 / $0.30（720P / 1080P / 4K），无声 $0.08 / $0.10 / $0.25。",
  },
  {
    id: "google/veo-3.1-lite",
    vendor: "google",
    vendorLabel: "Google",
    family: "veo",
    familyLabel: "Veo",
    modelLabel: "Veo 3.1 Lite",
    mediaType: "video",
    aliases: ["veo 3.1 lite", "veo3.1lite", "veo-3.1-lite"],
    pricingKind: "per_second",
    currency: "USD",
    resolutions: [
      { key: "720p", label: "720P", price: 0.05, silentPrice: 0.03 },
      { key: "1080p", label: "1080P", price: 0.08, silentPrice: 0.05 },
    ],
    sourceUrl: GOOGLE_DOC,
    verifiedAt: VERIFIED,
    sourceNote: "Lite 含音频 $0.05 / $0.08（720P / 1080P），无声 $0.03 / $0.05。",
  },
  {
    id: "kuaishou/kling-3.0",
    vendor: "kuaishou",
    vendorLabel: "快手可灵",
    family: "kling",
    familyLabel: "可灵 Kling",
    modelLabel: "Kling 3.0",
    mediaType: "video",
    aliases: ["kling 3.0", "kling3.0", "kling-3.0", "可灵 3.0"],
    excludeAliases: ["turbo"],
    pricingKind: "per_second",
    currency: "USD",
    resolutions: [
      { key: "720p", label: "720P", price: 0.126, silentPrice: 0.084 },
      { key: "1080p", label: "1080P", price: 0.168, silentPrice: 0.112 },
      { key: "4k", label: "4K", price: 0.42 },
    ],
    sourceUrl: AICOST_VIDEO,
    verifiedAt: VERIFIED,
    sourceNote: "Kling 3.0 官方 API 按资源点计费，此表为第三方按官方资源点换算的每美元/秒参考价：720P 无声 $0.084 / 有声 $0.126，1080P $0.112 / $0.168，4K 有声 $0.42。",
  },
  {
    id: "kuaishou/kling-3.0-turbo",
    vendor: "kuaishou",
    vendorLabel: "快手可灵",
    family: "kling",
    familyLabel: "可灵 Kling",
    modelLabel: "Kling 3.0 Turbo",
    mediaType: "video",
    aliases: ["kling 3.0 turbo", "kling3.0turbo", "kling-3.0-turbo", "可灵 3.0 turbo"],
    pricingKind: "per_second",
    currency: "USD",
    resolutions: [
      { key: "720p", label: "720P", price: 0.112 },
      { key: "1080p", label: "1080P", price: 0.14 },
    ],
    sourceUrl: AICOST_VIDEO,
    verifiedAt: VERIFIED,
    sourceNote: "第三方按官方资源点换算参考价（含音频档）：720P $0.112/秒、1080P $0.14/秒。",
  },
  {
    id: "kuaishou/kling-4.0",
    vendor: "kuaishou",
    vendorLabel: "快手可灵",
    family: "kling",
    familyLabel: "可灵 Kling",
    modelLabel: "Kling 4.0",
    mediaType: "video",
    aliases: ["kling 4.0", "kling4.0", "kling-4.0", "可灵 4.0"],
    excludeAliases: ["flash"],
    pricingKind: "per_second",
    currency: "USD",
    resolutions: [
      { key: "720p", label: "720P", price: 0.157 },
      { key: "1080p", label: "1080P", price: 0.235 },
    ],
    sourceUrl: "https://aireiter.com/zh/blog/video-generation-api-pricing-billing-dimensions",
    verifiedAt: VERIFIED,
    sourceNote: "第三方渠道参考价（非官方直连公开报价，可能含渠道加价）：720P 约 $0.157/秒、1080P 约 $0.235/秒；可手动改价。",
  },
  {
    id: "kuaishou/kling-4.0-flash",
    vendor: "kuaishou",
    vendorLabel: "快手可灵",
    family: "kling",
    familyLabel: "可灵 Kling",
    modelLabel: "Kling 4.0 Flash",
    mediaType: "video",
    aliases: ["kling 4.0 flash", "kling4.0flash", "kling-4.0-flash", "可灵 4.0 flash"],
    pricingKind: "per_second",
    currency: "USD",
    resolutions: [{ key: "720p", label: "720P", price: 0.094 }],
    sourceUrl: "https://aireiter.com/zh/blog/video-generation-api-pricing-billing-dimensions",
    verifiedAt: VERIFIED,
    sourceNote: "第三方渠道参考价：720P 约 $0.094/秒，可手动改价。",
  },
  {
    id: "runway/gen-4.5",
    vendor: "runway",
    vendorLabel: "Runway",
    family: "runway",
    familyLabel: "Runway",
    modelLabel: "Runway Gen-4.5",
    mediaType: "video",
    aliases: ["runway gen 4.5", "gen-4.5", "gen4.5", "gen 4.5"],
    pricingKind: "per_second",
    currency: "USD",
    resolutions: [{ key: "720p", label: "720P", price: 0.12 }],
    sourceUrl: AICOST_VIDEO,
    verifiedAt: VERIFIED,
    sourceNote: "第三方参考价：$0.12/秒。",
  },
  {
    id: "runway/gen-4-turbo",
    vendor: "runway",
    vendorLabel: "Runway",
    family: "runway",
    familyLabel: "Runway",
    modelLabel: "Runway Gen-4 Turbo",
    mediaType: "video",
    aliases: ["runway gen 4 turbo", "gen-4 turbo", "gen4turbo", "gen 4 turbo"],
    pricingKind: "per_second",
    currency: "USD",
    resolutions: [{ key: "720p", label: "720P", price: 0.05 }],
    sourceUrl: AICOST_VIDEO,
    verifiedAt: VERIFIED,
    sourceNote: "第三方参考价：$0.05/秒。",
  },
  {
    id: "minimax/hailuo-h3",
    vendor: "minimax",
    vendorLabel: "MiniMax 海螺",
    family: "hailuo",
    familyLabel: "海螺 Hailuo",
    modelLabel: "Hailuo H3",
    mediaType: "video",
    aliases: ["hailuo h3", "hailuo-h3", "minimax h3", "minimax-h3"],
    excludeAliases: ["max"],
    pricingKind: "per_second",
    currency: "USD",
    resolutions: [
      { key: "768p", label: "768P", price: 0.08 },
      { key: "2k", label: "2K", price: 0.13 },
    ],
    sourceUrl: AICOST_VIDEO,
    verifiedAt: VERIFIED,
    sourceNote: "第三方参考价：768P $0.08/秒、2K $0.13/秒。",
  },
  {
    id: "minimax/hailuo-h3-max",
    vendor: "minimax",
    vendorLabel: "MiniMax 海螺",
    family: "hailuo",
    familyLabel: "海螺 Hailuo",
    modelLabel: "Hailuo H3 Max",
    mediaType: "video",
    aliases: ["hailuo h3 max", "hailuo-h3-max", "minimax h3 max", "minimax-h3-max"],
    pricingKind: "per_second",
    currency: "USD",
    resolutions: [
      { key: "480p", label: "480P", price: 0.05 },
      { key: "768p", label: "768P", price: 0.08 },
    ],
    sourceUrl: AICOST_VIDEO,
    verifiedAt: VERIFIED,
    sourceNote: "第三方参考价：480P $0.05/秒、768P $0.08/秒。",
  },
  {
    id: "alibaba/wan-3.0",
    vendor: "alibaba",
    vendorLabel: "阿里通义",
    family: "wan",
    familyLabel: "通义万相 Wan",
    modelLabel: "Wan 3.0",
    mediaType: "video",
    aliases: ["wan 3.0", "wan3.0", "wan-3.0", "通义万相 3.0"],
    excludeAliases: ["prime"],
    pricingKind: "per_second",
    currency: "USD",
    resolutions: [
      { key: "480p", label: "480P", price: 0.05 },
      { key: "720p", label: "720P", price: 0.1 },
      { key: "1080p", label: "1080P", price: 0.2 },
    ],
    sourceUrl: AICOST_VIDEO,
    verifiedAt: VERIFIED,
    sourceNote: "第三方参考价：480P $0.05/秒、720P $0.10/秒、1080P $0.20/秒。",
  },
  {
    id: "alibaba/wan-3.0-prime",
    vendor: "alibaba",
    vendorLabel: "阿里通义",
    family: "wan",
    familyLabel: "通义万相 Wan",
    modelLabel: "Wan 3.0 Prime",
    mediaType: "video",
    aliases: ["wan 3.0 prime", "wan3.0prime", "wan-3.0-prime", "通义万相 3.0 prime"],
    pricingKind: "per_second",
    currency: "USD",
    resolutions: [
      { key: "480p", label: "480P", price: 0.068 },
      { key: "720p", label: "720P", price: 0.14 },
      { key: "1080p", label: "1080P", price: 0.28 },
    ],
    sourceUrl: AICOST_VIDEO,
    verifiedAt: VERIFIED,
    sourceNote: "第三方参考价：480P $0.068/秒、720P $0.14/秒、1080P $0.28/秒。",
  },
  {
    id: "shengshu/vidu-q4",
    vendor: "shengshu",
    vendorLabel: "生数 Vidu",
    family: "vidu",
    familyLabel: "Vidu",
    modelLabel: "Vidu Q4",
    mediaType: "video",
    aliases: ["vidu q4", "viduq4", "vidu-q4"],
    pricingKind: "per_second",
    currency: "CNY",
    resolutions: [{ key: "720p", label: "720P", price: 0.09 }],
    sourceUrl: "https://36kr.com/p/4103348203952009",
    verifiedAt: VERIFIED,
    sourceNote: "Vidu Q4 国内促销参考价 0.09 元/秒；促销价会变动，可直接改价。",
  },

  // ───────────────────────── 图片：火山 Seedream ─────────────────────────
  {
    id: "volcengine/seedream-5.5",
    vendor: "volcengine",
    vendorLabel: "火山引擎",
    family: "seedream",
    familyLabel: "Seedream",
    modelLabel: "Seedream 5.5",
    mediaType: "image",
    matchFamily: "seedream",
    matchVersion: "5.5",
    matchVariant: "standard",
    aliases: ["seedream 5.5", "sdream 5.5", "doubao-seedream-5-5"],
    pricingKind: "per_image",
    currency: "CNY",
    tiers: [
      { id: "p261", label: "P ≤ 2.61M（约 1.5K 内）", price: 0.13 },
      { id: "p463", label: "2.61M < P ≤ 4.63M（约 2K）", price: 0.23 },
      { id: "p830", label: "4.63M < P ≤ 8.30M（高像素）", price: 0.52 },
    ],
    inputImagePrice: 0.05,
    note: "输出按像素 P 分档；输入参考图 0.05 元/张。",
    sourceUrl: ARK_DOC,
    verifiedAt: VERIFIED,
  },
  {
    id: "volcengine/seedream-5.0-pro",
    vendor: "volcengine",
    vendorLabel: "火山引擎",
    family: "seedream",
    familyLabel: "Seedream",
    modelLabel: "Seedream 5.0 Pro",
    mediaType: "image",
    matchFamily: "seedream",
    matchVersion: "5.0",
    matchVariant: "pro",
    aliases: ["seedream 5.0 pro", "sdream 5.0 pro", "doubao-seedream-5-0-pro"],
    pricingKind: "per_image",
    currency: "CNY",
    tiers: [
      { id: "p261", label: "单图 P ≤ 2.61M", price: 0.3 },
      { id: "over", label: "单图 P > 2.61M", price: 0.6 },
    ],
    inputImagePrice: 0.02,
    note: "输出按像素分档；输入首张免费，后续 0.02 元/张；图层拆分半价。",
    sourceUrl: ARK_DOC,
    verifiedAt: VERIFIED,
  },
  {
    id: "volcengine/seedream-5.0-lite",
    vendor: "volcengine",
    vendorLabel: "火山引擎",
    family: "seedream",
    familyLabel: "Seedream",
    modelLabel: "Seedream 5.0 Lite",
    mediaType: "image",
    matchFamily: "seedream",
    matchVersion: "5.0",
    matchVariant: "lite",
    aliases: ["seedream 5.0 lite", "sdream 5.0 lite", "doubao-seedream-5-0-lite"],
    pricingKind: "per_image",
    currency: "CNY",
    tiers: [{ id: "std", label: "标准输出", price: 0.22 }],
    note: "官方展示参考价约 0.22 元/张（约 $0.035/张）。",
    sourceUrl: ARK_DOC,
    verifiedAt: VERIFIED,
  },

  // ───────────────────────── 图片：其他厂商 ─────────────────────────
  {
    id: "openai/gpt-image-2.6",
    vendor: "openai",
    vendorLabel: "OpenAI",
    family: "gpt-image",
    familyLabel: "GPT Image",
    modelLabel: "GPT Image 2.6",
    mediaType: "image",
    aliases: ["gpt image 2.6", "gpt-image-2.6", "gptimage2.6", "gpt image 2-6"],
    excludeAliases: ["2.5"],
    pricingKind: "per_image",
    currency: "USD",
    tiers: [
      { id: "low", label: "low · 1024×1024", price: 0.00588, note: "约 196 输出 token" },
      { id: "medium", label: "medium · 1024×1024", price: 0.0132 },
      { id: "high", label: "high · 1024×1024", price: 0.0527 },
      { id: "max", label: "max · 1024×1024", price: 0.211 },
    ],
    note: "官方按输出 Token 计费：输入 $8/M、输出 $30/M；下表为 1024×1024 不同质量档的参考整图价（Batch 半价），实际尺寸/质量会改变输出 token，可手动改档位价。",
    sourceUrl: "https://aicost.tools/calculator/image-generation/",
    verifiedAt: VERIFIED,
  },
  {
    id: "openai/gpt-image-2.5",
    vendor: "openai",
    vendorLabel: "OpenAI",
    family: "gpt-image",
    familyLabel: "GPT Image",
    modelLabel: "GPT Image 2.5",
    mediaType: "image",
    aliases: ["gpt image 2.5", "gpt-image-2.5", "gptimage2.5", "gpt image 2-5"],
    pricingKind: "per_image",
    currency: "USD",
    tiers: [
      { id: "low", label: "low · 1024×1024", price: 0.00588 },
      { id: "medium", label: "medium · 1024×1024", price: 0.0132 },
      { id: "high", label: "high · 1024×1024", price: 0.0527 },
      { id: "max", label: "max · 1024×1024", price: 0.211 },
    ],
    note: "官方按 Token 计费（输入 $8/M、输出 $30/M）；此处为 1024×1024 参考整图价，可手动改。",
    sourceUrl: "https://aicost.tools/calculator/image-generation/",
    verifiedAt: VERIFIED,
  },
  {
    id: "google/nano-banana-2.1",
    vendor: "google",
    vendorLabel: "Google",
    family: "nano-banana",
    familyLabel: "Nano Banana",
    modelLabel: "Nano Banana 2.1",
    mediaType: "image",
    aliases: ["nano banana 2.1", "nano-banana-2.1", "nanobanana2.1", "gemini image 2.1"],
    excludeAliases: ["pro"],
    pricingKind: "per_image",
    currency: "USD",
    tiers: [
      { id: "1k", label: "1K", price: 0.0336 },
      { id: "2k", label: "2K", price: 0.0504 },
      { id: "4k", label: "4K", price: 0.113 },
    ],
    sourceUrl: "https://oakgen.ai/blog/seedream-5-5-vs-gpt-image-2-6-vs-nano-banana-2-1",
    verifiedAt: VERIFIED,
    sourceNote: "官方 API 按分辨率每张计价参考。",
  },
  {
    id: "google/nano-banana-pro",
    vendor: "google",
    vendorLabel: "Google",
    family: "nano-banana",
    familyLabel: "Nano Banana",
    modelLabel: "Nano Banana Pro",
    mediaType: "image",
    aliases: ["nano banana pro", "nano-banana-pro", "nanobananapro", "gemini image pro"],
    pricingKind: "per_image",
    currency: "USD",
    tiers: [
      { id: "1k2k", label: "1K / 2K", price: 0.098 },
      { id: "4k", label: "4K", price: 0.168 },
    ],
    sourceUrl: "https://oakgen.ai/blog/seedream-5-5-vs-gpt-image-2-6-vs-nano-banana-2-1",
    verifiedAt: VERIFIED,
    sourceNote: "第三方参考价：1K/2K 约 $0.098/张、4K 约 $0.168/张。",
  },
  {
    id: "bfl/flux-2-klein-4b",
    vendor: "bfl",
    vendorLabel: "Black Forest Labs",
    family: "flux",
    familyLabel: "FLUX",
    modelLabel: "FLUX.2 [klein] 4B",
    mediaType: "image",
    aliases: ["flux.2 klein", "flux 2 klein", "flux.2-klein", "flux2klein"],
    pricingKind: "per_megapixel",
    currency: "USD",
    pricePerMegapixel: 0.014,
    minMegapixels: 1,
    note: "按百万像素计费：首 MP $0.014，后续每 MP 递增；本表按最小值 1MP 起步，可手动调整像素。",
    sourceUrl: "https://aicost.tools/calculator/image-generation/",
    verifiedAt: VERIFIED,
  },
  {
    id: "kuaishou/kling-image-4.0",
    vendor: "kuaishou",
    vendorLabel: "快手可灵",
    family: "kling-image",
    familyLabel: "可灵图片",
    modelLabel: "Kling Image 4.0",
    mediaType: "image",
    aliases: ["kling image 4.0", "kling-image-4.0", "klingimage4.0", "可灵图片 4.0"],
    pricingKind: "per_image",
    currency: "USD",
    tiers: [
      { id: "2k", label: "2K", price: 0.063 },
      { id: "4k", label: "4K", price: 0.094 },
      { id: "8k", label: "8K", price: 0.157 },
    ],
    sourceUrl: "https://aicost.tools/calculator/image-generation/",
    verifiedAt: VERIFIED,
    sourceNote: "第三方渠道参考价，可手动改。",
  },
  {
    id: "xai/grok-imagine-image-2.0",
    vendor: "xai",
    vendorLabel: "xAI",
    family: "grok-image",
    familyLabel: "Grok Imagine",
    modelLabel: "Grok Imagine Image 2.0",
    mediaType: "image",
    aliases: ["grok imagine image 2.0", "grok-imagine-image-2.0", "grok image 2.0", "grok imagine"],
    pricingKind: "per_image",
    currency: "USD",
    tiers: [{ id: "1k", label: "标准（起价）", price: 0.04 }],
    sourceUrl: "https://aicost.tools/calculator/image-generation/",
    verifiedAt: VERIFIED,
    sourceNote: "第三方参考价：$0.04/张起。",
  },
  {
    id: "recraft/recraft-v4.1-flash",
    vendor: "recraft",
    vendorLabel: "Recraft",
    family: "recraft",
    familyLabel: "Recraft",
    modelLabel: "Recraft V4.1 Flash",
    mediaType: "image",
    aliases: ["recraft v4.1 flash", "recraft-v4.1-flash", "recraft v4.1", "recraftv41flash"],
    pricingKind: "per_image",
    currency: "USD",
    tiers: [{ id: "std", label: "标准", price: 0.007 }],
    sourceUrl: "https://aicost.tools/calculator/image-generation/",
    verifiedAt: VERIFIED,
    sourceNote: "第三方参考价：$0.007/张。",
  },
  {
    id: "custom/token-image",
    vendor: "custom",
    vendorLabel: "自定义",
    family: "custom-image",
    familyLabel: "自定义图片",
    modelLabel: "Token 计费图片（手动参数）",
    mediaType: "image",
    aliases: ["自定义 token 图片", "token image", "image token"],
    pricingKind: "token_image",
    currency: "USD",
    inputPricePerMillion: 8,
    outputPricePerMillion: 30,
    defaultInputTokens: 1000,
    defaultOutputTokensPerImage: 1000,
    note: "通用 Token 图片模板：默认输入 $8/M、输出 $30/M（占位）；把上游给出的 token 单价和每张输出 token 改进去即可。",
    sourceUrl: "https://docs.newapi.ai/zh/docs/guide/feature-guide/user/pricing",
    verifiedAt: VERIFIED,
  },

  // ───────────────────────── 音频 ─────────────────────────
  {
    id: "volcengine/doubao-tts",
    vendor: "volcengine",
    vendorLabel: "火山引擎",
    family: "doubao-audio",
    familyLabel: "豆包语音",
    modelLabel: "豆包语音合成 TTS",
    mediaType: "audio",
    aliases: ["doubao tts", "豆包 tts", "豆包语音合成", "doubao-tts", "seed tts"],
    pricingKind: "per_char",
    currency: "CNY",
    pricePer10kChars: 5,
    defaultCharsPerMinute: 280,
    note: "官方 5 元/万字符；声音复刻 8 元/万字符（可在单价里改）。",
    sourceUrl: ARK_DOC,
    verifiedAt: VERIFIED,
  },
  {
    id: "minimax/speech-2.8-hd",
    vendor: "minimax",
    vendorLabel: "MiniMax",
    family: "minimax-speech",
    familyLabel: "MiniMax Speech",
    modelLabel: "MiniMax Speech 2.8 HD",
    mediaType: "audio",
    aliases: ["minimax speech 2.8 hd", "speech-2.8-hd", "minimax 2.8 hd", "speech 2.8 hd"],
    pricingKind: "per_char",
    currency: "CNY",
    pricePer10kChars: 3.5,
    defaultCharsPerMinute: 280,
    note: "官方 3.5 元/万字符；音色克隆/设计 9.9 元/音色（另计）。",
    sourceUrl: MINIMAX_DOC,
    verifiedAt: VERIFIED,
  },
  {
    id: "minimax/speech-2.8-turbo",
    vendor: "minimax",
    vendorLabel: "MiniMax",
    family: "minimax-speech",
    familyLabel: "MiniMax Speech",
    modelLabel: "MiniMax Speech 2.8 Turbo",
    mediaType: "audio",
    aliases: ["minimax speech 2.8 turbo", "speech-2.8-turbo", "minimax 2.8 turbo", "speech 2.8 turbo"],
    pricingKind: "per_char",
    currency: "CNY",
    pricePer10kChars: 2,
    defaultCharsPerMinute: 280,
    note: "官方 2 元/万字符。",
    sourceUrl: MINIMAX_DOC,
    verifiedAt: VERIFIED,
  },
  {
    id: "minimax/speech-2.8-hd-tokenhub",
    vendor: "minimax",
    vendorLabel: "腾讯 TokenHub",
    family: "minimax-speech-token",
    familyLabel: "MiniMax Speech（Token）",
    modelLabel: "Speech 2.8 HD · Token 计费",
    mediaType: "audio",
    aliases: ["speech 2.8 hd token", "minimax tokenhub hd", "minimax speech token hd"],
    pricingKind: "token_tts",
    currency: "CNY",
    pricePerMillionTokens: 10,
    tokensPer10kChars: 350000,
    defaultCharsPerMinute: 280,
    note: "腾讯云 TokenHub 列 10 元/百万 token；官方换算 35 万 token/万字符（即 35 token/字），与 3.5 元/万字符等价。",
    sourceUrl: "https://cloud.tencent.com/document/product/1823/130055",
    verifiedAt: VERIFIED,
  },
  {
    id: "minimax/speech-2.8-turbo-tokenhub",
    vendor: "minimax",
    vendorLabel: "腾讯 TokenHub",
    family: "minimax-speech-token",
    familyLabel: "MiniMax Speech（Token）",
    modelLabel: "Speech 2.8 Turbo · Token 计费",
    mediaType: "audio",
    aliases: ["speech 2.8 turbo token", "minimax tokenhub turbo", "minimax speech token turbo"],
    pricingKind: "token_tts",
    currency: "CNY",
    pricePerMillionTokens: 10,
    tokensPer10kChars: 200000,
    defaultCharsPerMinute: 280,
    note: "腾讯云 TokenHub 列 10 元/百万 token；20 万 token/万字符（20 token/字），与 2 元/万字符等价。",
    sourceUrl: "https://cloud.tencent.com/document/product/1823/130055",
    verifiedAt: VERIFIED,
  },
  {
    id: "elevenlabs/eleven-v4",
    vendor: "elevenlabs",
    vendorLabel: "ElevenLabs",
    family: "elevenlabs",
    familyLabel: "ElevenLabs",
    modelLabel: "Eleven v4 / v3 / Multilingual v2",
    mediaType: "audio",
    aliases: ["eleven v4", "elevenlabs v4", "elevenlabs eleven v4", "elevenlabs v3", "eleven multilingual v2"],
    pricingKind: "per_char",
    currency: "USD",
    pricePer10kChars: 0.8,
    defaultCharsPerMinute: 1000,
    note: "$0.08 / 1K 字符 = $0.80 / 万字符；官方口径约 $0.08/分钟（10K 字符≈10 分钟）。",
    sourceUrl: "https://elevenlabs.io/pricing/api",
    verifiedAt: VERIFIED,
  },
  {
    id: "elevenlabs/eleven-v4-turbo-flash",
    vendor: "elevenlabs",
    vendorLabel: "ElevenLabs",
    family: "elevenlabs",
    familyLabel: "ElevenLabs",
    modelLabel: "Eleven v4 Turbo / Flash v2.5",
    mediaType: "audio",
    aliases: ["eleven v4 turbo", "elevenlabs v4 turbo", "elevenlabs flash v2.5", "eleven flash v2.5"],
    pricingKind: "per_char",
    currency: "USD",
    pricePer10kChars: 0.4,
    defaultCharsPerMinute: 1000,
    note: "$0.04 / 1K 字符 = $0.40 / 万字符。",
    sourceUrl: "https://elevenlabs.io/pricing/api",
    verifiedAt: VERIFIED,
  },
  {
    id: "volcengine/doubao-seed-audio-1.5",
    vendor: "volcengine",
    vendorLabel: "火山引擎",
    family: "doubao-seed-audio",
    familyLabel: "豆包 Seed Audio",
    modelLabel: "Doubao Seed Audio 1.5",
    mediaType: "audio",
    aliases: ["seed audio 1.5", "doubao seed audio", "doubao-seed-audio-1.5", "豆包 seed audio"],
    pricingKind: "per_minute",
    currency: "CNY",
    defaultModeId: "text",
    defaultTracks: 1,
    modes: [
      { id: "text", label: "文生音频", pricePerMinute: 1 },
      { id: "ref", label: "多模态参考（不含视频）", pricePerMinute: 1 },
      { id: "video", label: "多模态参考（含视频）", pricePerMinute: 6 },
      { id: "dub", label: "视频翻配", pricePerMinute: 4 },
      { id: "stem", label: "音频分轨（每输出轨）", pricePerMinute: 0.35, perTrack: true },
    ],
    note: "按 usage.duration_ms 原始输出时长计费（倍速不影响计费时长）。",
    sourceUrl: ARK_DOC,
    verifiedAt: VERIFIED,
  },
  {
    id: "suno/suno-v6",
    vendor: "suno",
    vendorLabel: "Suno",
    family: "suno",
    familyLabel: "Suno",
    modelLabel: "Suno v6",
    mediaType: "audio",
    aliases: ["suno v6", "suno-v6", "suno 6", "suno"],
    pricingKind: "per_generation",
    currency: "USD",
    pricePerGeneration: 0.118,
    outputsPerGeneration: 2,
    note: "第三方 API 代理参考价 $0.118/次（约 8 credits），一次通常返回 2 首；官方网页版为订阅+credits。",
    sourceUrl: "https://evolink.ai/zh/suno",
    verifiedAt: VERIFIED,
  },
  {
    id: "minimax/music-3.0",
    vendor: "minimax",
    vendorLabel: "MiniMax",
    family: "minimax-music",
    familyLabel: "MiniMax Music",
    modelLabel: "MiniMax Music 3.0",
    mediaType: "audio",
    aliases: ["minimax music 3.0", "minimax-music-3.0", "music 3.0"],
    pricingKind: "per_generation",
    currency: "USD",
    pricePerGeneration: 0.15,
    outputsPerGeneration: 1,
    note: "第三方参考价约 $0.15/首。",
    sourceUrl: "https://useapi.net/docs/articles/ai-music-flagships-compared",
    verifiedAt: VERIFIED,
  },
  {
    id: "google/lyria-3.5",
    vendor: "google",
    vendorLabel: "Google",
    family: "lyria",
    familyLabel: "Lyria",
    modelLabel: "Lyria 3.5",
    mediaType: "audio",
    aliases: ["lyria 3.5", "lyria-3.5", "lyria3.5"],
    pricingKind: "per_generation",
    currency: "USD",
    pricePerGeneration: 0.08,
    outputsPerGeneration: 1,
    note: "第三方参考价约 $0.08/首。",
    sourceUrl: "https://useapi.net/docs/articles/ai-music-flagships-compared",
    verifiedAt: VERIFIED,
  },
  {
    id: "volcengine/doubao-asr-stream",
    vendor: "volcengine",
    vendorLabel: "火山引擎",
    family: "doubao-asr",
    familyLabel: "豆包语音识别",
    modelLabel: "豆包流式语音识别",
    mediaType: "audio",
    aliases: ["豆包流式语音识别", "doubao asr stream", "doubao-asr-stream", "流式 asr"],
    pricingKind: "per_minute",
    currency: "CNY",
    pricePerMinute: 4.5 / 60,
    note: "官方 4.5 元/小时 ≈ 0.075 元/分钟；按音频时长计费。",
    sourceUrl: ARK_DOC,
    verifiedAt: VERIFIED,
  },
  {
    id: "volcengine/doubao-asr-file",
    vendor: "volcengine",
    vendorLabel: "火山引擎",
    family: "doubao-asr",
    familyLabel: "豆包语音识别",
    modelLabel: "豆包录音文件识别",
    mediaType: "audio",
    aliases: ["豆包录音文件识别", "doubao asr file", "doubao-asr-file", "录音文件识别"],
    pricingKind: "per_minute",
    currency: "CNY",
    pricePerMinute: 0.8 / 60,
    note: "官方 0.8 元/小时 ≈ 0.0133 元/分钟；按音频时长计费。",
    sourceUrl: ARK_DOC,
    verifiedAt: VERIFIED,
  },
]

export const MEDIA_TYPE_LABELS: Record<MediaType, string> = {
  video: "视频",
  image: "图片",
  audio: "音频",
}

export const PRICING_KIND_LABELS: Record<ModelProfile["pricingKind"], string> = {
  seedance_token: "视频 Token（Seedance 公式）",
  token_video_per_second: "视频 Token / 秒",
  per_second: "视频 按秒",
  per_image: "图片 按张",
  per_megapixel: "图片 按百万像素",
  token_image: "图片 Token",
  per_char: "音频 按字符",
  token_tts: "音频 Token（TTS）",
  per_minute: "音频 按时长",
  per_generation: "音频 按次/首",
}

export const PROFILES_BY_ID = new Map(MODEL_PROFILES.map((profile) => [profile.id, profile]))

export function profilesByMediaType(mediaType: MediaType): ModelProfile[] {
  return MODEL_PROFILES.filter((profile) => profile.mediaType === mediaType)
}

export function vendorOptions(mediaType?: MediaType): { id: string; label: string }[] {
  const map = new Map<string, string>()
  for (const profile of MODEL_PROFILES) {
    if (mediaType && profile.mediaType !== mediaType) continue
    if (!map.has(profile.vendor)) map.set(profile.vendor, profile.vendorLabel)
  }
  return Array.from(map, ([id, label]) => ({ id, label }))
}

export function familyOptions(vendor: string, mediaType?: MediaType): { id: string; label: string }[] {
  const map = new Map<string, string>()
  for (const profile of MODEL_PROFILES) {
    if (mediaType && profile.mediaType !== mediaType) continue
    if (profile.vendor !== vendor) continue
    if (!map.has(profile.family)) map.set(profile.family, profile.familyLabel)
  }
  return Array.from(map, ([id, label]) => ({ id, label }))
}

export function modelOptions(vendor: string, family: string, mediaType?: MediaType): ModelProfile[] {
  return MODEL_PROFILES.filter(
    (profile) =>
      profile.vendor === vendor &&
      profile.family === family &&
      (!mediaType || profile.mediaType === mediaType),
  )
}