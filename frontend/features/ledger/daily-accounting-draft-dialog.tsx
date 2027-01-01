import {
  CheckCircle2,
  ChevronDown,
  ChevronRight,
  CloudDownload,
  ExternalLink,
  LoaderCircle,
  Pencil,
  RefreshCw,
  Save,
} from "lucide-react"
import { UiBadge } from "@ai-design-system/react/core"
import { Button } from "@/components/ui/button"
import { Collapsible, CollapsibleContent, CollapsibleTrigger } from "@/components/ui/collapsible"
import { Dialog, DialogBody, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog"
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table"
import { money, relativeTime } from "@/lib/format"
import { cn, safeExternalURL } from "@/lib/utils"
import type { OHLaoDailyAccountingChannelDetail } from "@/lib/api-types"
import {
  accountingDifferenceEpsilon,
  displayDate,
  hasChannelActivity,
  hasTrustedNewAPIDailyCost,
  humanizeCollectionError,
  needsUpstreamCalibration,
  parseAmount,
  percent,
  type AccountingDraft,
} from "@/features/ledger/daily-accounting-helpers"

export interface DailyAccountingDraftDialogProps {
  draft: AccountingDraft | null
  collecting: boolean
  saving: boolean
  detailsOpen: boolean
  collectingChannelID: number | null
  editingChannelID: number | null
  editingChannelCost: string
  onDetailsOpenChange: (open: boolean) => void
  onDraftChange: (next: AccountingDraft | null) => void
  onEditingChannelCostChange: (value: string) => void
  onStartEditingChannel: (channel: OHLaoDailyAccountingChannelDetail) => void
  onConfirmChannelDetail: (channelID: number, costValue?: string) => void
  onCollectUpstreamChannel: (channelID: number, force?: boolean) => void
  onSaveDraft: () => void
  onClose: () => void
}

/** 每日账目核对、渠道明细校准与人工保存弹窗。 */
export function DailyAccountingDraftDialog({
  draft,
  collecting,
  saving,
  detailsOpen,
  collectingChannelID,
  editingChannelID,
  editingChannelCost,
  onDetailsOpenChange,
  onDraftChange,
  onEditingChannelCostChange,
  onStartEditingChannel,
  onConfirmChannelDetail,
  onCollectUpstreamChannel,
  onSaveDraft,
  onClose,
}: DailyAccountingDraftDialogProps) {
  const draftRevenue = parseAmount(draft?.customerRevenue ?? "")
  const draftChannelCost = parseAmount(draft?.channelCost ?? "")
  const draftExternalCost = parseAmount(draft?.externalCost ?? "")
  const draftAdministratorCost = parseAmount(draft?.administratorCost ?? "")
  const draftChannelMargin = draftRevenue != null && draftChannelCost != null ? draftRevenue - draftChannelCost : null
  const draftProfit = draftRevenue != null && draftChannelCost != null && draftExternalCost != null
    ? draftRevenue - draftChannelCost - draftExternalCost
    : null
  const upstreamCollecting = collectingChannelID != null
  const inputDisabled = collecting || upstreamCollecting || saving || draft?.mode === "view"
  const pendingChannelCount = draft?.channelDetails.filter(
    (item) => hasChannelActivity(item) && (Boolean(item.collection_error) || !item.cost_coverage_complete),
  ).length ?? 0

  return (
    <Dialog open={Boolean(draft)} onOpenChange={(open) => { if (!open && !saving) onClose() }}>
      <DialogContent stickyLayout className="max-h-[90vh] w-[calc(100vw-2rem)] max-w-[calc(100vw-2rem)] sm:max-w-6xl">
        <DialogHeader className="shrink-0 border-b border-border/70 px-4 py-3.5 sm:px-6">
          <DialogTitle>
            {draft?.mode === "create" ? "确认每日账目" : draft?.mode === "edit" ? "修改已结账日账" : "查看已结账日账"}
          </DialogTitle>
          <DialogDescription className="sr-only">
            确认当日收入、成本与明细。
          </DialogDescription>
        </DialogHeader>
        {draft ? (
          <>
          <DialogBody className="min-w-0 space-y-4">
            <div className="flex flex-wrap items-center justify-between gap-2 border-b border-border pb-3">
              <div>
                <p className="font-semibold">{displayDate(draft.businessDate)}</p>
                <p className="text-xs text-muted-foreground">
                  {collecting
                    ? "正在重算本地账目..."
                    : upstreamCollecting
                      ? "正在读取单个渠道的上游使用记录..."
                      : draft.sourceGeneratedAt
                        ? `采集于 ${relativeTime(draft.sourceGeneratedAt)}`
                        : "手工核对"}
                </p>
              </div>
              <UiBadge variant="dot" tone={draft.mode === "view" ? "success" : "warning"}>
                {draft.mode === "view" ? "已结账" : draft.mode === "edit" ? "修改中" : "待确认"}
              </UiBadge>
            </div>

            {collecting ? (
              <div className="flex h-36 items-center justify-center gap-2 text-sm text-muted-foreground">
                <LoaderCircle className="size-4 animate-spin" />正在读取当天收入、成本和渠道明细
              </div>
            ) : (
              <>
                <div className="grid grid-cols-1 gap-3 sm:grid-cols-2 lg:grid-cols-4">
                  <AmountField label="客户收入" value={draft.customerRevenue} disabled={inputDisabled} onChange={(value) => onDraftChange({ ...draft, customerRevenue: value })} />
                  <AmountField label="渠道成本" value={draft.channelCost} disabled={inputDisabled} onChange={(value) => onDraftChange({ ...draft, channelCost: value })} />
                  <AmountField label="外购成本" value={draft.externalCost} disabled={inputDisabled} onChange={(value) => onDraftChange({ ...draft, externalCost: value })} />
                  <AmountField label="管理员成本" value={draft.administratorCost} disabled={inputDisabled} onChange={(value) => onDraftChange({ ...draft, administratorCost: value })} />
                </div>

                <div className="grid grid-cols-2 gap-2 border-y border-border py-3 text-sm lg:grid-cols-4">
                  <ResultMetric label="渠道价差毛利" value={draftChannelMargin} />
                  <ResultMetric label="管理员使用（单列）" value={draftAdministratorCost} muted />
                  <ResultMetric label="外购成本核减" value={draftExternalCost == null ? null : -draftExternalCost} muted />
                  <ResultMetric label="最终利润" value={draftProfit} strong />
                </div>

                <Collapsible open={detailsOpen} onOpenChange={onDetailsOpenChange} className="min-w-0 max-w-full">
                  <CollapsibleTrigger asChild>
                    <Button variant="ghost" className="h-8 w-full justify-between px-2 text-sm">
                      <span className="flex items-center gap-2">
                        渠道明细（{draft.channelDetails.length}）
                        {pendingChannelCount > 0 ? (
                          <UiBadge variant="dot" tone="warning" mono>待核对 {pendingChannelCount}</UiBadge>
                        ) : (
                          <UiBadge variant="dot" tone="success">已核对</UiBadge>
                        )}
                      </span>
                      {detailsOpen ? <ChevronDown className="size-4" /> : <ChevronRight className="size-4" />}
                    </Button>
                  </CollapsibleTrigger>
                  <CollapsibleContent className="max-h-[55vh] min-w-0 max-w-full overflow-auto border-y border-border">
                    <Table className="min-w-[1120px]">
                      <TableHeader className="bg-muted/35">
                        <TableRow>
                          <TableHead>渠道</TableHead>
                          <TableHead className="text-right">客户收入</TableHead>
                          <TableHead className="text-right">管理员使用</TableHead>
                          <TableHead className="text-right">渠道成本</TableHead>
                          <TableHead className="text-right">渠道毛利</TableHead>
                          <TableHead className="text-right" title="渠道毛利 ÷ 客户收入">毛利率</TableHead>
                          <TableHead className="text-right">上游请求</TableHead>
                          <TableHead className="w-[190px] pr-4 text-right">操作</TableHead>
                        </TableRow>
                      </TableHeader>
                      <TableBody>
                        {draft.channelDetails.map((item) => {
                          const active = hasChannelActivity(item)
                          const needsCalibration = needsUpstreamCalibration(item)
                          const needsConfirmation = active && !item.cost_coverage_complete
                          const editing = editingChannelID === item.channel_id
                          const marginRate = item.customer_revenue > accountingDifferenceEpsilon
                            ? item.channel_margin / item.customer_revenue
                            : null
                          const sourceLabel = hasTrustedNewAPIDailyCost(item)
                            ? "NewAPI 日账接口"
                            : item.cost_source === "upstream_usage_stats"
                              ? "上游使用记录统计"
                              : item.cost_source === "manual_confirmed"
                                ? "人工已确认"
                                : item.cost_coverage_complete
                                  ? item.cost_source || "已采集"
                                  : active
                                    ? "成本待人工确认"
                                    : "无活动，已跳过"
                          const safeUsageURL = safeExternalURL(item.upstream_usage_url)
                          const rawCost = draft.rawChannelCosts?.[`${item.channel_id}:${item.channel_name}`]
                          const diff = rawCost != null ? item.channel_cost - rawCost : 0
                          const hasRawDiff = rawCost != null && Math.abs(diff) > accountingDifferenceEpsilon
                          return (
                            <TableRow key={`${item.channel_id}:${item.channel_name}`}>
                              <TableCell>
                                <div className="flex items-center gap-1.5">
                                  <p className="font-medium">{item.channel_name}</p>
                                  {item.image_requests ? (
                                    <UiBadge variant="compound" tone="accent" prefix="生图" mono>
                                      {item.images ?? item.image_requests}
                                    </UiBadge>
                                  ) : null}
                                  {safeUsageURL ? (
                                    <a href={safeUsageURL} target="_blank" rel="noopener noreferrer" className="inline-flex text-muted-foreground hover:text-foreground" title="打开上游使用记录">
                                      <ExternalLink className="size-3.5" />
                                    </a>
                                  ) : null}
                                </div>
                                <p
                                  className={cn("text-xs", item.collection_error ? "text-danger" : "text-muted-foreground")}
                                  title={item.collection_error}
                                >
                                  {item.collection_error ? humanizeCollectionError(item.collection_error) : sourceLabel}
                                </p>
                              </TableCell>
                              <TableCell className="text-right font-mono">{money(item.customer_revenue, { precise: true })}</TableCell>
                              <TableCell className="text-right font-mono">{money(item.administrator_cost, { precise: true })}</TableCell>
                              <TableCell className="text-right font-mono">
                                {editing ? (
                                  <input
                                    type="number"
                                    min="0"
                                    step="0.000001"
                                    inputMode="decimal"
                                    value={editingChannelCost}
                                    onWheel={(event) => event.currentTarget.blur()}
                                    onChange={(event) => onEditingChannelCostChange(event.target.value)}
                                    disabled={collectingChannelID != null}
                                    aria-label={`${item.channel_name} 渠道成本`}
                                    className="h-8 w-28 ops-radius border border-input bg-background px-2 text-right font-mono text-sm"
                                  />
                                ) : (
                                  <div>
                                    <p>{money(item.channel_cost, { precise: true })}</p>
                                    {hasRawDiff && rawCost != null ? (
                                      <p className="text-xs font-medium text-danger">
                                        原始 {money(rawCost, { precise: true })}（较原始 {diff > 0 ? "+" : ""}{money(diff, { precise: true })}）
                                      </p>
                                    ) : null}
                                  </div>
                                )}
                              </TableCell>
                              <TableCell className={cn("text-right font-mono", item.channel_margin < 0 ? "text-danger" : "text-success")}>
                                {money(item.channel_margin, { precise: true })}
                              </TableCell>
                              <TableCell
                                className={cn(
                                  "text-right font-mono",
                                  !active ? "text-muted-foreground" : needsConfirmation ? "text-warning" : item.channel_margin < 0 ? "text-danger" : "text-success",
                                )}
                                title="渠道毛利 ÷ 客户收入"
                              >
                                {percent(marginRate)}
                              </TableCell>
                              <TableCell className="text-right">{item.upstream_requests ?? item.requests}</TableCell>
                              <TableCell className="pr-4 text-right">
                                {editing ? (
                                  <div className="flex items-center justify-end gap-1.5">
                                    <Button variant="outline" size="sm" className="h-7 gap-1 px-2 text-xs" onClick={() => onCollectUpstreamChannel(item.channel_id, true)} disabled={collectingChannelID != null}>
                                      {collectingChannelID === item.channel_id ? <LoaderCircle className="size-3 animate-spin" /> : <RefreshCw className="size-3" />}
                                      {collectingChannelID === item.channel_id ? "采集中" : "重采"}
                                    </Button>
                                    <Button size="sm" className="h-7 px-2 text-xs" onClick={() => onConfirmChannelDetail(item.channel_id, editingChannelCost)} disabled={collectingChannelID != null}>
                                      确认修改
                                    </Button>
                                  </div>
                                ) : !active ? (
                                  <span className="text-xs text-muted-foreground">无需采集</span>
                                ) : needsCalibration ? (
                                  <div className="flex items-center justify-end gap-1.5">
                                    <Button variant="ghost" size="sm" className="h-7 px-2 text-xs" onClick={() => onConfirmChannelDetail(item.channel_id)} disabled={collectingChannelID != null}>确认</Button>
                                    <Button variant="outline" size="sm" className="h-7 gap-1 px-2 text-xs" onClick={() => onCollectUpstreamChannel(item.channel_id)} disabled={collectingChannelID != null}>
                                      {collectingChannelID === item.channel_id ? <LoaderCircle className="size-3 animate-spin" /> : item.collection_error ? <RefreshCw className="size-3" /> : <CloudDownload className="size-3" />}
                                      {collectingChannelID === item.channel_id ? "采集中" : item.collection_error ? "重试" : "校准"}
                                    </Button>
                                  </div>
                                ) : needsConfirmation ? (
                                  <Button variant="ghost" size="sm" className="h-7 px-2 text-xs" onClick={() => onConfirmChannelDetail(item.channel_id)} disabled={collectingChannelID != null}>确认</Button>
                                ) : (
                                  <div className="flex items-center justify-end gap-1.5">
                                    <span className="inline-flex items-center gap-1 text-xs text-success"><CheckCircle2 className="size-3" />已确认</span>
                                    <Button variant="ghost" size="sm" className="h-7 gap-1 px-2 text-xs" onClick={() => onStartEditingChannel(item)} disabled={collectingChannelID != null}>
                                      <Pencil className="size-3" />修改
                                    </Button>
                                  </div>
                                )}
                              </TableCell>
                            </TableRow>
                          )
                        })}
                        {draft.channelDetails.length === 0 ? (
                          <TableRow>
                            <TableCell colSpan={8} className="h-20 text-center text-sm text-muted-foreground">当天没有可归属的渠道明细。</TableCell>
                          </TableRow>
                        ) : null}
                      </TableBody>
                    </Table>
                  </CollapsibleContent>
                </Collapsible>

                <label className="grid gap-1.5 text-sm font-medium">
                  结账备注
                  <textarea
                    value={draft.note}
                    onChange={(event) => onDraftChange({ ...draft, note: event.target.value })}
                    disabled={inputDisabled}
                    placeholder="记录人工补正或核对依据"
                    className="min-h-16 resize-y ops-radius border border-input bg-background px-2 py-2 text-sm disabled:bg-muted/50 disabled:text-muted-foreground"
                  />
                </label>
              </>
            )}
          </DialogBody>
          <DialogFooter className="shrink-0 flex-col gap-2 border-t border-border/70 px-4 py-3 sm:flex-row sm:items-center sm:justify-between sm:px-6">
            <p className="text-xs text-muted-foreground">
              {draft.mode === "edit"
                ? "点击「最终确认」将按以上数字更新当天已结账日账（版本号 +1），原始账保持不变。"
                : "仅对有活动且成本待确认的渠道逐条校准；0 成本无活动渠道不会发起采集。确认入账后数据不会自动改写。"}
            </p>
            <div className="flex w-full flex-wrap items-center justify-end gap-2 sm:w-auto sm:shrink-0">
              <Button type="button" variant="outline" size="sm" onClick={onClose} disabled={saving}>
                {draft.mode === "view" ? "关闭" : "取消"}
              </Button>
              {!collecting && draft.mode === "view" ? (
                <Button variant="outline" size="sm" className="gap-1.5" onClick={() => onDraftChange({ ...draft, mode: "edit" })} disabled={upstreamCollecting}>
                  <Pencil className="size-3.5" />手动调整
                </Button>
              ) : null}
              {!collecting && draft.mode !== "view" ? (
                <Button size="sm" className="min-w-[5.75rem] gap-1.5" onClick={onSaveDraft} disabled={saving || upstreamCollecting || editingChannelID != null} aria-busy={saving}>
                  {saving ? <LoaderCircle className="size-3.5 animate-spin" /> : <Save className="size-3.5" />}
                  {saving ? "保存中" : draft.mode === "edit" ? "最终确认" : "确认入账"}
                </Button>
              ) : null}
            </div>
          </DialogFooter>
          </>
        ) : null}
      </DialogContent>
    </Dialog>
  )
}

function AmountField({
  label,
  value,
  disabled,
  onChange,
}: {
  label: string
  value: string
  disabled: boolean
  onChange: (value: string) => void
}) {
  return (
    <label className="grid gap-1.5 text-xs font-medium text-muted-foreground">
      {label}
      <input
        type="number"
        min="0"
        step="0.000001"
        inputMode="decimal"
        value={value}
        onWheel={(event) => event.currentTarget.blur()}
        onChange={(event) => onChange(event.target.value)}
        disabled={disabled}
        className="h-9 ops-radius border border-input bg-background px-2 font-mono text-sm text-foreground disabled:bg-muted/50 disabled:text-muted-foreground"
      />
    </label>
  )
}

function ResultMetric({
  label,
  value,
  muted = false,
  strong = false,
}: {
  label: string
  value: number | null
  muted?: boolean
  strong?: boolean
}) {
  return (
    <div className="px-2">
      <p className="text-xs text-muted-foreground">{label}</p>
      <p className={cn("mt-1 font-mono tabular-nums", strong && "font-semibold", muted ? "text-muted-foreground" : value != null && value < 0 ? "text-danger" : "text-success")}>
        {value == null ? "-" : money(value, { precise: true })}
      </p>
    </div>
  )
}
