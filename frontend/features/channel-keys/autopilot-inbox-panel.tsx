import { useCallback, useEffect, useMemo, useRef, useState } from "react"
import {
  AlertTriangle,
  Bot,
  Check,
  ChevronDown,
  ChevronUp,
  Mail,
  Play,
  RotateCcw,
  Save,
  ShieldAlert,
  ShieldCheck,
  SlidersHorizontal,
  X,
} from "lucide-react"
import { toast } from "sonner"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card"
import { Input } from "@/components/ui/input"
import { KpiMetricCard } from "@/components/ui/kpi-metric-card"
import { Segmented } from "@/components/ui/segmented"
import { EmptyState, ErrorAlert, PageLoading } from "@/components/ui/state-feedback"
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
import type {
  AutopilotMode,
  OHLaoAutopilotAction,
  OHLaoAutopilotOverview,
  OHLaoAutopilotPolicy,
  OHLaoAutopilotRunResult,
} from "@/lib/api-types"
import { relativeTime } from "@/lib/format"
import { cn } from "@/lib/utils"

const SEVERITY_BADGE: Record<string, string> = {
  p0: "border-danger/50 bg-danger/15 text-danger",
  p1: "border-warning/50 bg-warning/15 text-warning",
  p2: "border-border bg-muted/50 text-muted-foreground",
}

const MODE_OPTIONS: Array<{ value: AutopilotMode; label: string }> = [
  { value: "observe", label: "演练建议 (Observe)" },
  { value: "stop_loss", label: "T0 自动止损" },
  { value: "autopilot", label: "T1 自动止损 + 补位" },
]

export function AutopilotInboxPanel({
  highlightGroupID,
}: {
  highlightGroupID?: number | null
}) {
  const [overview, setOverview] = useState<OHLaoAutopilotOverview | null>(null)
  const [policyDraft, setPolicyDraft] = useState<OHLaoAutopilotPolicy | null>(null)
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState<string | null>(null)
  const [savingPolicy, setSavingPolicy] = useState(false)
  const [runningCycle, setRunningCycle] = useState(false)
  const [busyActionID, setBusyActionID] = useState<number | null>(null)
  const [sendingDigest, setSendingDigest] = useState<string | null>(null)
  const [policyExpanded, setPolicyExpanded] = useState(false)
  const [matrixFilter, setMatrixFilter] = useState<"all" | "issues" | "single">("all")
  const [pendingFilter, setPendingFilter] = useState<"all" | "p0" | "p1">("all")
  const highlightedRowRef = useRef<HTMLTableRowElement | null>(null)
  const scrolledToHighlightRef = useRef<number | null>(null)

  const loadOverview = useCallback(async () => {
    setLoading(true)
    setError(null)
    try {
      const res = await apiFetch<OHLaoAutopilotOverview>("/ohlao/autopilot/overview")
      setOverview(res)
      setPolicyDraft(res.policy)
    } catch (e) {
      setError((e as Error).message || "加载智能调控止损与体检矩阵失败")
    } finally {
      setLoading(false)
    }
  }, [])

  useEffect(() => {
    void loadOverview()
  }, [loadOverview])

  async function handleSavePolicy() {
    if (!policyDraft) return
    setSavingPolicy(true)
    try {
      const saved = await apiFetch<OHLaoAutopilotPolicy>("/ohlao/autopilot/policy", {
        method: "PUT",
        body: JSON.stringify(policyDraft),
      })
      setPolicyDraft(saved)
      toast.success(`智能调控策略已保存（模式：${saved.mode}）`)
      await loadOverview()
    } catch (e) {
      toast.error((e as Error).message || "保存智能调控策略失败")
    } finally {
      setSavingPolicy(false)
    }
  }

  async function handleRunNow() {
    setRunningCycle(true)
    try {
      const res = await apiFetch<OHLaoAutopilotRunResult>("/ohlao/autopilot/run", { method: "POST" })
      toast.success(
        `巡检完成：自动执行 ${res.auto_applied_count} 项（暗涨熔断 ${res.real_cost_tripped} / 补位 ${res.standby_promoted}），新增待办 ${res.pending_created} 项`,
      )
      await loadOverview()
    } catch (e) {
      toast.error((e as Error).message || "执行巡检失败")
    } finally {
      setRunningCycle(false)
    }
  }

  async function handleAction(action: OHLaoAutopilotAction, op: "apply" | "rollback" | "dismiss") {
    setBusyActionID(action.id)
    try {
      await apiFetch(`/ohlao/autopilot/actions/${action.id}/${op}`, { method: "POST" })
      toast.success(
        op === "apply" ? "已执行该优化动作" : op === "rollback" ? "已一键回滚至操作前状态" : "已忽略该待办",
      )
      await loadOverview()
    } catch (e) {
      toast.error((e as Error).message || "操作失败")
    } finally {
      setBusyActionID(null)
    }
  }

  async function handleSendDigest(kind: "morning" | "evening") {
    setSendingDigest(kind)
    try {
      const res = await apiFetch<{ subject: string; sent: boolean }>("/ohlao/autopilot/digest/send", {
        method: "POST",
        body: JSON.stringify({ kind, send: true }),
      })
      toast.success(`已发送：${res.subject}`)
    } catch (e) {
      toast.error((e as Error).message || "发送简报失败")
    } finally {
      setSendingDigest(null)
    }
  }

  const pendingActions = overview?.pending_actions ?? []
  const filteredPending = useMemo(() => {
    if (pendingFilter === "all") return pendingActions
    return pendingActions.filter((item) => item.severity === pendingFilter)
  }, [pendingActions, pendingFilter])

  const matrixRows = overview?.matrix ?? []
  const filteredMatrix = useMemo(() => {
    if (matrixFilter === "single") return matrixRows.filter((row) => row.single_provider_risk)
    if (matrixFilter === "issues") return matrixRows.filter((row) => row.issues.length > 0 || row.single_provider_risk)
    return matrixRows
  }, [matrixFilter, matrixRows])

  useEffect(() => {
    if (!highlightGroupID || !overview || scrolledToHighlightRef.current === highlightGroupID) return
    const target = highlightedRowRef.current
    if (target && typeof target.scrollIntoView === "function") {
      scrolledToHighlightRef.current = highlightGroupID
      target.scrollIntoView({ behavior: "smooth", block: "center" })
    }
  }, [highlightGroupID, overview, filteredMatrix.length])

  if (loading && !overview) {
    return <PageLoading />
  }
  if (error && !overview) {
    return <ErrorAlert title="读取智能调控状态失败" message={error} onRetry={() => void loadOverview()} />
  }

  const sum = overview?.summary ?? {
    total_groups: 0,
    single_provider_count: 0,
    priority_invert_count: 0,
    cost_drag_count: 0,
    empty_model_map_count: 0,
    pending_action_count: 0,
    p0_pending_count: 0,
    auto_applied_24h: 0,
  }

  return (
    <div className="space-y-4">
      {(overview?.guard_active_vendors?.length ?? 0) > 0 ? (
        <div className="flex flex-wrap items-center gap-2 rounded-[var(--ui-panel-radius)] border border-warning/35 bg-warning/10 px-3.5 py-2 text-xs text-warning">
          <ShieldCheck className="size-4 shrink-0" />
          <span>
            官方状态异常保护生效中：{overview!.guard_active_vendors!.map((v) => v.toUpperCase()).join(" / ")}（已暂停非确凿波动类误杀，仅保留成本倒挂与上游确凿失效止损）
          </span>
        </div>
      ) : null}

      <div className="grid grid-cols-2 gap-2.5 sm:grid-cols-3 lg:grid-cols-6">
        <KpiMetricCard
          label="待办建议"
          value={sum.pending_action_count}
          tone={sum.p0_pending_count > 0 ? "danger" : sum.pending_action_count > 0 ? "warning" : "success"}
          hint={sum.p0_pending_count > 0 ? `含 ${sum.p0_pending_count} 条 P0 紧急` : "可一键采纳"}
          icon={<ShieldAlert className="size-3.5 text-warning" />}
        />
        <KpiMetricCard
          label="24h 自动止损"
          value={sum.auto_applied_24h}
          tone="brand"
          hint={`10m 熔断配额 ${overview?.blast_radius_used_10m ?? 0}/${policyDraft?.blast_radius_max_per_10m ?? 6}`}
          icon={<Bot className="size-3.5 text-brand" />}
        />
        <KpiMetricCard
          label="单点上游组"
          value={sum.single_provider_count}
          tone={sum.single_provider_count > 0 ? "danger" : "success"}
          hint={`共 ${sum.total_groups} 个盈利分组`}
          icon={<AlertTriangle className="size-3.5 text-danger" />}
        />
        <KpiMetricCard
          label="优先级倒挂组"
          value={sum.priority_invert_count}
          tone={sum.priority_invert_count > 0 ? "warning" : "default"}
          hint="便宜号排在贵号后"
        />
        <KpiMetricCard
          label="贵杂号拖累组"
          value={sum.cost_drag_count}
          tone={sum.cost_drag_count > 0 ? "warning" : "default"}
          hint="移出可大幅提毛利"
        />
        <KpiMetricCard
          label="空白模型映射"
          value={sum.empty_model_map_count}
          tone={sum.empty_model_map_count > 0 ? "warning" : "default"}
          hint="404→503 高危口子"
          icon={<ShieldCheck className="size-3.5 text-success" />}
        />
      </div>

      {/* 紧凑护栏指挥条：默认收起细节参数，确保首屏直达变动待办与利润容灾矩阵 */}
      {policyDraft ? (
        <Card className="ops-surface rounded-[var(--ui-panel-radius)] border shadow-none">
          <CardHeader className="flex flex-col gap-3 px-4 py-3 xl:flex-row xl:items-center xl:justify-between">
            <div className="flex flex-wrap items-center gap-3">
              <div className="flex items-center gap-2">
                <Switch
                  checked={policyDraft.enabled}
                  onCheckedChange={(enabled) => setPolicyDraft({ ...policyDraft, enabled })}
                  aria-label="启用智能调控止损"
                />
                <CardTitle className="text-sm font-semibold">无人值守止损护栏</CardTitle>
              </div>
              <Segmented
                value={policyDraft.mode}
                onValueChange={(mode) => setPolicyDraft({ ...policyDraft, mode })}
                options={MODE_OPTIONS}
                ariaLabel="智能调控模式"
              />
              {!policyExpanded ? (
                <div className="flex flex-wrap items-center gap-1.5 text-[11px] text-muted-foreground tabular-nums">
                  <Badge variant="outline" className="rounded-[var(--ui-radius)] font-normal">
                    毛利红线 ≥{policyDraft.min_net_margin_pct}%
                  </Badge>
                  <Badge variant="outline" className="rounded-[var(--ui-radius)] font-normal">
                    厂商≥{policyDraft.min_unique_providers}家
                  </Badge>
                  <Badge variant="outline" className="rounded-[var(--ui-radius)] font-normal">
                    10m熔断≤{policyDraft.blast_radius_max_per_10m}
                  </Badge>
                </div>
              ) : null}
            </div>
            <div className="flex flex-wrap items-center gap-2">
              <Button
                type="button"
                variant="outline"
                size="sm"
                className="h-8 gap-1.5 rounded-[var(--ui-radius)] text-xs"
                onClick={() => setPolicyExpanded((prev) => !prev)}
                aria-expanded={policyExpanded}
              >
                <SlidersHorizontal className="size-3.5" />
                {policyExpanded ? "收起参数" : "护栏参数"}
                {policyExpanded ? <ChevronUp className="size-3.5" /> : <ChevronDown className="size-3.5" />}
              </Button>
              <Button
                type="button"
                variant="outline"
                size="sm"
                className="h-8 gap-1.5 rounded-[var(--ui-radius)] text-xs"
                disabled={sendingDigest !== null}
                onClick={() => void handleSendDigest("morning")}
              >
                <Mail className="size-3.5" />
                发晨报
              </Button>
              <Button
                type="button"
                variant="outline"
                size="sm"
                className="h-8 gap-1.5 rounded-[var(--ui-radius)] text-xs"
                disabled={sendingDigest !== null}
                onClick={() => void handleSendDigest("evening")}
              >
                <Mail className="size-3.5" />
                发晚报
              </Button>
              <Button
                type="button"
                variant="outline"
                size="sm"
                className="h-8 gap-1.5 rounded-[var(--ui-radius)] text-xs"
                disabled={runningCycle}
                onClick={() => void handleRunNow()}
              >
                <Play className="size-3.5" />
                {runningCycle ? "巡检中…" : "立即巡检"}
              </Button>
              <Button
                type="button"
                size="sm"
                className="h-8 gap-1.5 rounded-[var(--ui-radius)] text-xs"
                disabled={savingPolicy}
                onClick={() => void handleSavePolicy()}
              >
                <Save className="size-3.5" />
                保存策略
              </Button>
            </div>
          </CardHeader>
          {policyExpanded ? (
            <CardContent className="grid gap-3 border-t border-border/60 px-4 py-3 sm:grid-cols-2 lg:grid-cols-5">
              <label className="space-y-1 text-xs">
                <span className="text-muted-foreground">净毛利止损红线 (%)</span>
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
                <span className="text-muted-foreground">暗涨熔断最小样本 / 偏移%</span>
                <div className="flex gap-1.5">
                  <Input
                    type="number"
                    min={1}
                    value={String(policyDraft.real_cost_min_samples)}
                    onChange={(e) => setPolicyDraft({ ...policyDraft, real_cost_min_samples: Number(e.target.value || 5) })}
                    className="h-8 text-xs tabular-nums"
                    title="最小连续样本数"
                  />
                  <Input
                    type="number"
                    min={1}
                    value={String(policyDraft.real_cost_max_drift_pct)}
                    onChange={(e) => setPolicyDraft({ ...policyDraft, real_cost_max_drift_pct: Number(e.target.value || 15) })}
                    className="h-8 text-xs tabular-nums"
                    title="实测倍率偏移百分比"
                  />
                </div>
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

              <div className="col-span-full flex flex-wrap items-center gap-x-5 gap-y-2 border-t border-border/50 pt-2.5 text-xs">
                <label className="flex cursor-pointer items-center gap-2">
                  <Switch
                    checked={policyDraft.sync_account_cost_enabled}
                    onCheckedChange={(sync_account_cost_enabled) => setPolicyDraft({ ...policyDraft, sync_account_cost_enabled })}
                  />
                  <span>自动回写折后成本至 Sub2API（喂给毫秒利润门）</span>
                </label>
                <label className="flex cursor-pointer items-center gap-2">
                  <Switch
                    checked={policyDraft.real_cost_breaker_enabled}
                    onCheckedChange={(real_cost_breaker_enabled) => setPolicyDraft({ ...policyDraft, real_cost_breaker_enabled })}
                  />
                  <span>实测暗涨熔断器</span>
                </label>
                <label className="flex cursor-pointer items-center gap-2">
                  <Switch
                    checked={policyDraft.auto_rebalance_priority}
                    onCheckedChange={(auto_rebalance_priority) => setPolicyDraft({ ...policyDraft, auto_rebalance_priority })}
                  />
                  <span>组内便宜号自动提权</span>
                </label>
                <label className="flex cursor-pointer items-center gap-2">
                  <Switch
                    checked={policyDraft.auto_disable_invalid_keys}
                    onCheckedChange={(auto_disable_invalid_keys) => setPolicyDraft({ ...policyDraft, auto_disable_invalid_keys })}
                  />
                  <span>失效/已删上游 Key 自动临停</span>
                </label>
                <label className="flex cursor-pointer items-center gap-2">
                  <Switch
                    checked={policyDraft.auto_standby_promote_enabled}
                    onCheckedChange={(auto_standby_promote_enabled) => setPolicyDraft({ ...policyDraft, auto_standby_promote_enabled })}
                  />
                  <span>T1 单点风险自动从预备池补位</span>
                </label>
                <label className="flex cursor-pointer items-center gap-2">
                  <Switch
                    checked={policyDraft.official_outage_guard_enabled ?? true}
                    onCheckedChange={(official_outage_guard_enabled) => setPolicyDraft({ ...policyDraft, official_outage_guard_enabled })}
                  />
                  <span>官方状态异常防误杀保护</span>
                </label>
              </div>
            </CardContent>
          ) : null}
        </Card>
      ) : null}

      {/* 首屏第一主角：变动待办箱 */}
      <Card className="ops-surface rounded-[var(--ui-panel-radius)] border shadow-none">
        <CardHeader className="flex flex-col gap-2 px-4 py-3 sm:flex-row sm:items-center sm:justify-between">
          <div className="flex items-center gap-2">
            <CardTitle className="text-sm font-semibold">变动待办箱（一键采纳优化）</CardTitle>
            <Badge variant="outline" className="rounded-[var(--ui-radius)] font-mono text-[11px] tabular-nums">
              {filteredPending.length} / {pendingActions.length}
            </Badge>
          </div>
          {pendingActions.length > 0 ? (
            <Segmented
              value={pendingFilter}
              onValueChange={setPendingFilter}
              ariaLabel="待办紧急度筛选"
              options={[
                { value: "all", label: "全部" },
                { value: "p0", label: "仅 P0" },
                { value: "p1", label: "仅 P1" },
              ]}
            />
          ) : null}
        </CardHeader>
        <CardContent className="space-y-2 px-4 pb-4 pt-0">
          {filteredPending.length === 0 ? (
            <EmptyState
              compact
              title={pendingActions.length === 0 ? "当前无待处理变动建议" : "当前筛选级别下无待办"}
              description={
                pendingActions.length === 0
                  ? "所有分组毛利与容灾状态正常，或已被智能调控引擎完成止损。"
                  : "切换到「全部」查看其余建议项。"
              }
            />
          ) : (
            <div className="divide-y divide-border/60 rounded-[var(--ui-radius)] border border-border/70">
              {filteredPending.map((act) => (
                <div
                  key={act.id}
                  className={cn(
                    "flex flex-col gap-2 px-3 py-2.5 sm:flex-row sm:items-center sm:justify-between",
                    highlightGroupID && act.group_id === highlightGroupID && "bg-brand/5",
                  )}
                >
                  <div className="min-w-0 space-y-0.5">
                    <div className="flex flex-wrap items-center gap-1.5">
                      <span
                        className={cn(
                          "inline-flex rounded-[var(--ui-radius)] border px-1.5 py-0 text-[10px] font-semibold uppercase",
                          SEVERITY_BADGE[act.severity] ?? SEVERITY_BADGE.p2,
                        )}
                      >
                        {act.severity}
                      </span>
                      <span className="text-xs font-medium text-foreground">{act.title}</span>
                      <span className="text-[11px] text-muted-foreground">{relativeTime(act.updated_at)}</span>
                    </div>
                    <p className="text-xs leading-5 text-muted-foreground">{act.summary}</p>
                  </div>
                  <div className="flex shrink-0 items-center gap-1.5">
                    <Button
                      type="button"
                      size="sm"
                      className="h-7 gap-1 rounded-[var(--ui-radius)] px-2.5 text-xs"
                      disabled={busyActionID === act.id || overview?.write_disabled}
                      onClick={() => void handleAction(act, "apply")}
                    >
                      <Check className="size-3.5" />
                      一键采纳
                    </Button>
                    <Button
                      type="button"
                      size="sm"
                      variant="ghost"
                      className="h-7 rounded-[var(--ui-radius)] px-2 text-xs text-muted-foreground"
                      disabled={busyActionID === act.id}
                      onClick={() => void handleAction(act, "dismiss")}
                    >
                      <X className="size-3.5" />
                    </Button>
                  </div>
                </div>
              ))}
            </div>
          )}
        </CardContent>
      </Card>

      {/* 首屏第二主角：分组利润 & 多上游容灾体检矩阵 */}
      <Card className="ops-surface rounded-[var(--ui-panel-radius)] border shadow-none">
        <CardHeader className="flex flex-col gap-2 px-4 py-3 sm:flex-row sm:items-center sm:justify-between">
          <div className="flex items-center gap-2">
            <CardTitle className="text-sm font-semibold">分组利润 & 多上游容灾体检矩阵</CardTitle>
            <Badge variant="outline" className="rounded-[var(--ui-radius)] font-mono text-[11px] tabular-nums">
              {filteredMatrix.length} / {matrixRows.length} 组
            </Badge>
          </div>
          {matrixRows.length > 0 ? (
            <Segmented
              value={matrixFilter}
              onValueChange={setMatrixFilter}
              ariaLabel="体检矩阵筛选"
              options={[
                { value: "all", label: "全部分组" },
                { value: "issues", label: "仅看风险" },
                { value: "single", label: "单点上游" },
              ]}
            />
          ) : null}
        </CardHeader>
        <CardContent className="px-4 pb-4 pt-0">
          {filteredMatrix.length === 0 ? (
            <EmptyState
              compact
              title={matrixRows.length === 0 ? "暂无活跃盈利分组数据" : "当前筛选下无异常分组"}
              description={matrixRows.length === 0 ? (overview?.sub2api_error || "请检查 Sub2API 数据库连接。") : "所有分组均满足当前筛选健康标准。"}
            />
          ) : (
            <div className="overflow-x-auto rounded-[var(--ui-radius)] border border-border/70">
              <Table>
                <TableHeader>
                  <TableRow>
                    <TableHead>分组 / 平台</TableHead>
                    <TableHead className="text-right">售价 / 净售价</TableHead>
                    <TableHead className="text-right">成本区间 (最坏毛利)</TableHead>
                    <TableHead className="text-center">独立上游厂商</TableHead>
                    <TableHead>体检诊断与推荐备胎</TableHead>
                  </TableRow>
                </TableHeader>
                <TableBody>
                  {filteredMatrix.map((row) => {
                    const isHighlighted = Boolean(highlightGroupID && highlightGroupID === row.group_id)
                    return (
                    <TableRow
                      key={row.group_id}
                      ref={isHighlighted ? highlightedRowRef : undefined}
                      className={cn(isHighlighted && "bg-brand/8 ring-1 ring-inset ring-brand/40")}
                    >
                      <TableCell className="align-middle">
                        <div className="flex flex-wrap items-center gap-1.5 text-xs font-medium">
                          <span>{row.group_name}</span>
                          <Badge variant="outline" className="rounded-[var(--ui-radius)] px-1.5 py-0 text-[10px]">
                            #{row.group_id} · {row.platform}
                          </Badge>
                          {isHighlighted ? (
                            <Badge variant="outline" className="rounded-[var(--ui-radius)] border-brand/45 bg-brand/12 px-1.5 py-0 text-[10px] text-brand">
                              通知定位
                            </Badge>
                          ) : null}
                        </div>
                        <div className="mt-0.5 flex flex-wrap gap-1">
                          {(row.capability_tags ?? []).map((t) => (
                            <span key={t} className="text-[10px] text-muted-foreground">
                              #{t}
                            </span>
                          ))}
                        </div>
                      </TableCell>
                      <TableCell className="text-right align-middle text-xs tabular-nums">
                        <div className="font-semibold">{row.sell_rate.toFixed(4)}×</div>
                        <div className="text-[11px] text-muted-foreground">净 {row.net_sell_rate.toFixed(4)}×</div>
                      </TableCell>
                      <TableCell className="text-right align-middle text-xs tabular-nums">
                        <div>
                          {row.min_cost.toFixed(3)} ~ {row.max_cost.toFixed(3)}×
                        </div>
                        <div
                          className={cn(
                            "text-[11px] font-semibold",
                            row.worst_net_margin_pct < (policyDraft?.min_net_margin_pct ?? 5)
                              ? "text-danger"
                              : row.worst_net_margin_pct < 15
                                ? "text-warning"
                                : "text-success",
                          )}
                        >
                          最坏净毛利 {row.worst_net_margin_pct.toFixed(1)}%
                        </div>
                      </TableCell>
                      <TableCell className="text-center align-middle tabular-nums">
                        <span
                          className={cn(
                            "inline-flex rounded-[var(--ui-radius)] border px-2 py-0.5 text-xs font-semibold",
                            row.single_provider_risk
                              ? "border-danger/40 bg-danger/10 text-danger"
                              : "border-success/40 bg-success/10 text-success",
                          )}
                        >
                          {row.unique_providers} / {row.min_unique_providers} 家 ({row.active_accounts}号)
                        </span>
                      </TableCell>
                      <TableCell className="align-middle text-xs">
                        {row.issues.length === 0 ? (
                          <span className="text-success">多厂商且毛利健康</span>
                        ) : (
                          <div className="space-y-0.5">
                            {row.issues.map((issue) => (
                              <div key={issue} className="text-warning">
                                · {issue}
                              </div>
                            ))}
                            {row.standby_candidates?.length > 0 ? (
                              <div className="text-[11px] text-muted-foreground">
                                候选备胎：{row.standby_candidates[0].channel_name}·{row.standby_candidates[0].upstream_group}（折后{" "}
                                {row.standby_candidates[0].effective_ratio.toFixed(4)}×）
                              </div>
                            ) : null}
                          </div>
                        )}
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

      {/* Recent Auto Actions with 1-Click Rollback */}
      {(overview?.recent_auto_actions?.length ?? 0) > 0 ? (
        <Card className="ops-surface rounded-[var(--ui-panel-radius)] border shadow-none">
          <CardHeader className="px-4 py-3">
            <CardTitle className="text-sm font-semibold">最近自动止损 / 执行审计（支持一键回滚）</CardTitle>
          </CardHeader>
          <CardContent className="px-4 pb-4 pt-0">
            <div className="divide-y divide-border/60 rounded-[var(--ui-radius)] border border-border/70">
              {overview!.recent_auto_actions.map((act) => (
                <div key={act.id} className="flex flex-col gap-2 px-3 py-2 sm:flex-row sm:items-center sm:justify-between">
                  <div className="min-w-0 space-y-0.5">
                    <div className="flex flex-wrap items-center gap-1.5 text-xs">
                      <Badge variant="outline" className="rounded-[var(--ui-radius)] px-1.5 py-0 text-[10px]">
                        {act.status === "auto_applied" ? "自动执行" : act.status === "rolled_back" ? "已回滚" : "人工采纳"}
                      </Badge>
                      <span className="font-medium">{act.title}</span>
                      <span className="text-[11px] text-muted-foreground">{relativeTime(act.updated_at)}</span>
                    </div>
                    <p className="text-[11px] text-muted-foreground">{act.summary}</p>
                  </div>
                  {act.can_rollback ? (
                    <Button
                      type="button"
                      size="sm"
                      variant="outline"
                      className="h-7 shrink-0 gap-1 rounded-[var(--ui-radius)] px-2 text-xs"
                      disabled={busyActionID === act.id || overview?.write_disabled}
                      onClick={() => void handleAction(act, "rollback")}
                    >
                      <RotateCcw className="size-3" />
                      一键回滚
                    </Button>
                  ) : null}
                </div>
              ))}
            </div>
          </CardContent>
        </Card>
      ) : null}
    </div>
  )
}
