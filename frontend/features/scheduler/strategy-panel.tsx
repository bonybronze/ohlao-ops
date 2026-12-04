"use client"

import { useEffect, useMemo, useRef, useState } from "react"
import { toast } from "sonner"
import { RotateCcw, Save } from "lucide-react"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card"
import { Input } from "@/components/ui/input"
import { Switch } from "@/components/ui/switch"
import { apiFetch } from "@/lib/api"
import { relativeTime } from "@/lib/format"
import type {
  OHLaoSchedulerSnapshot,
  OHLaoSchedulerStrategy,
  OHLaoSchedulerStrategyPayload,
  OHLaoSchedulerStrategyUpdate,
} from "@/lib/api-types"
import {
  formatOptionalNumber,
  formatWeight,
  SCHEDULER_PRESETS,
  SCHEDULER_WEIGHT_LABELS,
  type ConfirmFn,
  type SchedulerBooleanField,
  type SchedulerNumberField,
  type SchedulerStrategyDraft,
} from "@/features/scheduler/shared"
import { StrategyMetric } from "@/features/scheduler/account-views"

export function SchedulerStrategyPanel({
  strategy,
  canWrite,
  confirm,
  onSaved,
}: {
  strategy?: OHLaoSchedulerStrategy
  canWrite: boolean
  confirm: ConfirmFn
  onSaved: () => void
}) {
  const runtime = strategy?.runtime
  const fastPolicy = strategy?.openai_fast_policy
  const weightRows = useMemo(() => schedulerWeightRows(strategy), [strategy])
  const [draft, setDraft] = useState<SchedulerStrategyDraft>(() => strategyToDraft(strategy))
  const [dirty, setDirty] = useState(false)
  const [saving, setSaving] = useState(false)
  const enabledWeights = weightRows.filter((item) => (draft.weights[item.key] ?? "").trim() !== "")
  const controlsDisabled = !canWrite || saving
  const saveDisabled = !strategy || !canWrite || !dirty || saving

  const dirtyRef = useRef(dirty)
  dirtyRef.current = dirty
  const syncedStrategyJsonRef = useRef<string>(JSON.stringify(strategyToDraft(strategy)))

  useEffect(() => {
    const next = strategyToDraft(strategy)
    const nextJson = JSON.stringify(next)
    if (dirtyRef.current || nextJson === syncedStrategyJsonRef.current) return
    syncedStrategyJsonRef.current = nextJson
    setDraft(next)
    setDirty(false)
  }, [strategy])

  function setBooleanField(field: SchedulerBooleanField, value: boolean) {
    setDraft((prev) => ({ ...prev, [field]: value }))
    setDirty(true)
  }

  function setNumberField(field: SchedulerNumberField, value: string) {
    setDraft((prev) => ({ ...prev, [field]: value }))
    setDirty(true)
  }

  function setWeightField(key: string, value: string) {
    setDraft((prev) => ({ ...prev, weights: { ...prev.weights, [key]: value } }))
    setDirty(true)
  }

  function resetDraft() {
    const next = strategyToDraft(strategy)
    syncedStrategyJsonRef.current = JSON.stringify(next)
    setDraft(next)
    setDirty(false)
  }

  function clearWeights() {
    setDraft((prev) => {
      const weights = { ...prev.weights }
      for (const item of weightRows) weights[item.key] = ""
      return { ...prev, weights }
    })
    setDirty(true)
  }

  function applyPreset(preset: (typeof SCHEDULER_PRESETS)[number]) {
    setDraft((prev) => ({
      ...prev,
      advanced_enabled: true,
      sticky_weighted_enabled: preset.stickyWeighted,
      lb_top_k: preset.lbTopK,
      weights: { ...prev.weights, ...preset.weights },
    }))
    setDirty(true)
    toast.info(`${preset.label} 已写入草稿`)
  }

  async function saveStrategy() {
    if (!strategy || !canWrite) return

    let payload: OHLaoSchedulerStrategyPayload
    try {
      payload = buildStrategyPayload(draft, weightRows)
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "策略参数不合法")
      return
    }

    const ok = await confirm({
      title: "保存 Sub2API 高级调度策略？",
      description: "会写入 Sub2API settings 表。保存后请观察首Token、TPS、错误率和账号切换。",
      confirmLabel: "保存策略",
    })
    if (!ok) return

    setSaving(true)
    try {
      const result = await apiFetch<OHLaoSchedulerStrategyUpdate>("/ohlao/scheduler/strategy", {
        method: "PATCH",
        body: JSON.stringify(payload),
      })
      const next = strategyToDraft(result.strategy)
      syncedStrategyJsonRef.current = JSON.stringify(next)
      setDraft(next)
      setDirty(false)
      toast.success(`策略已保存，更新 ${result.updated.length} 项`)
      onSaved()
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "保存失败")
    } finally {
      setSaving(false)
    }
  }

  return (
    <Card className="border border-border shadow-none">
      <CardHeader className="flex flex-col gap-3 pb-3 xl:flex-row xl:items-center xl:justify-between">
        <div>
          <CardTitle className="text-base font-semibold">Sub2API 高级调度策略</CardTitle>
        </div>
        <div className="flex flex-wrap items-center gap-2">
          <Badge variant="outline" className={strategy?.advanced_enabled ? "border-success/30 text-success" : "border-warning/30 text-warning"}>
            高级调度 {strategy?.advanced_enabled ? "已开启" : "未开启"}
          </Badge>
          <Badge variant="outline" className={strategy?.sticky_weighted_enabled ? "border-success/30 text-success" : "text-muted-foreground"}>
            粘性加权 {strategy?.sticky_weighted_enabled ? "开" : "关"}
          </Badge>
          <Badge variant="outline" className={strategy?.subscription_priority_enabled ? "border-success/30 text-success" : "text-muted-foreground"}>
            订阅优先 {strategy?.subscription_priority_enabled ? "开" : "关"}
          </Badge>
          <Badge variant="outline" className={fastPolicy?.force_priority ? "border-success/30 text-success" : "text-muted-foreground"}>
            Fast {fastPolicy?.force_priority ? "强制 priority" : "直通"}
          </Badge>
          <Badge variant="outline" className={dirty ? "border-warning/30 text-warning" : "text-muted-foreground"}>
            {dirty ? "草稿未保存" : "已同步"}
          </Badge>
          <Button type="button" variant="outline" size="sm" className="gap-1.5" onClick={resetDraft} disabled={!dirty || saving}>
            <RotateCcw className="size-3.5" />
            恢复当前
          </Button>
          <Button type="button" variant="outline" size="sm" className="gap-1.5" onClick={saveStrategy} disabled={saveDisabled}>
            <Save className="size-3.5" />
            {saving ? "保存中" : "保存策略"}
          </Button>
        </div>
      </CardHeader>
      <CardContent className="space-y-3">
        <div className="grid grid-cols-2 gap-2 md:grid-cols-4 xl:grid-cols-6">
          <StrategyMetric label="默认并发" value={formatOptionalNumber(strategy?.default_concurrency)} hint="settings.default_concurrency" />
          <StrategyMetric label="TopK" value={formatOptionalNumber(strategy?.lb_top_k)} hint="空值表示使用默认策略" />
          <StrategyMetric label="未分组调度" value={strategy?.allow_ungrouped_key_scheduling ? "允许" : "禁止"} hint="allow_ungrouped_key_scheduling" tone={strategy?.allow_ungrouped_key_scheduling ? "warning" : "success"} />
          <StrategyMetric label="Outbox 积压" value={`${strategy?.outbox_backlog ?? 0}`} hint={strategy?.latest_outbox_at ? `最近 ${relativeTime(strategy.latest_outbox_at)}` : "无事件"} tone={(strategy?.outbox_backlog ?? 0) > 0 ? "warning" : "success"} />
          <StrategyMetric label="队列深度" value={formatOptionalNumber(runtime?.concurrency_queue_depth)} hint={runtime?.sampled_at ? `采样 ${relativeTime(runtime.sampled_at)}` : "暂无采样"} />
          <StrategyMetric label="账号切换" value={formatOptionalNumber(runtime?.account_switch_count)} hint="最新运行态采样" />
          <StrategyMetric
            label="Fast 策略"
            value={fastPolicy?.force_priority ? "强制" : "直通"}
            hint={fastPolicy?.error ? `配置异常：${fastPolicy.error}` : fastPolicy?.summary ?? "默认直通"}
            tone={fastPolicy?.force_priority ? "success" : fastPolicy?.error ? "warning" : "muted"}
          />
        </div>

        <div className="grid grid-cols-1 gap-2 md:grid-cols-2 xl:grid-cols-5">
          <StrategySwitch
            label="高级调度"
            hint="openai_advanced_scheduler_enabled"
            checked={draft.advanced_enabled}
            disabled={controlsDisabled}
            onCheckedChange={(checked) => setBooleanField("advanced_enabled", checked)}
          />
          <StrategySwitch
            label="粘性加权"
            hint="sticky weighted"
            checked={draft.sticky_weighted_enabled}
            disabled={controlsDisabled}
            onCheckedChange={(checked) => setBooleanField("sticky_weighted_enabled", checked)}
          />
          <StrategySwitch
            label="订阅优先"
            hint="subscription priority"
            checked={draft.subscription_priority_enabled}
            disabled={controlsDisabled}
            onCheckedChange={(checked) => setBooleanField("subscription_priority_enabled", checked)}
          />
          <StrategySwitch
            label="未分组调度"
            hint="allow ungrouped keys"
            checked={draft.allow_ungrouped_key_scheduling}
            disabled={controlsDisabled}
            onCheckedChange={(checked) => setBooleanField("allow_ungrouped_key_scheduling", checked)}
          />
          <StrategySwitch
            label="Fast 强制优先"
            hint="service_tier 统一写成 priority"
            checked={draft.fast_policy_force_priority}
            disabled={controlsDisabled}
            onCheckedChange={(checked) => setBooleanField("fast_policy_force_priority", checked)}
          />
        </div>

        <div className="grid grid-cols-1 gap-2 md:grid-cols-2 xl:grid-cols-4">
          <StrategyNumberInput
            label="默认并发"
            value={draft.default_concurrency}
            min={1}
            max={10000}
            step={1}
            disabled={controlsDisabled}
            onChange={(value) => setNumberField("default_concurrency", value)}
          />
          <StrategyNumberInput
            label="TopK"
            value={draft.lb_top_k}
            min={1}
            max={100}
            step={1}
            disabled={controlsDisabled}
            onChange={(value) => setNumberField("lb_top_k", value)}
          />
        </div>

        <div className="rounded-lg border border-border/70 bg-background/70 p-3">
          <div className="mb-2 flex flex-wrap items-center justify-between gap-2">
            <p className="text-xs font-medium text-foreground">推荐预设</p>
            <Badge variant="outline" className="text-muted-foreground">人工保存后生效</Badge>
          </div>
          <div className="grid grid-cols-1 gap-2 md:grid-cols-2 xl:grid-cols-4">
            {SCHEDULER_PRESETS.map((preset) => (
              <Button
                key={preset.id}
                type="button"
                variant="outline"
                className="h-auto min-h-14 flex-col items-start gap-1 whitespace-normal px-3 py-2 text-left"
                onClick={() => applyPreset(preset)}
                disabled={controlsDisabled}
              >
                <span className="text-xs font-medium">{preset.label}</span>
                <span className="text-[0.75rem] font-normal text-muted-foreground">{preset.hint}</span>
              </Button>
            ))}
          </div>
        </div>

        <div className="rounded-lg border border-border/70 bg-background/70 p-3">
          <div className="mb-2 flex flex-wrap items-center justify-between gap-2">
            <p className="text-xs font-medium text-foreground">权重覆盖</p>
            <div className="flex items-center gap-2">
              <Badge variant="outline" className="text-muted-foreground">
                已配置 {enabledWeights.length}/{weightRows.length}
              </Badge>
              <Button type="button" variant="outline" size="sm" className="h-7 gap-1.5 px-2 text-xs" onClick={clearWeights} disabled={controlsDisabled}>
                <RotateCcw className="size-3.5" />
                清空权重
              </Button>
            </div>
          </div>
          <div className="grid grid-cols-2 gap-2 md:grid-cols-3 xl:grid-cols-5">
            {weightRows.map((item) => (
              <label key={item.key} className="rounded-md border border-border/60 bg-card/70 px-2.5 py-2">
                <span className="block truncate text-[0.75rem] text-muted-foreground">{item.label}</span>
                <Input
                  type="number"
                  min={0}
                  max={100}
                  step={0.1}
                  value={draft.weights[item.key] ?? ""}
                  placeholder="默认"
                  className="mt-1 h-8 font-mono text-xs"
                  disabled={controlsDisabled}
                  onChange={(event) => setWeightField(item.key, event.target.value)}
                />
              </label>
            ))}
          </div>
        </div>
      </CardContent>
    </Card>
  )
}

export function StrategySwitch({
  label,
  hint,
  checked,
  disabled,
  onCheckedChange,
}: {
  label: string
  hint: string
  checked: boolean
  disabled: boolean
  onCheckedChange: (checked: boolean) => void
}) {
  return (
    <div className="flex min-h-16 items-center justify-between gap-3 rounded-lg border border-border/60 bg-card/80 px-3 py-2.5">
      <div className="min-w-0">
        <p className="truncate text-xs font-medium text-foreground">{label}</p>
        <p className="mt-1 truncate text-[0.75rem] text-muted-foreground" title={hint}>{hint}</p>
      </div>
      <Switch checked={checked} disabled={disabled} onCheckedChange={onCheckedChange} aria-label={label} />
    </div>
  )
}

export function StrategyNumberInput({
  label,
  value,
  min,
  max,
  step,
  disabled,
  onChange,
}: {
  label: string
  value: string
  min: number
  max: number
  step: number
  disabled: boolean
  onChange: (value: string) => void
}) {
  return (
    <label className="rounded-lg border border-border/60 bg-card/80 px-3 py-2.5">
      <span className="block text-xs font-medium text-foreground">{label}</span>
      <Input
        type="number"
        min={min}
        max={max}
        step={step}
        value={value}
        placeholder="默认"
        className="mt-2 h-8 font-mono text-xs"
        disabled={disabled}
        onChange={(event) => onChange(event.target.value)}
      />
    </label>
  )
}

export function schedulerWeightRows(strategy?: OHLaoSchedulerStrategy) {
  const rows = new Map<string, { key: string; label: string }>()
  for (const item of SCHEDULER_WEIGHT_LABELS) {
    rows.set(item.key, item)
  }
  for (const item of strategy?.weights ?? []) {
    rows.set(item.key, { key: item.key, label: item.label })
  }
  return Array.from(rows.values())
}

export function strategyToDraft(strategy?: OHLaoSchedulerStrategy): SchedulerStrategyDraft {
  const weights: Record<string, string> = {}
  for (const item of schedulerWeightRows(strategy)) {
    const current = (strategy?.weights ?? []).find((weight) => weight.key === item.key)
    weights[item.key] = current?.value == null ? "" : formatWeight(current.value)
  }
  return {
    advanced_enabled: strategy?.advanced_enabled ?? false,
    sticky_weighted_enabled: strategy?.sticky_weighted_enabled ?? false,
    subscription_priority_enabled: strategy?.subscription_priority_enabled ?? false,
    allow_ungrouped_key_scheduling: strategy?.allow_ungrouped_key_scheduling ?? false,
    fast_policy_force_priority: strategy?.openai_fast_policy?.force_priority ?? false,
    default_concurrency: strategy?.default_concurrency == null ? "" : String(Math.round(strategy.default_concurrency)),
    lb_top_k: strategy?.lb_top_k == null ? "" : String(Math.round(strategy.lb_top_k)),
    weights,
  }
}

export function buildStrategyPayload(
  draft: SchedulerStrategyDraft,
  weightRows: Array<{ key: string; label: string }>,
): OHLaoSchedulerStrategyPayload {
  const weights: Record<string, number | null> = {}
  for (const item of weightRows) {
    weights[item.key] = parseNullableFloat(draft.weights[item.key] ?? "", item.label, 0, 100)
  }
  return {
    advanced_enabled: draft.advanced_enabled,
    sticky_weighted_enabled: draft.sticky_weighted_enabled,
    subscription_priority_enabled: draft.subscription_priority_enabled,
    allow_ungrouped_key_scheduling: draft.allow_ungrouped_key_scheduling,
    fast_policy_force_priority: draft.fast_policy_force_priority,
    default_concurrency: parseNullableInteger(draft.default_concurrency, "默认并发", 1, 10000),
    lb_top_k: parseNullableInteger(draft.lb_top_k, "TopK", 1, 100),
    weights,
  }
}

export function parseNullableInteger(raw: string, label: string, min: number, max: number) {
  const value = raw.trim()
  if (!value) return null
  const parsed = Number(value)
  if (!Number.isInteger(parsed) || parsed < min || parsed > max) {
    throw new Error(`${label} 需要是 ${min}-${max} 的整数`)
  }
  return parsed
}

export function parseNullableFloat(raw: string, label: string, min: number, max: number) {
  const value = raw.trim()
  if (!value) return null
  const parsed = Number(value)
  if (!Number.isFinite(parsed) || parsed < min || parsed > max) {
    throw new Error(`${label} 权重需要在 ${min}-${max} 之间`)
  }
  return Number(parsed.toFixed(4))
}
