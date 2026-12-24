"use client"

import { useMemo, useState, type ReactNode } from "react"
import { ChevronDown, Pencil, RefreshCw, Trash2 } from "lucide-react"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { KpiMetricCard } from "@/components/ui/kpi-metric-card"
import { SearchInput } from "@/components/ui/search-input"
import { Segmented } from "@/components/ui/segmented"
import { relativeTime } from "@/lib/format"
import { cn, safeExternalURL } from "@/lib/utils"
import type { OwnedSite } from "@/lib/api-types"

import { accountChannelLabel, accountPoolTypeLabel, formatCompactNumber, formatMs, formatPercent, formatRateMultiplier, hasMonitorStatusSample, healthCardClass, isMonitorStatusRowActive, isMonitorStatusRowEnabled, ledgerToneClass, ownedSiteStatusRow, toneBadgeClass, toneDotClass, toneTextClass, type AccountGroupStatus, type MonitorStatusRow, type StatusFilter } from "@/features/pools/shared"

export function GroupedStatusTable({
  groups,
  loading,
}: {
  groups: AccountGroupStatus[]
  loading: boolean
}) {
  const [statusFilter, setStatusFilter] = useState<StatusFilter>("all")
  const [searchQuery, setSearchQuery] = useState("")
  const uniqueRows = useMemo(() => {
    const rows = new Map<string, MonitorStatusRow>()
    for (const group of groups) {
      for (const row of group.rows) rows.set(row.id, row)
    }
    return Array.from(rows.values())
  }, [groups])
  const dangerCount = groups.filter((group) => group.tone === "danger").length
  const warningCount = groups.filter((group) => group.tone === "warning" && group.activeRows.length > 0).length
  const healthyCount = groups.filter((group) => group.tone === "success").length
  const pausedCount = groups.filter((group) => group.activeRows.length === 0).length
  const availableAccounts = uniqueRows.filter(isMonitorStatusRowActive).length
  const totalRequests = uniqueRows.reduce((sum, row) => sum + (row.requests ?? 0), 0)
  const totalErrors = uniqueRows.reduce((sum, row) => sum + (row.errors ?? 0), 0)
  const totalErrorRate = totalRequests > 0 ? (totalErrors / totalRequests) * 100 : 0
  const normalizedQuery = searchQuery.trim().toLowerCase()
  const filteredGroups = groups.filter((group) => {
    const matchesFilter = statusFilter === "all"
      || (statusFilter === "attention" && group.activeRows.length > 0 && group.tone !== "success")
      || (statusFilter === "healthy" && group.tone === "success")
      || (statusFilter === "paused" && group.activeRows.length === 0)
    if (!matchesFilter) return false
    if (!normalizedQuery) return true
    return group.name.toLowerCase().includes(normalizedQuery)
      || group.rows.some((row) => row.name.toLowerCase().includes(normalizedQuery))
      || group.channelGroups.some((channel) => channel.name.toLowerCase().includes(normalizedQuery))
  })

  if (groups.length === 0) {
    return (
      <div className="rounded-lg border border-dashed border-border px-4 py-10 text-center text-sm text-muted-foreground">
        {loading ? "正在读取分组状态..." : "暂时没有分组状态数据"}
      </div>
    )
  }

  return (
    <section className="overflow-hidden rounded-lg border border-border bg-background">
      <div className="border-b border-border p-3">
        <div className="grid grid-cols-2 gap-2 md:grid-cols-5">
          <StatusOverviewMetric
            label="异常分组"
            value={String(dangerCount)}
            tone={dangerCount > 0 ? "danger" : "success"}
            active={statusFilter === "attention"}
            title="点击筛选异常/需关注分组"
            onClick={() => setStatusFilter((prev) => (prev === "attention" ? "all" : "attention"))}
          />
          <StatusOverviewMetric
            label="需观察"
            value={String(warningCount)}
            tone={warningCount > 0 ? "warning" : "success"}
            active={statusFilter === "attention"}
            title="点击筛选异常/需关注分组"
            onClick={() => setStatusFilter((prev) => (prev === "attention" ? "all" : "attention"))}
          />
          <StatusOverviewMetric
            label="正常分组"
            value={String(healthyCount)}
            tone="success"
            active={statusFilter === "healthy"}
            title="点击筛选正常分组"
            onClick={() => setStatusFilter((prev) => (prev === "healthy" ? "all" : "healthy"))}
          />
          <StatusOverviewMetric label="可用账号" value={`${availableAccounts}/${uniqueRows.length}`} tone={availableAccounts > 0 ? "brand" : "warning"} />
          <StatusOverviewMetric label="近 1 小时错误率" value={formatPercent(totalErrorRate)} tone={totalErrorRate >= 10 ? "danger" : totalErrorRate > 1 ? "warning" : "success"} />
        </div>

        <div className="mt-3 flex flex-col gap-2 lg:flex-row lg:items-center lg:justify-between">
          <Segmented
            ariaLabel="分组状态筛选"
            value={statusFilter}
            onValueChange={setStatusFilter}
            options={[
              { value: "all", label: `全部 ${groups.length}` },
              { value: "attention", label: `异常/关注 ${dangerCount + warningCount}` },
              { value: "healthy", label: `正常 ${healthyCount}` },
              { value: "paused", label: `无调用/暂停 ${pausedCount}` },
            ]}
          />
          <SearchInput
            value={searchQuery}
            onChange={setSearchQuery}
            className="w-full lg:w-80"
            placeholder="搜索分组、账号或渠道"
          />
        </div>
      </div>

      <div className="overflow-x-auto">
        <div className="min-w-[980px]">
          <div className="grid grid-cols-[minmax(250px,2fr)_90px_105px_90px_100px_minmax(170px,1.3fr)_28px] items-center gap-3 border-b border-border bg-muted/20 px-3 py-2 text-[0.75rem] font-medium text-muted-foreground">
            <span>分组</span>
            <span>可用账号</span>
            <span>近 1 小时请求</span>
            <span>错误率</span>
            <span>最高 TTFT</span>
            <span>影响渠道</span>
            <span />
          </div>

          {filteredGroups.length > 0 ? filteredGroups.map((group) => (
            <UnifiedGroupStatusRow key={group.id} group={group} />
          )) : (
            <div className="px-4 py-12 text-center text-sm text-muted-foreground">
              当前筛选条件下没有匹配的分组
            </div>
          )}
        </div>
      </div>
    </section>
  )
}

export function StatusOverviewMetric({
  label,
  value,
  hint,
  badge,
  tone = "brand",
  onClick,
  active,
  title,
}: {
  label: string
  value: string
  hint?: string
  badge?: ReactNode
  tone?: "brand" | "success" | "warning" | "danger"
  onClick?: () => void
  active?: boolean
  title?: string
}) {
  return (
    <KpiMetricCard
      label={label}
      value={value}
      hint={hint}
      icon={badge}
      valueClassName={ledgerToneClass(tone)}
      onClick={onClick}
      active={active}
      title={title}
    />
  )
}

export function UnifiedGroupStatusRow({ group }: { group: AccountGroupStatus }) {
  const channelNames = group.channelGroups.map((channel) => channel.name)
  const channelSummary = channelNames.length > 0
    ? `${channelNames.slice(0, 2).join(" / ")}${channelNames.length > 2 ? ` +${channelNames.length - 2}` : ""}`
    : "-"
  const rowAccent = group.tone === "danger"
    ? "border-l-danger"
    : group.tone === "warning"
      ? "border-l-warning"
      : group.tone === "success"
        ? "border-l-success"
        : "border-l-muted-foreground/30"

  return (
    <details className={cn("group border-b border-l-2 border-b-border last:border-b-0", rowAccent)}>
      <summary className="grid cursor-pointer list-none grid-cols-[minmax(250px,2fr)_90px_105px_90px_100px_minmax(170px,1.3fr)_28px] items-center gap-3 px-3 py-2.5 transition-colors hover:bg-muted/20 [&::-webkit-details-marker]:hidden">
        <div className="min-w-0">
          <div className="flex min-w-0 items-center gap-2">
            <span className={cn("size-2 shrink-0 rounded-full", toneDotClass(group.tone))} />
            <span className="truncate text-sm font-semibold text-foreground">{group.name}</span>
            <Badge variant="outline" className={cn("shrink-0 px-1.5 py-0 text-[0.75rem]", toneBadgeClass(group.tone))}>
              {group.rows.length === 0 ? "无账号" : group.statusLabel}
            </Badge>
          </div>
          <div className="mt-0.5 flex items-center gap-2 pl-4 text-[0.75rem] text-muted-foreground">
            {group.rateMultiplier != null ? <span>倍率 x{formatRateMultiplier(group.rateMultiplier)}</span> : null}
            <span>{relativeTime(group.refreshedAt)} 刷新</span>
          </div>
        </div>
        <span className="text-sm font-semibold tabular-nums text-foreground">{group.activeRows.length}/{group.rows.length}</span>
        <span className="text-sm tabular-nums text-foreground">{formatCompactNumber(group.requests)}</span>
        <span className={cn("text-sm font-semibold tabular-nums", group.errorRate >= 10 ? "text-danger" : group.errorRate > 1 ? "text-warning" : "text-success")}>
          {formatPercent(group.errorRate)}
        </span>
        <span className={cn("text-sm tabular-nums", (group.ttftMs ?? 0) > 12_000 ? "text-danger" : (group.ttftMs ?? 0) > 6_000 ? "text-warning" : "text-foreground")}>
          {formatMs(group.ttftMs)}
        </span>
        <span className="truncate text-xs text-muted-foreground" title={channelNames.join(" / ")}>{channelSummary}</span>
        <ChevronDown className="size-4 text-muted-foreground transition-transform group-open:rotate-180" />
      </summary>

      <div className="border-t border-border bg-muted/[0.08] px-3 py-3">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <div>
            <p className="text-xs font-semibold text-foreground">账号明细</p>
            <p className="mt-0.5 text-[0.75rem] text-muted-foreground">异常账号排在前面；无调用和暂停账号仍保留展示。</p>
          </div>
          <div className="flex flex-wrap gap-1">
            {group.channelGroups.slice(0, 4).map((channel) => (
              <Badge key={`${group.id}:${channel.name}:detail`} variant="outline" className={cn("px-1.5 py-0 text-[0.75rem]", toneBadgeClass(channel.tone))}>
                {channel.name} · {channel.rows.length}
              </Badge>
            ))}
            {group.channelGroups.length > 4 ? (
              <Badge variant="outline" className="px-1.5 py-0 text-[0.75rem] text-muted-foreground">+{group.channelGroups.length - 4}</Badge>
            ) : null}
          </div>
        </div>

        {group.rows.length > 0 ? (
          <div className="mt-2 overflow-hidden rounded-md border border-border bg-background">
            <div className="grid grid-cols-[minmax(220px,2fr)_82px_minmax(150px,1.3fr)_88px_70px_80px_90px] items-center gap-3 border-b border-border bg-muted/20 px-3 py-1.5 text-[0.75rem] font-medium text-muted-foreground">
              <span>账号 / Key</span>
              <span>状态</span>
              <span>渠道</span>
              <span>请求</span>
              <span>错误</span>
              <span>错误率</span>
              <span>TTFT</span>
            </div>
            {group.rows.map((row) => (
              <div key={`${group.id}:${row.id}:unified`} className="grid grid-cols-[minmax(220px,2fr)_82px_minmax(150px,1.3fr)_88px_70px_80px_90px] items-center gap-3 border-b border-border px-3 py-2 text-xs last:border-b-0">
                <div className="min-w-0">
                  <p className="truncate font-medium text-foreground">{row.name}</p>
                  <p className={cn("mt-0.5 truncate text-[0.75rem]", row.errorText ? toneTextClass(row.tone) : "text-muted-foreground")} title={row.errorText || row.subline}>
                    {row.errorText || row.subline}
                  </p>
                </div>
                <Badge variant="outline" className={cn("w-fit px-1.5 py-0 text-[0.75rem]", toneBadgeClass(hasMonitorStatusSample(row) ? row.tone : "idle"))}>
                  {hasMonitorStatusSample(row) ? row.statusLabel : isMonitorStatusRowEnabled(row) ? "无调用" : "已暂停"}
                </Badge>
                <span className="truncate text-muted-foreground" title={row.account ? accountChannelLabel(row.account) : row.sourceLabel}>
                  {row.account ? accountChannelLabel(row.account) : row.sourceLabel}
                </span>
                <span className="tabular-nums text-foreground">{formatCompactNumber(row.requests)}</span>
                <span className={cn("tabular-nums", (row.errors ?? 0) > 0 ? "text-warning" : "text-foreground")}>{formatCompactNumber(row.errors)}</span>
                <span className={cn("tabular-nums", (row.errorRate ?? 0) >= 10 ? "text-danger" : (row.errorRate ?? 0) > 1 ? "text-warning" : "text-success")}>
                  {hasMonitorStatusSample(row) && row.errorRate != null ? formatPercent(row.errorRate) : "-"}
                </span>
                <span className="tabular-nums text-foreground">{formatMs(row.ttftMs ?? row.latencyMs)}</span>
              </div>
            ))}
          </div>
        ) : (
          <div className="mt-2 rounded-md border border-dashed border-border px-3 py-6 text-center text-xs text-muted-foreground">当前分组没有关联账号</div>
        )}
      </div>
    </details>
  )
}

export function OwnedMonitorManageRow({
  site,
  checking,
  deleting,
  onEdit,
  onCheck,
  onDelete,
}: {
  site: OwnedSite
  checking: number | null
  deleting: number | null
  onEdit: (site: OwnedSite) => void
  onCheck: (site: OwnedSite) => void
  onDelete: (site: OwnedSite) => void
}) {
  const row = ownedSiteStatusRow(site)
  const safeSiteURL = safeExternalURL(site.url)
  return (
    <div className={cn("rounded-lg border bg-background p-3 shadow-sm transition-colors hover:bg-muted/20", healthCardClass(row.tone))}>
      <div className="flex items-start justify-between gap-3">
        <div className="min-w-0">
          <div className="flex min-w-0 items-center gap-2">
            <span className={cn("size-2.5 shrink-0 rounded-full", toneDotClass(row.tone))} />
            <p className="truncate text-sm font-semibold">{site.name}</p>
            <Badge variant="outline" className={cn("shrink-0", toneBadgeClass(row.tone))}>
              {row.statusLabel}
            </Badge>
          </div>
          {safeSiteURL ? (
            <a
              href={safeSiteURL}
              target="_blank"
              rel="noopener noreferrer"
              className="mt-1 block truncate text-xs text-muted-foreground hover:text-brand hover:underline"
            >
              {site.url}
            </a>
          ) : (
            <span className="mt-1 block truncate text-xs text-muted-foreground" title={site.url || undefined}>
              {site.url || "-"}
            </span>
          )}
        </div>
        <Badge variant="outline" className="shrink-0 border-border bg-muted/30 text-[0.75rem] text-muted-foreground">
          {accountPoolTypeLabel(site)}
        </Badge>
      </div>

      <div className="mt-3 grid grid-cols-3 gap-2">
        <PoolMetric label="状态码" value={site.last_status == null ? "-" : String(site.last_status)} tone={row.tone === "danger" ? "danger" : "brand"} />
        <PoolMetric label="延迟" value={formatMs(site.last_latency_ms)} tone={(site.last_latency_ms ?? 0) > 3000 ? "warning" : "brand"} />
        <PoolMetric label="期望" value={String(site.expected_status || 200)} />
      </div>

      {row.errorText ? (
        <p className="mt-3 line-clamp-2 rounded-md border border-danger/20 bg-danger/5 px-3 py-2 text-xs leading-5 text-danger" title={row.errorText}>
          {row.errorText}
        </p>
      ) : (
        <p className="mt-3 rounded-md border border-border bg-muted/25 px-3 py-2 text-xs text-muted-foreground">
          最近检测正常
        </p>
      )}

      <div className="mt-3 flex items-center justify-between gap-2">
        <span className="text-xs text-muted-foreground">刷新 {relativeTime(row.refreshedAt)}</span>
        <div className="flex shrink-0 items-center gap-1.5">
        <Button
          variant="outline"
          size="sm"
          className="h-8 gap-1.5"
          disabled={checking === site.id}
          onClick={() => onCheck(site)}
        >
          <RefreshCw className={cn("size-3.5", checking === site.id ? "animate-spin" : "")} />
          检测
        </Button>
        <Button
          variant="ghost"
          size="icon"
          className="size-8"
          aria-label={`编辑 ${site.name}`}
          onClick={() => onEdit(site)}
        >
          <Pencil className="size-3.5" />
        </Button>
        <Button
          variant="ghost"
          size="icon"
          className="size-8 text-danger hover:text-danger"
          aria-label={`删除 ${site.name}`}
          disabled={deleting === site.id}
          onClick={() => onDelete(site)}
        >
          <Trash2 className="size-3.5" />
        </Button>
        </div>
      </div>
    </div>
  )
}
export function PoolMetric({
  label,
  value,
  tone = "brand",
}: {
  label: string
  value: number | string
  tone?: "brand" | "success" | "warning" | "danger"
}) {
  const toneClass = {
    brand: "text-foreground",
    success: "text-success",
    warning: "text-warning",
    danger: "text-danger",
  }[tone]
  return (
    <div className="rounded-md bg-background px-3 py-2">
      <p className="text-[0.75rem] text-muted-foreground">{label}</p>
      <p className={cn("mt-1 text-lg font-bold tracking-tight", toneClass)}>{value}</p>
    </div>
  )
}

