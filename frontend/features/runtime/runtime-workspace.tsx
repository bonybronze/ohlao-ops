import { useCallback, useMemo, useState } from "react"
import { Navigate, useNavigate, useSearchParams } from "react-router-dom"
import {
  Activity,
  AlertTriangle,
  ArrowLeftRight,
  Clock3,
  Coins,
  Database,
  Gauge,
  Timer,
  Zap,
} from "lucide-react"
import { DateRangePickerPopover, shanghaiToday } from "@/components/ui/date-picker"
import { TargetCountdown } from "@/components/ui/countdown-timer"
import { PageHeader } from "@/components/ui/page-header"
import { RouteViewTabs } from "@/components/ui/route-view-tabs"
import { Segmented } from "@/components/ui/segmented"
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select"
import { ErrorIgnoreChips } from "@/entities/runtime/error-ignore-chips"
import { InstanceDataNotice } from "@/entities/workspace/instance-data-notice"
import { Sub2APIRequiredNotice } from "@/entities/workspace/sub2api-required-notice"
import { ErrorFingerprintCard, RuntimeTrafficTrendChart } from "@/components/charts/runtime-charts"
import { useIgnoredErrorClasses } from "@/lib/error-ignore-filter"
import { useOpsWorkspace } from "@/lib/ops-workspace-context"
import { usePageCommands, type PageContextCommand } from "@/lib/page-context-actions"
import {
  useOHLaoOfficialTelemetry,
  useOHLaoRuntimeHotState,
  useOHLaoRuntimeSnapshot,
  useOwnedSites,
  useSystemCapabilities,
} from "@/lib/queries"
import { OfficialStatusStrip } from "@/entities/runtime"
import { useAutoRefreshInterval } from "@/lib/use-auto-refresh-interval"
import { useManualRefresh } from "@/lib/use-manual-refresh"
import type {
  OHLaoErrorFingerprint,
  OHLaoErrorLog,
  OHLaoHotAccount,
  OHLaoJobHeartbeat,
  OHLaoRuntimeTimelinePoint,
} from "@/lib/api-types"
import { NewAPIRuntimeWorkspace } from "@/features/runtime/newapi-runtime-workspace"
import { Sub2AccountHealthPanel } from "@/features/runtime/sub2-account-health-panel"
import { resolveActiveNewAPISite } from "@/entities/workspace"
import {
  ErrorDetailDialog,
  ErrorTable,
  GroupTable,
  HeartbeatMatrixPanel,
  HotAccountPanel,
  OpsPanel,
  RuntimeCompactPanel,
  RuntimeHotStatePanel,
} from "@/features/runtime/runtime-panels"
import {
  compact,
  decimal,
  MetricCard,
  ms,
  parseSelectedSiteID,
  percent,
  REFRESH_INTERVALS,
  SourceBadge,
  StatusStrip,
  timeOnly,
  WINDOWS,
  type GroupMode,
  type RefreshIntervalKey,
  type RuntimeWindowKey,
} from "@/features/runtime/shared"

export { GroupTable, HeartbeatMatrixPanel }

const EMPTY_TIMELINE: OHLaoRuntimeTimelinePoint[] = []
const EMPTY_FINGERPRINTS: OHLaoErrorFingerprint[] = []
const EMPTY_HEARTBEATS: OHLaoJobHeartbeat[] = []
const EMPTY_GROUPS: NonNullable<ReturnType<typeof useOHLaoRuntimeSnapshot>["data"]>["groups"] = []
const EMPTY_HOT_ACCOUNTS: OHLaoHotAccount[] = []
const EMPTY_ERRORS: OHLaoErrorLog[] = []

export function RuntimeWorkspace({ view = "overview" }: { view?: "overview" | "alerts" } = {}) {
  const navigate = useNavigate()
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
  const { selected: ignoredErrors, queryValue: ignoreErrorsQuery, toggleClass, resetDefaults } = useIgnoredErrorClasses()
  const runtimeEnabled = isMainInstance && !schedulerView && sub2Connected
  const snapshot = useOHLaoRuntimeSnapshot(windowKey, false, runtimeEnabled, ignoreErrorsQuery, customStart, customEnd)
  const hotState = useOHLaoRuntimeHotState(windowKey === "7d" || windowKey === "custom" ? "24h" : windowKey, false, runtimeEnabled)
  const officialWindow = windowKey === "24h" || windowKey === "7d" || windowKey === "custom" ? "24h" : windowKey === "6h" ? "6h" : "1h"
  const officialTelemetry = useOHLaoOfficialTelemetry(officialWindow, runtimeEnabled)
  const data = snapshot.data
  const pool = data?.account_pool
  const traffic = data?.traffic
  const ops = data?.ops
  const server = data?.server
  const windowLabel = data?.window?.label ?? WINDOWS.find((item) => item.key === windowKey)?.label ?? "5分钟"
  const windowPrefixLabel = windowKey === "custom" ? windowLabel : `近 ${windowLabel}`
  const [errorDetail, setErrorDetail] = useState<OHLaoErrorLog | null>(null)
  const [groupMode, setGroupMode] = useState<GroupMode>("group")
  const [collapsed, setCollapsed] = useState<Record<string, boolean>>({
    hotAccounts: true,
  })
  const refreshInterval = REFRESH_INTERVALS.find((item) => item.key === refreshIntervalKey) ?? REFRESH_INTERVALS[2]
  const lastRefreshTime = data?.generated_at ?? null

  const { nextRefreshAt, resetTimer } = useAutoRefreshInterval({
    enabled: runtimeEnabled,
    intervalMs: refreshInterval.ms,
    onTick: () => Promise.all([snapshot.refetch(), hotState.refetch()]),
  })

  const { refreshing: manualRefreshing, triggerRefresh } = useManualRefresh({
    onRefresh: async () => {
      if (schedulerView) return
      await Promise.all([snapshot.forceRefetch(), hotState.forceRefetch()])
      resetTimer()
    },
    loading: snapshot.loading || hotState.loading || snapshot.fetching || hotState.fetching,
    successMessage: "实时监控已刷新",
    errorMessage: "实时监控刷新失败",
  })

  const runtimePageCommands = useMemo<PageContextCommand[]>(
    () =>
      runtimeEnabled
        ? [
            {
              id: "runtime-refresh",
              title: "立即强制刷新实时运行快照",
              subtitle: "绕过进程缓存重新采样流量、延迟与热态",
              keywords: "refresh runtime 刷新 实时 运行 监控",
              icon: Activity,
              action: () => void triggerRefresh(),
            },
            {
              id: "runtime-window-1m",
              title: "切换为近 1 分钟高敏监控窗口",
              subtitle: "实时排查突发报错、排队与延迟尖刺",
              keywords: "1m window 窗口 高敏 1分钟",
              icon: Clock3,
              action: () => setWindowKey("1m"),
            },
            {
              id: "runtime-window-24h",
              title: "切换为近 24 小时全景窗口",
              subtitle: "对照全天流量趋势、Token 消耗与账号切换",
              keywords: "24h window 窗口 24小时 全天",
              icon: Clock3,
              action: () => setWindowKey("24h"),
            },
            {
              id: "runtime-toggle-view",
              title: view === "overview" ? "前往异常与热态诊断视图" : "返回实时运行总览",
              subtitle: view === "overview" ? "查看报错指纹聚合与高负载热点账号" : "查看实时流量曲线与全局指标",
              keywords: "alerts overview 异常 热态 总览 错误",
              icon: AlertTriangle,
              action: () => navigate(view === "overview" ? "/runtime/alerts" : "/runtime"),
            },
          ]
        : [],
    [runtimeEnabled, triggerRefresh, view, navigate],
  )
  usePageCommands("runtime-page", runtimePageCommands)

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

  const activeNewAPISite = resolveActiveNewAPISite(isMainInstance, selectedInstanceID, ownedSites.data, capabilities.data)
  if (activeNewAPISite) {
    return <NewAPIRuntimeWorkspace site={activeNewAPISite} view={view} />
  }

  if (!isMainInstance) {
    if (selectedSite && ["newapi", "oneapi", "veloera"].includes(String(selectedSite.site_kind || "").toLowerCase())) {
      return <NewAPIRuntimeWorkspace site={selectedSite} view={view} />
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
    <div className="space-y-4">
      <PageHeader
        icon={<Activity className="size-4" />}
        title={view === "alerts" ? "异常与热态" : "实时监控"}
        filters={
          <>
            <RouteViewTabs
              ariaLabel="实时监控视图切换"
              activePath={view === "alerts" ? "/runtime/alerts" : "/runtime"}
              items={[
                { to: "/runtime", label: "运行总览", icon: Activity },
                { to: "/runtime/alerts", label: "异常与热态", icon: AlertTriangle },
              ]}
            />
            <Segmented
              ariaLabel="监控时间窗口"
              value={windowKey}
              onValueChange={setWindowKey}
              options={WINDOWS.map((item) => ({ value: item.key, label: item.label }))}
              primaryValues={["5m", "1h", "24h"]}
            />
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
          </>
        }
        status={
          <>
            <Select value={refreshIntervalKey} onValueChange={(value) => setRefreshIntervalKey(value as RefreshIntervalKey)}>
              <SelectTrigger size="sm" className="h-7 w-auto min-w-[82px] gap-1.5 px-2.5 text-xs">
                <Clock3 className="size-3 shrink-0 text-muted-foreground" />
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
            <span className="tabular-nums">{timeOnly(lastRefreshTime)}</span>
            <TargetCountdown targetMs={refreshInterval.ms > 0 ? nextRefreshAt : null} idleLabel="自动关" />
            <SourceBadge connected={data?.source?.connected} error={data?.source?.error} />
          </>
        }
        onRefresh={() => void triggerRefresh()}
        refreshing={manualRefreshing}
      />

      <div className="space-y-2">
        <div className="ops-surface flex flex-wrap items-center justify-between gap-2 ops-panel-radius border px-3 py-2">
          <StatusStrip server={server} />
          <ErrorIgnoreChips
            selected={ignoredErrors}
            onToggle={toggleClass}
            onReset={resetDefaults}
            ignoredCount={traffic?.ignored_errors}
          />
        </div>

        <OfficialStatusStrip
          items={officialTelemetry.data?.official_status}
          guardActiveVendors={officialTelemetry.data?.guard_active_vendors}
          loading={officialTelemetry.loading}
          compact
        />
      </div>

      {/* Hero SLA 3 卡（错误率 / TTFT / 可用账号）+ 紧凑次级指标条 */}
      <div className="space-y-2.5">
        <div className="grid grid-cols-1 gap-2.5 sm:grid-cols-3">
          <MetricCard
            icon={AlertTriangle}
            label={`${windowPrefixLabel} 错误率`}
            value={percent(traffic?.error_rate)}
            hint={`有效 ${compact(traffic?.errors)} · 已滤 ${compact(traffic?.ignored_errors)}`}
            tone={(traffic?.errors ?? 0) > 0 ? "danger" : "success"}
            title={view === "overview" ? "点击前往异常与热态视图排查报错指纹" : "当前位于异常与热态诊断视图"}
            active={view === "alerts"}
            onClick={view === "overview" ? () => navigate("/runtime/alerts") : undefined}
          />
          <MetricCard
            icon={Timer}
            label="首 token (TTFT)"
            value={ms(traffic?.ttft_p50_ms)}
            hint={`P90 ${ms(traffic?.ttft_p90_ms)} · 样本 ${compact(ops?.samples)}`}
          />
          <MetricCard
            icon={Database}
            label="可用账号"
            value={compact(pool?.schedulable)}
            hint={`关 ${compact(pool?.unschedulable)} · 冷 ${compact(pool?.cooling)}`}
            tone={(pool?.cooling ?? 0) > 0 ? "warning" : "success"}
            title="点击前往分组运营查看号池开启与冷却状态"
            onClick={() => navigate("/scheduler")}
          />
        </div>

        <div className="ops-surface grid grid-cols-2 divide-x divide-y divide-border/65 overflow-hidden ops-panel-radius border sm:grid-cols-5 sm:divide-y-0">
          <div className="px-3.5 py-2">
            <p className="inline-flex items-center gap-1.5 ops-text-2xs text-muted-foreground">
              <Activity className="size-3 shrink-0" />
              <span>{windowPrefixLabel} 请求</span>
            </p>
            <p className="mt-1 font-mono text-sm font-semibold leading-tight text-foreground tabular-nums">
              {compact(traffic?.requests)}
            </p>
            <p className="mt-0.5 truncate ops-text-2xs text-muted-foreground">
              流式 {compact(traffic?.stream)} · 非流 {compact(traffic?.non_stream)}
            </p>
          </div>
          <div className="px-3.5 py-2">
            <p className="inline-flex items-center gap-1.5 ops-text-2xs text-muted-foreground">
              <Gauge className="size-3 shrink-0" />
              <span>平均 QPS</span>
            </p>
            <p className="mt-1 font-mono text-sm font-semibold leading-tight text-foreground tabular-nums">
              {decimal(ops?.avg_qps, 2)}
            </p>
            <p className="mt-0.5 truncate ops-text-2xs text-muted-foreground">
              峰值 {decimal(ops?.max_qps, 2)}
            </p>
          </div>
          <div className="px-3.5 py-2">
            <p className="inline-flex items-center gap-1.5 ops-text-2xs text-muted-foreground">
              <Zap className="size-3 shrink-0" />
              <span>平均 TPS</span>
            </p>
            <p className="mt-1 font-mono text-sm font-semibold leading-tight text-foreground tabular-nums">
              {compact(ops?.avg_tps)}
            </p>
            <p className="mt-0.5 truncate ops-text-2xs text-muted-foreground">每秒输出 Token</p>
          </div>
          <button
            type="button"
            title="点击前往经营分析核对 Token 收入与毛利"
            onClick={() => navigate("/analysis")}
            className="cursor-pointer px-3.5 py-2 text-left transition-colors hover:bg-[var(--ops-state-hover)]"
          >
            <p className="inline-flex items-center gap-1.5 ops-text-2xs text-muted-foreground">
              <Coins className="size-3 shrink-0" />
              <span>窗口 Token</span>
            </p>
            <p className="mt-1 font-mono text-sm font-semibold leading-tight text-foreground tabular-nums">
              {compact(ops?.token_consumed)}
            </p>
            <p className="mt-0.5 truncate ops-text-2xs text-muted-foreground">近 {windowLabel} 消耗</p>
          </button>
          <button
            type="button"
            title="点击前往分组运营检查切号与故障转移记录"
            onClick={() => navigate("/scheduler")}
            className="col-span-2 cursor-pointer px-3.5 py-2 text-left transition-colors hover:bg-[var(--ops-state-hover)] sm:col-span-1"
          >
            <p className="inline-flex items-center gap-1.5 ops-text-2xs text-muted-foreground">
              <ArrowLeftRight className="size-3 shrink-0" />
              <span>账号切换</span>
            </p>
            <p
              className={
                (ops?.account_switch_count ?? 0) > 0
                  ? "mt-1 font-mono text-sm font-semibold leading-tight text-warning tabular-nums"
                  : "mt-1 font-mono text-sm font-semibold leading-tight text-foreground tabular-nums"
              }
            >
              {compact(ops?.account_switch_count)}
            </p>
            <p className="mt-0.5 truncate ops-text-2xs text-muted-foreground">近 {windowLabel} 切号</p>
          </button>
        </div>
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
          <Sub2AccountHealthPanel />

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

      {(() => {
        const errorsList = data?.errors ?? EMPTY_ERRORS
        const errIndex = errorDetail ? errorsList.findIndex((item) => item.id === errorDetail.id) : -1
        return (
          <ErrorDetailDialog
            error={errorDetail}
            onOpenChange={(open) => !open && setErrorDetail(null)}
            pager={
              errorDetail && errIndex >= 0
                ? {
                    current: errIndex + 1,
                    total: errorsList.length,
                    prevLabel: "上一条",
                    nextLabel: "下一条",
                    hasPrev: errIndex > 0,
                    hasNext: errIndex < errorsList.length - 1,
                  }
                : undefined
            }
            onPrev={() => {
              if (errIndex > 0) setErrorDetail(errorsList[errIndex - 1])
            }}
            onNext={() => {
              if (errIndex >= 0 && errIndex < errorsList.length - 1) setErrorDetail(errorsList[errIndex + 1])
            }}
          />
        )
      })()}
    </div>
  )
}

export default function RuntimePage() {
  return <RuntimeWorkspace view="overview" />
}
