"use client"

import { useMemo } from "react"
import { Activity, AlertTriangle, ArrowRight, CircleAlert, CircleDollarSign, Clock3, KeyRound, Server, Users } from "lucide-react"
import { Link } from "react-router-dom"
import { KpiRow } from "@/components/monitor/kpi-row"
import { BalanceOverview } from "@/components/monitor/balance-overview"
import { MultiplierChanges } from "@/components/monitor/multiplier-changes"
import { BottomPanels } from "@/components/monitor/bottom-panels"
import { Badge } from "@/components/ui/badge"
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card"
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table"
import { money, relativeTime } from "@/lib/format"
import { useChannels, useOHLaoSchedulerAccounts, useOwnedSiteNewAPIInstanceSnapshot, useOwnedSites, useSystemCapabilities } from "@/lib/queries"
import { OnboardingGuide } from "@/components/monitor/onboarding-guide"
import { useOpsWorkspace } from "@/lib/ops-workspace-context"
import type { OHLaoSchedulerAccount, OwnedSite, OwnedSiteNewAPIInstanceSnapshot } from "@/lib/api-types"

export default function Page() {
  const { selectedInstanceID } = useOpsWorkspace()
  const ownedSites = useOwnedSites()
  const siteID = parseSelectedSiteID(selectedInstanceID)
  const selectedSite = useMemo(
    () => (ownedSites.data ?? []).find((site) => site.id === siteID) ?? null,
    [ownedSites.data, siteID],
  )

  if (selectedInstanceID !== "main") {
    return <DetachedInstanceHome site={selectedSite} loading={ownedSites.loading} />
  }

  return <MainInstanceHome />
}

function MainInstanceHome() {
  const capabilities = useSystemCapabilities()
  const channels = useChannels()
  const sub2Connected = capabilities.data ? capabilities.data.sub2api_connected : true
  const scheduler = useOHLaoSchedulerAccounts("", 200, sub2Connected)
  const channelList = channels.data ?? []

  return (
    <>
      <OnboardingGuide />
      <KpiRow />
      {capabilities.data && !capabilities.data.sub2api_connected ? (
        <HomeStandaloneSummary
          total={channelList.length}
          enabled={channelList.filter((c) => c.monitor_enabled !== false).length}
          failed={channelList.filter((c) => c.last_error).length}
          loading={channels.loading}
        />
      ) : (
        <HomeHealthSummary accounts={scheduler.data?.items ?? []} loading={scheduler.loading} />
      )}
      <div className="grid grid-cols-1 items-stretch gap-3 lg:h-[380px] lg:grid-cols-5">
        <div className="flex min-h-0 min-w-0 flex-col lg:col-span-3"><BalanceOverview /></div>
        <div className="flex min-h-0 min-w-0 flex-col lg:col-span-2"><MultiplierChanges /></div>
      </div>
      <BottomPanels />
    </>
  )
}

function HomeStandaloneSummary({
  total,
  enabled,
  failed,
  loading,
}: {
  total: number
  enabled: number
  failed: number
  loading: boolean
}) {
  return (
    <Card className="border shadow-none">
      <CardHeader className="flex flex-col gap-2 pb-2 sm:flex-row sm:items-center sm:justify-between">
        <div>
          <CardTitle className="text-sm font-semibold">纯上游监控摘要</CardTitle>
          <p className="mt-1 text-xs text-muted-foreground">
            当前未连接 Sub2API 主站库，已聚焦全部上游渠道监控、倍率变化与告警；可随时在系统设置中按需解锁主站能力。
          </p>
        </div>
        <div className="flex flex-wrap items-center gap-2">
          <Link
            to="/channels"
            className="inline-flex h-8 items-center gap-1.5 rounded-[var(--ui-radius)] border border-border px-2.5 text-xs font-medium text-foreground transition-colors hover:border-brand/40 hover:bg-brand/5"
          >
            管理渠道
            <ArrowRight className="size-3.5" />
          </Link>
        </div>
      </CardHeader>
      <CardContent className="grid grid-cols-3 gap-2 pt-0">
        <div className="rounded-[var(--ui-radius)] border border-border/80 bg-background/60 px-3 py-2">
          <p className="text-[11px] text-muted-foreground">已接渠道</p>
          <p className="mt-0.5 text-sm font-bold tabular-nums">{loading ? "读取中" : total}</p>
        </div>
        <div className="rounded-[var(--ui-radius)] border border-border/80 bg-background/60 px-3 py-2">
          <p className="text-[11px] text-muted-foreground">开启监控</p>
          <p className="mt-0.5 text-sm font-bold tabular-nums text-success">{loading ? "读取中" : enabled}</p>
        </div>
        <div className="rounded-[var(--ui-radius)] border border-border/80 bg-background/60 px-3 py-2">
          <p className="text-[11px] text-muted-foreground">采集异常</p>
          <p className={`mt-0.5 text-sm font-bold tabular-nums ${failed > 0 ? "text-danger" : "text-success"}`}>
            {loading ? "读取中" : failed}
          </p>
        </div>
      </CardContent>
    </Card>
  )
}

function HomeHealthSummary({ accounts, loading }: { accounts: OHLaoSchedulerAccount[]; loading: boolean }) {
  const unavailable = accounts.filter((account) => !account.schedulable)
  const erroring = accounts.filter((account) => account.requests_1h > 0 && accountErrorRatePercent(account) >= 10)
  const slow = accounts.filter((account) => (account.ttft_p90_ms ?? account.ttft_p50_ms ?? 0) > 6_000)
  const attention = new Set([...unavailable, ...erroring, ...slow].map((account) => account.id))
  const requestErrors = accounts.reduce((sum, account) => sum + Math.max(0, account.errors_1h || 0), 0)
  const healthyCount = Math.max(0, accounts.length - unavailable.length)

  const metrics = [
    {
      label: "可用账号",
      value: loading ? "…" : `${healthyCount}/${accounts.length}`,
      icon: Activity,
      tone: unavailable.length > 0 ? "text-warning" : "text-success",
    },
    {
      label: "需处理",
      value: loading ? "…" : String(attention.size),
      icon: CircleAlert,
      tone: attention.size > 0 ? "text-danger" : "text-success",
    },
    {
      label: "1h 错误",
      value: loading ? "…" : String(requestErrors),
      icon: AlertTriangle,
      tone: requestErrors > 0 ? "text-warning" : "text-success",
    },
    {
      label: "慢源",
      value: loading ? "…" : String(slow.length),
      icon: Clock3,
      tone: slow.length > 0 ? "text-warning" : "text-success",
    },
  ]

  const dotCount = 12
  const healthyDots = accounts.length > 0 ? Math.round((healthyCount / accounts.length) * dotCount) : 0

  return (
    <Card className="ops-surface ops-card-motion border py-2.5 shadow-none">
      <CardContent className="flex flex-col gap-2.5 px-4 py-0 lg:flex-row lg:items-center lg:justify-between">
        <div className="flex min-w-0 items-center gap-3">
          <div className="min-w-0">
            <div className="flex items-center gap-2">
              <span className="text-xs font-semibold text-foreground">号池运行健康摘要</span>
              <span className="hidden items-center gap-0.5 sm:inline-flex" aria-hidden="true">
                {Array.from({ length: dotCount }, (_, idx) => (
                  <span
                    key={idx}
                    className={`size-1.5 rounded-full ${
                      accounts.length === 0
                        ? "bg-muted-foreground/25"
                        : idx < healthyDots
                          ? "bg-success/80"
                          : "bg-warning/75"
                    }`}
                  />
                ))}
              </span>
            </div>
            <p className="truncate text-[11px] text-muted-foreground">主站账号实时水位；完整分组时间线见状态监控</p>
          </div>
        </div>

        <div className="flex flex-wrap items-center gap-2">
          <div className="grid grid-cols-2 gap-2 sm:grid-cols-4">
            {metrics.map((metric) => (
              <div
                key={metric.label}
                className="flex min-w-0 items-center gap-1.5 rounded-md border border-border/75 bg-background/55 px-2.5 py-1.5"
              >
                <metric.icon className={`size-3.5 shrink-0 ${metric.tone}`} />
                <span className="truncate text-[11px] text-muted-foreground">{metric.label}</span>
                <span className={`font-mono text-xs font-semibold tabular-nums ${metric.tone}`}>{metric.value}</span>
              </div>
            ))}
          </div>

          <Link
            to="/status"
            className="inline-flex h-8 shrink-0 items-center gap-1.5 rounded-md border border-border/80 bg-background/60 px-2.5 text-xs font-medium text-foreground transition-colors hover:border-brand/45 hover:bg-brand/5"
          >
            状态监控
            <ArrowRight className="size-3.5" />
          </Link>
        </div>
      </CardContent>
    </Card>
  )
}

function accountErrorRatePercent(account: OHLaoSchedulerAccount) {
  const rate = Number(account.error_rate_1h)
  if (!Number.isFinite(rate)) return 0
  return rate > 1 ? rate : rate * 100
}

function DetachedInstanceHome({ site, loading }: { site: OwnedSite | null; loading: boolean }) {
  const isNewAPI = site?.site_kind === "newapi"
  const snapshot = useOwnedSiteNewAPIInstanceSnapshot(site?.id ?? null, isNewAPI)
  if (loading || (isNewAPI && snapshot.loading && !snapshot.data)) {
    return <StateCard title="正在读取副站数据" detail="" />
  }
  if (!site) return <StateCard title="实例不存在" detail="请重新选择实例。" />
  if (!isNewAPI) return <StateCard title={site.name} detail="该实例尚未接入独立数据源。" />
  if (snapshot.error) return <StateCard title={`${site.name} 数据不可用`} detail={snapshot.error} />
  const data = snapshot.data
  if (!data) return <StateCard title={`${site.name} 暂无数据`} detail="" />

  const summary = data.summary
  const cards = [
    { label: "客户", value: String(summary.customers), hint: `${summary.active_customers} 个启用`, icon: Users },
    { label: "渠道", value: `${summary.active_channels} / ${summary.channels}`, hint: "启用 / 全部", icon: Server },
    { label: "令牌", value: String(summary.tokens), hint: "当前启用", icon: KeyRound },
    { label: "今日请求", value: String(summary.today_requests), hint: `${summary.today_errors} 次异常`, icon: Activity },
    { label: "今日客户扣费", value: money(summary.today_revenue), hint: "NewAPI 原始账本", icon: CircleDollarSign },
  ]

  return (
    <div className="space-y-3">
      <div className="flex items-center justify-between border-b border-border pb-3">
        <div>
          <h2 className="text-xl font-semibold text-foreground">{data.site_name}</h2>
          <p className="mt-1 text-sm text-muted-foreground">NewAPI 独立实例</p>
        </div>
        <Badge variant="outline" className="border-success/30 text-success">实时数据</Badge>
      </div>
      <DetachedHealthSummary summary={summary} channels={data.channels} />
      <div className="grid grid-cols-1 gap-3 sm:grid-cols-2 xl:grid-cols-5">
        {cards.map((item) => (
          <Card key={item.label} className="flex items-start justify-between gap-2 p-3 shadow-none">
            <div>
              <p className="text-xs text-muted-foreground">{item.label}</p>
              <p className="mt-1 text-xl font-bold text-foreground">{item.value}</p>
              <p className="mt-1 text-xs text-muted-foreground">{item.hint}</p>
            </div>
            <span className="flex size-8 items-center justify-center rounded-md bg-brand/10 text-brand"><item.icon className="size-4" /></span>
          </Card>
        ))}
      </div>
      <div className="grid grid-cols-1 gap-3 xl:grid-cols-2">
        <Card className="shadow-none">
          <CardHeader><CardTitle className="text-sm">副站渠道</CardTitle></CardHeader>
          <CardContent className="px-0">
            <Table>
              <TableHeader><TableRow><TableHead className="pl-6">渠道</TableHead><TableHead>状态</TableHead><TableHead>余额</TableHead><TableHead>响应</TableHead></TableRow></TableHeader>
              <TableBody>
                {data.channels.map((channel) => (
                  <TableRow key={channel.id}>
                    <TableCell className="pl-6 font-medium">{channel.name || `#${channel.id}`}</TableCell>
                    <TableCell><Badge variant="outline" className={channel.status === 1 ? "border-success/30 text-success" : "border-danger/30 text-danger"}>{channel.status === 1 ? "启用" : "停用"}</Badge></TableCell>
                    <TableCell>{money(channel.balance)}</TableCell>
                    <TableCell>{channel.response_time > 0 ? `${channel.response_time} ms` : "-"}</TableCell>
                  </TableRow>
                ))}
                {data.channels.length === 0 ? <TableRow><TableCell colSpan={4} className="h-28 text-center text-muted-foreground">副站当前没有渠道</TableCell></TableRow> : null}
              </TableBody>
            </Table>
          </CardContent>
        </Card>
        <Card className="shadow-none">
          <CardHeader><CardTitle className="text-sm">最近调用</CardTitle></CardHeader>
          <CardContent className="px-0">
            <Table>
              <TableHeader><TableRow><TableHead className="pl-6">时间</TableHead><TableHead>客户 / 模型</TableHead><TableHead>渠道</TableHead><TableHead>扣费</TableHead></TableRow></TableHeader>
              <TableBody>
                {data.recent_usage.map((item) => (
                  <TableRow key={item.id}>
                    <TableCell className="pl-6 text-muted-foreground">{relativeTime(new Date(item.created_at * 1000).toISOString())}</TableCell>
                    <TableCell><p className="font-medium">{item.username || "-"}</p><p className="text-xs text-muted-foreground">{item.model || "-"}</p></TableCell>
                    <TableCell>{item.channel_name || "-"}</TableCell>
                    <TableCell>{money(item.amount)}</TableCell>
                  </TableRow>
                ))}
                {data.recent_usage.length === 0 ? <TableRow><TableCell colSpan={4} className="h-28 text-center text-muted-foreground">副站当前没有客户调用</TableCell></TableRow> : null}
              </TableBody>
            </Table>
          </CardContent>
        </Card>
      </div>
    </div>
  )
}

function DetachedHealthSummary({
  summary,
  channels,
}: {
  summary: OwnedSiteNewAPIInstanceSnapshot["summary"]
  channels: OwnedSiteNewAPIInstanceSnapshot["channels"]
}) {
  const slowChannels = channels.filter((channel) => channel.response_time > 6_000).length
  const metrics = [
    {
      label: "可用渠道",
      value: `${summary.active_channels} / ${summary.channels}`,
      hint: "当前可接收请求",
      icon: Activity,
      tone: summary.active_channels < summary.channels ? "text-warning" : "text-success",
    },
    {
      label: "今日请求",
      value: String(summary.today_requests),
      hint: "本实例实时统计",
      icon: Server,
      tone: "text-brand",
    },
    {
      label: "今日错误",
      value: String(summary.today_errors),
      hint: "NewAPI 原始数据",
      icon: AlertTriangle,
      tone: summary.today_errors > 0 ? "text-danger" : "text-success",
    },
    {
      label: "慢渠道",
      value: String(slowChannels),
      hint: "响应超过 6 秒",
      icon: Clock3,
      tone: slowChannels > 0 ? "text-warning" : "text-success",
    },
  ]

  return (
    <Card className="border shadow-none">
      <CardHeader className="pb-2">
        <CardTitle className="text-sm font-semibold">副站运行摘要</CardTitle>
        <p className="mt-1 text-xs text-muted-foreground">只展示当前 NewAPI 实例结论，渠道明细保留在下方。</p>
      </CardHeader>
      <CardContent className="grid grid-cols-2 gap-2 pt-0 md:grid-cols-4">
        {metrics.map((metric) => (
          <div key={metric.label} className="flex min-w-0 items-center gap-2 rounded-md border border-border/80 bg-background/60 px-3 py-2">
            <metric.icon className={`size-4 shrink-0 ${metric.tone}`} />
            <div className="min-w-0">
              <p className="truncate text-[11px] text-muted-foreground">{metric.label}</p>
              <p className={`mt-0.5 truncate text-sm font-bold tabular-nums ${metric.tone}`}>{metric.value}</p>
              <p className="truncate text-[10px] text-muted-foreground">{metric.hint}</p>
            </div>
          </div>
        ))}
      </CardContent>
    </Card>
  )
}

function StateCard({ title, detail }: { title: string; detail: string }) {
  return <Card className="p-8 text-center shadow-none"><p className="font-medium text-foreground">{title}</p>{detail ? <p className="mt-2 text-sm text-muted-foreground">{detail}</p> : null}</Card>
}

function parseSelectedSiteID(value: string) {
  if (!value.startsWith("site:")) return null
  const id = Number(value.slice(5))
  return Number.isInteger(id) && id > 0 ? id : null
}
