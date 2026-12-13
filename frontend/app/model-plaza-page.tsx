"use client"

import { useCallback, useEffect, useMemo, useState } from "react"
import { Boxes, Download, RefreshCw, Search, Tags } from "lucide-react"
import { toast } from "sonner"

import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Card, CardContent } from "@/components/ui/card"
import { KpiMetricCard } from "@/components/ui/kpi-metric-card"
import { PageHeader } from "@/components/ui/page-header"
import { SearchInput } from "@/components/ui/search-input"
import { ErrorAlert } from "@/components/ui/state-feedback"
import { apiFetch } from "@/lib/api"
import { useChannels } from "@/lib/queries"
import { cn } from "@/lib/utils"

type UpstreamModelRow = {
  ID: number
  ChannelID: number
  ChannelName: string
  GroupName: string
  ModelName: string
  Platform: string
  Vendor: string
  Description: string
  BillingMode: string
  BillingExpr: string
  Endpoints: string
  InputPrice: number
  OutputPrice: number
  CacheReadPrice: number
  CacheWritePrice: number
  PerRequestPrice: number
  ModelRatio: number
  CompletionRatio: number
  ModelPrice: number
  QuotaType: number
  PricingJSON: string
  OfficialJSON: string
  RawJSON: string
  FetchedAt: string
}

type GroupSummary = {
  channel_id: number
  channel_name: string
  group_name: string
  models: number
}

type VendorSummary = { vendor: string; models: number }

const PAGE_SIZE = 50

function groupRatioOf(row: UpstreamModelRow): number {
  if (!row.PricingJSON) return 0
  try {
    const parsed = JSON.parse(row.PricingJSON) as { group_ratio?: number }
    return Number(parsed?.group_ratio ?? 0)
  } catch {
    return 0
  }
}

function billingLabel(row: UpstreamModelRow) {
  const mode = (row.BillingMode || "").toLowerCase()
  if (mode === "token") return "按量"
  if (mode === "per_second") return "按秒"
  if (mode === "per_request") return "按次"
  if (mode === "tiered_expr") return "表达式"
  if (mode) return mode
  return row.QuotaType === 1 ? "按次" : "按量"
}

function formatPrice(row: UpstreamModelRow) {
  if (row.ModelPrice > 0) return `${row.ModelPrice} / 次`
  if (row.PerRequestPrice > 0) return `${row.PerRequestPrice} / 请求`
  if (row.InputPrice > 0 || row.OutputPrice > 0) {
    const input = (row.InputPrice * 1_000_000).toFixed(4)
    const output = (row.OutputPrice * 1_000_000).toFixed(4)
    const official = (() => {
      if (!row.OfficialJSON) return ""
      try {
        const parsed = JSON.parse(row.OfficialJSON) as { input_price?: number; output_price?: number }
        if (!parsed?.input_price && !parsed?.output_price) return ""
        return `｜官方 ${((parsed.input_price ?? 0) * 1_000_000).toFixed(4)} / ${((parsed.output_price ?? 0) * 1_000_000).toFixed(4)}`
      } catch {
        return ""
      }
    })()
    return `${input} / ${output} 每百万${official}`
  }
  if (row.ModelRatio > 0) {
    const groupRatio = groupRatioOf(row)
    const effective = groupRatio > 0 ? ` × 分组 ${groupRatio} = ${(row.ModelRatio * groupRatio).toFixed(4)}` : ""
    const expr = row.BillingExpr ? `｜${row.BillingExpr}` : ""
    return `倍率 ${row.ModelRatio}${effective}${expr}`
  }
  if (row.BillingExpr) return row.BillingExpr
  return "-"
}

export function ModelPlazaPage() {
  const channels = useChannels()
  const [channelID, setChannelID] = useState<string>("")
  const [group, setGroup] = useState<string>("")
  const [keyword, setKeyword] = useState("")
  const [rows, setRows] = useState<UpstreamModelRow[]>([])
  const [total, setTotal] = useState(0)
  const [page, setPage] = useState(0)
  const [groups, setGroups] = useState<GroupSummary[]>([])
  const [vendors, setVendors] = useState<VendorSummary[]>([])
  const [loading, setLoading] = useState(false)
  const [syncing, setSyncing] = useState(false)
  const [error, setError] = useState<string | null>(null)

  const loadGroups = useCallback(async () => {
    const query = channelID ? `?channel_id=${channelID}` : ""
    try {
      const res = await apiFetch<{ groups: GroupSummary[]; vendors: VendorSummary[] }>(
        `/ohlao/upstream-models/groups${query}`,
      )
      setGroups(res.groups ?? [])
      setVendors(res.vendors ?? [])
    } catch {
      setGroups([])
      setVendors([])
    }
  }, [channelID])

  const loadRows = useCallback(async () => {
    setLoading(true)
    setError(null)
    try {
      const params = new URLSearchParams()
      if (channelID) params.set("channel_id", channelID)
      if (group) params.set("group", group)
      if (keyword.trim()) params.set("q", keyword.trim())
      params.set("limit", String(PAGE_SIZE))
      params.set("offset", String(page * PAGE_SIZE))
      const res = await apiFetch<{ items: UpstreamModelRow[]; total: number }>(
        `/ohlao/upstream-models?${params.toString()}`,
      )
      setRows(res.items ?? [])
      setTotal(res.total ?? 0)
    } catch (err) {
      setError(err instanceof Error ? err.message : "加载失败")
      setRows([])
      setTotal(0)
    } finally {
      setLoading(false)
    }
  }, [channelID, group, keyword, page])

  useEffect(() => {
    void loadGroups()
  }, [loadGroups])

  useEffect(() => {
    void loadRows()
  }, [loadRows])

  const sync = async () => {
    setSyncing(true)
    try {
      const query = channelID ? `?channel_ids=${channelID}` : ""
      const res = await apiFetch<{
        ok: number
        failed: number
        saved: number
        elapsed: string
        items: Array<{ channel_name: string; models: number; error?: string }>
      }>(`/ohlao/upstream-models/sync${query}`, { method: "POST" })
      const failedNames = (res.items ?? [])
        .filter((item) => item.error)
        .map((item) => `${item.channel_name}: ${item.error}`)
      if (res.failed > 0) {
        toast.warning(`同步完成 ${res.ok} 个，失败 ${res.failed} 个`, {
          description: failedNames.slice(0, 3).join(" / "),
        })
      } else {
        toast.success(`同步完成 ${res.ok} 个渠道，写入 ${res.saved} 条模型`, {
          description: `耗时 ${res.elapsed}`,
        })
      }
      await Promise.all([loadGroups(), loadRows()])
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "同步失败")
    } finally {
      setSyncing(false)
    }
  }

  const groupOptions = useMemo(() => {
    const seen = new Map<string, number>()
    for (const item of groups) {
      if (!item.group_name) continue
      seen.set(item.group_name, (seen.get(item.group_name) ?? 0) + item.models)
    }
    return [...seen.entries()].sort((a, b) => a[0].localeCompare(b[0]))
  }, [groups])

  const channelCount = useMemo(() => new Set(groups.map((item) => item.channel_id)).size, [groups])
  const modelCount = useMemo(() => groups.reduce((sum, item) => sum + Number(item.models), 0), [groups])
  const pages = Math.max(1, Math.ceil(total / PAGE_SIZE))

  return (
    <div className="space-y-4">
      <PageHeader
        title="模型广场"
        description="抓取各上游的模型广场明细：分组、模型、厂商、计费方式、价格与参数。"
        actions={
          <div className="flex items-center gap-2">
            <Button variant="outline" size="sm" onClick={() => void Promise.all([loadGroups(), loadRows()])}>
              <RefreshCw className={cn("h-4 w-4", loading && "animate-spin")} />
              刷新
            </Button>
            <Button size="sm" onClick={() => void sync()} disabled={syncing}>
              <Download className={cn("h-4 w-4", syncing && "animate-bounce")} />
              {syncing ? "抓取中…" : "抓取模型广场"}
            </Button>
          </div>
        }
      />

      <div className="grid gap-3 sm:grid-cols-2 lg:grid-cols-4">
        <KpiMetricCard label="渠道" value={channelCount} icon={<Boxes className="h-4 w-4" />} />
        <KpiMetricCard label="分组" value={groupOptions.length} icon={<Tags className="h-4 w-4" />} />
        <KpiMetricCard label="模型条目" value={modelCount} icon={<Boxes className="h-4 w-4" />} />
        <KpiMetricCard label="厂商" value={vendors.length} icon={<Tags className="h-4 w-4" />} />
      </div>

      {error ? <ErrorAlert message={error} /> : null}

      <Card>
        <CardContent className="space-y-3 pt-4">
          <div className="flex flex-wrap items-center gap-2">
            <select
              className="h-9 rounded-md border bg-background px-2 text-sm"
              value={channelID}
              onChange={(event) => {
                setChannelID(event.target.value)
                setGroup("")
                setPage(0)
              }}
            >
              <option value="">全部渠道</option>
              {(channels.data ?? []).map((channel) => (
                <option key={channel.id} value={String(channel.id)}>
                  {channel.name}
                </option>
              ))}
            </select>

            <select
              className="h-9 max-w-[260px] rounded-md border bg-background px-2 text-sm"
              value={group}
              onChange={(event) => {
                setGroup(event.target.value)
                setPage(0)
              }}
            >
              <option value="">全部分组</option>
              {groupOptions.map(([name, count]) => (
                <option key={name} value={name}>
                  {name}（{count}）
                </option>
              ))}
            </select>

            <div className="relative">
              <Search className="pointer-events-none absolute left-2 top-2.5 h-4 w-4 text-muted-foreground" />
              <SearchInput
                value={keyword}
                placeholder="搜模型 / 厂商 / 说明"
                onChange={(value) => {
                  setKeyword(value)
                  setPage(0)
                }}
              />
            </div>

            <div className="ml-auto text-sm text-muted-foreground">
              共 {total} 条 · 第 {page + 1} / {pages} 页
            </div>
          </div>

          <div className="overflow-x-auto rounded-md border">
            <table className="w-full text-sm">
              <thead className="bg-muted/50 text-xs uppercase text-muted-foreground">
                <tr>
                  <th className="px-3 py-2 text-left">渠道</th>
                  <th className="px-3 py-2 text-left">分组</th>
                  <th className="px-3 py-2 text-left">模型</th>
                  <th className="px-3 py-2 text-left">厂商</th>
                  <th className="px-3 py-2 text-left">计费</th>
                  <th className="px-3 py-2 text-left">价格</th>
                  <th className="px-3 py-2 text-left">说明</th>
                </tr>
              </thead>
              <tbody>
                {rows.map((row) => (
                  <tr key={row.ID} className="border-t align-top">
                    <td className="px-3 py-2 whitespace-nowrap">{row.ChannelName}</td>
                    <td className="px-3 py-2 whitespace-nowrap">
                      {row.GroupName ? <Badge variant="secondary">{row.GroupName}</Badge> : "—"}
                    </td>
                    <td className="px-3 py-2">
                      <div className="font-medium">{row.ModelName}</div>
                      {row.Endpoints ? (
                        <div className="text-xs text-muted-foreground">{row.Endpoints.split(",").join(" · ")}</div>
                      ) : null}
                    </td>
                    <td className="px-3 py-2 whitespace-nowrap">{row.Vendor || "—"}</td>
                    <td className="px-3 py-2 whitespace-nowrap">{billingLabel(row)}</td>
                    <td className="px-3 py-2 whitespace-nowrap">{formatPrice(row)}</td>
                    <td className="max-w-[380px] px-3 py-2 text-xs text-muted-foreground">
                      <span className="line-clamp-2" title={row.Description}>
                        {row.Description || "—"}
                      </span>
                    </td>
                  </tr>
                ))}
                {rows.length === 0 && !loading ? (
                  <tr>
                    <td colSpan={7} className="px-3 py-8 text-center text-sm text-muted-foreground">
                      暂无数据，点右上角「抓取模型广场」。
                    </td>
                  </tr>
                ) : null}
              </tbody>
            </table>
          </div>

          <div className="flex items-center justify-end gap-2">
            <Button variant="outline" size="sm" disabled={page === 0} onClick={() => setPage((prev) => Math.max(0, prev - 1))}>
              上一页
            </Button>
            <Button
              variant="outline"
              size="sm"
              disabled={page + 1 >= pages}
              onClick={() => setPage((prev) => prev + 1)}
            >
              下一页
            </Button>
          </div>
        </CardContent>
      </Card>
    </div>
  )
}

export default ModelPlazaPage
