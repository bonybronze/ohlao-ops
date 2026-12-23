"use client"

import { lazy, Suspense, useEffect, useState } from "react"
import { toast } from "sonner"
import {
  Activity,
  BrainCircuit,
  ChevronDown,
  ChevronUp,
  Coins,
  Mail,
  Play,
  Save,
  ShieldCheck,
  SlidersHorizontal,
  Sparkles,
  TrendingUp,
} from "lucide-react"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card"
import { useConfirm } from "@/components/ui/confirm-dialog"
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu"
import { Input } from "@/components/ui/input"
import { RouterSafeLink } from "@/components/ui/router-safe-link"
import { Segmented } from "@/components/ui/segmented"
import { Switch } from "@/components/ui/switch"
import { apiFetch } from "@/lib/api"
import {
  useOHLaoAIAdvisor,
  useOHLaoAdaptiveDispatch,
  useOHLaoAutoPricingOverview,
  useOHLaoRateGuardStatus,
  useOHLaoSchedulerAccounts,
} from "@/lib/queries"
import { useTriggerRefresh } from "@/lib/refresh-context"
import { cn } from "@/lib/utils"
import type {
  AdaptiveDispatchMode,
  AutopilotMode,
  OHLaoAdaptiveDispatchSnapshot,
  OHLaoAutoPricingOverview,
  OHLaoAutopilotPolicy,
} from "@/lib/api-types"
import { adaptiveModeLabel, adaptiveModeTone } from "@/features/scheduler/shared"

const AdaptiveDispatchPanel = lazy(() =>
  import("@/features/scheduler/adaptive-dispatch-panel").then((m) => ({
    default: m.AdaptiveDispatchPanel,
  })),
)
const AIAdvisorPanel = lazy(() =>
  import("@/features/scheduler/ai-advisor-panel").then((m) => ({
    default: m.AIAdvisorPanel,
  })),
)
const AutoPricingPage = lazy(() =>
  import("@/app/auto-pricing-page").then((m) => ({
    default: m.AutoPricingPage,
  })),
)

export type AutopilotPresetId = "observe" | "safe_stop_loss" | "full_auto" | "custom"

function effectiveRateGuardEnabled(p: OHLaoAutopilotPolicy): boolean {
  if (typeof p.rate_guard_enabled === "boolean") {
    return p.rate_guard_enabled
  }
  return p.enabled && (p.mode === "stop_loss" || p.mode === "autopilot")
}

export function detectAutopilotPreset(p: OHLaoAutopilotPolicy): AutopilotPresetId {
  const rg = effectiveRateGuardEnabled(p)
  if (!rg && (!p.enabled || p.mode === "observe")) {
    return "observe"
  }
  if (
    rg &&
    p.mode !== "autopilot" &&
    !p.auto_rebalance_priority &&
    !p.sync_account_cost_enabled &&
    !p.auto_standby_promote_enabled
  ) {
    return "safe_stop_loss"
  }
  if (rg && p.enabled && p.mode === "autopilot") {
    return "full_auto"
  }
  return "custom"
}

export function policyModeExplanation(policy: OHLaoAutopilotPolicy): { tone: "muted" | "brand" | "warning"; text: string } {
  const rg = effectiveRateGuardEnabled(policy)
  if (!policy.enabled && !rg) {
    return {
      tone: "muted",
      text: "全站自动写入已关闭：仅周期扫描并生成待办建议，绝不会自动修改任何 Sub2API 账号、优先级或分组。",
    }
  }
  if (!policy.enabled && rg) {
    return {
      tone: "brand",
      text: "仅「倍率守卫倒挂止损」独立生效中：发生确认倒挂时自动将亏损账号移出对应分组，恢复后自动回组；其余调控规则仅生成待办建议。",
    }
  }
  if (policy.mode === "observe") {
    return {
      tone: rg ? "brand" : "muted",
      text: rg
        ? "倍率守卫独立止损生效中；其余智能调控处于演练建议模式，仅生成亏损、低毛利、上游涨价与单点风险提示。"
        : "演练建议模式，仅生成亏损、低毛利、上游涨价与单点风险提示，未自动执行变更。",
    }
  }
  if (policy.mode === "stop_loss") {
    return {
      tone: "brand",
      text: `T0 自动止损生效中，${rg ? "倍率守卫自动移出已开启，" : "倍率守卫自动移出已关闭，"}上游失效与策略成本亏损按已开启规则处理，10 分钟上限 ${policy.blast_radius_max_per_10m} 次。客户样本亏损、低毛利与涨价当前仅提示。`,
    }
  }
  return {
    tone: "warning",
    text: `T1 自动止损 + 补位生效中，亏损或失效源按已开启规则处理，独立上游不足 ${policy.min_unique_providers} 家时从已核准预备池补位，10 分钟上限 ${policy.blast_radius_max_per_10m} 次。客户样本毛利与涨价当前仅提示。`,
  }
}

const MODE_OPTIONS: Array<{ value: AutopilotMode; label: string }> = [
  { value: "observe", label: "演练建议 (Observe)" },
  { value: "stop_loss", label: "T0 自动止损" },
  { value: "autopilot", label: "T1 自动止损 + 补位" },
]

const ADAPTIVE_MODE_OPTIONS: Array<{ value: AdaptiveDispatchMode; label: string }> = [
  { value: "observe", label: "仅演练" },
  { value: "priority", label: "自动降权" },
  { value: "full", label: "降权+临停" },
]

export interface AutopilotRulesPanelProps {
  policyDraft: OHLaoAutopilotPolicy
  setPolicyDraft: (next: OHLaoAutopilotPolicy) => void
  policyDirty: boolean
  savingPolicy: boolean
  onSavePolicy: (overridePolicy?: OHLaoAutopilotPolicy, label?: string) => void
  onResetPolicy: () => void
  blastRadiusTripped: boolean
  writeDisabled: boolean
  runningCycle: boolean
  onRunNow: () => void
  sendingDigest: string | null
  onSendDigest: (kind: "morning" | "evening") => void
  initialFocus?: string
}

export function AutopilotRulesPanel({
  policyDraft,
  setPolicyDraft,
  policyDirty,
  savingPolicy,
  onSavePolicy,
  onResetPolicy,
  blastRadiusTripped,
  writeDisabled,
  runningCycle,
  onRunNow,
  sendingDigest,
  onSendDigest,
  initialFocus,
}: AutopilotRulesPanelProps) {
  const { confirm, dialog: confirmDialog } = useConfirm()
  const refreshGlobal = useTriggerRefresh()

  const [paramsExpanded, setParamsExpanded] = useState(false)
  const [autoPricingOpen, setAutoPricingOpen] = useState(initialFocus === "auto-pricing")
  const [adaptiveOpen, setAdaptiveOpen] = useState(initialFocus === "adaptive")
  const [aiAdvisorOpen, setAiAdvisorOpen] = useState(initialFocus === "ai")
  const [savingAdaptiveMode, setSavingAdaptiveMode] = useState(false)
  const [savingAutoPricingSwitch, setSavingAutoPricingSwitch] = useState(false)
  const [savingEmergency, setSavingEmergency] = useState(false)

  useEffect(() => {
    if (initialFocus === "auto-pricing") setAutoPricingOpen(true)
    if (initialFocus === "adaptive") setAdaptiveOpen(true)
    if (initialFocus === "ai") setAiAdvisorOpen(true)
  }, [initialFocus])

  const rateGuard = useOHLaoRateGuardStatus(true)
  const autoPricing = useOHLaoAutoPricingOverview(true)
  const adaptive = useOHLaoAdaptiveDispatch(true)
  const aiAdvisor = useOHLaoAIAdvisor(aiAdvisorOpen)
  const schedulerGroupsQuery = useOHLaoSchedulerAccounts("", 50, adaptiveOpen)

  const rgEnabled = effectiveRateGuardEnabled(policyDraft)
  const activePreset = detectAutopilotPreset(policyDraft)
  const explain = blastRadiusTripped
    ? {
        tone: "warning" as const,
        text: "自动写入已冻结：存在结果待核对的操作，或已达到 10 分钟操作上限。请查看执行审计；未核对前不会继续自动调控。",
      }
    : policyModeExplanation(policyDraft)

  function commitPolicyPatch(patch: Partial<OHLaoAutopilotPolicy>, label?: string) {
    const next: OHLaoAutopilotPolicy = { ...policyDraft, ...patch }
    onSavePolicy(next, label)
  }

  function applyScenePreset(preset: Exclude<AutopilotPresetId, "custom">) {
    if (preset === "observe") {
      commitPolicyPatch(
        {
          enabled: false,
          mode: "observe",
          rate_guard_enabled: false,
          auto_rebalance_priority: false,
          sync_account_cost_enabled: false,
          auto_disable_invalid_keys: false,
          auto_standby_promote_enabled: false,
        },
        "已切换为「仅观测」模式并生效",
      )
      return
    }
    if (preset === "safe_stop_loss") {
      commitPolicyPatch(
        {
          enabled: true,
          mode: "stop_loss",
          rate_guard_enabled: true,
          min_net_margin_pct: 0,
          recovery_margin_pct: 0,
          seller_discount_factor_pct: 0,
          sync_account_cost_enabled: false,
          auto_rebalance_priority: false,
          auto_disable_invalid_keys: false,
          auto_standby_promote_enabled: false,
          official_outage_guard_enabled: true,
          real_cost_breaker_enabled: true,
        },
        "已切换为「稳健止损 · 推荐」模式并生效",
      )
      return
    }
    commitPolicyPatch(
      {
        enabled: true,
        mode: "autopilot",
        rate_guard_enabled: true,
        auto_rebalance_priority: true,
        auto_disable_invalid_keys: true,
        auto_standby_promote_enabled: true,
        official_outage_guard_enabled: true,
        real_cost_breaker_enabled: true,
      },
      "已切换为「全自动运营」模式并生效",
    )
  }

  async function handleQuickEmergency(patch: { emergency_auto?: boolean; emergency_manual?: boolean }) {
    if (writeDisabled) {
      toast.error("全局只读保护已开启，无法修改应急保供放行开关")
      return
    }
    setSavingEmergency(true)
    try {
      const next = await apiFetch<OHLaoAdaptiveDispatchSnapshot>("/ohlao/scheduler/adaptive", {
        method: "PATCH",
        body: JSON.stringify(patch),
      })
      adaptive.setData(next)
      refreshGlobal()
      toast.success(
        patch.emergency_manual !== undefined
          ? patch.emergency_manual
            ? "已开启应急手动放行（暂停倒挂移出以优先保供）"
            : "已关闭应急手动放行，恢复常规倒挂拦截"
          : patch.emergency_auto
            ? "已开启缺号自动兜底放行"
            : "已关闭缺号自动兜底放行",
      )
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "更新应急保供开关失败")
    } finally {
      setSavingEmergency(false)
    }
  }

  async function handleQuickAdaptiveMode(nextMode: AdaptiveDispatchMode) {
    if (writeDisabled && nextMode !== "observe") {
      toast.error("全局只读保护已开启，无法切换至自动执行模式")
      return
    }
    setSavingAdaptiveMode(true)
    try {
      const next = await apiFetch<OHLaoAdaptiveDispatchSnapshot>("/ohlao/scheduler/adaptive", {
        method: "PATCH",
        body: JSON.stringify({ enabled: true, mode: nextMode }),
      })
      adaptive.setData(next)
      refreshGlobal()
      toast.success(`故障避险已切换为「${adaptiveModeLabel(nextMode)}」`)
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "切换故障避险模式失败")
    } finally {
      setSavingAdaptiveMode(false)
    }
  }

  async function handleQuickAutoPricingToggle(patch: { enabled?: boolean; mode?: "observe" | "apply" }) {
    const currentPolicy = autoPricing.data?.policy
    if (!currentPolicy) {
      toast.info("正在加载自动调价策略，请稍后再试")
      return
    }
    setSavingAutoPricingSwitch(true)
    try {
      const updated = await apiFetch<OHLaoAutoPricingOverview>("/ohlao/auto-pricing/policy", {
        method: "PUT",
        body: JSON.stringify({ ...currentPolicy, ...patch }),
      })
      autoPricing.setData(updated)
      refreshGlobal()
      toast.success(
        patch.mode
          ? patch.mode === "apply"
            ? "自动调价已切换为自动写入 (Apply)"
            : "自动调价已切回仅试算 (Observe)"
          : patch.enabled
            ? "已开启缺号自动调价巡检"
            : "已关闭缺号自动调价巡检",
      )
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "保存自动调价开关失败")
    } finally {
      setSavingAutoPricingSwitch(false)
    }
  }

  const apPolicy = autoPricing.data?.policy
  const apSummary = autoPricing.data?.summary
  const adaptiveCfg = adaptive.data?.config
  const adaptiveMode: AdaptiveDispatchMode = adaptiveCfg?.mode ?? "observe"
  const emergencyAuto = Boolean(adaptiveCfg?.emergencyAuto)
  const emergencyManual = Boolean(adaptiveCfg?.emergencyManual)

  return (
    <div className="space-y-3">
      {confirmDialog}

      {/* 顶部总控与 3 档白话场景预设 */}
      <Card className="ops-surface rounded-[var(--ui-panel-radius)] border shadow-none">
        <CardHeader className="flex flex-col gap-3 px-4 py-3 xl:flex-row xl:items-center xl:justify-between">
          <div className="flex flex-wrap items-center gap-3">
            <div className="flex items-center gap-2">
              <Switch
                checked={Boolean(policyDraft.enabled)}
                disabled={savingPolicy}
                onCheckedChange={(enabled) =>
                  commitPolicyPatch(
                    { enabled },
                    enabled ? "已开启无人值守止损护栏" : "已暂停无人值守止损护栏",
                  )
                }
                aria-label="启用智能调控止损"
              />
              <CardTitle className="text-sm font-semibold">无人值守止损护栏</CardTitle>
            </div>
            <div className="flex flex-wrap items-center gap-1.5" role="group" aria-label="快捷场景预设">
              <Button
                type="button"
                size="sm"
                variant={activePreset === "observe" ? "default" : "outline"}
                className="h-7 rounded-[var(--ui-radius)] px-2.5 text-xs"
                onClick={() => applyScenePreset("observe")}
              >
                仅观测
              </Button>
              <Button
                type="button"
                size="sm"
                variant={activePreset === "safe_stop_loss" ? "default" : "outline"}
                className="h-7 rounded-[var(--ui-radius)] px-2.5 text-xs"
                onClick={() => applyScenePreset("safe_stop_loss")}
              >
                稳健止损 · 推荐
              </Button>
              <Button
                type="button"
                size="sm"
                variant={activePreset === "full_auto" ? "default" : "outline"}
                className="h-7 rounded-[var(--ui-radius)] px-2.5 text-xs"
                onClick={() => applyScenePreset("full_auto")}
              >
                全自动运营
              </Button>
            </div>
            <Segmented
              value={policyDraft.mode}
              onValueChange={(mode) =>
                commitPolicyPatch(
                  { mode, enabled: mode === "observe" ? policyDraft.enabled : true },
                  `已切换调控模式为「${MODE_OPTIONS.find((o) => o.value === mode)?.label ?? mode}」`,
                )
              }
              options={MODE_OPTIONS}
              ariaLabel="智能调控模式"
            />
          </div>

          <div className="flex flex-wrap items-center gap-2">
            <Button
              type="button"
              variant="outline"
              size="sm"
              className="h-8 gap-1.5 rounded-[var(--ui-radius)] text-xs"
              onClick={() => setParamsExpanded((prev) => !prev)}
              aria-expanded={paramsExpanded}
            >
              <SlidersHorizontal className="size-3.5" />
              {paramsExpanded ? "收起参数" : "护栏参数"}
              {paramsExpanded ? <ChevronUp className="size-3.5" /> : <ChevronDown className="size-3.5" />}
            </Button>
            <DropdownMenu>
              <DropdownMenuTrigger asChild>
                <Button
                  type="button"
                  variant="outline"
                  size="sm"
                  className="h-8 gap-1.5 rounded-[var(--ui-radius)] text-xs"
                  disabled={sendingDigest !== null}
                >
                  <Mail className="size-3.5" />
                  {sendingDigest ? "发送中…" : "发送简报"}
                  <ChevronDown className="size-3" />
                </Button>
              </DropdownMenuTrigger>
              <DropdownMenuContent align="end" className="w-36">
                <DropdownMenuItem onSelect={() => onSendDigest("morning")}>
                  <Mail className="size-3.5" />
                  发送早间晨报
                </DropdownMenuItem>
                <DropdownMenuItem onSelect={() => onSendDigest("evening")}>
                  <Mail className="size-3.5" />
                  发送晚间快报
                </DropdownMenuItem>
              </DropdownMenuContent>
            </DropdownMenu>
            <Button
              type="button"
              variant="outline"
              size="sm"
              className="h-8 gap-1.5 rounded-[var(--ui-radius)] text-xs"
              disabled={runningCycle}
              onClick={onRunNow}
            >
              <Play className="size-3.5" />
              {runningCycle ? "巡检中…" : "立即巡检"}
            </Button>
            {policyDirty ? (
              <Button
                type="button"
                variant="ghost"
                size="sm"
                className="h-8 rounded-[var(--ui-radius)] px-2.5 text-xs text-muted-foreground hover:text-foreground"
                onClick={onResetPolicy}
              >
                放弃修改
              </Button>
            ) : null}
            <Button
              type="button"
              size="sm"
              variant={policyDirty ? "default" : "outline"}
              className="h-8 gap-1.5 rounded-[var(--ui-radius)] text-xs"
              disabled={savingPolicy}
              onClick={() => onSavePolicy()}
            >
              <Save className="size-3.5" />
              {policyDirty ? "保存策略 *" : "保存策略"}
            </Button>
          </div>
        </CardHeader>

        {/* 执行说明 + 优先级裁决链 */}
        <div
          className={cn(
            "flex flex-wrap items-center justify-between gap-2 border-t border-border/50 px-4 py-2 text-xs",
            explain.tone === "warning"
              ? "bg-warning/[0.06] text-warning"
              : explain.tone === "brand"
                ? "bg-brand/[0.05] text-foreground/85"
                : "bg-muted/20 text-muted-foreground",
          )}
        >
          <span>{explain.text}</span>
          {policyDirty ? (
            <span className="shrink-0 font-medium text-brand">数值护栏参数已修改，点击「保存参数」生效（开关类即点即存）</span>
          ) : (
            <span className="shrink-0 text-muted-foreground">
              开关切换即时生效 · 裁决优先级：人工锁定分组 ＞ ①倒挂止损 ＞ ②故障避险 ＞ ③成本提权 ＞ ④容灾补位
            </span>
          )}
        </div>

        {/* 4 块平级独立护栏开关卡片（一眼看懂谁开谁关，互不暗锁） */}
        <CardContent className="grid gap-3 border-t border-border/60 px-4 py-3 md:grid-cols-2">
          {/* ① 倒挂止损与自动调价 */}
          <div className="flex flex-col justify-between gap-2.5 rounded-[var(--ui-radius)] border border-border/75 bg-background/60 p-3">
            <div className="space-y-2">
              <div className="flex items-center justify-between gap-2">
                <div className="flex items-center gap-1.5">
                  <ShieldCheck className="size-4 text-brand" />
                  <span className="text-xs font-semibold text-foreground">① 倒挂止损与自动调价</span>
                </div>
                <Badge
                  variant="outline"
                  className={cn(
                    "px-1.5 py-0 text-[0.75rem]",
                    rgEnabled && !writeDisabled
                      ? "border-success/35 text-success"
                      : "text-muted-foreground",
                  )}
                >
                  {rgEnabled && !writeDisabled ? "移出生效中" : "移出已关闭"}
                </Badge>
              </div>
              <p className="text-xs text-muted-foreground">
                上游成本高于我方卖价时，自动移出亏损账号，或在缺号时按上限自动加价保供。
              </p>
              <div className="space-y-2 pt-0.5 text-xs">
                <div className="flex items-center justify-between gap-2">
                  <label className="flex cursor-pointer items-center gap-2">
                    <Switch
                      checked={rgEnabled}
                      disabled={savingPolicy}
                      onCheckedChange={(checked) =>
                        commitPolicyPatch(
                          { rate_guard_enabled: checked },
                          checked ? "已开启倍率守卫自动移出" : "已关闭倍率守卫自动移出",
                        )
                      }
                      aria-label="倍率守卫自动移出"
                    />
                    <span className="font-medium text-foreground">倍率守卫自动移出（独立开关）</span>
                  </label>
                  <RouterSafeLink
                    to="/scheduler?tab=rates"
                    className="text-xs text-brand hover:underline"
                  >
                    倍率对照 →
                  </RouterSafeLink>
                </div>
                <div className="flex flex-wrap items-center justify-between gap-2">
                  <label className="flex cursor-pointer items-center gap-2">
                    <Switch
                      checked={Boolean(apPolicy?.enabled)}
                      disabled={savingAutoPricingSwitch || !apPolicy}
                      onCheckedChange={(checked) => void handleQuickAutoPricingToggle({ enabled: checked })}
                      aria-label="缺号自动调价保供"
                    />
                    <span>缺号自动调价保供</span>
                  </label>
                  <div className="flex items-center gap-1.5">
                    {apPolicy?.enabled ? (
                      <Button
                        type="button"
                        size="sm"
                        variant="outline"
                        className="h-6 px-2 text-[0.75rem]"
                        disabled={savingAutoPricingSwitch}
                        onClick={() =>
                          void handleQuickAutoPricingToggle({
                            mode: apPolicy.mode === "apply" ? "observe" : "apply",
                          })
                        }
                      >
                        {apPolicy.mode === "apply" ? "Apply 自动改价" : "Observe 仅试算"}
                      </Button>
                    ) : null}
                    <Button
                      type="button"
                      size="sm"
                      variant="ghost"
                      className="h-6 gap-1 px-2 text-[0.75rem] text-muted-foreground hover:text-foreground"
                      onClick={() => setAutoPricingOpen((prev) => !prev)}
                      aria-expanded={autoPricingOpen}
                    >
                      <TrendingUp className="size-3" />
                      {autoPricingOpen ? "收起试算" : `调价试算 (${apSummary?.needs_raise_count ?? 0})`}
                    </Button>
                  </div>
                </div>
                <div className={cn(
                  "flex flex-wrap items-center gap-x-4 gap-y-1.5 rounded-[var(--ui-radius)] border px-2.5 py-1.5 text-[0.75rem]",
                  emergencyManual ? "border-danger/40 bg-danger/5" : "border-border/60 bg-muted/20",
                )}>
                  <label className="flex cursor-pointer items-center gap-1.5">
                    <Switch
                      checked={emergencyAuto}
                      disabled={savingEmergency || writeDisabled}
                      onCheckedChange={(checked) => void handleQuickEmergency({ emergency_auto: checked })}
                      aria-label="缺号自动兜底放行"
                    />
                    <span>缺号自动兜底放行</span>
                  </label>
                  <label className="flex cursor-pointer items-center gap-1.5">
                    <Switch
                      checked={emergencyManual}
                      disabled={savingEmergency || writeDisabled}
                      onCheckedChange={(checked) => void handleQuickEmergency({ emergency_manual: checked })}
                      aria-label="手动应急放行"
                    />
                    <span className={emergencyManual ? "font-medium text-danger" : undefined}>
                      {emergencyManual ? "应急手动放行中" : "手动应急放行"}
                    </span>
                  </label>
                </div>
              </div>
            </div>
            {rateGuard.data ? (
              <div className="flex flex-wrap items-center gap-2 border-t border-border/50 pt-2 text-[0.75rem] text-muted-foreground tabular-nums">
                <span>覆盖 {rateGuard.data.covered_relations}/{rateGuard.data.total_relations}</span>
                <span>·</span>
                <span>倒挂 {rateGuard.data.inverted_accounts ?? 0}</span>
                <span>·</span>
                <span>溢价保供中 {apSummary?.elevated_groups_count ?? 0} 组</span>
              </div>
            ) : null}
          </div>

          {/* ② 故障避险（自适应健康调度） */}
          <div className="flex flex-col justify-between gap-2.5 rounded-[var(--ui-radius)] border border-border/75 bg-background/60 p-3">
            <div className="space-y-2">
              <div className="flex items-center justify-between gap-2">
                <div className="flex items-center gap-1.5">
                  <Activity className="size-4 text-brand" />
                  <span className="text-xs font-semibold text-foreground">② 故障避险（健康调度）</span>
                </div>
                <Badge variant="outline" className={cn("px-1.5 py-0 text-[0.75rem]", adaptiveModeTone(adaptiveMode))}>
                  {adaptiveModeLabel(adaptiveMode)}
                </Badge>
              </div>
              <p className="text-xs text-muted-foreground">
                按近 1m/15m 报错率与慢首字自动降权或临停故障源，恢复后自动回池（优先级高于成本提权）。
              </p>
              <div className="flex flex-wrap items-center justify-between gap-2 pt-0.5">
                <Segmented
                  ariaLabel="故障避险模式"
                  value={adaptiveMode}
                  onValueChange={(v) => void handleQuickAdaptiveMode(v as AdaptiveDispatchMode)}
                  options={ADAPTIVE_MODE_OPTIONS}
                />
                <Button
                  type="button"
                  size="sm"
                  variant="ghost"
                  className="h-6 gap-1 px-2 text-[0.75rem] text-muted-foreground hover:text-foreground"
                  disabled={savingAdaptiveMode}
                  onClick={() => setAdaptiveOpen((prev) => !prev)}
                  aria-expanded={adaptiveOpen}
                >
                  {adaptiveOpen ? "收起健康参数" : "灰度与阈值细调"}
                </Button>
              </div>
              <div className="flex flex-wrap items-center gap-x-4 gap-y-1.5 pt-0.5 text-xs">
                <label className="flex cursor-pointer items-center gap-2">
                  <Switch
                    checked={policyDraft.official_outage_guard_enabled ?? true}
                    disabled={savingPolicy}
                    onCheckedChange={(official_outage_guard_enabled) =>
                      commitPolicyPatch(
                        { official_outage_guard_enabled },
                        official_outage_guard_enabled ? "已开启官方状态异常防误杀" : "已关闭官方状态异常防误杀",
                      )
                    }
                  />
                  <span>官方状态异常防误杀</span>
                </label>
                <label className="flex cursor-pointer items-center gap-2">
                  <Switch
                    checked={Boolean(policyDraft.auto_disable_invalid_keys)}
                    disabled={savingPolicy}
                    onCheckedChange={(auto_disable_invalid_keys) =>
                      commitPolicyPatch(
                        { auto_disable_invalid_keys },
                        auto_disable_invalid_keys ? "已开启失效上游 Key 自动临停" : "已关闭失效上游 Key 自动临停",
                      )
                    }
                  />
                  <span>失效上游 Key 自动临停</span>
                </label>
              </div>
            </div>
            <div className="flex flex-wrap items-center gap-2 border-t border-border/50 pt-2 text-[0.75rem] text-muted-foreground tabular-nums">
              <span>当前已接管 {adaptive.data?.applied_count ?? 0} 个账号</span>
              <span>·</span>
              <span>最近事件 {adaptive.data?.events?.length ?? 0} 条</span>
            </div>
          </div>

          {/* ③ 成本提权与样本监测 */}
          <div className="flex flex-col justify-between gap-2.5 rounded-[var(--ui-radius)] border border-border/75 bg-background/60 p-3">
            <div className="space-y-2">
              <div className="flex items-center justify-between gap-2">
                <div className="flex items-center gap-1.5">
                  <Coins className="size-4 text-brand" />
                  <span className="text-xs font-semibold text-foreground">③ 成本提权与样本监测</span>
                </div>
                <Badge variant="outline" className="px-1.5 py-0 text-[0.75rem] text-muted-foreground">
                  {policyDraft.auto_rebalance_priority ? "自动重排已开" : "仅进待办箱"}
                </Badge>
              </div>
              <p className="text-xs text-muted-foreground">
                按折后成本将便宜号排到前面（尊重分组人工锁），并监控真实客户请求毛利偏差。
              </p>
              <div className="space-y-1.5 pt-0.5 text-xs">
                <label className="flex cursor-pointer items-center gap-2">
                  <Switch
                    checked={Boolean(policyDraft.auto_rebalance_priority)}
                    disabled={savingPolicy}
                    onCheckedChange={(auto_rebalance_priority) =>
                      commitPolicyPatch(
                        { auto_rebalance_priority },
                        auto_rebalance_priority ? "已开启组内便宜号自动提权" : "已关闭组内便宜号自动提权",
                      )
                    }
                  />
                  <span>组内便宜号自动提权</span>
                </label>
                <label className="flex cursor-pointer items-center gap-2">
                  <Switch
                    checked={Boolean(policyDraft.sync_account_cost_enabled)}
                    disabled={savingPolicy}
                    onCheckedChange={(sync_account_cost_enabled) =>
                      commitPolicyPatch(
                        { sync_account_cost_enabled },
                        sync_account_cost_enabled ? "已开启自动回写折后成本至 Sub2API" : "已关闭自动回写折后成本",
                      )
                    }
                  />
                  <span>自动回写折后成本至 Sub2API（写入账号倍率）</span>
                </label>
                <label className="flex cursor-pointer items-center gap-2">
                  <Switch
                    checked={Boolean(policyDraft.real_cost_breaker_enabled)}
                    disabled={savingPolicy}
                    onCheckedChange={(real_cost_breaker_enabled) =>
                      commitPolicyPatch(
                        { real_cost_breaker_enabled },
                        real_cost_breaker_enabled ? "已开启客户样本亏损与低毛利提示" : "已关闭客户样本亏损提示",
                      )
                    }
                  />
                  <span>客户样本亏损与低毛利提示（仅提醒不自动停号）</span>
                </label>
              </div>
            </div>
          </div>

          {/* ④ 容灾补位与安全护栏 */}
          <div className="flex flex-col justify-between gap-2.5 rounded-[var(--ui-radius)] border border-border/75 bg-background/60 p-3">
            <div className="space-y-2">
              <div className="flex items-center justify-between gap-2">
                <div className="flex items-center gap-1.5">
                  <Sparkles className="size-4 text-brand" />
                  <span className="text-xs font-semibold text-foreground">④ 容灾补位与按需 AI 诊断</span>
                </div>
                <Badge variant="outline" className="px-1.5 py-0 text-[0.75rem] tabular-nums text-muted-foreground">
                  厂商≥{policyDraft.min_unique_providers} · 10m熔断≤{policyDraft.blast_radius_max_per_10m}
                </Badge>
              </div>
              <p className="text-xs text-muted-foreground">
                防止分组只剩单一上游供应商断流；限制 10 分钟内最大自动写入次数以控制爆炸半径。
              </p>
              <div className="flex flex-wrap items-center justify-between gap-2 pt-0.5 text-xs">
                <label className="flex cursor-pointer items-center gap-2">
                  <Switch
                    checked={Boolean(policyDraft.auto_standby_promote_enabled)}
                    disabled={savingPolicy}
                    onCheckedChange={(auto_standby_promote_enabled) =>
                      commitPolicyPatch(
                        { auto_standby_promote_enabled },
                        auto_standby_promote_enabled ? "已开启 T1 单点风险自动补位" : "已关闭 T1 单点风险自动补位",
                      )
                    }
                  />
                  <span>T1 单点风险自动从预备池补位</span>
                </label>
                <Button
                  type="button"
                  size="sm"
                  variant="outline"
                  className="h-6 gap-1 rounded-[var(--ui-radius)] px-2 text-[0.75rem]"
                  onClick={() => setAiAdvisorOpen((prev) => !prev)}
                  aria-expanded={aiAdvisorOpen}
                >
                  <BrainCircuit className="size-3" />
                  {aiAdvisorOpen ? "收起 AI 顾问" : "AI 诊断顾问"}
                </Button>
              </div>
            </div>
            <div className="flex flex-wrap items-center gap-2 border-t border-border/50 pt-2 text-[0.75rem] text-muted-foreground">
              <span>低毛利提示线 {policyDraft.min_net_margin_pct}%</span>
              <span>·</span>
              <span>卖方折损预留 {policyDraft.seller_discount_factor_pct}%</span>
              <span>·</span>
              <RouterSafeLink to="/settings?tab=system&scope=scheduler" className="text-brand hover:underline">
                Sub2API 网关底层参数 →
              </RouterSafeLink>
            </div>
          </div>
        </CardContent>

        {/* 折叠高级护栏参数 */}
        {paramsExpanded ? (
          <CardContent className="grid gap-3 border-t border-border/60 px-4 py-3 sm:grid-cols-2 lg:grid-cols-5">
            <label className="space-y-1 text-xs">
              <span className="text-muted-foreground">低毛利提示线 (%)</span>
              <Input
                type="number"
                step="0.5"
                value={String(policyDraft.min_net_margin_pct)}
                onChange={(e) => setPolicyDraft({ ...policyDraft, min_net_margin_pct: Number(e.target.value || 0) })}
                className="h-8 text-xs tabular-nums"
              />
            </label>
            <label className="space-y-1 text-xs">
              <span className="text-muted-foreground">卖方折损预留 (%)</span>
              <Input
                type="number"
                step="0.5"
                value={String(policyDraft.seller_discount_factor_pct)}
                onChange={(e) => setPolicyDraft({ ...policyDraft, seller_discount_factor_pct: Number(e.target.value || 0) })}
                className="h-8 text-xs tabular-nums"
              />
            </label>
            <label className="space-y-1 text-xs">
              <span className="text-muted-foreground">最少独立上游厂商数</span>
              <Input
                type="number"
                min={1}
                max={10}
                value={String(policyDraft.min_unique_providers)}
                onChange={(e) => setPolicyDraft({ ...policyDraft, min_unique_providers: Number(e.target.value || 2) })}
                className="h-8 text-xs tabular-nums"
              />
            </label>
            <label className="space-y-1 text-xs">
              <span className="text-muted-foreground">毛利提示最少客户样本</span>
              <Input
                type="number"
                min={1}
                max={200}
                value={String(policyDraft.real_cost_min_samples)}
                onChange={(e) => setPolicyDraft({ ...policyDraft, real_cost_min_samples: Number(e.target.value || 5) })}
                className="h-8 text-xs tabular-nums"
                title="同一账号、分组和密钥的有效客户请求数，最多 200 笔；管理员与订阅不计入"
              />
            </label>
            <label className="space-y-1 text-xs">
              <span className="text-muted-foreground">10 分钟爆炸半径熔断上限</span>
              <Input
                type="number"
                min={1}
                max={100}
                value={String(policyDraft.blast_radius_max_per_10m)}
                onChange={(e) => setPolicyDraft({ ...policyDraft, blast_radius_max_per_10m: Number(e.target.value || 6) })}
                className="h-8 text-xs tabular-nums"
              />
            </label>
          </CardContent>
        ) : null}
      </Card>

      {/* 按需展开的 3 个深度配置抽屉（平时完全收起，不干扰首屏） */}
      {autoPricingOpen ? (
        <Card className="ops-surface rounded-[var(--ui-panel-radius)] border shadow-none">
          <CardHeader className="flex flex-row items-center justify-between gap-2 border-b border-border/60 px-4 py-2.5">
            <CardTitle className="flex items-center gap-2 text-sm font-semibold">
              <TrendingUp className="size-4 text-brand" />
              缺号自动调价保供 · 分组水位试算与规则
            </CardTitle>
            <Button type="button" variant="ghost" size="sm" className="h-7 px-2 text-xs" onClick={() => setAutoPricingOpen(false)}>
              收起
            </Button>
          </CardHeader>
          <CardContent className="p-4">
            <Suspense fallback={<div className="py-6 text-center text-xs text-muted-foreground">加载自动调价面板…</div>}>
              <AutoPricingPage embedded />
            </Suspense>
          </CardContent>
        </Card>
      ) : null}

      {adaptiveOpen ? (
        <Suspense fallback={<div className="py-6 text-center text-xs text-muted-foreground">加载故障避险细调面板…</div>}>
          <AdaptiveDispatchPanel
            snapshot={adaptive.data}
            groups={schedulerGroupsQuery.data?.groups ?? []}
            loading={adaptive.loading}
            confirm={confirm}
            onSaved={(next) => {
              adaptive.setData(next)
              refreshGlobal()
            }}
          />
        </Suspense>
      ) : null}

      {aiAdvisorOpen ? (
        <Suspense fallback={<div className="py-6 text-center text-xs text-muted-foreground">加载 AI 诊断顾问…</div>}>
          <AIAdvisorPanel
            snapshot={aiAdvisor.data}
            loading={aiAdvisor.loading}
            confirm={confirm}
            onChanged={() => {
              void aiAdvisor.refetch()
              void adaptive.refetch()
            }}
          />
        </Suspense>
      ) : null}
    </div>
  )
}
