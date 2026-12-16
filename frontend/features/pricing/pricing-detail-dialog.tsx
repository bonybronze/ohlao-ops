"use client"

import { ExternalLink, Pencil, Save } from "lucide-react"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog"
import { Input } from "@/components/ui/input"
import { Label } from "@/components/ui/label"
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table"
import type { Channel, OHLaoRealChannelPricingSummary } from "@/lib/api-types"
import { cnyMoney, decimal, formatRatio, officialDiscountLabel } from "@/lib/format"
import { cn, safeExternalURL } from "@/lib/utils"
import { percentText } from "@/features/ledger/accounting-range"
import { formatDriftPct, statusMeta } from "@/features/pricing/shared"

export interface PricingDetailDialogProps {
  detailChannel: OHLaoRealChannelPricingSummary | null
  onClose: () => void
  sampleLimit: number
  defaultQuotaCNYRate: number
  channelRateDraft: string
  setChannelRateDraft: (val: string) => void
  savingChannelRate: boolean
  onSaveChannelRate: (target: OHLaoRealChannelPricingSummary) => void
  channelsMap: Map<number, Channel>
  onEditChannel: (channel: Channel | null) => void
}

/**
 * 单上游近 50 次抽样核验明细与单刀人民币汇率覆盖弹窗。
 */
export function PricingDetailDialog({
  detailChannel,
  onClose,
  sampleLimit,
  defaultQuotaCNYRate,
  channelRateDraft,
  setChannelRateDraft,
  savingChannelRate,
  onSaveChannelRate,
  channelsMap,
  onEditChannel,
}: PricingDetailDialogProps) {
  return (
    <Dialog open={detailChannel !== null} onOpenChange={(open) => !open && onClose()}>
      <DialogContent className="grid-cols-1 max-h-[88vh] w-[calc(100vw-2rem)] overflow-x-hidden overflow-y-auto sm:max-w-3xl">
        {detailChannel ? (
          <>
            <DialogHeader className="min-w-0 pr-8">
              <div className="flex min-w-0 flex-wrap items-start justify-between gap-2">
                <div>
                  <DialogTitle className="flex items-center gap-2">
                    <span>{detailChannel.channel_name}</span>
                    <Badge variant="outline" className={cn("text-[0.75rem]", statusMeta(detailChannel.health_status).badge)}>
                      {statusMeta(detailChannel.health_status).label}
                    </Badge>
                  </DialogTitle>
                  <DialogDescription className="mt-0.5 font-mono text-xs">
                    {detailChannel.site_host || detailChannel.channel_type} · 有效汇率 ¥{decimal(detailChannel.effective_quota_cny_rate, 2)}/刀 · 每组最新倍率近 {sampleLimit} 次抽样
                  </DialogDescription>
                </div>
                <div className="flex items-center gap-2">
                  {(() => {
                    const safeRechargeURL = safeExternalURL(detailChannel.external_recharge_url)
                    return safeRechargeURL ? (
                      <Button variant="outline" size="sm" asChild className="h-8 gap-1 rounded-[var(--ui-radius)] text-xs">
                        <a href={safeRechargeURL} target="_blank" rel="noopener noreferrer">
                          <ExternalLink className="size-3.5" />
                          外部充值
                        </a>
                      </Button>
                    ) : null
                  })()}
                  {channelsMap.has(detailChannel.channel_id) ? (
                    <Button
                      variant="outline"
                      size="sm"
                      className="h-8 gap-1 rounded-[var(--ui-radius)] text-xs"
                      onClick={() => {
                        const target = channelsMap.get(detailChannel.channel_id) ?? null
                        onClose()
                        onEditChannel(target)
                      }}
                    >
                      <Pencil className="size-3.5" />
                      编辑渠道
                    </Button>
                  ) : null}
                </div>
              </div>
            </DialogHeader>

            <div className="min-w-0 space-y-4">
              <div className="grid grid-cols-2 gap-2.5 sm:grid-cols-4">
                <div className="rounded-[var(--ui-radius)] border border-border/70 bg-muted/25 p-2.5">
                  <p className="text-[0.75rem] text-muted-foreground">加权标称倍率</p>
                  <p className="mt-0.5 font-mono text-sm font-semibold tabular-nums">
                    {detailChannel.nominal_upstream_ratio != null ? `×${formatRatio(detailChannel.nominal_upstream_ratio)}` : "—"}
                  </p>
                </div>
                <div className="rounded-[var(--ui-radius)] border border-border/70 bg-muted/25 p-2.5">
                  <p className="text-[0.75rem] text-muted-foreground">近50次实测倍率</p>
                  <p className="mt-0.5 font-mono text-sm font-semibold tabular-nums">
                    {detailChannel.real_upstream_ratio != null ? `×${formatRatio(detailChannel.real_upstream_ratio)}` : "—"}
                  </p>
                  {detailChannel.ratio_drift_pct != null ? (
                    <p className="font-mono text-[0.75rem] text-muted-foreground">偏差 {formatDriftPct(detailChannel.ratio_drift_pct)}</p>
                  ) : null}
                </div>
                <div className="rounded-[var(--ui-radius)] border border-border/70 bg-muted/25 p-2.5">
                  <p className="text-[0.75rem] text-muted-foreground">折合官价</p>
                  <p className="mt-0.5 font-mono text-sm font-semibold text-success">
                    {officialDiscountLabel(detailChannel.official_discount_ratio)}
                  </p>
                </div>
                <div className="rounded-[var(--ui-radius)] border border-border/70 bg-muted/25 p-2.5">
                  <p className="text-[0.75rem] text-muted-foreground">样本毛利率</p>
                  <p
                    className={cn(
                      "mt-0.5 font-mono text-sm font-semibold tabular-nums",
                      detailChannel.profit_cny >= 0 ? "text-success" : "text-danger",
                    )}
                  >
                    {detailChannel.profit_rate != null ? percentText(detailChannel.profit_rate) : cnyMoney(detailChannel.profit_cny)}
                  </p>
                  <p className="font-mono text-[0.75rem] text-muted-foreground">
                    样本净利 {cnyMoney(detailChannel.profit_cny)}
                  </p>
                </div>
              </div>

              <div className="flex flex-wrap items-end justify-between gap-2 rounded-[var(--ui-radius)] border border-border/70 bg-background/60 p-3">
                <div className="space-y-1">
                  <Label htmlFor={`channel-quota-cny-${detailChannel.channel_id}`} className="text-xs">
                    {detailChannel.channel_name} 专属 1 刀汇率 (¥)
                  </Label>
                  <div className="flex items-center gap-2">
                    <Input
                      id={`channel-quota-cny-${detailChannel.channel_id}`}
                      type="number"
                      step="0.01"
                      placeholder={`跟随全局 (¥${defaultQuotaCNYRate})`}
                      value={channelRateDraft}
                      onChange={(e) => setChannelRateDraft(e.target.value)}
                      className="h-8 w-44 font-mono text-xs"
                    />
                    <Button
                      type="button"
                      size="sm"
                      className="h-8 gap-1 rounded-[var(--ui-radius)] text-xs"
                      disabled={savingChannelRate}
                      onClick={() => onSaveChannelRate(detailChannel)}
                    >
                      <Save className="size-3.5" />
                      保存汇率
                    </Button>
                  </div>
                </div>
                <p className="font-mono text-[0.75rem] text-muted-foreground">
                  采购折扣 ×{decimal(detailChannel.discount_rate, 3)}
                </p>
              </div>

              <div className="overflow-x-auto rounded-[var(--ui-radius)] border border-border/70">
                <Table>
                  <TableHeader className="bg-muted/35">
                    <TableRow>
                      <TableHead>上游分组</TableHead>
                      <TableHead className="text-right">近50次样本</TableHead>
                      <TableHead className="text-right">标称倍率</TableHead>
                      <TableHead className="text-right">实测倍率</TableHead>
                      <TableHead className="text-right">实测偏差</TableHead>
                      <TableHead className="text-right">折合官价</TableHead>
                    </TableRow>
                  </TableHeader>
                  <TableBody>
                    {(detailChannel.groups ?? []).length === 0 ? (
                      <TableRow>
                        <TableCell colSpan={6} className="py-6 text-center text-muted-foreground">
                          暂无分组倍率明细
                        </TableCell>
                      </TableRow>
                    ) : (
                      (detailChannel.groups ?? []).map((g) => {
                        const isPerUnit = g.billing_kind === "per_unit"
                        const driftVal = g.ratio_drift_pct
                        const driftCls =
                          driftVal == null
                            ? "text-muted-foreground"
                            : driftVal > 38
                              ? "text-danger font-semibold"
                              : driftVal > 25
                                ? "text-warning font-medium"
                                : "text-success"
                        const nominalText = isPerUnit
                          ? g.upstream_ratio > 0
                            ? g.upstream_ratio >= 0.5
                              ? `按次 · ×${formatRatio(g.upstream_ratio)}`
                              : `$${formatRatio(g.upstream_ratio)}/次`
                            : "按次"
                          : `×${formatRatio(g.upstream_ratio)}`
                        const actualText = isPerUnit
                          ? g.avg_unit_cost != null
                            ? `$${formatRatio(g.avg_unit_cost)}/次`
                            : "—"
                          : g.real_upstream_ratio != null
                            ? `×${formatRatio(g.real_upstream_ratio)}`
                            : "—"
                        return (
                          <TableRow key={`${detailChannel.channel_id}-${g.group_name}-${g.upstream_ratio}`}>
                            <TableCell className="font-medium">
                              <span className="block max-w-52 truncate" title={g.group_name}>
                                {g.group_name}
                              </span>
                            </TableCell>
                            <TableCell className="text-right font-mono tabular-nums text-muted-foreground">
                              {g.requests > 0 ? `${g.requests} 次` : "—"}
                            </TableCell>
                            <TableCell className="text-right font-mono tabular-nums">{nominalText}</TableCell>
                            <TableCell className="text-right font-mono tabular-nums">{actualText}</TableCell>
                            <TableCell className={cn("text-right font-mono tabular-nums", driftCls)}>
                              {isPerUnit ? <span className="text-xs text-muted-foreground">按次/分辨率</span> : formatDriftPct(driftVal)}
                            </TableCell>
                            <TableCell className="text-right font-mono tabular-nums text-success">
                              {officialDiscountLabel(g.official_discount_ratio)}
                            </TableCell>
                          </TableRow>
                        )
                      })
                    )}
                  </TableBody>
                </Table>
              </div>
            </div>
          </>
        ) : null}
      </DialogContent>
    </Dialog>
  )
}
