"use client"

import { useEffect, useState } from "react"
import { toast } from "sonner"
import { RefreshCw } from "lucide-react"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card"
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
import { useOwnedSiteAccountLedger } from "@/lib/queries"
import { useTriggerRefresh } from "@/lib/refresh-context"
import { cn } from "@/lib/utils"
import type {
  ChannelType,
  OHLaoBusinessAnalysisItem,
  OHLaoRateMonitorBilling,
  OwnedPoolAccountLedgerItem,
  OwnedSite,
} from "@/lib/api-types"
import {
  businessProfitTextClass,
  formatCompactNumber,
  formatPercent,
  isBusinessCostUnverified,
  ownedPoolKindLabel,
  type BillingRangeKey,
} from "@/features/operations/shared"
import { BusinessFinanceMetric } from "@/features/operations/ui-controls"
import { ChannelCompareBarChart, FinanceBreakdownDonutCard } from "@/components/charts/finance-charts"

export function OwnedPoolFinancePanel({
  sites,
  range,
  customStart,
  customEnd,
  rangeLabel,
  rangeBilledCost,
  compact = false,
}: {
  sites: OwnedSite[]
  range: BillingRangeKey
  customStart: string
  customEnd: string
  rangeLabel: string
  rangeBilledCost: number
  compact?: boolean
}) {
  const [expanded, setExpanded] = useState(!compact)
  return (
    <Card className="rounded-[var(--ui-panel-radius)] border border-border/70 bg-card/95 shadow-none">
      <CardHeader className="flex flex-col gap-2 pb-3 lg:flex-row lg:items-center lg:justify-between">
        <div>
          <CardTitle className="text-base font-semibold tracking-wide">自建号池分析</CardTitle>
          <p className="mt-1 text-xs text-muted-foreground">客户扣费、录入成本、账号备注。</p>
        </div>
        <div className="flex flex-wrap items-center gap-2">
          <Badge variant="outline" className="w-fit text-muted-foreground">
            {rangeLabel} · {sites.length} 个号池
          </Badge>
          <Badge variant="outline" className="w-fit border-brand/30 text-brand">
            {rangeLabel}客户扣费 {money(rangeBilledCost, { precise: true })}
          </Badge>
        </div>
      </CardHeader>
      <CardContent>
        {sites.length === 0 ? (
          <div className="rounded-[var(--ui-radius)] border border-dashed border-border px-6 py-8 text-center text-sm text-muted-foreground">
            还没有配置 CPA / Codex2API 自建号池
          </div>
        ) : compact ? (
          <div className="space-y-3">
            <div className="flex flex-wrap gap-2">
              {sites.map((site) => (
                <div key={site.id} className="flex min-w-52 flex-1 items-center justify-between gap-3 rounded-[var(--ui-radius)] border border-border/70 bg-muted/15 px-3 py-2.5">
                  <div className="min-w-0">
                    <p className="truncate text-sm font-medium">{site.name}</p>
                    <p className="mt-0.5 text-xs text-muted-foreground">{ownedPoolKindLabel(site)}</p>
                  </div>
                  <Badge variant="outline" className={site.collector_enabled ? "border-success/30 text-success" : "border-warning/30 text-warning"}>
                    {site.collector_enabled ? "已接入" : "未启用"}
                  </Badge>
                </div>
              ))}
            </div>
            <div className="rounded-[var(--ui-radius)] border border-border/70 bg-background/50 px-3 py-2">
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
  const ledger = useOwnedSiteAccountLedger(site.id, site.collector_enabled, range, range === "custom" ? customStart : undefined, range === "custom" ? customEnd : undefined)
  const refresh = useTriggerRefresh()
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
      refresh()
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "保存失败")
    } finally {
      setSavingID(null)
    }
  }

  if (!site.collector_enabled) {
    return (
      <div className="rounded-xl border border-warning/30 bg-warning/5 p-4">
        <div className="flex items-center justify-between gap-3">
          <div>
            <p className="text-sm font-semibold">{site.name}</p>
            <p className="mt-1 text-xs text-muted-foreground">采集器未启用，暂无法同步明细。</p>
          </div>
          <Badge variant="outline" className="border-warning/30 text-warning">未启用</Badge>
        </div>
      </div>
    )
  }

  if (ledger.error) {
    return (
      <div className="rounded-xl border border-danger/30 bg-danger/5 p-4">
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
  const sourceError = data?.source.error
  const summaryManualCost = data?.summary.manual_cost ?? 0
  const summaryGatewayBilledCost = data?.summary.gateway_billed_cost ?? 0
  const summaryGatewayTotalBilledCost = data?.summary.gateway_total_billed_cost ?? summaryGatewayBilledCost
  const summaryGatewayTotalRequests = data?.summary.gateway_total_requests ?? data?.summary.gateway_requests ?? 0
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
    <section className="rounded-xl border border-border bg-background p-3 shadow-sm">
      <div className="flex flex-col gap-3 lg:flex-row lg:items-start lg:justify-between">
        <div className="min-w-0">
          <div className="flex flex-wrap items-center gap-2">
            <p className="truncate text-sm font-semibold text-foreground">{site.name}</p>
            <Badge variant="outline" className="border-border bg-muted/30 text-[11px] text-muted-foreground">
              {ownedPoolKindLabel(site)}
            </Badge>
            <Badge variant="outline" className={data?.source.connected ? "border-success/30 text-success" : "border-warning/30 text-warning"}>
              {ledger.loading && !data ? "读取中" : data?.source.connected ? "已同步" : "待同步"}
            </Badge>
          </div>
          <p className="mt-1 truncate text-xs text-muted-foreground">{site.collector_url || site.url}</p>
        </div>
        <Button variant="outline" size="sm" className="h-8 gap-1.5" onClick={ledger.refetch}>
          <RefreshCw className={cn("size-3.5", ledger.loading ? "animate-spin" : "")} />
          刷新
        </Button>
      </div>

      {data ? (
        <div className="mt-3 grid grid-cols-2 gap-2 lg:grid-cols-4">
          <BusinessFinanceMetric label="累计客户扣费" value={money(summaryGatewayTotalBilledCost, { precise: true })} hint={`${formatCompactNumber(summaryGatewayTotalRequests)} 次请求`} tone="brand" />
          <BusinessFinanceMetric label="回本进度" value={formatPercent(summaryRecoveryRate)} hint={summaryRecoveryHint} tone={summaryRecoveryTone} />
          <BusinessFinanceMetric label="账号" value={`${data.summary.active_accounts}/${data.summary.total_accounts}`} hint="启用 / 总数" />
          <BusinessFinanceMetric label="Token" value={formatCompactNumber(data.summary.total_tokens)} hint={`缓存 ${formatCompactNumber(data.summary.cached_tokens)}`} />
        </div>
      ) : null}

      {data?.summary.gateway_source || data?.summary.gateway_billing_error || sourceError ? (
        <div className="mt-2 flex flex-wrap items-center gap-2 rounded-lg border border-border bg-muted/10 px-3 py-2 text-xs text-muted-foreground">
          {data.summary.gateway_source ? (
            <>
          <Badge variant="outline" className="border-success/30 text-success">来源 {data.summary.gateway_source.toUpperCase()}</Badge>
              <span>匹配 {data.summary.gateway_account_count || 0} 个账号</span>
              {data.summary.gateway_account_names?.length ? <span className="truncate">账号 {data.summary.gateway_account_names.join(" / ")}</span> : null}
            </>
          ) : null}
          {data.summary.gateway_billing_error ? <span className="text-warning">扣费读取失败：{data.summary.gateway_billing_error}</span> : null}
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
  items,
  savingID,
  onSave,
}: {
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
          <Badge variant="outline" className="border-success/30 text-success">启用 {activeCount}</Badge>
          {disabledCount > 0 ? <Badge variant="outline" className="border-warning/30 text-warning">关闭 {disabledCount}</Badge> : null}
          {deletedCount > 0 ? <Badge variant="outline" className="border-muted-foreground/30 text-muted-foreground">删除 {deletedCount}</Badge> : null}
        </div>
      </div>
      <div className="max-h-[560px] overflow-auto">
        <Table className="min-w-[1280px]">
          <TableHeader className="sticky top-0 z-10 bg-card/95 backdrop-blur">
            <TableRow className="border-border/70 hover:bg-transparent">
              <TableHead className="w-[90px] pl-3">状态</TableHead>
              <TableHead className="min-w-[260px]">账号</TableHead>
              <TableHead className="text-right">客户扣费</TableHead>
              <TableHead className="text-right">利润</TableHead>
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
  item,
  saving,
  onSave,
}: {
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
  const statusClass = item.deleted
    ? "border-muted-foreground/30 text-muted-foreground"
    : item.disabled
      ? "border-warning/30 text-warning"
      : "border-success/30 text-success"
  const profit = item.manual_cost > 0 ? item.gateway_billed_cost - item.manual_cost : null

  return (
    <TableRow className={cn("border-border/60 hover:bg-muted/20", item.deleted ? "opacity-60" : item.disabled ? "bg-warning/5" : "")}>
      <TableCell className="pl-3 align-top">
        <Badge variant="outline" className={cn("px-1.5 py-0 text-[10px]", statusClass)}>
          {status}
        </Badge>
      </TableCell>
      <TableCell className="align-top">
        <div className="min-w-0">
          <div className="flex flex-wrap items-center gap-1.5">
            <p className="max-w-[240px] truncate text-sm font-medium" title={item.display_name || item.name}>{item.display_name || item.name}</p>
            <Badge variant="outline" className="border-border bg-muted/30 px-1.5 py-0 text-[10px] text-muted-foreground">
              {item.account_kind || "oauth"}
            </Badge>
            {item.provider ? (
              <Badge variant="outline" className="border-border bg-muted/30 px-1.5 py-0 text-[10px] text-muted-foreground">
                {item.provider}
              </Badge>
            ) : null}
            {item.plan_type ? (
              <Badge variant="outline" className="border-brand/20 bg-brand/5 px-1.5 py-0 text-[10px] text-brand">
                {item.plan_type}
              </Badge>
            ) : null}
          </div>
          <p className="mt-1 max-w-[320px] truncate text-[11px] text-muted-foreground" title={item.file_name || item.id}>
            {item.file_name || item.id}
          </p>
        </div>
      </TableCell>
      <TableCell className="whitespace-nowrap text-right align-top font-mono text-xs font-semibold tabular-nums text-brand">
        {money(item.gateway_billed_cost, { precise: true })}
        {item.gateway_billing_allocated ? <p className="mt-0.5 text-[10px] font-normal text-muted-foreground">{item.gateway_billing_basis || "分摊"}</p> : null}
      </TableCell>
      <TableCell className={cn("whitespace-nowrap text-right align-top font-mono text-xs font-semibold tabular-nums", profit == null ? "text-muted-foreground" : businessProfitTextClass(profit))}>
        {profit == null ? "待录成本" : money(profit, { precise: true })}
      </TableCell>
      <TableCell className="whitespace-nowrap text-right align-top font-mono text-xs tabular-nums">
        {formatCompactNumber(item.success_requests)} / {formatCompactNumber(item.failure_requests)}
      </TableCell>
      <TableCell className="align-top">
        <div className="grid grid-cols-4 gap-1 text-[11px]">
          <LedgerTokenStat label="总" value={item.total_tokens} />
          <LedgerTokenStat label="入" value={item.input_tokens} />
          <LedgerTokenStat label="出" value={item.output_tokens} />
          <LedgerTokenStat label="缓存" value={item.cached_tokens} />
        </div>
        {item.reasoning_tokens > 0 ? <p className="mt-1 text-[11px] text-muted-foreground">推理 {formatCompactNumber(item.reasoning_tokens)}</p> : null}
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
          className="h-8 w-full rounded-md border border-input bg-background px-2 text-sm outline-none ring-offset-background transition focus-visible:ring-2 focus-visible:ring-ring"
          onChange={(event) => setCostText(event.target.value)}
        />
      </TableCell>
      <TableCell className="align-top">
        <input
          value={note}
          placeholder="批次 / 采购来源 / 有效期"
          className="h-8 w-full rounded-md border border-input bg-background px-2 text-sm outline-none ring-offset-background transition focus-visible:ring-2 focus-visible:ring-ring"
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
  const rows = businessChannels
    .filter((item) => item.requests > 0 || item.billed_cost > 0 || item.actual_cost > 0 || (item.internal_billed_cost ?? 0) > 0)
    .sort((a, b) => b.billed_cost - a.billed_cost || b.actual_cost - a.actual_cost)
  const channelCustomerBilled = rows.reduce((sum, item) => sum + item.billed_cost, 0)
  const customerIncome = billing?.today_user_billed_cost ?? billing?.total_user_billed_cost ?? channelCustomerBilled
  const upstreamDeduction = rows.length > 0
    ? rows.reduce((sum, item) => sum + item.actual_cost, 0)
    : billing?.total_actual_cost ?? billing?.today_actual_cost ?? 0
  const administratorBilled = billing?.today_internal_billed_cost
    ?? billing?.total_internal_billed_cost
    ?? rows.reduce((sum, item) => sum + (item.internal_billed_cost ?? 0), 0)
  const ownedPoolBilled = billing?.total_local_pool_billed_cost ?? billing?.today_local_pool_billed_cost ?? 0
  const profit = customerIncome - upstreamDeduction
  const profitRate = customerIncome > 0 ? profit / customerIncome : null
  const unverifiedCostCount = rows.filter(isBusinessCostUnverified).length
  const issueCount = rows.filter((item) => isBusinessCostUnverified(item) || item.actual_cost > item.billed_cost).length

  const metrics = [
    { label: "今日收入", value: money(customerIncome), hint: "全部外部客户，含自建号池", tone: "text-brand" },
    { label: "渠道扣款", value: money(upstreamDeduction), hint: "渠道余额实时扣减", tone: "text-warning" },
    {
      label: "今日预估毛利",
      value: money(profit),
      hint: unverifiedCostCount > 0 ? `${unverifiedCostCount} 个渠道待核对（未扣外购/号池成本）` : profitRate == null ? "暂无客户收入" : `毛利率 ${formatPercent(profitRate)} · 未扣外购成本`,
      tone: unverifiedCostCount > 0 ? "text-warning" : businessProfitTextClass(profit),
    },
    { label: "管理员使用", value: money(administratorBilled), hint: "单列观察，历史确认时入账", tone: "text-foreground" },
    { label: "自建号池扣费", value: money(ownedPoolBilled), hint: `${ownedPoolSites.length} 个 CPA / Codex2API 号池，含 OAuth 账号`, tone: "text-brand" },
  ]

  return (
    <div className="space-y-4">
      <div className="flex flex-wrap items-center justify-between gap-2 border-b border-border/70 pb-3">
        <div>
          <h3 className="text-base font-semibold">今日经营看板</h3>
          <p className="mt-1 text-xs text-muted-foreground">实时数据持续变化，不含外购号池/月度分摊成本；正式入账请以财务核账日结为准。</p>
        </div>
        <div className="flex items-center gap-2 text-xs">
          <Badge variant="outline" className="border-success/30 text-success">渠道 {rows.length}</Badge>
          <Badge variant="outline" className={issueCount > 0 ? "border-warning/30 text-warning" : "border-success/30 text-success"}>
            {!billing ? "尚未取得数据" : issueCount > 0 ? `需关注 ${issueCount}` : "运行正常"}
          </Badge>
        </div>
      </div>

      <div className="grid grid-cols-2 gap-2 lg:grid-cols-3 xl:grid-cols-5">
        {metrics.map((metric) => (
          <Card key={metric.label} className="rounded-[var(--ui-panel-radius)] border-border/70 shadow-none">
            <CardContent className="p-3">
              <p className="text-xs text-muted-foreground">{metric.label}</p>
              <p className={cn("mt-1.5 font-mono text-lg font-semibold tabular-nums", metric.tone, loading && "animate-pulse")}>{billing ? metric.value : "—"}</p>
              <p className="mt-1 truncate text-[11px] text-muted-foreground">{billing ? metric.hint : "等待采集结果"}</p>
            </CardContent>
          </Card>
        ))}
      </div>

      <div className="grid grid-cols-1 gap-3 lg:grid-cols-12">
        <div className="min-w-0 lg:col-span-7">
          <ChannelCompareBarChart
            title="今日渠道收支对比"
            subtitle="活跃渠道今日客户扣费与上游扣款对照"
            badgeText={rows.length > 0 ? `Top ${Math.min(rows.length, 8)}` : undefined}
            mode="income_vs_cost"
            primaryLabel="客户扣费"
            secondaryLabel="渠道扣款"
            data={rows.slice(0, 8).map((item) => {
              const margin = item.billed_cost - item.actual_cost
              return {
                name: item.channel_name,
                primary: Number(item.billed_cost.toFixed(4)),
                secondary: Number(item.actual_cost.toFixed(4)),
                margin: Number(margin.toFixed(4)),
                profitRate: item.billed_cost > 0 ? margin / item.billed_cost : null,
              }
            })}
            emptyText={loading ? "正在采集今日渠道对比数据…" : "今日暂无活跃渠道收支数据"}
          />
        </div>
        <div className="min-w-0 lg:col-span-5">
          <FinanceBreakdownDonutCard
            title="今日经营结构"
            subtitle="消耗口径毛利、上游扣款与内部用量分布"
            centerLabel="预估毛利率"
            centerValue={profitRate != null ? formatPercent(profitRate) : "—"}
            centerTone={profit < 0 ? "danger" : issueCount > 0 ? "warning" : "success"}
            slices={[
              { name: "预估净毛利", value: Math.max(profit, 0), color: "var(--success)" },
              { name: "渠道扣款", value: Math.max(upstreamDeduction, 0), color: "var(--warning)" },
              { name: "管理员使用", value: Math.max(administratorBilled, 0), color: "var(--chart-3)" },
            ]}
            dotMatrixLabel={rows.length > 0 ? `渠道健康分布：${rows.length - issueCount} 正常 · ${issueCount} 关注` : undefined}
            dotMatrix={
              rows.length > 0
                ? Array.from({ length: 12 }, (_, idx) => {
                    const healthySlots = Math.round(((rows.length - issueCount) / rows.length) * 12)
                    return idx < healthySlots ? "success" : "warning"
                  })
                : undefined
            }
          />
        </div>
      </div>

      <div className="overflow-hidden rounded-[var(--ui-panel-radius)] border border-border/70">
        <Table className="min-w-[920px]">
          <TableHeader className="bg-muted/35">
            <TableRow className="hover:bg-transparent">
              <TableHead className="pl-4">渠道</TableHead>
              <TableHead className="text-right">客户扣费</TableHead>
              <TableHead className="text-right">渠道扣款</TableHead>
              <TableHead className="text-right">预估毛利率</TableHead>
              <TableHead className="text-right">管理员使用</TableHead>
              <TableHead className="pr-4 text-right">状态</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {rows.map((item) => {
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
                <TableRow key={`today-${item.channel_id}`} className="border-border/60">
                  <TableCell className="pl-4">
                    <p className="font-medium">{item.channel_name}</p>
                    <p className="mt-0.5 text-[11px] text-muted-foreground">{channelTypeLabel(item.channel_type as ChannelType)}</p>
                  </TableCell>
                  <TableCell className="text-right font-mono text-xs tabular-nums">{money(item.billed_cost)}</TableCell>
                  <TableCell className="text-right font-mono text-xs tabular-nums">{money(item.actual_cost)}</TableCell>
                  <TableCell className={cn("text-right font-mono text-xs font-semibold tabular-nums", issue ? "text-warning" : businessProfitTextClass(rowProfit))}>{item.billed_cost <= 0 ? "-" : formatPercent(rowProfit / item.billed_cost)}</TableCell>
                  <TableCell className="text-right font-mono text-xs tabular-nums">{money(item.internal_billed_cost ?? 0)}</TableCell>
                  <TableCell className="pr-4 text-right">
                    <div className="flex items-center justify-end gap-2">
                      <Badge variant="outline" className={inverted ? "border-danger/30 text-danger" : issue ? "border-warning/30 text-warning" : "border-success/30 text-success"}>
                        {status}
                      </Badge>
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
            {!loading && rows.length === 0 ? (
              <TableRow><TableCell colSpan={6} className="h-28 text-center text-sm text-muted-foreground">今日暂无渠道使用记录</TableCell></TableRow>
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
        rangeBilledCost={ownedPoolBilled}
        compact
      />
    </div>
  )
}
