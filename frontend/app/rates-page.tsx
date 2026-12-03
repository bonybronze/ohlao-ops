"use client"

import { useEffect, useMemo, useState } from "react"
import { ArrowRight, Coins, RefreshCw } from "lucide-react"
import { Link } from "react-router-dom"
import { Button } from "@/components/ui/button"
import { ChannelAPIKeysDialog } from "@/components/monitor/channel-api-keys-dialog"
import { ChannelFormDialog } from "@/components/monitor/channel-form-dialog"
import { RateGuardStatus } from "@/components/monitor/rate-guard-status"
import { Sub2APIRequiredNotice } from "@/components/monitor/sub2api-required-notice"
import { relativeTime } from "@/lib/format"
import { useChannels, useOHLaoRateMonitor, useOwnedSites, useSystemCapabilities } from "@/lib/queries"
import { useOpsWorkspace } from "@/lib/ops-workspace-context"
import type { Channel } from "@/lib/api-types"
import { buildManagedSites, todayDateString } from "@/features/operations/shared"
import { GroupRateMonitorPanel } from "@/features/operations/rate-monitor-panel"

export default function RatesPage() {
  const channels = useChannels()
  const ownedSites = useOwnedSites()
  const capabilities = useSystemCapabilities()
  const { selectedInstanceID: selectedSiteID, selectInstance } = useOpsWorkspace()
  const [guardChannel, setGuardChannel] = useState<Channel | null>(null)
  const [apiKeysChannel, setApiKeysChannel] = useState<Channel | null>(null)

  const allChannels = channels.data ?? []
  const siteList = ownedSites.data ?? []
  const managedSites = useMemo(() => buildManagedSites(siteList, allChannels), [siteList, allChannels])
  const selectedSite = managedSites.find((site) => site.id === selectedSiteID) ?? managedSites[0]
  const siteScopedChannels = selectedSite?.channels ?? []
  const siteScopedChannelIDs = useMemo(() => siteScopedChannels.map((channel) => channel.id), [siteScopedChannels])
  const rateMonitorChannelIDs = selectedSite?.id === "main" ? [] : siteScopedChannelIDs.length > 0 ? siteScopedChannelIDs : null
  const today = todayDateString()
  const sub2Connected = capabilities.data ? capabilities.data.sub2api_connected : true
  const rateMonitor = useOHLaoRateMonitor(sub2Connected ? rateMonitorChannelIDs : null, "today", today, today, true)
  const currentRateMonitor = rateMonitor.data ?? null

  useEffect(() => {
    if (ownedSites.loading || channels.loading) return
    if (!managedSites.some((site) => site.id === selectedSiteID)) selectInstance("main")
  }, [channels.loading, managedSites, ownedSites.loading, selectInstance, selectedSiteID])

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

  return (
    <div className="space-y-4">
      <RateGuardStatus channels={allChannels} onEditChannel={setGuardChannel} onManageKeys={setApiKeysChannel} onShowRates={rateMonitor.forceRefetch} />
      {guardChannel ? (
        <ChannelFormDialog
          open
          onOpenChange={(open) => {
            if (!open) setGuardChannel(null)
          }}
          channel={guardChannel}
        />
      ) : null}
      {apiKeysChannel ? (
        <ChannelAPIKeysDialog
          open
          onOpenChange={(open) => {
            if (!open) setApiKeysChannel(null)
          }}
          channel={apiKeysChannel}
        />
      ) : null}
      <div role="status" className="flex flex-wrap items-center justify-between gap-2 text-xs text-muted-foreground">
        <div className="flex flex-wrap items-center gap-2">
          {rateMonitor.error ? (
            <span className="text-warning">采集失败：{rateMonitor.error}</span>
          ) : rateMonitor.refreshing ? (
            <span className="inline-flex items-center gap-1.5">
              <RefreshCw className="size-3 animate-spin" />
              {currentRateMonitor?.has_snapshot ? "后台更新中" : "正在首次采集"}
            </span>
          ) : null}
          {currentRateMonitor?.has_snapshot ? <span>数据采集于 {relativeTime(currentRateMonitor.generated_at)}</span> : null}
          {rateMonitor.error ? (
            <Button variant="outline" size="sm" className="h-6 px-2 text-xs" onClick={rateMonitor.forceRefetch} disabled={rateMonitor.refreshing}>
              重试采集
            </Button>
          ) : null}
        </div>
        <div className="flex flex-wrap items-center gap-2">
          <Button asChild variant="outline" size="sm" className="h-7 gap-1.5 text-xs text-foreground">
            <Link to="/rates/auto-pricing">
              自动调价保供
              <ArrowRight className="size-3" />
            </Link>
          </Button>
          <Button asChild variant="outline" size="sm" className="h-7 gap-1.5 text-xs text-foreground">
            <Link to="/rates/pricing">
              <Coins className="size-3.5 text-brand" />
              真实模型价格换算（1刀=¥1）
              <ArrowRight className="size-3" />
            </Link>
          </Button>
        </div>
      </div>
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
