import { useCallback, useEffect, useMemo, useState } from "react"
import {
  AlertTriangle,
  ArrowUpRight,
  CheckCircle2,
  Coins,
  Layers,
  RefreshCw,
  ShieldCheck,
  Sparkles,
} from "lucide-react"
import { toast } from "sonner"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card"
import { DataPagination } from "@/components/ui/data-pagination"
import { KpiMetricCard } from "@/components/ui/kpi-metric-card"
import { SearchInput } from "@/components/ui/search-input"
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select"
import { EmptyState, ErrorAlert, PageLoading } from "@/components/ui/state-feedback"
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table"
import { apiFetch } from "@/lib/api"
import type {
  OHLaoKeyHubItem,
  OHLaoKeyHubOverview,
  OHLaoKeyHubSyncResult,
  OHLaoModelSyncResult,
} from "@/lib/api-types"
import { money, relativeTime } from "@/lib/format"
import { cn } from "@/lib/utils"

type HubFilter = "all" | "invalid" | "arbitrage" | "inverted" | "unlinked" | "standby"
type HubSort = "priority" | "cost_asc" | "balance_desc"

const HEALTH_SORT_ORDER: Record<string, number> = {
  removed: 0,
  disabled: 1,
  inverted: 2,
  thin_margin: 3,
  arbitrage: 4,
  ok: 5,
}

const HEALTH_META: Record<string, { label: string; cls: string }> = {
  removed: { label: "上游已删", cls: "border-danger/40 bg-danger/10 text-danger" },
  disabled: { label: "已禁用/耗尽", cls: "border-danger/40 bg-danger/10 text-danger" },
  inverted: { label: "净毛利倒挂", cls: "border-danger/40 bg-danger/10 text-danger" },
  thin_margin: { label: "毛利偏薄", cls: "border-warning/40 bg-warning/10 text-warning" },
  arbitrage: { label: "低价未接入", cls: "border-success/40 bg-success/10 text-success" },
  ok: { label: "正常", cls: "border-border bg-muted/40 text-muted-foreground" },
}

export function KeyHubPanel({
  onOpenChannel,
}: {
  onOpenChannel: (channelID: number) => void
}) {
  const [data, setData] = useState<OHLaoKeyHubOverview | null>(null)
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState<string | null>(null)
  const [filter, setFilter] = useState<HubFilter>("all")
  const [sortBy, setSortBy] = useState<HubSort>("priority")
  const [search, setSearch] = useState("")
  const [page, setPage] = useState(1)
  const [pageSize, setPageSize] = useState(15)
  const [syncingHub, setSyncingHub] = useState(false)
  const [syncingModels, setSyncingModels] = useState(false)
  const [togglingStandbyKey, setTogglingStandbyKey] = useState<string | null>(null)

  const loadHub = useCallback(async () => {
    setLoading(true)
    setError(null)
    try {
      const res = await apiFetch<OHLaoKeyHubOverview>("/ohlao/key-hub/overview")
      setData(res)
    } catch (e) {
      setError((e as Error).message || "读取全网密钥池失败")
    } finally {
      setLoading(false)
    }
  }, [])

  useEffect(() => {
    void loadHub()
  }, [loadHub])

  async function handleSyncHub() {
    setSyncingHub(true)
    try {
      const res = await apiFetch<OHLaoKeyHubSyncResult>("/ohlao/key-hub/sync", { method: "POST" })
      toast.success(
        `已扫描 ${res.channels_scanned} 个渠道，更新 ${res.keys_upserted} 条密钥（失效 ${res.invalid_detected} / 机会 ${res.arbitrage_found}）`,
      )
      if (res.warnings?.length) {
        toast.warning(res.warnings[0])
      }
      await loadHub()
    } catch (e) {
      toast.error((e as Error).message || "全网密钥同步失败")
    } finally {
      setSyncingHub(false)
    }
  }

  async function handleSyncAllModels() {
    setSyncingModels(true)
    try {
      const res = await apiFetch<OHLaoModelSyncResult>("/ohlao/key-hub/sync-models", {
        method: "POST",
        body: JSON.stringify({ dry_run: false }),
      })
      toast.success(`模型同步完成：检查 ${res.checked} 个号，更新 ${res.updated} 个，跳过免费/别名 ${res.skipped} 个`)
    } catch (e) {
      toast.error((e as Error).message || "同步上游模型列表失败")
    } finally {
      setSyncingModels(false)
    }
  }

  async function handleToggleStandby(item: OHLaoKeyHubItem) {
    const key = `${item.channel_id}:${item.upstream_key_id}`
    setTogglingStandbyKey(key)
    try {
      const next = !item.standby_approved
      await apiFetch(`/ohlao/key-hub/keys/${item.channel_id}/${item.upstream_key_id}/standby`, {
        method: "POST",
        body: JSON.stringify({ standby_approved: next }),
      })
      toast.success(next ? `已将 ${item.key_name} 核准加入自动补位预备池` : `已将 ${item.key_name} 移出预备池`)
      setData((prev) =>
        prev
          ? {
              ...prev,
              summary: {
                ...prev.summary,
                standby_approved: Math.max(0, prev.summary.standby_approved + (next ? 1 : -1)),
              },
              items: prev.items.map((it) =>
                it.channel_id === item.channel_id && it.upstream_key_id === item.upstream_key_id
                  ? { ...it, standby_approved: next }
                  : it,
              ),
            }
          : prev,
      )
    } catch (e) {
      toast.error((e as Error).message || "更新预备池标记失败")
    } finally {
      setTogglingStandbyKey(null)
    }
  }

  const filteredItems = useMemo(() => {
    const items = data?.items ?? []
    const kw = search.trim().toLowerCase()
    const filtered = items.filter((item) => {
      switch (filter) {
        case "invalid":
          if (item.health_flag !== "removed" && item.health_flag !== "disabled") return false
          break
        case "arbitrage":
          if (item.health_flag !== "arbitrage") return false
          break
        case "inverted":
          if (item.health_flag !== "inverted" && item.health_flag !== "thin_margin") return false
          break
        case "unlinked":
          if ((item.linked_account_ids?.length ?? 0) > 0) return false
          break
        case "standby":
          if (!item.standby_approved) return false
          break
      }
      if (!kw) return true
      const hay = `${item.channel_name} ${item.key_name} ${item.upstream_group} ${item.inferred_platform} ${item.key_masked} ${(item.capability_tags ?? []).join(" ")}`.toLowerCase()
      return hay.includes(kw)
    })

    return filtered.slice().sort((a, b) => {
      if (sortBy === "cost_asc") {
        const aCost = a.effective_ratio > 0 ? a.effective_ratio : Number.POSITIVE_INFINITY
        const bCost = b.effective_ratio > 0 ? b.effective_ratio : Number.POSITIVE_INFINITY
        return aCost - bCost || a.channel_name.localeCompare(b.channel_name)
      }
      if (sortBy === "balance_desc") {
        const aBal = a.channel_balance ?? Number.NEGATIVE_INFINITY
        const bBal = b.channel_balance ?? Number.NEGATIVE_INFINITY
        return bBal - aBal || a.channel_name.localeCompare(b.channel_name)
      }
      const aRank = HEALTH_SORT_ORDER[a.health_flag] ?? 9
      const bRank = HEALTH_SORT_ORDER[b.health_flag] ?? 9
      if (aRank !== bRank) return aRank - bRank
      const aCost = a.effective_ratio > 0 ? a.effective_ratio : Number.POSITIVE_INFINITY
      const bCost = b.effective_ratio > 0 ? b.effective_ratio : Number.POSITIVE_INFINITY
      return aCost - bCost
    })
  }, [data, filter, search, sortBy])

  useEffect(() => {
    setPage(1)
  }, [filter, search, sortBy, pageSize])

  const totalPages = Math.max(1, Math.ceil(filteredItems.length / pageSize))
  const safePage = Math.min(page, totalPages)
  const visibleItems = filteredItems.slice((safePage - 1) * pageSize, safePage * pageSize)

  if (loading && !data) {
    return <PageLoading />
  }
  if (error && !data) {
    return <ErrorAlert title="读取全网密钥池失败" message={error} onRetry={() => void loadHub()} />
  }

  const s = data?.summary ?? {
    total_keys: 0,
    linked_keys: 0,
    unlinked_keys: 0,
    invalid_keys: 0,
    arbitrage_keys: 0,
    inverted_keys: 0,
    standby_approved: 0,
    channel_count: 0,
  }

  const pills: Array<{ id: HubFilter; label: string; count: number; tone?: string }> = [
    { id: "all", label: "全部", count: s.total_keys },
    { id: "invalid", label: "已删/失效", count: s.invalid_keys, tone: s.invalid_keys > 0 ? "text-danger" : undefined },
    { id: "inverted", label: "倒挂/薄利", count: s.inverted_keys, tone: s.inverted_keys > 0 ? "text-warning" : undefined },
    { id: "arbitrage", label: "低价未接入", count: s.arbitrage_keys, tone: s.arbitrage_keys > 0 ? "text-success" : undefined },
    { id: "standby", label: "预备池", count: s.standby_approved, tone: "text-brand" },
    { id: "unlinked", label: "全部未接入", count: s.unlinked_keys },
  ]

  return (
    <div className="space-y-4">
      <div className="grid grid-cols-2 gap-2.5 sm:grid-cols-3 lg:grid-cols-6">
        <KpiMetricCard label="全网纳管密钥" value={s.total_keys} hint={`${s.channel_count} 个监控渠道`} icon={<Layers className="size-3.5" />} />
        <KpiMetricCard label="已接入 Sub2API" value={s.linked_keys} hint={`未接入 ${s.unlinked_keys}`} icon={<CheckCircle2 className="size-3.5 text-success" />} />
        <KpiMetricCard
          label="已删 / 失效"
          value={s.invalid_keys}
          tone={s.invalid_keys > 0 ? "danger" : "default"}
          hint="上游移除或停用"
          icon={<AlertTriangle className="size-3.5 text-danger" />}
        />
        <KpiMetricCard
          label="倒挂 / 薄利"
          value={s.inverted_keys}
          tone={s.inverted_keys > 0 ? "warning" : "default"}
          hint="低于净毛利红线"
          icon={<Coins className="size-3.5 text-warning" />}
        />
        <KpiMetricCard
          label="低价机会池"
          value={s.arbitrage_keys}
          tone={s.arbitrage_keys > 0 ? "success" : "default"}
          hint="可替代贵号/补单点"
          icon={<Sparkles className="size-3.5 text-success" />}
        />
        <KpiMetricCard
          label="预备池已核准"
          value={s.standby_approved}
          tone="brand"
          hint="T1 缺号自动补位"
          icon={<ShieldCheck className="size-3.5 text-brand" />}
        />
      </div>

      <Card className="ops-surface rounded-[var(--ui-panel-radius)] border shadow-none">
        <CardHeader className="flex flex-col gap-3 px-4 py-3 sm:flex-row sm:items-center sm:justify-between">
          <div className="space-y-0.5">
            <CardTitle className="text-sm font-semibold">全网上游密钥统一资产池</CardTitle>
            <p className="text-xs text-muted-foreground">
              {data?.synced_at ? `上次全网快照：${relativeTime(data.synced_at)}` : "尚未执行首次全网快照，点击右侧按钮拉取全部监控渠道密钥并自动识别增/删/改价"}
            </p>
          </div>
          <div className="flex flex-wrap items-center gap-2">
            <Button
              type="button"
              variant="outline"
              size="sm"
              className="h-8 gap-1.5 rounded-[var(--ui-radius)]"
              disabled={syncingModels}
              onClick={() => void handleSyncAllModels()}
            >
              <RefreshCw className={cn("size-3.5", syncingModels && "animate-spin")} />
              同步全站 /v1/models
            </Button>
            <Button
              type="button"
              size="sm"
              className="h-8 gap-1.5 rounded-[var(--ui-radius)]"
              disabled={syncingHub}
              onClick={() => void handleSyncHub()}
            >
              <RefreshCw className={cn("size-3.5", syncingHub && "animate-spin")} />
              同步全网密钥与 Diff
            </Button>
          </div>
        </CardHeader>

        <CardContent className="space-y-3 px-4 pb-4 pt-0">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <div className="flex flex-wrap items-center gap-1.5">
              {pills.map((pill) => {
                const active = filter === pill.id
                return (
                  <button
                    key={pill.id}
                    type="button"
                    onClick={() => setFilter(pill.id)}
                    className={cn(
                      "inline-flex cursor-pointer items-center gap-1.5 rounded-[var(--ui-radius)] border px-2.5 py-1 text-xs transition-colors",
                      active
                        ? "border-brand/50 bg-brand/10 font-medium text-foreground"
                        : "border-border/70 bg-background/60 text-muted-foreground hover:bg-muted/50 hover:text-foreground",
                    )}
                  >
                    <span>{pill.label}</span>
                    <span className={cn("tabular-nums font-semibold", pill.tone)}>{pill.count}</span>
                  </button>
                )
              })}
            </div>
            <div className="flex flex-wrap items-center gap-2">
              <Select value={sortBy} onValueChange={(v) => setSortBy(v as HubSort)}>
                <SelectTrigger size="sm" className="h-8 min-w-32 rounded-[var(--ui-radius)] bg-background text-xs" aria-label="排序方式">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent align="end">
                  <SelectItem value="priority">风险优先</SelectItem>
                  <SelectItem value="cost_asc">折后成本由低到高</SelectItem>
                  <SelectItem value="balance_desc">渠道余额由高到低</SelectItem>
                </SelectContent>
              </Select>
              <SearchInput
                value={search}
                onChange={setSearch}
                placeholder="搜渠道、密钥名、上游分组或标签…"
                className="w-full sm:w-64"
              />
            </div>
          </div>

          {filteredItems.length === 0 ? (
            <EmptyState
              compact
              title={s.total_keys === 0 ? "尚未采集全网密钥快照" : "当前筛选条件下无匹配密钥"}
              description={
                s.total_keys === 0
                  ? "点击上方「同步全网密钥与 Diff」，OPS 会并发拉取所有监控渠道密钥并自动识别失效、倒挂和低价机会。"
                  : "尝试切换上方状态胶囊或清空搜索关键词。"
              }
              action={
                s.total_keys === 0 ? (
                  <Button type="button" size="sm" onClick={() => void handleSyncHub()} disabled={syncingHub}>
                    立即扫描全网密钥
                  </Button>
                ) : (filter !== "all" || search.trim() !== "") ? (
                  <Button
                    type="button"
                    variant="outline"
                    size="sm"
                    onClick={() => {
                      setFilter("all")
                      setSearch("")
                    }}
                  >
                    重置筛选条件
                  </Button>
                ) : undefined
              }
            />
          ) : (
            <div className="overflow-x-auto rounded-[var(--ui-radius)] border border-border/70">
              <Table className="w-full min-w-[980px] table-fixed" ariaLabel="全网上游密钥统一资产池列表">
                <colgroup>
                  <col className="w-[15%]" />
                  <col className="w-[26%]" />
                  <col className="w-[15%]" />
                  <col className="w-[11%]" />
                  <col className="w-[10%]" />
                  <col className="w-[10%]" />
                  <col className="w-[13%]" />
                </colgroup>
                <TableHeader className="bg-muted/35">
                  <TableRow>
                    <TableHead>上游渠道 / 余额</TableHead>
                    <TableHead>密钥 / 上游分组</TableHead>
                    <TableHead>平台 / 能力标签</TableHead>
                    <TableHead className="text-right">折后 / 标称成本</TableHead>
                    <TableHead>健康态</TableHead>
                    <TableHead>Sub2API 关联</TableHead>
                    <TableHead className="text-right">快捷管控</TableHead>
                  </TableRow>
                </TableHeader>
                <TableBody>
                  {visibleItems.map((item) => {
                    const meta = HEALTH_META[item.health_flag] ?? HEALTH_META.ok
                    const busyKey = `${item.channel_id}:${item.upstream_key_id}`
                    const groupTooltip = [item.upstream_group, item.upstream_description].filter(Boolean).join(" · ")
                    return (
                      <TableRow key={busyKey}>
                        <TableCell className="align-middle">
                          <div className="truncate text-sm font-medium text-foreground" title={item.channel_name}>
                            {item.channel_name}
                          </div>
                          <div className="mt-0.5 truncate text-xs text-muted-foreground tabular-nums">
                            {item.channel_balance != null ? `余额 ${money(item.channel_balance)}` : "余额未知"}
                          </div>
                        </TableCell>
                        <TableCell className="align-middle">
                          <div className="flex min-w-0 items-baseline gap-2">
                            <span className="truncate text-sm font-medium text-foreground" title={item.key_name || `#${item.upstream_key_id}`}>
                              {item.key_name || `#${item.upstream_key_id}`}
                            </span>
                            <span className="shrink-0 font-mono text-xs text-muted-foreground">{item.key_masked}</span>
                          </div>
                          <div className="mt-0.5 truncate text-xs text-muted-foreground" title={groupTooltip || undefined}>
                            {item.upstream_group || "—"}
                          </div>
                        </TableCell>
                        <TableCell className="whitespace-normal align-middle">
                          <div className="flex flex-wrap items-center gap-1.5">
                            {item.inferred_platform ? (
                              <Badge variant="outline" className="rounded-[var(--ui-radius)] px-2 py-0.5 text-xs font-normal">
                                {item.inferred_platform}
                              </Badge>
                            ) : null}
                            {(item.capability_tags ?? []).slice(0, 3).map((tag) => (
                              <Badge key={tag} variant="secondary" className="rounded-[var(--ui-radius)] px-2 py-0.5 text-xs font-normal">
                                {tag}
                              </Badge>
                            ))}
                          </div>
                        </TableCell>
                        <TableCell className="text-right align-middle tabular-nums">
                          <div className="font-mono text-sm font-semibold text-foreground">
                            {item.effective_ratio > 0 ? `${item.effective_ratio.toFixed(4)}×` : "—"}
                          </div>
                          <div className="mt-0.5 font-mono text-xs text-muted-foreground">
                            标称 {item.upstream_ratio > 0 ? `${item.upstream_ratio.toFixed(4)}×` : "—"}
                          </div>
                        </TableCell>
                        <TableCell className="align-middle">
                          <span className={cn("inline-flex rounded-[var(--ui-radius)] border px-2.5 py-0.5 text-xs font-medium", meta.cls)}>
                            {meta.label}
                          </span>
                        </TableCell>
                        <TableCell className="align-middle text-sm tabular-nums">
                          {(item.linked_account_ids?.length ?? 0) > 0 ? (
                            <span className="font-medium text-foreground">
                              {item.linked_account_ids.length} 账号 · {item.linked_group_ids?.length ?? 0} 分组
                            </span>
                          ) : (
                            <span className="text-muted-foreground">未接入</span>
                          )}
                        </TableCell>
                        <TableCell className="text-right align-middle">
                          <div className="flex items-center justify-end gap-1.5">
                            <Button
                              type="button"
                              size="sm"
                              variant={item.standby_approved ? "default" : "outline"}
                              className="h-8 rounded-[var(--ui-radius)] px-2.5 text-xs"
                              disabled={togglingStandbyKey === busyKey}
                              onClick={() => void handleToggleStandby(item)}
                            >
                              {item.standby_approved ? "已入预备池" : "设为预备"}
                            </Button>
                            <Button
                              type="button"
                              size="sm"
                              variant="ghost"
                              className="h-8 gap-1 rounded-[var(--ui-radius)] px-2 text-xs"
                              onClick={() => onOpenChannel(item.channel_id)}
                            >
                              管理
                              <ArrowUpRight className="size-3.5" />
                            </Button>
                          </div>
                        </TableCell>
                      </TableRow>
                    )
                  })}
                </TableBody>
              </Table>
              <DataPagination
                page={safePage}
                pageSize={pageSize}
                total={filteredItems.length}
                pageSizeOptions={[15, 30, 50]}
                onPageChange={setPage}
                onPageSizeChange={(next) => {
                  setPageSize(next)
                  setPage(1)
                }}
                itemLabel="把密钥"
              />
            </div>
          )}
        </CardContent>
      </Card>
    </div>
  )
}
