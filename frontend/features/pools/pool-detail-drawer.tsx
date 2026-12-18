"use client"

import { useMemo, useState } from "react"
import { ChevronDown, RefreshCw, Server } from "lucide-react"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { AutoRefreshCountdown } from "@/components/ui/countdown-timer"
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card"
import { RefreshActionButton } from "@/components/ui/refresh-button"
import { money, relativeTime } from "@/lib/format"
import { useOptionalOpsWorkspace } from "@/lib/ops-workspace-context"
import { useOwnedSiteAccountLedger } from "@/lib/queries"
import { useManualRefresh } from "@/lib/use-manual-refresh"
import { cn } from "@/lib/utils"
import type { OHLaoSchedulerAccount, OHLaoSchedulerGroup, OHLaoSourceState, OwnedPoolAccountLedgerItem, OwnedSite } from "@/lib/api-types"

import { accountPoolTypeLabel, buildAccountGroupStatuses, formatCompactNumber, formatMs, formatPercent, healthCardClass, ledgerToneClass, OPEN_SOURCE_POOL_KINDS, toneBadgeClass, type StatusTone } from "@/features/pools/shared"
import { GroupedStatusTable, OwnedMonitorManageRow, PoolMetric } from "@/features/pools/pool-cards"

export function AccountPoolPanel({
  accounts,
  groups,
  source,
  accountPoolSites,
  countdownResetKey = 0,
  onAutoRefresh,
  loading,
  checking,
  deleting,
  showGroupStatus = false,
  onEdit,
  onCheck,
  onDelete,
}: {
  accounts: OHLaoSchedulerAccount[]
  groups: OHLaoSchedulerGroup[]
  source: OHLaoSourceState | null
  accountPoolSites: OwnedSite[]
  countdownResetKey?: number
  onAutoRefresh?: () => void
  loading: boolean
  checking: number | null
  deleting: number | null
  showGroupStatus?: boolean
  onEdit: (site: OwnedSite) => void
  onCheck: (site: OwnedSite) => void
  onDelete: (site: OwnedSite) => void
}) {
  const [ledgerOpen, setLedgerOpen] = useState(false)
  const sourceOK = Boolean(source?.connected) && !source?.error
  const groupRows = useMemo(
    () => (showGroupStatus ? buildAccountGroupStatuses(accounts, groups) : []),
    [accounts, groups, showGroupStatus],
  )

  return (
    <Card className="border border-border shadow-none">
      <CardHeader className="flex flex-col gap-2 pb-2 lg:flex-row lg:items-center lg:justify-between">
        <div>
          <CardTitle className="flex items-center gap-2 text-base font-semibold">
            <Server className="size-4" />
            {showGroupStatus ? "状态监控" : "号池管理"}
          </CardTitle>
          <p className="mt-1 text-xs text-muted-foreground">
            {showGroupStatus ? "按刷新时间展示渠道、账号和号池状态。" : "统一纳管 Sub2API / NewAPI / One-API / Veloera / Codex2API / CPA / CRS / LiteLLM 等开源号池总账与在线状态。"}
          </p>
        </div>
        <div className="flex flex-wrap items-center justify-end gap-2">
          {source && <Badge variant="outline" className={sourceOK ? "border-success/30 text-success" : "border-danger/30 text-danger"}>
            {sourceOK ? "数据源正常" : "数据源异常"}
          </Badge>}
          <Badge variant="outline" className="border-border bg-muted/20 text-[0.75rem] tabular-nums text-muted-foreground">
            <AutoRefreshCountdown
              intervalSeconds={15}
              resetKey={countdownResetKey}
              onTrigger={() => onAutoRefresh?.()}
              suffix=" 秒自动刷新"
            />
          </Badge>
        </div>
      </CardHeader>
      <CardContent>
        {source?.error ? (
          <details className="mb-3 rounded-lg border border-danger/30 bg-danger/5 px-3 py-2 text-sm text-danger">
            <summary className="cursor-pointer truncate font-medium" title={source.error}>数据源异常：查看详细错误</summary>
            <p className="mt-1 max-h-24 overflow-auto break-words text-xs leading-5 text-danger/90">{source.error}</p>
          </details>
        ) : null}

        <div className="space-y-3">
          {showGroupStatus ? <GroupedStatusTable groups={groupRows} loading={loading} /> : null}

          <details
            open={ledgerOpen}
            onToggle={(event) => setLedgerOpen(event.currentTarget.open)}
            className="group rounded-lg border border-border bg-background"
          >
            <summary className="flex cursor-pointer list-none items-center justify-between gap-3 px-3 py-2.5 [&::-webkit-details-marker]:hidden">
              <div>
                <p className="text-sm font-semibold text-foreground">开源号池与网关联合总账</p>
                <p className="mt-0.5 text-xs text-muted-foreground">显示号池账号明细与当前主站匹配的客户扣费。</p>
              </div>
              <div className="flex shrink-0 items-center gap-2">
                <Badge variant="outline" className="text-muted-foreground">{accountPoolSites.length} 个号池</Badge>
                <ChevronDown className="size-4 text-muted-foreground transition-transform group-open:rotate-180" />
              </div>
            </summary>
            {ledgerOpen ? (
              <div className="border-t border-border p-3">
                <AccountLedgerTab sites={accountPoolSites} loading={loading} />
              </div>
            ) : null}
          </details>

          <div className="rounded-lg border border-border bg-background p-2.5">
            <div className="flex flex-col gap-2 sm:flex-row sm:items-center sm:justify-between">
              <div>
                <p className="text-sm font-semibold">开源号池入口明细</p>
                <p className="mt-0.5 text-xs text-muted-foreground">维护 Sub2API、NewAPI、One-API、Codex2API、CPA、CRS、LiteLLM 等全部纳管入口。</p>
              </div>
              <Badge variant="outline" className="w-fit text-muted-foreground">{accountPoolSites.length} 个号池入口</Badge>
            </div>
            {accountPoolSites.length > 0 ? (
              <div className="mt-3 grid grid-cols-1 gap-3 md:grid-cols-2 xl:grid-cols-3">
                {accountPoolSites.map((site) => (
                  <OwnedMonitorManageRow
                    key={site.id}
                    site={site}
                    checking={checking}
                    deleting={deleting}
                    onEdit={onEdit}
                    onCheck={onCheck}
                    onDelete={onDelete}
                  />
                ))}
              </div>
            ) : (
              <div className="mt-3 rounded-lg border border-dashed border-border px-6 py-8 text-center">
                <p className="text-sm font-medium">还没有号池入口</p>
                <p className="mt-1 text-xs text-muted-foreground">登记 CPA、Codex2API 或其他自建号池地址。</p>
              </div>
            )}
          </div>
        </div>
      </CardContent>
    </Card>
  )
}

export function AccountLedgerTab({
  sites,
  loading,
}: {
  sites: OwnedSite[]
  loading: boolean
}) {
  const ledgerSites = sites.filter((site) =>
    site.enabled !== false && (OPEN_SOURCE_POOL_KINDS as readonly string[]).includes(String(site.site_kind || "").toLowerCase()),
  )

  if (ledgerSites.length === 0) {
    return (
      <div className="rounded-lg border border-dashed border-border px-4 py-10 text-center text-sm text-muted-foreground">
        {loading ? "正在读取号池..." : "还没有可统计总账的开源号池入口"}
      </div>
    )
  }

  return (
    <div className="max-h-[720px] space-y-3 overflow-y-auto pr-1">
      {ledgerSites.map((site) => (
        <AccountLedgerSiteSection key={site.id} site={site} />
      ))}
    </div>
  )
}

export function AccountLedgerSiteSection({ site }: { site: OwnedSite }) {
  const workspace = useOptionalOpsWorkspace()
  const ledger = useOwnedSiteAccountLedger(site.id, site.collector_enabled, "today", undefined, undefined, workspace?.selectedInstanceID)
  const { refreshing, triggerRefresh } = useManualRefresh({
    onRefresh: async () => {
      await ledger.refetch()
    },
    loading: ledger.loading,
  })

  if (!site.collector_enabled) {
    return (
      <div className="rounded-lg border border-warning/30 bg-warning/5 p-3">
        <div className="flex flex-col gap-2 sm:flex-row sm:items-center sm:justify-between">
          <div>
            <p className="text-sm font-semibold text-foreground">{site.name}</p>
          <p className="mt-1 text-xs text-muted-foreground">采集器未启用，暂无法同步总账。</p>
          </div>
          <Badge variant="outline" className="w-fit border-warning/30 text-warning">未启用</Badge>
        </div>
      </div>
    )
  }

  if (ledger.error) {
    return (
      <div className="rounded-lg border border-danger/30 bg-danger/5 p-3">
        <div className="flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between">
          <div className="min-w-0">
            <p className="text-sm font-semibold text-foreground">{site.name}</p>
            <details className="mt-1 min-w-0 text-xs text-danger">
              <summary className="cursor-pointer truncate" title={ledger.error}>读取异常：查看详细错误</summary>
              <p className="mt-1 max-h-24 overflow-auto break-words leading-5 text-danger/90">{ledger.error}</p>
            </details>
          </div>
          <Button variant="outline" size="sm" className="w-fit gap-1.5" onClick={ledger.refetch}>
            <RefreshCw className="size-3.5" />
            重试
          </Button>
        </div>
      </div>
    )
  }

  const data = ledger.data
  const items = data?.items ?? []
  const activeItems = items.filter((item) => !item.disabled && !item.deleted)
  const disabledItems = items.filter((item) => item.disabled || item.deleted)

  return (
    <section className="rounded-lg border border-border bg-background p-3 shadow-sm">
      <div className="flex flex-col gap-3 lg:flex-row lg:items-start lg:justify-between">
        <div className="min-w-0">
          <div className="flex min-w-0 flex-wrap items-center gap-2">
            <p className="truncate text-sm font-semibold text-foreground">{site.name}</p>
            <Badge variant="outline" className="border-border bg-muted/30 text-[0.75rem] text-muted-foreground">
              {accountPoolTypeLabel(site)}
            </Badge>
            <Badge variant="outline" className={data?.source?.connected ? "border-success/30 text-success" : "border-warning/30 text-warning"}>
              {ledger.loading && !data ? "读取中" : data?.source?.connected ? "已同步" : "待同步"}
            </Badge>
          </div>
          <p className="mt-1 truncate text-xs text-muted-foreground">
            {site.collector_url || site.url}
          </p>
        </div>
        <div className="flex shrink-0 items-center gap-2">
          <span className="text-xs text-muted-foreground">{relativeTime(data?.generated_at || site.updated_at)} 刷新</span>
          <RefreshActionButton refreshing={refreshing} onClick={() => void triggerRefresh()} />
        </div>
      </div>

      {data?.summary ? (
        <div className="mt-3 grid grid-cols-2 gap-2 md:grid-cols-3 xl:grid-cols-6">
          <LedgerMetric label="账号" value={`${data.summary.active_accounts ?? 0}/${data.summary.total_accounts ?? 0}`} />
          <LedgerMetric label="请求" value={formatCompactNumber(data.summary.total_requests ?? 0)} />
          <LedgerMetric label="成功/失败" value={`${formatCompactNumber(data.summary.success_requests ?? 0)}/${formatCompactNumber(data.summary.failure_requests ?? 0)}`} tone={(data.summary.failure_requests ?? 0) > 0 ? "warning" : "success"} />
          <LedgerMetric label="总 Token" value={formatCompactNumber(data.summary.total_tokens ?? 0)} />
          <LedgerMetric label="缓存 Token" value={formatCompactNumber(data.summary.cached_tokens ?? 0)} />
          <LedgerMetric
            label="扣费请求"
            value={data.summary.gateway_billing_error ? "待核" : formatCompactNumber(data.summary.gateway_requests ?? 0)}
            tone={(data.summary.gateway_requests ?? 0) > 0 ? "success" : "brand"}
          />
        </div>
      ) : null}
      {data?.summary?.gateway_source || data?.summary?.gateway_billing_error || data?.source?.error ? (
        <div className="mt-2 flex flex-wrap items-center gap-2 rounded-lg border border-border bg-muted/10 px-3 py-2 text-xs text-muted-foreground">
          {data?.summary?.gateway_source ? (
            <>
              <Badge variant="outline" className="border-success/30 text-success">
                来源 {data.summary.gateway_source.toUpperCase()}
              </Badge>
              <span>今日客户扣费 {money(data.summary.gateway_billed_cost, { precise: true })}</span>
              <span>匹配 {data.summary.gateway_account_count || 0} 个{data.summary.gateway_range_only ? "渠道" : "账号"}</span>
              {data.summary.gateway_account_names?.length ? (
                <span className="truncate">账号 {data.summary.gateway_account_names.join(" / ")}</span>
              ) : null}
              {data.summary.gateway_matched_base_url ? (
                <span className="truncate">入口 {data.summary.gateway_matched_base_url}</span>
              ) : null}
            </>
          ) : null}
          {data?.summary?.gateway_billing_error ? (
            <details className="min-w-0 max-w-full text-warning">
              <summary className="cursor-pointer truncate" title={data.summary.gateway_billing_error}>扣费读取异常：查看详细错误</summary>
              <p className="mt-1 max-h-20 overflow-auto break-words leading-5">{data.summary.gateway_billing_error}</p>
            </details>
          ) : null}
          {data?.source?.error ? (
            <details className="min-w-0 max-w-full text-warning">
              <summary className="cursor-pointer truncate" title={data.source.error}>账号采集异常：查看详细错误</summary>
              <p className="mt-1 max-h-20 overflow-auto break-words leading-5">{data.source.error}</p>
            </details>
          ) : null}
        </div>
      ) : null}

      {ledger.loading && !data ? (
        <div className="mt-3 rounded-lg border border-dashed border-border px-4 py-8 text-center text-sm text-muted-foreground">
          同步总账中...
        </div>
      ) : items.length === 0 ? (
        <div className="mt-3 rounded-lg border border-dashed border-border px-4 py-8 text-center text-sm text-muted-foreground">
          暂时没有账号聚合数据
        </div>
      ) : (
        <div className="mt-3 space-y-3">
          <LedgerAccountGroup title="启用账号" items={activeItems} />
          {disabledItems.length > 0 ? (
            <details className="rounded-lg border border-border bg-muted/10 p-3">
              <summary className="cursor-pointer select-none text-sm font-semibold text-muted-foreground">
                已关闭 / 删除账号 · {disabledItems.length} 个
              </summary>
              <div className="mt-3">
                <LedgerAccountGroup items={disabledItems} compact />
              </div>
            </details>
          ) : null}
        </div>
      )}
    </section>
  )
}

export function LedgerAccountGroup({
  title,
  items,
  compact = false,
}: {
  title?: string
  items: OwnedPoolAccountLedgerItem[]
  compact?: boolean
}) {
  if (items.length === 0) return null
  return (
    <div className="space-y-2">
      {title ? (
        <div className="flex items-center justify-between gap-2">
          <p className="text-sm font-semibold text-foreground">{title}</p>
          <Badge variant="outline" className="border-border bg-muted/30 text-xs text-muted-foreground">{items.length} 个</Badge>
        </div>
      ) : null}
      <div className={cn("grid grid-cols-1 gap-2", compact ? "xl:grid-cols-2" : "2xl:grid-cols-2")}>
        {items.map((item) => (
          <LedgerAccountCard
            key={item.id}
            item={item}
          />
        ))}
      </div>
    </div>
  )
}

export function LedgerAccountCard({
  item,
}: {
  item: OwnedPoolAccountLedgerItem
}) {
  const errorRate = item.total_requests > 0 ? (item.failure_requests / item.total_requests) * 100 : 0

  return (
    <div className={cn("rounded-lg border bg-muted/10 p-3", item.disabled || item.deleted ? "border-border opacity-75" : "border-border")}>
      <div className="flex flex-col gap-2 lg:flex-row lg:items-start lg:justify-between">
        <div className="min-w-0">
          <div className="flex min-w-0 flex-wrap items-center gap-1.5">
            <p className="max-w-[22rem] truncate text-sm font-semibold text-foreground" title={item.name}>{item.name}</p>
            <Badge variant="outline" className="border-border bg-background px-1.5 py-0 text-[0.75rem] text-muted-foreground">
              {item.account_kind || "oauth"}
            </Badge>
            {item.plan_type ? (
              <Badge variant="outline" className="border-brand/25 bg-brand/10 px-1.5 py-0 text-[0.75rem] text-brand">
                {item.plan_type}
              </Badge>
            ) : null}
            {item.disabled || item.deleted ? (
              <Badge variant="outline" className="border-warning/30 bg-warning/10 px-1.5 py-0 text-[0.75rem] text-warning">
                {item.deleted ? "已删除" : "已关闭"}
              </Badge>
            ) : null}
          </div>
          <p className="mt-1 truncate text-[0.75rem] text-muted-foreground" title={item.file_name || item.id}>
            {item.file_name || item.id}
          </p>
        </div>
        <div className="grid grid-cols-4 gap-1.5 lg:w-[24rem]">
          <LedgerMiniMetric label="请求" value={formatCompactNumber(item.total_requests)} />
          <LedgerMiniMetric label="成功" value={formatCompactNumber(item.success_requests)} tone="success" />
          <LedgerMiniMetric label="错误" value={formatCompactNumber(item.failure_requests)} tone={item.failure_requests > 0 ? "warning" : "success"} />
          <LedgerMiniMetric label="错误率" value={formatPercent(errorRate)} tone={errorRate > 10 ? "danger" : errorRate > 0 ? "warning" : "success"} />
        </div>
      </div>

      <div className="mt-3 grid grid-cols-2 gap-1.5 md:grid-cols-4">
        <LedgerMiniMetric label="输入" value={formatCompactNumber(item.input_tokens)} />
        <LedgerMiniMetric label="输出" value={formatCompactNumber(item.output_tokens)} />
        <LedgerMiniMetric label="推理" value={formatCompactNumber(item.reasoning_tokens)} />
        <LedgerMiniMetric label="缓存" value={formatCompactNumber(item.cached_tokens)} />
      </div>

      <div className="mt-2 flex flex-wrap gap-1.5 text-[0.75rem] text-muted-foreground">
        {item.gateway_billing_allocated ? (
          <span className="rounded bg-background px-1.5 py-0.5">扣费按{item.gateway_billing_basis || "用量"}估算</span>
        ) : null}
        <span className="rounded bg-background px-1.5 py-0.5">最近使用 {relativeTime(item.last_used_at || item.stats_updated_at)}</span>
      </div>
    </div>
  )
}

export function LedgerMetric({
  label,
  value,
  tone = "brand",
}: {
  label: string
  value: string
  tone?: "brand" | "success" | "warning" | "danger"
}) {
  const compactValue = value.length >= 10
  return (
    <div className="rounded-lg border border-border bg-muted/15 px-3 py-2">
      <p className="text-[0.75rem] text-muted-foreground">{label}</p>
      <p
        className={cn(
          "mt-1 whitespace-nowrap font-bold tabular-nums tracking-tight",
          compactValue ? "text-sm" : "text-base",
          ledgerToneClass(tone),
        )}
        title={value}
      >
        {value}
      </p>
    </div>
  )
}

export function LedgerMiniMetric({
  label,
  value,
  tone = "brand",
}: {
  label: string
  value: string
  tone?: "brand" | "success" | "warning" | "danger"
}) {
  return (
    <div className="min-w-0 rounded-md border border-border bg-background px-2 py-1.5">
      <p className="truncate text-[0.75rem] text-muted-foreground">{label}</p>
      <p className={cn("mt-0.5 truncate text-sm font-bold tabular-nums", ledgerToneClass(tone))}>{value}</p>
    </div>
  )
}

