"use client"

import { useId } from "react"
import { monotoneCubicPath } from "@ai-design-system/effects"
import { ChevronRight } from "lucide-react"
import { Badge } from "@/components/ui/badge"
import { Card, CardContent } from "@/components/ui/card"
import type { OHLaoRealChannelPricingSummary } from "@/lib/api-types"
import { cnyMoney, decimal, formatRatio, money, officialDiscountLabel, relativeTime } from "@/lib/format"
import { cn } from "@/lib/utils"
import { percentText } from "@/features/ledger/accounting-range"
import {
  channelMonogram,
  compactRatio,
  feedTagClass,
  formatDriftPct,
  statusMeta,
} from "@/features/pricing/shared"

function MiniTrendSparkline({
  points,
  stroke,
}: {
  points?: number[]
  stroke: string
}) {
  const uid = useId().replace(/[^a-zA-Z0-9_-]/g, "")
  const valid = (points ?? []).filter((v) => Number.isFinite(v) && v > 0)
  if (valid.length < 2) {
    return (
      <div className="mt-2 flex h-7 items-center text-[0.75rem] text-muted-foreground/70">
        近 50 次样本待累积
      </div>
    )
  }
  const w = 132
  const h = 28
  const padX = 4
  const padY = 4
  const min = Math.min(...valid)
  const max = Math.max(...valid)
  const flat = Math.abs(max - min) < 1e-6
  const span = Math.max(max - min, 0.02)
  const coords = valid.map((val, idx) => {
    const x = padX + (idx / (valid.length - 1)) * (w - padX * 2)
    const y = flat ? h / 2 : h - padY - ((val - min) / span) * (h - padY * 2)
    return { x, y }
  })
  const d =
    coords.length === 2
      ? `M ${coords[0].x.toFixed(2)} ${coords[0].y.toFixed(2)} L ${coords[1].x.toFixed(2)} ${coords[1].y.toFixed(2)}`
      : monotoneCubicPath(coords)
  const first = coords[0]
  const last = coords[coords.length - 1]
  const baselineY = h - 1.5
  const area = `${d} L ${last.x.toFixed(2)} ${baselineY.toFixed(2)} L ${first.x.toFixed(2)} ${baselineY.toFixed(2)} Z`

  return (
    <svg viewBox={`0 0 ${w} ${h}`} className="mt-1.5 h-7 w-full overflow-visible" aria-hidden="true">
      <defs>
        <linearGradient id={`spark-${uid}`} x1="0" y1="0" x2="0" y2="1">
          <stop offset="0%" stopColor={stroke} stopOpacity="0.18" />
          <stop offset="100%" stopColor={stroke} stopOpacity="0" />
        </linearGradient>
      </defs>
      <line
        x1={padX}
        y1={baselineY}
        x2={w - padX}
        y2={baselineY}
        stroke="var(--border)"
        strokeOpacity="0.55"
        strokeWidth="0.75"
        strokeDasharray="2 3"
      />
      <path d={area} fill={`url(#spark-${uid})`} />
      <path d={d} fill="none" stroke={stroke} strokeWidth="1.5" strokeLinecap="round" strokeLinejoin="round" />
      <circle cx={last.x} cy={last.y} r="2.25" fill={stroke} stroke="var(--card)" strokeWidth="1.25" />
    </svg>
  )
}

export interface PricingChannelCardsGridProps {
  channels: OHLaoRealChannelPricingSummary[]
  onSelectChannel: (channelId: number) => void
}

/**
 * 上游真实倍率核验卡片网格：展示抽样偏差、趋势迷你图、样本毛利与各分组最新倍率胶囊。
 */
export function PricingChannelCardsGrid({
  channels,
  onSelectChannel,
}: PricingChannelCardsGridProps) {
  return (
    <div className="grid grid-cols-1 gap-3 md:grid-cols-2 xl:grid-cols-3 @min-[1440px]:grid-cols-4">
      {channels.map((ch) => {
        const meta = statusMeta(ch.health_status)
        const mono = channelMonogram(ch.channel_name)
        const groups = ch.groups ?? []
        const topGroups = groups.slice(0, 5)
        const moreGroups = Math.max(0, groups.length - topGroups.length)
        const activeHeadline =
          ch.ratio_drift_pct != null
            ? formatDriftPct(ch.ratio_drift_pct)
            : officialDiscountLabel(ch.official_discount_ratio)
        const priceFeed =
          ch.latest_feed && (ch.latest_feed.kind === "rate_up" || ch.latest_feed.kind === "rate_down")
            ? ch.latest_feed
            : null

        return (
          <Card
            key={ch.channel_id}
            role="button"
            tabIndex={0}
            aria-label={`查看渠道 ${ch.channel_name} 实扣核验明细`}
            onClick={() => onSelectChannel(ch.channel_id)}
            onKeyDown={(event) => {
              if (event.key === "Enter" || event.key === " ") {
                event.preventDefault()
                onSelectChannel(ch.channel_id)
              }
            }}
            className={cn(
              "ops-surface ops-card-motion ops-cv-card group flex cursor-pointer flex-col justify-between rounded-[var(--ui-panel-radius)] border py-0 shadow-none transition-colors hover:border-brand/50 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-brand/45",
              meta.cardBorder,
              ch.health_status === "abnormal"
                ? "ops-card-breathe-danger"
                : ch.health_status === "fluctuating"
                  ? "ops-card-breathe-warning"
                  : ch.health_status === "healthy"
                    ? "ops-card-breathe-success"
                    : "",
            )}
          >
            <CardContent className="flex h-full flex-col justify-between gap-3 p-4">
              <div className="flex items-start justify-between gap-2.5">
                <div className="flex min-w-0 items-center gap-2.5">
                  <div
                    className={cn(
                      "flex size-10 shrink-0 items-center justify-center rounded-[var(--ui-radius)] border bg-gradient-to-br font-mono text-sm font-bold",
                      mono.cls,
                    )}
                  >
                    {mono.letter}
                  </div>
                  <div className="min-w-0">
                    <h2 className="truncate text-sm font-semibold text-foreground" title={ch.channel_name}>
                      {ch.channel_name}
                    </h2>
                    <p
                      className="mt-0.5 truncate font-mono text-[0.75rem] text-muted-foreground"
                      title={`${ch.site_host || ch.channel_type} · ¥${decimal(ch.effective_quota_cny_rate, 2)}/刀`}
                    >
                      {ch.site_host || ch.channel_type} · ¥{decimal(ch.effective_quota_cny_rate, 2)}/刀
                    </p>
                  </div>
                </div>

                <Badge variant="outline" className={cn("shrink-0 gap-1.5 text-[0.75rem]", meta.badge)}>
                  <span
                    className={cn(
                      "size-1.5 rounded-full",
                      meta.dot,
                      ch.health_status !== "idle" && "ops-dot-breathe",
                    )}
                  />
                  {meta.label}
                </Badge>
              </div>

              {ch.abnormal_reasons && ch.abnormal_reasons.length > 0 ? (
                <p
                  title={ch.abnormal_reasons.join("；")}
                  className={cn("truncate rounded-[var(--ui-radius)] border px-2 py-0.5 text-[0.75rem] leading-tight", meta.badge)}
                >
                  {ch.abnormal_reasons[0]}
                </p>
              ) : null}

              <div className="grid grid-cols-2 divide-x divide-border/70 rounded-[var(--ui-radius)] border border-border/60 bg-muted/30 p-3">
                <div className="min-w-0 pr-3">
                  <p className="text-[0.75rem] text-muted-foreground">
                    {ch.ratio_drift_pct != null ? "样本偏差 (vs 标称)" : "标称折合官价"}
                  </p>
                  <div className="mt-0.5 flex items-baseline gap-1.5">
                    <span
                      className={cn(
                        "font-mono text-lg font-bold leading-tight tabular-nums",
                        ch.health_status === "abnormal"
                          ? "text-danger"
                          : ch.health_status === "fluctuating"
                            ? "text-warning"
                            : "text-foreground",
                      )}
                    >
                      {activeHeadline}
                    </span>
                    {ch.ratio_drift_pct != null && ch.official_discount_ratio != null ? (
                      <span className="font-mono text-[0.75rem] text-muted-foreground">
                        {officialDiscountLabel(ch.official_discount_ratio)}
                      </span>
                    ) : null}
                  </div>
                  <p className="mt-0.5 truncate font-mono text-[0.75rem] text-muted-foreground tabular-nums">
                    实测 {ch.real_upstream_ratio != null ? `×${compactRatio(ch.real_upstream_ratio)}` : "—"} · 标称{" "}
                    {ch.nominal_upstream_ratio != null ? `×${compactRatio(ch.nominal_upstream_ratio)}` : "—"}
                  </p>
                  <MiniTrendSparkline points={ch.daily_trend} stroke={meta.sparkColor} />
                </div>

                <div className="flex min-w-0 flex-col justify-between pl-3">
                  <div>
                    <p className="text-[0.75rem] text-muted-foreground">样本实付 · 净毛利</p>
                    <p className="mt-0.5 truncate font-mono text-lg font-bold leading-tight text-foreground tabular-nums">
                      {cnyMoney(ch.real_cost_cny)}
                    </p>
                    <p
                      className={cn(
                        "mt-0.5 font-mono text-[0.75rem] font-medium tabular-nums",
                        ch.profit_cny > 0 ? "text-success" : ch.profit_cny < 0 ? "text-danger" : "text-muted-foreground",
                      )}
                    >
                      毛利 {ch.profit_cny >= 0 ? "+" : ""}
                      {cnyMoney(ch.profit_cny)}
                      {ch.profit_rate != null ? ` · ${percentText(ch.profit_rate)}` : ""}
                    </p>
                  </div>
                  <div className="mt-2 space-y-0.5 font-mono text-[0.75rem] leading-tight text-muted-foreground tabular-nums">
                    <p className="truncate">
                      实扣 ${decimal(ch.captured_upstream_quota, 2)} / 应扣 ${decimal(ch.expected_upstream_quota, 2)}
                    </p>
                    <p className="truncate">
                      {ch.requests} 次样本 · {ch.group_count} 分组
                    </p>
                  </div>
                </div>
              </div>

              <div className="flex flex-wrap items-center justify-between gap-1.5">
                <div className="flex min-w-0 flex-1 flex-wrap items-center gap-1">
                  {topGroups.length === 0 ? (
                    <span className="text-[0.75rem] text-muted-foreground">暂无分组倍率快照</span>
                  ) : (
                    topGroups.map((g) => {
                      const groupAbnormal = g.billing_kind !== "per_unit" && g.requests >= 10 && g.ratio_drift_pct != null && g.ratio_drift_pct > 38
                      return (
                        <span
                          key={`${ch.channel_id}-${g.group_name}-${g.upstream_ratio}`}
                          className={cn(
                            "inline-flex items-center gap-1 rounded-[var(--ui-radius)] border px-1.5 py-0.5 font-mono text-[0.75rem] tabular-nums",
                            groupAbnormal
                              ? "border-danger/50 bg-danger/10 text-danger"
                              : g.requests > 0
                                ? "border-brand/35 bg-brand/8 text-foreground"
                                : "border-border/70 bg-background/60 text-muted-foreground",
                          )}
                        >
                          <span className="max-w-20 truncate">{g.group_name}</span>
                          <span className="font-semibold">×{formatRatio(g.upstream_ratio)}</span>
                        </span>
                      )
                    })
                  )}
                  {moreGroups > 0 ? (
                    <span className="text-[0.75rem] text-muted-foreground">+{moreGroups}</span>
                  ) : null}
                </div>
                <span className="inline-flex shrink-0 items-center gap-0.5 text-[0.75rem] text-muted-foreground group-hover:text-brand">
                  核验明细
                  <ChevronRight className="size-3" />
                </span>
              </div>

              <div className="flex items-center justify-between gap-2 border-t border-dashed border-border/75 pt-2.5 text-[0.75rem] text-muted-foreground">
                {priceFeed ? (
                  <>
                    <div className="flex min-w-0 items-center gap-1.5">
                      <span className={cn("shrink-0 rounded border px-1 py-px text-[0.75rem] font-medium", feedTagClass(priceFeed.kind))}>
                        {priceFeed.tag}
                      </span>
                      <span className="truncate">{priceFeed.text}</span>
                    </div>
                    <span className="shrink-0 text-[0.75rem]">{relativeTime(priceFeed.occurred_at)}</span>
                  </>
                ) : (
                  <>
                    <span className="truncate">
                      {ch.last_balance != null ? `当前余额 ${money(ch.last_balance)}` : "余额待采样"}
                    </span>
                    <span className="shrink-0 font-mono tabular-nums">{ch.requests} 次样本</span>
                  </>
                )}
              </div>
            </CardContent>
          </Card>
        )
      })}
    </div>
  )
}
