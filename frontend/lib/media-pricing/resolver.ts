import {
  MEDIA_TYPE_LABELS,
  MODEL_PROFILES,
  PROFILES_BY_ID,
  type MediaType,
  type ModelProfile,
} from "./catalog"

export type MatchConfidence = "manual" | "high" | "medium" | "low" | "none"

export type ModelNameMatch = {
  rawName: string
  normalized: string
  confidence: MatchConfidence
  /** 自动匹配或人工绑定的规范模型；未识别时为空 */
  profileId?: string
  /** 供用户确认/纠正的候选，已按相关度排序 */
  candidates: ModelProfile[]
  rule: string
  matchedFamily?: string
  matchedVersion?: string
  matchedVariant?: string
}

export const MODEL_ALIAS_STORAGE_KEY = "ohlao.media-pricing.model-aliases.v1"

export type ModelAliasMap = Record<string, string>

export const CONFIDENCE_LABELS: Record<MatchConfidence, string> = {
  manual: "人工指定",
  high: "高置信",
  medium: "中置信 · 请确认",
  low: "低置信 · 请确认",
  none: "未识别 · 请手动选择",
}

function escapeRegExp(value: string): string {
  return value.replace(/[.*+?^${}()|[\]\\]/g, "\\$&")
}

/**
 * 把上游各种不规则模型名归一化：
 * - 全角转半角、转小写
 * - 仅在“单个数字之间的分隔符”上归一成小数点：2-5 / 2_5 / 2 5 → 2.5；日期快照 260628 不会被拆
 * - 其余分隔符变成空格，同时给出无空格 compact 串
 */
export function normalizeModelName(raw: string): {
  spaced: string
  compact: string
} {
  let spaced = raw.normalize("NFKC").toLowerCase()
  // 上游常见的 6 位日期快照（如 260628 / 261215）不参与版本识别，先剔除避免粘连
  spaced = spaced.replace(/(?<!\d)\d{6}(?!\d)/g, " ")
  spaced = spaced.replace(/(\d)[\s._-]+(?=\d(?![0-9]))/g, "$1.")
  spaced = spaced.replace(/[_/\\|]+/g, " ")
  spaced = spaced.replace(/[\s\-–—:：]+/g, " ").trim()
  const compact = spaced.replace(/[^a-z0-9.\u4e00-\u9fff]+/g, "")
  return { spaced, compact }
}

export function aliasKeyOf(rawName: string, channelKey?: string): string {
  const channel = (channelKey ?? "").trim().toLowerCase()
  const name = rawName.trim().toLowerCase()
  return channel ? `${channel}|${name}` : name
}

export function loadAliasMap(): ModelAliasMap {
  if (typeof window === "undefined") return {}
  try {
    const raw = window.localStorage.getItem(MODEL_ALIAS_STORAGE_KEY)
    if (!raw) return {}
    const parsed: unknown = JSON.parse(raw)
    if (!parsed || typeof parsed !== "object") return {}
    const result: ModelAliasMap = {}
    for (const [key, value] of Object.entries(parsed as Record<string, unknown>)) {
      if (typeof value === "string" && PROFILES_BY_ID.has(value)) result[key] = value
    }
    return result
  } catch {
    return {}
  }
}

function persistAliasMap(map: ModelAliasMap) {
  if (typeof window === "undefined") return
  try {
    window.localStorage.setItem(MODEL_ALIAS_STORAGE_KEY, JSON.stringify(map))
  } catch {
    // localStorage 不可用时仅在当前弹窗生效
  }
}

export function saveAliasMapping(rawName: string, profileId: string, channelKey?: string): ModelAliasMap {
  const map = loadAliasMap()
  map[aliasKeyOf(rawName, channelKey)] = profileId
  persistAliasMap(map)
  return map
}

export function removeAliasMapping(rawName: string, channelKey?: string): ModelAliasMap {
  const map = loadAliasMap()
  delete map[aliasKeyOf(rawName, channelKey)]
  persistAliasMap(map)
  return map
}

export function lookupManualProfileId(
  rawName: string,
  channelKey?: string,
  map?: ModelAliasMap,
): string | undefined {
  const aliases = map ?? loadAliasMap()
  const exact = aliases[aliasKeyOf(rawName, channelKey)]
  if (exact && PROFILES_BY_ID.has(exact)) return exact
  // 渠道没绑定时，退回到全局（无渠道前缀）的人工映射
  const global = aliases[aliasKeyOf(rawName)]
  if (global && PROFILES_BY_ID.has(global)) return global
  return undefined
}

function variantsIn(compact: string): string[] {
  const found: string[] = []
  const checks: Array<[string, RegExp]> = [
    ["pro-fast", /pro(?:fast)/],
    ["mini", /mini/],
    ["fast", /fast/],
    ["flash", /flash/],
    ["lite", /lite/],
    ["turbo", /turbo/],
    ["max", /max/],
    ["prime", /prime/],
    ["pro", /pro/],
  ]
  for (const [variant, pattern] of checks) {
    if (pattern.test(compact)) found.push(variant)
  }
  if (found.includes("pro-fast")) return found
  if (found.includes("pro") && found.includes("fast")) return ["pro-fast", ...found.filter((v) => v !== "fast")]
  return found
}

function findVersion(compact: string, versions: string[]): string | undefined {
  for (const version of versions) {
    const pattern = new RegExp(`(?:^|[^0-9])${escapeRegExp(version)}(?![0-9])`)
    if (pattern.test(compact)) return version
  }
  return undefined
}

function seedProfiles(
  family: "seedance" | "seedream",
  mediaType: MediaType,
): ModelProfile[] {
  return MODEL_PROFILES.filter(
    (profile) =>
      profile.mediaType === mediaType &&
      profile.matchFamily === family,
  )
}

function pickSeedVariant(
  pool: ModelProfile[],
  variant: string | undefined,
): ModelProfile | undefined {
  if (!variant) return pool.find((profile) => profile.matchVariant === "standard")
  const exact = pool.find((profile) => profile.matchVariant === variant)
  if (exact) return exact
  if (variant === "fast") {
    // 1.0 只有 Pro Fast，没有独立的 Fast
    return pool.find((profile) => profile.matchVariant === "pro-fast")
  }
  return undefined
}

function matchSeedFamily(
  rawName: string,
  mediaType: MediaType,
  spaced: string,
  compact: string,
): ModelNameMatch | null {
  const hasSeedance = compact.includes("seedance")
  const hasSeedream = mediaType === "image" && compact.includes("seedream")
  const sdTokenPattern = /(?:^|[^a-z])sd(?![a-z])/
  const sdCompactPattern = /sd\d/
  const hasSd = (sdTokenPattern.test(spaced) || sdCompactPattern.test(compact)) && !hasSeedance

  let family: "seedance" | "seedream" | undefined
  let keywordStrength: "high" | "medium" = "high"
  let familyRule = ""

  if (hasSeedream) {
    family = "seedream"
    familyRule = "命中 Seedream 关键词"
  } else if (hasSeedance) {
    family = "seedance"
    familyRule = "命中 Seedance 关键词"
  } else if (hasSd) {
    if (mediaType === "video") {
      family = "seedance"
      keywordStrength = "medium"
      familyRule = "命中 SD 简写（视频分类下按 Seedance 解释）"
    } else if (mediaType === "image") {
      family = "seedream"
      keywordStrength = "medium"
      familyRule = "命中 SD 简写（图片分类下可能是 Seedream 或 Stable Diffusion，需确认）"
    }
  }
  if (!family) return null

  const pool = seedProfiles(family, mediaType)
  if (!pool.length) return null
  const versions = Array.from(new Set(pool.map((profile) => profile.matchVersion).filter(Boolean))) as string[]
  const version = findVersion(compact, versions)
  const variants = variantsIn(compact)
  const familyLabel = family === "seedance" ? "Seedance" : "Seedream"

  if (version) {
    const versionPool = pool.filter((profile) => profile.matchVersion === version)
    const variant = variants.find((item) => pickSeedVariant(versionPool, item))
    const picked = pickSeedVariant(versionPool, variant)
    const variantLabels = versionPool.map((profile) => profile.modelLabel).join(" / ")
    if (picked) {
      const variantMissing = !variant && picked.matchVariant === "standard"
      // 官方规范名不带变体时就是标准版（Flash/Fast/Mini 通常会显式带出来）；SD 简写降为中置信
      const confidence: MatchConfidence = keywordStrength === "high" ? "high" : "medium"
      const candidates = [
        picked,
        ...versionPool.filter((profile) => profile.id !== picked.id),
      ]
      return {
        rawName,
        normalized: compact,
        confidence,
        profileId: picked.id,
        candidates,
        rule: `${familyRule} + 版本 ${version}${variant ? ` + 变体 ${variant}` : variantMissing ? "，未写变体，默认标准版" : ""}`,
        matchedFamily: family,
        matchedVersion: version,
        matchedVariant: picked.matchVariant,
      }
    }
    // 版本明确但变体不在该版本里（例如 Seedream 5.0 没写 Pro/Lite，或 2.0 写了未知变体）
    const fallback = versionPool[0]
    return {
      rawName,
      normalized: compact,
      confidence: "medium",
      profileId: fallback.id,
      candidates: versionPool,
      rule: `${familyRule} + 版本 ${version}，但变体未确定，请确认（可选：${variantLabels}）`,
      matchedFamily: family,
      matchedVersion: version,
    }
  }

  // 没有版本：如果命中了变体，把带该变体的型号排在前面，但置信度低
  const variantPool = variants.length
    ? pool.filter((profile) => profile.matchVariant && variants.includes(profile.matchVariant))
    : []
  const candidates = [...variantPool, ...pool.filter((profile) => !variantPool.includes(profile))]
  const top = candidates[0]
  return {
    rawName,
    normalized: compact,
    confidence: "low",
    profileId: top?.id,
    candidates,
    rule: `${familyRule}${variants.length ? ` + 变体 ${variants.join("/")}` : ""}，未识别版本号，请手动确认`,
    matchedFamily: family,
    matchedVariant: variants[0],
  }
}

function normalizeAlias(alias: string): string {
  return normalizeModelName(alias).compact
}

function matchAliasProfiles(
  rawName: string,
  mediaType: MediaType,
  compact: string,
): ModelNameMatch | null {
  const scored: { profile: ModelProfile; score: number; alias: string }[] = []
  for (const profile of MODEL_PROFILES) {
    if (profile.mediaType !== mediaType || profile.matchFamily) continue
    const excludes = (profile.excludeAliases ?? []).map(normalizeAlias).filter(Boolean)
    if (excludes.some((exclude) => exclude && compact.includes(exclude))) continue
    let best = 0
    let bestAlias = ""
    for (const alias of profile.aliases) {
      const compactAlias = normalizeAlias(alias)
      if (!compactAlias) continue
      if (compact.includes(compactAlias) && compactAlias.length > best) {
        best = compactAlias.length
        bestAlias = alias
      }
    }
    if (best >= 4) scored.push({ profile, score: best, alias: bestAlias })
  }
  if (!scored.length) return null
  scored.sort((a, b) => b.score - a.score || a.profile.modelLabel.localeCompare(b.profile.modelLabel))
  const top = scored[0]
  const second = scored[1]
  const unique = !second || top.score - second.score >= 2
  const confidence: MatchConfidence = top.score >= 6 && unique ? "high" : "medium"
  return {
    rawName,
    normalized: compact,
    confidence,
    profileId: top.profile.id,
    candidates: scored.map((item) => item.profile),
    rule: `匹配官方别名「${top.alias}」${unique ? "" : "（存在多个相近候选，请确认）"}`,
    matchedFamily: top.profile.family,
  }
}

export type ResolveOptions = {
  mediaType: MediaType
  channelKey?: string
  manualProfileId?: string
  aliasMap?: ModelAliasMap
}

export function resolveModelName(rawName: string, options: ResolveOptions): ModelNameMatch {
  const trimmed = rawName.trim()
  const { spaced, compact } = normalizeModelName(trimmed)

  if (options.manualProfileId && PROFILES_BY_ID.has(options.manualProfileId)) {
    const profile = PROFILES_BY_ID.get(options.manualProfileId)!
    return {
      rawName: trimmed,
      normalized: compact,
      confidence: "manual",
      profileId: profile.id,
      candidates: [profile],
      rule: `已人工指定为「${profile.modelLabel}」${options.mediaType !== profile.mediaType ? `（原分类 ${MEDIA_TYPE_LABELS[options.mediaType]}，该模型属于 ${MEDIA_TYPE_LABELS[profile.mediaType]}）` : ""}`,
      matchedFamily: profile.family,
      matchedVersion: profile.matchVersion,
      matchedVariant: profile.matchVariant,
    }
  }

  const mappedId = lookupManualProfileId(trimmed, options.channelKey, options.aliasMap)
  if (mappedId && PROFILES_BY_ID.has(mappedId)) {
    const profile = PROFILES_BY_ID.get(mappedId)!
    return {
      rawName: trimmed,
      normalized: compact,
      confidence: "manual",
      profileId: profile.id,
      candidates: [profile],
      rule: `命中已记住的人工映射「${profile.modelLabel}」`,
      matchedFamily: profile.family,
      matchedVersion: profile.matchVersion,
      matchedVariant: profile.matchVariant,
    }
  }

  if (!trimmed) {
    return {
      rawName: trimmed,
      normalized: compact,
      confidence: "none",
      candidates: [],
      rule: "模型名为空，请手动选择规范模型",
    }
  }

  const seedMatch = matchSeedFamily(trimmed, options.mediaType, spaced, compact)
  if (seedMatch) return seedMatch

  const aliasMatch = matchAliasProfiles(trimmed, options.mediaType, compact)
  if (aliasMatch) return aliasMatch

  return {
    rawName: trimmed,
    normalized: compact,
    confidence: "none",
    candidates: [],
    rule: "未识别出厂商/型号：请手动选择厂商、系列和模型（不会套用猜测价格）",
  }
}