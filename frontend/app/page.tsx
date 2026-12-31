import { useMemo, useState, type ReactNode } from "react"
import { UiWorkspaceCustomizer, type WorkspaceSection } from "@ai-design-system/react/domain"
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
import { safeStorageGet, safeStorageSet } from "@/lib/utils"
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

const HOME_WS_STORAGE_KEY = "ohlao.home.workspace.v1"

const HOME_SECTIONS: ReadonlyArray<WorkspaceSection> = [
  { id: "kpi", label: "核心指标", locked: true },
  { id: "autopilot", label: "自治值守条" },
  { id: "alerts", label: "告警与健康摘要" },
  { id: "trends", label: "资金趋势与倍率变动" },
  { id: "activity", label: "推送流水与上游动态" },
]

const DEFAULT_HOME_ORDER = HOME_SECTIONS.map((s) => s.id)
const DEFAULT_HOME_VISIBLE = HOME_SECTIONS.map((s) => s.id)

interface HomeWorkspacePrefs {
  visibleIds: string[]
  order: string[]
  density: "comfortable" | "compact"
}

function readHomeWorkspacePrefs(): HomeWorkspacePrefs {
  const raw = safeStorageGet(HOME_WS_STORAGE_KEY)
  if (!raw) {
    return { visibleIds: DEFAULT_HOME_VISIBLE, order: DEFAULT_HOME_ORDER, density: "comfortable" }
  }
  try {
    const parsed = JSON.parse(raw) as Partial<HomeWorkspacePrefs>
    const validIds = new Set(DEFAULT_HOME_ORDER)
    const rawOrder = Array.isArray(parsed.order) ? parsed.order.filter((id): id is string => typeof id === "string" && validIds.has(id)) : []
    const order = [...rawOrder, ...DEFAULT_HOME_ORDER.filter((id) => !rawOrder.includes(id))]
    const rawVisible = Array.isArray(parsed.visibleIds)
      ? parsed.visibleIds.filter((id): id is string => typeof id === "string" && validIds.has(id))
      : DEFAULT_HOME_VISIBLE
    const visibleIds = rawVisible.includes("kpi") ? rawVisible : ["kpi", ...rawVisible]
    const density = parsed.density === "compact" ? "compact" : "comfortable"
    return { visibleIds, order, density }
  } catch {
    return { visibleIds: DEFAULT_HOME_VISIBLE, order: DEFAULT_HOME_ORDER, density: "comfortable" }
  }
}

function MainInstanceHome() {
  const capabilities = useSystemCapabilities()
  const channels = useChannels()
  const captchas = useCaptchaConfigs(true)
  const { queryValue: ignoreErrorsQuery } = useIgnoredErrorClasses()
  const [wsPrefs, setWsPrefs] = useState<HomeWorkspacePrefs>(readHomeWorkspacePrefs)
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

  function updateWsPrefs(patch: Partial<HomeWorkspacePrefs>) {
    setWsPrefs((prev) => {
      const next: HomeWorkspacePrefs = { ...prev, ...patch }
      safeStorageSet(HOME_WS_STORAGE_KEY, JSON.stringify(next))
      return next
    })
  }

  function resetWsPrefs() {
    const next: HomeWorkspacePrefs = {
      visibleIds: DEFAULT_HOME_VISIBLE,
      order: DEFAULT_HOME_ORDER,
      density: "comfortable",
    }
    setWsPrefs(next)
    safeStorageSet(HOME_WS_STORAGE_KEY, JSON.stringify(next))
  }

  const visibleSet = new Set(wsPrefs.visibleIds)
  const sectionNodes: Record<string, ReactNode> = {
    kpi: <KpiRow key="kpi" />,
    autopilot: (
      <div key="autopilot" className="ops-surface overflow-hidden ops-panel-radius border">
        <WorkbenchAutopilotStrip enabled={sub2Connected} embedded />
      </div>
    ),
    alerts: (
      <div key="alerts" className="ops-surface divide-y divide-border/60 overflow-hidden ops-panel-radius border">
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
    ),
    trends: (
      <div
        key="trends"
        className={`grid grid-cols-1 items-stretch ${wsPrefs.density === "compact" ? "gap-2 lg:h-[404px]" : "gap-3 lg:h-[448px]"} lg:grid-cols-5`}
      >
        <div className="flex min-h-0 min-w-0 flex-col lg:col-span-3"><BalanceOverview /></div>
        <div className="flex min-h-0 min-w-0 flex-col lg:col-span-2"><MultiplierChanges /></div>
      </div>
    ),
    activity: (
      <details key="activity" className="ops-surface group ops-panel-radius border">
        <summary className="flex cursor-pointer list-none items-center justify-between gap-2 px-4 py-2.5 text-xs font-medium text-muted-foreground transition-colors hover:text-foreground [&::-webkit-details-marker]:hidden">
          <span>最近告警推送流水与上游公告动态</span>
          <span className="ops-text-2xs text-muted-foreground group-open:hidden">点击展开</span>
          <span className="hidden ops-text-2xs text-muted-foreground group-open:inline">点击收起</span>
        </summary>
        <div className="border-t border-border/60 p-3">
          <BottomPanels />
        </div>
      </details>
    ),
  }

  return (
    <div className={wsPrefs.density === "compact" ? "space-y-2" : "space-y-3"}>
      <div className="flex items-center justify-between gap-2">
        <OnboardingGuide />
        <div className="ml-auto shrink-0">
          <UiWorkspaceCustomizer
            sections={HOME_SECTIONS}
            visibleIds={wsPrefs.visibleIds}
            onVisibleIdsChange={(ids) => updateWsPrefs({ visibleIds: ids.includes("kpi") ? ids : ["kpi", ...ids] })}
            order={wsPrefs.order}
            onOrderChange={(order) => updateWsPrefs({ order })}
            density={wsPrefs.density}
            onDensityChange={(density) => updateWsPrefs({ density })}
            showDensity
            triggerLabel="自定义工作台"
            label="首页工作台布局配置"
            onReset={resetWsPrefs}
          />
        </div>
      </div>
      {wsPrefs.order.filter((id) => visibleSet.has(id)).map((id) => sectionNodes[id])}
    </div>
  )
}

function parseSelectedSiteID(value: string) {
  if (!value.startsWith("site:")) return null
  const id = Number(value.slice(5))
  return Number.isInteger(id) && id > 0 ? id : null
}
