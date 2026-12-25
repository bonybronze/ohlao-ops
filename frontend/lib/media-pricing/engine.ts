import { DEFAULT_OFFICIAL_USD_CNY_RATE } from "@/lib/format"
import type { MediaType, ModelProfile, MoneyCurrency } from "./catalog"

export type QuoteInputs = {
  discount: number
  /** USD → CNY 汇率，仅用于折算展示 */
  exchangeRate?: number
  /** 覆盖当前档位的官方/基准单价（不含折扣） */
  priceOverride?: number
  // 视频
  resolution?: string
  width?: number
  height?: number
  fps?: number
  outputSeconds?: number
  inputSeconds?: number
  withVideo?: boolean
  withAudio?: boolean
  // 图片
  tierId?: string
  imageCount?: number
  inputImageCount?: number
  megapixels?: number
  inputTokens?: number
  outputTokensPerImage?: number
  // 音频
  textChars?: number
  charsPerMinute?: number
  minutes?: number
  tracks?: number
  generationCount?: number
  modeId?: string
}

export type QuoteRow = {
  label: string
  value: string
  strong?: boolean
}

export type QuoteResult = {
  profileId: string
  mediaType: MediaType
  currency: MoneyCurrency
  total: number
  cnyTotal: number
  headlineLabel: string
  headlineValue: number
  headlineUnit: string
  primaryRows: QuoteRow[]
  breakdown: QuoteRow[]
  note?: string
}

export type AspectRatioKey = "16:9" | "9:16" | "1:1" | "4:3" | "3:4" | "21:9"

export const ASPECT_RATIOS: { key: AspectRatioKey; label: string; ratio: number }[] = [
  { key: "16:9", label: "16:9 横屏", ratio: 16 / 9 },
  { key: "9:16", label: "9:16 竖屏", ratio: 9 / 16 },
  { key: "1:1", label: "1:1 方形", ratio: 1 },
  { key: "4:3", label: "4:3", ratio: 4 / 3 },
  { key: "3:4", label: "3:4", ratio: 3 / 4 },
  { key: "21:9", label: "21:9 宽屏", ratio: 21 / 9 },
]

const RESOLUTION_PIXELS: Record<string, { width: number; height: number; label: string }> = {
  "360p": { width: 640, height: 360, label: "360P" },
  "480p": { width: 854, height: 480, label: "480P" },
  "720p": { width: 1280, height: 720, label: "720P" },
  "768p": { width: 1366, height: 768, label: "768P" },
  "1080p": { width: 1920, height: 1080, label: "1080P" },
  "2k": { width: 2560, height: 1440, label: "2K" },
  "4k": { width: 3840, height: 2160, label: "4K" },
}

function roundToEven(value: number): number {
  const rounded = Math.max(2, Math.round(value))
  return rounded % 2 === 0 ? rounded : rounded + 1
}

export function dimensionsForResolution(
  resolutionKey: string,
  aspect: AspectRatioKey,
): { width: number; height: number } {
  const base = RESOLUTION_PIXELS[resolutionKey] ?? RESOLUTION_PIXELS["720p"]
  const ratio = ASPECT_RATIOS.find((item) => item.key === aspect)?.ratio ?? 16 / 9
  if (aspect === "16:9") {
    return { width: base.width, height: base.height }
  }
  if (aspect === "9:16") {
    return { width: base.height, height: base.width }
  }
  const area = base.width * base.height
  const height = Math.sqrt(area / ratio)
  const width = height * ratio
  return { width: roundToEven(width), height: roundToEven(height) }
}

export function finiteness(value: number | undefined, fallback = 0): number {
  return typeof value === "number" && Number.isFinite(value) ? value : fallback
}

export function formatMoney(value: number, currency: MoneyCurrency, digits = 4): string {
  const symbol = currency === "CNY" ? "¥" : "$"
  if (!Number.isFinite(value)) return `${symbol}-`
  return `${symbol}${value.toLocaleString("en-US", {
    minimumFractionDigits: digits,
    maximumFractionDigits: digits,
  })}`
}

export function formatTokens(value: number): string {
  if (!Number.isFinite(value)) return "-"
  return Math.round(value).toLocaleString("en-US")
}

export function formatCount(value: number, digits = 1): string {
  if (!Number.isFinite(value)) return "-"
  return value.toLocaleString("en-US", {
    maximumFractionDigits: digits,
  })
}

export function toCny(value: number, currency: MoneyCurrency, exchangeRate = DEFAULT_OFFICIAL_USD_CNY_RATE): number {
  return currency === "CNY" ? value : value * exchangeRate
}

export function defaultInputsForProfile(
  profile: ModelProfile,
  base?: Partial<QuoteInputs>,
): QuoteInputs {
  const inputs: QuoteInputs = {
    discount: 10,
    exchangeRate: DEFAULT_OFFICIAL_USD_CNY_RATE,
    ...base,
  }
  switch (profile.pricingKind) {
    case "seedance_token":
    case "token_video_per_second":
    case "per_second": {
      const firstResolution = profile.resolutions[0]?.key ?? "720p"
      if (!inputs.resolution || !profile.resolutions.some((item) => item.key === inputs.resolution)) {
        inputs.resolution = firstResolution
      }
      if (inputs.withVideo === undefined) inputs.withVideo = false
      if (inputs.withAudio === undefined) inputs.withAudio = true
      if (!inputs.outputSeconds) inputs.outputSeconds = 5
      if (!inputs.inputSeconds) inputs.inputSeconds = 3
      if (!inputs.width || !inputs.height) {
        const dims = dimensionsForResolution(inputs.resolution, "16:9")
        inputs.width = dims.width
        inputs.height = dims.height
      }
      if (!inputs.fps) inputs.fps = 24
      break
    }
    case "per_image": {
      if (inputs.imageCount === undefined) inputs.imageCount = 1
      if (!inputs.tierId || !profile.tiers.some((tier) => tier.id === inputs.tierId)) {
        inputs.tierId = profile.tiers[0]?.id
      }
      if (inputs.inputImageCount === undefined) inputs.inputImageCount = 0
      break
    }
    case "per_megapixel": {
      if (inputs.imageCount === undefined) inputs.imageCount = 1
      if (!inputs.megapixels || inputs.megapixels <= 0) inputs.megapixels = profile.minMegapixels ?? 1
      break
    }
    case "token_image": {
      if (inputs.imageCount === undefined) inputs.imageCount = 1
      if (inputs.inputTokens === undefined) inputs.inputTokens = profile.defaultInputTokens
      if (inputs.outputTokensPerImage === undefined) {
        inputs.outputTokensPerImage = profile.defaultOutputTokensPerImage
      }
      break
    }
    case "per_char":
    case "token_tts": {
      if (!inputs.textChars || inputs.textChars <= 0) inputs.textChars = 10000
      if (!inputs.charsPerMinute || inputs.charsPerMinute <= 0) {
        inputs.charsPerMinute = profile.defaultCharsPerMinute
      }
      break
    }
    case "per_minute": {
      if (!inputs.minutes || inputs.minutes <= 0) inputs.minutes = 1
      if (!inputs.modeId || !profile.modes?.some((mode) => mode.id === inputs.modeId)) {
        inputs.modeId = profile.defaultModeId ?? profile.modes?.[0]?.id
      }
      if (inputs.tracks === undefined) inputs.tracks = profile.defaultTracks ?? 1
      break
    }
    case "per_generation": {
      if (!inputs.generationCount || inputs.generationCount <= 0) inputs.generationCount = 1
      break
    }
  }
  return inputs
}

function currencyRate(inputs: QuoteInputs): number {
  return finiteness(inputs.exchangeRate, DEFAULT_OFFICIAL_USD_CNY_RATE) > 0
    ? finiteness(inputs.exchangeRate, DEFAULT_OFFICIAL_USD_CNY_RATE)
    : DEFAULT_OFFICIAL_USD_CNY_RATE
}

export function computeQuote(profile: ModelProfile, rawInputs: QuoteInputs): QuoteResult | null {
  const inputs = defaultInputsForProfile(profile, rawInputs)
  const discount = Math.max(0, finiteness(inputs.discount, 10))
  const rate = discount / 10
  const exchangeRate = currencyRate(inputs)
  const override =
    typeof inputs.priceOverride === "number" && Number.isFinite(inputs.priceOverride) && inputs.priceOverride >= 0
      ? inputs.priceOverride
      : undefined

  const base = (
    currency: MoneyCurrency,
    total: number,
    headlineLabel: string,
    headlineValue: number,
    headlineUnit: string,
    primaryRows: QuoteRow[],
    breakdown: QuoteRow[],
    note?: string,
  ): QuoteResult => ({
    profileId: profile.id,
    mediaType: profile.mediaType,
    currency,
    total,
    cnyTotal: toCny(total, currency, exchangeRate),
    headlineLabel,
    headlineValue,
    headlineUnit,
    primaryRows,
    breakdown,
    note,
  })

  switch (profile.pricingKind) {
    case "seedance_token": {
      const row =
        profile.resolutions.find((item) => item.key === inputs.resolution) ?? profile.resolutions[0]
      if (!row) return null
      const withVideo = Boolean(inputs.withVideo)
      const canWithVideo = row.officialWithVideo > 0
      const official =
        override ?? (withVideo && canWithVideo ? row.officialWithVideo : row.officialWithoutVideo)
      const discounted = official * rate
      const width = Math.max(2, finiteness(inputs.width, 1280))
      const height = Math.max(2, finiteness(inputs.height, 720))
      const fps = Math.max(1, finiteness(inputs.fps, 24))
      const outputSeconds = Math.max(0, finiteness(inputs.outputSeconds, 5))
      const inputSeconds = withVideo && canWithVideo ? Math.max(0, finiteness(inputs.inputSeconds, 3)) : 0
      const tokensPerSecond = (width * height * fps) / 1024
      const outputTokens = tokensPerSecond * outputSeconds
      const inputTokens = tokensPerSecond * inputSeconds
      const totalTokens = outputTokens + inputTokens
      const outputPerSecondPrice = (discounted * tokensPerSecond) / 1_000_000
      const totalPrice = (discounted * totalTokens) / 1_000_000
      const inputVideoCost = (discounted * inputTokens) / 1_000_000
      const outputVideoCost = (discounted * outputTokens) / 1_000_000
      const effectivePerOutputSecond = outputSeconds > 0 ? totalPrice / outputSeconds : 0
      return base(
        profile.currency,
        totalPrice,
        "输出每秒成本（纯输出 token）",
        outputPerSecondPrice,
        "/ 秒",
        [
          { label: `${outputSeconds || "-"} 秒每条`, value: formatMoney(totalPrice, profile.currency, 4), strong: true },
          {
            label: "折后 token 单价",
            value: `${formatMoney(discounted, profile.currency, 2)} / 百万 token`,
          },
          { label: "每秒 token 数", value: formatTokens(tokensPerSecond) },
          { label: "输出 token", value: formatTokens(outputTokens) },
          ...(withVideo && canWithVideo
            ? [
                {
                  label: `参考视频 ${inputSeconds}s（输入）`,
                  value: `${formatMoney(outputPerSecondPrice, profile.currency, 4)} / 秒`,
                },
                {
                  label: "参考视频合计",
                  value: formatMoney(inputVideoCost, profile.currency, 4),
                },
                {
                  label: "输出视频合计",
                  value: formatMoney(outputVideoCost, profile.currency, 4),
                },
                {
                  label: "把参考视频费摊到输出每秒",
                  value: `${formatMoney(effectivePerOutputSecond, profile.currency, 4)} / 秒`,
                },
              ]
            : []),
        ],
        [
          { label: "官方原价（当前档位）", value: `${formatMoney(official, profile.currency, 2)} / 百万 token` },
          { label: "当前折扣", value: `${formatCount(discount, 2)} 折` },
          { label: "折后 token 单价", value: `${formatMoney(discounted, profile.currency, 2)} / 百万 token` },
          {
            label: "计费公式",
            value: `(${withVideo && canWithVideo ? `${inputSeconds}s 输入 + ` : ""}${outputSeconds}s 输出) × ${width}×${height}×${fps}fps ÷ 1024 = ${formatTokens(totalTokens)} tokens`,
          },
        ],
        profile.sourceNote,
      )
    }

    case "token_video_per_second": {
      const row =
        profile.resolutions.find((item) => item.key === inputs.resolution) ?? profile.resolutions[0]
      if (!row) return null
      const officialOutput = override ?? profile.outputPricePerMillion
      const discountedOutput = officialOutput * rate
      const seconds = Math.max(0, finiteness(inputs.outputSeconds, 5))
      const outputTokens = row.tokensPerSecond * seconds
      const perSecond = (discountedOutput * row.tokensPerSecond) / 1_000_000
      const total = (discountedOutput * outputTokens) / 1_000_000
      return base(
        profile.currency,
        total,
        "输出每秒成本（视频输出 token）",
        perSecond,
        "/ 秒",
        [
          { label: `${seconds || "-"} 秒每条`, value: formatMoney(total, profile.currency, 4), strong: true },
          { label: "每秒 Token", value: formatTokens(row.tokensPerSecond) },
          { label: "输出 Token", value: formatTokens(outputTokens) },
          {
            label: "折后输出单价",
            value: `${formatMoney(discountedOutput, profile.currency, 2)} / 百万 token`,
          },
        ],
        [
          {
            label: "官方输出单价",
            value: `${formatMoney(officialOutput, profile.currency, 2)} / 百万 token`,
          },
          {
            label: "官方输入单价（另计）",
            value: profile.inputPricePerMillion
              ? `${formatMoney(profile.inputPricePerMillion, profile.currency, 2)} / 百万 token`
              : "-",
          },
          { label: "当前折扣", value: `${formatCount(discount, 2)} 折` },
          {
            label: "计费公式",
            value: `${row.label} 每秒 ${formatTokens(row.tokensPerSecond)} tokens × ${seconds}s × 折后单价 ÷ 1,000,000`,
          },
        ],
        profile.sourceNote,
      )
    }

    case "per_second": {
      const row =
        profile.resolutions.find((item) => item.key === inputs.resolution) ?? profile.resolutions[0]
      if (!row) return null
      const withAudio = inputs.withAudio !== false
      const canSilent = typeof row.silentPrice === "number" && row.silentPrice > 0
      const official = override ?? (!withAudio && canSilent ? row.silentPrice! : row.price)
      const discounted = official * rate
      const seconds = Math.max(0, finiteness(inputs.outputSeconds, 5))
      const total = discounted * seconds
      return base(
        profile.currency,
        total,
        "输出每秒成本",
        discounted,
        "/ 秒",
        [
          { label: `${seconds || "-"} 秒每条`, value: formatMoney(total, profile.currency, 4), strong: true },
          { label: "当前档位", value: `${row.label}${canSilent ? (withAudio ? " · 含音频" : " · 无声") : ""}` },
          { label: "官方原价", value: `${formatMoney(official, profile.currency, 4)} / 秒` },
          { label: "折后价", value: `${formatMoney(discounted, profile.currency, 4)} / 秒` },
        ],
        [
          { label: "当前折扣", value: `${formatCount(discount, 2)} 折` },
          { label: "计费公式", value: `折后每秒价 ${formatMoney(discounted, profile.currency, 4)} × ${seconds}s` },
          ...(profile.minSeconds ? [{ label: "官方最短时长", value: `${profile.minSeconds} 秒` }] : []),
        ],
        profile.sourceNote,
      )
    }

    case "per_image": {
      const tier = profile.tiers.find((item) => item.id === inputs.tierId) ?? profile.tiers[0]
      if (!tier) return null
      const official = override ?? tier.price
      const discounted = official * rate
      const count = Math.max(0, finiteness(inputs.imageCount, 1))
      const inputCount = Math.max(0, finiteness(inputs.inputImageCount, 0))
      const inputPrice = profile.inputImagePrice ?? 0
      const inputCost = inputCount * inputPrice * rate
      const total = discounted * count + inputCost
      return base(
        profile.currency,
        total,
        "输出每张",
        discounted,
        "/ 张",
        [
          { label: `${count || "-"} 张合计`, value: formatMoney(discounted * count, profile.currency, 4), strong: true },
          { label: "当前档位", value: tier.label },
          { label: "官方原价", value: `${formatMoney(official, profile.currency, 4)} / 张` },
          { label: "折后价", value: `${formatMoney(discounted, profile.currency, 4)} / 张` },
          ...(inputPrice > 0
            ? [
                {
                  label: "输入参考图（另计）",
                  value: `${formatMoney(inputPrice * rate, profile.currency, 4)} / 张 × ${inputCount} 张 = ${formatMoney(inputCost, profile.currency, 4)}`,
                },
              ]
            : []),
          ...(inputCost > 0
            ? [{ label: "含输入参考图合计", value: formatMoney(total, profile.currency, 4), strong: true }]
            : []),
        ],
        [
          { label: "当前折扣", value: `${formatCount(discount, 2)} 折` },
          { label: "计费公式", value: `折后每张 ${formatMoney(discounted, profile.currency, 4)} × ${count} 张${inputCost > 0 ? " + 输入参考图" : ""}` },
        ],
        [profile.note, profile.sourceNote].filter(Boolean).join(" ") || undefined,
      )
    }

    case "per_megapixel": {
      const mpRaw = finiteness(inputs.megapixels, 1)
      const minMp = profile.minMegapixels ?? 1
      const billedMp = Math.max(mpRaw, minMp)
      const official = override ?? profile.pricePerMegapixel
      const discounted = official * rate
      const count = Math.max(0, finiteness(inputs.imageCount, 1))
      const perImage = discounted * billedMp
      const total = perImage * count
      return base(
        profile.currency,
        total,
        "每百万像素",
        discounted,
        "/ MP",
        [
          { label: `每张（${formatCount(billedMp, 2)} MP）`, value: formatMoney(perImage, profile.currency, 4), strong: true },
          { label: `${count || "-"} 张合计`, value: formatMoney(total, profile.currency, 4) },
          { label: "官方原价", value: `${formatMoney(official, profile.currency, 4)} / MP` },
          { label: "折后价", value: `${formatMoney(discounted, profile.currency, 4)} / MP` },
        ],
        [
          { label: "当前折扣", value: `${formatCount(discount, 2)} 折` },
          { label: "计费 MP", value: `${formatCount(billedMp, 2)} MP${mpRaw < minMp ? `（不足 ${minMp} MP 按 ${minMp} MP 保底）` : ""}` },
          { label: "计费公式", value: `折后每 MP ${formatMoney(discounted, profile.currency, 4)} × ${formatCount(billedMp, 2)} MP × ${count} 张` },
        ],
        [profile.note, profile.sourceNote].filter(Boolean).join(" ") || undefined,
      )
    }

    case "token_image": {
      const inputTokens = Math.max(0, finiteness(inputs.inputTokens, profile.defaultInputTokens))
      const outputTokens = Math.max(0, finiteness(inputs.outputTokensPerImage, profile.defaultOutputTokensPerImage))
      const count = Math.max(0, finiteness(inputs.imageCount, 1))
      const officialOutput = override ?? profile.outputPricePerMillion
      const inputPrice = profile.inputPricePerMillion * rate
      const outputPrice = officialOutput * rate
      const inputCostPerImage = (inputTokens * inputPrice) / 1_000_000
      const outputCostPerImage = (outputTokens * outputPrice) / 1_000_000
      const perImage = inputCostPerImage + outputCostPerImage
      const total = perImage * count
      return base(
        profile.currency,
        total,
        "每张（输入 + 输出 Token）",
        perImage,
        "/ 张",
        [
          { label: `${count || "-"} 张合计`, value: formatMoney(total, profile.currency, 4), strong: true },
          { label: "输入 Token / 张", value: `${formatTokens(inputTokens)} → ${formatMoney(inputCostPerImage, profile.currency, 4)}` },
          { label: "输出 Token / 张", value: `${formatTokens(outputTokens)} → ${formatMoney(outputCostPerImage, profile.currency, 4)}` },
        ],
        [
          { label: "输入折后单价", value: `${formatMoney(inputPrice, profile.currency, 2)} / 百万 token` },
          { label: "输出折后单价", value: `${formatMoney(outputPrice, profile.currency, 2)} / 百万 token` },
          { label: "当前折扣", value: `${formatCount(discount, 2)} 折` },
          { label: "计费公式", value: `(输入 token × 输入单价 + 输出 token × 输出单价) ÷ 1,000,000` },
        ],
        [profile.note, profile.sourceNote].filter(Boolean).join(" ") || undefined,
      )
    }

    case "per_char": {
      const chars = Math.max(0, finiteness(inputs.textChars, 10000))
      const official = override ?? profile.pricePer10kChars
      const discounted = official * rate
      const total = (chars / 10000) * discounted
      const charsPerMinute = Math.max(1, finiteness(inputs.charsPerMinute, profile.defaultCharsPerMinute))
      const minutes = chars / charsPerMinute
      const perMinute = minutes > 0 ? total / minutes : 0
      return base(
        profile.currency,
        total,
        "每万字符",
        discounted,
        "/ 万字符",
        [
          { label: `${formatCount(chars, 0)} 字符合计`, value: formatMoney(total, profile.currency, 4), strong: true },
          { label: "官方原价", value: `${formatMoney(official, profile.currency, 2)} / 万字符` },
          { label: "折后价", value: `${formatMoney(discounted, profile.currency, 2)} / 万字符` },
          { label: "估算时长", value: `${formatCount(minutes, 2)} 分钟（${formatCount(charsPerMinute, 0)} 字/分钟）` },
          { label: "估算每分钟", value: `${formatMoney(perMinute, profile.currency, 4)} / 分钟` },
        ],
        [
          { label: "当前折扣", value: `${formatCount(discount, 2)} 折` },
          { label: "计费公式", value: `字符数 ÷ 10,000 × 折后每万字符价` },
        ],
        [profile.note, profile.sourceNote].filter(Boolean).join(" ") || undefined,
      )
    }

    case "token_tts": {
      const chars = Math.max(0, finiteness(inputs.textChars, 10000))
      const official = override ?? profile.pricePerMillionTokens
      const discounted = official * rate
      const tokens = (chars / 10000) * profile.tokensPer10kChars
      const total = (tokens * discounted) / 1_000_000
      const per10k = (profile.tokensPer10kChars * discounted) / 1_000_000
      const charsPerMinute = Math.max(1, finiteness(inputs.charsPerMinute, profile.defaultCharsPerMinute))
      const minutes = chars / charsPerMinute
      const perMinute = minutes > 0 ? total / minutes : 0
      return base(
        profile.currency,
        total,
        "每万字符",
        per10k,
        "/ 万字符",
        [
          { label: `${formatCount(chars, 0)} 字符合计`, value: formatMoney(total, profile.currency, 4), strong: true },
          { label: "Token 总量", value: formatTokens(tokens) },
          { label: "Token 换算", value: `${formatCount(profile.tokensPer10kChars, 0)} token / 万字符` },
          { label: "折后 Token 单价", value: `${formatMoney(discounted, profile.currency, 2)} / 百万 token` },
          { label: "折算每万字符", value: formatMoney(per10k, profile.currency, 4) },
          { label: "估算每分钟", value: `${formatMoney(perMinute, profile.currency, 4)} / 分钟（${formatCount(charsPerMinute, 0)} 字/分钟）` },
        ],
        [
          { label: "官方 Token 单价", value: `${formatMoney(official, profile.currency, 2)} / 百万 token` },
          { label: "当前折扣", value: `${formatCount(discount, 2)} 折` },
          { label: "计费公式", value: `字符数 ÷ 10,000 × ${formatCount(profile.tokensPer10kChars, 0)} token × 折后单价 ÷ 1,000,000` },
        ],
        [profile.note, profile.sourceNote].filter(Boolean).join(" ") || undefined,
      )
    }

    case "per_minute": {
      const mode = profile.modes?.find((item) => item.id === inputs.modeId) ?? profile.modes?.[0]
      const official = override ?? mode?.pricePerMinute ?? profile.pricePerMinute ?? 0
      const discounted = official * rate
      const minutes = Math.max(0, finiteness(inputs.minutes, 1))
      const tracks = Math.max(1, finiteness(inputs.tracks, profile.defaultTracks ?? 1))
      const multiplier = mode?.perTrack ? tracks : 1
      const total = discounted * minutes * multiplier
      return base(
        profile.currency,
        total,
        mode?.perTrack ? "每分钟（每轨）" : "每分钟",
        discounted,
        "/ 分钟",
        [
          { label: `${formatCount(minutes, 2)} 分钟合计`, value: formatMoney(total, profile.currency, 4), strong: true },
          ...(mode ? [{ label: "当前模式", value: mode.label }] : []),
          { label: "官方原价", value: `${formatMoney(official, profile.currency, 4)} / 分钟` },
          { label: "折后价", value: `${formatMoney(discounted, profile.currency, 4)} / 分钟` },
          ...(mode?.perTrack ? [{ label: "输出轨数", value: `${tracks} 轨` }] : []),
        ],
        [
          { label: "当前折扣", value: `${formatCount(discount, 2)} 折` },
          { label: "计费公式", value: `折后每分钟 ${formatMoney(discounted, profile.currency, 4)} × ${formatCount(minutes, 2)} 分钟${mode?.perTrack ? ` × ${tracks} 轨` : ""}` },
        ],
        [profile.note, profile.sourceNote].filter(Boolean).join(" ") || undefined,
      )
    }

    case "per_generation": {
      const official = override ?? profile.pricePerGeneration
      const discounted = official * rate
      const count = Math.max(0, finiteness(inputs.generationCount, 1))
      const total = discounted * count
      const outputs = count * profile.outputsPerGeneration
      const perOutput = outputs > 0 ? total / outputs : 0
      return base(
        profile.currency,
        total,
        "每次生成",
        discounted,
        "/ 次",
        [
          { label: `${count || "-"} 次合计`, value: formatMoney(total, profile.currency, 4), strong: true },
          { label: "预计产出", value: `${formatCount(outputs, 0)} 个（每次 ${profile.outputsPerGeneration} 个）` },
          { label: "折合每个", value: `${formatMoney(perOutput, profile.currency, 4)} / 个` },
          { label: "官方原价", value: `${formatMoney(official, profile.currency, 4)} / 次` },
        ],
        [
          { label: "当前折扣", value: `${formatCount(discount, 2)} 折` },
          { label: "计费公式", value: `折后每次 ${formatMoney(discounted, profile.currency, 4)} × ${count} 次` },
        ],
        [profile.note, profile.sourceNote].filter(Boolean).join(" ") || undefined,
      )
    }
  }
}