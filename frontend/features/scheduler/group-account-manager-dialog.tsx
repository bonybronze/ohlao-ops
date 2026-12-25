"use client"

import { useEffect, useMemo, useState } from "react"
import { Activity, Loader2, RotateCcw, Trash2, UserMinus, UserPlus } from "lucide-react"
import { toast } from "sonner"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Checkbox } from "@/components/ui/checkbox"
import { useConfirm } from "@/components/ui/confirm-dialog"
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog"
import { Input } from "@/components/ui/input"
import { PlatformBadge, PlatformIcon } from "@/components/ui/platform-badge"
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select"
import { apiFetch } from "@/lib/api"
import type { OHLaoSchedulerAccount, OHLaoSchedulerGroup } from "@/lib/api-types"

interface GroupAccountManagerDialogProps {
  open: boolean
  onOpenChange: (open: boolean) => void
  group: OHLaoSchedulerGroup | null
  groups?: OHLaoSchedulerGroup[]
  accounts: OHLaoSchedulerAccount[]
  canWrite?: boolean
  onChanged: () => void | Promise<void>
}

export function GroupAccountManagerDialog({
  open,
  onOpenChange,
  group,
  groups = [],
  accounts,
  canWrite = true,
  onChanged,
}: GroupAccountManagerDialogProps) {
  const [query, setQuery] = useState("")
  const [busyKey, setBusyKey] = useState<string | null>(null)
  const [selectedCandidateIDs, setSelectedCandidateIDs] = useState<number[]>([])
  const [targets, setTargets] = useState<Record<number, string>>({})
  const { confirm, dialog: confirmDialog } = useConfirm()
  const isUngrouped = group?.id === 0 || group?.name === "未分组"

  useEffect(() => {
    setQuery("")
    setSelectedCandidateIDs([])
    setTargets({})
  }, [group?.id, open])

  const inGroup = useMemo(() => {
    if (!group) return []
    if (isUngrouped) return accounts.filter((a) => !(a.groups ?? []).some((name) => name.trim().length > 0))
    const groupName = group.name.trim()
    return accounts.filter(
      (a) => a.groups?.some((name) => name.trim() === groupName)
        || a.group_rates?.some((gr) => gr.id === group.id || gr.name.trim() === groupName),
    )
  }, [accounts, group, isUngrouped])

  const inGroupIDs = useMemo(() => new Set(inGroup.map((a) => a.id)), [inGroup])

  function formatRate(value?: number | null) {
    if (value == null || !Number.isFinite(value)) return "—"
    return `×${Number(value.toFixed(4))}`
  }

  function accountGroupRate(account: OHLaoSchedulerAccount, target: OHLaoSchedulerGroup) {
    const targetName = target.name.trim()
    const own = account.group_rates?.find((gr) => gr.id === target.id || gr.name.trim() === targetName)
    if (own && Number.isFinite(own.rate_multiplier)) return `${formatRate(own.rate_multiplier)}${own.guard_paused ? "（守护暂停）" : ""}`
    if (target.rate_multiplier != null && Number.isFinite(target.rate_multiplier)) {
      return `${formatRate(target.rate_multiplier)}（分组倍率）`
    }
    return "未设置"
  }

  function accountRatesSummary(account: OHLaoSchedulerAccount) {
    const rates = account.group_rates ?? []
    if (rates.length === 0) return "未单独设置倍率"
    return rates
      .map((gr) => `${gr.name} ${formatRate(gr.rate_multiplier)}${gr.guard_paused ? "（暂停）" : ""}`)
      .join(" · ")
  }

  function compatibleTargetGroups(account: OHLaoSchedulerAccount) {
    const accountPlatform = (account.platform || "").trim().toLowerCase()
    return groups.filter((candidate) => {
      if (candidate.id <= 0 || candidate.name.trim() === "未分组") return false
      const candPlatform = (candidate.platform || "").trim().toLowerCase()
      return !accountPlatform || !candPlatform || candPlatform === accountPlatform
    })
  }

  const candidates = useMemo(() => {
    if (isUngrouped) return []
    const q = query.trim().toLowerCase()
    const targetPlatform = (group?.platform || "").trim().toLowerCase()
    return accounts
      .filter((a) => !inGroupIDs.has(a.id))
      .filter((a) => !targetPlatform || !a.platform || a.platform.trim().toLowerCase() === targetPlatform)
      .filter((a) => {
        if (!q) return true
        return `${a.id} ${a.name} ${a.platform} ${a.upstream_group || ""} ${a.upstream_channel_name || ""}`.toLowerCase().includes(q)
      })
      .slice(0, 80)
  }, [accounts, group?.platform, inGroupIDs, isUngrouped, query])

  async function addAccounts(ids: number[]) {
    if (!group || isUngrouped || !canWrite || ids.length === 0) return
    setBusyKey(ids.length > 1 ? "add:batch" : `add:${ids[0]}`)
    try {
      const res = await apiFetch<{ added?: number; exists?: number; failed?: number }>(`/ohlao/scheduler/groups/${group.id}/accounts`, {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ account_ids: ids, priority: 10, reason: "manual add account to group from OPS" }),
      })
      const added = res.added ?? 0
      const exists = res.exists ?? 0
      const failed = res.failed ?? 0
      if (failed > 0) {
        toast.warning(`已添加 ${added} 个，已在组内 ${exists} 个，失败 ${failed} 个`)
      } else {
        toast.success(`已添加 ${added} 个账号到「${group.name}」`)
      }
      setSelectedCandidateIDs((prev) => prev.filter((id) => !ids.includes(id)))
      await onChanged()
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "添加账号失败")
    } finally {
      setBusyKey(null)
    }
  }

  async function testAccount(account: OHLaoSchedulerAccount) {
    setBusyKey(`test:${account.id}`)
    try {
      const res = await apiFetch<{ ok: boolean; latency_ms?: number; model_id?: string; error?: string }>(
        `/ohlao/scheduler/accounts/${account.id}/test`,
        { method: "POST", body: JSON.stringify({}) },
      )
      if (res.ok) {
        toast.success(`「${account.name}」测活通过 · ${res.latency_ms ?? 0}ms${res.model_id ? ` (${res.model_id})` : ""}`)
        await onChanged()
      } else {
        toast.error(`「${account.name}」测活失败：${res.error || "未知错误"}`)
      }
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "账号测活失败")
    } finally {
      setBusyKey(null)
    }
  }

  async function recoverAccount(account: OHLaoSchedulerAccount) {
    if (!canWrite) return
    setBusyKey(`recover:${account.id}`)
    try {
      const res = await apiFetch<{ message?: string }>(`/ohlao/scheduler/accounts/${account.id}/recover-state`, {
        method: "POST",
      })
      toast.success(res.message || `「${account.name}」已一键清错并解除限流/临停`)
      await onChanged()
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "账号恢复失败")
    } finally {
      setBusyKey(null)
    }
  }

  async function moveToGroup(account: OHLaoSchedulerAccount) {
    if (!canWrite) return
    const targetID = Number(targets[account.id] || 0)
    if (!targetID) {
      toast.error("请先选择要移入的分组")
      return
    }
    const targetGroup = groups.find((candidate) => candidate.id === targetID)
    setBusyKey(`move:${account.id}`)
    try {
      const res = await apiFetch<{ added?: number; exists?: number; failed?: number }>(`/ohlao/scheduler/groups/${targetID}/accounts`, {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ account_ids: [account.id], priority: 10, reason: "assign ungrouped account from OPS" }),
      })
      if ((res.failed ?? 0) > 0) {
        toast.warning(`账号「${account.name}」移入失败`)
      } else {
        toast.success(`已将「${account.name}」移入「${targetGroup?.name || `#${targetID}`}」`)
      }
      await onChanged()
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "移入分组失败")
    } finally {
      setBusyKey(null)
    }
  }

  async function removeAccount(account: OHLaoSchedulerAccount) {
    if (!group || isUngrouped || !canWrite) return
    const ok = await confirm({
      title: `将「${account.name}」移出「${group.name}」？`,
      description: `账号 #${account.id} 将停止承接本组流量，但账号本身与其他分组绑定保持不变。`,
      confirmLabel: "移出本组",
    })
    if (!ok) return
    setBusyKey(`remove:${account.id}`)
    try {
      const res = await apiFetch<{ removed?: boolean }>(`/ohlao/scheduler/groups/${group.id}/accounts/${account.id}`, {
        method: "DELETE",
      })
      toast.success(res.removed ? `已将「${account.name}」移出本组` : "该账号已不在本组")
      await onChanged()
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "移出账号失败")
    } finally {
      setBusyKey(null)
    }
  }

  async function deleteAccount(account: OHLaoSchedulerAccount) {
    if (!canWrite) return
    const ok = await confirm({
      title: `彻底删除 Sub2API 账号「${account.name}」？`,
      description: `账号 #${account.id} 将被永久删除且不可恢复，不再参与任何分组调度。`,
      confirmLabel: "彻底删除",
      destructive: true,
    })
    if (!ok) return
    setBusyKey(`delete:${account.id}`)
    try {
      await apiFetch(`/ohlao/scheduler/accounts/${account.id}/delete`, { method: "POST" })
      toast.success(`已删除账号「${account.name}」`)
      await onChanged()
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "删除账号失败")
    } finally {
      setBusyKey(null)
    }
  }

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="max-h-[85vh] w-[calc(100vw-2rem)] overflow-y-auto sm:max-w-3xl">
        <DialogHeader>
          <DialogTitle className="flex flex-wrap items-center gap-2">
            <span>{isUngrouped ? "处理未分组账号" : `管理分组账号 · ${group?.name || "—"}`}</span>
            {!isUngrouped && group?.platform ? <PlatformBadge platform={group.platform} compact /> : null}
          </DialogTitle>
          <DialogDescription>
            {isUngrouped
              ? "“未分组”不是本地分组实体，只代表尚未加入任何启用分组的账号。可以在这里测活/恢复、把账号移入同平台分组，或直接删除账号。"
              : "账号可同时属于多个分组。这里可以把已有账号直接添加到本组、从本组移出，或删除 Sub2API 账号。"}
          </DialogDescription>
        </DialogHeader>

        {!group ? null : (
          <div className="space-y-4">
            <div>
              <p className="mb-1.5 text-sm font-medium">
                {isUngrouped ? "未分组账号" : "本组账号"}（{inGroup.length}）
                {!isUngrouped ? <> · 分组倍率 <span className="font-mono">{formatRate(group.rate_multiplier)}</span></> : null}
              </p>
              <div className="space-y-1.5">
                {inGroup.length === 0 ? (
                  <p className="rounded-md border border-dashed px-3 py-4 text-center text-xs text-muted-foreground">
                    {isUngrouped ? "当前没有未分组账号" : "本组暂无账号"}
                  </p>
                ) : (
                  inGroup.map((account) => {
                    const targetOptions = isUngrouped ? compatibleTargetGroups(account) : []
                    return (
                    <div key={account.id} className="flex flex-wrap items-center justify-between gap-2 rounded-md border px-3 py-2">
                      <div className="min-w-0">
                        <div className="flex flex-wrap items-center gap-1.5">
                          <span className="truncate text-sm font-medium">{account.name}</span>
                          <span className="text-xs text-muted-foreground">#{account.id}</span>
                          <PlatformBadge platform={account.platform} compact />
                          <Badge variant="outline" className={account.status === "active" ? "border-success/30 text-success" : "border-danger/30 text-danger"}>
                            {account.status === "active" ? "启用" : account.status || "停用"}
                          </Badge>
                          {account.upstream_group_status === "removed" ? (
                            <Badge variant="outline" className="border-danger/30 text-danger">上游分组已删除</Badge>
                          ) : account.upstream_group_status === "exists" ? (
                            <Badge variant="outline" className="border-success/30 text-success">上游分组存在</Badge>
                          ) : null}
                          {account.recommended_action === "retain_wait_upstream" ? (
                            <Badge variant="outline" className="border-muted-foreground/30 text-muted-foreground">保留等修复</Badge>
                          ) : null}
                        </div>
                        <p className="mt-0.5 truncate text-xs text-muted-foreground">
                          {account.platform} · {account.upstream_channel_name || "本地/未匹配上游"} / {account.upstream_group || "—"}
                          {account.error_title ? ` · ${account.error_title}` : ""}
                        </p>
                        <p className="mt-0.5 truncate text-xs text-muted-foreground" title={isUngrouped ? accountRatesSummary(account) : `本组 ${accountGroupRate(account, group)} · 全部 ${accountRatesSummary(account)}`}>
                          {isUngrouped ? "当前分组：未分组" : <>倍率：<span className="font-mono text-foreground">{accountGroupRate(account, group)}</span> · {accountRatesSummary(account)}</>}
                        </p>
                      </div>
                      <div className="flex flex-wrap items-center gap-1.5">
                        <Button
                          type="button"
                          size="sm"
                          variant="outline"
                          className="h-7 gap-1 text-xs"
                          disabled={busyKey !== null}
                          title="直接探测该 Sub2API 账号连通性"
                          onClick={() => void testAccount(account)}
                        >
                          {busyKey === `test:${account.id}` ? <Loader2 className="size-3 animate-spin" /> : <Activity className="size-3" />}
                          测活
                        </Button>
                        <Button
                          type="button"
                          size="sm"
                          variant="outline"
                          className="h-7 gap-1 text-xs"
                          disabled={!canWrite || busyKey !== null}
                          title="清错 + 解除限流冷却与临时不可调度状态"
                          onClick={() => void recoverAccount(account)}
                        >
                          {busyKey === `recover:${account.id}` ? <Loader2 className="size-3 animate-spin" /> : <RotateCcw className="size-3" />}
                          恢复
                        </Button>
                        {isUngrouped ? (
                          <>
                            <Select
                              value={targets[account.id] || ""}
                              onValueChange={(value) => setTargets((prev) => ({ ...prev, [account.id]: value }))}
                              disabled={!canWrite || busyKey !== null || targetOptions.length === 0}
                            >
                              <SelectTrigger className="h-7 w-44 text-xs" aria-label={`为账号 ${account.name} 选择目标分组`}>
                                <SelectValue placeholder={targetOptions.length > 0 ? "选择同平台分组" : "无同平台分组"} />
                              </SelectTrigger>
                              <SelectContent>
                                {targetOptions.map((candidate) => (
                                  <SelectItem key={candidate.id} value={String(candidate.id)}>
                                    <span className="inline-flex items-center gap-1.5">
                                      <PlatformIcon platform={candidate.platform} className="size-3.5" />
                                      <span>{candidate.name}</span>
                                      <span className="text-muted-foreground">#{candidate.id}</span>
                                    </span>
                                  </SelectItem>
                                ))}
                              </SelectContent>
                            </Select>
                            <Button
                              type="button"
                              size="sm"
                              variant="outline"
                              className="h-7 gap-1 text-xs"
                              disabled={!canWrite || busyKey !== null || !targets[account.id]}
                              onClick={() => void moveToGroup(account)}
                            >
                              {busyKey === `move:${account.id}` ? <Loader2 className="size-3 animate-spin" /> : <UserPlus className="size-3" />}
                              移入分组
                            </Button>
                          </>
                        ) : (
                          <Button
                            type="button"
                            size="sm"
                            variant="outline"
                            className="h-7 gap-1 text-xs"
                            disabled={!canWrite || busyKey !== null}
                            onClick={() => void removeAccount(account)}
                          >
                            {busyKey === `remove:${account.id}` ? <Loader2 className="size-3 animate-spin" /> : <UserMinus className="size-3" />}
                            移出本组
                          </Button>
                        )}
                        <Button
                          type="button"
                          size="sm"
                          variant="outline"
                          className="h-7 gap-1 text-xs text-danger hover:text-danger"
                          disabled={!canWrite || busyKey !== null}
                          onClick={() => void deleteAccount(account)}
                        >
                          {busyKey === `delete:${account.id}` ? <Loader2 className="size-3 animate-spin" /> : <Trash2 className="size-3" />}
                          删除账号
                        </Button>
                      </div>
                    </div>
                  )})
                )}
              </div>
            </div>

            {!isUngrouped ? (
              <div>
              <div className="mb-1.5 flex flex-wrap items-center justify-between gap-2">
                <div className="flex flex-wrap items-center gap-2">
                  <p className="text-sm font-medium">添加已有账号到本组</p>
                  {canWrite && candidates.length > 0 ? (
                    <>
                      <Button
                        type="button"
                        size="sm"
                        variant="ghost"
                        className="h-7 px-2 text-xs"
                        disabled={busyKey !== null}
                        onClick={() => {
                          const visibleIDs = candidates.map((c) => c.id)
                          const allSelected = visibleIDs.every((id) => selectedCandidateIDs.includes(id))
                          setSelectedCandidateIDs(allSelected ? [] : visibleIDs)
                        }}
                      >
                        {candidates.every((c) => selectedCandidateIDs.includes(c.id)) ? "取消全选" : `全选 (${candidates.length})`}
                      </Button>
                      {selectedCandidateIDs.length > 0 ? (
                        <Button
                          type="button"
                          size="sm"
                          className="h-7 gap-1 text-xs"
                          disabled={busyKey !== null}
                          onClick={() => void addAccounts(selectedCandidateIDs)}
                        >
                          {busyKey === "add:batch" ? <Loader2 className="size-3 animate-spin" /> : <UserPlus className="size-3" />}
                          批量添加到本组 ({selectedCandidateIDs.length})
                        </Button>
                      ) : null}
                    </>
                  ) : null}
                </div>
                <Input
                  value={query}
                  onChange={(e) => setQuery(e.target.value)}
                  placeholder="搜索账号名 / ID / 上游分组"
                  className="h-8 w-56 text-xs"
                />
              </div>
              <div className="max-h-64 space-y-1.5 overflow-y-auto">
                {candidates.length === 0 ? (
                  <p className="rounded-md border border-dashed px-3 py-4 text-center text-xs text-muted-foreground">没有可添加的账号</p>
                ) : (
                  candidates.map((account) => {
                    const checked = selectedCandidateIDs.includes(account.id)
                    return (
                      <div key={account.id} className="flex items-center justify-between gap-2 rounded-md border px-3 py-1.5">
                        <div className="flex min-w-0 items-start gap-2.5">
                          {canWrite ? (
                            <Checkbox
                              checked={checked}
                              disabled={busyKey !== null}
                              className="mt-1"
                              aria-label={`选择账号 ${account.name}`}
                              onCheckedChange={(v) =>
                                setSelectedCandidateIDs((prev) =>
                                  v === true
                                    ? prev.includes(account.id)
                                      ? prev
                                      : [...prev, account.id]
                                    : prev.filter((id) => id !== account.id),
                                )
                              }
                            />
                          ) : null}
                          <div className="min-w-0">
                            <p className="truncate text-sm">
                              {account.name} <span className="text-xs text-muted-foreground">#{account.id}</span>
                            </p>
                            <p className="truncate text-xs text-muted-foreground">
                              {account.platform} · 当前分组：{account.groups?.join(" / ") || "未分组"}
                              {account.upstream_group ? ` · 上游 ${account.upstream_channel_name || ""}/${account.upstream_group}` : ""}
                            </p>
                            <p className="truncate text-xs text-muted-foreground" title={accountRatesSummary(account)}>
                              倍率：<span className="font-mono text-foreground">{accountRatesSummary(account)}</span>
                              {` · 加入后按本组 ${formatRate(group.rate_multiplier)}`}
                            </p>
                          </div>
                        </div>
                        <Button
                          type="button"
                          size="sm"
                          variant="outline"
                          className="h-7 shrink-0 gap-1 text-xs"
                          disabled={!canWrite || busyKey !== null}
                          onClick={() => void addAccounts([account.id])}
                        >
                          {busyKey === `add:${account.id}` ? <Loader2 className="size-3 animate-spin" /> : <UserPlus className="size-3" />}
                          添加
                        </Button>
                      </div>
                    )
                  })
                )}
              </div>
            </div>
            ) : null}
          </div>
        )}
      </DialogContent>
      {confirmDialog}
    </Dialog>
  )
}