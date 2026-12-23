"use client"

import { useEffect, useMemo, useState } from "react"
import { AlertTriangle, Loader2, Play, RefreshCw, Save } from "lucide-react"
import { toast } from "sonner"
import { Button } from "@/components/ui/button"
import { Checkbox } from "@/components/ui/checkbox"
import { useConfirm } from "@/components/ui/confirm-dialog"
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
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select"
import { Switch } from "@/components/ui/switch"
import { apiFetch } from "@/lib/api"
import type {
  ChannelGroupSyncPolicy,
  ChannelGroupSyncPolicyInput,
  ChannelGroupSyncResult,
  ChannelKeyWorkspaceResponse,
} from "@/lib/api-types"
import { formatRatio } from "@/lib/format"
import { InlineLocalGroupCreator } from "@/features/channel-keys/inline-local-group-creator"
import { PLATFORM_OPTIONS } from "@/features/channel-keys/shared"
import { cn } from "@/lib/utils"

interface GroupSyncDialogProps {
  open: boolean
  onOpenChange: (open: boolean) => void
  channelID: number | null
  channelName: string
  workspace: ChannelKeyWorkspaceResponse | null
  onApplied: () => void | Promise<void>
}

const DEFAULT_FORM: ChannelGroupSyncPolicyInput = {
  enabled: false,
  mode: "observe",
  group_pattern: "",
  group_names: [],
  interval_minutes: 0,
  auto_rename_keys: false,
  auto_cleanup_stale_accounts: false,
  platform: "auto",
  base_url: "",
  group_ids: [],
  priority: 10,
  concurrency: 10,
  key_prefix: "",
  confirm_mixed_channel_risk: false,
  auto_delete_orphan_keys: false,
}

function parseGroupNamesInput(raw: string): string[] {
  const seen = new Set<string>()
  const out: string[] = []
  for (const part of raw.split(/[,，]/)) {
    const trimmed = part.trim()
    if (!trimmed) continue
    const key = trimmed.toLowerCase()
    if (seen.has(key)) continue
    seen.add(key)
    out.push(trimmed)
  }
  return out
}

function formFromPolicy(policy: ChannelGroupSyncPolicy): ChannelGroupSyncPolicyInput {
  const priority = typeof policy.priority === "number" && Number.isFinite(policy.priority) ? policy.priority : 10
  const concurrency =
    typeof policy.concurrency === "number" && Number.isFinite(policy.concurrency) && policy.concurrency > 0
      ? policy.concurrency
      : 10
  const intervalMinutes =
    typeof policy.interval_minutes === "number" && Number.isFinite(policy.interval_minutes) && policy.interval_minutes >= 0
      ? Math.min(1440, Math.floor(policy.interval_minutes))
      : 0
  return {
    enabled: Boolean(policy.enabled),
    mode: policy.mode === "apply" ? "apply" : "observe",
    group_pattern: policy.group_pattern || "",
    group_names: Array.isArray(policy.group_names) ? policy.group_names : [],
    interval_minutes: intervalMinutes,
    auto_rename_keys: Boolean(policy.auto_rename_keys),
    auto_cleanup_stale_accounts: Boolean(policy.auto_cleanup_stale_accounts),
    platform: policy.platform || "auto",
    base_url: policy.base_url || "",
    group_ids: Array.isArray(policy.group_ids) ? policy.group_ids : [],
    priority,
    concurrency,
    key_prefix: policy.key_prefix ?? "",
    confirm_mixed_channel_risk: Boolean(policy.confirm_mixed_channel_risk),
    auto_delete_orphan_keys: false,
  }
}

const STATUS_LABEL: Record<string, string> = {
  planned: "待执行",
  provisioned: "已接入",
  orphan_key: "孤儿密钥",
  deleted: "已清理",
  skipped: "已跳过",
  failed: "失败",
}

export function ChannelGroupSyncDialog({
  open,
  onOpenChange,
  channelID,
  channelName,
  workspace,
  onApplied,
}: GroupSyncDialogProps) {
  const [form, setForm] = useState<ChannelGroupSyncPolicyInput>(DEFAULT_FORM)
  const [groupNamesText, setGroupNamesText] = useState("")
  const [loading, setLoading] = useState(false)
  const [saving, setSaving] = useState(false)
  const [running, setRunning] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const [result, setResult] = useState<ChannelGroupSyncResult | null>(null)
  const { confirm, dialog: confirmDialog } = useConfirm()
  const canWrite = Boolean(workspace?.can_write)

  useEffect(() => {
    if (!open || !channelID) return
    let cancelled = false
    setLoading(true)
    setError(null)
    setResult(null)
    void apiFetch<ChannelGroupSyncPolicy>(`/channels/${channelID}/group-sync-policy`)
      .then((policy) => {
        if (cancelled) return
        const nextForm = formFromPolicy(policy)
        setForm(nextForm)
        setGroupNamesText((nextForm.group_names ?? []).join(", "))
        setResult(policy.last_result ?? null)
      })
      .catch((err: Error) => {
        if (!cancelled) setError(err.message || "加载分组自动接入策略失败")
      })
      .finally(() => {
        if (!cancelled) setLoading(false)
      })
    return () => {
      cancelled = true
    }
  }, [open, channelID])

  const candidateGroups = useMemo(() => {
    const all = workspace?.sub2api_groups ?? []
    if (form.platform === "auto") return all
    return all.filter((g) => g.platform.toLowerCase() === form.platform.toLowerCase())
  }, [workspace, form.platform])

  const upstreamGroups = useMemo(() => workspace?.upstream_groups ?? [], [workspace])
  const selectedUpstreamNames = useMemo(() => parseGroupNamesInput(groupNamesText), [groupNamesText])
  const selectedUpstreamSet = useMemo(
    () => new Set(selectedUpstreamNames.map((n) => n.toLowerCase())),
    [selectedUpstreamNames],
  )
  const extraSelectedUpstreamNames = useMemo(() => {
    const known = new Set(upstreamGroups.map((g) => g.name.toLowerCase()))
    return selectedUpstreamNames.filter((n) => !known.has(n.toLowerCase()))
  }, [selectedUpstreamNames, upstreamGroups])

  function setSelectedUpstreamList(names: string[]) {
    const deduped = parseGroupNamesInput(names.join(","))
    setGroupNamesText(deduped.join(", "))
  }

  function toggleUpstreamGroupName(name: string) {
    const key = name.toLowerCase()
    if (selectedUpstreamSet.has(key)) {
      setSelectedUpstreamList(selectedUpstreamNames.filter((n) => n.toLowerCase() !== key))
    } else {
      setSelectedUpstreamList([...selectedUpstreamNames, name])
    }
  }

  function buildPayload(): ChannelGroupSyncPolicyInput {
    const parsedPriority = Number(form.priority)
    const parsedConcurrency = Number(form.concurrency)
    const parsedInterval = Number(form.interval_minutes ?? 0)
    return {
      ...form,
      group_names: parseGroupNamesInput(groupNamesText),
      interval_minutes: Number.isFinite(parsedInterval) && parsedInterval >= 0 ? Math.min(1440, Math.floor(parsedInterval)) : 0,
      priority: Number.isFinite(parsedPriority) && parsedPriority >= 0 ? Math.min(1000, Math.floor(parsedPriority)) : 10,
      concurrency: Number.isFinite(parsedConcurrency) && parsedConcurrency > 0 ? Math.min(200, Math.floor(parsedConcurrency)) : 10,
      auto_delete_orphan_keys: false,
    }
  }

  async function persistPolicy(silent = false): Promise<boolean> {
    if (!channelID) return false
    setSaving(true)
    setError(null)
    try {
      const payload = buildPayload()
      const saved = await apiFetch<ChannelGroupSyncPolicy>(`/channels/${channelID}/group-sync-policy`, {
        method: "PUT",
        body: JSON.stringify(payload),
      })
      if (saved && typeof saved.channel_id === "number") {
        const nextForm = formFromPolicy(saved)
        setForm(nextForm)
        setGroupNamesText((nextForm.group_names ?? []).join(", "))
      }
      if (!silent) toast.success("分组自动接入策略已保存")
      return true
    } catch (err) {
      const msg = (err as Error).message || "保存失败"
      setError(msg)
      if (!silent) toast.error(msg)
      return false
    } finally {
      setSaving(false)
    }
  }

  async function runReconcile(apply: boolean) {
    if (!channelID) return
    if (apply && !canWrite) {
      toast.error(workspace?.write_disabled_reason || "当前处于只读保护模式，无法执行接入")
      return
    }
    if (apply) {
      const extras: string[] = []
      if (form.auto_rename_keys) extras.push("同步上游 Key 名及本地账号显示名")
      if (form.auto_cleanup_stale_accounts) extras.push("从 Sub2API 删除上游 Key 已不存在的 OPS 归属失效账号")
      const extraDesc = extras.length > 0 ? `同时将执行：${extras.join("；")}。` : ""
      const ok = await confirm({
        title: `确认在「${channelName}」立即执行分组自动接入？`,
        description: `将为缺少密钥的新分组创建 Key（已有未接入 Key 直接复用）并推送到选中的 Sub2API 销售分组。${extraDesc}`,
        confirmLabel: "立即执行",
        destructive: Boolean(form.auto_cleanup_stale_accounts),
      })
      if (!ok) return
    }
    setRunning(true)
    setError(null)
    try {
      let res: ChannelGroupSyncResult
      if (apply) {
        if (!(await persistPolicy(true))) return
        res = await apiFetch<ChannelGroupSyncResult>(`/channels/${channelID}/group-sync-policy/run`, {
          method: "POST",
        })
      } else {
        // Preview passes current unsaved form draft directly without mutating stored DB policy.
        res = await apiFetch<ChannelGroupSyncResult>(`/channels/${channelID}/group-sync-policy/preview`, {
          method: "POST",
          body: JSON.stringify(buildPayload()),
        })
      }
      const normalized: ChannelGroupSyncResult = {
        ...res,
        scanned_groups: res.scanned_groups ?? 0,
        covered_groups: res.covered_groups ?? 0,
        matched_groups: res.matched_groups ?? 0,
        new_groups: res.new_groups ?? 0,
        existing_unsynced_groups: res.existing_unsynced_groups ?? 0,
        orphan_keys: res.orphan_keys ?? 0,
        deleted_keys: res.deleted_keys ?? 0,
        provisioned: res.provisioned ?? 0,
        keys_renamed: res.keys_renamed ?? 0,
        accounts_renamed: res.accounts_renamed ?? 0,
        stale_accounts_deleted: res.stale_accounts_deleted ?? 0,
        failed: res.failed ?? 0,
        skipped: res.skipped ?? 0,
        warnings: Array.isArray(res.warnings) ? res.warnings : [],
        items: Array.isArray(res.items) ? res.items : [],
      }
      setResult(normalized)
      if (apply) {
        if (normalized.failed > 0) {
          toast.warning(`分组接入完成：成功 ${normalized.provisioned}，失败 ${normalized.failed}`)
        } else {
          toast.success(`分组接入完成：新接入 ${normalized.provisioned} 个分组`)
        }
        await onApplied()
      } else {
        toast.success(`预览完成：缺失分组 ${normalized.new_groups} 个，已有 Key 待接入 ${normalized.existing_unsynced_groups} 个`)
      }
    } catch (err) {
      const msg = (err as Error).message || "执行失败"
      setError(msg)
      toast.error(msg)
    } finally {
      setRunning(false)
    }
  }

  const busy = loading || saving || running

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="max-h-[88vh] overflow-y-auto sm:max-w-2xl">
        <DialogHeader>
          <DialogTitle>上游分组自动接入</DialogTitle>
          <DialogDescription>
            扫描渠道「{channelName}」的上游 API Key 分组，为新分组自动创建密钥（已有未接入密钥直接复用）并推送到选中的 Sub2API 销售分组。
          </DialogDescription>
        </DialogHeader>

        {loading ? (
          <div className="flex items-center justify-center py-8 text-xs text-muted-foreground">
            <Loader2 className="mr-2 size-4 animate-spin" /> 加载策略…
          </div>
        ) : (
          <div className="space-y-4">
            {error ? (
              <div className="flex items-start gap-2 rounded-[var(--ui-radius)] border border-danger/35 bg-danger/10 px-3 py-2 text-xs text-danger">
                <AlertTriangle className="mt-0.5 size-4 shrink-0" />
                <span>{error}</span>
              </div>
            ) : null}

            <fieldset disabled={busy} className="grid gap-3 rounded-[var(--ui-radius)] border border-border bg-muted/20 p-3 sm:grid-cols-2">
              <label className="flex cursor-pointer items-center gap-2 text-xs">
                <Switch
                  checked={form.enabled}
                  onCheckedChange={(enabled) => setForm((prev) => ({ ...prev, enabled }))}
                />
                <span>启用定时巡检（0 分钟 = 每个调度周期）</span>
              </label>
              <div className="space-y-1">
                <Label htmlFor="cgs-interval">巡检间隔（分钟，可选）</Label>
                <Input
                  id="cgs-interval"
                  className="h-8 text-xs"
                  type="number"
                  min={0}
                  max={1440}
                  value={form.interval_minutes ?? 0}
                  onChange={(e) => {
                    const raw = e.target.value
                    const num = raw === "" ? 0 : Number(raw)
                    setForm((prev) => ({
                      ...prev,
                      interval_minutes: Number.isFinite(num) ? Math.min(1440, Math.max(0, Math.floor(num))) : 0,
                    }))
                  }}
                  placeholder="0 = 每个周期；如 30 / 60"
                />
              </div>
              <div className="space-y-1">
                <Label htmlFor="cgs-mode">策略模式</Label>
                <Select
                  value={form.mode}
                  onValueChange={(mode) => setForm((prev) => ({ ...prev, mode: mode as "observe" | "apply" }))}
                >
                  <SelectTrigger id="cgs-mode" className="h-8 text-xs">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value="observe">仅观察（预览记录，不写主站）</SelectItem>
                    <SelectItem value="apply">自动执行（新建/复用 Key 并推送 Sub2API）</SelectItem>
                  </SelectContent>
                </Select>
              </div>
              <div className="space-y-1.5 sm:col-span-2">
                <div className="flex flex-wrap items-center justify-between gap-2">
                  <Label>
                    指定上游分组（{selectedUpstreamNames.length > 0 ? `已选 ${selectedUpstreamNames.length} 组` : "未指定 = 匹配全部"}）
                  </Label>
                  {upstreamGroups.length > 0 ? (
                    <div className="flex flex-wrap items-center gap-1">
                      <Button
                        type="button"
                        size="sm"
                        variant="ghost"
                        className="h-6 px-2 text-[11px]"
                        onClick={() =>
                          setSelectedUpstreamList(upstreamGroups.filter((g) => !g.covered).map((g) => g.name))
                        }
                      >
                        选缺失/待接入
                      </Button>
                      <Button
                        type="button"
                        size="sm"
                        variant="ghost"
                        className="h-6 px-2 text-[11px]"
                        onClick={() => setSelectedUpstreamList(upstreamGroups.map((g) => g.name))}
                      >
                        全选
                      </Button>
                      {selectedUpstreamNames.length > 0 ? (
                        <Button
                          type="button"
                          size="sm"
                          variant="ghost"
                          className="h-6 px-2 text-[11px] text-muted-foreground"
                          onClick={() => setGroupNamesText("")}
                        >
                          清空
                        </Button>
                      ) : null}
                    </div>
                  ) : null}
                </div>
                {upstreamGroups.length > 0 ? (
                  <div className="flex max-h-32 flex-wrap gap-1.5 overflow-y-auto rounded-[var(--ui-radius)] border border-border bg-background p-2">
                    {upstreamGroups.map((g) => {
                      const active = selectedUpstreamSet.has(g.name.toLowerCase())
                      const statusTag = g.covered ? "已覆盖" : (g.key_count ?? 0) > 0 ? "待接入" : "缺 Key"
                      return (
                        <button
                          key={g.name}
                          type="button"
                          onClick={() => toggleUpstreamGroupName(g.name)}
                          className={cn(
                            "inline-flex cursor-pointer items-center gap-1.5 rounded-full border px-2.5 py-1 text-[11px] transition-colors",
                            active
                              ? "border-brand bg-brand/12 font-medium text-brand"
                              : "border-border/80 bg-muted/25 text-foreground/85 hover:border-brand/40 hover:bg-muted/50",
                          )}
                        >
                          <span>{g.name}</span>
                          <span className="font-mono text-[10px] opacity-75">×{formatRatio(g.ratio)}</span>
                          <span
                            className={cn(
                              "rounded px-1 text-[10px]",
                              g.covered
                                ? "bg-success/12 text-success"
                                : (g.key_count ?? 0) > 0
                                  ? "bg-brand/12 text-brand"
                                  : "bg-warning/15 text-warning",
                            )}
                          >
                            {statusTag}
                          </span>
                        </button>
                      )
                    })}
                    {extraSelectedUpstreamNames.map((name) => (
                      <button
                        key={`extra-${name}`}
                        type="button"
                        onClick={() => toggleUpstreamGroupName(name)}
                        className="inline-flex cursor-pointer items-center gap-1 rounded-full border border-brand bg-brand/12 px-2.5 py-1 text-[11px] font-medium text-brand"
                        title="点击移除该已保存分组名"
                      >
                        <span>{name}</span>
                        <span className="text-[10px] opacity-70">×</span>
                      </button>
                    ))}
                  </div>
                ) : (
                  <Input
                    id="cgs-names"
                    className="h-8 text-xs"
                    value={groupNamesText}
                    onChange={(e) => setGroupNamesText(e.target.value)}
                    placeholder="留空匹配全部；例如 openai-vip, claude-pro"
                  />
                )}
              </div>

              <div className="space-y-1 sm:col-span-2">
                <Label htmlFor="cgs-platform">目标平台</Label>
                <Select
                  value={form.platform}
                  onValueChange={(platform) => setForm((prev) => ({ ...prev, platform, group_ids: [] }))}
                >
                  <SelectTrigger id="cgs-platform" className="h-8 text-xs">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value="auto">自动识别（按分组名推断）</SelectItem>
                    {PLATFORM_OPTIONS.map((p) => (
                      <SelectItem key={p.value} value={p.value}>
                        {p.label}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
              </div>

              <div className="space-y-1.5 sm:col-span-2">
                <div className="flex items-center justify-between gap-2">
                  <Label>挂载到我方 Sub2API 分组{form.platform === "auto" ? "（自动识别时展示全部可选组）" : `（${form.platform}）`}</Label>
                  <InlineLocalGroupCreator
                    defaultPlatform={form.platform}
                    canWrite={canWrite}
                    disabled={busy}
                    onCreated={async (created) => {
                      await onApplied()
                      if (created.id > 0) {
                        setForm((prev) => ({
                          ...prev,
                          group_ids: prev.group_ids.includes(created.id)
                            ? prev.group_ids
                            : [...prev.group_ids, created.id],
                        }))
                      }
                    }}
                  />
                </div>
                <div className="grid max-h-36 grid-cols-2 gap-1.5 overflow-y-auto rounded-[var(--ui-radius)] border border-border bg-background p-2">
                  {candidateGroups.length === 0 ? (
                    <span className="col-span-2 py-2 text-center text-xs text-muted-foreground">暂无可选分组，可点上方「新建本地分组」</span>
                  ) : (
                    candidateGroups.map((g) => {
                      const checked = form.group_ids.includes(g.id)
                      return (
                        <label key={g.id} className="flex cursor-pointer items-center gap-2 rounded px-1.5 py-1 text-xs hover:bg-muted/50">
                          <Checkbox
                            checked={checked}
                            onCheckedChange={(v) =>
                              setForm((prev) => ({
                                ...prev,
                                group_ids: v
                                  ? [...prev.group_ids, g.id]
                                  : prev.group_ids.filter((id) => id !== g.id),
                              }))
                            }
                          />
                          <span className="truncate">{g.name}</span>
                          <span className="ml-auto shrink-0 text-[10px] text-muted-foreground">{g.platform}</span>
                        </label>
                      )
                    })
                  )}
                </div>
              </div>

              <details className="rounded-[var(--ui-radius)] border border-border/75 bg-background/60 px-3 py-2 text-xs sm:col-span-2">
                <summary className="cursor-pointer select-none font-medium text-muted-foreground hover:text-foreground">
                  高级过滤与接入参数（正则过滤、Base URL、并发 {form.concurrency}、优先级 {form.priority}、Key 前缀）
                </summary>
                <div className="mt-2.5 grid gap-3 border-t border-border/60 pt-2.5 sm:grid-cols-2">
                  <div className="space-y-1">
                    <Label htmlFor="cgs-pattern">分组正则过滤（可选）</Label>
                    <Input
                      id="cgs-pattern"
                      className="h-8 text-xs"
                      value={form.group_pattern}
                      onChange={(e) => setForm((prev) => ({ ...prev, group_pattern: e.target.value }))}
                      placeholder="留空匹配全部，如 ^(gpt|claude)"
                    />
                  </div>
                  <div className="space-y-1">
                    <Label htmlFor="cgs-base-url">上游 Base URL（可选）</Label>
                    <Input
                      id="cgs-base-url"
                      className="h-8 text-xs"
                      value={form.base_url}
                      onChange={(e) => setForm((prev) => ({ ...prev, base_url: e.target.value }))}
                      placeholder="留空按站点地址原样写入（Sub2API 自动补齐 /v1）"
                    />
                  </div>
                  <div className="grid grid-cols-3 gap-2 sm:col-span-2">
                    <div className="space-y-1">
                      <Label htmlFor="cgs-priority">优先级</Label>
                      <Input
                        id="cgs-priority"
                        className="h-8 text-xs"
                        type="number"
                        min={0}
                        max={1000}
                        value={form.priority}
                        onChange={(e) => {
                          const raw = e.target.value
                          const num = raw === "" ? 0 : Number(raw)
                          setForm((prev) => ({ ...prev, priority: Number.isFinite(num) ? Math.min(1000, Math.max(0, num)) : 0 }))
                        }}
                      />
                    </div>
                    <div className="space-y-1">
                      <Label htmlFor="cgs-concurrency">并发</Label>
                      <Input
                        id="cgs-concurrency"
                        className="h-8 text-xs"
                        type="number"
                        min={1}
                        max={200}
                        value={form.concurrency}
                        onChange={(e) => {
                          const raw = e.target.value
                          const num = raw === "" ? 1 : Number(raw)
                          setForm((prev) => ({ ...prev, concurrency: Number.isFinite(num) ? Math.min(200, Math.max(1, num)) : 1 }))
                        }}
                      />
                    </div>
                    <div className="space-y-1">
                      <Label htmlFor="cgs-prefix">Key 名称前缀</Label>
                      <Input
                        id="cgs-prefix"
                        className="h-8 text-xs"
                        value={form.key_prefix}
                        onChange={(e) => setForm((prev) => ({ ...prev, key_prefix: e.target.value }))}
                        placeholder="留空 = 直接使用分组名"
                      />
                    </div>
                  </div>
                </div>
              </details>
              <label className="flex cursor-pointer items-center gap-2 text-xs sm:col-span-2">
                <Switch
                  checked={form.confirm_mixed_channel_risk}
                  onCheckedChange={(confirm_mixed_channel_risk) =>
                    setForm((prev) => ({ ...prev, confirm_mixed_channel_risk }))
                  }
                />
                <span>允许在已有其他上游渠道账号的我方分组内新建账号（混合渠道确认）</span>
              </label>
              <label className="flex cursor-pointer items-center gap-2 text-xs sm:col-span-2">
                <Switch
                  checked={Boolean(form.auto_rename_keys)}
                  onCheckedChange={(auto_rename_keys) =>
                    setForm((prev) => ({ ...prev, auto_rename_keys }))
                  }
                />
                <span>可选自动同步：上游 Key 名称与本地账号显示名跟随当前分组名</span>
              </label>
              <label className="flex cursor-pointer items-center gap-2 text-xs sm:col-span-2">
                <Switch
                  checked={Boolean(form.auto_cleanup_stale_accounts)}
                  onCheckedChange={(auto_cleanup_stale_accounts) =>
                    setForm((prev) => ({ ...prev, auto_cleanup_stale_accounts }))
                  }
                />
                <span>可选自动清理：从 Sub2API 删除上游 Key 已不存在的 OPS 归属失效账号</span>
              </label>
              <p className="text-[11px] text-muted-foreground sm:col-span-2">
                孤儿密钥（上游分组已删除的旧 Key）仅在结果中提示报警，自动同步不会强删；失效账号清理仅作用于带本渠道 ops_channel_id 归属标记的账号。
              </p>
            </fieldset>

            {result ? (
              <div className="space-y-2 rounded-[var(--ui-radius)] border border-border p-3 text-xs">
                <div className="flex flex-wrap items-center justify-between gap-2">
                  <span className="font-medium">
                    最近结果：扫描 {result.scanned_groups ?? 0} 组，已覆盖 {result.covered_groups ?? 0}，缺失 {result.new_groups ?? 0}，已有待接入 {result.existing_unsynced_groups ?? 0}，成功 {result.provisioned ?? 0}，改名 Key {result.keys_renamed ?? 0}/账号 {result.accounts_renamed ?? 0}，删失效账号 {result.stale_accounts_deleted ?? 0}，失败 {result.failed ?? 0}，孤儿 {result.orphan_keys ?? 0}
                  </span>
                  <span className="text-muted-foreground">{result.dry_run ? "预览" : "已执行"}</span>
                </div>
                {result.skipped_reason === "write_disabled" ? (
                  <p className="text-warning">写锁已开启，定时任务已跳过；请解除写锁后执行。</p>
                ) : null}
                {(result.warnings?.length ?? 0) > 0 ? (
                  <div className="space-y-1 rounded bg-warning/10 px-2.5 py-1.5 text-[11px] text-warning">
                    {(result.warnings ?? []).map((w, idx) => (
                      <p key={`warn-${idx}`}>{w}</p>
                    ))}
                  </div>
                ) : null}
                {(result.items?.length ?? 0) > 0 ? (
                  <div className="max-h-48 space-y-1 overflow-y-auto">
                    {(result.items ?? []).map((item, idx) => (
                      <div key={`${item.upstream_group_name}-${idx}`} className="flex items-start gap-2 rounded bg-muted/30 px-2 py-1">
                        <span className={cn(
                          "mt-0.5 shrink-0 rounded px-1.5 py-0.5 text-[10px]",
                          item.status === "provisioned" && "bg-success/15 text-success",
                          item.status === "deleted" && "bg-success/15 text-success",
                          item.status === "orphan_key" && "bg-warning/15 text-warning",
                          item.status === "failed" && "bg-danger/15 text-danger",
                          item.status === "skipped" && "bg-muted text-muted-foreground",
                          item.status === "planned" && "bg-primary/15 text-primary",
                        )}>
                          {STATUS_LABEL[item.status] || item.status}
                        </span>
                        <div className="min-w-0 flex-1">
                          <div className="truncate font-medium">{item.upstream_group_name}{item.ratio ? ` · 倍率 ${item.ratio}` : ""}</div>
                          <div className="truncate text-[11px] text-muted-foreground">
                            {item.status === "failed" || item.status === "skipped" || item.status === "orphan_key" || item.status === "deleted"
                              ? item.reason || item.key_name || ""
                              : `${item.key_name || ""}${item.sub2api_account_id ? ` → 账号 #${item.sub2api_account_id}` : ""}${item.reason ? ` · ${item.reason}` : ""}`}
                          </div>
                        </div>
                      </div>
                    ))}
                  </div>
                ) : null}
              </div>
            ) : null}
          </div>
        )}

        <DialogFooter className="gap-2 sm:gap-2">
          <Button type="button" variant="outline" size="sm" disabled={busy} onClick={() => void runReconcile(false)}>
            {running ? <Loader2 className="size-3.5 animate-spin" /> : <RefreshCw className="size-3.5" />}
            预览缺失分组
          </Button>
          <Button
            type="button"
            variant="outline"
            size="sm"
            disabled={busy}
            onClick={() => void persistPolicy(false)}
          >
            {saving ? <Loader2 className="size-3.5 animate-spin" /> : <Save className="size-3.5" />}
            保存策略
          </Button>
          <Button
            type="button"
            size="sm"
            disabled={busy || !canWrite}
            title={!canWrite ? workspace?.write_disabled_reason || "当前处于只读保护模式" : undefined}
            onClick={() => void runReconcile(true)}
          >
            {running ? <Loader2 className="size-3.5 animate-spin" /> : <Play className="size-3.5" />}
            立即执行一次
          </Button>
        </DialogFooter>
      </DialogContent>
      {confirmDialog}
    </Dialog>
  )
}
