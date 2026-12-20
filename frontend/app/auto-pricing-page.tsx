"use client"

import { useEffect, useRef, useState } from "react"
import { toast } from "sonner"
import {
  CheckCircle2,
  Play,
  RotateCcw,
  Save,
  ShieldCheck,
  SlidersHorizontal,
  TrendingUp,
} from "lucide-react"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card"
import { useConfirm } from "@/components/ui/confirm-dialog"
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog"
import { Input } from "@/components/ui/input"
import { KpiMetricCard } from "@/components/ui/kpi-metric-card"
import { PageHeader } from "@/components/ui/page-header"
import { RouteViewTabs } from "@/components/ui/route-view-tabs"
import { Switch } from "@/components/ui/switch"
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table"
import { InstanceDataNotice } from "@/components/monitor/instance-data-notice"
import { Sub2APIRequiredNotice } from "@/components/monitor/sub2api-required-notice"
import { apiFetch } from "@/lib/api"
import type {
  AutoPricingGroupRule,
  OHLaoAutoPricingGroupEvaluation,
  OHLaoAutoPricingOverview,
  OHLaoAutoPricingPolicy,
} from "@/lib/api-types"
import { dateTime, relativeTime } from "@/lib/date"
import { optionalFloat, optionalInt } from "@/lib/form-parsers"
import { useOpsWorkspace } from "@/lib/ops-workspace-context"
import { useOHLaoAutoPricingOverview, useSystemCapabilities } from "@/lib/queries"
import { useManualRefresh } from "@/lib/use-manual-refresh"
import { cn } from "@/lib/utils"

const DEFAULT_POLICY: OHLaoAutoPricingPolicy = {
  enabled: false,
  mode: "observe",
  min_available_accounts: 2,
  markup_percent: 10,
  min_margin: 0.05,
  max_rate_multiplier: 5.0,
  round_step: 0.01,
  cooldown_seconds: 300,
  auto_restore_baseline: true,
  notify_on_adjust: true,
  group_rules: [],
}

function fmtRatio(v?: number | null) {
  if (v == null || !Number.isFinite(v)) return "-"
  return Number(v.toFixed(4)).toString()
}

function statusBadgeMeta(status: OHLaoAutoPricingGroupEvaluation["status"]) {
  switch (status) {
    case "recommend_raise":
      return { label: "建议加价保供", cls: "border-warning/40 bg-warning/10 text-warning" }
    case "capped_blocked":
      return { label: "受封顶限制", cls: "border-danger/40 bg-danger/10 text-danger" }
    case "no_candidate":
      return { label: "无后备号源", cls: "border-danger/40 bg-danger/10 text-danger" }
    case "recommend_restore":
      return { label: "可回落原价", cls: "border-brand/40 bg-brand/10 text-brand" }
    case "elevated_holding":
      return { label: "保供溢价中", cls: "border-brand/30 bg-brand/5 text-brand" }
    case "disabled":
      return { label: "规则已停用", cls: "border-border bg-muted/40 text-muted-foreground" }
    default:
      return { label: "可用充足", cls: "border-success/40 bg-success/10 text-success" }
  }
}

function actionLabel(action: string) {
  switch (action) {
    case "raise":
      return "自动加价保供"
    case "manual_apply":
      return "手动加价保供"
    case "restore_baseline":
      return "自动回落原价"
    case "manual_restore":
      return "手动回退原价"
    default:
      return action
  }
}

interface RuleDraft {
  group_id: number
  group_name: string
  enabled: boolean
  min_available_accounts: string
  markup_percent: string
  min_margin: string
  max_rate_multiplier: string
  pinned_baseline_rate: string
}

export function AutoPricingPage({ embedded = false }: { embedded?: boolean } = {}) {
  const { isMainInstance } = useOpsWorkspace()
  const capabilities = useSystemCapabilities()
  const sub2Connected = capabilities.data ? capabilities.data.sub2api_connected : true
  const mainSub2Enabled = isMainInstance && sub2Connected
  const overviewQuery = useOHLaoAutoPricingOverview(mainSub2Enabled)
  const overview = overviewQuery.data ?? null

  const [draft, setDraft] = useState<OHLaoAutoPricingPolicy>(DEFAULT_POLICY)
  const draftRef = useRef(draft)
  draftRef.current = draft
  const syncedPolicyJsonRef = useRef<string>(JSON.stringify(DEFAULT_POLICY))
  const hasSyncedPolicyRef = useRef(false)
  const [savingPolicy, setSavingPolicy] = useState(false)
  const [runningApply, setRunningApply] = useState(false)
  const [busyGroupId, setBusyGroupId] = useState<number | null>(null)
  const [editingRule, setEditingRule] = useState<RuleDraft | null>(null)
  const [groupFilter, setGroupFilter] = useState<"all" | "needs_raise" | "elevated">("all")
  const eventsSectionRef = useRef<HTMLDivElement | null>(null)
  const { confirm, dialog: confirmDialog } = useConfirm()

  useEffect(() => {
    if (!overview?.policy) return
    const normalized: OHLaoAutoPricingPolicy = {
      ...DEFAULT_POLICY,
      ...overview.policy,
      group_rules: Array.isArray(overview.policy.group_rules) ? overview.policy.group_rules : [],
    }
    const nextJson = JSON.stringify(normalized)
    if (hasSyncedPolicyRef.current && nextJson === syncedPolicyJsonRef.current) return
    const currentJson = JSON.stringify(draftRef.current)
    // 仅首次同步或草稿未处于未保存编辑态时更新，避免自动刷新清空正在修改的调价规则
    if (hasSyncedPolicyRef.current && currentJson !== syncedPolicyJsonRef.current && currentJson !== nextJson) {
      return
    }
    hasSyncedPolicyRef.current = true
    syncedPolicyJsonRef.current = nextJson
    if (currentJson !== nextJson) {
      setDraft(normalized)
    }
  }, [overview?.policy])

  async function savePolicy(nextPolicy: OHLaoAutoPricingPolicy, successMsg = "自动调价策略已保存") {
    setSavingPolicy(true)
    try {
      const updated = await apiFetch<OHLaoAutoPricingOverview>("/ohlao/auto-pricing/policy", {
        method: "PUT",
        body: JSON.stringify(nextPolicy),
      })
      const persistedPolicy: OHLaoAutoPricingPolicy = updated?.policy
        ? {
            ...DEFAULT_POLICY,
            ...updated.policy,
            group_rules: Array.isArray(updated.policy.group_rules) ? updated.policy.group_rules : [],
          }
        : nextPolicy
      hasSyncedPolicyRef.current = true
      syncedPolicyJsonRef.current = JSON.stringify(persistedPolicy)
      setDraft(persistedPolicy)
      overviewQuery.setData?.(updated)
      toast.success(successMsg)
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "保存自动调价策略失败")
    } finally {
      setSavingPolicy(false)
    }
  }

  async function handleRun(apply: boolean, groupId = 0, ignoreCooldown = false) {
    if (apply) {
      const ok = await confirm({
        title: groupId > 0 ? "确认对该分组立即写入自动调价？" : "确认立即执行全量自动调价保供？",
        description: groupId > 0
          ? "将立即把试算建议倍率写回 Sub2API 线上分组并同步释放可调度账号。"
          : "将立即扫描全部达标分组并把建议倍率写回 Sub2API 线上计费配置。",
        confirmLabel: "确认写回线上",
      })
      if (!ok) return
      setRunningApply(true)
      if (groupId > 0) setBusyGroupId(groupId)
    }
    try {
      const res = await apiFetch<{ applied?: number; overview?: OHLaoAutoPricingOverview }>("/ohlao/auto-pricing/run", {
        method: "POST",
        body: JSON.stringify({ apply, group_id: groupId, ignore_cooldown: ignoreCooldown }),
      })
      if (res?.overview) {
        overviewQuery.setData?.(res.overview)
      } else {
        await overviewQuery.refetch()
      }
      if (apply) {
        const cnt = res?.applied ?? 0
        toast.success(cnt > 0 ? `已调价保供 ${cnt} 个分组并同步释放可调度账号` : "当前无需写入调整或分组处于冷却中")
      } else {
        toast.success("已重新扫描实时水位与建议倍率")
      }
    } catch (err) {
      toast.error(err instanceof Error ? err.message : apply ? "应用自动调价失败" : "刷新试算失败")
    } finally {
      setRunningApply(false)
      setBusyGroupId(null)
    }
  }

  async function handleRestoreBaseline(group: OHLaoAutoPricingGroupEvaluation) {
    const ok = await confirm({
      title: `确认将「${group.group_name}」回退至基准原价 ×${fmtRatio(group.baseline_rate)}？`,
      description: "回退后将立即覆盖该分组当前线上倍率并恢复原价计费。",
      confirmLabel: "确认回退原价",
    })
    if (!ok) return
    setBusyGroupId(group.group_id)
    try {
      const updated = await apiFetch<OHLaoAutoPricingOverview>(
        `/ohlao/auto-pricing/groups/${group.group_id}/restore-baseline`,
        { method: "POST" },
      )
      if (updated?.policy) {
        overviewQuery.setData?.(updated)
      } else {
        await overviewQuery.refetch()
      }
      toast.success(`分组「${group.group_name}」已回退至基准原价 ×${fmtRatio(group.baseline_rate)}`)
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "回退基准原价失败")
    } finally {
      setBusyGroupId(null)
    }
  }

  function openGroupRuleEditor(group: OHLaoAutoPricingGroupEvaluation) {
    const existing = (draft.group_rules ?? []).find(
      (r) => r.group_id === group.group_id || (r.group_name && r.group_name.toLowerCase() === group.group_name.toLowerCase()),
    )
    setEditingRule({
      group_id: group.group_id,
      group_name: group.group_name,
      enabled: existing?.enabled ?? true,
      min_available_accounts: existing?.min_available_accounts != null ? String(existing.min_available_accounts) : "",
      markup_percent: existing?.markup_percent != null ? String(existing.markup_percent) : "",
      min_margin: existing?.min_margin != null ? String(existing.min_margin) : "",
      max_rate_multiplier: existing?.max_rate_multiplier != null ? String(existing.max_rate_multiplier) : "",
      pinned_baseline_rate: existing?.pinned_baseline_rate != null ? String(existing.pinned_baseline_rate) : "",
    })
  }

  async function saveEditedGroupRule() {
    if (!editingRule) return
    let minAvail: number | undefined
    let markup: number | undefined
    let minMargin: number | undefined
    let maxRate: number | undefined
    let pinned: number | undefined
    try {
      minAvail = optionalInt(editingRule.min_available_accounts)
      markup = optionalFloat(editingRule.markup_percent)
      minMargin = optionalFloat(editingRule.min_margin)
      maxRate = optionalFloat(editingRule.max_rate_multiplier)
      pinned = optionalFloat(editingRule.pinned_baseline_rate)
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "规则参数格式有误")
      return
    }

    const nextRule: AutoPricingGroupRule = {
      group_id: editingRule.group_id,
      group_name: editingRule.group_name,
      enabled: editingRule.enabled,
    }
    if (minAvail !== undefined) nextRule.min_available_accounts = minAvail
    if (markup !== undefined) nextRule.markup_percent = markup
    if (minMargin !== undefined) nextRule.min_margin = minMargin
    if (maxRate !== undefined) nextRule.max_rate_multiplier = maxRate
    if (pinned !== undefined && pinned > 0) nextRule.pinned_baseline_rate = pinned

    const hasOverride =
      nextRule.enabled === false ||
      nextRule.min_available_accounts !== undefined ||
      nextRule.markup_percent !== undefined ||
      nextRule.min_margin !== undefined ||
      nextRule.max_rate_multiplier !== undefined ||
      nextRule.pinned_baseline_rate !== undefined

    const filtered = (draft.group_rules ?? []).filter(
      (r) => r.group_id !== editingRule.group_id && (r.group_name ?? "").toLowerCase() !== editingRule.group_name.toLowerCase(),
    )
    const nextRules = hasOverride ? [...filtered, nextRule] : filtered
    const nextPolicy = { ...draft, group_rules: nextRules }
    setDraft(nextPolicy)
    setEditingRule(null)
    await savePolicy(nextPolicy, `已更新分组「${editingRule.group_name}」调价规则`)
  }

  const { refreshing: scanningRefresh, triggerRefresh: triggerScanRefresh } = useManualRefresh({
    onRefresh: () => handleRun(false),
    loading: overviewQuery.fetching || runningApply,
    toastOnSuccess: false,
  })

  if (!isMainInstance) {
    return (
      <div className="space-y-4">
        <InstanceDataNotice
          title="自动调价保供仅作用于 Sub2API 主站"
          detail="当前处于副站实例视图，为防止跨实例误修改主站分组倍率与调价策略，已隔离主站自动调价。请切回「Sub2API 主站」查看。"
        />
      </div>
    )
  }

  if (capabilities.data && !capabilities.data.sub2api_connected) {
    return (
      <div className="space-y-4">
        <Sub2APIRequiredNotice
          feature="自动调价保供"
          description="可用账号不足时，跟随上游成本自动上调分组倍率并恢复可用。"
        />
      </div>
    )
  }

  const canWrite = overview?.can_write ?? false
  const groups = overview?.groups ?? []
  const visibleGroups =
    groupFilter === "needs_raise"
      ? groups.filter((g) => g.recommended_action === "raise" || g.status === "recommend_raise" || g.status === "capped_blocked")
      : groupFilter === "elevated"
        ? groups.filter((g) => g.elevated || g.status === "elevated_holding" || g.status === "recommend_restore" || g.recommended_action === "restore_baseline")
        : groups
  const events = overview?.events ?? []
  const summary = overview?.summary
  const actionableCount = groups.filter((g) => g.recommended_action !== "none").length

  return (
    <div className="space-y-4">
      {embedded ? (
        <div className="flex flex-wrap items-center justify-between gap-2">
          <div className="text-xs text-muted-foreground">
            {overview?.generated_at ? `自动调价试算刷新于 ${relativeTime(overview.generated_at)}` : "各分组实时可用水位与加价保供试算"}
          </div>
          <div className="flex items-center gap-2">
            <Button
              type="button"
              variant="outline"
              size="sm"
              className="h-7 rounded-[var(--ui-radius)] px-2.5 text-xs"
              disabled={scanningRefresh}
              onClick={() => void triggerScanRefresh()}
            >
              {scanningRefresh ? "扫描中..." : "重新扫描试算"}
            </Button>
            <Button
              type="button"
              size="sm"
              className="h-7 gap-1.5 rounded-[var(--ui-radius)] px-2.5 text-xs"
              disabled={!canWrite || runningApply || actionableCount === 0}
              onClick={() => void handleRun(true, 0, true)}
            >
              <Play className="size-3" />
              {runningApply ? "执行中..." : `一键应用全部建议 (${actionableCount})`}
            </Button>
          </div>
        </div>
      ) : (
        <PageHeader
          icon={<TrendingUp className="size-4" />}
          title="自动调价"
          description="优先展示缺号分组水位与加价试算建议，全局默认参数与审计流置于下方"
          filters={
            <RouteViewTabs
              ariaLabel="倍率与调价视图切换"
              activePath="/rates/auto-pricing"
              items={[
                { to: "/scheduler?tab=rates", label: "倍率守护", icon: ShieldCheck },
                { to: "/rates/auto-pricing", label: "自动调价", icon: TrendingUp },
              ]}
            />
          }
          status={
            overview?.generated_at ? <span>刷新于 {relativeTime(overview.generated_at)}</span> : undefined
          }
          onRefresh={() => void triggerScanRefresh()}
          refreshing={scanningRefresh}
          refreshLabel="重新扫描试算"
          refreshLoadingLabel="扫描中"
          actions={
            <Button
              type="button"
              size="sm"
              className="h-8 gap-1.5 rounded-[var(--ui-radius)] text-xs"
              disabled={!canWrite || runningApply || actionableCount === 0}
              onClick={() => void handleRun(true, 0, true)}
            >
              <Play className="size-3.5" />
              {runningApply ? "执行中..." : `一键应用全部建议 (${actionableCount})`}
            </Button>
          }
        />
      )}

      {/* 顶部 4 指标概览 */}
      <div className="grid grid-cols-1 gap-2.5 sm:grid-cols-2 xl:grid-cols-4">
        <Card className="ops-surface rounded-[var(--ui-panel-radius)] border py-0 shadow-none">
          <CardContent className="flex items-center justify-between gap-2.5 px-3 py-2.5">
            <div className="min-w-0 space-y-0.5">
              <p className="text-[0.75rem] text-muted-foreground">自动调价保供</p>
              <div className="flex items-center gap-2">
                <span className="truncate text-sm font-semibold text-foreground">
                  {draft.enabled ? (draft.mode === "apply" ? "自动生效 (Apply)" : "仅试算 (Observe)") : "已关闭"}
                </span>
              </div>
              <p className="truncate text-[0.75rem] text-muted-foreground">随每分钟倍率守护巡检</p>
            </div>
            <div className="flex shrink-0 flex-col items-end gap-1.5">
              <Switch
                aria-label="启用自动调价保供"
                checked={draft.enabled}
                disabled={savingPolicy}
                onCheckedChange={(checked) => {
                  const next = { ...draft, enabled: checked }
                  setDraft(next)
                  void savePolicy(next, checked ? "已开启自动调价巡检" : "已关闭自动调价巡检")
                }}
              />
              <Button
                type="button"
                variant="outline"
                size="sm"
                className="h-6 rounded-[var(--ui-radius)] px-2 text-[0.75rem]"
                disabled={savingPolicy || !draft.enabled}
                onClick={() => {
                  const nextMode: "observe" | "apply" = draft.mode === "apply" ? "observe" : "apply"
                  const next: OHLaoAutoPricingPolicy = { ...draft, mode: nextMode }
                  setDraft(next)
                  void savePolicy(
                    next,
                    nextMode === "apply" ? "已切换为自动改写 Sub2API 倍率模式" : "已切换为仅试算预览模式",
                  )
                }}
              >
                {draft.mode === "apply" ? "切回 Observe" : "启用 Apply"}
              </Button>
            </div>
          </CardContent>
        </Card>

        <KpiMetricCard
          className="ops-surface"
          label="缺号待加价分组"
          icon={<SlidersHorizontal className="size-3.5 text-warning" />}
          valueClassName="text-warning"
          value={
            <>
              {summary?.needs_raise_count ?? 0}
              <span className="ml-1.5 font-sans text-xs font-normal text-muted-foreground">
                / {summary?.total_groups ?? 0} 个分组
              </span>
            </>
          }
          hint={`封顶受限 ${summary?.capped_blocked_count ?? 0} 个`}
          progressPercent={Math.round(((summary?.needs_raise_count ?? 0) / Math.max(1, summary?.total_groups ?? 1)) * 100)}
          progressClassName="bg-warning/80"
          active={groupFilter === "needs_raise"}
          title="点击筛选缺号待加价分组"
          onClick={() => setGroupFilter((prev) => (prev === "needs_raise" ? "all" : "needs_raise"))}
        />

        <KpiMetricCard
          className="ops-surface"
          label="抬价保供运行中"
          icon={<TrendingUp className="size-3.5 text-brand" />}
          valueClassName="text-brand"
          value={summary?.elevated_groups_count ?? 0}
          hint={`具备回落原价条件 ${summary?.restore_ready_count ?? 0} 个`}
          active={groupFilter === "elevated"}
          title="点击筛选抬价保供运行中分组"
          onClick={() => setGroupFilter((prev) => (prev === "elevated" ? "all" : "elevated"))}
        />

        <KpiMetricCard
          className="ops-surface"
          label="近期保供救活账号"
          icon={<CheckCircle2 className="size-3.5 text-success" />}
          valueClassName="text-success"
          value={summary?.recent_recovered_total ?? 0}
          hint={`近 ${events.length} 次调价累计恢复`}
          title="点击定位至最近保供调价审计记录"
          onClick={() => eventsSectionRef.current?.scrollIntoView({ behavior: "smooth", block: "start" })}
        />
      </div>

      {/* 首屏主角：分组水位与建议表 */}
      <Card className="ops-surface border shadow-none">
        <CardHeader className="flex flex-row items-center justify-between gap-2 pb-2">
          <CardTitle className="text-sm font-semibold">各分组实时可用水位与自动调价试算</CardTitle>
          {groupFilter !== "all" ? (
            <Button
              type="button"
              variant="ghost"
              size="sm"
              className="h-7 gap-1 px-2 text-xs text-muted-foreground"
              onClick={() => setGroupFilter("all")}
            >
              <RotateCcw className="size-3" />
              显示全部 ({groups.length})
            </Button>
          ) : null}
        </CardHeader>
        <CardContent className="p-0">
          <div className="overflow-x-auto">
            <Table className="w-full min-w-[960px] table-fixed" ariaLabel="分组水位与保供调价列表">
              <colgroup>
                <col className="w-[20%]" />
                <col className="w-[14%]" />
                <col className="w-[11%]" />
                <col className="w-[19%]" />
                <col className="w-[22%]" />
                <col className="w-[14%]" />
              </colgroup>
              <TableHeader className="bg-muted/35">
                <TableRow>
                  <TableHead className="pl-4">分组</TableHead>
                  <TableHead className="text-right">健康水位 / 阈值</TableHead>
                  <TableHead className="text-right">当前 / 原价</TableHead>
                  <TableHead>跟随上游锚点 & 建议倍率</TableHead>
                  <TableHead>状态与原因</TableHead>
                  <TableHead className="pr-4 text-right">操作</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {visibleGroups.length === 0 ? (
                  <TableRow>
                    <TableCell colSpan={6} className="py-8 text-center text-sm text-muted-foreground">
                      <div className="flex flex-col items-center justify-center gap-2">
                        <span>
                          {overviewQuery.loading
                            ? "正在加载 Sub2API 分组水位..."
                            : groupFilter !== "all"
                              ? "当前筛选条件下没有匹配分组。"
                              : "未检测到活跃分组。"}
                        </span>
                        {!overviewQuery.loading && groupFilter !== "all" ? (
                          <Button
                            type="button"
                            variant="outline"
                            size="sm"
                            className="h-7 text-xs"
                            onClick={() => setGroupFilter("all")}
                          >
                            重置筛选
                          </Button>
                        ) : null}
                      </div>
                    </TableCell>
                  </TableRow>
                ) : (
                  visibleGroups.map((g) => {
                    const meta = statusBadgeMeta(g.status)
                    const busy = busyGroupId === g.group_id
                    return (
                      <TableRow key={g.group_id}>
                        <TableCell className="whitespace-normal pl-4 align-top">
                          <div className="flex flex-wrap items-center gap-1.5">
                            <span className="text-sm font-semibold text-foreground">{g.group_name}</span>
                            {g.platform ? (
                              <Badge variant="outline" className="text-xs font-normal">
                                {g.platform}
                              </Badge>
                            ) : null}
                            {g.has_custom_rule ? (
                              <Badge variant="outline" className="border-brand/35 bg-brand/5 text-xs text-brand">
                                独立规则
                              </Badge>
                            ) : null}
                          </div>
                          <p className="mt-1 text-xs text-muted-foreground tabular-nums">
                            封顶 ×{fmtRatio(g.max_rate_multiplier)} · +{g.markup_percent}% / 毛利≥{fmtRatio(g.min_margin)}
                          </p>
                        </TableCell>
                        <TableCell className="text-right align-top">
                          <div className="font-mono text-sm font-semibold tabular-nums">
                            <span className={g.healthy_available_count < g.min_available_target ? "text-warning" : "text-success"}>
                              {g.healthy_available_count}
                            </span>
                            <span className="text-muted-foreground"> / {g.min_available_target}</span>
                          </div>
                          <p className="mt-1 text-xs text-muted-foreground tabular-nums">
                            OAuth {g.oauth_available_count} · Key {g.key_healthy_count} · 可救 {g.guard_paused_recoverable}
                          </p>
                        </TableCell>
                        <TableCell className="text-right align-top font-mono tabular-nums">
                          <div className="text-sm font-semibold text-foreground">×{fmtRatio(g.current_rate)}</div>
                          <div className="mt-1 text-xs text-muted-foreground">原价 ×{fmtRatio(g.baseline_rate)}</div>
                        </TableCell>
                        <TableCell className="whitespace-normal align-top">
                          {g.recommended_rate != null ? (
                            <div className="text-sm">
                              <span className="font-mono font-semibold text-brand tabular-nums">
                                → ×{fmtRatio(g.recommended_rate)}
                              </span>
                              <span className="ml-1.5 text-xs text-muted-foreground tabular-nums">
                                (可用将达 {g.projected_available} 个)
                              </span>
                            </div>
                          ) : (
                            <span className="text-sm text-muted-foreground">-</span>
                          )}
                          {g.anchor_candidate ? (
                            <p className="mt-1 text-xs text-muted-foreground">
                              锚点：{g.anchor_candidate.channel_name} · 上游 ×{fmtRatio(g.anchor_candidate.upstream_ratio)}
                            </p>
                          ) : null}
                        </TableCell>
                        <TableCell className="whitespace-normal align-top">
                          <div className="flex flex-wrap items-center gap-1.5">
                            <Badge variant="outline" className={cn("text-xs", meta.cls)}>
                              {meta.label}
                            </Badge>
                            {g.cooldown_active ? (
                              <Badge variant="outline" className="text-xs text-muted-foreground tabular-nums">
                                冷却 {g.cooldown_remaining_sec}s
                              </Badge>
                            ) : null}
                          </div>
                          <p className="mt-1 text-xs leading-relaxed text-muted-foreground">{g.reason}</p>
                        </TableCell>
                        <TableCell className="whitespace-normal pr-4 text-right align-top">
                          <div className="flex flex-wrap justify-end gap-1.5">
                            {g.recommended_action === "raise" ? (
                              <Button
                                type="button"
                                size="sm"
                                className="h-8 px-2.5 text-xs"
                                disabled={!canWrite || busy}
                                onClick={() => void handleRun(true, g.group_id, true)}
                              >
                                {busy ? "调价中" : "一键加价保供"}
                              </Button>
                            ) : null}
                            {g.elevated && g.baseline_rate > 0 && Math.abs(g.baseline_rate - g.current_rate) > 1e-6 ? (
                              <Button
                                type="button"
                                variant="outline"
                                size="sm"
                                className="h-8 gap-1 px-2.5 text-xs"
                                disabled={!canWrite || busy}
                                onClick={() => void handleRestoreBaseline(g)}
                              >
                                <RotateCcw className="size-3.5" />
                                回退原价
                              </Button>
                            ) : null}
                            <Button
                              type="button"
                              variant="outline"
                              size="sm"
                              className="h-8 gap-1 px-2.5 text-xs"
                              onClick={() => openGroupRuleEditor(g)}
                            >
                              <SlidersHorizontal className="size-3.5" />
                              规则
                            </Button>
                          </div>
                        </TableCell>
                      </TableRow>
                    )
                  })
                )}
              </TableBody>
            </Table>
          </div>
        </CardContent>
      </Card>

      {/* 次级配置区：全局默认加价规则 */}
      <Card className="ops-surface border shadow-none">
        <CardHeader className="flex flex-col gap-2 pb-3 sm:flex-row sm:items-center sm:justify-between">
          <div>
            <CardTitle className="flex items-center gap-2 text-sm font-semibold">
              <SlidersHorizontal className="size-4 text-brand" />
              全局默认调价规则
            </CardTitle>
            <p className="mt-0.5 text-xs text-muted-foreground">
              可用低于阈值时按最低成本锚点加价并联动倍率守护，受最高封顶保护；单分组可覆盖此规则。
            </p>
          </div>
          <Button
            type="button"
            size="sm"
            className="h-8 shrink-0 gap-1.5 text-xs"
            disabled={savingPolicy}
            onClick={() => void savePolicy(draft)}
          >
            <Save className="size-3.5" />
            {savingPolicy ? "保存中..." : "保存全局规则"}
          </Button>
        </CardHeader>
        <CardContent className="space-y-4">
          <div className="grid grid-cols-2 gap-3 sm:grid-cols-3 lg:grid-cols-6">
            <label className="space-y-1 text-xs">
              <span className="text-muted-foreground">最低可用账号数</span>
              <Input
                type="number"
                min={1}
                max={50}
                value={draft.min_available_accounts}
                onChange={(e) => setDraft({ ...draft, min_available_accounts: Number(e.target.value) || 1 })}
                className="h-8 font-mono text-xs"
              />
            </label>
            <label className="space-y-1 text-xs">
              <span className="text-muted-foreground">跟随加价比例 (%)</span>
              <Input
                type="number"
                min={0}
                max={500}
                step={0.5}
                value={draft.markup_percent}
                onChange={(e) => setDraft({ ...draft, markup_percent: Number(e.target.value) || 0 })}
                className="h-8 font-mono text-xs"
              />
            </label>
            <label className="space-y-1 text-xs">
              <span className="text-muted-foreground">最低保底毛利差</span>
              <Input
                type="number"
                min={0}
                max={20}
                step={0.01}
                value={draft.min_margin}
                onChange={(e) => setDraft({ ...draft, min_margin: Number(e.target.value) || 0 })}
                className="h-8 font-mono text-xs"
              />
            </label>
            <label className="space-y-1 text-xs">
              <span className="text-muted-foreground">最高封顶倍率</span>
              <Input
                type="number"
                min={0.01}
                max={100}
                step={0.1}
                value={draft.max_rate_multiplier}
                onChange={(e) => setDraft({ ...draft, max_rate_multiplier: Number(e.target.value) || 0.1 })}
                className="h-8 font-mono text-xs"
              />
            </label>
            <label className="space-y-1 text-xs">
              <span className="text-muted-foreground">向上取整步长</span>
              <Input
                type="number"
                min={0.001}
                max={1}
                step={0.001}
                value={draft.round_step}
                onChange={(e) => setDraft({ ...draft, round_step: Number(e.target.value) || 0.01 })}
                className="h-8 font-mono text-xs"
              />
            </label>
            <label className="space-y-1 text-xs">
              <span className="text-muted-foreground">调价冷却 (秒)</span>
              <Input
                type="number"
                min={30}
                max={86400}
                value={draft.cooldown_seconds}
                onChange={(e) => setDraft({ ...draft, cooldown_seconds: Number(e.target.value) || 300 })}
                className="h-8 font-mono text-xs"
              />
            </label>
          </div>
          <div className="flex flex-wrap items-center gap-6 border-t border-border/60 pt-3 text-xs">
            <label className="flex cursor-pointer items-center gap-2 text-muted-foreground">
              <Switch
                checked={draft.auto_restore_baseline}
                onCheckedChange={(checked) => setDraft({ ...draft, auto_restore_baseline: checked })}
              />
              <span>低价主力账号恢复后自动回落基准原价</span>
            </label>
            <label className="flex cursor-pointer items-center gap-2 text-muted-foreground">
              <Switch
                checked={draft.notify_on_adjust}
                onCheckedChange={(checked) => setDraft({ ...draft, notify_on_adjust: checked })}
              />
              <span>调价触发时发送多渠道通知（自动调价事件）</span>
            </label>
          </div>
        </CardContent>
      </Card>

      {/* 调价审计流水 */}
      <div ref={eventsSectionRef}>
        <Card className="ops-surface border shadow-none">
        <CardHeader className="pb-2">
          <CardTitle className="flex items-center gap-2 text-sm font-semibold">
            <CheckCircle2 className="size-4 text-success" />
            最近保供调价审计记录
          </CardTitle>
        </CardHeader>
        <CardContent className="p-0">
          <div className="overflow-x-auto">
            <Table className="w-full min-w-[820px] table-fixed" ariaLabel="最近保供调价审计记录">
              <colgroup>
                <col className="w-[11%]" />
                <col className="w-[16%]" />
                <col className="w-[12%]" />
                <col className="w-[16%]" />
                <col className="w-[15%]" />
                <col className="w-[30%]" />
              </colgroup>
              <TableHeader className="bg-muted/35">
                <TableRow>
                  <TableHead className="pl-4">时间</TableHead>
                  <TableHead>分组</TableHead>
                  <TableHead>动作</TableHead>
                  <TableHead>倍率变更</TableHead>
                  <TableHead>水位与恢复</TableHead>
                  <TableHead className="pr-4">说明</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {events.length === 0 ? (
                  <TableRow>
                    <TableCell colSpan={6} className="py-6 text-center text-sm text-muted-foreground">
                      暂无自动调价或回退记录。
                    </TableCell>
                  </TableRow>
                ) : (
                  events.map((ev) => (
                    <TableRow key={ev.id}>
                      <TableCell className="pl-4 text-xs text-muted-foreground tabular-nums" title={dateTime(ev.created_at)}>
                        {relativeTime(ev.created_at)}
                      </TableCell>
                      <TableCell className="truncate text-sm font-medium text-foreground" title={ev.group_name}>
                        {ev.group_name}
                      </TableCell>
                      <TableCell>
                        <Badge variant="outline" className="text-xs">
                          {actionLabel(ev.action)}
                        </Badge>
                      </TableCell>
                      <TableCell className="font-mono text-sm tabular-nums">
                        ×{fmtRatio(ev.previous_rate)} → <span className="font-semibold text-foreground">×{fmtRatio(ev.new_rate)}</span>
                      </TableCell>
                      <TableCell className="text-xs text-muted-foreground tabular-nums">
                        {ev.available_before}/{ev.min_available_target} → +{ev.recovered_accounts} 账号
                      </TableCell>
                      <TableCell className="whitespace-normal pr-4 text-xs leading-5 text-muted-foreground">{ev.reason}</TableCell>
                    </TableRow>
                  ))
                )}
              </TableBody>
            </Table>
          </div>
        </CardContent>
      </Card>
      </div>

      {/* 单组规则弹窗 */}
      <Dialog open={editingRule != null} onOpenChange={(open) => !open && setEditingRule(null)}>
        <DialogContent className="w-[calc(100vw-2rem)] sm:max-w-md">
          <DialogHeader>
            <DialogTitle>分组「{editingRule?.group_name}」调价规则</DialogTitle>
            <DialogDescription>留空的数字项自动继承全局规则，设置后仅对该分组单独生效。</DialogDescription>
          </DialogHeader>
          {editingRule ? (
            <div className="space-y-3 text-xs">
              <div className="flex items-center justify-between rounded-[var(--ui-radius)] border border-border px-3 py-2.5">
                <span className="font-medium text-foreground">启用该分组自动调价</span>
                <Switch
                  checked={editingRule.enabled}
                  onCheckedChange={(checked) => setEditingRule({ ...editingRule, enabled: checked })}
                />
              </div>
              <div className="grid grid-cols-2 gap-3">
                <label className="space-y-1">
                  <span className="text-muted-foreground">最低可用账号数</span>
                  <Input
                    type="number"
                    placeholder={String(draft.min_available_accounts)}
                    value={editingRule.min_available_accounts}
                    onChange={(e) => setEditingRule({ ...editingRule, min_available_accounts: e.target.value })}
                    className="h-8 font-mono text-xs"
                  />
                </label>
                <label className="space-y-1">
                  <span className="text-muted-foreground">跟随加价 (%)</span>
                  <Input
                    type="number"
                    step="0.5"
                    placeholder={String(draft.markup_percent)}
                    value={editingRule.markup_percent}
                    onChange={(e) => setEditingRule({ ...editingRule, markup_percent: e.target.value })}
                    className="h-8 font-mono text-xs"
                  />
                </label>
                <label className="space-y-1">
                  <span className="text-muted-foreground">最低保底毛利差</span>
                  <Input
                    type="number"
                    step="0.01"
                    placeholder={String(draft.min_margin)}
                    value={editingRule.min_margin}
                    onChange={(e) => setEditingRule({ ...editingRule, min_margin: e.target.value })}
                    className="h-8 font-mono text-xs"
                  />
                </label>
                <label className="space-y-1">
                  <span className="text-muted-foreground">最高封顶倍率</span>
                  <Input
                    type="number"
                    step="0.1"
                    placeholder={String(draft.max_rate_multiplier)}
                    value={editingRule.max_rate_multiplier}
                    onChange={(e) => setEditingRule({ ...editingRule, max_rate_multiplier: e.target.value })}
                    className="h-8 font-mono text-xs"
                  />
                </label>
              </div>
              <label className="block space-y-1">
                <span className="text-muted-foreground">固定基准原价（留空则自动记录抬价前原倍率）</span>
                <Input
                  type="number"
                  step="0.01"
                  placeholder="自动记忆"
                  value={editingRule.pinned_baseline_rate}
                  onChange={(e) => setEditingRule({ ...editingRule, pinned_baseline_rate: e.target.value })}
                  className="h-8 font-mono text-xs"
                />
              </label>
              <div className="flex justify-end gap-2 pt-2">
                <Button type="button" variant="outline" size="sm" onClick={() => setEditingRule(null)}>
                  取消
                </Button>
                <Button type="button" size="sm" disabled={savingPolicy} onClick={() => void saveEditedGroupRule()}>
                  保存单组规则
                </Button>
              </div>
            </div>
          ) : null}
        </DialogContent>
      </Dialog>
      {confirmDialog}
    </div>
  )
}

export default AutoPricingPage
