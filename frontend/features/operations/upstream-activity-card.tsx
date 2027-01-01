import { useEffect, useMemo, useState } from "react"
import { toast } from "sonner"
import { ArrowLeft, Bell, CheckCheck, ExternalLink, X } from "lucide-react"
import { UiBadge } from "@ai-design-system/react/core"
import { UiDrawer } from "@ai-design-system/react/primitives"
import { Button } from "@/components/ui/button"
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card"
import { formatChannelDisplayName, relativeTime } from "@/lib/format"
import { toastWithUndo } from "@/lib/undo-stack"
import { cn, safeExternalURL, safeStorageGet, safeStorageSet } from "@/lib/utils"
import type { Channel, RateChangeLog, UpstreamAnnouncement } from "@/lib/api-types"
import {
  ANNOUNCEMENT_DISMISSED_KEY,
  ANNOUNCEMENT_READ_KEY,
  announcementReadID,
  isPriceAnnouncement,
} from "@/features/operations/shared"
import { PanelRefreshControl, usePanelAutoRefresh } from "@/features/operations/ui-controls"


function parseStoredStringArray(raw: string | null): string[] {
  if (!raw) return []
  const parsed: unknown = JSON.parse(raw)
  if (!Array.isArray(parsed)) return []
  return parsed.filter((item): item is string => typeof item === "string")
}

function stripMarkdownPreview(raw?: string | null): string {
  if (!raw) return ""
  return raw
    .replace(/\[([^\]]+)\]\([^)]+\)/g, "$1")
    .replace(/^[ \t]*#{1,6}[ \t]+/gm, "")
    .replace(/^[ \t]*>[ \t]?/gm, "")
    .replace(/^[ \t]*[-*+][ \t]+/gm, "· ")
    .replace(/[*_`~]+/g, "")
    .replace(/\s+/g, " ")
    .trim()
}

export function UpstreamActivityCard({
  announcements,
  changes,
  channels,
  loading,
  onRefresh,
  className,
}: {
  announcements: UpstreamAnnouncement[]
  changes: RateChangeLog[]
  channels: Channel[]
  loading: boolean
  onRefresh: () => void | Promise<unknown>
  className?: string
}) {
  const [readAnnouncements, setReadAnnouncements] = useState<string[]>([])
  const [dismissedAnnouncements, setDismissedAnnouncements] = useState<string[]>([])
  const [showAllAnnouncements, setShowAllAnnouncements] = useState(false)
  const [selectedAnnouncement, setSelectedAnnouncement] = useState<UpstreamAnnouncement | null>(null)
  const channelByID = useMemo(() => new Map(channels.map((channel) => [channel.id, channel])), [channels])
  const refreshControl = usePanelAutoRefresh(onRefresh, "0")

  useEffect(() => {
    try {
      setReadAnnouncements(parseStoredStringArray(safeStorageGet(ANNOUNCEMENT_READ_KEY)))
      setDismissedAnnouncements(parseStoredStringArray(safeStorageGet(ANNOUNCEMENT_DISMISSED_KEY)))
    } catch {
      setReadAnnouncements([])
      setDismissedAnnouncements([])
    }
  }, [])

  function saveRead(next: string[]) {
    setReadAnnouncements(next)
    safeStorageSet(ANNOUNCEMENT_READ_KEY, JSON.stringify(next))
  }

  function saveDismissed(next: string[]) {
    setDismissedAnnouncements(next)
    safeStorageSet(ANNOUNCEMENT_DISMISSED_KEY, JSON.stringify(next))
  }

  function markAnnouncementRead(item: UpstreamAnnouncement) {
    const id = announcementReadID(item)
    if (readAnnouncements.includes(id)) return
    saveRead([...readAnnouncements, id])
  }

  function dismissAnnouncement(item: UpstreamAnnouncement) {
    const id = announcementReadID(item)
    const prevRead = readAnnouncements
    const prevDismissed = dismissedAnnouncements
    if (!readAnnouncements.includes(id)) saveRead([...readAnnouncements, id])
    if (!dismissedAnnouncements.includes(id)) saveDismissed([...dismissedAnnouncements, id])
    toastWithUndo(`已隐藏公告「${item.title || "上游公告"}」`, {
      undo: () => {
        saveRead(prevRead)
        saveDismissed(prevDismissed)
        toast.success("已恢复显示该公告")
      },
    })
  }

  function dismissAllRead() {
    const prevDismissed = dismissedAnnouncements
    const readSet = new Set(readAnnouncements)
    const next = Array.from(new Set([
      ...dismissedAnnouncements,
      ...announcements.filter((item) => readSet.has(announcementReadID(item))).map(announcementReadID),
    ]))
    saveDismissed(next)
    toastWithUndo("已读公告已关闭", {
      undo: () => {
        saveDismissed(prevDismissed)
        toast.success("已恢复已读公告显示")
      },
    })
  }

  function markAllRead() {
    const ids = Array.from(new Set([...readAnnouncements, ...announcements.map(announcementReadID)]))
    saveRead(ids)
    toast.success("公告已全部标记为已读")
  }

  function sourceLabel(channelID: number, sourceKey?: string) {
    const channel = channelByID.get(channelID)
    if (!channel) return sourceKey || `渠道 #${channelID}`
    return formatChannelDisplayName(channel.name, channel.type)
  }

  function openAnnouncement(item: UpstreamAnnouncement) {
    markAnnouncementRead(item)
    setSelectedAnnouncement(item)
  }

  function renderAnnouncement(item: UpstreamAnnouncement, compact = true) {
    const read = readAnnouncements.includes(announcementReadID(item))
    return (
      <div
        key={item.id}
        className={cn(
          "group rounded-lg border px-2.5 py-2 transition-colors hover:bg-[var(--ops-state-hover)]",
          read ? "border-border bg-background" : "border-brand/30 bg-brand/5",
        )}
      >
        <div className="flex items-start justify-between gap-2">
          <div className="min-w-0">
            <button type="button" className="block max-w-full text-left" onClick={() => openAnnouncement(item)}>
              <p className={cn("line-clamp-1 text-sm", read ? "font-medium" : "font-semibold")}>{item.title || "上游公告"}</p>
            </button>
            <p className="mt-0.5 truncate text-xs text-muted-foreground">{sourceLabel(item.channel_id, item.source_key)}</p>
          </div>
          <div className="flex shrink-0 items-center gap-1.5">
            {!read ? <span className="size-2 rounded-full bg-brand" /> : null}
            {safeExternalURL(item.link) ? <ExternalLink className="mt-0.5 size-3.5 text-muted-foreground" /> : null}
            <Button
              type="button"
              variant="ghost"
              size="icon"
              className="size-6 text-muted-foreground/75 hover:text-foreground sm:opacity-0 sm:group-hover:opacity-100"
              title="关闭这条公告"
              aria-label={`关闭公告：${item.title || "上游公告"}`}
              onClick={(event) => {
                event.stopPropagation()
                dismissAnnouncement(item)
              }}
            >
              <X className="size-3.5" />
            </Button>
          </div>
        </div>
        <button type="button" className="block w-full text-left" onClick={() => openAnnouncement(item)}>
          <p className={cn("mt-1 text-xs leading-5 text-muted-foreground", compact ? "line-clamp-1" : "line-clamp-3")}>
            {stripMarkdownPreview(item.content)}
          </p>
          <p className="mt-1 text-xs text-muted-foreground">{relativeTime(item.published_at || item.first_seen_at)}</p>
        </button>
      </div>
    )
  }

  const visibleAnnouncements = announcements.filter((item) => !dismissedAnnouncements.includes(announcementReadID(item)))
  const priceAnnouncements = visibleAnnouncements.filter(isPriceAnnouncement)
  const selectedSource = selectedAnnouncement ? sourceLabel(selectedAnnouncement.channel_id, selectedAnnouncement.source_key) : ""

  return (
    <>
      <Card className={cn("w-full min-w-0 border border-border shadow-none", className)}>
        <CardHeader className="px-4 pb-2">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <CardTitle className="flex shrink-0 items-center gap-2 whitespace-nowrap text-sm font-semibold">
              <Bell className="size-4 shrink-0" />
              上游动态
            </CardTitle>
            <PanelRefreshControl label="刷新" loading={loading} control={refreshControl} />
          </div>
        </CardHeader>
        <CardContent className="min-h-0 flex-1 space-y-3 overflow-y-auto pr-2">
          <div>
            <div className="mb-2 space-y-2">
              <div className="flex items-center justify-between gap-2">
                <div className="flex items-center gap-2">
                  <p className="text-xs font-medium text-muted-foreground">通知公告</p>
                  <UiBadge variant="quiet" mono>{visibleAnnouncements.length}</UiBadge>
                </div>
                <Button variant="ghost" size="sm" className="h-7 px-2 text-xs" onClick={() => setShowAllAnnouncements(true)}>
                  查看全部
                </Button>
              </div>
              <div className="flex flex-wrap items-center gap-1.5">
                <Button variant="ghost" size="sm" className="h-7 px-2 text-xs" onClick={dismissAllRead} disabled={readAnnouncements.length === 0}>
                  关闭已读
                </Button>
                <Button variant="ghost" size="sm" className="h-7 px-2 text-xs" onClick={markAllRead} disabled={announcements.length === 0}>
                  <CheckCheck className="mr-1.5 size-3.5" />
                  全部已读
                </Button>
              </div>
            </div>
            <div className="space-y-2">
              {visibleAnnouncements.slice(0, 3).map((item) => renderAnnouncement(item))}
              {!loading && visibleAnnouncements.length === 0 ? (
                <p className="rounded-lg border border-dashed border-border px-3 py-4 text-sm text-muted-foreground">暂无公告。</p>
              ) : null}
            </div>
          </div>

          <div>
            <div className="mb-2 flex items-center justify-between">
              <p className="text-xs font-medium text-muted-foreground">价格变动</p>
              <UiBadge variant="quiet" mono>{changes.length || priceAnnouncements.length}</UiBadge>
            </div>
            <div className="space-y-2">
              {changes.map((item) => (
                <div key={item.id} className="rounded-lg border border-border px-2.5 py-2">
                  <div className="flex items-center justify-between gap-3">
                    <div className="min-w-0">
                      <p className="truncate text-sm font-medium">{item.model_name}</p>
                      <p className="mt-0.5 truncate text-xs text-muted-foreground">{sourceLabel(item.channel_id)}</p>
                    </div>
                    <span className={cn("font-mono text-xs", item.old_ratio != null && item.new_ratio > item.old_ratio ? "text-danger" : "text-success")}>
                      {item.old_ratio ?? "-"} → {item.new_ratio}
                    </span>
                  </div>
                  <p className="mt-1 text-xs text-muted-foreground">{relativeTime(item.changed_at)}</p>
                </div>
              ))}
              {changes.length === 0
                ? priceAnnouncements.map((item) => renderAnnouncement(item))
                : null}
              {!loading && changes.length === 0 ? (
                priceAnnouncements.length === 0 ? (
                  <p className="rounded-lg border border-dashed border-border px-3 py-4 text-sm text-muted-foreground">暂无价格变动。</p>
                ) : (
                  <p className="text-xs text-muted-foreground">暂无新的倍率变化日志，已显示最近价格/倍率公告。</p>
                )
              ) : null}
            </div>
          </div>
        </CardContent>
      </Card>

      <UiDrawer
        side="right"
        open={showAllAnnouncements || selectedAnnouncement != null}
        onOpenChange={(nextOpen) => {
          if (!nextOpen) {
            setSelectedAnnouncement(null)
            setShowAllAnnouncements(false)
          }
        }}
        title={selectedAnnouncement ? selectedAnnouncement.title || "上游公告" : "全部上游公告"}
        description={
          selectedAnnouncement
            ? `${selectedSource} · ${relativeTime(selectedAnnouncement.published_at || selectedAnnouncement.first_seen_at)}`
            : `共 ${announcements.length} 条，右侧列表隐藏 ${dismissedAnnouncements.length} 条`
        }
        className="w-[min(52rem,95vw)]"
        headerActions={
          selectedAnnouncement ? (
            showAllAnnouncements ? (
              <Button
                type="button"
                variant="outline"
                size="sm"
                className="h-8 gap-1.5 text-xs"
                onClick={() => setSelectedAnnouncement(null)}
              >
                <ArrowLeft className="size-3.5" />
                返回列表
              </Button>
            ) : undefined
          ) : (
            <div className="flex items-center gap-2">
              <Button variant="outline" size="sm" className="h-8 text-xs" onClick={dismissAllRead}>
                关闭已读
              </Button>
              <Button variant="outline" size="sm" className="h-8 gap-1.5 text-xs" onClick={markAllRead}>
                <CheckCheck className="size-3.5" />
                全部已读
              </Button>
            </div>
          )
        }
      >
        {selectedAnnouncement ? (
          <div className="space-y-3">
            <div className="flex flex-wrap items-center gap-2 text-xs text-muted-foreground">
              <UiBadge variant="quiet">{selectedSource}</UiBadge>
              <span>{relativeTime(selectedAnnouncement.published_at || selectedAnnouncement.first_seen_at)}</span>
            </div>
            <p className="whitespace-pre-wrap text-sm leading-7 text-foreground">{selectedAnnouncement.content}</p>
            {(() => {
              const safeAnnouncementLink = safeExternalURL(selectedAnnouncement.link)
              return safeAnnouncementLink ? (
                <a
                  href={safeAnnouncementLink}
                  target="_blank"
                  rel="noopener noreferrer"
                  className="inline-flex items-center gap-1.5 text-sm text-brand hover:underline"
                >
                  打开原公告
                  <ExternalLink className="size-3.5" />
                </a>
              ) : null
            })()}
          </div>
        ) : (
          <div className="space-y-2">
            {announcements.map((item) => renderAnnouncement(item, false))}
            {announcements.length === 0 ? (
              <p className="rounded-lg border border-dashed border-border px-3 py-8 text-center text-sm text-muted-foreground">暂无公告。</p>
            ) : null}
          </div>
        )}
      </UiDrawer>
    </>
  )
}
