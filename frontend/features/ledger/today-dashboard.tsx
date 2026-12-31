import { useEffect, useMemo, useState } from "react"
import { toast } from "sonner"
import { ChevronDown, RefreshCw, SlidersHorizontal } from "lucide-react"
import { UiBadge } from "@ai-design-system/react/core"
import { UiPopover } from "@ai-design-system/react/primitives"
import { Button } from "@/components/ui/button"
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card"
import { Checkbox } from "@/components/ui/checkbox"
import { RefreshActionButton } from "@/components/ui/refresh-button"
import { Segmented } from "@/components/ui/segmented"
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table"
import { apiFetch } from "@/lib/api"
import { channelTypeLabel, money, relativeTime } from "@/lib/format"
import { useOptionalOpsWorkspace } from "@/lib/ops-workspace-context"
import { useOwnedSiteAccountLedger } from "@/lib/queries"
import { cn, safeStorageGet, safeStorageSet } from "@/lib/utils"
import type {
  ChannelType,
  OHLaoBusinessAnalysisItem,
  OHLaoRateMonitorBilling,
  OwnedPoolAccountLedgerItem,
  OwnedSite,
} from "@/lib/api-types"
import {
  BusinessFinanceMetric,
  businessProfitTextClass,
  formatCompactNumber,
  formatPercent,
  isBusinessCostUnverified,
  todayMargin,
  type BillingRangeKey,
} from "@/entities/accounting"
import { ownedPoolKindLabel } from "@/entities/workspace"
import { ChannelCompareBarChart } from "@/components/charts/finance-charts"
import { UiShareBar } from "@/components/charts/kinetic"
import { setChartHighlight, useChartHighlight } from "@/lib/chart-highlight"
import { useColumnWidths } from "@/lib/use-column-widths"

export function OwnedPoolFinancePanel({
  sites,
  range,
  customStart,
  customEnd,
  rangeLabel,
  compact = false,
}: {
  sites: OwnedSite[]
  range: BillingRangeKey
  customStart: string
  customEnd: string
  rangeLabel: string
  compact?: boolean
}) {
  const [expanded, setExpanded] = useState(!compact)
  const [hasOpened, setHasOpened] = useState(!compact)

  function handleToggleExpanded() {
    setExpanded((prev) => {
      const next = !prev
      if (next) setHasOpened(true)
      return next
    })
  }

  if (compact && sites.length > 0) {
    return (
      <section
        aria-label="自建号池分析"
        className="ops-surface overflow-hidden ops-panel-radius border"
      >
        <button
          type="button"
          aria-expanded={expanded}
          onClick={handleToggleExpanded}
          className="flex w-full cursor-pointer flex-wrap items-center justify-between gap-3 px-4 py-3 text-left transition-colors hover:bg-[var(--ops-state-hover)] focus-visible:outline-none focus-visible:ring-1 focus-visible:ring-[var(--ops-state-focus)]"
        >
          <div className="min-w-0 flex-1 space-y-1">
            <div className="flex flex-wrap items-center gap-2">
              <span className="text-[13.5px] font-medium tracking-[-0.01em] text-foreground">自建号池分析</span>
              <UiBadge variant="quiet" mono>
                {rangeLabel} / {sites.length} 个号池
              </UiBadge>
              <span className="hidden text-[11.5px] text-muted-foreground md:inline">
                客户扣费、录入成本与账号备注
              </span>
            </div>
            <div className="flex flex-wrap items-center gap-x-3 gap-y-1 text-[11.5px]">
              {sites.map((site) => (
                <span key={site.id} className="inline-flex items-center gap-1.5 text-muted-foreground">
                  <span
                    className={cn(
                      "size-1.5 shrink-0 rounded-full",
                      site.collector_enabled ? "bg-success/85" : "bg-warning/85",
                    )}
                    aria-hidden="true"
                  />
                  <span className="font-medium text-foreground">{site.name}</span>
                  <span className="ops-text-2xs">{ownedPoolKindLabel(site)}</span>
                  <span
                    className={cn(
                      "font-mono ops-text-2xs",
                      site.collector_enabled ? "text-success " : "text-warning",
                    )}
                  >
                    {site.collector_enabled ? "已接入" : "未启用"}
                  </span>
                </span>
              ))}
            </div>
          </div>

          <span className="inline-flex shrink-0 items-center gap-2 text-xs font-medium text-brand">
            <span>{expanded ? "收起账号成本明细" : "展开账号成本明细（按需加载）"}</span>
            <span
              className="inline-flex size-6 items-center justify-center rounded-full border border-border/75 bg-background/70 text-foreground"
              aria-hidden="true"
            >
              <ChevronDown
                className={cn("size-3.5 transition-transform duration-[var(--ops-dur-normal)] ease-out", expanded && "rotate-180")}
              />
            </span>
          </span>
        </button>

        <div
          className="grid transition-[grid-template-rows,opacity] duration-[var(--ops-dur-normal)] ease-out"
          style={{
            gridTemplateRows: expanded ? "1fr" : "0fr",
            opacity: expanded ? 1 : 0,
          }}
          aria-hidden={!expanded}
        >
          <div className="min-h-0 overflow-hidden">
            {hasOpened ? (
              <div className="space-y-3 border-t border-border/65 p-4">
                {sites.map((site) => (
                  <OwnedPoolFinanceSiteCard
                    key={site.id}
                    site={site}
                    range={range}
                    customStart={customStart}
                    customEnd={customEnd}
                  />
                ))}
              </div>
            ) : null}
          </div>
        </div>
      </section>
    )
  }

  return (
    <Card className="ops-panel-radius border border-border/80 bg-card shadow-none">
      <CardHeader className="flex flex-row items-center justify-between gap-2 border-b border-border/65 px-4 py-3">
        <div className="flex min-w-0 items-baseline gap-2.5">
          <CardTitle className="shrink-0 text-[13px] font-medium tracking-[-0.01em] text-foreground">自建号池分析</CardTitle>
          <span className="hidden truncate ops-text-2xs text-muted-foreground sm:inline">客户扣费、录入成本与账号备注</span>
        </div>
        <span className="shrink-0 font-mono ops-text-2xs text-muted-foreground tabular-nums">
          {rangeLabel} / {sites.length} 个号池
        </span>
      </CardHeader>
      <CardContent className="p-4">
        {sites.length === 0 ? (
          <div className="ops-radius border border-dashed border-border px-6 py-8 text-center text-sm text-muted-foreground">
            还没有配置启用的上游号池
          </div>
        ) : compact ? (
          <div className="space-y-3">
            <div className="flex flex-wrap gap-2">
              {sites.map((site) => (
                <div key={site.id} className="flex min-w-52 flex-1 items-center justify-between gap-3 ops-radius border border-border/70 bg-muted/20 px-3 py-2.5">
                  <div className="min-w-0">
                    <p className="truncate text-[13px] font-medium text-foreground">{site.name}</p>
                    <p className="mt-0.5 ops-text-2xs text-muted-foreground">{ownedPoolKindLabel(site)}</p>
                  </div>
                  <span className="inline-flex shrink-0 items-center gap-1.5 text-[11.5px] font-medium text-muted-foreground">
                    <span
                      className={cn(
                        "size-1.5 rounded-full",
                        site.collector_enabled ? "bg-success/80" : "bg-warning/80",
                      )}
                      aria-hidden="true"
                    />
                    {site.collector_enabled ? "已接入" : "未启用"}
                  </span>
                </div>
              ))}
            </div>
            <div className="ops-radius border border-border/70 bg-background/50 px-3 py-2">
              <button
                type="button"
                aria-expanded={expanded}
                onClick={() => setExpanded((prev) => !prev)}
                className="flex w-full items-center justify-between text-left text-xs font-medium text-muted-foreground hover:text-foreground"
              >
                <span>{expanded ? "收起账号成本明细" : "展开账号成本明细（按需加载）"}</span>
                <span>{expanded ? "−" : "+"}</span>
              </button>
              {expanded ? (
                <div className="mt-3 space-y-3">
                  {sites.map((site) => (
                    <OwnedPoolFinanceSiteCard
                      key={site.id}
                      site={site}
                      range={range}
                      customStart={customStart}
                      customEnd={customEnd}
                    />
                  ))}
                </div>
              ) : null}
            </div>
          </div>
        ) : (
          <div className="space-y-3">
            {sites.map((site) => (
              <OwnedPoolFinanceSiteCard
                key={site.id}
                site={site}
                range={range}
                customStart={customStart}
                customEnd={customEnd}
              />
            ))}
          </div>
        )}
      </CardContent>
    </Card>
  )
}

export function OwnedPoolFinanceSiteCard({
  site,
  range,
  customStart,
  customEnd,
}: {
  site: OwnedSite
  range: BillingRangeKey
  customStart: string
  customEnd: string
}) {
  const workspace = useOptionalOpsWorkspace()
  const ledger = useOwnedSiteAccountLedger(site.id, site.collector_enabled, range, range === "custom" ? customStart : undefined, range === "custom" ? customEnd : undefined, workspace?.selectedInstanceID)
  const [savingID, setSavingID] = useState<string | null>(null)

  async function saveCost(item: OwnedPoolAccountLedgerItem, manualCost: number, note: string) {
    setSavingID(item.id)
    try {
      await apiFetch(`/owned-sites/${site.id}/account-ledger-cost`, {
        method: "PATCH",
        body: JSON.stringify({
          account_id: item.id,
          account_name: item.name,
          account_kind: item.account_kind,
          manual_cost: Number.isFinite(manualCost) ? manualCost : 0,
          currency: item.currency || "USD",
          note,
        }),
      })
      toast.success("自建号池成本已保存")
      ledger.refetch()
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "保存失败")
    } finally {
      setSavingID(null)
    }
  }

  if (!site.collector_enabled) {
    return (
      <div className="ops-panel-radius border border-warning/30 bg-warning/5 p-4">
        <div className="flex items-center justify-between gap-3">
          <div>
            <p className="text-sm font-semibold">{site.name}</p>
            <p className="mt-1 text-xs text-muted-foreground">采集器未启用，暂无法同步明细。</p>
          </div>
          <UiBadge variant="dot" tone="warning">未启用</UiBadge>
        </div>
      </div>
    )
  }

  if (ledger.error) {
    return (
      <div className="ops-panel-radius border border-danger/30 bg-danger/5 p-4">
        <div className="flex items-center justify-between gap-3">
          <div className="min-w-0">
            <p className="text-sm font-semibold">{site.name}</p>
            <p className="mt-1 break-words text-xs text-danger">{ledger.error}</p>
          </div>
          <Button variant="outline" size="sm" className="h-8 gap-1.5" onClick={ledger.refetch}>
            <RefreshCw className="size-3.5" />
            重试
          </Button>
        </div>
      </div>
    )
  }

  const data = ledger.data
  const items = (data?.items ?? []).slice().sort((a, b) => {
    if (a.deleted !== b.deleted) return a.deleted ? 1 : -1
    if (a.disabled !== b.disabled) return a.disabled ? 1 : -1
    const aMoney = (a.gateway_billed_cost || 0) + (a.manual_cost || 0)
    const bMoney = (b.gateway_billed_cost || 0) + (b.manual_cost || 0)
    if (aMoney !== bMoney) return bMoney - aMoney
    return b.total_requests - a.total_requests
  })
  const sourceError = data?.source?.error
  const verified = Boolean(data?.summary?.gateway_source && !data.summary.gateway_billing_error)
  const rangeOnly = data?.summary?.gateway_range_only
  const canCompare = verified && !rangeOnly && !workspace?.isDual
  const summaryManualCost = data?.summary?.manual_cost ?? 0
  const summaryGatewayBilledCost = data?.summary?.gateway_billed_cost ?? 0
  const summaryGatewayTotalBilledCost = data?.summary?.gateway_total_billed_cost ?? summaryGatewayBilledCost
  const summaryGatewayTotalRequests = data?.summary?.gateway_total_requests ?? data?.summary?.gateway_requests ?? 0
  const summaryRecoveryRate = summaryManualCost > 0 ? summaryGatewayTotalBilledCost / summaryManualCost : null
  const summaryRecoveryHint = summaryManualCost > 0
    ? `已回 ${money(summaryGatewayTotalBilledCost, { precise: true })} / 成本 ${money(summaryManualCost, { precise: true })}`
    : "录入成本后计算"
  const summaryRecoveryTone = summaryRecoveryRate == null
    ? "muted"
    : summaryRecoveryRate >= 1
      ? "success"
      : summaryGatewayTotalBilledCost > 0
        ? "warning"
        : "muted"

  return (
    <section className="ops-panel-radius border border-border bg-background p-3 shadow-sm">
      <div className="flex flex-col gap-3 lg:flex-row lg:items-start lg:justify-between">
        <div className="min-w-0">
          <div className="flex flex-wrap items-center gap-2">
            <p className="truncate text-sm font-semibold text-foreground">{site.name}</p>
            <UiBadge variant="quiet">
              {ownedPoolKindLabel(site)}
            </UiBadge>
            <UiBadge variant="dot" tone={data?.source?.connected ? "success" : "warning"}>
              {ledger.loading && !data ? "读取中" : data?.source?.connected ? "已同步" : "待同步"}
            </UiBadge>
          </div>
          <p className="mt-1 truncate text-xs text-muted-foreground">{site.collector_url || site.url}</p>
        </div>
        <RefreshActionButton refreshing={ledger.loading || ledger.fetching} onClick={ledger.refetch} />
      </div>

      {data ? (
        <div className="mt-3 grid grid-cols-2 gap-2 lg:grid-cols-4">
          <BusinessFinanceMetric label="区间客户扣费" value={verified ? money(summaryGatewayBilledCost, { precise: true }) : "待核"} hint={verified ? `${formatCompactNumber(data.summary.gateway_requests)} 次客户请求` : "请核对主站和关联"} tone="brand" />
          {!canCompare ? (
            <BusinessFinanceMetric label="号池录入成本" value={summaryManualCost ? money(summaryManualCost) : "—"} hint="全池成本，未分站" />
          ) : (
            <BusinessFinanceMetric label="回本进度" value={formatPercent(summaryRecoveryRate)} hint={`${summaryRecoveryHint} · 累计 ${formatCompactNumber(summaryGatewayTotalRequests)} 次`} tone={summaryRecoveryTone} />
          )}
          <BusinessFinanceMetric label="账号" value={`${data.summary?.active_accounts ?? 0}/${data.summary?.total_accounts ?? 0}`} hint="启用 / 总数" />
          <BusinessFinanceMetric label="Token" value={formatCompactNumber(data.summary?.total_tokens ?? 0)} hint={`缓存 ${formatCompactNumber(data.summary?.cached_tokens ?? 0)}`} />
        </div>
      ) : null}

      {data?.summary?.gateway_source || data?.summary?.gateway_billing_error || sourceError ? (
        <div className="mt-2 flex flex-wrap items-center gap-2 rounded-lg border border-border bg-muted/10 px-3 py-2 text-xs text-muted-foreground">
          {data.summary?.gateway_source ? (
            <>
          <UiBadge variant="compound" tone="success" mono prefix="来源">{data.summary.gateway_source.toUpperCase()}</UiBadge>
              <span>匹配 {data.summary?.gateway_account_count || 0} 个{rangeOnly ? "渠道" : "账号"}</span>
              {data.summary?.gateway_account_names?.length ? <span className="truncate">{rangeOnly ? "渠道" : "账号"} {data.summary.gateway_account_names.join(" / ")}</span> : null}
            </>
          ) : null}
          {data.summary?.gateway_billing_error ? <span className="text-warning">扣费读取失败：{data.summary.gateway_billing_error}</span> : null}
          {sourceError ? <span className="text-warning">账号采集异常：{sourceError}</span> : null}
        </div>
      ) : null}

      {ledger.loading && !data ? (
        <div className="mt-3 rounded-lg border border-dashed border-border px-4 py-8 text-center text-sm text-muted-foreground">
          正在同步自建号池扣费...
        </div>
      ) : items.length > 0 ? (
        <OwnedPoolFinanceAccountTable
          items={items}
          canCompare={canCompare}
          savingID={savingID}
          onSave={saveCost}
        />
      ) : (
        <div className="mt-3 rounded-lg border border-dashed border-border px-4 py-8 text-center text-sm text-muted-foreground">
        暂无账号扣费明细
        </div>
      )}
    </section>
  )
}

export function OwnedPoolFinanceAccountTable({
  canCompare,
  items,
  savingID,
  onSave,
}: {
  canCompare?: boolean
  items: OwnedPoolAccountLedgerItem[]
  savingID: string | null
  onSave: (item: OwnedPoolAccountLedgerItem, manualCost: number, note: string) => void
}) {
  const activeCount = items.filter((item) => !item.disabled && !item.deleted).length
  const disabledCount = items.filter((item) => item.disabled && !item.deleted).length
  const deletedCount = items.filter((item) => item.deleted).length

  return (
    <div className="mt-3 rounded-lg border border-border bg-muted/10">
      <div className="flex flex-wrap items-center justify-between gap-2 border-b border-border/70 px-3 py-2">
        <div>
          <p className="text-sm font-semibold">账号总账 · {items.length} 个</p>
          <p className="mt-0.5 text-xs text-muted-foreground">扣费、利润、Token、录入成本。</p>
        </div>
        <div className="flex flex-wrap items-center gap-1.5">
          <UiBadge variant="compound" tone="success" mono prefix="启用">{activeCount}</UiBadge>
          {disabledCount > 0 ? <UiBadge variant="compound" tone="warning" mono prefix="关闭">{disabledCount}</UiBadge> : null}
          {deletedCount > 0 ? <UiBadge variant="compound" tone="neutral" mono prefix="删除">{deletedCount}</UiBadge> : null}
        </div>
      </div>
      <div className="max-h-[560px] overflow-auto">
        <Table className="min-w-[1280px]">
          <TableHeader className="sticky top-0 z-10 bg-card/98">
            <TableRow className="border-border/70 hover:bg-transparent">
              <TableHead className="w-[90px] pl-3">状态</TableHead>
              <TableHead className="min-w-[260px]">账号</TableHead>
              <TableHead className="text-right">客户扣费</TableHead>
              <TableHead className="text-right">估算利润</TableHead>
              <TableHead className="text-right">成功 / 失败</TableHead>
              <TableHead className="min-w-[220px]">Token</TableHead>
              <TableHead className="min-w-[150px]">使用时间</TableHead>
              <TableHead className="w-[120px]">录入成本</TableHead>
              <TableHead className="min-w-[220px]">成本备注</TableHead>
              <TableHead className="w-[96px] text-right pr-3">操作</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {items.map((item) => (
              <OwnedPoolFinanceAccountRow
                key={item.id}
                item={item}
                canCompare={canCompare}
                saving={savingID === item.id}
                onSave={onSave}
              />
            ))}
          </TableBody>
        </Table>
      </div>
    </div>
  )
}

export function OwnedPoolFinanceAccountRow({
  canCompare,
  item,
  saving,
  onSave,
}: {
  canCompare?: boolean
  item: OwnedPoolAccountLedgerItem
  saving: boolean
  onSave: (item: OwnedPoolAccountLedgerItem, manualCost: number, note: string) => void
}) {
  const [costText, setCostText] = useState(item.manual_cost ? String(item.manual_cost) : "")
  const [note, setNote] = useState(item.note ?? "")
  const manualCost = Number.parseFloat(costText || "0")

  useEffect(() => {
    setCostText(item.manual_cost ? String(item.manual_cost) : "")
    setNote(item.note ?? "")
  }, [item.id, item.manual_cost, item.note])

  const status = item.deleted ? "已删除" : item.disabled ? "已关闭" : "启用"
  const statusTone = item.deleted ? "neutral" : item.disabled ? "warning" : "success"
  const profit = canCompare && item.gateway_billing_allocated && item.manual_cost > 0 ? item.gateway_billed_cost - item.manual_cost : null

  return (
    <TableRow className={cn("border-border/60 hover:bg-[var(--ops-state-hover)]", item.deleted ? "bg-muted/25 text-muted-foreground" : item.disabled ? "bg-warning/5" : "")}>
      <TableCell className="pl-3 align-top">
        <UiBadge variant="dot" tone={statusTone}>
          {status}
        </UiBadge>
      </TableCell>
      <TableCell className="align-top">
        <div className="min-w-0">
          <div className="flex flex-wrap items-center gap-1.5">
            <p className="max-w-[240px] truncate text-sm font-medium" title={item.display_name || item.name}>{item.display_name || item.name}</p>
            <UiBadge variant="quiet">
              {item.account_kind || "oauth"}
            </UiBadge>
            {item.provider ? (
              <UiBadge variant="quiet">
                {item.provider}
              </UiBadge>
            ) : null}
            {item.plan_type ? (
              <UiBadge variant="quiet" tone="accent">
                {item.plan_type}
              </UiBadge>
            ) : null}
          </div>
          <p className="mt-1 max-w-[320px] truncate text-xs text-muted-foreground" title={item.file_name || item.id}>
            {item.file_name || item.id}
          </p>
        </div>
      </TableCell>
      <TableCell className="whitespace-nowrap text-right align-top font-mono text-xs font-semibold tabular-nums text-brand">
        {item.gateway_billing_allocated ? money(item.gateway_billed_cost, { precise: true }) : "—"}
        {item.gateway_billing_allocated ? <p className="mt-0.5 text-xs font-normal text-muted-foreground">估算 · {item.gateway_billing_basis || "分摊"}</p> : null}
      </TableCell>
      <TableCell className={cn("whitespace-nowrap text-right align-top font-mono text-xs font-semibold tabular-nums", profit == null ? "text-muted-foreground" : businessProfitTextClass(profit))}>
        {profit == null ? "—" : money(profit, { precise: true })}
      </TableCell>
      <TableCell className="whitespace-nowrap text-right align-top font-mono text-xs tabular-nums">
        {formatCompactNumber(item.success_requests)} / {formatCompactNumber(item.failure_requests)}
      </TableCell>
      <TableCell className="align-top">
        <div className="grid grid-cols-4 gap-1 text-xs">
          <LedgerTokenStat label="总" value={item.total_tokens} />
          <LedgerTokenStat label="入" value={item.input_tokens} />
          <LedgerTokenStat label="出" value={item.output_tokens} />
          <LedgerTokenStat label="缓存" value={item.cached_tokens} />
        </div>
        {item.reasoning_tokens > 0 ? <p className="mt-1 text-xs text-muted-foreground">推理 {formatCompactNumber(item.reasoning_tokens)}</p> : null}
      </TableCell>
      <TableCell className="align-top text-xs text-muted-foreground">
        <p title={item.last_used_at}>末次 {relativeTime(item.last_used_at)}</p>
        <p className="mt-0.5" title={item.stats_updated_at || item.first_used_at}>
          更新 {relativeTime(item.stats_updated_at || item.first_used_at)}
        </p>
      </TableCell>
      <TableCell className="align-top">
        <input
          value={costText}
          inputMode="decimal"
          placeholder="$0"
          className="h-8 w-full rounded-md border border-input bg-background px-2 text-sm outline-none ring-offset-background transition focus-visible:ring-2 focus-visible:ring-[var(--ops-state-focus)]"
          onChange={(event) => setCostText(event.target.value)}
        />
      </TableCell>
      <TableCell className="align-top">
        <input
          value={note}
          placeholder="批次 / 采购来源 / 有效期"
          className="h-8 w-full rounded-md border border-input bg-background px-2 text-sm outline-none ring-offset-background transition focus-visible:ring-2 focus-visible:ring-[var(--ops-state-focus)]"
          onChange={(event) => setNote(event.target.value)}
        />
      </TableCell>
      <TableCell className="pr-3 text-right align-top">
        <Button
          variant="outline"
          size="sm"
          className="h-8 gap-1.5"
          disabled={saving}
          onClick={() => onSave(item, Number.isFinite(manualCost) ? manualCost : 0, note)}
        >
          <RefreshCw className={cn("size-3.5", saving ? "animate-spin" : "")} />
          保存
        </Button>
      </TableCell>
    </TableRow>
  )
}

export function LedgerTokenStat({ label, value }: { label: string; value: number }) {
  return (
    <span className="rounded-md border border-border/70 bg-background/70 px-1.5 py-1">
      <span className="text-muted-foreground">{label}</span>
      <span className="ml-1 font-mono font-semibold tabular-nums">{formatCompactNumber(value)}</span>
    </span>
  )
}

type TodayChannelStatusFilter = "all" | "inverted" | "unverified"
type TodayOptionalColId = "actual" | "rate" | "admin"

const TODAY_TABLE_COLS_STORAGE_KEY = "ohlao.today-channels.hidden-cols.v1"
const TODAY_OPTIONAL_COLS: ReadonlyArray<{ id: TodayOptionalColId; label: string }> = [
  { id: "actual", label: "渠道扣款" },
  { id: "rate", label: "预估毛利率" },
  { id: "admin", label: "管理员使用" },
]

function readHiddenTodayCols(): TodayOptionalColId[] {
  const raw = safeStorageGet(TODAY_TABLE_COLS_STORAGE_KEY)
  if (!raw) return []
  try {
    const parsed = JSON.parse(raw)
    if (!Array.isArray(parsed)) return []
    const valid = new Set<string>(TODAY_OPTIONAL_COLS.map((c) => c.id))
    return parsed.filter((item): item is TodayOptionalColId => typeof item === "string" && valid.has(item))
  } catch {
    return []
  }
}

export function TodayOperationsDashboard({
  businessChannels,
  billing,
  ownedPoolSites,
  loading,
  collectingChannelID,
  onRecollect,
}: {
  businessChannels: OHLaoBusinessAnalysisItem[]
  billing?: OHLaoRateMonitorBilling
  ownedPoolSites: OwnedSite[]
  loading: boolean
  collectingChannelID: number | null
  onRecollect: (item: OHLaoBusinessAnalysisItem) => void
}) {
  const rows = useMemo(
    () =>
      (Array.isArray(businessChannels) ? businessChannels : [])
        .filter((item) => item.requests > 0 || item.billed_cost > 0 || item.actual_cost > 0 || (item.internal_billed_cost ?? 0) > 0)
        .sort((a, b) => b.billed_cost - a.billed_cost || b.actual_cost - a.actual_cost),
    [businessChannels],
  )
  const channelCustomerBilled = rows.reduce((sum, item) => sum + item.billed_cost, 0)
  const customerIncome = billing?.today_user_billed_cost ?? channelCustomerBilled
  const administratorBilled = billing?.today_internal_billed_cost
    ?? rows.reduce((sum, item) => sum + (item.internal_billed_cost ?? 0), 0)
  const usageTotal = customerIncome + administratorBilled
  const { costNotice } = todayMargin(billing, businessChannels)
  const invertedCount = rows.filter((item) => !isBusinessCostUnverified(item) && item.actual_cost > item.billed_cost + 0.000001).length
  const unverifiedCount = rows.filter((item) => isBusinessCostUnverified(item)).length
  const issueCount = invertedCount + unverifiedCount
  const highlightedChannel = useChartHighlight()
  const { widths: colWidths, startResize, resetWidths } = useColumnWidths("today-channels", {
    channel: 240, billed: 140, actual: 140, rate: 130, admin: 140, status: 170,
  })
  const [statusFilter, setStatusFilter] = useState<TodayChannelStatusFilter>("all")
  const [hiddenCols, setHiddenCols] = useState<TodayOptionalColId[]>(readHiddenTodayCols)

  const toggleOptionalCol = (colId: TodayOptionalColId) => {
    setHiddenCols((prev) => {
      const next = prev.includes(colId) ? prev.filter((id) => id !== colId) : [...prev, colId]
      safeStorageSet(TODAY_TABLE_COLS_STORAGE_KEY, JSON.stringify(next))
      return next
    })
  }

  const showActualCol = !hiddenCols.includes("actual")
  const showRateCol = !hiddenCols.includes("rate")
  const showAdminCol = !hiddenCols.includes("admin")

  const filteredRows = useMemo(() => {
    if (statusFilter === "all") return rows
    if (statusFilter === "inverted") {
      return rows.filter((item) => !isBusinessCostUnverified(item) && item.actual_cost > item.billed_cost + 0.000001)
    }
    return rows.filter((item) => isBusinessCostUnverified(item))
  }, [rows, statusFilter])

  const visibleCols = useMemo(() => {
    const cols: Array<{ key: "channel" | "billed" | "actual" | "rate" | "admin" | "status"; label: string; align: string }> = [
      { key: "channel", label: "渠道", align: "pl-4 text-left" },
      { key: "billed", label: "客户扣费", align: "text-right" },
    ]
    if (showActualCol) cols.push({ key: "actual", label: "渠道扣款", align: "text-right" })
    if (showRateCol) cols.push({ key: "rate", label: "预估毛利率", align: "text-right" })
    if (showAdminCol) cols.push({ key: "admin", label: "管理员使用", align: "text-right" })
    cols.push({ key: "status", label: "状态", align: "pr-4 text-right" })
    return cols
  }, [showActualCol, showRateCol, showAdminCol])

  return (
    <div className="space-y-3.5">

      <div className="ops-analysis-charts grid grid-cols-1 items-stretch gap-3 lg:grid-cols-12">
        <div className="ops-channel-compare flex min-w-0 lg:col-span-7 [&>*]:h-full [&>*]:w-full">
          <ChannelCompareBarChart
            title="今日渠道收支对比"
            subtitle="条=扣费 · 刻度=扣款 · 尾段=毛利"
            badgeText={rows.length > 0 ? `Top ${Math.min(rows.length, 6)}` : undefined}
            mode="income_vs_cost"
            primaryLabel="客户扣费"
            secondaryLabel="渠道扣款"
            data={rows.map((item) => {
              const billed = Number.isFinite(item.billed_cost) ? item.billed_cost : 0
              const actual = Number.isFinite(item.actual_cost) ? item.actual_cost : 0
              const margin = billed - actual
              const issue = isBusinessCostUnverified(item)
              const inverted = !issue && actual > billed + 0.000001
              const typeName = channelTypeLabel(item.channel_type as ChannelType)
              const cleanName = item.channel_name || `渠道 #${item.channel_id}`
              const statusNote = item.cost_coverage_incomplete
                ? "上游账单采集未齐，建议补采核对"
                : item.cost_disputed
                  ? "账目存在偏差，待复核"
                  : inverted
                    ? `上游扣款高于客户扣费，倒挂 ${money(Math.abs(margin))}`
                    : cleanName.toLowerCase().includes(typeName.toLowerCase())
                      ? "正向毛利运行平稳"
                      : `${typeName} · 正向毛利运行平稳`
              return {
                name: item.channel_name || `渠道 #${item.channel_id}`,
                primary: Number(billed.toFixed(4)),
                secondary: Number(actual.toFixed(4)),
                margin: Number(margin.toFixed(4)),
                profitRate: !issue && billed > 0 ? margin / billed : null,
                // 待核定状态传到底层图表（issue #46），标签与下方表格状态一致
                unverified: issue,
                unverifiedLabel: item.cost_coverage_incomplete
                  ? "待采完整"
                  : item.cost_disputed
                    ? "成本待核对"
                    : "待归因",
                detailNote: statusNote,
                detailMeta: `${item.requests.toLocaleString()} 请求`,
                action:
                  item.cost_coverage_incomplete && item.channel_id > 0 ? (
                    <Button
                      type="button"
                      size="sm"
                      variant="outline"
                      className="h-6 gap-1 px-2 ops-text-2xs"
                      disabled={collectingChannelID != null}
                      onClick={(e) => {
                        e.stopPropagation()
                        onRecollect(item)
                      }}
                    >
                      <RefreshCw className={cn("size-3", collectingChannelID === item.channel_id && "animate-spin")} />
                      {collectingChannelID === item.channel_id ? "采集中" : "重新采集"}
                    </Button>
                  ) : undefined,
              }
            })}
            emptyText={loading ? "正在采集今日渠道对比数据…" : "今日暂无活跃渠道收支数据"}
          />
        </div>
        <div className="ops-usage-share flex min-w-0 lg:col-span-5 [&>*]:h-full [&>*]:w-full">
          <UiShareBar
            title="今日用量分布"
            subtitle="客户按量扣费与管理员用量，客户订阅另计"
            highlightLabel="管理员占比"
            highlightValue={usageTotal > 0 ? formatPercent(administratorBilled / usageTotal) : "—"}
            highlightTone="brand"
            categories={[
              { name: "客户按量扣费", value: customerIncome, color: "var(--brand)" },
              { name: "管理员用量", value: administratorBilled, color: "var(--chart-3)" },
            ]}
            dotMatrixLabel={rows.length > 0 ? `渠道健康：${rows.length - issueCount} 正常 / ${issueCount} 关注` : undefined}
            dotMatrix={
              rows.length > 0
                ? rows
                    .slice(0, 24)
                    .map((item): "success" | "warning" | "danger" => {
                      if (isBusinessCostUnverified(item)) return "warning"
                      if (item.actual_cost > item.billed_cost + 0.000001) return "danger"
                      return "success"
                    })
                    .sort((a, b) => {
                      const order = { success: 0, warning: 1, danger: 2 }
                      return order[a] - order[b]
                    })
                : undefined
            }
          />
        </div>
      </div>

      <div className="overflow-hidden ops-panel-radius border border-border/80 bg-card">
        <div className="flex flex-wrap items-center justify-between gap-2 border-b border-border/65 px-4 py-2.5">
          <div className="flex flex-wrap items-center gap-2">
            <span className="text-[13px] font-medium text-foreground">今日渠道收支明细</span>
            <Segmented<TodayChannelStatusFilter>
              ariaLabel="今日渠道状态筛选"
              value={statusFilter}
              onValueChange={setStatusFilter}
              options={[
                { value: "all", label: "全部", count: rows.length },
                { value: "inverted", label: "倒挂", count: invertedCount, alert: true },
                { value: "unverified", label: "待核", count: unverifiedCount },
              ]}
            />
            {costNotice ? (
              <UiBadge variant="dot" tone="warning">
                {costNotice}
              </UiBadge>
            ) : null}
          </div>
          <div className="flex flex-wrap items-center gap-2">
            <span className="font-mono text-xs text-muted-foreground tabular-nums">
              命中 {filteredRows.length} / {rows.length}
            </span>
            <UiPopover
              label="自定义显示列"
              align="end"
              trigger={
                <Button
                  type="button"
                  size="sm"
                  variant="outline"
                  className="h-7 gap-1.5 ops-radius px-2.5 text-xs"
                  title="显示或隐藏可选列"
                >
                  <SlidersHorizontal className="size-3.5" />
                  <span>列</span>
                  {hiddenCols.length > 0 ? (
                    <span className="font-mono text-[11px] text-brand tabular-nums">
                      {TODAY_OPTIONAL_COLS.length - hiddenCols.length}/{TODAY_OPTIONAL_COLS.length}
                    </span>
                  ) : null}
                </Button>
              }
            >
              <div className="ui-col-picker min-w-[164px] space-y-1 p-1.5">
                <div className="flex items-center justify-between px-1.5 py-1 text-xs font-medium text-muted-foreground">
                  <span>可选列显示</span>
                  {hiddenCols.length > 0 ? (
                    <button
                      type="button"
                      className="cursor-pointer text-[11px] text-brand hover:underline"
                      onClick={() => {
                        setHiddenCols([])
                        safeStorageSet(TODAY_TABLE_COLS_STORAGE_KEY, "[]")
                      }}
                    >
                      恢复全部
                    </button>
                  ) : null}
                </div>
                {TODAY_OPTIONAL_COLS.map((col) => {
                  const checked = !hiddenCols.includes(col.id)
                  return (
                    <label
                      key={col.id}
                      className="flex cursor-pointer items-center gap-2 rounded px-2 py-1.5 text-xs text-foreground hover:bg-muted/60"
                    >
                      <Checkbox checked={checked} onCheckedChange={() => toggleOptionalCol(col.id)} />
                      <span>{col.label}</span>
                    </label>
                  )
                })}
              </div>
            </UiPopover>
          </div>
        </div>
        <Table className="min-w-[680px] table-fixed">
          <colgroup>
            {visibleCols.map((col) => (
              <col key={col.key} style={{ width: colWidths[col.key] }} />
            ))}
          </colgroup>
          <TableHeader className="bg-muted/25">
            <TableRow className="border-border/65 hover:bg-transparent">
              {visibleCols.map((col) => (
                <TableHead key={col.key} className={cn("relative text-[11.5px] font-medium text-muted-foreground", col.align)}>
                  {col.label}
                  <span role="separator" aria-label={`拖拽调整${col.label}列宽，双击重置`} title="拖拽调整列宽 · 双击重置"
                    onPointerDown={(e) => startResize(col.key, e)} onDoubleClick={resetWidths}
                    className="absolute inset-y-0 right-0 w-2 cursor-col-resize touch-none hover:bg-[var(--ops-state-hover)]" />
                </TableHead>
              ))}
            </TableRow>
          </TableHeader>
          <TableBody>
            {filteredRows.map((item) => {
              const rowProfit = item.billed_cost - item.actual_cost
              const issue = isBusinessCostUnverified(item)
              const inverted = !issue && rowProfit < -0.000001
              const status = item.cost_coverage_incomplete
                ? "待采完整"
                : item.cost_disputed
                  ? "成本待核对"
                  : item.profit_comparable === false
                    ? "待归因"
                    : inverted
                      ? "倒挂"
                      : "正常"
              return (
                <TableRow key={`today-${item.channel_id}`}
                  onPointerEnter={() => setChartHighlight(item.channel_name)}
                  onPointerLeave={() => setChartHighlight(null)}
                  className={cn("border-border/55 transition-[background-color,opacity] hover:bg-[var(--ops-state-hover)]",
                    highlightedChannel === item.channel_name && "bg-[var(--ops-state-hover)]",
                    highlightedChannel && highlightedChannel !== item.channel_name && "opacity-45")}>
                  <TableCell className="pl-4">
                    <p className="text-[13px] font-medium text-foreground">{item.channel_name}</p>
                    <p className="mt-0.5 ops-text-2xs text-muted-foreground">{channelTypeLabel(item.channel_type as ChannelType)}</p>
                  </TableCell>
                  <TableCell className="text-right font-mono text-xs text-foreground tabular-nums">{money(item.billed_cost)}</TableCell>
                  {showActualCol ? (
                    <TableCell className="text-right font-mono text-xs text-muted-foreground tabular-nums">{money(item.actual_cost)}</TableCell>
                  ) : null}
                  {showRateCol ? (
                    <TableCell className={cn("text-right font-mono text-xs font-medium tabular-nums", issue ? "text-warning" : inverted ? "text-danger" : "text-foreground")}>{issue || item.billed_cost <= 0 ? "-" : formatPercent(rowProfit / item.billed_cost)}</TableCell>
                  ) : null}
                  {showAdminCol ? (
                    <TableCell className="text-right font-mono text-xs text-muted-foreground tabular-nums">{money(item.internal_billed_cost ?? 0)}</TableCell>
                  ) : null}
                  <TableCell className="pr-4 text-right">
                    <div className="flex items-center justify-end gap-2">
                      <span
                        className={cn(
                          "inline-flex items-center gap-1.5 text-xs font-medium",
                          inverted ? "text-danger" : issue ? "text-warning" : "text-muted-foreground",
                        )}
                      >
                        <span
                          className={cn(
                            "size-1.5 rounded-full",
                            inverted ? "bg-danger" : issue ? "bg-warning" : "bg-success/80",
                          )}
                          aria-hidden="true"
                        />
                        {status}
                      </span>
                      {item.cost_coverage_incomplete && item.channel_id > 0 ? (
                        <Button
                          type="button"
                          size="sm"
                          variant="outline"
                          className="h-7 gap-1.5 px-2 text-xs"
                          disabled={collectingChannelID != null}
                          onClick={() => onRecollect(item)}
                        >
                          <RefreshCw className={cn("size-3", collectingChannelID === item.channel_id && "animate-spin")} />
                          {collectingChannelID === item.channel_id ? "采集中" : "重新采集"}
                        </Button>
                      ) : null}
                    </div>
                  </TableCell>
                </TableRow>
              )
            })}
            {!loading && filteredRows.length === 0 ? (
              <TableRow>
                <TableCell colSpan={visibleCols.length} className="h-28 text-center text-sm text-muted-foreground">
                  {rows.length === 0 ? (
                    "今日暂无渠道使用记录"
                  ) : (
                    <div className="inline-flex flex-col items-center gap-2">
                      <span>当前筛选条件下暂无渠道</span>
                      <Button type="button" size="sm" variant="outline" className="h-7 text-xs" onClick={() => setStatusFilter("all")}>
                        查看全部
                      </Button>
                    </div>
                  )}
                </TableCell>
              </TableRow>
            ) : null}
          </TableBody>
        </Table>
      </div>

      <OwnedPoolFinancePanel
        sites={ownedPoolSites}
        range="today"
        customStart=""
        customEnd=""
        rangeLabel="今日"
        compact
      />
    </div>
  )
}
