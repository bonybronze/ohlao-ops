"use client"

import { useEffect, useMemo, useRef, useState } from "react"
import { Link, Navigate, useSearchParams } from "react-router-dom"
import type { LucideIcon } from "lucide-react"
import {
  Activity,
  AlertTriangle,
  ArrowLeftRight,
  ArrowUpRight,
  Ban,
  Bot,
  ChevronDown,
  CheckCircle2,
  Clock3,
  Coins,
  Cpu,
  Database,
  Flame,
  Gauge,
  HardDrive,
  Image,
  Layers3,
  Network,
  RefreshCw,
  Server,
  ShieldAlert,
  Timer,
  Zap,
} from "lucide-react"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card"
import {
  Collapsible,
  CollapsibleContent,
  CollapsibleTrigger,
} from "@/components/ui/collapsible"
import {
  Dialog,
  DialogContent,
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
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table"
import type {
  OHLaoErrorLog,
  OHLaoHotAccount,
  OHLaoJobHeartbeat,
  OHLaoOpsStats,
  OHLaoRuntimeHotStateItem,
  OHLaoRuntimeHotStateSnapshot,
  OHLaoServerStatus,
} from "@/lib/api-types"
import { dateTime, relativeTime } from "@/lib/format"
import { useOHLaoRuntimeHotState, useOHLaoRuntimeSnapshot, useSystemCapabilities } from "@/lib/queries"
import { useTriggerRefresh } from "@/lib/refresh-context"
import { cn } from "@/lib/utils"
import { useOpsWorkspace } from "@/lib/ops-workspace-context"
import { InstanceDataNotice } from "@/components/monitor/instance-data-notice"
import { Sub2APIRequiredNotice } from "@/components/monitor/sub2api-required-notice"

const WINDOWS = [
  { key: "1m", label: "1分钟" },
  { key: "5m", label: "5分钟" },
  { key: "15m", label: "15分钟" },
  { key: "30m", label: "30分钟" },
  { key: "1h", label: "1小时" },
  { key: "6h", label: "6小时" },
] as const

const REFRESH_INTERVALS = [
  { key: "0", label: "手动", ms: 0 },
  { key: "10", label: "10秒", ms: 10_000 },
  { key: "30", label: "30秒", ms: 30_000 },
  { key: "60", label: "1分钟", ms: 60_000 },
  { key: "300", label: "5分钟", ms: 300_000 },
] as const

type RuntimeWindowKey = (typeof WINDOWS)[number]["key"]
type RefreshIntervalKey = (typeof REFRESH_INTERVALS)[number]["key"]
type GroupMode = "group" | "channel"

export function RuntimeWorkspace({ view = "overview" }: { view?: "overview" | "alerts" } = {}) {
  const [searchParams] = useSearchParams()
  const { isMainInstance, selectedInstanceID } = useOpsWorkspace()
  const capabilities = useSystemCapabilities()
  const schedulerView = searchParams.get("view") === "scheduler"
  const sub2Connected = capabilities.data ? capabilities.data.sub2api_connected : true
  const [windowKey, setWindowKey] = useState<RuntimeWindowKey>("5m")
  const [refreshIntervalKey, setRefreshIntervalKey] = useState<RefreshIntervalKey>("30")
  const [nowMs, setNowMs] = useState(() => Date.now())
  const [nextRefreshAt, setNextRefreshAt] = useState(() => Date.now() + 30_000)
  const runtimeEnabled = isMainInstance && !schedulerView && sub2Connected
  const snapshot = useOHLaoRuntimeSnapshot(windowKey, false, runtimeEnabled)
  const hotState = useOHLaoRuntimeHotState(windowKey, false, runtimeEnabled)
  const refresh = useTriggerRefresh()
  const data = snapshot.data
  const pool = data?.account_pool
  const traffic = data?.traffic
  const ops = data?.ops
  const server = data?.server
  const windowLabel = data?.window?.label ?? WINDOWS.find((item) => item.key === windowKey)?.label ?? "5分钟"
  const [errorDetail, setErrorDetail] = useState<OHLaoErrorLog | null>(null)
  const [groupMode, setGroupMode] = useState<GroupMode>("group")
  const [manualRefreshing, setManualRefreshing] = useState(false)
  const refreshFeedbackTimer = useRef<number | null>(null)
  const [collapsed, setCollapsed] = useState<Record<string, boolean>>({
    heartbeats: true,
    hotAccounts: true,
  })
  const refreshInterval = REFRESH_INTERVALS.find((item) => item.key === refreshIntervalKey) ?? REFRESH_INTERVALS[2]
  const lastRefreshTime = data?.generated_at ?? null
  const countdownSeconds = refreshInterval.ms > 0 ? Math.max(0, Math.ceil((nextRefreshAt - nowMs) / 1000)) : null

  function triggerRuntimeRefresh() {
    if (schedulerView) return
    showManualRefreshFeedback()
    refresh()
    snapshot.refetch()
    hotState.refetch()
    if (refreshInterval.ms > 0) {
      setNextRefreshAt(Date.now() + refreshInterval.ms)
    }
  }

  function showManualRefreshFeedback() {
    setManualRefreshing(true)
    if (refreshFeedbackTimer.current) window.clearTimeout(refreshFeedbackTimer.current)
    refreshFeedbackTimer.current = window.setTimeout(() => {
      setManualRefreshing(false)
      refreshFeedbackTimer.current = null
    }, 1200)
  }

  useEffect(() => {
    if (!isMainInstance || schedulerView) return
    const id = window.setInterval(() => setNowMs(Date.now()), 1000)
    return () => window.clearInterval(id)
  }, [isMainInstance, schedulerView])

  useEffect(() => {
    return () => {
      if (refreshFeedbackTimer.current) window.clearTimeout(refreshFeedbackTimer.current)
    }
  }, [])

  useEffect(() => {
    if (!isMainInstance || schedulerView) return
    if (refreshInterval.ms <= 0) return
    setNextRefreshAt(Date.now() + refreshInterval.ms)
  }, [isMainInstance, refreshInterval.ms, schedulerView])

  useEffect(() => {
    if (!isMainInstance || refreshInterval.ms <= 0 || schedulerView) return
    const id = window.setInterval(() => {
      if (typeof document !== "undefined" && document.hidden) return
      refresh()
      snapshot.refetch()
      hotState.refetch()
      setNextRefreshAt(Date.now() + refreshInterval.ms)
    }, refreshInterval.ms)
    return () => window.clearInterval(id)
  }, [isMainInstance, refresh, refreshInterval.ms, schedulerView])

  if (schedulerView) {
    return <Navigate to="/scheduler" replace />
  }

  if (!isMainInstance) {
    return (
      <div className="space-y-3">
        <InstanceDataNotice
          title="当前副站尚未接入实时监控数据源"
          detail={`当前选择的实例（${selectedInstanceID}）不会读取或展示主站数据。接入该副站的运行采集器后，这里会显示它自己的监控状态。`}
        />
      </div>
    )
  }

  if (capabilities.data && !capabilities.data.sub2api_connected) {
    return (
      <div className="space-y-3">
        <Sub2APIRequiredNotice feature="实时监控与运行热态" />
      </div>
    )
  }

  function setPanelCollapsed(key: string, next: boolean) {
    setCollapsed((current) => ({ ...current, [key]: next }))
  }

  return (
    <div className="space-y-3">
      <div className="ops-surface flex flex-col gap-2 rounded-lg border px-2.5 py-1.5 lg:flex-row lg:items-center lg:justify-between">
        <StatusStrip server={server} />
        <div className="flex flex-wrap items-center gap-1.5 lg:justify-end">
          <WindowSelector value={windowKey} onChange={setWindowKey} />
          <RefreshControls
            intervalKey={refreshIntervalKey}
            onIntervalChange={(value) => setRefreshIntervalKey(value)}
            countdownSeconds={countdownSeconds}
            lastRefreshTime={lastRefreshTime}
            loading={manualRefreshing || snapshot.loading || hotState.loading}
            onRefresh={triggerRuntimeRefresh}
          />
          <SourceBadge connected={data?.source.connected} error={data?.source.error} />
        </div>
      </div>

          <div className="grid grid-cols-1 gap-3 md:grid-cols-2 xl:grid-cols-4">
            <MetricCard
              icon={Activity}
              label={`近 ${windowLabel} 请求`}
              value={compact(traffic?.requests)}
              hint={`流式 ${compact(traffic?.stream)} · 非流 ${compact(traffic?.non_stream)}`}
            />
            <MetricCard
              icon={AlertTriangle}
              label={`近 ${windowLabel} 错误率`}
              value={percent(traffic?.error_rate)}
              hint={`错误 ${compact(traffic?.errors)} · 429 ${compact(ops?.upstream_429_count)}`}
              tone={(traffic?.errors ?? 0) > 0 ? "danger" : "success"}
            />
            <MetricCard
              icon={Timer}
              label="首 token"
              value={ms(traffic?.ttft_p50_ms)}
              hint={`P90 ${ms(traffic?.ttft_p90_ms)} · 样本 ${compact(ops?.samples)}`}
            />
            <MetricCard
              icon={Database}
              label="开启账号"
              value={compact(pool?.schedulable)}
              hint={`关闭 ${compact(pool?.unschedulable)} · 冷却 ${compact(pool?.cooling)}`}
              tone={(pool?.cooling ?? 0) > 0 ? "warning" : "success"}
            />
          </div>

          <div className="grid grid-cols-1 gap-3 xl:grid-cols-2">
            <OpsPanel
              ops={ops}
              windowLabel={windowLabel}
              collapsed={Boolean(collapsed.ops)}
              onCollapsedChange={(next) => setPanelCollapsed("ops", next)}
            />
            <RuntimeCompactPanel
              server={server}
              traffic={traffic}
              ops={ops}
              windowLabel={windowLabel}
              heartbeats={data?.heartbeats ?? []}
              heartbeatsCollapsed={collapsed.heartbeats !== false}
              onHeartbeatsCollapsedChange={(next) => setPanelCollapsed("heartbeats", next)}
              collapsed={Boolean(collapsed.resource)}
              onCollapsedChange={(next) => setPanelCollapsed("resource", next)}
            />
          </div>

          {view === "overview" ? (
            <>
              <GroupTable
                groups={data?.groups ?? []}
                windowLabel={windowLabel}
                loading={snapshot.loading}
                collapsed={Boolean(collapsed.groups)}
                onCollapsedChange={(next) => setPanelCollapsed("groups", next)}
              />

              <div className="ops-surface flex flex-col gap-2 rounded-lg border px-3.5 py-2.5 sm:flex-row sm:items-center sm:justify-between">
                <div className="flex items-center gap-2.5 text-xs">
                  <AlertTriangle className={cn("size-4 shrink-0", (data?.errors?.length ?? 0) > 0 || (hotState.data?.by_account?.length ?? 0) > 0 ? "text-warning" : "text-muted-foreground")} />
                  <div>
                    <p className="font-medium text-foreground">异常与热态账号已独立拆页</p>
                    <p className="text-[11px] text-muted-foreground">
                      热态账号 {hotState.data?.by_account?.length ?? 0} 个 · 热点账号 {data?.hot_accounts?.length ?? 0} 个 · 最新错误 {data?.errors?.length ?? 0} 条
                    </p>
                  </div>
                </div>
                <Button asChild variant="outline" size="sm" className="h-8 gap-1.5 text-xs">
                  <Link to="/runtime/alerts">
                    前往异常与热态
                    <ArrowUpRight className="size-3.5" />
                  </Link>
                </Button>
              </div>
            </>
          ) : (
            <>
              <RuntimeHotStatePanel
                snapshot={hotState.data}
                loading={hotState.loading}
                windowLabel={windowLabel}
                collapsed={Boolean(collapsed.hotState)}
                onCollapsedChange={(next) => setPanelCollapsed("hotState", next)}
              />

              <HotAccountPanel
                items={data?.hot_accounts ?? []}
                mode={groupMode}
                onModeChange={setGroupMode}
                collapsed={false}
                onCollapsedChange={(next) => setPanelCollapsed("hotAccounts", next)}
              />

              <ErrorTable
                title={`近 ${windowLabel} 最新错误`}
                items={data?.errors ?? []}
                onOpen={setErrorDetail}
                collapsed={Boolean(collapsed.errors)}
                onCollapsedChange={(next) => setPanelCollapsed("errors", next)}
              />
            </>
          )}

          <ErrorDetailDialog error={errorDetail} onOpenChange={(open) => !open && setErrorDetail(null)} />
    </div>
  )
}

export default function RuntimePage() {
  return <RuntimeWorkspace view="overview" />
}

function DetachedInstanceNotice({ instanceID }: { instanceID: string }) {
  return (
    <Card className="border-dashed bg-muted/20">
      <CardHeader>
        <CardTitle className="flex items-center gap-2 text-base">
          <Server className="size-4 text-muted-foreground" />
          该实例还没有接入实时监控数据源
        </CardTitle>
      </CardHeader>
      <CardContent className="space-y-3 text-sm text-muted-foreground">
        <p>
          当前选择的是 <span className="font-mono text-foreground">{instanceID}</span>，但实时监控接口目前只连接主站
          Sub2API 数据库。为了避免误判，这里不会继续展示主站指标。
        </p>
        <div className="grid gap-2 rounded-lg border border-border bg-background p-3 text-xs sm:grid-cols-3">
          <div>
            <p className="font-semibold text-foreground">1. 副站采集端</p>
            <p className="mt-1">在副站部署轻量 collector 或开放受控监控 API。</p>
          </div>
          <div>
            <p className="font-semibold text-foreground">2. 中心数据源</p>
            <p className="mt-1">在 OHLao Ops 中为实例配置监控地址和密钥。</p>
          </div>
          <div>
            <p className="font-semibold text-foreground">3. 页面按实例切换</p>
            <p className="mt-1">实时监控、智能调度、状态监控分别读取选中实例。</p>
          </div>
        </div>
      </CardContent>
    </Card>
  )
}

function WindowSelector({
  value,
  onChange,
}: {
  value: RuntimeWindowKey
  onChange: (value: RuntimeWindowKey) => void
}) {
  return (
    <div className="flex flex-wrap items-center gap-0.5 rounded-md border border-border bg-background/80 p-0.5">
      {WINDOWS.map((item) => (
        <Button
          key={item.key}
          type="button"
          size="sm"
          variant={value === item.key ? "default" : "ghost"}
          className="h-7 px-1.5 text-[11px]"
          onClick={() => onChange(item.key)}
        >
          {item.label}
        </Button>
      ))}
    </div>
  )
}

function RefreshControls({
  intervalKey,
  onIntervalChange,
  countdownSeconds,
  lastRefreshTime,
  loading,
  onRefresh,
}: {
  intervalKey: RefreshIntervalKey
  onIntervalChange: (value: RefreshIntervalKey) => void
  countdownSeconds: number | null
  lastRefreshTime?: string | null
  loading: boolean
  onRefresh: () => void
}) {
  return (
    <div className="flex flex-wrap items-center gap-1.5 rounded-md border border-border bg-background/80 p-0.5">
      <Button
        type="button"
        variant="ghost"
        size="sm"
        className="h-7 gap-1 px-2 text-xs"
        onClick={onRefresh}
        aria-busy={loading}
      >
        <RefreshCw className={cn("size-3.5", loading && "animate-spin")} />
        {loading ? "刷新中" : "刷新"}
      </Button>
      <div className="flex items-center gap-1 rounded bg-muted/40 px-1.5 py-0.5">
        <Clock3 className="size-3 text-muted-foreground" />
        <Select value={intervalKey} onValueChange={(value) => onIntervalChange(value as RefreshIntervalKey)}>
          <SelectTrigger size="sm" className="h-6 w-[68px] border-0 bg-transparent px-1 text-xs shadow-none">
            <SelectValue />
          </SelectTrigger>
          <SelectContent align="end">
            {REFRESH_INTERVALS.map((item) => (
              <SelectItem key={item.key} value={item.key}>
                {item.label}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
      </div>
      <div className="flex items-center gap-1.5 px-1.5 text-[11px] tabular-nums text-muted-foreground">
        <span>{timeOnly(lastRefreshTime)}</span>
        <span className="hidden h-3 w-px bg-border sm:inline-block" />
        <span>{countdownSeconds == null ? "自动关" : `${countdownSeconds}s`}</span>
      </div>
    </div>
  )
}

function StatusStrip({
  server,
}: {
  server?: OHLaoServerStatus
}) {
  return (
    <div className="flex flex-wrap items-center gap-1.5 text-xs">
      <Pill
        icon={server?.healthy ? CheckCircle2 : AlertTriangle}
        tone={server?.healthy ? "success" : "warning"}
        label={server?.stale ? "采集延迟" : "服务器在线"}
      />
      <Pill icon={Cpu} label={`CPU ${decimal(server?.cpu_usage_percent, 1)}%`} />
      <Pill icon={HardDrive} label={`内存 ${decimal(server?.memory_usage_percent, 1)}%`} />
      <Pill
        icon={Database}
        tone={server?.db_ok ? "success" : "danger"}
        label={`DB ${server?.db_ok ? "正常" : "异常"}`}
      />
      <Pill
        icon={Network}
        tone={server?.redis_ok ? "success" : "danger"}
        label={`Redis ${server?.redis_ok ? "正常" : "异常"}`}
      />
    </div>
  )
}

function SourceBadge({ connected, error }: { connected?: boolean; error?: string }) {
  if (connected) {
    return (
      <Badge
        className="shrink-0 border-success/30 bg-success/10 text-success"
        variant="outline"
        title="Sub2API 数据源正常"
      >
        数据源正常
      </Badge>
    )
  }
  return (
    <Badge className="max-w-full shrink-0 border-danger/30 bg-danger/10 text-danger" variant="outline" title={error}>
      数据源未连接
    </Badge>
  )
}

function MetricCard({
  icon: Icon,
  label,
  value,
  hint,
  tone = "brand",
}: {
  icon: LucideIcon
  label: string
  value: string
  hint: string
  tone?: "brand" | "success" | "warning" | "danger"
}) {
  const toneClass = {
    brand: "bg-brand/10 text-brand",
    success: "bg-success/10 text-success",
    warning: "bg-warning/10 text-warning",
    danger: "bg-danger/10 text-danger",
  }[tone]
  return (
    <Card className="ops-surface border shadow-none">
      <CardContent className="flex items-start justify-between gap-2.5 p-3">
        <div className="min-w-0">
          <p className="text-xs text-muted-foreground">{label}</p>
          <p className="mt-0.5 text-xl font-bold tracking-tight">{value}</p>
          <p className="mt-1 truncate text-xs text-muted-foreground">{hint}</p>
        </div>
        <span className={cn("flex size-8 shrink-0 items-center justify-center rounded-md", toneClass)}>
          <Icon className="size-4" />
        </span>
      </CardContent>
    </Card>
	)
}

function PanelTitle({
	icon: Icon,
	title,
	badge,
}: {
	icon?: LucideIcon
	title: string
	badge?: string
}) {
	return (
		<CardTitle className="flex min-w-0 items-center gap-2 text-base font-semibold">
			{Icon ? <Icon className="size-4 shrink-0 text-brand" /> : null}
			<span className="truncate">{title}</span>
			{badge ? (
				<Badge variant="outline" className="shrink-0 border-border text-muted-foreground">
					{badge}
				</Badge>
			) : null}
		</CardTitle>
	)
}

function CollapseButton({
	collapsed,
	onClick,
}: {
	collapsed: boolean
	onClick: () => void
}) {
	return (
		<Button
			type="button"
			size="sm"
			variant="ghost"
			className="h-8 shrink-0 gap-1.5 px-2 text-xs text-muted-foreground"
			onClick={onClick}
		>
			<ChevronDown className={cn("size-4 transition-transform", collapsed && "-rotate-90")} />
			{collapsed ? "展开" : "收起"}
		</Button>
	)
}

function OpsPanel({
  ops,
  windowLabel,
  collapsed,
  onCollapsedChange,
}: {
  ops?: OHLaoOpsStats
  windowLabel: string
  collapsed: boolean
  onCollapsedChange: (next: boolean) => void
}) {
  const successCount = Math.max(0, ops?.success_count ?? 0)
  const errorCount = Math.max(0, ops?.error_count_total ?? 0)
  const totalRequests = successCount + errorCount
  const successRatePct = totalRequests > 0 ? Math.max(0, Math.min(100, (successCount / totalRequests) * 100)) : 100
  const errPct = totalRequests > 0 ? Math.max(0, 100 - successRatePct) : 0

  const count429 = Math.max(0, ops?.upstream_429_count ?? 0)
  const count529 = Math.max(0, ops?.upstream_529_count ?? 0)
  const countBizLimit = Math.max(0, ops?.business_limited_count ?? 0)
  const signalDenominator = Math.max(1, errorCount, count429 + count529 + countBizLimit)

  const durationP50 = Math.max(0, ops?.duration_p50_ms ?? 0)
  const durationP90 = Math.max(durationP50, ops?.duration_p90_ms ?? 0)
  const ttftP50 = Math.max(0, ops?.ttft_p50_ms ?? 0)
  const ttftP90 = Math.max(ttftP50, ops?.ttft_p90_ms ?? 0)
  const latencyScaleMax = Math.max(durationP90, ttftP90, 1000)

  return (
    <Card className="h-full border border-border bg-background/90 shadow-none">
      <CardHeader className="flex flex-row items-center justify-between gap-3 pb-2">
        <PanelTitle icon={Gauge} title="Sub2API 运维监控数据" />
        <CollapseButton collapsed={collapsed} onClick={() => onCollapsedChange(!collapsed)} />
      </CardHeader>
      {!collapsed ? (
        <CardContent className="space-y-3">
          <div className="grid grid-cols-1 gap-2 lg:grid-cols-12">
            <div className="rounded-lg border border-border bg-muted/20 px-3 py-2.5 lg:col-span-6">
              <div className="flex items-center justify-between gap-2">
                <span className="inline-flex items-center gap-1.5 text-[11px] text-muted-foreground">
                  {errorCount > 0 ? (
                    <AlertTriangle className="size-3.5 text-warning" />
                  ) : (
                    <CheckCircle2 className="size-3.5 text-success" />
                  )}
                  近 {windowLabel} 健康占比
                </span>
                <Badge
                  variant="outline"
                  className={cn(
                    "px-1.5 py-0 font-mono text-[10px]",
                    successRatePct >= 95
                      ? "border-success/35 bg-success/10 text-success"
                      : successRatePct >= 80
                        ? "border-warning/35 bg-warning/10 text-warning"
                        : "border-danger/35 bg-danger/10 text-danger",
                  )}
                >
                  {totalRequests > 0 ? `${successRatePct.toFixed(1)}%` : "待流量"}
                </Badge>
              </div>
              <div className="mt-2 flex items-baseline justify-between gap-2 text-xs">
                <span className="inline-flex items-center gap-1 font-mono font-semibold text-foreground">
                  <CheckCircle2 className="size-3 text-success" />
                  成功 {compact(successCount)}
                </span>
                <span className={cn("inline-flex items-center gap-1 font-mono font-semibold", errorCount > 0 ? "text-danger" : "text-muted-foreground")}>
                  <AlertTriangle className="size-3" />
                  错误 {compact(errorCount)}
                </span>
              </div>
              <div className="mt-2 flex h-2 w-full overflow-hidden rounded-full bg-muted/60">
                <div
                  className="h-full bg-emerald-500/85 transition-all"
                  style={{ width: `${totalRequests > 0 ? successRatePct : 0}%` }}
                />
                {errPct > 0 ? (
                  <div
                    className="h-full bg-rose-500/85 transition-all"
                    style={{ width: `${errPct}%` }}
                  />
                ) : null}
              </div>
            </div>

            <div className="grid grid-cols-2 gap-2 lg:col-span-6">
              <MiniStat icon={Gauge} label="平均 QPS" value={decimal(ops?.avg_qps, 2)} hint="每秒请求" />
              <MiniStat icon={Zap} label="平均 TPS" value={compact(ops?.avg_tps)} hint="每秒 Token" tone="brand" />
            </div>
          </div>

          <div className="grid grid-cols-1 gap-2 md:grid-cols-3">
            <SignalBox
              icon={Flame}
              label="上游 429"
              value={compact(count429)}
              ratioPct={count429 > 0 ? Math.max(8, Math.round((count429 / signalDenominator) * 100)) : 0}
              tone={count429 > 0 ? "warning" : "success"}
            />
            <SignalBox
              icon={ShieldAlert}
              label="上游 529"
              value={compact(count529)}
              ratioPct={count529 > 0 ? Math.max(8, Math.round((count529 / signalDenominator) * 100)) : 0}
              tone={count529 > 0 ? "warning" : "success"}
            />
            <SignalBox
              icon={Ban}
              label="业务限流"
              value={compact(countBizLimit)}
              ratioPct={countBizLimit > 0 ? Math.max(8, Math.round((countBizLimit / signalDenominator) * 100)) : 0}
              tone={countBizLimit > 0 ? "warning" : "success"}
            />
          </div>

          <div className="grid grid-cols-1 gap-2 sm:grid-cols-2">
            <SplitRow icon={Coins} label="窗口 Token" value={compact(ops?.token_consumed)} />
            <SplitRow icon={ArrowLeftRight} label="账号切换" value={compact(ops?.account_switch_count)} />
          </div>

          <div className="space-y-2 rounded-lg border border-border/80 bg-muted/15 px-3 py-2.5">
            <LatencySplitBar
              icon={Clock3}
              label="端到端耗时 P50 / P90"
              p50Ms={durationP50}
              p90Ms={durationP90}
              scaleMaxMs={latencyScaleMax}
            />
            <LatencySplitBar
              icon={Timer}
              label="首字 TTFT P50 / P90"
              p50Ms={ttftP50}
              p90Ms={ttftP90}
              scaleMaxMs={latencyScaleMax}
              accentClass="bg-sky-500"
              tailClass="bg-sky-500/35"
            />
          </div>
        </CardContent>
      ) : null}
    </Card>
  )
}

function RuntimeHotStatePanel({
  snapshot,
  loading,
  windowLabel,
  collapsed,
  onCollapsedChange,
}: {
  snapshot: OHLaoRuntimeHotStateSnapshot | null
  loading: boolean
  windowLabel: string
  collapsed: boolean
  onCollapsedChange: (next: boolean) => void
}) {
  const summary = snapshot?.summary
  const redis = snapshot?.redis
  let redisLabel = "未启用"
  let redisTone: "default" | "success" | "warning" | "danger" = "default"
  if (redis?.error) {
    redisLabel = "异常"
    redisTone = "danger"
  } else if (redis?.stale) {
    redisLabel = "快照过期"
    redisTone = "warning"
  } else if (redis?.hit) {
    redisLabel = "Redis命中"
    redisTone = "success"
  } else if (redis?.wrote) {
    redisLabel = "已回填"
    redisTone = "success"
  } else if (redis?.enabled) {
    redisLabel = "等待快照"
    redisTone = "warning"
  }

  return (
    <Card className="border border-border bg-background/90 shadow-none">
      <CardHeader className="flex flex-row items-center justify-between gap-3 pb-2">
        <PanelTitle icon={Database} title="Redis 热态快照" badge={`近 ${windowLabel}`} />
        <div className="flex shrink-0 items-center gap-2">
          <Badge variant="outline" className={cn("border-border", toneText(redisTone))}>
            {redisLabel}
          </Badge>
          <CollapseButton collapsed={collapsed} onClick={() => onCollapsedChange(!collapsed)} />
        </div>
      </CardHeader>
      {!collapsed ? (
        <CardContent className="space-y-2">
          <div className="grid grid-cols-2 gap-2 md:grid-cols-4">
            <MiniStat label="请求" value={compact(summary?.requests)} />
            <MiniStat label="TTFT P50/P95" value={`${ms(summary?.ttft_p50_ms)} / ${ms(summary?.ttft_p95_ms)}`} />
            <MiniStat label="TPS P50/P90" value={`${tps(summary?.tps_p50)} / ${tps(summary?.tps_p90)}`} />
            <MiniStat label="错误率" value={percent(summary?.error_rate)} tone={(summary?.errors ?? 0) > 0 ? "danger" : "success"} />
          </div>
          <div className="grid grid-cols-2 gap-2 text-xs lg:grid-cols-4">
            <SplitRow label="Redis key" value={redis?.key ?? "-"} />
            <SplitRow label="TTL" value={redis?.ttl_seconds ? `${redis.ttl_seconds}s` : "-"} />
            <SplitRow label="快照年龄" value={redis?.age_seconds != null ? `${redis.age_seconds}s` : "-"} />
            <SplitRow label="生成时间" value={timeOnly(snapshot?.generated_at)} />
          </div>
          {redis?.error ? (
            <div className="rounded-lg border border-danger/30 bg-danger/10 px-3 py-2 text-xs text-danger">
              {redis.error}
            </div>
          ) : null}
          <div className="grid grid-cols-1 gap-2 xl:grid-cols-3">
            <RuntimeHotStateTable title="账号" items={snapshot?.by_account ?? []} loading={loading} />
            <RuntimeHotStateTable title="模型" items={snapshot?.by_model ?? []} loading={loading} />
            <RuntimeHotStateTable title="渠道" items={snapshot?.by_channel ?? []} loading={loading} />
          </div>
        </CardContent>
      ) : null}
    </Card>
  )
}

function RuntimeHotStateTable({
  title,
  items,
  loading,
}: {
  title: string
  items: OHLaoRuntimeHotStateItem[]
  loading: boolean
}) {
  const visibleItems = items.slice(0, 6)
  return (
    <div className="min-w-0 rounded-lg border border-border bg-muted/15">
      <div className="flex items-center justify-between gap-2 border-b border-border px-3 py-1.5">
        <p className="text-sm font-medium text-foreground">{title}</p>
        <Badge variant="outline" className="border-border text-muted-foreground">
          {items.length}
        </Badge>
      </div>
      <div className="max-h-48 overflow-y-auto">
        <Table className="min-w-[420px]">
          <TableHeader>
            <TableRow>
              <TableHead className="pl-3">对象</TableHead>
              <TableHead>请求/错</TableHead>
              <TableHead>TTFT</TableHead>
              <TableHead className="pr-3">TPS</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {visibleItems.map((item) => (
              <TableRow key={`${title}-${item.key}-${item.account_id ?? item.channel_id ?? item.model ?? ""}`}>
                <TableCell className="max-w-[180px] truncate pl-3 font-medium" title={item.key}>
                  {item.key}
                </TableCell>
                <TableCell>
                  <span className={cn(item.errors > 0 ? "text-danger" : "text-muted-foreground")}>
                    {compact(item.requests)} / {compact(item.errors)}
                  </span>
                </TableCell>
                <TableCell>{ms(item.ttft_p50_ms)}</TableCell>
                <TableCell className="pr-3">{tps(item.tps_p50 ?? item.avg_tps)}</TableCell>
              </TableRow>
            ))}
            {items.length > visibleItems.length ? (
              <TableRow>
                <TableCell colSpan={4} className="px-3 py-2 text-center text-xs text-muted-foreground">
                  还有 {items.length - visibleItems.length} 条，展开窗口可查看详情
                </TableCell>
              </TableRow>
            ) : null}
            {!loading && items.length === 0 ? (
              <TableRow>
                <TableCell colSpan={4} className="px-3 py-6 text-center text-sm text-muted-foreground">
                  暂无数据
                </TableCell>
              </TableRow>
            ) : null}
          </TableBody>
        </Table>
      </div>
    </div>
  )
}

function RuntimeCompactPanel({
  server,
  traffic,
  ops,
  windowLabel,
  heartbeats,
  heartbeatsCollapsed,
  onHeartbeatsCollapsedChange,
  collapsed,
  onCollapsedChange,
}: {
  server?: OHLaoServerStatus
  traffic?: NonNullable<ReturnType<typeof useOHLaoRuntimeSnapshot>["data"]>["traffic"]
  ops?: OHLaoOpsStats
  windowLabel: string
  heartbeats: OHLaoJobHeartbeat[]
  heartbeatsCollapsed: boolean
  onHeartbeatsCollapsedChange: (next: boolean) => void
  collapsed: boolean
  onCollapsedChange: (next: boolean) => void
}) {
  const cpuPct = Math.max(0, Math.min(100, server?.cpu_usage_percent ?? 0))
  const memPct = Math.max(0, Math.min(100, server?.memory_usage_percent ?? 0))
  const redisIdle = Math.max(0, server?.redis_conn_idle ?? 0)
  const redisTotal = Math.max(0, server?.redis_conn_total ?? 0)
  const redisPct = redisTotal > 0 ? Math.max(0, Math.min(100, (redisIdle / redisTotal) * 100)) : 0

  const streamCount = Math.max(0, traffic?.stream ?? 0)
  const nonStreamCount = Math.max(0, traffic?.non_stream ?? 0)
  const imageCount = Math.max(0, traffic?.image_requests ?? 0)
  const mixTotal = streamCount + nonStreamCount + imageCount

  const cacheCreate = Math.max(0, traffic?.cache_create_tokens ?? 0)
  const cacheRead = Math.max(0, traffic?.cache_read_tokens ?? 0)
  const cacheTotal = cacheCreate + cacheRead
  const cacheReadRatio = cacheTotal > 0 ? Math.round((cacheRead / cacheTotal) * 1000) / 10 : 0

  return (
    <Card className="h-full border border-border bg-background/90 shadow-none">
      <CardHeader className="flex flex-row items-center justify-between gap-3 pb-2">
        <PanelTitle icon={Server} title="运行资源" badge={`近 ${windowLabel}`} />
        <CollapseButton collapsed={collapsed} onClick={() => onCollapsedChange(!collapsed)} />
      </CardHeader>
      {!collapsed ? (
        <CardContent className="space-y-3">
          <div className="grid grid-cols-2 gap-2">
            <ResourceRingGaugeCard
              icon={Cpu}
              label="CPU"
              valueText={`${decimal(server?.cpu_usage_percent, 1)}%`}
              percent={cpuPct}
              tone={cpuPct >= 80 ? "danger" : cpuPct >= 60 ? "warning" : "success"}
            />
            <ResourceRingGaugeCard
              icon={HardDrive}
              label="内存"
              valueText={`${decimal(server?.memory_usage_percent, 1)}%`}
              percent={memPct}
              tone={memPct >= 85 ? "danger" : memPct >= 65 ? "warning" : "brand"}
            />
            <MiniStat
              icon={Activity}
              label="Go 协程"
              value={compact(server?.goroutine_count)}
              hint="实时活跃协程"
              tone="brand"
            />
            <ResourceRingGaugeCard
              icon={Network}
              label="Redis 连接池"
              valueText={`${compact(redisIdle)} / ${compact(redisTotal)}`}
              percent={redisPct}
              tone={server?.redis_ok ? "success" : "danger"}
            />
          </div>

          <div className="rounded-lg border border-border/80 bg-muted/15 px-3 py-2.5">
            <div className="flex flex-wrap items-center justify-between gap-2 text-xs">
              <span className="inline-flex items-center gap-1.5 font-medium text-foreground">
                <Layers3 className="size-3.5 text-brand" />
                请求类型构成
              </span>
              <Badge variant="outline" className="gap-1 border-border bg-background/70 px-1.5 py-0 font-mono text-[10px] text-foreground">
                <Gauge className="size-3 text-brand" />
                最大 QPS {decimal(ops?.max_qps, 2)}
              </Badge>
            </div>
            <div className="mt-2 flex h-2 w-full overflow-hidden rounded-full bg-muted/60">
              {mixTotal > 0 ? (
                <>
                  <div className="h-full bg-brand/85 transition-all" style={{ width: `${(streamCount / mixTotal) * 100}%` }} />
                  <div className="h-full bg-amber-500/85 transition-all" style={{ width: `${(nonStreamCount / mixTotal) * 100}%` }} />
                  <div className="h-full bg-emerald-500/85 transition-all" style={{ width: `${(imageCount / mixTotal) * 100}%` }} />
                </>
              ) : null}
            </div>
            <div className="mt-2 grid grid-cols-3 gap-2 text-[11px]">
              <span className="inline-flex items-center gap-1.5 text-muted-foreground">
                <Zap className="size-3 text-brand" />
                流式 <strong className="font-mono text-foreground">{compact(streamCount)}</strong>
              </span>
              <span className="inline-flex items-center gap-1.5 text-muted-foreground">
                <Layers3 className="size-3 text-warning" />
                非流 <strong className="font-mono text-foreground">{compact(nonStreamCount)}</strong>
              </span>
              <span className="inline-flex items-center gap-1.5 text-muted-foreground">
                <Image className="size-3 text-success" />
                生图 <strong className="font-mono text-foreground">{compact(imageCount)}</strong>
              </span>
            </div>
          </div>

          <div className="rounded-lg border border-border/80 bg-muted/15 px-3 py-2.5">
            <div className="flex items-center justify-between gap-2 text-xs">
              <span className="inline-flex items-center gap-1.5 font-medium text-foreground">
                <Database className="size-3.5 text-success" />
                缓存命中效率
              </span>
              <Badge variant="outline" className="border-success/35 bg-success/10 px-1.5 py-0 font-mono text-[10px] text-success">
                读取占比 {cacheTotal > 0 ? `${cacheReadRatio}%` : "0%"}
              </Badge>
            </div>
            <div className="mt-2 flex h-2 w-full overflow-hidden rounded-full bg-muted/60">
              <div
                className="h-full bg-emerald-500/85 transition-all"
                style={{ width: `${cacheTotal > 0 ? cacheReadRatio : 0}%` }}
              />
              {cacheCreate > 0 && cacheTotal > 0 ? (
                <div
                  className="h-full bg-amber-500/75 transition-all"
                  style={{ width: `${Math.max(0, 100 - cacheReadRatio)}%` }}
                />
              ) : null}
            </div>
            <div className="mt-2 flex flex-wrap items-center justify-between gap-2 text-[11px] text-muted-foreground">
              <span>读取 <strong className="font-mono text-foreground">{compact(cacheRead)}</strong></span>
              <span>创建 <strong className="font-mono text-foreground">{compact(cacheCreate)}</strong></span>
            </div>
          </div>

          <HeartbeatList
            items={heartbeats}
            collapsed={heartbeatsCollapsed}
            onCollapsedChange={onHeartbeatsCollapsedChange}
          />
        </CardContent>
      ) : null}
    </Card>
  )
}

function HeartbeatList({
  items,
  collapsed,
  onCollapsedChange,
}: {
  items: OHLaoJobHeartbeat[]
  collapsed: boolean
  onCollapsedChange: (next: boolean) => void
}) {
  return (
    <Collapsible open={!collapsed} onOpenChange={(open) => onCollapsedChange(!open)}>
      <div className="space-y-2">
        <CollapsibleTrigger asChild>
          <button className="flex w-full items-center justify-between gap-3 rounded-lg px-1 py-1 text-left text-sm font-medium hover:bg-muted/35">
            <span className="flex min-w-0 items-center gap-2">
              <Bot className="size-4 text-brand" />
              任务心跳
              <Badge variant="outline" className="border-border text-muted-foreground">
                {items.length}
              </Badge>
            </span>
            <ChevronDown className={cn("size-4 text-muted-foreground transition-transform", collapsed && "-rotate-90")} />
          </button>
        </CollapsibleTrigger>
        <CollapsibleContent>
          <div className="max-h-48 space-y-2 overflow-y-auto pr-1">
            {items.map((item) => {
              const failed = Boolean(item.last_error_at && (!item.last_success_at || new Date(item.last_error_at) > new Date(item.last_success_at)))
              return (
                <div key={item.job_name} className="rounded-lg border border-border bg-background/60 px-3 py-2">
                  <div className="flex items-center justify-between gap-2">
                    <span className="truncate text-sm font-medium">{jobName(item.job_name)}</span>
                    <Badge variant="outline" className={failed ? "border-danger/30 text-danger" : "border-success/30 text-success"}>
                      {failed ? "异常" : "正常"}
                    </Badge>
                  </div>
                  <p className="mt-1 truncate text-xs text-muted-foreground" title={item.last_error || item.last_result}>
                    {failed ? item.last_error || "最近失败" : item.last_result || `耗时 ${ms(item.last_duration_ms)}`}
                  </p>
                </div>
              )
            })}
            {items.length === 0 ? (
              <div className="rounded-lg border border-border px-3 py-5 text-center text-sm text-muted-foreground">
                暂无任务心跳
              </div>
            ) : null}
          </div>
        </CollapsibleContent>
      </div>
    </Collapsible>
  )
}

function GroupTable({
	groups,
	windowLabel,
	loading,
	collapsed,
	onCollapsedChange,
}: {
	groups: NonNullable<ReturnType<typeof useOHLaoRuntimeSnapshot>["data"]>["groups"]
	windowLabel: string
	loading: boolean
	collapsed: boolean
	onCollapsedChange: (next: boolean) => void
}) {
	return (
		<Card className="h-full border border-border bg-background/90 shadow-none">
			<CardHeader className="flex flex-row items-center justify-between gap-3 pb-2">
				<PanelTitle icon={Layers3} title="分组运行态" badge={`${groups.length}组`} />
				<CollapseButton collapsed={collapsed} onClick={() => onCollapsedChange(!collapsed)} />
			</CardHeader>
			{!collapsed ? (
				<CardContent className="px-0">
					<div className="max-h-[420px] overflow-y-auto">
						<Table className="min-w-[720px]">
							<TableHeader>
								<TableRow>
									<TableHead className="pl-6">分组</TableHead>
									<TableHead>请求</TableHead>
									<TableHead>错误率</TableHead>
									<TableHead>非流</TableHead>
									<TableHead>生图</TableHead>
									<TableHead>TTFT</TableHead>
									<TableHead className="pr-6">缓存读</TableHead>
								</TableRow>
							</TableHeader>
							<TableBody>
								{groups.map((g) => (
									<TableRow key={`${g.group_id ?? "none"}-${g.group_name}`}>
										<TableCell className="pl-6">
											<div className="flex min-w-0 flex-col">
												<span className="truncate font-medium">{g.group_name}</span>
												{g.platform ? <span className="text-xs text-muted-foreground">{g.platform}</span> : null}
											</div>
										</TableCell>
										<TableCell>{g.has_sample === false ? <span className="text-muted-foreground">无样本</span> : compact(g.requests)}</TableCell>
										<TableCell>
											<span className={cn(g.has_sample === false ? "text-muted-foreground" : g.errors > 0 ? "text-danger" : "text-success")}>
												{percent(g.error_rate)}
											</span>
										</TableCell>
										<TableCell>{compact(g.non_stream_requests)}</TableCell>
										<TableCell>{compact(g.image_requests)}</TableCell>
										<TableCell>{ms(g.ttft_p50_ms)}</TableCell>
										<TableCell className="pr-6">{compact(g.cache_read_tokens)}</TableCell>
									</TableRow>
								))}
								{!loading && groups.length === 0 ? (
									<TableRow>
										<TableCell colSpan={7} className="px-6 py-8 text-center text-sm text-muted-foreground">
											暂无近 {windowLabel} 请求数据
										</TableCell>
									</TableRow>
								) : null}
							</TableBody>
						</Table>
					</div>
				</CardContent>
			) : null}
		</Card>
	)
}

function ErrorTable({
	title,
	items,
	onOpen,
	collapsed,
	onCollapsedChange,
}: {
	title: string
	items: OHLaoErrorLog[]
	onOpen: (item: OHLaoErrorLog) => void
	collapsed: boolean
	onCollapsedChange: (next: boolean) => void
}) {
	return (
		<Card className="border border-border bg-background/90 shadow-none">
			<CardHeader className="flex flex-row items-center justify-between gap-3 pb-2">
				<PanelTitle title={title} badge={`${items.length}条`} />
				<CollapseButton collapsed={collapsed} onClick={() => onCollapsedChange(!collapsed)} />
			</CardHeader>
			{!collapsed ? (
				<CardContent>
					<div className="max-h-64 space-y-2 overflow-y-auto pr-1">
						{items.map((e) => {
							const statusLabel = errorStatusLabel(e.status_code, e.message)
							const message = e.message ? compactErrorMessage(e.message) : "-"
							return (
								<button
									key={e.id}
									type="button"
									className="grid w-full grid-cols-1 gap-2 rounded-lg border border-border bg-muted/15 px-3 py-2 text-left transition-colors hover:bg-muted/35 lg:grid-cols-[minmax(150px,0.9fr)_minmax(120px,0.75fr)_90px_110px_minmax(220px,1.6fr)_86px] lg:items-center"
									onClick={() => onOpen(e)}
								>
									<span className="min-w-0 truncate text-sm font-medium">{e.account_name || `#${e.account_id ?? "-"}`}</span>
									<span className="min-w-0 truncate text-xs text-muted-foreground">{e.group_name || e.model || "未分组"}</span>
									<span>
										{statusLabel !== "-" ? (
											<Badge variant="outline" className="border-danger/30 bg-danger/5 text-danger">
												{statusLabel}
											</Badge>
										) : (
											<span className="text-xs text-muted-foreground">-</span>
										)}
									</span>
									<span className="truncate text-xs text-muted-foreground">{e.error_type || e.error_owner || "-"}</span>
									<span className="min-w-0 truncate text-xs text-foreground/85" title={e.message}>
										{message}
									</span>
									<span className="text-xs text-muted-foreground lg:text-right">{relativeTime(e.created_at)}</span>
								</button>
							)
						})}
						{items.length === 0 ? (
							<div className="rounded-lg border border-border px-4 py-8 text-center text-sm text-muted-foreground">
								暂无错误
							</div>
						) : null}
					</div>
				</CardContent>
			) : null}
		</Card>
	)
}

function HotAccountPanel({
	items,
	mode,
	onModeChange,
	collapsed,
	onCollapsedChange,
}: {
	items: OHLaoHotAccount[]
	mode: GroupMode
	onModeChange: (mode: GroupMode) => void
	collapsed: boolean
	onCollapsedChange: (next: boolean) => void
}) {
	const grouped = useMemo(() => groupAccounts(items, mode), [items, mode])
	const [collapsedSections, setCollapsedSections] = useState<Record<string, boolean>>({})

	function setSectionCollapsed(key: string, next: boolean) {
		setCollapsedSections((current) => ({ ...current, [key]: next }))
	}

	return (
		<Card className="border border-border bg-background/90 shadow-none">
			<CardHeader className="flex flex-col gap-3 pb-2 sm:flex-row sm:items-center sm:justify-between">
				<PanelTitle title="高频/异常账号" badge={`${items.length}个`} />
				<div className="flex items-center gap-2">
					<div className="flex rounded-lg border border-border bg-muted/30 p-1">
						<Button
							type="button"
							size="sm"
							variant={mode === "group" ? "default" : "ghost"}
							className="h-7 px-2 text-xs"
							onClick={() => onModeChange("group")}
						>
							按分组
						</Button>
						<Button
							type="button"
							size="sm"
							variant={mode === "channel" ? "default" : "ghost"}
							className="h-7 px-2 text-xs"
							onClick={() => onModeChange("channel")}
						>
							按渠道
						</Button>
					</div>
					<CollapseButton collapsed={collapsed} onClick={() => onCollapsedChange(!collapsed)} />
				</div>
			</CardHeader>
			{!collapsed ? (
				<CardContent className="px-0">
					<div className="max-h-[360px] space-y-3 overflow-y-auto px-4 pb-4">
						{grouped.map((section) => {
							const sectionKey = `${mode}:${section.name}`
							const sectionCollapsed = Boolean(collapsedSections[sectionKey])
							return (
							<Collapsible
								key={sectionKey}
								open={!sectionCollapsed}
								onOpenChange={(open) => setSectionCollapsed(sectionKey, !open)}
								className="rounded-lg border border-border bg-background/60"
							>
								<div className="flex items-center justify-between gap-2 border-b border-border px-3 py-2">
									<CollapsibleTrigger asChild>
										<button type="button" className="flex min-w-0 flex-1 items-center gap-2 text-left">
											<ChevronDown className={cn("size-4 shrink-0 text-muted-foreground transition-transform", sectionCollapsed && "-rotate-90")} />
											<div className="min-w-0">
												<p className="truncate text-sm font-semibold">{section.name}</p>
												<p className="text-xs text-muted-foreground">
													{section.accounts.length} 个账号 · 开启 {section.schedulable} · 关闭 {section.paused} · 错误 {section.errors} · 请求 {section.requests}
												</p>
											</div>
										</button>
									</CollapsibleTrigger>
									<Badge variant="outline" className={section.errors > 0 ? "shrink-0 border-danger/30 text-danger" : "shrink-0 border-success/30 text-success"}>
										{section.errors > 0 ? "有异常" : "稳定"}
									</Badge>
								</div>
								<CollapsibleContent>
									<div className="divide-y divide-border">
										{section.accounts.map((a) => (
											<div key={`${section.name}-${a.account_id}`} className="grid grid-cols-[minmax(0,1fr)_auto] gap-3 px-3 py-2.5">
												<div className="min-w-0">
													<div className="flex min-w-0 items-center gap-2">
														<p className="truncate text-sm font-medium">{a.name}</p>
														<Badge variant="outline" className={a.schedulable ? "border-success/30 text-success" : "border-warning/30 text-warning"}>
															{a.schedulable ? "可调度" : "已关闭"}
														</Badge>
													</div>
													<p className="mt-0.5 truncate text-xs text-muted-foreground">
														{mode === "group" ? labelList(a.channels, a.platform || "未知渠道") : labelList(a.groups, "未分组")}
													</p>
													<p className="mt-1 text-xs text-muted-foreground">
														请求 <span className="font-mono text-foreground">{compact(a.requests)}</span>
														{" · "}
														错误 <span className={cn("font-mono", a.errors > 0 ? "text-danger" : "text-success")}>{compact(a.errors)}</span>
														{" · "}
														TTFT <span className="font-mono text-foreground">{ms(a.ttft_p50_ms)}</span>
													</p>
													<HotAccountError account={a} />
												</div>
												<div className="flex items-start gap-2 pt-1">
													<HotAccountScheduleState account={a} />
												</div>
											</div>
										))}
									</div>
								</CollapsibleContent>
							</Collapsible>
							)
						})}
						{grouped.length === 0 ? (
							<div className="rounded-lg border border-border px-4 py-8 text-center text-sm text-muted-foreground">
								暂无高频账号
							</div>
						) : null}
					</div>
				</CardContent>
			) : null}
		</Card>
	)
}

function HotAccountScheduleState({ account }: { account: OHLaoHotAccount }) {
	return (
		<Badge variant="outline" className={account.schedulable ? "border-success/30 text-success" : "border-warning/30 text-warning"}>
			{account.schedulable ? "监测中" : "已关闭"}
		</Badge>
	)
}

function HotAccountError({ account }: { account: OHLaoHotAccount }) {
	if (!account.latest_error) return null
	const code = errorCodeFromMessage(account.latest_error)
	const message = compactErrorMessage(account.latest_error)
	return (
		<div className="mt-1.5 flex min-w-0 items-center gap-2 rounded-md border border-danger/20 bg-danger/5 px-2 py-1.5">
			<Badge variant="outline" className="shrink-0 border-danger/30 bg-background/60 px-1.5 py-0 text-[11px] text-danger">
				{code ? `HTTP ${code}` : "最近错误"}
			</Badge>
			<span className="shrink-0 text-[11px] text-muted-foreground">
				{relativeTime(account.latest_error_at)}
			</span>
			<span className="min-w-0 truncate text-xs text-foreground/90" title={account.latest_error}>
				{message}
			</span>
		</div>
	)
}

function ErrorDetailDialog({ error, onOpenChange }: { error: OHLaoErrorLog | null; onOpenChange: (open: boolean) => void }) {
  return (
    <Dialog open={Boolean(error)} onOpenChange={onOpenChange}>
      <DialogContent className="max-h-[85vh] overflow-hidden sm:max-w-2xl">
        {error ? (
          <>
            <DialogHeader>
              <DialogTitle>错误详情</DialogTitle>
            </DialogHeader>
            <div className="grid grid-cols-2 gap-2 text-sm sm:grid-cols-4">
              <Detail label="状态码" value={error.status_code ?? "-"} danger={Boolean(error.status_code && error.status_code >= 400)} />
              <Detail label="类型" value={error.error_type || "-"} />
              <Detail label="来源" value={error.error_owner || "-"} />
              <Detail label="时间" value={dateTime(error.created_at)} />
              <Detail label="账号" value={error.account_name || `#${error.account_id ?? "-"}`} wide />
              <Detail label="分组" value={error.group_name || "未分组"} wide />
              <Detail label="模型" value={error.model || "-"} wide />
              <Detail label="平台" value={error.platform || "-"} wide />
            </div>
            <div className="max-h-[42vh] overflow-y-auto rounded-lg border border-border bg-muted/30 p-3">
              <p className="whitespace-pre-wrap break-words font-mono text-xs leading-5 text-foreground">
                {error.message || "无错误摘要"}
              </p>
            </div>
          </>
        ) : null}
      </DialogContent>
    </Dialog>
  )
}

function Detail({ label, value, wide, danger }: { label: string; value: string | number; wide?: boolean; danger?: boolean }) {
  return (
    <div className={cn("rounded-lg border border-border bg-background/50 px-3 py-2", wide && "col-span-2")}>
      <p className="text-[11px] text-muted-foreground">{label}</p>
      <p className={cn("mt-0.5 truncate text-sm font-medium", danger && "text-danger")} title={String(value)}>
        {value}
      </p>
    </div>
  )
}

function ResourceRingGaugeCard({
  icon: Icon,
  label,
  valueText,
  percent: pct,
  tone = "brand",
}: {
  icon: LucideIcon
  label: string
  valueText: string
  percent: number
  tone?: "brand" | "success" | "warning" | "danger"
}) {
  const safePct = Math.max(0, Math.min(100, Number.isFinite(pct) ? pct : 0))
  const r = 13
  const circumference = 2 * Math.PI * r
  const dashOffset = circumference - (safePct / 100) * circumference
  const strokeClass =
    tone === "danger"
      ? "stroke-rose-500"
      : tone === "warning"
        ? "stroke-amber-500"
        : tone === "success"
          ? "stroke-emerald-500"
          : "stroke-brand"

  return (
    <div className={cn("flex items-center justify-between gap-2 rounded-lg border border-border bg-muted/25 px-3 py-2", tone === "danger" ? "text-danger" : tone === "warning" ? "text-warning" : tone === "success" ? "text-success" : "text-foreground")}>
      <div className="min-w-0">
        <p className="inline-flex items-center gap-1.5 text-[11px] text-muted-foreground">
          <Icon className="size-3.5 shrink-0" />
          <span className="truncate">{label}</span>
        </p>
        <p className="mt-1 font-mono text-base font-semibold leading-tight">{valueText}</p>
      </div>
      <div className="relative flex size-9 shrink-0 items-center justify-center">
        <svg className="size-9 -rotate-90" viewBox="0 0 36 36" aria-hidden="true">
          <circle cx="18" cy="18" r={r} fill="none" strokeWidth="3.5" className="stroke-muted/50" />
          <circle
            cx="18"
            cy="18"
            r={r}
            fill="none"
            strokeWidth="3.5"
            strokeLinecap="round"
            strokeDasharray={circumference}
            strokeDashoffset={dashOffset}
            className={cn("transition-all", strokeClass)}
          />
        </svg>
        <span className="absolute font-mono text-[9px] font-semibold text-foreground">{Math.round(safePct)}</span>
      </div>
    </div>
  )
}

function LatencySplitBar({
  icon: Icon,
  label,
  p50Ms,
  p90Ms,
  scaleMaxMs,
  accentClass = "bg-brand",
  tailClass = "bg-brand/35",
}: {
  icon: LucideIcon
  label: string
  p50Ms: number
  p90Ms: number
  scaleMaxMs: number
  accentClass?: string
  tailClass?: string
}) {
  const denom = Math.max(scaleMaxMs, p90Ms, 1)
  const p50Width = Math.max(0, Math.min(100, (p50Ms / denom) * 100))
  const p90Width = Math.max(p50Width, Math.min(100, (p90Ms / denom) * 100))

  return (
    <div className="space-y-1">
      <div className="flex items-center justify-between gap-2 text-xs">
        <span className="inline-flex items-center gap-1.5 text-muted-foreground">
          <Icon className="size-3.5 shrink-0" />
          {label}
        </span>
        <span className="font-mono font-semibold text-foreground">
          {p50Ms > 0 ? ms(p50Ms) : "-"} <span className="text-muted-foreground">/</span> {p90Ms > 0 ? ms(p90Ms) : "-"}
        </span>
      </div>
      <div className="relative h-2 w-full overflow-hidden rounded-full bg-muted/60">
        <div className={cn("absolute inset-y-0 left-0 rounded-full transition-all", tailClass)} style={{ width: `${p90Width}%` }} />
        <div className={cn("absolute inset-y-0 left-0 rounded-full transition-all", accentClass)} style={{ width: `${p50Width}%` }} />
      </div>
    </div>
  )
}

function MiniStat({
  icon: Icon,
  label,
  value,
  hint,
  tone = "default",
}: {
  icon?: LucideIcon
  label: string
  value: string
  hint?: string
  tone?: "default" | "brand" | "success" | "warning" | "danger"
}) {
  const textClass = tone === "brand" ? "text-brand" : toneText(tone)
  return (
    <div className={cn("rounded-lg border border-border bg-muted/25 px-3 py-2", textClass)}>
      <p className="inline-flex items-center gap-1.5 text-[11px] text-muted-foreground">
        {Icon ? <Icon className="size-3.5 shrink-0" /> : null}
        <span className="truncate">{label}</span>
      </p>
      <p className="mt-1 font-mono text-base font-semibold leading-tight">{value}</p>
      {hint ? <p className="mt-0.5 truncate text-[10px] text-muted-foreground">{hint}</p> : null}
    </div>
  )
}

function SignalBox({
  icon: Icon,
  label,
  value,
  ratioPct = 0,
  tone,
}: {
  icon?: LucideIcon
  label: string
  value: string
  ratioPct?: number
  tone: "success" | "warning" | "danger"
}) {
  const barClass = tone === "danger" ? "bg-rose-500/80" : tone === "warning" ? "bg-amber-500/80" : "bg-emerald-500/75"
  return (
    <div className={cn("rounded-lg border px-3 py-2", toneBox(tone))}>
      <div className="flex items-center justify-between gap-2">
        <span className="inline-flex items-center gap-1.5 text-xs opacity-85">
          {Icon ? <Icon className="size-3.5 shrink-0" /> : null}
          {label}
        </span>
        <span className="font-mono text-base font-semibold">{value}</span>
      </div>
      <div className="mt-1.5 h-1.5 w-full overflow-hidden rounded-full bg-background/40">
        <div className={cn("h-full rounded-full transition-all", barClass)} style={{ width: `${Math.max(0, Math.min(100, ratioPct))}%` }} />
      </div>
    </div>
  )
}

function SplitRow({ icon: Icon, label, value }: { icon?: LucideIcon; label: string; value: string }) {
  return (
    <div className="flex min-h-9 min-w-0 items-center justify-between gap-3 rounded-lg border border-border bg-background/55 px-3 py-2">
      <span className="inline-flex items-center gap-1.5 whitespace-nowrap text-xs text-muted-foreground">
        {Icon ? <Icon className="size-3.5 shrink-0" /> : null}
        {label}
      </span>
      <span className="min-w-0 text-right font-mono text-sm font-semibold leading-tight text-foreground">{value}</span>
    </div>
  )
}

function Pill({
  icon: Icon,
  label,
  tone = "default",
}: {
  icon: LucideIcon
  label: string
  tone?: "default" | "success" | "warning" | "danger"
}) {
  return (
    <span className={cn("inline-flex items-center gap-1.5 rounded-full border px-2.5 py-1", tonePill(tone))}>
      <Icon className="size-3.5" />
      {label}
    </span>
  )
}

function groupAccounts(items: OHLaoHotAccount[], mode: GroupMode) {
  const map = new Map<string, OHLaoHotAccount[]>()
  for (const item of items) {
    const keys = mode === "group"
      ? (item.groups.length > 0 ? item.groups : ["未分组"])
      : (item.channels.length > 0 ? item.channels : [item.platform || "未知渠道"])
    for (const key of keys) {
      const list = map.get(key) ?? []
      list.push(item)
      map.set(key, list)
    }
  }
  return Array.from(map.entries())
    .map(([name, accounts]) => ({
      name,
      accounts: accounts.slice().sort((a, b) => b.errors - a.errors || b.requests - a.requests),
      errors: accounts.reduce((sum, a) => sum + a.errors, 0),
      requests: accounts.reduce((sum, a) => sum + a.requests, 0),
      schedulable: accounts.filter((a) => a.schedulable).length,
      paused: accounts.filter((a) => !a.schedulable).length,
    }))
    .sort((a, b) => b.errors - a.errors || b.requests - a.requests)
}

function labelList(values: string[], fallback: string) {
  return values.length > 0 ? values.join(" / ") : fallback
}

function errorCodeFromMessage(message?: string) {
  return message?.match(/\b([45]\d{2})\b/)?.[1]
}

function errorStatusLabel(statusCode?: number | null, message?: string) {
  const upstreamCode = errorCodeFromMessage(message)
  if (upstreamCode && (!statusCode || statusCode < 400)) return `上游 ${upstreamCode}`
  if (statusCode) return String(statusCode)
  return upstreamCode ? `HTTP ${upstreamCode}` : "-"
}

function compactErrorMessage(message: string) {
  return message
    .replace(/\s+/g, " ")
    .replace(/^Recovered upstream error\s*/i, "上游返回 ")
    .trim()
}

function toneText(tone: "default" | "success" | "warning" | "danger") {
  switch (tone) {
    case "success":
      return "text-success"
    case "warning":
      return "text-warning"
    case "danger":
      return "text-danger"
    default:
      return "text-foreground"
  }
}

function tonePill(tone: "default" | "success" | "warning" | "danger") {
  switch (tone) {
    case "success":
      return "border-success/30 bg-success/10 text-success"
    case "warning":
      return "border-warning/30 bg-warning/10 text-warning"
    case "danger":
      return "border-danger/30 bg-danger/10 text-danger"
    default:
      return "border-border bg-background/70 text-muted-foreground"
  }
}

function toneBox(tone: "success" | "warning" | "danger") {
  switch (tone) {
    case "success":
      return "border-success/25 bg-success/10 text-success"
    case "warning":
      return "border-warning/25 bg-warning/10 text-warning"
    case "danger":
      return "border-danger/25 bg-danger/10 text-danger"
  }
}

function jobName(name: string) {
  switch (name) {
    case "ops_metrics_collector":
      return "指标采集"
    case "ops_alert_evaluator":
      return "告警评估"
    case "ops_preaggregation_hourly":
      return "小时聚合"
    case "ops_preaggregation_daily":
      return "每日聚合"
    case "ops_cleanup":
      return "日志清理"
    default:
      return name
  }
}

function compact(value?: number | null) {
  if (value == null || !Number.isFinite(value)) return "0"
  return value.toLocaleString("en-US", { maximumFractionDigits: 0 })
}

function decimal(value?: number | null, digits = 1) {
  if (value == null || !Number.isFinite(value)) return "0"
  return value.toLocaleString("en-US", {
    minimumFractionDigits: 0,
    maximumFractionDigits: digits,
  })
}

function percent(value?: number | null) {
  if (value == null || !Number.isFinite(value)) return "0%"
  return `${(value * 100).toFixed(value > 0 && value < 0.01 ? 2 : 1)}%`
}

function ms(value?: number | null) {
  if (value == null || !Number.isFinite(value)) return "-"
  return `${Math.round(value)}ms`
}

function tps(value?: number | null) {
  if (value == null || !Number.isFinite(value)) return "-"
  return `${decimal(value, 1)}/s`
}

function timeOnly(iso?: string | null) {
  if (!iso) return "-"
  const d = new Date(iso)
  if (Number.isNaN(d.getTime())) return "-"
  return d.toLocaleTimeString("zh-CN", {
    hour: "2-digit",
    minute: "2-digit",
    second: "2-digit",
  })
}
