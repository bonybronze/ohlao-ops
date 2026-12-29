import { lazy, Suspense, useCallback, useEffect, useMemo, useRef, useState, type ReactNode } from "react"
import { useNavigate, useSearchParams } from "react-router-dom"
import { toast } from "sonner"
import { AlertTriangle, ArrowUpDown, Plus, RefreshCw, Tags, Wand2 } from "lucide-react"
import { Card } from "@/components/ui/card"
import { Button } from "@/components/ui/button"
import { DataPagination } from "@/components/ui/data-pagination"
import { PageHeader } from "@/components/ui/page-header"
import { SearchInput } from "@/components/ui/search-input"
import { Skeleton } from "@/components/ui/skeleton"
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select"
import { useConfirm } from "@/components/ui/confirm-dialog"
import { useChannels, useOwnedSites, useRateChanges } from "@/lib/queries"
import { apiFetch } from "@/lib/api"
import { useOpsWorkspace } from "@/lib/ops-workspace-context"
import { usePageCommands, type PageContextCommand } from "@/lib/page-context-actions"
import { toastWithUndo } from "@/lib/undo-stack"
import { useTriggerRefresh } from "@/lib/refresh-context"
import { useManualRefresh } from "@/lib/use-manual-refresh"
import { buildManagedSites } from "@/entities/workspace"
import { money } from "@/lib/format"
import { cn, safeStorageSet } from "@/lib/utils"
import { syncAllChannelsStream, syncChannelStream, testLoginStream } from "@/lib/sync-stream"
import type { Channel, ChannelRedeemResult } from "@/lib/api-types"
import {
  CHANNEL_PAGE_SIZE_KEY,
  CHANNEL_SORT_KEY,
  channelPageSizeOptions,
  compareChannelsByMode,
  emptySyncState,
  latestChannelChanges,
  matchesChannelQuickFilter,
  matchesChannelSearch,
  parseChannelQuickFilter,
  readChannelPageSize,
  readChannelSortMode,
  type BulkSyncState,
  type ChannelQuickFilter,
  type ChannelSortMode,
  type ChannelSyncState,
} from "./channel-cards-helpers"
import { ChannelGroupsDialog } from "./channel-groups-dialog"
import { ChannelCardItem } from "./channel-card-item"

export { compareChannelsByMode, matchesChannelQuickFilter, matchesChannelSearch }
export type { ChannelQuickFilter, ChannelSortMode }

const ChannelFormDialog = lazy(() =>
  import("@/features/channels/channel-form-dialog").then((m) => ({
    default: m.ChannelFormDialog,
  })),
)
const QuickBootstrapDialog = lazy(() =>
  import("@/entities/channels/quick-bootstrap-dialog").then((m) => ({
    default: m.QuickBootstrapDialog,
  })),
)
const ChannelRedeemDialog = lazy(() =>
  import("@/features/channels/channel-redeem-dialog").then((m) => ({
    default: m.ChannelRedeemDialog,
  })),
)
const ChannelRechargeDialog = lazy(() =>
  import("@/features/channels/channel-recharge-dialog").then((m) => ({
    default: m.ChannelRechargeDialog,
  })),
)
const ChannelRechargeHistoryDialog = lazy(() =>
  import("@/features/channels/channel-recharge-history-dialog").then((m) => ({
    default: m.ChannelRechargeHistoryDialog,
  })),
)
const ChannelAPIKeysDialog = lazy(() =>
  import("@/features/channels/channel-api-keys-dialog").then((m) => ({
    default: m.ChannelAPIKeysDialog,
  })),
)


export interface ChannelCardsProps {
  channels?: Channel[]
  channelsLoading?: boolean
  channelsFetching?: boolean
  channelsError?: string | null
  scopeLabel?: string
  isMainScope?: boolean
  extraActions?: ReactNode
  onLocalRefresh?: () => Promise<unknown> | void
  onOptimisticChannelsChange?: (next: Channel[]) => void
}

export function ChannelCards({
  channels: propChannels,
  channelsLoading: propLoading,
  channelsFetching: propFetching,
  channelsError: propError,
  scopeLabel: propScopeLabel,
  isMainScope: propIsMainScope,
  extraActions,
  onLocalRefresh,
  onOptimisticChannelsChange,
}: ChannelCardsProps = {}) {
  const channelsQuery = useChannels()
  const ownedSitesQuery = useOwnedSites()
  const { selectedInstanceID, isMainInstance } = useOpsWorkspace()
  const recentChanges = useRateChanges(1, 100)
  const [searchParams] = useSearchParams()
  const urlQuery = searchParams.get("q") ?? ""
  const urlFilter = parseChannelQuickFilter(searchParams.get("filter"))

  const managedSites = useMemo(
    () => buildManagedSites(ownedSitesQuery.data ?? [], channelsQuery.data ?? []),
    [ownedSitesQuery.data, channelsQuery.data],
  )
  const selectedSite = managedSites.find((site) => site.id === selectedInstanceID) ?? managedSites[0]

  const rawChannels = propChannels ?? (selectedSite ? selectedSite.channels : channelsQuery.data ?? null)
  const channelsLoading = propLoading ?? channelsQuery.loading
  const channelsFetching = propFetching ?? channelsQuery.fetching
  const channelsError = propError !== undefined ? propError : channelsQuery.error
  const effectiveScopeLabel = propScopeLabel ?? selectedSite?.name
  const effectiveIsMainScope = propIsMainScope ?? isMainInstance

  const [optimisticMonitor, setOptimisticMonitor] = useState<Record<number, boolean>>({})
  const channels = useMemo(() => {
    if (!rawChannels) return null
    if (Object.keys(optimisticMonitor).length === 0) return rawChannels
    return rawChannels.map((c) =>
      optimisticMonitor[c.id] !== undefined ? { ...c, monitor_enabled: optimisticMonitor[c.id] } : c,
    )
  }, [rawChannels, optimisticMonitor])

  useEffect(() => {
    if (!rawChannels) return
    setOptimisticMonitor((prev) => {
      const ids = Object.keys(prev)
      if (ids.length === 0) return prev
      let changed = false
      const next = { ...prev }
      for (const rawID of ids) {
        const id = Number(rawID)
        const serverItem = rawChannels.find((c) => c.id === id)
        if (!serverItem || serverItem.monitor_enabled === prev[id]) {
          delete next[id]
          changed = true
        }
      }
      return changed ? next : prev
    })
  }, [rawChannels])

  const [page, setPage] = useState(1)
  const [pageSize, setPageSize] = useState<number>(readChannelPageSize)
  const [searchQuery, setSearchQuery] = useState(() => urlQuery)
  const [quickFilter, setQuickFilter] = useState<ChannelQuickFilter>(() => urlFilter)
  const prevUrlQueryRef = useRef(urlQuery)
  const prevUrlFilterRef = useRef(urlFilter)
  useEffect(() => {
    if (urlQuery !== prevUrlQueryRef.current) {
      prevUrlQueryRef.current = urlQuery
      setSearchQuery(urlQuery)
      setPage(1)
    }
    if (urlFilter !== prevUrlFilterRef.current) {
      prevUrlFilterRef.current = urlFilter
      setQuickFilter(urlFilter)
      setPage(1)
    }
  }, [urlQuery, urlFilter])
  const [sortMode, setSortMode] = useState<ChannelSortMode>(readChannelSortMode)
  const [pendingLocate, setPendingLocate] = useState<{ id: number; name: string } | null>(null)
  const [hiddenCreatedNotice, setHiddenCreatedNotice] = useState<{ id: number; name: string; reason: string } | null>(null)
  const [highlightedChannelID, setHighlightedChannelID] = useState<number | null>(null)
  const highlightTimerRef = useRef<ReturnType<typeof setTimeout> | null>(null)
  const refresh = useTriggerRefresh()
  const { refreshing: manualRefreshing, triggerRefresh: triggerLocalRefresh } = useManualRefresh({
    onRefresh: async () => {
      if (onLocalRefresh) {
        await onLocalRefresh()
      } else {
        await channelsQuery.refetch()
      }
      await recentChanges.refetch()
    },
    loading: channelsFetching,
    successMessage: "渠道列表已刷新",
  })
  const { confirm, dialog: confirmDialog } = useConfirm()
  const [editing, setEditing] = useState<Channel | null>(null)
  const [creating, setCreating] = useState(false)
  const [quickBootstrapOpen, setQuickBootstrapOpen] = useState(false)
  const [groupsOpen, setGroupsOpen] = useState(false)
  const [redeeming, setRedeeming] = useState<Channel | null>(null)
  const [recharging, setRecharging] = useState<Channel | null>(null)
  const [rechargeHistory, setRechargeHistory] = useState<Channel | null>(null)
  const navigate = useNavigate()
  const [managingKeys, setManagingKeys] = useState<Channel | null>(null)
  const [formMounted, setFormMounted] = useState(false)
  const [quickBootstrapMounted, setQuickBootstrapMounted] = useState(false)
  const [redeemMounted, setRedeemMounted] = useState(false)
  const [rechargeMounted, setRechargeMounted] = useState(false)
  const [rechargeHistoryMounted, setRechargeHistoryMounted] = useState(false)
  const [apiKeysMounted, setApiKeysMounted] = useState(false)
  useEffect(() => { if (creating) setFormMounted(true) }, [creating])
  useEffect(() => { if (quickBootstrapOpen) setQuickBootstrapMounted(true) }, [quickBootstrapOpen])
  useEffect(() => { if (redeeming != null) setRedeemMounted(true) }, [redeeming])
  useEffect(() => { if (recharging != null) setRechargeMounted(true) }, [recharging])
  useEffect(() => { if (rechargeHistory != null) setRechargeHistoryMounted(true) }, [rechargeHistory])
  useEffect(() => { if (managingKeys != null) setApiKeysMounted(true) }, [managingKeys])
  const [busyAction, setBusyAction] = useState<string | null>(null)
  // 每个渠道当前 sync 进度（最新一条事件） + 历史事件
  const [syncState, setSyncState] = useState<Record<number, ChannelSyncState>>({})
  const [bulkSync, setBulkSync] = useState<BulkSyncState>({ running: false, completed: 0, total: 0 })
  const anySyncRunning = bulkSync.running || Object.values(syncState).some((s) => s.running)
  const changesByChannel = useMemo(
    () => latestChannelChanges(recentChanges.data?.items ?? []),
    [recentChanges.data?.items],
  )
  const allChannels = useMemo(() => channels ?? [], [channels])
  const searchMatchedChannels = useMemo(
    () => allChannels.filter((c) => matchesChannelSearch(c, searchQuery)),
    [allChannels, searchQuery],
  )
  const quickFilterCounts = useMemo(() => {
    const counts: Record<ChannelQuickFilter, number> = {
      all: searchMatchedChannels.length,
      low: 0,
      depleted: 0,
      failed: 0,
      paused: 0,
      unfetched: 0,
    }
    for (const c of searchMatchedChannels) {
      if (matchesChannelQuickFilter(c, "low")) counts.low++
      if (matchesChannelQuickFilter(c, "depleted")) counts.depleted++
      if (matchesChannelQuickFilter(c, "failed")) counts.failed++
      if (matchesChannelQuickFilter(c, "paused")) counts.paused++
      if (matchesChannelQuickFilter(c, "unfetched")) counts.unfetched++
    }
    return counts
  }, [searchMatchedChannels])
  const sortedChannels = useMemo(
    () =>
      searchMatchedChannels
        .filter((c) => matchesChannelQuickFilter(c, quickFilter))
        .sort((a, b) => compareChannelsByMode(a, b, sortMode, changesByChannel)),
    [searchMatchedChannels, quickFilter, sortMode, changesByChannel],
  )
  const totalChannels = allChannels.length
  const filteredTotal = sortedChannels.length
  const showAll = pageSize === 0
  const totalPages = showAll ? 1 : Math.max(1, Math.ceil(filteredTotal / Math.max(1, pageSize)))
  const currentPage = showAll ? 1 : Math.min(page, totalPages)
  const visibleChannels = showAll
    ? sortedChannels
    : sortedChannels.slice((currentPage - 1) * pageSize, currentPage * pageSize)
  const rangeStart = filteredTotal === 0 ? 0 : showAll ? 1 : (currentPage - 1) * pageSize + 1
  const rangeEnd = showAll ? filteredTotal : Math.min(filteredTotal, currentPage * pageSize)
  const hasActiveFilter = Boolean(searchQuery.trim()) || quickFilter !== "all"

  // 成功后自动消失需要的两段定时器：先 5s 显示，再 500ms 过渡（与 strip 的 transition-opacity duration-[var(--ops-dur-slower)] 对齐）。
  const hideTimers = useRef<Map<number, ReturnType<typeof setTimeout>>>(new Map())

  useEffect(() => {
    const timers = hideTimers.current
    return () => {
      timers.forEach((t) => clearTimeout(t))
      timers.clear()
      if (highlightTimerRef.current) clearTimeout(highlightTimerRef.current)
    }
  }, [])

  useEffect(() => {
    setPage((prev) => Math.min(prev, totalPages))
  }, [totalPages])

  useEffect(() => {
    if (!pendingLocate) return
    const existsInScope = allChannels.some((c) => c.id === pendingLocate.id)
    if (!existsInScope) return
    const index = sortedChannels.findIndex((c) => c.id === pendingLocate.id)
    if (index >= 0) {
      const targetPage = pageSize === 0 ? 1 : Math.floor(index / Math.max(1, pageSize)) + 1
      setPage(targetPage)
      setHiddenCreatedNotice(null)
      setHighlightedChannelID(pendingLocate.id)
      const locateID = pendingLocate.id
      setPendingLocate(null)
      if (highlightTimerRef.current) clearTimeout(highlightTimerRef.current)
      highlightTimerRef.current = setTimeout(() => {
        setHighlightedChannelID((prev) => (prev === locateID ? null : prev))
      }, 3500)
      requestAnimationFrame(() => {
        const el = document.querySelector(`[data-channel-card-id="${locateID}"]`)
        if (el && typeof el.scrollIntoView === "function") {
          el.scrollIntoView({ behavior: "smooth", block: "nearest" })
        }
      })
    } else {
      const reasons: string[] = []
      if (searchQuery.trim()) reasons.push(`关键词「${searchQuery.trim()}」`)
      if (quickFilter !== "all") reasons.push("状态筛选")
      setHiddenCreatedNotice({
        id: pendingLocate.id,
        name: pendingLocate.name,
        reason: reasons.length > 0 ? reasons.join("与") : "当前筛选条件",
      })
      setPendingLocate(null)
    }
  }, [pendingLocate, allChannels, sortedChannels, pageSize, searchQuery, quickFilter])

  function changePageSize(next: number) {
    setPageSize(next)
    setPage(1)
    safeStorageSet(CHANNEL_PAGE_SIZE_KEY, next === 0 ? "all" : String(next))
  }

  function changeSortMode(next: ChannelSortMode) {
    setSortMode(next)
    setPage(1)
    safeStorageSet(CHANNEL_SORT_KEY, next)
  }

  function handleChannelCreated(created: Channel) {
    setPendingLocate({ id: created.id, name: created.name })
    toast.success(`已新增渠道「${created.name}」`)
  }

  function clearHideTimer(id: number) {
    const t = hideTimers.current.get(id)
    if (t != null) {
      clearTimeout(t)
      hideTimers.current.delete(id)
    }
  }

  function scheduleHide(id: number) {
    clearHideTimer(id)
    const t1 = setTimeout(() => {
      patchSync(id, (prev) => ({ ...prev, fading: true }))
      const t2 = setTimeout(() => {
        setSyncState((s) => {
          const { [id]: _gone, ...rest } = s
          void _gone
          return rest
        })
        hideTimers.current.delete(id)
      }, 500)
      hideTimers.current.set(id, t2)
    }, 5000)
    hideTimers.current.set(id, t1)
  }

  function patchSync(id: number, fn: (prev: ChannelSyncState) => ChannelSyncState) {
    setSyncState((s) => ({ ...s, [id]: fn(s[id] ?? emptySyncState()) }))
  }

  const startStream = useCallback(async (channel: Channel, action: "sync" | "test-login") => {
    clearHideTimer(channel.id)
    patchSync(channel.id, () => ({
      running: true,
      events: [],
      latest: null,
      finalOk: null,
      fading: false,
    }))
    let sawError = false
    const stream = action === "sync" ? syncChannelStream : testLoginStream
    try {
      await stream(channel.id, {
        onEvent: (ev) => {
          if (ev.stage === "error" || ev.ok === false) sawError = true
          patchSync(channel.id, (prev) => ({
            ...prev,
            events: [...prev.events, ev],
            latest: ev,
          }))
        },
      })
      const ok = !sawError
      patchSync(channel.id, (prev) => ({
        ...prev,
        running: false,
        finalOk: ok,
      }))
      if (ok) scheduleHide(channel.id)
    } catch (e) {
      const err = e as Error
      const failureLabel = action === "sync" ? "同步失败" : "测试登录失败"
      patchSync(channel.id, (prev) => ({
        ...prev,
        running: false,
        finalOk: false,
        latest: {
          stage: "error",
          message: err.message || failureLabel,
          time: new Date().toISOString(),
        },
      }))
      // 失败保留，不调度自动隐藏
    } finally {
      refresh()
    }
  }, [refresh])

  async function startBulkSync() {
    const list = (channels ?? []).filter((channel) => channel.monitor_enabled)
    if (list.length === 0) return

    for (const channel of list) {
      clearHideTimer(channel.id)
      patchSync(channel.id, () => ({
        running: true,
        events: [],
        latest: null,
        finalOk: null,
        fading: false,
      }))
    }

    setBulkSync({ running: true, completed: 0, total: list.length })
    try {
      await syncAllChannelsStream({
        onEvent: (ev) => {
          if (ev.channel_id != null) {
            patchSync(ev.channel_id, (prev) => ({
              ...prev,
              events: [...prev.events, ev],
              latest: ev,
              running: ev.stage !== "done" && ev.stage !== "error",
              finalOk: ev.stage === "done" ? true : ev.stage === "error" ? false : prev.finalOk,
              fading: false,
            }))
            if (ev.stage === "done") {
              scheduleHide(ev.channel_id)
            }
          }

          if (ev.index != null && ev.total != null) {
            setBulkSync((prev) => ({
              ...prev,
              completed: Math.max(prev.completed, ev.index ?? prev.completed),
              total: ev.total ?? prev.total,
            }))
          }

          if (ev.channel_id == null && (ev.stage === "done" || ev.stage === "error")) {
            if (ev.stage === "done") {
              toast.success(ev.message)
            } else {
              toast.error(ev.message)
            }
          }
        },
      })
    } catch (e) {
      const err = e as Error
      toast.error(err.message || "批量同步失败")
    } finally {
      setSyncState((s) => {
        const next: Record<number, ChannelSyncState> = {}
        for (const [id, state] of Object.entries(s)) {
          next[Number(id)] = { ...state, running: false }
        }
        return next
      })
      setBulkSync((prev) => ({ ...prev, running: false }))
      refresh()
    }
  }

  const withBusy = useCallback(async (key: string, fn: () => Promise<unknown>) => {
    setBusyAction(key)
    try {
      await fn()
      refresh()
    } catch (e) {
      const err = e as Error
      toast.error(err.message || "操作失败")
    } finally {
      setBusyAction(null)
    }
  }, [refresh])

  const handleEditChannel = useCallback((channel: Channel) => {
    setEditing(channel)
    setCreating(true)
  }, [])

  const startBulkSyncRef = useRef<() => Promise<void>>(startBulkSync)
  startBulkSyncRef.current = startBulkSync

  const pageCommands = useMemo<PageContextCommand[]>(
    () => [
      {
        id: "channels-create",
        title: "新增上游渠道",
        subtitle: "添加 NewAPI / Sub2API / 第三方 / Ollama Cloud 渠道监控",
        keywords: "add create channel 新增 添加 渠道",
        icon: Plus,
        action: () => {
          setEditing(null)
          setCreating(true)
        },
      },
      {
        id: "channels-quick-bootstrap",
        title: "一键导入上游渠道",
        subtitle: "批量粘贴导入多个上游站点或密钥",
        keywords: "import bootstrap 一键导入 批量 渠道",
        icon: Wand2,
        action: () => setQuickBootstrapOpen(true),
      },
      {
        id: "channels-sync-all",
        title: "同步全部已启用渠道",
        subtitle: "实时并发刷新所有已开启监控渠道的余额与订阅状态",
        keywords: "sync all 同步 全部 余额",
        icon: RefreshCw,
        action: () => void startBulkSyncRef.current(),
      },
      {
        id: "channels-filter-failed",
        title: "仅看异常 / 采集失败渠道",
        subtitle: "快速定位存在 last_error 或登录退避的异常渠道",
        keywords: "failed error 异常 失败 报错 筛选",
        icon: AlertTriangle,
        action: () => {
          setQuickFilter("failed")
          setPage(1)
        },
      },
    ],
    [],
  )
  usePageCommands("channels-cards", pageCommands)

  const applyOptimisticMonitor = useCallback(
    (channelID: number, nextEnabled: boolean) => {
      setOptimisticMonitor((prev) => ({ ...prev, [channelID]: nextEnabled }))
      if (onOptimisticChannelsChange && rawChannels) {
        onOptimisticChannelsChange(
          rawChannels.map((c) => (c.id === channelID ? { ...c, monitor_enabled: nextEnabled } : c)),
        )
      }
    },
    [onOptimisticChannelsChange, rawChannels],
  )

  const rollbackOptimisticMonitor = useCallback(
    (channelID: number, prevEnabled: boolean) => {
      setOptimisticMonitor((prev) => {
        const next = { ...prev }
        delete next[channelID]
        return next
      })
      if (onOptimisticChannelsChange && rawChannels) {
        onOptimisticChannelsChange(
          rawChannels.map((c) => (c.id === channelID ? { ...c, monitor_enabled: prevEnabled } : c)),
        )
      }
    },
    [onOptimisticChannelsChange, rawChannels],
  )

  const handleToggleMonitor = useCallback(
    (channel: Channel) => {
      const wasEnabled = channel.monitor_enabled
      const nextEnabled = !wasEnabled
      const nextAction = nextEnabled ? "enable" : "disable"
      const undoAction = wasEnabled ? "enable" : "disable"

      applyOptimisticMonitor(channel.id, nextEnabled)
      setBusyAction(`toggle-${channel.id}`)
      void apiFetch(`/channels/${channel.id}/${nextAction}`, { method: "POST" })
        .then(() => {
          refresh()
          toastWithUndo(`已${wasEnabled ? "暂停" : "开启"}渠道「${channel.name}」监控`, {
            duration: 5200,
            undo: () => {
              applyOptimisticMonitor(channel.id, wasEnabled)
              setBusyAction(`toggle-${channel.id}`)
              void apiFetch(`/channels/${channel.id}/${undoAction}`, { method: "POST" })
                .then(() => {
                  refresh()
                  toast.success(`已撤销，恢复渠道「${channel.name}」原监控状态`)
                })
                .catch((err) => {
                  rollbackOptimisticMonitor(channel.id, nextEnabled)
                  toast.error(err instanceof Error ? err.message : "撤销失败")
                })
                .finally(() => {
                  setBusyAction((cur) => (cur === `toggle-${channel.id}` ? null : cur))
                })
            },
          })
        })
        .catch((err) => {
          rollbackOptimisticMonitor(channel.id, wasEnabled)
          toast.error(err instanceof Error ? err.message : "切换监控状态失败")
        })
        .finally(() => {
          setBusyAction((cur) => (cur === `toggle-${channel.id}` ? null : cur))
        })
    },
    [applyOptimisticMonitor, rollbackOptimisticMonitor, refresh],
  )

  const handleClearLogin = useCallback(async (channel: Channel) => {
    const ok = await confirm({
      title: `清空 ${channel.name} 的登录信息？`,
      description: "将清空缓存会话；Token 模式还会清空已保存的 Access Token、Refresh Token 和 NewAPI Cookie。账号密码本身不会删除。",
      confirmLabel: "清空",
      destructive: true,
    })
    if (!ok) return
    void withBusy(`clear-login-${channel.id}`, async () => {
      await apiFetch(`/channels/${channel.id}/clear-login-info`, { method: "POST" })
      toast.success("已清空登录信息")
    })
  }, [confirm, withBusy])

  const handleDeleteChannel = useCallback(async (channel: Channel) => {
    const ok = await confirm({
      title: `删除渠道 ${channel.name}？`,
      description: "删除后该渠道的余额历史、倍率快照与登录凭据都将一并清除，且无法恢复。",
      confirmLabel: "确认删除",
      destructive: true,
      requireText: channel.name,
      requireTextHint: `此操作不可撤销，请输入渠道名称「${channel.name}」以解锁删除`,
    })
    if (!ok) return
    void withBusy(`delete-${channel.id}`, () =>
      apiFetch(`/channels/${channel.id}`, { method: "DELETE" }),
    )
  }, [confirm, withBusy])

  function renderRedeemSummary(result: ChannelRedeemResult) {
    if (result.type === "subscription") {
      const group = result.group_name ? ` · ${result.group_name}` : ""
      const days = result.validity_days ? ` · ${result.validity_days} 天` : ""
      return `${result.message || "兑换成功"}${group}${days}`
    }
    if (result.type === "concurrency") {
      const extra = result.new_concurrency != null ? ` · 当前并发 ${result.new_concurrency}` : ""
      return `${result.message || "兑换成功"}${extra}`
    }
    if (result.type === "bonus" || result.type === "subsite_bonus") {
      const bonus = result.value > 0 ? ` · +${money(result.value)}` : ""
      return `${result.message || "赠金兑换成功"}${bonus}`
    }
    const extra = result.new_balance != null ? ` · 当前余额 ${money(result.new_balance)}` : ""
    return `${result.message || "兑换成功"}${extra}`
  }

  const showToolbarFilters = Boolean(channels && totalChannels > 0)

  return (
    <section className="flex min-h-0 flex-col gap-3">
      <div className="ops-surface ops-panel-radius border">
        <PageHeader
          title="渠道管理"
          className="border-b-0 px-3.5 py-2.5"
          description={
            <span className="tabular-nums">
              {effectiveScopeLabel ? `${effectiveScopeLabel} · ` : ""}
              {channels
                ? hasActiveFilter
                  ? `命中 ${filteredTotal} / 共 ${totalChannels} 个渠道`
                  : totalChannels > 0
                    ? `显示 ${rangeStart}–${rangeEnd} / 共 ${totalChannels} 个渠道`
                    : "0 个渠道"
                : "渠道列表"}
            </span>
          }
          onRefresh={() => void triggerLocalRefresh()}
          refreshing={manualRefreshing}
          actions={
            <>
              {extraActions}
              <Button
                variant="outline"
                size="sm"
                className="h-8 gap-1.5 ops-radius text-xs"
                disabled={anySyncRunning || !(channels ?? []).some((channel) => channel.monitor_enabled)}
                onClick={() => void startBulkSync()}
              >
                <RefreshCw className={cn("size-3.5", bulkSync.running && "animate-spin")} />
                {bulkSync.running ? `同步中 ${bulkSync.completed}/${bulkSync.total}` : "同步已启用"}
              </Button>
              <Button
                variant="outline"
                size="sm"
                className="h-8 gap-1.5 ops-radius text-xs"
                disabled={channelsLoading || totalChannels === 0}
                onClick={() => setGroupsOpen(true)}
              >
                <Tags className="size-3.5" />
                {"分组"}
              </Button>
              <Button
                variant="outline"
                size="sm"
                className="h-8 gap-1.5 ops-radius text-xs"
                onClick={() => setQuickBootstrapOpen(true)}
              >
                <Wand2 className="size-3.5" />
                {"一键导入"}
              </Button>
              <Button
                size="sm"
                className="h-8 gap-1.5 ops-radius text-xs"
                onClick={() => {
                  setEditing(null)
                  setCreating(true)
                }}
              >
                <Plus className="size-3.5" />
                {"新增"}
              </Button>
            </>
          }
        />

        {showToolbarFilters ? (
          <div className="flex flex-col gap-2 border-t border-border/55 px-3.5 py-2.5 2xl:flex-row 2xl:items-center 2xl:justify-between">
            <div className="flex flex-wrap items-center gap-1.5" role="group" aria-label="渠道状态筛选">
              {([
                { key: "all", label: "全部" },
                { key: "low", label: "低余额" },
                { key: "depleted", label: "耗尽/为负" },
                { key: "failed", label: "采集失败" },
                { key: "paused", label: "暂停监控" },
                { key: "unfetched", label: "未获取余额" },
              ] as const).map((item) => {
                const active = quickFilter === item.key
                const count = quickFilterCounts[item.key]
                return (
                  <button
                    key={item.key}
                    type="button"
                    aria-pressed={active}
                    onClick={() => {
                      setQuickFilter(item.key)
                      setPage(1)
                    }}
                    className={cn(
                      "inline-flex cursor-pointer items-center gap-1 ops-badge-radius border px-2 py-1 text-xs font-medium transition-colors",
                      active
                        ? "border-brand/50 bg-brand/12 text-brand"
                        : "border-border/80 bg-background text-muted-foreground hover:border-[var(--ops-state-hover-border)] hover:text-foreground",
                    )}
                  >
                    <span>{item.label}</span>
                    <span className="font-mono text-[0.7rem] opacity-80 tabular-nums">{count}</span>
                  </button>
                )
              })}
            </div>
            <div className="flex flex-wrap items-center gap-2 sm:flex-nowrap">
              <SearchInput
                value={searchQuery}
                onChange={(next) => {
                  setSearchQuery(next)
                  setPage(1)
                }}
                placeholder="搜渠道 / 域名 / 账号"
                ariaLabel="搜索渠道"
                className="w-full min-w-[180px] flex-1 sm:w-52 sm:flex-none"
              />
              <Select value={sortMode} onValueChange={(v) => changeSortMode(v as ChannelSortMode)}>
                <SelectTrigger size="sm" aria-label="渠道排序方式" className="h-8 min-w-36 shrink-0 ops-radius text-xs">
                  <ArrowUpDown className="mr-1 size-3.5 text-muted-foreground" />
                  <SelectValue />
                </SelectTrigger>
                <SelectContent align="end">
                  <SelectItem value="risk">异常与风险优先</SelectItem>
                  <SelectItem value="balance-desc">余额：从高到低</SelectItem>
                  <SelectItem value="balance-asc">余额：从低到高</SelectItem>
                  <SelectItem value="today-cost-desc">今日消耗：从高到低</SelectItem>
                  <SelectItem value="total-cost-desc">累计消耗：从高到低</SelectItem>
                  <SelectItem value="name-asc">渠道名称 A–Z</SelectItem>
                  <SelectItem value="manual">手动排序值</SelectItem>
                </SelectContent>
              </Select>
              {hasActiveFilter ? (
                <Button
                  type="button"
                  variant="ghost"
                  size="sm"
                  className="h-8 px-2 text-xs text-muted-foreground hover:text-foreground"
                  onClick={() => {
                    setSearchQuery("")
                    setQuickFilter("all")
                    setPage(1)
                  }}
                >
                  清空筛选
                </Button>
              ) : null}
            </div>
          </div>
        ) : null}
      </div>

      {channelsError ? <div role="alert" className="flex flex-wrap items-center justify-between gap-2 ops-radius border border-danger/30 bg-danger/5 px-3 py-2 text-xs text-danger"><span>{channels ? "刷新失败，保留上次渠道数据。" : "渠道读取失败。"}{channelsError}</span><Button variant="outline" size="sm" onClick={() => void triggerLocalRefresh()} disabled={manualRefreshing}>重试</Button></div> : null}
      {channelsLoading && !channels ? (
        <div aria-busy="true" className="grid grid-cols-[repeat(auto-fill,minmax(min(100%,320px),1fr))] gap-3">
          <span className="sr-only">正在读取渠道</span>
          {[0, 1].map((item) => <Card key={item} className="gap-3 p-3"><Skeleton className="h-5 w-1/2" /><div className="grid grid-cols-2 gap-2">{[0, 1, 2, 3].map((tile) => <Skeleton key={tile} className="h-16" />)}</div><Skeleton className="h-16" /><Skeleton className="h-8" /></Card>)}
        </div>
      ) : !channels ? null : totalChannels === 0 ? (
        <div className="ops-panel-radius border border-dashed border-border px-4 py-10 text-center">
          <p className="text-sm text-muted-foreground">
            {effectiveIsMainScope
              ? "还没有任何渠道。"
              : `当前实例「${effectiveScopeLabel || "NewAPI"}」暂无绑定渠道。`}
          </p>
          {!effectiveIsMainScope ? (
            <p className="mt-1 text-xs text-muted-foreground">
              在当前主站添加上游渠道，渠道将归属此主站。
            </p>
          ) : null}
          <div className="mt-3 flex flex-wrap items-center justify-center gap-2">
            <Button
              size="sm"
              className="gap-1.5 ops-radius"
              onClick={() => setQuickBootstrapOpen(true)}
            >
              <Wand2 className="size-3.5" />
              {"一键登录并自动同步"}
            </Button>
            <Button
              size="sm"
              variant="outline"
              className="gap-1.5 ops-radius"
              onClick={() => {
                setEditing(null)
                setCreating(true)
              }}
            >
              <Plus className="size-3.5" />
              {"手工添加渠道"}
            </Button>
          </div>
        </div>
      ) : (
        <div className="flex flex-col gap-3">

          {hiddenCreatedNotice ? (
            <div role="status" className="flex flex-wrap items-center justify-between gap-2 ops-radius border border-brand/35 bg-brand/5 px-3 py-2 text-xs">
              <span>
                已新增渠道「<strong className="font-medium text-foreground">{hiddenCreatedNotice.name}</strong>」，因当前{hiddenCreatedNotice.reason}暂未显示。
              </span>
              <div className="flex items-center gap-2">
                <Button
                  type="button"
                  size="sm"
                  variant="outline"
                  className="h-7 text-xs"
                  onClick={() => {
                    const target = hiddenCreatedNotice
                    setSearchQuery("")
                    setQuickFilter("all")
                    setHiddenCreatedNotice(null)
                    setPendingLocate({ id: target.id, name: target.name })
                  }}
                >
                  查看刚新增的渠道
                </Button>
                <Button
                  type="button"
                  size="sm"
                  variant="ghost"
                  className="h-7 px-2 text-xs text-muted-foreground"
                  onClick={() => setHiddenCreatedNotice(null)}
                >
                  关闭
                </Button>
              </div>
            </div>
          ) : null}

          {filteredTotal === 0 ? (
            <div className="ops-panel-radius border border-dashed border-border px-4 py-10 text-center">
              <p className="text-sm text-muted-foreground">当前筛选条件下没有匹配的渠道。</p>
              <Button
                type="button"
                variant="outline"
                size="sm"
                className="mt-3 text-xs"
                onClick={() => {
                  setSearchQuery("")
                  setQuickFilter("all")
                  setPage(1)
                }}
              >
                重置筛选条件
              </Button>
            </div>
          ) : (
            <>
              <div className="grid grid-cols-[repeat(auto-fill,minmax(min(100%,320px),1fr))] items-stretch gap-3">
                {visibleChannels.map((c) => (
                  <ChannelCardItem
                    key={c.id}
                    channel={c}
                    changedToday={changesByChannel.has(c.id)}
                    highlighted={highlightedChannelID === c.id}
                    syncState={syncState[c.id]}
                    anySyncRunning={anySyncRunning}
                    toggleBusy={busyAction === `toggle-${c.id}`}
                    clearLoginBusy={busyAction === `clear-login-${c.id}`}
                    deleteBusy={busyAction === `delete-${c.id}`}
                    onEdit={handleEditChannel}
                    onSync={startStream}
                    onOpenRechargeHistory={setRechargeHistory}
                    onOpenRecharge={setRecharging}
                    onOpenRedeem={setRedeeming}
                    onOpenKeys={(target) => {
                      navigate(`/channels/keys?channel_id=${target.id}`)
                    }}
                    onToggleMonitor={handleToggleMonitor}
                    onClearLogin={handleClearLogin}
                    onDelete={handleDeleteChannel}
                  />
                ))}
              </div>

              <div>
                <DataPagination
                  page={currentPage}
                  pageSize={pageSize}
                  total={filteredTotal}
                  pageSizeOptions={channelPageSizeOptions}
                  allowAllOption
                  onPageChange={setPage}
                  onPageSizeChange={changePageSize}
                  itemLabel="个渠道"
                  className="ops-surface ops-panel-radius border px-3 py-2"
                />
              </div>
            </>
          )}
        </div>
      )}

      {formMounted ? (
        <Suspense fallback={null}>
          <ChannelFormDialog
            open={creating}
            onOpenChange={(v) => {
              setCreating(v)
              if (!v) setEditing(null)
            }}
            channel={editing}
            onCreated={handleChannelCreated}
          />
        </Suspense>
      ) : null}

      <ChannelGroupsDialog
        open={groupsOpen}
        onOpenChange={setGroupsOpen}
        channels={channels ?? []}
      />

      {redeemMounted ? (
        <Suspense fallback={null}>
          <ChannelRedeemDialog
            open={redeeming != null}
            onOpenChange={(v) => {
              if (!v) setRedeeming(null)
            }}
            channel={redeeming}
            onSuccess={(result) => {
              toast.success(renderRedeemSummary(result))
            }}
            onEditChannel={(ch) => {
              setRedeeming(null)
              handleEditChannel(ch)
            }}
          />
        </Suspense>
      ) : null}

      {rechargeMounted ? (
        <Suspense fallback={null}>
          <ChannelRechargeDialog
            open={recharging != null}
            onOpenChange={(v) => {
              if (!v) setRecharging(null)
            }}
            channel={recharging}
            onOpenRedeem={() => {
              const target = recharging
              setRecharging(null)
              if (target) setRedeeming(target)
            }}
          />
        </Suspense>
      ) : null}

      {rechargeHistoryMounted ? (
        <Suspense fallback={null}>
          <ChannelRechargeHistoryDialog
            open={rechargeHistory != null}
            onOpenChange={(v) => {
              if (!v) setRechargeHistory(null)
            }}
            channel={rechargeHistory}
            onOpenRecharge={(channel) => setRecharging(channel)}
          />
        </Suspense>
      ) : null}

      {apiKeysMounted ? (
        <Suspense fallback={null}>
          <ChannelAPIKeysDialog
            open={managingKeys != null}
            onOpenChange={(v) => {
              if (!v) setManagingKeys(null)
            }}
            channel={managingKeys}
          />
        </Suspense>
      ) : null}

      {quickBootstrapMounted ? (
        <Suspense fallback={null}>
          <QuickBootstrapDialog
            open={quickBootstrapOpen}
            onOpenChange={setQuickBootstrapOpen}
          />
        </Suspense>
      ) : null}

      {confirmDialog}
    </section>
  )
}

