import { useEffect, useMemo, useState } from "react"
import { ArrowUpDown } from "lucide-react"
import { UiBadge } from "@ai-design-system/react/core"
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from "@/components/ui/dialog"
import { ScrollArea } from "@/components/ui/scroll-area"
import { SearchInput } from "@/components/ui/search-input"
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select"
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table"
import { apiFetch } from "@/lib/api"
import { channelTypeLabel, formatRatio, relativeTime } from "@/lib/format"
import type { Channel, RateSnapshot } from "@/lib/api-types"
import type { GroupSortMode } from "./channel-cards-helpers"

interface ChannelGroupRow {
  key: string
  channel: Channel
  rate: RateSnapshot
}

export function ChannelGroupsDialog({
  open,
  onOpenChange,
  channels,
}: {
  open: boolean
  onOpenChange: (open: boolean) => void
  channels: Channel[]
}) {
  const [query, setQuery] = useState("")
  const [sortMode, setSortMode] = useState<GroupSortMode>("channel-asc")
  const [rows, setRows] = useState<ChannelGroupRow[]>([])
  const [loading, setLoading] = useState(false)
  const [error, setError] = useState<string | null>(null)

  useEffect(() => {
    if (!open) return
    let cancelled = false
    setLoading(true)
    setError(null)

    Promise.allSettled(
      channels.map(async (channel) => {
        const rates = await apiFetch<RateSnapshot[]>(`/channels/${channel.id}/rates`)
        return { channel, rates }
      }),
    )
      .then((results) => {
        if (cancelled) return
        const nextRows: ChannelGroupRow[] = []
        let failedCount = 0
        for (const item of results) {
          if (item.status === "fulfilled") {
            const { channel, rates } = item.value
            for (const rate of rates) {
              nextRows.push({
                key: `${channel.id}-${rate.id}`,
                channel,
                rate,
              })
            }
          } else {
            failedCount += 1
          }
        }
        setRows(nextRows)
        if (failedCount > 0 && nextRows.length === 0) {
          setError("加载分组失败")
        } else if (failedCount > 0) {
          setError(`部分渠道（${failedCount} 个）分组加载失败`)
        }
      })
      .finally(() => {
        if (!cancelled) setLoading(false)
      })

    return () => {
      cancelled = true
    }
  }, [open, channels])

  const filteredRows = useMemo(() => {
    const q = query.trim().toLowerCase()
    return rows
      .filter(({ channel, rate }) => {
        if (!q) return true
        return [
          channel.name,
          channelTypeLabel(channel.type),
          rate.model_name,
          rate.description ?? "",
          formatRatio(rate.ratio),
        ].some((value) => value.toLowerCase().includes(q))
      })
      .sort((a, b) => {
        if (sortMode === "ratio-asc" || sortMode === "ratio-desc") {
          const diff = a.rate.ratio - b.rate.ratio
          return sortMode === "ratio-asc" ? diff : -diff
        }
        const diff = a.channel.name.localeCompare(b.channel.name, "zh-CN")
          || a.rate.model_name.localeCompare(b.rate.model_name, "zh-CN")
        return sortMode === "channel-asc" ? diff : -diff
      })
  }, [query, rows, sortMode])

  const channelCount = new Set(rows.map((row) => row.channel.id)).size

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="sm:max-w-4xl">
        <DialogHeader>
          <DialogTitle className="text-base font-medium">{"分组"}</DialogTitle>
          <DialogDescription className="text-xs">
            {loading ? "正在加载全部渠道分组" : `${rows.length} 个分组 · ${channelCount} 个渠道`}
          </DialogDescription>
        </DialogHeader>

        <div className="flex flex-col gap-2 sm:flex-row sm:items-center">
          <SearchInput
            value={query}
            onChange={setQuery}
            placeholder="搜索渠道、分组或倍率"
            className="min-w-0 flex-1"
          />
          <Select value={sortMode} onValueChange={(value) => setSortMode(value as GroupSortMode)}>
            <SelectTrigger className="h-9 w-full gap-2 text-xs sm:w-40">
              <ArrowUpDown className="size-4 text-muted-foreground" />
              <SelectValue />
            </SelectTrigger>
            <SelectContent align="end">
              <SelectItem value="channel-asc">{"渠道 A-Z"}</SelectItem>
              <SelectItem value="channel-desc">{"渠道 Z-A"}</SelectItem>
              <SelectItem value="ratio-asc">{"倍率从低到高"}</SelectItem>
              <SelectItem value="ratio-desc">{"倍率从高到低"}</SelectItem>
            </SelectContent>
          </Select>
        </div>

        {error && rows.length > 0 ? (
          <div role="alert" className="rounded-md border border-warning/35 bg-warning/10 px-3 py-1.5 text-xs text-warning">
            {error}
          </div>
        ) : null}

        <ScrollArea className="h-[60vh] rounded-md border">
          <Table className="w-full min-w-[680px] table-fixed" ariaLabel="全渠道分组倍率列表">
            <colgroup>
              <col className="w-[18%]" />
              <col className="w-[13%]" />
              <col className="w-[43%]" />
              <col className="w-[13%]" />
              <col className="w-[13%]" />
            </colgroup>
            <TableHeader className="bg-muted/35">
              <TableRow>
                <TableHead>{"渠道"}</TableHead>
                <TableHead>{"类型"}</TableHead>
                <TableHead>{"分组"}</TableHead>
                <TableHead className="text-right">{"倍率"}</TableHead>
                <TableHead className="text-right">{"更新"}</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {loading ? (
                <TableRow>
                  <TableCell colSpan={5} className="h-24 text-center text-sm text-muted-foreground">
                    {"加载中…"}
                  </TableCell>
                </TableRow>
              ) : error && rows.length === 0 ? (
                <TableRow>
                  <TableCell colSpan={5} className="h-24 text-center text-sm text-danger">
                    {error}
                  </TableCell>
                </TableRow>
              ) : filteredRows.length === 0 ? (
                <TableRow>
                  <TableCell colSpan={5} className="h-24 text-center text-sm text-muted-foreground">
                    {rows.length === 0 ? "暂无分组数据" : "没有匹配的分组"}
                  </TableCell>
                </TableRow>
              ) : (
                filteredRows.map(({ key, channel, rate }) => (
                  <TableRow key={key}>
                    <TableCell className="truncate font-medium text-foreground" title={channel.name}>{channel.name}</TableCell>
                    <TableCell>
                      <UiBadge variant="dot" tone={channel.type === "newapi" ? "accent" : "success"}>
                        {channelTypeLabel(channel.type)}
                      </UiBadge>
                    </TableCell>
                    <TableCell className="whitespace-normal">
                      <div className="text-sm font-medium text-foreground">{rate.model_name}</div>
                      {rate.description ? (
                        <div className="mt-0.5 line-clamp-2 text-xs text-muted-foreground">
                          {rate.description}
                        </div>
                      ) : null}
                    </TableCell>
                    <TableCell className="text-right tabular-nums">
                      <UiBadge
                        variant="dot"
                        tone={rate.ratio <= 0.8 ? "success" : rate.ratio > 2 ? "danger" : rate.ratio > 1.2 ? "warning" : "neutral"}
                        mono
                      >
                        {formatRatio(rate.ratio)}
                      </UiBadge>
                    </TableCell>
                    <TableCell className="text-right text-xs text-muted-foreground">
                      {relativeTime(rate.last_seen_at)}
                    </TableCell>
                  </TableRow>
                ))
              )}
            </TableBody>
          </Table>
        </ScrollArea>
      </DialogContent>
    </Dialog>
  )
}

