"use client"

import { Activity, AlertTriangle, CircleDollarSign, Clock3, KeyRound, Server, Users } from "lucide-react"
import { Badge } from "@/components/ui/badge"
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card"
import { KpiMetricCard } from "@/components/ui/kpi-metric-card"
import { PageHeader } from "@/components/ui/page-header"
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table"
import { money, relativeTime } from "@/lib/format"
import { useOwnedSiteNewAPIInstanceSnapshot } from "@/lib/queries"
import { useManualRefresh } from "@/lib/use-manual-refresh"
import type { OwnedSite, OwnedSiteNewAPIInstanceSnapshot } from "@/lib/api-types"

function StateCard({ title, detail }: { title: string; detail: string }) {
  return (
    <Card className="ops-surface rounded-[var(--ui-panel-radius)] border p-8 text-center shadow-none">
      <p className="font-medium text-foreground">{title}</p>
      {detail ? <p className="mt-2 text-sm text-muted-foreground">{detail}</p> : null}
    </Card>
  )
}

export function DetachedInstanceHome({ site, loading }: { site: OwnedSite | null; loading: boolean }) {
  const isNewAPI = site?.site_kind === "newapi"
  const snapshot = useOwnedSiteNewAPIInstanceSnapshot(site?.id ?? null, isNewAPI)
  const { refreshing, triggerRefresh } = useManualRefresh({
    onRefresh: async () => {
      await snapshot.refetch()
    },
    loading: snapshot.fetching,
    successMessage: "副站首页已刷新",
  })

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
      <PageHeader
        icon={<Server className="size-4" />}
        title={data.site_name}
        description="NewAPI 独立实例"
        status={
          <Badge variant="outline" className="border-success/30 text-success">
            实时数据
          </Badge>
        }
        onRefresh={() => void triggerRefresh()}
        refreshing={refreshing}
      />

      <DetachedHealthSummary summary={summary} channels={data.channels} />

      <div className="grid grid-cols-2 gap-2.5 sm:grid-cols-3 xl:grid-cols-5">
        {cards.map((item) => (
          <KpiMetricCard
            key={item.label}
            label={item.label}
            value={item.value}
            hint={item.hint}
            icon={
              <span className="flex size-5 shrink-0 items-center justify-center rounded bg-brand/10 text-brand">
                <item.icon className="size-3" />
              </span>
            }
          />
        ))}
      </div>

      <div className="grid grid-cols-1 gap-3 xl:grid-cols-2">
        <Card className="ops-surface rounded-[var(--ui-panel-radius)] border shadow-none">
          <CardHeader><CardTitle className="text-sm">副站渠道</CardTitle></CardHeader>
          <CardContent className="px-0">
            <Table>
              <TableHeader className="bg-muted/35"><TableRow><TableHead className="pl-4">渠道</TableHead><TableHead className="w-20">状态</TableHead><TableHead className="w-28 text-right">余额</TableHead><TableHead className="w-24 pr-4 text-right">响应</TableHead></TableRow></TableHeader>
              <TableBody>
                {(data.channels ?? []).map((channel) => (
                  <TableRow key={channel.id}>
                    <TableCell className="pl-4 font-medium">{channel.name || `#${channel.id}`}</TableCell>
                    <TableCell><Badge variant="outline" className={channel.status === 1 ? "border-success/30 text-success" : "border-danger/30 text-danger"}>{channel.status === 1 ? "启用" : "停用"}</Badge></TableCell>
                    <TableCell className="text-right font-mono text-xs tabular-nums">{money(channel.balance)}</TableCell>
                    <TableCell className="pr-4 text-right font-mono text-xs tabular-nums">{channel.response_time > 0 ? `${channel.response_time} ms` : "-"}</TableCell>
                  </TableRow>
                ))}
                {(data.channels ?? []).length === 0 ? <TableRow><TableCell colSpan={4} className="h-28 text-center text-muted-foreground">副站当前没有渠道</TableCell></TableRow> : null}
              </TableBody>
            </Table>
          </CardContent>
        </Card>
        <Card className="ops-surface rounded-[var(--ui-panel-radius)] border shadow-none">
          <CardHeader><CardTitle className="text-sm">最近调用</CardTitle></CardHeader>
          <CardContent className="px-0">
            <Table>
              <TableHeader className="bg-muted/35"><TableRow><TableHead className="w-24 pl-4">时间</TableHead><TableHead>客户 / 模型</TableHead><TableHead className="w-32">渠道</TableHead><TableHead className="w-24 pr-4 text-right">扣费</TableHead></TableRow></TableHeader>
              <TableBody>
                {(data.recent_usage ?? []).map((item) => (
                  <TableRow key={item.id}>
                    <TableCell className="pl-4 text-xs text-muted-foreground">
                      {Number.isFinite(item.created_at) && item.created_at > 0
                        ? relativeTime(new Date(item.created_at * 1000).toISOString())
                        : "—"}
                    </TableCell>
                    <TableCell><p className="font-medium">{item.username || "-"}</p><p className="text-xs text-muted-foreground">{item.model || "-"}</p></TableCell>
                    <TableCell className="text-xs">{item.channel_name || "-"}</TableCell>
                    <TableCell className="pr-4 text-right font-mono text-xs tabular-nums">{money(item.amount)}</TableCell>
                  </TableRow>
                ))}
                {(data.recent_usage ?? []).length === 0 ? <TableRow><TableCell colSpan={4} className="h-28 text-center text-muted-foreground">副站当前没有客户调用</TableCell></TableRow> : null}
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
  const slowChannels = (channels ?? []).filter((channel) => channel.response_time > 6_000).length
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
    <Card className="ops-surface rounded-[var(--ui-panel-radius)] border shadow-none">
      <CardHeader className="pb-2">
        <CardTitle className="text-sm font-semibold">副站运行摘要</CardTitle>
        <p className="mt-1 text-xs text-muted-foreground">只展示当前 NewAPI 实例结论，渠道明细保留在下方。</p>
      </CardHeader>
      <CardContent className="grid grid-cols-2 gap-2 pt-0 md:grid-cols-4">
        {metrics.map((metric) => (
          <div key={metric.label} className="flex min-w-0 items-center gap-2 rounded-[var(--ui-radius)] border border-border/80 bg-background/60 px-3 py-2">
            <metric.icon className={`size-4 shrink-0 ${metric.tone}`} />
            <div className="min-w-0">
              <p className="truncate text-[0.75rem] text-muted-foreground">{metric.label}</p>
              <p className={`mt-0.5 truncate text-sm font-bold tabular-nums ${metric.tone}`}>{metric.value}</p>
              <p className="truncate text-[0.75rem] text-muted-foreground">{metric.hint}</p>
            </div>
          </div>
        ))}
      </CardContent>
    </Card>
  )
}
