import { memo, useMemo, type ReactNode } from "react"
import { ArrowUpRight, CircleDollarSign, DollarSign, Scale, ShieldCheck } from "lucide-react"
import { RollingNumber } from "@/components/charts/kinetic"
import { Card } from "@/components/ui/card"
import { RouterSafeLink } from "@/components/ui/router-safe-link"
import { cn } from "@/lib/utils"
import { useDashboardSummary, useOHLaoBillingSummary } from "@/lib/queries"
import { money } from "@/lib/format"
import type { LucideIcon } from "lucide-react"

interface SecondaryKpi {
  label: string
  to: string
  title: string
  value: ReactNode
  icon: LucideIcon
  footer: ReactNode
  dots?: Array<"success" | "danger" | "idle">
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

  const todayChangeCount = data?.today_rate_change_count ?? 0
  const healthDots = useMemo(
    () => buildHealthDots(active, failed, total, 12),
    [active, failed, total],
  )

  const secondaryKpis = useMemo<SecondaryKpi[]>(() => [
    {
      label: "累计渠道成本",
      to: "/ledger",
      title: "前往经营账本核对历史渠道成本与日结",
      value: <RollingNumber value={money(totalCost)} />,
      icon: DollarSign,
      footer: (
        <span className="text-muted-foreground">
          {totalCost > 0 ? "全渠道累计统计" : "暂无累计成本"}
        </span>
      ),
    },
    {
      label: "渠道健康状态",
      to: failed > 0 ? "/channels?filter=failed" : "/channels",
      title: failed > 0 ? "直达异常渠道列表排查报错" : "查看全部上游渠道监控卡片",
      value: (
        <span className="inline-flex items-baseline gap-1 font-mono">
          <RollingNumber value={String(active)} showDelta={false} />
          <span className="text-sm font-normal text-muted-foreground">/ {total}</span>
        </span>
      ),
      icon: ShieldCheck,
      dots: healthDots,
      footer: (
        <span className="text-muted-foreground">
          <span className={cn("font-medium", active > 0 ? "text-success" : "text-foreground")}>{active} 健康</span>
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
      to: "/scheduler?tab=rates",
      title: "前往分组运营 · 倍率守卫核对上游倍率变动与倒挂风险",
      value: (
        <RollingNumber
          value={String(todayChangeCount)}
          className={cn(todayChangeCount > 0 ? "text-brand" : "text-foreground")}
        />
      ),
      icon: ArrowUpRight,
      footer: (
        <span className="text-muted-foreground">
          {todayChangeCount > 0 ? `今日检测到 ${todayChangeCount} 次变更` : "今日倍率平稳"}
        </span>
      ),
    },
    {
      label: billingReady ? "今日账面毛利差" : "模式覆盖范围",
      to: billingReady ? "/analysis" : "/channels",
      title: billingReady ? "前往经营总览核对今日营收、成本与毛利" : "管理已接入上游渠道",
      value: billingReady ? (
        <RollingNumber
          value={todaySpread > 0 ? `+${money(todaySpread)}` : money(todaySpread)}
          className={cn(
            todaySpread < 0 ? "text-danger" : todaySpread > 0 ? "text-success" : "text-foreground",
          )}
        />
      ) : (
        <span className="inline-flex items-baseline gap-1">
          <RollingNumber value={String(total)} showDelta={false} />
          <span className="font-sans text-sm font-medium text-muted-foreground">个上游</span>
        </span>
      ),
      icon: Scale,
      footer: (
        <span className="text-muted-foreground">
          {billingReady
            ? "今日客户收入 − 渠道成本"
            : billingLoading ? "读取客户账本中…" : "纯上游模式 · 待接入主站"}
        </span>
      ),
    },
  ], [active, billingLoading, billingReady, failed, healthDots, todayChangeCount, todaySpread, total, totalCost])

  return (
    <div className="grid grid-cols-1 gap-3 lg:grid-cols-12">
      <RouterSafeLink
        to="/channels"
        title="点击前往渠道列表查看余额分布与低余额告警"
        className="group block ops-panel-radius focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring lg:col-span-5"
      >
        <Card data-interactive="true" className="ops-kpi-hero ops-card-motion flex h-full min-w-0 flex-col justify-between gap-4 ops-panel-radius border p-5 transition-colors">
        <div className="flex items-start justify-between gap-3">
          <div className="min-w-0">
            <div className="flex items-center gap-2">
              <span className="text-xs font-semibold text-[var(--ops-on-inverse-muted)]">当前总余额</span>
              <span className="inline-flex items-center gap-1.5 text-xs text-[var(--ops-on-inverse-muted)]">
                <span className={cn("size-1.5 rounded-full", failed > 0 ? "bg-[var(--ops-status-warning-on-inverse)]" : total > 0 ? "bg-[var(--ops-status-success-on-inverse)]" : "bg-[var(--ops-on-inverse-muted)]")} />
                {total} 渠道快照
              </span>
            </div>
            <p className="ops-num-hero tabular-nums mt-2 font-mono text-[2.125rem] leading-none text-[var(--ops-on-inverse)]">
              <RollingNumber value={money(totalBalance)} />
            </p>
          </div>
          <CircleDollarSign className="mt-0.5 size-4 shrink-0 text-[var(--ops-on-inverse-muted)] transition-colors group-hover:text-[var(--ops-on-inverse)]" />
        </div>

        <div className="grid grid-cols-2 divide-x divide-[var(--ops-inverse-border)] border-t border-[var(--ops-inverse-border)] pt-3">
          <div className="min-w-0 pr-3">
            <span className="text-xs font-medium text-[var(--ops-on-inverse-muted)]">今日客户收入</span>
            <p
              className={cn(
                "ops-num-primary mt-1 font-mono text-base",
                billingReady && todayRevenue > 0 ? "text-[var(--ops-status-success-on-inverse)]" : "text-[var(--ops-on-inverse)]",
              )}
            >
              {billingReady ? <RollingNumber value={money(todayRevenue)} /> : "—"}
            </p>
            <p className="mt-0.5 truncate text-xs text-[var(--ops-on-inverse-muted)]">
              {billingReady
                ? `${billing.data?.today_requests ?? 0} 次请求 · 排除内部号`
                : billing.loading ? "读取中…" : "未接入主站账本"}
            </p>
          </div>
          <div className="min-w-0 pl-3.5">
            <span className="text-xs font-medium text-[var(--ops-on-inverse-muted)]">今日渠道成本</span>
            <p
              className={cn(
                "ops-num-primary mt-1 font-mono text-base",
                todayTotalCost > 0 ? "text-[var(--ops-status-warning-on-inverse)]" : "text-[var(--ops-on-inverse)]",
              )}
            >
              <RollingNumber value={money(todayTotalCost)} />
            </p>
            <p className="mt-0.5 truncate text-xs text-[var(--ops-on-inverse-muted)]">
              {todayTotalCost > 0 ? "按渠道余额扣减统计" : "今日暂无扣减"}
            </p>
          </div>
        </div>

        <div className="flex items-center justify-between gap-2 border-t border-[var(--ops-inverse-border)] pt-2.5 text-xs">
          {lowest ? (
            <span className="truncate text-[var(--ops-on-inverse-muted)]">
              最低余额：<span className="font-semibold text-[var(--ops-on-inverse)]">{lowest.name}</span>{" "}
              <span className={cn("ops-num-secondary tabular-nums font-mono", (lowest.balance ?? 0) < 0 ? "text-[var(--ops-status-danger-on-inverse)]" : "text-[var(--ops-status-warning-on-inverse)]")}>
                {money(lowest.balance)}
              </span>
            </span>
          ) : (
            <span className="text-[var(--ops-on-inverse-muted)]">最低余额渠道：暂无告警</span>
          )}
        </div>
      </Card>
      </RouterSafeLink>

      <div className="grid grid-cols-2 gap-3 lg:col-span-7">
        {secondaryKpis.map((k) => (
          <RouterSafeLink
            key={k.label}
            to={k.to}
            title={k.title}
            className="group block ops-panel-radius focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring"
          >
            <Card data-interactive="true" className="ops-surface ops-card-motion relative flex h-full min-w-0 flex-col justify-between gap-3 ops-panel-radius border p-4 transition-colors">
              <div className="flex items-start justify-between gap-2">
                <div className="min-w-0">
                  <span className="text-xs font-medium text-muted-foreground">{k.label}</span>
                  <p className="ops-num-primary tabular-nums mt-1.5 text-[1.375rem] leading-tight text-[var(--ops-text-strong)]">
                    {k.value}
                  </p>
                </div>
                <k.icon className="mt-0.5 size-4 shrink-0 text-muted-foreground/55 transition-colors group-hover:text-foreground/80" />
              </div>
              <div className="space-y-1.5">
                {k.dots ? (
                  <div className="flex h-[2.5px] w-full overflow-hidden rounded-full bg-muted/65" aria-hidden="true">
                    {active > 0 && total > 0 ? (
                      <span
                        className="h-full bg-success/85 transition-[width] duration-[var(--ops-dur-slow)] ease-out"
                        style={{ width: `${Math.min(100, (active / total) * 100)}%` }}
                      />
                    ) : null}
                    {failed > 0 && total > 0 ? (
                      <span
                        className="h-full bg-danger/85 transition-[width] duration-[var(--ops-dur-slow)] ease-out"
                        style={{ width: `${Math.min(100, (failed / total) * 100)}%` }}
                      />
                    ) : null}
                  </div>
                ) : null}
                <p className="truncate text-xs">{k.footer}</p>
              </div>
            </Card>
          </RouterSafeLink>
        ))}
      </div>
    </div>
  )
})
