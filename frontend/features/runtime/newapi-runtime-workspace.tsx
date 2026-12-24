"use client"

import { useState } from "react"
import {
  Activity,
  AlertTriangle,
  CheckCircle2,
  CircleDollarSign,
  Clock3,
  Gauge,
  KeyRound,
  Loader2,
  Pencil,
  Power,
  RefreshCw,
  Server,
  Settings2,
  Timer,
  Users,
  Zap,
} from "lucide-react"
import { toast } from "sonner"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Card, CardContent, CardHeader } from "@/components/ui/card"
import { PageHeader } from "@/components/ui/page-header"
import { RouterSafeLink } from "@/components/ui/router-safe-link"
import { InstanceDataNotice } from "@/components/monitor/instance-data-notice"
import { OpsHealthDonutChart } from "@/components/charts/runtime-charts"
import { apiFetch } from "@/lib/api"
import { useOptionalAddOwnedSite } from "@/lib/add-owned-site-context"
import { money, relativeTime } from "@/lib/format"
import { useOwnedSiteNewAPIInstanceSnapshot } from "@/lib/queries"
import { useAutoRefreshInterval } from "@/lib/use-auto-refresh-interval"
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
import { NewAPIChannelEditDialog } from "@/features/runtime/newapi-channel-edit-dialog"

export function NewAPIRuntimeWorkspace({
  site,
  view = "overview",
}: {
  site: OwnedSite
  view?: "overview" | "alerts"
}) {
  const snapshot = useOwnedSiteNewAPIInstanceSnapshot(site.id, true)
  const addOwnedSite = useOptionalAddOwnedSite()
  const data = snapshot.data
  const [autoRefresh, setAutoRefresh] = useState(true)
  const [busyAction, setBusyAction] = useState<string | null>(null)
  const [editingChannel, setEditingChannel] = useState<{ id: number; name: string } | null>(null)

  useAutoRefreshInterval({
    enabled: autoRefresh && Boolean(data),
    intervalMs: 30_000,
    onTick: () => snapshot.refetch(),
  })

  const { refreshing: isBusy, triggerRefresh } = useManualRefresh({
    onRefresh: async () => {
      await snapshot.refetch()
    },
    loading: snapshot.loading || snapshot.fetching,
    successMessage: "NewAPI 监控已刷新",
  })

  async function toggleChannelStatus(channelID: number, currentStatus: number, name: string) {
    const targetStatus = currentStatus === 1 ? 2 : 1
    const key = `status:${channelID}`
    setBusyAction(key)
    try {
      await apiFetch(`/owned-sites/${site.id}/newapi/channels/${channelID}/status`, {
        method: "POST",
        body: JSON.stringify({ status: targetStatus }),
      })
      toast.success(`${name || `#${channelID}`} 已${targetStatus === 1 ? "启用" : "停用"}`)
      await snapshot.refetch()
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "切换渠道状态失败")
    } finally {
      setBusyAction(null)
    }
  }

  async function testChannel(channelID: number, name: string) {
    const key = `test:${channelID}`
    setBusyAction(key)
    try {
      const res = await apiFetch<{ latency_ms?: number; message?: string }>(
        `/owned-sites/${site.id}/newapi/channels/${channelID}/test`,
        { method: "POST" },
      )
      const latencyText = res.latency_ms ? `${res.latency_ms} ms` : "完成"
      toast.success(`${name || `#${channelID}`} 测速成功（${latencyText}）`)
      await snapshot.refetch()
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "渠道测速失败")
    } finally {
      setBusyAction(null)
    }
  }

  async function runBatchChannels(action: "test" | "refresh_balance", label: string) {
    setBusyAction(`batch:${action}`)
    try {
      const res = await apiFetch<{ total: number; succeeded: number; failed: number }>(
        `/owned-sites/${site.id}/newapi/channels/batch`,
        {
          method: "POST",
          body: JSON.stringify({ action }),
        },
      )
      if ((res.failed ?? 0) > 0) {
        toast.warning(`${label}完成：成功 ${res.succeeded}/${res.total}，失败 ${res.failed}`)
      } else {
        toast.success(`${label}完成：${res.succeeded}/${res.total} 个启用渠道已更新`)
      }
      await snapshot.refetch()
    } catch (err) {
      toast.error(err instanceof Error ? err.message : `${label}失败`)
    } finally {
      setBusyAction(null)
    }
  }

  async function refreshBalance(channelID: number, name: string) {
    const key = `balance:${channelID}`
    setBusyAction(key)
    try {
      const res = await apiFetch<{ balance?: number }>(
        `/owned-sites/${site.id}/newapi/channels/${channelID}/balance`,
        { method: "POST" },
      )
      toast.success(`${name || `#${channelID}`} 余额已刷新${res.balance != null ? `：${money(res.balance)}` : ""}`)
      await snapshot.refetch()
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "刷新渠道余额失败")
    } finally {
      setBusyAction(null)
    }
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
  const recentErrors = data.recent_errors ?? []
  const channels = data.channels ?? []
  const disabledChannels = channels.filter((ch) => ch.status !== 1)
  const slowChannels = channels.filter((ch) => ch.status === 1 && ch.response_time > 6_000)
  const todayRequests = Math.max(0, summary.today_requests)
  const todayErrors = Math.max(0, summary.today_errors)
  const clampedErrors = Math.min(todayRequests, todayErrors)
  const todaySuccess = Math.max(0, todayRequests - clampedErrors)
  const successRatePct = todayRequests > 0 ? Math.max(0, Math.min(100, (todaySuccess / todayRequests) * 100)) : 100
  const activeUsers = summary.today_active_customers
  const sampled = data.source_mode === "api" && todayRequests > recent.length
  const activeLabel = sampled ? "近期活跃用户" : "今日活跃用户"
  const streamCount = recent.filter((item) => item.stream).length
  const nonStreamCount = Math.max(0, recent.length - streamCount)
  const activeTimed = channels.filter((ch) => ch.status === 1 && ch.response_time > 0)
  const avgResponseMs =
    activeTimed.length > 0
      ? activeTimed.reduce((acc, ch) => acc + ch.response_time, 0) / activeTimed.length
      : recent.length > 0
        ? recent.reduce((acc, item) => acc + Math.max(0, item.duration_ms), 0) / recent.length
        : 0
  const sourceModeLabel =
    data.source_mode === "hybrid"
      ? "API + PG 双通道"
      : data.source_mode === "api"
        ? "Admin API"
        : data.source_mode === "db"
          ? "PG 只读"
          : "NewAPI"
  const canWrite = Boolean(data.can_write)
  const canPromptAdminAPI = Boolean(
    !canWrite &&
      addOwnedSite &&
      !(data.write_disabled_reason || "").includes("SUB2API_SCHEDULER_WRITE_DISABLED"),
  )

  if (view === "alerts") {
    return (
      <div className="space-y-3">
        <PageHeader
          icon={<AlertTriangle className="size-4" />}
          title={`${data.site_name || site.name} · 异常与渠道告警`}
          description={`今日异常 ${compact(todayErrors)} 次 · 停用渠道 ${disabledChannels.length} 个 · 慢渠道 ${slowChannels.length} 个`}
          filters={
            <div className="flex items-center gap-1.5">
              <Badge variant="outline" className="border-brand/30 bg-brand/10 text-brand">
                {sourceModeLabel}{data.version ? ` · ${data.version}` : ""}
              </Badge>
              <Button asChild variant="outline" size="sm" className="h-7 px-2.5 text-xs">
                <RouterSafeLink to="/runtime">返回运行总览</RouterSafeLink>
              </Button>
            </div>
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

        <div className="grid grid-cols-2 gap-2 sm:grid-cols-4">
          <MetricCard
            icon={AlertTriangle}
            label="今日异常请求"
            value={compact(todayErrors)}
            hint={todayRequests > 0 ? `错误率 ${((clampedErrors / todayRequests) * 100).toFixed(1)}%` : "今日暂无消费请求"}
            tone={todayErrors > 0 ? "danger" : "success"}
          />
          <MetricCard
            icon={Server}
            label="停用 / 自动禁用渠道"
            value={compact(disabledChannels.length)}
            hint={`共 ${compact(summary.channels)} 个渠道`}
            tone={disabledChannels.length > 0 ? "warning" : "success"}
          />
          <MetricCard
            icon={Clock3}
            label="慢响应渠道 (>6s)"
            value={compact(slowChannels.length)}
            hint={avgResponseMs > 0 ? `均值 ${ms(avgResponseMs)}` : "暂无测速样本"}
            tone={slowChannels.length > 0 ? "warning" : "success"}
          />
          <MetricCard
            icon={CheckCircle2}
            label="今日成功率"
            value={todayRequests > 0 ? `${successRatePct.toFixed(1)}%` : "100%"}
            hint={`成功 ${compact(todaySuccess)} 次`}
            tone={todayErrors > 0 && successRatePct < 95 ? "warning" : "success"}
          />
        </div>

        <div className="grid grid-cols-1 items-stretch gap-3 xl:grid-cols-2">
          <Card className="ops-surface flex h-full flex-col rounded-[var(--ui-panel-radius)] border shadow-none">
            <CardHeader className="flex flex-row items-center justify-between gap-3 pb-2">
              <PanelTitle icon={Server} title="异常与停用渠道" badge={`${disabledChannels.length} 个`} />
            </CardHeader>
            <CardContent className="flex flex-1 flex-col gap-2">
              {disabledChannels.length === 0 ? (
                <div className="flex flex-1 items-center justify-center rounded-lg border border-dashed border-border/70 py-8 text-xs text-muted-foreground">
                  所有 NewAPI 渠道均处于启用状态
                </div>
              ) : (
                disabledChannels.map((ch) => {
                  const statusBusy = busyAction === `status:${ch.id}`
                  const testBusy = busyAction === `test:${ch.id}`
                  return (
                    <div
                      key={ch.id}
                      className="flex flex-wrap items-center justify-between gap-2 rounded-lg border border-danger/25 bg-danger/5 px-3 py-2 text-xs"
                    >
                      <div className="min-w-0 flex-1">
                        <div className="flex items-center gap-2">
                          <span className="truncate font-medium text-foreground">{ch.name || `#${ch.id}`}</span>
                          <Badge variant="outline" className="border-danger/30 px-1.5 py-0 text-[0.7rem] text-danger">
                            {ch.status === 3 ? "自动禁用" : "手动停用"}
                          </Badge>
                          {ch.group ? <span className="text-[0.7rem] text-muted-foreground">{ch.group}</span> : null}
                        </div>
                        <p className="mt-0.5 text-[0.75rem] text-muted-foreground tabular-nums">
                          余额 {money(ch.balance)} · 已用 {money(ch.used_quota)} · 响应 {ch.response_time > 0 ? ms(ch.response_time) : "-"}
                        </p>
                      </div>
                      {canWrite ? (
                        <div className="flex shrink-0 items-center gap-1.5">
                          <Button
                            type="button"
                            size="sm"
                            variant="outline"
                            className="h-7 gap-1 px-2 text-xs"
                            disabled={busyAction !== null}
                            onClick={() => void testChannel(ch.id, ch.name)}
                          >
                            {testBusy ? <Loader2 className="size-3 animate-spin" /> : <Zap className="size-3" />}
                            测速
                          </Button>
                          <Button
                            type="button"
                            size="sm"
                            className="h-7 gap-1 px-2 text-xs"
                            disabled={busyAction !== null}
                            onClick={() => void toggleChannelStatus(ch.id, ch.status, ch.name)}
                          >
                            {statusBusy ? <Loader2 className="size-3 animate-spin" /> : <Power className="size-3" />}
                            重新启用
                          </Button>
                        </div>
                      ) : null}
                    </div>
                  )
                })
              )}
              {!canWrite && data.write_disabled_reason ? (
                <div className="mt-1 flex flex-wrap items-center justify-between gap-2 rounded-md border border-warning/35 bg-warning/10 px-2.5 py-2 text-xs text-warning">
                  <span>{data.write_disabled_reason}</span>
                  {canPromptAdminAPI && addOwnedSite ? (
                    <Button
                      type="button"
                      size="sm"
                      variant="outline"
                      className="h-7 shrink-0 gap-1 border-warning/40 bg-background/85 px-2.5 text-xs text-foreground"
                      onClick={() => addOwnedSite.openEditSite(site)}
                    >
                      <Settings2 className="size-3.5" />
                      补充 Admin API
                    </Button>
                  ) : null}
                </div>
              ) : null}
            </CardContent>
          </Card>

          <Card className="ops-surface flex h-full flex-col rounded-[var(--ui-panel-radius)] border shadow-none">
            <CardHeader className="flex flex-row items-center justify-between gap-3 pb-2">
              <PanelTitle icon={AlertTriangle} title="近期错误明细" badge={`${recentErrors.length} 条`} />
            </CardHeader>
            <CardContent className="flex flex-1 flex-col gap-2">
              {recentErrors.length === 0 ? (
                <div className="flex flex-1 items-center justify-center rounded-lg border border-dashed border-border/70 py-8 text-xs text-muted-foreground">
                  暂无近期 NewAPI 错误日志
                </div>
              ) : (
                recentErrors.map((errItem) => (
                  <div
                    key={errItem.id}
                    className="rounded-lg border border-border/75 bg-background/65 px-3 py-2 text-xs"
                  >
                    <div className="flex items-center justify-between gap-2">
                      <span className="truncate font-medium text-foreground">
                        {errItem.model || "未知模型"} · {errItem.channel_name || "未分配渠道"}
                      </span>
                      <span className="shrink-0 text-[0.72rem] text-muted-foreground tabular-nums">
                        {Number.isFinite(errItem.created_at) && errItem.created_at > 0
                          ? relativeTime(new Date(errItem.created_at * 1000).toISOString())
                          : "—"}
                      </span>
                    </div>
                    <p className="mt-1 break-words text-[0.75rem] leading-5 text-danger/90">
                      {errItem.content || "上游返回异常"}
                    </p>
                    {errItem.username ? (
                      <p className="mt-0.5 text-[0.72rem] text-muted-foreground">客户：{errItem.username}</p>
                    ) : null}
                  </div>
                ))
              )}
            </CardContent>
          </Card>
        </div>
      </div>
    )
  }

  return (
    <div className="space-y-3">
      <PageHeader
        icon={<Server className="size-4" />}
        title={data.site_name || site.name}
        description={`${summary.active_channels}/${summary.channels} 渠道启用 · ${activeLabel} ${activeUsers == null ? "-" : compact(activeUsers)}`}
        filters={
          <div className="flex flex-wrap items-center gap-1.5">
            <Badge variant="outline" className="border-brand/30 bg-brand/10 text-brand">
              NewAPI 独立实例 · {sourceModeLabel}{data.version ? ` (${data.version})` : ""}
            </Badge>
            <Button
              type="button"
              variant="outline"
              size="sm"
              className="h-7 gap-1 px-2 text-xs"
              onClick={() => setAutoRefresh((prev) => !prev)}
            >
              <Clock3 className="size-3" />
              {autoRefresh ? "自动刷新 30s" : "已暂停自动刷新"}
            </Button>
            {todayErrors > 0 || disabledChannels.length > 0 ? (
              <Button asChild variant="outline" size="sm" className="h-7 gap-1 border-danger/30 px-2 text-xs text-danger hover:bg-danger/10">
                <RouterSafeLink to="/runtime/alerts">
                  <AlertTriangle className="size-3" />
                  异常告警 ({todayErrors + disabledChannels.length})
                </RouterSafeLink>
              </Button>
            ) : null}
          </div>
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

      {!canWrite && data.write_disabled_reason ? (
        <div className="flex flex-wrap items-center justify-between gap-2 rounded-[var(--ui-radius)] border border-warning/35 bg-warning/10 px-3 py-2 text-xs text-warning">
          <span>{data.write_disabled_reason}</span>
          {canPromptAdminAPI && addOwnedSite ? (
            <Button
              type="button"
              size="sm"
              variant="outline"
              className="h-7 shrink-0 gap-1 border-warning/40 bg-background/85 px-2.5 text-xs text-foreground"
              onClick={() => addOwnedSite.openEditSite(site)}
            >
              <Settings2 className="size-3.5" />
              补充 Admin API
            </Button>
          ) : null}
        </div>
      ) : null}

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
          label="今日总扣费"
          value={money(summary.today_revenue)}
          hint="含管理员自用"
        />
        <MetricCard
          icon={Users}
          label="客户总数"
          value={compact(summary.customers)}
          hint={`启用 ${compact(summary.active_customers)}`}
        />
        <MetricCard
          icon={Activity}
          label={activeLabel}
          value={activeUsers == null ? "-" : compact(activeUsers)}
          hint={sampled ? `最近 ${recent.length} 条调用，含管理员` : "今日有调用，含管理员"}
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
                { name: "异常调用", value: clampedErrors, color: "var(--danger)" },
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
          <CardHeader className="flex flex-row flex-wrap items-center justify-between gap-2 pb-2">
            <PanelTitle icon={Server} title="NewAPI 渠道运行状态" badge={`${summary.active_channels}/${summary.channels} 启用`} />
            {canWrite && channels.length > 0 ? (
              <div className="flex items-center gap-1.5">
                <Button
                  type="button"
                  size="sm"
                  variant="outline"
                  className="h-7 gap-1 px-2 text-xs"
                  disabled={busyAction !== null}
                  onClick={() => void runBatchChannels("test", "批量测速")}
                >
                  {busyAction === "batch:test" ? <Loader2 className="size-3 animate-spin" /> : <Zap className="size-3" />}
                  批量测速
                </Button>
                <Button
                  type="button"
                  size="sm"
                  variant="outline"
                  className="h-7 gap-1 px-2 text-xs"
                  disabled={busyAction !== null}
                  onClick={() => void runBatchChannels("refresh_balance", "批量刷余额")}
                >
                  {busyAction === "batch:refresh_balance" ? <Loader2 className="size-3 animate-spin" /> : <RefreshCw className="size-3" />}
                  批量刷余额
                </Button>
              </div>
            ) : null}
          </CardHeader>
          <CardContent className="flex flex-1 flex-col gap-3">
            {!canWrite && data.write_disabled_reason ? (
              <div className="rounded-md border border-border/70 bg-muted/25 px-2.5 py-1.5 text-[0.75rem] text-muted-foreground">
                {data.write_disabled_reason}
              </div>
            ) : null}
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
                  const statusBusy = busyAction === `status:${ch.id}`
                  const testBusy = busyAction === `test:${ch.id}`
                  const balBusy = busyAction === `balance:${ch.id}`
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
                          {enabled ? "启用" : ch.status === 3 ? "自动禁用" : "停用"}
                        </Badge>
                      </div>
                      <div className="flex items-center justify-between gap-2 text-[0.75rem] text-muted-foreground tabular-nums">
                        <span className="min-w-0 truncate">余额 {money(ch.balance)}{ch.group ? ` · ${ch.group}` : ""}</span>
                        <span className="shrink-0 whitespace-nowrap">
                          {ch.response_time > 0 ? ms(ch.response_time) : "-"}
                          {modelCount > 0 ? ` · ${modelCount} 模型` : ""}
                        </span>
                      </div>
                      {canWrite ? (
                        <div className="mt-1 flex flex-wrap items-center justify-end gap-1 border-t border-border/50 pt-1.5">
                          <Button
                            type="button"
                            variant="ghost"
                            size="sm"
                            className="h-6 gap-1 px-1.5 text-[0.72rem]"
                            disabled={busyAction !== null}
                            onClick={() => setEditingChannel({ id: ch.id, name: ch.name })}
                            title="编辑渠道模型、映射、分组与优先级"
                          >
                            <Pencil className="size-3" />
                            编辑
                          </Button>
                          <Button
                            type="button"
                            variant="ghost"
                            size="sm"
                            className="h-6 gap-1 px-1.5 text-[0.72rem]"
                            disabled={busyAction !== null}
                            onClick={() => void testChannel(ch.id, ch.name)}
                            title="测试渠道延迟"
                          >
                            {testBusy ? <Loader2 className="size-3 animate-spin" /> : <Zap className="size-3" />}
                            测速
                          </Button>
                          <Button
                            type="button"
                            variant="ghost"
                            size="sm"
                            className="h-6 gap-1 px-1.5 text-[0.72rem]"
                            disabled={busyAction !== null}
                            onClick={() => void refreshBalance(ch.id, ch.name)}
                            title="刷新渠道余额"
                          >
                            {balBusy ? <Loader2 className="size-3 animate-spin" /> : <RefreshCw className="size-3" />}
                            余额
                          </Button>
                          <Button
                            type="button"
                            variant="ghost"
                            size="sm"
                            className={cn(
                              "h-6 gap-1 px-1.5 text-[0.72rem]",
                              enabled ? "text-danger hover:text-danger" : "text-success hover:text-success",
                            )}
                            disabled={busyAction !== null}
                            onClick={() => void toggleChannelStatus(ch.id, ch.status, ch.name)}
                            title={enabled ? "停用渠道" : "启用渠道"}
                          >
                            {statusBusy ? <Loader2 className="size-3 animate-spin" /> : <Power className="size-3" />}
                            {enabled ? "停用" : "启用"}
                          </Button>
                        </div>
                      ) : null}
                    </div>
                  )
                })}
              </div>
            )}
          </CardContent>
        </Card>
      </div>
      <NewAPIChannelEditDialog
        open={editingChannel != null}
        onOpenChange={(open) => !open && setEditingChannel(null)}
        siteID={site.id}
        channelID={editingChannel?.id ?? null}
        channelName={editingChannel?.name ?? ""}
        canWrite={canWrite}
        onSaved={() => snapshot.refetch()}
      />
    </div>
  )
}
