import { DEFAULT_OFFICIAL_USD_CNY_RATE } from "@/lib/format"
import {
  isPriceMismatchStatus,
  REFERENCE_SOURCE_LABELS,
  type EnrichedUpstreamModelOffer,
} from "./types"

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

const CNY_PER_USD = DEFAULT_OFFICIAL_USD_CNY_RATE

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

export function fmtCompactNum(value: number): string {
  if (!Number.isFinite(value) || value <= 0) return "0"
  if (value >= 10) return value.toFixed(2).replace(/0+$/, "").replace(/\.$/, "")
  if (value >= 1) return value.toFixed(3).replace(/0+$/, "").replace(/\.$/, "")
  if (value >= 0.01) return value.toFixed(4).replace(/0+$/, "").replace(/\.$/, "")
  return value.toFixed(5).replace(/0+$/, "").replace(/\.$/, "")
}

export function fmtCompactPrice(value: number, currency: "USD" | "CNY" | "NONE" = "USD"): string {
  if (!Number.isFinite(value) || value <= 0) return "—"
  const sym = currency === "CNY" ? "¥" : currency === "USD" ? "$" : ""
  return `${sym}${fmtCompactNum(value)}`
}

export function fmtTokenPair(
  inputPer1M: number,
  outputPer1M: number,
  opts?: { isCN?: boolean; cnMode?: string },
): string {
  if (inputPer1M <= 0 && outputPer1M <= 0) return "—"
  // 国模 1:1 平台直标不强制写 $，避免误解为美金；若为美元汇率折算则显式标 $
  const currency: "USD" | "NONE" = opts?.isCN && opts?.cnMode !== "fx_usd" ? "NONE" : "USD"
  return `入 ${fmtCompactPrice(inputPer1M, currency)} / 出 ${fmtCompactPrice(outputPer1M, currency)}`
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

export interface FormattedStandardPrice {
  primary: string
  secondary?: string
  extraLines?: string[]
  isDefaultOfficial: boolean
  isPeakValley?: boolean
  peakValleyLabel?: string
  isMismatch: boolean
  mismatchLabel?: string
  cnTag?: string
  hasPrice: boolean
}

export function inferOfferUnitSuffix(row: EnrichedUpstreamModelOffer): string {
  const meta = parseJSON<PricingMeta>(row.PricingJSON) ?? {}
  const rawUnit = (meta.unit || "").toLowerCase()
  if (rawUnit === "second" || (row.BillingMode || "").toLowerCase() === "per_second" || row.BillingKind === "per_second") {
    return "秒"
  }
  if (rawUnit === "image") return "张"
  if (rawUnit === "count") return "条"
  return "次"
}

function formatFixedUnitPrice(row: EnrichedUpstreamModelOffer): FormattedStandardPrice {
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
  const primary = `${fmtCompactPrice(row.ModelPrice, currency)} / ${unit}`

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
        ? `渠道 ${(row.channel_discount_rate * 10).toFixed(1)} 折实付 ${fmtCompactPrice(row.effective_unit_price, currency)}`
        : "上游直标单价",
    extraLines: extraLines.length ? extraLines : undefined,
    isDefaultOfficial: false,
    isMismatch: false,
    hasPrice: true,
  }
}

function formatDoubaoVideo(row: EnrichedUpstreamModelOffer, raw: RawPricing): FormattedStandardPrice | null {
  const rows = raw.doubao_video_output_pricing
  if (!rows?.length || row.ModelRatio <= 0) return null
  const baseOfficial = row.ModelRatio * 2
  const secondLines: string[] = []
  for (const res of ["480p", "720p", "1080p", "4k"]) {
    const item = rows.find((e) => (e.resolution || "").toLowerCase() === res)
    if (!item) continue
    const ratio = Number(item.without_video_ratio ?? 1)
    if (!Number.isFinite(ratio) || ratio <= 0) continue
    const perM = baseOfficial * ratio
    const hit = VIDEO_TOKENS_PER_SECOND.find((v) => v.match.test(res))
    if (hit) {
      const perSec = (perM / 1_000_000) * hit.tokens
      secondLines.push(`${res.replace("p", "P")} ${fmtCompactPrice(perSec, "CNY")}/秒`)
    }
  }
  if (!secondLines.length) return null
  return {
    primary: secondLines[0],
    secondary: secondLines.length > 1 ? secondLines.slice(1).join(" · ") : `模型倍率 ${fmtRatio(row.ModelRatio)}`,
    isDefaultOfficial: false,
    isMismatch: false,
    hasPrice: true,
  }
}

function formatSimpleExpr(row: EnrichedUpstreamModelOffer, raw: RawPricing): FormattedStandardPrice | null {
  if (!row.BillingExpr) return null
  const schema = raw.billing_usage_schema ?? {}
  const pattern = /u\("([^"]+)"\)\s*\*\s*([0-9.]+)/g
  let match: RegExpExecArray | null
  while ((match = pattern.exec(row.BillingExpr)) !== null) {
    const key = match[1]
    const coeff = Number(match[2])
    if (!Number.isFinite(coeff) || coeff <= 0) continue
    if (!schema[key] && key !== "video_seconds" && key !== "video_count" && key !== "image_count") continue
    const direct = coeff * CNY_PER_USD
    const unit = schema[key]?.unitLabel?.zh || (key.includes("second") ? "秒" : key.includes("image") ? "张" : "次")
    return {
      primary: `${fmtCompactPrice(direct, "CNY")} / ${unit}`,
      secondary: row.BillingExpr,
      isDefaultOfficial: false,
      isMismatch: false,
      hasPrice: true,
    }
  }
  return null
}

/**
 * 格式化上游标准价（不把分组倍率乘进去）：
 * - 未单标价格 -> 展示「默认官价」；
 * - 与基准官价不一致 -> 标红并给出偏差系数与基准价对照；
 * - 国模清晰标识 1:1 直标或美元汇率折算。
 */
export function formatStandardOfferPrice(row: EnrichedUpstreamModelOffer): FormattedStandardPrice {
  const mismatch = isPriceMismatchStatus(row.price_vs_official_status)
  const cnTag = row.is_cn_model
    ? row.cn_conversion_mode === "fx_usd"
      ? "汇率折美元"
      : row.cn_conversion_mode === "custom"
        ? "国模自定义"
        : "国模 1:1"
    : undefined

  // 1. 上游未单独标模型单价 -> 默认官价
  if (row.is_default_official) {
    const hasRef = row.reference_input_per_1m > 0 || row.reference_output_per_1m > 0
    const refLabel = hasRef
      ? `默认按基准 ${fmtTokenPair(row.reference_input_per_1m, row.reference_output_per_1m, {
          isCN: row.is_cn_model,
          cnMode: row.cn_conversion_mode,
        })} 计`
      : "上游未单标，默认走官价"
    return {
      primary: "默认官价",
      secondary: refLabel,
      isDefaultOfficial: true,
      isMismatch: false,
      cnTag,
      hasPrice: hasRef,
    }
  }

  // 2. 固定单价（第三方媒体 / NewAPI 按次）
  if (row.ModelPrice > 0) {
    const formatted = formatFixedUnitPrice(row)
    return {
      ...formatted,
      isMismatch: mismatch,
      mismatchLabel: mismatch ? row.price_vs_official_note || "与官价不一致" : undefined,
      cnTag,
    }
  }
  if (row.PerRequestPrice > 0) {
    return {
      primary: `${fmtCompactPrice(row.PerRequestPrice, "USD")} / 次`,
      secondary: row.price_vs_official_note || "上游标准按次价",
      isDefaultOfficial: false,
      isMismatch: mismatch,
      mismatchLabel: mismatch ? row.price_vs_official_note || "与官价不一致" : undefined,
      cnTag,
      hasPrice: true,
    }
  }

  // 3. Token 标准价（Sub2API input/output 或 NewAPI model_ratio 换算）
  const stdIn = row.standard_input_per_1m > 0 ? row.standard_input_per_1m : row.InputPrice * 1_000_000
  const stdOut = row.standard_output_per_1m > 0 ? row.standard_output_per_1m : row.OutputPrice * 1_000_000
  if (stdIn > 0 || stdOut > 0) {
    const isPeakValley = row.price_vs_official_status === "peak_valley"
    const primary = fmtTokenPair(stdIn, stdOut, { isCN: row.is_cn_model, cnMode: row.cn_conversion_mode })
    const refLabelSource = row.reference_source ? REFERENCE_SOURCE_LABELS[row.reference_source] ?? "基准官价" : "基准官价"
    const hasRef = row.reference_input_per_1m > 0 || row.reference_output_per_1m > 0
    // 若国模主站基准本身按汇率折美元（ref <= $2/$8 且上游是 1:1 人民币），按 fx_usd 显示基准带 $；否则默认按国模 1:1 展示
    const refCNMode =
      row.is_cn_model &&
      row.cn_conversion_mode === "cny_1to1" &&
      row.standard_price_multiplier >= 4.5
        ? "fx_usd"
        : "cny_1to1"
    const refPair = hasRef
      ? fmtTokenPair(row.reference_input_per_1m, row.reference_output_per_1m, {
          isCN: row.is_cn_model,
          cnMode: refCNMode,
        })
      : ""
    let secondary = "每百万 Token 标准价"
    if (mismatch && hasRef) {
      secondary = `${refLabelSource}：${refPair}`
    } else if (row.price_vs_official_note) {
      secondary = row.price_vs_official_note
    }
    return {
      primary,
      secondary,
      isDefaultOfficial: false,
      isPeakValley,
      peakValleyLabel: isPeakValley ? "峰谷官价" : undefined,
      isMismatch: mismatch,
      mismatchLabel: mismatch ? row.price_vs_official_note || "与官价不一致" : undefined,
      cnTag,
      hasPrice: true,
    }
  }

  const raw = parseJSON<RawPricing>(row.RawJSON) ?? {}
  const doubao = formatDoubaoVideo(row, raw)
  if (doubao) return doubao
  const expr = formatSimpleExpr(row, raw)
  if (expr) return expr

  if (row.BillingExpr) {
    return {
      primary: "表达式计费",
      secondary: row.BillingExpr,
      isDefaultOfficial: false,
      isMismatch: false,
      hasPrice: false,
    }
  }

  return {
    primary: "默认官价",
    secondary: "上游未单标，默认走官价",
    isDefaultOfficial: true,
    isMismatch: false,
    cnTag,
    hasPrice: false,
  }
}

export function formatReferenceSummary(
  in1M: number,
  out1M: number,
  opts?: { isCN?: boolean; cnMode?: string; source?: string },
): { primary: string; secondary?: string; hasRef: boolean } {
  if (in1M <= 0 && out1M <= 0) {
    return { primary: "按上游各自计价", secondary: "暂无统一 Token 官价", hasRef: false }
  }
  const primary = fmtTokenPair(in1M, out1M, { isCN: opts?.isCN, cnMode: opts?.cnMode })
  const sourceText = opts?.source ? REFERENCE_SOURCE_LABELS[opts.source] ?? "官方基准" : "官方基准"
  const secondary = opts?.isCN ? `${sourceText} · 国模 1:1（每百万）` : `${sourceText}（每百万）`
  return { primary, secondary, hasRef: true }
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
