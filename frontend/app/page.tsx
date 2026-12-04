"use client"

import { memo, useMemo, useState } from "react"
import { Activity, AlertTriangle, ArrowRight, CheckCircle2, ChevronDown, ChevronUp, CircleAlert, CircleDollarSign, Clock3, KeyRound, Server, ShieldAlert, Users, Wallet } from "lucide-react"
import { Link } from "react-router-dom"
import { KpiRow } from "@/components/monitor/kpi-row"
import { BalanceOverview } from "@/components/monitor/balance-overview"
import { MultiplierChanges } from "@/components/monitor/multiplier-changes"
import { BottomPanels } from "@/components/monitor/bottom-panels"
import { Badge } from "@/components/ui/badge"
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card"
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table"
import { money, relativeTime } from "@/lib/format"
import {
  useCaptchaConfigs,
  useChannels,
  useOHLaoGroupStatuses,
  useOHLaoRateGuardStatus,
  useOHLaoSchedulerAccounts,
  useOHLaoSecurityOverview,
  useOwnedSiteNewAPIInstanceSnapshot,
  useOwnedSites,
  useSystemCapabilities,
} from "@/lib/queries"
import { OnboardingGuide } from "@/components/monitor/onboarding-guide"
import { useOpsWorkspace } from "@/lib/ops-workspace-context"
import type {
  CaptchaConfig,
  Channel,
  OHLaoGroupStatusItem,
  OHLaoRateGuardStatus,
  OHLaoSchedulerAccount,
  OHLaoSchedulerGroup,
  OwnedSite,
  OwnedSiteNewAPIInstanceSnapshot,
  SecurityOverviewResponse,
} from "@/lib/api-types"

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

const EMPTY_CHANNELS: Channel[] = []
const EMPTY_SCHEDULER_ACCOUNTS: OHLaoSchedulerAccount[] = []
const EMPTY_SCHEDULER_GROUPS: OHLaoSchedulerGroup[] = []
const EMPTY_GROUP_STATUSES: OHLaoGroupStatusItem[] = []
const EMPTY_CAPTCHAS: CaptchaConfig[] = []

function MainInstanceHome() {
  const capabilities = useSystemCapabilities()
  const channels = useChannels()
  const captchas = useCaptchaConfigs(true)
  const sub2Connected = capabilities.data ? capabilities.data.sub2api_connected : true
  const scheduler = useOHLaoSchedulerAccounts("", 200, sub2Connected)
  const groupStatuses = useOHLaoGroupStatuses("1h", sub2Connected)
  const rateGuard = useOHLaoRateGuardStatus()
  const securityOverview = useOHLaoSecurityOverview("1h", true)
  const channelList = channels.data ?? EMPTY_CHANNELS
  const schedulerAccounts = scheduler.data?.items ?? EMPTY_SCHEDULER_ACCOUNTS
  const schedulerGroups = scheduler.data?.groups ?? EMPTY_SCHEDULER_GROUPS
  const groupStatusList = groupStatuses.data ?? EMPTY_GROUP_STATUSES
  const captchaList = captchas.data ?? EMPTY_CAPTCHAS
  const standaloneStats = useMemo(
    () => ({
      total: channelList.length,
      enabled: channelList.filter((c) => c.monitor_enabled !== false).length,
      failed: channelList.filter((c) => c.last_error).length,
    }),
    [channelList],
  )

  return (
    <>
      <OnboardingGuide />
      <KpiRow />
      <WorkbenchAlertsCenter
        sub2Connected={sub2Connected}
        channels={channelList}
        schedulerAccounts={schedulerAccounts}
        schedulerGroups={schedulerGroups}
        groupStatuses={groupStatusList}
        rateGuard={rateGuard.data ?? null}
        captchas={captchaList}
        securityOverview={securityOverview.data ?? null}
        loading={channels.loading && channelList.length === 0}
      />
      {capabilities.data && !capabilities.data.sub2api_connected ? (
        <HomeStandaloneSummary
          total={standaloneStats.total}
          enabled={standaloneStats.enabled}
          failed={standaloneStats.failed}
          loading={channels.loading}
        />
      ) : (
        <HomeHealthSummary accounts={schedulerAccounts} loading={scheduler.loading} />
      )}
      <div className="grid grid-cols-1 items-stretch gap-3 lg:h-[380px] lg:grid-cols-5">
        <div className="flex min-h-0 min-w-0 flex-col lg:col-span-3"><BalanceOverview /></div>
        <div className="flex min-h-0 min-w-0 flex-col lg:col-span-2"><MultiplierChanges /></div>
      </div>
      <BottomPanels />
    </>
  )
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
        to: "/channels",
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
        to: "/channels",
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
        to: "/channels",
        cta: "查看渠道",
      })
    }

    if (sub2Connected) {
      if (rateGuard && ((rateGuard.inverted_accounts ?? 0) > 0 || rateGuard.paused_groups > 0 || rateGuard.state === "failed" || rateGuard.state === "degraded")) {
        const inverted = rateGuard.inverted_accounts ?? 0
        const critical = inverted > 0 || rateGuard.state === "failed"
        items.push({
          id: "rate-guard-alert",
          severity: critical ? "critical" : "warning",
          category: "倍率守护",
          title:
            inverted > 0
              ? `检测到 ${inverted} 个账户存在倍率倒挂风险`
              : rateGuard.paused_groups > 0
                ? `倍率守卫已暂停 ${rateGuard.paused_groups} 个倒挂分组`
                : `倍率守护巡检状态异常（${rateGuard.state}）`,
          detail: `当前暂停分组 ${rateGuard.paused_groups} · 豁免 ${rateGuard.exempt_relations}`,
          count: Math.max(1, inverted || rateGuard.paused_groups),
          to: "/rates",
          cta: "前往倍率守护",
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
          cta: "调度工作台",
        })
      }

      const highErrAccounts = schedulerAccounts.filter((a) => a.requests_1h > 0 && accountErrorRatePercent(a) >= 10)
      if (highErrAccounts.length > 0) {
        const sample = highErrAccounts.slice(0, 3).map((a) => a.name).join("、")
        items.push({
          id: "runtime-high-err",
          severity: "critical",
          category: "运行时错率",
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

  return (
    <Card className="ops-surface ops-card-motion border shadow-none">
      <CardHeader className="flex flex-row items-center justify-between gap-2 py-2.5">
        {alerts.length > 0 ? (
          <button
            type="button"
            aria-expanded={expanded}
            onClick={() => setExpanded((prev) => !prev)}
            className="flex min-w-0 flex-1 items-center justify-between gap-3 rounded-md text-left transition-colors hover:opacity-90"
          >
            <div className="flex min-w-0 flex-wrap items-center gap-2">
              <ShieldAlert className={criticalCount > 0 ? "size-4 shrink-0 text-danger" : "size-4 shrink-0 text-warning"} />
              <span className="shrink-0 text-sm font-semibold text-foreground">告警与急需处理</span>
              {criticalCount > 0 ? (
                <Badge variant="outline" className="shrink-0 whitespace-nowrap border-danger/35 bg-danger/10 text-[0.75rem] text-danger tabular-nums">
                  急需处理 {criticalCount}
                </Badge>
              ) : null}
              {warningCount > 0 ? (
                <Badge variant="outline" className="shrink-0 whitespace-nowrap border-warning/35 bg-warning/10 text-[0.75rem] text-warning tabular-nums">
                  预警 {warningCount}
                </Badge>
              ) : null}
              <Badge variant="outline" className="shrink-0 whitespace-nowrap border-border/75 bg-background/60 text-[0.75rem] text-muted-foreground tabular-nums">
                共 {alerts.length} 项
              </Badge>
              <div className="hidden items-center gap-1.5 lg:flex">
                {alerts.slice(0, 5).map((item) => (
                  <span
                    key={item.id}
                    className={`inline-flex shrink-0 items-center gap-1 rounded px-1.5 py-0.5 text-[0.75rem] tabular-nums ${
                      item.severity === "critical"
                        ? "bg-danger/10 text-danger"
                        : "bg-warning/10 text-warning"
                    }`}
                  >
                    <span>{item.category}</span>
                    <span className="font-mono font-semibold">{item.count}</span>
                  </span>
                ))}
              </div>
            </div>

            <span className="inline-flex shrink-0 items-center gap-1 rounded-md border border-border/75 bg-background/60 px-2 py-1 text-[0.75rem] font-medium text-muted-foreground hover:text-foreground">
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
            </span>
          </button>
        ) : (
          <div className="flex w-full items-center justify-between gap-2">
            <div className="flex items-center gap-2">
              <CheckCircle2 className="size-4 shrink-0 text-success" />
              <span className="text-sm font-semibold text-foreground">告警与急需处理</span>
              <Badge variant="outline" className="shrink-0 whitespace-nowrap border-success/35 bg-success/10 text-[0.75rem] text-success tabular-nums">
                0 项待处理 · 运行平稳
              </Badge>
            </div>
            <Link to="/runtime" className="inline-flex shrink-0 items-center gap-1 text-[0.75rem] font-medium text-muted-foreground hover:text-foreground">
              实时监控
              <ArrowRight className="size-3" />
            </Link>
          </div>
        )}
      </CardHeader>

      {expanded && alerts.length > 0 ? (
        <CardContent className="space-y-2.5 border-t border-border/60 pt-3">
          <div className="flex flex-wrap items-center justify-end gap-2 text-xs">
            <div className="flex flex-wrap items-center gap-1.5">
              <Link
                to="/channels"
                className="inline-flex items-center gap-1 rounded-md border border-border/75 bg-background/60 px-2 py-1 text-[0.75rem] text-muted-foreground transition-colors hover:border-brand/40 hover:text-foreground"
              >
                <Wallet className="size-3" />
                渠道管理
              </Link>
              <Link
                to="/scheduler"
                className="inline-flex items-center gap-1 rounded-md border border-border/75 bg-background/60 px-2 py-1 text-[0.75rem] text-muted-foreground transition-colors hover:border-brand/40 hover:text-foreground"
              >
                动态调度
              </Link>
              <Link
                to="/runtime/alerts"
                className="inline-flex items-center gap-1 rounded-md border border-border/75 bg-background/60 px-2 py-1 text-[0.75rem] text-muted-foreground transition-colors hover:border-brand/40 hover:text-foreground"
              >
                异常明细
              </Link>
            </div>
          </div>

          <div className="grid max-h-80 grid-cols-1 gap-2 overflow-y-auto pr-1 md:grid-cols-2 xl:grid-cols-3">
            {alerts.map((item) => (
              <Link
                key={item.id}
                to={item.to}
                className={`group flex items-center justify-between gap-3 rounded-lg border px-3 py-2.5 transition-all hover:-translate-y-0.5 ${
                  item.severity === "critical"
                    ? "border-danger/35 bg-danger/5 hover:border-danger/60 hover:bg-danger/10"
                    : "border-warning/35 bg-warning/5 hover:border-warning/60 hover:bg-warning/10"
                }`}
              >
                <div className="min-w-0 space-y-0.5">
                  <div className="flex items-center gap-1.5">
                    <span
                      className={`size-2 shrink-0 rounded-full ${
                        item.severity === "critical" ? "bg-danger" : "bg-warning"
                      }`}
                    />
                    <span className="shrink-0 whitespace-nowrap rounded bg-background/80 px-1.5 py-px text-[0.75rem] font-medium text-muted-foreground">
                      {item.category}
                    </span>
                    <span className="truncate text-xs font-semibold text-foreground">{item.title}</span>
                  </div>
                  <p className="truncate pl-3.5 text-[0.75rem] text-muted-foreground">{item.detail}</p>
                </div>
                <span className="inline-flex shrink-0 items-center gap-1 text-[0.75rem] font-medium text-foreground group-hover:text-primary">
                  {item.cta}
                  <ArrowRight className="size-3 transition-transform group-hover:translate-x-0.5" />
                </span>
              </Link>
            ))}
          </div>
        </CardContent>
      ) : null}
    </Card>
  )
})

const HomeStandaloneSummary = memo(function HomeStandaloneSummary({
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

const HomeHealthSummary = memo(function HomeHealthSummary({ accounts, loading }: { accounts: OHLaoSchedulerAccount[]; loading: boolean }) {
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
            className="inline-flex h-8 shrink-0 items-center gap-1.5 rounded-md border border-border/80 bg-background/60 px-2.5 text-xs font-medium text-foreground transition-colors hover:border-brand/45 hover:bg-brand/5"
          >
            状态监控
            <ArrowRight className="size-3.5" />
          </Link>
        </div>
      </CardContent>
    </Card>
  )
})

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
      <div className="grid grid-cols-2 gap-2.5 sm:grid-cols-3 xl:grid-cols-5">
        {cards.map((item) => (
          <Card key={item.label} className="flex flex-col gap-1 px-3 py-2.5 shadow-none">
            <div className="flex items-center justify-between gap-2">
              <p className="truncate text-[0.75rem] text-muted-foreground">{item.label}</p>
              <span className="flex size-5 shrink-0 items-center justify-center rounded bg-brand/10 text-brand"><item.icon className="size-3" /></span>
            </div>
            <p className="truncate font-mono text-lg font-bold leading-tight text-foreground tabular-nums">{item.value}</p>
            <p className="truncate text-[0.75rem] text-muted-foreground">{item.hint}</p>
          </Card>
        ))}
      </div>
      <div className="grid grid-cols-1 gap-3 xl:grid-cols-2">
        <Card className="shadow-none">
          <CardHeader><CardTitle className="text-sm">副站渠道</CardTitle></CardHeader>
          <CardContent className="px-0">
            <Table>
              <TableHeader className="bg-muted/30"><TableRow><TableHead className="pl-4">渠道</TableHead><TableHead className="w-20">状态</TableHead><TableHead className="w-28 text-right">余额</TableHead><TableHead className="w-24 pr-4 text-right">响应</TableHead></TableRow></TableHeader>
              <TableBody>
                {data.channels.map((channel) => (
                  <TableRow key={channel.id}>
                    <TableCell className="pl-4 font-medium">{channel.name || `#${channel.id}`}</TableCell>
                    <TableCell><Badge variant="outline" className={channel.status === 1 ? "border-success/30 text-success" : "border-danger/30 text-danger"}>{channel.status === 1 ? "启用" : "停用"}</Badge></TableCell>
                    <TableCell className="text-right font-mono text-xs tabular-nums">{money(channel.balance)}</TableCell>
                    <TableCell className="pr-4 text-right font-mono text-xs tabular-nums">{channel.response_time > 0 ? `${channel.response_time} ms` : "-"}</TableCell>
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
              <TableHeader className="bg-muted/30"><TableRow><TableHead className="w-24 pl-4">时间</TableHead><TableHead>客户 / 模型</TableHead><TableHead className="w-32">渠道</TableHead><TableHead className="w-24 pr-4 text-right">扣费</TableHead></TableRow></TableHeader>
              <TableBody>
                {data.recent_usage.map((item) => (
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

function StateCard({ title, detail }: { title: string; detail: string }) {
  return <Card className="p-8 text-center shadow-none"><p className="font-medium text-foreground">{title}</p>{detail ? <p className="mt-2 text-sm text-muted-foreground">{detail}</p> : null}</Card>
}

function parseSelectedSiteID(value: string) {
  if (!value.startsWith("site:")) return null
  const id = Number(value.slice(5))
  return Number.isInteger(id) && id > 0 ? id : null
}
