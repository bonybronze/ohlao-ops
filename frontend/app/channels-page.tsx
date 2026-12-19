"use client"

import { useMemo } from "react"
import { Link } from "react-router-dom"
import { Coins, Database } from "lucide-react"
import { Button } from "@/components/ui/button"
import { ChannelCards as OperationsChannelCards } from "@/components/monitor/channel-cards"
import { useOpsWorkspace } from "@/lib/ops-workspace-context"
import { useAnnouncements, useChannels, useRateChanges } from "@/lib/queries"
import { useManualRefresh } from "@/lib/use-manual-refresh"
import { UpstreamActivityCard } from "@/features/operations/upstream-activity-card"

export default function ChannelsPage() {
  const { isMainInstance, sub2Connected } = useOpsWorkspace()
  const mainSub2Enabled = isMainInstance && (sub2Connected ?? true)
  const channels = useChannels()
  const changes = useRateChanges(1, 8)
  const announcements = useAnnouncements(1, 100)

  const siteScopedChannels = channels.data ?? []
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
    <div className="space-y-4">
      <div className="grid grid-cols-1 items-stretch gap-3 xl:grid-cols-[minmax(0,1fr)_clamp(17.5rem,28%,22.5rem)]">
        <div className="flex min-w-0 flex-col">
          <OperationsChannelCards
            channels={siteScopedChannels}
            channelsLoading={channels.loading}
            channelsFetching={channels.fetching}
            channelsError={channels.error}
            scopeLabel={isMainInstance ? "主站上游" : "本站上游"}
            isMainScope={isMainInstance}
            onLocalRefresh={() => Promise.all([channels.refetch(), announcements.refetch(), changes.refetch()])}
            onOptimisticChannelsChange={channels.setData}
            extraActions={
              <>
                <Button asChild variant="outline" size="sm" className="h-8 gap-1.5 rounded-[var(--ui-radius)] text-xs">
                  <Link to="/channels/key-hub">
                    <Database className="size-3.5" />
                    全网密钥池
                  </Link>
                </Button>
                {mainSub2Enabled ? (
                  <Button asChild variant="outline" size="sm" className="h-8 gap-1.5 rounded-[var(--ui-radius)] text-xs">
                    <Link to="/channels/pricing">
                      <Coins className="size-3.5" />
                      上游倍率核验
                    </Link>
                  </Button>
                ) : null}
              </>
            }
          />
        </div>
        <div className="flex min-h-full min-w-0 xl:self-stretch">
          <UpstreamActivityCard
            announcements={scopedAnnouncementItems}
            changes={scopedChangeItems}
            channels={siteScopedChannels}
            loading={manualRefreshing}
            onRefresh={refreshActivity}
          />
        </div>
      </div>
    </div>
  )
}
