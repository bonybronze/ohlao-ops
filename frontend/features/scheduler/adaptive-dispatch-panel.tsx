"use client"

import { useEffect, useMemo, useRef, useState } from "react"
import { toast } from "sonner"
import { ChevronDown, History, Layers3, Play, RefreshCw, RotateCcw, Save, ShieldCheck, SlidersHorizontal, Undo2 } from "lucide-react"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card"
import { Input } from "@/components/ui/input"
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
import { relativeTime } from "@/lib/format"
import { toastWithUndo } from "@/lib/undo-stack"
import { cn } from "@/lib/utils"
import type {
  AdaptiveDispatchMode,
  AdaptiveDispatchPreset,
  OHLaoAdaptiveDispatchPatch,
  OHLaoAdaptiveDispatchSnapshot,
  OHLaoAdaptiveRecalibrateResult,
  OHLaoAdaptiveRollbackResult,
  OHLaoSchedulerGroup,
} from "@/lib/api-types"
import {
  adaptiveModeLabel,
  adaptiveModeTone,
  ms,
  percent,
  rateGuardScheduleLabel,
  type AdaptiveDispatchDraft,
  type ConfirmFn,
} from "@/features/scheduler/shared"

export { adaptiveModeLabel, adaptiveModeTone, rateGuardScheduleLabel }

export const ADAPTIVE_PRESETS: Array<{
  id: Exclude<AdaptiveDispatchPreset, "custom">
  label: string
  hint: string
  confirmationSeconds: string
  cooldownSeconds: string
  minAvailablePerGroup: string
}> = [
  {
    id: "conservative",
    label: "保守",
    hint: "180s 确认 / 10m 冷却 / 保底 3 路",
    confirmationSeconds: "180",
    cooldownSeconds: "600",
    minAvailablePerGroup: "3",
  },
  {
    id: "balanced",
    label: "平衡",
    hint: "60s 确认 / 5m 冷却 / 保底 2 路",
    confirmationSeconds: "60",
    cooldownSeconds: "300",
    minAvailablePerGroup: "2",
  },
  {
    id: "aggressive",
    label: "激进",
    hint: "30s 确认 / 3m 冷却 / 保底 1 路",
    confirmationSeconds: "30",
    cooldownSeconds: "180",
    minAvailablePerGroup: "1",
  },
]

export function AdaptiveDispatchPanel({
  snapshot,
  groups = [],
  loading,
  confirm,
  onSaved,
}: {
  snapshot: OHLaoAdaptiveDispatchSnapshot | null
  groups?: OHLaoSchedulerGroup[]
  loading: boolean
  confirm: ConfirmFn
  onSaved: (snapshot: OHLaoAdaptiveDispatchSnapshot) => void
}) {
  const [draft, setDraft] = useState<AdaptiveDispatchDraft>(() => adaptiveToDraft(snapshot))
  const [configExpanded, setConfigExpanded] = useState(false)
  const [saving, setSaving] = useState(false)
  const [running, setRunning] = useState(false)
  const [rollingBack, setRollingBack] = useState(false)
  const [recalibrating, setRecalibrating] = useState(false)
  const current = adaptiveToDraft(snapshot)
  const dirty = JSON.stringify(draft) !== JSON.stringify(current)
  const run = snapshot?.run
  const appliedCount = snapshot?.applied_count ?? 0
  const events = snapshot?.events ?? []

  const attention = useMemo(() => {
    const states = snapshot?.states ?? []
    const isObserve = (snapshot?.config?.mode ?? "observe") === "observe"
    return states
      .filter((item) =>
        isObserve
          ? item.planned_changed || item.planned_blocked || item.recommended_state !== "healthy"
          : item.recommended_state !== "healthy" || item.priority_applied || item.pause_applied || item.planned_changed,
      )
      .sort(
        (a, b) =>
          Number(b.planned_blocked) - Number(a.planned_blocked) ||
          Number(b.planned_changed) - Number(a.planned_changed) ||
          b.source_error_rate_1m - a.source_error_rate_1m,
      )
      .slice(0, 16)
  }, [snapshot?.config?.mode, snapshot?.states])

  const draftRef = useRef(draft)
  draftRef.current = draft
  const syncedDraftJsonRef = useRef<string>(JSON.stringify(adaptiveToDraft(snapshot)))

  useEffect(() => {
    const next = adaptiveToDraft(snapshot)
    const nextJson = JSON.stringify(next)
    if (nextJson === syncedDraftJsonRef.current) return
    const currentDraftJson = JSON.stringify(draftRef.current)
    // 仅首次同步或草稿未被用户修改（或已与最新快照一致）时才刷新草稿，防止后台轮询覆盖未保存编辑
    if (currentDraftJson !== syncedDraftJsonRef.current && currentDraftJson !== nextJson) {
      return
    }
    syncedDraftJsonRef.current = nextJson
    if (currentDraftJson !== nextJson) {
      setDraft(next)
    }
  }, [snapshot])

  function resetDraft() {
    const next = adaptiveToDraft(snapshot)
    syncedDraftJsonRef.current = JSON.stringify(next)
    setDraft(next)
  }

  function applyPreset(presetId: Exclude<AdaptiveDispatchPreset, "custom">) {
    const preset = ADAPTIVE_PRESETS.find((item) => item.id === presetId)
    if (!preset) return
    setDraft((prev) => ({
      ...prev,
      preset: preset.id,
      confirmationSeconds: preset.confirmationSeconds,
      cooldownSeconds: preset.cooldownSeconds,
      minAvailablePerGroup: preset.minAvailablePerGroup,
    }))
  }

  function toggleGroupID(groupID: number) {
    setDraft((prev) => {
      const exists = prev.enabledGroupIds.includes(groupID)
      const next = exists
        ? prev.enabledGroupIds.filter((id) => id !== groupID)
        : [...prev.enabledGroupIds, groupID].sort((a, b) => a - b)
      return { ...prev, enabledGroupIds: next }
    })
  }

  function draftToPatch(d: AdaptiveDispatchDraft): OHLaoAdaptiveDispatchPatch {
    return {
      enabled: d.enabled,
      mode: d.mode,
      preset: d.preset,
      priority_profile: d.priorityProfile,
      enabled_group_ids: d.enabledGroupIds,
      auto_priority: d.autoPriority,
      auto_pause: d.autoPause,
      auto_recover: d.autoRecover,
      balance_guard_enabled: d.balanceGuardEnabled,
      half_open_probe_enabled: d.halfOpenProbeEnabled,
      min_available_per_group: numericAdaptiveValue(d.minAvailablePerGroup, 2),
      queue_guard_enabled: d.queueGuardEnabled,
      queue_depth_threshold: numericAdaptiveValue(d.queueDepthThreshold, 100),
      interval_seconds: numericAdaptiveValue(d.intervalSeconds, 30),
      confirmation_seconds: numericAdaptiveValue(d.confirmationSeconds, 60),
      cooldown_seconds: numericAdaptiveValue(d.cooldownSeconds, 300),
      observe_priority: numericAdaptiveValue(d.observePriority, 300),
      degraded_priority: numericAdaptiveValue(d.degradedPriority, 600),
      open_priority: numericAdaptiveValue(d.openPriority, 999),
    }
  }

  async function saveAdaptive() {
    if (!snapshot || !dirty) return
    const previousDraft = current
    if (draft.enabled && draft.mode === "full") {
      const ok = await confirm({
        title: `切换为${adaptiveModeLabel(draft.mode)}？`,
        description:
          "Full 模式会自动调整优先级，并对达到硬错误阈值的来源执行临时停调（受组内保底数保护）。",
        confirmLabel: "保存并启用",
        destructive: true,
      })
      if (!ok) return
    }

    const payload = draftToPatch(draft)
    setSaving(true)
    try {
      const result = await apiFetch<OHLaoAdaptiveDispatchSnapshot>("/ohlao/scheduler/adaptive", {
        method: "PATCH",
        body: JSON.stringify(payload),
      })
      const next = adaptiveToDraft(result)
      syncedDraftJsonRef.current = JSON.stringify(next)
      setDraft(next)
      onSaved(result)
      toastWithUndo(`调度策略已保存（${adaptiveModeLabel(result.config.mode)}）`, {
        duration: 5500,
        undo: async () => {
          try {
            const reverted = await apiFetch<OHLaoAdaptiveDispatchSnapshot>("/ohlao/scheduler/adaptive", {
              method: "PATCH",
              body: JSON.stringify(draftToPatch(previousDraft)),
            })
            const revDraft = adaptiveToDraft(reverted)
            syncedDraftJsonRef.current = JSON.stringify(revDraft)
            setDraft(revDraft)
            onSaved(reverted)
            toast.success(`已撤销，恢复调度策略（${adaptiveModeLabel(reverted.config.mode)}）`)
          } catch (err) {
            toast.error(err instanceof Error ? err.message : "撤销策略失败")
          }
        },
      })
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "调度策略保存失败")
    } finally {
      setSaving(false)
    }
  }

  async function runNow() {
    if (!snapshot || !draft.enabled) {
      toast.error("请先开启调度规则")
      return
    }
    setRunning(true)
    try {
      const result = await apiFetch<OHLaoAdaptiveDispatchSnapshot>("/ohlao/scheduler/adaptive/run", {
        method: "POST",
      })
      onSaved(result)
      toast.success(draft.mode === "observe" ? "规则演练评估已完成（未写入 Sub2API）" : "规则调度已执行")
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "立即评估失败")
    } finally {
      setRunning(false)
    }
  }

  async function rollbackBaseline() {
    if (!snapshot || appliedCount === 0) return
    const ok = await confirm({
      title: `将 ${appliedCount} 个被调度接管的账号恢复为人工基线？`,
      description: "将恢复自动调整前的原始优先级，并解除由自动调度触发的临时暂停，同时记录回滚审计流水。",
      confirmLabel: "一键回滚",
      destructive: true,
    })
    if (!ok) return

    setRollingBack(true)
    try {
      const res = await apiFetch<OHLaoAdaptiveRollbackResult>("/ohlao/scheduler/adaptive/rollback", {
        method: "POST",
      })
      if (res.snapshot) {
        onSaved(res.snapshot)
      }
      if (res.failed > 0) {
        const firstErr = Array.isArray(res.errors) ? (res.errors[0] ?? "") : ""
        toast.warning(`已回滚 ${res.rolled_back} 个账号，${res.failed} 个失败：${firstErr}`)
      } else {
        toast.success(`已将 ${res.rolled_back} 个账号恢复至人工基线`)
      }
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "一键回滚失败")
    } finally {
      setRollingBack(false)
    }
  }

  async function recalibrateBaseline() {
    if (!snapshot) return
    setRecalibrating(true)
    try {
      const res = await apiFetch<OHLaoAdaptiveRecalibrateResult>("/ohlao/scheduler/adaptive/recalibrate", {
        method: "POST",
      })
      if (res.snapshot) {
        onSaved(res.snapshot)
      }
      toast.success(`基线校准完成：已清理 ${res.recalibrated} 个滞留/停调账号状态`)
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "基线校准失败")
    } finally {
      setRecalibrating(false)
    }
  }

  const busy = loading || saving || running || rollingBack || recalibrating
  const poolCounts = snapshot?.counts ?? {}
  const poolItems = [
    { key: "healthy", label: "健康", value: poolCounts.healthy ?? 0, tone: "bg-success/80", text: "text-success" },
    { key: "observe", label: "观察", value: poolCounts.observe ?? 0, tone: "bg-primary/75", text: "text-primary" },
    { key: "degraded", label: "降级", value: poolCounts.degraded ?? 0, tone: "bg-warning/85", text: "text-warning" },
    { key: "half_open", label: "探活", value: poolCounts.half_open ?? 0, tone: "bg-brand/80", text: "text-brand" },
    { key: "open", label: "熔断", value: poolCounts.open ?? 0, tone: "bg-danger/85", text: "text-danger" },
  ]
  const poolTotal = poolItems.reduce((sum, item) => sum + item.value, 0)

  return (
    <Card className="border border-border shadow-none">
      <CardHeader className="flex flex-col gap-3 pb-3 xl:flex-row xl:items-center xl:justify-between">
        <div className="flex min-w-0 items-center gap-2.5">
          <ShieldCheck className="size-4 shrink-0 text-muted-foreground" />
          <div className="min-w-0">
            <CardTitle className="text-base font-semibold">动态健康调度策略</CardTitle>
            <p className="mt-1 text-xs text-muted-foreground">
              {run?.last_run_at ? `最近评估 ${relativeTime(run.last_run_at)} · ${run.duration_ms}ms` : "尚无评估记录"}
              {run?.last_result ? ` · ${run.last_result}` : ""}
            </p>
          </div>
        </div>
        <div className="flex flex-wrap items-center gap-2">
          <Badge variant="outline" className={draft.enabled ? "border-success/30 text-success" : "text-muted-foreground"}>
            {draft.enabled ? "任务已开启" : "任务已关闭"}
          </Badge>
          <Badge variant="outline" className={adaptiveModeTone(draft.mode)}>
            {adaptiveModeLabel(draft.mode)}
          </Badge>
          <Badge variant="outline" className="text-muted-foreground">
            {adaptivePresetLabel(draft.preset)}
          </Badge>
          <Badge variant="outline" className={snapshot?.can_write ? "border-success/30 text-success" : "border-warning/30 text-warning"}>
            Sub2 写入 {snapshot?.can_write ? "可用" : "锁定"}
          </Badge>
          <Button
            type="button"
            variant="outline"
            size="sm"
            className="gap-1.5"
            onClick={recalibrateBaseline}
            disabled={!snapshot || busy}
            title="清理历史滞留死锁并将 OPS 基准优先级重锚为当前 Sub2API 线上值"
          >
            <RefreshCw className={cn("size-3.5", recalibrating && "animate-spin motion-reduce:animate-none")} />
            {recalibrating ? "校准中" : "校准基线"}
          </Button>
          <Button
            type="button"
            variant="outline"
            size="sm"
            className="gap-1.5"
            onClick={rollbackBaseline}
            disabled={!snapshot || appliedCount === 0 || !snapshot.can_write || busy}
            title={appliedCount === 0 ? "当前没有被自动调度修改的账号" : "将所有被接管账号恢复至人工基线优先级"}
          >
            <Undo2 className="size-3.5" />
            {rollingBack ? "回滚中" : `一键回滚人工基线${appliedCount > 0 ? ` (${appliedCount})` : ""}`}
          </Button>
          <Button
            type="button"
            variant={configExpanded || dirty ? "secondary" : "outline"}
            size="sm"
            className="gap-1.5"
            aria-expanded={configExpanded || dirty}
            onClick={() => setConfigExpanded((prev) => !prev)}
          >
            <SlidersHorizontal className="size-3.5" />
            {configExpanded || dirty ? "收起策略参数" : "策略参数"}
          </Button>
          <Button type="button" variant="outline" size="sm" className="gap-1.5" onClick={resetDraft} disabled={!dirty || busy}>
            <RotateCcw className="size-3.5" />
            恢复当前
          </Button>
          <Button type="button" variant="outline" size="sm" className="gap-1.5" title={dirty ? "请先保存策略配置" : "立即执行一轮实时指标评估"} onClick={runNow} disabled={!snapshot || !draft.enabled || dirty || busy}>
            <Play className={cn("size-3.5", running && "animate-pulse motion-reduce:animate-none")} />
            {running ? "评估中" : "立即评估"}
          </Button>
          <Button type="button" variant="outline" size="sm" className="gap-1.5" onClick={saveAdaptive} disabled={!snapshot || !dirty || busy}>
            <Save className="size-3.5" />
            {saving ? "保存中" : "保存策略"}
          </Button>
        </div>
      </CardHeader>

      <CardContent className="space-y-3">
        <div className="grid overflow-hidden rounded-[var(--ui-radius)] border border-border/70 sm:grid-cols-2 xl:grid-cols-5">
          <AdaptiveMetric label="扫描账号" value={`${run?.accounts ?? 0}`} />
          <AdaptiveMetric label="评估决策" value={`${run?.decisions ?? 0}`} />
          <AdaptiveMetric label="已执行写回" value={`${run?.applied ?? 0}`} tone={(run?.applied ?? 0) > 0 ? "warning" : "muted"} />
          <AdaptiveMetric label="拟议变更" value={`${run?.planned_changes ?? 0}`} tone={(run?.planned_changes ?? 0) > 0 ? "warning" : "muted"} />
          <AdaptiveMetric label="保底拦截" value={`${run?.blocked ?? 0}`} tone={(run?.blocked ?? 0) > 0 ? "danger" : "muted"} />
        </div>

        {poolTotal > 0 ? (
          <div className="space-y-1.5 rounded-[var(--ui-radius)] border border-border/60 bg-background/50 px-3 py-2">
            <div className="flex flex-wrap items-center justify-between gap-2 text-[0.75rem]">
              <span className="font-medium text-foreground">五态健康池分布（共 {poolTotal} 个账号）</span>
              <div className="flex flex-wrap items-center gap-3">
                {poolItems.map((item) => (
                  <span key={item.key} className="inline-flex items-center gap-1 font-mono">
                    <span className={cn("size-2 rounded-full", item.tone)} />
                    <span className="text-muted-foreground">{item.label}</span>
                    <span className={cn("font-semibold", item.value > 0 ? item.text : "text-muted-foreground")}>{item.value}</span>
                  </span>
                ))}
              </div>
            </div>
            <div className="flex h-1.5 w-full overflow-hidden rounded-full bg-muted/60">
              {poolItems.map((item) =>
                item.value > 0 ? (
                  <div
                    key={item.key}
                    className={item.tone}
                    style={{ width: `${(item.value / poolTotal) * 100}%` }}
                    title={`${item.label}: ${item.value}`}
                  />
                ) : null,
              )}
            </div>
          </div>
        ) : null}

        {configExpanded || dirty ? (
        <div className="space-y-3">
        <div className="grid grid-cols-1 gap-2 lg:grid-cols-3">
          <label className="flex min-h-16 items-center justify-between gap-3 rounded-[var(--ui-radius)] border border-border/60 px-3 py-2.5">
            <div className="min-w-0">
              <p className="text-xs font-medium text-foreground">运行模式</p>
              <p className="mt-0.5 text-[0.75rem] text-muted-foreground">Observe 只预览不写 Sub2API</p>
            </div>
            <Select value={draft.mode} disabled={busy} onValueChange={(value) => setDraft((prev) => ({ ...prev, mode: value as AdaptiveDispatchMode }))}>
              <SelectTrigger className="h-8 w-36 text-xs" aria-label="运行模式"><SelectValue /></SelectTrigger>
              <SelectContent>
                <SelectItem value="observe">仅观测 (演练)</SelectItem>
                <SelectItem value="priority">自动调权</SelectItem>
                <SelectItem value="full">调权 + 临停</SelectItem>
              </SelectContent>
            </Select>
          </label>

          <label className="flex min-h-16 items-center justify-between gap-3 rounded-[var(--ui-radius)] border border-border/60 px-3 py-2.5">
            <div className="min-w-0">
              <p className="text-xs font-medium text-foreground">评估周期</p>
              <p className="mt-0.5 text-[0.75rem] text-muted-foreground">短窗实时同步采集周期</p>
            </div>
            <Select value={draft.intervalSeconds} disabled={busy} onValueChange={(intervalSeconds) => setDraft((prev) => ({ ...prev, intervalSeconds }))}>
              <SelectTrigger className="h-8 w-28 text-xs" aria-label="评估周期"><SelectValue /></SelectTrigger>
              <SelectContent>
                <SelectItem value="15">15 秒</SelectItem>
                <SelectItem value="30">30 秒</SelectItem>
                <SelectItem value="60">1 分钟</SelectItem>
                <SelectItem value="120">2 分钟</SelectItem>
                <SelectItem value="300">5 分钟</SelectItem>
                <SelectItem value="600">10 分钟</SelectItem>
                <SelectItem value="900">15 分钟</SelectItem>
                <SelectItem value="1800">30 分钟</SelectItem>
              </SelectContent>
            </Select>
          </label>

          <section className="flex min-h-16 items-center justify-between gap-3 rounded-[var(--ui-radius)] border border-border/60 px-3 py-2.5">
            <div className="min-w-0">
              <p className="text-xs font-medium text-foreground">策略预设</p>
              <p className="mt-0.5 text-[0.75rem] text-muted-foreground">
                {draft.preset === "custom" ? "当前已定制高级阈值" : ADAPTIVE_PRESETS.find((item) => item.id === draft.preset)?.hint}
              </p>
            </div>
            <div className="grid shrink-0 grid-cols-3 overflow-hidden rounded-[var(--ui-radius)] border border-border/70 bg-muted/30 p-0.5 text-xs">
              {ADAPTIVE_PRESETS.map((preset) => (
                <button
                  key={preset.id}
                  type="button"
                  disabled={busy}
                  onClick={() => applyPreset(preset.id)}
                  className={cn(
                    "h-7 rounded-sm px-2.5 transition-colors duration-200",
                    draft.preset === preset.id ? "bg-background text-foreground shadow-sm" : "text-muted-foreground hover:text-foreground",
                  )}
                >
                  {preset.label}
                </button>
              ))}
            </div>
          </section>
        </div>

        <div className="grid grid-cols-1 gap-2 sm:grid-cols-2 xl:grid-cols-3">
          <AdaptiveToggle label="后台调度任务" checked={draft.enabled} disabled={busy} onCheckedChange={(enabled) => setDraft((prev) => ({ ...prev, enabled }))} />
          <AdaptiveToggle label="自动调整优先级" checked={draft.autoPriority} disabled={busy} onCheckedChange={(autoPriority) => setDraft((prev) => ({ ...prev, autoPriority }))} />
          <AdaptiveToggle label="自动临时停用 (Full)" checked={draft.autoPause} disabled={busy || draft.mode !== "full"} onCheckedChange={(autoPause) => setDraft((prev) => ({ ...prev, autoPause }))} />
          <AdaptiveToggle label="故障恢复后自动回升" checked={draft.autoRecover} disabled={busy} onCheckedChange={(autoRecover) => setDraft((prev) => ({ ...prev, autoRecover }))} />
          <AdaptiveToggle label="低余额渠道前瞻降权" checked={draft.balanceGuardEnabled} disabled={busy} onCheckedChange={(balanceGuardEnabled) => setDraft((prev) => ({ ...prev, balanceGuardEnabled }))} />
          <AdaptiveToggle
            label="Half-Open 主动探活"
            hint="仅非演练模式 + 10 分钟冷却生效；注意 Sub2API 测试遇 401/402/403 可能标记账号错误"
            checked={draft.halfOpenProbeEnabled}
            disabled={busy || draft.mode === "observe"}
            onCheckedChange={(halfOpenProbeEnabled) => setDraft((prev) => ({ ...prev, halfOpenProbeEnabled }))}
          />
        </div>

        <div className="grid gap-2 xl:grid-cols-[minmax(0,1fr)_minmax(0,1.25fr)]">
          <section className="flex min-h-16 items-center justify-between gap-3 rounded-[var(--ui-radius)] border border-border/60 px-3 py-2.5">
            <div className="min-w-0">
              <p className="text-xs font-medium text-foreground">常规优先目标</p>
              <p className="mt-0.5 text-[0.75rem] text-muted-foreground">
                {draft.priorityProfile === "profit" ? "稳定达标后优先考量毛利率与单位成本" : "保持健康阈值与延迟优先排序"}
              </p>
            </div>
            <div className="grid shrink-0 grid-cols-3 overflow-hidden rounded-[var(--ui-radius)] border border-border/70 bg-muted/30 p-0.5 text-xs">
              <button
                type="button"
                className={cn("h-7 rounded-sm px-2.5 transition-colors duration-200", draft.priorityProfile === "balanced" ? "bg-background text-foreground shadow-sm" : "text-muted-foreground hover:text-foreground")}
                disabled={busy}
                onClick={() => setDraft((prev) => ({ ...prev, priorityProfile: "balanced" }))}
              >
                平衡
              </button>
              <button
                type="button"
                className={cn("h-7 rounded-sm px-2.5 transition-colors duration-200", draft.priorityProfile === "performance" ? "bg-background text-foreground shadow-sm" : "text-muted-foreground hover:text-foreground")}
                disabled={busy}
                onClick={() => setDraft((prev) => ({ ...prev, priorityProfile: "performance" }))}
              >
                高性能
              </button>
              <button
                type="button"
                className={cn("h-7 rounded-sm px-2.5 transition-colors duration-200", draft.priorityProfile === "profit" ? "bg-background text-foreground shadow-sm" : "text-muted-foreground hover:text-foreground")}
                disabled={busy}
                onClick={() => setDraft((prev) => ({ ...prev, priorityProfile: "profit" }))}
              >
                高毛利
              </button>
            </div>
          </section>

          <section className="rounded-[var(--ui-radius)] border border-border/60 px-3 py-2.5">
            <div className="flex flex-wrap items-center justify-between gap-2">
              <div className="flex items-center gap-1.5 text-xs font-medium text-foreground">
                <Layers3 className="size-3.5 text-muted-foreground" />
                <span>灰度生效分组</span>
                <span className="font-normal text-[0.75rem] text-muted-foreground">
                  {draft.enabledGroupIds.length === 0 ? "当前对全部分组生效" : `仅对已选 ${draft.enabledGroupIds.length} 个分组生效`}
                </span>
              </div>
              {draft.enabledGroupIds.length > 0 ? (
                <button
                  type="button"
                  disabled={busy}
                  onClick={() => setDraft((prev) => ({ ...prev, enabledGroupIds: [] }))}
                  className="text-[0.75rem] text-primary hover:underline"
                >
                  清空（全量生效）
                </button>
              ) : null}
            </div>
            {groups.length > 0 ? (
              <div className="mt-2 flex flex-wrap gap-1.5">
                {groups.map((group) => {
                  const selected = draft.enabledGroupIds.includes(group.id)
                  return (
                    <button
                      key={group.id}
                      type="button"
                      disabled={busy}
                      onClick={() => toggleGroupID(group.id)}
                      className={cn(
                        "rounded-[var(--ui-radius)] border px-2 py-0.5 text-[0.75rem] transition-colors",
                        selected
                          ? "border-primary bg-primary/10 font-medium text-primary"
                          : "border-border/70 bg-background/70 text-muted-foreground hover:text-foreground",
                      )}
                    >
                      {group.name}
                    </button>
                  )
                })}
              </div>
            ) : (
              <p className="mt-1.5 text-[0.75rem] text-muted-foreground">
                未加载到分组列表；留空即代表全量分组均参与自动调度。
              </p>
            )}
          </section>
        </div>

        <details className="rounded-[var(--ui-radius)] border border-border/60 bg-background/50 px-3 py-2">
          <summary className="flex cursor-pointer list-none items-center justify-between text-xs font-medium text-foreground">
            <span>高级安全与优先级阈值</span>
            <ChevronDown className="size-3.5 text-muted-foreground" />
          </summary>
          <div className="mt-3 grid grid-cols-1 gap-2 sm:grid-cols-2 lg:grid-cols-4">
            <label className="space-y-1">
              <span className="block text-[0.75rem] text-muted-foreground">确认防抖 (秒)</span>
              <Input
                type="number"
                min={30}
                max={3600}
                disabled={busy}
                className="h-8 font-mono text-xs"
                value={draft.confirmationSeconds}
                onChange={(e) => setDraft((prev) => ({ ...prev, preset: "custom", confirmationSeconds: e.target.value }))}
              />
            </label>
            <label className="space-y-1">
              <span className="block text-[0.75rem] text-muted-foreground">熔断冷却 (秒)</span>
              <Input
                type="number"
                min={30}
                max={86400}
                disabled={busy}
                className="h-8 font-mono text-xs"
                value={draft.cooldownSeconds}
                onChange={(e) => setDraft((prev) => ({ ...prev, preset: "custom", cooldownSeconds: e.target.value }))}
              />
            </label>
            <label className="space-y-1">
              <span className="block text-[0.75rem] text-muted-foreground">每组最少保底可用数</span>
              <Input
                type="number"
                min={1}
                max={100}
                disabled={busy}
                className="h-8 font-mono text-xs"
                value={draft.minAvailablePerGroup}
                onChange={(e) => setDraft((prev) => ({ ...prev, preset: "custom", minAvailablePerGroup: e.target.value }))}
              />
            </label>
            <label className="space-y-1">
              <span className="block text-[0.75rem] text-muted-foreground">队列深度降噪阈值</span>
              <Input
                type="number"
                min={1}
                disabled={busy || !draft.queueGuardEnabled}
                className="h-8 font-mono text-xs"
                value={draft.queueDepthThreshold}
                onChange={(e) => setDraft((prev) => ({ ...prev, preset: "custom", queueDepthThreshold: e.target.value }))}
              />
            </label>
            <label className="space-y-1">
              <span className="block text-[0.75rem] text-muted-foreground">Observe 目标优先级</span>
              <Input
                type="number"
                min={1}
                max={999}
                disabled={busy}
                className="h-8 font-mono text-xs"
                value={draft.observePriority}
                onChange={(e) => setDraft((prev) => ({ ...prev, preset: "custom", observePriority: e.target.value }))}
              />
            </label>
            <label className="space-y-1">
              <span className="block text-[0.75rem] text-muted-foreground">Degraded 目标优先级</span>
              <Input
                type="number"
                min={1}
                max={999}
                disabled={busy}
                className="h-8 font-mono text-xs"
                value={draft.degradedPriority}
                onChange={(e) => setDraft((prev) => ({ ...prev, preset: "custom", degradedPriority: e.target.value }))}
              />
            </label>
            <label className="space-y-1">
              <span className="block text-[0.75rem] text-muted-foreground">Open 目标优先级</span>
              <Input
                type="number"
                min={1}
                max={999}
                disabled={busy}
                className="h-8 font-mono text-xs"
                value={draft.openPriority}
                onChange={(e) => setDraft((prev) => ({ ...prev, preset: "custom", openPriority: e.target.value }))}
              />
            </label>
            <div className="flex items-center justify-between gap-2 rounded-[var(--ui-radius)] border border-border/60 px-2.5 py-1.5">
              <span className="text-[0.75rem] text-foreground">队列深时放宽延迟降级</span>
              <Switch
                checked={draft.queueGuardEnabled}
                disabled={busy}
                onCheckedChange={(queueGuardEnabled) => setDraft((prev) => ({ ...prev, queueGuardEnabled }))}
                aria-label="队列保护"
              />
            </div>
          </div>
        </details>
        </div>
        ) : null}

        {run?.last_error ? (
          <div className="rounded-[var(--ui-radius)] border border-danger/30 bg-danger/5 px-3 py-2 text-xs text-danger">{run.last_error}</div>
        ) : null}

        {snapshot && attention.length > 0 ? (
          <div className="rounded-[var(--ui-radius)] border border-border/70">
            <Table className="w-full min-w-[1120px] table-fixed" ariaLabel="自适应调度关注来源列表">
              <colgroup>
                <col className="w-[15%]" />
                <col className="w-[9%]" />
                <col className="w-[10%]" />
                <col className="w-[11%]" />
                <col className="w-[11%]" />
                <col className="w-[12%]" />
                <col className="w-[9%]" />
                <col className="w-[10%]" />
                <col className="w-[13%]" />
              </colgroup>
              <TableHeader className="bg-muted/35">
                <TableRow>
                  <TableHead>来源</TableHead>
                  <TableHead>状态</TableHead>
                  <TableHead>当前实际</TableHead>
                  <TableHead>{snapshot.config?.mode === "observe" ? "演练拟议" : "最近动作"}</TableHead>
                  <TableHead>短窗</TableHead>
                  <TableHead>15 分钟</TableHead>
                  <TableHead>TTFT P90</TableHead>
                  <TableHead>折后毛利</TableHead>
                  <TableHead>判定原因</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {attention.map((item) => (
                  <TableRow key={item.account_id}>
                    <TableCell className="whitespace-normal">
                      <p className="truncate text-sm font-medium text-foreground" title={item.account_name}>{item.account_name || `#${item.account_id}`}</p>
                      <div className="mt-0.5 flex flex-wrap items-center gap-1">
                        <span className="text-xs text-muted-foreground">{item.platform || "-"}</span>
                        {item.channel_degraded ? (
                          <span className="rounded bg-warning/15 px-1.5 py-px text-xs font-medium text-warning">
                            渠道联动降门槛
                          </span>
                        ) : null}
                        {item.quota_remaining_pct != null ? (
                          <span
                            className={cn(
                              "rounded px-1.5 py-px font-mono text-xs tabular-nums",
                              item.quota_remaining_pct < 15
                                ? "bg-warning/15 text-warning"
                                : "bg-brand/10 text-brand",
                            )}
                          >
                            余量 {item.quota_remaining_pct.toFixed(0)}%
                          </span>
                        ) : null}
                      </div>
                    </TableCell>
                    <TableCell className="whitespace-normal">
                      <AdaptiveStateBadge state={item.recommended_state} />
                      {item.native_cooldown_reason ? (
                        <p className="mt-0.5 text-xs text-warning">
                          原生冷却({item.native_cooldown_reason})
                        </p>
                      ) : null}
                    </TableCell>
                    <TableCell className="whitespace-nowrap font-mono text-sm">
                      P{item.actual_priority} · {item.actual_available ? "可用" : "停用"}
                    </TableCell>
                    <TableCell className="whitespace-nowrap">
                      <p className="font-mono text-sm">P{item.planned_priority || item.actual_priority} · {item.planned_available ? "可用" : "停用"}</p>
                      <p className={cn("mt-0.5 text-xs", item.planned_blocked ? "text-warning" : "text-muted-foreground")}>
                        {plannedActionLabel(item.planned_action || item.last_action)}
                      </p>
                    </TableCell>
                    <TableCell className="whitespace-normal font-mono text-sm break-words">{item.hard_errors_1m + item.soft_errors_1m}/{item.attempts_1m} · {percent(item.source_error_rate_1m)}</TableCell>
                    <TableCell className="whitespace-normal font-mono text-sm break-words">
                      <p>{item.source_errors_15m}/{item.attempts_15m} · {percent(item.source_error_rate_15m)}</p>
                      {(item.ewma_error_rate ?? 0) > 0 ? (
                        <p className="mt-0.5 text-xs text-muted-foreground">EWMA {percent(item.ewma_error_rate ?? 0)}</p>
                      ) : null}
                    </TableCell>
                    <TableCell className="whitespace-normal font-mono text-sm">
                      <p>{ms(item.long_ttft_p90_ms || item.short_ttft_p90_ms)}</p>
                      {(item.group_ttft_baseline_ms ?? 0) > 0 ? (
                        <p className="mt-0.5 truncate text-xs text-muted-foreground" title={`组基线 ${ms(item.group_ttft_baseline_ms ?? 0)}`}>组基线 {ms(item.group_ttft_baseline_ms ?? 0)}</p>
                      ) : null}
                    </TableCell>
                    <TableCell className="whitespace-normal">
                      {item.profit_known ? (
                        <div>
                          <p className={cn("font-mono text-sm font-medium", (item.profit_margin_1h ?? 0) < 0.12 ? "text-warning" : "text-success")}>
                            {((item.profit_margin_1h ?? 0) * 100).toFixed(1)}%
                          </p>
                          <p className="mt-0.5 truncate text-xs text-muted-foreground" title={`${costSourceLabel(item.cost_source)}${item.discount_rate && item.discount_rate > 0 && item.discount_rate !== 1 ? ` · ${item.discount_rate.toFixed(2)}x` : ""}`}>
                            {costSourceLabel(item.cost_source)}
                            {item.discount_rate && item.discount_rate > 0 && item.discount_rate !== 1
                              ? ` · ${item.discount_rate.toFixed(2)}x`
                              : ""}
                          </p>
                        </div>
                      ) : (
                        <span className="text-sm text-muted-foreground">-</span>
                      )}
                    </TableCell>
                    <TableCell className="whitespace-normal">
                      <p className="line-clamp-2 text-xs leading-5 text-muted-foreground" title={item.planned_reason || item.last_reason}>
                        {(item.planned_reason || item.last_reason) || "-"}
                      </p>
                    </TableCell>
                  </TableRow>
                ))}
              </TableBody>
            </Table>
          </div>
        ) : null}

        <div className="rounded-[var(--ui-radius)] border border-border/70">
          <div className="flex items-center justify-between gap-2 border-b border-border/70 bg-background/60 px-3 py-2">
            <div className="flex items-center gap-1.5 text-xs font-medium text-foreground">
              <History className="size-3.5 text-muted-foreground" />
              <span>近期自动变更审计流水</span>
            </div>
            <span className="text-[0.75rem] text-muted-foreground">保留最近 30 条写回 / 回滚 / AI 采纳记录</span>
          </div>
          {events.length > 0 ? (
            <div className="max-h-60 overflow-auto">
              <Table className="w-full min-w-[780px] table-fixed" ariaLabel="近期自动变更审计流水">
                <colgroup>
                  <col className="w-[11%]" />
                  <col className="w-[17%]" />
                  <col className="w-[15%]" />
                  <col className="w-[12%]" />
                  <col className="w-[14%]" />
                  <col className="w-[31%]" />
                </colgroup>
                <TableHeader className="bg-muted/35">
                  <TableRow>
                    <TableHead>时间</TableHead>
                    <TableHead>账号</TableHead>
                    <TableHead>分组</TableHead>
                    <TableHead>动作</TableHead>
                    <TableHead>优先级变更</TableHead>
                    <TableHead>原因</TableHead>
                  </TableRow>
                </TableHeader>
                <TableBody>
                  {events.map((ev) => (
                    <TableRow key={ev.id}>
                      <TableCell className="whitespace-nowrap text-xs text-muted-foreground">{relativeTime(ev.created_at)}</TableCell>
                      <TableCell className="truncate text-sm font-medium text-foreground" title={ev.account_name}>{ev.account_name || `#${ev.account_id}`}</TableCell>
                      <TableCell className="truncate text-xs text-muted-foreground" title={ev.group_names}>{ev.group_names || "-"}</TableCell>
                      <TableCell>
                        <Badge variant="outline" className="text-xs">{plannedActionLabel(ev.action)}</Badge>
                      </TableCell>
                      <TableCell className="whitespace-nowrap font-mono text-sm">P{ev.previous_priority} → P{ev.target_priority}</TableCell>
                      <TableCell className="truncate text-xs text-muted-foreground" title={ev.reason}>{ev.reason || "-"}</TableCell>
                    </TableRow>
                  ))}
                </TableBody>
              </Table>
            </div>
          ) : (
            <p className="px-3 py-3 text-xs text-muted-foreground">尚无自动写回、人工回滚或 AI 采纳变更记录。</p>
          )}
        </div>
      </CardContent>
    </Card>
  )
}

export function AdaptiveMetric({ label, value, tone = "muted" }: { label: string; value: string; tone?: "muted" | "warning" | "danger" }) {
  return (
    <div className="border-b border-border/70 px-3 py-2.5 last:border-b-0 sm:border-r xl:border-b-0 xl:last:border-r-0">
      <p className="text-[0.75rem] text-muted-foreground">{label}</p>
      <p className={cn("mt-1 font-mono text-base font-semibold", tone === "warning" && "text-warning", tone === "danger" && "text-danger")}>{value}</p>
    </div>
  )
}

export function AdaptiveToggle({ label, hint, checked, disabled, onCheckedChange }: { label: string; hint?: string; checked: boolean; disabled: boolean; onCheckedChange: (checked: boolean) => void }) {
  return (
    <div className="flex min-h-14 items-center justify-between gap-3 rounded-[var(--ui-radius)] border border-border/60 px-3 py-2">
      <div className="min-w-0">
        <span className="text-xs font-medium text-foreground">{label}</span>
        {hint ? <p className="mt-0.5 text-[0.75rem] leading-snug text-muted-foreground">{hint}</p> : null}
      </div>
      <Switch checked={checked} disabled={disabled} onCheckedChange={onCheckedChange} aria-label={label} />
    </div>
  )
}

export function AdaptiveStateBadge({ state }: { state: string }) {
  const label = state === "open" ? "临停" : state === "degraded" ? "降级" : state === "half_open" ? "探测" : state === "observe" ? "观察" : "正常"
  const tone = state === "open" ? "border-danger/30 text-danger" : state === "degraded" ? "border-warning/30 text-warning" : state === "healthy" ? "border-success/30 text-success" : "text-muted-foreground"
  return <Badge variant="outline" className={tone}>{label}</Badge>
}

export function adaptiveToDraft(snapshot: OHLaoAdaptiveDispatchSnapshot | null): AdaptiveDispatchDraft {
  const cfg = snapshot?.config
  return {
    enabled: cfg?.enabled ?? true,
    mode: cfg?.mode ?? "observe",
    preset: cfg?.preset ?? "balanced",
    priorityProfile: cfg?.priorityProfile ?? "profit",
    enabledGroupIds: Array.isArray(cfg?.enabled_group_ids) ? [...cfg.enabled_group_ids] : [],
    autoPriority: cfg?.autoPriority ?? true,
    autoPause: cfg?.autoPause ?? true,
    autoRecover: cfg?.autoRecover ?? true,
    balanceGuardEnabled: cfg?.balance_guard_enabled ?? true,
    halfOpenProbeEnabled: cfg?.half_open_probe_enabled ?? false,
    minAvailablePerGroup: String(cfg?.minAvailablePerGroup ?? 2),
    queueGuardEnabled: cfg?.queueGuardEnabled ?? true,
    queueDepthThreshold: String(cfg?.queueDepthThreshold ?? 100),
    intervalSeconds: String(adaptiveIntervalSeconds(cfg?.cron, 30)),
    confirmationSeconds: String(cfg?.confirmationSeconds ?? 60),
    cooldownSeconds: String(cfg?.cooldownSeconds ?? 300),
    observePriority: String(cfg?.observePriority ?? 300),
    degradedPriority: String(cfg?.degradedPriority ?? 600),
    openPriority: String(cfg?.openPriority ?? 999),
  }
}

export function numericAdaptiveValue(value: string, fallback: number) {
  const parsed = Number(value)
  return Number.isFinite(parsed) ? parsed : fallback
}

export function adaptiveIntervalSeconds(cron?: string, fallback = 30) {
  const value = cron?.trim() ?? ""
  const seconds = value.match(/^\*\/(\d+) \* \* \* \* \*$/)
  if (seconds) return Number(seconds[1])
  const minutes = value.match(/^0 \*\/(\d+) \* \* \* \*$/)
  if (minutes) return Number(minutes[1]) * 60
  const hours = value.match(/^0 0 \*\/(\d+) \* \* \*$/)
  if (hours) return Number(hours[1]) * 3600
  return fallback
}

export function adaptivePresetLabel(preset?: AdaptiveDispatchPreset) {
  if (preset === "conservative") return "保守预设"
  if (preset === "aggressive") return "激进预设"
  if (preset === "custom") return "自定义阈值"
  return "平衡预设"
}

export function plannedActionLabel(action?: string) {
  switch (action) {
    case "priority":
      return "自动调权"
    case "priority_pause":
      return "降权并临停"
    case "priority_recover":
      return "调权恢复"
    case "pause":
      return "自动临停"
    case "recover":
      return "恢复基线"
    case "rollback":
      return "人工回滚"
    case "recalibrate":
      return "基线校准"
    case "inactive_skip":
      return "停调跳过"
    case "native_cooldown":
      return "原生冷却避让"
    case "ai_auto_apply":
      return "AI 自动调权"
    case "ai_apply":
      return "AI 采纳执行"
    case "gray_skip":
      return "非灰度分组跳过"
    case "blocked":
      return "组内保底拦截"
    case "observe":
      return "演练仅观测"
    default:
      return "保持现状"
  }
}

export function costSourceLabel(source?: string) {
  switch (source) {
    case "ledger_daily":
      return "日账实测"
    case "realtime_1h":
      return "1h折后"
    case "contract_ratio":
      return "契约折后"
    default:
      return "实测"
  }
}
