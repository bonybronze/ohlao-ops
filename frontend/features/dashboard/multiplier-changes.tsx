import { memo, useEffect, useMemo, useState } from "react"
import { ArrowDownRight, ArrowUpRight } from "lucide-react"
import { UiSkeleton } from "@ai-design-system/react/primitives"
import { Button } from "@/components/ui/button"
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card"
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog"
import { ScrollArea } from "@/components/ui/scroll-area"
import { apiFetch } from "@/lib/api"
import type { RateChangeLog, RateChangeLogPage } from "@/lib/api-types"
import { channelNameContainsType, channelTypeLabel, formatRatio, ratioDelta, relativeTime, shortTime } from "@/lib/format"
import { useChannels, useDashboardSummary } from "@/lib/queries"
import { cn } from "@/lib/utils"

const DIALOG_SIZE = 20

export const MultiplierChanges = memo(function MultiplierChanges() {
  const summary = useDashboardSummary()
  const channels = useChannels()
  const [detailOpen, setDetailOpen] = useState(false)
  const [page, setPage] = useState(1)
  const [feed, setFeed] = useState<RateChangeLog[]>([])
  const [feedMeta, setFeedMeta] = useState<{ total: number; pages: number }>({
    total: 0,
    pages: 1,
  })
  const [feedLoading, setFeedLoading] = useState(false)
  const [feedError, setFeedError] = useState<string | null>(null)

  const channelMap = useMemo(() => {
    const m = new Map<number, { name: string; type: string }>()
    for (const c of channels.data ?? []) m.set(c.id, { name: c.name, type: c.type })
    return m
  }, [channels.data])

  const items = summary.data?.recent_rate_changes ?? []

  function loadNextPage() {
    if (feedLoading || page >= feedMeta.pages) return
    setPage((prev) => prev + 1)
  }

  useEffect(() => {
    if (!detailOpen) return
    let cancelled = false
    setFeedLoading(true)
    setFeedError(null)
    apiFetch<RateChangeLogPage>(`/rate-changes?page=${page}&page_size=${DIALOG_SIZE}`)
      .then((res) => {
        if (cancelled) return
        const next = Array.isArray(res?.items) ? res.items : []
        setFeed((prev) => (page === 1 ? next : [...prev, ...next]))
        setFeedMeta({
          total: res?.total ?? 0,
          pages: Math.max(1, res?.pages ?? 1),
        })
      })
      .catch((e) => {
        if (cancelled) return
        const err = e as Error
        setFeedError(err.message || "加载倍率变动记录失败")
      })
      .finally(() => {
        if (!cancelled) setFeedLoading(false)
      })
    return () => {
      cancelled = true
    }
  }, [detailOpen, page])

  function openDetail() {
    setFeed([])
    setFeedMeta({ total: items.length, pages: 1 })
    setFeedError(null)
    setPage(1)
    setDetailOpen(true)
  }

  return (
    <>
      <Card className="ops-surface ops-card-motion flex h-full min-h-0 flex-col overflow-hidden ops-panel-radius border py-0">
        <CardHeader className="flex min-h-10 shrink-0 flex-row items-center justify-between px-5 pb-2 pt-1">
          <CardTitle className="text-[0.9375rem] font-semibold tracking-[-0.015em]">{"最近倍率变动"}</CardTitle>
          <div className="flex items-center gap-2">
            <span className="text-xs text-muted-foreground tabular-nums">{items.length > 0 ? `${items.length} 条` : ""}</span>
            <Button size="sm" variant="ghost" className="h-7 px-2 text-xs text-muted-foreground hover:text-foreground" onClick={openDetail}>
              {"查看更多"}
            </Button>
          </div>
        </CardHeader>
        <CardContent className="min-h-0 flex-1 overflow-hidden px-0 pb-3">
          {summary.loading ? (
            <div className="space-y-3 px-5 py-3" aria-busy="true">
              {[0, 1, 2, 3].map((row) => (
                <div key={row} className="flex items-center justify-between gap-3">
                  <div className="flex-1 space-y-1.5">
                    <UiSkeleton variant="block" height={14} width="40%" delayMs={0} minDurationMs={0} className="block rounded-sm" />
                    <UiSkeleton variant="block" height={12} width="60%" delayMs={0} minDurationMs={0} className="block rounded-sm" />
                  </div>
                  <UiSkeleton variant="block" height={16} width={64} delayMs={0} minDurationMs={0} className="block shrink-0 rounded-sm" />
                </div>
              ))}
            </div>
          ) : items.length === 0 ? (
            <div className="flex h-full min-h-40 flex-col items-center justify-center gap-2 px-6 py-8 text-center text-muted-foreground">
              <span className="flex size-8 items-center justify-center rounded-full bg-muted/60">
                <ArrowUpRight className="size-4" aria-hidden="true" />
              </span>
              <p className="text-xs">{"暂无倍率变动记录"}</p>
            </div>
          ) : (
            <ScrollArea type="hover" className="h-72 lg:h-full">
              <ul className="divide-y divide-border">
                {items.map((item) => (
                  <MultiplierChangeRow key={item.id} item={item} channelMap={channelMap} />
                ))}
              </ul>
            </ScrollArea>
          )}
        </CardContent>
      </Card>

      <Dialog open={detailOpen} onOpenChange={setDetailOpen}>
        <DialogContent className="max-h-[85vh] overflow-hidden sm:max-w-3xl">
          <DialogHeader>
            <DialogTitle>{"最近倍率变动"}</DialogTitle>
            <DialogDescription className="sr-only">按时间倒序查看全部渠道与模型的倍率变动历史。</DialogDescription>
          </DialogHeader>
          <div
            className="max-h-[60vh] overflow-y-auto rounded-md border border-border"
            onScroll={(e) => {
              const target = e.currentTarget
              if (target.scrollTop + target.clientHeight >= target.scrollHeight - 32) {
                loadNextPage()
              }
            }}
          >
            <ul className="divide-y divide-border">
              {feed.map((item) => (
                <MultiplierChangeRow key={item.id} item={item} channelMap={channelMap} compact />
              ))}
              {feedLoading && feed.length === 0 ? (
                <li className="px-4 py-6 text-sm text-muted-foreground">{"加载中…"}</li>
              ) : null}
              {!feedLoading && feed.length === 0 ? (
                <li className="px-4 py-6 text-sm text-muted-foreground">{"暂无倍率变动记录"}</li>
              ) : null}
              {feedLoading && feed.length > 0 ? (
                <li className="px-4 py-3 text-xs text-muted-foreground">{"加载更多中…"}</li>
              ) : null}
            </ul>
          </div>
          {feedError ? <p className="text-sm text-danger">{feedError}</p> : null}
          <div className="flex items-center justify-between">
            <span className="text-xs text-muted-foreground">
              {feedMeta.total > 0 ? `已加载 ${feed.length} / ${feedMeta.total} 条` : ""}
            </span>
            <Button
              variant="outline"
              size="sm"
              disabled={feedLoading || page >= feedMeta.pages}
              onClick={loadNextPage}
            >
              {feedLoading && page > 1 ? "加载中…" : "查看更多"}
            </Button>
          </div>
        </DialogContent>
      </Dialog>
    </>
  )
})

const MultiplierChangeRow = memo(function MultiplierChangeRow({
  item,
  channelMap,
  compact = false,
}: {
  item: RateChangeLog
  channelMap: Map<number, { name: string; type: string }>
  compact?: boolean
}) {
  const ch = channelMap.get(item.channel_id)
  const delta = ratioDelta(item.old_ratio, item.new_ratio)
  const isUp = delta.direction === "up"
  const chType = ch?.type ?? ""
  const showTypeSuffix = Boolean(chType) && !channelNameContainsType(ch?.name, chType)

  return (
    <li className={cn("flex items-start gap-2.5 sm:gap-3", compact ? "px-4 py-2.5" : "px-4 py-2.5 sm:px-5")}>
      <div className="flex flex-col items-center gap-0.5 pt-1">
        <span className={cn("size-2 rounded-full", isUp ? "bg-danger" : "bg-success")} />
      </div>
      <div className="shrink-0 text-xs leading-relaxed text-muted-foreground sm:text-xs">
        <p>{relativeTime(item.changed_at)}</p>
        <p>{shortTime(item.changed_at)}</p>
      </div>

      <div className="min-w-0 flex-1">
        <div className="flex min-w-0 flex-wrap items-baseline gap-x-2 gap-y-0.5">
          <span className="truncate text-[0.8125rem] font-semibold text-foreground">{item.model_name}</span>
          <span className="truncate text-xs text-muted-foreground">
            {ch?.name ?? `#${item.channel_id}`}
            {showTypeSuffix ? ` · ${channelTypeLabel(chType)}` : ""}
          </span>
        </div>
        <div className="mt-1 flex items-center gap-1.5 text-xs tabular-nums">
          <span className="text-muted-foreground">{formatRatio(item.old_ratio)}</span>
          <span className="text-muted-foreground/60">{"→"}</span>
          <span className={cn("font-mono font-medium", isUp ? "text-danger" : "text-success")}>
            {formatRatio(item.new_ratio)}
          </span>
        </div>
      </div>

      <div className="shrink-0 pt-0.5">
        <span
          className={cn(
            "inline-flex items-center gap-0.5 font-mono text-xs font-semibold tabular-nums",
            isUp ? "text-danger" : "text-success",
          )}
        >
          {isUp ? <ArrowUpRight className="size-3.5" /> : <ArrowDownRight className="size-3.5" />}
          {delta.pct}
        </span>
      </div>
    </li>
  )
})
