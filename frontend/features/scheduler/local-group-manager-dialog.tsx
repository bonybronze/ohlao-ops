"use client"

import { useEffect, useMemo, useRef, useState } from "react"
import { Pencil, Plus, RefreshCw, Trash2 } from "lucide-react"
import { toast } from "sonner"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { useConfirm } from "@/components/ui/confirm-dialog"
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog"
import { Input } from "@/components/ui/input"
import { Label } from "@/components/ui/label"
import { PlatformBadge } from "@/components/ui/platform-badge"
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select"
import { PLATFORM_OPTIONS } from "@/features/channel-keys/shared"
import { apiFetch } from "@/lib/api"
import type { LocalSub2APIGroup, OHLaoSchedulerAccount } from "@/lib/api-types"

interface LocalGroupManagerDialogProps {
  open: boolean
  onOpenChange: (open: boolean) => void
  canWrite: boolean
  accounts: OHLaoSchedulerAccount[]
  onChanged?: () => void | Promise<void>
}

interface GroupDraft {
  id?: number
  name: string
  description: string
  platform: string
  rate_multiplier: string
  status: string
}

const EMPTY_DRAFT: GroupDraft = {
  name: "",
  description: "",
  platform: "openai",
  rate_multiplier: "1",
  status: "active",
}

const STATUS_OPTIONS = [
  { value: "active", label: "active（启用）" },
  { value: "inactive", label: "inactive（停用）" },
  { value: "disabled", label: "disabled（禁用）" },
]

export function LocalGroupManagerDialog({
  open,
  onOpenChange,
  canWrite,
  accounts,
  onChanged,
}: LocalGroupManagerDialogProps) {
  const [groups, setGroups] = useState<LocalSub2APIGroup[]>([])
  const [loading, setLoading] = useState(false)
  const [saving, setSaving] = useState(false)
  const [deletingID, setDeletingID] = useState<number | null>(null)
  const [draft, setDraft] = useState<GroupDraft>(EMPTY_DRAFT)
  const [searchQuery, setSearchQuery] = useState("")
  const [platformFilter, setPlatformFilter] = useState("all")
  const mountedRef = useRef(true)
  const { confirm, dialog: confirmDialog } = useConfirm()

  const filteredGroups = useMemo(() => {
    const q = searchQuery.trim().toLowerCase()
    return groups.filter((g) => {
      if (platformFilter !== "all" && (g.platform || "").toLowerCase() !== platformFilter) {
        return false
      }
      if (!q) return true
      return `${g.id} ${g.name} ${g.platform || ""} ${g.description || ""}`.toLowerCase().includes(q)
    })
  }, [groups, platformFilter, searchQuery])

  useEffect(() => {
    mountedRef.current = true
    return () => {
      mountedRef.current = false
    }
  }, [])

  const accountCountByGroupID = useMemo(() => {
    const counts = new Map<number, number>()
    for (const acc of accounts) {
      const seen = new Set<number>()
      for (const gr of acc.group_rates ?? []) {
        const gid = gr.id
        if (typeof gid === "number" && gid > 0 && !seen.has(gid)) {
          seen.add(gid)
          counts.set(gid, (counts.get(gid) ?? 0) + 1)
        }
      }
    }
    return counts
  }, [accounts])

  const platformOptions = useMemo(() => {
    const known = new Set<string>(PLATFORM_OPTIONS.map((p) => p.value))
    const list: Array<{ value: string; label: string }> = PLATFORM_OPTIONS.map((p) => ({
      value: p.value,
      label: p.label,
    }))
    if (draft.platform && !known.has(draft.platform)) {
      list.push({ value: draft.platform, label: draft.platform })
    }
    return list
  }, [draft.platform])

  async function loadGroups() {
    setLoading(true)
    try {
      const rows = await apiFetch<LocalSub2APIGroup[]>("/ohlao/groups")
      if (mountedRef.current) {
        setGroups(Array.isArray(rows) ? rows : [])
      }
    } catch (err) {
      if (mountedRef.current) {
        toast.error(err instanceof Error ? err.message : "读取本地分组失败")
      }
    } finally {
      if (mountedRef.current) {
        setLoading(false)
      }
    }
  }

  useEffect(() => {
    if (open) {
      void loadGroups()
    } else {
      setDraft(EMPTY_DRAFT)
      setSearchQuery("")
      setPlatformFilter("all")
    }
  }, [open])

  async function saveGroup() {
    if (!canWrite) {
      toast.error("当前处于只读保护模式，无法修改本地分组")
      return
    }
    const name = draft.name.trim()
    const rawRate = draft.rate_multiplier.trim()
    const rateMultiplier = Number(rawRate)
    if (!name) {
      toast.error("请输入分组名称")
      return
    }
    if (rawRate === "" || !Number.isFinite(rateMultiplier) || rateMultiplier < 0) {
      toast.error("请输入有效的分组倍率（必须大于等于 0）")
      return
    }
    setSaving(true)
    try {
      const payload: Record<string, unknown> = {
        name,
        description: draft.description.trim(),
        rate_multiplier: rateMultiplier,
        status: draft.status,
      }
      if (draft.platform.trim()) {
        payload.platform = draft.platform.trim()
      }
      if (draft.id) {
        await apiFetch(`/ohlao/groups/${draft.id}`, { method: "PUT", body: JSON.stringify(payload) })
        toast.success(`本地分组「${name}」已更新`)
      } else {
        await apiFetch("/ohlao/groups", { method: "POST", body: JSON.stringify(payload) })
        toast.success(`本地分组「${name}」已创建`)
      }
      setDraft(EMPTY_DRAFT)
      await loadGroups()
      await onChanged?.()
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "保存本地分组失败")
    } finally {
      if (mountedRef.current) {
        setSaving(false)
      }
    }
  }

  async function deleteGroup(group: LocalSub2APIGroup) {
    if (!canWrite) {
      toast.error("当前处于只读保护模式，无法删除本地分组")
      return
    }
    const boundCount = accountCountByGroupID.get(group.id) ?? 0
    if (boundCount > 0) {
      toast.warning(`分组「${group.name}」下仍有 ${boundCount} 个账号，请先在「管理账号」中移出后再删除`)
      return
    }
    const ok = await confirm({
      title: `确认删除本地分组「${group.name}」？`,
      description: `分组 #${group.id} 删除后不可恢复。删除前已核对当前分组下无挂靠账号。`,
      confirmLabel: "确认删除",
      destructive: true,
    })
    if (!ok) return
    setDeletingID(group.id)
    try {
      await apiFetch(`/ohlao/groups/${group.id}`, { method: "DELETE" })
      toast.success(`本地分组「${group.name}」已删除`)
      if (draft.id === group.id) setDraft(EMPTY_DRAFT)
      await loadGroups()
      await onChanged?.()
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "删除本地分组失败")
    } finally {
      if (mountedRef.current) {
        setDeletingID(null)
      }
    }
  }

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="max-h-[88vh] overflow-y-auto sm:max-w-3xl">
        <DialogHeader>
          <DialogTitle>本地 Sub2API 分组管理</DialogTitle>
          <DialogDescription>
            在 OPS 中直接查询、新建、修改名称/倍率/状态及删除本地销售分组。“未分组”不是本地分组实体，只代表尚未加入任何启用分组的账号，请到分组运营的“未分组”卡片处理。
          </DialogDescription>
        </DialogHeader>

        {!canWrite ? (
          <p className="rounded-[var(--ui-radius)] border border-warning/35 bg-warning/10 px-3 py-2 text-xs text-warning">
            当前处于只读保护模式，仅支持查看分组列表。
          </p>
        ) : null}

        <fieldset
          disabled={!canWrite || saving}
          className="grid gap-3 rounded-[var(--ui-radius)] border border-border bg-muted/20 p-3 sm:grid-cols-2"
        >
          <div className="space-y-1">
            <Label htmlFor="lg-name">分组名称</Label>
            <Input
              id="lg-name"
              className="h-8 text-xs"
              value={draft.name}
              onChange={(e) => setDraft({ ...draft, name: e.target.value })}
              placeholder="新建或修改后的分组名"
            />
          </div>
          <div className="space-y-1">
            <Label htmlFor="lg-rate">分组倍率</Label>
            <Input
              id="lg-rate"
              className="h-8 text-xs"
              type="number"
              step="0.001"
              min={0}
              value={draft.rate_multiplier}
              onChange={(e) => setDraft({ ...draft, rate_multiplier: e.target.value })}
            />
          </div>
          <div className="space-y-1">
            <Label htmlFor="lg-platform">平台</Label>
            <Select value={draft.platform} onValueChange={(platform) => setDraft({ ...draft, platform })}>
              <SelectTrigger id="lg-platform" className="h-8 text-xs">
                <SelectValue placeholder="选择平台" />
              </SelectTrigger>
              <SelectContent>
                {platformOptions.map((opt) => (
                  <SelectItem key={opt.value} value={opt.value}>
                    {opt.label}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </div>
          <div className="space-y-1">
            <Label htmlFor="lg-status">状态</Label>
            <Select value={draft.status} onValueChange={(status) => setDraft({ ...draft, status })}>
              <SelectTrigger id="lg-status" className="h-8 text-xs">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                {STATUS_OPTIONS.map((opt) => (
                  <SelectItem key={opt.value} value={opt.value}>
                    {opt.label}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </div>
          <div className="space-y-1 sm:col-span-2">
            <Label htmlFor="lg-desc">描述（可选）</Label>
            <Input
              id="lg-desc"
              className="h-8 text-xs"
              value={draft.description}
              onChange={(e) => setDraft({ ...draft, description: e.target.value })}
              placeholder="分组用途说明"
            />
          </div>
          <div className="flex gap-2 sm:col-span-2">
            <Button type="button" size="sm" className="gap-1.5" disabled={!canWrite || saving} onClick={() => void saveGroup()}>
              {draft.id ? <Pencil className="size-3.5" /> : <Plus className="size-3.5" />}
              {draft.id ? `保存修改 #${draft.id}` : "新建本地分组"}
            </Button>
            {draft.id ? (
              <Button type="button" size="sm" variant="outline" disabled={saving} onClick={() => setDraft(EMPTY_DRAFT)}>
                取消编辑
              </Button>
            ) : null}
          </div>
        </fieldset>

        <div className="flex flex-wrap items-center gap-2">
          <Input
            value={searchQuery}
            onChange={(e) => setSearchQuery(e.target.value)}
            placeholder="搜索分组名 / ID / 描述…"
            className="h-8 min-w-[160px] flex-1 text-xs"
          />
          <Select value={platformFilter} onValueChange={setPlatformFilter}>
            <SelectTrigger className="h-8 w-32 text-xs" aria-label="按平台筛选本地分组">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value="all">全部平台</SelectItem>
              {PLATFORM_OPTIONS.map((opt) => (
                <SelectItem key={opt.value} value={opt.value}>
                  {opt.label}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
          <span className="text-xs text-muted-foreground tabular-nums">
            {filteredGroups.length}/{groups.length}
          </span>
          <Button
            type="button"
            size="sm"
            variant="outline"
            className="h-8 gap-1.5 text-xs"
            disabled={loading}
            onClick={() => void loadGroups()}
          >
            <RefreshCw className={loading ? "size-3.5 animate-spin" : "size-3.5"} />
            刷新
          </Button>
        </div>

        <div className="max-h-72 overflow-y-auto rounded-[var(--ui-radius)] border border-border">
          {loading ? (
            <div className="p-4 text-center text-xs text-muted-foreground">加载本地分组…</div>
          ) : filteredGroups.length === 0 ? (
            <div className="p-4 text-center text-xs text-muted-foreground">
              {groups.length === 0 ? "暂无本地分组" : "没有匹配当前筛选条件的本地分组"}
            </div>
          ) : (
            <div className="divide-y divide-border">
              {filteredGroups.map((g) => {
                const boundCount = accountCountByGroupID.get(g.id) ?? 0
                return (
                  <div key={g.id} className="flex items-center gap-2 px-3 py-2 text-xs">
                    <div className="min-w-0 flex-1">
                      <div className="flex flex-wrap items-center gap-1.5 font-medium">
                        <span className="truncate">{g.name}</span>
                        <span className="text-muted-foreground">#{g.id}</span>
                        <PlatformBadge platform={g.platform} compact />
                        <Badge variant="outline" className="h-4 px-1.5 text-[10px] font-normal">
                          {boundCount} 账号
                        </Badge>
                      </div>
                      <div className="truncate text-[11px] text-muted-foreground">
                        {g.platform || "-"} · ×{g.rate_multiplier} · {g.status || "-"}
                        {g.description ? ` · ${g.description}` : ""}
                      </div>
                    </div>
                    <Button
                      type="button"
                      size="sm"
                      variant="outline"
                      className="h-7 gap-1 px-2 text-xs"
                      disabled={!canWrite}
                      onClick={() =>
                        setDraft({
                          id: g.id,
                          name: g.name,
                          description: g.description || "",
                          platform: g.platform || "",
                          rate_multiplier: String(g.rate_multiplier),
                          status: g.status || "active",
                        })
                      }
                    >
                      <Pencil className="size-3" />
                      编辑
                    </Button>
                    <Button
                      type="button"
                      size="sm"
                      variant="outline"
                      className="h-7 gap-1 px-2 text-xs text-danger hover:bg-danger/10 hover:text-danger"
                      disabled={!canWrite || deletingID === g.id}
                      title={boundCount > 0 ? `组内仍有 ${boundCount} 个账号，请先移出` : "删除本地分组"}
                      onClick={() => void deleteGroup(g)}
                    >
                      <Trash2 className="size-3" />
                      删除
                    </Button>
                  </div>
                )
              })}
            </div>
          )}
        </div>
      </DialogContent>
      {confirmDialog}
    </Dialog>
  )
}
