"use client"

import { useCallback, useEffect, useMemo, useRef, useState, type FormEvent } from "react"
import { Navigate, useSearchParams } from "react-router-dom"
import { AlertTriangle, Database, GitBranch, KeyRound, Plus, RefreshCw, Settings2 } from "lucide-react"
import { toast } from "sonner"
import { Button } from "@/components/ui/button"
import { PageHeader } from "@/components/ui/page-header"
import { RouteViewTabs } from "@/components/ui/route-view-tabs"
import { EmptyState } from "@/components/ui/state-feedback"
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select"
import { apiFetch } from "@/lib/api"
import type {
  Channel,
  ChannelAPIKeyReveal,
  ChannelKeyLinkedAccount,
  ChannelKeyProvisionResponse,
  ChannelKeySub2APIGroupOption,
  ChannelKeyUpstreamGroupItem,
  ChannelKeyWorkspaceItem,
  ChannelKeyWorkspaceResponse,
} from "@/lib/api-types"
import { copyText } from "@/lib/clipboard"
import { formatChannelDisplayName } from "@/lib/format"
import {
  localDateTimeToISO,
  optionalFloat,
  optionalInt,
  splitLines,
  toDateTimeLocal,
} from "@/lib/form-parsers"
import { useOptionalAddOwnedSite } from "@/lib/add-owned-site-context"
import { useOpsWorkspace } from "@/lib/ops-workspace-context"
import { usePageCommands, type PageContextCommand } from "@/lib/page-context-actions"
import { useChannels, useOwnedSites, useSystemCapabilities } from "@/lib/queries"
import { useManualRefreshTick } from "@/lib/refresh-context"
import { useManualRefresh } from "@/lib/use-manual-refresh"
import { cn } from "@/lib/utils"
import {
  BulkDeleteDialog,
  BulkGroupsDialog,
  BulkStatusDialog,
  BulkSyncDialog,
} from "@/features/channel-keys/key-bulk-dialogs"
import { ChannelKeyFormDialog } from "@/features/channel-keys/key-form-dialog"
import { ChannelGroupSyncDialog } from "@/features/channel-keys/group-sync-dialog"
import { NewAPILinkDialog } from "@/features/channel-keys/newapi-link-dialog"
import {
  SafeDeleteKeyDialog,
  SyncExistingKeyDialog,
} from "@/features/channel-keys/key-sync-delete-dialogs"
import { ChannelKeysTableCard } from "@/features/channel-keys/key-table"
import {
  buildUpstreamUpdatePayloadFromItem,
  defaultForPlatform,
  emptyKeyForm,
  maskDisplayKey,
  resolveKeyPlatform,
  singlePlatformGroupIDs,
  type BulkGroupConflictItem,
  type BulkGroupMode,
  type BulkRunResult,
  type BulkSyncConflictItem,
  type DeleteLinkAction,
  type KeyFormState,
  type SyncFilter,
} from "@/features/channel-keys/shared"

export default function ChannelKeysPage() {
  const { selectedInstanceID } = useOpsWorkspace()
  return <ChannelKeyWorkspace key={selectedInstanceID} />
}

function channelSupportsKeyManagement(ch?: Channel | null): boolean {
  if (!ch) return false
  return ch.type === "newapi" || ch.type === "sub2api" || ch.type === "third_party_relay"
}

function ChannelKeyWorkspace() {
  const { isMainInstance, selectedInstanceID } = useOpsWorkspace()
  const addOwnedSite = useOptionalAddOwnedSite()
  const ownedSites = useOwnedSites()
  const capabilities = useSystemCapabilities()
  const sub2Connected = capabilities.data?.sub2api_connected === true
  const mainSub2Enabled = isMainInstance && sub2Connected
  const currentNewAPISite = useMemo(() => {
    if (!selectedInstanceID.startsWith("site:")) return null
    const id = Number(selectedInstanceID.slice(5))
    return (ownedSites.data ?? []).find((s) => s.id === id) ?? null
  }, [ownedSites.data, selectedInstanceID])
  const workspaceEnabled = true

  const [searchParams, setSearchParams] = useSearchParams()
  const rawView = (searchParams.get("view") || "").toLowerCase()
  const redirectToAutopilot = rawView === "inbox"
  const redirectToKeyHub = rawView === "hub"
  const legacyAutopilotTarget = useMemo(() => {
    const next = new URLSearchParams(searchParams)
    next.delete("view")
    const qs = next.toString()
    return qs ? `/autopilot?${qs}` : "/autopilot"
  }, [searchParams])

  const channelsQuery = useChannels()
  const channelList = useMemo<Channel[]>(
    () => (channelsQuery.data ?? []).slice().sort((a, b) => (a.sort_order - b.sort_order) || (a.id - b.id)),
    [channelsQuery.data],
  )

  const paramChannelID = Number(searchParams.get("channel_id") || 0)
  const selectedChannelID = useMemo(() => {
    if (channelList.length === 0) return null
    if (paramChannelID > 0 && channelList.some((c) => c.id === paramChannelID)) {
      return paramChannelID
    }
    return (channelList.find(channelSupportsKeyManagement) ?? channelList[0]).id
  }, [channelList, paramChannelID])
  const selectedChannelObj = useMemo(
    () => channelList.find((c) => c.id === selectedChannelID) ?? null,
    [channelList, selectedChannelID],
  )
  const selectedChannelSupportsKeys = channelSupportsKeyManagement(selectedChannelObj)

  const [rawWorkspace, setWorkspace] = useState<ChannelKeyWorkspaceResponse | null>(null)
  const workspace = useMemo(() => {
    if (!rawWorkspace || rawWorkspace.channel.id !== selectedChannelID) return null
    if (mainSub2Enabled) return rawWorkspace
    const linked = rawWorkspace.items.filter(item => item.linked_channel_ids?.length).length
    return { ...rawWorkspace, can_write: false, sub2api_connected: false, sub2api_groups: [], platform_defaults: [],
      items: rawWorkspace.items.map(item => ({ ...item, linked_accounts: [], synced_to_sub2api: false })),
      summary: { ...rawWorkspace.summary, synced_keys: linked, unsynced_keys: rawWorkspace.items.length - linked } }
  }, [rawWorkspace, selectedChannelID, mainSub2Enabled, isMainInstance])
  const [loading, setLoading] = useState(false)
  const [syncingRates, setSyncingRates] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const paramQuery = searchParams.get("q") || ""
  const [search, setSearch] = useState(paramQuery)
  const [syncFilter, setSyncFilter] = useState<SyncFilter>("all")

  useEffect(() => {
    setSearch(paramQuery)
  }, [paramQuery, paramChannelID])
  const [revealedKeys, setRevealedKeys] = useState<Record<number, string>>({})
  const [revealingID, setRevealingID] = useState<number | null>(null)
  const [selectedKeyIDs, setSelectedKeyIDs] = useState<number[]>([])

  // 新建/编辑弹窗状态
  const [groupSyncOpen, setGroupSyncOpen] = useState(false)
  const [keyDialogOpen, setKeyDialogOpen] = useState(false)
  const [keyDialogMode, setKeyDialogMode] = useState<"create" | "edit">("create")
  const [editingKey, setEditingKey] = useState<ChannelKeyWorkspaceItem | null>(null)
  const [form, setForm] = useState<KeyFormState>(emptyKeyForm)
  const [formSubmitting, setFormSubmitting] = useState(false)
  const [formError, setFormError] = useState<string | null>(null)
  const [formMixedConflict, setFormMixedConflict] = useState(false)

  // 发送已有密钥至 Sub2API 弹窗状态
  const [syncingKey, setSyncingKey] = useState<ChannelKeyWorkspaceItem | null>(null)
  const [newAPILinkKey, setNewAPILinkKey] = useState<ChannelKeyWorkspaceItem | null>(null)
  const [claimingNewAPIKeyID, setClaimingNewAPIKeyID] = useState<number | null>(null)
  const [syncSubName, setSyncSubName] = useState("")
  const [syncSubPlatform, setSyncSubPlatform] = useState("openai")
  const [syncSubBaseURL, setSyncSubBaseURL] = useState("")
  const [syncSubGroupIDs, setSyncSubGroupIDs] = useState<number[]>([])
  const [syncSubConcurrency, setSyncSubConcurrency] = useState("10")
  const [syncSubPriority, setSyncSubPriority] = useState("10")
  const [syncSubRateMult, setSyncSubRateMult] = useState("")
  const [syncSubSubmitting, setSyncSubSubmitting] = useState(false)
  const [syncSubError, setSyncSubError] = useState<string | null>(null)
  const [syncSubMixedConflict, setSyncSubMixedConflict] = useState(false)

  // 安全删除弹窗状态
  const [deletingKey, setDeletingKey] = useState<ChannelKeyWorkspaceItem | null>(null)
  const [deleteLinkAction, setDeleteLinkAction] = useState<DeleteLinkAction>("disable_and_unbind")
  const [deletingSubmit, setDeletingSubmit] = useState(false)

  // 批量改分组弹窗状态
  const [bulkGroupsOpen, setBulkGroupsOpen] = useState(false)
  const [bulkGroupAccounts, setBulkGroupAccounts] = useState<ChannelKeyLinkedAccount[]>([])
  const [bulkGroupMode, setBulkGroupMode] = useState<BulkGroupMode>("add")
  const [bulkGroupIDs, setBulkGroupIDs] = useState<number[]>([])
  const [bulkGroupSearch, setBulkGroupSearch] = useState("")
  const [bulkGroupRunning, setBulkGroupRunning] = useState(false)
  const [bulkGroupProgress, setBulkGroupProgress] = useState<BulkRunResult | null>(null)
  const [bulkGroupConflicts, setBulkGroupConflicts] = useState<BulkGroupConflictItem[]>([])

  // 批量发送 Sub2API 弹窗状态
  const [bulkSyncOpen, setBulkSyncOpen] = useState(false)
  const [bulkSyncItems, setBulkSyncItems] = useState<ChannelKeyWorkspaceItem[]>([])
  const [bulkSyncPlatform, setBulkSyncPlatform] = useState("auto")
  const [bulkSyncBaseURL, setBulkSyncBaseURL] = useState("")
  const [bulkSyncConcurrency, setBulkSyncConcurrency] = useState("10")
  const [bulkSyncPriority, setBulkSyncPriority] = useState("10")
  const [bulkSyncRateMult, setBulkSyncRateMult] = useState("")
  const [bulkSyncGroupIDs, setBulkSyncGroupIDs] = useState<number[]>([])
  const [bulkSyncConfirmMixed, setBulkSyncConfirmMixed] = useState(false)
  const [bulkSyncRunning, setBulkSyncRunning] = useState(false)
  const [bulkSyncProgress, setBulkSyncProgress] = useState<BulkRunResult | null>(null)
  const [bulkSyncConflicts, setBulkSyncConflicts] = useState<BulkSyncConflictItem[]>([])

  // 批量启停与删除弹窗状态
  const [bulkStatusTarget, setBulkStatusTarget] = useState<"active" | "disabled" | null>(null)
  const [bulkStatusItems, setBulkStatusItems] = useState<ChannelKeyWorkspaceItem[]>([])
  const [bulkStatusRunning, setBulkStatusRunning] = useState(false)
  const [bulkStatusProgress, setBulkStatusProgress] = useState<BulkRunResult | null>(null)

  const [bulkDeleteOpen, setBulkDeleteOpen] = useState(false)
  const [bulkDeleteItems, setBulkDeleteItems] = useState<ChannelKeyWorkspaceItem[]>([])
  const [bulkDeleteAction, setBulkDeleteAction] = useState<DeleteLinkAction>("disable_and_unbind")
  const [bulkDeleteRunning, setBulkDeleteRunning] = useState(false)
  const [bulkDeleteProgress, setBulkDeleteProgress] = useState<BulkRunResult | null>(null)

  const workspaceAbortRef = useRef<AbortController | null>(null)
  const workspaceSeqRef = useRef(0)

  const loadWorkspace = useCallback(async (channelID: number, syncRates = false) => {
    workspaceAbortRef.current?.abort()
    const controller = new AbortController()
    workspaceAbortRef.current = controller
    const seq = ++workspaceSeqRef.current
    if (syncRates) setSyncingRates(true)
    else setLoading(true)
    setError(null)
    try {
      const suffix = syncRates ? "?sync_rates=1" : ""
      const res = await apiFetch<ChannelKeyWorkspaceResponse>(`/channels/${channelID}/keys-workspace${suffix}`, {
        signal: controller.signal,
      })
      if (controller.signal.aborted || seq !== workspaceSeqRef.current) return
      setWorkspace(res)
      setSelectedKeyIDs((prev) => prev.filter((id) => res.items.some((item) => item.id === id)))
      if (syncRates) {
        if (res.rate_sync_error) {
          toast.warning(`上游倍率同步部分异常：${res.rate_sync_error}`)
        } else {
          toast.success("已同步最新上游分组倍率")
        }
      }
    } catch (e) {
      const err = e as Error
      if (err?.name === "AbortError" || controller.signal.aborted || seq !== workspaceSeqRef.current) return
      setError(err.message || "加载渠道密钥失败")
    } finally {
      if (seq === workspaceSeqRef.current) {
        setLoading(false)
        setSyncingRates(false)
      }
    }
  }, [])

  useEffect(() => () => {
    workspaceAbortRef.current?.abort()
  }, [])

  const manualRefreshTick = useManualRefreshTick()
  const lastManualTickRef = useRef(manualRefreshTick)

  useEffect(() => {
    setRevealedKeys({})
    setSelectedKeyIDs([])
    if (workspaceEnabled && selectedChannelID != null && selectedChannelSupportsKeys) {
      void loadWorkspace(selectedChannelID, false)
    } else {
      setWorkspace(null)
      setError(null)
      setLoading(false)
    }
  }, [loadWorkspace, workspaceEnabled, selectedChannelID, selectedChannelSupportsKeys])

  useEffect(() => {
    if (manualRefreshTick === lastManualTickRef.current) return
    lastManualTickRef.current = manualRefreshTick
    if (workspaceEnabled && selectedChannelID != null && selectedChannelSupportsKeys) {
      void loadWorkspace(selectedChannelID, false)
    }
  }, [manualRefreshTick, loadWorkspace, workspaceEnabled, selectedChannelID, selectedChannelSupportsKeys])

  const { refreshing: manualRefreshing, triggerRefresh } = useManualRefresh({
    onRefresh: async () => {
      if (selectedChannelID != null && workspaceEnabled && selectedChannelSupportsKeys) {
        await loadWorkspace(selectedChannelID, false)
      }
    },
    loading: loading || syncingRates,
    successMessage: "密钥列表已刷新",
  })

  function handleSelectChannel(idStr: string) {
    const id = Number(idStr)
    if (!Number.isFinite(id) || id <= 0) return
    setSearchParams({ channel_id: String(id) }, { replace: true })
  }

  const upstreamGroups = workspace?.upstream_groups ?? []
  const sub2Groups = workspace?.sub2api_groups ?? []
  const channel = workspace?.channel ?? channelList.find((c) => c.id === selectedChannelID) ?? null

  const filteredItems = useMemo(() => {
    const items = workspace?.items ?? []
    const kw = search.trim().toLowerCase()
    return items.filter((item) => {
      if (syncFilter === "synced" && !(item.synced_to_sub2api || item.linked_channel_ids?.length)) return false
      if (syncFilter === "unsynced" && (item.synced_to_sub2api || item.linked_channel_ids?.length)) return false
      if (syncFilter === "active" && item.status !== "active") return false
      if (syncFilter === "disabled" && item.status !== "disabled") return false
      if (!kw) return true
      const groupName = (item.group_name || item.group || "").toLowerCase()
      const keyMasked = maskDisplayKey(item).toLowerCase()
      const linkedText = [
        ...item.linked_accounts.map((a) => `#${a.id} ${a.name} ${a.groups.map((g) => g.name).join(" ")}`),
        ...(item.linked_newapi_channels ?? []).map((c) => `#${c.id} ${c.name ?? ""} ${(c.groups ?? []).join(" ")}`),
        ...(item.linked_channel_ids ?? []).map((id) => `#${id}`),
        ...(item.sales_groups ?? []),
      ]
        .join(" ")
        .toLowerCase()
      return (
        item.name.toLowerCase().includes(kw) ||
        keyMasked.includes(kw) ||
        groupName.includes(kw) ||
        linkedText.includes(kw)
      )
    })
  }, [workspace?.items, search, syncFilter])

  const selectedIDSet = useMemo(() => new Set(selectedKeyIDs), [selectedKeyIDs])
  const selectedVisibleItems = useMemo(
    () => filteredItems.filter((item) => selectedIDSet.has(item.id)),
    [filteredItems, selectedIDSet],
  )
  const allVisibleSelected = filteredItems.length > 0 && selectedVisibleItems.length === filteredItems.length
  const someVisibleSelected = selectedVisibleItems.length > 0 && selectedVisibleItems.length < filteredItems.length

  const selectedLinkedAccounts = useMemo(() => {
    const map = new Map<number, ChannelKeyLinkedAccount>()
    for (const item of selectedVisibleItems) {
      for (const acc of item.linked_accounts) {
        if (!map.has(acc.id)) map.set(acc.id, acc)
      }
    }
    return Array.from(map.values())
  }, [selectedVisibleItems])

  const selectedUnsyncedItems = useMemo(
    () => selectedVisibleItems.filter((item) => !(item.synced_to_sub2api || item.linked_channel_ids?.length)),
    [selectedVisibleItems],
  )
  const selectedDisabledItems = useMemo(
    () => selectedVisibleItems.filter((item) => item.status !== "active"),
    [selectedVisibleItems],
  )
  const selectedActiveItems = useMemo(
    () => selectedVisibleItems.filter((item) => item.status === "active"),
    [selectedVisibleItems],
  )

  function toggleSelectKey(id: number, checked: boolean) {
    setSelectedKeyIDs((prev) => (checked ? (prev.includes(id) ? prev : [...prev, id]) : prev.filter((x) => x !== id)))
  }

  function toggleSelectAllVisible(checked: boolean | "indeterminate") {
    const visibleIDs = filteredItems.map((item) => item.id)
    const visibleSet = new Set(visibleIDs)
    if (checked === true) {
      setSelectedKeyIDs((prev) => {
        const next = new Set(prev)
        for (const id of visibleIDs) next.add(id)
        return Array.from(next)
      })
    } else {
      setSelectedKeyIDs((prev) => prev.filter((id) => !visibleSet.has(id)))
    }
  }

  async function revealSecret(item: ChannelKeyWorkspaceItem): Promise<string> {
    if (!selectedChannelID) throw new Error("渠道未选择")
    const cached = revealedKeys[item.id]
    if (cached) return cached
    setRevealingID(item.id)
    try {
      const res = await apiFetch<ChannelAPIKeyReveal>(`/channels/${selectedChannelID}/api-keys/${item.id}/reveal`, {
        method: "POST",
      })
      if (!res?.key) throw new Error("上游未返回完整密钥")
      setRevealedKeys((prev) => ({ ...prev, [item.id]: res.key }))
      return res.key
    } finally {
      setRevealingID(null)
    }
  }

  async function handleCopyKey(item: ChannelKeyWorkspaceItem): Promise<boolean> {
    try {
      const fullKey = await revealSecret(item)
      await copyText(fullKey, "完整密钥已复制")
      return true
    } catch (e) {
      const err = e as Error
      toast.error(err.message || "复制失败")
      return false
    }
  }

  async function handleToggleReveal(item: ChannelKeyWorkspaceItem) {
    if (revealedKeys[item.id]) {
      setRevealedKeys((prev) => {
        const next = { ...prev }
        delete next[item.id]
        return next
      })
      return
    }
    try {
      await revealSecret(item)
    } catch (e) {
      const err = e as Error
      toast.error(err.message || "获取完整密钥失败")
    }
  }

  function applyUpstreamGroupToCreateForm(group: ChannelKeyUpstreamGroupItem | undefined, currentForm: KeyFormState): KeyFormState {
    if (!group || !channel) return currentForm
    const plat = group.inferred_platform || "openai"
    const def = defaultForPlatform(workspace, plat)
    const chPrefix = channel.name ? `${channel.name} · ` : ""
    return {
      ...currentForm,
      group: channel.type === "newapi" ? group.name : currentForm.group,
      group_id: channel.type !== "newapi" && group.id != null ? String(group.id) : currentForm.group_id,
      name: currentForm.name.trim() ? currentForm.name : `ops-${group.name}`,
      sub2_name: `${chPrefix}${group.name}`,
      sub2_platform: plat,
      sub2_base_url: def.base_url,
      sub2_concurrency: String(def.concurrency || 10),
      sub2_priority: String(def.priority || 10),
      sub2_group_ids: singlePlatformGroupIDs(workspace, plat),
    }
  }

  function openCreateDialog() {
    if (!channel) return
    const first = upstreamGroups[0]
    const initial = applyUpstreamGroupToCreateForm(first, {
      ...emptyKeyForm,
      sync_to_sub2api: Boolean(workspace?.can_write),
    })
    if (!first) {
      const def = defaultForPlatform(workspace, "openai")
      initial.sub2_base_url = def.base_url
      initial.sub2_concurrency = String(def.concurrency || 10)
      initial.sub2_priority = String(def.priority || 10)
      initial.sub2_name = channel.name || ""
    }
    setEditingKey(null)
    setForm(initial)
    setFormError(null)
    setFormMixedConflict(false)
    setKeyDialogMode("create")
    setKeyDialogOpen(true)
  }

  function openEditDialog(item: ChannelKeyWorkspaceItem) {
    if (!channel) return
    const next: KeyFormState = {
      ...emptyKeyForm,
      name: item.name ?? "",
      status: item.status === "disabled" ? "disabled" : "active",
      sync_to_sub2api: false,
    }
    if (channel.type === "newapi") {
      next.group = item.group ?? ""
      const remainUSD = Math.max(0, Math.round(((item.quota ?? 0) - (item.quota_used ?? 0)) * 10000) / 10000)
      next.remain_quota = String(remainUSD)
      next.unlimited_quota = !!item.unlimited_quota
      next.expired_time = item.expired_time != null ? String(item.expired_time) : "-1"
      next.model_limits_enabled = !!item.model_limits_enabled
      next.model_limits = item.model_limits ?? ""
      next.allow_ips = item.allow_ips ?? ""
      next.cross_group_retry = !!item.cross_group_retry
    } else {
      next.group_id = item.group_id != null ? String(item.group_id) : ""
      next.quota = item.quota ? String(item.quota) : "0"
      next.expires_at = item.expires_at ? toDateTimeLocal(item.expires_at) : ""
      next.ip_whitelist = (item.ip_whitelist ?? []).join("\n")
      next.ip_blacklist = (item.ip_blacklist ?? []).join("\n")
      next.rate_limit_5h = item.rate_limit_5h ? String(item.rate_limit_5h) : "0"
      next.rate_limit_1d = item.rate_limit_1d ? String(item.rate_limit_1d) : "0"
      next.rate_limit_7d = item.rate_limit_7d ? String(item.rate_limit_7d) : "0"
    }
    setEditingKey(item)
    setForm(next)
    setFormError(null)
    setFormMixedConflict(false)
    setKeyDialogMode("edit")
    setKeyDialogOpen(true)
  }

  async function submitKeyDialog(e: FormEvent, confirmMixedOverride?: boolean) {
    e.preventDefault()
    if (!channel || !selectedChannelID) return
    setFormSubmitting(true)
    setFormError(null)
    if (!confirmMixedOverride) setFormMixedConflict(false)
    try {
      if (!form.name.trim()) throw new Error("密钥名称不能为空")
      if (keyDialogMode === "edit" && editingKey) {
        const payload =
          channel.type === "newapi"
            ? {
                name: form.name.trim(),
                status: form.status,
                group: form.group.trim(),
                quota: optionalFloat(form.remain_quota) ?? 0,
                unlimited_quota: form.unlimited_quota,
                expired_time: optionalInt(form.expired_time) ?? -1,
                model_limits_enabled: form.model_limits_enabled,
                model_limits: form.model_limits.trim(),
                allow_ips: form.allow_ips.trim(),
                cross_group_retry: form.cross_group_retry,
              }
            : {
                name: form.name.trim(),
                status: form.status,
                group_id: optionalInt(form.group_id),
                quota: optionalFloat(form.quota) ?? 0,
                expires_at: localDateTimeToISO(form.expires_at) ?? "",
                ip_whitelist: splitLines(form.ip_whitelist),
                ip_blacklist: splitLines(form.ip_blacklist),
                rate_limit_5h: optionalFloat(form.rate_limit_5h) ?? 0,
                rate_limit_1d: optionalFloat(form.rate_limit_1d) ?? 0,
                rate_limit_7d: optionalFloat(form.rate_limit_7d) ?? 0,
              }
        await apiFetch(`/channels/${selectedChannelID}/api-keys/${editingKey.id}`, {
          method: "PUT",
          body: JSON.stringify(payload),
        })
        toast.success("上游密钥已更新")
        setKeyDialogOpen(false)
        await loadWorkspace(selectedChannelID, false)
        return
      }

      const upstreamPayload: Record<string, unknown> =
        channel.type === "newapi"
          ? {
              name: form.name.trim(),
              group: form.group.trim(),
              quota: optionalFloat(form.remain_quota) ?? 0,
              unlimited_quota: form.unlimited_quota,
              expired_time: optionalInt(form.expired_time) ?? -1,
              model_limits_enabled: form.model_limits_enabled,
              model_limits: form.model_limits.trim(),
              allow_ips: form.allow_ips.trim(),
              cross_group_retry: form.cross_group_retry,
            }
          : {
              name: form.name.trim(),
              group_id: optionalInt(form.group_id),
              quota: optionalFloat(form.quota) ?? 0,
              ip_whitelist: splitLines(form.ip_whitelist),
              ip_blacklist: splitLines(form.ip_blacklist),
              rate_limit_5h: optionalFloat(form.rate_limit_5h) ?? 0,
              rate_limit_1d: optionalFloat(form.rate_limit_1d) ?? 0,
              rate_limit_7d: optionalFloat(form.rate_limit_7d) ?? 0,
              ...(optionalInt(form.expires_in_days) != null ? { expires_in_days: optionalInt(form.expires_in_days) } : {}),
            }
      if (form.custom_key.trim()) upstreamPayload.custom_key = form.custom_key.trim()

      const body: Record<string, unknown> = {
        ...upstreamPayload,
        sync_to_sub2api: Boolean(workspace?.can_write && form.sync_to_sub2api),
      }
      if (workspace?.can_write && form.sync_to_sub2api) {
        if (!form.sub2_base_url.trim()) throw new Error("请填写 Sub2API 上游 Base URL")
        const def = defaultForPlatform(workspace, form.sub2_platform)
        body.sub2api = {
          name: form.sub2_name.trim(),
          platform: form.sub2_platform,
          base_url: form.sub2_base_url.trim(),
          group_ids: form.sub2_group_ids,
          proxy_id: def.proxy_id ?? null,
          concurrency: optionalInt(form.sub2_concurrency) ?? 10,
          priority: optionalInt(form.sub2_priority) ?? 10,
          rate_multiplier: optionalFloat(form.sub2_rate_multiplier) ?? null,
          notes: form.sub2_notes.trim(),
          confirm_mixed_channel_risk: Boolean(confirmMixedOverride ?? form.sub2_confirm_mixed),
        }
      }

      const res = await apiFetch<ChannelKeyProvisionResponse>(`/channels/${selectedChannelID}/keys-workspace/provision`, {
        method: "POST",
        body: JSON.stringify(body),
      })
      if (res.partial) {
        toast.warning(res.sync_error || "上游密钥已创建，但同步到 Sub2API 未完成，请在列表行内重试")
        setKeyDialogOpen(false)
        await loadWorkspace(selectedChannelID, false)
        return
      }
      if (res.sub2api_account) {
        toast.success(`已新建上游密钥并同步创建 Sub2API 账号 #${res.sub2api_account.id}`)
      } else {
        toast.success("上游密钥已创建")
      }
      setKeyDialogOpen(false)
      await loadWorkspace(selectedChannelID, false)
    } catch (err) {
      const apiErr = err as Error & { body?: { mixed_channel_conflict?: boolean } }
      if (apiErr.body?.mixed_channel_conflict) {
        setFormMixedConflict(true)
      }
      setFormError(apiErr.message || "提交失败")
    } finally {
      setFormSubmitting(false)
    }
  }

  function openSyncExistingDialog(item: ChannelKeyWorkspaceItem) {
    if (!channel) return
    const groupName = item.group_name || item.group || ""
    const matchedGroup = upstreamGroups.find((g) => (item.group_id != null && g.id === item.group_id) || (groupName && g.name === groupName))
    const plat = matchedGroup?.inferred_platform || "openai"
    const def = defaultForPlatform(workspace, plat)
    const chPrefix = channel.name ? `${channel.name} · ` : ""
    setSyncingKey(item)
    setSyncSubName(`${chPrefix}${groupName || item.name}`)
    setSyncSubPlatform(plat)
    setSyncSubBaseURL(def.base_url)
    setSyncSubGroupIDs(singlePlatformGroupIDs(workspace, plat))
    setSyncSubConcurrency(String(def.concurrency || 10))
    setSyncSubPriority(String(def.priority || 10))
    setSyncSubRateMult("")
    setSyncSubError(null)
    setSyncSubMixedConflict(false)
  }

  async function submitSyncExisting(confirmMixed = false) {
    if (!workspace?.can_write) return
    if (!syncingKey || !selectedChannelID) return
    setSyncSubSubmitting(true)
    setSyncSubError(null)
    if (!confirmMixed) setSyncSubMixedConflict(false)
    try {
      const def = defaultForPlatform(workspace, syncSubPlatform)
      const account = await apiFetch<{ id: number; name: string }>(`/channels/${selectedChannelID}/api-keys/${syncingKey.id}/sync-to-sub2api`, {
        method: "POST",
        body: JSON.stringify({
          name: syncSubName.trim(),
          platform: syncSubPlatform,
          base_url: syncSubBaseURL.trim(),
          group_ids: syncSubGroupIDs,
          proxy_id: def.proxy_id ?? null,
          concurrency: optionalInt(syncSubConcurrency) ?? 10,
          priority: optionalInt(syncSubPriority) ?? 10,
          rate_multiplier: optionalFloat(syncSubRateMult) ?? null,
          confirm_mixed_channel_risk: confirmMixed,
        }),
      })
      toast.success(`已同步为 Sub2API 账号 #${account.id}`)
      setSyncingKey(null)
      await loadWorkspace(selectedChannelID, false)
    } catch (e) {
      const err = e as Error & { body?: { mixed_channel_conflict?: boolean } }
      if (err.body?.mixed_channel_conflict) {
        setSyncSubMixedConflict(true)
      }
      setSyncSubError(err.message || "发送到 Sub2API 失败")
    } finally {
      setSyncSubSubmitting(false)
    }
  }

  function openDeleteDialog(item: ChannelKeyWorkspaceItem) {
    setDeletingKey(item)
    setDeleteLinkAction(item.linked_accounts.length > 0 && workspace?.can_write ? "disable_and_unbind" : "none")
  }

  async function confirmSafeDelete() {
    if (!deletingKey || !selectedChannelID) return
    setDeletingSubmit(true)
    try {
      await apiFetch(`/channels/${selectedChannelID}/api-keys/${deletingKey.id}/delete`, {
        method: "POST",
        body: JSON.stringify({
          sub2api_action: workspace?.can_write && deletingKey.linked_accounts.length > 0 ? deleteLinkAction : "none",
          account_ids: deletingKey.linked_accounts.map((a) => a.id),
        }),
      })
      toast.success(`密钥 ${deletingKey.name} 已删除`)
      setDeletingKey(null)
      await loadWorkspace(selectedChannelID, false)
    } catch (e) {
      const err = e as Error
      toast.error(err.message || "删除失败")
    } finally {
      setDeletingSubmit(false)
    }
  }

  const bulkGroupPlatforms = useMemo(() => {
    const set = new Set<string>()
    for (const acc of bulkGroupAccounts) {
      const p = acc.platform.trim().toLowerCase()
      if (p) set.add(p)
    }
    return set
  }, [bulkGroupAccounts])

  const bulkGroupCandidates = useMemo(() => {
    const kw = bulkGroupSearch.trim().toLowerCase()
    return sub2Groups.filter((g) => {
      const p = g.platform.trim().toLowerCase()
      if (bulkGroupPlatforms.size > 0 && p && !bulkGroupPlatforms.has(p)) return false
      if (!kw) return true
      return g.name.toLowerCase().includes(kw) || String(g.id).includes(kw) || p.includes(kw)
    })
  }, [sub2Groups, bulkGroupPlatforms, bulkGroupSearch])

  const bulkSyncPlatforms = useMemo(() => {
    if (bulkSyncPlatform !== "auto") return new Set([bulkSyncPlatform.toLowerCase()])
    const set = new Set<string>()
    for (const item of bulkSyncItems) {
      set.add(resolveKeyPlatform(item, upstreamGroups).toLowerCase())
    }
    return set
  }, [bulkSyncPlatform, bulkSyncItems, upstreamGroups])

  const bulkSyncGroupCandidates = useMemo(
    () =>
      sub2Groups.filter((g) => {
        const p = g.platform.trim().toLowerCase()
        return bulkSyncPlatforms.size === 0 || !p || bulkSyncPlatforms.has(p)
      }),
    [sub2Groups, bulkSyncPlatforms],
  )

  function openBulkGroupsDialog() {
    if (selectedLinkedAccounts.length === 0) return
    setBulkGroupAccounts(selectedLinkedAccounts)
    setBulkGroupMode("add")
    setBulkGroupIDs([])
    setBulkGroupSearch("")
    setBulkGroupProgress(null)
    setBulkGroupConflicts([])
    setBulkGroupsOpen(true)
  }

  async function runBulkGroupUpdate(onlyConflicts = false) {
    if (!workspace?.can_write) return
    if (!selectedChannelID) return
    const selectedGroupByID = new Map<number, ChannelKeySub2APIGroupOption>()
    for (const g of sub2Groups) selectedGroupByID.set(g.id, g)

    const tasks = onlyConflicts
      ? bulkGroupConflicts.map((c) => ({ account: c.account, targetGroupIDs: c.targetGroupIDs }))
      : bulkGroupAccounts.map((acc) => {
          const accPlat = acc.platform.trim().toLowerCase()
          const matchingPickedIDs = bulkGroupIDs.filter((gid) => {
            const g = selectedGroupByID.get(gid)
            const gPlat = g?.platform?.trim().toLowerCase() || ""
            return !accPlat || !gPlat || gPlat === accPlat
          })
          const existingIDs = acc.groups.map((g) => g.id)
          let targetIDs: number[]
          if (bulkGroupMode === "add") {
            targetIDs = Array.from(new Set([...existingIDs, ...matchingPickedIDs]))
          } else if (bulkGroupMode === "remove") {
            const removeSet = new Set(matchingPickedIDs)
            targetIDs = existingIDs.filter((id) => !removeSet.has(id))
          } else {
            targetIDs = Array.from(new Set(matchingPickedIDs))
          }
          targetIDs.sort((a, b) => a - b)
          return { account: acc, targetGroupIDs: targetIDs }
        })

    if (tasks.length === 0) return
    setBulkGroupRunning(true)
    const nextFailed: Array<{ label: string; error: string }> = []
    const nextConflicts: BulkGroupConflictItem[] = []
    let success = 0
    setBulkGroupProgress({ done: 0, total: tasks.length, success: 0, failed: [] })

    for (let i = 0; i < tasks.length; i++) {
      const t = tasks[i]
      try {
        await apiFetch(`/channels/${selectedChannelID}/keys-workspace/accounts/${t.account.id}/groups`, {
          method: "PUT",
          body: JSON.stringify({
            group_ids: t.targetGroupIDs,
            confirm_mixed_channel_risk: onlyConflicts,
          }),
        })
        success++
      } catch (e) {
        const err = e as Error & { body?: { mixed_channel_conflict?: boolean } }
        if (err.body?.mixed_channel_conflict && !onlyConflicts) {
          nextConflicts.push({
            account: t.account,
            targetGroupIDs: t.targetGroupIDs,
            error: err.message || "存在混合渠道风险",
          })
        } else {
          nextFailed.push({
            label: `#${t.account.id} ${t.account.name}`,
            error: err.message || "更新失败",
          })
        }
      }
      setBulkGroupProgress({
        done: i + 1,
        total: tasks.length,
        success,
        failed: [...nextFailed],
      })
    }

    setBulkGroupConflicts(nextConflicts)
    setBulkGroupRunning(false)
    if (success > 0) {
      await loadWorkspace(selectedChannelID, false)
    }
    if (nextFailed.length === 0 && nextConflicts.length === 0) {
      toast.success(`已批量更新 ${success} 个 Sub2API 账号分组`)
      setBulkGroupsOpen(false)
    } else if (success > 0) {
      toast.warning(`已更新 ${success} 个账号，${nextConflicts.length + nextFailed.length} 个需关注`)
    }
  }

  function openBulkSyncDialog() {
    if (selectedUnsyncedItems.length === 0 || !channel) return
    setBulkSyncItems(selectedUnsyncedItems)
    setBulkSyncPlatform("auto")
    setBulkSyncBaseURL("")
    const firstPlat = resolveKeyPlatform(selectedUnsyncedItems[0], upstreamGroups)
    const def = defaultForPlatform(workspace, firstPlat)
    setBulkSyncConcurrency(String(def.concurrency || 10))
    setBulkSyncPriority(String(def.priority || 10))
    setBulkSyncRateMult("")
    setBulkSyncGroupIDs([])
    setBulkSyncConfirmMixed(false)
    setBulkSyncProgress(null)
    setBulkSyncConflicts([])
    setBulkSyncOpen(true)
  }

  async function runBulkSync(onlyConflicts = false) {
    if (!workspace?.can_write) return
    if (!selectedChannelID || !channel) return
    let tasks: Array<{ item: ChannelKeyWorkspaceItem; payload: Record<string, unknown> }>
    if (onlyConflicts) {
      tasks = bulkSyncConflicts.map((c) => ({
        item: c.item,
        payload: { ...c.payload, confirm_mixed_channel_risk: true },
      }))
    } else {
      let conc = 10
      let prio = 10
      let rateMult: number | null = null
      try {
        conc = optionalInt(bulkSyncConcurrency) ?? 10
        prio = optionalInt(bulkSyncPriority) ?? 10
        rateMult = optionalFloat(bulkSyncRateMult) ?? null
      } catch (e) {
        toast.error((e as Error).message || "参数格式有误")
        return
      }
      const groupByID = new Map<number, ChannelKeySub2APIGroupOption>()
      for (const g of sub2Groups) groupByID.set(g.id, g)
      const chPrefix = channel.name ? `${channel.name} · ` : ""

      tasks = bulkSyncItems.map((item) => {
        const plat = bulkSyncPlatform === "auto" ? resolveKeyPlatform(item, upstreamGroups) : bulkSyncPlatform
        const def = defaultForPlatform(workspace, plat)
        const groupLabel = item.group_name || item.group || ""
        const baseURL = bulkSyncBaseURL.trim() || def.base_url
        const scopedGroupIDs = bulkSyncGroupIDs.filter((gid) => {
          const g = groupByID.get(gid)
          const gPlat = g?.platform?.trim().toLowerCase() || ""
          return !gPlat || gPlat === plat.toLowerCase()
        })
        return {
          item,
          payload: {
            name: `${chPrefix}${groupLabel || item.name}`,
            platform: plat,
            base_url: baseURL,
            group_ids: scopedGroupIDs,
            proxy_id: def.proxy_id ?? null,
            concurrency: conc,
            priority: prio,
            rate_multiplier: rateMult,
            confirm_mixed_channel_risk: bulkSyncConfirmMixed,
          },
        }
      })
    }

    if (tasks.length === 0) return
    setBulkSyncRunning(true)
    const nextFailed: Array<{ label: string; error: string }> = []
    const nextConflicts: BulkSyncConflictItem[] = []
    const succeededIDs: number[] = []
    setBulkSyncProgress({ done: 0, total: tasks.length, success: 0, failed: [] })

    for (let i = 0; i < tasks.length; i++) {
      const t = tasks[i]
      try {
        await apiFetch(`/channels/${selectedChannelID}/api-keys/${t.item.id}/sync-to-sub2api`, {
          method: "POST",
          body: JSON.stringify(t.payload),
        })
        succeededIDs.push(t.item.id)
      } catch (e) {
        const err = e as Error & { body?: { mixed_channel_conflict?: boolean } }
        if (err.body?.mixed_channel_conflict && !onlyConflicts && !bulkSyncConfirmMixed) {
          nextConflicts.push({
            item: t.item,
            payload: t.payload,
            error: err.message || "存在混合渠道风险",
          })
        } else {
          nextFailed.push({
            label: `${t.item.name} (#${t.item.id})`,
            error: err.message || "发送失败",
          })
        }
      }
      setBulkSyncProgress({
        done: i + 1,
        total: tasks.length,
        success: succeededIDs.length,
        failed: [...nextFailed],
      })
    }

    setBulkSyncConflicts(nextConflicts)
    setBulkSyncRunning(false)
    if (succeededIDs.length > 0) {
      const doneSet = new Set(succeededIDs)
      setSelectedKeyIDs((prev) => prev.filter((id) => !doneSet.has(id)))
      await loadWorkspace(selectedChannelID, false)
    }
    if (nextFailed.length === 0 && nextConflicts.length === 0) {
      toast.success(`已将 ${succeededIDs.length} 把密钥批量发送到 Sub2API`)
      setBulkSyncOpen(false)
    } else if (succeededIDs.length > 0) {
      toast.warning(`已发送 ${succeededIDs.length} 条，${nextConflicts.length + nextFailed.length} 条需关注`)
    }
  }

  async function handleQuickClaimNewAPI(item: ChannelKeyWorkspaceItem, newAPIChannelID: number) {
    if (!selectedChannelID) return
    setClaimingNewAPIKeyID(item.id)
    try {
      await apiFetch(`/channels/${selectedChannelID}/keys-workspace/newapi-link`, {
        method: "PUT",
        body: JSON.stringify({
          upstream_key_id: item.id,
          newapi_channel_id: newAPIChannelID,
          sales_groups: item.suggested_newapi_channel?.groups ?? [],
        }),
      })
      toast.success(`已将密钥「${item.name}」认领至 NewAPI 渠道 #${newAPIChannelID}`)
      await loadWorkspace(selectedChannelID, false)
    } catch (e) {
      toast.error((e as Error).message || "认领 NewAPI 渠道失败")
    } finally {
      setClaimingNewAPIKeyID(null)
    }
  }

  function openBulkStatusDialog(target: "active" | "disabled") {
    const items = target === "active" ? selectedDisabledItems : selectedActiveItems
    if (items.length === 0) return
    setBulkStatusItems(items)
    setBulkStatusProgress(null)
    setBulkStatusTarget(target)
  }

  async function runBulkStatus() {
    if (!selectedChannelID || !channel || !bulkStatusTarget) return
    setBulkStatusRunning(true)
    const nextFailed: Array<{ label: string; error: string }> = []
    let success = 0
    setBulkStatusProgress({ done: 0, total: bulkStatusItems.length, success: 0, failed: [] })

    for (let i = 0; i < bulkStatusItems.length; i++) {
      const item = bulkStatusItems[i]
      try {
        await apiFetch(`/channels/${selectedChannelID}/api-keys/${item.id}`, {
          method: "PUT",
          body: JSON.stringify(buildUpstreamUpdatePayloadFromItem(channel.type, item, bulkStatusTarget)),
        })
        success++
      } catch (e) {
        nextFailed.push({
          label: `${item.name} (#${item.id})`,
          error: (e as Error).message || "更新失败",
        })
      }
      setBulkStatusProgress({
        done: i + 1,
        total: bulkStatusItems.length,
        success,
        failed: [...nextFailed],
      })
    }

    setBulkStatusRunning(false)
    if (success > 0) {
      await loadWorkspace(selectedChannelID, false)
    }
    const label = bulkStatusTarget === "active" ? "启用" : "停用"
    if (nextFailed.length === 0) {
      toast.success(`已批量${label} ${success} 把上游密钥`)
      setBulkStatusTarget(null)
    } else if (success > 0) {
      toast.warning(`已${label} ${success} 条，${nextFailed.length} 条失败`)
    }
  }

  function openBulkDeleteDialog() {
    if (selectedVisibleItems.length === 0) return
    const hasLinked = selectedVisibleItems.some((item) => item.linked_accounts.length > 0)
    setBulkDeleteItems(selectedVisibleItems)
    setBulkDeleteAction(hasLinked && workspace?.can_write ? "disable_and_unbind" : "none")
    setBulkDeleteProgress(null)
    setBulkDeleteOpen(true)
  }

  async function runBulkDelete() {
    if (!selectedChannelID) return
    setBulkDeleteRunning(true)
    const nextFailed: Array<{ label: string; error: string }> = []
    const deletedIDs: number[] = []
    setBulkDeleteProgress({ done: 0, total: bulkDeleteItems.length, success: 0, failed: [] })

    for (let i = 0; i < bulkDeleteItems.length; i++) {
      const item = bulkDeleteItems[i]
      try {
        await apiFetch(`/channels/${selectedChannelID}/api-keys/${item.id}/delete`, {
          method: "POST",
          body: JSON.stringify({
            sub2api_action: workspace?.can_write && item.linked_accounts.length > 0 ? bulkDeleteAction : "none",
            account_ids: item.linked_accounts.map((a) => a.id),
          }),
        })
        deletedIDs.push(item.id)
      } catch (e) {
        nextFailed.push({
          label: `${item.name} (#${item.id})`,
          error: (e as Error).message || "删除失败",
        })
      }
      setBulkDeleteProgress({
        done: i + 1,
        total: bulkDeleteItems.length,
        success: deletedIDs.length,
        failed: [...nextFailed],
      })
    }

    setBulkDeleteRunning(false)
    if (deletedIDs.length > 0) {
      const delSet = new Set(deletedIDs)
      setSelectedKeyIDs((prev) => prev.filter((id) => !delSet.has(id)))
      await loadWorkspace(selectedChannelID, false)
    }
    if (nextFailed.length === 0) {
      toast.success(`已批量删除 ${deletedIDs.length} 把密钥`)
      setBulkDeleteOpen(false)
    } else if (deletedIDs.length > 0) {
      toast.warning(`已删除 ${deletedIDs.length} 把密钥，${nextFailed.length} 把失败`)
    }
  }

  const sub2GroupsForCreate = useMemo(
    () => sub2Groups.filter((g) => g.platform.toLowerCase() === form.sub2_platform.toLowerCase()),
    [sub2Groups, form.sub2_platform],
  )
  const sub2GroupsForSync = useMemo(
    () => sub2Groups.filter((g) => g.platform.toLowerCase() === syncSubPlatform.toLowerCase()),
    [sub2Groups, syncSubPlatform],
  )

  const selectedUpstreamGroupInfo = useMemo(() => {
    if (!channel) return null
    if (channel.type === "newapi") {
      return upstreamGroups.find((g) => g.name === form.group) ?? null
    }
    const gid = Number(form.group_id)
    return upstreamGroups.find((g) => g.id != null && g.id === gid) ?? null
  }, [channel, upstreamGroups, form.group, form.group_id])

  const channelKeysCommands = useMemo<PageContextCommand[]>(() => {
    if (redirectToAutopilot || redirectToKeyHub || !selectedChannelID) return []
    return [
      {
        id: "channel-keys-create",
        title: `新建上游密钥${channel ? `（${channel.name}）` : ""}`,
        subtitle: "在本站的上游渠道创建密钥",
        keywords: "create new key 新建 密钥 添加",
        icon: Plus,
        action: () => openCreateDialog(),
      },
      {
        id: "channel-keys-sync-rates",
        title: "同步当前渠道上游倍率与密钥",
        subtitle: "立即拉取最新上游分组倍率并核对本站绑定关系",
        keywords: "sync rates 同步 倍率 刷新 密钥",
        icon: RefreshCw,
        action: () => void loadWorkspace(selectedChannelID, true),
      },
      {
        id: "channel-keys-filter-unsynced",
        title: "仅看未接入本站的密钥",
        subtitle: "快速筛选待同步至我方分组的游离上游 Key",
        keywords: "unsynced 未接入 筛选",
        icon: KeyRound,
        action: () => setSyncFilter("unsynced"),
      },
      {
        id: "channel-keys-filter-synced",
        title: "仅看已接入本站的密钥",
        subtitle: "核对当前渠道已绑定到本站的 Key",
        keywords: "synced 已接入 筛选",
        icon: Database,
        action: () => setSyncFilter("synced"),
      },
    ]
    // openCreateDialog 引用当前渲染上下文状态，稳定随 selectedChannelID/channel 更新即可
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [channel, loadWorkspace, redirectToAutopilot, redirectToKeyHub, selectedChannelID])
  usePageCommands("channel-keys", channelKeysCommands)

  if (redirectToAutopilot) {
    return <Navigate to={legacyAutopilotTarget} replace />
  }
  if (redirectToKeyHub) {
    return <Navigate to="/channels/key-hub" replace />
  }

  return (
    <div className="space-y-4">
      {!mainSub2Enabled ? (
        <div className="flex flex-wrap items-center justify-between gap-2 rounded-[var(--ui-radius)] border border-brand/25 bg-brand/5 px-3 py-2 text-xs text-muted-foreground">
          <div className="min-w-0 flex-1">
            {!isMainInstance ? (
              <>
                在此管理上游密钥，支持直接在行尾点击「关联」认领已有 NewAPI 渠道或一键推送新建渠道；如需按销售组批量审批补位，也可前往智能调控选择销售组并核对货源。
                {workspace?.newapi_source_mode === "hybrid" ? (
                  <span className="ml-1.5 font-medium text-success">已启用 Admin API + PostgreSQL 只读双通道（支持全自动匹配与一键推送）。</span>
                ) : workspace?.newapi_source_mode === "db" ? (
                  <span className="ml-1.5 font-medium text-success">已启用 PostgreSQL 只读自动匹配（补充 Admin API 可解锁一键推送新建渠道）。</span>
                ) : workspace?.newapi_key_read_blocked ? (
                  <span className="ml-1.5 text-foreground/80">
                    当前 NewAPI 禁止 Admin API 直读 Key，可在实例设置补充 PostgreSQL 只读 DSN 开启全自动匹配。
                  </span>
                ) : null}
              </>
            ) : (
              "在此管理上游密钥。接入主站时，请前往智能调控，选择销售组并核对货源。"
            )}
          </div>
          {!isMainInstance && currentNewAPISite && addOwnedSite && (workspace?.newapi_key_read_blocked || !workspace?.newapi_can_write) ? (
            <Button
              type="button"
              size="sm"
              variant="outline"
              className="h-7 shrink-0 gap-1 bg-background/85 px-2.5 text-xs"
              onClick={() => addOwnedSite.openEditSite(currentNewAPISite)}
            >
              <Settings2 className="size-3.5" />
              {workspace?.newapi_key_read_blocked ? "补充 PG 只读 DSN" : "补充 Admin API"}
            </Button>
          ) : null}
        </div>
      ) : null}
      <PageHeader
        icon={<KeyRound className="size-4" />}
        title="单渠道密钥"
        filters={
          <>
            <RouteViewTabs
              ariaLabel="密钥管理视图切换"
              activePath="/channels/keys"
              items={[
                { to: "/channels/key-hub", label: "全网密钥池", icon: Database },
                { to: "/channels/keys", label: "单渠道密钥", icon: KeyRound },
              ]}
            />
            {channelList.length > 0 ? (
              <Select value={selectedChannelID != null ? String(selectedChannelID) : ""} onValueChange={handleSelectChannel}>
                <SelectTrigger className="h-8 w-44 bg-background text-xs sm:w-48" aria-label="选择上游渠道">
                  <SelectValue placeholder="选择渠道" />
                </SelectTrigger>
                <SelectContent>
                  {channelList.map((c) => (
                    <SelectItem key={c.id} value={String(c.id)}>
                      {formatChannelDisplayName(c.name, c.type)}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            ) : null}
          </>
        }
        onRefresh={() => void triggerRefresh()}
        refreshing={manualRefreshing}
        refreshDisabled={!selectedChannelID || !selectedChannelSupportsKeys}
        actions={
          <>
            {isMainInstance && workspace?.sub2api_connected ? (
              <Button
                type="button"
                variant="outline"
                size="sm"
                className="h-8 shrink-0 gap-1.5 rounded-[var(--ui-radius)] text-xs"
                disabled={!selectedChannelID || !selectedChannelSupportsKeys || !workspace}
                onClick={() => setGroupSyncOpen(true)}
              >
                <GitBranch className="size-3.5" />
                分组自动接入
              </Button>
            ) : null}
            <Button
              type="button"
              variant="outline"
              size="sm"
              className="h-8 shrink-0 gap-1.5 rounded-[var(--ui-radius)] text-xs"
              disabled={!selectedChannelID || !selectedChannelSupportsKeys || syncingRates || loading}
              onClick={() => selectedChannelID && void loadWorkspace(selectedChannelID, true)}
            >
              <RefreshCw className={cn("size-3.5", syncingRates && "animate-spin")} />
              同步上游倍率
            </Button>
            <Button
              type="button"
              size="sm"
              className="h-8 shrink-0 gap-1.5 rounded-[var(--ui-radius)] text-xs"
              disabled={!selectedChannelID || !selectedChannelSupportsKeys || !workspace}
              onClick={openCreateDialog}
            >
              <Plus className="size-3.5" />
              新增密钥
            </Button>
          </>
        }
      />

      {isMainInstance && workspace && !workspace.sub2api_connected ? (
        <div className="flex items-center gap-2 rounded-[var(--ui-radius)] border border-warning/40 bg-warning/10 px-3 py-2 text-xs text-warning">
          <AlertTriangle className="size-4 shrink-0" />
          <span>当前未连接 Sub2API 数据库，仅展示上游密钥与倍率；配置主站数据库连接后即可自动关联我方账号与分组。</span>
        </div>
      ) : isMainInstance && workspace && !workspace.can_write && workspace.write_disabled_reason ? (
        <div className="flex items-center gap-2 rounded-[var(--ui-radius)] border border-warning/40 bg-warning/10 px-3 py-2 text-xs text-warning">
          <AlertTriangle className="size-4 shrink-0" />
          <span>只读提示：{workspace.write_disabled_reason}</span>
        </div>
      ) : null}

      {selectedChannelObj && !selectedChannelSupportsKeys ? (
        <EmptyState
          icon={KeyRound}
          title={`${selectedChannelObj.name} 暂不支持远程密钥管理`}
          description="当前渠道类型仅提供开放 API 余额或模型目录采集，上游站点未暴露密钥增删查改接口；请选择 Sub2API、NewAPI 或支持管理密钥的第三方中转渠道。"
          action={
            channelList.some(channelSupportsKeyManagement) ? (
              <Button
                type="button"
                size="sm"
                variant="outline"
                onClick={() => {
                  const first = channelList.find(channelSupportsKeyManagement)
                  if (first) handleSelectChannel(String(first.id))
                }}
              >
                切换到支持密钥管理的渠道
              </Button>
            ) : undefined
          }
        />
      ) : (
      <ChannelKeysTableCard
        newAPI={!isMainInstance}
        selectedChannelID={selectedChannelID}
        channel={channel}
        workspace={workspace}
        sub2Groups={sub2Groups}
        loading={loading}
        channelsLoading={channelsQuery.loading}
        error={error}
        search={search}
        onSearchChange={setSearch}
        syncFilter={syncFilter}
        onSyncFilterChange={setSyncFilter}
        filteredItems={filteredItems}
        revealedKeys={revealedKeys}
        revealingID={revealingID}
        selectedIDSet={selectedIDSet}
        selectedVisibleItems={selectedVisibleItems}
        allVisibleSelected={allVisibleSelected}
        someVisibleSelected={someVisibleSelected}
        selectedLinkedAccounts={selectedLinkedAccounts}
        selectedUnsyncedItems={selectedUnsyncedItems}
        selectedDisabledItems={selectedDisabledItems}
        selectedActiveItems={selectedActiveItems}
        onToggleSelectKey={toggleSelectKey}
        onToggleSelectAllVisible={toggleSelectAllVisible}
        onClearSelection={() => setSelectedKeyIDs([])}
        onToggleReveal={(item) => void handleToggleReveal(item)}
        onCopyKey={(item) => handleCopyKey(item)}
        onOpenEdit={openEditDialog}
        onOpenSyncExisting={openSyncExistingDialog}
        onOpenNewAPILink={(item) => setNewAPILinkKey(item)}
        onQuickClaimNewAPI={(item, cid) => void handleQuickClaimNewAPI(item, cid)}
        claimingNewAPIKeyID={claimingNewAPIKeyID}
        onOpenDelete={openDeleteDialog}
        onOpenBulkGroups={openBulkGroupsDialog}
        onOpenBulkSync={openBulkSyncDialog}
        onOpenBulkStatus={openBulkStatusDialog}
        onOpenBulkDelete={openBulkDeleteDialog}
        onReloadWorkspace={() => (selectedChannelID ? loadWorkspace(selectedChannelID, false) : undefined)}
      />
      )}

      <ChannelGroupSyncDialog
        open={groupSyncOpen}
        onOpenChange={setGroupSyncOpen}
        channelID={selectedChannelID}
        channelName={selectedChannelObj ? formatChannelDisplayName(selectedChannelObj.name, selectedChannelObj.type) : ""}
        workspace={workspace}
        onApplied={() => selectedChannelID ? loadWorkspace(selectedChannelID, false) : undefined}
      />

      <ChannelKeyFormDialog
        open={keyDialogOpen}
        onOpenChange={setKeyDialogOpen}
        mode={keyDialogMode}
        channel={channel}
        workspace={workspace}
        upstreamGroups={upstreamGroups}
        sub2GroupsForCreate={sub2GroupsForCreate}
        selectedUpstreamGroupInfo={selectedUpstreamGroupInfo}
        form={form}
        setForm={setForm}
        submitting={formSubmitting}
        error={formError}
        mixedConflict={formMixedConflict}
        onApplyUpstreamGroup={applyUpstreamGroupToCreateForm}
        onSubmit={(e, confirmMixedOverride) => void submitKeyDialog(e, confirmMixedOverride)}
        onGroupCreated={() => (selectedChannelID ? loadWorkspace(selectedChannelID, false) : undefined)}
      />

      <SyncExistingKeyDialog
        syncingKey={syncingKey}
        onClose={() => setSyncingKey(null)}
        workspace={workspace}
        syncSubName={syncSubName}
        setSyncSubName={setSyncSubName}
        syncSubPlatform={syncSubPlatform}
        setSyncSubPlatform={setSyncSubPlatform}
        syncSubBaseURL={syncSubBaseURL}
        setSyncSubBaseURL={setSyncSubBaseURL}
        syncSubConcurrency={syncSubConcurrency}
        setSyncSubConcurrency={setSyncSubConcurrency}
        syncSubPriority={syncSubPriority}
        setSyncSubPriority={setSyncSubPriority}
        syncSubRateMult={syncSubRateMult}
        setSyncSubRateMult={setSyncSubRateMult}
        syncSubGroupIDs={syncSubGroupIDs}
        setSyncSubGroupIDs={setSyncSubGroupIDs}
        sub2GroupsForSync={sub2GroupsForSync}
        syncSubError={syncSubError}
        syncSubMixedConflict={syncSubMixedConflict}
        syncSubSubmitting={syncSubSubmitting}
        onSubmit={(confirmMixed) => void submitSyncExisting(confirmMixed)}
        onGroupCreated={() => (selectedChannelID ? loadWorkspace(selectedChannelID, false) : undefined)}
      />

      <NewAPILinkDialog
        item={newAPILinkKey}
        channel={channel}
        workspace={workspace}
        onConfigureAccess={
          currentNewAPISite && addOwnedSite && !(workspace?.newapi_write_disabled_reason || "").includes("SUB2API_SCHEDULER_WRITE_DISABLED")
            ? () => addOwnedSite.openEditSite(currentNewAPISite)
            : undefined
        }
        onClose={() => setNewAPILinkKey(null)}
        onUpdated={() => selectedChannelID ? loadWorkspace(selectedChannelID, false) : undefined}
      />

      <SafeDeleteKeyDialog
        deletingKey={deletingKey}
        onClose={() => setDeletingKey(null)}
        deleteLinkAction={deleteLinkAction}
        setDeleteLinkAction={setDeleteLinkAction}
        deletingSubmit={deletingSubmit}
        onConfirm={() => void confirmSafeDelete()}
      />

      <BulkGroupsDialog
        open={bulkGroupsOpen}
        onOpenChange={setBulkGroupsOpen}
        accounts={bulkGroupAccounts}
        platforms={bulkGroupPlatforms}
        mode={bulkGroupMode}
        setMode={setBulkGroupMode}
        groupIDs={bulkGroupIDs}
        setGroupIDs={setBulkGroupIDs}
        search={bulkGroupSearch}
        setSearch={setBulkGroupSearch}
        candidates={bulkGroupCandidates}
        running={bulkGroupRunning}
        progress={bulkGroupProgress}
        conflicts={bulkGroupConflicts}
        onRun={(onlyConflicts) => void runBulkGroupUpdate(onlyConflicts)}
        canWrite={Boolean(workspace?.can_write)}
        onGroupCreated={() => (selectedChannelID ? loadWorkspace(selectedChannelID, false) : undefined)}
      />

      <BulkSyncDialog
        open={bulkSyncOpen}
        onOpenChange={setBulkSyncOpen}
        workspace={workspace}
        items={bulkSyncItems}
        platform={bulkSyncPlatform}
        setPlatform={setBulkSyncPlatform}
        baseURL={bulkSyncBaseURL}
        setBaseURL={setBulkSyncBaseURL}
        concurrency={bulkSyncConcurrency}
        setConcurrency={setBulkSyncConcurrency}
        priority={bulkSyncPriority}
        setPriority={setBulkSyncPriority}
        rateMult={bulkSyncRateMult}
        setRateMult={setBulkSyncRateMult}
        groupIDs={bulkSyncGroupIDs}
        setGroupIDs={setBulkSyncGroupIDs}
        platforms={bulkSyncPlatforms}
        candidates={bulkSyncGroupCandidates}
        confirmMixed={bulkSyncConfirmMixed}
        setConfirmMixed={setBulkSyncConfirmMixed}
        running={bulkSyncRunning}
        progress={bulkSyncProgress}
        conflicts={bulkSyncConflicts}
        onRun={(onlyConflicts) => void runBulkSync(onlyConflicts)}
        onGroupCreated={() => (selectedChannelID ? loadWorkspace(selectedChannelID, false) : undefined)}
      />

      <BulkStatusDialog
        target={bulkStatusTarget}
        onClose={() => setBulkStatusTarget(null)}
        items={bulkStatusItems}
        running={bulkStatusRunning}
        progress={bulkStatusProgress}
        onConfirm={() => void runBulkStatus()}
      />

      <BulkDeleteDialog
        open={bulkDeleteOpen}
        onOpenChange={setBulkDeleteOpen}
        items={bulkDeleteItems}
        action={bulkDeleteAction}
        setAction={setBulkDeleteAction}
        running={bulkDeleteRunning}
        progress={bulkDeleteProgress}
        onConfirm={() => void runBulkDelete()}
      />
    </div>
  )
}
