"use client"

import { useCallback, useEffect, useMemo, useState, type FormEvent } from "react"
import { useSearchParams } from "react-router-dom"
import {
  AlertTriangle,
  Check,
  Copy,
  Eye,
  EyeOff,
  KeyRound,
  Layers,
  Loader2,
  Pencil,
  Plus,
  Power,
  PowerOff,
  RefreshCw,
  Search,
  Send,
  Trash2,
  X,
} from "lucide-react"
import { toast } from "sonner"
import { Button } from "@/components/ui/button"
import { Card, CardContent } from "@/components/ui/card"
import { Checkbox } from "@/components/ui/checkbox"
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog"
import { Input } from "@/components/ui/input"
import { Label } from "@/components/ui/label"
import { Popover, PopoverContent, PopoverTrigger } from "@/components/ui/popover"
import { RadioGroup, RadioGroupItem } from "@/components/ui/radio-group"
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select"
import { Switch } from "@/components/ui/switch"
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table"
import { Textarea } from "@/components/ui/textarea"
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
import { channelTypeLabel, dateTime, decimal, formatRatio, money } from "@/lib/format"
import { useChannels } from "@/lib/queries"
import { cn } from "@/lib/utils"

type SyncFilter = "all" | "synced" | "unsynced" | "active" | "disabled"
type DeleteLinkAction = "disable_and_unbind" | "delete_account" | "none"
type BulkGroupMode = "add" | "remove" | "replace"

interface BulkRunResult {
  done: number
  total: number
  success: number
  failed: Array<{ label: string; error: string }>
}

interface BulkGroupConflictItem {
  account: ChannelKeyLinkedAccount
  targetGroupIDs: number[]
  error: string
}

interface BulkSyncConflictItem {
  item: ChannelKeyWorkspaceItem
  payload: Record<string, unknown>
  error: string
}

interface KeyFormState {
  name: string
  custom_key: string
  status: "active" | "disabled"
  group: string
  group_id: string
  remain_quota: string
  quota: string
  unlimited_quota: boolean
  expired_time: string
  expires_in_days: string
  expires_at: string
  model_limits_enabled: boolean
  model_limits: string
  allow_ips: string
  ip_whitelist: string
  ip_blacklist: string
  cross_group_retry: boolean
  rate_limit_5h: string
  rate_limit_1d: string
  rate_limit_7d: string
  sync_to_sub2api: boolean
  sub2_name: string
  sub2_platform: string
  sub2_base_url: string
  sub2_group_ids: number[]
  sub2_concurrency: string
  sub2_priority: string
  sub2_rate_multiplier: string
  sub2_notes: string
  sub2_confirm_mixed: boolean
}

const emptyKeyForm: KeyFormState = {
  name: "",
  custom_key: "",
  status: "active",
  group: "",
  group_id: "",
  remain_quota: "",
  quota: "",
  unlimited_quota: true,
  expired_time: "-1",
  expires_in_days: "",
  expires_at: "",
  model_limits_enabled: false,
  model_limits: "",
  allow_ips: "",
  ip_whitelist: "",
  ip_blacklist: "",
  cross_group_retry: false,
  rate_limit_5h: "",
  rate_limit_1d: "",
  rate_limit_7d: "",
  sync_to_sub2api: true,
  sub2_name: "",
  sub2_platform: "openai",
  sub2_base_url: "",
  sub2_group_ids: [],
  sub2_concurrency: "10",
  sub2_priority: "10",
  sub2_rate_multiplier: "",
  sub2_notes: "",
  sub2_confirm_mixed: false,
}

const PLATFORM_OPTIONS = [
  { value: "openai", label: "OpenAI" },
  { value: "anthropic", label: "Anthropic (Claude)" },
  { value: "gemini", label: "Gemini" },
  { value: "antigravity", label: "Antigravity" },
]

function maskDisplayKey(key: ChannelKeyWorkspaceItem) {
  return key.key_masked_view || key.key || "—"
}

function statusDotMeta(status: string): { label: string; dotCls: string } {
  switch (status) {
    case "active":
      return { label: "启用", dotCls: "bg-success" }
    case "disabled":
    case "inactive":
      return { label: "停用", dotCls: "bg-muted-foreground/45" }
    case "expired":
    case "quota_exhausted":
    case "error":
      return {
        label: status === "expired" ? "已过期" : status === "quota_exhausted" ? "耗尽" : "异常",
        dotCls: "bg-warning",
      }
    default:
      return { label: status || "未知", dotCls: "bg-muted-foreground/45" }
  }
}

function formatQuotaAndExpiry(item: ChannelKeyWorkspaceItem): string {
  const isUnlimited = item.unlimited_quota || item.quota <= 0
  const quotaText = isUnlimited
    ? item.quota_used > 0
      ? `已用 ${decimal(item.quota_used, 2)} / 无限`
      : "无限"
    : `${decimal(item.quota_used, 2)} / ${decimal(item.quota, 2)}`
  const expiryText = item.expires_at
    ? `到期 ${dateTime(item.expires_at)}`
    : item.expired_time > 0
      ? `到期 ${dateTime(new Date(item.expired_time * 1000).toISOString())}`
      : "永不过期"
  return `${quotaText} · ${expiryText}`
}

function buildUpstreamUpdatePayloadFromItem(
  channelType: string,
  item: ChannelKeyWorkspaceItem,
  status: "active" | "disabled",
): Record<string, unknown> {
  if (channelType === "newapi") {
    return {
      name: item.name,
      status,
      group: item.group ?? "",
      remain_quota: item.quota ?? 0,
      unlimited_quota: !!item.unlimited_quota,
      expired_time: item.expired_time ?? -1,
      model_limits_enabled: !!item.model_limits_enabled,
      model_limits: item.model_limits ?? "",
      allow_ips: item.allow_ips ?? "",
      cross_group_retry: !!item.cross_group_retry,
    }
  }
  return {
    name: item.name,
    status,
    group_id: item.group_id ?? undefined,
    quota: item.quota ?? 0,
    expires_at: item.expires_at ?? "",
    ip_whitelist: item.ip_whitelist ?? [],
    ip_blacklist: item.ip_blacklist ?? [],
    rate_limit_5h: item.rate_limit_5h ?? 0,
    rate_limit_1d: item.rate_limit_1d ?? 0,
    rate_limit_7d: item.rate_limit_7d ?? 0,
  }
}

function resolveKeyPlatform(item: ChannelKeyWorkspaceItem, groups: ChannelKeyUpstreamGroupItem[]): string {
  const groupName = item.group_name || item.group || ""
  const matched = groups.find(
    (g) => (item.group_id != null && g.id === item.group_id) || (groupName && g.name === groupName),
  )
  return matched?.inferred_platform || "openai"
}

function splitLines(value: string): string[] {
  return value
    .split(/\r?\n|,/)
    .map((item) => item.trim())
    .filter(Boolean)
}

function optionalInt(value: string): number | undefined {
  const trimmed = value.trim()
  if (!trimmed) return undefined
  const n = Number(trimmed)
  if (!Number.isFinite(n)) throw new Error("请输入有效整数")
  return Math.trunc(n)
}

function optionalFloat(value: string): number | undefined {
  const trimmed = value.trim()
  if (!trimmed) return undefined
  const n = Number(trimmed)
  if (!Number.isFinite(n)) throw new Error("请输入有效数字")
  return n
}

function toDateTimeLocal(iso: string): string {
  const d = new Date(iso)
  if (Number.isNaN(d.getTime())) return ""
  const pad = (n: number) => String(n).padStart(2, "0")
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}T${pad(d.getHours())}:${pad(d.getMinutes())}`
}

function localDateTimeToISO(value: string): string | undefined {
  if (!value.trim()) return undefined
  const d = new Date(value)
  if (Number.isNaN(d.getTime())) throw new Error("过期时间格式无效")
  return d.toISOString()
}

async function copyText(text: string, label = "已复制") {
  const writeClipboard = navigator.clipboard?.writeText?.bind(navigator.clipboard)
  if (writeClipboard) {
    try {
      await writeClipboard(text)
      toast.success(label)
      return
    } catch {
      // Fallback when clipboard permission is unavailable
    }
  }
  const textarea = document.createElement("textarea")
  textarea.value = text
  textarea.setAttribute("readonly", "")
  textarea.style.position = "fixed"
  textarea.style.left = "-9999px"
  textarea.style.top = "0"
  document.body.appendChild(textarea)
  textarea.select()
  textarea.setSelectionRange(0, text.length)
  const copied = document.execCommand("copy")
  document.body.removeChild(textarea)
  if (!copied) throw new Error("复制失败")
  toast.success(label)
}

function defaultForPlatform(ws: ChannelKeyWorkspaceResponse | null, platform: string) {
  const p = platform.trim().toLowerCase()
  const matched = ws?.platform_defaults?.find((item) => item.platform.toLowerCase() === p)
  if (matched) return matched
  const siteBase = (ws?.channel?.site_url ?? "").replace(/\/+$/, "")
  return {
    platform: p || "openai",
    base_url: p === "openai" && siteBase && !siteBase.endsWith("/v1") ? `${siteBase}/v1` : siteBase,
    proxy_id: null,
    concurrency: 10,
    priority: 10,
  }
}

function AccountGroupsPopover({
  channelId,
  account,
  allGroups,
  canWrite,
  writeDisabledReason,
  onUpdated,
}: {
  channelId: number
  account: ChannelKeyLinkedAccount
  allGroups: ChannelKeySub2APIGroupOption[]
  canWrite: boolean
  writeDisabledReason?: string
  onUpdated: () => void
}) {
  const [open, setOpen] = useState(false)
  const [search, setSearch] = useState("")
  const [selectedIDs, setSelectedIDs] = useState<number[]>(() => account.groups.map((g) => g.id))
  const [saving, setSaving] = useState(false)
  const [mixedConflictMsg, setMixedConflictMsg] = useState<string | null>(null)

  useEffect(() => {
    if (open) {
      setSelectedIDs(account.groups.map((g) => g.id))
      setSearch("")
      setMixedConflictMsg(null)
    }
  }, [open, account])

  const filteredGroups = useMemo(() => {
    const plat = account.platform.trim().toLowerCase()
    const kw = search.trim().toLowerCase()
    return allGroups.filter((g) => {
      const gPlat = g.platform.trim().toLowerCase()
      if (plat && gPlat && gPlat !== plat) return false
      if (!kw) return true
      return g.name.toLowerCase().includes(kw) || String(g.id).includes(kw)
    })
  }, [account.platform, allGroups, search])

  function toggleGroup(id: number, checked: boolean) {
    setMixedConflictMsg(null)
    setSelectedIDs((prev) => {
      if (checked) {
        return prev.includes(id) ? prev : [...prev, id]
      }
      return prev.filter((item) => item !== id)
    })
  }

  async function saveGroups(confirmMixed = false) {
    setSaving(true)
    setMixedConflictMsg(null)
    try {
      await apiFetch(`/channels/${channelId}/keys-workspace/accounts/${account.id}/groups`, {
        method: "PUT",
        body: JSON.stringify({
          group_ids: selectedIDs,
          confirm_mixed_channel_risk: confirmMixed,
        }),
      })
      toast.success(`账号 #${account.id} 分组已更新`)
      setOpen(false)
      onUpdated()
    } catch (e) {
      const err = e as Error & { body?: { mixed_channel_conflict?: boolean } }
      if (err.body?.mixed_channel_conflict) {
        setMixedConflictMsg(err.message || "检测到混合渠道风险，请确认后再保存")
      } else {
        toast.error(err.message || "更新分组失败")
      }
    } finally {
      setSaving(false)
    }
  }

  return (
    <Popover open={open} onOpenChange={setOpen}>
      <PopoverTrigger asChild>
        <Button
          type="button"
          size="sm"
          variant="outline"
          className="h-6 gap-1 px-1.5 text-[11px]"
          aria-label="管理分组"
          disabled={!canWrite}
          title={canWrite ? "快速勾选或取消我方 Sub2API 分组" : writeDisabledReason || "当前只读模式"}
        >
          <Layers className="size-3" />
          {account.groups.length > 0 ? "改组" : "绑定分组"}
        </Button>
      </PopoverTrigger>
      <PopoverContent align="start" className="w-80 p-3">
        <div className="space-y-2.5">
          <div className="flex items-center justify-between gap-2">
            <div className="min-w-0">
              <p className="truncate text-xs font-semibold text-foreground">
                #{account.id} {account.name}
              </p>
              <p className="text-[0.72rem] text-muted-foreground">
                平台 {account.platform.toUpperCase()} · 已选 {selectedIDs.length} 个分组
              </p>
            </div>
          </div>
          <div className="relative">
            <Search className="pointer-events-none absolute top-2 left-2.5 size-3.5 text-muted-foreground" />
            <Input
              value={search}
              onChange={(e) => setSearch(e.target.value)}
              placeholder="筛选我方分组..."
              className="h-7 pl-7 text-xs"
            />
          </div>
          <div className="max-h-52 space-y-1 overflow-y-auto pr-1">
            {filteredGroups.length === 0 ? (
              <p className="py-4 text-center text-xs text-muted-foreground">暂无同平台可用分组</p>
            ) : (
              filteredGroups.map((g) => {
                const checked = selectedIDs.includes(g.id)
                return (
                  <label
                    key={g.id}
                    className={cn(
                      "flex cursor-pointer items-center justify-between gap-2 rounded-md border px-2 py-1.5 text-xs transition-colors",
                      checked ? "border-brand/40 bg-brand/8" : "border-transparent hover:bg-muted/60",
                    )}
                  >
                    <span className="flex min-w-0 items-center gap-2">
                      <Checkbox
                        checked={checked}
                        onCheckedChange={(v) => toggleGroup(g.id, v === true)}
                        aria-label={`选择分组 ${g.name}`}
                      />
                      <span className="truncate font-medium text-foreground">{g.name}</span>
                    </span>
                    <span className="shrink-0 font-mono text-[0.7rem] text-muted-foreground tabular-nums">
                      ×{formatRatio(g.rate_multiplier)}
                    </span>
                  </label>
                )
              })
            )}
          </div>
          {selectedIDs.length === 0 ? (
            <p className="rounded bg-warning/10 px-2 py-1 text-[0.72rem] text-warning">
              提示：清空全部分组后，该账号将不再参与任何分组调度。
            </p>
          ) : null}
          {mixedConflictMsg ? (
            <div className="space-y-1.5 rounded-md border border-warning/40 bg-warning/10 p-2 text-xs text-warning">
              <p className="font-medium">{mixedConflictMsg}</p>
              <Button
                type="button"
                size="sm"
                variant="outline"
                className="h-6 border-warning/50 text-xs text-warning hover:bg-warning/15"
                disabled={saving}
                onClick={() => void saveGroups(true)}
              >
                {saving ? "确认中…" : "确认混合渠道风险并保存"}
              </Button>
            </div>
          ) : null}
          <div className="flex items-center justify-end gap-1.5 border-t border-border pt-2">
            <Button type="button" size="sm" variant="ghost" className="h-7 px-2 text-xs" onClick={() => setOpen(false)}>
              取消
            </Button>
            <Button type="button" size="sm" className="h-7 px-3 text-xs" disabled={saving} onClick={() => void saveGroups(false)}>
              {saving ? <Loader2 className="mr-1 size-3 animate-spin" /> : <Check className="mr-1 size-3" />}
              保存
            </Button>
          </div>
        </div>
      </PopoverContent>
    </Popover>
  )
}

export default function ChannelKeysPage() {
  const [searchParams, setSearchParams] = useSearchParams()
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
    return channelList[0].id
  }, [channelList, paramChannelID])

  const [workspace, setWorkspace] = useState<ChannelKeyWorkspaceResponse | null>(null)
  const [loading, setLoading] = useState(false)
  const [syncingRates, setSyncingRates] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const [search, setSearch] = useState("")
  const [syncFilter, setSyncFilter] = useState<SyncFilter>("all")
  const [revealedKeys, setRevealedKeys] = useState<Record<number, string>>({})
  const [revealingID, setRevealingID] = useState<number | null>(null)
  const [selectedKeyIDs, setSelectedKeyIDs] = useState<number[]>([])

  // Dialog states
  const [keyDialogOpen, setKeyDialogOpen] = useState(false)
  const [keyDialogMode, setKeyDialogMode] = useState<"create" | "edit">("create")
  const [editingKey, setEditingKey] = useState<ChannelKeyWorkspaceItem | null>(null)
  const [form, setForm] = useState<KeyFormState>(emptyKeyForm)
  const [formSubmitting, setFormSubmitting] = useState(false)
  const [formError, setFormError] = useState<string | null>(null)
  const [formMixedConflict, setFormMixedConflict] = useState(false)

  // Sync existing key dialog states
  const [syncingKey, setSyncingKey] = useState<ChannelKeyWorkspaceItem | null>(null)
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

  // Safe delete dialog states
  const [deletingKey, setDeletingKey] = useState<ChannelKeyWorkspaceItem | null>(null)
  const [deleteLinkAction, setDeleteLinkAction] = useState<DeleteLinkAction>("disable_and_unbind")
  const [deletingSubmit, setDeletingSubmit] = useState(false)

  // Bulk groups dialog states
  const [bulkGroupsOpen, setBulkGroupsOpen] = useState(false)
  const [bulkGroupAccounts, setBulkGroupAccounts] = useState<ChannelKeyLinkedAccount[]>([])
  const [bulkGroupMode, setBulkGroupMode] = useState<BulkGroupMode>("add")
  const [bulkGroupIDs, setBulkGroupIDs] = useState<number[]>([])
  const [bulkGroupSearch, setBulkGroupSearch] = useState("")
  const [bulkGroupRunning, setBulkGroupRunning] = useState(false)
  const [bulkGroupProgress, setBulkGroupProgress] = useState<BulkRunResult | null>(null)
  const [bulkGroupConflicts, setBulkGroupConflicts] = useState<BulkGroupConflictItem[]>([])

  // Bulk sync to Sub2API dialog states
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

  // Bulk status dialog states
  const [bulkStatusTarget, setBulkStatusTarget] = useState<"active" | "disabled" | null>(null)
  const [bulkStatusItems, setBulkStatusItems] = useState<ChannelKeyWorkspaceItem[]>([])
  const [bulkStatusRunning, setBulkStatusRunning] = useState(false)
  const [bulkStatusProgress, setBulkStatusProgress] = useState<BulkRunResult | null>(null)

  // Bulk delete dialog states
  const [bulkDeleteOpen, setBulkDeleteOpen] = useState(false)
  const [bulkDeleteItems, setBulkDeleteItems] = useState<ChannelKeyWorkspaceItem[]>([])
  const [bulkDeleteAction, setBulkDeleteAction] = useState<DeleteLinkAction>("disable_and_unbind")
  const [bulkDeleteRunning, setBulkDeleteRunning] = useState(false)
  const [bulkDeleteProgress, setBulkDeleteProgress] = useState<BulkRunResult | null>(null)

  const loadWorkspace = useCallback(
    async (channelID: number, syncRates = false) => {
      if (syncRates) setSyncingRates(true)
      else setLoading(true)
      setError(null)
      try {
        const suffix = syncRates ? "?sync_rates=1" : ""
        const res = await apiFetch<ChannelKeyWorkspaceResponse>(`/channels/${channelID}/keys-workspace${suffix}`)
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
        setError(err.message || "加载渠道密钥失败")
      } finally {
        setLoading(false)
        setSyncingRates(false)
      }
    },
    [],
  )

  useEffect(() => {
    setRevealedKeys({})
    setSelectedKeyIDs([])
    if (selectedChannelID != null) {
      void loadWorkspace(selectedChannelID, false)
    } else {
      setWorkspace(null)
    }
  }, [selectedChannelID, loadWorkspace])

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
      if (syncFilter === "synced" && !item.synced_to_sub2api) return false
      if (syncFilter === "unsynced" && item.synced_to_sub2api) return false
      if (syncFilter === "active" && item.status !== "active") return false
      if (syncFilter === "disabled" && item.status !== "disabled") return false
      if (!kw) return true
      const groupName = (item.group_name || item.group || "").toLowerCase()
      const keyMasked = maskDisplayKey(item).toLowerCase()
      const linkedText = item.linked_accounts
        .map((a) => `#${a.id} ${a.name} ${a.groups.map((g) => g.name).join(" ")}`)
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
    () => selectedVisibleItems.filter((item) => !item.synced_to_sub2api),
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

  async function handleCopyKey(item: ChannelKeyWorkspaceItem) {
    try {
      const fullKey = await revealSecret(item)
      await copyText(fullKey, "完整密钥已复制")
    } catch (e) {
      const err = e as Error
      toast.error(err.message || "复制失败")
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
      name: currentForm.name.trim() ? currentForm.name : `ohlao-${group.name}`,
      sub2_name: `${chPrefix}${group.name}`,
      sub2_platform: plat,
      sub2_base_url: def.base_url,
      sub2_concurrency: String(def.concurrency || 10),
      sub2_priority: String(def.priority || 10),
      sub2_group_ids: [],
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
      next.remain_quota = item.quota ? String(item.quota) : "0"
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
                remain_quota: optionalInt(form.remain_quota) ?? 0,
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
              remain_quota: optionalInt(form.remain_quota) ?? 0,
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
        sync_to_sub2api: form.sync_to_sub2api,
      }
      if (form.sync_to_sub2api) {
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
    setSyncSubGroupIDs([])
    setSyncSubConcurrency(String(def.concurrency || 10))
    setSyncSubPriority(String(def.priority || 10))
    setSyncSubRateMult("")
    setSyncSubError(null)
    setSyncSubMixedConflict(false)
  }

  async function submitSyncExisting(confirmMixed = false) {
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
          sub2api_action: deletingKey.linked_accounts.length > 0 ? deleteLinkAction : "none",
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
            sub2api_action: item.linked_accounts.length > 0 ? bulkDeleteAction : "none",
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

  return (
    <div className="space-y-3">
      <div className="flex flex-wrap items-center justify-between gap-3 border-b border-border/70 pb-3">
        <div className="flex flex-wrap items-center gap-2.5">
          <div className="flex items-center gap-2 text-sm font-semibold text-foreground">
            <KeyRound className="size-4 text-brand" />
            <span>渠道密钥管理</span>
          </div>
          {channelList.length > 0 ? (
            <Select value={selectedChannelID != null ? String(selectedChannelID) : ""} onValueChange={handleSelectChannel}>
              <SelectTrigger className="h-8 w-56 bg-background text-xs sm:w-64" aria-label="选择上游渠道">
                <SelectValue placeholder="选择渠道" />
              </SelectTrigger>
              <SelectContent>
                {channelList.map((c) => (
                  <SelectItem key={c.id} value={String(c.id)}>
                    {c.name} · {channelTypeLabel(c.type)}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          ) : null}
          {channel ? (
            <span className="text-xs text-muted-foreground tabular-nums">
              {channelTypeLabel(channel.type)}
              {channel.last_balance != null ? ` · 余额 ${money(channel.last_balance)}` : ""}
              {workspace
                ? ` · ${workspace.summary.total_keys} 密钥（已接入 ${workspace.summary.synced_keys}）· ${workspace.summary.upstream_group_count} 分组`
                : ""}
            </span>
          ) : null}
        </div>

        <div className="flex shrink-0 flex-wrap items-center gap-2">
          <Button
            type="button"
            variant="outline"
            size="sm"
            className="h-8 shrink-0 gap-1.5"
            disabled={!selectedChannelID || syncingRates || loading}
            onClick={() => selectedChannelID && void loadWorkspace(selectedChannelID, true)}
          >
            <RefreshCw className={cn("size-3.5", syncingRates && "animate-spin")} />
            同步上游倍率
          </Button>
          <Button
            type="button"
            variant="outline"
            size="sm"
            className="h-8 shrink-0 gap-1.5"
            disabled={!selectedChannelID || loading || syncingRates}
            onClick={() => selectedChannelID && void loadWorkspace(selectedChannelID, false)}
          >
            <RefreshCw className={cn("size-3.5", loading && "animate-spin")} />
            刷新
          </Button>
          <Button
            type="button"
            size="sm"
            className="h-8 shrink-0 gap-1.5"
            disabled={!selectedChannelID || !workspace}
            onClick={openCreateDialog}
          >
            <Plus className="size-3.5" />
            新增密钥
          </Button>
        </div>
      </div>

      {workspace && !workspace.sub2api_connected ? (
        <div className="flex items-center gap-2 rounded-[var(--ui-radius)] border border-warning/40 bg-warning/10 px-3 py-2 text-xs text-warning">
          <AlertTriangle className="size-4 shrink-0" />
          <span>当前未连接 Sub2API 数据库，仅展示上游密钥与倍率；配置主站数据库连接后即可自动关联我方账号与分组。</span>
        </div>
      ) : workspace && !workspace.can_write && workspace.write_disabled_reason ? (
        <div className="flex items-center gap-2 rounded-[var(--ui-radius)] border border-warning/40 bg-warning/10 px-3 py-2 text-xs text-warning">
          <AlertTriangle className="size-4 shrink-0" />
          <span>只读提示：{workspace.write_disabled_reason}</span>
        </div>
      ) : null}

      <Card className="overflow-hidden rounded-[var(--ui-panel-radius)] border-border/70 py-0 shadow-none">
        <div className="flex flex-wrap items-center justify-between gap-2 border-b border-border/70 px-4 py-2.5">
          <div className="flex flex-wrap items-center gap-2.5">
            <div className="relative w-64 sm:w-72">
              <Search className="pointer-events-none absolute top-2.5 left-2.5 size-3.5 text-muted-foreground" />
              <Input
                value={search}
                onChange={(e) => setSearch(e.target.value)}
                placeholder="搜索密钥、分组或我方账号…"
                className="h-8 bg-background pl-8 text-xs"
              />
            </div>
            {workspace ? (
              <span className="text-xs text-muted-foreground tabular-nums">共 {filteredItems.length} 条</span>
            ) : null}
          </div>
          <div className="flex flex-wrap items-center gap-1 rounded-[var(--ui-radius)] border border-border/70 bg-muted/25 p-0.5">
            {(
              [
                { key: "all", label: "全部" },
                { key: "synced", label: "已接入" },
                { key: "unsynced", label: "未接入" },
                { key: "active", label: "启用" },
                { key: "disabled", label: "停用" },
              ] as const
            ).map((item) => (
              <Button
                key={item.key}
                type="button"
                size="sm"
                variant={syncFilter === item.key ? "default" : "ghost"}
                className="h-7 rounded-[calc(var(--ui-radius)-2px)] px-2.5 text-xs"
                onClick={() => setSyncFilter(item.key)}
              >
                {item.label}
              </Button>
            ))}
          </div>
        </div>

        {selectedVisibleItems.length > 0 ? (
          <div className="flex flex-wrap items-center justify-between gap-2 border-b border-border/70 bg-muted/20 px-4 py-2">
            <div className="flex flex-wrap items-center gap-2 text-xs">
              <span className="font-medium text-foreground tabular-nums">已选 {selectedVisibleItems.length} 项</span>
              <span className="text-muted-foreground tabular-nums">
                已接入 {selectedVisibleItems.length - selectedUnsyncedItems.length} · 未接入 {selectedUnsyncedItems.length}
              </span>
              <Button
                type="button"
                size="sm"
                variant="ghost"
                className="h-6 gap-1 px-1.5 text-xs text-muted-foreground hover:text-foreground"
                onClick={() => setSelectedKeyIDs([])}
              >
                <X className="size-3" />
                清空
              </Button>
            </div>
            <div className="flex flex-wrap items-center gap-1.5">
              <Button
                type="button"
                size="sm"
                variant="outline"
                className="h-7 gap-1 px-2.5 text-xs"
                disabled={selectedLinkedAccounts.length === 0 || !workspace?.can_write}
                title={
                  !workspace?.can_write
                    ? workspace?.write_disabled_reason || "只读保护"
                    : selectedLinkedAccounts.length === 0
                      ? "请先勾选已接入 Sub2API 的密钥"
                      : "批量追加、移出或替换我方分组"
                }
                onClick={openBulkGroupsDialog}
              >
                <Layers className="size-3" />
                批量改分组
              </Button>
              <Button
                type="button"
                size="sm"
                variant="outline"
                className="h-7 gap-1 border-brand/40 px-2.5 text-xs text-brand hover:bg-brand/10 hover:text-brand"
                disabled={selectedUnsyncedItems.length === 0 || !workspace?.can_write}
                title={
                  !workspace?.can_write
                    ? workspace?.write_disabled_reason || "只读保护"
                    : selectedUnsyncedItems.length === 0
                      ? "所选密钥均已接入 Sub2API"
                      : "批量发送到我方 Sub2API"
                }
                onClick={openBulkSyncDialog}
              >
                <Send className="size-3" />
                批量发 Sub2API ({selectedUnsyncedItems.length})
              </Button>
              <Button
                type="button"
                size="sm"
                variant="outline"
                className="h-7 gap-1 px-2.5 text-xs"
                disabled={selectedDisabledItems.length === 0}
                onClick={() => openBulkStatusDialog("active")}
              >
                <Power className="size-3" />
                批量启用
              </Button>
              <Button
                type="button"
                size="sm"
                variant="outline"
                className="h-7 gap-1 px-2.5 text-xs"
                disabled={selectedActiveItems.length === 0}
                onClick={() => openBulkStatusDialog("disabled")}
              >
                <PowerOff className="size-3" />
                批量停用
              </Button>
              <Button
                type="button"
                size="sm"
                variant="outline"
                className="h-7 gap-1 border-danger/35 px-2.5 text-xs text-danger hover:bg-danger/10 hover:text-danger"
                onClick={openBulkDeleteDialog}
              >
                <Trash2 className="size-3" />
                批量删除
              </Button>
            </div>
          </div>
        ) : null}

        <CardContent className="p-0">
          {error ? (
            <div className="m-4 rounded-[var(--ui-radius)] border border-danger/30 bg-danger/10 px-3 py-2 text-xs text-danger">
              {error}
            </div>
          ) : null}

          {channelsQuery.loading || (loading && !workspace) ? (
            <div className="px-4 py-12 text-center text-xs text-muted-foreground">正在加载渠道密钥与 Sub2API 关联状态…</div>
          ) : !channel ? (
            <div className="px-4 py-12 text-center text-xs text-muted-foreground">暂无可用上游渠道，请先在渠道列表中添加渠道。</div>
          ) : filteredItems.length === 0 ? (
            <div className="px-4 py-12 text-center text-xs text-muted-foreground">当前筛选条件下暂无上游密钥</div>
          ) : (
            <div className="overflow-x-auto">
              <Table className="min-w-[990px]">
                <TableHeader className="bg-muted/35">
                  <TableRow>
                    <TableHead className="w-10">
                      <Checkbox
                        checked={allVisibleSelected ? true : someVisibleSelected ? "indeterminate" : false}
                        onCheckedChange={toggleSelectAllVisible}
                        aria-label="全选当前列表密钥"
                      />
                    </TableHead>
                    <TableHead className="min-w-[150px]">密钥名称</TableHead>
                    <TableHead className="w-[180px]">密钥</TableHead>
                    <TableHead className="min-w-[160px] max-w-[240px]">上游分组</TableHead>
                    <TableHead className="w-[88px] text-right">上游倍率</TableHead>
                    <TableHead className="min-w-[170px] max-w-[220px]">我方 Sub2API 账号</TableHead>
                    <TableHead className="min-w-[200px]">我方分组</TableHead>
                    <TableHead className="w-[110px] text-right">操作</TableHead>
                  </TableRow>
                </TableHeader>
                <TableBody>
                  {filteredItems.map((item) => {
                    const dotMeta = statusDotMeta(item.status)
                    const upGroupName = item.group_name || item.group || (item.group_id != null ? `#${item.group_id}` : "—")
                    const revealed = revealedKeys[item.id]
                    const isRevealing = revealingID === item.id
                    const isSelected = selectedIDSet.has(item.id)
                    return (
                      <TableRow key={item.id} data-state={isSelected ? "selected" : undefined}>
                        <TableCell className="align-middle">
                          <Checkbox
                            checked={isSelected}
                            onCheckedChange={(v) => toggleSelectKey(item.id, v === true)}
                            aria-label={`选择密钥 ${item.name}`}
                          />
                        </TableCell>
                        <TableCell className="align-middle">
                          <div className="min-w-0 space-y-0.5">
                            <div className="flex items-center gap-1.5">
                              <span className={cn("size-1.5 shrink-0 rounded-full", dotMeta.dotCls)} title={dotMeta.label} />
                              <span className="truncate text-xs font-medium text-foreground" title={`${item.name}（${dotMeta.label}）`}>
                                {item.name}
                              </span>
                            </div>
                            <p className="truncate text-[11px] text-muted-foreground tabular-nums">
                              {formatQuotaAndExpiry(item)}
                            </p>
                          </div>
                        </TableCell>

                        <TableCell className="align-middle">
                          <div className="flex items-center gap-1">
                            <span className="font-mono text-xs text-foreground/90 select-all">
                              {revealed || maskDisplayKey(item)}
                            </span>
                            <Button
                              type="button"
                              size="icon"
                              variant="ghost"
                              className="size-6 shrink-0 text-muted-foreground hover:text-foreground"
                              title={revealed ? "隐藏完整密钥" : "查看完整密钥"}
                              disabled={isRevealing}
                              onClick={() => void handleToggleReveal(item)}
                            >
                              {isRevealing ? <Loader2 className="size-3 animate-spin" /> : revealed ? <EyeOff className="size-3" /> : <Eye className="size-3" />}
                            </Button>
                          </div>
                        </TableCell>

                        <TableCell className="max-w-[240px] align-middle">
                          <div className="min-w-0 space-y-0.5">
                            <p className="truncate text-xs font-medium text-foreground" title={upGroupName}>
                              {upGroupName}
                            </p>
                            {item.group_description ? (
                              <p className="truncate text-[11px] text-muted-foreground" title={item.group_description}>
                                {item.group_description}
                              </p>
                            ) : null}
                          </div>
                        </TableCell>

                        <TableCell className="text-right align-middle">
                          {item.group_ratio > 0 ? (
                            <span className="font-mono text-xs font-semibold text-brand tabular-nums">
                              {formatRatio(item.group_ratio)}×
                            </span>
                          ) : (
                            <span className="text-xs text-muted-foreground">—</span>
                          )}
                        </TableCell>

                        <TableCell className="max-w-[220px] align-middle">
                          {item.linked_accounts.length === 0 ? (
                            <span className="text-xs text-muted-foreground">未接入</span>
                          ) : (
                            <div className="space-y-1">
                              {item.linked_accounts.map((acc) => {
                                const accDot = statusDotMeta(acc.status)
                                return (
                                  <div
                                    key={acc.id}
                                    className="min-w-0"
                                    title={`#${acc.id} ${acc.name} · ${acc.platform} · ${accDot.label}${acc.match_source ? `（${acc.match_source}）` : ""}`}
                                  >
                                    <div className="flex items-center gap-1.5">
                                      <span className={cn("size-1.5 shrink-0 rounded-full", accDot.dotCls)} />
                                      <span className="shrink-0 font-mono text-xs font-medium text-foreground tabular-nums">
                                        #{acc.id}
                                      </span>
                                      <span className="truncate text-xs text-foreground">{acc.name}</span>
                                    </div>
                                    <p className="pl-3 text-[11px] text-muted-foreground">{acc.platform}</p>
                                  </div>
                                )
                              })}
                            </div>
                          )}
                        </TableCell>

                        <TableCell className="align-middle whitespace-normal">
                          {item.linked_accounts.length === 0 ? (
                            <span className="text-xs text-muted-foreground">—</span>
                          ) : (
                            <div className="space-y-1">
                              {item.linked_accounts.map((acc) => (
                                <div key={acc.id} className="flex flex-wrap items-center gap-1">
                                  {acc.groups.map((g) => (
                                    <span
                                      key={g.id}
                                      className="inline-flex items-center gap-1 rounded bg-muted/60 px-1.5 py-0.5 text-[11px] text-foreground"
                                    >
                                      <span>{g.name}</span>
                                      <span className="font-mono text-muted-foreground tabular-nums">
                                        ×{formatRatio(g.rate_multiplier)}
                                      </span>
                                    </span>
                                  ))}
                                  <AccountGroupsPopover
                                    channelId={selectedChannelID!}
                                    account={acc}
                                    allGroups={sub2Groups}
                                    canWrite={Boolean(workspace?.can_write)}
                                    writeDisabledReason={workspace?.write_disabled_reason}
                                    onUpdated={() => selectedChannelID && void loadWorkspace(selectedChannelID, false)}
                                  />
                                </div>
                              ))}
                            </div>
                          )}
                        </TableCell>

                        <TableCell className="text-right align-middle">
                          <div className="inline-flex items-center justify-end gap-0.5">
                            {!item.synced_to_sub2api ? (
                              <Button
                                type="button"
                                size="sm"
                                variant="ghost"
                                className="h-7 gap-1 px-2 text-xs text-brand hover:bg-brand/10 hover:text-brand"
                                disabled={!workspace?.can_write}
                                title={workspace?.can_write ? "发送此密钥到我方 Sub2API" : workspace?.write_disabled_reason || "只读保护"}
                                onClick={() => openSyncExistingDialog(item)}
                              >
                                <Send className="size-3" />
                                发送
                              </Button>
                            ) : null}
                            <Button
                              type="button"
                              size="icon"
                              variant="ghost"
                              className="size-7 text-muted-foreground hover:text-foreground"
                              title="复制完整密钥"
                              onClick={() => void handleCopyKey(item)}
                            >
                              <Copy className="size-3.5" />
                            </Button>
                            <Button
                              type="button"
                              size="icon"
                              variant="ghost"
                              className="size-7 text-muted-foreground hover:text-foreground"
                              title="编辑上游密钥"
                              onClick={() => openEditDialog(item)}
                            >
                              <Pencil className="size-3.5" />
                            </Button>
                            <Button
                              type="button"
                              size="icon"
                              variant="ghost"
                              className="size-7 text-muted-foreground hover:bg-danger/10 hover:text-danger"
                              title="删除密钥"
                              onClick={() => openDeleteDialog(item)}
                            >
                              <Trash2 className="size-3.5" />
                            </Button>
                          </div>
                        </TableCell>
                      </TableRow>
                    )
                  })}
                </TableBody>
              </Table>
            </div>
          )}
        </CardContent>
      </Card>

      {/* 新建 / 编辑上游密钥弹窗 */}
      <Dialog open={keyDialogOpen} onOpenChange={setKeyDialogOpen}>
        <DialogContent className="max-h-[90vh] overflow-y-auto sm:max-w-2xl">
          <DialogHeader>
            <DialogTitle>{keyDialogMode === "create" ? "新增上游密钥（可联动发送 Sub2API）" : "编辑上游密钥"}</DialogTitle>
            <DialogDescription>
              {channel ? `${channel.name} · ${channelTypeLabel(channel.type)}` : ""}
            </DialogDescription>
          </DialogHeader>
          <form className="space-y-4" onSubmit={(e) => void submitKeyDialog(e)}>
            <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
              <div className="space-y-1.5">
                <Label htmlFor="ck-name">密钥名称</Label>
                <Input
                  id="ck-name"
                  value={form.name}
                  onChange={(e) => setForm((prev) => ({ ...prev, name: e.target.value }))}
                  placeholder="例如 ohlao-vip"
                />
              </div>
              {channel?.type === "newapi" ? (
                <div className="space-y-1.5">
                  <Label htmlFor="ck-up-group">上游分组</Label>
                  <Select
                    value={form.group || "__default"}
                    onValueChange={(val) => {
                      const nextGroup = val === "__default" ? "" : val
                      const found = upstreamGroups.find((g) => g.name === nextGroup)
                      setForm((prev) =>
                        applyUpstreamGroupToCreateForm(found, {
                          ...prev,
                          group: nextGroup,
                        }),
                      )
                    }}
                  >
                    <SelectTrigger id="ck-up-group">
                      <SelectValue placeholder="选择上游分组" />
                    </SelectTrigger>
                    <SelectContent>
                      {upstreamGroups.map((g) => (
                        <SelectItem key={g.name} value={g.name}>
                          {g.name}（倍率 {formatRatio(g.ratio)}）
                        </SelectItem>
                      ))}
                    </SelectContent>
                  </Select>
                </div>
              ) : (
                <div className="space-y-1.5">
                  <Label htmlFor="ck-up-gid">上游分组</Label>
                  <Select
                    value={form.group_id || "__none"}
                    onValueChange={(val) => {
                      const nextID = val === "__none" ? "" : val
                      const found = upstreamGroups.find((g) => g.id != null && String(g.id) === nextID)
                      setForm((prev) =>
                        applyUpstreamGroupToCreateForm(found, {
                          ...prev,
                          group_id: nextID,
                        }),
                      )
                    }}
                  >
                    <SelectTrigger id="ck-up-gid">
                      <SelectValue placeholder="选择上游分组" />
                    </SelectTrigger>
                    <SelectContent>
                      {upstreamGroups
                        .filter((g) => g.id != null)
                        .map((g) => (
                          <SelectItem key={String(g.id)} value={String(g.id)}>
                            {g.name}（倍率 {formatRatio(g.ratio)}）
                          </SelectItem>
                        ))}
                    </SelectContent>
                  </Select>
                </div>
              )}
            </div>

            {selectedUpstreamGroupInfo ? (
              <div className="rounded-md border border-border bg-muted/30 px-3 py-2 text-xs">
                <span className="font-medium text-foreground">当前上游分组：{selectedUpstreamGroupInfo.name}</span>
                <span className="ml-2 font-mono text-brand">上游倍率 {formatRatio(selectedUpstreamGroupInfo.ratio)}</span>
                {selectedUpstreamGroupInfo.description ? (
                  <p className="mt-0.5 text-muted-foreground">{selectedUpstreamGroupInfo.description}</p>
                ) : null}
              </div>
            ) : null}

            {keyDialogMode === "edit" ? (
              <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
                <div className="space-y-1.5">
                  <Label htmlFor="ck-status">上游密钥状态</Label>
                  <Select value={form.status} onValueChange={(v) => setForm((prev) => ({ ...prev, status: v as "active" | "disabled" }))}>
                    <SelectTrigger id="ck-status">
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      <SelectItem value="active">启用</SelectItem>
                      <SelectItem value="disabled">停用</SelectItem>
                    </SelectContent>
                  </Select>
                </div>
              </div>
            ) : (
              <div className="space-y-1.5">
                <Label htmlFor="ck-custom-key">自定义密钥（可选，留空由上游自动生成）</Label>
                <Input
                  id="ck-custom-key"
                  value={form.custom_key}
                  onChange={(e) => setForm((prev) => ({ ...prev, custom_key: e.target.value }))}
                  placeholder="留空自动生成 sk-..."
                />
              </div>
            )}

            {channel?.type === "newapi" ? (
              <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
                <div className="flex items-center justify-between rounded-md border border-border px-3 py-2">
                  <Label htmlFor="ck-unlim" className="text-xs">无限额度</Label>
                  <Switch
                    id="ck-unlim"
                    checked={form.unlimited_quota}
                    onCheckedChange={(v) => setForm((prev) => ({ ...prev, unlimited_quota: v }))}
                  />
                </div>
                {!form.unlimited_quota ? (
                  <div className="space-y-1.5">
                    <Label htmlFor="ck-quota">剩余额度</Label>
                    <Input
                      id="ck-quota"
                      value={form.remain_quota}
                      onChange={(e) => setForm((prev) => ({ ...prev, remain_quota: e.target.value }))}
                      placeholder="500000"
                    />
                  </div>
                ) : null}
              </div>
            ) : null}

            {keyDialogMode === "create" ? (
              <div className="space-y-3 rounded-lg border border-border bg-muted/15 p-3">
                <div className="flex items-center justify-between gap-2">
                  <div>
                    <p className="text-xs font-semibold text-foreground">同时发送到我方 Sub2API 账号池</p>
                    <p className="text-[0.72rem] text-muted-foreground">
                      自动读取新建密钥明文并写入我方 Sub2API Admin API，失败时保留上游密钥支持行内重试
                    </p>
                  </div>
                  <Switch
                    checked={form.sync_to_sub2api}
                    disabled={!workspace?.can_write}
                    onCheckedChange={(v) => setForm((prev) => ({ ...prev, sync_to_sub2api: v }))}
                    aria-label="同时发送到我方 Sub2API 账号池"
                  />
                </div>

                {form.sync_to_sub2api ? (
                  <div className="space-y-3 border-t border-border pt-3">
                    <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
                      <div className="space-y-1">
                        <Label htmlFor="ck-sub2-name">Sub2API 账号名称</Label>
                        <Input
                          id="ck-sub2-name"
                          value={form.sub2_name}
                          onChange={(e) => setForm((prev) => ({ ...prev, sub2_name: e.target.value }))}
                          placeholder="默认：渠道名 · 上游分组"
                        />
                      </div>
                      <div className="space-y-1">
                        <Label htmlFor="ck-sub2-platform">目标平台</Label>
                        <Select
                          value={form.sub2_platform}
                          onValueChange={(plat) => {
                            const def = defaultForPlatform(workspace, plat)
                            setForm((prev) => ({
                              ...prev,
                              sub2_platform: plat,
                              sub2_base_url: def.base_url,
                              sub2_group_ids: [],
                              sub2_concurrency: String(def.concurrency || 10),
                              sub2_priority: String(def.priority || 10),
                            }))
                          }}
                        >
                          <SelectTrigger id="ck-sub2-platform">
                            <SelectValue />
                          </SelectTrigger>
                          <SelectContent>
                            {PLATFORM_OPTIONS.map((p) => (
                              <SelectItem key={p.value} value={p.value}>
                                {p.label}
                              </SelectItem>
                            ))}
                          </SelectContent>
                        </Select>
                      </div>
                    </div>
                    <div className="space-y-1">
                      <Label htmlFor="ck-sub2-url">上游 Base URL</Label>
                      <Input
                        id="ck-sub2-url"
                        value={form.sub2_base_url}
                        onChange={(e) => setForm((prev) => ({ ...prev, sub2_base_url: e.target.value }))}
                        placeholder="https://example.com/v1"
                      />
                    </div>
                    <div className="grid grid-cols-3 gap-2">
                      <div className="space-y-1">
                        <Label htmlFor="ck-sub2-conc">并发</Label>
                        <Input
                          id="ck-sub2-conc"
                          value={form.sub2_concurrency}
                          onChange={(e) => setForm((prev) => ({ ...prev, sub2_concurrency: e.target.value }))}
                        />
                      </div>
                      <div className="space-y-1">
                        <Label htmlFor="ck-sub2-prio">优先级</Label>
                        <Input
                          id="ck-sub2-prio"
                          value={form.sub2_priority}
                          onChange={(e) => setForm((prev) => ({ ...prev, sub2_priority: e.target.value }))}
                        />
                      </div>
                      <div className="space-y-1">
                        <Label htmlFor="ck-sub2-rate">计费倍率（可选）</Label>
                        <Input
                          id="ck-sub2-rate"
                          value={form.sub2_rate_multiplier}
                          onChange={(e) => setForm((prev) => ({ ...prev, sub2_rate_multiplier: e.target.value }))}
                          placeholder="留空默认"
                        />
                      </div>
                    </div>
                    <div className="space-y-1.5">
                      <Label>挂载我方 Sub2API 分组（{form.sub2_platform}）</Label>
                      <div className="grid max-h-36 grid-cols-2 gap-1.5 overflow-y-auto rounded-md border border-border bg-background p-2">
                        {sub2GroupsForCreate.length === 0 ? (
                          <span className="col-span-2 py-2 text-center text-xs text-muted-foreground">该平台暂无可选分组</span>
                        ) : (
                          sub2GroupsForCreate.map((g) => {
                            const checked = form.sub2_group_ids.includes(g.id)
                            return (
                              <label key={g.id} className="flex cursor-pointer items-center gap-2 rounded px-1.5 py-1 text-xs hover:bg-muted/50">
                                <Checkbox
                                  checked={checked}
                                  onCheckedChange={(v) =>
                                    setForm((prev) => ({
                                      ...prev,
                                      sub2_group_ids: v
                                        ? [...prev.sub2_group_ids, g.id]
                                        : prev.sub2_group_ids.filter((id) => id !== g.id),
                                    }))
                                  }
                                />
                                <span className="truncate">{g.name}</span>
                              </label>
                            )
                          })
                        )}
                      </div>
                    </div>
                    <div className="space-y-1">
                      <Label htmlFor="ck-sub2-notes">备注（可选）</Label>
                      <Textarea
                        id="ck-sub2-notes"
                        rows={2}
                        value={form.sub2_notes}
                        onChange={(e) => setForm((prev) => ({ ...prev, sub2_notes: e.target.value }))}
                        placeholder="留空将自动写入 ops_channel_id 与 upstream_key_id 溯源标记"
                      />
                    </div>
                  </div>
                ) : null}
              </div>
            ) : null}

            {formError ? (
              <div className="space-y-2 rounded-md border border-danger/40 bg-danger/10 p-2.5 text-xs text-danger">
                <p>{formError}</p>
                {formMixedConflict ? (
                  <Button
                    type="button"
                    size="sm"
                    variant="outline"
                    onClick={(e) => void submitKeyDialog(e, true)}
                    disabled={formSubmitting}
                  >
                    确认混合渠道风险并强制同步
                  </Button>
                ) : null}
              </div>
            ) : null}

            <DialogFooter>
              <Button type="button" variant="outline" onClick={() => setKeyDialogOpen(false)}>
                取消
              </Button>
              <Button type="submit" disabled={formSubmitting}>
                {formSubmitting ? <Loader2 className="mr-1.5 size-3.5 animate-spin" /> : null}
                {keyDialogMode === "create"
                  ? form.sync_to_sub2api
                    ? "新建并发送到 Sub2API"
                    : "仅新建上游密钥"
                  : "保存修改"}
              </Button>
            </DialogFooter>
          </form>
        </DialogContent>
      </Dialog>

      {/* 已有上游密钥发送到 Sub2API 弹窗 */}
      <Dialog open={syncingKey != null} onOpenChange={(open) => !open && setSyncingKey(null)}>
        <DialogContent className="sm:max-w-lg">
          <DialogHeader>
            <DialogTitle>发送密钥到我方 Sub2API</DialogTitle>
            <DialogDescription>
              将上游密钥 {syncingKey?.name}（{syncingKey ? maskDisplayKey(syncingKey) : ""}）创建为我方 Sub2API 账号
            </DialogDescription>
          </DialogHeader>
          <div className="space-y-3">
            <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
              <div className="space-y-1">
                <Label htmlFor="sync-acc-name">Sub2API 账号名称</Label>
                <Input id="sync-acc-name" value={syncSubName} onChange={(e) => setSyncSubName(e.target.value)} />
              </div>
              <div className="space-y-1">
                <Label htmlFor="sync-acc-plat">目标平台</Label>
                <Select
                  value={syncSubPlatform}
                  onValueChange={(plat) => {
                    const def = defaultForPlatform(workspace, plat)
                    setSyncSubPlatform(plat)
                    setSyncSubBaseURL(def.base_url)
                    setSyncSubConcurrency(String(def.concurrency || 10))
                    setSyncSubPriority(String(def.priority || 10))
                    setSyncSubGroupIDs([])
                  }}
                >
                  <SelectTrigger id="sync-acc-plat">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    {PLATFORM_OPTIONS.map((p) => (
                      <SelectItem key={p.value} value={p.value}>
                        {p.label}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
              </div>
            </div>
            <div className="space-y-1">
              <Label htmlFor="sync-acc-url">上游 Base URL</Label>
              <Input id="sync-acc-url" value={syncSubBaseURL} onChange={(e) => setSyncSubBaseURL(e.target.value)} />
            </div>
            <div className="grid grid-cols-3 gap-2">
              <div className="space-y-1">
                <Label htmlFor="sync-acc-conc">并发</Label>
                <Input id="sync-acc-conc" value={syncSubConcurrency} onChange={(e) => setSyncSubConcurrency(e.target.value)} />
              </div>
              <div className="space-y-1">
                <Label htmlFor="sync-acc-prio">优先级</Label>
                <Input id="sync-acc-prio" value={syncSubPriority} onChange={(e) => setSyncSubPriority(e.target.value)} />
              </div>
              <div className="space-y-1">
                <Label htmlFor="sync-acc-rate">计费倍率</Label>
                <Input id="sync-acc-rate" value={syncSubRateMult} onChange={(e) => setSyncSubRateMult(e.target.value)} placeholder="留空默认" />
              </div>
            </div>
            <div className="space-y-1.5">
              <Label>挂载我方分组</Label>
              <div className="grid max-h-36 grid-cols-2 gap-1.5 overflow-y-auto rounded-md border border-border p-2">
                {sub2GroupsForSync.length === 0 ? (
                  <span className="col-span-2 py-2 text-center text-xs text-muted-foreground">该平台暂无可选分组</span>
                ) : (
                  sub2GroupsForSync.map((g) => (
                    <label key={g.id} className="flex cursor-pointer items-center gap-2 rounded px-1.5 py-1 text-xs hover:bg-muted/50">
                      <Checkbox
                        checked={syncSubGroupIDs.includes(g.id)}
                        onCheckedChange={(v) =>
                          setSyncSubGroupIDs((prev) => (v ? [...prev, g.id] : prev.filter((id) => id !== g.id)))
                        }
                      />
                      <span className="truncate">{g.name}</span>
                    </label>
                  ))
                )}
              </div>
            </div>
            {syncSubError ? (
              <div className="space-y-2 rounded-md border border-danger/40 bg-danger/10 p-2.5 text-xs text-danger">
                <p>{syncSubError}</p>
                {syncSubMixedConflict ? (
                  <Button type="button" size="sm" variant="outline" disabled={syncSubSubmitting} onClick={() => void submitSyncExisting(true)}>
                    确认混合渠道风险并同步
                  </Button>
                ) : null}
              </div>
            ) : null}
          </div>
          <DialogFooter>
            <Button type="button" variant="outline" onClick={() => setSyncingKey(null)}>
              取消
            </Button>
            <Button type="button" disabled={syncSubSubmitting} onClick={() => void submitSyncExisting(false)}>
              {syncSubSubmitting ? <Loader2 className="mr-1.5 size-3.5 animate-spin" /> : <Send className="mr-1.5 size-3.5" />}
              发送到 Sub2API
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>

      {/* 安全联动删除确认弹窗 */}
      <Dialog open={deletingKey != null} onOpenChange={(open) => !open && setDeletingKey(null)}>
        <DialogContent className="sm:max-w-md">
          <DialogHeader>
            <DialogTitle>确认删除上游密钥</DialogTitle>
            <DialogDescription>
              即将删除上游密钥 {deletingKey?.name}（#{deletingKey?.id}）
            </DialogDescription>
          </DialogHeader>
          {deletingKey && deletingKey.linked_accounts.length > 0 ? (
            <div className="space-y-3 text-xs">
              <div className="rounded-md border border-warning/40 bg-warning/10 p-2.5 text-warning">
                检测到此密钥已绑定 {deletingKey.linked_accounts.length} 个我方 Sub2API 账号（
                {deletingKey.linked_accounts.map((a) => `#${a.id} ${a.name}`).join("、")}），直接删上游密钥会导致线上流量报错 401。
              </div>
              <RadioGroup
                value={deleteLinkAction}
                onValueChange={(v) => setDeleteLinkAction(v as DeleteLinkAction)}
                className="space-y-2"
              >
                <label className="flex cursor-pointer items-start gap-2 rounded-md border border-border p-2.5">
                  <RadioGroupItem value="disable_and_unbind" id="del-act-disable" className="mt-0.5" />
                  <div>
                    <p className="font-medium text-foreground">停用我方账号并移出分组 + 删除上游密钥（推荐）</p>
                    <p className="text-muted-foreground">零 401 报错且保留历史账单与日志</p>
                  </div>
                </label>
                <label className="flex cursor-pointer items-start gap-2 rounded-md border border-border p-2.5">
                  <RadioGroupItem value="delete_account" id="del-act-delete" className="mt-0.5" />
                  <div>
                    <p className="font-medium text-foreground">同时删除我方 Sub2API 账号 + 删除上游密钥</p>
                    <p className="text-muted-foreground">彻底清理两端账号与密钥记录</p>
                  </div>
                </label>
                <label className="flex cursor-pointer items-start gap-2 rounded-md border border-border p-2.5">
                  <RadioGroupItem value="none" id="del-act-none" className="mt-0.5" />
                  <div>
                    <p className="font-medium text-foreground">仅删除上游密钥</p>
                    <p className="text-muted-foreground">保持我方 Sub2API 账号不动</p>
                  </div>
                </label>
              </RadioGroup>
            </div>
          ) : (
            <p className="text-xs text-muted-foreground">该密钥未关联我方 Sub2API 账号，删除后不可恢复。</p>
          )}
          <DialogFooter>
            <Button type="button" variant="outline" onClick={() => setDeletingKey(null)}>
              取消
            </Button>
            <Button type="button" variant="destructive" disabled={deletingSubmit} onClick={() => void confirmSafeDelete()}>
              {deletingSubmit ? <Loader2 className="mr-1.5 size-3.5 animate-spin" /> : null}
              确认删除
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>

      {/* 批量修改我方 Sub2API 分组弹窗 */}
      <Dialog open={bulkGroupsOpen} onOpenChange={(open) => !bulkGroupRunning && setBulkGroupsOpen(open)}>
        <DialogContent className="max-h-[90vh] overflow-y-auto sm:max-w-lg">
          <DialogHeader>
            <DialogTitle>批量修改我方 Sub2API 分组</DialogTitle>
            <DialogDescription>
              将对 {bulkGroupAccounts.length} 个关联 Sub2API 账号执行分组变更
              {bulkGroupPlatforms.size > 1 ? "（检测到多平台混选，保存时各账号仅应用同平台分组）" : ""}
            </DialogDescription>
          </DialogHeader>
          <div className="space-y-3 text-xs">
            <RadioGroup
              value={bulkGroupMode}
              onValueChange={(v) => setBulkGroupMode(v as BulkGroupMode)}
              className="grid grid-cols-3 gap-2"
            >
              <label className="flex cursor-pointer items-center gap-2 rounded-md border border-border px-2.5 py-2">
                <RadioGroupItem value="add" id="bg-mode-add" />
                <span className="font-medium">追加绑定</span>
              </label>
              <label className="flex cursor-pointer items-center gap-2 rounded-md border border-border px-2.5 py-2">
                <RadioGroupItem value="remove" id="bg-mode-remove" />
                <span className="font-medium">移出分组</span>
              </label>
              <label className="flex cursor-pointer items-center gap-2 rounded-md border border-border px-2.5 py-2">
                <RadioGroupItem value="replace" id="bg-mode-replace" />
                <span className="font-medium">覆盖替换</span>
              </label>
            </RadioGroup>

            {bulkGroupMode === "replace" && bulkGroupIDs.length === 0 ? (
              <div className="rounded-md border border-warning/40 bg-warning/10 px-2.5 py-1.5 text-warning">
                注意：覆盖替换模式下未勾选任何分组时，将清空所选账号的全部已绑分组。
              </div>
            ) : null}

            <div className="relative">
              <Search className="pointer-events-none absolute top-2 left-2.5 size-3.5 text-muted-foreground" />
              <Input
                value={bulkGroupSearch}
                onChange={(e) => setBulkGroupSearch(e.target.value)}
                placeholder="筛选我方分组..."
                className="h-8 pl-8 text-xs"
              />
            </div>

            <div className="max-h-56 space-y-1 overflow-y-auto rounded-md border border-border p-2">
              {bulkGroupCandidates.length === 0 ? (
                <p className="py-4 text-center text-muted-foreground">暂无同平台可用分组</p>
              ) : (
                bulkGroupCandidates.map((g) => {
                  const checked = bulkGroupIDs.includes(g.id)
                  return (
                    <label
                      key={g.id}
                      className={cn(
                        "flex cursor-pointer items-center justify-between gap-2 rounded px-2 py-1.5 transition-colors",
                        checked ? "bg-brand/8 text-foreground" : "hover:bg-muted/60",
                      )}
                    >
                      <span className="flex min-w-0 items-center gap-2">
                        <Checkbox
                          checked={checked}
                          onCheckedChange={(v) =>
                            setBulkGroupIDs((prev) =>
                              v === true ? (prev.includes(g.id) ? prev : [...prev, g.id]) : prev.filter((id) => id !== g.id),
                            )
                          }
                          aria-label={`批量选择分组 ${g.name}`}
                        />
                        <span className="truncate font-medium">{g.name}</span>
                        {bulkGroupPlatforms.size > 1 ? (
                          <span className="rounded bg-muted px-1 py-0.2 text-[10px] text-muted-foreground">{g.platform}</span>
                        ) : null}
                      </span>
                      <span className="shrink-0 font-mono text-[11px] text-muted-foreground tabular-nums">
                        ×{formatRatio(g.rate_multiplier)}
                      </span>
                    </label>
                  )
                })
              )}
            </div>

            {bulkGroupProgress ? (
              <div className="space-y-1.5 rounded-md border border-border bg-muted/25 p-2.5">
                <p className="font-medium tabular-nums">
                  执行进度：{bulkGroupProgress.done} / {bulkGroupProgress.total}（成功 {bulkGroupProgress.success}，失败 {bulkGroupProgress.failed.length}，混合风险待确认 {bulkGroupConflicts.length}）
                </p>
                {bulkGroupProgress.failed.slice(0, 5).map((f, idx) => (
                  <p key={idx} className="text-danger">
                    {f.label}：{f.error}
                  </p>
                ))}
                {bulkGroupConflicts.length > 0 ? (
                  <div className="space-y-1.5 pt-1 text-warning">
                    <p>以下 {bulkGroupConflicts.length} 个账号触发混合渠道风险（409）：</p>
                    <p className="text-muted-foreground">
                      {bulkGroupConflicts.map((c) => `#${c.account.id} ${c.account.name}`).join("、")}
                    </p>
                    <Button
                      type="button"
                      size="sm"
                      variant="outline"
                      className="h-7 border-warning/50 text-xs text-warning hover:bg-warning/15"
                      disabled={bulkGroupRunning}
                      onClick={() => void runBulkGroupUpdate(true)}
                    >
                      确认混合渠道风险并重试冲突项 ({bulkGroupConflicts.length})
                    </Button>
                  </div>
                ) : null}
              </div>
            ) : null}
          </div>
          <DialogFooter>
            <Button type="button" variant="outline" disabled={bulkGroupRunning} onClick={() => setBulkGroupsOpen(false)}>
              关闭
            </Button>
            <Button
              type="button"
              disabled={bulkGroupRunning || (bulkGroupMode !== "replace" && bulkGroupIDs.length === 0)}
              onClick={() => void runBulkGroupUpdate(false)}
            >
              {bulkGroupRunning ? <Loader2 className="mr-1.5 size-3.5 animate-spin" /> : <Check className="mr-1.5 size-3.5" />}
              应用分组修改
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>

      {/* 批量发送到我方 Sub2API 弹窗 */}
      <Dialog open={bulkSyncOpen} onOpenChange={(open) => !bulkSyncRunning && setBulkSyncOpen(open)}>
        <DialogContent className="max-h-[90vh] overflow-y-auto sm:max-w-lg">
          <DialogHeader>
            <DialogTitle>批量发送到我方 Sub2API</DialogTitle>
            <DialogDescription>
              将为 {bulkSyncItems.length} 把未接入密钥自动创建我方 Sub2API 账号（名称默认「渠道名 · 上游分组」）
            </DialogDescription>
          </DialogHeader>
          <div className="space-y-3 text-xs">
            <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
              <div className="space-y-1">
                <Label htmlFor="bsync-plat">目标平台策略</Label>
                <Select
                  value={bulkSyncPlatform}
                  onValueChange={(v) => {
                    setBulkSyncPlatform(v)
                    setBulkSyncGroupIDs([])
                    if (v !== "auto") {
                      const def = defaultForPlatform(workspace, v)
                      setBulkSyncConcurrency(String(def.concurrency || 10))
                      setBulkSyncPriority(String(def.priority || 10))
                    }
                  }}
                >
                  <SelectTrigger id="bsync-plat">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value="auto">按上游分组自动识别</SelectItem>
                    {PLATFORM_OPTIONS.map((p) => (
                      <SelectItem key={p.value} value={p.value}>
                        统一指定为 {p.label}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
              </div>
              <div className="space-y-1">
                <Label htmlFor="bsync-url">覆盖 Base URL（可选）</Label>
                <Input
                  id="bsync-url"
                  value={bulkSyncBaseURL}
                  onChange={(e) => setBulkSyncBaseURL(e.target.value)}
                  placeholder="留空按各平台自动继承"
                />
              </div>
            </div>

            <div className="grid grid-cols-3 gap-2">
              <div className="space-y-1">
                <Label htmlFor="bsync-conc">默认并发</Label>
                <Input id="bsync-conc" value={bulkSyncConcurrency} onChange={(e) => setBulkSyncConcurrency(e.target.value)} />
              </div>
              <div className="space-y-1">
                <Label htmlFor="bsync-prio">默认优先级</Label>
                <Input id="bsync-prio" value={bulkSyncPriority} onChange={(e) => setBulkSyncPriority(e.target.value)} />
              </div>
              <div className="space-y-1">
                <Label htmlFor="bsync-rate">计费倍率</Label>
                <Input id="bsync-rate" value={bulkSyncRateMult} onChange={(e) => setBulkSyncRateMult(e.target.value)} placeholder="留空默认" />
              </div>
            </div>

            <div className="space-y-1.5">
              <Label>默认挂载我方分组（按各账号平台自动匹配）</Label>
              <div className="grid max-h-36 grid-cols-2 gap-1.5 overflow-y-auto rounded-md border border-border p-2">
                {bulkSyncGroupCandidates.length === 0 ? (
                  <span className="col-span-2 py-2 text-center text-muted-foreground">暂无可用同平台分组</span>
                ) : (
                  bulkSyncGroupCandidates.map((g) => (
                    <label key={g.id} className="flex cursor-pointer items-center gap-2 rounded px-1.5 py-1 hover:bg-muted/50">
                      <Checkbox
                        checked={bulkSyncGroupIDs.includes(g.id)}
                        onCheckedChange={(v) =>
                          setBulkSyncGroupIDs((prev) =>
                            v === true ? (prev.includes(g.id) ? prev : [...prev, g.id]) : prev.filter((id) => id !== g.id),
                          )
                        }
                      />
                      <span className="truncate">{g.name}</span>
                      {bulkSyncPlatforms.size > 1 ? (
                        <span className="ml-auto text-[10px] text-muted-foreground">{g.platform}</span>
                      ) : null}
                    </label>
                  ))
                )}
              </div>
            </div>

            <label className="flex cursor-pointer items-center gap-2">
              <Checkbox checked={bulkSyncConfirmMixed} onCheckedChange={(v) => setBulkSyncConfirmMixed(v === true)} />
              <span className="text-muted-foreground">如遇混合渠道风险，确认直接绑定目标分组</span>
            </label>

            {bulkSyncProgress ? (
              <div className="space-y-1.5 rounded-md border border-border bg-muted/25 p-2.5">
                <p className="font-medium tabular-nums">
                  执行进度：{bulkSyncProgress.done} / {bulkSyncProgress.total}（成功 {bulkSyncProgress.success}，失败 {bulkSyncProgress.failed.length}，混合风险待确认 {bulkSyncConflicts.length}）
                </p>
                {bulkSyncProgress.failed.slice(0, 5).map((f, idx) => (
                  <p key={idx} className="text-danger">
                    {f.label}：{f.error}
                  </p>
                ))}
                {bulkSyncConflicts.length > 0 ? (
                  <Button
                    type="button"
                    size="sm"
                    variant="outline"
                    className="h-7 border-warning/50 text-xs text-warning hover:bg-warning/15"
                    disabled={bulkSyncRunning}
                    onClick={() => void runBulkSync(true)}
                  >
                    确认混合渠道风险并重试冲突项 ({bulkSyncConflicts.length})
                  </Button>
                ) : null}
              </div>
            ) : null}
          </div>
          <DialogFooter>
            <Button type="button" variant="outline" disabled={bulkSyncRunning} onClick={() => setBulkSyncOpen(false)}>
              关闭
            </Button>
            <Button type="button" disabled={bulkSyncRunning || bulkSyncItems.length === 0} onClick={() => void runBulkSync(false)}>
              {bulkSyncRunning ? <Loader2 className="mr-1.5 size-3.5 animate-spin" /> : <Send className="mr-1.5 size-3.5" />}
              开始批量发送
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>

      {/* 批量启用 / 停用上游密钥确认弹窗 */}
      <Dialog open={bulkStatusTarget != null} onOpenChange={(open) => !open && !bulkStatusRunning && setBulkStatusTarget(null)}>
        <DialogContent className="sm:max-w-md">
          <DialogHeader>
            <DialogTitle>{bulkStatusTarget === "active" ? "批量启用上游密钥" : "批量停用上游密钥"}</DialogTitle>
            <DialogDescription>
              即将对 {bulkStatusItems.length} 把上游密钥执行{bulkStatusTarget === "active" ? "启用" : "停用"}操作
            </DialogDescription>
          </DialogHeader>
          <div className="space-y-2.5 text-xs">
            <div className="rounded-md border border-border bg-muted/20 p-2.5 text-muted-foreground">
              涉及密钥：{bulkStatusItems.slice(0, 5).map((i) => i.name).join("、")}
              {bulkStatusItems.length > 5 ? ` 等 ${bulkStatusItems.length} 把` : ""}
            </div>
            {bulkStatusProgress ? (
              <div className="space-y-1 rounded-md border border-border bg-muted/25 p-2.5">
                <p className="font-medium tabular-nums">
                  执行进度：{bulkStatusProgress.done} / {bulkStatusProgress.total}（成功 {bulkStatusProgress.success}，失败 {bulkStatusProgress.failed.length}）
                </p>
                {bulkStatusProgress.failed.slice(0, 5).map((f, idx) => (
                  <p key={idx} className="text-danger">
                    {f.label}：{f.error}
                  </p>
                ))}
              </div>
            ) : null}
          </div>
          <DialogFooter>
            <Button type="button" variant="outline" disabled={bulkStatusRunning} onClick={() => setBulkStatusTarget(null)}>
              取消
            </Button>
            <Button type="button" disabled={bulkStatusRunning} onClick={() => void runBulkStatus()}>
              {bulkStatusRunning ? <Loader2 className="mr-1.5 size-3.5 animate-spin" /> : null}
              确认{bulkStatusTarget === "active" ? "启用" : "停用"}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>

      {/* 批量安全联动删除弹窗 */}
      <Dialog open={bulkDeleteOpen} onOpenChange={(open) => !bulkDeleteRunning && setBulkDeleteOpen(open)}>
        <DialogContent className="sm:max-w-md">
          <DialogHeader>
            <DialogTitle>批量安全删除上游密钥</DialogTitle>
            <DialogDescription>
              即将删除 {bulkDeleteItems.length} 把上游密钥，共关联{" "}
              {bulkDeleteItems.reduce((sum, item) => sum + item.linked_accounts.length, 0)} 个我方 Sub2API 账号
            </DialogDescription>
          </DialogHeader>
          <div className="space-y-3 text-xs">
            <div className="rounded-md border border-border bg-muted/20 p-2.5 text-muted-foreground">
              涉及密钥：{bulkDeleteItems.slice(0, 5).map((i) => `${i.name} (#${i.id})`).join("、")}
              {bulkDeleteItems.length > 5 ? ` 等 ${bulkDeleteItems.length} 把` : ""}
            </div>
            {bulkDeleteItems.some((item) => item.linked_accounts.length > 0) ? (
              <RadioGroup
                value={bulkDeleteAction}
                onValueChange={(v) => setBulkDeleteAction(v as DeleteLinkAction)}
                className="space-y-2"
              >
                <label className="flex cursor-pointer items-start gap-2 rounded-md border border-border p-2.5">
                  <RadioGroupItem value="disable_and_unbind" id="bdel-act-disable" className="mt-0.5" />
                  <div>
                    <p className="font-medium text-foreground">停用我方账号并移出分组 + 删除上游密钥（推荐）</p>
                    <p className="text-muted-foreground">零 401 报错且保留历史账单与日志</p>
                  </div>
                </label>
                <label className="flex cursor-pointer items-start gap-2 rounded-md border border-border p-2.5">
                  <RadioGroupItem value="delete_account" id="bdel-act-delete" className="mt-0.5" />
                  <div>
                    <p className="font-medium text-foreground">同时删除我方 Sub2API 账号 + 删除上游密钥</p>
                    <p className="text-muted-foreground">彻底清理两端账号与密钥记录</p>
                  </div>
                </label>
                <label className="flex cursor-pointer items-start gap-2 rounded-md border border-border p-2.5">
                  <RadioGroupItem value="none" id="bdel-act-none" className="mt-0.5" />
                  <div>
                    <p className="font-medium text-foreground">仅删除上游密钥</p>
                    <p className="text-muted-foreground">保持我方 Sub2API 账号不动</p>
                  </div>
                </label>
              </RadioGroup>
            ) : (
              <p className="text-muted-foreground">所选密钥均未关联我方 Sub2API 账号，删除后不可恢复。</p>
            )}
            {bulkDeleteProgress ? (
              <div className="space-y-1 rounded-md border border-border bg-muted/25 p-2.5">
                <p className="font-medium tabular-nums">
                  执行进度：{bulkDeleteProgress.done} / {bulkDeleteProgress.total}（成功 {bulkDeleteProgress.success}，失败 {bulkDeleteProgress.failed.length}）
                </p>
                {bulkDeleteProgress.failed.slice(0, 5).map((f, idx) => (
                  <p key={idx} className="text-danger">
                    {f.label}：{f.error}
                  </p>
                ))}
              </div>
            ) : null}
          </div>
          <DialogFooter>
            <Button type="button" variant="outline" disabled={bulkDeleteRunning} onClick={() => setBulkDeleteOpen(false)}>
              取消
            </Button>
            <Button type="button" variant="destructive" disabled={bulkDeleteRunning} onClick={() => void runBulkDelete()}>
              {bulkDeleteRunning ? <Loader2 className="mr-1.5 size-3.5 animate-spin" /> : null}
              确认批量删除
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </div>
  )
}
