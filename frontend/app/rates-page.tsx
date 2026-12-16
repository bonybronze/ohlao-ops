"use client"

import { lazy, Suspense, useMemo, useState } from "react"
import { Link } from "react-router-dom"
import { RefreshCw, ShieldCheck, Sparkles, TrendingUp } from "lucide-react"
import { Button } from "@/components/ui/button"
import { PageHeader } from "@/components/ui/page-header"
import { RouteViewTabs } from "@/components/ui/route-view-tabs"
import { InstanceDataNotice } from "@/components/monitor/instance-data-notice"
import { RateGuardStatus } from "@/components/monitor/rate-guard-status"

const ChannelAPIKeysDialog = lazy(() =>
  import("@/components/monitor/channel-api-keys-dialog").then((m) => ({
    default: m.ChannelAPIKeysDialog,
  })),
)
const ChannelFormDialog = lazy(() =>
  import("@/components/monitor/channel-form-dialog").then((m) => ({
    default: m.ChannelFormDialog,
  })),
)
import { Sub2APIRequiredNotice } from "@/components/monitor/sub2api-required-notice"
import { relativeTime, todayShanghaiDate } from "@/lib/date"
import { useChannels, useOHLaoRateMonitor, useOwnedSites, useSystemCapabilities } from "@/lib/queries"
import { useOpsWorkspace } from "@/lib/ops-workspace-context"
import { useManualRefresh } from "@/lib/use-manual-refresh"
import type { Channel } from "@/lib/api-types"
import { buildManagedSites } from "@/features/operations/shared"
import { GroupRateMonitorPanel } from "@/features/operations/rate-monitor-panel"

export default function RatesPage() {
  const channels = useChannels()
  const ownedSites = useOwnedSites()
  const capabilities = useSystemCapabilities()
  const { selectedInstanceID: selectedSiteID, isMainInstance } = useOpsWorkspace()
  const [guardChannel, setGuardChannel] = useState<Channel | null>(null)
  const [apiKeysChannel, setApiKeysChannel] = useState<Channel | null>(null)

  const allChannels = channels.data ?? []
  const siteList = ownedSites.data ?? []
  const managedSites = useMemo(() => buildManagedSites(siteList, allChannels), [siteList, allChannels])
  const selectedSite = managedSites.find((site) => site.id === selectedSiteID) ?? managedSites[0]
  const siteScopedChannels = selectedSite?.channels ?? []
  const siteScopedChannelIDs = useMemo(() => siteScopedChannels.map((channel) => channel.id), [siteScopedChannels])
  const rateMonitorChannelIDs = selectedSite?.id === "main" ? [] : siteScopedChannelIDs.length > 0 ? siteScopedChannelIDs : null
  const today = todayShanghaiDate()
  const sub2Connected = capabilities.data ? capabilities.data.sub2api_connected : true
  const mainSub2Enabled = isMainInstance && sub2Connected

  const rateMonitor = useOHLaoRateMonitor(
    mainSub2Enabled ? rateMonitorChannelIDs : null,
    "today",
    today,
    today,
    true,
    mainSub2Enabled,
  )
  const currentRateMonitor = rateMonitor.data ?? null

  const { refreshing: manualRefreshing, triggerRefresh } = useManualRefresh({
    onRefresh: () => rateMonitor.forceRefetchNow(),
    loading: rateMonitor.refreshing,
    successMessage: "倍率比对快照已更新",
  })

  if (!isMainInstance) {
    return (
      <div className="space-y-4">
        <InstanceDataNotice
          title="倍率守护与主站分组比对仅作用于 Sub2API 主站"
          detail="当前处于副站实例视图，为防止跨实例混淆或误操作主站倍率守护，已隔离主站数据。请切回「Sub2API 主站」查看。"
        />
      </div>
    )
  }

  if (capabilities.data && !capabilities.data.sub2api_connected) {
    return (
      <div className="space-y-4">
        <Sub2APIRequiredNotice
          feature="倍率守护与主站分组比对"
          description="倍率守护需要对比主站分组倍率与上游渠道实际倍率（支持自动暂停倒挂关系与恢复）。纯上游监控模式下，您可以在「渠道管理」中直接查看各渠道采集倍率。"
        />
      </div>
    )
  }

  const headerStatus = (
    <>
      {rateMonitor.error ? (
        <span className="text-warning">采集失败：{rateMonitor.error}</span>
      ) : rateMonitor.refreshing ? (
        <span className="inline-flex items-center gap-1.5">
          <RefreshCw className="size-3 animate-spin" />
          {currentRateMonitor?.has_snapshot ? "后台更新中" : "正在首次采集"}
        </span>
      ) : null}
      {currentRateMonitor?.has_snapshot ? (
        <span>数据采集于 {relativeTime(currentRateMonitor.generated_at)}</span>
      ) : null}
      {rateMonitor.error ? (
        <Button
          type="button"
          variant="outline"
          size="sm"
          className="h-6 rounded-[var(--ui-radius)] px-2 text-xs"
          onClick={() => void triggerRefresh()}
          disabled={manualRefreshing}
        >
          重试采集
        </Button>
      ) : null}
    </>
  )

  return (
    <div className="space-y-4">
      <PageHeader
        icon={<ShieldCheck className="size-4" />}
        title="倍率守护与主站比对"
        description="上下游实时倍率对照、倒挂告警与自动守卫暂停关系审计"
        filters={
          <RouteViewTabs
            ariaLabel="倍率与调价视图切换"
            activePath="/rates"
            items={[
              { to: "/rates", label: "倍率守护", icon: ShieldCheck },
              { to: "/rates/auto-pricing", label: "自动调价", icon: TrendingUp },
            ]}
          />
        }
        status={headerStatus}
        actions={
          <Button asChild variant="outline" size="sm" className="h-8 gap-1.5 rounded-[var(--ui-radius)] text-xs">
            <Link to="/autopilot">
              <Sparkles className="size-3.5" />
              智能调控
            </Link>
          </Button>
        }
        onRefresh={() => void triggerRefresh()}
        refreshing={manualRefreshing}
        refreshLabel="重新采集"
        refreshLoadingLabel="采集中"
      />
      <RateGuardStatus
        channels={allChannels}
        onEditChannel={setGuardChannel}
        onManageKeys={setApiKeysChannel}
        onShowRates={rateMonitor.forceRefetch}
        enabled={mainSub2Enabled}
      />
      {guardChannel ? (
        <Suspense fallback={null}>
          <ChannelFormDialog
            open
            onOpenChange={(open) => {
              if (!open) setGuardChannel(null)
            }}
            channel={guardChannel}
          />
        </Suspense>
      ) : null}
      {apiKeysChannel ? (
        <Suspense fallback={null}>
          <ChannelAPIKeysDialog
            open
            onOpenChange={(open) => {
              if (!open) setApiKeysChannel(null)
            }}
            channel={apiKeysChannel}
          />
        </Suspense>
      ) : null}
      <GroupRateMonitorPanel
        entries={currentRateMonitor?.items ?? []}
        errors={currentRateMonitor?.errors ?? []}
        canWrite={currentRateMonitor?.can_write ?? false}
        loading={rateMonitor.loading}
        onRefresh={rateMonitor.forceRefetch}
      />
    </div>
  )
}
