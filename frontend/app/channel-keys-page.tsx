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
  Link2,
  Loader2,
  Pencil,
  Plus,
  RefreshCw,
  Search,
  Send,
  Trash2,
} from "lucide-react"
import { toast } from "sonner"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card"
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

function statusBadgeMeta(status: string): { label: string; cls: string } {
  switch (status) {
    case "active":
      return { label: "启用", cls: "border-success/25 bg-success/10 text-success" }
    case "disabled":
    case "inactive":
      return { label: "停用", cls: "border-border bg-muted text-muted-foreground" }
    case "expired":
    case "quota_exhausted":
    case "error":
      return { label: status === "expired" ? "已过期" : status === "quota_exhausted" ? "耗尽" : "异常", cls: "border-warning/30 bg-warning/10 text-warning" }
    default:
      return { label: status || "未知", cls: "border-border bg-muted text-muted-foreground" }
  }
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
          className="h-6 gap-1 px-2 text-[0.72rem]"
          disabled={!canWrite}
          title={canWrite ? "快速勾选或取消我方 Sub2API 分组" : writeDisabledReason || "当前只读模式"}
        >
          <Layers className="size-3" />
          管理分组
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

  const loadWorkspace = useCallback(
    async (channelID: number, syncRates = false) => {
      if (syncRates) setSyncingRates(true)
      else setLoading(true)
      setError(null)
      try {
        const suffix = syncRates ? "?sync_rates=1" : ""
        const res = await apiFetch<ChannelKeyWorkspaceResponse>(`/channels/${channelID}/keys-workspace${suffix}`)
        setWorkspace(res)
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
      <Card className="border border-border shadow-none">
        <CardHeader className="flex flex-col gap-3 pb-3 lg:flex-row lg:items-center lg:justify-between">
          <div className="flex flex-wrap items-center gap-3">
            <CardTitle className="flex items-center gap-2 text-base font-semibold">
              <KeyRound className="size-4 text-brand" />
              渠道密钥管理
            </CardTitle>
            {channelList.length > 0 ? (
              <Select value={selectedChannelID != null ? String(selectedChannelID) : ""} onValueChange={handleSelectChannel}>
                <SelectTrigger className="h-8 w-64 text-xs" aria-label="选择上游渠道">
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
              <div className="flex flex-wrap items-center gap-1.5 text-xs text-muted-foreground">
                <Badge variant="outline">{channelTypeLabel(channel.type)}</Badge>
                {channel.last_balance != null ? (
                  <Badge variant="outline" className="tabular-nums">
                    余额 {money(channel.last_balance)}
                  </Badge>
                ) : null}
                {workspace ? (
                  <>
                    <Badge variant="outline" className="tabular-nums">
                      密钥 {workspace.summary.total_keys}
                    </Badge>
                    <Badge variant="outline" className="border-success/30 bg-success/10 text-success tabular-nums">
                      已接 Sub2API {workspace.summary.synced_keys}
                    </Badge>
                    <Badge variant="outline" className="tabular-nums">
                      上游分组 {workspace.summary.upstream_group_count}
                    </Badge>
                  </>
                ) : null}
              </div>
            ) : null}
          </div>

          <div className="flex flex-wrap items-center gap-2">
            <Button
              type="button"
              variant="outline"
              size="sm"
              className="h-8 gap-1.5"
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
              className="h-8 gap-1.5"
              disabled={!selectedChannelID || loading || syncingRates}
              onClick={() => selectedChannelID && void loadWorkspace(selectedChannelID, false)}
            >
              <RefreshCw className={cn("size-3.5", loading && "animate-spin")} />
              刷新
            </Button>
            <Button
              type="button"
              size="sm"
              className="h-8 gap-1.5"
              disabled={!selectedChannelID || !workspace}
              onClick={openCreateDialog}
            >
              <Plus className="size-3.5" />
              新增密钥
            </Button>
          </div>
        </CardHeader>

        <CardContent className="space-y-3">
          {workspace && !workspace.sub2api_connected ? (
            <div className="flex items-center gap-2 rounded-lg border border-warning/40 bg-warning/10 px-3 py-2 text-xs text-warning">
              <AlertTriangle className="size-4 shrink-0" />
              <span>当前未连接 Sub2API 数据库，仅展示上游密钥与倍率；配置主站数据库连接后即可自动关联我方账号与分组。</span>
            </div>
          ) : workspace && !workspace.can_write && workspace.write_disabled_reason ? (
            <div className="flex items-center gap-2 rounded-lg border border-warning/40 bg-warning/10 px-3 py-2 text-xs text-warning">
              <AlertTriangle className="size-4 shrink-0" />
              <span>只读提示：{workspace.write_disabled_reason}</span>
            </div>
          ) : null}

          <div className="flex flex-wrap items-center justify-between gap-2">
            <div className="relative min-w-[240px] flex-1 sm:max-w-sm">
              <Search className="pointer-events-none absolute top-2.5 left-2.5 size-3.5 text-muted-foreground" />
              <Input
                value={search}
                onChange={(e) => setSearch(e.target.value)}
                placeholder="搜索密钥名称、掩码、上游分组或我方 Sub2API 账号/分组..."
                className="h-8 pl-8 text-xs"
              />
            </div>
            <div className="flex flex-wrap items-center gap-1.5">
              {(
                [
                  { key: "all", label: "全部" },
                  { key: "synced", label: "已同步 Sub2API" },
                  { key: "unsynced", label: "未同步" },
                  { key: "active", label: "上游启用" },
                  { key: "disabled", label: "上游停用" },
                ] as const
              ).map((item) => (
                <Button
                  key={item.key}
                  type="button"
                  size="sm"
                  variant={syncFilter === item.key ? "default" : "outline"}
                  className="h-7 px-2.5 text-xs"
                  onClick={() => setSyncFilter(item.key)}
                >
                  {item.label}
                </Button>
              ))}
            </div>
          </div>

          {error ? (
            <div className="rounded-lg border border-danger/30 bg-danger/10 px-3 py-2 text-xs text-danger">{error}</div>
          ) : null}

          {channelsQuery.loading || (loading && !workspace) ? (
            <div className="py-10 text-center text-xs text-muted-foreground">正在加载渠道密钥与 Sub2API 关联状态…</div>
          ) : !channel ? (
            <div className="py-10 text-center text-xs text-muted-foreground">暂无可用上游渠道，请先在渠道列表中添加渠道。</div>
          ) : filteredItems.length === 0 ? (
            <div className="rounded-lg border border-dashed border-border py-10 text-center text-xs text-muted-foreground">
              当前筛选条件下暂无上游密钥
            </div>
          ) : (
            <div className="overflow-x-auto rounded-lg border border-border">
              <Table>
                <TableHeader>
                  <TableRow>
                    <TableHead className="min-w-[200px]">密钥名称 / 凭据</TableHead>
                    <TableHead className="min-w-[210px]">上游分组 / 上游倍率</TableHead>
                    <TableHead className="min-w-[190px]">我方 Sub2API 账号</TableHead>
                    <TableHead className="min-w-[240px]">我方 Sub2API 分组（快速勾选）</TableHead>
                    <TableHead className="w-[210px] text-right">操作</TableHead>
                  </TableRow>
                </TableHeader>
                <TableBody>
                  {filteredItems.map((item) => {
                    const statusMeta = statusBadgeMeta(item.status)
                    const upGroupName = item.group_name || item.group || (item.group_id != null ? `#${item.group_id}` : "—")
                    const revealed = revealedKeys[item.id]
                    const isRevealing = revealingID === item.id
                    return (
                      <TableRow key={item.id}>
                        <TableCell className="align-top">
                          <div className="space-y-1">
                            <div className="flex flex-wrap items-center gap-1.5">
                              <span className="font-medium text-foreground">{item.name}</span>
                              <Badge variant="outline" className={cn("h-5 px-1.5 text-[0.7rem]", statusMeta.cls)}>
                                {statusMeta.label}
                              </Badge>
                            </div>
                            <div className="flex items-center gap-1">
                              <code className="rounded border border-border bg-muted/40 px-1.5 py-0.5 font-mono text-[0.72rem] text-foreground">
                                {revealed || maskDisplayKey(item)}
                              </code>
                              <Button
                                type="button"
                                size="icon"
                                variant="ghost"
                                className="size-6"
                                title={revealed ? "隐藏完整密钥" : "查看完整密钥"}
                                disabled={isRevealing}
                                onClick={() => void handleToggleReveal(item)}
                              >
                                {isRevealing ? <Loader2 className="size-3 animate-spin" /> : revealed ? <EyeOff className="size-3" /> : <Eye className="size-3" />}
                              </Button>
                            </div>
                            <p className="text-[0.72rem] text-muted-foreground tabular-nums">
                              额度 {item.unlimited_quota ? "无限" : `${decimal(item.quota_used, 2)} / ${decimal(item.quota, 2)}`} · {item.expires_at ? `到期 ${dateTime(item.expires_at)}` : item.expired_time > 0 ? `到期 ${dateTime(new Date(item.expired_time * 1000).toISOString())}` : "永不过期"}
                            </p>
                          </div>
                        </TableCell>

                        <TableCell className="align-top">
                          <div className="space-y-1">
                            <div className="flex flex-wrap items-center gap-1.5">
                              <span className="text-xs font-medium text-foreground">{upGroupName}</span>
                              {item.group_ratio > 0 ? (
                                <Badge variant="outline" className="h-5 border-brand/30 bg-brand/8 px-1.5 font-mono text-[0.7rem] text-brand tabular-nums">
                                  上游倍率 {formatRatio(item.group_ratio)}
                                </Badge>
                              ) : (
                                <Badge variant="outline" className="h-5 px-1.5 text-[0.7rem] text-muted-foreground">
                                  倍率未知
                                </Badge>
                              )}
                            </div>
                            {item.group_description ? (
                              <p className="line-clamp-2 max-w-xs text-[0.72rem] text-muted-foreground" title={item.group_description}>
                                {item.group_description}
                              </p>
                            ) : null}
                          </div>
                        </TableCell>

                        <TableCell className="align-top">
                          {item.linked_accounts.length === 0 ? (
                            <span className="inline-flex items-center gap-1 text-xs text-muted-foreground">
                              未接入我方 Sub2API
                            </span>
                          ) : (
                            <div className="space-y-1.5">
                              {item.linked_accounts.map((acc) => {
                                const accMeta = statusBadgeMeta(acc.status)
                                return (
                                  <div key={acc.id} className="space-y-0.5 rounded-md border border-border/70 bg-muted/20 px-2 py-1">
                                    <div className="flex flex-wrap items-center gap-1">
                                      <Link2 className="size-3 text-success" />
                                      <span className="font-mono text-xs font-semibold text-foreground">#{acc.id}</span>
                                      <span className="truncate text-xs text-foreground">{acc.name}</span>
                                    </div>
                                    <div className="flex flex-wrap items-center gap-1 text-[0.7rem]">
                                      <Badge variant="outline" className="h-4 px-1 text-[0.68rem]">
                                        {acc.platform}
                                      </Badge>
                                      <Badge variant="outline" className={cn("h-4 px-1 text-[0.68rem]", accMeta.cls)}>
                                        {accMeta.label}
                                      </Badge>
                                      <span className="text-muted-foreground">{acc.match_source}</span>
                                    </div>
                                  </div>
                                )
                              })}
                            </div>
                          )}
                        </TableCell>

                        <TableCell className="align-top">
                          {item.linked_accounts.length === 0 ? (
                            <span className="text-xs text-muted-foreground">—</span>
                          ) : (
                            <div className="space-y-2">
                              {item.linked_accounts.map((acc) => (
                                <div key={acc.id} className="flex flex-wrap items-center gap-1.5">
                                  {acc.groups.length === 0 ? (
                                    <span className="text-xs text-muted-foreground">未绑定分组</span>
                                  ) : (
                                    acc.groups.map((g) => (
                                      <Badge key={g.id} variant="outline" className="h-5 px-1.5 text-[0.7rem]">
                                        {g.name}
                                        <span className="ml-1 font-mono opacity-75">×{formatRatio(g.rate_multiplier)}</span>
                                      </Badge>
                                    ))
                                  )}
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

                        <TableCell className="text-right align-top">
                          <div className="inline-flex flex-wrap items-center justify-end gap-1">
                            {!item.synced_to_sub2api ? (
                              <Button
                                type="button"
                                size="sm"
                                variant="outline"
                                className="h-7 gap-1 border-brand/40 px-2 text-xs text-brand hover:bg-brand/10"
                                disabled={!workspace?.can_write}
                                title={workspace?.can_write ? "发送此密钥到我方 Sub2API" : workspace?.write_disabled_reason || "只读保护"}
                                onClick={() => openSyncExistingDialog(item)}
                              >
                                <Send className="size-3" />
                                发送 Sub2API
                              </Button>
                            ) : null}
                            <Button
                              type="button"
                              size="icon"
                              variant="ghost"
                              className="size-7"
                              title="复制完整密钥"
                              onClick={() => void handleCopyKey(item)}
                            >
                              <Copy className="size-3.5" />
                            </Button>
                            <Button
                              type="button"
                              size="icon"
                              variant="ghost"
                              className="size-7"
                              title="编辑上游密钥"
                              onClick={() => openEditDialog(item)}
                            >
                              <Pencil className="size-3.5" />
                            </Button>
                            <Button
                              type="button"
                              size="icon"
                              variant="ghost"
                              className="size-7 text-danger hover:text-danger"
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
    </div>
  )
}
