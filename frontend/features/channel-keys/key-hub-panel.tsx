import { useCallback, useEffect, useMemo, useRef, useState } from "react"
import {
  AlertTriangle,
  ArrowUpRight,
  CheckCircle2,
  Coins,
  Layers,
  Pencil,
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
} from "@/lib/api-types"
import { money, relativeTime } from "@/lib/format"
import { usePageCommands, type PageContextCommand } from "@/lib/page-context-actions"
import { useManualRefreshTick } from "@/lib/refresh-context"
import { cn } from "@/lib/utils"
import { ModelSyncDialog } from "./model-sync-dialog"

export type KeyHubFilter = "all" | "linked" | "invalid" | "arbitrage" | "inverted" | "unlinked" | "standby"
type HubFilter = KeyHubFilter
type HubSort = "priority" | "cost_asc" | "balance_desc"

const HEALTH_SORT_ORDER: Record<string, number> = {
  removed: 0,
  disabled: 1,
  inverted: 2,
  thin_margin: 3,
  arbitrage: 4,
  ok: 5,
}

const HEALTH_META: Record<string, { label: string; cls: string; hint: string }> = {
  removed: {
    label: "上游已删",
    cls: "border-danger/40 bg-danger/10 text-danger",
    hint: "上游站点已移除该密钥，建议尽快停用或替换对应本站关联，避免报错",
  },
  disabled: {
    label: "已禁用/耗尽",
    cls: "border-danger/40 bg-danger/10 text-danger",
    hint: "上游已停用或额度耗尽，请及时检查本站关联或补充渠道余额",
  },
  inverted: {
    label: "净毛利倒挂",
    cls: "border-danger/40 bg-danger/10 text-danger",
    hint: "折后成本高于我方净售价，继续放量会亏损，建议移出分组或降权止损",
  },
  thin_margin: {
    label: "毛利偏薄",
    cls: "border-warning/40 bg-warning/10 text-warning",
    hint: "净毛利低于智能调控安全红线，建议降低优先级或引入更便宜的上游替代",
  },
  arbitrage: {
    label: "低价未接入",
    cls: "border-success/40 bg-success/10 text-success",
    hint: "折后成本明显低于同类在用渠道且尚未接入 Sub2API，可设为预备池或一键接入提毛利",
  },
  ok: {
    label: "正常",
    cls: "border-border bg-muted/40 text-muted-foreground",
    hint: "密钥有效且成本健康",
  },
}

const FILTER_CONTEXT_HINT: Record<HubFilter, string> = {
  all: "按风险优先排列：失效/倒挂置顶，低价机会随后",
  invalid: "仅显示上游已删除或额度耗尽的失效密钥，便于一键止损清理",
  inverted: "仅显示净毛利倒挂或低于毛利红线的密钥，建议优先降权或移出",
  arbitrage: "仅显示尚未接入 Sub2API 的低价机会密钥，可核准入预备池自动补位",
  standby: "仅显示已核准加入 T1 自动补位预备池的合规密钥",
  linked: "仅显示已绑定到我方 Sub2API 账号池的在用密钥",
  unlinked: "仅显示上游存在但尚未绑定到我方 Sub2API 的密钥",
}

export function KeyHubPanel({
  initialFilter,
  initialSearch,
  sub2Enabled = false,
  newAPI = false,
  onSupply,
  onOpenChannel,
}: {
  initialFilter?: KeyHubFilter
  sub2Enabled?: boolean
  newAPI?: boolean
  onSupply?: () => void
  initialSearch?: string
  onOpenChannel: (channelID: number, keyQuery?: string) => void
}) {
  const [data, setData] = useState<OHLaoKeyHubOverview | null>(null)
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState<string | null>(null)
  const validFilter = newAPI && (initialFilter === "inverted" || initialFilter === "arbitrage") ? "all" : initialFilter
  const [filter, setFilter] = useState<HubFilter>(validFilter ?? "all")
  const [sortBy, setSortBy] = useState<HubSort>("priority")
  const [search, setSearch] = useState(initialSearch ?? "")
  const [page, setPage] = useState(1)
  const [pageSize, setPageSize] = useState(15)
  const [syncingHub, setSyncingHub] = useState(false)
  const [modelDialog, setModelDialog] = useState<OHLaoKeyHubItem | "batch" | null>(null)
  const [togglingStandbyKey, setTogglingStandbyKey] = useState<string | null>(null)

  useEffect(() => {
    if (validFilter) {
      setFilter(validFilter)
    }
  }, [validFilter])

  useEffect(() => {
    if (initialSearch != null) {
      setSearch(initialSearch)
    }
  }, [initialSearch])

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

  const manualRefreshTick = useManualRefreshTick()
  const lastManualTickRef = useRef(manualRefreshTick)

  useEffect(() => {
    void loadHub()
  }, [loadHub])

  useEffect(() => {
    if (manualRefreshTick === lastManualTickRef.current) return
    lastManualTickRef.current = manualRefreshTick
    void loadHub()
  }, [manualRefreshTick, loadHub])

  const handleSyncHub = useCallback(async () => {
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
  }, [loadHub])

  const applyStandbyOptimistic = useCallback((channelID: number, upstreamKeyID: number, next: boolean) => {
    setData((prev) => {
      if (!prev) return prev
      const existing = prev.items.find(
        (it) => it.channel_id === channelID && it.upstream_key_id === upstreamKeyID,
      )
      if (!existing || existing.standby_approved === next) return prev
      return {
        ...prev,
        summary: {
          ...prev.summary,
          standby_approved: Math.max(0, prev.summary.standby_approved + (next ? 1 : -1)),
        },
        items: prev.items.map((it) =>
          it.channel_id === channelID && it.upstream_key_id === upstreamKeyID
            ? { ...it, standby_approved: next }
            : it,
        ),
      }
    })
  }, [])

  const handleToggleStandby = useCallback(
    async (item: OHLaoKeyHubItem, forcedNext?: boolean, allowUndo = true) => {
      if (!sub2Enabled) return
      const key = `${item.channel_id}:${item.upstream_key_id}`
      const prevApproved = item.standby_approved
      const next = forcedNext ?? !prevApproved
      setTogglingStandbyKey(key)
      // 乐观更新：0ms 即时响应按钮状态与顶部预备池计数
      applyStandbyOptimistic(item.channel_id, item.upstream_key_id, next)
      try {
        await apiFetch(`/ohlao/key-hub/keys/${item.channel_id}/${item.upstream_key_id}/standby`, {
          method: "POST",
          body: JSON.stringify({ standby_approved: next }),
        })
        const message = next
          ? `已将 ${item.key_name || `#${item.upstream_key_id}`} 核准加入自动补位预备池`
          : `已将 ${item.key_name || `#${item.upstream_key_id}`} 移出预备池`
        if (allowUndo) {
          toast.success(message, {
            duration: 5000,
            action: {
              label: "撤销",
              onClick: () => {
                void handleToggleStandby({ ...item, standby_approved: next }, prevApproved, false)
              },
            },
          })
        } else {
          toast.success(`已撤销，${message}`)
        }
      } catch (e) {
        // 失败精准回滚至原状态
        applyStandbyOptimistic(item.channel_id, item.upstream_key_id, prevApproved)
        toast.error((e as Error).message || "更新预备池标记失败，已自动还原")
      } finally {
        setTogglingStandbyKey(null)
      }
    },
    [applyStandbyOptimistic, sub2Enabled],
  )

  const pageCommands = useMemo<PageContextCommand[]>(
    () => [
      {
        id: "key-hub-sync",
        title: "同步全网密钥与 Diff",
        subtitle: "立即拉取全部监控渠道密钥并识别增/删/改价",
        keywords: "sync diff 同步 全网 密钥 刷新 扫描",
        icon: RefreshCw,
        action: () => void handleSyncHub(),
      },
      {
        id: "key-hub-sync-models",
        title: "同步上游模型",
        subtitle: "批量新增、删除或调整 Sub2API 模型映射",
        keywords: "models sync 模型 同步 /v1/models",
        icon: Layers,
        action: () => setModelDialog("batch"),
      },
      {
        id: "key-hub-filter-arbitrage",
        title: "仅查看低价未接入机会池",
        subtitle: "筛选可替代贵号、消除单点风险的低价上游 Key",
        keywords: "arbitrage 低价 便宜 机会 替补",
        icon: Sparkles,
        action: () => setFilter("arbitrage"),
      },
      {
        id: "key-hub-filter-invalid",
        title: "仅查看已删 / 失效密钥",
        subtitle: "快速定位上游已移除或额度耗尽的死号",
        keywords: "invalid removed 失效 删除 死号 清理",
        icon: AlertTriangle,
        action: () => setFilter("invalid"),
      },
      {
        id: "key-hub-filter-standby",
        title: "仅查看已核准预备池",
        subtitle: "审阅允许 T1 缺号自动补位的预备 Key",
        keywords: "standby 预备 补位 核准",
        icon: ShieldCheck,
        action: () => setFilter("standby"),
      },
    ],
    [handleSyncHub],
  )
  usePageCommands("key-hub", newAPI ? pageCommands.filter(cmd => ["key-hub-sync", "key-hub-filter-invalid"].includes(cmd.id)) : pageCommands.filter(cmd => sub2Enabled || cmd.id !== "key-hub-sync-models"))

  const filteredItems = useMemo(() => {
    const items = data?.items ?? []
    const kw = search.trim().toLowerCase()
    const filtered = items.filter((item) => {
      switch (filter) {
        case "linked":
          if (((newAPI ? item.linked_channel_ids : item.linked_account_ids)?.length ?? 0) === 0) return false
          break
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
          if (((newAPI ? item.linked_channel_ids : item.linked_account_ids)?.length ?? 0) > 0) return false
          break
        case "standby":
          if (!item.standby_approved) return false
          break
      }
      if (!kw) return true
      const hay = `${item.channel_name} ${item.key_name} ${item.upstream_group} ${item.inferred_platform} ${item.key_masked} ${(item.capability_tags ?? []).join(" ")}`.toLowerCase()
      const terms = kw.split(/\s+/).filter(Boolean)
      return terms.every((term) => hay.includes(term))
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

  const rawSummary = data?.summary
  const s = {
    total_keys: rawSummary?.total_keys ?? 0,
    linked_keys: rawSummary?.linked_keys ?? 0,
    unlinked_keys: rawSummary?.unlinked_keys ?? 0,
    invalid_keys: rawSummary?.invalid_keys ?? 0,
    arbitrage_keys: rawSummary?.arbitrage_keys ?? 0,
    inverted_keys: rawSummary?.inverted_keys ?? 0,
    standby_approved: rawSummary?.standby_approved ?? 0,
    channel_count: rawSummary?.channel_count ?? 0,
    upstream_group_count: rawSummary?.upstream_group_count ?? 0,
    covered_group_count: rawSummary?.covered_group_count ?? 0,
    missing_key_groups: rawSummary?.missing_key_groups ?? 0,
    orphan_group_keys: rawSummary?.orphan_group_keys ?? 0,
    ungrouped_key_count: rawSummary?.ungrouped_key_count ?? 0,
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
      <div className={cn("grid grid-cols-2 gap-2.5", newAPI ? "lg:grid-cols-4" : "sm:grid-cols-3 lg:grid-cols-6")}>
        <KpiMetricCard
          label={newAPI ? "本站纳管密钥" : "全网纳管密钥"}
          value={s.total_keys}
          hint={`${s.channel_count} 个监控渠道 · 上游缺 Key ${s.missing_key_groups ?? 0} 组`}
          icon={<Layers className="size-3.5" />}
          title="点击查看全部纳管密钥"
          active={filter === "all"}
          onClick={() => setFilter("all")}
        />
        <KpiMetricCard
          label={newAPI ? "已接入 NewAPI" : "已接入 Sub2API"}
          value={s.linked_keys}
          hint={`未接入 ${s.unlinked_keys}`}
          icon={<CheckCircle2 className="size-3.5 text-success" />}
          title="点击筛选已接入本站的密钥"
          active={filter === "linked"}
          onClick={() => setFilter((prev) => (prev === "linked" ? "all" : "linked"))}
        />
        <KpiMetricCard
          label="已删 / 失效"
          value={s.invalid_keys}
          tone={s.invalid_keys > 0 ? "danger" : "default"}
          hint="上游移除或停用"
          icon={<AlertTriangle className="size-3.5 text-danger" />}
          title="点击筛选上游已删除或停用的失效密钥"
          active={filter === "invalid"}
          onClick={() => setFilter((prev) => (prev === "invalid" ? "all" : "invalid"))}
        />
        {!newAPI && <>
        <KpiMetricCard
          label="倒挂 / 薄利"
          value={s.inverted_keys}
          tone={s.inverted_keys > 0 ? "warning" : "default"}
          hint="低于净毛利红线"
          icon={<Coins className="size-3.5 text-warning" />}
          title="点击筛选净毛利倒挂或薄利密钥"
          active={filter === "inverted"}
          onClick={() => setFilter((prev) => (prev === "inverted" ? "all" : "inverted"))}
        />
        <KpiMetricCard
          label="低价机会池"
          value={s.arbitrage_keys}
          tone={s.arbitrage_keys > 0 ? "success" : "default"}
          hint="可替代贵号/补单点"
          icon={<Sparkles className="size-3.5 text-success" />}
          title="点击筛选低价未接入机会密钥"
          active={filter === "arbitrage"}
          onClick={() => setFilter((prev) => (prev === "arbitrage" ? "all" : "arbitrage"))}
        />
        </>}
        <KpiMetricCard
          label={newAPI ? "已接入备用" : "预备池已核准"}
          value={s.standby_approved}
          tone="brand"
          hint={newAPI ? "等待销售组审批放量" : "T1 缺号自动补位"}
          icon={<ShieldCheck className="size-3.5 text-brand" />}
          title="点击筛选已核准预备池密钥"
          active={filter === "standby"}
          onClick={() => setFilter((prev) => (prev === "standby" ? "all" : "standby"))}
        />
      </div>

      <Card className="ops-surface rounded-[var(--ui-panel-radius)] border shadow-none">
        <CardHeader className="flex flex-col gap-3 px-4 py-3 sm:flex-row sm:items-center sm:justify-between">
          <div className="space-y-0.5">
            <CardTitle className="text-sm font-semibold">{newAPI ? "NewAPI 上游密钥" : "全网上游密钥统一资产池"}</CardTitle>
            <p className="text-xs text-muted-foreground">
              {data?.synced_at
                ? `上次本站快照：${relativeTime(data.synced_at)} · ${newAPI ? "按本站渠道及销售组核对" : FILTER_CONTEXT_HINT[filter]}`
                : "尚未采集本站快照，点击同步按钮拉取本站监控渠道的密钥"}
            </p>
          </div>
          <div className="flex flex-wrap items-center gap-2">
            {newAPI ? <Button size="sm" variant="outline" onClick={onSupply}>销售组与备用审批</Button> : <Button
              type="button"
              variant="outline"
              size="sm"
              className="h-8 gap-1.5 rounded-[var(--ui-radius)]"
              disabled={!sub2Enabled}
              onClick={() => setModelDialog("batch")}
            >
              <Layers className="size-3.5" />
              同步上游模型
            </Button>}
            <Button
              type="button"
              size="sm"
              className="h-8 gap-1.5 rounded-[var(--ui-radius)]"
              disabled={syncingHub}
              onClick={() => void handleSyncHub()}
            >
              <RefreshCw className={cn("size-3.5", syncingHub && "animate-spin")} />
              {newAPI ? "同步本站密钥" : "同步全网密钥与 Diff"}
            </Button>
          </div>
        </CardHeader>

        <CardContent className="space-y-3 px-4 pb-4 pt-0">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <div className="flex flex-wrap items-center gap-1.5">
              {pills.filter(pill => !newAPI || (pill.id !== "inverted" && pill.id !== "arbitrage")).map((pill) => {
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
                placeholder="搜渠道、密钥、分组或标签"
                className="w-full sm:w-72"
              />
            </div>
          </div>

          {filteredItems.length === 0 ? (
            <EmptyState
              compact
              title={s.total_keys === 0 ? "本站暂无密钥快照" : "当前筛选条件下无匹配密钥"}
              description={
                s.total_keys === 0
                  ? newAPI ? "先在渠道管理添加本站上游，再同步密钥。已接入的渠道和销售组会显示在这里。" : "点击上方「同步全网密钥与 Diff」，OPS 会并发拉取所有监控渠道密钥并自动识别失效、倒挂和低价机会。"
                  : "尝试切换上方状态胶囊或清空搜索关键词。"
              }
              action={
                s.total_keys === 0 ? (
                  <Button type="button" size="sm" onClick={() => void handleSyncHub()} disabled={syncingHub}>
                    立即扫描本站密钥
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
            <div className="rounded-[var(--ui-radius)] border border-border/70">
              <Table className="w-full min-w-[900px] table-fixed" ariaLabel="全网上游密钥统一资产池列表">
                <colgroup>
                  <col className="w-[14%]" />
                  <col className="w-[22%]" />
                  <col className="w-[15%]" />
                  <col className="w-[12%]" />
                  <col className="w-[10%]" />
                  <col className="w-[11%]" />
                  <col className="w-[16%]" />
                </colgroup>
                <TableHeader className="bg-muted/35">
                  <TableRow>
                    <TableHead>上游渠道 / 余额</TableHead>
                    <TableHead>密钥 / 上游分组</TableHead>
                    <TableHead>平台 / 能力标签</TableHead>
                    <TableHead className="text-right">折后 / 标称成本</TableHead>
                    <TableHead>健康态</TableHead>
                    <TableHead>{newAPI ? "NewAPI 渠道 / 销售组" : "Sub2API 关联"}</TableHead>
                    <TableHead className="text-right">快捷管控</TableHead>
                  </TableRow>
                </TableHeader>
                <TableBody>
                  {visibleItems.map((item) => {
                    const meta = HEALTH_META[item.health_flag] ?? HEALTH_META.ok
                    const busyKey = `${item.channel_id}:${item.upstream_key_id}`
                    const keyName = item.key_name || `#${item.upstream_key_id}`
                    const groupTooltip = [item.upstream_group, item.upstream_description].filter(Boolean).join(" · ")
                    const keyLabel = <>
                      <span className="flex min-w-0 items-center gap-1.5 text-sm font-medium">
                        <span className="truncate" title={keyName}>{keyName}</span>
                        {sub2Enabled && !newAPI && !!item.linked_account_ids?.length && <Pencil className="size-3 shrink-0" />}
                      </span>
                      <span className="mt-0.5 flex gap-2 text-xs text-muted-foreground">
                        <span className="shrink-0 font-mono">{item.key_masked}</span>
                        <span className="truncate" title={groupTooltip || undefined}>{item.upstream_group || "—"}</span>
                      </span>
                    </>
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
                          {sub2Enabled && !newAPI && item.linked_account_ids?.length ? (
                            <button type="button" aria-label={`编辑 ${keyName} 的模型`} aria-haspopup="dialog"
                              className="block w-full min-w-0 cursor-pointer rounded text-left text-brand hover:underline focus-visible:ring-2 focus-visible:ring-ring"
                              onClick={() => setModelDialog(item)}>{keyLabel}</button>
                          ) : keyLabel}
                        </TableCell>
                        <TableCell className="whitespace-normal align-middle">
                          <div className="flex flex-wrap items-center gap-1">
                            {item.inferred_platform ? (
                              <Badge variant="outline" className="max-w-full truncate rounded-[var(--ui-radius)] px-1.5 py-0 text-[0.7rem] font-normal">
                                {item.inferred_platform}
                              </Badge>
                            ) : null}
                            {(item.capability_tags ?? []).slice(0, 2).map((tag) => (
                              <Badge key={tag} variant="secondary" className="max-w-full truncate rounded-[var(--ui-radius)] px-1.5 py-0 text-[0.7rem] font-normal">
                                {tag}
                              </Badge>
                            ))}
                            {(item.capability_tags?.length ?? 0) > 2 ? (
                              <Badge
                                variant="outline"
                                className="rounded-[var(--ui-radius)] px-1.5 py-0 text-[0.68rem] font-normal text-muted-foreground"
                                title={`全部能力标签：${(item.capability_tags ?? []).join("、")}`}
                              >
                                +{(item.capability_tags?.length ?? 0) - 2}
                              </Badge>
                            ) : null}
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
                          <span
                            tabIndex={0}
                            title={meta.hint}
                            aria-label={`${meta.label}：${meta.hint}`}
                            className={cn(
                              "inline-flex cursor-help rounded-[var(--ui-radius)] border px-2.5 py-0.5 text-xs font-medium outline-none focus-visible:ring-2 focus-visible:ring-ring/60",
                              meta.cls,
                            )}
                          >
                            {meta.label}
                          </span>
                        </TableCell>
                        <TableCell className="align-middle text-sm tabular-nums">
                          {newAPI ? (
                            (item.linked_newapi_channels ?? []).length > 0 ? (
                              <div className="space-y-0.5">
                                <div className="truncate font-medium text-foreground">
                                  {(item.linked_newapi_channels ?? [])
                                    .map((lc) => (lc.name ? `#${lc.id} ${lc.name}` : `#${lc.id}`))
                                    .join("、")}
                                </div>
                                {(item.sales_groups?.length ?? 0) > 0 ? (
                                  <div className="flex flex-wrap gap-1">
                                    {(item.sales_groups ?? []).map((g) => (
                                      <span
                                        key={g}
                                        className="rounded bg-muted/65 px-1.5 py-0.5 text-[0.7rem] text-muted-foreground"
                                      >
                                        {g}
                                      </span>
                                    ))}
                                  </div>
                                ) : null}
                              </div>
                            ) : (
                              <span>
                                {item.linked_channel_ids?.map((id) => `#${id}`).join("、") || "未接入"}{" "}
                                {item.sales_groups?.join("、")}
                              </span>
                            )
                          ) : (item.linked_account_ids?.length ?? 0) > 0 ? (
                            <div
                              className="truncate font-medium text-foreground"
                              title={`${item.linked_account_ids.length} 账号 · ${item.linked_group_ids?.length ?? 0} 分组`}
                            >
                              {item.linked_account_ids.length} 账号 · {item.linked_group_ids?.length ?? 0} 分组
                            </div>
                          ) : (
                            <span className="text-muted-foreground">未接入</span>
                          )}
                        </TableCell>
                        <TableCell className="text-right align-middle">
                          <div className="flex items-center justify-end gap-1.5">
                            {newAPI ? <Button size="sm" variant="outline" onClick={onSupply}>{item.standby_ready ? "备用审批" : "接入销售组"}</Button> : <Button
                              type="button"
                              size="sm"
                              variant={item.standby_approved ? "default" : "outline"}
                              className="h-8 rounded-[var(--ui-radius)] px-2.5 text-xs"
                              disabled={!sub2Enabled || togglingStandbyKey === busyKey}
                              onClick={() => void handleToggleStandby(item)}
                            >
                              {item.standby_approved ? "已入预备池" : "设为预备"}
                            </Button>}
                            <Button
                              type="button"
                              size="sm"
                              variant="ghost"
                              className="h-8 gap-1 rounded-[var(--ui-radius)] px-2 text-xs"
                              onClick={() => onOpenChannel(item.channel_id, item.key_name || undefined)}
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
      {modelDialog && sub2Enabled && !newAPI && <ModelSyncDialog keyItem={modelDialog === "batch" ? undefined : modelDialog} onClose={() => setModelDialog(null)} />}
    </div>
  )
}
