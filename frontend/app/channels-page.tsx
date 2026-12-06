"use client"

import { useEffect, useMemo } from "react"
import { ChannelCards as OperationsChannelCards } from "@/components/monitor/channel-cards"
import { useAnnouncements, useChannels, useOwnedSites, useRateChanges } from "@/lib/queries"
import { useOpsWorkspace } from "@/lib/ops-workspace-context"
import { useManualRefresh } from "@/lib/use-manual-refresh"
import { buildManagedSites } from "@/features/operations/shared"
import { UpstreamActivityCard } from "@/features/operations/upstream-activity-card"

export default function ChannelsPage() {
  const channels = useChannels()
  const ownedSites = useOwnedSites()
  const changes = useRateChanges(1, 8)
  const announcements = useAnnouncements(1, 100)
  const { selectedInstanceID: selectedSiteID, isMainInstance } = useOpsWorkspace()

  const allChannels = channels.data ?? []
  const siteList = ownedSites.data ?? []
  const managedSites = useMemo(() => buildManagedSites(siteList, allChannels), [siteList, allChannels])
  const selectedSite = managedSites.find((site) => site.id === selectedSiteID) ?? managedSites[0]
  const siteScopedChannels = selectedSite?.channels ?? []
  const siteScopedChannelIDs = useMemo(() => siteScopedChannels.map((channel) => channel.id), [siteScopedChannels])

  const { refreshing: manualRefreshing, triggerRefresh: refreshActivity } = useManualRefresh({
    onRefresh: async () => {
      await Promise.all([channels.refetch(), announcements.refetch(), changes.refetch()])
    },
    loading: announcements.loading || announcements.fetching || changes.loading || changes.fetching,
    successMessage: "渠道与上游动态已刷新",
  })

  const latestAnnouncements = announcements.data?.items ?? []
  const latestChanges = changes.data?.items ?? []
  const scopedAnnouncementItems = latestAnnouncements.filter((item) => siteScopedChannelIDs.includes(item.channel_id))
  const scopedChangeItems = latestChanges.filter((item) => siteScopedChannelIDs.includes(item.channel_id))

  return (
    <div className="grid grid-cols-1 items-stretch gap-3 xl:grid-cols-[minmax(0,1fr)_clamp(17.5rem,28%,22.5rem)]">
      <div className="flex min-w-0 flex-col">
        <OperationsChannelCards
          channels={siteScopedChannels}
          channelsLoading={channels.loading}
          channelsFetching={channels.fetching}
          channelsError={channels.error}
          scopeLabel={selectedSite?.name}
          isMainScope={isMainInstance}
          onLocalRefresh={async () => {
            await channels.refetch()
          }}
        />
      </div>
      <div className="flex min-h-full min-w-0 xl:self-stretch">
        <UpstreamActivityCard
          announcements={scopedAnnouncementItems}
          changes={scopedChangeItems}
          channels={allChannels}
          loading={manualRefreshing}
          onRefresh={() => void refreshActivity()}
        />
      </div>
    </div>
  )
}
