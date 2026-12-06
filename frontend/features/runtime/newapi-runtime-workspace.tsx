"use client"

import {
  Activity,
  CheckCircle2,
  CircleDollarSign,
  Gauge,
  KeyRound,
  Server,
  Timer,
  Users,
} from "lucide-react"
import { Badge } from "@/components/ui/badge"
import { Card, CardContent, CardHeader } from "@/components/ui/card"
import { PageHeader } from "@/components/ui/page-header"
import { InstanceDataNotice } from "@/components/monitor/instance-data-notice"
import { OpsHealthDonutChart } from "@/components/charts/runtime-charts"
import { money, relativeTime } from "@/lib/format"
import { useOwnedSiteNewAPIInstanceSnapshot } from "@/lib/queries"
import { useManualRefresh } from "@/lib/use-manual-refresh"
import { cn } from "@/lib/utils"
import type { OwnedSite } from "@/lib/api-types"
import {
  compact,
  MetricCard,
  ms,
  PanelTitle,
  SourceBadge,
  timeOnly,
} from "@/features/runtime/shared"

export function NewAPIRuntimeWorkspace({ site }: { site: OwnedSite }) {
  const snapshot = useOwnedSiteNewAPIInstanceSnapshot(site.id, true)
  const data = snapshot.data

  const { refreshing: isBusy, triggerRefresh } = useManualRefresh({
    onRefresh: async () => {
      await snapshot.refetch()
    },
    loading: snapshot.loading || snapshot.fetching,
    successMessage: "副站监控已刷新",
  })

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
      <PageHeader
        icon={<Server className="size-4" />}
        title={data.site_name || site.name}
        description={`${summary.active_channels}/${summary.channels} 渠道启用 · ${compact(summary.active_customers)} 活跃客户`}
        filters={
          <Badge variant="outline" className="border-brand/30 bg-brand/10 text-brand">
            NewAPI 独立实例
          </Badge>
        }
        status={
          <>
            <span className="tabular-nums">{timeOnly(data.generated_at)}</span>
            <SourceBadge connected={data.source?.connected} error={data.source?.error} platformLabel="NewAPI" />
          </>
        }
        onRefresh={() => void triggerRefresh()}
        refreshing={isBusy}
      />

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
        <Card className="ops-surface flex h-full flex-col rounded-[var(--ui-panel-radius)] border shadow-none">
          <CardHeader className="flex flex-row items-center justify-between gap-3 pb-2">
            <PanelTitle icon={Gauge} title="NewAPI 运维监控数据" badge="今日实时" />
          </CardHeader>
          <CardContent className="flex flex-1 flex-col gap-3">
            <OpsHealthDonutChart
              centerValue={todayRequests > 0 ? `${successRatePct.toFixed(1)}%` : "—"}
              centerLabel="今日成功率"
              slices={[
                { name: "成功调用", value: todaySuccess, color: "var(--success)" },
                { name: "异常调用", value: todayErrors, color: "var(--danger)" },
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

        <Card className="ops-surface flex h-full flex-col rounded-[var(--ui-panel-radius)] border shadow-none">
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
