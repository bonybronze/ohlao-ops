import { useEffect, useMemo, useState } from "react"
import { toast } from "sonner"
import {
  ChevronDown,
  Eye,
  EyeOff,
  Layers,
  Link2,
  Loader2,
  PanelRightOpen,
  Pencil,
  Power,
  PowerOff,
  RotateCcw,
  Send,
  SlidersHorizontal,
  Trash2,
  Wrench,
  X,
} from "lucide-react"
import { UiBadge } from "@ai-design-system/react/core"
import { UiDrawer, UiPopover } from "@ai-design-system/react/primitives"
import { Button } from "@/components/ui/button"
import { Card, CardContent } from "@/components/ui/card"
import { Checkbox } from "@/components/ui/checkbox"
import { useConfirm } from "@/components/ui/confirm-dialog"
import { CopyButton } from "@/components/ui/copy-button"
import {
  Dialog,
  DialogBody,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog"
import { Input } from "@/components/ui/input"
import { Label } from "@/components/ui/label"
import { SearchInput } from "@/components/ui/search-input"
import { Segmented } from "@/components/ui/segmented"
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select"
import { Skeleton } from "@/components/ui/skeleton"
import { EmptyState, ErrorAlert } from "@/components/ui/state-feedback"
import { Switch } from "@/components/ui/switch"
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table"
import { apiFetch } from "@/lib/api"
import { useTriggerRefresh } from "@/lib/refresh-context"
import type {
  Channel,
  ChannelKeyLinkedAccount,
  ChannelKeySub2APIGroupOption,
  ChannelKeyWorkspaceItem,
  ChannelKeyWorkspaceResponse,
} from "@/lib/api-types"
import { channelTypeLabel, formatRatio, money } from "@/lib/format"
import { cn, safeStorageGet, safeStorageSet } from "@/lib/utils"
import { AccountGroupsPopover } from "@/features/channel-keys/account-groups-popover"
import { InlineLocalGroupCreator } from "@/features/channel-keys/inline-local-group-creator"
import {
  formatQuotaAndExpiry,
  maskDisplayKey,
  PLATFORM_OPTIONS,
  statusDotMeta,
  type SyncFilter,
} from "@/features/channel-keys/shared"

const SYNC_FILTER_OPTIONS: ReadonlyArray<{ value: SyncFilter; label: string }> = [
  { value: "all", label: "全部" },
  { value: "synced", label: "已接入" },
  { value: "unsynced", label: "未接入" },
  { value: "active", label: "启用" },
  { value: "disabled", label: "停用" },
]

const KEY_TABLE_COLS_STORAGE_KEY = "ohlao.keyTable.hiddenCols.v1"

type OptionalKeyCol = "secret" | "ratio" | "groups"

const OPTIONAL_KEY_COLS: ReadonlyArray<{ id: OptionalKeyCol; label: string; newApiLabel?: string }> = [
  { id: "secret", label: "密钥" },
  { id: "ratio", label: "上游倍率" },
  { id: "groups", label: "我方分组", newApiLabel: "销售组" },
]

function readHiddenKeyCols(): OptionalKeyCol[] {
  const raw = safeStorageGet(KEY_TABLE_COLS_STORAGE_KEY)
  if (!raw) return []
  try {
    const arr = JSON.parse(raw)
    if (!Array.isArray(arr)) return []
    return arr.filter((x): x is OptionalKeyCol => x === "secret" || x === "ratio" || x === "groups")
  } catch {
    return []
  }
}

export interface ChannelKeysTableCardProps {
  newAPI?: boolean
  selectedChannelID: number | null
  channel: Channel | null
  workspace: ChannelKeyWorkspaceResponse | null
  sub2Groups: ChannelKeySub2APIGroupOption[]
  loading: boolean
  channelsLoading: boolean
  error: string | null
  search: string
  onSearchChange: (value: string) => void
  syncFilter: SyncFilter
  onSyncFilterChange: (value: SyncFilter) => void
  filteredItems: ChannelKeyWorkspaceItem[]
  revealedKeys: Record<number, string>
  revealingID: number | null
  selectedIDSet: Set<number>
  selectedVisibleItems: ChannelKeyWorkspaceItem[]
  allVisibleSelected: boolean
  someVisibleSelected: boolean
  selectedLinkedAccounts: ChannelKeyLinkedAccount[]
  selectedUnsyncedItems: ChannelKeyWorkspaceItem[]
  selectedDisabledItems: ChannelKeyWorkspaceItem[]
  selectedActiveItems: ChannelKeyWorkspaceItem[]
  onToggleSelectKey: (id: number, checked: boolean) => void
  onToggleSelectAllVisible: (checked: boolean | "indeterminate") => void
  onClearSelection: () => void
  onToggleReveal: (item: ChannelKeyWorkspaceItem) => void
  onCopyKey: (item: ChannelKeyWorkspaceItem) => Promise<boolean> | boolean | void
  onOpenEdit: (item: ChannelKeyWorkspaceItem) => void
  onOpenSyncExisting: (item: ChannelKeyWorkspaceItem) => void
  onOpenNewAPILink?: (item: ChannelKeyWorkspaceItem) => void
  onQuickClaimNewAPI?: (item: ChannelKeyWorkspaceItem, channelID: number) => void
  claimingNewAPIKeyID?: number | null
  onOpenDelete: (item: ChannelKeyWorkspaceItem) => void
  onOpenBulkGroups: () => void
  onOpenBulkSync: () => void
  onOpenBulkStatus: (target: "active" | "disabled") => void
  onOpenBulkDelete: () => void
  onReloadWorkspace: () => void | Promise<void>
}

/**
 * 渠道密钥列表主卡片：包含搜索筛选工具条、批量操作栏与密钥关联表。
 */
export function ChannelKeysTableCard({
  newAPI = false,
  selectedChannelID,
  channel,
  workspace,
  sub2Groups,
  loading,
  channelsLoading,
  error,
  search,
  onSearchChange,
  syncFilter,
  onSyncFilterChange,
  filteredItems,
  revealedKeys,
  revealingID,
  selectedIDSet,
  selectedVisibleItems,
  allVisibleSelected,
  someVisibleSelected,
  selectedLinkedAccounts,
  selectedUnsyncedItems,
  selectedDisabledItems,
  selectedActiveItems,
  onToggleSelectKey,
  onToggleSelectAllVisible,
  onClearSelection,
  onToggleReveal,
  onCopyKey,
  onOpenEdit,
  onOpenSyncExisting,
  onOpenNewAPILink,
  onQuickClaimNewAPI,
  claimingNewAPIKeyID,
  onOpenDelete,
  onOpenBulkGroups,
  onOpenBulkSync,
  onOpenBulkStatus,
  onOpenBulkDelete,
  onReloadWorkspace,
}: ChannelKeysTableCardProps) {
  const [maintenanceBusy, setMaintenanceBusy] = useState<string | null>(null)
  const [fillDialogOpen, setFillDialogOpen] = useState(false)
  const [fillPreviewGroups, setFillPreviewGroups] = useState<string[]>([])
  const [fillPushSub2, setFillPushSub2] = useState(true)
  const [fillPlatform, setFillPlatform] = useState("auto")
  const [fillGroupIDs, setFillGroupIDs] = useState<number[]>([])
  const [fillBaseURL, setFillBaseURL] = useState("")
  const [fillPriority, setFillPriority] = useState("10")
  const [fillConcurrency, setFillConcurrency] = useState("10")
  const [fillConfirmMixed, setFillConfirmMixed] = useState(false)
  const [fillSubmitting, setFillSubmitting] = useState(false)
  const { confirm, dialog: confirmDialog } = useConfirm()
  const refreshGlobal = useTriggerRefresh()

  const fillCandidateGroups = useMemo(() => {
    if (fillPlatform === "auto") return sub2Groups
    return sub2Groups.filter((g) => g.platform.toLowerCase() === fillPlatform.toLowerCase())
  }, [sub2Groups, fillPlatform])

  async function openFillMissingDialog() {
    if (!channel || !workspace?.can_write) return
    setMaintenanceBusy("fill_missing")
    try {
      const preview = await apiFetch<{ items?: Array<{ group?: string; key_name?: string }> }>(
        `/channels/${channel.id}/keys-workspace/maintenance`,
        {
          method: "POST",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify({ action: "fill_missing", dry_run: true }),
        },
      )
      const groups = (preview.items ?? []).map((item) => item.group || item.key_name || "").filter(Boolean)
      if (groups.length === 0) {
        toast.success("补齐缺 Key 分组：没有需要处理的项")
        return
      }
      setFillPreviewGroups(groups)
      setFillPushSub2(sub2Groups.length > 0)
      setFillPlatform("auto")
      setFillGroupIDs(sub2Groups.length === 1 ? [sub2Groups[0].id] : [])
      setFillBaseURL("")
      setFillPriority("10")
      setFillConcurrency("10")
      setFillConfirmMixed(false)
      setFillDialogOpen(true)
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "预览缺 Key 分组失败")
    } finally {
      setMaintenanceBusy(null)
    }
  }

  async function submitFillMissing() {
    if (!channel || !workspace?.can_write) return
    setFillSubmitting(true)
    try {
      type FillResult = {
        created?: number
        provisioned?: number
        failed?: number
      }
      const body: Record<string, unknown> = {
        action: "fill_missing",
        dry_run: false,
        push_to_sub2api: fillPushSub2,
      }
      if (fillPushSub2) {
        body.sub2api = {
          platform: fillPlatform || "auto",
          base_url: fillBaseURL.trim(),
          group_ids: fillGroupIDs,
          priority: Math.max(0, Math.min(1000, Number(fillPriority) || 10)),
          concurrency: Math.max(1, Math.min(200, Number(fillConcurrency) || 10)),
          confirm_mixed_channel_risk: fillConfirmMixed,
        }
      }
      const result = await apiFetch<FillResult>(`/channels/${channel.id}/keys-workspace/maintenance`, {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify(body),
      })
      const parts = [
        result.created ? `补建 Key ${result.created}` : "",
        result.provisioned ? `推送 Sub2API ${result.provisioned}` : "",
      ].filter(Boolean)
      if ((result.failed ?? 0) > 0) {
        toast.warning(`补齐缺 Key 完成：${parts.join("，") || "无变更"}，失败 ${result.failed ?? 0}`)
      } else {
        toast.success(`补齐缺 Key 完成：${parts.join("，") || "无变更"}`)
      }
      setFillDialogOpen(false)
      await onReloadWorkspace()
      refreshGlobal()
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "补齐缺 Key 失败")
    } finally {
      setFillSubmitting(false)
    }
  }

  async function runKeyMaintenance(
    action: "fill_missing" | "cleanup_orphans" | "dedupe" | "sync_key_names" | "cleanup_deleted_accounts",
    label: string,
  ) {
    if (!channel || !workspace?.can_write) return
    setMaintenanceBusy(action)
    try {
      type MaintenanceItem = {
        action: string
        key_id?: number
        key_name?: string
        new_name?: string
        group?: string
        account_ids?: number[]
        status: string
        reason?: string
      }
      type MaintenanceResult = {
        dry_run: boolean
        duplicate_keys: number
        orphan_keys: number
        missing_groups: number
        renameable_keys?: number
        stale_accounts?: number
        deleted: number
        created: number
        renamed?: number
        accounts_renamed?: number
        deleted_accounts?: number
        failed: number
        items: MaintenanceItem[]
      }
      const preview = await apiFetch<MaintenanceResult>(`/channels/${channel.id}/keys-workspace/maintenance`, {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ action, dry_run: true }),
      })
      const previewItems = preview.items ?? []
      if (previewItems.length === 0) {
        toast.success(`${label}：没有需要处理的项`)
        return
      }
      const sample = previewItems
        .slice(0, 8)
        .map((item) => {
          const idTag = item.key_id
            ? `#${item.key_id} `
            : item.account_ids?.length
              ? `账号 ${item.account_ids.map((id) => `#${id}`).join("/")} `
              : ""
          const name = item.key_name || "(新建)"
          const rename = item.new_name && item.new_name !== item.key_name ? ` → ${item.new_name}` : ""
          return `${idTag}${name}${rename}${item.group ? ` · ${item.group}` : ""}`
        })
        .join("；")
      const more = previewItems.length > 8 ? `…共 ${previewItems.length} 项` : ""
      const extraHint =
        action === "cleanup_deleted_accounts"
          ? "确认后将直接从 Sub2API 删除以上 OPS 归属失效账号且不可恢复。"
          : action === "fill_missing"
            ? "仅补建密钥；推送销售组用「分组自动接入」。"
            : ""
      const ok = await confirm({
        title: `确认执行「${label}」？`,
        description: `预览共 ${previewItems.length} 项：${sample}${more}${extraHint ? `。${extraHint}` : ""}`,
        confirmLabel: action === "cleanup_deleted_accounts" ? "确认删除" : "确认执行",
        destructive: action === "cleanup_orphans" || action === "dedupe" || action === "cleanup_deleted_accounts",
      })
      if (!ok) return
      const result = await apiFetch<MaintenanceResult>(`/channels/${channel.id}/keys-workspace/maintenance`, {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ action, dry_run: false }),
      })
      const summary = [
        result.deleted ? `删除 Key ${result.deleted}` : "",
        result.created ? `新建 ${result.created}` : "",
        result.renamed ? `改名 Key ${result.renamed}` : "",
        result.accounts_renamed ? `同步账号名 ${result.accounts_renamed}` : "",
        result.deleted_accounts ? `删除失效账号 ${result.deleted_accounts}` : "",
      ]
        .filter(Boolean)
        .join("，")
      if ((result.failed ?? 0) > 0) {
        toast.warning(`${label}完成：${summary || "无变更"}，失败 ${result.failed ?? 0}`)
      } else {
        toast.success(`${label}完成：${summary || "无变更"}`)
      }
      await onReloadWorkspace()
      refreshGlobal()
    } catch (err) {
      toast.error(err instanceof Error ? err.message : `${label}失败`)
    } finally {
      setMaintenanceBusy(null)
    }
  }

  useEffect(() => {
    if (selectedVisibleItems.length === 0) return
    function handleKeyDown(event: KeyboardEvent) {
      if (event.isComposing || event.keyCode === 229) return
      if (event.key !== "Escape") return
      if (document.querySelector('[role="dialog"], [role="alertdialog"]')) return
      event.preventDefault()
      onClearSelection()
    }
    window.addEventListener("keydown", handleKeyDown)
    return () => window.removeEventListener("keydown", handleKeyDown)
  }, [onClearSelection, selectedVisibleItems.length])

  const [hiddenCols, setHiddenCols] = useState<OptionalKeyCol[]>(readHiddenKeyCols)
  const [inspectedKeyID, setInspectedKeyID] = useState<number | null>(null)

  const toggleOptionalCol = (col: OptionalKeyCol) => {
    setHiddenCols((prev) => {
      const next = prev.includes(col) ? prev.filter((c) => c !== col) : [...prev, col]
      safeStorageSet(KEY_TABLE_COLS_STORAGE_KEY, JSON.stringify(next))
      return next
    })
  }

  const showSecretCol = !hiddenCols.includes("secret")
  const showRatioCol = !hiddenCols.includes("ratio")
  const showGroupsCol = !hiddenCols.includes("groups")

  const colWidths = useMemo(() => {
    const base = {
      select: 4,
      name: 15,
      secret: showSecretCol ? 12 : 0,
      upGroup: 14,
      ratio: showRatioCol ? 8 : 0,
      account: 13,
      groups: showGroupsCol ? 14 : 0,
      actions: 20,
    }
    const hiddenWeight = (showSecretCol ? 0 : 12) + (showRatioCol ? 0 : 8) + (showGroupsCol ? 0 : 14)
    if (hiddenWeight === 0) return base
    const flexibleKeys = ["name", "upGroup", "account", "actions"] as const
    const flexSum = flexibleKeys.reduce((sum, k) => sum + base[k], 0)
    const result = { ...base }
    let assigned = 0
    flexibleKeys.forEach((k, idx) => {
      const extra =
        idx === flexibleKeys.length - 1
          ? hiddenWeight - assigned
          : Math.round((hiddenWeight * base[k]) / flexSum)
      result[k] += extra
      assigned += extra
    })
    return result
  }, [showSecretCol, showRatioCol, showGroupsCol])

  const isFiltered = search.trim() !== "" || syncFilter !== "all"
  const totalCount = workspace?.items.length ?? filteredItems.length

  const inspectedIndex = useMemo(
    () => (inspectedKeyID == null ? -1 : filteredItems.findIndex((x) => x.id === inspectedKeyID)),
    [filteredItems, inspectedKeyID],
  )
  const inspectedItem = inspectedIndex >= 0 ? filteredItems[inspectedIndex] : null

  return (
    <Card className="overflow-hidden ops-panel-radius border-border/70 py-0 shadow-none">
      <div className="flex flex-wrap items-center justify-between gap-2 border-b border-border/70 px-4 py-2.5">
        <div className="flex flex-wrap items-center gap-2.5">
          <SearchInput
            value={search}
            onChange={onSearchChange}
            placeholder={newAPI ? "搜索密钥、分组、NewAPI 渠道或销售组…" : "搜索密钥、分组或我方账号…"}
            className="w-56 sm:w-64"
          />
          {workspace ? (
            <span className="inline-flex items-center gap-1.5 text-xs text-muted-foreground tabular-nums">
              {isFiltered ? (
                <>
                  <span>
                    命中 <strong className="font-semibold text-foreground">{filteredItems.length}</strong> / 共 {totalCount} 条
                  </span>
                  <button
                    type="button"
                    className="inline-flex items-center gap-0.5 rounded px-1.5 py-0.5 text-[11px] font-medium text-brand hover:bg-brand/10"
                    onClick={() => {
                      onSearchChange("")
                      onSyncFilterChange("all")
                    }}
                  >
                    <RotateCcw className="size-3" />
                    重置
                  </button>
                </>
              ) : (
                <span>共 {filteredItems.length} 条</span>
              )}
            </span>
          ) : null}
          {channel ? (
            <span className="text-xs text-muted-foreground tabular-nums">
              {channelTypeLabel(channel.type)}
              {channel.last_balance != null ? ` · 余额 ${money(channel.last_balance)}` : ""}
              {workspace
                ? ` · 已接入 ${workspace.summary.synced_keys}/${workspace.summary.total_keys} · ${workspace.summary.upstream_group_count} 分组`
                : ""}
              {workspace
                ? ` · 缺 Key ${workspace.summary.missing_group_count ?? 0} 组 · 孤儿/未分组 Key ${(workspace.summary.orphan_group_keys ?? 0) + (workspace.summary.ungrouped_key_count ?? 0)}`
                : ""}
              {(workspace?.summary.dual_shared_keys ?? 0) > 0
                ? ` · 双主站共用 ${workspace?.summary.dual_shared_keys} 把（注意并发叠加）`
                : ""}
            </span>
          ) : null}
        </div>
        <div className="flex flex-wrap items-center gap-2">
          <Segmented
            value={syncFilter}
            onValueChange={onSyncFilterChange}
            options={SYNC_FILTER_OPTIONS}
            ariaLabel="筛选密钥状态"
          />
          <UiPopover
            label="自定义显示列"
            align="end"
            trigger={
              <Button
                type="button"
                size="sm"
                variant="outline"
                className="h-8 gap-1.5 ops-radius px-2.5 text-xs"
                title="显示或隐藏可选列"
              >
                <SlidersHorizontal className="size-3.5" />
                <span>列</span>
                {hiddenCols.length > 0 ? (
                  <span className="font-mono text-[11px] text-brand tabular-nums">
                    {OPTIONAL_KEY_COLS.length - hiddenCols.length}/{OPTIONAL_KEY_COLS.length}
                  </span>
                ) : null}
              </Button>
            }
          >
            <div className="ui-col-picker min-w-[172px] space-y-1 p-1.5">
              <div className="flex items-center justify-between px-1.5 py-1 text-xs font-medium text-muted-foreground">
                <span>可选列显示</span>
                {hiddenCols.length > 0 ? (
                  <button
                    type="button"
                    className="text-[11px] text-brand hover:underline"
                    onClick={() => {
                      setHiddenCols([])
                      safeStorageSet(KEY_TABLE_COLS_STORAGE_KEY, "[]")
                    }}
                  >
                    恢复全部
                  </button>
                ) : null}
              </div>
              {OPTIONAL_KEY_COLS.map((col) => {
                const checked = !hiddenCols.includes(col.id)
                const colLabel = newAPI && col.newApiLabel ? col.newApiLabel : col.label
                return (
                  <label
                    key={col.id}
                    className="flex cursor-pointer items-center gap-2 rounded px-2 py-1.5 text-xs text-foreground hover:bg-muted/60"
                  >
                    <Checkbox checked={checked} onCheckedChange={() => toggleOptionalCol(col.id)} />
                    <span>{colLabel}</span>
                  </label>
                )
              })}
            </div>
          </UiPopover>
        </div>
      </div>

      {!newAPI && channel && workspace ? (() => {
        const missingCount = workspace.summary.missing_group_count ?? 0
        const dupCount = workspace.summary.duplicate_group_keys ?? 0
        const orphanCount = workspace.summary.orphan_group_keys ?? 0
        const renameCount = workspace.summary.renameable_keys ?? 0
        const staleCount = workspace.summary.stale_accounts ?? 0
        const maintenanceTotal = missingCount + dupCount + orphanCount + renameCount + staleCount
        const maintenanceParts = [
          missingCount > 0 ? `缺 Key ${missingCount}` : "",
          dupCount > 0 ? `同组重复 ${dupCount}` : "",
          orphanCount > 0 ? `失效 Key ${orphanCount}` : "",
          renameCount > 0 ? `待改名 ${renameCount}` : "",
          staleCount > 0 ? `失效账号 ${staleCount}` : "",
        ].filter(Boolean)
        return (
          <div className="flex flex-wrap items-center justify-between gap-2 border-b border-border/70 bg-muted/20 px-4 py-2 text-xs">
            <span className="min-w-0 truncate text-muted-foreground tabular-nums">
              Key 维护：{maintenanceParts.length > 0 ? maintenanceParts.join(" · ") : "全部健康，暂无待维护项"}
            </span>
            <UiPopover
              label="Key 维护操作"
              align="end"
              trigger={
                <Button
                  type="button"
                  size="sm"
                  variant="outline"
                  className="h-8 shrink-0 gap-1.5 ops-radius px-2.5 text-xs"
                  disabled={maintenanceBusy !== null}
                  title={!workspace.can_write ? workspace.write_disabled_reason || "只读保护" : "查看并执行上游 Key 与本地账号维护动作"}
                >
                  {maintenanceBusy !== null ? <Loader2 className="size-3.5 animate-spin" /> : <Wrench className="size-3.5" />}
                  <span className="tabular-nums">维护 ({maintenanceTotal})</span>
                  <ChevronDown className="size-3 text-muted-foreground" />
                </Button>
              }
            >
              {({ close }) => (
                <div className="min-w-[248px] space-y-1 p-1.5 text-xs">
                  <div className="px-2 py-1 text-[11px] font-medium text-muted-foreground">
                    {workspace.can_write ? "一键维护动作" : workspace.write_disabled_reason || "只读保护"}
                  </div>
                  <button
                    type="button"
                    className="flex w-full cursor-pointer items-center justify-between gap-3 rounded px-2 py-1.5 text-left text-foreground transition-colors hover:bg-[var(--ops-state-hover)] disabled:cursor-not-allowed disabled:text-muted-foreground disabled:hover:bg-transparent"
                    disabled={!workspace.can_write || maintenanceBusy !== null || missingCount === 0}
                    title={!workspace.can_write ? workspace.write_disabled_reason || "只读保护" : "为上游有分组但没有 Key 的分组自动补建密钥，并可选一步推送到 Sub2API"}
                    onClick={() => {
                      close()
                      void openFillMissingDialog()
                    }}
                  >
                    <span>补齐缺 Key ({missingCount})</span>
                    <span className="font-mono text-[11px] text-muted-foreground tabular-nums">{missingCount}</span>
                  </button>
                  <button
                    type="button"
                    className="flex w-full cursor-pointer items-center justify-between gap-3 rounded px-2 py-1.5 text-left text-foreground transition-colors hover:bg-[var(--ops-state-hover)] disabled:cursor-not-allowed disabled:text-muted-foreground disabled:hover:bg-transparent"
                    disabled={!workspace.can_write || maintenanceBusy !== null || dupCount === 0}
                    title={!workspace.can_write ? workspace.write_disabled_reason || "只读保护" : "同一上游分组只保留一个优先 Key（已接入且启用优先）"}
                    onClick={() => {
                      close()
                      void runKeyMaintenance("dedupe", "同组重复 Key 去重")
                    }}
                  >
                    <span>重复去重 ({dupCount})</span>
                    <span className="font-mono text-[11px] text-muted-foreground tabular-nums">{dupCount}</span>
                  </button>
                  <button
                    type="button"
                    className="flex w-full cursor-pointer items-center justify-between gap-3 rounded px-2 py-1.5 text-left text-foreground transition-colors hover:bg-[var(--ops-state-hover)] disabled:cursor-not-allowed disabled:text-muted-foreground disabled:hover:bg-transparent"
                    disabled={!workspace.can_write || maintenanceBusy !== null || renameCount === 0}
                    title={!workspace.can_write ? workspace.write_disabled_reason || "只读保护" : "将上游 Key 名称同步为当前分组名，并同步本地账号显示名"}
                    onClick={() => {
                      close()
                      void runKeyMaintenance("sync_key_names", "同步 Key 名称")
                    }}
                  >
                    <span>同步 Key 名 ({renameCount})</span>
                    <span className="font-mono text-[11px] text-muted-foreground tabular-nums">{renameCount}</span>
                  </button>
                  <div className="my-1 border-t border-border/60" />
                  <button
                    type="button"
                    className="flex w-full cursor-pointer items-center justify-between gap-3 rounded px-2 py-1.5 text-left text-danger transition-colors hover:bg-danger/10 disabled:cursor-not-allowed disabled:text-muted-foreground disabled:hover:bg-transparent"
                    disabled={!workspace.can_write || maintenanceBusy !== null || orphanCount === 0}
                    title={!workspace.can_write ? workspace.write_disabled_reason || "只读保护" : "清理上游分组已删除的失效密钥，并停用解绑对应账号"}
                    onClick={() => {
                      close()
                      void runKeyMaintenance("cleanup_orphans", "清理失效/孤儿 Key")
                    }}
                  >
                    <span>清理失效 Key ({orphanCount})</span>
                    <span className="font-mono text-[11px] tabular-nums">{orphanCount}</span>
                  </button>
                  <button
                    type="button"
                    className="flex w-full cursor-pointer items-center justify-between gap-3 rounded px-2 py-1.5 text-left text-danger transition-colors hover:bg-danger/10 disabled:cursor-not-allowed disabled:text-muted-foreground disabled:hover:bg-transparent"
                    disabled={!workspace.can_write || maintenanceBusy !== null || staleCount === 0}
                    title={!workspace.can_write ? workspace.write_disabled_reason || "只读保护" : "确认后直接从 Sub2API 删除上游 Key 已不存在的 OPS 归属失效账号"}
                    onClick={() => {
                      close()
                      void runKeyMaintenance("cleanup_deleted_accounts", "清理失效本地账号")
                    }}
                  >
                    <span>清理失效账号 ({staleCount})</span>
                    <span className="font-mono text-[11px] tabular-nums">{staleCount}</span>
                  </button>
                </div>
              )}
            </UiPopover>
          </div>
        )
      })() : null}

      {selectedVisibleItems.length > 0 ? (
        <div
          role="region"
          aria-label="批量密钥操作栏"
          className="sticky top-0 z-20 flex flex-wrap items-center justify-between gap-2 border-b border-brand/25 bg-brand/[0.06] px-4 py-2 backdrop-blur-xs animate-in fade-in-0 slide-in-from-top-1 duration-[var(--ops-dur-fast)] dark:bg-brand/[0.12]"
        >
          <div className="flex flex-wrap items-center gap-2 text-xs">
            <UiBadge variant="quiet" tone="accent" mono>
              已选 {selectedVisibleItems.length} 项
            </UiBadge>
            <span className="text-muted-foreground tabular-nums">
              已接入 {selectedVisibleItems.length - selectedUnsyncedItems.length} · 未接入 {selectedUnsyncedItems.length}
            </span>
            <Button
              type="button"
              size="sm"
              variant="ghost"
              title="取消全部勾选 (Esc)"
              className="h-6 gap-1 px-1.5 text-xs text-muted-foreground hover:text-foreground"
              onClick={onClearSelection}
            >
              <X className="size-3" />
              清空
            </Button>
          </div>
          <div className="flex flex-wrap items-center gap-1.5">
            {!newAPI && <>
            <Button
              type="button"
              size="sm"
              variant="outline"
              className="h-7 gap-1 ops-radius px-2.5 text-xs"
              disabled={selectedLinkedAccounts.length === 0 || !workspace?.can_write}
              title={
                !workspace?.can_write
                  ? workspace?.write_disabled_reason || "只读保护"
                  : selectedLinkedAccounts.length === 0
                    ? "请先勾选已接入 Sub2API 的密钥"
                    : "批量追加、移出或替换我方分组"
              }
              onClick={onOpenBulkGroups}
            >
              <Layers className="size-3" />
              批量改分组
            </Button>
            <Button
              type="button"
              size="sm"
              variant="outline"
              className="h-7 gap-1 ops-radius border-brand/40 px-2.5 text-xs text-brand hover:bg-brand/10 hover:text-brand"
              disabled={selectedUnsyncedItems.length === 0 || !workspace?.can_write}
              title={
                !workspace?.can_write
                  ? workspace?.write_disabled_reason || "只读保护"
                  : selectedUnsyncedItems.length === 0
                    ? "所选密钥均已接入 Sub2API"
                    : "批量发送到我方 Sub2API"
              }
              onClick={onOpenBulkSync}
            >
              <Send className="size-3" />
              批量发 Sub2API ({selectedUnsyncedItems.length})
            </Button>
            </>}
            <Button
              type="button"
              size="sm"
              variant="outline"
              className="h-7 gap-1 ops-radius px-2.5 text-xs"
              disabled={selectedDisabledItems.length === 0}
              onClick={() => onOpenBulkStatus("active")}
            >
              <Power className="size-3" />
              批量启用
            </Button>
            <Button
              type="button"
              size="sm"
              variant="outline"
              className="h-7 gap-1 ops-radius px-2.5 text-xs"
              disabled={selectedActiveItems.length === 0}
              onClick={() => onOpenBulkStatus("disabled")}
            >
              <PowerOff className="size-3" />
              批量停用
            </Button>
            <Button
              type="button"
              size="sm"
              variant="outline"
              className="h-7 gap-1 ops-radius border-danger/35 px-2.5 text-xs text-danger hover:bg-danger/10 hover:text-danger"
              onClick={onOpenBulkDelete}
            >
              <Trash2 className="size-3" />
              批量删除
            </Button>
          </div>
        </div>
      ) : null}

      <CardContent className="p-0">
        {error ? (
          <ErrorAlert message={error} onRetry={onReloadWorkspace} className="m-4" />
        ) : null}

        {channelsLoading || (loading && !workspace) ? (
          <div role="status" aria-live="polite" className="divide-y divide-border/60">
            <span className="sr-only">正在加载渠道密钥与本站关联状态…</span>
            {Array.from({ length: 5 }).map((_, idx) => (
              <div key={idx} className="flex items-center justify-between gap-4 px-4 py-3">
                <div className="flex min-w-0 items-center gap-3">
                  <Skeleton className="size-4 rounded-[4px]" />
                  <div className="space-y-1.5">
                    <Skeleton className="h-3.5 w-28" />
                    <Skeleton className="h-2.5 w-20" />
                  </div>
                </div>
                <Skeleton className="hidden h-3.5 w-36 sm:block" />
                <Skeleton className="hidden h-3.5 w-24 md:block" />
                <Skeleton className="h-6 w-20 ops-radius" />
              </div>
            ))}
          </div>
        ) : !channel ? (
          <EmptyState
            title="暂无可用上游渠道，请先在渠道列表中添加渠道。"
            className="m-4"
          />
        ) : filteredItems.length === 0 ? (
          <EmptyState
            title={
              search.trim() !== "" || syncFilter !== "all"
                ? "当前筛选条件下暂无匹配的上游密钥"
                : "当前渠道暂无上游密钥"
            }
            description={
              search.trim() !== "" || syncFilter !== "all"
                ? `已启用筛选：${syncFilter !== "all" ? `状态「${SYNC_FILTER_OPTIONS.find((o) => o.value === syncFilter)?.label ?? syncFilter}」` : ""}${search.trim() ? ` 关键词「${search.trim()}」` : ""}，清空后可查看全部密钥。`
                : "可点击右上角「新建密钥」在上游渠道创建密钥。"
            }
            action={
              search.trim() !== "" || syncFilter !== "all" ? (
                <Button
                  type="button"
                  variant="outline"
                  size="sm"
                  onClick={() => {
                    onSearchChange("")
                    onSyncFilterChange("all")
                  }}
                >
                  清空筛选条件
                </Button>
              ) : undefined
            }
            className="m-4"
          />
        ) : (
          <div>
            <Table className="w-full min-w-[780px] table-fixed" ariaLabel="渠道上游密钥与本站绑定列表">
              <colgroup>
                <col style={{ width: `${colWidths.select}%` }} />
                <col style={{ width: `${colWidths.name}%` }} />
                {showSecretCol ? <col style={{ width: `${colWidths.secret}%` }} /> : null}
                <col style={{ width: `${colWidths.upGroup}%` }} />
                {showRatioCol ? <col style={{ width: `${colWidths.ratio}%` }} /> : null}
                <col style={{ width: `${colWidths.account}%` }} />
                {showGroupsCol ? <col style={{ width: `${colWidths.groups}%` }} /> : null}
                <col style={{ width: `${colWidths.actions}%` }} />
              </colgroup>
              <TableHeader sticky className="bg-muted/35">
                <TableRow>
                  <TableHead>
                    <Checkbox
                      checked={allVisibleSelected ? true : someVisibleSelected ? "indeterminate" : false}
                      onCheckedChange={onToggleSelectAllVisible}
                      aria-label="全选当前列表密钥"
                    />
                  </TableHead>
                  <TableHead>密钥名称</TableHead>
                  {showSecretCol ? <TableHead>密钥</TableHead> : null}
                  <TableHead>上游分组</TableHead>
                  {showRatioCol ? <TableHead className="text-right">上游倍率</TableHead> : null}
                  <TableHead>{newAPI ? "NewAPI 渠道" : "我方 Sub2API 账号"}</TableHead>
                  {showGroupsCol ? <TableHead>{newAPI ? "销售组" : "我方分组"}</TableHead> : null}
                  <TableHead className="pr-4 text-right">操作</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {filteredItems.map((item) => {
                  const dotMeta = statusDotMeta(item.status)
                  const upGroupName = item.group_name || item.group || (item.group_id != null ? `#${item.group_id}` : "—")
                  const revealed = revealedKeys[item.id]
                  const isRevealing = revealingID === item.id
                  const isSelected = selectedIDSet.has(item.id)
                  const isInspected = inspectedKeyID === item.id
                  return (
                    <TableRow
                      key={item.id}
                      data-state={isSelected ? "selected" : undefined}
                      className={cn(isInspected && "bg-brand/[0.045]")}
                    >
                      <TableCell className="align-middle">
                        <Checkbox
                          checked={isSelected}
                          onCheckedChange={(v) => onToggleSelectKey(item.id, v === true)}
                          aria-label={`选择密钥 ${item.name}`}
                        />
                      </TableCell>
                      <TableCell className="align-middle">
                        <div className="min-w-0 space-y-0.5">
                          <div className="flex items-center gap-1.5">
                            <span className={cn("size-2 shrink-0 rounded-full", dotMeta.dotCls)} title={dotMeta.label} />
                            <span className="truncate text-sm font-medium text-foreground" title={`${item.name}（${dotMeta.label}）`}>
                              {item.name}
                            </span>
                          </div>
                          <p className="truncate text-xs text-muted-foreground tabular-nums">
                            {formatQuotaAndExpiry(item)}
                          </p>
                          {item.dual_gateway_shared ? (
                            <p className="truncate ops-text-2xs font-medium text-warning" title="该 Key 同时挂载到了 Sub2API 和 NewAPI 两个主站，请注意并发限流与额度叠加消耗">
                              双主站共用 · 注意并发叠加
                            </p>
                          ) : !newAPI && (item.linked_channel_ids?.length ?? 0) > 0 ? (
                            <p className="truncate ops-text-2xs text-muted-foreground">
                              另关联 NewAPI 渠道 {item.linked_channel_ids!.map((id) => `#${id}`).join("/")}
                            </p>
                          ) : newAPI && (item.linked_accounts?.length ?? 0) > 0 ? (
                            <p className="truncate ops-text-2xs text-muted-foreground">
                              另关联 Sub2API 账号 {item.linked_accounts.map((a) => `#${a.id}`).join("/")}
                            </p>
                          ) : null}
                        </div>
                      </TableCell>

                      {showSecretCol ? (
                        <TableCell className="align-middle">
                          <div className="flex min-w-0 items-center gap-1">
                            <span className="truncate font-mono text-[0.8125rem] text-foreground/90 select-all" title={revealed || maskDisplayKey(item)}>
                              {revealed || maskDisplayKey(item)}
                            </span>
                            <Button
                              type="button"
                              size="icon"
                              variant="ghost"
                              className="size-7 shrink-0 text-muted-foreground hover:text-foreground"
                              title={revealed ? "隐藏完整密钥" : "查看完整密钥"}
                              disabled={isRevealing}
                              onClick={() => onToggleReveal(item)}
                            >
                              {isRevealing ? <Loader2 className="size-3.5 animate-spin" /> : revealed ? <EyeOff className="size-3.5" /> : <Eye className="size-3.5" />}
                            </Button>
                          </div>
                        </TableCell>
                      ) : null}

                      <TableCell className="align-middle">
                        <div className="min-w-0 space-y-0.5">
                          <p className="truncate text-sm font-medium text-foreground" title={upGroupName}>
                            {upGroupName}
                          </p>
                          {item.upstream_group_status === "removed" ? (
                            <p className="text-xs font-medium text-danger">上游分组已不存在 · 建议清理</p>
                          ) : item.upstream_group_status === "ungrouped" ? (
                            <p className="text-xs text-warning">未绑定上游分组</p>
                          ) : null}
                          {item.group_description ? (
                            <p className="truncate text-xs text-muted-foreground" title={item.group_description}>
                              {item.group_description}
                            </p>
                          ) : null}
                        </div>
                      </TableCell>

                      {showRatioCol ? (
                        <TableCell className="text-right align-middle">
                          {item.group_ratio > 0 ? (
                            <span className="font-mono text-sm font-semibold text-brand tabular-nums">
                              {formatRatio(item.group_ratio)}×
                            </span>
                          ) : (
                            <span className="text-sm text-muted-foreground">—</span>
                          )}
                        </TableCell>
                      ) : null}

                      <TableCell className="align-middle">
                        {newAPI ? (
                          (item.linked_newapi_channels ?? []).length > 0 ? (
                            <div className="space-y-1">
                              {(item.linked_newapi_channels ?? []).map((lc) => {
                                const dotCls =
                                  lc.status === 1
                                    ? "bg-success"
                                    : lc.status === 3
                                      ? "bg-danger"
                                      : "bg-muted-foreground/45"
                                const statusLabel =
                                  lc.status === 1
                                    ? "已启用"
                                    : lc.status === 2
                                      ? "已停用"
                                      : lc.status === 3
                                        ? "自动禁用"
                                        : "已关联"
                                return (
                                  <div
                                    key={lc.id}
                                    className="min-w-0"
                                    title={`#${lc.id}${lc.name ? ` ${lc.name}` : ""} · ${statusLabel}${lc.match_source ? `（${lc.match_source}）` : ""}`}
                                  >
                                    <div className="flex items-center gap-1.5">
                                      <span className={cn("size-2 shrink-0 rounded-full", dotCls)} />
                                      <span className="shrink-0 font-mono text-[0.8125rem] font-medium text-foreground tabular-nums">
                                        #{lc.id}
                                      </span>
                                      {lc.name ? (
                                        <span className="truncate text-sm text-foreground">{lc.name}</span>
                                      ) : null}
                                    </div>
                                    {lc.match_source ? (
                                      <p className="pl-3.5 text-[0.7rem] text-muted-foreground">{lc.match_source}</p>
                                    ) : null}
                                  </div>
                                )
                              })}
                            </div>
                          ) : (item.linked_channel_ids ?? []).length > 0 ? (
                            <span className="font-mono text-sm text-foreground tabular-nums">
                              {item.linked_channel_ids?.map((id) => `#${id}`).join("、")}
                            </span>
                          ) : item.suggested_newapi_channel ? (
                            <div className="flex flex-wrap items-center gap-1.5">
                              <span className="text-xs text-muted-foreground">未接入</span>
                              <button
                                type="button"
                                disabled={claimingNewAPIKeyID === item.id}
                                title={`同域名匹配：#${item.suggested_newapi_channel.id} ${item.suggested_newapi_channel.name}，点击一键认领`}
                                onClick={() =>
                                  item.suggested_newapi_channel &&
                                  onQuickClaimNewAPI?.(item, item.suggested_newapi_channel.id)
                                }
                                className="inline-flex items-center gap-1 ops-badge-radius border border-brand/35 bg-brand/10 px-2 py-0.5 text-xs font-medium text-brand transition-colors hover:bg-brand/15 disabled:border-border/60 disabled:bg-muted/40 disabled:text-muted-foreground"
                              >
                                {claimingNewAPIKeyID === item.id ? (
                                  <Loader2 className="size-2.5 animate-spin" />
                                ) : null}
                                认领 #{item.suggested_newapi_channel.id}
                              </button>
                            </div>
                          ) : (
                            <span className="text-sm text-muted-foreground">未接入</span>
                          )
                        ) : (item.linked_accounts ?? []).length === 0 ? (
                          <span className="text-sm text-muted-foreground">未接入</span>
                        ) : (
                          <div className="space-y-1">
                            {(item.linked_accounts ?? []).map((acc) => {
                              const accDot = statusDotMeta(acc.status)
                              return (
                                <div
                                  key={acc.id}
                                  className="min-w-0"
                                  title={`#${acc.id} ${acc.name} · ${acc.platform} · ${accDot.label}${acc.match_source ? `（${acc.match_source}）` : ""}`}
                                >
                                  <div className="flex items-center gap-1.5">
                                    <span className={cn("size-2 shrink-0 rounded-full", accDot.dotCls)} />
                                    <span className="shrink-0 font-mono text-[0.8125rem] font-medium text-foreground tabular-nums">
                                      #{acc.id}
                                    </span>
                                    <span className="truncate text-sm text-foreground">{acc.name}</span>
                                  </div>
                                  <p className="pl-3.5 text-xs text-muted-foreground">{acc.platform}</p>
                                </div>
                              )
                            })}
                          </div>
                        )}
                      </TableCell>

                      {showGroupsCol ? (
                        <TableCell className="whitespace-normal align-middle">
                          {newAPI ? (
                            (item.sales_groups ?? []).length > 0 ? (
                              <div className="flex flex-wrap items-center gap-1">
                                {(item.sales_groups ?? []).map((g) => (
                                  <span
                                    key={g}
                                    className="inline-flex items-center rounded bg-muted/65 px-2 py-0.5 text-xs text-foreground"
                                  >
                                    {g}
                                  </span>
                                ))}
                              </div>
                            ) : (
                              <span className="text-sm text-muted-foreground">—</span>
                            )
                          ) : (item.linked_accounts ?? []).length === 0 ? (
                            <span className="text-sm text-muted-foreground">—</span>
                          ) : (
                            <div className="space-y-1">
                              {(item.linked_accounts ?? []).map((acc) => (
                                <div key={acc.id} className="flex flex-wrap items-center gap-1.5">
                                  {(acc.groups ?? []).map((g) => (
                                    <span
                                      key={g.id}
                                      className="inline-flex items-center gap-1 whitespace-nowrap rounded bg-muted/65 px-2 py-0.5 text-xs text-foreground"
                                    >
                                      <span>{g.name}</span>
                                      <span className="font-mono text-muted-foreground tabular-nums">
                                        ×{formatRatio(g.rate_multiplier)}
                                      </span>
                                    </span>
                                  ))}
                                  {selectedChannelID != null ? (
                                    <AccountGroupsPopover
                                      channelId={selectedChannelID}
                                      account={acc}
                                      allGroups={sub2Groups}
                                      canWrite={Boolean(workspace?.can_write)}
                                      writeDisabledReason={workspace?.write_disabled_reason}
                                      onUpdated={onReloadWorkspace}
                                    />
                                  ) : null}
                                </div>
                              ))}
                            </div>
                          )}
                        </TableCell>
                      ) : null}

                      <TableCell className="pr-4 text-right align-middle">
                        <div className="inline-flex items-center justify-end gap-0.5">
                          <Button
                            type="button"
                            size="icon"
                            variant="ghost"
                            className="size-7 text-muted-foreground hover:text-foreground"
                            title="侧栏速览（支持 [ / ] 连续翻阅）"
                            aria-label={`查看密钥 ${item.name} 详情`}
                            onClick={() => setInspectedKeyID(item.id)}
                          >
                            <PanelRightOpen className="size-3.5" />
                          </Button>
                          {newAPI && onOpenNewAPILink ? (
                            <Button
                              type="button"
                              size="sm"
                              variant="ghost"
                              className={cn(
                                "h-7 gap-1 px-2 text-xs",
                                (item.linked_channel_ids?.length ?? 0) === 0
                                  ? "text-brand hover:bg-brand/10 hover:text-brand"
                                  : "text-muted-foreground hover:text-foreground",
                              )}
                              title="关联已有 NewAPI 渠道或一键推送新建渠道"
                              onClick={() => onOpenNewAPILink(item)}
                            >
                              <Link2 className="size-3.5" />
                              关联
                            </Button>
                          ) : null}
                          {!newAPI && !item.synced_to_sub2api ? (
                            <Button
                              type="button"
                              size="sm"
                              variant="ghost"
                              className="h-7 gap-1 px-2 text-xs text-brand hover:bg-brand/10 hover:text-brand"
                              disabled={!workspace?.can_write}
                              title={workspace?.can_write ? "发送此密钥到我方 Sub2API" : workspace?.write_disabled_reason || "只读保护"}
                              onClick={() => onOpenSyncExisting(item)}
                            >
                              <Send className="size-3.5" />
                              发送
                            </Button>
                          ) : null}
                          <CopyButton
                            size="icon"
                            variant="ghost"
                            className="size-7"
                            title="复制完整密钥"
                            copiedTitle="已复制完整密钥"
                            ariaLabel="复制完整密钥"
                            onCopy={() => onCopyKey(item)}
                          />
                          <Button
                            type="button"
                            size="icon"
                            variant="ghost"
                            className="size-7 text-muted-foreground hover:text-foreground"
                            title="编辑上游密钥"
                            onClick={() => onOpenEdit(item)}
                          >
                            <Pencil className="size-3.5" />
                          </Button>
                          <Button
                            type="button"
                            size="icon"
                            variant="ghost"
                            className="size-7 text-muted-foreground hover:bg-danger/10 hover:text-danger"
                            title="删除密钥"
                            onClick={() => onOpenDelete(item)}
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
      {confirmDialog}

      <UiDrawer
        open={inspectedItem !== null}
        onOpenChange={(open) => {
          if (!open) setInspectedKeyID(null)
        }}
        title={inspectedItem ? inspectedItem.name : "密钥详情"}
        pager={
          inspectedItem
            ? {
                current: inspectedIndex + 1,
                total: filteredItems.length,
                prevLabel: "上一条",
                nextLabel: "下一条",
                hasPrev: inspectedIndex > 0,
                hasNext: inspectedIndex < filteredItems.length - 1,
              }
            : undefined
        }
        onPrev={() => {
          if (inspectedIndex > 0) setInspectedKeyID(filteredItems[inspectedIndex - 1].id)
        }}
        onNext={() => {
          if (inspectedIndex >= 0 && inspectedIndex < filteredItems.length - 1) {
            setInspectedKeyID(filteredItems[inspectedIndex + 1].id)
          }
        }}
        footer={
          inspectedItem ? (
            <div className="flex w-full flex-wrap items-center justify-between gap-2">
              <Button
                type="button"
                size="sm"
                variant="outline"
                className="border-danger/35 text-danger hover:bg-danger/10"
                onClick={() => {
                  const target = inspectedItem
                  setInspectedKeyID(null)
                  onOpenDelete(target)
                }}
              >
                <Trash2 className="mr-1.5 size-3.5" />
                删除密钥
              </Button>
              <div className="flex items-center gap-2">
                {!newAPI && !inspectedItem.synced_to_sub2api ? (
                  <Button
                    type="button"
                    size="sm"
                    variant="outline"
                    disabled={!workspace?.can_write}
                    onClick={() => {
                      const target = inspectedItem
                      setInspectedKeyID(null)
                      onOpenSyncExisting(target)
                    }}
                  >
                    <Send className="mr-1.5 size-3.5" />
                    发往 Sub2API
                  </Button>
                ) : null}
                <Button
                  type="button"
                  size="sm"
                  onClick={() => {
                    const target = inspectedItem
                    setInspectedKeyID(null)
                    onOpenEdit(target)
                  }}
                >
                  <Pencil className="mr-1.5 size-3.5" />
                  编辑密钥
                </Button>
              </div>
            </div>
          ) : undefined
        }
      >
        {inspectedItem ? (() => {
          const dMeta = statusDotMeta(inspectedItem.status)
          const dGroup =
            inspectedItem.group_name ||
            inspectedItem.group ||
            (inspectedItem.group_id != null ? `#${inspectedItem.group_id}` : "—")
          const dSecret = revealedKeys[inspectedItem.id]
          const dRevealing = revealingID === inspectedItem.id
          return (
            <div className="space-y-4 text-xs">
              <div className="flex flex-wrap items-center gap-2">
                <UiBadge
                  variant="dot"
                  tone={
                    inspectedItem.status === "active"
                      ? "success"
                      : dMeta.dotCls.includes("warning")
                        ? "warning"
                        : "neutral"
                  }
                >
                  {dMeta.label}
                </UiBadge>
                {inspectedItem.group_ratio > 0 ? (
                  <UiBadge variant="quiet" mono>
                    倍率 {formatRatio(inspectedItem.group_ratio)}×
                  </UiBadge>
                ) : null}
                {inspectedItem.dual_gateway_shared ? (
                  <UiBadge variant="dot" tone="warning">
                    双主站共用
                  </UiBadge>
                ) : null}
              </div>

              <div className="space-y-1.5 rounded-lg border border-border/75 bg-muted/20 p-3">
                <div className="flex items-center justify-between gap-2 text-muted-foreground">
                  <span>密钥值</span>
                  <div className="flex items-center gap-1">
                    <Button
                      type="button"
                      size="sm"
                      variant="ghost"
                      className="h-6 px-2 text-xs"
                      disabled={dRevealing}
                      onClick={() => onToggleReveal(inspectedItem)}
                    >
                      {dRevealing ? <Loader2 className="mr-1 size-3 animate-spin" /> : dSecret ? <EyeOff className="mr-1 size-3" /> : <Eye className="mr-1 size-3" />}
                      {dSecret ? "隐藏" : "显示"}
                    </Button>
                    <CopyButton
                      size="icon"
                      variant="ghost"
                      className="size-6"
                      title="复制完整密钥"
                      copiedTitle="已复制完整密钥"
                      ariaLabel="复制完整密钥"
                      onCopy={() => onCopyKey(inspectedItem)}
                    />
                  </div>
                </div>
                <p className="break-all font-mono text-[13px] text-foreground select-all">
                  {dSecret || maskDisplayKey(inspectedItem)}
                </p>
              </div>

              <dl className="grid grid-cols-2 gap-3 rounded-lg border border-border/75 p-3">
                <div>
                  <dt className="text-muted-foreground">上游分组</dt>
                  <dd className="mt-1 font-medium text-foreground">{dGroup}</dd>
                </div>
                <div>
                  <dt className="text-muted-foreground">额度与到期</dt>
                  <dd className="mt-1 font-medium text-foreground tabular-nums">{formatQuotaAndExpiry(inspectedItem)}</dd>
                </div>
                {inspectedItem.group_description ? (
                  <div className="col-span-2">
                    <dt className="text-muted-foreground">分组说明</dt>
                    <dd className="mt-1 text-foreground">{inspectedItem.group_description}</dd>
                  </div>
                ) : null}
              </dl>

              <div className="space-y-2 rounded-lg border border-border/75 p-3">
                <h4 className="font-medium text-foreground">
                  {newAPI ? "关联 NewAPI 渠道" : "关联 Sub2API 账号"}
                </h4>
                {newAPI ? (
                  (inspectedItem.linked_newapi_channels ?? []).length > 0 ? (
                    <div className="space-y-1.5">
                      {(inspectedItem.linked_newapi_channels ?? []).map((lc) => (
                        <div key={lc.id} className="flex items-center justify-between gap-2 rounded bg-muted/40 px-2.5 py-1.5">
                          <span className="font-mono text-foreground">#{lc.id} {lc.name}</span>
                          {lc.match_source ? <span className="text-muted-foreground">{lc.match_source}</span> : null}
                        </div>
                      ))}
                    </div>
                  ) : (
                    <p className="text-muted-foreground">尚未关联 NewAPI 渠道</p>
                  )
                ) : (inspectedItem.linked_accounts ?? []).length > 0 ? (
                  <div className="space-y-2">
                    {(inspectedItem.linked_accounts ?? []).map((acc) => (
                      <div key={acc.id} className="space-y-1 rounded bg-muted/40 px-2.5 py-2">
                        <div className="flex items-center justify-between gap-2">
                          <span className="font-medium text-foreground">#{acc.id} {acc.name}</span>
                          <span className="text-muted-foreground">{acc.platform}</span>
                        </div>
                        {(acc.groups ?? []).length > 0 ? (
                          <div className="flex flex-wrap gap-1">
                            {(acc.groups ?? []).map((g) => (
                              <span key={g.id} className="rounded bg-background/80 px-1.5 py-0.5 text-[11px] text-foreground">
                                {g.name} ×{formatRatio(g.rate_multiplier)}
                              </span>
                            ))}
                          </div>
                        ) : null}
                      </div>
                    ))}
                  </div>
                ) : (
                  <p className="text-muted-foreground">尚未接入 Sub2API</p>
                )}
              </div>

              <p className="text-xs text-muted-foreground">
                快捷键：<kbd className="rounded border border-border px-1 py-0.5 font-mono text-[11px]">[</kbd> 上一条 ·{" "}
                <kbd className="rounded border border-border px-1 py-0.5 font-mono text-[11px]">]</kbd> 下一条 · 筛选条件保持不变
              </p>
            </div>
          )
        })() : null}
      </UiDrawer>

      <Dialog open={fillDialogOpen} onOpenChange={(next) => !fillSubmitting && setFillDialogOpen(next)}>
        <DialogContent stickyLayout className="max-h-[88vh] sm:max-w-lg">
          <DialogHeader className="shrink-0 border-b border-border/70 px-4 py-3.5 sm:px-6">
            <DialogTitle>补齐缺 Key 分组（{fillPreviewGroups.length} 组）</DialogTitle>
            <DialogDescription>
              为以下上游新分组自动创建密钥，并可一步推送到我方 Sub2API 销售分组。
            </DialogDescription>
          </DialogHeader>
          <DialogBody className="space-y-3 text-xs">
            <div className="flex flex-wrap gap-1.5 ops-radius border border-border bg-muted/20 p-2.5">
              {fillPreviewGroups.map((g) => (
                <UiBadge key={g} variant="quiet" mono>
                  {g}
                </UiBadge>
              ))}
            </div>

            <div className="flex items-center justify-between ops-radius border border-border px-3 py-2">
              <div>
                <p className="font-medium text-foreground">补建后同时推送到 Sub2API</p>
                <p className="ops-text-2xs text-muted-foreground">
                  自动读取新 Key 明文写入我方 Sub2API 并挂载所选分组
                </p>
              </div>
              <Switch checked={fillPushSub2} onCheckedChange={setFillPushSub2} disabled={fillSubmitting} />
            </div>

            {fillPushSub2 ? (
              <div className="space-y-3 ops-radius border border-border bg-muted/15 p-3">
                <div className="space-y-1">
                  <Label htmlFor="fill-sub2-platform">目标平台</Label>
                  <Select
                    value={fillPlatform}
                    onValueChange={(v) => {
                      setFillPlatform(v)
                      setFillGroupIDs([])
                    }}
                    disabled={fillSubmitting}
                  >
                    <SelectTrigger id="fill-sub2-platform" className="h-8 text-xs">
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      <SelectItem value="auto">按上游分组自动识别</SelectItem>
                      {PLATFORM_OPTIONS.map((p) => (
                        <SelectItem key={p.value} value={p.value}>
                          {p.label}
                        </SelectItem>
                      ))}
                    </SelectContent>
                  </Select>
                </div>

                <div className="space-y-1.5">
                  <div className="flex items-center justify-between gap-2">
                    <Label>挂载我方 Sub2API 分组</Label>
                    <InlineLocalGroupCreator
                      defaultPlatform={fillPlatform}
                      canWrite={Boolean(workspace?.can_write)}
                      disabled={fillSubmitting}
                      onCreated={async (created) => {
                        await onReloadWorkspace()
                        if (created.id > 0) {
                          setFillGroupIDs((prev) => (prev.includes(created.id) ? prev : [...prev, created.id]))
                        }
                      }}
                    />
                  </div>
                  <div className="grid max-h-36 grid-cols-2 gap-1.5 overflow-y-auto ops-radius border border-border bg-background p-2">
                    {fillCandidateGroups.length === 0 ? (
                      <span className="col-span-2 py-2 text-center text-muted-foreground">
                        暂无可选分组，可点上方「新建本地分组」
                      </span>
                    ) : (
                      fillCandidateGroups.map((g) => (
                        <label key={g.id} className="flex cursor-pointer items-center gap-2 rounded px-1.5 py-1 hover:bg-[var(--ops-state-hover)]">
                          <Checkbox
                            checked={fillGroupIDs.includes(g.id)}
                            onCheckedChange={(v) =>
                              setFillGroupIDs((prev) =>
                                v === true ? (prev.includes(g.id) ? prev : [...prev, g.id]) : prev.filter((id) => id !== g.id),
                              )
                            }
                          />
                          <span className="truncate">{g.name}</span>
                          {fillPlatform === "auto" ? (
                            <span className="ml-auto text-[11px] text-muted-foreground">{g.platform}</span>
                          ) : null}
                        </label>
                      ))
                    )}
                  </div>
                </div>

                <details className="ops-radius border border-border/75 bg-background/60 px-2.5 py-2">
                  <summary className="cursor-pointer select-none ops-text-2xs font-medium text-muted-foreground hover:text-foreground">
                    高级参数：并发 {fillConcurrency} · 优先级 {fillPriority} · {fillBaseURL.trim() ? `Base URL ${fillBaseURL.trim()}` : "Base URL 自动继承"}
                  </summary>
                  <div className="mt-2.5 space-y-2.5 border-t border-border/60 pt-2.5">
                    <div className="space-y-1">
                      <Label htmlFor="fill-sub2-url">上游 Base URL（留空自动继承）</Label>
                      <Input
                        id="fill-sub2-url"
                        className="h-8 text-xs"
                        value={fillBaseURL}
                        onChange={(e) => setFillBaseURL(e.target.value)}
                        placeholder="留空按渠道站点根地址原样写入"
                        disabled={fillSubmitting}
                      />
                    </div>
                    <div className="grid grid-cols-2 gap-2">
                      <div className="space-y-1">
                        <Label htmlFor="fill-sub2-conc">并发</Label>
                        <Input
                          id="fill-sub2-conc"
                          className="h-8 text-xs"
                          value={fillConcurrency}
                          onChange={(e) => setFillConcurrency(e.target.value)}
                          disabled={fillSubmitting}
                        />
                      </div>
                      <div className="space-y-1">
                        <Label htmlFor="fill-sub2-prio">优先级</Label>
                        <Input
                          id="fill-sub2-prio"
                          className="h-8 text-xs"
                          value={fillPriority}
                          onChange={(e) => setFillPriority(e.target.value)}
                          disabled={fillSubmitting}
                        />
                      </div>
                    </div>
                    <label className="flex cursor-pointer items-center gap-2 ops-text-2xs text-muted-foreground">
                      <Checkbox
                        checked={fillConfirmMixed}
                        onCheckedChange={(v) => setFillConfirmMixed(v === true)}
                        disabled={fillSubmitting}
                      />
                      <span>允许在已有其他上游渠道的分组内新建账号（混合渠道确认）</span>
                    </label>
                  </div>
                </details>
              </div>
            ) : null}
          </DialogBody>
          <DialogFooter className="shrink-0 border-t border-border/70 px-4 py-3 sm:px-6">
            <Button type="button" size="sm" variant="outline" disabled={fillSubmitting} onClick={() => setFillDialogOpen(false)}>
              取消
            </Button>
            <Button type="button" size="sm" disabled={fillSubmitting} onClick={() => void submitFillMissing()}>
              {fillSubmitting ? <Loader2 className="mr-1.5 size-3.5 animate-spin" /> : <Send className="mr-1.5 size-3.5" />}
              {fillPushSub2 ? "补建 Key 并推送 Sub2API" : "仅在上游补建 Key"}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </Card>
  )
}
