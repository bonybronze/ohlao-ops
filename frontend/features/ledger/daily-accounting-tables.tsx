"use client"

import {
  AlertTriangle,
  ArrowRightLeft,
  Calculator,
  Download,
  Eye,
  LoaderCircle,
  RefreshCw,
} from "lucide-react"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card"
import { SingleDatePickerPopover } from "@/components/ui/date-picker"
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table"
import { formatShanghaiTime, shanghaiDate } from "@/lib/date"
import { money, relativeTime } from "@/lib/format"
import { cn } from "@/lib/utils"
import type {
  OHLaoDailyAccountingClosure,
  OHLaoDailyAccountingSnapshot,
} from "@/lib/api-types"
import {
  accountingDifferenceEpsilon,
  accountingValuesDiffer,
  amountsDiffer,
  canAdoptAccount,
  canManuallyAdoptRaw,
  comparisonAccount,
  displayDate,
  humanizeCollectionError,
  percent,
} from "@/features/ledger/daily-accounting-helpers"

export interface PendingDatesCardProps {
  pendingDates: string[]
  pendingRawByDate: Map<string, NonNullable<OHLaoDailyAccountingSnapshot["unconfirmed_raw_attempts"]>[number]>
  retryingDate: string | null
  retryPhase: string
  collecting: boolean
  onRetryDay: (date: string) => void
  onCollectDay: (date: string) => void
}

/** 待核对日期预警卡：展示需要补采或手工核对的账日。 */
export function PendingDatesCard({
  pendingDates,
  pendingRawByDate,
  retryingDate,
  retryPhase,
  collecting,
  onRetryDay,
  onCollectDay,
}: PendingDatesCardProps) {
  if (pendingDates.length === 0) return null
  return (
    <Card className="gap-0 rounded-[var(--ui-panel-radius)] border-warning/40 bg-warning/[0.03] py-0 shadow-none">
      <CardHeader className="flex flex-row items-center justify-between border-b border-warning/20 px-4 py-2.5">
        <div className="flex items-center gap-2">
          <AlertTriangle className="size-4 text-warning" />
          <CardTitle className="text-sm">待核对日期（{pendingDates.length} 天）</CardTitle>
        </div>
        <span className="text-xs text-muted-foreground">补采或手工核对确认后自动转入下方已结账</span>
      </CardHeader>
      <CardContent className="p-0">
        <Table className="w-full min-w-[640px] table-fixed" ariaLabel="待核对日期列表">
          <colgroup>
            <col className="w-[22%]" />
            <col className="w-[48%]" />
            <col className="w-[30%]" />
          </colgroup>
          <TableBody>
            {pendingDates.map((date) => {
              const failedAttempt = pendingRawByDate.get(date)
              return (
                <TableRow key={date}>
                  <TableCell className="w-36 pl-4 align-top font-medium">{displayDate(date)}</TableCell>
                  <TableCell className="whitespace-normal align-top">
                    <Badge variant="outline" className="border-warning/40 bg-warning/5 text-warning">
                      {failedAttempt ? "等待补采核对" : "待确认"}
                    </Badge>
                    {failedAttempt ? (
                      <details className="mt-1 text-xs text-muted-foreground">
                        <summary className="cursor-pointer">{relativeTime(failedAttempt.collected_at)} · 查看失败详情</summary>
                        <p className="mt-1 break-words text-warning" title={failedAttempt.collection_error}>
                          {humanizeCollectionError(failedAttempt.collection_error) || "原始账采集失败"}
                        </p>
                      </details>
                    ) : null}
                  </TableCell>
                  <TableCell className="w-48 pr-4 text-right align-top">
                    <div className="flex justify-end gap-2">
                      <Button variant="outline" size="sm" className="h-7" onClick={() => onRetryDay(date)} disabled={retryingDate != null}>
                        {retryingDate === date ? "补采中" : "立即补采"}
                      </Button>
                      <Button variant="outline" size="sm" className="h-7" onClick={() => onCollectDay(date)} disabled={collecting}>
                        开始核对
                      </Button>
                    </div>
                    {retryingDate === date ? <p className="mt-1 whitespace-normal break-words text-xs text-muted-foreground">{retryPhase}</p> : null}
                  </TableCell>
                </TableRow>
              )
            })}
          </TableBody>
        </Table>
      </CardContent>
    </Card>
  )
}

export interface ClosedClosuresTableCardProps {
  items: OHLaoDailyAccountingClosure[]
  loading: boolean
  collecting: boolean
  retryingDate: string | null
  retryPhase: string
  adoptingRawID: number | null
  mismatchCount: number
  uncollectedRawCount: number
  manualDate: string
  onManualDateChange: (date: string) => void
  onCollectDay: (date: string, recompute?: boolean) => void
  onRetryDay: (date: string) => void
  onAdoptRaw: (item: OHLaoDailyAccountingClosure, source: "frozen" | "latest") => void
  onOpenDetails: (item: OHLaoDailyAccountingClosure) => void
  onExport: () => void
}

/** 已结账日账主表：展示核对账 vs 原始账双口径对比与操作按钮。 */
export function ClosedClosuresTableCard({
  items,
  loading,
  collecting,
  retryingDate,
  retryPhase,
  adoptingRawID,
  mismatchCount,
  uncollectedRawCount,
  manualDate,
  onManualDateChange,
  onCollectDay,
  onRetryDay,
  onAdoptRaw,
  onOpenDetails,
  onExport,
}: ClosedClosuresTableCardProps) {
  return (
    <Card className="gap-0 rounded-[var(--ui-panel-radius)] py-0 shadow-none">
      <CardHeader className="flex flex-col gap-2 border-b border-border/70 px-4 py-3 sm:flex-row sm:items-center sm:justify-between">
        <div className="flex flex-wrap items-center gap-2">
          <CardTitle className="text-sm">已结账日账（{items.length} 天）</CardTitle>
          {mismatchCount > 0 ? (
            <Badge variant="outline" className="border-danger/40 bg-danger/5 text-danger">
              <AlertTriangle className="mr-1 size-3" />不一致 {mismatchCount}
            </Badge>
          ) : null}
          {uncollectedRawCount > 0 ? (
            <Badge variant="outline" className="text-muted-foreground">未采集原始账 {uncollectedRawCount}</Badge>
          ) : null}
        </div>
        <div className="flex flex-wrap items-center gap-2">
          <SingleDatePickerPopover
            ariaLabel="指定手工核对日期"
            value={manualDate}
            maxDate={shanghaiDate(-1)}
            onChange={onManualDateChange}
          />
          <Button variant="outline" size="sm" className="h-8 gap-1.5 rounded-[var(--ui-radius)]" onClick={() => onCollectDay(manualDate)} disabled={collecting}>
            <Calculator className="size-3.5" />核对日期
          </Button>
          <Button variant="outline" size="sm" className="h-8 gap-1.5 rounded-[var(--ui-radius)]" onClick={onExport} disabled={items.length === 0 || loading}>
            <Download className="size-3.5" />导出 Excel
          </Button>
        </div>
      </CardHeader>
      <CardContent className="p-0">
        <Table className="w-full min-w-[940px] table-fixed" ariaLabel="历史日结对账表">
          <colgroup>
            <col className="w-[17%]" />
            <col className="w-[11%]" />
            <col className="w-[11%]" />
            <col className="w-[10%]" />
            <col className="w-[10%]" />
            <col className="w-[11%]" />
            <col className="w-[9%]" />
            <col className="w-[21%]" />
          </colgroup>
          <TableHeader className="bg-muted/35">
            <TableRow>
              <TableHead className="px-3 pl-4">日期</TableHead>
              <TableHead className="px-2.5 text-right">客户收入</TableHead>
              <TableHead className="px-2.5 text-right">渠道成本</TableHead>
              <TableHead className="px-2.5 text-right">外购成本</TableHead>
              <TableHead className="px-2.5 text-right">管理员使用</TableHead>
              <TableHead className="px-2.5 text-right">最终利润</TableHead>
              <TableHead className="px-2.5 text-right">毛利率</TableHead>
              <TableHead className="whitespace-normal px-3 pr-4 text-right">操作</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {items.map((item) => {
              const mismatch = accountingValuesDiffer(item)
              const frozenRaw = item.raw_snapshot
              const latestRaw = item.latest_raw_snapshot
              const raw = comparisonAccount(item)
              const usingLatestBaseline = Boolean(raw && latestRaw && raw === latestRaw && raw !== frozenRaw)
              const collectingThisRaw = retryingDate === item.business_date
              const adoptingThisRaw = adoptingRawID === item.id
              return (
                <TableRow key={item.id} className={cn(mismatch && "bg-danger/[0.035]")}>
                  <TableCell className="px-2.5 pl-3.5 align-top">
                    <p className="font-medium">{item.business_date}</p>
                    <p className="text-xs text-muted-foreground">核对账 {relativeTime(item.updated_at)}</p>
                    {!raw ? (
                      <Badge
                        variant={frozenRaw ? "warning" : "outline"}
                        className="mt-1.5 rounded-full px-2 py-[2px]"
                      >
                        <span
                          className={cn(
                            "size-1.5 shrink-0 rounded-full",
                            frozenRaw ? "bg-amber-500 shadow-[0_0_0_2.5px_rgba(245,158,11,0.20)]" : "bg-muted-foreground/55",
                          )}
                          aria-hidden="true"
                        />
                        {frozenRaw ? "首采失败" : "待采原始账"}
                      </Badge>
                    ) : mismatch ? (
                      <Badge variant="danger" className="mt-1.5 px-2 py-[2px]">
                        <AlertTriangle className="size-3 shrink-0 stroke-[2.2]" />
                        数据不一致
                      </Badge>
                    ) : (
                      <Badge
                        variant="success"
                        className="mt-1.5 px-2 py-[2px]"
                        title={usingLatestBaseline ? "首采部分失败，已按最新完整重采结果核对一致" : undefined}
                      >
                        <span
                          className="size-1.5 shrink-0 rounded-full bg-emerald-500 shadow-[0_0_0_2.5px_rgba(16,185,129,0.22)] dark:bg-emerald-400"
                          aria-hidden="true"
                        />
                        {usingLatestBaseline ? "补采已一致" : "两账一致"}
                      </Badge>
                    )}
                    {frozenRaw ? (
                      <p className="mt-1 whitespace-normal text-[0.75rem] text-muted-foreground" title={frozenRaw.collection_error}>
                        首采 {formatShanghaiTime(frozenRaw.collected_at, { month: "2-digit", day: "2-digit" })}
                        {frozenRaw.collection_status === "partial" ? " · 部分失败" : null}
                      </p>
                    ) : null}
                  </TableCell>
                  <AccountingComparisonCell confirmed={item.customer_revenue} raw={raw?.customer_revenue} tone="brand" />
                  <AccountingComparisonCell confirmed={item.channel_cost} raw={raw?.channel_cost} />
                  <AccountingComparisonCell confirmed={item.external_cost} raw={raw?.external_cost} />
                  <AccountingComparisonCell confirmed={item.administrator_cost} raw={raw?.administrator_cost} />
                  <AccountingComparisonCell confirmed={item.operating_profit} raw={raw?.operating_profit} tone={item.operating_profit < 0 ? "danger" : "success"} strong />
                  <TableCell className="px-2.5 text-right align-top font-mono">
                    <p>{percent(item.profit_rate)}</p>
                    {raw ? <p className="mt-1 text-[0.75rem] text-muted-foreground">原始 {percent(raw.profit_rate)}</p> : <p className="mt-1 text-[0.75rem] text-muted-foreground">原始 -</p>}
                  </TableCell>
                  <TableCell className="whitespace-normal px-2.5 pr-3.5 text-right align-top">
                    <div className="flex flex-wrap justify-end gap-1">
                      <Button
                        variant="outline"
                        size="sm"
                        className="h-7 gap-1 px-2 text-xs"
                        onClick={() => onRetryDay(item.business_date)}
                        disabled={retryingDate != null || adoptingRawID != null}
                        title={frozenRaw ? "手动重采，保留冻结原始账和核对账" : "采集原始账"}
                      >
                        {collectingThisRaw ? <LoaderCircle className="size-3.5 animate-spin" /> : <RefreshCw className="size-3.5" />}
                        {collectingThisRaw ? "采集中" : frozenRaw ? "重采" : "采集"}
                      </Button>
                      <Button
                        variant="outline"
                        size="sm"
                        className="h-7 gap-1 px-2 text-xs"
                        onClick={() => onCollectDay(item.business_date, true)}
                        disabled={collecting || retryingDate != null || adoptingRawID != null}
                        title="重算本地账：按当前本地账务口径重算；结果需管理员确认后保存"
                      >
                        <Calculator className="size-3.5" />重算
                      </Button>
                      {mismatch && (canAdoptAccount(raw) || canManuallyAdoptRaw(raw)) ? (
                        <Button
                          variant="outline"
                          size="sm"
                          className="h-7 gap-1 border-danger/30 px-2 text-xs text-danger hover:text-danger"
                          onClick={() => onAdoptRaw(item, usingLatestBaseline ? "latest" : "frozen")}
                          disabled={retryingDate != null || adoptingRawID != null}
                          title={
                            canAdoptAccount(raw)
                              ? (usingLatestBaseline ? "采用完整重采结果替换当前已确认日账" : "采用原始账替换当前已确认日账")
                              : "警告：首采采集不完整，点击将用残缺首采覆盖当前已确认日账，请先重采核对"
                          }
                        >
                          <ArrowRightLeft className="size-3.5" />
                          {adoptingThisRaw
                            ? "替换中"
                            : canAdoptAccount(raw)
                              ? (usingLatestBaseline ? "采用重采账" : "采用冻结账")
                              : "用残缺首采覆盖"}
                        </Button>
                      ) : null}
                      <Button
                        variant="outline"
                        size="sm"
                        className="h-7 gap-1 px-2 text-xs"
                        onClick={() => onOpenDetails(item)}
                        disabled={retryingDate != null || adoptingRawID != null}
                        title="查看或手动调整当天各渠道日结明细"
                      >
                        <Eye className="size-3.5" />详情
                      </Button>
                    </div>
                    {collectingThisRaw ? <p className="mt-1 break-words text-right text-xs text-muted-foreground">{retryPhase}</p> : null}
                    {frozenRaw?.collection_error ? (
                      <details className="mt-1 text-xs text-muted-foreground">
                        <summary className="cursor-pointer" title={frozenRaw.collection_error}>
                          首采详情 · 已校验 {frozenRaw.verified_channels} 个渠道
                        </summary>
                        <p className="mt-1 break-words text-warning">{humanizeCollectionError(frozenRaw.collection_error)}</p>
                      </details>
                    ) : null}
                    {latestRaw ? (
                      <details className="mt-1 text-xs text-muted-foreground">
                        <summary className="cursor-pointer" title={latestRaw.collection_error}>
                          最新重采 {relativeTime(latestRaw.collected_at)} · {canAdoptAccount(latestRaw) ? "成功" : canManuallyAdoptRaw(latestRaw) ? "部分失败，待确认" : "失败"}
                        </summary>
                        {latestRaw.collection_error ? <p className="mt-1 break-words text-warning">{humanizeCollectionError(latestRaw.collection_error)}</p> : null}
                        <div className="mt-1 space-y-1">
                          <p>客户收入 {money(latestRaw.customer_revenue, { precise: true })}</p>
                          <p>渠道成本 {money(latestRaw.channel_cost, { precise: true })}</p>
                          <p>外购成本 {money(latestRaw.external_cost, { precise: true })}</p>
                          <p>管理员使用 {money(latestRaw.administrator_cost, { precise: true })}</p>
                          <p>最终利润 {money(latestRaw.operating_profit, { precise: true })}</p>
                          {amountsDiffer(item, latestRaw) ? (
                            canAdoptAccount(latestRaw) || canManuallyAdoptRaw(latestRaw) ? (
                              <Button variant="outline" size="sm" onClick={() => onAdoptRaw(item, "latest")} disabled={retryingDate != null || adoptingRawID != null}>
                                <ArrowRightLeft className="size-3.5" />{adoptingThisRaw ? "替换中" : canAdoptAccount(latestRaw) ? "采用重采结果" : "人工确认采用重采"}
                              </Button>
                            ) : null
                          ) : <p>与核对账一致</p>}
                        </div>
                      </details>
                    ) : null}
                  </TableCell>
                </TableRow>
              )
            })}
            {!loading && items.length === 0 ? (
              <TableRow>
                <TableCell colSpan={8} className="h-24 text-center text-sm text-muted-foreground">当前范围还没有已结账记录。</TableCell>
              </TableRow>
            ) : null}
          </TableBody>
        </Table>
      </CardContent>
    </Card>
  )
}

function AccountingComparisonCell({
  confirmed,
  raw,
  tone = "default",
  strong = false,
}: {
  confirmed: number
  raw?: number
  tone?: "default" | "brand" | "success" | "danger"
  strong?: boolean
}) {
  const difference = raw == null ? null : confirmed - raw
  const differs = difference != null && Math.abs(difference) > accountingDifferenceEpsilon
  return (
    <TableCell className="px-2.5 text-right align-top font-mono">
      <p className={cn(strong && "font-semibold", tone === "brand" && "text-brand", tone === "success" && "text-success", tone === "danger" && "text-danger")}>
        {money(confirmed, { precise: true })}
      </p>
      <p className="mt-1 text-[0.75rem] text-muted-foreground">原始 {raw == null ? "-" : money(raw, { precise: true })}</p>
      {differs ? (
        <p className="text-[0.75rem] font-semibold text-danger">
          较原始 {difference > 0 ? "+" : ""}{money(difference, { precise: true })}
        </p>
      ) : raw != null ? (
        <p className="text-[0.75rem] text-success">一致</p>
      ) : null}
    </TableCell>
  )
}
