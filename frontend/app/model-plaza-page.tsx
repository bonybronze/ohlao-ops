"use client"

import { Suspense, lazy, useCallback, useEffect, useMemo, useRef, useState } from "react"
import { useSearchParams } from "react-router-dom"
import {
  Activity,
  AlertTriangle,
  Boxes,
  Calculator,
  CheckCircle2,
  Coins,
  Download,
  Layers,
  ListFilter,
  RefreshCw,
  RotateCcw,
  SlidersHorizontal,
  Sparkles,
  Tags,
  TrendingUp,
  X,
} from "lucide-react"
import { toast } from "sonner"

import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card"
import { DataPagination } from "@/components/ui/data-pagination"
import { KpiMetricCard } from "@/components/ui/kpi-metric-card"
import { PageHeader } from "@/components/ui/page-header"
import { Popover, PopoverContent, PopoverTrigger } from "@/components/ui/popover"
import { RouteViewTabs } from "@/components/ui/route-view-tabs"
import { SearchInput } from "@/components/ui/search-input"
import { Segmented } from "@/components/ui/segmented"
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select"
import { EmptyState, ErrorAlert, PageLoading } from "@/components/ui/state-feedback"
import type { MediaPricingSource } from "@/components/model-plaza/media-pricing-calculator-dialog"
import type { ModelPricingSyncSource } from "@/components/model-plaza/model-pricing-sync-dialog"

const MediaPricingCalculatorDialog = lazy(() =>
  import("@/components/model-plaza/media-pricing-calculator-dialog").then((m) => ({
    default: m.MediaPricingCalculatorDialog,
  })),
)
const ModelPricingSyncDialog = lazy(() =>
  import("@/components/model-plaza/model-pricing-sync-dialog").then((m) => ({
    default: m.ModelPricingSyncDialog,
  })),
)
import {
  AggregatedModelsTable,
  DetailOffersTable,
  RecentChangesTable,
} from "@/features/model-plaza/model-plaza-tables"
import {
  BILLING_KIND_LABELS,
  CATEGORY_LABELS,
  type AggregatedUpstreamModel,
  type AutoSyncState,
  type EnrichedUpstreamModelOffer,
  type FacetSummary,
  type GroupSummary,
  type GroupsResponse,
  type ModelPlazaDiffSummary,
  type ModelPlazaViewMode,
  type UpstreamModelChangeItem,
  type VendorSummary,
} from "@/features/model-plaza/types"
import { apiFetch } from "@/lib/api"
import { relativeTime } from "@/lib/format"
import { usePageCommands, type PageContextCommand } from "@/lib/page-context-actions"
import { useOptionalOpsWorkspace } from "@/lib/ops-workspace-context"
import { useChannels } from "@/lib/queries"
import { useManualRefreshTick } from "@/lib/refresh-context"
import { cn } from "@/lib/utils"

const ALL_VALUE = "__all__"

const PRICE_CHECK_LABELS: Record<string, string> = {
  mismatch: "偏离官价",
  default_official: "默认官价",
  cn_model: "国产模型",
}

const LINKAGE_LABELS: Record<string, string> = {
  linked: "已接入本站",
  has_key: "有 Key 未接入",
  opportunity: "最优未接入",
  none: "尚未建 Key",
}

function totalChangesOf(counts?: ModelPlazaDiffSummary | null): number {
  if (!counts) return 0
  return (counts.added ?? 0) + (counts.price_up ?? 0) + (counts.price_down ?? 0) + (counts.changed ?? 0) + (counts.removed ?? 0)
}

function readParam(params: URLSearchParams, name: string): string {
  return params.get(name)?.trim() || ""
}

const VALID_VIEW_MODES = new Set<ModelPlazaViewMode>(["aggregated", "detail", "changes"])
const DETAIL_VALID_SORTS = new Set(["channels_desc", "mismatch_first", "ratio_asc", "changed_first"])

function calculatorSourceOf(offer: EnrichedUpstreamModelOffer): MediaPricingSource {
  return {
    id: offer.ID,
    channelId: offer.ChannelID,
    channelName: offer.ChannelName,
    groupName: offer.GroupName,
    modelName: offer.ModelName,
    description: offer.Description,
    modelRatio: offer.ModelRatio,
    pricingJson: offer.PricingJSON,
    rawJson: offer.RawJSON,
    category: offer.Category,
  }
}

export function ModelPlazaPage() {
  const workspace = useOptionalOpsWorkspace()
  const isMainInstance = workspace ? workspace.isMainInstance : true
  const sub2Enabled = isMainInstance && (workspace?.sub2Connected ?? true)
  const channels = useChannels()
  const [searchParams, setSearchParams] = useSearchParams()

  const [viewMode, setViewMode] = useState<ModelPlazaViewMode>(() => {
    const raw = readParam(searchParams, "view") as ModelPlazaViewMode
    return VALID_VIEW_MODES.has(raw) ? raw : "aggregated"
  })
  const [channelID, setChannelID] = useState<string>(() => readParam(searchParams, "channel_id"))
  const [group, setGroup] = useState<string>(() => readParam(searchParams, "group"))
  const [vendor, setVendor] = useState<string>(() => readParam(searchParams, "vendor"))
  const [category, setCategory] = useState<string>(() => readParam(searchParams, "category"))
  const [billing, setBilling] = useState<string>(() => readParam(searchParams, "billing"))
  const [changeFilter, setChangeFilter] = useState<string>(() => readParam(searchParams, "change"))
  const [priceCheckFilter, setPriceCheckFilter] = useState<string>(() => readParam(searchParams, "price_check"))
  const [linkageFilter, setLinkageFilter] = useState<string>(() => readParam(searchParams, "linkage"))
  const [sortBy, setSortBy] = useState<string>(() => readParam(searchParams, "sort") || "channels_desc")
  const [keyword, setKeyword] = useState(() => readParam(searchParams, "q"))
  const [debouncedKeyword, setDebouncedKeyword] = useState(() => readParam(searchParams, "q"))
  const [vendorSelectOpen, setVendorSelectOpen] = useState(false)
  const [moreFiltersOpen, setMoreFiltersOpen] = useState(false)

  const [page, setPage] = useState(1)
  const [pageSize, setPageSize] = useState(30)
  const [expandedKeys, setExpandedKeys] = useState<Set<string>>(() => new Set())

  const [aggRows, setAggRows] = useState<AggregatedUpstreamModel[]>([])
  const [detailRows, setDetailRows] = useState<EnrichedUpstreamModelOffer[]>([])
  const [changeRows, setChangeRows] = useState<UpstreamModelChangeItem[]>([])
  const [loadedViews, setLoadedViews] = useState<Record<ModelPlazaViewMode, boolean>>({
    aggregated: false,
    detail: false,
    changes: false,
  })
  const [changeTabCounts, setChangeTabCounts] = useState<ModelPlazaDiffSummary | null>(null)
  const [total, setTotal] = useState(0)

  const loadSeqRef = useRef(0)
  const loadAbortRef = useRef<AbortController | null>(null)
  const groupsSeqRef = useRef(0)
  const groupsAbortRef = useRef<AbortController | null>(null)

  const [groups, setGroups] = useState<GroupSummary[]>([])
  const [vendors, setVendors] = useState<VendorSummary[]>([])
  const [categories, setCategories] = useState<FacetSummary[]>([])
  const [billings, setBillings] = useState<FacetSummary[]>([])
  const [distinctModels, setDistinctModels] = useState(0)
  const [totalOffers, setTotalOffers] = useState(0)
  const [linkedModels, setLinkedModels] = useState(0)
  const [opportunityModels, setOpportunityModels] = useState(0)
  const [mismatchModels, setMismatchModels] = useState(0)
  const [mismatchOffers, setMismatchOffers] = useState(0)
  const [localRefCount, setLocalRefCount] = useState(0)
  const [activeChangeCounts, setActiveChangeCounts] = useState<ModelPlazaDiffSummary>({
    added: 0,
    price_up: 0,
    price_down: 0,
    changed: 0,
    removed: 0,
  })
  const [lastSyncAt, setLastSyncAt] = useState<string | null>(null)
  const [autoSync, setAutoSync] = useState<AutoSyncState | null>(null)
  const [loading, setLoading] = useState(true)
  const [syncing, setSyncing] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const [calculatorOpen, setCalculatorOpen] = useState(false)
  const [calculatorRow, setCalculatorRow] = useState<EnrichedUpstreamModelOffer | null>(null)
  const calculatorSource = useMemo(
    () => (calculatorRow ? calculatorSourceOf(calculatorRow) : null),
    [calculatorRow],
  )
  const openCalculator = useCallback((offer?: EnrichedUpstreamModelOffer) => {
    setCalculatorRow(offer ?? null)
    setCalculatorOpen(true)
  }, [])
  const [pricingSyncOpen, setPricingSyncOpen] = useState(false)
  const [pricingSyncSource, setPricingSyncSource] = useState<ModelPricingSyncSource | null>(null)
  const openPricingSync = useCallback(
    (offer?: EnrichedUpstreamModelOffer) => {
      if (offer) {
        setPricingSyncSource({
          channelId: offer.ChannelID,
          upstreamGroup: offer.GroupName,
          modelName: offer.ModelName,
        })
      } else {
        setPricingSyncSource({
          channelId: channelID || undefined,
          upstreamGroup: group || undefined,
        })
      }
      setPricingSyncOpen(true)
    },
    [channelID, group],
  )

  const loadGroups = useCallback(async () => {
    groupsAbortRef.current?.abort()
    const controller = new AbortController()
    groupsAbortRef.current = controller
    const seq = ++groupsSeqRef.current
    const query = channelID ? `?channel_id=${channelID}` : ""
    try {
      const res = await apiFetch<GroupsResponse>(`/ohlao/upstream-models/groups${query}`, {
        signal: controller.signal,
      })
      if (controller.signal.aborted || seq !== groupsSeqRef.current) return
      setGroups(res.groups ?? [])
      setVendors(res.vendors ?? [])
      setCategories(res.categories ?? [])
      setBillings(res.billings ?? [])
      setDistinctModels(res.distinctModels ?? 0)
      setTotalOffers(res.totalOffers ?? (res.groups ?? []).reduce((sum, item) => sum + Number(item.models), 0))
      setLinkedModels(res.linkedModels ?? 0)
      setOpportunityModels(res.opportunityModels ?? 0)
      setMismatchModels(res.mismatchModels ?? 0)
      setMismatchOffers(res.mismatchOffers ?? 0)
      setLocalRefCount(res.localRefCount ?? 0)
      setActiveChangeCounts(
        res.changeCounts ?? { added: 0, price_up: 0, price_down: 0, changed: 0, removed: 0 },
      )
      setLastSyncAt(res.lastSyncAt ?? null)
      setAutoSync(res.autoSync ?? null)
    } catch (err) {
      if ((err as Error)?.name === "AbortError" || controller.signal.aborted || seq !== groupsSeqRef.current) return
      setGroups([])
      setVendors([])
      setCategories([])
      setBillings([])
      setDistinctModels(0)
      setTotalOffers(0)
    }
  }, [channelID])

  useEffect(() => {
    if (keyword === "") {
      setDebouncedKeyword("")
      return
    }
    const timer = window.setTimeout(() => {
      setDebouncedKeyword(keyword)
    }, 220)
    return () => window.clearTimeout(timer)
  }, [keyword])

  useEffect(() => {
    const next = new URLSearchParams()
    if (viewMode !== "aggregated") next.set("view", viewMode)
    if (channelID) next.set("channel_id", channelID)
    if (group) next.set("group", group)
    if (vendor) next.set("vendor", vendor)
    if (category) next.set("category", category)
    if (billing) next.set("billing", billing)
    if (changeFilter) next.set("change", changeFilter)
    if (priceCheckFilter) next.set("price_check", priceCheckFilter)
    if (linkageFilter) next.set("linkage", linkageFilter)
    if (sortBy && sortBy !== "channels_desc") next.set("sort", sortBy)
    if (debouncedKeyword.trim()) next.set("q", debouncedKeyword.trim())
    if (next.toString() !== searchParams.toString()) {
      setSearchParams(next, { replace: true })
    }
  }, [
    viewMode,
    channelID,
    group,
    vendor,
    category,
    billing,
    changeFilter,
    priceCheckFilter,
    linkageFilter,
    sortBy,
    debouncedKeyword,
    searchParams,
    setSearchParams,
  ])

  const loadData = useCallback(async () => {
    loadAbortRef.current?.abort()
    const controller = new AbortController()
    loadAbortRef.current = controller
    const seq = ++loadSeqRef.current
    const targetView = viewMode

    setLoading(true)
    setError(null)
    try {
      const params = new URLSearchParams()
      if (channelID) params.set("channel_id", channelID)
      if (debouncedKeyword.trim()) params.set("q", debouncedKeyword.trim())
      params.set("limit", String(pageSize))
      params.set("offset", String((page - 1) * pageSize))

      if (targetView === "changes") {
        if (changeFilter && changeFilter !== "any") {
          params.set("change_type", changeFilter)
        }
        const res = await apiFetch<{
          items: UpstreamModelChangeItem[]
          total: number
          counts?: ModelPlazaDiffSummary
        }>(`/ohlao/upstream-models/changes?${params.toString()}`, { signal: controller.signal })
        if (seq !== loadSeqRef.current) return
        setChangeRows(res.items ?? [])
        setTotal(res.total ?? 0)
        if (res.counts) setChangeTabCounts(res.counts)
        setLoadedViews((prev) => (prev.changes ? prev : { ...prev, changes: true }))
      } else {
        if (group) params.set("group", group)
        if (vendor) params.set("vendor", vendor)
        if (category) params.set("category", category)
        if (billing) params.set("billing", billing)
        if (changeFilter) params.set("change", changeFilter)
        if (priceCheckFilter) params.set("price_check", priceCheckFilter)
        if (linkageFilter) params.set("linkage", linkageFilter)
        if (sortBy) params.set("sort", sortBy)

        if (targetView === "aggregated") {
          const res = await apiFetch<{
            items: AggregatedUpstreamModel[]
            total: number
          }>(`/ohlao/upstream-models/aggregated?${params.toString()}`, { signal: controller.signal })
          if (seq !== loadSeqRef.current) return
          setAggRows(res.items ?? [])
          setTotal(res.total ?? 0)
          setLoadedViews((prev) => (prev.aggregated ? prev : { ...prev, aggregated: true }))
        } else {
          const res = await apiFetch<{
            items: EnrichedUpstreamModelOffer[]
            total: number
          }>(`/ohlao/upstream-models?${params.toString()}`, { signal: controller.signal })
          if (seq !== loadSeqRef.current) return
          setDetailRows(res.items ?? [])
          setTotal(res.total ?? 0)
          setLoadedViews((prev) => (prev.detail ? prev : { ...prev, detail: true }))
        }
      }
    } catch (err) {
      if ((err as Error)?.name === "AbortError" || controller.signal.aborted || seq !== loadSeqRef.current) {
        return
      }
      setError(err instanceof Error ? err.message : "加载上游模型广场数据失败")
    } finally {
      if (seq === loadSeqRef.current) {
        setLoading(false)
      }
    }
  }, [
    viewMode,
    channelID,
    group,
    vendor,
    category,
    billing,
    changeFilter,
    priceCheckFilter,
    linkageFilter,
    sortBy,
    debouncedKeyword,
    page,
    pageSize,
  ])

  useEffect(() => () => {
    loadAbortRef.current?.abort()
    groupsAbortRef.current?.abort()
  }, [])

  useEffect(() => {
    void loadGroups()
  }, [loadGroups])

  useEffect(() => {
    void loadData()
  }, [loadData])

  const handleRefreshAll = useCallback(async () => {
    await Promise.all([loadGroups(), loadData()])
  }, [loadGroups, loadData])

  const manualRefreshTick = useManualRefreshTick()
  const lastManualTickRef = useRef(manualRefreshTick)
  useEffect(() => {
    if (manualRefreshTick === lastManualTickRef.current) return
    lastManualTickRef.current = manualRefreshTick
    void handleRefreshAll()
  }, [manualRefreshTick, handleRefreshAll])

  const sync = useCallback(
    async (targetChannelIDs?: number[]) => {
      setSyncing(true)
      try {
        const idsParam =
          targetChannelIDs && targetChannelIDs.length > 0
            ? `?channel_ids=${targetChannelIDs.join(",")}`
            : channelID
              ? `?channel_ids=${channelID}`
              : ""
        const res = await apiFetch<{
          ok: number
          failed: number
          saved: number
          elapsed: string
          diff?: ModelPlazaDiffSummary
          items: Array<{ channel_name: string; models: number; error?: string }>
        }>(`/ohlao/upstream-models/sync${idsParam}`, { method: "POST" })
        const failedNames = (res.items ?? [])
          .filter((item) => item.error)
          .map((item) => `${item.channel_name}: ${item.error}`)
        const diffParts = [
          res.diff?.added ? `新增 ${res.diff.added}` : "",
          res.diff?.price_up ? `涨价 ${res.diff.price_up}` : "",
          res.diff?.price_down ? `降价 ${res.diff.price_down}` : "",
          res.diff?.changed ? `变更 ${res.diff.changed}` : "",
          res.diff?.removed ? `下架 ${res.diff.removed}` : "",
        ].filter(Boolean)
        const diffDesc = diffParts.length ? `${diffParts.join(" · ")} · 耗时 ${res.elapsed}` : `无价格/清单异动 · 耗时 ${res.elapsed}`
        if (res.failed > 0) {
          toast.warning(`同步完成 ${res.ok} 个渠道，失败 ${res.failed} 个`, {
            description: failedNames.slice(0, 3).join(" / "),
          })
        } else {
          toast.success(`已同步 ${res.ok} 个渠道，写入 ${res.saved} 条报价`, {
            description: diffDesc,
          })
        }
        await Promise.all([loadGroups(), loadData()])
      } catch (err) {
        toast.error(err instanceof Error ? err.message : "抓取上游模型广场失败")
      } finally {
        setSyncing(false)
      }
    },
    [channelID, loadData, loadGroups],
  )

  const resetFilters = useCallback(() => {
    setChannelID("")
    setGroup("")
    setVendor("")
    setCategory("")
    setBilling("")
    setChangeFilter("")
    setPriceCheckFilter("")
    setLinkageFilter("")
    setKeyword("")
    setDebouncedKeyword("")
    setSortBy("channels_desc")
    setExpandedKeys(new Set())
    setPage(1)
  }, [])

  const toggleExpand = useCallback((modelKey: string) => {
    setExpandedKeys((prev) => {
      const next = new Set(prev)
      if (next.has(modelKey)) next.delete(modelKey)
      else next.add(modelKey)
      return next
    })
  }, [])

  const inspectModelFromChange = useCallback((modelName: string) => {
    setViewMode("aggregated")
    setChangeFilter("")
    setPriceCheckFilter("")
    setLinkageFilter("")
    setKeyword(modelName)
    setDebouncedKeyword(modelName)
    setPage(1)
    setExpandedKeys(new Set([modelName.toLowerCase()]))
  }, [])

  const pageCommands = useMemo<PageContextCommand[]>(
    () => [
      {
        id: "model-plaza-sync",
        title: "立即抓取上游模型广场",
        subtitle: "拉取上游标准价与分组倍率，自动对照官价并检测涨跌与下架",
        keywords: "sync fetch 抓取 上游模型广场 同步 刷新",
        icon: Download,
        action: () => void sync(),
      },
      {
        id: "model-plaza-filter-mismatch",
        title: "仅看偏离官价的上游模型",
        subtitle: "标红筛选出上游标准价与我方/官方标准价不一致的模型",
        keywords: "mismatch official 偏离 官价 标红 暗涨 国模",
        icon: AlertTriangle,
        action: () => {
          setViewMode("aggregated")
          setPriceCheckFilter("mismatch")
          setSortBy("mismatch_first")
          setPage(1)
        },
      },
      {
        id: "model-plaza-view-changes",
        title: "查看近期异动流水（含下架）",
        subtitle: "按颜色核查近 14 天新增、涨价、降价与下架模型",
        keywords: "changes diff price up down 异动 变更 涨价 降价 新增 下架",
        icon: Activity,
        action: () => {
          setViewMode("changes")
          setPage(1)
        },
      },
      {
        id: "model-plaza-filter-opportunity",
        title: "仅看最优倍率未接入机会模型",
        subtitle: "筛选最低等效倍率分组尚未接入本站的潜在省钱模型",
        keywords: "opportunity unlinked 未接入 机会 套利 低价",
        icon: Sparkles,
        action: () => {
          setViewMode("aggregated")
          setLinkageFilter("opportunity")
          setPage(1)
        },
      },
    ],
    [sync],
  )
  usePageCommands("model-plaza", pageCommands)

  const groupOptions = useMemo(() => {
    const seen = new Map<string, number>()
    for (const item of groups) {
      if (!item.group_name) continue
      seen.set(item.group_name, (seen.get(item.group_name) ?? 0) + Number(item.models))
    }
    return [...seen.entries()].sort((a, b) => a[0].localeCompare(b[0]))
  }, [groups])

  const channelCount = useMemo(() => new Set(groups.map((item) => item.channel_id)).size, [groups])
  const totalActiveChanges = totalChangesOf(activeChangeCounts)
  const displayChangeCounts = viewMode === "changes" && changeTabCounts ? changeTabCounts : activeChangeCounts
  const hasActiveFilters =
    viewMode === "changes"
      ? Boolean(channelID || changeFilter || keyword.trim())
      : Boolean(
          channelID ||
            group ||
            vendor ||
            category ||
            billing ||
            changeFilter ||
            priceCheckFilter ||
            linkageFilter ||
            keyword.trim() ||
            sortBy !== "channels_desc",
        )

  const topVendorsHint = useMemo(() => {
    const names = vendors
      .slice(0, 2)
      .map((v) => v.vendor)
      .filter(Boolean)
    if (!names.length) return "等待抓取识别"
    return vendors.length > 2 ? `${names.join(" / ")} 等` : names.join(" / ")
  }, [vendors])

  const failedErrorEntries = useMemo(() => {
    const raw = autoSync?.lastError?.trim()
    if (!raw) return []
    return raw
      .split(/\s*(?:;|；|\n|\s+\/\s+)\s*/)
      .map((item) => item.trim())
      .filter(Boolean)
  }, [autoSync?.lastError])

  const failedChannelIDs = useMemo(() => {
    if (failedErrorEntries.length === 0) return []
    const list = channels.data ?? []
    const ids = new Set<number>()
    for (const entry of failedErrorEntries) {
      const prefix = entry.split(/[:：]/)[0]?.trim().toLowerCase()
      for (const ch of list) {
        const nameLower = ch.name.trim().toLowerCase()
        if (!nameLower) continue
        if (prefix === nameLower || entry.toLowerCase().startsWith(nameLower + ":") || entry.toLowerCase().startsWith(nameLower + "：")) {
          ids.add(ch.id)
        }
      }
    }
    return [...ids]
  }, [failedErrorEntries, channels.data])

  const secondaryFilterCount = useMemo(
    () => [category, billing, linkageFilter].filter(Boolean).length,
    [category, billing, linkageFilter],
  )

  const activeFilterChips = useMemo(() => {
    const chips: Array<{ id: string; label: string; onClear: () => void }> = []
    if (channelID) {
      const chName = (channels.data ?? []).find((item) => String(item.id) === channelID)?.name || `渠道 #${channelID}`
      chips.push({
        id: "channel",
        label: `渠道：${chName}`,
        onClear: () => {
          setChannelID("")
          setGroup("")
          setPage(1)
        },
      })
    }
    if (viewMode !== "changes") {
      if (group) {
        chips.push({
          id: "group",
          label: `分组：${group}`,
          onClear: () => {
            setGroup("")
            setPage(1)
          },
        })
      }
      if (vendor) {
        chips.push({
          id: "vendor",
          label: `厂商：${vendor}`,
          onClear: () => {
            setVendor("")
            setPage(1)
          },
        })
      }
      if (priceCheckFilter) {
        chips.push({
          id: "price_check",
          label: `官价态：${PRICE_CHECK_LABELS[priceCheckFilter] ?? priceCheckFilter}`,
          onClear: () => {
            setPriceCheckFilter("")
            setPage(1)
          },
        })
      }
      if (category) {
        chips.push({
          id: "category",
          label: `分类：${CATEGORY_LABELS[category] ?? category}`,
          onClear: () => {
            setCategory("")
            setPage(1)
          },
        })
      }
      if (billing) {
        chips.push({
          id: "billing",
          label: `计费：${BILLING_KIND_LABELS[billing] ?? billing}`,
          onClear: () => {
            setBilling("")
            setPage(1)
          },
        })
      }
      if (linkageFilter) {
        chips.push({
          id: "linkage",
          label: `接入态：${LINKAGE_LABELS[linkageFilter] ?? linkageFilter}`,
          onClear: () => {
            setLinkageFilter("")
            setPage(1)
          },
        })
      }
    }
    return chips
  }, [channelID, channels.data, viewMode, group, vendor, priceCheckFilter, category, billing, linkageFilter])

  const syncTimeIso = autoSync?.lastRunAt || lastSyncAt
  const headerStatus = (
    <>
      <span className="inline-flex items-center gap-1.5">
        <span
          className={cn(
            "inline-block size-2 rounded-full",
            autoSync?.enabled ? "bg-success" : "bg-muted-foreground/40",
          )}
        />
        {autoSync?.enabled
          ? `自动巡检${autoSync.intervalText ? ` · ${autoSync.intervalText}` : ""}`
          : "自动巡检未开启"}
      </span>
      <span>上次抓取：{syncTimeIso ? relativeTime(syncTimeIso) : "尚未抓取"}</span>
      {localRefCount > 0 ? (
        <span>官价尺：我方主站 {localRefCount} 模型（国模 1:1）</span>
      ) : (
        <span>官价尺：官方价与多渠道共识（国模 1:1）</span>
      )}
      {autoSync?.notEnabledChannels && autoSync.notEnabledChannels.length > 0 ? (
        <Popover>
          <PopoverTrigger asChild>
            <button
              type="button"
              className="inline-flex cursor-pointer items-center gap-1 ops-radius border border-border/70 bg-muted/40 px-2 py-0.5 text-xs text-muted-foreground transition-colors hover:bg-[var(--ops-state-hover)] hover:text-foreground"
            >
              已跳过 {autoSync.notEnabledChannels.length} 个未开启广场
            </button>
          </PopoverTrigger>
          <PopoverContent align="start" className="w-80 space-y-2 p-3 text-xs">
            <div className="font-medium text-foreground">已自动跳过未开启模型广场的上游</div>
            <p className="text-muted-foreground">以下上游未暴露模型广场接口，巡检时自动跳过且不计入失败：</p>
            <div className="flex flex-wrap gap-1">
              {autoSync.notEnabledChannels.map((name) => (
                <Badge key={name} variant="secondary" className="ops-radius text-[0.7rem] font-normal">
                  {name}
                </Badge>
              ))}
            </div>
          </PopoverContent>
        </Popover>
      ) : null}
      {failedErrorEntries.length > 0 ? (
        <Popover>
          <PopoverTrigger asChild>
            <button
              type="button"
              className="inline-flex cursor-pointer items-center gap-1 ops-radius border border-warning/40 bg-warning/10 px-2 py-0.5 text-xs font-medium text-warning transition-colors hover:bg-warning/15"
            >
              <AlertTriangle className="size-3 shrink-0" />
              部分失败（{failedErrorEntries.length}）· 查看详情
            </button>
          </PopoverTrigger>
          <PopoverContent align="start" className="w-96 space-y-2.5 p-3 text-xs">
            <div className="flex items-center justify-between gap-2">
              <span className="font-medium text-foreground">上次抓取异常明细</span>
              <span className="text-[0.7rem] text-muted-foreground">{failedErrorEntries.length} 项</span>
            </div>
            <ul className="max-h-48 space-y-1.5 overflow-y-auto pr-1">
              {failedErrorEntries.map((entry, idx) => (
                <li
                  key={`${idx}-${entry.slice(0, 24)}`}
                  className="ops-radius border border-warning/30 bg-warning/5 px-2 py-1.5 break-all text-foreground/90"
                >
                  {entry}
                </li>
              ))}
            </ul>
            <div className="flex items-center justify-end gap-1.5 border-t border-border/60 pt-2">
              {failedChannelIDs.length > 0 ? (
                <Button
                  type="button"
                  size="sm"
                  className="h-7 gap-1 ops-radius px-2.5 text-xs"
                  disabled={syncing}
                  onClick={() => void sync(failedChannelIDs)}
                >
                  <RefreshCw className={cn("size-3", syncing && "animate-spin")} />
                  仅重抓失败渠道（{failedChannelIDs.length}）
                </Button>
              ) : null}
              <Button
                type="button"
                variant="outline"
                size="sm"
                className="h-7 ops-radius px-2.5 text-xs"
                disabled={syncing}
                onClick={() => void sync()}
              >
                重抓全部
              </Button>
            </div>
          </PopoverContent>
        </Popover>
      ) : null}
    </>
  )

  const quickPills = useMemo(
    () =>
      viewMode === "changes"
        ? [
            { id: "", label: "全部异动", count: totalChangesOf(displayChangeCounts), tone: undefined },
            { id: "price_up", label: "涨价", count: displayChangeCounts.price_up, tone: "text-danger" },
            { id: "price_down", label: "降价", count: displayChangeCounts.price_down, tone: "text-success" },
            { id: "added", label: "新增", count: displayChangeCounts.added, tone: "text-brand" },
            { id: "changed", label: "配置变更", count: displayChangeCounts.changed, tone: "text-warning" },
            { id: "removed", label: "已下架", count: displayChangeCounts.removed, tone: "text-danger" },
          ]
        : [
            { id: "", label: "全部", count: viewMode === "aggregated" ? distinctModels : totalOffers, tone: undefined },
            {
              id: "any",
              label: "近 72h 异动",
              count:
                activeChangeCounts.added +
                activeChangeCounts.price_up +
                activeChangeCounts.price_down +
                activeChangeCounts.changed,
              tone: activeChangeCounts.price_up > 0 ? "text-danger" : "text-brand",
            },
            { id: "price_up", label: "涨价", count: activeChangeCounts.price_up, tone: "text-danger" },
            { id: "price_down", label: "降价", count: activeChangeCounts.price_down, tone: "text-success" },
            { id: "added", label: "新增", count: activeChangeCounts.added, tone: "text-brand" },
          ],
    [viewMode, displayChangeCounts, distinctModels, totalOffers, activeChangeCounts],
  )

  const activeRowsEmpty =
    viewMode === "aggregated"
      ? aggRows.length === 0
      : viewMode === "detail"
        ? detailRows.length === 0
        : changeRows.length === 0
  const isViewFirstLoading = loading && !loadedViews[viewMode] && activeRowsEmpty && !error
  const isRevalidating = loading && !isViewFirstLoading

  return (
    <div className="space-y-4">
      <PageHeader
        icon={<Boxes className="size-4" />}
        title="上游模型广场"
        filters={
          sub2Enabled ? (
            <RouteViewTabs
              ariaLabel="上游模型与核验视图切换"
              activePath="/channels/models"
              items={[
                { to: "/channels/models", label: "模型与比价", icon: Boxes },
                { to: "/channels/pricing", label: "实扣成本核验", icon: Coins },
              ]}
            />
          ) : undefined
        }
        status={headerStatus}
        onRefresh={() => void handleRefreshAll()}
        refreshing={loading}
        actions={
          <>
            {sub2Enabled ? (
              <Button
                type="button"
                variant="outline"
                size="sm"
                className="h-8 gap-1.5 ops-radius text-xs"
                onClick={() => openPricingSync()}
                disabled={groups.length === 0}
              >
                <SlidersHorizontal className="size-3.5" />
                同步基准价
              </Button>
            ) : null}
            <Button
              type="button"
              variant="outline"
              size="sm"
              className="h-8 gap-1.5 ops-radius text-xs"
              onClick={() => openCalculator()}
            >
              <Calculator className="size-3.5" />
              媒体计价
            </Button>
            <Button
              type="button"
              size="sm"
              className="h-8 gap-1.5 ops-radius text-xs"
              onClick={() => void sync()}
              disabled={syncing}
            >
              <Download className={cn("size-3.5", syncing && "animate-bounce")} />
              {syncing ? "抓取中…" : "抓取上游广场"}
            </Button>
          </>
        }
      />

      {!isMainInstance ? (
        <div className="ops-radius border border-brand/25 bg-brand/5 px-3 py-2 text-xs text-muted-foreground">
          仅统计当前主站的上游报价、价格异动与密钥关联。
        </div>
      ) : null}

      <div className="grid grid-cols-2 gap-2.5 sm:grid-cols-3 lg:grid-cols-6">
        <KpiMetricCard
          label="聚合模型"
          value={distinctModels}
          hint={`共 ${totalOffers} 条渠道报价`}
          icon={<Layers className="size-3.5 text-brand" />}
          title="点击查看全部聚合模型并重置筛选"
          active={viewMode === "aggregated" && !hasActiveFilters}
          onClick={() => {
            setViewMode("aggregated")
            resetFilters()
          }}
        />
        <KpiMetricCard
          label="覆盖渠道 / 分组"
          value={channelCount}
          hint={`${groupOptions.length} 个上游分组`}
          icon={<Boxes className="size-3.5" />}
          title="点击按渠道与分组明细查看全部报价"
          active={viewMode === "detail" && !priceCheckFilter && !linkageFilter && !changeFilter}
          onClick={() => {
            setViewMode((prev) => (prev === "detail" ? "aggregated" : "detail"))
            setChangeFilter("")
            setPriceCheckFilter("")
            setLinkageFilter("")
            setPage(1)
          }}
        />
        <KpiMetricCard
          label="偏离官价"
          value={mismatchModels}
          tone={mismatchModels > 0 ? "danger" : "default"}
          hint={mismatchOffers > 0 ? `涉及 ${mismatchOffers} 条报价` : "全部标准价与官价一致"}
          icon={<AlertTriangle className={cn("size-3.5", mismatchModels > 0 ? "text-danger" : "text-muted-foreground")} />}
          title="点击筛选标准价与基准官价不一致的模型"
          active={viewMode !== "changes" && priceCheckFilter === "mismatch"}
          onClick={() => {
            const nextMismatch = viewMode !== "changes" && priceCheckFilter === "mismatch" ? "" : "mismatch"
            if (viewMode === "changes") setViewMode("aggregated")
            setPriceCheckFilter(nextMismatch)
            setChangeFilter("")
            setSortBy(nextMismatch ? "mismatch_first" : "channels_desc")
            setPage(1)
          }}
        />
        <KpiMetricCard
          label="已接入本站"
          value={linkedModels}
          tone="brand"
          hint={opportunityModels > 0 ? `${opportunityModels} 待接入` : "全模型已接入"}
          progressPercent={distinctModels > 0 ? (linkedModels / distinctModels) * 100 : null}
          icon={<CheckCircle2 className="size-3.5 text-success" />}
          title={
            opportunityModels > 0
              ? `点击筛选已接入本站的模型（另有 ${opportunityModels} 个最优模型未接入）`
              : "点击筛选已接入本站的模型"
          }
          active={viewMode !== "changes" && linkageFilter === "linked"}
          onClick={() => {
            const nextLinkage = viewMode !== "changes" && linkageFilter === "linked" ? "" : "linked"
            if (viewMode === "changes") setViewMode("aggregated")
            setLinkageFilter(nextLinkage)
            setChangeFilter("")
            setPage(1)
          }}
        />
        <KpiMetricCard
          label="覆盖厂商"
          value={vendors.length}
          hint={vendor ? `当前筛选：${vendor}` : topVendorsHint}
          icon={<Tags className="size-3.5" />}
          title="点击打开厂商下拉框按厂商筛选"
          active={Boolean(vendor)}
          onClick={() => {
            if (viewMode === "changes") {
              setViewMode("aggregated")
              setPage(1)
              window.setTimeout(() => setVendorSelectOpen(true), 60)
            } else {
              setVendorSelectOpen((prev) => !prev)
            }
          }}
        />
        <KpiMetricCard
          label="近 72h 异动"
          value={totalActiveChanges}
          tone={
            activeChangeCounts.price_up > 0
              ? "danger"
              : activeChangeCounts.price_down > 0 || activeChangeCounts.added > 0
                ? "success"
                : "default"
          }
          hint={
            totalActiveChanges > 0
              ? `涨${activeChangeCounts.price_up} 降${activeChangeCounts.price_down} 增${activeChangeCounts.added} 删${activeChangeCounts.removed}`
              : "近期价格与清单稳定"
          }
          icon={
            <TrendingUp
              className={cn(
                "size-3.5",
                activeChangeCounts.price_up > 0 ? "text-danger" : "text-success",
              )}
            />
          }
          title={
            totalActiveChanges > 0
              ? `点击查看近 14 天异动流水（涨价 ${activeChangeCounts.price_up} · 降价 ${activeChangeCounts.price_down} · 新增 ${activeChangeCounts.added} · 下架 ${activeChangeCounts.removed}）`
              : "点击查看近 14 天新增、涨跌与下架异动流水"
          }
          active={viewMode === "changes"}
          onClick={() => {
            setViewMode((prev) => (prev === "changes" ? "aggregated" : "changes"))
            setChangeFilter("")
            setPriceCheckFilter("")
            setLinkageFilter("")
            setPage(1)
          }}
        />
      </div>

      {error ? (
        <ErrorAlert
          title="读取上游模型广场失败"
          message={error}
          onRetry={() => void handleRefreshAll()}
          retrying={loading}
        />
      ) : null}

      <Card className="ops-surface gap-0 ops-panel-radius border py-0 shadow-none">
        <CardHeader className="flex flex-col gap-2.5 border-b border-border/60 px-4 py-3 2xl:flex-row 2xl:items-center 2xl:justify-between">
          <div className="flex shrink-0 items-center gap-3">
            <CardTitle className="sr-only">上游模型标准价对照与异动视图</CardTitle>
            <Segmented<ModelPlazaViewMode>
              ariaLabel="上游模型广场视图切换"
              className="shrink-0 whitespace-nowrap"
              value={viewMode}
              onValueChange={(next) => {
                setViewMode(next)
                setPage(1)
                if (next === "detail" && !DETAIL_VALID_SORTS.has(sortBy)) {
                  setSortBy("channels_desc")
                }
                if (next === "changes" && changeFilter === "any") {
                  setChangeFilter("")
                }
              }}
              options={[
                { value: "aggregated", label: `按模型聚合 (${distinctModels})`, icon: <Layers className="size-3.5" /> },
                { value: "detail", label: `渠道明细 (${totalOffers})`, icon: <ListFilter className="size-3.5" /> },
                { value: "changes", label: `近期异动 (${totalActiveChanges})`, icon: <Activity className="size-3.5" /> },
              ]}
            />
          </div>

          <div className="flex flex-wrap items-center gap-1.5">
            {quickPills.map((pill) => {
              const active =
                changeFilter === pill.id &&
                (pill.id !== "" || (priceCheckFilter === "" && linkageFilter === ""))
              return (
                <button
                  key={pill.id || "all"}
                  type="button"
                  onClick={() => {
                    setChangeFilter(pill.id)
                    if (pill.id === "") {
                      setPriceCheckFilter("")
                      setLinkageFilter("")
                    }
                    setPage(1)
                  }}
                  className={cn(
                    "inline-flex cursor-pointer items-center gap-1.5 ops-radius border px-2.5 py-1 text-xs transition-colors",
                    active
                      ? "border-brand/50 bg-brand/10 font-medium text-foreground"
                      : "border-border/70 bg-background/60 text-muted-foreground hover:bg-[var(--ops-state-hover)] hover:text-foreground",
                  )}
                >
                  <span>{pill.label}</span>
                  <span className={cn("font-semibold tabular-nums", pill.tone)}>{pill.count}</span>
                </button>
              )
            })}
            {viewMode !== "changes" ? (
              <button
                type="button"
                onClick={() => {
                  setPriceCheckFilter((prev) => (prev === "mismatch" ? "" : "mismatch"))
                  setPage(1)
                }}
                className={cn(
                  "inline-flex cursor-pointer items-center gap-1.5 ops-radius border px-2.5 py-1 text-xs transition-colors",
                  priceCheckFilter === "mismatch"
                    ? "border-danger/50 bg-danger/12 font-medium text-danger"
                    : "border-border/70 bg-background/60 text-muted-foreground hover:bg-[var(--ops-state-hover)] hover:text-foreground",
                )}
              >
                <AlertTriangle className="size-3 text-danger" />
                <span>偏离官价</span>
                <span className="font-semibold text-danger tabular-nums">
                  {viewMode === "aggregated" ? mismatchModels : mismatchOffers}
                </span>
              </button>
            ) : null}
            {viewMode === "aggregated" ? (
              <button
                type="button"
                onClick={() => {
                  setLinkageFilter((prev) => (prev === "opportunity" ? "" : "opportunity"))
                  setPage(1)
                }}
                className={cn(
                  "inline-flex cursor-pointer items-center gap-1.5 ops-radius border px-2.5 py-1 text-xs transition-colors",
                  linkageFilter === "opportunity"
                    ? "border-brand/50 bg-brand/12 font-medium text-brand"
                    : "border-border/70 bg-background/60 text-muted-foreground hover:bg-[var(--ops-state-hover)] hover:text-foreground",
                )}
              >
                <Sparkles className="size-3 text-brand" />
                <span>最优未接入</span>
                <span className="font-semibold text-brand tabular-nums">{opportunityModels}</span>
              </button>
            ) : null}
          </div>
        </CardHeader>

        <CardContent className="space-y-3 px-4 py-3">
          <div className="flex flex-wrap items-center gap-1.5">
            <Select
              value={channelID || ALL_VALUE}
              onValueChange={(val) => {
                setChannelID(val === ALL_VALUE ? "" : val)
                setGroup("")
                setPage(1)
              }}
            >
              <SelectTrigger size="sm" className="h-8 min-w-[104px] ops-radius bg-background text-xs" aria-label="按上游渠道筛选">
                <SelectValue placeholder="全部渠道" />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value={ALL_VALUE}>全部渠道</SelectItem>
                {(channels.data ?? []).map((ch) => (
                  <SelectItem key={ch.id} value={String(ch.id)}>
                    {ch.name}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>

            {viewMode !== "changes" ? (
              <>
                <Select
                  value={group || ALL_VALUE}
                  onValueChange={(val) => {
                    setGroup(val === ALL_VALUE ? "" : val)
                    setPage(1)
                  }}
                >
                  <SelectTrigger size="sm" className="h-8 max-w-[168px] min-w-[108px] ops-radius bg-background text-xs" aria-label="按上游分组筛选">
                    <SelectValue placeholder="全部分组" />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value={ALL_VALUE}>全部分组</SelectItem>
                    {groupOptions.map(([name, count]) => (
                      <SelectItem key={name} value={name}>
                        {name}（{count}）
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>

                <Select
                  open={vendorSelectOpen}
                  onOpenChange={setVendorSelectOpen}
                  value={vendor || ALL_VALUE}
                  onValueChange={(val) => {
                    setVendor(val === ALL_VALUE ? "" : val)
                    setPage(1)
                  }}
                >
                  <SelectTrigger size="sm" className="h-8 min-w-[98px] ops-radius bg-background text-xs" aria-label="按厂商筛选">
                    <SelectValue placeholder="全部厂商" />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value={ALL_VALUE}>全部厂商</SelectItem>
                    {vendors.map((item) => (
                      <SelectItem key={item.vendor} value={item.vendor}>
                        {item.vendor}（{item.distinct_models ?? item.models}）
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>

                <Select
                  value={priceCheckFilter || ALL_VALUE}
                  onValueChange={(val) => {
                    setPriceCheckFilter(val === ALL_VALUE ? "" : val)
                    setPage(1)
                  }}
                >
                  <SelectTrigger size="sm" className="h-8 min-w-[108px] ops-radius bg-background text-xs" aria-label="按官价核验状态筛选">
                    <SelectValue placeholder="全部官价态" />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value={ALL_VALUE}>全部官价态</SelectItem>
                    <SelectItem value="mismatch">偏离官价（标红）</SelectItem>
                    <SelectItem value="default_official">未单标（默认官价）</SelectItem>
                    <SelectItem value="cn_model">仅看国产模型</SelectItem>
                  </SelectContent>
                </Select>

                <Select
                  value={sortBy}
                  onValueChange={(val) => {
                    setSortBy(val)
                    setPage(1)
                  }}
                >
                  <SelectTrigger size="sm" className="h-8 min-w-[126px] ops-radius bg-background text-xs" aria-label="排序方式">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent align="end">
                    {viewMode === "aggregated" ? (
                      <>
                        <SelectItem value="channels_desc">多渠道覆盖优先</SelectItem>
                        <SelectItem value="mismatch_first">偏离官价优先</SelectItem>
                        <SelectItem value="ratio_asc">最低等效倍率优先</SelectItem>
                        <SelectItem value="spread_desc">跨渠道价差优先</SelectItem>
                        <SelectItem value="changed_first">最新异动优先</SelectItem>
                        <SelectItem value="name_asc">模型名 A-Z</SelectItem>
                      </>
                    ) : (
                      <>
                        <SelectItem value="channels_desc">渠道 / 分组默认</SelectItem>
                        <SelectItem value="mismatch_first">偏离官价优先</SelectItem>
                        <SelectItem value="ratio_asc">等效倍率由低到高</SelectItem>
                        <SelectItem value="changed_first">最新异动优先</SelectItem>
                      </>
                    )}
                  </SelectContent>
                </Select>

                <Popover open={moreFiltersOpen} onOpenChange={setMoreFiltersOpen}>
                  <PopoverTrigger asChild>
                    <Button
                      type="button"
                      variant={secondaryFilterCount > 0 ? "secondary" : "outline"}
                      size="sm"
                      className="h-8 gap-1.5 ops-radius text-xs"
                    >
                      <SlidersHorizontal className="size-3.5" />
                      更多筛选
                      {secondaryFilterCount > 0 ? (
                        <Badge
                          variant="default"
                          className="h-4 min-w-4 ops-badge-radius px-1 ops-text-2xs leading-none"
                        >
                          {secondaryFilterCount}
                        </Badge>
                      ) : null}
                    </Button>
                  </PopoverTrigger>
                  <PopoverContent align="start" className="w-72 space-y-3 p-3">
                    <div className="flex items-center justify-between">
                      <span className="text-xs font-medium text-foreground">高级维度筛选</span>
                      {secondaryFilterCount > 0 ? (
                        <button
                          type="button"
                          className="cursor-pointer text-xs text-muted-foreground hover:text-foreground"
                          onClick={() => {
                            setCategory("")
                            setBilling("")
                            setLinkageFilter("")
                            setPage(1)
                          }}
                        >
                          清空这 3 项
                        </button>
                      ) : null}
                    </div>
                    <div className="space-y-2">
                      <div className="space-y-1">
                        <span className="text-[0.72rem] text-muted-foreground">模型分类</span>
                        <Select
                          value={category || ALL_VALUE}
                          onValueChange={(val) => {
                            setCategory(val === ALL_VALUE ? "" : val)
                            setPage(1)
                          }}
                        >
                          <SelectTrigger size="sm" className="h-8 w-full ops-radius bg-background text-xs" aria-label="按模型分类筛选">
                            <SelectValue placeholder="全部分类" />
                          </SelectTrigger>
                          <SelectContent>
                            <SelectItem value={ALL_VALUE}>全部分类</SelectItem>
                            {categories.map((item) => (
                              <SelectItem key={item.key} value={item.key}>
                                {CATEGORY_LABELS[item.key] ?? item.key}（{item.models}）
                              </SelectItem>
                            ))}
                          </SelectContent>
                        </Select>
                      </div>
                      <div className="space-y-1">
                        <span className="text-[0.72rem] text-muted-foreground">计费方式</span>
                        <Select
                          value={billing || ALL_VALUE}
                          onValueChange={(val) => {
                            setBilling(val === ALL_VALUE ? "" : val)
                            setPage(1)
                          }}
                        >
                          <SelectTrigger size="sm" className="h-8 w-full ops-radius bg-background text-xs" aria-label="按计费方式筛选">
                            <SelectValue placeholder="全部计费" />
                          </SelectTrigger>
                          <SelectContent>
                            <SelectItem value={ALL_VALUE}>全部计费</SelectItem>
                            {billings.map((item) => (
                              <SelectItem key={item.key} value={item.key}>
                                {BILLING_KIND_LABELS[item.key] ?? item.key}（{item.models}）
                              </SelectItem>
                            ))}
                          </SelectContent>
                        </Select>
                      </div>
                      <div className="space-y-1">
                        <span className="text-[0.72rem] text-muted-foreground">本站接入态</span>
                        <Select
                          value={linkageFilter || ALL_VALUE}
                          onValueChange={(val) => {
                            setLinkageFilter(val === ALL_VALUE ? "" : val)
                            setPage(1)
                          }}
                        >
                          <SelectTrigger size="sm" className="h-8 w-full ops-radius bg-background text-xs" aria-label="按本站接入态筛选">
                            <SelectValue placeholder="全部接入态" />
                          </SelectTrigger>
                          <SelectContent>
                            <SelectItem value={ALL_VALUE}>全部接入态</SelectItem>
                            <SelectItem value="linked">已接入本站</SelectItem>
                            <SelectItem value="has_key">已有 Key 未接入</SelectItem>
                            <SelectItem value="opportunity">最优未接入</SelectItem>
                            <SelectItem value="none">尚未建 Key</SelectItem>
                          </SelectContent>
                        </Select>
                      </div>
                    </div>
                  </PopoverContent>
                </Popover>
              </>
            ) : null}

            <SearchInput
              value={keyword}
              placeholder="搜模型 / 厂商 / 渠道"
              className="w-full min-w-[164px] flex-1 sm:max-w-[220px]"
              onChange={(value) => {
                setKeyword(value)
                setPage(1)
              }}
            />

            {isRevalidating ? (
              <span className="inline-flex items-center gap-1 text-xs text-muted-foreground">
                <RefreshCw className="size-3 animate-spin" />
                更新中…
              </span>
            ) : null}

            {hasActiveFilters ? (
              <Button
                type="button"
                variant="ghost"
                size="sm"
                className="h-8 gap-1 ops-radius px-2.5 text-xs text-muted-foreground hover:text-foreground"
                onClick={resetFilters}
              >
                <RotateCcw className="size-3.5" />
                重置筛选
              </Button>
            ) : null}
          </div>

          {activeFilterChips.length > 0 ? (
            <div className="flex flex-wrap items-center gap-1.5">
              {activeFilterChips.map((chip) => (
                <span
                  key={chip.id}
                  className="inline-flex items-center gap-1 ops-radius border border-brand/30 bg-brand/8 px-2 py-0.5 text-xs text-foreground"
                >
                  <span>{chip.label}</span>
                  <button
                    type="button"
                    aria-label={`移除筛选 ${chip.label}`}
                    onClick={chip.onClear}
                    className="inline-flex size-3.5 cursor-pointer items-center justify-center rounded-full text-muted-foreground hover:bg-brand/15 hover:text-foreground"
                  >
                    <X className="size-2.5" />
                  </button>
                </span>
              ))}
            </div>
          ) : null}

          {isViewFirstLoading ? (
            <PageLoading />
          ) : viewMode === "aggregated" ? (
            aggRows.length === 0 && !loading ? (
              <EmptyState
                compact
                icon={Boxes}
                title={totalOffers === 0 ? "尚未抓取上游模型广场" : "当前筛选条件下无匹配模型"}
                description={
                  totalOffers === 0
                    ? "抓取后对照官价并关联密钥池。"
                    : "可切换上方胶囊、放宽官价核验或接入状态筛选条件查看完整列表。"
                }
                action={
                  totalOffers === 0 ? (
                    <Button type="button" size="sm" onClick={() => void sync()} disabled={syncing}>
                      立即抓取上游广场
                    </Button>
                  ) : hasActiveFilters ? (
                    <Button type="button" variant="outline" size="sm" onClick={resetFilters}>
                      重置筛选条件
                    </Button>
                  ) : undefined
                }
              />
            ) : (
              <div className={cn("transition-opacity duration-[var(--ops-dur-fast)]", isRevalidating && "pointer-events-none opacity-60")}>
                <AggregatedModelsTable
                  items={aggRows}
                  expandedKeys={expandedKeys}
                  onToggleExpand={toggleExpand}
                  onOpenCalculator={openCalculator}
                  onOpenPricingSync={openPricingSync}
                  isMainInstance={isMainInstance}
                  sub2Enabled={sub2Enabled}
                />
                <DataPagination
                  page={page}
                  pageSize={pageSize}
                  total={total}
                  pageSizeOptions={[20, 30, 50, 100]}
                  onPageChange={setPage}
                  onPageSizeChange={(next) => {
                    setPageSize(next)
                    setPage(1)
                  }}
                  itemLabel="个模型"
                />
              </div>
            )
          ) : viewMode === "detail" ? (
            detailRows.length === 0 && !loading ? (
              <EmptyState
                compact
                icon={ListFilter}
                title="当前筛选条件下无明细报价"
                description="尝试清空关键词或切换其他渠道 / 分组 / 官价态条件。"
                action={
                  hasActiveFilters ? (
                    <Button type="button" variant="outline" size="sm" onClick={resetFilters}>
                      重置筛选条件
                    </Button>
                  ) : undefined
                }
              />
            ) : (
              <div className={cn("transition-opacity duration-[var(--ops-dur-fast)]", isRevalidating && "pointer-events-none opacity-60")}>
                <DetailOffersTable
                  items={detailRows}
                  onOpenCalculator={openCalculator}
                  onOpenPricingSync={openPricingSync}
                  isMainInstance={isMainInstance}
                  sub2Enabled={sub2Enabled}
                />
                <DataPagination
                  page={page}
                  pageSize={pageSize}
                  total={total}
                  pageSizeOptions={[20, 30, 50, 100]}
                  onPageChange={setPage}
                  onPageSizeChange={(next) => {
                    setPageSize(next)
                    setPage(1)
                  }}
                  itemLabel="条报价"
                />
              </div>
            )
          ) : changeRows.length === 0 && !loading ? (
            <EmptyState
              compact
              icon={Activity}
              title={hasActiveFilters ? "当前筛选条件下无匹配异动" : "近 14 天暂无模型或价格异动"}
              description={
                hasActiveFilters
                  ? "尝试清空关键词或切换其他异动类型与渠道条件。"
                  : "上游价格/模型变动在此对照记录。"
              }
              action={
                hasActiveFilters ? (
                  <Button type="button" variant="outline" size="sm" onClick={resetFilters}>
                    重置筛选条件
                  </Button>
                ) : (
                  <Button type="button" variant="outline" size="sm" onClick={() => void sync()} disabled={syncing}>
                    立即抓取检测异动
                  </Button>
                )
              }
            />
          ) : (
            <div className={cn("transition-opacity duration-[var(--ops-dur-fast)]", isRevalidating && "pointer-events-none opacity-60")}>
              <RecentChangesTable items={changeRows} onInspectModel={inspectModelFromChange} />
              <DataPagination
                page={page}
                pageSize={pageSize}
                total={total}
                pageSizeOptions={[20, 30, 50, 100]}
                onPageChange={setPage}
                onPageSizeChange={(next) => {
                  setPageSize(next)
                  setPage(1)
                }}
                itemLabel="条异动"
              />
            </div>
          )}
        </CardContent>
      </Card>
      {calculatorOpen ? (
        <Suspense fallback={null}>
          <MediaPricingCalculatorDialog
            open={calculatorOpen}
            onOpenChange={setCalculatorOpen}
            source={calculatorSource}
            initialChannelId={channelID}
            initialGroup={group}
            initialKeyword={keyword}
          />
        </Suspense>
      ) : null}
      {pricingSyncOpen ? (
        <Suspense fallback={null}>
          <ModelPricingSyncDialog
            open={pricingSyncOpen}
            onOpenChange={setPricingSyncOpen}
            groups={groups}
            source={pricingSyncSource}
            onApplied={() => void handleRefreshAll()}
          />
        </Suspense>
      ) : null}
    </div>
  )
}

export default ModelPlazaPage
