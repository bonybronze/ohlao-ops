"use client"

import { useMemo } from "react"
import { BalanceOverview } from "@/features/dashboard/balance-overview"
import { BottomPanels } from "@/features/dashboard/bottom-panels"
import { DetachedInstanceHome } from "@/features/dashboard/detached-instance-home"
import { HomeHealthSummary, HomeStandaloneSummary } from "@/features/dashboard/home-summaries"
import { KpiRow } from "@/features/dashboard/kpi-row"
import { MultiplierChanges } from "@/features/dashboard/multiplier-changes"
import { OnboardingGuide } from "@/features/dashboard/onboarding-guide"
import { WorkbenchAlertsCenter } from "@/features/dashboard/workbench-alerts-center"
import { WorkbenchAutopilotStrip } from "@/features/dashboard/workbench-autopilot-strip"
import { useIgnoredErrorClasses } from "@/lib/error-ignore-filter"
import { useOpsWorkspace } from "@/lib/ops-workspace-context"
import {
  useCaptchaConfigs,
  useChannels,
  useOHLaoGroupStatuses,
  useOHLaoRateGuardStatus,
  useOHLaoSchedulerAccounts,
  useOHLaoSecurityOverview,
  useOwnedSites,
  useSystemCapabilities,
} from "@/lib/queries"
import type {
  CaptchaConfig,
  Channel,
  OHLaoGroupStatusItem,
  OHLaoSchedulerAccount,
  OHLaoSchedulerGroup,
} from "@/lib/api-types"

export { WorkbenchAlertsCenter }

export default function Page() {
  const { selectedInstanceID } = useOpsWorkspace()
  const ownedSites = useOwnedSites()
  const siteID = parseSelectedSiteID(selectedInstanceID)
  const selectedSite = useMemo(
    () => (ownedSites.data ?? []).find((site) => site.id === siteID) ?? null,
    [ownedSites.data, siteID],
  )

  if (selectedInstanceID !== "main" && selectedInstanceID !== "unconfigured") {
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
  const { queryValue: ignoreErrorsQuery } = useIgnoredErrorClasses()
  const sub2Connected = capabilities.data ? capabilities.data.sub2api_connected : true
  const scheduler = useOHLaoSchedulerAccounts("", 200, sub2Connected)
  const groupStatuses = useOHLaoGroupStatuses("1h", sub2Connected, ignoreErrorsQuery)
  const rateGuard = useOHLaoRateGuardStatus(sub2Connected)
  const securityOverview = useOHLaoSecurityOverview("24h", sub2Connected)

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
    <div className="space-y-3">
      <OnboardingGuide />
      <KpiRow />
      <div className="ops-surface overflow-hidden ops-panel-radius border">
        <WorkbenchAutopilotStrip enabled={sub2Connected} embedded />
      </div>
      <div className="ops-surface divide-y divide-border/60 overflow-hidden ops-panel-radius border">
        <WorkbenchAlertsCenter
          embedded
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
            embedded
            total={standaloneStats.total}
            enabled={standaloneStats.enabled}
            failed={standaloneStats.failed}
            loading={channels.loading}
          />
        ) : (
          <HomeHealthSummary embedded accounts={schedulerAccounts} loading={scheduler.loading} />
        )}
      </div>
      <div className="grid grid-cols-1 items-stretch gap-3 lg:h-[404px] lg:grid-cols-5">
        <div className="flex min-h-0 min-w-0 flex-col lg:col-span-3"><BalanceOverview /></div>
        <div className="flex min-h-0 min-w-0 flex-col lg:col-span-2"><MultiplierChanges /></div>
      </div>
      <details className="ops-surface group ops-panel-radius border">
        <summary className="flex cursor-pointer list-none items-center justify-between gap-2 px-4 py-2.5 text-xs font-medium text-muted-foreground transition-colors hover:text-foreground [&::-webkit-details-marker]:hidden">
          <span>最近告警推送流水与上游公告动态</span>
          <span className="ops-text-2xs text-muted-foreground group-open:hidden">点击展开</span>
          <span className="hidden ops-text-2xs text-muted-foreground group-open:inline">点击收起</span>
        </summary>
        <div className="border-t border-border/60 p-3">
          <BottomPanels />
        </div>
      </details>
    </div>
  )
}

function parseSelectedSiteID(value: string) {
  if (!value.startsWith("site:")) return null
  const id = Number(value.slice(5))
  return Number.isInteger(id) && id > 0 ? id : null
}
