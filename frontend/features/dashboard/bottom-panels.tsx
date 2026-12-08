"use client"

import { Fragment, memo, useEffect, useMemo, useState } from "react"
import {
  AlertTriangle,
  ArrowUpRight,
  Bell,
  Clock3,
  KeyRound,
  Plus,
  ShieldX,
  Trash2,
} from "lucide-react"
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card"
import { Button } from "@/components/ui/button"
import { Badge } from "@/components/ui/badge"
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog"
import {
  useAnnouncements,
  useDashboardSummary,
  useNotificationLogs,
} from "@/lib/queries"
import { apiFetch } from "@/lib/api"
import { channelTypeLabel, dateTime, relativeTime } from "@/lib/format"
import { cn, safeExternalURL } from "@/lib/utils"
import type { LucideIcon } from "lucide-react"
import type {
  NotificationEvent,
  NotificationLog,
  NotificationLogPage,
  UpstreamAnnouncement,
} from "@/lib/api-types"

const eventMeta: Record<NotificationEvent, { icon: LucideIcon; cls: string }> = {
  balance_low: { icon: AlertTriangle, cls: "text-warning" },
  balance_burn_rate_high: { icon: AlertTriangle, cls: "text-warning" },
  active_group_balance_risk: { icon: AlertTriangle, cls: "text-warning" },
  scheduler_key_error_rate_high: { icon: ShieldX, cls: "text-danger" },
  login_failed: { icon: ShieldX, cls: "text-danger" },
  captcha_failed: { icon: KeyRound, cls: "text-danger" },
  rate_changed: { icon: ArrowUpRight, cls: "text-brand" },
  rate_margin_inverted: { icon: AlertTriangle, cls: "text-danger" },
  rate_guard_paused: { icon: AlertTriangle, cls: "text-danger" },
  rate_guard_recovered: { icon: ArrowUpRight, cls: "text-success" },
  rate_auto_adjusted: { icon: ArrowUpRight, cls: "text-brand" },
  rate_structure_changed: { icon: ArrowUpRight, cls: "text-brand" },
  rate_added: { icon: Plus, cls: "text-brand" },
  rate_removed: { icon: Trash2, cls: "text-warning" },
  announcement: { icon: Bell, cls: "text-brand" },
  monitor_failed: { icon: ShieldX, cls: "text-danger" },
  subscription_daily_remaining_low: { icon: AlertTriangle, cls: "text-warning" },
  subscription_weekly_remaining_low: { icon: AlertTriangle, cls: "text-warning" },
  subscription_monthly_remaining_low: { icon: AlertTriangle, cls: "text-warning" },
  subscription_expiring: { icon: Clock3, cls: "text-warning" },
  security_alert: { icon: ShieldX, cls: "text-danger" },
  security_fund_anomaly: { icon: AlertTriangle, cls: "text-danger" },
  security_traffic_attack: { icon: ShieldX, cls: "text-danger" },
  real_cost_surge_paused: { icon: ShieldX, cls: "text-danger" },
  upstream_key_invalidated: { icon: Trash2, cls: "text-danger" },
  group_redundancy_degraded: { icon: AlertTriangle, cls: "text-warning" },
  autopilot_standby_promoted: { icon: ArrowUpRight, cls: "text-success" },
  model_catalog_drift: { icon: AlertTriangle, cls: "text-warning" },
  arbitrage_opportunity: { icon: Plus, cls: "text-success" },
  daily_autopilot_digest: { icon: Bell, cls: "text-brand" },
  autopilot_blast_breaker: { icon: ShieldX, cls: "text-danger" },
}

const FEED_PREVIEW_SIZE = 10
const FEED_DIALOG_SIZE = 20

export const AlertFeed = memo(function AlertFeed() {
  const [detailOpen, setDetailOpen] = useState(false)
  const [page, setPage] = useState(1)
  const [feed, setFeed] = useState<NotificationLog[]>([])
  const [feedMeta, setFeedMeta] = useState<{ total: number; pages: number }>({
    total: 0,
    pages: 1,
  })
  const [feedLoading, setFeedLoading] = useState(false)
  const [feedError, setFeedError] = useState<string | null>(null)
  const preview = useNotificationLogs(1, FEED_PREVIEW_SIZE)
  const items = preview.data?.items ?? []

  function loadNextPage() {
    if (feedLoading || page >= feedMeta.pages) return
    setPage((prev) => prev + 1)
  }

  useEffect(() => {
    if (!detailOpen) return
    let cancelled = false
    setFeedLoading(true)
    setFeedError(null)
    apiFetch<NotificationLogPage>(
      `/notifications/logs?page=${page}&page_size=${FEED_DIALOG_SIZE}`,
    )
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
        setFeedError(err.message || "加载告警记录失败")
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
    setFeedMeta({ total: 0, pages: 1 })
    setFeedError(null)
    setPage(1)
    setDetailOpen(true)
  }

  return (
    <>
      <Card className="ops-surface ops-card-motion rounded-[var(--ui-panel-radius)] border shadow-none lg:h-100">
        <CardHeader className="flex shrink-0 flex-row items-center justify-between gap-2 px-4 pb-2">
          <CardTitle className="text-base font-semibold">{"告警动态"}</CardTitle>
          <div className="flex items-center gap-3">
            <span className="text-xs text-muted-foreground">
              {preview.data?.total ? `共 ${preview.data.total} 条` : ""}
            </span>
            <Button size="sm" variant="ghost" className="h-7 px-2 text-xs" onClick={openDetail}>
              {"查看更多"}
            </Button>
          </div>
        </CardHeader>
        <CardContent className="min-h-0 flex-1 px-0">
          {preview.loading ? (
            <p className="px-4 py-3 text-xs text-muted-foreground">{"加载中…"}</p>
          ) : items.length === 0 ? (
            <div className="flex h-full min-h-40 flex-col items-center justify-center gap-2 px-4 py-8 text-center text-muted-foreground">
              <span className="flex size-8 items-center justify-center rounded-full bg-muted/60">
                <Bell className="size-4" aria-hidden="true" />
              </span>
              <p className="text-xs">{"暂无告警记录"}</p>
            </div>
          ) : (
            <div className="max-h-80 overflow-y-auto overscroll-contain lg:h-full lg:max-h-none">
              <ul className="divide-y divide-border">
                {items.map((a) => {
                  const meta = eventMeta[a.event] ?? { icon: AlertTriangle, cls: "text-muted-foreground" }
                  return (
                    <li key={a.id} className="px-4 py-2.5">
                      <div className="flex min-w-0 items-start gap-2.5">
                        <meta.icon className={cn("size-4 shrink-0", meta.cls)} />
                        <div className="min-w-0 flex-1">
                          <div className="flex min-w-0 items-start justify-between gap-3">
                            <p className="min-w-0 flex-1 truncate text-sm text-foreground">{a.subject}</p>
                            <span className="shrink-0 text-xs text-muted-foreground">
                              {relativeTime(a.sent_at)}
                            </span>
                          </div>
                          <p className="truncate text-xs text-muted-foreground">
                            {a.channel_name
                              ? `${a.channel_name}${a.channel_type ? ` · ${channelTypeLabel(a.channel_type)}` : ""}`
                              : `渠道 #${a.channel_id}${a.channel_type ? ` · ${channelTypeLabel(a.channel_type)}` : ""}`}
                          </p>
                        </div>
                      </div>
                    </li>
                  )
                })}
              </ul>
            </div>
          )}
        </CardContent>
      </Card>

      <Dialog open={detailOpen} onOpenChange={setDetailOpen}>
        <DialogContent className="max-h-[85vh] overflow-hidden sm:max-w-3xl">
          <DialogHeader>
            <DialogTitle>{"告警动态"}</DialogTitle>
            <DialogDescription className="sr-only">按时间倒序查看工作台推送的告警历史记录。</DialogDescription>
          </DialogHeader>
          <div
            className="max-h-[60vh] overflow-y-auto overscroll-contain rounded-md border border-border"
            onScroll={(e) => {
              const target = e.target as HTMLElement
              if (target.scrollTop + target.clientHeight >= target.scrollHeight - 32) {
                loadNextPage()
              }
            }}
          >
            <ul className="divide-y divide-border">
              {feed.map((a) => {
                const meta = eventMeta[a.event] ?? { icon: AlertTriangle, cls: "text-muted-foreground" }
                return (
                  <li key={a.id} className="px-4 py-3">
                    <div className="flex min-w-0 items-start gap-2.5">
                      <meta.icon className={cn("mt-0.5 size-4 shrink-0", meta.cls)} />
                      <div className="min-w-0 flex-1">
                        <div className="flex min-w-0 items-start justify-between gap-3">
                          <p className="min-w-0 flex-1 text-sm font-medium text-foreground">{a.subject}</p>
                          <span className="shrink-0 text-xs text-muted-foreground">
                            {relativeTime(a.sent_at)}
                          </span>
                        </div>
                        <p className="mt-1 text-xs text-muted-foreground">
                          {a.channel_name
                            ? `${a.channel_name}${a.channel_type ? ` · ${channelTypeLabel(a.channel_type)}` : ""}`
                            : `渠道 #${a.channel_id}${a.channel_type ? ` · ${channelTypeLabel(a.channel_type)}` : ""}`}
                        </p>
                        {a.body ? (
                          <p className="mt-1 text-xs leading-5 text-muted-foreground">
                            {a.body}
                          </p>
                        ) : null}
                        {!a.success && a.error_message ? (
                          <p className="mt-1 text-xs leading-5 text-danger">{a.error_message}</p>
                        ) : null}
                      </div>
                    </div>
                  </li>
                )
              })}
              {feedLoading && feed.length === 0 ? (
                <li className="px-4 py-6 text-sm text-muted-foreground">{"加载中…"}</li>
              ) : null}
              {!feedLoading && feed.length === 0 ? (
                <li className="px-4 py-6 text-sm text-muted-foreground">{"暂无告警记录"}</li>
              ) : null}
              {feedLoading && feed.length > 0 ? (
                <li className="px-4 py-3 text-xs text-muted-foreground">{"加载更多中…"}</li>
              ) : null}
            </ul>
          </div>
          {feedError ? <p className="text-sm text-danger">{feedError}</p> : null}
          <div className="flex flex-col gap-2 sm:flex-row sm:items-center sm:justify-between">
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

export const UpstreamAnnouncements = memo(function UpstreamAnnouncements() {
  const summary = useDashboardSummary()
  const preview = useAnnouncements(1, FEED_PREVIEW_SIZE)
  const [active, setActive] = useState<UpstreamAnnouncement | null>(null)
  const [detailOpen, setDetailOpen] = useState(false)
  const [page, setPage] = useState(1)
  const [feed, setFeed] = useState<UpstreamAnnouncement[]>([])
  const [feedMeta, setFeedMeta] = useState<{ total: number; pages: number }>({
    total: 0,
    pages: 1,
  })
  const [feedLoading, setFeedLoading] = useState(false)
  const [feedError, setFeedError] = useState<string | null>(null)
  const items = preview.data?.items ?? []
  const channels = summary.data?.channels ?? []

  const channelByID = useMemo(
    () => new Map(channels.map((c) => [c.id, c] as const)),
    [channels],
  )
  const activeChannel = active ? channelByID.get(active.channel_id) : null
  const safeActiveLink = safeExternalURL(active?.link)

  function loadNextPage() {
    if (feedLoading || page >= feedMeta.pages) return
    setPage((prev) => prev + 1)
  }

  useEffect(() => {
    if (!detailOpen) return
    let cancelled = false
    setFeedLoading(true)
    setFeedError(null)
    apiFetch<{ items: UpstreamAnnouncement[]; total: number; pages: number }>(
      `/announcements?page=${page}&page_size=${FEED_DIALOG_SIZE}`,
    )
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
        setFeedError(err.message || "加载上游公告失败")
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
    setFeedMeta({ total: 0, pages: 1 })
    setFeedError(null)
    setPage(1)
    setDetailOpen(true)
  }

  return (
    <>
      <Card className="ops-surface ops-card-motion flex flex-col rounded-[var(--ui-panel-radius)] border shadow-none lg:h-100">
        <CardHeader className="flex shrink-0 flex-row items-center justify-between gap-2 px-4 pb-2">
          <CardTitle className="text-base font-semibold">{"上游公告"}</CardTitle>
          <div className="flex items-center gap-3">
            <span className="text-xs text-muted-foreground">
              {preview.data?.total ? `共 ${preview.data.total} 条` : ""}
            </span>
            {preview.data?.total && preview.data.total > items.length ? (
              <Button size="sm" variant="ghost" className="h-7 px-2 text-xs" onClick={openDetail}>
                {"查看更多"}
              </Button>
            ) : null}
          </div>
        </CardHeader>
        <CardContent className="min-h-0 flex-1 overflow-hidden px-0 pt-0">
          {preview.loading ? (
            <p className="px-4 py-3 text-xs text-muted-foreground">{"加载中…"}</p>
          ) : items.length === 0 ? (
            <div className="flex h-full min-h-40 flex-col items-center justify-center gap-2 px-4 py-8 text-center text-muted-foreground">
              <span className="flex size-8 items-center justify-center rounded-full bg-muted/60">
                <Clock3 className="size-4" aria-hidden="true" />
              </span>
              <p className="text-xs">{"暂无上游公告"}</p>
            </div>
          ) : (
            <div className="max-h-80 overflow-y-auto overscroll-contain lg:h-full lg:max-h-none">
              <ul className="divide-y divide-border">
                {items.map((item) => {
                  const ch = channelByID.get(item.channel_id)
                  const title = announcementTitle(item)
                  const when = item.published_at || item.first_seen_at
                  return (
                    <li key={item.id}>
                      <button
                        type="button"
                        className="block w-full px-4 py-2.5 text-left transition-colors hover:bg-muted/40"
                        onClick={() => setActive(item)}
                      >
                        <div className="mb-1.5 flex min-w-0 items-start justify-between gap-3">
                          <div className="flex min-w-0 flex-1 items-start gap-2">
                            <span className="min-w-0 flex-1 truncate text-sm font-medium text-foreground">{title}</span>
                            {item.type ? (
                              <Badge variant="outline" className="h-5 shrink-0 px-1.5 text-[0.75rem]">
                                {item.type}
                              </Badge>
                            ) : null}
                          </div>
                          <span className="shrink-0 text-xs text-muted-foreground">{relativeTime(when)}</span>
                        </div>
                        <div className="flex min-w-0">
                          <span className="truncate text-xs text-muted-foreground">
                            {ch ? `${ch.name} · ${channelTypeLabel(ch.type)}` : `渠道 #${item.channel_id}`}
                          </span>
                        </div>
                      </button>
                    </li>
                  )
                })}
              </ul>
            </div>
          )}
        </CardContent>
      </Card>

      <Dialog open={active !== null} onOpenChange={(open) => !open && setActive(null)}>
        <DialogContent className="max-h-[85vh] overflow-hidden sm:max-w-2xl">
          {active ? (
            <>
              <DialogHeader>
                <DialogTitle className="pr-8 leading-6">{announcementTitle(active)}</DialogTitle>
                <DialogDescription className="sr-only">上游渠道发布的公告详情与正文内容。</DialogDescription>
              </DialogHeader>
              <div className="flex flex-wrap items-center gap-2 text-xs text-muted-foreground">
                <Badge variant="outline">
                  {activeChannel
                    ? `${activeChannel.name} · ${channelTypeLabel(activeChannel.type)}`
                    : `渠道 #${active.channel_id}`}
                </Badge>
                {active.type ? <Badge variant="outline">{active.type}</Badge> : null}
                <span>{dateTime(active.published_at || active.first_seen_at)}</span>
              </div>
              <div className="max-h-[56vh] overflow-y-auto overscroll-contain rounded-md border border-border">
                <MarkdownContent content={active.content} />
              </div>
              {safeActiveLink ? (
                <a
                  href={safeActiveLink}
                  target="_blank"
                  rel="noopener noreferrer"
                  className="text-xs text-brand hover:underline"
                >
                  {safeActiveLink}
                </a>
              ) : null}
            </>
          ) : null}
        </DialogContent>
      </Dialog>

      <Dialog open={detailOpen} onOpenChange={setDetailOpen}>
        <DialogContent className="max-h-[85vh] overflow-hidden sm:max-w-3xl">
          <DialogHeader>
            <DialogTitle>{"上游公告"}</DialogTitle>
            <DialogDescription className="sr-only">查看所有已采集的上游渠道公告列表。</DialogDescription>
          </DialogHeader>
          <div
            className="max-h-[60vh] overflow-y-auto overscroll-contain rounded-md border border-border"
            onScroll={(e) => {
              const target = e.target as HTMLElement
              if (target.scrollTop + target.clientHeight >= target.scrollHeight - 32) {
                loadNextPage()
              }
            }}
          >
            <ul className="divide-y divide-border">
              {feed.map((item) => {
                const ch = channelByID.get(item.channel_id)
                const when = item.published_at || item.first_seen_at
                return (
                  <li key={item.id}>
                    <button
                      type="button"
                      className="block w-full px-4 py-2.5 text-left transition-colors hover:bg-muted/40"
                      onClick={() => setActive(item)}
                    >
                      <div className="mb-1.5 flex min-w-0 items-start justify-between gap-3">
                        <div className="flex min-w-0 flex-1 items-start gap-2">
                          <span className="min-w-0 flex-1 truncate text-sm font-medium text-foreground">
                            {announcementTitle(item)}
                          </span>
                          {item.type ? (
                            <Badge variant="outline" className="h-5 shrink-0 px-1.5 text-[0.75rem]">
                              {item.type}
                            </Badge>
                          ) : null}
                        </div>
                        <span className="shrink-0 text-xs text-muted-foreground">
                          {relativeTime(when)}
                        </span>
                      </div>
                      <div className="flex min-w-0">
                        <span className="truncate text-xs text-muted-foreground">
                          {ch ? `${ch.name} · ${channelTypeLabel(ch.type)}` : `渠道 #${item.channel_id}`}
                        </span>
                      </div>
                    </button>
                  </li>
                )
              })}
              {feedLoading && feed.length === 0 ? (
                <li className="px-4 py-6 text-sm text-muted-foreground">{"加载中…"}</li>
              ) : null}
              {!feedLoading && feed.length === 0 ? (
                <li className="px-4 py-6 text-sm text-muted-foreground">{"暂无上游公告"}</li>
              ) : null}
              {feedLoading && feed.length > 0 ? (
                <li className="px-4 py-3 text-xs text-muted-foreground">{"加载更多中…"}</li>
              ) : null}
            </ul>
          </div>
          {feedError ? <p className="text-sm text-danger">{feedError}</p> : null}
          <div className="flex flex-col gap-2 sm:flex-row sm:items-center sm:justify-between">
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

function announcementTitle(item: UpstreamAnnouncement): string {
  const title = item.title?.trim()
  if (title) return title
  const content = item.content.trim()
  if (!content) return "上游公告"
  const chars = Array.from(content)
  return chars.length > 32 ? `${chars.slice(0, 32).join("")}...` : content
}

function MarkdownContent({ content }: { content: string }) {
  const blocks = parseMarkdownBlocks(content)
  if (blocks.length === 0) {
    return <div className="p-4 text-sm leading-6 text-muted-foreground">{"—"}</div>
  }
  return (
    <div className="space-y-3 break-words p-4 text-sm leading-6 text-foreground">
      {blocks.map((block, idx) => {
        switch (block.type) {
          case "heading":
            return (
              <div key={idx} className={cn("font-semibold text-foreground", block.level === 1 ? "text-lg" : "text-base")}>
                {renderInlineMarkdown(block.text)}
              </div>
            )
          case "quote":
            return (
              <blockquote key={idx} className="border-l-2 border-border pl-3 text-muted-foreground">
                {renderInlineMarkdown(block.text)}
              </blockquote>
            )
          case "code":
            return (
              <pre key={idx} className="overflow-x-auto rounded-md bg-muted px-3 py-2 font-mono text-xs leading-5">
                <code>{block.text}</code>
              </pre>
            )
          case "list":
            return (
              <ul key={idx} className="space-y-1 pl-5">
                {block.items.map((item, itemIdx) => (
                  <li key={itemIdx} className="list-disc">
                    {renderInlineMarkdown(item)}
                  </li>
                ))}
              </ul>
            )
          default:
            return <p key={idx}>{renderInlineMarkdown(block.text)}</p>
        }
      })}
    </div>
  )
}

type MarkdownBlock =
  | { type: "heading"; level: number; text: string }
  | { type: "quote"; text: string }
  | { type: "code"; text: string }
  | { type: "list"; items: string[] }
  | { type: "paragraph"; text: string }

function parseMarkdownBlocks(content: string): MarkdownBlock[] {
  const lines = content.replace(/\r\n/g, "\n").split("\n")
  const blocks: MarkdownBlock[] = []
  let paragraph: string[] = []
  let list: string[] = []
  let code: string[] | null = null

  const flushParagraph = () => {
    const text = paragraph.join("\n").trim()
    if (text) blocks.push({ type: "paragraph", text })
    paragraph = []
  }
  const flushList = () => {
    if (list.length > 0) blocks.push({ type: "list", items: list })
    list = []
  }

  for (const line of lines) {
    if (line.trim().startsWith("```")) {
      flushParagraph()
      flushList()
      if (code) {
        blocks.push({ type: "code", text: code.join("\n") })
        code = null
      } else {
        code = []
      }
      continue
    }
    if (code) {
      code.push(line)
      continue
    }

    const trimmed = line.trim()
    if (!trimmed) {
      flushParagraph()
      flushList()
      continue
    }

    const heading = /^(#{1,6})\s+(.+)$/.exec(trimmed)
    if (heading) {
      flushParagraph()
      flushList()
      blocks.push({ type: "heading", level: heading[1].length, text: heading[2] })
      continue
    }

    const quote = /^>\s?(.+)$/.exec(trimmed)
    if (quote) {
      flushParagraph()
      flushList()
      blocks.push({ type: "quote", text: quote[1] })
      continue
    }

    const bullet = /^[-*+]\s+(.+)$/.exec(trimmed)
    if (bullet) {
      flushParagraph()
      list.push(bullet[1])
      continue
    }

    flushList()
    paragraph.push(line)
  }
  flushParagraph()
  flushList()
  if (code && code.length > 0) blocks.push({ type: "code", text: code.join("\n") })
  return blocks
}

function renderInlineMarkdown(text: string) {
  const parts = text.split(/(\*\*[^*]+\*\*|`[^`]+`|\[[^\]]+\]\([^)]+\)|https?:\/\/\S+)/g)
  return parts.map((part, idx) => {
    if (!part) return null
    if (part.startsWith("**") && part.endsWith("**")) {
      return <strong key={idx}>{part.slice(2, -2)}</strong>
    }
    if (part.startsWith("`") && part.endsWith("`")) {
      return (
        <code key={idx} className="rounded bg-muted px-1 py-0.5 font-mono text-xs">
          {part.slice(1, -1)}
        </code>
      )
    }
    const link = /^\[([^\]]+)\]\(([^)]+)\)$/.exec(part)
    if (link) {
      const href = safeExternalURL(link[2])
      if (!href) return <span key={idx}>{link[1]}</span>
      return (
        <a key={idx} href={href} target="_blank" rel="noopener noreferrer" className="text-brand hover:underline">
          {link[1]}
        </a>
      )
    }
    if (/^https?:\/\//.test(part)) {
      const href = safeExternalURL(part)
      if (!href) return <span key={idx}>{part}</span>
      return (
        <a key={idx} href={href} target="_blank" rel="noopener noreferrer" className="text-brand hover:underline">
          {part}
        </a>
      )
    }
    return (
      <Fragment key={idx}>
        {part.split("\n").map((line, lineIdx, arr) => (
          <Fragment key={lineIdx}>
            {line}
            {lineIdx < arr.length - 1 ? <br /> : null}
          </Fragment>
        ))}
      </Fragment>
    )
  })
}

export const BottomPanels = memo(function BottomPanels() {
  return (
    <div className="grid grid-cols-1 gap-3 lg:grid-cols-2">
      <AlertFeed />
      <UpstreamAnnouncements />
    </div>
  )
})
