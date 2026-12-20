"use client"

import { memo, useMemo, useState } from "react"
import { UiBulletBar } from "@ai-design-system/react/core"
import {
  Activity,
  Bot,
  ChevronDown,
  Cpu,
  Database,
  Gauge,
  HardDrive,
  Layers3,
  LayoutGrid,
  Network,
  Server,
  Table2,
} from "lucide-react"
import { Badge } from "@/components/ui/badge"
import { Card, CardContent, CardHeader } from "@/components/ui/card"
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
import { Segmented } from "@/components/ui/segmented"
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table"
import { OpsHealthDonutChart, OpsLatencyBarChart, ResourceMixPiePair } from "@/components/charts/runtime-charts"
import { dateTime, relativeTime } from "@/lib/format"
import { useOHLaoRuntimeSnapshot } from "@/lib/queries"
import { cn } from "@/lib/utils"
import type {
  OHLaoErrorLog,
  OHLaoHotAccount,
  OHLaoJobHeartbeat,
  OHLaoOpsStats,
  OHLaoRuntimeHotStateItem,
  OHLaoRuntimeHotStateSnapshot,
  OHLaoServerStatus,
} from "@/lib/api-types"
import {
  CollapseButton,
  compact,
  compactErrorMessage,
  compactShort,
  decimal,
  errorCodeFromMessage,
  errorStatusLabel,
  groupAccounts,
  jobName,
  labelList,
  MiniStat,
  ms,
  PanelTitle,
  percent,
  ResourceRingGaugeCard,
  SplitRow,
  timeOnly,
  toneText,
  tps,
  type GroupMode,
} from "@/features/runtime/shared"

export const OpsPanel = memo(function OpsPanel({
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
      { name: "成功调用", value: successCount, color: "var(--success)" },
      { name: "上游 429", value: count429, color: "var(--warning)" },
      { name: "上游 529", value: count529, color: "var(--chart-1)" },
      { name: "业务限流", value: countBizLimit, color: "var(--muted-foreground)" },
      { name: "上游其他错误", value: otherUpstreamErr, color: "var(--danger)" },
    ],
    [successCount, count429, count529, countBizLimit, otherUpstreamErr],
  )

  return (
    <Card className={cn("ops-surface flex flex-col rounded-[var(--ui-panel-radius)] border shadow-none", collapsed ? "self-start" : "h-full")}>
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

export const RuntimeHotStatePanel = memo(function RuntimeHotStatePanel({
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
    <Card className="ops-surface rounded-[var(--ui-panel-radius)] border shadow-none">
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
          <TableHeader className="bg-muted/35">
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

export const RuntimeCompactPanel = memo(function RuntimeCompactPanel({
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
    <Card className={cn("ops-surface flex flex-col rounded-[var(--ui-panel-radius)] border shadow-none", collapsed ? "self-start" : "h-full")}>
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
    <div className="flex flex-1 flex-col gap-3 rounded-[var(--ui-radius)] border border-border/75 bg-muted/15 p-3">
      <div className="flex flex-wrap items-center justify-between gap-2 text-xs">
        <span className="inline-flex items-center gap-1.5 font-medium text-foreground">
          <Bot className="size-3.5 text-brand" />
          <span>守护任务心跳</span>
          {items.length > 0 ? (
            <Badge variant={failedCount > 0 ? "danger" : "success"} className="px-2 py-[1px]">
              <span
                className={cn(
                  "size-1.5 shrink-0 rounded-full",
                  failedCount > 0
                    ? "bg-danger shadow-[0_0_0_2px_color-mix(in_srgb,var(--danger)_22%,transparent)]"
                    : "bg-emerald-500 shadow-[0_0_0_2px_rgba(16,185,129,0.22)] dark:bg-emerald-400",
                )}
                aria-hidden="true"
              />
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
        <div className="flex flex-1 items-center justify-center rounded-md border border-dashed border-border/70 py-6 text-xs text-muted-foreground">
          暂无任务心跳
        </div>
      ) : (
        <div className="grid flex-1 auto-rows-fr grid-cols-1 gap-2 sm:grid-cols-2 2xl:grid-cols-3">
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
                  "flex min-w-0 flex-col justify-between gap-1.5 rounded-[var(--ui-radius)] border px-3 py-2.5",
                  failed ? "border-danger/35 bg-danger/5" : "border-border/70 bg-background/70",
                )}
              >
                <div className="flex min-w-0 items-center justify-between gap-2">
                  <span className="flex min-w-0 items-center gap-1.5">
                    <span
                      className={cn(
                        "size-1.5 shrink-0 rounded-full",
                        failed
                          ? "bg-danger shadow-[0_0_0_2.5px_color-mix(in_srgb,var(--danger)_20%,transparent)]"
                          : "bg-emerald-500 shadow-[0_0_0_2.5px_rgba(16,185,129,0.20)]",
                      )}
                    />
                    <span className="truncate text-xs font-medium text-foreground">{jobName(item.job_name)}</span>
                  </span>
                  <span
                    className={cn(
                      "shrink-0 font-mono text-[10.5px] tabular-nums",
                      failed ? "text-danger" : "text-emerald-600 dark:text-emerald-400",
                    )}
                  >
                    {failed ? "异常" : ms(item.last_duration_ms)}
                  </span>
                </div>
                <p
                  className={cn(
                    "truncate font-mono text-[11px] tabular-nums",
                    failed ? "text-danger" : "text-muted-foreground",
                  )}
                >
                  {failed ? statusText : `最近执行 · ${timeLabel}`}
                </p>
              </div>
            )
          })}

          {server ? (
            <div
              className={cn(
                "flex min-w-0 flex-col justify-between gap-1.5 rounded-[var(--ui-radius)] border px-3 py-2.5",
                dbHealthy ? "border-border/70 bg-background/70" : "border-danger/35 bg-danger/5",
              )}
            >
              <div className="flex min-w-0 items-center justify-between gap-2">
                <span className="flex min-w-0 items-center gap-1.5">
                  <span
                    className={cn(
                      "size-1.5 shrink-0 rounded-full",
                      dbHealthy
                        ? "bg-emerald-500 shadow-[0_0_0_2.5px_rgba(16,185,129,0.20)]"
                        : "bg-danger shadow-[0_0_0_2.5px_color-mix(in_srgb,var(--danger)_20%,transparent)]",
                    )}
                  />
                  <span className="truncate text-xs font-medium text-foreground">并发队列 / PG</span>
                </span>
                <span
                  className={cn(
                    "shrink-0 font-mono text-[10.5px] tabular-nums",
                    dbHealthy ? "text-emerald-600 dark:text-emerald-400" : "text-danger",
                  )}
                >
                  {dbHealthy ? "健康" : "异常"}
                </span>
              </div>
              <p
                className={cn(
                  "truncate font-mono text-[11px] tabular-nums",
                  dbHealthy ? "text-muted-foreground" : "text-danger",
                )}
              >
                {dbHealthy ? `队列 ${compact(server.concurrency_queue_depth)} · 活跃 ${compact(dbActive)}` : "PG 异常"}
              </p>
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
    <Card className="ops-surface h-full rounded-[var(--ui-panel-radius)] border shadow-none">
      <CardHeader className="flex flex-row flex-wrap items-center justify-between gap-2 pb-2">
        <PanelTitle icon={Layers3} title="分组运行态" badge={`${safeGroups.length}组 · ${activeCount}活跃`} />
        <div className="flex items-center gap-1.5">
          <Segmented
            ariaLabel="分组运行态视图"
            value={layoutMode}
            onValueChange={setLayoutMode}
            options={[
              { value: "cards", label: "卡片", icon: <LayoutGrid className="size-3" /> },
              { value: "table", label: "表格", icon: <Table2 className="size-3" /> },
            ]}
          />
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

                      <div className="h-[3px] w-full overflow-hidden rounded-full bg-muted/55" aria-hidden="true">
                        {sharePct > 0 ? (
                          <div
                            className={cn("h-full rounded-full transition-[width] duration-300 ease-out", hasErr ? "bg-danger/80" : "bg-brand/80")}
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
              <Table className="w-full min-w-[840px] table-fixed" ariaLabel="分组实时流量与错误率表">
                <colgroup>
                  <col className="w-[24%]" />
                  <col className="w-[16%]" />
                  <col className="w-[10%]" />
                  <col className="w-[10%]" />
                  <col className="w-[9%]" />
                  <col className="w-[9%]" />
                  <col className="w-[11%]" />
                  <col className="w-[11%]" />
                </colgroup>
                <TableHeader className="bg-muted/35">
                  <TableRow>
                    <TableHead className="pl-4">分组</TableHead>
                    <TableHead>流量热度</TableHead>
                    <TableHead className="text-right">请求</TableHead>
                    <TableHead className="text-right">错误率</TableHead>
                    <TableHead className="text-right">非流</TableHead>
                    <TableHead className="text-right">生图</TableHead>
                    <TableHead className="text-right">TTFT</TableHead>
                    <TableHead className="pr-4 text-right">缓存读</TableHead>
                  </TableRow>
                </TableHeader>
                <TableBody>
                  {safeGroups.map((g) => {
                    const noSample = g.has_sample === false
                    const reqs = noSample ? 0 : Math.max(0, g.requests ?? 0)
                    return (
                      <TableRow key={`${g.group_id ?? "none"}-${g.group_name}`}>
                        <TableCell className="pl-4">
                          <div className="flex min-w-0 items-center gap-2">
                            <span className="truncate text-sm font-medium text-foreground" title={g.group_name}>{g.group_name}</span>
                            {g.platform ? (
                              <Badge variant="outline" className="shrink-0 px-1.5 py-0.5 text-xs font-normal text-muted-foreground">
                                {g.platform}
                              </Badge>
                            ) : null}
                          </div>
                        </TableCell>
                        <TableCell>
                          <UiBulletBar
                            label={`${g.group_name} 流量占比`}
                            value={reqs}
                            max={maxRequests}
                            formattedValue=""
                            tone={g.errors > 0 ? "danger" : "accent"}
                            compact
                            className="max-w-36 gap-0 [&_.ui-bullet-head]:sr-only [&_.ui-bullet-track]:h-[3px] [&_.ui-bullet-track]:rounded-full [&_.ui-bullet-track]:bg-muted/55 [&_.ui-bullet-track]:shadow-none [&_.ui-bullet-fill]:inset-y-0 [&_.ui-bullet-fill]:rounded-full"
                          />
                        </TableCell>
                        <TableCell className="text-right font-mono text-sm tabular-nums">
                          {noSample ? <span className="text-muted-foreground">无样本</span> : compact(reqs)}
                        </TableCell>
                        <TableCell className="text-right font-mono text-sm tabular-nums">
                          <span className={cn(noSample ? "text-muted-foreground" : g.errors > 0 ? "text-danger font-semibold" : "text-success")}>
                            {percent(g.error_rate)}
                          </span>
                        </TableCell>
                        <TableCell className="text-right font-mono text-sm tabular-nums">{compact(g.non_stream_requests)}</TableCell>
                        <TableCell className="text-right font-mono text-sm tabular-nums">{compact(g.image_requests)}</TableCell>
                        <TableCell className="text-right font-mono text-sm tabular-nums">{ms(g.ttft_p50_ms)}</TableCell>
                        <TableCell className="pr-4 text-right font-mono text-sm tabular-nums">{compact(g.cache_read_tokens)}</TableCell>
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

export const ErrorTable = memo(function ErrorTable({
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
    <Card className="ops-surface rounded-[var(--ui-panel-radius)] border shadow-none">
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

export const HotAccountPanel = memo(function HotAccountPanel({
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
    <Card className="ops-surface rounded-[var(--ui-panel-radius)] border shadow-none">
      <CardHeader className="flex flex-col gap-3 pb-2 sm:flex-row sm:items-center sm:justify-between">
        <PanelTitle title="高频/异常账号" badge={`${safeItems.length}个`} />
        <div className="flex items-center gap-2">
          <Segmented
            ariaLabel="高频账号分组"
            value={mode}
            onValueChange={onModeChange}
            options={[
              { value: "group", label: "按分组" },
              { value: "channel", label: "按渠道" },
            ]}
          />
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

export function ErrorDetailDialog({ error, onOpenChange }: { error: OHLaoErrorLog | null; onOpenChange: (open: boolean) => void }) {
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
