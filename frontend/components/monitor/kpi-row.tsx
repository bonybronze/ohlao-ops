"use client"

import { ArrowUpRight, CircleDollarSign, DollarSign, MessageSquare, Wallet } from "lucide-react"
import { Card } from "@/components/ui/card"
import { cn } from "@/lib/utils"
import { useDashboardSummary, useOHLaoBillingSummary, useRateChanges } from "@/lib/queries"
import { money } from "@/lib/format"
import type { LucideIcon } from "lucide-react"
import type { ReactNode } from "react"

interface Kpi {
  label: string
  value: ReactNode
  icon: LucideIcon
  iconBg: string
  iconColor: string
  footer: ReactNode
}

function countTodayChanges(changes: { changed_at: string }[]) {
  const startOfDay = new Date()
  startOfDay.setHours(0, 0, 0, 0)
  return changes.filter((c) => new Date(c.changed_at) >= startOfDay).length
}

export function KpiRow() {
  const summary = useDashboardSummary()
  const billing = useOHLaoBillingSummary()
  const recentChanges = useRateChanges(1, 100)

  const data = summary.data
  const total = data?.total_channels ?? 0
  const active = data?.active_channels ?? 0
  const failed = data?.failed_channels ?? 0
  const totalBalance = data?.total_balance ?? 0
  const todayTotalCost = data?.today_total_cost ?? 0
  const totalCost = data?.total_cost ?? 0
  const lowest = data?.lowest_balance ?? null
  const billingReady = billing.data?.source.connected === true
  const todayRevenue = billing.data?.today_customer_revenue ?? 0

  const todayChangeCount = countTodayChanges(recentChanges.data?.items ?? [])

  const kpis: Kpi[] = [
    {
      label: "总余额",
      value: money(totalBalance),
      icon: DollarSign,
      iconBg: "bg-brand/10",
      iconColor: "text-brand",
      footer: lowest ? (
        <span className="text-muted-foreground">
          {"最低："}
          <span className="font-medium text-foreground">{lowest.name}</span>
          {" "}
          <span className="text-warning">{money(lowest.balance)}</span>
        </span>
      ) : (
        <span className="text-muted-foreground">{"—"}</span>
      ),
    },
    {
      label: "今日客户收入",
      value: billingReady ? money(todayRevenue) : "—",
      icon: CircleDollarSign,
      iconBg: "bg-success/10",
      iconColor: "text-success",
      footer: (
        <span className="text-muted-foreground">
          {billingReady
            ? `${billing.data?.today_requests ?? 0} 次请求 · 已排除内部账号`
            : billing.loading ? "正在读取客户账本" : "纯上游模式 · 待接入主站"}
        </span>
      ),
    },
    {
      label: "今日渠道成本",
      value: money(todayTotalCost),
      icon: Wallet,
      iconBg: "bg-warning/10",
      iconColor: "text-warning",
      footer: (
        <span className="text-muted-foreground">
          {todayTotalCost > 0 ? "按渠道扣款统计" : "今日暂无成本"}
        </span>
      ),
    },
    {
      label: "累计渠道成本",
      value: money(totalCost),
      icon: DollarSign,
      iconBg: "bg-brand/10",
      iconColor: "text-brand",
      footer: (
        <span className="text-muted-foreground">
          {totalCost > 0 ? "全渠道累计成本" : "暂无累计成本"}
        </span>
      ),
    },
    {
      label: "渠道状态",
      value: (
        <span>
          {active}
          <span className="mx-1 text-lg font-normal text-muted-foreground">{"/"}</span>
          <span className="text-lg font-normal text-muted-foreground">{total}</span>
        </span>
      ),
      icon: MessageSquare,
      iconBg: "bg-success/10",
      iconColor: "text-success",
      footer: (
        <span className="text-muted-foreground">
          <span className="text-success font-medium">{active} 健康</span>
          {failed > 0 ? (
            <>
              {" · "}
              <span className="text-danger font-medium">{failed} 失败</span>
            </>
          ) : null}
        </span>
      ),
    },
    {
      label: "今日倍率变动",
      value: (
        <span className={cn(todayChangeCount > 0 ? "text-danger" : "text-foreground")}>
          {todayChangeCount}
        </span>
      ),
      icon: ArrowUpRight,
      iconBg: "bg-danger/10",
      iconColor: "text-danger",
      footer: (
        <span className="text-muted-foreground">
          {todayChangeCount > 0 ? `检测到 ${todayChangeCount} 次变动` : "今日无变动"}
        </span>
      ),
    },
  ]

  return (
    <div className="grid grid-cols-1 gap-3 @min-[560px]:grid-cols-2 @min-[800px]:grid-cols-3 @min-[1160px]:grid-cols-6">
      {kpis.map((k, index) => (
        <Card
          key={k.label}
          className={cn(
            "relative min-w-0 gap-2 border p-2.5 shadow-none transition-colors",
            index === 0 ? "ops-kpi-hero" : "ops-surface",
          )}
        >
          <div className="flex min-w-0 flex-col">
            <span className="min-h-5 pr-6 text-xs text-muted-foreground">{k.label}</span>
            <p className="mt-1 font-mono text-lg font-semibold tracking-tight text-foreground tabular-nums">{k.value}</p>
            <p className="mt-1 min-w-0 text-xs">{k.footer}</p>
          </div>
          <span className={cn("absolute right-2.5 top-2.5 flex size-5 items-center justify-center rounded-sm", k.iconBg)}>
            <k.icon className={cn("size-3", k.iconColor)} />
          </span>
        </Card>
      ))}
    </div>
  )
}
