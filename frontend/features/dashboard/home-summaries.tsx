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
      <CardContent className="grid grid-cols-3 gap-2 pt-0">
        <div className="rounded-[var(--ui-radius)] border border-border/80 bg-background/60 px-3 py-2">
          <p className="text-[0.75rem] text-muted-foreground">已接渠道</p>
          <p className="mt-0.5 text-sm font-bold tabular-nums">{loading ? "读取中" : total}</p>
        </div>
        <div className="rounded-[var(--ui-radius)] border border-border/80 bg-background/60 px-3 py-2">
          <p className="text-[0.75rem] text-muted-foreground">开启监控</p>
          <p className="mt-0.5 text-sm font-bold tabular-nums text-success">{loading ? "读取中" : enabled}</p>
        </div>
        <div className="rounded-[var(--ui-radius)] border border-border/80 bg-background/60 px-3 py-2">
          <p className="text-[0.75rem] text-muted-foreground">采集异常</p>
          <p className={`mt-0.5 text-sm font-bold tabular-nums ${failed > 0 ? "text-danger" : "text-success"}`}>
            {loading ? "读取中" : failed}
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
    <Card className="ops-surface ops-card-motion rounded-[var(--ui-panel-radius)] border py-2.5 shadow-none">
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
                <span className="truncate text-[0.75rem] text-muted-foreground">{metric.label}</span>
                <span className={`font-mono text-xs font-semibold tabular-nums ${metric.tone}`}>{metric.value}</span>
              </div>
            ))}
          </div>

          <Link
            to="/status"
            className="inline-flex h-8 shrink-0 items-center gap-1.5 rounded-[var(--ui-radius)] border border-border/80 bg-background/60 px-2.5 text-xs font-medium text-foreground transition-colors hover:border-brand/45 hover:bg-brand/5"
          >
            <Server className="size-3.5 text-muted-foreground" />
            状态监控
            <ArrowRight className="size-3.5" />
          </Link>
        </div>
      </CardContent>
    </Card>
  )
})
