"use client"

import { memo } from "react"
import { Activity, AlertTriangle, ArrowRight, CircleAlert, Clock3, Server } from "lucide-react"
import { Link } from "react-router-dom"
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card"
import type { OHLaoSchedulerAccount } from "@/lib/api-types"
import { accountErrorRatePercent } from "@/features/dashboard/workbench-alerts-center"

export const HomeStandaloneSummary = memo(function HomeStandaloneSummary({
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
    <Card className="ops-surface rounded-[var(--ui-panel-radius)] border shadow-none">
      <CardHeader className="flex flex-col gap-2 pb-2 sm:flex-row sm:items-center sm:justify-between">
        <div>
          <CardTitle className="text-sm font-semibold">纯上游监控摘要</CardTitle>
          <p className="mt-0.5 text-xs text-muted-foreground">未连接 Sub2API，仅监控上游渠道。</p>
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
      <CardContent className="grid grid-cols-3 divide-x divide-border/70 border-t border-border/70 pt-3">
        <div className="pr-3">
          <p className="text-[0.75rem] text-muted-foreground">已接渠道</p>
          <p className="mt-1 font-mono text-base font-semibold tabular-nums text-foreground">{loading ? "—" : total}</p>
        </div>
        <div className="px-3">
          <p className="text-[0.75rem] text-muted-foreground">开启监控</p>
          <p className={`mt-1 font-mono text-base font-semibold tabular-nums ${enabled > 0 ? "text-success" : "text-foreground"}`}>{loading ? "—" : enabled}</p>
        </div>
        <div className="pl-3">
          <p className="text-[0.75rem] text-muted-foreground">采集异常</p>
          <p className={`mt-1 font-mono text-base font-semibold tabular-nums ${failed > 0 ? "text-danger" : "text-foreground"}`}>
            {loading ? "—" : failed}
          </p>
        </div>
      </CardContent>
    </Card>
  )
})

export const HomeHealthSummary = memo(function HomeHealthSummary({
  accounts,
  loading,
}: {
  accounts: OHLaoSchedulerAccount[]
  loading: boolean
}) {
  const unavailable = accounts.filter((account) => !account.schedulable)
  const erroring = accounts.filter((account) => account.requests_1h > 0 && accountErrorRatePercent(account) >= 10)
  const slow = accounts.filter((account) => (account.ttft_p90_ms ?? account.ttft_p50_ms ?? 0) > 6_000)
  const attention = new Set([...unavailable, ...erroring, ...slow].map((account) => account.id))
  const requestErrors = accounts.reduce((sum, account) => sum + Math.max(0, account.errors_1h || 0), 0)
  const healthyCount = Math.max(0, accounts.length - unavailable.length)

  const metrics = [
    {
      label: "可用账号",
      value: loading ? "—" : `${healthyCount}/${accounts.length}`,
      icon: Activity,
      tone: loading || accounts.length === 0 ? "text-foreground" : unavailable.length > 0 ? "text-warning" : "text-success",
      iconTone: loading || accounts.length === 0 ? "text-muted-foreground/65" : unavailable.length > 0 ? "text-warning" : "text-success",
    },
    {
      label: "需处理",
      value: loading ? "—" : String(attention.size),
      icon: CircleAlert,
      tone: !loading && attention.size > 0 ? "text-danger" : "text-foreground",
      iconTone: !loading && attention.size > 0 ? "text-danger" : "text-muted-foreground/65",
    },
    {
      label: "1h 错误",
      value: loading ? "—" : String(requestErrors),
      icon: AlertTriangle,
      tone: !loading && requestErrors > 0 ? "text-warning" : "text-foreground",
      iconTone: !loading && requestErrors > 0 ? "text-warning" : "text-muted-foreground/65",
    },
    {
      label: "慢源",
      value: loading ? "—" : String(slow.length),
      icon: Clock3,
      tone: !loading && slow.length > 0 ? "text-warning" : "text-foreground",
      iconTone: !loading && slow.length > 0 ? "text-warning" : "text-muted-foreground/65",
    },
  ]

  return (
    <Card className="ops-surface rounded-[var(--ui-panel-radius)] border py-2.5">
      <CardContent className="flex flex-col gap-2.5 px-4 py-0 lg:flex-row lg:items-center lg:justify-between">
        <div className="flex min-w-0 items-center gap-2">
          <span className="text-xs font-semibold text-foreground">号池运行健康</span>
          <span className="hidden text-xs text-muted-foreground sm:inline">· 调度节点实时遥测</span>
        </div>

        <div className="flex flex-wrap items-center gap-3">
          <div className="grid grid-cols-2 divide-border/70 sm:flex sm:items-center sm:divide-x">
            {metrics.map((metric) => (
              <div
                key={metric.label}
                className="flex min-w-0 items-center gap-1.5 py-0.5 pr-3 sm:px-3 sm:first:pl-0"
              >
                <metric.icon className={`size-3.5 shrink-0 ${metric.iconTone}`} />
                <span className="truncate text-xs text-muted-foreground">{metric.label}</span>
                <span className={`font-mono text-xs font-semibold tabular-nums ${metric.tone}`}>{metric.value}</span>
              </div>
            ))}
          </div>

          <Link
            to="/status"
            className="inline-flex h-7 shrink-0 items-center gap-1 rounded-[var(--ui-radius)] px-2 text-xs font-medium text-muted-foreground transition-colors hover:bg-muted/70 hover:text-foreground"
          >
            <Server className="size-3.5" />
            状态监控
            <ArrowRight className="size-3" />
          </Link>
        </div>
      </CardContent>
    </Card>
  )
})
