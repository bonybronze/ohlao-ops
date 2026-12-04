"use client"

import { useEffect, useMemo, useRef, useState } from "react"
import { toast } from "sonner"
import { ChannelCards as OperationsChannelCards } from "@/components/monitor/channel-cards"
import { useAnnouncements, useChannels, useOwnedSites, useRateChanges } from "@/lib/queries"
import { useTriggerRefresh } from "@/lib/refresh-context"
import { useOpsWorkspace } from "@/lib/ops-workspace-context"
import { buildManagedSites } from "@/features/operations/shared"
import { UpstreamActivityCard } from "@/features/operations/upstream-activity-card"

export default function ChannelsPage() {
  const channels = useChannels()
  const ownedSites = useOwnedSites()
  const changes = useRateChanges(1, 8)
  const announcements = useAnnouncements(1, 100)
  const refresh = useTriggerRefresh()
  const { selectedInstanceID: selectedSiteID, selectInstance } = useOpsWorkspace()
  const [manualRefreshing, setManualRefreshing] = useState(false)
  const refreshTimerRef = useRef<number | null>(null)

  const allChannels = channels.data ?? []
  const siteList = ownedSites.data ?? []
  const managedSites = useMemo(() => buildManagedSites(siteList, allChannels), [siteList, allChannels])
  const selectedSite = managedSites.find((site) => site.id === selectedSiteID) ?? managedSites[0]
  const siteScopedChannels = selectedSite?.channels ?? []
  const siteScopedChannelIDs = useMemo(() => siteScopedChannels.map((channel) => channel.id), [siteScopedChannels])

  useEffect(() => {
    if (ownedSites.loading || channels.loading) return
    if (!managedSites.some((site) => site.id === selectedSiteID)) selectInstance("main")
  }, [channels.loading, managedSites, ownedSites.loading, selectInstance, selectedSiteID])

  useEffect(() => {
    return () => {
      if (refreshTimerRef.current != null) {
        window.clearTimeout(refreshTimerRef.current)
      }
    }
  }, [])

  function refreshActivity() {
    if (manualRefreshing) return
    setManualRefreshing(true)
    refresh()
    announcements.refetch()
    changes.refetch()
    if (refreshTimerRef.current != null) window.clearTimeout(refreshTimerRef.current)
    refreshTimerRef.current = window.setTimeout(() => {
      setManualRefreshing(false)
      refreshTimerRef.current = null
      const refreshedAt = new Date().toLocaleTimeString("zh-CN", {
        hour: "2-digit",
        minute: "2-digit",
        second: "2-digit",
        hour12: false,
        timeZone: "Asia/Shanghai",
      })
      toast.success(`渠道与上游动态已刷新 · ${refreshedAt}`)
    }, 600)
  }

  const latestAnnouncements = announcements.data?.items ?? []
  const latestChanges = changes.data?.items ?? []
  const scopedAnnouncementItems = latestAnnouncements.filter((item) => siteScopedChannelIDs.includes(item.channel_id))
  const scopedChangeItems = latestChanges.filter((item) => siteScopedChannelIDs.includes(item.channel_id))

  return (
    <div className="grid grid-cols-1 items-stretch gap-3 xl:grid-cols-[minmax(0,1fr)_clamp(17.5rem,28%,22.5rem)]">
      <div className="flex min-w-0 flex-col">
        <OperationsChannelCards />
      </div>
      <div className="flex min-h-full min-w-0 xl:self-stretch">
        <UpstreamActivityCard
          announcements={scopedAnnouncementItems}
          changes={scopedChangeItems}
          channels={allChannels}
          loading={announcements.loading || announcements.fetching || changes.loading || changes.fetching || manualRefreshing}
          onRefresh={refreshActivity}
        />
      </div>
    </div>
  )
}
