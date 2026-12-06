"use client"

import { memo, useMemo, type ReactNode } from "react"
import { ArrowUpRight, CircleDollarSign, DollarSign, Scale, ShieldCheck, Wallet } from "lucide-react"
import { Card } from "@/components/ui/card"
import { cn } from "@/lib/utils"
import { useDashboardSummary, useOHLaoBillingSummary, useRateChanges } from "@/lib/queries"
import { money } from "@/lib/format"
import type { LucideIcon } from "lucide-react"

interface SecondaryKpi {
  label: string
  value: ReactNode
  icon: LucideIcon
  iconBg: string
  iconColor: string
  footer: ReactNode
  dots?: Array<"success" | "danger" | "idle">
}

function countTodayChanges(changes: { changed_at: string }[]) {
  const startOfDay = new Date()
  startOfDay.setHours(0, 0, 0, 0)
  return changes.filter((c) => new Date(c.changed_at) >= startOfDay).length
}

function buildHealthDots(active: number, failed: number, total: number, count = 12): Array<"success" | "danger" | "idle"> {
  if (total <= 0) return Array.from({ length: count }, () => "idle")
  const failedDots = failed > 0 ? Math.max(1, Math.round((failed / total) * count)) : 0
  const activeDots = active > 0 ? Math.max(1, Math.min(count - failedDots, Math.round((active / total) * count))) : 0
  return Array.from({ length: count }, (_, idx) => {
    if (idx < activeDots) return "success"
    if (idx < activeDots + failedDots) return "danger"
    return "idle"
  })
}

export const KpiRow = memo(function KpiRow() {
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
  const billingReady = billing.data?.source?.connected === true
  const billingLoading = billing.loading
  const todayRevenue = billing.data?.today_customer_revenue ?? 0
  const todaySpread = todayRevenue - todayTotalCost

  const todayChangeCount = useMemo(
    () => countTodayChanges(recentChanges.data?.items ?? []),
    [recentChanges.data?.items],
  )
  const healthDots = useMemo(
    () => buildHealthDots(active, failed, total, 12),
    [active, failed, total],
  )

  const secondaryKpis = useMemo<SecondaryKpi[]>(() => [
    {
      label: "累计渠道成本",
      value: money(totalCost),
      icon: DollarSign,
      iconBg: "bg-brand/10",
      iconColor: "text-brand",
      footer: (
        <span className="text-muted-foreground">
          {totalCost > 0 ? "全渠道累计统计" : "暂无累计成本"}
        </span>
      ),
    },
    {
      label: "渠道健康状态",
      value: (
        <span className="inline-flex items-baseline gap-1">
          <span>{active}</span>
          <span className="text-sm font-normal text-muted-foreground">/ {total}</span>
        </span>
      ),
      icon: ShieldCheck,
      iconBg: "bg-success/10",
      iconColor: "text-success",
      dots: healthDots,
      footer: (
        <span className="text-muted-foreground">
          <span className="font-medium text-success">{active} 健康</span>
          {failed > 0 ? (
            <>
              {" · "}
              <span className="font-medium text-danger">{failed} 异常</span>
            </>
          ) : (
            " · 稳定运行"
          )}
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
          {todayChangeCount > 0 ? `今日检测到 ${todayChangeCount} 次变更` : "今日倍率平稳"}
        </span>
      ),
    },
    {
      label: billingReady ? "今日账面毛利差" : "模式覆盖范围",
      value: billingReady ? (
        <span className={cn(todaySpread < 0 ? "text-danger" : "text-success")}>
          {todaySpread >= 0 ? `+${money(todaySpread)}` : money(todaySpread)}
        </span>
      ) : (
        <span>{total} 个上游</span>
      ),
      icon: Scale,
      iconBg: billingReady ? (todaySpread < 0 ? "bg-danger/10" : "bg-success/10") : "bg-brand/10",
      iconColor: billingReady ? (todaySpread < 0 ? "text-danger" : "text-success") : "text-brand",
      footer: (
        <span className="text-muted-foreground">
          {billingReady
            ? "今日客户收入 − 渠道成本"
            : billingLoading ? "正在读取客户账本" : "纯上游模式 · 待接入主站"}
        </span>
      ),
    },
  ], [active, billingLoading, billingReady, failed, healthDots, todayChangeCount, todaySpread, total, totalCost])

  return (
    <div className="grid grid-cols-1 gap-3 lg:grid-cols-12">
      <Card className="ops-kpi-hero ops-card-motion flex min-w-0 flex-col justify-between gap-3 rounded-[var(--ui-panel-radius)] border p-4 shadow-none lg:col-span-5">
        <div className="flex items-start justify-between gap-3">
          <div className="min-w-0">
            <div className="flex items-center gap-2">
              <span className="text-xs font-medium text-muted-foreground">当前总余额</span>
              <span className="inline-flex items-center gap-1 rounded-full border border-border/70 bg-background/60 px-2 py-0.5 text-[0.75rem] text-muted-foreground">
                <span className={cn("size-1.5 rounded-full", failed > 0 ? "bg-warning" : "bg-success")} />
                {total} 渠道快照
              </span>
            </div>
            <p className="mt-1.5 font-mono text-3xl font-semibold tracking-tight text-foreground tabular-nums">
              {money(totalBalance)}
            </p>
          </div>
          <span className="flex size-8 shrink-0 items-center justify-center rounded-md bg-brand/12 text-brand">
            <CircleDollarSign className="size-4" />
          </span>
        </div>

        <div className="grid grid-cols-2 gap-2.5">
          <div className="min-w-0 rounded-md border border-border/70 bg-background/55 px-3 py-2">
            <div className="flex items-center justify-between gap-1">
              <span className="text-[0.75rem] text-muted-foreground">今日客户收入</span>
              <span className="size-1.5 rounded-full bg-success" />
            </div>
            <p className="mt-0.5 font-mono text-base font-semibold text-success tabular-nums">
              {billingReady ? money(todayRevenue) : "—"}
            </p>
            <p className="mt-0.5 truncate text-[0.75rem] text-muted-foreground">
              {billingReady
                ? `${billing.data?.today_requests ?? 0} 次请求 · 排除内部号`
                : billing.loading ? "读取中…" : "未接入主站账本"}
            </p>
          </div>
          <div className="min-w-0 rounded-md border border-border/70 bg-background/55 px-3 py-2">
            <div className="flex items-center justify-between gap-1">
              <span className="text-[0.75rem] text-muted-foreground">今日渠道成本</span>
              <Wallet className="size-3 text-warning" />
            </div>
            <p className="mt-0.5 font-mono text-base font-semibold text-warning tabular-nums">
              {money(todayTotalCost)}
            </p>
            <p className="mt-0.5 truncate text-[0.75rem] text-muted-foreground">
              {todayTotalCost > 0 ? "按渠道余额扣减统计" : "今日暂无扣减"}
            </p>
          </div>
        </div>

        <div className="flex items-center justify-between gap-2 border-t border-border/60 pt-2 text-xs">
          {lowest ? (
            <span className="truncate text-muted-foreground">
              最低余额：<span className="font-medium text-foreground">{lowest.name}</span>{" "}
              <span className="font-mono text-warning tabular-nums">{money(lowest.balance)}</span>
            </span>
          ) : (
            <span className="text-muted-foreground">最低余额渠道：暂无告警</span>
          )}
        </div>
      </Card>

      <div className="grid grid-cols-1 gap-3 sm:grid-cols-2 lg:col-span-7">
        {secondaryKpis.map((k) => (
          <Card
            key={k.label}
            className="ops-surface ops-card-motion relative flex min-w-0 flex-col justify-between gap-2 rounded-[var(--ui-panel-radius)] border p-3.5 shadow-none"
          >
            <div className="flex items-start justify-between gap-2">
              <div className="min-w-0">
                <span className="text-xs text-muted-foreground">{k.label}</span>
                <p className="mt-1 font-mono text-xl font-semibold tracking-tight text-foreground tabular-nums">
                  {k.value}
                </p>
              </div>
              <span className={cn("flex size-6 shrink-0 items-center justify-center rounded-sm", k.iconBg)}>
                <k.icon className={cn("size-3.5", k.iconColor)} />
              </span>
            </div>
            <div className="space-y-1.5">
              {k.dots ? (
                <div className="flex items-center gap-1" aria-hidden="true">
                  {k.dots.map((tone, idx) => (
                    <span
                      key={idx}
                      className={cn(
                        "h-1.5 flex-1 rounded-full",
                        tone === "success"
                          ? "bg-success/80"
                          : tone === "danger"
                            ? "bg-danger/85"
                            : "bg-muted-foreground/20",
                      )}
                    />
                  ))}
                </div>
              ) : null}
              <p className="truncate text-[0.75rem]">{k.footer}</p>
            </div>
          </Card>
        ))}
      </div>
    </div>
  )
})
