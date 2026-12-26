"use client"

import { useState } from "react"
import { Activity, AlertTriangle, CheckCircle2, Gauge, Server, Timer } from "lucide-react"
import { UiBadge } from "@ai-design-system/react/core"
import { Card, CardContent, CardHeader } from "@/components/ui/card"
import { KpiMetricCard } from "@/components/ui/kpi-metric-card"
import { PageHeader } from "@/components/ui/page-header"
import { Segmented } from "@/components/ui/segmented"
import { EmptyState, ErrorAlert, PageLoading } from "@/components/ui/state-feedback"
import { OfficialStatusStrip } from "@/features/pools/official-telemetry-widgets"
import { formatShanghaiTime } from "@/lib/date"
import { money } from "@/lib/format"
import { useOwnedSiteNewAPIStatus } from "@/lib/queries"
import { useManualRefresh } from "@/lib/use-manual-refresh"
import { cn } from "@/lib/utils"
import type { OwnedSite, OwnedSiteNewAPIStatusBucket } from "@/lib/api-types"

type WindowKey = "1h" | "6h" | "24h"
type ChartMetric = "health" | "latency" | "tps"

function healthBadge(health: string, status: number): { label: string; tone: "success" | "warning" | "danger" | "neutral" } {
  if (status === 3) return { label: "自动禁用", tone: "danger" }
  if (status !== 1) return { label: "已停用", tone: "neutral" }
  switch (health) {
    case "healthy":
      return { label: "健康", tone: "success" }
    case "degraded":
      return { label: "波动", tone: "warning" }
    case "down":
      return { label: "异常", tone: "danger" }
    default:
      return { label: "待命", tone: "neutral" }
  }
}

function bucketBarClass(bucket: OwnedSiteNewAPIStatusBucket) {
  switch (bucket.status) {
    case "healthy":
      return "bg-success/80 hover:bg-success"
    case "degraded":
      return "bg-warning/85 hover:bg-warning"
    case "down":
      return "bg-danger/85 hover:bg-danger"
    default:
      return "bg-muted-foreground/20 hover:bg-muted-foreground/35"
  }
}

function formatBucketTime(unixSec: number): string {
  if (!Number.isFinite(unixSec) || unixSec <= 0) return "-"
  return formatShanghaiTime(new Date(unixSec * 1000).toISOString(), {
    hour: "2-digit",
    minute: "2-digit",
  })
}

export function NewAPIStatusWorkspace({ site }: { site: OwnedSite }) {
  const [windowKey, setWindowKey] = useState<WindowKey>("6h")
  const [metric, setMetric] = useState<ChartMetric>("health")
  const query = useOwnedSiteNewAPIStatus(site.id, windowKey, true)
  const data = query.data
  const summary = data?.summary ?? null
  const channels = Array.isArray(data?.channels) ? data.channels : []
  const hasSnapshot = Boolean(data && summary)

  const { refreshing, triggerRefresh } = useManualRefresh({
    onRefresh: async () => {
      await query.forceRefetch()
    },
    loading: query.fetching,
    successMessage: "NewAPI 渠道状态已刷新",
  })

  return (
    <div className="space-y-4">
      <PageHeader
        icon={<Server className="size-4" />}
        title={`${site.name} · 状态监控`}
        filters={
          <div className="flex flex-wrap items-center gap-2">
            <Segmented
              ariaLabel="状态时间窗口"
              value={windowKey}
              onValueChange={(v) => setWindowKey(v as WindowKey)}
              options={[
                { value: "1h", label: "近1h" },
                { value: "6h", label: "近6h" },
                { value: "24h", label: "近24h" },
              ]}
            />
            <Segmented
              ariaLabel="时段柱指标"
              value={metric}
              onValueChange={(v) => setMetric(v as ChartMetric)}
              options={[
                { value: "health", label: "健康柱" },
                { value: "latency", label: "响应延迟" },
                { value: "tps", label: "吐字速率" },
              ]}
            />
          </div>
        }
        status={
          data ? (
            <UiBadge variant="compound" tone="accent" prefix="NewAPI">
              {data.source_mode === "hybrid" ? "API + PG 双通道" : data.source_mode === "api" ? "Admin API" : "PG 只读"}
              {data.version ? ` (${data.version})` : ""}
            </UiBadge>
          ) : null
        }
        onRefresh={() => void triggerRefresh()}
        refreshing={refreshing}
      />

      {query.loading && !data ? <PageLoading /> : null}
      {query.error && !data ? (
        <ErrorAlert title={`读取 ${site.name} 状态监控失败`} message={query.error} onRetry={() => void triggerRefresh()} />
      ) : null}

      {!query.loading && !query.error && !hasSnapshot ? (
        <EmptyState
          title={`暂无 ${site.name} 状态监控数据`}
          description="当前实例尚未返回 24 时段渠道状态快照，请确认数据源已连接后刷新重试。"
        />
      ) : null}

      {hasSnapshot && data && summary ? (
        <>
          <OfficialStatusStrip items={data.official_status} loading={query.fetching} />

          <div className="grid grid-cols-2 gap-2.5 sm:grid-cols-4">
            <KpiMetricCard
              label="启用渠道"
              value={`${summary.enabled_channels ?? 0} / ${summary.total_channels ?? 0}`}
              hint={`健康 ${summary.healthy_channels ?? 0} · 波动 ${summary.degraded_channels ?? 0} · 停用/异常 ${summary.down_channels ?? 0}`}
              icon={<Server className="size-3.5 text-brand" />}
            />
            <KpiMetricCard
              label={`${data.window_label || "当前窗口"}成功率`}
              value={`${(summary.success_rate ?? 0).toFixed(1)}%`}
              tone={(summary.errors ?? 0) > 0 && (summary.success_rate ?? 0) < 95 ? "warning" : "success"}
              hint={`请求 ${summary.requests ?? 0} · 错误 ${summary.errors ?? 0}`}
              icon={
                (summary.errors ?? 0) > 0 && (summary.success_rate ?? 0) < 95 ? (
                  <AlertTriangle className="size-3.5 text-warning" />
                ) : (
                  <CheckCircle2 className="size-3.5 text-success" />
                )
              }
            />
            <KpiMetricCard
              label="平均响应延迟"
              value={(summary.avg_latency_ms ?? 0) > 0 ? `${Math.round(summary.avg_latency_ms)} ms` : "—"}
              hint="基于区间内真实调用耗时"
              icon={<Timer className="size-3.5 text-muted-foreground" />}
            />
            <KpiMetricCard
              label="平均吐字速率"
              value={(summary.avg_tps ?? 0) > 0 ? `${summary.avg_tps.toFixed(1)} tok/s` : "—"}
              hint="Completion Tokens / 总耗时"
              icon={<Gauge className="size-3.5 text-brand" />}
            />
          </div>

          {channels.length === 0 ? (
            <EmptyState title="暂无 NewAPI 渠道" description="请先在 NewAPI 后台添加渠道后再查看 24 时段状态。" />
          ) : (
            <div className="grid grid-cols-1 gap-3 md:grid-cols-2 xl:grid-cols-3">
              {channels.map((ch) => {
                const badge = healthBadge(ch.health, ch.status)
                const buckets = Array.isArray(ch.buckets) ? ch.buckets : []
                const maxLatency = Math.max(...buckets.map((b) => b.avg_latency_ms), 1)
                const maxTPS = Math.max(...buckets.map((b) => b.avg_tps), 1)

                return (
                  <Card key={ch.id} className="ops-surface ops-panel-radius border shadow-none">
                    <CardHeader className="pb-2">
                      <div className="flex items-start justify-between gap-2">
                        <div className="min-w-0">
                          <p className="truncate text-sm font-semibold text-foreground">{ch.name || `#${ch.id}`}</p>
                          <p className="mt-0.5 truncate text-xs text-muted-foreground">
                            {ch.group || "default"} · {ch.models_count} 模型 · 余额 {money(ch.balance)}
                          </p>
                        </div>
                        <UiBadge variant="dot" tone={badge.tone} className="shrink-0">
                          {badge.label}
                        </UiBadge>
                      </div>
                    </CardHeader>
                    <CardContent className="space-y-3 pt-1">
                      <div className="flex items-center justify-between text-xs text-muted-foreground tabular-nums">
                        <span className="inline-flex items-center gap-1">
                          <Activity className="size-3 text-brand" />
                          {ch.requests} 请求 / {ch.errors} 错误
                        </span>
                        <span>
                          {ch.avg_latency_ms > 0 ? `${Math.round(ch.avg_latency_ms)} ms` : "—"}
                          {ch.avg_tps > 0 ? ` · ${ch.avg_tps.toFixed(1)} tok/s` : ""}
                        </span>
                      </div>

                      <div className="flex h-10 items-end gap-1" role="img" aria-label={`${ch.name} 24 时段状态条`}>
                        {buckets.map((b, i) => {
                          let heightPct = 28
                          if (metric === "health") {
                            heightPct = b.requests + b.errors > 0 ? 100 : 25
                          } else if (metric === "latency") {
                            heightPct = b.avg_latency_ms > 0 ? Math.max(20, Math.round((b.avg_latency_ms / maxLatency) * 100)) : 16
                          } else {
                            heightPct = b.avg_tps > 0 ? Math.max(20, Math.round((b.avg_tps / maxTPS) * 100)) : 16
                          }
                          const tip = `${formatBucketTime(b.start_unix)} · 请求 ${b.requests} / 错误 ${b.errors}${b.avg_latency_ms > 0 ? ` · ${Math.round(b.avg_latency_ms)}ms` : ""}${b.avg_tps > 0 ? ` · ${b.avg_tps.toFixed(1)} tok/s` : ""}`
                          return (
                            <div
                              key={i}
                              title={tip}
                              style={{ height: `${heightPct}%` }}
                              className={cn("flex-1 rounded-[2px] transition-colors", bucketBarClass(b))}
                            />
                          )
                        })}
                      </div>

                      <div className="flex items-center justify-between text-[0.72rem] text-muted-foreground tabular-nums">
                        <span>{formatBucketTime(buckets[0]?.start_unix ?? 0)}</span>
                        <span>成功率 {ch.requests + ch.errors > 0 ? `${ch.success_rate.toFixed(1)}%` : "—"}</span>
                        <span>现在</span>
                      </div>
                    </CardContent>
                  </Card>
                )
              })}
            </div>
          )}
        </>
      ) : null}
    </div>
  )
}
