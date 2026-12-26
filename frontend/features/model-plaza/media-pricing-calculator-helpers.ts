import { DEFAULT_OFFICIAL_USD_CNY_RATE } from "@/lib/format"
import {
  profilesByMediaType,
  type MediaType,
  type ModelProfile,
} from "@/features/model-plaza/media-pricing/catalog"
import {
  dimensionsForResolution,
  formatMoney,
  type AspectRatioKey,
} from "@/features/model-plaza/media-pricing/engine"
import type { ModelNameMatch } from "@/features/model-plaza/media-pricing/resolver"

export type MediaPricingSource = {
  id?: number | string
  channelId?: number
  channelName?: string
  groupName?: string
  modelName?: string
  description?: string
  modelRatio?: number
  pricingJson?: string
  rawJson?: string
  category?: string
}

export type CalculatorDialogProps = {
  open: boolean
  onOpenChange: (open: boolean) => void
  source?: MediaPricingSource | null
  initialChannelId?: string
  initialGroup?: string
  initialKeyword?: string
}

export type ApiCatalogRow = {
  ID: number
  ChannelID: number
  ChannelName?: string
  GroupName?: string
  ModelName?: string
  ModelRatio?: number
  PricingJSON?: string
  RawJSON?: string
}

export type LinkedRow = {
  id: number | string
  channelId?: number
  channelName: string
  groupName: string
  modelName: string
  modelRatio: number
  pricingJson: string
  rawJson: string
}

export type FormState = {
  aspect: AspectRatioKey
  discount: string
  exchangeRate: string
  priceOverride: string
  resolution: string
  width: string
  height: string
  fps: string
  outputSeconds: string
  inputSeconds: string
  withVideo: boolean
  withAudio: boolean
  tierId: string
  imageCount: string
  inputImageCount: string
  megapixels: string
  inputTokens: string
  outputTokensPerImage: string
  textChars: string
  charsPerMinute: string
  minutes: string
  tracks: string
  generationCount: string
  modeId: string
}

export type QuickTable = {
  columns: string[]
  rows: { key: string; cells: string[]; selected?: boolean }[]
  hint: string
}

export const ALL_MEDIA_TYPES: MediaType[] = ["video", "image", "audio"]

export function num(value: string): number {
  const parsed = Number(value)
  return Number.isFinite(parsed) ? parsed : 0
}

export function compactNumber(value: number, digits = 2): string {
  if (!Number.isFinite(value)) return ""
  return Number(value.toFixed(digits)).toString()
}

export function money(value: number, currency: "CNY" | "USD"): string {
  return formatMoney(value, currency, Math.abs(value) >= 10 ? 2 : 4)
}

function parseJson<T>(value?: string): T | null {
  if (!value) return null
  try {
    return JSON.parse(value) as T
  } catch {
    return null
  }
}

export function mediaTypeOfCategory(category?: string): MediaType {
  const normalized = (category || "").toLowerCase()
  if (normalized === "image") return "image"
  if (normalized === "audio") return "audio"
  return "video"
}

export function linkedRowOf(raw: ApiCatalogRow): LinkedRow {
  return {
    id: raw.ID,
    channelId: raw.ChannelID,
    channelName: raw.ChannelName || `渠道 #${raw.ChannelID}`,
    groupName: raw.GroupName || "",
    modelName: raw.ModelName || "",
    modelRatio: Number(raw.ModelRatio) || 0,
    pricingJson: raw.PricingJSON || "",
    rawJson: raw.RawJSON || "",
  }
}

export function linkedRowOfSource(source: MediaPricingSource): LinkedRow {
  return {
    id:
      source.id ??
      `${source.channelName || ""}|${source.groupName || ""}|${source.modelName || ""}`,
    channelId: source.channelId,
    channelName: source.channelName || "当前渠道",
    groupName: source.groupName || "",
    modelName: source.modelName || "",
    modelRatio: Number(source.modelRatio) || 0,
    pricingJson: source.pricingJson || "",
    rawJson: source.rawJson || "",
  }
}

export function channelKeyOf(row: Pick<LinkedRow, "channelId" | "channelName">): string {
  return row.channelId ? String(row.channelId) : `name:${row.channelName}`
}

export function modelKeyOf(row: LinkedRow): string {
  return String(row.id)
}

export function uniqueSorted(values: string[]): string[] {
  return Array.from(new Set(values.filter(Boolean))).sort((a, b) => a.localeCompare(b, "zh-CN"))
}

export function preferredGroup(groups: string[]): string {
  if (!groups.length) return ""
  const favorite = groups.find((name) => name.includes("3.5折") && !name.includes("无480p"))
  return favorite || groups.find((name) => name.includes("3.5折")) || groups[0]
}

export function preferredModel(rows: LinkedRow[], keyword?: string): LinkedRow | null {
  if (!rows.length) return null
  let pool = rows
  const needle = (keyword || "").trim().toLowerCase()
  if (needle) {
    const matched = pool.filter((row) => row.modelName.toLowerCase().includes(needle))
    if (matched.length) pool = matched
  }
  const sorted = [...pool].sort((a, b) => a.modelName.localeCompare(b.modelName, "zh-CN"))
  return (
    sorted.find((row) => /seedance-2-6(?!-flash)/i.test(row.modelName)) ||
    sorted.find((row) => /seedance-2-5(?!-flash)/i.test(row.modelName)) ||
    sorted.find((row) => /seedance/i.test(row.modelName)) ||
    sorted[0]
  )
}

export function pickInitialRow(
  rows: LinkedRow[],
  ctx: { initialChannelId?: string; initialGroup?: string; initialKeyword?: string },
): LinkedRow | null {
  if (!rows.length) return null
  let pool = rows

  const channelId = (ctx.initialChannelId || "").trim()
  if (channelId) {
    const matched = pool.filter((row) => String(row.channelId ?? "") === channelId)
    if (matched.length) pool = matched
  }

  if (pool.some((row) => channelKeyOf(row) !== channelKeyOf(pool[0]))) {
    const newToken = pool.filter((row) => row.channelName.toLowerCase() === "newtoken")
    const targetKey = newToken.length ? channelKeyOf(newToken[0]) : channelKeyOf(pool[0])
    pool = pool.filter((row) => channelKeyOf(row) === targetKey)
  }

  const group = (ctx.initialGroup || "").trim()
  if (group) {
    const matched = pool.filter((row) => row.groupName === group)
    if (matched.length) pool = matched
  }

  if (pool.some((row) => row.groupName !== pool[0].groupName)) {
    const targetGroup = preferredGroup(uniqueSorted(pool.map((row) => row.groupName)))
    pool = pool.filter((row) => row.groupName === targetGroup)
  }

  return preferredModel(pool, ctx.initialKeyword)
}

export function discountFromRow(row: LinkedRow | null): string | null {
  if (!row) return null
  const meta = parseJson<{ group_ratio?: number }>(row.pricingJson)
  const ratio = Number(meta?.group_ratio)
  if (Number.isFinite(ratio) && ratio > 0) return compactNumber(ratio * 10, 3)
  return null
}

export function buildForm(
  profile: ModelProfile | undefined,
  prev?: Partial<
    Pick<
      FormState,
      "discount" | "exchangeRate" | "aspect" | "fps" | "outputSeconds" | "inputSeconds"
    >
  >,
): FormState {
  const aspect = prev?.aspect ?? "16:9"
  const base: FormState = {
    aspect,
    discount: prev?.discount ?? "10",
    exchangeRate: prev?.exchangeRate ?? String(DEFAULT_OFFICIAL_USD_CNY_RATE),
    priceOverride: "",
    resolution: "",
    width: "1280",
    height: "720",
    fps: prev?.fps ?? "24",
    outputSeconds: prev?.outputSeconds ?? "5",
    inputSeconds: prev?.inputSeconds ?? "5",
    withVideo: false,
    withAudio: true,
    tierId: "",
    imageCount: "1",
    inputImageCount: "0",
    megapixels: "1",
    inputTokens: "1000",
    outputTokensPerImage: "1000",
    textChars: "10000",
    charsPerMinute: "280",
    minutes: "1",
    tracks: "1",
    generationCount: "1",
    modeId: "",
  }
  if (!profile) return base

  switch (profile.pricingKind) {
    case "seedance_token":
    case "token_video_per_second":
    case "per_second": {
      const resolution = profile.resolutions[0]?.key ?? "720p"
      const dims = dimensionsForResolution(resolution, aspect)
      return {
        ...base,
        resolution,
        width: String(dims.width),
        height: String(dims.height),
      }
    }
    case "per_image":
      return { ...base, tierId: profile.tiers[0]?.id ?? "" }
    case "per_megapixel":
      return { ...base, megapixels: String(profile.minMegapixels ?? 1) }
    case "token_image":
      return {
        ...base,
        inputTokens: String(profile.defaultInputTokens),
        outputTokensPerImage: String(profile.defaultOutputTokensPerImage),
      }
    case "per_char":
      return { ...base, charsPerMinute: String(profile.defaultCharsPerMinute) }
    case "token_tts":
      return { ...base, charsPerMinute: String(profile.defaultCharsPerMinute) }
    case "per_minute":
      return {
        ...base,
        modeId: profile.defaultModeId ?? profile.modes?.[0]?.id ?? "",
        tracks: String(profile.defaultTracks ?? 1),
      }
    case "per_generation":
    default:
      return base
  }
}

export function sourceHost(url: string): string {
  try {
    return new URL(url).hostname
  } catch {
    return "价格来源"
  }
}

export function confidenceTone(
  confidence: ModelNameMatch["confidence"] | undefined,
): "accent" | "success" | "warning" | "danger" {
  switch (confidence) {
    case "manual":
      return "accent"
    case "high":
      return "success"
    case "medium":
    case "low":
      return "warning"
    default:
      return "danger"
  }
}

let cachedProfilesForPicker: Record<MediaType, ModelProfile[]> | null = null
export function allProfilesByMedia(): Record<MediaType, ModelProfile[]> {
  if (!cachedProfilesForPicker) {
    cachedProfilesForPicker = {
      video: profilesByMediaType("video"),
      image: profilesByMediaType("image"),
      audio: profilesByMediaType("audio"),
    }
  }
  return cachedProfilesForPicker
}

