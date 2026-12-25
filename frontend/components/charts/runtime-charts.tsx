"use client"

import { memo, useEffect, useMemo, useRef, useState } from "react"
import { type DumbbellItemInput } from "@ai-design-system/effects"
import {
  UiBulletBar,
  UiCraftCard,
  UiTactileDumbbell,
} from "@ai-design-system/react/core"
import { Activity, AlertTriangle, BarChart3, Clock3, Layers3 } from "lucide-react"
import { Badge } from "@/components/ui/badge"
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card"
import { RollingNumber, UiKineticRing } from "@/components/charts/kinetic"
import type { OHLaoErrorFingerprint, OHLaoRuntimeTimelinePoint } from "@/lib/api-types"
import { relativeTime } from "@/lib/format"
import { cn } from "@/lib/utils"

function compactCount(value?: number | null) {
  if (value == null || !Number.isFinite(value)) return "0"
  return value.toLocaleString("en-US", { maximumFractionDigits: 0 })
}

/**
 * 实时请求、错误脉冲与首字延迟趋势：
 * 柱线组合（请求柱/错误柱/TTFT 虚线），容器实测宽 1:1 重排、高度恒定（issue #51 防等比放大）。
 */
export const RuntimeTrafficTrendChart = memo(function RuntimeTrafficTrendChart({
  timeline,
  windowLabel,
}: {
  timeline: OHLaoRuntimeTimelinePoint[]
  windowLabel: string
}) {
  const [hover, setHover] = useState<number | null>(null)
  const stageRef = useRef<HTMLDivElement | null>(null)
  const [stageWidth, setStageWidth] = useState(720)
  useEffect(() => {
    const el = stageRef.current
    if (!el || typeof ResizeObserver === "undefined") return
    const sync = () => {
      const w = Math.round(el.clientWidth)
      if (w > 0) setStageWidth((prev) => (prev === Math.max(240, w) ? prev : Math.max(240, w)))
    }
    sync()
    const ro = new ResizeObserver(sync)
    ro.observe(el)
    return () => ro.disconnect()
  }, [])
  const hasAny = timeline.some((pt) => pt.requests > 0 || pt.errors > 0 || pt.raw_errors > 0)
  const maxReq = Math.max(1, ...timeline.map((pt) => pt.requests ?? 0))
  const maxTtft = Math.max(1, ...timeline.map((pt) => pt.ttft_p90_ms ?? 0))
  const last = timeline[timeline.length - 1]
  const W = stageWidth, H = 148, PL = 34, PR = 40, PT = 10, PB = 20
  const iw = W - PL - PR, ih = H - PT - PB
  const step = timeline.length ? iw / timeline.length : iw
  const barW = Math.max(3, Math.min(18, step * 0.55))
  const x = (i: number) => PL + step * i + step / 2
  const yReq = (v: number) => PT + ih - (v / maxReq) * ih
  const yTtft = (v: number) => PT + ih - (v / maxTtft) * ih
  const ttftPts = timeline.map((pt, i) => `${x(i)},${yTtft(pt.ttft_p90_ms ?? 0)}`).join(" ")
  const active = hover != null ? timeline[hover] : last
  const ticks = [0, 0.5, 1]
  const labelIdx = timeline.length > 1 ? [0, Math.floor((timeline.length - 1) / 2), timeline.length - 1] : [0]

  return (
    <UiCraftCard surface="porcelain" feel="fluid" className="text-card-foreground" innerClassName="flex flex-col">
      <div className="flex flex-wrap items-center justify-between gap-2 border-b border-border/65 px-4 py-2.5">
        <div className="flex items-center gap-2 text-[13px] font-medium tracking-[-0.01em] text-foreground">
          <Activity className="size-4 text-muted-foreground" />
          <span>近 {windowLabel} 请求、错误与首字延迟</span>
        </div>
        <div className="flex items-center gap-3 text-xs tabular-nums">
          <span className="inline-flex items-center gap-1.5"><span className="size-2 rounded-[2px] bg-[var(--brand)]" />成功请求 <b className="font-mono">{compactCount(active?.requests)}</b></span>
          <span className="inline-flex items-center gap-1.5"><span className="size-2 rounded-[2px] bg-[var(--danger)]" />有效错误 <b className="font-mono">{compactCount(active?.errors)}</b></span>
          <span className="inline-flex items-center gap-1.5"><span className="h-0 w-4 border-t-2 border-dashed border-[var(--warning)]" />P90 TTFT <b className="font-mono">{active?.ttft_p90_ms != null ? `${Math.round(active.ttft_p90_ms)}ms` : "-"}</b></span>
          <span className="font-mono text-muted-foreground">{active?.label ?? ""}</span>
        </div>
      </div>
      <div ref={stageRef} className="min-w-0 px-3 py-2">
        {!hasAny ? (
          <div className="flex h-28 items-center justify-center ops-radius border border-dashed border-border text-xs text-muted-foreground">
            当前 {windowLabel} 窗口暂无时序样本
          </div>
        ) : (
          <svg viewBox={`0 0 ${W} ${H}`} className="ui-trend-svg block w-full" style={{ height: H }} onPointerMove={(event) => { if (!timeline.length) return; const rect = event.currentTarget.getBoundingClientRect(); if (!rect.width) return; const relX = ((event.clientX - rect.left) / rect.width) * W; setHover(Math.max(0, Math.min(timeline.length - 1, Math.floor((relX - PL) / step)))) }} role="img" aria-label={`近 ${windowLabel} 请求柱、错误柱与 P90 首字延迟线`} onPointerLeave={() => setHover(null)}>
            {ticks.map((t) => (
              <g key={t}>
                <line x1={PL} x2={W - PR} y1={PT + ih * (1 - t)} y2={PT + ih * (1 - t)} stroke="var(--border)" strokeDasharray="3 4" opacity={0.7} />
                <text x={PL - 5} y={PT + ih * (1 - t) + 4} textAnchor="end" fontSize="11" fill="var(--muted-foreground)">{compactCount(Math.round(maxReq * t))}</text>
                <text x={W - PR + 5} y={PT + ih * (1 - t) + 4} fontSize="11" fill="var(--muted-foreground)">{compactCount(Math.round(maxTtft * t))}</text>
              </g>
            ))}
            {timeline.map((pt, i) => (
              <g key={i} onPointerEnter={() => setHover(i)}>
                <rect x={PL + step * i} y={PT} width={step} height={ih} fill="transparent" />
                <rect x={x(i) - barW / 2} y={yReq(pt.requests ?? 0)} width={barW} height={Math.max(1, PT + ih - yReq(pt.requests ?? 0))} rx={2} fill="var(--brand)" opacity={hover == null || hover === i ? 0.82 : 0.35} />
                {(pt.errors ?? 0) > 0 ? <rect x={x(i) - barW / 2} y={yReq(pt.errors ?? 0)} width={barW} height={Math.max(2, PT + ih - yReq(pt.errors ?? 0))} rx={2} fill="var(--danger)" /> : null}
              </g>
            ))}
            <polyline points={ttftPts} fill="none" stroke="var(--warning)" strokeWidth={2} strokeDasharray="5 4" strokeLinejoin="round" />
            {hover != null ? <circle cx={x(hover)} cy={yTtft(timeline[hover]?.ttft_p90_ms ?? 0)} r={3.5} fill="var(--warning)" stroke="var(--card)" strokeWidth={1.5} /> : null}
            {labelIdx.map((i) => timeline[i] ? <text key={i} x={x(i)} y={H - 4} textAnchor="middle" fontSize="11" fill="var(--muted-foreground)">{timeline[i].label}</text> : null)}
          </svg>
        )}
      </div>
    </UiCraftCard>
  )
})

export interface OpsPieSlice {
  name: string
  value: number
  color: string
}

function formatLatencyValue(value: number) {
  if (!Number.isFinite(value) || value <= 0) return "0ms"
  if (value >= 1000) return `${(value / 1000).toFixed(value >= 10000 ? 1 : 2)}s`
  return `${Math.round(value)}ms`
}

function compactShortCount(value?: number | null) {
  if (value == null || !Number.isFinite(value)) return "0"
  if (Math.abs(value) >= 1_000_000) return `${(value / 1_000_000).toFixed(2)}M`
  if (Math.abs(value) >= 10_000) return `${(value / 1_000).toFixed(1)}k`
  return value.toLocaleString("en-US", { maximumFractionDigits: 0 })
}

/**
 * 运维调用构成分布：
 * 5 类调用健康度构成 -> 采用纤细弹性发光弧环（取代厚重 Recharts 甜甜圈 + 重复进度条）。
 */
export const OpsHealthDonutChart = memo(function OpsHealthDonutChart({
  slices,
  centerValue,
  centerLabel,
}: {
  slices: OpsPieSlice[]
  centerValue: string
  centerLabel: string
}) {
  const total = useMemo(
    () => slices.reduce((sum, s) => sum + Math.max(0, s.value), 0),
    [slices],
  )

  return (
    <UiKineticRing
      embedded
      size="sm"
      title="调用构成分布"
      badgeText={`总计 ${compactCount(total)}`}
      centerLabel={centerLabel}
      centerValue={centerValue}
      centerSubValue=""
      centerTone="success"
      slices={slices}
      formatValue={(v) => compactCount(v)}
      totalLabel="总计"
    />
  )
})

/**
 * 延迟分位对比 (P50 / P90)：
 * 采用 OHLao Craft UI 标准 UiTactileDumbbell(feel="fluid") 弹性哑铃向量对照（空心=P50 中位、实心=P90 长尾）。
 */
export const OpsLatencyBarChart = memo(function OpsLatencyBarChart({
  durationP50,
  durationP90,
  ttftP50,
  ttftP90,
  className,
}: {
  durationP50: number
  durationP90: number
  ttftP50: number
  ttftP90: number
  className?: string
}) {
  const hasAny = durationP50 > 0 || durationP90 > 0 || ttftP50 > 0 || ttftP90 > 0
  const groups = useMemo(
    () => [
      {
        id: "duration",
        metric: "端到端耗时",
        shortLabel: "端到端",
        p50: Math.max(0, durationP50),
        p90: Math.max(0, durationP90),
      },
      {
        id: "ttft",
        metric: "首字 TTFT",
        shortLabel: "首字",
        p50: Math.max(0, ttftP50),
        p90: Math.max(0, ttftP90),
      },
    ],
    [durationP50, durationP90, ttftP50, ttftP90],
  )

  const dumbbellItems = useMemo<DumbbellItemInput[]>(
    () =>
      groups.map((item) => {
        const tailDelta = Math.max(0, item.p90 - item.p50)
        const ratio = item.p50 > 0 && item.p90 > 0 ? item.p90 / item.p50 : null
        const ratioText = ratio != null ? `×${ratio.toFixed(1)}` : "—"
        return {
          id: item.id,
          label: item.metric,
          sublabel: `P90/P50 ${ratioText}`,
          detail: `P50 ${formatLatencyValue(item.p50)} → P90 ${formatLatencyValue(item.p90)} · 尾差 +${formatLatencyValue(tailDelta)}`,
          meta: `P90/P50 ${ratioText}`,
          actual: item.p90,
          baseline: item.p50,
        }
      }),
    [groups],
  )

  return (
    <div
      className={cn(
        "flex flex-1 flex-col justify-between ops-radius border border-border/75 bg-muted/15 p-3",
        className,
      )}
    >
      <div className="mb-2 flex flex-wrap items-center justify-between gap-2 text-xs">
        <span className="inline-flex items-center gap-1.5 font-medium text-foreground">
          <Clock3 className="size-3.5 text-muted-foreground" />
          延迟分位对比 (P50 / P90)
        </span>
        {hasAny ? (
          <div className="flex flex-wrap items-center gap-2 font-mono ops-text-2xs text-muted-foreground tabular-nums">
            {groups.map((item) => {
              const tailDelta = Math.max(0, item.p90 - item.p50)
              const ratio = item.p50 > 0 && item.p90 > 0 ? item.p90 / item.p50 : null
              const severeTail = ratio != null && ratio >= 5
              return (
                <span key={item.id} className="inline-flex items-center gap-1">
                  <span className="font-sans text-muted-foreground">{item.shortLabel}</span>
                  <span className={cn(severeTail ? "text-warning" : "text-foreground")}>
                    {`尾差 +${formatLatencyValue(tailDelta)}`}
                  </span>
                </span>
              )
            })}
          </div>
        ) : null}
      </div>

      {!hasAny ? (
        <div className="flex flex-1 items-center justify-center py-6 text-xs text-muted-foreground">暂无延迟样本</div>
      ) : (
        <UiTactileDumbbell
          items={dumbbellItems}
          actualLabel="P90 长尾"
          baselineLabel="P50 中位"
          inversionLabel="分位倒挂"
          columnLabel="延迟指标"
          rightColumnLabel="P90 / P50 · 尾差"
          formatValue={formatLatencyValue}
          formatAxis={formatLatencyValue}
          showTotals={false}
          feel="fluid"
          emptyText="暂无延迟样本"
        />
      )}
    </div>
  )
})

/**
 * 极简分段微比例尺（用于 /runtime 次级 2~3 项构成，避免同页堆叠 3 个圆环撞型）。
 */
function CompactProportionTile({
  title,
  icon: Icon,
  centerValue,
  centerLabel,
  slices,
  badgeText,
}: {
  title: string
  icon: typeof Layers3
  centerValue: string
  centerLabel: string
  slices: OpsPieSlice[]
  badgeText?: string
}) {
  const [hovered, setHovered] = useState<string | null>(null)
  const total = slices.reduce((sum, s) => sum + Math.max(0, s.value), 0)

  return (
    <div
      className="flex flex-col justify-between gap-2.5 ops-radius border border-border/75 bg-muted/15 p-3"
      onPointerLeave={() => setHovered(null)}
    >
      <div className="flex items-center justify-between gap-2 text-xs">
        <span className="inline-flex items-center gap-1.5 font-medium text-foreground">
          <Icon className="size-3.5 text-muted-foreground" />
          {title}
        </span>
        {badgeText ? (
          <span className="font-mono ops-text-2xs text-muted-foreground tabular-nums">{badgeText}</span>
        ) : null}
      </div>

      <div className="flex items-baseline justify-between gap-2">
        <span className="font-mono text-lg font-semibold leading-none tracking-[-0.03em] text-foreground tabular-nums">
          <RollingNumber value={centerValue} />
        </span>
        <span className="ops-text-2xs text-muted-foreground">{centerLabel}</span>
      </div>

      <div className="space-y-2">
        <div
          className="flex h-[3px] w-full gap-[1.5px] overflow-hidden rounded-full bg-muted/55"
          role="img"
          aria-label={`${title} 构成比例条`}
        >
          {total > 0
            ? slices
                .filter((s) => s.value > 0)
                .map((s) => {
                  const pct = (s.value / total) * 100
                  return (
                    <span
                      key={s.name}
                      className="h-full min-w-[3px] rounded-full transition-[width,opacity] duration-[var(--ops-dur-normal)] ease-out"
                      style={{
                        width: `${pct}%`,
                        backgroundColor: s.color,
                        opacity: hovered && hovered !== s.name ? 0.28 : 1,
                      }}
                      title={`${s.name}：${compactCount(s.value)}（${pct.toFixed(1)}%）`}
                      onPointerEnter={() => setHovered(s.name)}
                    />
                  )
                })
            : null}
        </div>

        <div className="space-y-1">
          {slices.map((s) => {
            const rawPct = total > 0 ? (s.value / total) * 100 : 0
            const pct = rawPct.toFixed(0)
            return (
              <div
                key={s.name}
                onPointerEnter={() => setHovered(s.name)}
                className={cn(
                  "flex items-center justify-between gap-2 text-[11.5px] transition-colors duration-[var(--ops-dur-fast)]",
                  hovered && hovered !== s.name && "text-muted-foreground/65",
                )}
              >
                <span className="inline-flex min-w-0 items-center gap-1.5 text-muted-foreground">
                  <span className="size-2 shrink-0 rounded-[2px]" style={{ backgroundColor: s.color }} />
                  <span className="truncate">{s.name}</span>
                </span>
                <span className="shrink-0 font-mono text-foreground tabular-nums">
                  {compactShortCount(s.value)}{" "}
                  <span className="ops-text-2xs text-muted-foreground">({pct}%)</span>
                </span>
              </div>
            )
          })}
        </div>
      </div>
    </div>
  )
}

export const ResourceMixPiePair = memo(function ResourceMixPiePair({
  streamCount,
  nonStreamCount,
  imageCount,
  maxQpsText,
  cacheRead,
  cacheCreate,
}: {
  streamCount: number
  nonStreamCount: number
  imageCount: number
  maxQpsText: string
  cacheRead: number
  cacheCreate: number
}) {
  const mixTotal = streamCount + nonStreamCount + imageCount
  const cacheTotal = cacheRead + cacheCreate
  const cacheHitRate = cacheTotal > 0 ? `${((cacheRead / cacheTotal) * 100).toFixed(1)}%` : "0%"

  return (
    <div className="grid grid-cols-1 gap-2.5 sm:grid-cols-2">
      <CompactProportionTile
        title="请求类型构成"
        icon={Layers3}
        centerValue={compactCount(mixTotal)}
        centerLabel="总请求"
        badgeText={`Max ${maxQpsText}`}
        slices={[
          { name: "流式", value: streamCount, color: "var(--foreground)" },
          { name: "非流式", value: nonStreamCount, color: "var(--warning)" },
          { name: "生图", value: imageCount, color: "var(--success)" },
        ]}
      />
      <CompactProportionTile
        title="缓存命中分布"
        icon={BarChart3}
        centerValue={cacheHitRate}
        centerLabel="读取占比"
        slices={[
          { name: "缓存读取", value: cacheRead, color: "var(--success)" },
          { name: "缓存创建", value: cacheCreate, color: "var(--warning)" },
        ]}
      />
    </div>
  )
})

function categoryMeta(category: OHLaoErrorFingerprint["category"]) {
  switch (category) {
    case "client":
      return { label: "客户端", cls: "border-border bg-muted/40 text-muted-foreground" }
    case "model":
      return { label: "模型404", cls: "border-border bg-muted/40 text-muted-foreground" }
    case "recovered":
      return { label: "已重试200", cls: "border-success/30 bg-success/10 text-success" }
    case "rate_limit":
      return { label: "限流429/529", cls: "border-warning/35 bg-warning/10 text-warning" }
    default:
      return { label: "上游故障", cls: "border-danger/35 bg-danger/10 text-danger" }
  }
}

export const ErrorFingerprintCard = memo(function ErrorFingerprintCard({
  items,
  windowLabel,
}: {
  items: OHLaoErrorFingerprint[]
  windowLabel: string
}) {
  const safeItems = Array.isArray(items) ? items : []
  const maxCount = Math.max(1, ...safeItems.map((i) => i.count))
  return (
    <Card className="ops-surface border">
      <CardHeader className="flex flex-row flex-wrap items-center justify-between gap-2 pb-2">
        <CardTitle className="flex items-center gap-2 text-sm font-semibold">
          <AlertTriangle className="size-4 text-warning" />
          近 {windowLabel} Top 错误指纹聚类
        </CardTitle>
        <span className="text-xs text-muted-foreground">按归属 / 类型 / 状态码聚合 · 区分真实上游与已忽略噪声</span>
      </CardHeader>
      <CardContent className="pt-0">
        {safeItems.length === 0 ? (
          <div className="rounded-lg border border-dashed border-border px-4 py-6 text-center text-xs text-muted-foreground">
            当前 {windowLabel} 窗口暂无错误记录
          </div>
        ) : (
          <div className="grid grid-cols-1 gap-2 lg:grid-cols-2">
            {safeItems.map((fp) => {
              const meta = categoryMeta(fp.category)
              const upstreamCode = fp.upstream_status_code ?? 0
              const statusCode = fp.status_code ?? 0
              const codeText =
                upstreamCode > 0
                  ? `${statusCode || "-"} → 上游 ${upstreamCode}`
                  : statusCode > 0
                    ? `HTTP ${statusCode}`
                    : "-"
              return (
                <div
                  key={fp.key}
                  className={cn(
                    "space-y-1.5 ops-radius border border-border/75 bg-background/70 px-3 py-2",
                    fp.ignored && "opacity-65",
                  )}
                >
                  <div className="flex flex-wrap items-center justify-between gap-2">
                    <div className="flex flex-wrap items-center gap-1.5">
                      <Badge variant="outline" className={cn("px-1.5 py-0 text-xs", meta.cls)}>
                        {meta.label}
                      </Badge>
                      <span className="font-mono text-xs font-semibold text-foreground">{codeText}</span>
                      {fp.error_type ? (
                        <span className="text-xs text-muted-foreground">{fp.error_type}</span>
                      ) : null}
                      {fp.ignored ? (
                        <Badge variant="outline" className="border-dashed px-1.5 py-0 text-xs text-muted-foreground">
                          已忽略
                        </Badge>
                      ) : null}
                    </div>
                    <div className="flex items-center gap-2 text-xs">
                      <span className="text-xs text-muted-foreground">
                        {fp.affected_accounts > 0 ? `${fp.affected_accounts} 号` : "网关"} · {relativeTime(fp.latest_at)}
                      </span>
                      <span className="font-mono font-bold text-foreground">{compactCount(fp.count)}</span>
                    </div>
                  </div>
                  <UiBulletBar
                    label={`${meta.label} ${codeText}`}
                    value={Math.max(0, fp.count)}
                    max={maxCount}
                    formattedValue=""
                    tone={fp.ignored ? "muted" : fp.category === "rate_limit" ? "warning" : "danger"}
                    compact
                    className="gap-0 [&_.ui-bullet-head]:sr-only [&_.ui-bullet-track]:h-1.5 [&_.ui-bullet-track]:rounded-full [&_.ui-bullet-track]:bg-muted/55 [&_.ui-bullet-track]:shadow-none [&_.ui-bullet-fill]:inset-y-0 [&_.ui-bullet-fill]:rounded-full"
                  />
                  {fp.sample_message ? (
                    <p className="truncate text-xs text-muted-foreground" title={fp.sample_message}>
                      {fp.sample_message}
                    </p>
                  ) : null}
                </div>
              )
            })}
          </div>
        )}
      </CardContent>
    </Card>
  )
})
