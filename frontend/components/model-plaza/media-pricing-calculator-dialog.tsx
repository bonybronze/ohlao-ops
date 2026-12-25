import { useEffect, useMemo, useState } from "react"
import { Calculator, Copy, ExternalLink, Link2, RotateCcw, ShieldQuestion } from "lucide-react"
import { toast } from "sonner"

import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog"
import { Input } from "@/components/ui/input"
import { apiFetch } from "@/lib/api"
import { copyText } from "@/lib/clipboard"
import { DEFAULT_OFFICIAL_USD_CNY_RATE } from "@/lib/format"
import { cn } from "@/lib/utils"
import {
  MEDIA_TYPE_LABELS,
  MODEL_PROFILES,
  PRICING_KIND_LABELS,
  PROFILES_BY_ID,
  familyOptions,
  modelOptions,
  profilesByMediaType,
  vendorOptions,
  type MediaType,
  type ModelProfile,
} from "@/lib/media-pricing/catalog"
import {
  ASPECT_RATIOS,
  computeQuote,
  dimensionsForResolution,
  formatCount,
  formatMoney,
  formatTokens,
  type AspectRatioKey,
  type QuoteInputs,
  type QuoteResult,
} from "@/lib/media-pricing/engine"
import {
  CONFIDENCE_LABELS,
  aliasKeyOf,
  loadAliasMap,
  removeAliasMapping,
  resolveModelName,
  saveAliasMapping,
  type ModelAliasMap,
  type ModelNameMatch,
} from "@/lib/media-pricing/resolver"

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

type CalculatorDialogProps = {
  open: boolean
  onOpenChange: (open: boolean) => void
  source?: MediaPricingSource | null
  initialChannelId?: string
  initialGroup?: string
  initialKeyword?: string
}

type ApiCatalogRow = {
  ID: number
  ChannelID: number
  ChannelName?: string
  GroupName?: string
  ModelName?: string
  ModelRatio?: number
  PricingJSON?: string
  RawJSON?: string
}

type LinkedRow = {
  id: number | string
  channelId?: number
  channelName: string
  groupName: string
  modelName: string
  modelRatio: number
  pricingJson: string
  rawJson: string
}

type FormState = {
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

type QuickTable = {
  columns: string[]
  rows: { key: string; cells: string[]; selected?: boolean }[]
  hint: string
}

const ALL_MEDIA_TYPES: MediaType[] = ["video", "image", "audio"]

function num(value: string): number {
  const parsed = Number(value)
  return Number.isFinite(parsed) ? parsed : 0
}

function compactNumber(value: number, digits = 2): string {
  if (!Number.isFinite(value)) return ""
  return Number(value.toFixed(digits)).toString()
}

function money(value: number, currency: "CNY" | "USD"): string {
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

function mediaTypeOfCategory(category?: string): MediaType {
  const normalized = (category || "").toLowerCase()
  if (normalized === "image") return "image"
  if (normalized === "audio") return "audio"
  return "video"
}

function linkedRowOf(raw: ApiCatalogRow): LinkedRow {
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

function linkedRowOfSource(source: MediaPricingSource): LinkedRow {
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

function channelKeyOf(row: Pick<LinkedRow, "channelId" | "channelName">): string {
  return row.channelId ? String(row.channelId) : `name:${row.channelName}`
}

function modelKeyOf(row: LinkedRow): string {
  return String(row.id)
}

function uniqueSorted(values: string[]): string[] {
  return Array.from(new Set(values.filter(Boolean))).sort((a, b) => a.localeCompare(b, "zh-CN"))
}

function preferredGroup(groups: string[]): string {
  if (!groups.length) return ""
  const favorite = groups.find((name) => name.includes("3.5折") && !name.includes("无480p"))
  return favorite || groups.find((name) => name.includes("3.5折")) || groups[0]
}

function preferredModel(rows: LinkedRow[], keyword?: string): LinkedRow | null {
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

function pickInitialRow(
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

function discountFromRow(row: LinkedRow | null): string | null {
  if (!row) return null
  const meta = parseJson<{ group_ratio?: number }>(row.pricingJson)
  const ratio = Number(meta?.group_ratio)
  if (Number.isFinite(ratio) && ratio > 0) return compactNumber(ratio * 10, 3)
  return null
}

function buildForm(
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

function sourceHost(url: string): string {
  try {
    return new URL(url).hostname
  } catch {
    return "价格来源"
  }
}

function confidenceClass(confidence: ModelNameMatch["confidence"] | undefined): string {
  switch (confidence) {
    case "manual":
      return "border-brand/30 bg-brand/10 text-brand"
    case "high":
      return "border-success/30 bg-success/10 text-success"
    case "medium":
      return "border-warning/35 bg-warning/10 text-warning"
    case "low":
      return "border-warning/50 bg-warning/15 text-warning"
    default:
      return "border-danger/35 bg-danger/10 text-danger"
  }
}

let cachedProfilesForPicker: Record<MediaType, ModelProfile[]> | null = null
function allProfilesByMedia(): Record<MediaType, ModelProfile[]> {
  if (!cachedProfilesForPicker) {
    cachedProfilesForPicker = {
      video: profilesByMediaType("video"),
      image: profilesByMediaType("image"),
      audio: profilesByMediaType("audio"),
    }
  }
  return cachedProfilesForPicker
}

export function MediaPricingCalculatorDialog({
  open,
  onOpenChange,
  source,
  initialChannelId,
  initialGroup,
  initialKeyword,
}: CalculatorDialogProps) {
  const sourceMedia = source ? mediaTypeOfCategory(source.category) : undefined
  const [mode, setMode] = useState<"linked" | "preset">("linked")
  const [activeMedia, setActiveMedia] = useState<MediaType>(sourceMedia ?? "video")
  const [catalog, setCatalog] = useState<LinkedRow[]>([])
  const [catalogLoading, setCatalogLoading] = useState(false)
  const [catalogError, setCatalogError] = useState<string | null>(null)
  const [selectedChannel, setSelectedChannel] = useState("")
  const [selectedGroup, setSelectedGroup] = useState("")
  const [selectedModel, setSelectedModel] = useState("")

  const [rawNameDraft, setRawNameDraft] = useState("")
  const [manualProfileId, setManualProfileId] = useState<string | null>(null)
  const [presetProfileId, setPresetProfileId] = useState<string>(() => profilesByMediaType("video")[0]?.id ?? "")
  const [aliasMap, setAliasMap] = useState<ModelAliasMap>(() => loadAliasMap())
  const [rememberMapping, setRememberMapping] = useState(true)
  const [correctorOpen, setCorrectorOpen] = useState(false)
  const [pickerVendor, setPickerVendor] = useState("")
  const [pickerFamily, setPickerFamily] = useState("")

  const [form, setForm] = useState<FormState>(() => buildForm(profilesByMediaType("video")[0]))

  // 打开弹窗：重置到关联模式，并带入外部表格行
  useEffect(() => {
    if (!open) return
    const media = source ? mediaTypeOfCategory(source.category) : "video"
    setMode("linked")
    setActiveMedia(media)
    setCatalogError(null)
    setAliasMap(loadAliasMap())
    setManualProfileId(null)
    setCorrectorOpen(false)
    setRememberMapping(true)
    setPresetProfileId(profilesByMediaType(media)[0]?.id ?? "")
    if (source) {
      const row = linkedRowOfSource(source)
      setSelectedChannel(channelKeyOf(row))
      setSelectedGroup(row.groupName)
      setSelectedModel(modelKeyOf(row))
      setRawNameDraft(row.modelName)
    } else {
      setSelectedChannel("")
      setSelectedGroup("")
      setSelectedModel("")
      setRawNameDraft("")
    }
  }, [open, source])

  // 加载当前媒体类型的上游模型
  useEffect(() => {
    if (!open || mode !== "linked") return
    let cancelled = false
    setCatalog([])
    setCatalogError(null)
    setCatalogLoading(true)
    apiFetch<{ items: ApiCatalogRow[]; total: number }>(
      `/ohlao/upstream-models?category=${activeMedia}&limit=2000`,
    )
      .then((res) => {
        if (cancelled) return
        const rows = (res.items ?? []).map(linkedRowOf)
        let merged = rows
        if (source && mediaTypeOfCategory(source.category) === activeMedia) {
          const extra = linkedRowOfSource(source)
          if (!rows.some((row) => modelKeyOf(row) === modelKeyOf(extra))) {
            merged = [extra, ...rows]
          }
        }
        setCatalog(merged)
      })
      .catch((err) => {
        if (cancelled) return
        setCatalog([])
        setCatalogError(err instanceof Error ? err.message : "加载渠道模型失败")
      })
      .finally(() => {
        if (!cancelled) setCatalogLoading(false)
      })
    return () => {
      cancelled = true
    }
  }, [open, mode, activeMedia, source])

  const linkedRows = useMemo(() => {
    if (mode !== "linked") return []
    if (!source || mediaTypeOfCategory(source.category) !== activeMedia) return catalog
    const extra = linkedRowOfSource(source)
    return catalog.some((row) => modelKeyOf(row) === modelKeyOf(extra))
      ? catalog
      : [extra, ...catalog]
  }, [catalog, mode, source, activeMedia])

  const selectedRow = useMemo(
    () => linkedRows.find((row) => modelKeyOf(row) === selectedModel) ?? null,
    [linkedRows, selectedModel],
  )

  // 有列表但没有选中项时自动选一个
  useEffect(() => {
    if (!open || mode !== "linked" || !linkedRows.length) return
    if (selectedModel && linkedRows.some((row) => modelKeyOf(row) === selectedModel)) return
    const picked = pickInitialRow(linkedRows, { initialChannelId, initialGroup, initialKeyword })
    if (picked) {
      setSelectedChannel(channelKeyOf(picked))
      setSelectedGroup(picked.groupName)
      setSelectedModel(modelKeyOf(picked))
    }
  }, [
    open,
    mode,
    linkedRows,
    selectedModel,
    initialChannelId,
    initialGroup,
    initialKeyword,
  ])

  // 切换选中的渠道模型时，更新原始模型名并清掉之前的手工指定
  useEffect(() => {
    if (!open || mode !== "linked" || !selectedRow) return
    setRawNameDraft(selectedRow.modelName)
    setManualProfileId(null)
  }, [open, mode, selectedRow?.id, selectedRow?.modelName])

  // 关联模式：折扣取该行 pricing_json.group_ratio（0.35 → 3.5 折）
  useEffect(() => {
    if (!open || mode !== "linked" || !selectedRow) return
    const nextDiscount = discountFromRow(selectedRow)
    setForm((prev) => ({
      ...prev,
      discount: nextDiscount ?? prev.discount,
    }))
  }, [open, mode, selectedRow?.id, selectedRow?.pricingJson])

  const channelKey = mode === "linked" && selectedRow ? channelKeyOf(selectedRow) : undefined

  const match = useMemo<ModelNameMatch | null>(() => {
    if (!rawNameDraft.trim()) return null
    return resolveModelName(rawNameDraft, {
      mediaType: activeMedia,
      channelKey,
      manualProfileId: manualProfileId ?? undefined,
      aliasMap,
    })
  }, [rawNameDraft, activeMedia, channelKey, manualProfileId, aliasMap])

  const activeProfile = useMemo<ModelProfile | undefined>(() => {
    const manual = manualProfileId ? PROFILES_BY_ID.get(manualProfileId) : undefined
    if (manual && manual.mediaType === activeMedia) return manual
    const auto = match?.profileId ? PROFILES_BY_ID.get(match.profileId) : undefined
    if (auto && auto.mediaType === activeMedia) return auto
    if (mode === "preset") {
      const preset = PROFILES_BY_ID.get(presetProfileId)
      if (preset && preset.mediaType === activeMedia) return preset
      return profilesByMediaType(activeMedia)[0]
    }
    return undefined
  }, [manualProfileId, match, mode, presetProfileId, activeMedia])

  // 识别结果变化时自动展开纠正面板（中/低/未识别）
  useEffect(() => {
    if (!open) return
    if (match && (match.confidence === "none" || match.confidence === "low")) {
      setCorrectorOpen(true)
    } else if (match?.confidence === "medium") {
      setCorrectorOpen(true)
    } else if (!match) {
      setCorrectorOpen(false)
    }
  }, [open, match?.confidence, match?.rawName, activeMedia])

  // 切换到新的规范模型时重置该模型的输入项（保留折扣、汇率与通用视频显示偏好）
  useEffect(() => {
    if (!activeProfile) return
    setForm((prev) =>
      buildForm(activeProfile, {
        discount: prev.discount,
        exchangeRate: prev.exchangeRate,
        aspect: prev.aspect,
        fps: prev.fps,
        outputSeconds: prev.outputSeconds,
        inputSeconds: prev.inputSeconds,
      }),
    )
    setPickerVendor(activeProfile.vendor)
    setPickerFamily(activeProfile.family)
  }, [activeProfile?.id])

  const hasRememberedMapping = useMemo(() => {
    if (!rawNameDraft.trim()) return false
    return Boolean(
      aliasMap[aliasKeyOf(rawNameDraft, channelKey)] || aliasMap[aliasKeyOf(rawNameDraft)],
    )
  }, [aliasMap, rawNameDraft, channelKey])

  const canRememberMapping = rememberMapping && Boolean(rawNameDraft.trim())

  function applyManualProfile(profileId: string) {
    const profile = PROFILES_BY_ID.get(profileId)
    if (!profile) return
    setManualProfileId(profileId)
    setPresetProfileId(profileId)
    if (canRememberMapping) {
      const nextMap = saveAliasMapping(rawNameDraft, profileId, channelKey)
      setAliasMap(nextMap)
      toast.success(`已记住映射：${rawNameDraft.trim()} → ${profile.modelLabel}`)
    }
  }

  function resetAutoMatch() {
    setManualProfileId(null)
  }

  function forgetMapping() {
    if (!rawNameDraft.trim()) return
    let nextMap = removeAliasMapping(rawNameDraft, channelKey)
    if (channelKey) nextMap = removeAliasMapping(rawNameDraft)
    setAliasMap(nextMap)
    setManualProfileId(null)
    toast.success("已清除该模型名的人工映射")
  }

  function handleRawNameChange(value: string) {
    setRawNameDraft(value)
    setManualProfileId(null)
    if (mode === "preset" && value.trim()) setCorrectorOpen(true)
  }

  function switchMode(nextMode: "linked" | "preset") {
    if (nextMode === mode) return
    setMode(nextMode)
    setManualProfileId(null)
    if (nextMode === "preset") {
      setRawNameDraft("")
      const first = profilesByMediaType(activeMedia)[0]
      setPresetProfileId(first?.id ?? "")
      setPickerVendor(first?.vendor ?? "")
      setPickerFamily(first?.family ?? "")
      setForm((prev) => ({ ...prev, discount: "10", priceOverride: "" }))
      return
    }
    const current =
      selectedRow ||
      pickInitialRow(linkedRows, { initialChannelId, initialGroup, initialKeyword }) ||
      null
    if (current) {
      setSelectedChannel(channelKeyOf(current))
      setSelectedGroup(current.groupName)
      setSelectedModel(modelKeyOf(current))
      setRawNameDraft(current.modelName)
    }
    if (catalogError) setMode("preset")
  }

  function switchMedia(nextMedia: MediaType) {
    if (nextMedia === activeMedia) return
    setActiveMedia(nextMedia)
    setManualProfileId(null)
    setCorrectorOpen(false)
    setPickerVendor("")
    setPickerFamily("")
    const first = profilesByMediaType(nextMedia)[0]
    setPresetProfileId(first?.id ?? "")
    if (mode === "linked") {
      setSelectedModel("")
      setSelectedChannel("")
      setSelectedGroup("")
      setRawNameDraft("")
    } else {
      setRawNameDraft("")
    }
  }

  function handlePresetSelect(profileId: string) {
    const profile = PROFILES_BY_ID.get(profileId)
    if (!profile) return
    setPresetProfileId(profileId)
    setManualProfileId(null)
    setRawNameDraft("")
    setPickerVendor(profile.vendor)
    setPickerFamily(profile.family)
    setForm((prev) => ({ ...prev, priceOverride: "" }))
  }

  function selectChannel(nextChannel: string) {
    setSelectedChannel(nextChannel)
    const channelRows = linkedRows.filter((row) => channelKeyOf(row) === nextChannel)
    const nextGroups = uniqueSorted(channelRows.map((row) => row.groupName))
    const nextGroup =
      nextGroups.find((name) => name === initialGroup) || preferredGroup(nextGroups)
    setSelectedGroup(nextGroup)
    const groupRows = channelRows.filter((row) => row.groupName === nextGroup)
    const nextRow = preferredModel(groupRows, initialKeyword)
    setSelectedModel(nextRow ? modelKeyOf(nextRow) : "")
  }

  function selectGroup(nextGroup: string) {
    setSelectedGroup(nextGroup)
    const groupRows = linkedRows.filter(
      (row) =>
        channelKeyOf(row) === selectedChannel &&
        (!nextGroup || row.groupName === nextGroup),
    )
    const nextRow = preferredModel(groupRows, initialKeyword)
    setSelectedModel(nextRow ? modelKeyOf(nextRow) : "")
  }

  function selectModel(nextModel: string) {
    setSelectedModel(nextModel)
  }

  const channels = useMemo(() => {
    const map = new Map<string, { key: string; name: string; count: number }>()
    for (const row of linkedRows) {
      const key = channelKeyOf(row)
      const existing = map.get(key)
      if (existing) existing.count += 1
      else map.set(key, { key, name: row.channelName, count: 1 })
    }
    return Array.from(map.values())
  }, [linkedRows])

  const groups = useMemo(() => {
    const map = new Map<string, number>()
    for (const row of linkedRows) {
      if (channelKeyOf(row) !== selectedChannel) continue
      map.set(row.groupName, (map.get(row.groupName) ?? 0) + 1)
    }
    return Array.from(map.entries()).sort(([a], [b]) => a.localeCompare(b, "zh-CN"))
  }, [linkedRows, selectedChannel])

  const models = useMemo(
    () =>
      linkedRows
        .filter(
          (row) =>
            channelKeyOf(row) === selectedChannel && row.groupName === selectedGroup,
        )
        .sort((a, b) => a.modelName.localeCompare(b.modelName, "zh-CN")),
    [linkedRows, selectedChannel, selectedGroup],
  )

  const seedanceRow =
    activeProfile?.pricingKind === "seedance_token"
      ? activeProfile.resolutions.find((item) => item.key === form.resolution) ??
        activeProfile.resolutions[0]
      : undefined
  const hasWithVideo = Boolean(seedanceRow && seedanceRow.officialWithVideo > 0)

  const quoteInputs: QuoteInputs = useMemo(
    () => ({
      discount: num(form.discount),
      exchangeRate: num(form.exchangeRate) > 0 ? num(form.exchangeRate) : DEFAULT_OFFICIAL_USD_CNY_RATE,
      priceOverride:
        form.priceOverride.trim() !== "" && Number.isFinite(Number(form.priceOverride))
          ? Number(form.priceOverride)
          : undefined,
      resolution: form.resolution,
      width: num(form.width),
      height: num(form.height),
      fps: num(form.fps),
      outputSeconds: num(form.outputSeconds),
      inputSeconds: num(form.inputSeconds),
      withVideo: form.withVideo && hasWithVideo,
      withAudio: form.withAudio,
      tierId: form.tierId,
      imageCount: num(form.imageCount),
      inputImageCount: num(form.inputImageCount),
      megapixels: num(form.megapixels),
      inputTokens: num(form.inputTokens),
      outputTokensPerImage: num(form.outputTokensPerImage),
      textChars: num(form.textChars),
      charsPerMinute: num(form.charsPerMinute),
      minutes: num(form.minutes),
      tracks: num(form.tracks),
      generationCount: num(form.generationCount),
      modeId: form.modeId,
    }),
    [form, hasWithVideo],
  )

  const quote = useMemo<QuoteResult | null>(
    () => (activeProfile ? computeQuote(activeProfile, quoteInputs) : null),
    [activeProfile, quoteInputs],
  )

  const quickTable = useMemo<QuickTable | null>(() => {
    if (!activeProfile) return null
    const currency = activeProfile.currency
    const clean: QuoteInputs = { ...quoteInputs, priceOverride: undefined }
    switch (activeProfile.pricingKind) {
      case "seedance_token": {
        const rows = activeProfile.resolutions.map((row) => {
          const dims = dimensionsForResolution(row.key, form.aspect)
          const rowInputs: QuoteInputs = {
            ...clean,
            resolution: row.key,
            width: dims.width,
            height: dims.height,
            withVideo: false,
          }
          const without = computeQuote(activeProfile, rowInputs)
          const withInput =
            row.officialWithVideo > 0
              ? computeQuote(activeProfile, { ...rowInputs, withVideo: true })
              : null
          const tps = (dims.width * dims.height * num(form.fps)) / 1024
          return {
            key: row.key,
            selected: row.key === form.resolution,
            cells: [
              row.label,
              `${formatMoney(row.officialWithoutVideo, currency, 0)} / ${
                row.officialWithVideo > 0 ? formatMoney(row.officialWithVideo, currency, 0) : "-"
              }`,
              formatTokens(tps),
              without ? formatMoney(without.headlineValue, currency, 4) : "-",
              without ? formatMoney(without.total, currency, 4) : "-",
              withInput ? formatMoney(withInput.total, currency, 4) : "-",
            ],
          }
        })
        return {
          columns: [
            "分辨率",
            "官方原价（不含 / 含输入）",
            "每秒 Token",
            "折后输出 / 秒",
            `${form.outputSeconds || "N"} 秒每条`,
            "含输入视频每条",
          ],
          rows,
          hint: `按当前 ${form.discount || "-"} 折、${form.aspect}、${form.fps || "-"}fps、每条 ${
            form.outputSeconds || "-"
          } 秒、含输入 ${form.inputSeconds || "-"} 秒计算（未用改价，仅作档位速查）`,
        }
      }
      case "token_video_per_second": {
        const rows = activeProfile.resolutions.map((row) => {
          const q = computeQuote(activeProfile, { ...clean, resolution: row.key })
          return {
            key: row.key,
            selected: row.key === form.resolution,
            cells: [
              row.label,
              `${formatMoney(activeProfile.outputPricePerMillion, currency, 2)} / 百万 token`,
              formatTokens(row.tokensPerSecond),
              q ? formatMoney(q.headlineValue, currency, 4) : "-",
              q ? formatMoney(q.total, currency, 4) : "-",
            ],
          }
        })
        return {
          columns: [
            "分辨率",
            "官方输出单价",
            "每秒 Token",
            "折后输出 / 秒",
            `${form.outputSeconds || "N"} 秒每条`,
          ],
          rows,
          hint: `按当前 ${form.discount || "-"} 折、每条 ${form.outputSeconds || "-"} 秒计算；输入 token 另计`,
        }
      }
      case "per_second": {
        const rows = activeProfile.resolutions.map((row) => {
          const q = computeQuote(activeProfile, { ...clean, resolution: row.key })
          return {
            key: row.key,
            selected: row.key === form.resolution,
            cells: [
              row.label,
              row.silentPrice
                ? `${formatMoney(row.price, currency, 4)} / ${formatMoney(row.silentPrice, currency, 4)}`
                : formatMoney(row.price, currency, 4),
              q ? formatMoney(q.headlineValue, currency, 4) : "-",
              q ? formatMoney(q.total, currency, 4) : "-",
            ],
          }
        })
        return {
          columns: [
            "分辨率",
            "官方原价（含音频 / 无声）",
            "折后 / 秒",
            `${form.outputSeconds || "N"} 秒每条`,
          ],
          rows,
          hint: `按当前 ${form.discount || "-"} 折、${form.withAudio ? "含音频" : "无声"}档、每条 ${
            form.outputSeconds || "-"
          } 秒计算`,
        }
      }
      case "per_image": {
        const rows = activeProfile.tiers.map((tier) => {
          const q = computeQuote(activeProfile, {
            ...clean,
            tierId: tier.id,
            inputImageCount: 0,
          })
          return {
            key: tier.id,
            selected: tier.id === form.tierId,
            cells: [
              tier.label,
              formatMoney(tier.price, currency, 4),
              q ? formatMoney(q.headlineValue, currency, 4) : "-",
              q ? formatMoney(q.total, currency, 4) : "-",
            ],
          }
        })
        return {
          columns: [
            "档位",
            "官方原价",
            "折后每张",
            `${form.imageCount || "N"} 张合计`,
          ],
          rows,
          hint: `按当前 ${form.discount || "-"} 折计算；输入参考图费用另计`,
        }
      }
      case "per_minute": {
        if (!activeProfile.modes?.length) return null
        const rows = activeProfile.modes.map((mode) => {
          const q = computeQuote(activeProfile, { ...clean, modeId: mode.id })
          return {
            key: mode.id,
            selected: mode.id === form.modeId,
            cells: [
              mode.label,
              `${formatMoney(mode.pricePerMinute, currency, 4)} / 分钟`,
              q ? formatMoney(q.headlineValue, currency, 4) : "-",
              q ? formatMoney(q.total, currency, 4) : "-",
            ],
          }
        })
        return {
          columns: [
            "计费模式",
            "官方原价",
            "折后 / 分钟",
            `${form.minutes || "N"} 分钟合计`,
          ],
          rows,
          hint: `按当前 ${form.discount || "-"} 折、${form.minutes || "N"} 分钟计算`,
        }
      }
      default:
        return null
    }
  }, [activeProfile, form, quoteInputs])

  function handleResolutionChange(next: string) {
    if (!activeProfile || !("resolutions" in activeProfile)) return
    const nextRow = activeProfile.resolutions.find((item) => item.key === next)
    if (!nextRow) return
    const dims = dimensionsForResolution(next, form.aspect)
    setForm((prev) => ({
      ...prev,
      resolution: next,
      withVideo:
        activeProfile.pricingKind === "seedance_token"
          ? prev.withVideo &&
            "officialWithVideo" in nextRow &&
            nextRow.officialWithVideo > 0
          : prev.withVideo,
      width: String(dims.width),
      height: String(dims.height),
    }))
  }

  function handleAspectChange(next: AspectRatioKey) {
    const dims = form.resolution
      ? dimensionsForResolution(form.resolution, next)
      : { width: num(form.width) || 1280, height: num(form.height) || 720 }
    setForm((prev) => ({
      ...prev,
      aspect: next,
      width: String(dims.width),
      height: String(dims.height),
    }))
  }

  function handleReset() {
    if (!activeProfile) return
    setForm((prev) =>
      buildForm(activeProfile, {
        discount: prev.discount,
        exchangeRate: prev.exchangeRate,
        aspect: prev.aspect,
        fps: prev.fps,
        outputSeconds: prev.outputSeconds,
        inputSeconds: prev.inputSeconds,
      }),
    )
  }

  async function copyQuote() {
    if (!quote || !activeProfile) return
    const lines: string[] = [
      `媒体计价：${activeProfile.vendorLabel} · ${activeProfile.modelLabel}（${PRICING_KIND_LABELS[activeProfile.pricingKind]}）`,
    ]
    if (rawNameDraft.trim()) {
      const confidenceLabel = match ? CONFIDENCE_LABELS[match.confidence] : "-"
      lines.push(`上游模型名：${rawNameDraft.trim()}（识别：${confidenceLabel}${match ? `｜${match.rule}` : ""}）`)
    }
    lines.push(`${quote.headlineLabel}：${money(quote.headlineValue, quote.currency)} ${quote.headlineUnit}`)
    for (const row of quote.primaryRows) {
      lines.push(`${row.label}：${row.value}`)
    }
    if (quote.currency === "USD") {
      lines.push(
        `折算人民币（汇率 ${quoteInputs.exchangeRate}）：${formatMoney(quote.cnyTotal, "CNY", 4)}`,
      )
    }
    lines.push(`参考价来源：${activeProfile.sourceUrl}（核验 ${activeProfile.verifiedAt}）`)
    try {
      await copyText(lines.join("\n"), "已复制报价")
    } catch {
      toast.error("复制失败，请手动选择文本复制")
    }
  }

  const mediaProfiles = allProfilesByMedia()[activeMedia]
  const pickerVendors = useMemo(() => vendorOptions(activeMedia), [activeMedia])
  const pickerFamilies = useMemo(
    () => (pickerVendor ? familyOptions(pickerVendor, activeMedia) : []),
    [pickerVendor, activeMedia],
  )
  const pickerModels = useMemo(
    () =>
      pickerVendor && pickerFamily
        ? modelOptions(pickerVendor, pickerFamily, activeMedia)
        : [],
    [pickerVendor, pickerFamily, activeMedia],
  )
  const pickerModelValue =
    activeProfile && pickerModels.some((item) => item.id === activeProfile.id)
      ? activeProfile.id
      : ""

  const matchBadgeConfidence = match?.confidence
  const candidateList = useMemo(() => {
    if (!match) return []
    return match.candidates.slice(0, 8)
  }, [match])

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="max-h-[90vh] overflow-y-auto sm:max-w-[1120px]">
        <DialogHeader>
          <DialogTitle className="flex items-center gap-2">
            <Calculator className="h-5 w-5" />
            媒体计价换算器
          </DialogTitle>
          <DialogDescription>
            覆盖视频、图片、音频：可直接关联渠道 / 分组 / 模型，也可查官方价格表。上游模型名不用规范，支持{" "}
            <span className="font-medium text-foreground">Seedance / SD / TT / JJ / Dola</span>{" "}
            等写法自动识别，并可手动纠正、记住映射；最终以实际账单 usage 为准。
          </DialogDescription>
        </DialogHeader>

        <div className="space-y-2.5 rounded-md border bg-muted/30 p-2.5">
          <div className="flex flex-wrap items-center gap-2">
            <div className="inline-flex rounded-md border bg-background p-0.5 text-xs">
              <button
                type="button"
                className={cn(
                  "rounded px-2.5 py-1 font-medium transition-colors",
                  mode === "linked"
                    ? "bg-primary text-primary-foreground"
                    : "text-muted-foreground hover:text-foreground",
                )}
                onClick={() => switchMode("linked")}
              >
                关联渠道模型
              </button>
              <button
                type="button"
                className={cn(
                  "rounded px-2.5 py-1 font-medium transition-colors",
                  mode === "preset"
                    ? "bg-primary text-primary-foreground"
                    : "text-muted-foreground hover:text-foreground",
                )}
                onClick={() => switchMode("preset")}
              >
                官方价格表 / 手动
              </button>
            </div>

            <div className="inline-flex rounded-md border bg-background p-0.5 text-xs">
              {ALL_MEDIA_TYPES.map((item) => (
                <button
                  key={item}
                  type="button"
                  className={cn(
                    "rounded px-2.5 py-1 font-medium transition-colors",
                    activeMedia === item
                      ? "bg-primary text-primary-foreground"
                      : "text-muted-foreground hover:text-foreground",
                  )}
                  onClick={() => switchMedia(item)}
                >
                  {MEDIA_TYPE_LABELS[item]}
                </button>
              ))}
            </div>

            {mode === "linked" ? (
              selectedRow ? (
                <Badge variant="secondary" className="gap-1">
                  <Link2 className="h-3 w-3" />
                  {[selectedRow.channelName, selectedRow.groupName, selectedRow.modelName]
                    .filter(Boolean)
                    .join(" · ")}
                </Badge>
              ) : (
                <Badge variant="secondary">关联渠道模型</Badge>
              )
            ) : (
              <Badge variant="secondary">官方 / 参考价格表 · 折扣可调</Badge>
            )}
            {catalogLoading && mode === "linked" ? (
              <span className="text-xs text-muted-foreground">加载渠道模型…</span>
            ) : null}
            {catalogError && mode === "linked" ? (
              <span className="text-xs text-warning" title={catalogError}>
                模型列表加载失败，可切到「官方价格表 / 手动」或重开弹窗重试
              </span>
            ) : null}
          </div>

          {mode === "linked" ? (
            <div className="grid gap-2 md:grid-cols-3">
              <label className="grid gap-1 text-xs font-medium text-muted-foreground">
                渠道
                <select
                  className="h-9 w-full rounded-md border bg-background px-2 text-sm font-normal text-foreground"
                  value={selectedChannel}
                  disabled={catalogLoading && !linkedRows.length}
                  onChange={(event) => selectChannel(event.target.value)}
                >
                  {!selectedChannel ? <option value="">请选择渠道</option> : null}
                  {channels.map((item) => (
                    <option key={item.key} value={item.key}>
                      {item.name}（{item.count}）
                    </option>
                  ))}
                </select>
              </label>
              <label className="grid gap-1 text-xs font-medium text-muted-foreground">
                分组
                <select
                  className="h-9 w-full rounded-md border bg-background px-2 text-sm font-normal text-foreground"
                  value={selectedGroup}
                  disabled={!selectedChannel || (catalogLoading && !groups.length)}
                  onChange={(event) => selectGroup(event.target.value)}
                >
                  {!selectedGroup ? <option value="">请选择分组</option> : null}
                  {groups.map(([name, count]) => (
                    <option key={name} value={name}>
                      {name}（{count}）
                    </option>
                  ))}
                </select>
              </label>
              <label className="grid gap-1 text-xs font-medium text-muted-foreground">
                模型（{MEDIA_TYPE_LABELS[activeMedia]}，共 {models.length} 个）
                <select
                  className="h-9 w-full rounded-md border bg-background px-2 text-sm font-normal text-foreground"
                  value={selectedModel}
                  disabled={!selectedGroup || (catalogLoading && !models.length)}
                  onChange={(event) => selectModel(event.target.value)}
                >
                  {!selectedModel ? <option value="">请选择模型</option> : null}
                  {models.map((row) => (
                    <option key={modelKeyOf(row)} value={modelKeyOf(row)}>
                      {row.modelName}
                    </option>
                  ))}
                </select>
              </label>
            </div>
          ) : (
            <div className="grid gap-1.5 text-xs font-medium text-muted-foreground">
              <label htmlFor="media-preset-select">官方 / 参考价格表模型预设</label>
              <select
                id="media-preset-select"
                className="h-9 w-full rounded-md border bg-background px-2 text-sm font-normal text-foreground"
                value={activeProfile?.id ?? ""}
                onChange={(event) => handlePresetSelect(event.target.value)}
              >
                {mediaProfiles.map((profile) => (
                  <option key={profile.id} value={profile.id}>
                    {profile.vendorLabel} · {profile.modelLabel}（
                    {PRICING_KIND_LABELS[profile.pricingKind]}）
                  </option>
                ))}
              </select>
              {activeProfile ? (
                <span className="font-normal ops-text-2xs text-muted-foreground">
                  {activeProfile.id} · 参考价核验 {activeProfile.verifiedAt}
                </span>
              ) : null}
            </div>
          )}

          {/* 模型名识别 + 人工纠正 */}
          <div className="space-y-2 rounded-md border bg-background/80 p-2.5">
            <div className="flex flex-wrap items-center gap-2">
              <span className="text-xs font-semibold text-foreground">模型识别</span>
              <Badge
                variant="secondary"
                className={cn(
                  "px-1.5 py-0 ops-text-2xs font-medium",
                  confidenceClass(matchBadgeConfidence),
                )}
              >
                {match ? CONFIDENCE_LABELS[match.confidence] : "未填写原始模型名"}
              </Badge>
              {match ? (
                <span className="ops-text-2xs text-muted-foreground">{match.rule}</span>
              ) : mode === "preset" ? (
                <span className="ops-text-2xs text-muted-foreground">
                  上方直接选官方预设；也可以在下面粘贴一个上游模型名试试识别
                </span>
              ) : null}
              <button
                type="button"
                className="ml-auto inline-flex items-center gap-1 ops-text-2xs font-medium text-primary underline-offset-2 hover:underline"
                onClick={() => setCorrectorOpen((prev) => !prev)}
              >
                <ShieldQuestion className="h-3 w-3" />
                {correctorOpen ? "收起纠正面板" : "识别不对？手动纠正"}
              </button>
            </div>

            <div className="grid gap-2 md:grid-cols-[minmax(0,1.1fr)_minmax(0,0.9fr)]">
              <label className="grid gap-1 text-xs font-medium text-muted-foreground">
                上游原始模型名（自动识别）
                <Input
                  className="h-9 text-sm font-normal text-foreground"
                  value={rawNameDraft}
                  placeholder="例如 TT-Seedance-2.5、SD2.0 fast、Dola-seedream-5.5、Veo 3.1 Fast"
                  onChange={(event) => handleRawNameChange(event.target.value)}
                />
              </label>
              <div className="grid gap-1 text-xs font-medium text-muted-foreground">
                当前计价模型
                <div className="flex min-h-9 items-center gap-2 rounded-md border bg-muted/30 px-2 text-sm font-normal text-foreground">
                  {activeProfile ? (
                    <>
                      <span className="truncate">
                        {activeProfile.vendorLabel} · {activeProfile.modelLabel}
                      </span>
                      <Badge variant="outline" className="ml-auto shrink-0 px-1.5 py-0 text-[11px]">
                        {PRICING_KIND_LABELS[activeProfile.pricingKind]}
                      </Badge>
                    </>
                  ) : (
                    <span className="text-xs text-muted-foreground">
                      未识别，请在下方手动选择厂商 / 系列 / 模型
                    </span>
                  )}
                </div>
              </div>
            </div>

            {candidateList.length > 1 && !manualProfileId ? (
              <div className="flex flex-wrap items-center gap-1.5 ops-text-2xs">
                <span className="text-muted-foreground">候选：</span>
                {candidateList.map((candidate) => (
                  <button
                    key={candidate.id}
                    type="button"
                    className={cn(
                      "ops-radius border px-2 py-0.5 transition-colors",
                      candidate.id === activeProfile?.id
                        ? "border-primary bg-primary/10 font-medium text-primary"
                        : "border-border text-muted-foreground hover:border-primary/60 hover:text-foreground",
                    )}
                    onClick={() => applyManualProfile(candidate.id)}
                  >
                    {candidate.modelLabel}
                  </button>
                ))}
              </div>
            ) : null}

            {correctorOpen || !activeProfile ? (
              <div className="space-y-2 rounded-md border border-dashed bg-muted/20 p-2">
                <div className="grid gap-2 md:grid-cols-3">
                  <label className="grid gap-1 ops-text-2xs font-medium text-muted-foreground">
                    厂商
                    <select
                      className="h-8 w-full rounded-md border bg-background px-2 text-xs font-normal text-foreground"
                      value={pickerVendor}
                      onChange={(event) => {
                        setPickerVendor(event.target.value)
                        setPickerFamily("")
                      }}
                    >
                      <option value="">请选择厂商</option>
                      {pickerVendors.map((item) => (
                        <option key={item.id} value={item.id}>
                          {item.label}
                        </option>
                      ))}
                    </select>
                  </label>
                  <label className="grid gap-1 ops-text-2xs font-medium text-muted-foreground">
                    系列
                    <select
                      className="h-8 w-full rounded-md border bg-background px-2 text-xs font-normal text-foreground"
                      value={pickerFamily}
                      disabled={!pickerVendor}
                      onChange={(event) => {
                        const family = event.target.value
                        setPickerFamily(family)
                        const options = modelOptions(pickerVendor, family, activeMedia)
                        if (options.length === 1) applyManualProfile(options[0].id)
                      }}
                    >
                      <option value="">请选择系列</option>
                      {pickerFamilies.map((item) => (
                        <option key={item.id} value={item.id}>
                          {item.label}
                        </option>
                      ))}
                    </select>
                  </label>
                  <label className="grid gap-1 ops-text-2xs font-medium text-muted-foreground">
                    指定模型
                    <select
                      className="h-8 w-full rounded-md border bg-background px-2 text-xs font-normal text-foreground"
                      value={pickerModelValue}
                      disabled={!pickerFamily}
                      onChange={(event) => {
                        if (event.target.value) applyManualProfile(event.target.value)
                      }}
                    >
                      <option value="">请选择模型</option>
                      {pickerModels.map((item) => (
                        <option key={item.id} value={item.id}>
                          {item.modelLabel}
                        </option>
                      ))}
                    </select>
                  </label>
                </div>
                <div className="flex flex-wrap items-center gap-2 ops-text-2xs">
                  <label className="inline-flex items-center gap-1.5 text-muted-foreground">
                    <input
                      type="checkbox"
                      className="h-3.5 w-3.5 accent-primary"
                      checked={rememberMapping}
                      onChange={(event) => setRememberMapping(event.target.checked)}
                    />
                    记住此上游模型名的选择
                    {channelKey ? "（按当前渠道）" : ""}
                  </label>
                  {hasRememberedMapping ? (
                    <Button
                      type="button"
                      variant="outline"
                      size="sm"
                      className="h-6 px-2 ops-text-2xs"
                      onClick={forgetMapping}
                    >
                      清除已记住映射
                    </Button>
                  ) : null}
                  {manualProfileId ? (
                    <Button
                      type="button"
                      variant="ghost"
                      size="sm"
                      className="h-6 px-2 ops-text-2xs"
                      onClick={resetAutoMatch}
                    >
                      恢复自动识别
                    </Button>
                  ) : null}
                  <span className="text-muted-foreground">
                    选了模型后按该模型价格计算；渠道折扣、单价仍可在下方改。
                  </span>
                </div>
              </div>
            ) : null}
          </div>
        </div>

        {activeProfile ? (
          <div className="grid gap-4 lg:grid-cols-[minmax(0,1.08fr)_minmax(0,0.92fr)]">
            <div className="space-y-3 rounded-md border p-3">
              {/* 通用折扣与改价 */}
              <div className="grid gap-3 sm:grid-cols-3">
                <label className="grid gap-1.5 text-xs font-medium text-muted-foreground">
                  折扣（折）
                  <Input
                    inputMode="decimal"
                    value={form.discount}
                    onChange={(event) =>
                      setForm((prev) => ({ ...prev, discount: event.target.value }))
                    }
                  />
                  <span className="font-normal ops-text-2xs text-muted-foreground">
                    10 = 原价；3.5 = 原价 35%；关联行带入 group_ratio×10（渠道另有采购折扣可手动调整）
                  </span>
                </label>
                <label className="grid gap-1.5 text-xs font-medium text-muted-foreground">
                  改价（可空）
                  <Input
                    inputMode="decimal"
                    value={form.priceOverride}
                    placeholder="官方/基准单价"
                    onChange={(event) =>
                      setForm((prev) => ({ ...prev, priceOverride: event.target.value }))
                    }
                  />
                  <span className="font-normal ops-text-2xs text-muted-foreground">
                    填了就用这个基准价（不含折扣）；留空用官方表
                  </span>
                </label>
                <label className="grid gap-1.5 text-xs font-medium text-muted-foreground">
                  汇率（USD → CNY）
                  <Input
                    inputMode="decimal"
                    value={form.exchangeRate}
                    onChange={(event) =>
                      setForm((prev) => ({ ...prev, exchangeRate: event.target.value }))
                    }
                  />
                  <span className="font-normal ops-text-2xs text-muted-foreground">
                    仅用于把美元价格折算成人民币展示
                  </span>
                </label>
              </div>

              {/* 按计费类型渲染输入项 */}
              {(activeProfile.pricingKind === "seedance_token" ||
                activeProfile.pricingKind === "token_video_per_second" ||
                activeProfile.pricingKind === "per_second") && (
                <>
                  <div className="grid gap-3 sm:grid-cols-2">
                    <label className="grid gap-1.5 text-xs font-medium text-muted-foreground">
                      分辨率档位
                      <select
                        className="h-9 w-full rounded-md border bg-background px-2 text-sm font-normal text-foreground"
                        value={form.resolution}
                        onChange={(event) => handleResolutionChange(event.target.value)}
                      >
                        {activeProfile.resolutions.map((row) => (
                          <option key={row.key} value={row.key}>
                            {row.label}
                          </option>
                        ))}
                      </select>
                    </label>
                    <label className="grid gap-1.5 text-xs font-medium text-muted-foreground">
                      输出时长（秒）
                      <Input
                        inputMode="decimal"
                        value={form.outputSeconds}
                        onChange={(event) =>
                          setForm((prev) => ({ ...prev, outputSeconds: event.target.value }))
                        }
                      />
                    </label>
                  </div>

                  {activeProfile.pricingKind === "seedance_token" ? (
                    <>
                      <div className="grid gap-1.5 text-xs font-medium text-muted-foreground">
                        输入是否包含视频
                        <div className="grid h-9 grid-cols-2 gap-1 rounded-md border bg-muted/40 p-1">
                          <button
                            type="button"
                            className={cn(
                              "rounded px-2 text-xs font-medium transition-colors",
                              !quoteInputs.withVideo
                                ? "bg-background text-foreground shadow-sm"
                                : "text-muted-foreground hover:text-foreground",
                            )}
                            onClick={() =>
                              setForm((prev) => ({ ...prev, withVideo: false }))
                            }
                          >
                            不含输入视频
                          </button>
                          <button
                            type="button"
                            disabled={!hasWithVideo}
                            title={hasWithVideo ? undefined : "当前档位未配置含输入视频的官方价"}
                            className={cn(
                              "rounded px-2 text-xs font-medium transition-colors disabled:cursor-not-allowed disabled:bg-muted/35 disabled:text-muted-foreground/60",
                              quoteInputs.withVideo
                                ? "bg-background text-foreground shadow-sm"
                                : "text-muted-foreground hover:text-foreground",
                            )}
                            onClick={() => {
                              if (!hasWithVideo) return
                              setForm((prev) => ({ ...prev, withVideo: true }))
                            }}
                          >
                            含输入视频
                          </button>
                        </div>
                        <span className="font-normal ops-text-2xs text-muted-foreground">
                          {hasWithVideo
                            ? "含参考视频时官方单价通常更低，但会多算输入 token"
                            : "当前分辨率未配置含输入视频的官方价"}
                        </span>
                      </div>

                      <div className="grid gap-3 sm:grid-cols-2">
                        <label className="grid gap-1.5 text-xs font-medium text-muted-foreground">
                          宽高比
                          <select
                            className="h-9 w-full rounded-md border bg-background px-2 text-sm font-normal text-foreground"
                            value={form.aspect}
                            onChange={(event) =>
                              handleAspectChange(event.target.value as AspectRatioKey)
                            }
                          >
                            {ASPECT_RATIOS.map((item) => (
                              <option key={item.key} value={item.key}>
                                {item.label}
                              </option>
                            ))}
                          </select>
                        </label>
                        <label className="grid gap-1.5 text-xs font-medium text-muted-foreground">
                          帧率（fps）
                          <Input
                            inputMode="decimal"
                            value={form.fps}
                            onChange={(event) =>
                              setForm((prev) => ({ ...prev, fps: event.target.value }))
                            }
                          />
                        </label>
                      </div>

                      <div className="grid gap-3 sm:grid-cols-2">
                        <label className="grid gap-1.5 text-xs font-medium text-muted-foreground">
                          输出宽（像素）
                          <Input
                            inputMode="numeric"
                            value={form.width}
                            onChange={(event) =>
                              setForm((prev) => ({ ...prev, width: event.target.value }))
                            }
                          />
                        </label>
                        <label className="grid gap-1.5 text-xs font-medium text-muted-foreground">
                          输出高（像素）
                          <Input
                            inputMode="numeric"
                            value={form.height}
                            onChange={(event) =>
                              setForm((prev) => ({ ...prev, height: event.target.value }))
                            }
                          />
                          <span className="font-normal ops-text-2xs text-muted-foreground">
                            16:9 / 9:16 为标准像素；其他比例按面积折算，可手动改
                          </span>
                        </label>
                      </div>

                      <label className="grid gap-1.5 text-xs font-medium text-muted-foreground">
                        输入视频时长（秒）
                        <Input
                          inputMode="decimal"
                          disabled={!quoteInputs.withVideo}
                          value={form.inputSeconds}
                          onChange={(event) =>
                            setForm((prev) => ({ ...prev, inputSeconds: event.target.value }))
                          }
                        />
                        <span className="font-normal ops-text-2xs text-muted-foreground">
                          仅「含输入视频」时参与 token 总量
                        </span>
                      </label>
                    </>
                  ) : null}

                  {activeProfile.pricingKind === "per_second" &&
                  activeProfile.resolutions.some((row) => row.silentPrice) ? (
                    <div className="grid gap-1.5 text-xs font-medium text-muted-foreground">
                      输出是否包含音频
                      <div className="grid h-9 grid-cols-2 gap-1 rounded-md border bg-muted/40 p-1">
                        <button
                          type="button"
                          className={cn(
                            "rounded px-2 text-xs font-medium transition-colors",
                            form.withAudio
                              ? "bg-background text-foreground shadow-sm"
                              : "text-muted-foreground hover:text-foreground",
                          )}
                          onClick={() => setForm((prev) => ({ ...prev, withAudio: true }))}
                        >
                          含音频
                        </button>
                        <button
                          type="button"
                          className={cn(
                            "rounded px-2 text-xs font-medium transition-colors",
                            !form.withAudio
                              ? "bg-background text-foreground shadow-sm"
                              : "text-muted-foreground hover:text-foreground",
                          )}
                          onClick={() => setForm((prev) => ({ ...prev, withAudio: false }))}
                        >
                          无声
                        </button>
                      </div>
                      <span className="font-normal ops-text-2xs text-muted-foreground">
                        官方按输出是否带音轨分档；当前分辨率如无无声价会继续用含音频价
                      </span>
                    </div>
                  ) : null}
                </>
              )}

              {activeProfile.pricingKind === "per_image" ? (
                <>
                  <div className="grid gap-3 sm:grid-cols-2">
                    <label className="grid gap-1.5 text-xs font-medium text-muted-foreground">
                      档位 / 尺寸
                      <select
                        className="h-9 w-full rounded-md border bg-background px-2 text-sm font-normal text-foreground"
                        value={form.tierId}
                        onChange={(event) =>
                          setForm((prev) => ({ ...prev, tierId: event.target.value }))
                        }
                      >
                        {activeProfile.tiers.map((tier) => (
                          <option key={tier.id} value={tier.id}>
                            {tier.label}（{formatMoney(tier.price, activeProfile.currency, 4)}）
                          </option>
                        ))}
                      </select>
                      <span className="font-normal ops-text-2xs text-muted-foreground">
                        {activeProfile.tiers.find((tier) => tier.id === form.tierId)?.note ?? ""}
                      </span>
                    </label>
                    <label className="grid gap-1.5 text-xs font-medium text-muted-foreground">
                      输出张数
                      <Input
                        inputMode="numeric"
                        value={form.imageCount}
                        onChange={(event) =>
                          setForm((prev) => ({ ...prev, imageCount: event.target.value }))
                        }
                      />
                    </label>
                  </div>
                  {activeProfile.inputImagePrice ? (
                    <label className="grid gap-1.5 text-xs font-medium text-muted-foreground">
                      输入参考图张数（{formatMoney(activeProfile.inputImagePrice, activeProfile.currency, 4)} / 张，另计）
                      <Input
                        inputMode="numeric"
                        value={form.inputImageCount}
                        onChange={(event) =>
                          setForm((prev) => ({ ...prev, inputImageCount: event.target.value }))
                        }
                      />
                    </label>
                  ) : null}
                </>
              ) : null}

              {activeProfile.pricingKind === "per_megapixel" ? (
                <div className="grid gap-3 sm:grid-cols-2">
                  <label className="grid gap-1.5 text-xs font-medium text-muted-foreground">
                    计费百万像素（MP）
                    <Input
                      inputMode="decimal"
                      value={form.megapixels}
                      onChange={(event) =>
                        setForm((prev) => ({ ...prev, megapixels: event.target.value }))
                      }
                    />
                    <span className="font-normal ops-text-2xs text-muted-foreground">
                      如 1024×1024 ≈ 1.05 MP；不足 {activeProfile.minMegapixels ?? 1} MP 按保底计
                    </span>
                  </label>
                  <label className="grid gap-1.5 text-xs font-medium text-muted-foreground">
                    输出张数
                    <Input
                      inputMode="numeric"
                      value={form.imageCount}
                      onChange={(event) =>
                        setForm((prev) => ({ ...prev, imageCount: event.target.value }))
                      }
                    />
                  </label>
                </div>
              ) : null}

              {activeProfile.pricingKind === "token_image" ? (
                <>
                  <div className="grid gap-3 sm:grid-cols-2">
                    <label className="grid gap-1.5 text-xs font-medium text-muted-foreground">
                      每张输入 Token（文本/参考图）
                      <Input
                        inputMode="numeric"
                        value={form.inputTokens}
                        onChange={(event) =>
                          setForm((prev) => ({ ...prev, inputTokens: event.target.value }))
                        }
                      />
                    </label>
                    <label className="grid gap-1.5 text-xs font-medium text-muted-foreground">
                      每张输出 Token
                      <Input
                        inputMode="numeric"
                        value={form.outputTokensPerImage}
                        onChange={(event) =>
                          setForm((prev) => ({
                            ...prev,
                            outputTokensPerImage: event.target.value,
                          }))
                        }
                      />
                      <span className="font-normal ops-text-2xs text-muted-foreground">
                        默认输入 $8/M、输出 $30/M（占位），按你的上游实际改
                      </span>
                    </label>
                  </div>
                  <label className="grid gap-1.5 text-xs font-medium text-muted-foreground">
                    输出张数
                    <Input
                      inputMode="numeric"
                      value={form.imageCount}
                      onChange={(event) =>
                        setForm((prev) => ({ ...prev, imageCount: event.target.value }))
                      }
                    />
                  </label>
                </>
              ) : null}

              {(activeProfile.pricingKind === "per_char" ||
                activeProfile.pricingKind === "token_tts") && (
                <div className="grid gap-3 sm:grid-cols-2">
                  <label className="grid gap-1.5 text-xs font-medium text-muted-foreground">
                    字符数
                    <Input
                      inputMode="numeric"
                      value={form.textChars}
                      onChange={(event) =>
                        setForm((prev) => ({ ...prev, textChars: event.target.value }))
                      }
                    />
                  </label>
                  <label className="grid gap-1.5 text-xs font-medium text-muted-foreground">
                    语速（字 / 分钟，估算时长用）
                    <Input
                      inputMode="numeric"
                      value={form.charsPerMinute}
                      onChange={(event) =>
                        setForm((prev) => ({ ...prev, charsPerMinute: event.target.value }))
                      }
                    />
                    {activeProfile.pricingKind === "token_tts" ? (
                      <span className="font-normal ops-text-2xs text-muted-foreground">
                        换算：{formatCount(activeProfile.tokensPer10kChars, 0)} token / 万字符
                      </span>
                    ) : null}
                  </label>
                </div>
              )}

              {activeProfile.pricingKind === "per_minute" ? (
                <>
                  {activeProfile.modes?.length ? (
                    <label className="grid gap-1.5 text-xs font-medium text-muted-foreground">
                      计费模式
                      <select
                        className="h-9 w-full rounded-md border bg-background px-2 text-sm font-normal text-foreground"
                        value={form.modeId}
                        onChange={(event) =>
                          setForm((prev) => ({ ...prev, modeId: event.target.value }))
                        }
                      >
                        {activeProfile.modes.map((mode) => (
                          <option key={mode.id} value={mode.id}>
                            {mode.label}（{formatMoney(mode.pricePerMinute, activeProfile.currency, 4)} / 分钟）
                          </option>
                        ))}
                      </select>
                    </label>
                  ) : null}
                  <div className="grid gap-3 sm:grid-cols-2">
                    <label className="grid gap-1.5 text-xs font-medium text-muted-foreground">
                      音频时长（分钟）
                      <Input
                        inputMode="decimal"
                        value={form.minutes}
                        onChange={(event) =>
                          setForm((prev) => ({ ...prev, minutes: event.target.value }))
                        }
                      />
                    </label>
                    {activeProfile.modes?.find((mode) => mode.id === form.modeId)?.perTrack ? (
                      <label className="grid gap-1.5 text-xs font-medium text-muted-foreground">
                        输出轨数
                        <Input
                          inputMode="numeric"
                          value={form.tracks}
                          onChange={(event) =>
                            setForm((prev) => ({ ...prev, tracks: event.target.value }))
                          }
                        />
                      </label>
                    ) : null}
                  </div>
                </>
              ) : null}

              {activeProfile.pricingKind === "per_generation" ? (
                <label className="grid gap-1.5 text-xs font-medium text-muted-foreground">
                  生成次数
                  <Input
                    inputMode="numeric"
                    value={form.generationCount}
                    onChange={(event) =>
                      setForm((prev) => ({ ...prev, generationCount: event.target.value }))
                    }
                  />
                  <span className="font-normal ops-text-2xs text-muted-foreground">
                    每次预计产出 {activeProfile.outputsPerGeneration} 个
                  </span>
                </label>
              ) : null}
            </div>

            <div className="flex flex-col gap-3">
              <div className="rounded-md border bg-muted/20 p-3">
                <div className="text-xs font-medium text-muted-foreground">
                  {quote?.headlineLabel ?? "计价结果"}
                </div>
                {quote ? (
                  <>
                    <div className="mt-1 flex items-baseline gap-2">
                      <span className="text-3xl font-semibold tracking-tight text-foreground">
                        {money(quote.headlineValue, quote.currency)}
                      </span>
                      <span className="text-sm text-muted-foreground">
                        {quote.headlineUnit}
                      </span>
                    </div>
                    {quote.currency === "USD" ? (
                      <div className="mt-1 ops-text-2xs text-muted-foreground">
                        按汇率 {quoteInputs.exchangeRate} 折算：约{" "}
                        {formatMoney(quote.cnyTotal, "CNY", 4)}
                      </div>
                    ) : null}
                  </>
                ) : (
                  <div className="mt-2 text-sm text-muted-foreground">请填写有效参数。</div>
                )}
              </div>

              {quote ? (
                <div className="grid gap-1.5 rounded-md border p-3 text-xs">
                  {quote.primaryRows.map((row, index) => (
                    <div
                      key={`${row.label}-${index}`}
                      className={cn(
                        "flex items-center justify-between gap-2",
                        row.strong && "border-t pt-2",
                      )}
                    >
                      <span className="text-muted-foreground">{row.label}</span>
                      <span
                        className={cn(
                          "text-right font-medium text-foreground",
                          row.strong && "text-base font-semibold",
                        )}
                      >
                        {row.value}
                      </span>
                    </div>
                  ))}
                </div>
              ) : null}

              {quote && quote.breakdown.length ? (
                <div className="grid gap-1.5 rounded-md border bg-muted/10 p-3 ops-text-2xs text-muted-foreground">
                  {quote.breakdown.map((row, index) => (
                    <div key={`${row.label}-${index}`} className="flex justify-between gap-3">
                      <span className="shrink-0">{row.label}</span>
                      <span className="text-right font-medium text-foreground">{row.value}</span>
                    </div>
                  ))}
                </div>
              ) : null}

              {activeProfile ? (
                <div className="space-y-1 ops-text-2xs leading-4 text-muted-foreground">
                  {quote?.note ? <p>{quote.note}</p> : null}
                  <div className="flex flex-wrap items-center gap-x-2 gap-y-1">
                    <a
                      className="inline-flex items-center gap-1 underline underline-offset-2 hover:text-foreground"
                      href={activeProfile.sourceUrl}
                      target="_blank"
                      rel="noreferrer"
                    >
                      价格来源：{sourceHost(activeProfile.sourceUrl)} <ExternalLink className="h-3 w-3" />
                    </a>
                    <span>· 核验日期 {activeProfile.verifiedAt}</span>
                    {activeProfile.sourceNote ? <span>· {activeProfile.sourceNote}</span> : null}
                  </div>
                </div>
              ) : null}

              <div className="mt-auto flex flex-wrap items-center gap-2">
                <Button type="button" size="sm" onClick={() => void copyQuote()} disabled={!quote}>
                  <Copy className="h-3.5 w-3.5" />
                  复制当前报价
                </Button>
                <Button type="button" variant="outline" size="sm" onClick={handleReset}>
                  <RotateCcw className="h-3.5 w-3.5" />
                  重置参数
                </Button>
              </div>
            </div>
          </div>
        ) : (
          <div className="rounded-md border border-dashed bg-muted/20 p-6 text-center">
            <div className="text-sm font-medium text-foreground">
              {rawNameDraft.trim()
                ? `没认出「${rawNameDraft.trim()}」`
                : catalogLoading
                  ? "正在加载渠道模型…"
                  : "请选择一个模型，或在上方粘贴上游模型名"}
            </div>
            <div className="mt-1 text-xs text-muted-foreground">
              为了不静默套错公式，未识别时不会自动猜价格。请展开纠正面板选择厂商 / 系列 / 模型，或直接点上面的候选。
            </div>
          </div>
        )}

        {quickTable ? (
          <div className="space-y-1.5">
            <div className="flex flex-wrap items-baseline justify-between gap-2">
              <div className="text-xs font-semibold text-foreground">各档位速查</div>
              <div className="ops-text-2xs text-muted-foreground">{quickTable.hint}</div>
            </div>
            <div className="overflow-x-auto rounded-md border">
              <table className="w-full min-w-[720px] text-left text-xs">
                <thead className="bg-muted/50 text-muted-foreground">
                  <tr>
                    {quickTable.columns.map((column) => (
                      <th key={column} className="px-2 py-1.5 font-medium">
                        {column}
                      </th>
                    ))}
                  </tr>
                </thead>
                <tbody>
                  {quickTable.rows.map((row) => (
                    <tr
                      key={row.key}
                      className={cn(
                        "border-t align-top",
                        row.selected && "bg-primary/5 font-medium",
                      )}
                    >
                      {row.cells.map((cell, index) => (
                        <td
                          key={`${row.key}-${index}`}
                          className={cn(
                            "px-2 py-1.5 whitespace-nowrap",
                            index > 1 && "text-right",
                          )}
                        >
                          {cell}
                          {index === 0 && row.selected ? (
                            <Badge variant="secondary" className="ml-1.5 px-1.5 py-0 text-[11px]">
                              当前
                            </Badge>
                          ) : null}
                        </td>
                      ))}
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          </div>
        ) : null}

        <div className="space-y-1 ops-text-2xs leading-4 text-muted-foreground">
          <p>
            计价口径：视频按秒/按 token 换算；图片按张、像素或 token；音频按字符、token、时长或按次。官方参考价为 2026-12-20
            核实，第三方渠道价会波动，可直接用「折扣」或「改价」校正；识别错误时可手动指定并记住映射（保存在本机浏览器）。
          </p>
          <p>
            当前内置 {MODEL_PROFILES.length} 个模型预设，覆盖 Seedance 1.0–2.6、Gemini Omni、Veo 3.1、可灵
            Kling 3.0/4.0、Runway、海螺 Hailuo、通义万相 Wan、Vidu、Seedream、GPT Image、Nano Banana、
            FLUX、可灵图片，以及豆包语音/Seed Audio、MiniMax Speech/Music、ElevenLabs、Suno、Lyria。
          </p>
        </div>

        <DialogFooter>
          <Button type="button" variant="outline" onClick={() => onOpenChange(false)}>
            关闭
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}