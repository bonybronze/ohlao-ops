"use client"

import { useState } from "react"
import { Activity, AlertTriangle, CheckCircle2, Gauge, Server, Timer } from "lucide-react"
import { Badge } from "@/components/ui/badge"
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

function healthBadge(health: string, status: number) {
  if (status === 3) return { label: "自动禁用", cls: "border-danger/35 bg-danger/10 text-danger" }
  if (status !== 1) return { label: "已停用", cls: "border-border bg-muted/40 text-muted-foreground" }
  switch (health) {
    case "healthy":
      return { label: "健康", cls: "border-success/35 bg-success/10 text-success" }
    case "degraded":
      return { label: "波动", cls: "border-warning/35 bg-warning/10 text-warning" }
    case "down":
      return { label: "异常", cls: "border-danger/35 bg-danger/10 text-danger" }
    default:
      return { label: "待命", cls: "border-border bg-muted/40 text-muted-foreground" }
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
        description="官方状态双轨对照与 NewAPI 渠道 24 时段健康柱、响应延迟及吐字速率监测"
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
            <Badge variant="outline" className="border-brand/30 bg-brand/10 text-brand">
              NewAPI · {data.source_mode === "hybrid" ? "API + PG 双通道" : data.source_mode === "api" ? "Admin API" : "PG 只读"}
              {data.version ? ` (${data.version})` : ""}
            </Badge>
          ) : null
        }
        onRefresh={() => void triggerRefresh()}
        refreshing={refreshing}
      />

      {query.loading && !data ? <PageLoading /> : null}
      {query.error && !data ? (
        <ErrorAlert title={`读取 ${site.name} 状态监控失败`} message={query.error} onRetry={() => void triggerRefresh()} />
      ) : null}

      {data ? (
        <>
          <OfficialStatusStrip items={data.official_status} loading={query.fetching} />

          <div className="grid grid-cols-2 gap-2.5 sm:grid-cols-4">
            <KpiMetricCard
              label="启用渠道"
              value={`${data.summary.enabled_channels} / ${data.summary.total_channels}`}
              hint={`健康 ${data.summary.healthy_channels} · 波动 ${data.summary.degraded_channels} · 停用/异常 ${data.summary.down_channels}`}
              icon={<Server className="size-3.5 text-brand" />}
            />
            <KpiMetricCard
              label={`${data.window_label}成功率`}
              value={`${data.summary.success_rate.toFixed(1)}%`}
              tone={data.summary.errors > 0 && data.summary.success_rate < 95 ? "warning" : "success"}
              hint={`请求 ${data.summary.requests} · 错误 ${data.summary.errors}`}
              icon={
                data.summary.errors > 0 && data.summary.success_rate < 95 ? (
                  <AlertTriangle className="size-3.5 text-warning" />
                ) : (
                  <CheckCircle2 className="size-3.5 text-success" />
                )
              }
            />
            <KpiMetricCard
              label="平均响应延迟"
              value={data.summary.avg_latency_ms > 0 ? `${Math.round(data.summary.avg_latency_ms)} ms` : "—"}
              hint="基于区间内真实调用耗时"
              icon={<Timer className="size-3.5 text-muted-foreground" />}
            />
            <KpiMetricCard
              label="平均吐字速率"
              value={data.summary.avg_tps > 0 ? `${data.summary.avg_tps.toFixed(1)} tok/s` : "—"}
              hint="Completion Tokens / 总耗时"
              icon={<Gauge className="size-3.5 text-brand" />}
            />
          </div>

          {data.channels.length === 0 ? (
            <EmptyState title="暂无 NewAPI 渠道" description="请先在 NewAPI 后台添加渠道后再查看 24 时段状态。" />
          ) : (
            <div className="grid grid-cols-1 gap-3 md:grid-cols-2 xl:grid-cols-3">
              {data.channels.map((ch) => {
                const badge = healthBadge(ch.health, ch.status)
                const maxLatency = Math.max(...ch.buckets.map((b) => b.avg_latency_ms), 1)
                const maxTPS = Math.max(...ch.buckets.map((b) => b.avg_tps), 1)

                return (
                  <Card key={ch.id} className="ops-surface rounded-[var(--ui-panel-radius)] border shadow-none">
                    <CardHeader className="pb-2">
                      <div className="flex items-start justify-between gap-2">
                        <div className="min-w-0">
                          <p className="truncate text-sm font-semibold text-foreground">{ch.name || `#${ch.id}`}</p>
                          <p className="mt-0.5 truncate text-xs text-muted-foreground">
                            {ch.group || "default"} · {ch.models_count} 模型 · 余额 {money(ch.balance)}
                          </p>
                        </div>
                        <Badge variant="outline" className={cn("shrink-0 text-xs", badge.cls)}>
                          {badge.label}
                        </Badge>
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
                        {ch.buckets.map((b, i) => {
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
                        <span>{formatBucketTime(ch.buckets[0]?.start_unix ?? 0)}</span>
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
