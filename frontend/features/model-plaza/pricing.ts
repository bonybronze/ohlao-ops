import type { EnrichedUpstreamModelOffer } from "./types"

type RawUsageSchema = Record<
  string,
  { unit?: string; unitLabel?: { zh?: string; en?: string }; description?: { zh?: string; en?: string } }
>

type DoubaoResolutionPrice = {
  resolution?: string
  without_video_ratio?: number
  with_video_ratio?: number
}

type RawPricing = {
  billing_usage_schema?: RawUsageSchema
  doubao_video_output_pricing?: DoubaoResolutionPrice[]
}

type PricingMeta = {
  group_ratio?: number
  group_desc?: string
  unit?: string
  unit_price?: number
  resolution_prices?: Record<string, number>
  input_resolution_prices?: Record<string, number>
  reference_supported?: Record<string, boolean>
}

const CNY_PER_USD = 7.3

const VIDEO_TOKENS_PER_SECOND: Array<{ match: RegExp; tokens: number }> = [
  { match: /^480p$/, tokens: Math.round((864 * 480 * 24) / 1024) },
  { match: /^720p$/, tokens: Math.round((1280 * 720 * 24) / 1024) },
  { match: /^1080p$/, tokens: Math.round((1920 * 1080 * 24) / 1024) },
  { match: /^2k$/, tokens: Math.round((2560 * 1440 * 24) / 1024) },
  { match: /^4k$/, tokens: Math.round((3840 * 2160 * 24) / 1024) },
]

function parseJSON<T>(value: string): T | null {
  if (!value) return null
  try {
    return JSON.parse(value) as T
  } catch {
    return null
  }
}

export function fmtCompactPrice(value: number, currency: "USD" | "CNY" = "USD"): string {
  if (!Number.isFinite(value) || value <= 0) return "—"
  const sym = currency === "CNY" ? "¥" : "$"
  if (value >= 10) return `${sym}${value.toFixed(2)}`
  if (value >= 1) return `${sym}${value.toFixed(3).replace(/0+$/, "").replace(/\.$/, "")}`
  if (value >= 0.01) return `${sym}${value.toFixed(4).replace(/0+$/, "").replace(/\.$/, "")}`
  return `${sym}${value.toFixed(5).replace(/0+$/, "").replace(/\.$/, "")}`
}

export function fmtRatio(value: number | null | undefined): string {
  if (value == null || !Number.isFinite(value) || value <= 0) return "—"
  const s = value >= 1 ? value.toFixed(3) : value.toFixed(4)
  return `${s.replace(/0+$/, "").replace(/\.$/, "")}×`
}

export function billingLabel(row: EnrichedUpstreamModelOffer): string {
  const mode = (row.BillingMode || "").toLowerCase()
  if (mode === "token") return "按 Token"
  if (mode === "per_second") return "按秒"
  if (mode === "per_request") return "按次"
  if (mode === "tiered_expr") return "表达式"
  if (row.BillingKind === "per_second") return "按秒"
  if (row.BillingKind === "per_request") return "按次"
  if (row.BillingKind === "expr") return "表达式"
  return row.QuotaType === 1 ? "按次" : "按 Token"
}

export interface FormattedOfferPrice {
  primary: string
  secondary?: string
  extraLines?: string[]
  hasPrice: boolean
}

function formatWeixiangOrUnit(row: EnrichedUpstreamModelOffer): FormattedOfferPrice {
  const meta = parseJSON<PricingMeta>(row.PricingJSON) ?? {}
  const rawUnit = (meta.unit || "").toLowerCase()
  const unit =
    rawUnit === "second"
      ? "秒"
      : rawUnit === "image"
        ? "张"
        : rawUnit === "count"
          ? "条"
          : (row.BillingMode || "").toLowerCase() === "per_second"
            ? "秒"
            : "次"
  const currency: "USD" | "CNY" = row.price_currency === "CNY" ? "CNY" : "USD"
  const unitPrice = row.effective_unit_price > 0 ? row.effective_unit_price : row.ModelPrice
  const primary = `${fmtCompactPrice(unitPrice, currency)} / ${unit}`

  const extraLines: string[] = []
  const tiers = Object.entries(meta.resolution_prices ?? {})
    .filter(([, price]) => Number(price) > 0)
    .sort((a, b) => Number(a[1]) - Number(b[1]))
    .map(([res, price]) => `${res} ${fmtCompactPrice(Number(price), currency)}`)
  if (tiers.length > 1) extraLines.push(`分档 ${tiers.join(" · ")}`)

  const inputTiers = Object.entries(meta.input_resolution_prices ?? {})
    .filter(([, price]) => Number(price) > 0)
    .sort((a, b) => Number(a[1]) - Number(b[1]))
    .map(([res, price]) => `${res} ${fmtCompactPrice(Number(price), currency)}`)
  if (inputTiers.length) extraLines.push(`参考输入 ${inputTiers.join(" · ")}/秒`)

  return {
    primary,
    secondary:
      row.channel_discount_rate > 0 && Math.abs(row.channel_discount_rate - 1) > 0.001
        ? `原价 ${fmtCompactPrice(row.ModelPrice, currency)} · 渠道 ${(row.channel_discount_rate * 10).toFixed(1)} 折`
        : undefined,
    extraLines: extraLines.length ? extraLines : undefined,
    hasPrice: true,
  }
}

function formatDoubaoVideo(row: EnrichedUpstreamModelOffer, raw: RawPricing): FormattedOfferPrice | null {
  const rows = raw.doubao_video_output_pricing
  if (!rows?.length || row.ModelRatio <= 0) return null
  const groupRatio = row.effective_group_ratio > 0 ? row.effective_group_ratio : 1
  const baseOfficial = row.ModelRatio * 2
  const secondLines: string[] = []
  for (const res of ["480p", "720p", "1080p", "4k"]) {
    const item = rows.find((e) => (e.resolution || "").toLowerCase() === res)
    if (!item) continue
    const ratio = Number(item.without_video_ratio ?? 1)
    if (!Number.isFinite(ratio) || ratio <= 0) continue
    const perM = baseOfficial * ratio * groupRatio * (row.channel_exchange_factor || 1)
    const hit = VIDEO_TOKENS_PER_SECOND.find((v) => v.match.test(res))
    if (hit) {
      const perSec = (perM / 1_000_000) * hit.tokens
      secondLines.push(`${res.replace("p", "P")} ${fmtCompactPrice(perSec, "CNY")}/秒`)
    }
  }
  if (!secondLines.length) return null
  return {
    primary: secondLines[0],
    secondary: secondLines.length > 1 ? secondLines.slice(1).join(" · ") : `有效倍率 ${fmtRatio(row.effective_multiplier)}`,
    hasPrice: true,
  }
}

function formatSimpleExpr(row: EnrichedUpstreamModelOffer, raw: RawPricing): FormattedOfferPrice | null {
  if (!row.BillingExpr) return null
  const schema = raw.billing_usage_schema ?? {}
  const pattern = /u\("([^"]+)"\)\s*\*\s*([0-9.]+)/g
  let match: RegExpExecArray | null
  while ((match = pattern.exec(row.BillingExpr)) !== null) {
    const key = match[1]
    const coeff = Number(match[2])
    if (!Number.isFinite(coeff) || coeff <= 0) continue
    if (!schema[key] && key !== "video_seconds" && key !== "video_count" && key !== "image_count") continue
    const gr = row.effective_group_ratio > 0 ? row.effective_group_ratio : 1
    const direct = coeff * CNY_PER_USD * gr * (row.channel_exchange_factor || 1)
    const unit = schema[key]?.unitLabel?.zh || (key.includes("second") ? "秒" : key.includes("image") ? "张" : "次")
    return {
      primary: `${fmtCompactPrice(direct, "CNY")} / ${unit}`,
      secondary: row.BillingExpr,
      hasPrice: true,
    }
  }
  return null
}

/**
 * 统一格式化单条报价（优先展示真实分组折后价，副文补充官方价/倍率对照）。
 */
export function formatOfferPrice(row: EnrichedUpstreamModelOffer): FormattedOfferPrice {
  if (row.ModelPrice > 0) {
    return formatWeixiangOrUnit(row)
  }
  if (row.PerRequestPrice > 0) {
    const eff = row.effective_unit_price > 0 ? row.effective_unit_price : row.PerRequestPrice
    return {
      primary: `${fmtCompactPrice(eff, "USD")} / 次`,
      secondary:
        row.effective_group_ratio > 0 && Math.abs(row.effective_group_ratio - 1) > 0.0001
          ? `基准 ${fmtCompactPrice(row.PerRequestPrice, "USD")} × ${fmtRatio(row.effective_group_ratio)}`
          : undefined,
      hasPrice: true,
    }
  }
  if (row.InputPrice > 0 || row.OutputPrice > 0) {
    const effIn = row.effective_input_per_1m > 0 ? row.effective_input_per_1m : row.InputPrice * 1_000_000
    const effOut = row.effective_output_per_1m > 0 ? row.effective_output_per_1m : row.OutputPrice * 1_000_000
    const primary = `入 ${fmtCompactPrice(effIn, "USD")} / 出 ${fmtCompactPrice(effOut, "USD")}`
    const parts: string[] = ["每百万 Token"]
    if (row.official_input_per_1m > 0 || row.official_output_per_1m > 0) {
      parts.push(`官方 ${fmtCompactPrice(row.official_input_per_1m, "USD")}/${fmtCompactPrice(row.official_output_per_1m, "USD")}`)
    }
    if (row.channel_exchange_factor > 0 && Math.abs(row.channel_exchange_factor - 1) > 0.001) {
      parts.push(`渠道折算 ${fmtRatio(row.channel_exchange_factor)}`)
    }
    return {
      primary,
      secondary: parts.join(" · "),
      hasPrice: true,
    }
  }

  const raw = parseJSON<RawPricing>(row.RawJSON) ?? {}
  const doubao = formatDoubaoVideo(row, raw)
  if (doubao) return doubao
  const expr = formatSimpleExpr(row, raw)
  if (expr) return expr

  if (row.ModelRatio > 0) {
    const effIn = row.effective_input_per_1m > 0 ? row.effective_input_per_1m : row.ModelRatio * 2 * (row.effective_group_ratio || 1)
    const primary =
      row.effective_output_per_1m > 0
        ? `入 ${fmtCompactPrice(effIn, "USD")} / 出 ${fmtCompactPrice(row.effective_output_per_1m, "USD")}`
        : `${fmtCompactPrice(effIn, "USD")} / 1M`
    return {
      primary,
      secondary: `模型 ${fmtRatio(row.ModelRatio)} × 分组 ${fmtRatio(row.effective_group_ratio)} = ${fmtRatio(row.effective_multiplier)}`,
      hasPrice: true,
    }
  }

  if (row.effective_multiplier > 0 && row.GroupRatio > 0) {
    return {
      primary: `分组倍率 ${fmtRatio(row.effective_multiplier)}`,
      secondary: "上游未公布基准单价",
      hasPrice: false,
    }
  }

  if (row.BillingExpr) {
    return {
      primary: "表达式计费",
      secondary: row.BillingExpr,
      hasPrice: false,
    }
  }

  return { primary: "上游未定价", hasPrice: false }
}

export function buildChannelKeysLink(channelID: number, groupName?: string): string {
  const params = new URLSearchParams()
  if (channelID > 0) params.set("channel_id", String(channelID))
  if (groupName?.trim()) params.set("q", groupName.trim())
  const qs = params.toString()
  return qs ? `/channels/keys?${qs}` : "/channels/keys"
}

export function buildKeyHubLink(channelName?: string, groupName?: string): string {
  const kw = [channelName?.trim(), groupName?.trim()].filter(Boolean).join(" ")
  if (!kw) return "/channels/key-hub"
  return `/channels/key-hub?q=${encodeURIComponent(kw)}`
}

export function buildChannelPricingLink(channelName?: string): string {
  if (!channelName?.trim()) return "/channels/pricing"
  return `/channels/pricing?q=${encodeURIComponent(channelName.trim())}`
}
