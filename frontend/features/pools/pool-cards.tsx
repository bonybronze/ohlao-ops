"use client"

import { useEffect, useMemo, useState } from "react"
import { toast } from "sonner"
import { AlertTriangle, ChevronDown, Pencil, Plus, RefreshCw, Search, Server, Trash2 } from "lucide-react"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card"
import { Input } from "@/components/ui/input"
import { apiFetch } from "@/lib/api"
import { useAddOwnedSite } from "@/lib/add-owned-site-context"
import { relativeTime } from "@/lib/format"
import { useOHLaoRuntimeSnapshot, useOHLaoSchedulerAccounts, useOwnedSiteAccountLedger, useOwnedSites } from "@/lib/queries"
import { useTriggerRefresh } from "@/lib/refresh-context"
import { cn } from "@/lib/utils"
import { useOpsWorkspace } from "@/lib/ops-workspace-context"
import { InstanceDataNotice } from "@/components/monitor/instance-data-notice"
import { MonitorWorkspaceTabs } from "@/components/monitor/monitor-workspace-tabs"
import type { OHLaoSchedulerAccount, OHLaoSchedulerGroup, OHLaoSourceState, OwnedPoolAccountLedgerItem, OwnedSite } from "@/lib/api-types"

import { accountChannelLabel, accountCooldownText, accountGroupNames, accountGroupStatusLabel, accountOverallTone, accountPerformanceText, accountPoolTypeLabel, accountRecentErrorText, accountStatusLabel, clampPercent, formatCompactNumber, formatMs, formatPercent, formatRateMultiplier, hasMonitorStatusSample, healthBarsForRow, healthCardClass, healthIconClass, isAccountPoolSite, isMonitorStatusRowActive, isMonitorStatusRowEnabled, ledgerToneClass, ownedSiteStatusRow, toneBadgeClass, toneDotClass, toneTextClass, type AccountGroupStatus, type MonitorStatusRow, type StatusFilter, type StatusTone } from "@/features/pools/shared"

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
          <StatusOverviewMetric label="异常分组" value={String(dangerCount)} tone={dangerCount > 0 ? "danger" : "success"} />
          <StatusOverviewMetric label="需观察" value={String(warningCount)} tone={warningCount > 0 ? "warning" : "success"} />
          <StatusOverviewMetric label="正常分组" value={String(healthyCount)} tone="success" />
          <StatusOverviewMetric label="可用账号" value={`${availableAccounts}/${uniqueRows.length}`} tone={availableAccounts > 0 ? "brand" : "warning"} />
          <StatusOverviewMetric label="近 1 小时错误率" value={formatPercent(totalErrorRate)} tone={totalErrorRate >= 10 ? "danger" : totalErrorRate > 1 ? "warning" : "success"} />
        </div>

        <div className="mt-3 flex flex-col gap-2 lg:flex-row lg:items-center lg:justify-between">
          <div className="flex flex-wrap items-center gap-1 rounded-md border border-border bg-muted/20 p-1">
            {([
              ["all", `全部 ${groups.length}`],
              ["attention", `异常/关注 ${dangerCount + warningCount}`],
              ["healthy", `正常 ${healthyCount}`],
              ["paused", `无调用/暂停 ${pausedCount}`],
            ] as Array<[StatusFilter, string]>).map(([value, label]) => (
              <button
                key={value}
                type="button"
                aria-pressed={statusFilter === value}
                className={cn(
                  "h-7 rounded px-2.5 text-xs font-medium transition-colors",
                  statusFilter === value ? "bg-foreground text-background shadow-sm" : "text-muted-foreground hover:bg-muted hover:text-foreground",
                )}
                onClick={() => setStatusFilter(value)}
              >
                {label}
              </button>
            ))}
          </div>
          <div className="relative w-full lg:w-80">
            <Search className="pointer-events-none absolute left-2.5 top-1/2 size-3.5 -translate-y-1/2 text-muted-foreground" />
            <Input
              value={searchQuery}
              onChange={(event) => setSearchQuery(event.target.value)}
              className="h-8 pl-8 text-xs"
              placeholder="搜索分组、账号或渠道"
            />
          </div>
        </div>
      </div>

      <div className="overflow-x-auto">
        <div className="min-w-[980px]">
          <div className="grid grid-cols-[minmax(250px,2fr)_90px_105px_90px_100px_minmax(170px,1.3fr)_28px] items-center gap-3 border-b border-border bg-muted/20 px-3 py-2 text-[11px] font-medium text-muted-foreground">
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
  tone = "brand",
}: {
  label: string
  value: string
  tone?: "brand" | "success" | "warning" | "danger"
}) {
  return (
    <div className="min-w-0 rounded-md border border-border bg-muted/10 px-3 py-2">
      <p className="truncate text-[11px] text-muted-foreground">{label}</p>
      <p className={cn("mt-1 truncate text-lg font-bold tabular-nums", ledgerToneClass(tone))}>{value}</p>
    </div>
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
            <Badge variant="outline" className={cn("shrink-0 px-1.5 py-0 text-[10px]", toneBadgeClass(group.tone))}>
              {group.rows.length === 0 ? "无账号" : group.statusLabel}
            </Badge>
          </div>
          <div className="mt-0.5 flex items-center gap-2 pl-4 text-[10px] text-muted-foreground">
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
            <p className="mt-0.5 text-[11px] text-muted-foreground">异常账号排在前面；无调用和暂停账号仍保留展示。</p>
          </div>
          <div className="flex flex-wrap gap-1">
            {group.channelGroups.slice(0, 4).map((channel) => (
              <Badge key={`${group.id}:${channel.name}:detail`} variant="outline" className={cn("px-1.5 py-0 text-[10px]", toneBadgeClass(channel.tone))}>
                {channel.name} · {channel.rows.length}
              </Badge>
            ))}
            {group.channelGroups.length > 4 ? (
              <Badge variant="outline" className="px-1.5 py-0 text-[10px] text-muted-foreground">+{group.channelGroups.length - 4}</Badge>
            ) : null}
          </div>
        </div>

        {group.rows.length > 0 ? (
          <div className="mt-2 overflow-hidden rounded-md border border-border bg-background">
            <div className="grid grid-cols-[minmax(220px,2fr)_82px_minmax(150px,1.3fr)_88px_70px_80px_90px] items-center gap-3 border-b border-border bg-muted/20 px-3 py-1.5 text-[10px] font-medium text-muted-foreground">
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
                  <p className={cn("mt-0.5 truncate text-[10px]", row.errorText ? toneTextClass(row.tone) : "text-muted-foreground")} title={row.errorText || row.subline}>
                    {row.errorText || row.subline}
                  </p>
                </div>
                <Badge variant="outline" className={cn("w-fit px-1.5 py-0 text-[10px]", toneBadgeClass(hasMonitorStatusSample(row) ? row.tone : "idle"))}>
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

export function GroupStatusCard({
  group,
  index,
  onOpenAccounts,
}: {
  group: AccountGroupStatus
  index: number
  onOpenAccounts: () => void
}) {
  const abnormalRows = group.attentionRows
  const previewBaseRows = group.activeRows.length > 0 ? group.activeRows : group.rows
  const previewRows = abnormalRows.length > 0 ? abnormalRows.slice(0, 2) : previewBaseRows.slice(0, 2)
  const previewChannels = group.channelGroups.filter((item) => item.tone !== "success").slice(0, 3)
  const channelChips = previewChannels.length > 0 ? previewChannels : group.channelGroups.slice(0, 3)

  return (
    <div
      className={cn("ops-soft-enter rounded-lg border bg-background p-2.5 shadow-sm transition-colors hover:bg-muted/20", healthCardClass(group.tone))}
      style={{ animationDelay: `${Math.min(index, 8) * 45}ms` }}
    >
      <div className="flex items-start justify-between gap-2">
        <div className="min-w-0">
          <div className="flex min-w-0 items-center gap-2">
            <span className={cn("flex size-6 shrink-0 items-center justify-center rounded-md", healthIconClass(group.tone))}>
              <Server className="size-3" />
            </span>
            <div className="min-w-0">
              <p className="truncate text-sm font-semibold text-foreground">{group.name}</p>
              <div className="mt-0.5 flex min-w-0 flex-wrap items-center gap-1.5 text-[11px] text-muted-foreground">
                <span className="truncate">近 1 小时运行样本 · {formatCompactNumber(group.requests)} 次请求</span>
                {group.rateMultiplier != null ? (
                  <Badge variant="outline" className="shrink-0 border-border bg-muted/30 px-1.5 py-0 text-[10px] text-muted-foreground">
                    倍率 x{formatRateMultiplier(group.rateMultiplier)}
                  </Badge>
                ) : null}
              </div>
            </div>
          </div>
        </div>
        <Badge variant="outline" className={cn("shrink-0 px-2 py-0.5 text-[11px]", toneBadgeClass(group.tone))}>
            {group.rows.length === 0 ? "无账号" : group.statusLabel}
        </Badge>
      </div>

      <div className="mt-2 grid grid-cols-4 gap-1">
        <GroupMetric label="使用 Key" value={`${group.activeRows.length}/${group.rows.length}`} tone={group.activeRows.length > 0 ? "success" : "warning"} />
        <GroupMetric label="异常/关注" value={String(group.attentionRows.length)} tone={group.attentionRows.length > 0 ? "warning" : "success"} />
        <GroupMetric label="错误率" value={formatPercent(group.errorRate)} tone={group.errorRate > 5 ? "danger" : group.errorRate > 0 ? "warning" : "success"} />
        <GroupMetric label="最高 TTF" value={formatMs(group.ttftMs)} tone={(group.ttftMs ?? 0) > 12_000 ? "danger" : (group.ttftMs ?? 0) > 6_000 ? "warning" : "success"} />
      </div>

      <div className="mt-2 border-t border-border pt-2">
        <div className="flex items-center justify-between gap-2">
          <p className="text-xs font-semibold text-foreground">
            {abnormalRows.length > 0 ? "优先处理" : "当前 Key"}
          </p>
          <span className="text-[11px] text-muted-foreground">{relativeTime(group.refreshedAt)} 刷新</span>
        </div>
        <div className="mt-1.5 divide-y divide-border">
          {previewRows.map((row) => (
            <div key={`${group.id}:${row.id}:preview`} className="flex items-center gap-2 py-1.5 text-[11px]">
              <span className={cn("size-1.5 shrink-0 rounded-full", toneDotClass(row.tone))} />
              <span className="min-w-0 flex-1 truncate font-medium text-foreground">{row.name}</span>
              <span className="shrink-0 tabular-nums text-muted-foreground">错误 {row.errors ?? 0}</span>
              <span className="shrink-0 tabular-nums text-muted-foreground">{formatMs(row.ttftMs)}</span>
            </div>
          ))}
        </div>
      </div>

      <div className="mt-2 flex items-center justify-between gap-2 border-t border-border pt-2">
        <div className="flex min-w-0 flex-wrap gap-1">
          {channelChips.map((channel) => (
            <Badge key={`${group.id}:${channel.name}`} variant="outline" className={cn("max-w-36 truncate px-1.5 py-0 text-[10px]", toneBadgeClass(channel.tone))}>
              {channel.name} · {channel.rows.length}
            </Badge>
          ))}
          {group.channelGroups.length > channelChips.length ? (
            <Badge variant="outline" className="px-1.5 py-0 text-[10px] text-muted-foreground">
              +{group.channelGroups.length - channelChips.length}
            </Badge>
          ) : null}
        </div>
        <Button type="button" variant="ghost" size="sm" className="h-7 shrink-0 px-2 text-xs" onClick={onOpenAccounts}>
          查看账号
        </Button>
      </div>
    </div>
  )
}

export function GroupMetric({
  label,
  value,
  tone = "brand",
}: {
  label: string
  value: string
  tone?: "brand" | "success" | "warning" | "danger"
}) {
  const toneClass = {
    brand: "text-foreground",
    success: "text-success",
    warning: "text-warning",
    danger: "text-danger",
  }[tone]
  return (
    <div className="min-w-0 rounded-md border border-border bg-muted/15 px-1.5 py-1">
      <p className="truncate text-[10px] text-muted-foreground">{label}</p>
      <p className={cn("mt-0.5 truncate text-xs font-bold tabular-nums", toneClass)}>{value}</p>
    </div>
  )
}

export function AccountMonitorState({ account }: { account: OHLaoSchedulerAccount }) {
  return (
    <Badge variant="outline" className={cn("shrink-0 px-1.5 py-0 text-[10px]", account.schedulable ? "border-success/30 text-success" : "border-warning/30 text-warning")}>
      {account.schedulable ? "监测中" : "已关闭"}
    </Badge>
  )
}

export function ChannelStatusTable({
  rows,
  loading,
  checking,
  onCheck,
}: {
  rows: MonitorStatusRow[]
  loading: boolean
  checking: number | null
  onCheck: (site: OwnedSite) => void
}) {
  if (rows.length === 0) {
    return (
      <div className="rounded-lg border border-dashed border-border px-4 py-10 text-center text-sm text-muted-foreground">
        {loading ? "正在读取状态..." : "暂时没有状态数据"}
      </div>
    )
  }

  const activeRows = rows.filter(isMonitorStatusRowActive)
  const inactiveRows = rows.filter((row) => !isMonitorStatusRowActive(row))
  const enabledInactiveRows = inactiveRows.filter(isMonitorStatusRowEnabled)
  const pausedRows = inactiveRows.filter((row) => !isMonitorStatusRowEnabled(row))

  return (
    <div className="max-h-[720px] space-y-3 overflow-y-auto pr-1">
      <ChannelStatusSection
        title="使用中"
        description="近 1 小时有请求或错误样本的账号才进入主监控，避免无调用账号显示假 100%。"
        rows={activeRows}
        checking={checking}
        onCheck={onCheck}
      />
      {enabledInactiveRows.length > 0 ? (
        <ChannelStatusSection
          title="近 1 小时无调用"
          description="这些账号当前没有真实请求样本，不参与上面的可用性判断。"
          rows={enabledInactiveRows}
          checking={checking}
          onCheck={onCheck}
        />
      ) : null}
      {pausedRows.length > 0 ? (
        <ChannelStatusSection
          title="暂停/停用"
          description="已关闭调度或停用的项目"
          rows={pausedRows}
          checking={checking}
          onCheck={onCheck}
        />
      ) : null}
    </div>
  )
}

export function ChannelStatusSection({
  title,
  description,
  rows,
  checking,
  onCheck,
}: {
  title: string
  description: string
  rows: MonitorStatusRow[]
  checking: number | null
  onCheck: (site: OwnedSite) => void
}) {
  if (rows.length === 0) return null

  return (
    <section className="space-y-2">
      <div className="flex items-center justify-between gap-3">
        <div>
          <p className="text-sm font-semibold text-foreground">{title}</p>
          <p className="text-xs text-muted-foreground">{description}</p>
        </div>
        <Badge variant="outline" className="shrink-0 border-border bg-muted/30 text-xs text-muted-foreground">
          {rows.length} 个
        </Badge>
      </div>
      <div className="grid grid-cols-1 gap-2 lg:grid-cols-2 xl:grid-cols-3 2xl:grid-cols-4">
        {rows.map((row) => (
          <ChannelHealthCard
            key={row.id}
            row={row}
            checking={checking}
            onCheck={onCheck}
          />
        ))}
      </div>
    </section>
  )
}

export function ChannelHealthCard({
  row,
  checking,
  onCheck,
}: {
  row: MonitorStatusRow
  checking: number | null
  onCheck: (site: OwnedSite) => void
}) {
  const hasSample = hasMonitorStatusSample(row)
  const displayTone: StatusTone = hasSample ? row.tone : "idle"
  const bars = hasSample ? healthBarsForRow(row) : Array<StatusTone>(60).fill("idle")
  const statusLabel = hasSample ? row.statusLabel : "无调用"
  const groupLabel = row.groups.length > 1 ? `+ ${row.groups.length} 分组` : row.groups[0] || row.sourceLabel
  return (
    <div
      data-ohlao-channel-card="true"
      className={cn("rounded-lg border bg-background p-2 shadow-sm transition-colors hover:bg-muted/20", healthCardClass(displayTone))}
    >
      <div className="flex items-start justify-between gap-2">
        <div className="flex min-w-0 items-start gap-1.5">
          <span className={cn("flex size-6 shrink-0 items-center justify-center rounded-md", healthIconClass(displayTone))}>
            <Server className="size-3" />
          </span>
          <div className="min-w-0">
            <div className="flex min-w-0 items-center gap-1.5">
              <p className="truncate text-sm font-semibold text-foreground">{row.name}</p>
              <Badge variant="outline" className={cn("shrink-0 px-1.5 py-0 text-[10px]", toneBadgeClass(displayTone))}>
                {statusLabel}
              </Badge>
            </div>
            <p className="mt-0.5 truncate text-[11px] leading-4 text-muted-foreground">{row.subline}</p>
            <div className="mt-1 flex flex-wrap gap-1">
              <Badge variant="outline" className="border-success/20 bg-success/10 px-1.5 py-0 text-[11px] text-success">
                {row.sourceLabel}
              </Badge>
              <Badge variant="outline" className="max-w-40 truncate border-border bg-muted/30 px-1.5 py-0 text-[11px] text-muted-foreground">
                {groupLabel}
              </Badge>
            </div>
          </div>
        </div>

        {row.account ? (
          <div
            className="flex shrink-0 origin-top-right scale-90 items-center gap-1 rounded-full border border-border bg-background/70 px-1.5 py-0.5"
            title={row.account.schedulable ? "参与调度" : "已暂停调度"}
          >
            <AccountMonitorState account={row.account} />
          </div>
        ) : row.site ? (
          <Button
            variant="outline"
            size="sm"
            className="h-7 shrink-0 gap-1 px-2 text-xs"
            disabled={checking === row.site.id}
            onClick={() => onCheck(row.site!)}
          >
            <RefreshCw className={cn("size-3.5", checking === row.site.id ? "animate-spin" : "")} />
            检测
          </Button>
        ) : null}
      </div>

      <div className="mt-1.5 grid grid-cols-2 gap-1.5">
        <div className="flex items-center justify-between gap-2 rounded-md border border-border bg-muted/15 px-2 py-1">
          <p className="text-[11px] font-medium text-muted-foreground">TTFT / 延迟</p>
          <p className="shrink-0 text-sm font-bold tabular-nums text-foreground">{formatMs(row.ttftMs ?? row.latencyMs)}</p>
        </div>
        <div className="flex items-center justify-between gap-2 rounded-md border border-border bg-muted/15 px-2 py-1">
          <p className="text-[11px] font-medium text-muted-foreground">错误率</p>
          <p className={cn("shrink-0 text-sm font-bold tabular-nums", (row.errorRate ?? 0) > 5 ? "text-danger" : "text-foreground")}>
            {!hasSample || row.errorRate == null ? "-" : formatPercent(row.errorRate)}
          </p>
        </div>
      </div>

      <div className="mt-1.5 border-t border-border pt-1">
        <div className="flex items-end justify-between gap-3">
          <div>
            <p className="text-[11px] text-muted-foreground">可用性 · 近 1 小时</p>
            <p className="mt-0.5 text-[10px] text-muted-foreground">
              请求 {row.requests ?? "-"} · 错误 {row.errors ?? "-"}
            </p>
          </div>
          <p className={cn("text-lg font-bold tracking-tight tabular-nums", toneTextClass(displayTone))}>
            {!hasSample || row.availability == null ? "-" : formatPercent(row.availability)}
          </p>
        </div>
      </div>

      <div className="mt-1">
        <HealthBars bars={bars} />
        <div className="mt-0.5 flex justify-between text-[10px] uppercase tracking-wide text-muted-foreground">
          <span>Past</span>
          <span>{relativeTime(row.refreshedAt)} 刷新</span>
          <span>Now</span>
        </div>
      </div>

      {row.errorText && hasSample ? (
        <details className="mt-1 rounded-md border border-border bg-background/80 px-2 py-0.5 text-[11px] leading-4 text-muted-foreground">
          <summary className={cn("cursor-pointer select-none font-medium hover:underline", toneTextClass(row.tone))}>
            <AlertTriangle className="mr-1 inline size-3.5" />
            {row.tone === "danger" ? "查看错误/原因" : "查看最近原因"}
          </summary>
          <p className="mt-1 break-words" title={row.errorText}>
            {row.errorText}
          </p>
        </details>
      ) : row.note && hasSample ? (
        <p className="mt-1 truncate rounded-md bg-muted/30 px-2 py-0.5 text-[11px] leading-4 text-muted-foreground" title={row.note}>{row.note}</p>
      ) : !hasSample ? (
        <p className="mt-1 truncate rounded-md bg-muted/30 px-2 py-0.5 text-[11px] leading-4 text-muted-foreground">
          近 1 小时没有调用，等待真实请求样本。
        </p>
      ) : null}
    </div>
  )
}

export function HealthBars({ bars }: { bars: StatusTone[] }) {
  return (
    <div className="grid h-3 grid-cols-[repeat(60,minmax(2px,1fr))] items-end gap-px">
      {bars.map((tone, idx) => (
        <span
          key={`${tone}-${idx}`}
          data-ohlao-health-bar="true"
          className={cn(
            "block rounded-full transition-transform hover:scale-y-110",
            tone === "success" && "h-2.5 bg-success",
            tone === "warning" && "h-2 bg-warning",
            tone === "danger" && "h-1.5 bg-danger",
            tone === "idle" && "h-1.5 bg-muted-foreground/25",
          )}
          title={tone === "success" ? "正常" : tone === "warning" ? "关注" : tone === "danger" ? "异常" : "无调用"}
        />
      ))}
    </div>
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
          <a
            href={site.url}
            target="_blank"
            rel="noopener noreferrer"
            className="mt-1 block truncate text-xs text-muted-foreground hover:text-brand hover:underline"
          >
            {site.url}
          </a>
        </div>
        <Badge variant="outline" className="shrink-0 border-border bg-muted/30 text-[11px] text-muted-foreground">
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
        <Button variant="ghost" size="icon" className="size-8" onClick={() => onEdit(site)}>
          <Pencil className="size-3.5" />
        </Button>
        <Button
          variant="ghost"
          size="icon"
          className="size-8 text-danger hover:text-danger"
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
      <p className="text-[11px] text-muted-foreground">{label}</p>
      <p className={cn("mt-1 text-lg font-bold tracking-tight", toneClass)}>{value}</p>
    </div>
  )
}

