"use client"

import { useCallback, useEffect, useMemo, useState } from "react"
import { Boxes, Download, RefreshCw, Search, Tags } from "lucide-react"
import { toast } from "sonner"

import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Card, CardContent } from "@/components/ui/card"
import { KpiMetricCard } from "@/components/ui/kpi-metric-card"
import { PageHeader } from "@/components/ui/page-header"
import { SearchInput } from "@/components/ui/search-input"
import { ErrorAlert } from "@/components/ui/state-feedback"
import { apiFetch } from "@/lib/api"
import { useChannels } from "@/lib/queries"
import { cn } from "@/lib/utils"

type UpstreamModelRow = {
  ID: number
  ChannelID: number
  ChannelName: string
  GroupName: string
  ModelName: string
  Platform: string
  Vendor: string
  Description: string
  BillingMode: string
  BillingExpr: string
  Category: string
  BillingKind: string
  Endpoints: string
  InputPrice: number
  OutputPrice: number
  CacheReadPrice: number
  CacheWritePrice: number
  PerRequestPrice: number
  ModelRatio: number
  CompletionRatio: number
  ModelPrice: number
  QuotaType: number
  PricingJSON: string
  OfficialJSON: string
  RawJSON: string
  FetchedAt: string
}

type GroupSummary = {
  channel_id: number
  channel_name: string
  group_name: string
  models: number
}

type VendorSummary = { vendor: string; models: number }
type FacetSummary = { key: string; models: number }

type AutoSyncState = {
  enabled: boolean
  cron?: string
  intervalText?: string
  lastRunAt?: string
  lastError?: string
  lastSaved?: number
}

type GroupsResponse = {
  groups: GroupSummary[]
  vendors: VendorSummary[]
  categories?: FacetSummary[]
  billings?: FacetSummary[]
  lastSyncAt?: string | null
  autoSync?: AutoSyncState
}

const CATEGORY_LABELS: Record<string, string> = {
  text: "文本",
  image: "图片",
  video: "视频",
  audio: "音频",
  embedding: "向量",
  other: "其他",
}

const BILLING_KIND_LABELS: Record<string, string> = {
  token: "按 Token",
  per_request: "按次",
  per_second: "按秒",
  expr: "表达式",
  other: "其他",
}

const PAGE_SIZE = 100

type RawUsageSchema = Record<
  string,
  { unit?: string; unitLabel?: { zh?: string; en?: string }; description?: { zh?: string; en?: string } }
>

type DoubaoResolutionPrice = {
  resolution?: string
  without_video_ratio?: number
  with_video_ratio?: number
  without_video_configured?: boolean
  with_video_configured?: boolean
}

type RawPricing = {
  billing_usage_schema?: RawUsageSchema
  doubao_video_output_pricing?: DoubaoResolutionPrice[]
}

type PricingMeta = {
  group_ratio?: number
  group_desc?: string
  // 微象（未象AI）这类「直接给单价」的上游用它标口径：second / count / image
  unit?: string
  unit_price?: number
  resolution_prices?: Record<string, number>
  input_resolution_prices?: Record<string, number>
  reference_supported?: Record<string, boolean>
  reference_limits?: Record<string, number | null>
  call_number?: string
}

const CNY_PER_USD = 7.3

/**
 * 视频 Token 计价的换算基准：豆包/Seedance 系按「宽 × 高 × 帧率 × 时长 / 1024」折算 token。
 * 这里只需要每秒 token 数，所以 = 宽 × 高 × 24 / 1024。
 */
const VIDEO_TOKENS_PER_SECOND: Array<{ match: RegExp; label: string; tokens: number }> = [
  { match: /^480p$/, label: "480P", tokens: Math.round((864 * 480 * 24) / 1024) },
  { match: /^720p$/, label: "720P", tokens: Math.round((1280 * 720 * 24) / 1024) },
  { match: /^1080p$/, label: "1080P", tokens: Math.round((1920 * 1080 * 24) / 1024) },
  { match: /^2k$/, label: "2K", tokens: Math.round((2560 * 1440 * 24) / 1024) },
  { match: /^4k$/, label: "4K", tokens: Math.round((3840 * 2160 * 24) / 1024) },
]

function tokensPerSecondOf(resolution: string): number {
  const key = resolution.trim().toLowerCase()
  const hit = VIDEO_TOKENS_PER_SECOND.find((item) => item.match.test(key))
  return hit ? hit.tokens : 0
}

function parseJSON<T>(value: string): T | null {
  if (!value) return null
  try {
    return JSON.parse(value) as T
  } catch {
    return null
  }
}

function pricingMetaOf(row: UpstreamModelRow): PricingMeta {
  return parseJSON<PricingMeta>(row.PricingJSON) ?? {}
}

function groupRatioOf(row: UpstreamModelRow): number {
  const ratio = Number(pricingMetaOf(row).group_ratio ?? 0)
  return ratio > 0 ? ratio : 1
}

function rawPricingOf(row: UpstreamModelRow): RawPricing {
  return parseJSON<RawPricing>(row.RawJSON) ?? {}
}

function billingLabel(row: UpstreamModelRow) {
  const mode = (row.BillingMode || "").toLowerCase()
  if (mode === "token") return "按量"
  if (mode === "per_second") return "按秒"
  if (mode === "per_request") return "按次"
  if (mode === "tiered_expr") return "表达式"
  if (mode) return mode
  return row.QuotaType === 1 ? "按次" : "按量"
}

function money(value: number, digits = 4): string {
  if (!Number.isFinite(value)) return "-"
  return `¥${value.toFixed(digits)}`
}

function unitLabelOf(raw: RawPricing, key: string): string {
  const schema = raw.billing_usage_schema?.[key]
  const zh = schema?.unitLabel?.zh?.trim()
  if (zh) return zh
  const unit = (schema?.unit || "").toLowerCase()
  if (unit === "second") return "秒"
  if (unit === "count") return "次"
  if (unit === "token") return "1M tokens"
  if (key.includes("second")) return "秒"
  if (key.includes("count")) return "条"
  if (key.includes("image")) return "张"
  return "次"
}

function simpleExpressionPrice(row: UpstreamModelRow, raw: RawPricing, groupRatio: number): string | null {
  if (!row.BillingExpr) return null
  const schema = raw.billing_usage_schema ?? {}
  const pattern = /u\("([^"]+)"\)\s*\*\s*([0-9.]+)/g
  let match: RegExpExecArray | null
  while ((match = pattern.exec(row.BillingExpr)) !== null) {
    const key = match[1]
    const coefficient = Number(match[2])
    if (!Number.isFinite(coefficient) || coefficient <= 0) continue
    if (!schema[key] && key !== "video_seconds" && key !== "video_count" && key !== "image_count") continue
    const direct = coefficient * CNY_PER_USD * groupRatio
    const unit = unitLabelOf(raw, key)
    return `直价 ${money(direct)} / ${unit}`
  }
  return null
}

function doubaoResolutionPrices(row: UpstreamModelRow, raw: RawPricing, groupRatio: number): string[] {
  const rows = raw.doubao_video_output_pricing
  if (!rows?.length || row.ModelRatio <= 0) return []
  const desc = pricingMetaOf(row).group_desc || ""
  const groupName = row.GroupName || ""
  const only1080 = desc.includes("只支持1080p")
  const has4k = /4k/i.test(desc)
  const only720And1080 = !has4k && desc.includes("只支持720") && desc.includes("1080")
  const no480 = groupName.includes("无480p") || desc.includes("无480p") || desc.includes("只支持720&1080&4k")
  const baseOfficial = row.ModelRatio * 2
  const wanted = ["480p", "720p", "1080p", "4k"]
  const lines: string[] = []
  const secondLines: string[] = []
  for (const resolution of wanted) {
    if (only1080 && resolution !== "1080p") continue
    if (only720And1080 && resolution !== "720p" && resolution !== "1080p") continue
    if (no480 && resolution === "480p") continue
    const item = rows.find((entry) => (entry.resolution || "").toLowerCase() === resolution)
    if (!item) continue
    const withoutRatio = Number(item.without_video_ratio ?? 1)
    const withRatio = Number(item.with_video_ratio ?? 0)
    if (!Number.isFinite(withoutRatio) || withoutRatio <= 0) continue
    const without = baseOfficial * withoutRatio * groupRatio
    const withVideo = withRatio > 0 ? baseOfficial * withRatio * groupRatio : 0
    lines.push(
      `${resolution} ${money(without, 2)}${withVideo > 0 ? ` / ${money(withVideo, 2)}` : ""}`,
    )
    // 折合秒价：本次展示只按「不含参考视频」口径折算，避免一行塞两套数字。
    const tokensPerSecond = tokensPerSecondOf(resolution)
    if (tokensPerSecond > 0) {
      const perSecond = (without / 1_000_000) * tokensPerSecond
      secondLines.push(`${resolution.replace("p", "P")} ${money(perSecond, 3)}/秒`)
    }
  }
  if (!lines.length) return []
  if (secondLines.length) {
    return [
      `折合 ${secondLines.join(" · ")}`,
      `按 Token（每百万，不含/含参考视频）`,
      ...lines,
    ]
  }
  return [`直价（每百万 Token，不含/含参考视频）`, ...lines]
}

function directPriceLines(row: UpstreamModelRow): string[] {
  const meta = pricingMetaOf(row)
  const resolutionPrices = meta.resolution_prices ?? {}
  if (row.ModelPrice > 0) {
    // 直接给单价的上游（微象）：unit 决定 秒 / 条 / 张，分辨率还有分档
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
    const lines = [`直价 ${money(row.ModelPrice, row.ModelPrice < 1 ? 3 : 2)} / ${unit}`]
    const tiers = Object.entries(resolutionPrices)
      .filter(([, price]) => Number(price) > 0)
      .sort((a, b) => Number(a[1]) - Number(b[1]))
      .map(([resolution, price]) => `${resolution} ${money(Number(price), Number(price) < 1 ? 3 : 2)}`)
    if (tiers.length > 1) lines.push(`分档 ${tiers.join(" · ")}`)
    // 参考视频/音频输入侧另有秒价的型号（m011 / m17780 / m24971 等）
    const inputPrices = meta.input_resolution_prices ?? {}
    const inputTiers = Object.entries(inputPrices)
      .filter(([, price]) => Number(price) > 0)
      .sort((a, b) => Number(a[1]) - Number(b[1]))
      .map(([resolution, price]) => `${resolution} ${money(Number(price), Number(price) < 1 ? 3 : 2)}`)
    if (inputTiers.length) lines.push(`参考输入 ${inputTiers.join(" · ")} / 秒（另计）`)
    const supported = meta.reference_supported ?? {}
    const refs = (["image", "video", "audio"] as const).filter((kind) => supported[kind])
    if (refs.length) lines.push(`支持参考 ${refs.map((kind) => (kind === "image" ? "图" : kind === "video" ? "视频" : "音频")).join("/")}`)
    return lines
  }
  if (row.PerRequestPrice > 0) return [`直价 ${money(row.PerRequestPrice)} / 请求`]
  if (row.InputPrice > 0 || row.OutputPrice > 0) {
    const input = (row.InputPrice * 1_000_000).toFixed(4)
    const output = (row.OutputPrice * 1_000_000).toFixed(4)
    const official = parseJSON<{ input_price?: number; output_price?: number }>(row.OfficialJSON)
    const officialText =
      official && (official.input_price || official.output_price)
        ? `｜官方 ${((official.input_price ?? 0) * 1_000_000).toFixed(4)} / ${((official.output_price ?? 0) * 1_000_000).toFixed(4)}`
        : ""
    return [`直价 输入 ${input} / 输出 ${output} 每百万${officialText}`]
  }
  const raw = rawPricingOf(row)
  const groupRatio = groupRatioOf(row)
  const resolutionLines = doubaoResolutionPrices(row, raw, groupRatio)
  if (resolutionLines.length) return resolutionLines
  const expressionLine = simpleExpressionPrice(row, raw, groupRatio)
  if (expressionLine) return [expressionLine]
  if (row.ModelRatio > 0) {
    return [`直价 ${money(row.ModelRatio * 2 * groupRatio)} / 1M`]
  }
  return []
}

function formulaLine(row: UpstreamModelRow): string {
  if (row.ModelRatio > 0) {
    const groupRatio = Number(pricingMetaOf(row).group_ratio ?? 0)
    const effective = groupRatio > 0 ? ` × 分组 ${groupRatio} = ${(row.ModelRatio * groupRatio).toFixed(4)}` : ""
    return `倍率 ${row.ModelRatio}${effective}${row.BillingExpr ? `｜${row.BillingExpr}` : ""}`
  }
  if (row.BillingExpr) return row.BillingExpr
  return ""
}

function PriceCell({ row }: { row: UpstreamModelRow }) {
  const direct = directPriceLines(row)
  const formula = formulaLine(row)
  if (!direct.length && !formula) {
    return <td className="px-3 py-2 align-top text-muted-foreground">-</td>
  }
  return (
    <td className="min-w-[250px] px-3 py-2 align-top">
      <div className="space-y-1">
        {direct.length ? (
          <div className="space-y-0.5 font-medium text-emerald-700">
            {direct.map((line) => (
              <div key={line}>{line}</div>
            ))}
          </div>
        ) : null}
        {formula ? <div className="break-all text-xs text-muted-foreground">{formula}</div> : null}
      </div>
    </td>
  )
}

export function ModelPlazaPage() {
  const channels = useChannels()
  const [channelID, setChannelID] = useState<string>("")
  const [group, setGroup] = useState<string>("")
  const [category, setCategory] = useState<string>("")
  const [billing, setBilling] = useState<string>("")
  const [keyword, setKeyword] = useState("")
  const [rows, setRows] = useState<UpstreamModelRow[]>([])
  const [total, setTotal] = useState(0)
  const [page, setPage] = useState(0)
  const [groups, setGroups] = useState<GroupSummary[]>([])
  const [vendors, setVendors] = useState<VendorSummary[]>([])
  const [categories, setCategories] = useState<FacetSummary[]>([])
  const [billings, setBillings] = useState<FacetSummary[]>([])
  const [lastSyncAt, setLastSyncAt] = useState<string | null>(null)
  const [autoSync, setAutoSync] = useState<AutoSyncState | null>(null)
  const [loading, setLoading] = useState(false)
  const [syncing, setSyncing] = useState(false)
  const [error, setError] = useState<string | null>(null)

  const loadGroups = useCallback(async () => {
    const query = channelID ? `?channel_id=${channelID}` : ""
    try {
      const res = await apiFetch<GroupsResponse>(`/ohlao/upstream-models/groups${query}`)
      setGroups(res.groups ?? [])
      setVendors(res.vendors ?? [])
      setCategories(res.categories ?? [])
      setBillings(res.billings ?? [])
      setLastSyncAt(res.lastSyncAt ?? null)
      setAutoSync(res.autoSync ?? null)
    } catch {
      setGroups([])
      setVendors([])
    }
  }, [channelID])

  const loadRows = useCallback(async () => {
    setLoading(true)
    setError(null)
    try {
      const params = new URLSearchParams()
      if (channelID) params.set("channel_id", channelID)
      if (group) params.set("group", group)
      if (category) params.set("category", category)
      if (billing) params.set("billing", billing)
      if (keyword.trim()) params.set("q", keyword.trim())
      params.set("limit", String(PAGE_SIZE))
      params.set("offset", String(page * PAGE_SIZE))
      const res = await apiFetch<{ items: UpstreamModelRow[]; total: number }>(
        `/ohlao/upstream-models?${params.toString()}`,
      )
      setRows(res.items ?? [])
      setTotal(res.total ?? 0)
    } catch (err) {
      setError(err instanceof Error ? err.message : "加载失败")
      setRows([])
      setTotal(0)
    } finally {
      setLoading(false)
    }
  }, [channelID, group, category, billing, keyword, page])

  useEffect(() => {
    void loadGroups()
  }, [loadGroups])

  useEffect(() => {
    void loadRows()
  }, [loadRows])

  const sync = async () => {
    setSyncing(true)
    try {
      const query = channelID ? `?channel_ids=${channelID}` : ""
      const res = await apiFetch<{
        ok: number
        failed: number
        saved: number
        elapsed: string
        items: Array<{ channel_name: string; models: number; error?: string }>
      }>(`/ohlao/upstream-models/sync${query}`, { method: "POST" })
      const failedNames = (res.items ?? [])
        .filter((item) => item.error)
        .map((item) => `${item.channel_name}: ${item.error}`)
      if (res.failed > 0) {
        toast.warning(`同步完成 ${res.ok} 个，失败 ${res.failed} 个`, {
          description: failedNames.slice(0, 3).join(" / "),
        })
      } else {
        toast.success(`同步完成 ${res.ok} 个渠道，写入 ${res.saved} 条模型`, {
          description: `耗时 ${res.elapsed}`,
        })
      }
      await Promise.all([loadGroups(), loadRows()])
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "同步失败")
    } finally {
      setSyncing(false)
    }
  }

  const groupOptions = useMemo(() => {
    const seen = new Map<string, number>()
    for (const item of groups) {
      if (!item.group_name) continue
      seen.set(item.group_name, (seen.get(item.group_name) ?? 0) + item.models)
    }
    return [...seen.entries()].sort((a, b) => a[0].localeCompare(b[0]))
  }, [groups])

  const channelCount = useMemo(() => new Set(groups.map((item) => item.channel_id)).size, [groups])
  const modelCount = useMemo(() => groups.reduce((sum, item) => sum + Number(item.models), 0), [groups])
  const pages = Math.max(1, Math.ceil(total / PAGE_SIZE))

  return (
    <div className="space-y-4">
      <PageHeader
        title="模型广场"
        description="抓取各上游的模型广场明细：分组、模型、厂商、计费方式、价格与参数。"
        actions={
          <div className="flex items-center gap-2">
            <Button variant="outline" size="sm" onClick={() => void Promise.all([loadGroups(), loadRows()])}>
              <RefreshCw className={cn("h-4 w-4", loading && "animate-spin")} />
              刷新
            </Button>
            <Button size="sm" onClick={() => void sync()} disabled={syncing}>
              <Download className={cn("h-4 w-4", syncing && "animate-bounce")} />
              {syncing ? "抓取中…" : "抓取模型广场"}
            </Button>
          </div>
        }
      />

      <div className="flex flex-wrap items-center gap-x-4 gap-y-1 rounded-md border bg-muted/30 px-3 py-1.5 text-xs text-muted-foreground">
        <span className="flex items-center gap-1.5">
          <span className={cn("inline-block h-2 w-2 rounded-full", autoSync?.enabled ? "bg-emerald-500" : "bg-muted-foreground/40")} />
          {autoSync?.enabled ? `自动抓取已开启${autoSync.intervalText ? ` · ${autoSync.intervalText}` : ""}` : "自动抓取未开启"}
        </span>
        <span>
          上次抓取：
          {autoSync?.lastRunAt
            ? new Date(autoSync.lastRunAt).toLocaleString("zh-CN", { hour12: false })
            : lastSyncAt
              ? new Date(lastSyncAt).toLocaleString("zh-CN", { hour12: false })
              : "尚未抓取"}
        </span>
        {autoSync?.lastSaved ? <span>写入 {autoSync.lastSaved} 条</span> : null}
        {autoSync?.lastError ? (
          <span className="max-w-[520px] truncate text-amber-700" title={autoSync.lastError}>
            部分渠道失败：{autoSync.lastError}
          </span>
        ) : null}
      </div>

      <div className="grid gap-3 sm:grid-cols-2 lg:grid-cols-4">
        <KpiMetricCard label="渠道" value={channelCount} icon={<Boxes className="h-4 w-4" />} />
        <KpiMetricCard label="分组" value={groupOptions.length} icon={<Tags className="h-4 w-4" />} />
        <KpiMetricCard label="模型条目" value={modelCount} icon={<Boxes className="h-4 w-4" />} />
        <KpiMetricCard label="厂商" value={vendors.length} icon={<Tags className="h-4 w-4" />} />
      </div>

      {error ? <ErrorAlert message={error} /> : null}

      <Card>
        <CardContent className="space-y-3 pt-4">
          <div className="flex flex-wrap items-center gap-2">
            <select
              className="h-9 rounded-md border bg-background px-2 text-sm"
              value={channelID}
              onChange={(event) => {
                setChannelID(event.target.value)
                setGroup("")
                setPage(0)
              }}
            >
              <option value="">全部渠道</option>
              {(channels.data ?? []).map((channel) => (
                <option key={channel.id} value={String(channel.id)}>
                  {channel.name}
                </option>
              ))}
            </select>

            <select
              className="h-9 max-w-[260px] rounded-md border bg-background px-2 text-sm"
              value={group}
              onChange={(event) => {
                setGroup(event.target.value)
                setPage(0)
              }}
            >
              <option value="">全部分组</option>
              {groupOptions.map(([name, count]) => (
                <option key={name} value={name}>
                  {name}（{count}）
                </option>
              ))}
            </select>

            <select
              className="h-9 rounded-md border bg-background px-2 text-sm"
              value={category}
              onChange={(event) => {
                setCategory(event.target.value)
                setPage(0)
              }}
            >
              <option value="">全部分类</option>
              {categories.map((item) => (
                <option key={item.key} value={item.key}>
                  {CATEGORY_LABELS[item.key] ?? item.key}（{item.models}）
                </option>
              ))}
            </select>

            <select
              className="h-9 rounded-md border bg-background px-2 text-sm"
              value={billing}
              onChange={(event) => {
                setBilling(event.target.value)
                setPage(0)
              }}
            >
              <option value="">全部计费</option>
              {billings.map((item) => (
                <option key={item.key} value={item.key}>
                  {BILLING_KIND_LABELS[item.key] ?? item.key}（{item.models}）
                </option>
              ))}
            </select>

            <div className="relative">
              <Search className="pointer-events-none absolute left-2 top-2.5 h-4 w-4 text-muted-foreground" />
              <SearchInput
                value={keyword}
                placeholder="搜模型 / 厂商 / 说明"
                onChange={(value) => {
                  setKeyword(value)
                  setPage(0)
                }}
              />
            </div>

            <div className="ml-auto text-sm text-muted-foreground">
              共 {total} 条 · 第 {page + 1} / {pages} 页
            </div>
          </div>

          <div className="overflow-x-auto rounded-md border">
            <table className="w-full text-sm">
              <thead className="bg-muted/50 text-xs uppercase text-muted-foreground">
                <tr>
                  <th className="px-3 py-2 text-left">渠道</th>
                  <th className="px-3 py-2 text-left">分组</th>
                  <th className="px-3 py-2 text-left">模型</th>
                  <th className="px-3 py-2 text-left">分类</th>
                  <th className="px-3 py-2 text-left">厂商</th>
                  <th className="px-3 py-2 text-left">计费</th>
                  <th className="px-3 py-2 text-left">价格</th>
                  <th className="px-3 py-2 text-left">说明</th>
                </tr>
              </thead>
              <tbody>
                {rows.map((row) => (
                  <tr key={row.ID} className="border-t align-top">
                    <td className="px-3 py-2 whitespace-nowrap">{row.ChannelName}</td>
                    <td className="px-3 py-2 whitespace-nowrap">
                      {row.GroupName ? <Badge variant="secondary">{row.GroupName}</Badge> : "—"}
                    </td>
                    <td className="px-3 py-2">
                      <div className="font-medium">{row.ModelName}</div>
                      {row.Endpoints ? (
                        <div className="text-xs text-muted-foreground">{row.Endpoints.split(",").join(" · ")}</div>
                      ) : null}
                    </td>
                    <td className="px-3 py-2 whitespace-nowrap">
                      <Badge variant={row.Category === "video" ? "default" : "secondary"}>
                        {CATEGORY_LABELS[row.Category] ?? row.Category ?? "—"}
                      </Badge>
                    </td>
                    <td className="px-3 py-2 whitespace-nowrap">{row.Vendor || "—"}</td>
                    <td className="px-3 py-2 whitespace-nowrap">{billingLabel(row)}</td>
                    <PriceCell row={row} />
                    <td className="max-w-[380px] px-3 py-2 text-xs text-muted-foreground">
                      <span className="line-clamp-2" title={row.Description}>
                        {row.Description || "—"}
                      </span>
                    </td>
                  </tr>
                ))}
                {rows.length === 0 && !loading ? (
                  <tr>
                    <td colSpan={8} className="px-3 py-8 text-center text-sm text-muted-foreground">
                      暂无数据，点右上角「抓取模型广场」。
                    </td>
                  </tr>
                ) : null}
              </tbody>
            </table>
          </div>

          <div className="flex items-center justify-end gap-2">
            <Button variant="outline" size="sm" disabled={page === 0} onClick={() => setPage((prev) => Math.max(0, prev - 1))}>
              上一页
            </Button>
            <Button
              variant="outline"
              size="sm"
              disabled={page + 1 >= pages}
              onClick={() => setPage((prev) => prev + 1)}
            >
              下一页
            </Button>
          </div>
        </CardContent>
      </Card>
    </div>
  )
}

export default ModelPlazaPage
