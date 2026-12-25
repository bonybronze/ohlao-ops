import { Fragment } from "react"
import {
  AlertTriangle,
  ArrowDownRight,
  ArrowUpRight,
  Calculator,
  CheckCircle2,
  ChevronDown,
  ChevronRight,
  Coins,
  Database,
  KeyRound,
  PlusCircle,
  Search,
  SlidersHorizontal,
  Sparkles,
  Trash2,
} from "lucide-react"

import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { CopyButton } from "@/components/ui/copy-button"
import { RouterSafeLink } from "@/components/ui/router-safe-link"
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table"
import { Tooltip, TooltipContent, TooltipProvider, TooltipTrigger } from "@/components/ui/tooltip"
import { money, relativeTime } from "@/lib/format"
import { cn } from "@/lib/utils"
import {
  billingLabel,
  buildChannelKeysLink,
  buildChannelPricingLink,
  buildKeyHubLink,
  fmtCompactPrice,
  fmtRatio,
  formatReferenceSummary,
  formatStandardOfferPrice,
  inferOfferUnitSuffix,
} from "./pricing"
import {
  BILLING_KIND_LABELS,
  CATEGORY_LABELS,
  CHANGE_STYLE_META,
  isPriceMismatchStatus,
  KEY_HEALTH_BADGE,
  type AggregatedUpstreamModel,
  type EnrichedUpstreamModelOffer,
  type ModelChangeStatus,
  type UpstreamModelChangeItem,
} from "./types"

export function ChangeBadge({
  status,
  summary,
  deltaPct,
}: {
  status?: ModelChangeStatus
  summary?: string
  deltaPct?: number
}) {
  if (!status) return null
  const meta = CHANGE_STYLE_META[status]
  if (!meta) return null
  const pctText =
    deltaPct != null && Number.isFinite(deltaPct) && Math.abs(deltaPct) >= 0.1
      ? `${deltaPct > 0 ? "+" : ""}${deltaPct.toFixed(1)}%`
      : ""
  return (
    <span
      title={summary || meta.label}
      className={cn(
        "inline-flex items-center gap-1 ops-radius border px-2 py-0.5 text-xs font-medium whitespace-nowrap",
        meta.badgeCls,
      )}
    >
      {status === "price_up" ? (
        <ArrowUpRight className="size-3 shrink-0" />
      ) : status === "price_down" ? (
        <ArrowDownRight className="size-3 shrink-0" />
      ) : status === "added" ? (
        <PlusCircle className="size-3 shrink-0" />
      ) : status === "removed" ? (
        <Trash2 className="size-3 shrink-0" />
      ) : null}
      <span>{meta.label}</span>
      {pctText ? <span className="font-mono tabular-nums">{pctText}</span> : null}
    </span>
  )
}

const CN_MODEL_1TO1_HINT =
  "国产模型按人民币面值 1:1 核验，不折美元。"

function StandardPriceBlock({ offer }: { offer: EnrichedUpstreamModelOffer }) {
  const std = formatStandardOfferPrice(offer)
  return (
    <div className="space-y-0.5">
      <div className="flex flex-wrap items-center gap-1.5">
        {std.isDefaultOfficial ? (
          <Badge
            variant="outline"
            className="ops-radius border-border bg-muted/50 px-2 py-0.5 text-xs font-medium text-foreground"
          >
            默认官价
          </Badge>
        ) : (
          <span
            className={cn(
              "font-mono text-sm font-semibold tabular-nums",
              std.isMismatch ? "text-danger" : "text-foreground",
            )}
          >
            {std.primary}
          </span>
        )}
        {std.isMismatch && std.mismatchLabel ? (
          <span
            className="inline-flex max-w-full items-center gap-1 ops-radius border border-danger/40 bg-danger/10 px-1.5 py-0.5 text-[0.7rem] font-semibold text-danger break-words"
            title={std.mismatchLabel}
          >
            <AlertTriangle className="size-3 shrink-0" />
            <span>{std.mismatchLabel}</span>
          </span>
        ) : std.isPeakValley ? (
          <Tooltip>
            <TooltipTrigger asChild>
              <Badge
                variant="outline"
                className="cursor-help ops-radius border-info/35 bg-info/10 px-1.5 py-0 text-[0.68rem] font-medium text-info"
                title={offer.price_vs_official_note || "主站合法峰谷官价档"}
              >
                {std.peakValleyLabel ?? "峰谷官价"}
              </Badge>
            </TooltipTrigger>
            <TooltipContent className="max-w-xs">
              {offer.price_vs_official_note || "该价格命中主站配置的合法峰谷官价档，不视为偏离官价"}
            </TooltipContent>
          </Tooltip>
        ) : std.cnTag ? (
          <Tooltip>
            <TooltipTrigger asChild>
              <Badge
                variant="outline"
                className="cursor-help ops-radius border-brand/25 bg-brand/6 px-1.5 py-0 text-[0.68rem] font-normal text-brand"
                title={CN_MODEL_1TO1_HINT}
              >
                {std.cnTag}
              </Badge>
            </TooltipTrigger>
            <TooltipContent className="max-w-xs">{CN_MODEL_1TO1_HINT}</TooltipContent>
          </Tooltip>
        ) : null}
      </div>
      {std.secondary ? (
        <div
          className={cn(
            "text-xs tabular-nums",
            std.isMismatch ? "text-danger/85" : "text-muted-foreground",
          )}
        >
          {std.secondary}
        </div>
      ) : null}
      {std.extraLines?.map((line) => (
        <div key={line} className="text-xs text-muted-foreground">
          {line}
        </div>
      ))}
    </div>
  )
}

function GroupRatioBlock({ offer }: { offer: EnrichedUpstreamModelOffer }) {
  const hasGroupRatio = offer.GroupRatio > 0
  const hasEff = offer.effective_official_ratio > 0
  const mismatch = isPriceMismatchStatus(offer.price_vs_official_status)
  const isPeakValley = offer.price_vs_official_status === "peak_valley"
  const hasDiscount = offer.channel_exchange_factor > 0 && Math.abs(offer.channel_exchange_factor - 1) > 0.001
  const showConverted = hasEff && (mismatch || isPeakValley || hasDiscount)
  const multPart = offer.standard_price_multiplier > 0 ? ` × 标准价系数 ${fmtRatio(offer.standard_price_multiplier)}` : ""

  if (!hasGroupRatio && !hasEff) {
    return <span className="font-mono text-sm text-muted-foreground">—</span>
  }

  return (
    <div className="space-y-0.5 text-right tabular-nums">
      <div className="font-mono text-sm font-semibold text-foreground">
        {hasGroupRatio ? fmtRatio(offer.effective_group_ratio) : "—"}
      </div>
      {showConverted ? (
        <div
          className={cn(
            "font-mono text-xs font-semibold",
            offer.standard_price_multiplier > 1.015 ? "text-danger" : "text-success",
          )}
          title={`折合我方官价倍率 = 分组倍率 ${fmtRatio(offer.effective_group_ratio)}${multPart}${hasDiscount ? ` × 渠道折算 ${fmtRatio(offer.channel_exchange_factor)}` : ""}`}
        >
          折合 {fmtRatio(offer.effective_official_ratio)}
        </div>
      ) : (
        <div className="text-[0.7rem] text-muted-foreground">
          {offer.is_default_official ? "按官价计" : "等官价倍率"}
        </div>
      )}
    </div>
  )
}

function OfferLinkageBadge({
  offer,
  isMainInstance = true,
}: {
  offer: EnrichedUpstreamModelOffer
  isMainInstance?: boolean
}) {
  const health = offer.key_health_flag ? KEY_HEALTH_BADGE[offer.key_health_flag] : undefined
  const keyTooltip = offer.key_names?.length ? `纳管密钥：${offer.key_names.join("、")}` : undefined
  const unitLabel = isMainInstance ? "号" : "渠道"

  const healthBadge = health ? (
    <Tooltip>
      <TooltipTrigger asChild>
        <span
          className={cn("inline-flex cursor-help ops-radius border px-1.5 py-0.5 text-[0.7rem] font-medium", health.cls)}
          title={health.hint}
        >
          {health.label}
        </span>
      </TooltipTrigger>
      <TooltipContent className="max-w-xs">{health.hint}</TooltipContent>
    </Tooltip>
  ) : null

  if (offer.key_status === "linked") {
    return (
      <div className="flex flex-wrap items-center gap-1.5" title={keyTooltip}>
        <span className="inline-flex items-center gap-1 ops-radius border border-success/35 bg-success/10 px-2 py-0.5 text-xs font-medium text-success">
          <CheckCircle2 className="size-3 shrink-0" />
          已接入 {offer.linked_account_count} {unitLabel}
        </span>
        {offer.standby_count > 0 ? (
          <Badge variant="outline" className="ops-radius border-brand/35 bg-brand/10 px-1.5 py-0.5 text-[0.7rem] text-brand">
            预备 {offer.standby_count}
          </Badge>
        ) : null}
        {healthBadge}
      </div>
    )
  }

  if (offer.key_status === "has_key") {
    return (
      <div className="flex flex-wrap items-center gap-1.5" title={keyTooltip}>
        <span className="inline-flex items-center gap-1 ops-radius border border-warning/35 bg-warning/10 px-2 py-0.5 text-xs font-medium text-warning">
          <KeyRound className="size-3 shrink-0" />
          {offer.key_count} 把 Key 未接入
        </span>
        {healthBadge}
      </div>
    )
  }

  return (
    <span className="inline-flex items-center gap-1 ops-radius border border-border/70 bg-muted/40 px-2 py-0.5 text-xs text-muted-foreground">
      未建该组 Key
    </span>
  )
}

function OfferQuickActions({
  offer,
  onOpenCalculator,
  onOpenPricingSync,
  sub2Enabled = true,
}: {
  offer: EnrichedUpstreamModelOffer
  onOpenCalculator?: (offer: EnrichedUpstreamModelOffer) => void
  onOpenPricingSync?: (offer: EnrichedUpstreamModelOffer) => void
  sub2Enabled?: boolean
}) {
  const keysTo = buildChannelKeysLink(offer.ChannelID, offer.GroupName)
  const hubTo = buildKeyHubLink(offer.ChannelName, offer.GroupName)
  const pricingTo = buildChannelPricingLink(offer.ChannelName)
  const canOpenCalculator =
    Boolean(onOpenCalculator) &&
    (offer.Category === "video" || offer.Category === "image" || offer.Category === "audio")
  const canSyncPrice = Boolean(sub2Enabled && onOpenPricingSync && !offer.is_default_official)

  return (
    <div className="flex flex-wrap items-center justify-end gap-1">
      {canSyncPrice ? (
        <Button
          type="button"
          variant="outline"
          size="sm"
          className="h-7 gap-1 ops-radius px-1.5 text-xs"
          title={`同步「${offer.ModelName}」单模型基准价到本站 Sub2API 分组`}
          onClick={() => onOpenPricingSync?.(offer)}
        >
          <SlidersHorizontal className="size-3" />
          同步价
        </Button>
      ) : null}
      {canOpenCalculator ? (
        <Button
          type="button"
          variant="outline"
          size="sm"
          className="h-7 gap-1 ops-radius px-2 text-xs"
          title="用该渠道、分组、模型打开媒体计价换算器（视频 / 图片 / 音频）"
          onClick={() => onOpenCalculator?.(offer)}
        >
          <Calculator className="size-3" />
          计价
        </Button>
      ) : null}
      {offer.key_status !== "none" ? (
        <Button asChild variant="outline" size="sm" className="h-7 gap-1 ops-radius px-1.5 text-xs">
          <RouterSafeLink to={hubTo} title="前往全网密钥池定位该渠道分组的纳管密钥">
            <Database className="size-3" />
            密钥池
          </RouterSafeLink>
        </Button>
      ) : null}
      <Button
        asChild
        variant={offer.key_status === "none" && offer.is_cheapest ? "default" : "outline"}
        size="sm"
        className="h-7 gap-1 ops-radius px-1.5 text-xs"
      >
        <RouterSafeLink
          to={keysTo}
          title={
            offer.key_status === "none"
              ? `前往「${offer.ChannelName}」单渠道密钥页为分组「${offer.GroupName}」创建或同步 Key`
              : `前往「${offer.ChannelName}」管理分组「${offer.GroupName}」的密钥`
          }
        >
          <KeyRound className="size-3" />
          {offer.key_status === "none" ? "去建 Key" : "管 Key"}
        </RouterSafeLink>
      </Button>
      {sub2Enabled ? (
        <Button asChild variant="ghost" size="icon-sm" className="size-7 ops-radius text-muted-foreground hover:text-foreground">
          <RouterSafeLink to={pricingTo} title={`前往实扣成本核验查看「${offer.ChannelName}」实扣与毛利`}>
            <Coins className="size-3.5" />
          </RouterSafeLink>
        </Button>
      ) : null}
    </div>
  )
}

export function AggregatedModelsTable({
  items,
  expandedKeys,
  onToggleExpand,
  onOpenCalculator,
  onOpenPricingSync,
  isMainInstance = true,
  sub2Enabled = true,
}: {
  items: AggregatedUpstreamModel[]
  expandedKeys: Set<string>
  onToggleExpand: (modelKey: string) => void
  onOpenCalculator?: (offer: EnrichedUpstreamModelOffer) => void
  onOpenPricingSync?: (offer: EnrichedUpstreamModelOffer) => void
  isMainInstance?: boolean
  sub2Enabled?: boolean
}) {
  return (
    <TooltipProvider delayDuration={180}>
      <div className="ops-radius border border-border/70">
      <Table className="w-full min-w-[860px] table-fixed" ariaLabel="上游模型聚合比价表">
        <colgroup>
          <col className="w-[26%]" />
          <col className="w-[18%]" />
          <col className="w-[15%]" />
          <col className="w-[17%]" />
          <col className="w-[13%]" />
          <col className="w-[11%]" />
        </colgroup>
        <TableHeader className="bg-muted/35">
          <TableRow>
            <TableHead>模型 / 厂商</TableHead>
            <TableHead>基准官价（每百万标准价）</TableHead>
            <TableHead>覆盖渠道与分组</TableHead>
            <TableHead>最低等效倍率</TableHead>
            <TableHead>我方接入态</TableHead>
            <TableHead className="text-right">异动 / 展开</TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
          {items.map((item) => {
            const expanded = expandedKeys.has(item.model_key)
            const best = item.best_offer
            const refSummary = formatReferenceSummary(item.reference_input_per_1m, item.reference_output_per_1m, {
              isCN: item.is_cn_model,
              cnMode: item.cn_conversion_mode,
              source: item.reference_source,
            })
            const changeMeta = item.primary_change ? CHANGE_STYLE_META[item.primary_change] : null
            const rowToneClass = changeMeta
              ? changeMeta.rowCls
              : item.has_price_mismatch
                ? "border-l-2 border-l-danger/70 bg-danger/[0.025] hover:bg-danger/[0.05]"
                : expanded
                  ? "bg-muted/30"
                  : ""

            return (
              <Fragment key={item.model_key}>
                <TableRow
                  data-expanded={expanded ? "true" : "false"}
                  onClick={() => onToggleExpand(item.model_key)}
                  className={cn("cursor-pointer select-none", rowToneClass)}
                >
                  <TableCell className="align-middle">
                    <div className="flex min-w-0 items-center gap-1.5">
                      <button
                        type="button"
                        aria-label={expanded ? `收起 ${item.model_name} 渠道报价` : `展开 ${item.model_name} 渠道报价`}
                        aria-expanded={expanded}
                        onClick={(e) => {
                          e.stopPropagation()
                          onToggleExpand(item.model_key)
                        }}
                        className="inline-flex size-5 shrink-0 items-center justify-center rounded-[max(0px,calc(var(--ui-radius)-4px))] text-muted-foreground hover:bg-[var(--ops-state-hover)] hover:text-foreground"
                      >
                        {expanded ? <ChevronDown className="size-3.5" /> : <ChevronRight className="size-3.5" />}
                      </button>
                      <span
                        className="truncate font-mono text-sm font-semibold text-foreground"
                        title={item.model_name}
                      >
                        {item.model_name}
                      </span>
                      <span onClick={(e) => e.stopPropagation()} className="shrink-0">
                        <CopyButton
                          text={item.model_name}
                          toastLabel={`已复制模型名 ${item.model_name}`}
                          title="复制模型 ID"
                          ariaLabel={`复制 ${item.model_name}`}
                          className="size-6 text-muted-foreground hover:text-foreground"
                        />
                      </span>
                    </div>
                    <div className="mt-1 flex flex-wrap items-center gap-1.5 pl-6">
                      {item.vendor ? (
                        <Badge variant="outline" className="ops-radius px-1.5 py-0 text-[0.7rem] font-normal">
                          {item.vendor}
                        </Badge>
                      ) : null}
                      <Badge
                        variant={item.category === "video" || item.category === "image" ? "default" : "secondary"}
                        className="ops-radius px-1.5 py-0 text-[0.7rem] font-normal"
                      >
                        {CATEGORY_LABELS[item.category] ?? item.category ?? "文本"}
                      </Badge>
                      {item.is_cn_model ? (
                        <Tooltip>
                          <TooltipTrigger asChild>
                            <Badge
                              variant="outline"
                              className="cursor-help ops-radius border-brand/25 bg-brand/6 px-1.5 py-0 text-[0.68rem] font-normal text-brand"
                              title={CN_MODEL_1TO1_HINT}
                              onClick={(e) => e.stopPropagation()}
                            >
                              国模 1:1
                            </Badge>
                          </TooltipTrigger>
                          <TooltipContent className="max-w-xs">{CN_MODEL_1TO1_HINT}</TooltipContent>
                        </Tooltip>
                      ) : null}
                      {item.has_price_mismatch ? (
                        <span
                          title={`以下渠道标准价与官价不一致：${(item.mismatch_channels ?? []).join("、")}`}
                          className="inline-flex items-center gap-1 ops-radius border border-danger/40 bg-danger/10 px-1.5 py-0 text-[0.7rem] font-semibold text-danger"
                        >
                          <AlertTriangle className="size-3 shrink-0" />
                          {item.mismatch_offer_count} 组偏离官价
                        </span>
                      ) : null}
                    </div>
                  </TableCell>

                  <TableCell className="whitespace-normal align-middle">
                    <div
                      className={cn(
                        "font-mono text-sm font-semibold tabular-nums",
                        refSummary.hasRef ? "text-foreground" : "text-muted-foreground",
                      )}
                    >
                      {refSummary.primary}
                    </div>
                    <div className="mt-0.5 text-xs text-muted-foreground">
                      {refSummary.secondary || (BILLING_KIND_LABELS[item.billing_kind] ?? "按 Token")}
                    </div>
                  </TableCell>

                  <TableCell className="whitespace-normal align-middle">
                    <div className="text-sm font-medium text-foreground tabular-nums">
                      {item.channel_count} 渠道 · {item.offer_count} 报价
                    </div>
                    <div className="mt-1 flex flex-wrap items-center gap-1">
                      {(item.channels ?? []).slice(0, 3).map((chName) => (
                        <Badge
                          key={chName}
                          variant="outline"
                          className={cn(
                            "max-w-[92px] truncate ops-radius px-1.5 py-0 text-[0.7rem] font-normal",
                            item.mismatch_channels?.includes(chName)
                              ? "border-danger/40 bg-danger/8 text-danger"
                              : "text-muted-foreground",
                          )}
                          title={
                            item.mismatch_channels?.includes(chName)
                              ? `${chName}（标准价偏离官价）`
                              : chName
                          }
                        >
                          {chName}
                        </Badge>
                      ))}
                      {(item.channels?.length ?? 0) > 3 ? (
                        <span className="text-[0.7rem] text-muted-foreground">+{(item.channels?.length ?? 0) - 3}</span>
                      ) : null}
                    </div>
                  </TableCell>

                  <TableCell className="whitespace-normal align-middle">
                    {best ? (
                      <div className="space-y-0.5">
                        <div className="flex flex-wrap items-center gap-1.5">
                          <span className="font-mono text-sm font-semibold text-success tabular-nums">
                            {best.effective_official_ratio > 0
                              ? fmtRatio(best.effective_official_ratio)
                              : best.effective_unit_price > 0
                                ? `${fmtCompactPrice(
                                    best.effective_unit_price,
                                    best.price_currency === "CNY" ? "CNY" : "USD",
                                  )} / ${inferOfferUnitSuffix(best)}`
                                : "—"}
                          </span>
                          {item.price_spread_ratio >= 1.25 ? (
                            <Badge
                              variant="outline"
                              className="ops-radius border-brand/30 bg-brand/8 px-1.5 py-0 text-[0.68rem] font-medium text-brand"
                              title={`同模型跨渠道最高等效倍率为最低的 ${item.price_spread_ratio.toFixed(1)} 倍`}
                            >
                              价差 {item.price_spread_ratio.toFixed(1)}×
                            </Badge>
                          ) : null}
                        </div>
                        <div
                          className="truncate text-xs text-muted-foreground"
                          title={`${best.ChannelName} · ${best.GroupName}`}
                        >
                          {best.ChannelName} · {best.GroupName || "默认分组"}
                        </div>
                        {isPriceMismatchStatus(best.price_vs_official_status) && best.GroupRatio > 0 ? (
                          <div className="font-mono text-[0.7rem] text-danger">
                            组 {fmtRatio(best.effective_group_ratio)} × 标价 {fmtRatio(best.standard_price_multiplier)}
                          </div>
                        ) : null}
                      </div>
                    ) : (
                      <span className="text-xs text-muted-foreground">—</span>
                    )}
                  </TableCell>

                  <TableCell className="whitespace-normal align-middle">
                    <div className="flex flex-col items-start gap-1">
                      {item.linkage_status === "linked" ? (
                        <span className="inline-flex items-center gap-1 ops-radius border border-success/35 bg-success/10 px-2 py-0.5 text-xs font-medium text-success">
                          <CheckCircle2 className="size-3 shrink-0" />
                          已接入 {item.linked_offer_count}/{item.offer_count}
                        </span>
                      ) : item.linkage_status === "has_key" ? (
                        <span className="inline-flex items-center gap-1 ops-radius border border-warning/35 bg-warning/10 px-2 py-0.5 text-xs font-medium text-warning">
                          <KeyRound className="size-3 shrink-0" />
                          有 Key 未接入
                        </span>
                      ) : (
                        <span className="inline-flex items-center ops-radius border border-border/70 bg-muted/40 px-2 py-0.5 text-xs text-muted-foreground">
                          未接入
                        </span>
                      )}
                      {item.best_offer_unlinked ? (
                        <span className="inline-flex items-center gap-1 text-[0.72rem] font-medium text-brand">
                          <Sparkles className="size-3 shrink-0" />
                          最优未接入
                        </span>
                      ) : null}
                    </div>
                  </TableCell>

                  <TableCell className="text-right align-middle">
                    <div className="flex flex-col items-end gap-1">
                      {item.has_change && item.primary_change ? (
                        <ChangeBadge
                          status={item.primary_change}
                          summary={
                            [
                              item.change_counts?.price_up ? `涨价 ${item.change_counts.price_up}` : "",
                              item.change_counts?.price_down ? `降价 ${item.change_counts.price_down}` : "",
                              item.change_counts?.added ? `新增 ${item.change_counts.added}` : "",
                              item.change_counts?.changed ? `变更 ${item.change_counts.changed}` : "",
                            ]
                              .filter(Boolean)
                              .join(" · ")
                          }
                        />
                      ) : null}
                      <span className="text-xs text-muted-foreground">
                        {expanded ? "收起比价" : `比价 (${item.offer_count})`}
                      </span>
                    </div>
                  </TableCell>
                </TableRow>

                {expanded ? (
                  <TableRow className="bg-muted/20 hover:bg-[var(--ops-state-hover)]">
                    <TableCell colSpan={6} className="p-0 whitespace-normal">
                      <div className="border-t border-border/60 bg-background/60 px-4 py-3">
                        <div className="mb-2 flex flex-wrap items-center justify-between gap-2 text-xs text-muted-foreground">
                          <span>
                            <strong className="font-mono text-foreground">{item.model_name}</strong> 标准价与倍率对比，偏离官价标红。
                          </span>
                          {refSummary.hasRef ? (
                            <span className="font-mono text-foreground">
                              基准官价：{refSummary.primary}
                            </span>
                          ) : null}
                        </div>

                        <div className="ops-radius border border-border/70 bg-card">
                          <Table className="w-full min-w-[840px] table-fixed" ariaLabel={`${item.model_name} 各渠道标准价对照明细`}>
                            <colgroup>
                              <col className="w-[15%]" />
                              <col className="w-[16%]" />
                              <col className="w-[22%]" />
                              <col className="w-[12%]" />
                              <col className="w-[16%]" />
                              <col className="w-[19%]" />
                            </colgroup>
                            <TableHeader className="bg-muted/35">
                              <TableRow>
                                <TableHead>上游渠道 / 余额</TableHead>
                                <TableHead>上游分组 / 说明</TableHead>
                                <TableHead>上游标准价</TableHead>
                                <TableHead className="text-right">分组 / 折合倍率</TableHead>
                                <TableHead>密钥与本站联动</TableHead>
                                <TableHead className="text-right">快捷联动</TableHead>
                              </TableRow>
                            </TableHeader>
                            <TableBody>
                              {(item.offers ?? []).map((offer) => {
                                const rowChangeMeta = offer.ChangeStatus ? CHANGE_STYLE_META[offer.ChangeStatus] : null
                                const mismatch = isPriceMismatchStatus(offer.price_vs_official_status)
                                return (
                                  <TableRow
                                    key={`${offer.ChannelID}:${offer.GroupName}:${offer.ID}`}
                                    className={cn(
                                      rowChangeMeta
                                        ? rowChangeMeta.rowCls
                                        : mismatch
                                          ? "border-l-2 border-l-danger bg-danger/[0.035] hover:bg-danger/[0.07]"
                                          : "",
                                    )}
                                  >
                                    <TableCell className="align-middle">
                                      <div className="flex items-center gap-1.5">
                                        <span className="truncate text-sm font-medium text-foreground" title={offer.ChannelName}>
                                          {offer.ChannelName}
                                        </span>
                                        {offer.is_cheapest ? (
                                          <Badge className="shrink-0 ops-radius border border-success/35 bg-success/15 px-1.5 py-0 text-[0.68rem] font-semibold text-success shadow-none hover:bg-success/15">
                                            最低
                                          </Badge>
                                        ) : null}
                                      </div>
                                      <div className="mt-0.5 truncate text-xs text-muted-foreground tabular-nums">
                                        {offer.channel_balance != null ? `余额 ${money(offer.channel_balance)}` : "余额未知"}
                                        {offer.channel_discount_rate > 0 && Math.abs(offer.channel_discount_rate - 1) > 0.001
                                          ? ` · ${(offer.channel_discount_rate * 10).toFixed(1)}折`
                                          : ""}
                                      </div>
                                    </TableCell>

                                    <TableCell className="whitespace-normal align-middle">
                                      <div className="flex flex-wrap items-center gap-1">
                                        <Badge variant="secondary" className="max-w-full truncate ops-radius px-2 py-0.5 text-xs font-normal" title={offer.GroupName}>
                                          {offer.GroupName || "默认分组"}
                                        </Badge>
                                        {offer.ChangeStatus ? (
                                          <ChangeBadge status={offer.ChangeStatus} summary={offer.ChangeSummary} />
                                        ) : null}
                                      </div>
                                      {offer.ChangeSummary ? (
                                        <div className="mt-0.5 text-xs font-medium text-foreground/85">{offer.ChangeSummary}</div>
                                      ) : offer.Description ? (
                                        <div className="mt-0.5 line-clamp-1 text-xs text-muted-foreground" title={offer.Description}>
                                          {offer.Description}
                                        </div>
                                      ) : null}
                                    </TableCell>

                                    <TableCell className="whitespace-normal align-middle">
                                      <StandardPriceBlock offer={offer} />
                                    </TableCell>

                                    <TableCell className="align-middle">
                                      <GroupRatioBlock offer={offer} />
                                    </TableCell>

                                    <TableCell className="whitespace-normal align-middle">
                                      <OfferLinkageBadge offer={offer} isMainInstance={isMainInstance} />
                                    </TableCell>

                                    <TableCell className="text-right align-middle">
                                      <OfferQuickActions
                                        offer={offer}
                                        onOpenCalculator={onOpenCalculator}
                                        onOpenPricingSync={onOpenPricingSync}
                                        sub2Enabled={sub2Enabled}
                                      />
                                    </TableCell>
                                  </TableRow>
                                )
                              })}
                            </TableBody>
                          </Table>
                        </div>
                      </div>
                    </TableCell>
                  </TableRow>
                ) : null}
              </Fragment>
            )
          })}
        </TableBody>
      </Table>
    </div>
    </TooltipProvider>
  )
}

export function DetailOffersTable({
  items,
  onOpenCalculator,
  onOpenPricingSync,
  isMainInstance = true,
  sub2Enabled = true,
}: {
  items: EnrichedUpstreamModelOffer[]
  onOpenCalculator?: (offer: EnrichedUpstreamModelOffer) => void
  onOpenPricingSync?: (offer: EnrichedUpstreamModelOffer) => void
  isMainInstance?: boolean
  sub2Enabled?: boolean
}) {
  return (
    <TooltipProvider delayDuration={180}>
      <div className="ops-radius border border-border/70">
      <Table className="w-full min-w-[920px] table-fixed" ariaLabel="上游模型全量明细表">
        <colgroup>
          <col className="w-[12%]" />
          <col className="w-[12%]" />
          <col className="w-[19%]" />
          <col className="w-[21%]" />
          <col className="w-[9%]" />
          <col className="w-[12%]" />
          <col className="w-[15%]" />
        </colgroup>
        <TableHeader className="bg-muted/35">
          <TableRow>
            <TableHead>渠道 / 余额</TableHead>
            <TableHead>上游分组</TableHead>
            <TableHead>模型 / 厂商</TableHead>
            <TableHead>上游标准价（偏离官价标红）</TableHead>
            <TableHead className="text-right">分组 / 折合</TableHead>
            <TableHead>接入状态</TableHead>
            <TableHead className="text-right">联动操作</TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
          {items.map((row) => {
            const changeMeta = row.ChangeStatus ? CHANGE_STYLE_META[row.ChangeStatus] : null
            const mismatch = isPriceMismatchStatus(row.price_vs_official_status)
            return (
              <TableRow
                key={row.ID}
                className={cn(
                  changeMeta
                    ? changeMeta.rowCls
                    : mismatch
                      ? "border-l-2 border-l-danger bg-danger/[0.035] hover:bg-danger/[0.07]"
                      : "",
                )}
              >
                <TableCell className="align-middle">
                  <div className="truncate text-sm font-medium text-foreground" title={row.ChannelName}>
                    {row.ChannelName}
                  </div>
                  <div className="mt-0.5 truncate text-xs text-muted-foreground tabular-nums">
                    {row.channel_balance != null ? `余额 ${money(row.channel_balance)}` : "余额未知"}
                  </div>
                </TableCell>
                <TableCell className="whitespace-normal align-middle">
                  <Badge variant="secondary" className="max-w-full truncate ops-radius px-2 py-0.5 text-xs font-normal" title={row.GroupName}>
                    {row.GroupName || "默认分组"}
                  </Badge>
                  {row.Description ? (
                    <div className="mt-0.5 line-clamp-1 text-xs text-muted-foreground" title={row.Description}>
                      {row.Description}
                    </div>
                  ) : null}
                </TableCell>
                <TableCell className="align-middle">
                  <div className="flex min-w-0 items-center gap-1">
                    <span className="truncate font-mono text-sm font-semibold text-foreground" title={row.ModelName}>
                      {row.ModelName}
                    </span>
                    <CopyButton
                      text={row.ModelName}
                      toastLabel={`已复制模型名 ${row.ModelName}`}
                      title="复制模型 ID"
                      ariaLabel={`复制 ${row.ModelName}`}
                      className="size-6 shrink-0 text-muted-foreground hover:text-foreground"
                    />
                  </div>
                  <div className="mt-0.5 flex flex-wrap items-center gap-1.5 text-xs text-muted-foreground">
                    <span>{row.Vendor || "—"}</span>
                    <span>·</span>
                    <span>{CATEGORY_LABELS[row.Category] ?? row.Category}</span>
                    <span>·</span>
                    <span>{billingLabel(row)}</span>
                    {row.ChangeStatus ? <ChangeBadge status={row.ChangeStatus} summary={row.ChangeSummary} /> : null}
                  </div>
                </TableCell>
                <TableCell className="whitespace-normal align-middle">
                  <StandardPriceBlock offer={row} />
                </TableCell>
                <TableCell className="align-middle">
                  <GroupRatioBlock offer={row} />
                </TableCell>
                <TableCell className="whitespace-normal align-middle">
                  <OfferLinkageBadge offer={row} isMainInstance={isMainInstance} />
                </TableCell>
                <TableCell className="text-right align-middle">
                  <OfferQuickActions
                    offer={row}
                    onOpenCalculator={onOpenCalculator}
                    onOpenPricingSync={onOpenPricingSync}
                    sub2Enabled={sub2Enabled}
                  />
                </TableCell>
              </TableRow>
            )
          })}
        </TableBody>
      </Table>
    </div>
    </TooltipProvider>
  )
}

export function RecentChangesTable({
  items,
  onInspectModel,
}: {
  items: UpstreamModelChangeItem[]
  onInspectModel: (modelName: string) => void
}) {
  return (
    <div className="ops-radius border border-border/70">
      <Table className="w-full min-w-[860px] table-fixed" ariaLabel="上游模型近期异动表">
        <colgroup>
          <col className="w-[12%]" />
          <col className="w-[22%]" />
          <col className="w-[18%]" />
          <col className="w-[26%]" />
          <col className="w-[10%]" />
          <col className="w-[12%]" />
        </colgroup>
        <TableHeader className="bg-muted/35">
          <TableRow>
            <TableHead>异动类型</TableHead>
            <TableHead>模型 / 厂商</TableHead>
            <TableHead>渠道 / 分组</TableHead>
            <TableHead>变动详情（前 → 后）</TableHead>
            <TableHead>发现时间</TableHead>
            <TableHead className="text-right">联动定位</TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
          {items.map((item) => {
            const changeMeta = CHANGE_STYLE_META[item.change_type]
            return (
              <TableRow key={item.id} className={cn(changeMeta?.rowCls)}>
                <TableCell className="align-middle">
                  <ChangeBadge status={item.change_type} summary={item.change_summary} deltaPct={item.delta_pct} />
                </TableCell>
                <TableCell className="align-middle">
                  <div
                    className={cn(
                      "truncate font-mono text-sm font-semibold text-foreground",
                      item.change_type === "removed" && "line-through text-muted-foreground",
                    )}
                    title={item.model_name}
                  >
                    {item.model_name}
                  </div>
                  <div className="mt-0.5 text-xs text-muted-foreground">
                    {item.vendor || "—"} · {CATEGORY_LABELS[item.category] ?? item.category ?? "文本"}
                  </div>
                </TableCell>
                <TableCell className="whitespace-normal align-middle">
                  <div className="truncate text-sm font-medium text-foreground" title={item.channel_name}>
                    {item.channel_name}
                  </div>
                  <div className="mt-0.5 truncate text-xs text-muted-foreground" title={item.group_name || "默认分组"}>
                    {item.group_name || "默认分组"}
                  </div>
                </TableCell>
                <TableCell className="whitespace-normal align-middle">
                  <div className="text-sm font-medium text-foreground">{item.change_summary}</div>
                  {item.before_metric || item.after_metric ? (
                    <div className="mt-0.5 font-mono text-xs text-muted-foreground tabular-nums">
                      {item.before_metric || "—"} → {item.after_metric || "—"}
                    </div>
                  ) : null}
                </TableCell>
                <TableCell className="text-xs text-muted-foreground align-middle tabular-nums">
                  {relativeTime(item.detected_at)}
                </TableCell>
                <TableCell className="text-right align-middle">
                  <div className="flex items-center justify-end gap-1">
                    {item.change_type !== "removed" ? (
                      <Button
                        type="button"
                        variant="outline"
                        size="sm"
                        className="h-7 gap-1 ops-radius px-2 text-xs"
                        onClick={() => onInspectModel(item.model_name)}
                      >
                        <Search className="size-3" />
                        比价
                      </Button>
                    ) : null}
                    <Button asChild variant="ghost" size="sm" className="h-7 gap-1 ops-radius px-2 text-xs">
                      <RouterSafeLink to={buildChannelKeysLink(item.channel_id, item.group_name)}>
                        <KeyRound className="size-3" />
                        管 Key
                      </RouterSafeLink>
                    </Button>
                  </div>
                </TableCell>
              </TableRow>
            )
          })}
        </TableBody>
      </Table>
    </div>
  )
}
