/**
 * 各种小格式化工具：相对时间、金额、倍率箭头等。
 */

const ZH_CN_DATE_FORMATTER = new Intl.DateTimeFormat("zh-CN")
const ZH_CN_SHORT_TIME_FORMATTER = new Intl.DateTimeFormat("zh-CN", { hour: "2-digit", minute: "2-digit" })
const ZH_CN_DATE_TIME_FORMATTER = new Intl.DateTimeFormat("zh-CN", {
  month: "2-digit",
  day: "2-digit",
  hour: "2-digit",
  minute: "2-digit",
})
const EN_US_NUMBER_FORMATTERS = new Map<string, Intl.NumberFormat>()

function getEnUsNumberFormatter(minimumFractionDigits: number, maximumFractionDigits: number): Intl.NumberFormat {
  const key = `${minimumFractionDigits}:${maximumFractionDigits}`
  let formatter = EN_US_NUMBER_FORMATTERS.get(key)
  if (!formatter) {
    formatter = new Intl.NumberFormat("en-US", {
      minimumFractionDigits,
      maximumFractionDigits,
    })
    EN_US_NUMBER_FORMATTERS.set(key, formatter)
  }
  return formatter
}

const RELATIVE_THRESHOLDS: Array<{ limit: number; unit: string; divisor: number }> = [
  { limit: 60, unit: "秒前", divisor: 1 },
  { limit: 60 * 60, unit: "分钟前", divisor: 60 },
  { limit: 24 * 60 * 60, unit: "小时前", divisor: 60 * 60 },
  { limit: 30 * 24 * 60 * 60, unit: "天前", divisor: 24 * 60 * 60 },
]

/** 把 ISO 时间转成"X 分钟前"等相对描述。 */
export function relativeTime(iso?: string | null, now: Date = new Date()): string {
  if (!iso) return "—"
  const t = new Date(iso).getTime()
  if (!Number.isFinite(t)) return "—"
  const diff = Math.max(0, Math.floor((now.getTime() - t) / 1000))
  if (diff < 5) return "刚刚"
  for (const r of RELATIVE_THRESHOLDS) {
    if (diff < r.limit) {
      return `${Math.floor(diff / r.divisor)} ${r.unit}`
    }
  }
  return ZH_CN_DATE_FORMATTER.format(new Date(iso))
}

/** 把 ISO 时间转成简短的"HH:MM"。 */
export function shortTime(iso?: string | null): string {
  if (!iso) return "—"
  const d = new Date(iso)
  if (Number.isNaN(d.getTime())) return "—"
  return ZH_CN_SHORT_TIME_FORMATTER.format(d)
}

export function dateTime(iso?: string | null): string {
  if (!iso) return "—"
  const d = new Date(iso)
  if (Number.isNaN(d.getTime())) return "—"
  return ZH_CN_DATE_TIME_FORMATTER.format(d)
}

/** 货币格式：常规展示 2 位小数（极小额保留至多 4 位）；precise 模式保留 4 位小数（极小额至多 6 位），避免 9 位浮点尾数泄漏。 */
export function money(value: number | null | undefined, opts?: { precise?: boolean }) {
  if (value == null || !Number.isFinite(value)) return "—"
  const normalized = Object.is(value, -0) || Math.abs(value) < 1e-9 ? 0 : value
  const sign = normalized < 0 ? "-" : ""
  const abs = Math.abs(normalized)
  if (opts?.precise) {
    return `${sign}$${getEnUsNumberFormatter(4, abs > 0 && abs < 0.001 ? 6 : 4).format(abs)}`
  }
  const maxDigits = abs > 0 && abs < 0.01 ? 4 : 2
  return `${sign}$${getEnUsNumberFormatter(2, maxDigits).format(abs)}`
}

/** 人民币货币格式：¥X.XX（高精度用于单百万 Token 单价）。 */
export function cnyMoney(value: number | null | undefined, opts?: { precise?: boolean; digits?: number }) {
  if (value == null || !Number.isFinite(value)) return "—"
  const normalized = Object.is(value, -0) || Math.abs(value) < 1e-9 ? 0 : value
  const sign = normalized < 0 ? "-" : ""
  const abs = Math.abs(normalized)
  const minDigits = opts?.digits ?? (opts?.precise ? 3 : 2)
  const maxDigits = opts?.digits ?? (opts?.precise ? 4 : 2)
  return `${sign}¥${getEnUsNumberFormatter(minDigits, maxDigits).format(abs)}`
}

/** 将相对于官方原价的比例格式化为中转站习惯的折数（如 0.138 -> 1.38 折）。 */
export function officialDiscountLabel(ratio: number | null | undefined) {
  if (ratio == null || !Number.isFinite(ratio) || ratio <= 0) return "—"
  const zhe = ratio * 10
  if (zhe < 10) {
    return `${zhe >= 1 ? zhe.toFixed(2) : zhe.toFixed(2)} 折`
  }
  return `原价 ×${ratio.toFixed(2)}`
}

export function decimal(value: number | null | undefined, digits = 2) {
  if (value == null || !Number.isFinite(value)) return "—"
  return getEnUsNumberFormatter(0, digits).format(value)
}

export function formatRatio(value: number | null | undefined) {
  if (value == null || !Number.isFinite(value)) return "—"
  return getEnUsNumberFormatter(2, 6).format(value)
}

const COMPACT_NUMBER_FORMATTER = new Intl.NumberFormat("zh-CN", {
  notation: "compact",
  maximumFractionDigits: 1,
})

export function formatCompactNumber(value?: number | null) {
  if (value == null || !Number.isFinite(value)) return "0"
  return COMPACT_NUMBER_FORMATTER.format(value)
}

export function formatMs(value?: number | null) {
  if (value == null || !Number.isFinite(value)) return "-"
  return `${Math.round(value)}ms`
}

/** 计算变化方向 / 百分比文案，比如 "+25.0%"。 */
export function ratioDelta(from: number | null | undefined, to: number) {
  if (from == null || from === 0) {
    return { direction: "up" as const, pct: "新增" }
  }
  const pct = ((to - from) / Math.abs(from)) * 100
  const direction = pct >= 0 ? ("up" as const) : ("down" as const)
  return { direction, pct: `${pct >= 0 ? "+" : ""}${pct.toFixed(1)}%` }
}

/** 默认 USD → CNY 参考汇率（与后端 config.OfficialUSDCNYRateDefault 对齐）。 */
export const DEFAULT_OFFICIAL_USD_CNY_RATE = 7.25

/** 判断渠道类型是否支持上游 API 密钥管理与分发。 */
export function channelSupportsKeyManagement(type: string | null | undefined): boolean {
  return type === "newapi" || type === "sub2api" || type === "third_party_relay"
}

/** 把 ChannelType "newapi"/"sub2api"/"third_party_media"/"ollama"/"api_compat"/"third_party_relay" 转成显示名。 */
export function channelTypeLabel(t: string) {
  switch (t) {
    case "newapi":
      return "NewAPI"
    case "sub2api":
      return "Sub2API"
    case "third_party_media":
      return "第三方媒体"
    case "ollama":
      return "Ollama Cloud"
    case "api_compat":
      return "通用协议"
    case "third_party_relay":
      return "第三方中转"
    default:
      return t
  }
}

function normalizeChannelToken(value: string): string {
  return value.toLowerCase().replace(/[\s\-_·./()（）【】[\]]+/g, "")
}

/** 判断渠道名称是否已包含渠道类型标识（如「哈吉米 Sub2API」已含 Sub2API），避免重复拼接后缀。 */
export function channelNameContainsType(name: string | null | undefined, type: string | null | undefined): boolean {
  if (!name || !type) return false
  const normName = normalizeChannelToken(name)
  if (!normName) return false
  const normType = normalizeChannelToken(type)
  const normLabel = normalizeChannelToken(channelTypeLabel(type))
  return Boolean((normType && normName.includes(normType)) || (normLabel && normName.includes(normLabel)))
}

/** 格式化「渠道名 · 类型」显示文案；若渠道名已自带类型关键词则不再重复拼接。 */
export function formatChannelDisplayName(
  name: string | null | undefined,
  type: string | null | undefined,
  fallback = "—",
): string {
  const trimmed = name?.trim() ?? ""
  const label = type ? channelTypeLabel(type) : ""
  if (!trimmed) {
    return label ? `${fallback} · ${label}` : fallback
  }
  if (!label || channelNameContainsType(trimmed, type)) {
    return trimmed
  }
  return `${trimmed} · ${label}`
}
