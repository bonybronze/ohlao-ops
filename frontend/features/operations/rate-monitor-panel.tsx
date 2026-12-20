"use client"

import { memo, useEffect, useMemo, useRef, useState, type ReactNode } from "react"
import { toast } from "sonner"
import {
  Bell,
  CheckCheck,
  CheckCircle2,
  ChevronDown,
  ChevronRight,
  ExternalLink,
  Globe2,
  PauseCircle,
  Pencil,
  PlayCircle,
  Plus,
  RefreshCw,
  Signal,
  Trash2,
  X,
} from "lucide-react"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card"
import { useConfirm } from "@/components/ui/confirm-dialog"
import { Input } from "@/components/ui/input"
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog"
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
import { apiFetch } from "@/lib/api"
import { channelTypeLabel, money, relativeTime } from "@/lib/format"
import { useMonitorLogs, useOHLaoRuntimeSnapshot } from "@/lib/queries"
import { toastWithUndo } from "@/lib/undo-stack"
import { cn, safeStorageGet, safeStorageSet } from "@/lib/utils"
import type {
  Channel,
  MonitorLog,
  OHLaoRateMonitorEntry,
  OHLaoRateMonitorError,
  OwnedSite,
  RateChangeLog,
  UpstreamAnnouncement,
} from "@/lib/api-types"
import {
  ANNOUNCEMENT_DISMISSED_KEY,
  ANNOUNCEMENT_READ_KEY,
  announcementReadID,
  buildLoginBuckets,
  channelIssueLabel,
  channelStatusClass,
  formatCompactNumber,
  formatMargin,
  formatMsNumber,
  formatPercent,
  formatPercentNumber,
  formatRatio,
  formatRatioRange,
  formatTokensPerSecond,
  isLowBalanceChannel,
  isPriceAnnouncement,
  isRateGridColumnCount,
  isRateMonitorEntryActive,
  isRateMonitorEntryInverted,
  jobLabel,
  loginBucketMeta,
  loginBucketOf,
  marginToneClass,
  modelHintForChannel,
  p50,
  RATE_GRID_CLASS,
  RATE_GRID_COLUMN_OPTIONS,
  RATE_GRID_COLUMNS_KEY,
  rateEntryMarginToneClass,
  type CollapsedBuckets,
  type GroupRateMonitorCard,
  type GroupRateMonitorEntry,
  type HealthTone,
  type LoginBucketKey,
  type RateGridColumnCount,
} from "@/features/operations/shared"
import { Metric, PanelRefreshControl, usePanelAutoRefresh } from "@/features/operations/ui-controls"


export function buildGroupRateMonitor(entries: OHLaoRateMonitorEntry[]): GroupRateMonitorCard[] {
  const grouped = new Map<string, GroupRateMonitorEntry[]>()

  for (const entry of entries) {
    const key = entry.local_group
    const list = grouped.get(key) ?? []
    list.push(entry)
    grouped.set(key, list)
  }

  return Array.from(grouped.values())
    .map((entries) => {
      const localRatios = Array.from(new Set(entries.map((entry) => entry.local_ratio))).sort((a, b) => a - b)
      const upstreamRatios = Array.from(new Set(entries
        .map((entry) => entry.upstream_ratio)
        .filter((ratio): ratio is number => ratio != null)
      )).sort((a, b) => a - b)
      const activeEntries = entries.filter(isRateMonitorEntryActive)
      const activeMargins = activeEntries
        .map((entry) => entry.margin)
        .filter((margin): margin is number => margin != null)
      const margins = entries
        .map((entry) => entry.margin)
        .filter((margin): margin is number => margin != null)
      const channelIDs = new Set(entries.map((entry) => entry.channel_id))
      return {
        group_name: entries[0].local_group,
        local_ratios: localRatios,
        upstream_ratios: upstreamRatios,
        entries: entries.sort(compareGroupMonitorEntries),
        channel_count: channelIDs.size,
        inverted_count: entries.filter(isActiveRateMonitorInversion).length,
        inactive_inverted_count: entries.filter((entry) => isRateMonitorEntryInverted(entry) && !isRateMonitorEntryActive(entry) && !entry.rate_guard_exempt).length,
        exempt_inverted_count: entries.filter((entry) => isRateMonitorEntryInverted(entry) && entry.rate_guard_exempt === true).length,
        unmatched_count: activeEntries.filter((entry) => !entry.matched || entry.margin == null).length,
        min_margin: activeMargins.length > 0 ? [...activeMargins].sort((a, b) => a - b)[0] : margins.length > 0 ? [...margins].sort((a, b) => a - b)[0] : undefined,
      }
    })
    .sort(compareGroupMonitorCards)
}

export function compareGroupMonitorEntries(a: GroupRateMonitorEntry, b: GroupRateMonitorEntry) {
  const riskA = groupRateEntryRiskRank(a)
  const riskB = groupRateEntryRiskRank(b)
  return (
    riskA - riskB ||
    a.local_ratio - b.local_ratio ||
    (a.channel_name ?? "").localeCompare(b.channel_name ?? "", "zh-Hans-CN") ||
    (a.account_name ?? "").localeCompare(b.account_name ?? "", "zh-Hans-CN")
  )
}

export function compareGroupMonitorCards(a: GroupRateMonitorCard, b: GroupRateMonitorCard) {
  const riskA = a.inverted_count > 0 ? 0 : a.unmatched_count > 0 ? 1 : 2
  const riskB = b.inverted_count > 0 ? 0 : b.unmatched_count > 0 ? 1 : 2
  return (
    riskA - riskB ||
    (a.min_margin ?? Number.POSITIVE_INFINITY) - (b.min_margin ?? Number.POSITIVE_INFINITY) ||
    (a.group_name ?? "").localeCompare(b.group_name ?? "", "zh-Hans-CN")
  )
}

export function isActiveRateMonitorInversion(entry: OHLaoRateMonitorEntry) {
  return isRateMonitorEntryActive(entry) && entry.matched && isRateMonitorEntryInverted(entry)
}

export function groupRateEntryRiskRank(entry: OHLaoRateMonitorEntry) {
  if (isActiveRateMonitorInversion(entry)) return 0
  if (isRateMonitorEntryActive(entry) && (!entry.matched || entry.margin == null)) return 1
  if (isRateMonitorEntryInverted(entry) && entry.rate_guard_exempt !== true) return 2
  return 3
}

export function rateMonitorEntryKey(entry: OHLaoRateMonitorEntry) {
  return [
    entry.channel_id,
    entry.account_id,
    entry.local_group,
    entry.local_ratio,
    entry.upstream_key_id ?? entry.key_tail ?? "",
  ].join(":")
}

export function groupRateCardKey(group: GroupRateMonitorCard) {
  return group.group_name
}

export function GroupRateMonitorPanel({
  entries,
  errors,
  canWrite,
  loading,
  onRefresh,
}: {
  entries: OHLaoRateMonitorEntry[]
  errors: { channel_id: number; channel_name: string; message: string }[]
  canWrite: boolean
  loading: boolean
  onRefresh: () => void
}) {
  const [selectedGroupKeyState, setSelectedGroupKeyState] = useState<string | null>(null)
  const [showRateErrors, setShowRateErrors] = useState(false)
  const [busyAccount, setBusyAccount] = useState<number | null>(null)
  const [optimisticSchedulable, setOptimisticSchedulable] = useState<Record<number, boolean>>({})
  const [gridColumns, setGridColumns] = useState<RateGridColumnCount>("4")
  const [groupRateDrafts, setGroupRateDrafts] = useState<Record<string, string>>({})
  const [savingGroupRate, setSavingGroupRate] = useState<string | null>(null)
  const { confirm, dialog: confirmDialog } = useConfirm()

  const effectiveEntries = useMemo(
    () =>
      Object.keys(optimisticSchedulable).length === 0
        ? entries
        : entries.map((entry) =>
            optimisticSchedulable[entry.account_id] !== undefined
              ? { ...entry, schedulable: optimisticSchedulable[entry.account_id] }
              : entry,
          ),
    [entries, optimisticSchedulable],
  )

  useEffect(() => {
    setOptimisticSchedulable((prev) => {
      const ids = Object.keys(prev)
      if (ids.length === 0) return prev
      let changed = false
      const next = { ...prev }
      for (const rawID of ids) {
        const accountID = Number(rawID)
        const serverItem = entries.find((item) => item.account_id === accountID)
        if (!serverItem || serverItem.schedulable === prev[accountID]) {
          delete next[accountID]
          changed = true
        }
      }
      return changed ? next : prev
    })
  }, [entries])

  const groups = useMemo(
    () => buildGroupRateMonitor(effectiveEntries),
    [effectiveEntries],
  )
  const selectedGroup = useMemo(
    () => (selectedGroupKeyState ? groups.find((g) => groupRateCardKey(g) === selectedGroupKeyState) ?? null : null),
    [groups, selectedGroupKeyState],
  )
  const setSelectedGroup = (group: GroupRateMonitorCard | null) => {
    setSelectedGroupKeyState(group ? groupRateCardKey(group) : null)
  }
  const inverted = groups.reduce((sum, group) => sum + group.inverted_count, 0)
  const inactiveInverted = groups.reduce((sum, group) => sum + group.inactive_inverted_count, 0)
  const exemptInverted = groups.reduce((sum, group) => sum + group.exempt_inverted_count, 0)
  const unmatched = groups.reduce((sum, group) => sum + group.unmatched_count, 0)
  const coveredChannels = new Set(effectiveEntries.map((entry) => entry.channel_id)).size
  const refreshControl = usePanelAutoRefresh(onRefresh, "0")

  useEffect(() => {
    const stored = safeStorageGet(RATE_GRID_COLUMNS_KEY)
    if (isRateGridColumnCount(stored)) setGridColumns(stored)
  }, [])

  useEffect(() => {
    safeStorageSet(RATE_GRID_COLUMNS_KEY, gridColumns)
  }, [gridColumns])

  useEffect(() => {
    setGroupRateDrafts((current) => {
      const next = { ...current }
      const activeKeys = new Set<string>()
      for (const group of groups) {
        const key = groupRateCardKey(group)
        activeKeys.add(key)
        if (next[key] == null) {
          next[key] = group.local_ratios.length === 1 ? formatRatio(group.local_ratios[0]) : ""
        }
      }
      for (const key of Object.keys(next)) {
        if (!activeKeys.has(key)) delete next[key]
      }
      return next
    })
  }, [groups])

  async function toggleAccount(entry: OHLaoRateMonitorEntry, next: boolean, skipUndoToast = false) {
    setBusyAccount(entry.account_id)
    setOptimisticSchedulable((prev) => ({ ...prev, [entry.account_id]: next }))
    try {
      await apiFetch(`/ohlao/scheduler/accounts/${entry.account_id}/${next ? "resume" : "pause"}`, {
        method: "POST",
        body: JSON.stringify({
          reason: next
            ? "resume from OPS rate monitor"
            : `pause from OPS rate monitor: ${entry.local_group} margin ${formatMargin(entry.margin)}`,
        }),
      })
      if (skipUndoToast) {
        toast.success(`已撤销，${entry.account_name} 已${next ? "恢复" : "暂停"}调度`)
      } else {
        toastWithUndo(`${entry.account_name} 已${next ? "恢复" : "暂停"}调度`, {
          duration: 5200,
          undo: () => toggleAccount(entry, !next, true),
        })
      }
      onRefresh()
    } catch (err) {
      setOptimisticSchedulable((prev) => {
        const copy = { ...prev }
        delete copy[entry.account_id]
        return copy
      })
      toast.error(err instanceof Error ? err.message : "操作失败")
    } finally {
      setBusyAccount(null)
    }
  }

  function setGroupRateDraft(group: GroupRateMonitorCard, value: string) {
    const key = groupRateCardKey(group)
    setGroupRateDrafts((current) => ({
      ...current,
      [key]: value,
    }))
  }

  async function saveGroupRate(group: GroupRateMonitorCard) {
    const key = groupRateCardKey(group)
    if (savingGroupRate === key) return
    const raw = (groupRateDrafts[key] ?? "").trim()
    const rate = Number(raw)
    if (!raw || !Number.isFinite(rate) || rate < 0 || rate > 100) {
      toast.error("请输入 0 到 100 之间的倍率")
      return
    }
    const currentLabel = group.local_ratios.length > 0 ? group.local_ratios.map(formatRatio).join(" / ") : "未设置"
    const ok = await confirm({
      title: `确认修改线上分组「${group.group_name}」倍率？`,
      description: `将直接写入 Sub2API 线上配置：当前我方倍率 ${currentLabel} → 新倍率 ${formatRatio(rate)}，保存后立即对线上计费生效。`,
      confirmLabel: "确认写入线上",
      destructive: rate === 0,
    })
    if (!ok) return
    setSavingGroupRate(key)
    try {
      await apiFetch("/ohlao/groups/rate", {
        method: "PATCH",
        body: JSON.stringify({
          group_name: group.group_name,
          rate_multiplier: rate,
        }),
      })
      toast.success(`${group.group_name} 已更新为 ${formatRatio(rate)}`)
      onRefresh()
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "更新分组倍率失败")
    } finally {
      setSavingGroupRate(null)
    }
  }

  const selectedGroupKey = selectedGroup ? groupRateCardKey(selectedGroup) : ""
  const selectedGroupDraft = selectedGroup ? groupRateDrafts[selectedGroupKey] ?? "" : ""
  const selectedGroupDraftRate = Number(selectedGroupDraft)
  const selectedGroupCurrentRate = selectedGroup?.local_ratios.length === 1 ? selectedGroup.local_ratios[0] : undefined
  const canSaveSelectedGroupRate = selectedGroup != null
    && canWrite
    && selectedGroupDraft.trim() !== ""
    && Number.isFinite(selectedGroupDraftRate)
    && selectedGroupDraftRate >= 0
    && selectedGroupDraftRate <= 100
    && (selectedGroupCurrentRate == null || Math.abs(selectedGroupDraftRate - selectedGroupCurrentRate) > 0.000001)

  return (
    <>
      <Card className="flex h-full w-full flex-col border border-border/70 bg-card/95 shadow-sm shadow-black/5 dark:bg-card/80">
        <CardHeader className="pb-3">
          <div className="flex flex-col gap-3">
            <div className="max-w-xl">
              <CardTitle className="text-base font-semibold">倍率监控</CardTitle>
              <p className="mt-1 text-xs text-muted-foreground">
                按 Key 对比上游分组和我方倍率。
              </p>
            </div>
            <div className="flex flex-col gap-2 rounded-lg border border-border bg-muted/15 p-2 xl:flex-row xl:items-center xl:justify-between">
              <div className="flex flex-wrap items-center gap-2">
                <RateHeaderPill label="分组" value={groups.length} />
                <RateHeaderPill label="渠道" value={coveredChannels} />
                <RateHeaderPill label="启用倒挂" value={inverted} tone={inverted > 0 ? "danger" : "success"} />
                {inactiveInverted > 0 ? <RateHeaderPill label="暂停倒挂" value={inactiveInverted} tone="muted" /> : null}
                {exemptInverted > 0 ? <RateHeaderPill label="已豁免" value={exemptInverted} tone="muted" /> : null}
                <RateHeaderPill label="未匹配" value={unmatched} tone={unmatched > 0 ? "warning" : "muted"} />
                {errors.length > 0 ? (
                  <Button
                    type="button"
                    variant="outline"
                    size="sm"
                    className="h-9 whitespace-nowrap shrink-0 border-warning/30 px-2 text-xs text-warning"
                    onClick={() => setShowRateErrors(true)}
                  >
                    {errors.length} 个读取失败
                  </Button>
                ) : null}
              </div>
              <div className="flex flex-wrap items-center gap-2">
                <div className="flex h-9 items-center gap-2 rounded-md border border-border bg-background px-2">
                  <span className="text-xs text-muted-foreground">每行</span>
                  <Select
                    value={gridColumns}
                    onValueChange={(value) => {
                      if (isRateGridColumnCount(value)) setGridColumns(value)
                    }}
                  >
                    <SelectTrigger className="h-7 w-[78px] border-0 bg-transparent px-1 text-xs shadow-none focus:ring-0">
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      {RATE_GRID_COLUMN_OPTIONS.map((option) => (
                        <SelectItem key={option.value} value={option.value}>
                          {option.label}
                        </SelectItem>
                      ))}
                    </SelectContent>
                  </Select>
                </div>
                <PanelRefreshControl label="同步" loading={loading} control={refreshControl} manualOnly />
              </div>
            </div>
          </div>
        </CardHeader>
        <CardContent>
          {groups.length > 0 ? (
            <div className="space-y-3">
              <div className={cn("grid gap-3", RATE_GRID_CLASS[gridColumns])}>
                {groups.map((group) => (
                  <RateGroupTile
                    key={groupRateCardKey(group)}
                    group={group}
                    onSelect={setSelectedGroup}
                  />
                ))}
              </div>
            </div>
          ) : (
            <div className="rounded-lg border border-dashed border-border px-6 py-8 text-center">
              <p className="text-sm font-medium">{loading ? "正在读取倍率..." : "还没有可对比的分组倍率"}</p>
              <p className="mt-1 text-xs text-muted-foreground">先配置 API Key，并确保能读取上游分组。</p>
            </div>
          )}
        </CardContent>
      </Card>

      <Dialog open={selectedGroup != null} onOpenChange={(open) => !open && setSelectedGroup(null)}>
        <DialogContent className="max-h-[85vh] w-[calc(100vw-32px)] overflow-y-auto sm:max-w-5xl">
          <DialogHeader>
            <DialogTitle>{selectedGroup?.group_name ?? "倍率监控"} · 详细对比</DialogTitle>
            <DialogDescription className="sr-only">对比本地分组倍率与上游渠道实际倍率并支持快速调价。</DialogDescription>
          </DialogHeader>
          {selectedGroup ? (
            <div className="space-y-3">
              <div className="rounded-lg border border-border bg-muted/20 p-3">
                <div className="space-y-3">
                  <div>
                    <p className="text-sm font-semibold text-foreground">调整本地倍率</p>
                    <p className="mt-1 text-xs text-muted-foreground">
                      保存后更新 Sub2API 分组「{selectedGroup.group_name}」倍率。
                    </p>
                  </div>
                  <div className="flex w-full max-w-md items-center gap-2">
                    <Input
                      type="number"
                      min="0"
                      max="100"
                      step="0.001"
                      value={selectedGroupDraft}
                      disabled={!canWrite || savingGroupRate === selectedGroupKey}
                      onChange={(event) => setGroupRateDraft(selectedGroup, event.target.value)}
                      onKeyDown={(event) => {
                        if (event.nativeEvent.isComposing || event.keyCode === 229) return
                        if (event.key === "Enter" && canSaveSelectedGroupRate && savingGroupRate !== selectedGroupKey) {
                          event.preventDefault()
                          void saveGroupRate(selectedGroup)
                        }
                      }}
                      className="h-9 min-w-0 flex-1 rounded-md border border-border bg-background px-3 font-mono text-sm"
                    />
                    <Button
                      type="button"
                      size="sm"
                      className="h-9 shrink-0 px-3 text-xs"
                      disabled={!canSaveSelectedGroupRate || savingGroupRate === selectedGroupKey}
                      onClick={() => saveGroupRate(selectedGroup)}
                    >
                      {savingGroupRate === selectedGroupKey ? "保存中" : "保存倍率"}
                    </Button>
                  </div>
                </div>
                {selectedGroup.local_ratios.length > 1 ? (
                  <p className="mt-2 rounded-md bg-warning/10 px-2 py-1.5 text-xs text-warning">
                    当前存在多个本地倍率：{selectedGroup.local_ratios.map(formatRatio).join(" / ")}，保存后统一写入该分组。
                  </p>
                ) : null}
              </div>
              <div className="flex flex-wrap items-center gap-2">
                <GroupRateStatusBadge group={selectedGroup} />
                <Badge variant="outline">{selectedGroup.channel_count} 个渠道</Badge>
                <Badge variant="outline">我方倍率 {selectedGroup.local_ratios.map(formatRatio).join(" / ")}</Badge>
                <Badge variant="outline">上游倍率 {formatRatioRange(selectedGroup.upstream_ratios)}</Badge>
              </div>
              <div className="max-h-[64vh] overflow-y-auto rounded-lg border border-border">
                <Table className="w-full min-w-[1060px] table-fixed" ariaLabel="倍率守护渠道明细表">
                  <colgroup>
                    <col className="w-[17%]" />
                    <col className="w-[12%]" />
                    <col className="w-[9%]" />
                    <col className="w-[16%]" />
                    <col className="w-[13%]" />
                    <col className="w-[14%]" />
                    <col className="w-[10%]" />
                    <col className="w-[9%]" />
                  </colgroup>
                  <TableHeader className="bg-muted/35">
                    <TableRow>
                      <TableHead className="pl-4">监控渠道 / Key</TableHead>
                      <TableHead>我方分组</TableHead>
                      <TableHead>我方倍率</TableHead>
                      <TableHead>上游分组</TableHead>
                      <TableHead>上游倍率</TableHead>
                      <TableHead>差额</TableHead>
                      <TableHead>调度</TableHead>
                      <TableHead>匹配方式</TableHead>
                    </TableRow>
                  </TableHeader>
                  <TableBody>
                    {selectedGroup.entries.map((entry) => (
                      <TableRow key={rateMonitorEntryKey(entry)}>
                        <TableCell className="pl-4">
                          <div className="truncate text-sm font-medium text-foreground" title={entry.channel_name}>{entry.channel_name}</div>
                          <div className="mt-0.5 truncate text-xs text-muted-foreground" title={entry.upstream_key_name || entry.account_name}>
                            {entry.upstream_key_name || entry.account_name}{entry.key_tail ? ` · ****${entry.key_tail}` : ""}
                          </div>
                        </TableCell>
                        <TableCell>
                          <div className="truncate text-sm font-medium text-foreground" title={entry.local_group}>{entry.local_group}</div>
                        </TableCell>
                        <TableCell className="font-mono text-sm">{formatRatio(entry.local_ratio)}</TableCell>
                        <TableCell>
                          <div className="truncate text-sm font-medium text-foreground" title={entry.upstream_group}>{entry.upstream_group || "-"}</div>
                          {entry.upstream_group_description ? (
                            <div className="mt-0.5 truncate text-xs text-muted-foreground" title={entry.upstream_group_description}>{entry.upstream_group_description}</div>
                          ) : null}
                        </TableCell>
                        <TableCell className="whitespace-normal font-mono text-sm">
                          <div>{formatRatio(entry.upstream_ratio)}</div>
                          {entry.channel_discount_rate != null && Math.abs(entry.channel_discount_rate - 1) > 0.0001 && entry.effective_upstream_ratio != null ? (
                            <div className="mt-0.5 inline-flex items-center rounded bg-brand/10 px-1.5 py-0.5 text-xs text-brand">
                              折后 ×{formatRatio(entry.effective_upstream_ratio)}
                            </div>
                          ) : null}
                          {entry.channel_quota_cny_rate != null && Math.abs(entry.channel_quota_cny_rate - 1) > 0.0001 ? (
                            <div className="mt-0.5 inline-flex items-center rounded bg-muted px-1.5 py-0.5 text-xs text-muted-foreground">
                              ¥{entry.channel_quota_cny_rate.toFixed(2)}/刀
                            </div>
                          ) : null}
                        </TableCell>
                        <TableCell className="whitespace-normal">
                          <span className={cn("inline-block rounded-full px-2 py-0.5 font-mono text-xs", rateEntryMarginToneClass(entry))}>
                            {formatMargin(entry.margin)}
                          </span>
                          {entry.channel_discount_rate != null && Math.abs(entry.channel_discount_rate - 1) > 0.0001 && entry.effective_margin != null ? (
                            <div className="mt-1 font-mono text-xs text-muted-foreground">
                              折后差额 {formatMargin(entry.effective_margin)}
                            </div>
                          ) : null}
                          {isRateMonitorEntryInverted(entry) && !isRateMonitorEntryActive(entry) ? (
                            <div className="mt-1 text-xs text-muted-foreground">已暂停，不推送</div>
                          ) : null}
                        </TableCell>
                        <TableCell>
                          <AccountDispatchSwitch entry={entry} canWrite={canWrite} busy={busyAccount === entry.account_id} onToggle={toggleAccount} />
                        </TableCell>
                        <TableCell className="truncate text-xs text-muted-foreground" title={entry.match_source}>{entry.match_source}</TableCell>
                      </TableRow>
                    ))}
                  </TableBody>
                </Table>
              </div>
            </div>
          ) : null}
        </DialogContent>
      </Dialog>

      <Dialog open={showRateErrors} onOpenChange={setShowRateErrors}>
        <DialogContent className="w-[calc(100vw-2rem)] sm:max-w-2xl">
          <DialogHeader>
            <DialogTitle>渠道读取失败</DialogTitle>
            <DialogDescription className="sr-only">列出当前未能成功采集倍率的渠道错误信息。</DialogDescription>
          </DialogHeader>
          <div className="max-h-[60vh] space-y-2 overflow-y-auto pr-1">
            {errors.map((error) => (
              <div key={`${error.channel_id}:${error.message}`} className="rounded-lg border border-warning/25 bg-warning/5 px-3 py-2">
                <p className="text-sm font-medium text-foreground">{error.channel_name}</p>
                <p className="mt-1 whitespace-pre-wrap break-words text-xs leading-5 text-muted-foreground">{error.message}</p>
              </div>
            ))}
            {errors.length === 0 ? (
              <p className="rounded-lg border border-dashed border-border px-3 py-6 text-center text-sm text-muted-foreground">暂无读取失败。</p>
            ) : null}
          </div>
        </DialogContent>
      </Dialog>
      {confirmDialog}
    </>
  )
}

export function AccountDispatchSwitch({
  entry,
  canWrite,
  busy,
  onToggle,
  compact = false,
}: {
  entry: OHLaoRateMonitorEntry
  canWrite: boolean
  busy: boolean
  onToggle: (entry: OHLaoRateMonitorEntry, next: boolean) => void
  compact?: boolean
}) {
  return (
    <div
      className={cn("flex shrink-0 items-center gap-1.5", compact ? "scale-90 origin-right" : "")}
      title={entry.rate_guard_exempt ? "倍率豁免已开启，不自动移除分组，也不发送倒挂告警" : entry.channel_monitor_enabled === false ? "渠道监控已暂停，不计入倒挂告警" : entry.schedulable ? "当前账号参与 Sub2API 调度" : "当前账号已暂停调度"}
      onClick={(event) => event.stopPropagation()}
      onKeyDown={(event) => event.stopPropagation()}
    >
      <Switch
        checked={entry.schedulable}
        disabled={!canWrite || busy}
        onCheckedChange={(checked) => onToggle(entry, checked)}
        aria-label={`${entry.account_name} 调度开关`}
      />
      <span className={cn("text-[0.75rem]", isRateMonitorEntryActive(entry) ? "text-success" : "text-warning")}>
        {entry.rate_guard_exempt ? "豁免" : entry.channel_monitor_enabled === false ? "渠道停" : entry.schedulable ? "开" : "关"}
      </span>
    </div>
  )
}

export function RateHeaderPill({
  label,
  value,
  tone = "muted",
}: {
  label: string
  value: number
  tone?: "muted" | "success" | "warning" | "danger"
}) {
  const toneClass = {
    muted: "border-border bg-muted/20 text-muted-foreground",
    success: "border-success/30 bg-success/5 text-success",
    warning: "border-warning/30 bg-warning/5 text-warning",
    danger: "border-danger/30 bg-danger/5 text-danger",
  }[tone]
  return (
    <span className={cn("inline-flex h-9 items-center gap-1 rounded-md border px-2 text-xs", toneClass)}>
      <span>{label}</span>
      <span className="font-mono font-semibold">{value}</span>
    </span>
  )
}


export const RateGroupTile = memo(function RateGroupTile({
  group,
  onSelect,
}: {
  group: GroupRateMonitorCard
  onSelect: (group: GroupRateMonitorCard) => void
}) {
  const openCount = group.entries.filter(isRateMonitorEntryActive).length
  const hasDanger = group.inverted_count > 0
  const hasWarning = !hasDanger && group.unmatched_count > 0

  const secondaryHints: string[] = []
  if (hasDanger && group.unmatched_count > 0) secondaryHints.push(`未${group.unmatched_count}`)
  if ((hasDanger || hasWarning) && group.inactive_inverted_count > 0) secondaryHints.push(`停${group.inactive_inverted_count}`)
  if ((hasDanger || hasWarning || group.inactive_inverted_count > 0) && group.exempt_inverted_count > 0) {
    secondaryHints.push(`豁${group.exempt_inverted_count}`)
  }

  return (
    <button
      type="button"
      onClick={() => onSelect(group)}
      className={cn(
        "group flex h-full min-h-[112px] w-full flex-col justify-between rounded-[var(--ui-panel-radius)] border bg-card/95 p-3.5 text-left transition-[color,background-color,border-color,transform,box-shadow] duration-150 hover:-translate-y-0.5 hover:border-brand/45 hover:shadow-sm",
        hasDanger
          ? "border-danger/45 bg-danger/[0.03] hover:border-danger/70 ops-card-breathe-danger"
          : hasWarning
            ? "border-warning/45 bg-warning/[0.025] hover:border-warning/65"
            : "border-border/80",
      )}
    >
      <div className="flex w-full items-center justify-between gap-2">
        <span className="min-w-0 truncate text-[0.875rem] font-semibold tracking-tight text-foreground" title={group.group_name}>
          {group.group_name}
        </span>
        <div className="flex shrink-0 items-center gap-1">
          <RateGroupPrimaryStatusChip group={group} />
          <ChevronRight className="size-3.5 text-muted-foreground/55 transition-transform group-hover:translate-x-0.5 group-hover:text-brand" />
        </div>
      </div>

      <div className="mt-2.5 flex w-full items-baseline justify-between gap-2">
        <div className="flex min-w-0 items-baseline gap-1.5">
          <span className="truncate font-mono text-[1.25rem] font-bold leading-none tracking-tight tabular-nums text-foreground">
            {group.local_ratios.map(formatRatio).join("/")}
          </span>
          {group.local_ratios.length > 1 ? (
            <span className="shrink-0 rounded bg-warning/10 px-1.5 py-0.5 text-[0.6875rem] font-medium text-warning">
              多倍率
            </span>
          ) : null}
        </div>
        <span
          className={cn(
            "shrink-0 rounded-md px-2 py-0.5 font-mono text-[0.75rem] font-semibold tabular-nums",
            hasDanger
              ? marginToneClass(group.min_margin)
              : group.inactive_inverted_count > 0
                ? "bg-muted text-muted-foreground"
                : marginToneClass(group.min_margin),
          )}
        >
          差 {formatMargin(group.min_margin)}
        </span>
      </div>

      <div className="mt-3 flex w-full items-center justify-between gap-2 border-t border-border/55 pt-2 text-[0.75rem] text-muted-foreground">
        <span className="min-w-0 truncate font-mono tabular-nums" title={`上游倍率 ${formatRatioRange(group.upstream_ratios)}`}>
          上游 {formatRatioRange(group.upstream_ratios)}
        </span>
        <div className="flex shrink-0 items-center gap-1.5 font-mono tabular-nums">
          {secondaryHints.length > 0 ? (
            <span
              className="rounded bg-muted/80 px-1.5 py-px text-[0.6875rem] text-muted-foreground"
              title="其余已折叠状态计数：未匹配 / 暂停倒挂 / 已豁免"
            >
              {secondaryHints.join("·")}
            </span>
          ) : null}
          <span title={`关联 ${group.channel_count} 个渠道，当前开启 ${openCount}/${group.entries.length} 个账号`}>
            {group.channel_count}渠 · {openCount}/{group.entries.length}
          </span>
        </div>
      </div>
    </button>
  )
})

function RateGroupPrimaryStatusChip({ group }: { group: GroupRateMonitorCard }) {
  if (group.inverted_count > 0) {
    return (
      <Badge variant="outline" className="border-danger/35 bg-danger/10 px-1.5 py-0 text-[0.75rem] font-medium text-danger">
        {group.inverted_count} 启用倒挂
      </Badge>
    )
  }
  if (group.unmatched_count > 0) {
    return (
      <Badge variant="outline" className="border-warning/40 bg-warning/10 px-1.5 py-0 text-[0.75rem] font-medium text-warning">
        {group.unmatched_count} 未匹配
      </Badge>
    )
  }
  if (group.inactive_inverted_count > 0) {
    return (
      <Badge variant="outline" className="border-border bg-muted/60 px-1.5 py-0 text-[0.75rem] font-medium text-muted-foreground">
        {group.inactive_inverted_count} 暂停倒挂
      </Badge>
    )
  }
  if (group.exempt_inverted_count > 0) {
    return (
      <Badge variant="outline" className="border-border bg-muted/60 px-1.5 py-0 text-[0.75rem] font-medium text-muted-foreground">
        {group.exempt_inverted_count} 已豁免
      </Badge>
    )
  }
  return (
    <span className="inline-flex shrink-0 items-center gap-1 rounded-full bg-success/10 px-2 py-0.5 text-[0.75rem] font-medium text-success">
      <span className="size-1.5 rounded-full bg-success" aria-hidden="true" />
      正常
    </span>
  )
}

function GroupRateStatusBadge({ group }: { group: GroupRateMonitorCard }) {
  const badges: ReactNode[] = []
  if (group.inverted_count > 0) {
    badges.push(
      <Badge key="inverted" variant="outline" className="border-danger/30 px-1.5 py-0 text-[0.75rem] text-danger">
        {group.inverted_count} 启用倒挂
      </Badge>,
    )
  }
  if (group.inactive_inverted_count > 0) {
    badges.push(
      <Badge key="inactive-inverted" variant="outline" className="border-border px-1.5 py-0 text-[0.75rem] text-muted-foreground">
        {group.inactive_inverted_count} 暂停倒挂
      </Badge>,
    )
  }
  if (group.exempt_inverted_count > 0) {
    badges.push(
      <Badge key="exempt-inverted" variant="outline" className="border-border px-1.5 py-0 text-[0.75rem] text-muted-foreground">
        {group.exempt_inverted_count} 已豁免
      </Badge>,
    )
  }
  if (group.unmatched_count > 0) {
    badges.push(
      <Badge key="unmatched" variant="outline" className="border-warning/30 px-1.5 py-0 text-[0.75rem] text-warning">
        {group.unmatched_count} 未匹配
      </Badge>,
    )
  }
  if (badges.length === 0) {
    badges.push(
      <Badge key="safe" variant="outline" className="border-success/30 px-1.5 py-0 text-[0.75rem] text-success">
        正常
      </Badge>,
    )
  }
  return <>{badges}</>
}

