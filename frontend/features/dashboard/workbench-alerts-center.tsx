"use client"

import { memo, useMemo, useState } from "react"
import { ArrowRight, CheckCircle2, ChevronDown, ChevronUp, ShieldAlert, Wallet } from "lucide-react"
import { Link } from "react-router-dom"
import { Badge } from "@/components/ui/badge"
import { Card, CardContent, CardHeader } from "@/components/ui/card"
import { money } from "@/lib/format"
import type {
  CaptchaConfig,
  Channel,
  OHLaoGroupStatusItem,
  OHLaoRateGuardStatus,
  OHLaoSchedulerAccount,
  OHLaoSchedulerGroup,
  SecurityOverviewResponse,
} from "@/lib/api-types"

export function accountErrorRatePercent(account: OHLaoSchedulerAccount) {
  const rate = Number(account.error_rate_1h)
  if (!Number.isFinite(rate)) return 0
  return rate > 1 ? rate : rate * 100
}

interface WorkbenchAlertItem {
  id: string
  severity: "critical" | "warning"
  category: string
  title: string
  detail: string
  count: number
  to: string
  cta: string
}

export const WorkbenchAlertsCenter = memo(function WorkbenchAlertsCenter({
  sub2Connected,
  channels,
  schedulerAccounts,
  schedulerGroups,
  groupStatuses,
  rateGuard,
  captchas,
  securityOverview,
  loading,
  embedded = false,
}: {
  sub2Connected: boolean
  channels: Channel[]
  schedulerAccounts: OHLaoSchedulerAccount[]
  schedulerGroups: OHLaoSchedulerGroup[]
  groupStatuses: OHLaoGroupStatusItem[]
  rateGuard: OHLaoRateGuardStatus | null
  captchas: CaptchaConfig[]
  securityOverview?: SecurityOverviewResponse | null
  loading: boolean
  embedded?: boolean
}) {
  const alerts = useMemo<WorkbenchAlertItem[]>(() => {
    const items: WorkbenchAlertItem[] = []

    const failedChannels = channels.filter((c) => c.monitor_enabled !== false && Boolean(c.last_error?.trim()))
    if (failedChannels.length > 0) {
      const sample = failedChannels.slice(0, 3).map((c) => c.name).join("、")
      items.push({
        id: "channel-errors",
        severity: "critical",
        category: "渠道异常",
        title: `${failedChannels.length} 个上游渠道采集 / 登录失败`,
        detail: `受影响：${sample}${failedChannels.length > 3 ? " 等" : ""}`,
        count: failedChannels.length,
        to: "/channels?filter=failed",
        cta: "排查渠道",
      })
    }

    const exhaustedChannels = channels.filter(
      (c) => c.monitor_enabled !== false && c.last_balance != null && c.last_balance <= 0,
    )
    if (exhaustedChannels.length > 0) {
      const sample = exhaustedChannels.slice(0, 3).map((c) => c.name).join("、")
      items.push({
        id: "channel-exhausted",
        severity: "critical",
        category: "余额耗尽",
        title: `${exhaustedChannels.length} 个渠道可用余额已归零或透支`,
        detail: `急需充值 / 换卡：${sample}${exhaustedChannels.length > 3 ? " 等" : ""}`,
        count: exhaustedChannels.length,
        to: "/channels?filter=depleted",
        cta: "去充值",
      })
    }

    const lowBalanceChannels = channels.filter(
      (c) =>
        c.monitor_enabled !== false &&
        c.last_balance != null &&
        c.last_balance > 0 &&
        c.balance_threshold > 0 &&
        c.last_balance < c.balance_threshold,
    )
    if (lowBalanceChannels.length > 0) {
      const sample = lowBalanceChannels
        .slice(0, 3)
        .map((c) => `${c.name}(${money(c.last_balance ?? 0)})`)
        .join("、")
      items.push({
        id: "channel-low-balance",
        severity: "warning",
        category: "低余额预警",
        title: `${lowBalanceChannels.length} 个渠道余额低于告警阈值`,
        detail: sample,
        count: lowBalanceChannels.length,
        to: "/channels?filter=low",
        cta: "查看渠道",
      })
    }

    if (sub2Connected) {
      if (rateGuard && ((rateGuard.inverted_accounts ?? 0) > 0 || rateGuard.paused_groups > 0 || rateGuard.state === "failed" || rateGuard.state === "degraded")) {
        const inverted = rateGuard.inverted_accounts ?? 0
        const critical = inverted > 0 || rateGuard.state === "failed"
        const rateGuardStateLabel: Record<string, string> = {
          failed: "本轮失败",
          degraded: "降级运行",
          stale: "已过期",
          partial: "部分待续跑",
          unknown: "待扫描",
          disabled: "仅观测",
        }
        items.push({
          id: "rate-guard-alert",
          severity: critical ? "critical" : "warning",
          category: "倍率守护",
          title:
            inverted > 0
              ? `检测到 ${inverted} 个账户存在倍率倒挂风险`
              : rateGuard.paused_groups > 0
                ? `倍率守卫已暂停 ${rateGuard.paused_groups} 个倒挂分组`
                : `倍率守护巡检异常（${rateGuardStateLabel[rateGuard.state] ?? rateGuard.state}）`,
          detail: `当前暂停分组 ${rateGuard.paused_groups} · 豁免 ${rateGuard.exempt_relations}`,
          count: Math.max(1, inverted || rateGuard.paused_groups),
          to: "/scheduler?tab=rates",
          cta: "前往倍率守卫",
        })
      }

      const badGroups = groupStatuses.filter((g) => g.status === "unavailable" || g.status === "degraded" || g.status === "warning")
      if (badGroups.length > 0) {
        const unavailCount = badGroups.filter((g) => g.status === "unavailable").length
        const sample = badGroups.slice(0, 3).map((g) => g.group_name).join("、")
        items.push({
          id: "group-status-alert",
          severity: unavailCount > 0 ? "critical" : "warning",
          category: "分组健康",
          title:
            unavailCount > 0
              ? `${unavailCount} 个业务分组不可用，${badGroups.length - unavailCount} 个需观察`
              : `${badGroups.length} 个分组近 1 小时存在延迟或错率波动`,
          detail: `分组：${sample}${badGroups.length > 3 ? " 等" : ""}`,
          count: badGroups.length,
          to: "/status",
          cta: "查看状态",
        })
      }

      const unavailableAccounts = schedulerAccounts.filter((a) => !a.schedulable)
      if (unavailableAccounts.length > 0) {
        const sample = unavailableAccounts.slice(0, 3).map((a) => a.name).join("、")
        items.push({
          id: "scheduler-unavail",
          severity: "warning",
          category: "调度暂停",
          title: `${unavailableAccounts.length} 个主站来源处于不可调度 / 冷却状态`,
          detail: `来源：${sample}${unavailableAccounts.length > 3 ? " 等" : ""}`,
          count: unavailableAccounts.length,
          to: "/scheduler",
          cta: "分组运营",
        })
      }

      const highErrAccounts = schedulerAccounts.filter((a) => a.requests_1h > 0 && accountErrorRatePercent(a) >= 10)
      if (highErrAccounts.length > 0) {
        const sample = highErrAccounts.slice(0, 3).map((a) => a.name).join("、")
        items.push({
          id: "runtime-high-err",
          severity: "critical",
          category: "高错率告警",
          title: `${highErrAccounts.length} 个来源近 1 小时错误率 >= 10%`,
          detail: `异常来源：${sample}${highErrAccounts.length > 3 ? " 等" : ""}`,
          count: highErrAccounts.length,
          to: "/runtime/alerts",
          cta: "异常明细",
        })
      }

      const lowGroups = schedulerGroups.filter((g) => (g.low_balance_channel_count ?? 0) > 0)
      if (lowGroups.length > 0) {
        const sample = lowGroups.slice(0, 3).map((g) => g.name).join("、")
        items.push({
          id: "group-low-balance",
          severity: "warning",
          category: "分组额度",
          title: `${lowGroups.length} 个调度分组关联渠道余额偏低`,
          detail: `分组：${sample}${lowGroups.length > 3 ? " 等" : ""}`,
          count: lowGroups.length,
          to: "/scheduler",
          cta: "查看分组额度",
        })
      }
    }

    const captchaIssues = captchas.filter(
      (cp) => cp.enabled && ((cp.last_balance != null && cp.last_balance <= 1) || Boolean(cp.balance_error?.trim())),
    )
    if (captchaIssues.length > 0) {
      const sample = captchaIssues.slice(0, 2).map((cp) => cp.name).join("、")
      items.push({
        id: "captcha-balance",
        severity: "warning",
        category: "打码余额",
        title: `${captchaIssues.length} 个打码平台余额见底或检测异常`,
        detail: `平台：${sample}`,
        count: captchaIssues.length,
        to: "/captcha",
        cta: "检查打码",
      })
    }

    if (securityOverview && securityOverview.active_alert_count > 0) {
      const secHigh = securityOverview.critical_count + securityOverview.high_count
      items.push({
        id: "security-center-risks",
        severity: secHigh > 0 ? "critical" : "warning",
        category: "安全威胁",
        title: `安全防护中心监测到 ${securityOverview.active_alert_count} 项未处理威胁`,
        detail: `当前安全分 ${securityOverview.score} · 严重 ${securityOverview.critical_count} · 高危 ${securityOverview.high_count}`,
        count: securityOverview.active_alert_count,
        to: "/security",
        cta: "进入安全防护",
      })
    }

    return items.sort((a, b) => (a.severity === b.severity ? b.count - a.count : a.severity === "critical" ? -1 : 1))
  }, [sub2Connected, channels, schedulerAccounts, schedulerGroups, groupStatuses, rateGuard, captchas, securityOverview])

  const [expanded, setExpanded] = useState(false)
  const criticalCount = alerts.filter((a) => a.severity === "critical").length
  const warningCount = alerts.length - criticalCount

  if (loading && alerts.length === 0) {
    return null
  }

  const statusTone = criticalCount > 0 ? "danger" : warningCount > 0 ? "warning" : "success"
  const headerBody = (
    <div className={`relative ${embedded ? "px-4 py-2.5 pl-6" : "px-4 py-3 pl-6"}`}>
      <span
        aria-hidden="true"
        className={`absolute inset-y-2.5 left-2.5 w-[3px] rounded-full ${
          statusTone === "danger" ? "bg-[var(--ops-status-danger-solid)]" : statusTone === "warning" ? "bg-[var(--ops-status-warning-solid)]" : "bg-[var(--ops-status-success-solid)]"
        }`}
      />
      {alerts.length > 0 ? (
        <div className="flex w-full min-w-0 items-center justify-between gap-3">
          <div className="flex min-w-0 flex-wrap items-center gap-x-2.5 gap-y-1.5 text-xs">
            <span className="inline-flex shrink-0 items-center gap-1.5 font-semibold text-foreground">
              <ShieldAlert className={criticalCount > 0 ? "size-3.5 shrink-0 text-danger" : "size-3.5 shrink-0 text-warning"} />
              告警与急需处理
            </span>
            {criticalCount > 0 ? (
              <span className="ops-status-solid-danger inline-flex shrink-0 items-center gap-1.5 whitespace-nowrap ops-badge-radius px-2 py-0.5 font-semibold tabular-nums shadow-sm">
                <span className="size-1.5 rounded-full bg-white" aria-hidden="true" />
                急需处理 {criticalCount}
              </span>
            ) : null}
            {warningCount > 0 ? (
              <span className="inline-flex shrink-0 items-center gap-1.5 whitespace-nowrap ops-badge-radius border border-[var(--ops-status-warning-border)] bg-[var(--ops-status-warning-bg)] px-2 py-0.5 font-semibold text-[var(--ops-status-warning-fg)] tabular-nums">
                <span className="size-1.5 rounded-full bg-[var(--ops-status-warning-solid)]" aria-hidden="true" />
                预警 {warningCount}
              </span>
            ) : null}
            <span className="shrink-0 whitespace-nowrap text-muted-foreground tabular-nums">
              共 {alerts.length} 项
            </span>
            <div className="hidden min-w-0 flex-wrap items-center gap-1.5 lg:flex">
              {alerts.slice(0, 4).map((item) => (
                <Link
                  key={item.id}
                  to={item.to}
                  title={item.title}
                  className="inline-flex shrink-0 items-center gap-1 whitespace-nowrap ops-badge-radius border border-border/70 bg-card px-2 py-0.5 text-xs text-muted-foreground tabular-nums transition-colors hover:border-[var(--ops-state-hover-border)] hover:bg-[var(--ops-state-hover)] hover:text-foreground"
                >
                  <span>{item.category}</span>
                  <span
                    className={
                      item.severity === "critical"
                        ? "font-mono font-semibold text-danger"
                        : "font-mono font-semibold text-foreground"
                    }
                  >
                    {item.count}
                  </span>
                </Link>
              ))}
            </div>
          </div>

          <button
            type="button"
            aria-expanded={expanded}
            onClick={() => setExpanded((prev) => !prev)}
            className="inline-flex h-7 shrink-0 cursor-pointer items-center gap-1 ops-radius border border-border/70 bg-card px-2.5 text-xs font-medium text-muted-foreground transition-colors hover:bg-[var(--ops-state-hover)] hover:text-foreground"
          >
            {expanded ? (
              <>
                收起
                <ChevronUp className="size-3.5" />
              </>
            ) : (
              <>
                展开全部
                <ChevronDown className="size-3.5" />
              </>
            )}
          </button>
        </div>
      ) : (
        <div className="flex w-full flex-wrap items-center justify-between gap-2 text-xs">
          <div className="flex min-w-0 flex-wrap items-center gap-2.5">
            <span className="inline-flex shrink-0 items-center gap-1.5 font-semibold text-foreground">
              <CheckCircle2 className="size-3.5 shrink-0 text-success" />
              告警与急需处理
            </span>
            <span className="shrink-0 whitespace-nowrap text-muted-foreground tabular-nums">
              0 项待处理 · 运行平稳
            </span>
          </div>
          <Link to="/runtime" className="inline-flex shrink-0 items-center gap-1 text-xs font-medium text-muted-foreground hover:text-foreground">
            实时监控
            <ArrowRight className="size-3" />
          </Link>
        </div>
      )}
    </div>
  )

  const expandedList = expanded && alerts.length > 0 ? (
    <div className="space-y-2.5 border-t border-border/70 px-4 py-3">
      <div className="flex flex-wrap items-center justify-end gap-1.5 text-xs">
        <Link
          to="/channels"
          className="inline-flex items-center gap-1 ops-radius px-2 py-1 text-xs text-muted-foreground transition-colors hover:bg-[var(--ops-state-hover)] hover:text-foreground"
        >
          <Wallet className="size-3" />
          渠道管理
        </Link>
        <Link
          to="/scheduler"
          className="inline-flex items-center gap-1 ops-radius px-2 py-1 text-xs text-muted-foreground transition-colors hover:bg-[var(--ops-state-hover)] hover:text-foreground"
        >
          分组运营
        </Link>
        <Link
          to="/runtime/alerts"
          className="inline-flex items-center gap-1 ops-radius px-2 py-1 text-xs text-muted-foreground transition-colors hover:bg-[var(--ops-state-hover)] hover:text-foreground"
        >
          异常明细
        </Link>
      </div>

      <div className="grid max-h-80 grid-cols-1 gap-2 overflow-y-auto pr-1 md:grid-cols-2 xl:grid-cols-3">
        {alerts.map((item) => (
          <Link
            key={item.id}
            to={item.to}
            className="group flex items-center justify-between gap-3 ops-radius border border-border/80 bg-muted/25 px-3 py-2.5 transition-colors hover:border-[var(--ops-state-hover-border)] hover:bg-[var(--ops-state-hover)]"
          >
            <div className="min-w-0 space-y-0.5">
              <div className="flex items-center gap-1.5">
                <span
                  className={`size-1.5 shrink-0 rounded-full ${
                    item.severity === "critical" ? "bg-danger" : "bg-warning"
                  }`}
                />
                <span className="shrink-0 whitespace-nowrap text-xs font-medium text-muted-foreground">
                  {item.category}
                </span>
                <span className="truncate text-xs font-semibold text-foreground" title={item.title}>
                  {item.title}
                </span>
              </div>
              <p className="truncate pl-3 text-xs text-muted-foreground" title={item.detail}>
                {item.detail}
              </p>
            </div>
            <span className="inline-flex shrink-0 items-center gap-1 text-xs font-medium text-muted-foreground group-hover:text-foreground">
              {item.cta}
              <ArrowRight className="size-3 transition-transform group-hover:translate-x-0.5" />
            </span>
          </Link>
        ))}
      </div>
    </div>
  ) : null

  if (embedded) {
    return (
      <section aria-label="告警与急需处理" className="ops-alert-bar" data-tone={statusTone}>
        {headerBody}
        {expandedList}
      </section>
    )
  }

  return (
    <Card className="ops-alert-bar ops-surface ops-panel-radius border py-0" data-tone={statusTone}>
      {headerBody}
      {expandedList}
    </Card>
  )
})
