"use client"

import { memo, useCallback, useEffect, useMemo, useRef, useState } from "react"
import { Navigate, useSearchParams } from "react-router-dom"
import type { LucideIcon } from "lucide-react"
import {
  Activity,
  AlertTriangle,
  ArrowLeftRight,
  Bot,
  ChevronDown,
  CheckCircle2,
  CircleDollarSign,
  Clock3,
  Coins,
  Cpu,
  Database,
  Gauge,
  HardDrive,
  KeyRound,
  LayoutGrid,
  Layers3,
  Network,
  RefreshCw,
  Server,
  Table2,
  Timer,
  Users,
  Zap,
} from "lucide-react"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { TargetCountdown } from "@/components/ui/countdown-timer"
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card"
import { DateRangePickerPopover, shanghaiToday } from "@/components/ui/date-picker"
import {
  Collapsible,
  CollapsibleContent,
  CollapsibleTrigger,
} from "@/components/ui/collapsible"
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
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table"
import type {
  OHLaoErrorFingerprint,
  OHLaoErrorLog,
  OHLaoHotAccount,
  OHLaoJobHeartbeat,
  OHLaoOpsStats,
  OHLaoRuntimeHotStateItem,
  OHLaoRuntimeHotStateSnapshot,
  OHLaoRuntimeTimelinePoint,
  OHLaoServerStatus,
  OwnedSite,
  OwnedSiteNewAPIInstanceSnapshot,
} from "@/lib/api-types"
import { dateTime, money, relativeTime } from "@/lib/format"
import {
  useOHLaoRuntimeHotState,
  useOHLaoRuntimeSnapshot,
  useOwnedSiteNewAPIInstanceSnapshot,
  useOwnedSites,
  useSystemCapabilities,
} from "@/lib/queries"
import { useTriggerRefresh } from "@/lib/refresh-context"
import { cn } from "@/lib/utils"
import { useOpsWorkspace } from "@/lib/ops-workspace-context"
import { useIgnoredErrorClasses } from "@/lib/error-ignore-filter"
import { InstanceDataNotice } from "@/components/monitor/instance-data-notice"
import { ErrorIgnoreChips } from "@/components/monitor/error-ignore-chips"
import {
  ErrorFingerprintCard,
  OpsHealthDonutChart,
  OpsLatencyBarChart,
  ResourceMixPiePair,
  RuntimeTrafficTrendChart,
} from "@/components/charts/runtime-charts"
import { Sub2APIRequiredNotice } from "@/components/monitor/sub2api-required-notice"

const WINDOWS = [
  { key: "1m", label: "1分钟" },
  { key: "5m", label: "5分钟" },
  { key: "15m", label: "15分钟" },
  { key: "30m", label: "30分钟" },
  { key: "1h", label: "1小时" },
  { key: "6h", label: "6小时" },
  { key: "24h", label: "24小时" },
  { key: "7d", label: "7天" },
  { key: "custom", label: "自定义" },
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

const EMPTY_TIMELINE: OHLaoRuntimeTimelinePoint[] = []
const EMPTY_FINGERPRINTS: OHLaoErrorFingerprint[] = []
const EMPTY_HEARTBEATS: OHLaoJobHeartbeat[] = []
const EMPTY_GROUPS: NonNullable<ReturnType<typeof useOHLaoRuntimeSnapshot>["data"]>["groups"] = []
const EMPTY_HOT_ACCOUNTS: OHLaoHotAccount[] = []
const EMPTY_ERRORS: OHLaoErrorLog[] = []

export function RuntimeWorkspace({ view = "overview" }: { view?: "overview" | "alerts" } = {}) {
  const [searchParams] = useSearchParams()
  const { isMainInstance, selectedInstanceID } = useOpsWorkspace()
  const ownedSites = useOwnedSites()
  const capabilities = useSystemCapabilities()
  const schedulerView = searchParams.get("view") === "scheduler"
  const sub2Connected = capabilities.data ? capabilities.data.sub2api_connected : true
  const selectedSiteID = parseSelectedSiteID(selectedInstanceID)
  const selectedSite = useMemo(
    () => (!isMainInstance ? (ownedSites.data ?? []).find((site) => site.id === selectedSiteID) ?? null : null),
    [isMainInstance, ownedSites.data, selectedSiteID],
  )
  const [windowKey, setWindowKey] = useState<RuntimeWindowKey>("5m")
  const [customStart, setCustomStart] = useState(() => shanghaiToday(-6))
  const [customEnd, setCustomEnd] = useState(() => shanghaiToday(0))
  const [refreshIntervalKey, setRefreshIntervalKey] = useState<RefreshIntervalKey>("30")
  const [nextRefreshAt, setNextRefreshAt] = useState(() => Date.now() + 30_000)
  const { selected: ignoredErrors, queryValue: ignoreErrorsQuery, toggleClass, resetDefaults } = useIgnoredErrorClasses()
  const runtimeEnabled = isMainInstance && !schedulerView && sub2Connected
  const snapshot = useOHLaoRuntimeSnapshot(windowKey, false, runtimeEnabled, ignoreErrorsQuery, customStart, customEnd)
  const hotState = useOHLaoRuntimeHotState(windowKey === "7d" || windowKey === "custom" ? "24h" : windowKey, false, runtimeEnabled)
  const refresh = useTriggerRefresh()
  const data = snapshot.data
  const pool = data?.account_pool
  const traffic = data?.traffic
  const ops = data?.ops
  const server = data?.server
  const windowLabel = data?.window?.label ?? WINDOWS.find((item) => item.key === windowKey)?.label ?? "5分钟"
  const windowPrefixLabel = windowKey === "custom" ? windowLabel : `近 ${windowLabel}`
  const [errorDetail, setErrorDetail] = useState<OHLaoErrorLog | null>(null)
  const [groupMode, setGroupMode] = useState<GroupMode>("group")
  const [manualRefreshing, setManualRefreshing] = useState(false)
  const refreshFeedbackTimer = useRef<number | null>(null)
  const [collapsed, setCollapsed] = useState<Record<string, boolean>>({
    hotAccounts: true,
  })
  const refreshInterval = REFRESH_INTERVALS.find((item) => item.key === refreshIntervalKey) ?? REFRESH_INTERVALS[2]
  const lastRefreshTime = data?.generated_at ?? null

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
    return () => {
      if (refreshFeedbackTimer.current) window.clearTimeout(refreshFeedbackTimer.current)
    }
  }, [])

  useEffect(() => {
    if (!runtimeEnabled || refreshInterval.ms <= 0) return
    setNextRefreshAt(Date.now() + refreshInterval.ms)
  }, [refreshInterval.ms, runtimeEnabled])

  useEffect(() => {
    if (!runtimeEnabled || refreshInterval.ms <= 0) return
    const id = window.setInterval(() => {
      if (typeof document !== "undefined" && document.hidden) return
      refresh()
      snapshot.refetch()
      hotState.refetch()
      setNextRefreshAt(Date.now() + refreshInterval.ms)
    }, refreshInterval.ms)
    return () => window.clearInterval(id)
  }, [hotState.refetch, refresh, refreshInterval.ms, runtimeEnabled, snapshot.refetch])

  const setPanelCollapsed = useCallback((key: string, next: boolean) => {
    setCollapsed((current) => ({ ...current, [key]: next }))
  }, [])
  const handleOpsCollapsed = useCallback((next: boolean) => setPanelCollapsed("ops", next), [setPanelCollapsed])
  const handleResourceCollapsed = useCallback((next: boolean) => setPanelCollapsed("resource", next), [setPanelCollapsed])
  const handleGroupsCollapsed = useCallback((next: boolean) => setPanelCollapsed("groups", next), [setPanelCollapsed])
  const handleHotStateCollapsed = useCallback((next: boolean) => setPanelCollapsed("hotState", next), [setPanelCollapsed])
  const handleHotAccountsCollapsed = useCallback((next: boolean) => setPanelCollapsed("hotAccounts", next), [setPanelCollapsed])
  const handleErrorsCollapsed = useCallback((next: boolean) => setPanelCollapsed("errors", next), [setPanelCollapsed])

  if (schedulerView) {
    return <Navigate to="/scheduler" replace />
  }

  if (!isMainInstance) {
    if (selectedSite?.site_kind === "newapi") {
      return <NewAPIRuntimeWorkspace site={selectedSite} />
    }
    return (
      <div className="space-y-3">
        <InstanceDataNotice
          title="当前副站尚未接入实时监控数据源"
          detail={`实例 ${selectedInstanceID} 暂未接入 collector。`}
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

  return (
    <div className="space-y-3">
      <div className="ops-surface flex flex-col gap-2 rounded-lg border px-2.5 py-1.5 lg:flex-row lg:items-center lg:justify-between">
        <StatusStrip server={server} />
        <div className="flex flex-wrap items-center gap-1.5 lg:justify-end">
          <WindowSelector value={windowKey} onChange={setWindowKey} />
          {windowKey === "custom" ? (
            <DateRangePickerPopover
              ariaLabel="实时监控自定义日期范围"
              start={customStart}
              end={customEnd}
              maxDate={shanghaiToday(0)}
              onChange={(nextStart, nextEnd) => {
                setCustomStart(nextStart)
                setCustomEnd(nextEnd)
              }}
            />
          ) : null}
          <RefreshControls
            intervalKey={refreshIntervalKey}
            onIntervalChange={(value) => setRefreshIntervalKey(value)}
            nextRefreshAt={refreshInterval.ms > 0 ? nextRefreshAt : null}
            lastRefreshTime={lastRefreshTime}
            loading={manualRefreshing || snapshot.loading || hotState.loading}
            onRefresh={triggerRuntimeRefresh}
          />
          <SourceBadge connected={data?.source?.connected} error={data?.source?.error} />
        </div>
      </div>

      <ErrorIgnoreChips
        selected={ignoredErrors}
        onToggle={toggleClass}
        onReset={resetDefaults}
        ignoredCount={traffic?.ignored_errors}
        className="px-0.5"
      />

          <div className="grid grid-cols-2 gap-2 sm:grid-cols-4 @min-[1200px]:grid-cols-8">
            <MetricCard
              icon={Activity}
              label={`${windowPrefixLabel} 请求`}
              value={compact(traffic?.requests)}
              hint={`流式 ${compact(traffic?.stream)} · 非流 ${compact(traffic?.non_stream)}`}
            />
            <MetricCard
              icon={AlertTriangle}
              label={`${windowPrefixLabel} 错误率`}
              value={percent(traffic?.error_rate)}
              hint={`有效 ${compact(traffic?.errors)} · 已滤 ${compact(traffic?.ignored_errors)}`}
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
              hint={`关 ${compact(pool?.unschedulable)} · 冷 ${compact(pool?.cooling)}`}
              tone={(pool?.cooling ?? 0) > 0 ? "warning" : "success"}
            />
            <MetricCard
              icon={Gauge}
              label="平均 QPS"
              value={decimal(ops?.avg_qps, 2)}
              hint={`峰值 ${decimal(ops?.max_qps, 2)}`}
            />
            <MetricCard
              icon={Zap}
              label="平均 TPS"
              value={compact(ops?.avg_tps)}
              hint="每秒输出 Token"
            />
            <MetricCard
              icon={Coins}
              label="窗口 Token"
              value={compact(ops?.token_consumed)}
              hint={`近 ${windowLabel} 消耗`}
            />
            <MetricCard
              icon={ArrowLeftRight}
              label="账号切换"
              value={compact(ops?.account_switch_count)}
              hint={`近 ${windowLabel} 切号`}
              tone={(ops?.account_switch_count ?? 0) > 0 ? "warning" : "brand"}
            />
          </div>

          {view === "overview" ? (
            <RuntimeTrafficTrendChart timeline={data?.timeline ?? EMPTY_TIMELINE} windowLabel={windowLabel} />
          ) : (
            <ErrorFingerprintCard items={data?.error_fingerprints ?? EMPTY_FINGERPRINTS} windowLabel={windowLabel} />
          )}

          <div className="grid grid-cols-1 items-stretch gap-3 xl:grid-cols-2">
            <OpsPanel
              ops={ops}
              windowLabel={windowLabel}
              collapsed={Boolean(collapsed.ops)}
              onCollapsedChange={handleOpsCollapsed}
            />
            <RuntimeCompactPanel
              server={server}
              traffic={traffic}
              ops={ops}
              windowLabel={windowLabel}
              heartbeats={data?.heartbeats ?? EMPTY_HEARTBEATS}
              collapsed={Boolean(collapsed.resource)}
              onCollapsedChange={handleResourceCollapsed}
            />
          </div>

          {view === "overview" ? (
            <GroupTable
              groups={data?.groups ?? EMPTY_GROUPS}
              windowLabel={windowLabel}
              loading={snapshot.loading}
              collapsed={Boolean(collapsed.groups)}
              onCollapsedChange={handleGroupsCollapsed}
            />
          ) : (
            <>
              <RuntimeHotStatePanel
                snapshot={hotState.data}
                loading={hotState.loading}
                windowLabel={windowLabel}
                collapsed={Boolean(collapsed.hotState)}
                onCollapsedChange={handleHotStateCollapsed}
              />

              <HotAccountPanel
                items={data?.hot_accounts ?? EMPTY_HOT_ACCOUNTS}
                mode={groupMode}
                onModeChange={setGroupMode}
                collapsed={Boolean(collapsed.hotAccounts)}
                onCollapsedChange={handleHotAccountsCollapsed}
              />

              <ErrorTable
                title={`${windowPrefixLabel} 最新错误`}
                items={data?.errors ?? EMPTY_ERRORS}
                onOpen={setErrorDetail}
                collapsed={Boolean(collapsed.errors)}
                onCollapsedChange={handleErrorsCollapsed}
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
          className="h-7 px-1.5 text-[0.75rem]"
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
  nextRefreshAt,
  lastRefreshTime,
  loading,
  onRefresh,
}: {
  intervalKey: RefreshIntervalKey
  onIntervalChange: (value: RefreshIntervalKey) => void
  nextRefreshAt: number | null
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
      <div className="flex items-center gap-1.5 px-1.5 text-[0.75rem] tabular-nums text-muted-foreground">
        <span>{timeOnly(lastRefreshTime)}</span>
        <span className="hidden h-3 w-px bg-border sm:inline-block" />
        <TargetCountdown targetMs={nextRefreshAt} idleLabel="自动关" />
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

function SourceBadge({
  connected,
  error,
  platformLabel = "Sub2API",
}: {
  connected?: boolean
  error?: string
  platformLabel?: string
}) {
  if (connected) {
    return (
      <Badge
        className="shrink-0 border-success/30 bg-success/10 text-success"
        variant="outline"
        title={`${platformLabel} 数据源正常`}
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
      <CardContent className="flex flex-col gap-1 px-2.5 py-2">
        <div className="flex items-center justify-between gap-1.5">
          <p className="truncate text-[0.75rem] text-muted-foreground">{label}</p>
          <span className={cn("flex size-5 shrink-0 items-center justify-center rounded", toneClass)}>
            <Icon className="size-3" />
          </span>
        </div>
        <p className="truncate font-mono text-[1.0625rem] font-bold leading-tight tracking-tight tabular-nums" title={value}>
          {value}
        </p>
        <p className="truncate text-[0.75rem] text-muted-foreground tabular-nums" title={hint}>
          {hint}
        </p>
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

const OpsPanel = memo(function OpsPanel({
  ops,
  windowLabel,
  collapsed,
  onCollapsedChange,
  platformLabel = "Sub2API",
}: {
  ops?: OHLaoOpsStats
  windowLabel: string
  collapsed: boolean
  onCollapsedChange: (next: boolean) => void
  platformLabel?: string
}) {
  const successCount = Math.max(0, ops?.success_count ?? 0)
  const count429 = Math.max(0, ops?.upstream_429_count ?? 0)
  const count529 = Math.max(0, ops?.upstream_529_count ?? 0)
  const countBizLimit = Math.max(0, ops?.business_limited_count ?? 0)
  const otherUpstreamErr = Math.max(0, ops?.upstream_error_count_excl_429_529 ?? 0)
  const totalRequests = successCount + Math.max(ops?.error_count_total ?? 0, count429 + count529 + countBizLimit + otherUpstreamErr)
  const successRatePct = totalRequests > 0 ? Math.max(0, Math.min(100, (successCount / totalRequests) * 100)) : 100

  const durationP50 = Math.max(0, ops?.duration_p50_ms ?? 0)
  const durationP90 = Math.max(durationP50, ops?.duration_p90_ms ?? 0)
  const ttftP50 = Math.max(0, ops?.ttft_p50_ms ?? 0)
  const ttftP90 = Math.max(ttftP50, ops?.ttft_p90_ms ?? 0)
  const healthSlices = useMemo(
    () => [
      { name: "成功调用", value: successCount, color: "#10b981" },
      { name: "上游 429", value: count429, color: "#f59e0b" },
      { name: "上游 529", value: count529, color: "#fb923c" },
      { name: "业务限流", value: countBizLimit, color: "#64748b" },
      { name: "上游其他错误", value: otherUpstreamErr, color: "#ef4444" },
    ],
    [successCount, count429, count529, countBizLimit, otherUpstreamErr],
  )

  return (
    <Card className={cn("ops-surface flex flex-col border shadow-none", collapsed ? "self-start" : "h-full")}>
      <CardHeader className="flex flex-row items-center justify-between gap-3 pb-2">
        <PanelTitle icon={Gauge} title={`${platformLabel} 运维监控数据`} badge={`近 ${windowLabel}`} />
        <CollapseButton collapsed={collapsed} onClick={() => onCollapsedChange(!collapsed)} />
      </CardHeader>
      {!collapsed ? (
        <CardContent className="flex flex-1 flex-col gap-3">
          <OpsHealthDonutChart
            centerValue={totalRequests > 0 ? `${successRatePct.toFixed(1)}%` : "—"}
            centerLabel="成功率"
            slices={healthSlices}
          />

          <OpsLatencyBarChart
            durationP50={durationP50}
            durationP90={durationP90}
            ttftP50={ttftP50}
            ttftP90={ttftP90}
          />
        </CardContent>
      ) : null}
    </Card>
  )
})

const RuntimeHotStatePanel = memo(function RuntimeHotStatePanel({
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
            <RuntimeHotStateTable title="账号" items={Array.isArray(snapshot?.by_account) ? snapshot.by_account : []} loading={loading} />
            <RuntimeHotStateTable title="模型" items={Array.isArray(snapshot?.by_model) ? snapshot.by_model : []} loading={loading} />
            <RuntimeHotStateTable title="渠道" items={Array.isArray(snapshot?.by_channel) ? snapshot.by_channel : []} loading={loading} />
          </div>
        </CardContent>
      ) : null}
    </Card>
  )
})

function RuntimeHotStateTable({
  title,
  items,
  loading,
}: {
  title: string
  items: OHLaoRuntimeHotStateItem[]
  loading: boolean
}) {
  const safeItems = Array.isArray(items) ? items : []
  const visibleItems = safeItems.slice(0, 6)
  return (
    <div className="min-w-0 rounded-lg border border-border bg-muted/15">
      <div className="flex items-center justify-between gap-2 border-b border-border px-3 py-1.5">
        <p className="text-sm font-medium text-foreground">{title}</p>
        <Badge variant="outline" className="border-border text-muted-foreground">
          {safeItems.length}
        </Badge>
      </div>
      <div className="max-h-48 overflow-y-auto">
        <Table className="min-w-[380px]">
          <TableHeader>
            <TableRow>
              <TableHead className="pl-3">对象</TableHead>
              <TableHead className="w-20 text-right">请求/错</TableHead>
              <TableHead className="w-20 text-right">TTFT</TableHead>
              <TableHead className="w-20 pr-3 text-right">TPS</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {visibleItems.map((item) => (
              <TableRow key={`${title}-${item.key}-${item.account_id ?? item.channel_id ?? item.model ?? ""}`}>
                <TableCell className="max-w-[180px] truncate pl-3 font-medium" title={item.key}>
                  {item.key}
                </TableCell>
                <TableCell className="text-right font-mono text-xs tabular-nums">
                  <span className={cn(item.errors > 0 ? "text-danger" : "text-muted-foreground")}>
                    {compact(item.requests)} / {compact(item.errors)}
                  </span>
                </TableCell>
                <TableCell className="text-right font-mono text-xs tabular-nums">{ms(item.ttft_p50_ms)}</TableCell>
                <TableCell className="pr-3 text-right font-mono text-xs tabular-nums">{tps(item.tps_p50 ?? item.avg_tps)}</TableCell>
              </TableRow>
            ))}
            {safeItems.length > visibleItems.length ? (
              <TableRow>
                <TableCell colSpan={4} className="px-3 py-2 text-center text-xs text-muted-foreground">
                  还有 {safeItems.length - visibleItems.length} 条，展开窗口可查看详情
                </TableCell>
              </TableRow>
            ) : null}
            {!loading && safeItems.length === 0 ? (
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

const RuntimeCompactPanel = memo(function RuntimeCompactPanel({
  server,
  traffic,
  ops,
  windowLabel,
  heartbeats,
  collapsed,
  onCollapsedChange,
}: {
  server?: OHLaoServerStatus
  traffic?: NonNullable<ReturnType<typeof useOHLaoRuntimeSnapshot>["data"]>["traffic"]
  ops?: OHLaoOpsStats
  windowLabel: string
  heartbeats: OHLaoJobHeartbeat[]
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
  const cacheCreate = Math.max(0, traffic?.cache_create_tokens ?? 0)
  const cacheRead = Math.max(0, traffic?.cache_read_tokens ?? 0)

  return (
    <Card className={cn("ops-surface flex flex-col border shadow-none", collapsed ? "self-start" : "h-full")}>
      <CardHeader className="flex flex-row items-center justify-between gap-3 pb-2">
        <PanelTitle icon={Server} title="运行资源" badge={`近 ${windowLabel}`} />
        <CollapseButton collapsed={collapsed} onClick={() => onCollapsedChange(!collapsed)} />
      </CardHeader>
      {!collapsed ? (
        <CardContent className="flex flex-1 flex-col gap-3">
          <div className="grid grid-cols-2 gap-2 sm:grid-cols-4">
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
              label="Redis 池"
              valueText={`${compact(redisIdle)}/${compact(redisTotal)}`}
              percent={redisPct}
              tone={server?.redis_ok ? "success" : "danger"}
            />
          </div>

          <ResourceMixPiePair
            streamCount={streamCount}
            nonStreamCount={nonStreamCount}
            imageCount={imageCount}
            maxQpsText={decimal(ops?.max_qps, 2)}
            cacheRead={cacheRead}
            cacheCreate={cacheCreate}
          />

          <HeartbeatMatrixPanel items={heartbeats} server={server} />
        </CardContent>
      ) : null}
    </Card>
  )
})

export function HeartbeatMatrixPanel({
  items,
  server,
}: {
  items: OHLaoJobHeartbeat[]
  server?: OHLaoServerStatus
}) {
  const failedCount = items.filter((item) =>
    Boolean(item.last_error_at && (!item.last_success_at || new Date(item.last_error_at) > new Date(item.last_success_at))),
  ).length
  const okCount = Math.max(0, items.length - failedCount)
  const dbActive = Math.max(0, server?.db_conn_active ?? 0)
  const dbTotal = dbActive + Math.max(0, server?.db_conn_idle ?? 0)
  const dbHealthy = server ? server.db_ok !== false : true

  return (
    <div className="flex flex-1 flex-col justify-between rounded-lg border border-border/75 bg-muted/15 p-3">
      <div className="flex flex-wrap items-center justify-between gap-2 text-xs">
        <span className="inline-flex items-center gap-1.5 font-medium text-foreground">
          <Bot className="size-3.5 text-brand" />
          <span>守护任务心跳</span>
          {items.length > 0 ? (
            <Badge
              variant="outline"
              className={cn(
                "px-1.5 py-0 text-[0.75rem]",
                failedCount > 0 ? "border-danger/30 text-danger" : "border-success/30 text-success",
              )}
            >
              {okCount}/{items.length} 正常
            </Badge>
          ) : null}
        </span>
        {server ? (
          <span className="font-mono text-[0.75rem] text-muted-foreground tabular-nums">
            DB 连接 {compact(dbActive)}/{compact(dbTotal)}
          </span>
        ) : null}
      </div>

      {items.length === 0 && !server ? (
        <div className="mt-2.5 flex flex-1 items-center justify-center rounded-md border border-dashed border-border/70 py-6 text-xs text-muted-foreground">
          暂无任务心跳
        </div>
      ) : (
        <div className="mt-2.5 grid grid-cols-1 gap-1.5 sm:grid-cols-2 2xl:grid-cols-3">
          {items.map((item) => {
            const failed = Boolean(
              item.last_error_at && (!item.last_success_at || new Date(item.last_error_at) > new Date(item.last_success_at)),
            )
            const timeLabel = relativeTime(failed ? item.last_error_at : item.last_success_at)
            const statusText = failed ? item.last_error || "最近失败" : `${ms(item.last_duration_ms)} · ${timeLabel}`
            return (
              <div
                key={item.job_name}
                title={item.last_error || item.last_result || jobName(item.job_name)}
                className={cn(
                  "flex min-w-0 items-center justify-between gap-2 rounded-md border px-2.5 py-1.5",
                  failed ? "border-danger/35 bg-danger/5" : "border-border/70 bg-background/65",
                )}
              >
                <span className="flex min-w-0 items-center gap-1.5">
                  <span className={cn("size-1.5 shrink-0 rounded-full", failed ? "bg-danger" : "bg-success")} />
                  <span className="truncate text-xs font-medium text-foreground">{jobName(item.job_name)}</span>
                </span>
                <span
                  className={cn(
                    "max-w-[54%] shrink-0 truncate font-mono text-[0.75rem] tabular-nums",
                    failed ? "text-danger" : "text-muted-foreground",
                  )}
                >
                  {statusText}
                </span>
              </div>
            )
          })}

          {server ? (
            <div
              className={cn(
                "flex min-w-0 items-center justify-between gap-2 rounded-md border px-2.5 py-1.5",
                dbHealthy ? "border-border/70 bg-background/65" : "border-danger/35 bg-danger/5",
              )}
            >
              <span className="flex min-w-0 items-center gap-1.5">
                <span className={cn("size-1.5 shrink-0 rounded-full", dbHealthy ? "bg-success" : "bg-danger")} />
                <span className="truncate text-xs font-medium text-foreground">并发队列 / PG</span>
              </span>
              <span
                className={cn(
                  "shrink-0 font-mono text-[0.75rem] tabular-nums",
                  dbHealthy ? "text-muted-foreground" : "text-danger",
                )}
              >
                {dbHealthy ? `队列 ${compact(server.concurrency_queue_depth)} · 活跃 ${compact(dbActive)}` : "PG 异常"}
              </span>
            </div>
          ) : null}
        </div>
      )}
    </div>
  )
}

export const GroupTable = memo(function GroupTable({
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
	const safeGroups = useMemo(() => (Array.isArray(groups) ? groups : []), [groups])
	const [layoutMode, setLayoutMode] = useState<"cards" | "table">("cards")
	const maxRequests = useMemo(
		() => Math.max(1, ...safeGroups.map((g) => (g.has_sample === false ? 0 : Math.max(0, g.requests ?? 0)))),
		[safeGroups],
	)
	const activeCount = useMemo(
		() => safeGroups.filter((g) => g.has_sample !== false && (g.requests ?? 0) > 0).length,
		[safeGroups],
	)

	return (
		<Card className="ops-surface h-full border shadow-none">
			<CardHeader className="flex flex-row flex-wrap items-center justify-between gap-2 pb-2">
				<PanelTitle icon={Layers3} title="分组运行态" badge={`${safeGroups.length}组 · ${activeCount}活跃`} />
				<div className="flex items-center gap-1.5">
					<div className="inline-flex items-center rounded-md border border-border/80 bg-muted/30 p-0.5">
						<button
							type="button"
							aria-pressed={layoutMode === "cards"}
							onClick={() => setLayoutMode("cards")}
							className={cn(
								"inline-flex h-6 items-center gap-1 rounded px-2 text-[0.75rem] font-medium transition-colors",
								layoutMode === "cards"
									? "bg-background text-foreground shadow-xs"
									: "text-muted-foreground hover:text-foreground",
							)}
						>
							<LayoutGrid className="size-3" />
							卡片
						</button>
						<button
							type="button"
							aria-pressed={layoutMode === "table"}
							onClick={() => setLayoutMode("table")}
							className={cn(
								"inline-flex h-6 items-center gap-1 rounded px-2 text-[0.75rem] font-medium transition-colors",
								layoutMode === "table"
									? "bg-background text-foreground shadow-xs"
									: "text-muted-foreground hover:text-foreground",
							)}
						>
							<Table2 className="size-3" />
							表格
						</button>
					</div>
					<CollapseButton collapsed={collapsed} onClick={() => onCollapsedChange(!collapsed)} />
				</div>
			</CardHeader>
			{!collapsed ? (
				<CardContent className={layoutMode === "cards" ? "pt-0" : "px-0 pt-0"}>
					{safeGroups.length === 0 ? (
						!loading ? (
							<div className="px-6 py-8 text-center text-sm text-muted-foreground">
								暂无近 {windowLabel} 请求数据
							</div>
						) : null
					) : layoutMode === "cards" ? (
						<div className="max-h-[460px] overflow-y-auto pr-0.5">
							<div className="grid grid-cols-1 gap-2 sm:grid-cols-2 lg:grid-cols-3 @min-[1280px]:grid-cols-4">
								{safeGroups.map((g) => {
									const noSample = g.has_sample === false
									const reqs = noSample ? 0 : Math.max(0, g.requests ?? 0)
									const sharePct = reqs > 0 ? Math.max(4, Math.min(100, Math.round((reqs / maxRequests) * 100))) : 0
									const hasErr = !noSample && g.errors > 0
									return (
										<div
											key={`${g.group_id ?? "none"}-${g.group_name}`}
											className={cn(
												"flex min-w-0 flex-col justify-between gap-2 rounded-lg border px-2.5 py-2 transition-colors",
												hasErr
													? "border-danger/30 bg-danger/[0.04]"
													: noSample
														? "border-border/65 bg-muted/15 opacity-80"
														: "border-border/75 bg-background/70 hover:border-brand/40",
											)}
										>
											<div className="flex items-start justify-between gap-2">
												<div className="min-w-0 flex-1">
													<div className="flex items-center gap-1.5">
														<span
															className={cn(
																"size-1.5 shrink-0 rounded-full",
																hasErr ? "bg-danger" : noSample ? "bg-muted-foreground/45" : "bg-success",
															)}
														/>
														<span className="truncate text-xs font-semibold text-foreground" title={g.group_name}>
															{g.group_name}
														</span>
													</div>
													<p className="mt-0.5 truncate pl-3 text-[0.75rem] text-muted-foreground">
														{g.platform || "未标注平台"}
													</p>
												</div>
												<div className="flex shrink-0 flex-col items-end font-mono tabular-nums">
													<span className="text-sm font-bold leading-tight text-foreground">
														{noSample ? "—" : compact(reqs)}
													</span>
													<span
														className={cn(
															"text-[0.75rem] font-medium",
															noSample ? "text-muted-foreground" : hasErr ? "text-danger" : "text-success",
														)}
													>
														{noSample ? "无样本" : `错率 ${percent(g.error_rate)}`}
													</span>
												</div>
											</div>

											<div className="grid grid-cols-4 gap-1 rounded-md bg-muted/35 px-2 py-1 font-mono text-[0.75rem] tabular-nums">
												<div className="min-w-0">
													<p className="text-[0.6875rem] text-muted-foreground">TTFT</p>
													<p className="truncate font-semibold text-foreground">{ms(g.ttft_p50_ms)}</p>
												</div>
												<div className="min-w-0">
													<p className="text-[0.6875rem] text-muted-foreground">缓存读</p>
													<p className="truncate font-semibold text-foreground">{compactShort(g.cache_read_tokens)}</p>
												</div>
												<div className="min-w-0">
													<p className="text-[0.6875rem] text-muted-foreground">非流</p>
													<p className="truncate font-semibold text-foreground">{compact(g.non_stream_requests)}</p>
												</div>
												<div className="min-w-0">
													<p className="text-[0.6875rem] text-muted-foreground">生图</p>
													<p className="truncate font-semibold text-foreground">{compact(g.image_requests)}</p>
												</div>
											</div>

											<div className="h-1 w-full overflow-hidden rounded-full bg-muted/60" aria-hidden="true">
												{sharePct > 0 ? (
													<div
														className={cn("h-full rounded-full", hasErr ? "bg-danger/75" : "bg-brand/75")}
														style={{ width: `${sharePct}%` }}
													/>
												) : null}
											</div>
										</div>
									)
								})}
							</div>
						</div>
					) : (
						<div className="max-h-[420px] overflow-y-auto">
							<Table className="min-w-[780px]">
								<TableHeader className="bg-muted/30">
									<TableRow>
										<TableHead className="min-w-[220px] pl-4">分组</TableHead>
										<TableHead className="w-36">流量热度</TableHead>
										<TableHead className="w-20 text-right">请求</TableHead>
										<TableHead className="w-20 text-right">错误率</TableHead>
										<TableHead className="w-16 text-right">非流</TableHead>
										<TableHead className="w-16 text-right">生图</TableHead>
										<TableHead className="w-24 text-right">TTFT</TableHead>
										<TableHead className="w-28 pr-4 text-right">缓存读</TableHead>
									</TableRow>
								</TableHeader>
								<TableBody>
									{safeGroups.map((g) => {
										const noSample = g.has_sample === false
										const reqs = noSample ? 0 : Math.max(0, g.requests ?? 0)
										const sharePct = reqs > 0 ? Math.max(4, Math.min(100, Math.round((reqs / maxRequests) * 100))) : 0
										return (
											<TableRow key={`${g.group_id ?? "none"}-${g.group_name}`}>
												<TableCell className="pl-4">
													<div className="flex min-w-0 items-center gap-2">
														<span className="truncate font-medium">{g.group_name}</span>
														{g.platform ? (
															<Badge variant="outline" className="shrink-0 px-1.5 py-0 text-[0.75rem] font-normal text-muted-foreground">
																{g.platform}
															</Badge>
														) : null}
													</div>
												</TableCell>
												<TableCell>
													<div className="h-1.5 w-28 overflow-hidden rounded-full bg-muted/60">
														{sharePct > 0 ? (
															<div
																className={cn("h-full rounded-full", g.errors > 0 ? "bg-danger/75" : "bg-brand/75")}
																style={{ width: `${sharePct}%` }}
															/>
														) : null}
													</div>
												</TableCell>
												<TableCell className="text-right font-mono text-xs tabular-nums">
													{noSample ? <span className="text-muted-foreground">无样本</span> : compact(reqs)}
												</TableCell>
												<TableCell className="text-right font-mono text-xs tabular-nums">
													<span className={cn(noSample ? "text-muted-foreground" : g.errors > 0 ? "text-danger font-semibold" : "text-success")}>
														{percent(g.error_rate)}
													</span>
												</TableCell>
												<TableCell className="text-right font-mono text-xs tabular-nums">{compact(g.non_stream_requests)}</TableCell>
												<TableCell className="text-right font-mono text-xs tabular-nums">{compact(g.image_requests)}</TableCell>
												<TableCell className="text-right font-mono text-xs tabular-nums">{ms(g.ttft_p50_ms)}</TableCell>
												<TableCell className="pr-4 text-right font-mono text-xs tabular-nums">{compact(g.cache_read_tokens)}</TableCell>
											</TableRow>
										)
									})}
								</TableBody>
							</Table>
						</div>
					)}
				</CardContent>
			) : null}
		</Card>
	)
})

const ErrorTable = memo(function ErrorTable({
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
	const safeItems = Array.isArray(items) ? items : []
	return (
		<Card className="border border-border bg-background/90 shadow-none">
			<CardHeader className="flex flex-row items-center justify-between gap-3 pb-2">
				<PanelTitle title={title} badge={`${safeItems.length}条`} />
				<CollapseButton collapsed={collapsed} onClick={() => onCollapsedChange(!collapsed)} />
			</CardHeader>
			{!collapsed ? (
				<CardContent>
					<div className="max-h-64 space-y-2 overflow-y-auto pr-1">
						{safeItems.map((e) => {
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
						{safeItems.length === 0 ? (
							<div className="rounded-lg border border-border px-4 py-8 text-center text-sm text-muted-foreground">
								暂无错误
							</div>
						) : null}
					</div>
				</CardContent>
			) : null}
		</Card>
	)
})

const HotAccountPanel = memo(function HotAccountPanel({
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
	const safeItems = useMemo(() => (Array.isArray(items) ? items : []), [items])
	const grouped = useMemo(() => groupAccounts(safeItems, mode), [safeItems, mode])
	const [collapsedSections, setCollapsedSections] = useState<Record<string, boolean>>({})

	function setSectionCollapsed(key: string, next: boolean) {
		setCollapsedSections((current) => ({ ...current, [key]: next }))
	}

	return (
		<Card className="border border-border bg-background/90 shadow-none">
			<CardHeader className="flex flex-col gap-3 pb-2 sm:flex-row sm:items-center sm:justify-between">
				<PanelTitle title="高频/异常账号" badge={`${safeItems.length}个`} />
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
})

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
			<Badge variant="outline" className="shrink-0 border-danger/30 bg-background/60 px-1.5 py-0 text-[0.75rem] text-danger">
				{code ? `HTTP ${code}` : "最近错误"}
			</Badge>
			<span className="shrink-0 text-[0.75rem] text-muted-foreground">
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
              <DialogDescription className="sr-only">展示该异常请求的账号、模型、状态码及完整错误摘要。</DialogDescription>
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
      <p className="text-[0.75rem] text-muted-foreground">{label}</p>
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
    <div className={cn("flex items-center justify-between gap-1.5 rounded-lg border border-border bg-muted/25 px-2.5 py-2", tone === "danger" ? "text-danger" : tone === "warning" ? "text-warning" : tone === "success" ? "text-success" : "text-foreground")}>
      <div className="min-w-0">
        <p className="inline-flex items-center gap-1 text-[0.75rem] text-muted-foreground">
          <Icon className="size-3 shrink-0" />
          <span className="truncate">{label}</span>
        </p>
        <p className="mt-1 truncate font-mono text-sm font-bold leading-tight tabular-nums">{valueText}</p>
      </div>
      <div className="relative flex size-8 shrink-0 items-center justify-center">
        <svg className="size-8 -rotate-90" viewBox="0 0 36 36" aria-hidden="true">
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
        <span className="absolute font-mono text-[0.6875rem] font-semibold text-foreground">{Math.round(safePct)}</span>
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
    <div className={cn("flex flex-col justify-center rounded-lg border border-border bg-muted/25 px-2.5 py-2", textClass)}>
      <p className="inline-flex items-center gap-1 text-[0.75rem] text-muted-foreground">
        {Icon ? <Icon className="size-3 shrink-0" /> : null}
        <span className="truncate">{label}</span>
      </p>
      <p className="mt-1 truncate font-mono text-sm font-bold leading-tight tabular-nums">{value}</p>
      {hint ? <p className="mt-0.5 truncate text-[0.75rem] text-muted-foreground">{hint}</p> : null}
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

function groupAccounts(items: OHLaoHotAccount[] | null | undefined, mode: GroupMode) {
  const safeItems = Array.isArray(items) ? items : []
  const map = new Map<string, OHLaoHotAccount[]>()
  for (const item of safeItems) {
    const groups = Array.isArray(item.groups) ? item.groups : []
    const channels = Array.isArray(item.channels) ? item.channels : []
    const keys = mode === "group"
      ? (groups.length > 0 ? groups : ["未分组"])
      : (channels.length > 0 ? channels : [item.platform || "未知渠道"])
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

function labelList(values: string[] | null | undefined, fallback: string) {
  const list = Array.isArray(values) ? values : []
  return list.length > 0 ? list.join(" / ") : fallback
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

function compactShort(value?: number | null) {
  if (value == null || !Number.isFinite(value)) return "0"
  if (Math.abs(value) >= 1_000_000) return `${(value / 1_000_000).toFixed(2)}M`
  if (Math.abs(value) >= 10_000) return `${(value / 1_000).toFixed(1)}k`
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

function NewAPIRuntimeWorkspace({ site }: { site: OwnedSite }) {
  const snapshot = useOwnedSiteNewAPIInstanceSnapshot(site.id, true)
  const refresh = useTriggerRefresh()
  const data = snapshot.data
  const isBusy = snapshot.loading || snapshot.fetching

  function handleRefresh() {
    refresh()
    snapshot.refetch()
  }

  if (snapshot.loading && !data) {
    return (
      <InstanceDataNotice
        title={`正在读取 ${site.name} 运行数据`}
        detail="正在连接 NewAPI 独立实例接口获取今日请求与渠道状态。"
      />
    )
  }

  if (snapshot.error && !data) {
    return <InstanceDataNotice title={`${site.name} 实时监控不可用`} detail={snapshot.error} />
  }

  if (!data) {
    return <InstanceDataNotice title={`${site.name} 暂无监控数据`} detail="尚未获取到 NewAPI 实例快照。" />
  }

  const summary = data.summary
  const recent = data.recent_usage ?? []
  const channels = data.channels ?? []
  const todayRequests = Math.max(0, summary.today_requests)
  const todayErrors = Math.min(todayRequests, Math.max(0, summary.today_errors))
  const todaySuccess = Math.max(0, todayRequests - todayErrors)
  const successRatePct = todayRequests > 0 ? Math.max(0, Math.min(100, (todaySuccess / todayRequests) * 100)) : 100
  const streamCount = recent.filter((item) => item.stream).length
  const nonStreamCount = Math.max(0, recent.length - streamCount)
  const activeTimed = channels.filter((ch) => ch.status === 1 && ch.response_time > 0)
  const avgResponseMs =
    activeTimed.length > 0
      ? activeTimed.reduce((acc, ch) => acc + ch.response_time, 0) / activeTimed.length
      : recent.length > 0
        ? recent.reduce((acc, item) => acc + Math.max(0, item.duration_ms), 0) / recent.length
        : 0

  return (
    <div className="space-y-3">
      <div className="ops-surface flex flex-col gap-2 rounded-lg border px-3 py-2 lg:flex-row lg:items-center lg:justify-between">
        <div className="flex flex-wrap items-center gap-2 text-xs">
          <span className="font-semibold text-foreground">{data.site_name || site.name}</span>
          <Badge variant="outline" className="border-brand/30 bg-brand/10 text-brand">
            NewAPI 独立实例
          </Badge>
          <span className="text-muted-foreground">
            {summary.active_channels}/{summary.channels} 渠道启用 · {compact(summary.active_customers)} 活跃客户
          </span>
        </div>
        <div className="flex flex-wrap items-center gap-2">
          <Button
            type="button"
            variant="outline"
            size="sm"
            className="h-7 gap-1 px-2 text-xs"
            onClick={handleRefresh}
            aria-busy={isBusy}
          >
            <RefreshCw className={cn("size-3.5", isBusy && "animate-spin")} />
            {isBusy ? "刷新中" : "刷新"}
          </Button>
          <span className="text-[0.75rem] text-muted-foreground tabular-nums">{timeOnly(data.generated_at)}</span>
          <SourceBadge connected={data.source?.connected} error={data.source?.error} platformLabel="NewAPI" />
        </div>
      </div>

      <div className="grid grid-cols-2 gap-2 sm:grid-cols-4 @min-[1200px]:grid-cols-8">
        <MetricCard
          icon={Activity}
          label="今日请求"
          value={compact(todayRequests)}
          hint={recent.length > 0 ? `流式 ${streamCount} / 非流 ${nonStreamCount}` : "NewAPI 今日累计"}
        />
        <MetricCard
          icon={CheckCircle2}
          label="今日成功率"
          value={todayRequests > 0 ? `${successRatePct.toFixed(1)}%` : "100%"}
          hint={`成功 ${compact(todaySuccess)} · 异常 ${compact(todayErrors)}`}
          tone={todayErrors > 0 && successRatePct < 95 ? "warning" : "success"}
        />
        <MetricCard
          icon={Server}
          label="启用渠道"
          value={`${compact(summary.active_channels)} / ${compact(summary.channels)}`}
          hint={`平均响应 ${avgResponseMs > 0 ? ms(avgResponseMs) : "-"}`}
        />
        <MetricCard
          icon={CircleDollarSign}
          label="今日扣费"
          value={money(summary.today_revenue)}
          hint="NewAPI 今日账本"
        />
        <MetricCard
          icon={Users}
          label="客户总数"
          value={compact(summary.customers)}
          hint={`活跃 ${compact(summary.active_customers)}`}
        />
        <MetricCard
          icon={Activity}
          label="活跃客户"
          value={compact(summary.active_customers)}
          hint="今日产生调用"
        />
        <MetricCard
          icon={KeyRound}
          label="有效令牌"
          value={compact(summary.tokens)}
          hint="已启用 API Key"
        />
        <MetricCard
          icon={Timer}
          label="平均响应"
          value={avgResponseMs > 0 ? ms(avgResponseMs) : "-"}
          hint="活跃通道均值"
        />
      </div>

      <div className="grid grid-cols-1 items-stretch gap-3 xl:grid-cols-2">
        <Card className="ops-surface flex h-full flex-col border shadow-none">
          <CardHeader className="flex flex-row items-center justify-between gap-3 pb-2">
            <PanelTitle icon={Gauge} title="NewAPI 运维监控数据" badge="今日实时" />
          </CardHeader>
          <CardContent className="flex flex-1 flex-col gap-3">
            <OpsHealthDonutChart
              centerValue={todayRequests > 0 ? `${successRatePct.toFixed(1)}%` : "—"}
              centerLabel="今日成功率"
              slices={[
                { name: "成功调用", value: todaySuccess, color: "#10b981" },
                { name: "异常调用", value: todayErrors, color: "#ef4444" },
              ]}
            />

            <div className="flex flex-1 flex-col rounded-lg border border-border/75 bg-muted/15 p-3">
              <div className="mb-2 flex items-center justify-between text-xs">
                <span className="font-medium text-foreground">近期调用抽样</span>
                <span className="text-muted-foreground tabular-nums">
                  {recent.length > 0 ? `近 ${recent.length} 条 · 流式 ${streamCount}` : "暂无调用"}
                </span>
              </div>
              {recent.length === 0 ? (
                <div className="flex flex-1 items-center justify-center py-4 text-xs text-muted-foreground">
                  暂无近期调用记录
                </div>
              ) : (
                <div className="space-y-1.5">
                  {recent.slice(0, 6).map((item) => (
                    <div
                      key={item.id}
                      className="flex min-w-0 items-center justify-between gap-2 rounded-md border border-border/70 bg-background/65 px-2.5 py-1.5 text-xs"
                    >
                      <div className="min-w-0 flex-1">
                        <p className="truncate font-medium text-foreground">
                          {item.username || "-"} · {item.model || "-"}
                        </p>
                        <p className="truncate text-[0.75rem] text-muted-foreground">
                          {item.channel_name || "-"} ·{" "}
                          {Number.isFinite(item.created_at) && item.created_at > 0
                            ? relativeTime(new Date(item.created_at * 1000).toISOString())
                            : "—"}
                        </p>
                      </div>
                      <div className="shrink-0 text-right tabular-nums">
                        <p className="font-medium text-foreground">{money(item.amount)}</p>
                        <p className="text-[0.75rem] text-muted-foreground">
                          {item.duration_ms > 0 ? ms(item.duration_ms) : "-"} · {item.stream ? "流式" : "非流"}
                        </p>
                      </div>
                    </div>
                  ))}
                </div>
              )}
            </div>
          </CardContent>
        </Card>

        <Card className="ops-surface flex h-full flex-col border shadow-none">
          <CardHeader className="flex flex-row items-center justify-between gap-3 pb-2">
            <PanelTitle icon={Server} title="NewAPI 渠道运行状态" badge={`${summary.active_channels}/${summary.channels} 启用`} />
          </CardHeader>
          <CardContent className="flex flex-1 flex-col gap-3">
            {channels.length === 0 ? (
              <div className="flex flex-1 items-center justify-center rounded-lg border border-dashed border-border/70 py-8 text-xs text-muted-foreground">
                该 NewAPI 实例暂无已配置渠道
              </div>
            ) : (
              <div className="grid grid-cols-1 gap-2 sm:grid-cols-2">
                {channels.map((ch) => {
                  const enabled = ch.status === 1
                  const modelCount = ch.models
                    ? ch.models
                        .split(",")
                        .map((item) => item.trim())
                        .filter(Boolean).length
                    : 0
                  return (
                    <div
                      key={ch.id}
                      className={cn(
                        "flex min-w-0 flex-col justify-between gap-1.5 rounded-lg border px-3 py-2 text-xs",
                        enabled ? "ops-card-breathe-success border-border bg-background/65" : "border-border/70 bg-muted/20",
                      )}
                    >
                      <div className="flex items-center justify-between gap-2">
                        <span className="truncate font-medium text-foreground">{ch.name || `#${ch.id}`}</span>
                        <Badge
                          variant="outline"
                          className={cn(
                            "shrink-0 px-1.5 py-0 text-[0.75rem]",
                            enabled ? "border-success/30 text-success" : "border-danger/30 text-danger",
                          )}
                        >
                          {enabled ? "启用" : "停用"}
                        </Badge>
                      </div>
                      <div className="flex items-center justify-between gap-2 text-[0.75rem] text-muted-foreground tabular-nums">
                        <span>余额 {money(ch.balance)}</span>
                        <span>
                          {ch.response_time > 0 ? ms(ch.response_time) : "-"}
                          {modelCount > 0 ? ` · ${modelCount} 模型` : ""}
                        </span>
                      </div>
                    </div>
                  )
                })}
              </div>
            )}
          </CardContent>
        </Card>
      </div>
    </div>
  )
}

function parseSelectedSiteID(value: string) {
  if (!value.startsWith("site:")) return null
  const id = Number(value.slice(5))
  return Number.isInteger(id) && id > 0 ? id : null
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
