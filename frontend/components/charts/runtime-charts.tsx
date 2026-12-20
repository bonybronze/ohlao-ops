"use client"

import { memo, useMemo, useState, type ReactElement } from "react"
import {
  Bar,
  CartesianGrid,
  ComposedChart,
  Line,
  ResponsiveContainer,
  Tooltip,
  XAxis,
  YAxis,
} from "recharts"
import { Activity, AlertTriangle, BarChart3, Clock3, Layers3 } from "lucide-react"
import { Badge } from "@/components/ui/badge"
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card"
import { KineticCard, UiKineticRing } from "@/components/charts/kinetic"
import type { OHLaoErrorFingerprint, OHLaoRuntimeTimelinePoint } from "@/lib/api-types"
import { relativeTime } from "@/lib/format"
import { cn } from "@/lib/utils"

function SafeChartBox({
  heightClass = "h-56",
  children,
}: {
  heightClass?: string
  children: ReactElement
}) {
  if (typeof ResizeObserver === "undefined") {
    return (
      <div className={cn("flex w-full items-center justify-center text-xs text-muted-foreground", heightClass)}>
        图表就绪
      </div>
    )
  }
  return (
    <div className={cn("w-full min-w-0", heightClass)}>
      <ResponsiveContainer width="100%" height="100%" minWidth={0}>
        {children}
      </ResponsiveContainer>
    </div>
  )
}

function compactCount(value?: number | null) {
  if (value == null || !Number.isFinite(value)) return "0"
  return value.toLocaleString("en-US", { maximumFractionDigits: 0 })
}

function TrendTooltip({
  active,
  payload,
  label,
}: {
  active?: boolean
  payload?: Array<{ payload?: OHLaoRuntimeTimelinePoint }>
  label?: string
}) {
  const pt = payload?.[0]?.payload
  if (!active || !pt) return null
  return (
    <div className="min-w-44 rounded-[var(--ui-radius)] border border-border/90 bg-popover/98 px-3 py-2 text-xs shadow-[var(--ops-shadow-overlay)]">
      <div className="mb-1.5 border-b border-border/60 pb-1 font-medium text-foreground">
        {label}
      </div>
      <div className="space-y-1">
        <div className="flex items-center justify-between gap-4">
          <span className="text-muted-foreground">成功请求</span>
          <span className="font-mono font-semibold text-foreground">{compactCount(pt.requests)}</span>
        </div>
        <div className="flex items-center justify-between gap-4">
          <span className="text-muted-foreground">有效错误</span>
          <span className={cn("font-mono font-semibold", pt.errors > 0 ? "text-danger" : "text-success")}>
            {compactCount(pt.errors)}
          </span>
        </div>
        {pt.raw_errors > pt.errors ? (
          <div className="flex items-center justify-between gap-4">
            <span className="text-muted-foreground">已过滤噪声</span>
            <span className="font-mono text-muted-foreground">{compactCount(pt.raw_errors - pt.errors)}</span>
          </div>
        ) : null}
        <div className="flex items-center justify-between gap-4">
          <span className="text-muted-foreground">有效错误率</span>
          <span className="font-mono font-semibold text-foreground">{(pt.error_rate * 100).toFixed(1)}%</span>
        </div>
        <div className="flex items-center justify-between gap-4 border-t border-border/50 pt-1">
          <span className="text-muted-foreground">P90 TTFT</span>
          <span className="font-mono font-semibold text-warning">
            {pt.ttft_p90_ms != null ? `${Math.round(pt.ttft_p90_ms)}ms` : "-"}
          </span>
        </div>
      </div>
    </div>
  )
}

/**
 * 实时请求、错误脉冲与首字延迟趋势：
 * 离散时间桶脉冲 + 错误尖刺 -> 克制保留柱状脉冲 + 延迟折线，做光学发丝化精修。
 */
export const RuntimeTrafficTrendChart = memo(function RuntimeTrafficTrendChart({
  timeline,
  windowLabel,
}: {
  timeline: OHLaoRuntimeTimelinePoint[]
  windowLabel: string
}) {
  const hasAny = timeline.some((pt) => pt.requests > 0 || pt.errors > 0 || pt.raw_errors > 0)
  return (
    <KineticCard spotlight={false}>
      <div className="flex flex-wrap items-center justify-between gap-2 border-b border-border/65 px-4 py-3">
        <div className="flex items-center gap-2 text-[13px] font-medium tracking-[-0.01em] text-foreground">
          <Activity className="size-4 text-muted-foreground" />
          <span>近 {windowLabel} 请求、错误与首字延迟趋势</span>
        </div>
        <div className="flex flex-wrap items-center gap-3 text-[11px] text-muted-foreground">
          <span className="inline-flex items-center gap-1.5">
            <span className="size-2 rounded-[1.5px] bg-foreground/75" />
            成功请求
          </span>
          <span className="inline-flex items-center gap-1.5">
            <span className="size-2 rounded-[1.5px] bg-danger/85" />
            有效错误
          </span>
          <span className="inline-flex items-center gap-1.5">
            <span className="h-[1.5px] w-3 rounded bg-warning" />
            P90 TTFT
          </span>
        </div>
      </div>
      <div className="px-4 py-3.5">
        {!hasAny ? (
          <div className="flex h-44 items-center justify-center rounded-[var(--ui-radius)] border border-dashed border-border text-xs text-muted-foreground">
            当前 {windowLabel} 窗口暂无时序样本
          </div>
        ) : (
          <SafeChartBox heightClass="h-52">
            <ComposedChart data={timeline} margin={{ top: 8, right: 12, left: 0, bottom: 0 }}>
              <CartesianGrid strokeDasharray="2 4" vertical={false} stroke="var(--border)" strokeOpacity={0.5} />
              <XAxis
                dataKey="label"
                tick={{ fontSize: 11, fill: "var(--muted-foreground)" }}
                axisLine={false}
                tickLine={false}
                minTickGap={22}
              />
              <YAxis
                yAxisId="left"
                tick={{ fontSize: 11, fill: "var(--muted-foreground)" }}
                axisLine={false}
                tickLine={false}
                width={38}
                allowDecimals={false}
              />
              <YAxis
                yAxisId="right"
                orientation="right"
                tick={{ fontSize: 11, fill: "var(--muted-foreground)" }}
                axisLine={false}
                tickLine={false}
                width={52}
                tickFormatter={(val: number) => (val >= 1000 ? `${(val / 1000).toFixed(1)}s` : `${Math.round(val)}ms`)}
              />
              <Tooltip content={<TrendTooltip />} cursor={{ stroke: "var(--border)", strokeWidth: 1, strokeDasharray: "3 3" }} />
              <Bar
                yAxisId="left"
                dataKey="requests"
                name="成功请求"
                fill="color-mix(in srgb, var(--foreground) 72%, transparent)"
                radius={[2, 2, 0, 0]}
                maxBarSize={16}
                isAnimationActive={false}
              />
              <Bar
                yAxisId="left"
                dataKey="errors"
                name="有效错误"
                fill="var(--danger)"
                fillOpacity={0.85}
                radius={[2, 2, 0, 0]}
                maxBarSize={12}
                isAnimationActive={false}
              />
              <Line
                yAxisId="right"
                type="monotone"
                dataKey="ttft_p90_ms"
                name="P90 TTFT"
                stroke="#f59e0b"
                strokeWidth={1.8}
                dot={false}
                activeDot={{ r: 3.5, fill: "var(--card)", stroke: "#f59e0b", strokeWidth: 2 }}
                connectNulls
                isAnimationActive={false}
              />
            </ComposedChart>
          </SafeChartBox>
        )}
      </div>
    </KineticCard>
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
 * 同一毫秒标尺上的中位到长尾跨度 -> 采用精密弹性哑铃跨度标尺（空心=P50、实心=P90、桥梁=长尾抖动区间）。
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
  const [hoveredMetric, setHoveredMetric] = useState<string | null>(null)
  const hasAny = durationP50 > 0 || durationP90 > 0 || ttftP50 > 0 || ttftP90 > 0
  const maxVal = Math.max(durationP90, durationP50, ttftP90, ttftP50, 1)
  const groups = useMemo(
    () => [
      {
        metric: "端到端耗时",
        p50: Math.max(0, durationP50),
        p90: Math.max(0, durationP90),
      },
      {
        metric: "首字 TTFT",
        p50: Math.max(0, ttftP50),
        p90: Math.max(0, ttftP90),
      },
    ],
    [durationP50, durationP90, ttftP50, ttftP90],
  )
  const axisTicks = useMemo(
    () => [0, maxVal * 0.25, maxVal * 0.5, maxVal * 0.75, maxVal],
    [maxVal],
  )

  return (
    <div
      className={cn(
        "flex flex-1 flex-col justify-between rounded-[var(--ui-radius)] border border-border/75 bg-muted/15 p-3",
        className,
      )}
      onPointerLeave={() => setHoveredMetric(null)}
    >
      <div className="mb-2.5 flex flex-wrap items-center justify-between gap-2 text-xs">
        <span className="inline-flex items-center gap-1.5 font-medium text-foreground">
          <Clock3 className="size-3.5 text-muted-foreground" />
          延迟分位对比 (P50 / P90)
        </span>
        <div className="flex items-center gap-3 text-[11px] text-muted-foreground">
          <span className="inline-flex items-center gap-1.5">
            <span className="size-2.5 rounded-full border-[1.75px] border-muted-foreground bg-card" />
            P50 中位
          </span>
          <span className="inline-flex items-center gap-1.5">
            <span className="size-2.5 rounded-full bg-warning" />
            P90 长尾
          </span>
        </div>
      </div>

      {!hasAny ? (
        <div className="flex flex-1 items-center justify-center py-6 text-xs text-muted-foreground">暂无延迟样本</div>
      ) : (
        <div className="flex flex-1 flex-col justify-between gap-2.5">
          <div className="divide-y divide-border/55">
            {groups.map((item) => {
              const p50Pct = item.p50 > 0 ? Math.min(100, (item.p50 / maxVal) * 100) : 0
              const p90Pct = item.p90 > 0 ? Math.min(100, (item.p90 / maxVal) * 100) : 0
              const leftPct = Math.min(p50Pct, p90Pct)
              const widthPct = Math.max(0.8, Math.abs(p90Pct - p50Pct))
              const tailDelta = Math.max(0, item.p90 - item.p50)
              const ratio = item.p50 > 0 && item.p90 > 0 ? item.p90 / item.p50 : null
              const ratioText = ratio != null ? `×${ratio.toFixed(1)}` : "—"
              const severeTail = ratio != null && ratio >= 5
              const bridgeColor = severeTail ? "var(--warning)" : "var(--chart-2)"
              const isDim = hoveredMetric != null && hoveredMetric !== item.metric

              return (
                <div
                  key={item.metric}
                  onPointerEnter={() => setHoveredMetric(item.metric)}
                  className={cn(
                    "ops-db-row rounded-[6px] px-1.5 py-2.5 first:pt-1",
                    isDim && "opacity-45",
                  )}
                >
                  <div className="mb-1.5 flex flex-wrap items-center justify-between gap-2 text-xs">
                    <span className="font-medium text-foreground">{item.metric}</span>
                    <div className="flex items-center gap-2 font-mono text-[11px] text-muted-foreground tabular-nums">
                      <span>尾差 +{formatLatencyValue(tailDelta)}</span>
                      <span
                        className={cn(
                          "rounded-[4px] border px-1.5 py-0 font-mono text-[11px]",
                          severeTail
                            ? "border-warning/35 bg-warning/10 text-warning"
                            : "border-border/70 bg-background/70 text-foreground",
                        )}
                      >
                        P90/P50 {ratioText}
                      </span>
                    </div>
                  </div>

                  {/* 延迟哑铃跨度轨道 */}
                  <div className="relative my-2 flex h-5 items-center">
                    <span className="h-px w-full bg-border/70" aria-hidden="true" />
                    <span
                      className="ops-db-bridge absolute top-1/2 h-[3.5px] -translate-y-1/2 rounded-full"
                      style={{
                        left: `${leftPct}%`,
                        width: `${widthPct}%`,
                        backgroundColor: bridgeColor,
                        color: bridgeColor,
                      }}
                    />
                    <span
                      className="ops-db-dot absolute top-1/2 size-[9px] rounded-full border-2 border-muted-foreground bg-card"
                      style={{
                        left: `${p50Pct}%`,
                        transform: "translate(-50%, -50%)",
                      }}
                      title={`P50 中位：${formatLatencyValue(item.p50)}`}
                    />
                    <span
                      className="ops-db-dot absolute top-1/2 size-[10px] rounded-full"
                      style={{
                        left: `${p90Pct}%`,
                        transform: "translate(-50%, -50%)",
                        backgroundColor: bridgeColor,
                        boxShadow: "0 0 0 2px var(--card)",
                      }}
                      title={`P90 长尾：${formatLatencyValue(item.p90)}`}
                    />
                  </div>

                  <div className="flex items-center justify-between font-mono text-[11px] tabular-nums">
                    <span className="text-muted-foreground">
                      P50 <strong className="ml-1 font-medium text-foreground">{formatLatencyValue(item.p50)}</strong>
                    </span>
                    <span className="text-muted-foreground">
                      P90{" "}
                      <strong
                        className={cn(
                          "ml-1 font-medium",
                          severeTail ? "text-warning" : "text-foreground",
                        )}
                      >
                        {formatLatencyValue(item.p90)}
                      </strong>
                    </span>
                  </div>
                </div>
              )
            })}
          </div>

          <div className="flex items-center justify-between border-t border-border/55 pt-1.5 font-mono text-[10.5px] text-muted-foreground tabular-nums">
            {axisTicks.map((tick, idx) => (
              <span key={idx}>{formatLatencyValue(tick)}</span>
            ))}
          </div>
        </div>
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
      className="flex flex-col justify-between gap-2.5 rounded-[var(--ui-radius)] border border-border/75 bg-muted/15 p-3"
      onPointerLeave={() => setHovered(null)}
    >
      <div className="flex items-center justify-between gap-2 text-xs">
        <span className="inline-flex items-center gap-1.5 font-medium text-foreground">
          <Icon className="size-3.5 text-muted-foreground" />
          {title}
        </span>
        {badgeText ? (
          <span className="font-mono text-[11px] text-muted-foreground tabular-nums">{badgeText}</span>
        ) : null}
      </div>

      <div className="flex items-baseline justify-between gap-2">
        <span className="font-mono text-lg font-semibold leading-none tracking-[-0.03em] text-foreground tabular-nums">
          {centerValue}
        </span>
        <span className="text-[11px] text-muted-foreground">{centerLabel}</span>
      </div>

      <div className="space-y-2">
        <div
          className="flex h-2 w-full gap-[2px] overflow-hidden rounded-[2px] bg-muted/65"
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
                      className="h-full min-w-[3px] transition-opacity duration-150"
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
                  "flex items-center justify-between gap-2 text-[11.5px] transition-opacity duration-150",
                  hovered && hovered !== s.name && "opacity-40",
                )}
              >
                <span className="inline-flex min-w-0 items-center gap-1.5 text-muted-foreground">
                  <span className="size-2 shrink-0 rounded-[2px]" style={{ backgroundColor: s.color }} />
                  <span className="truncate">{s.name}</span>
                </span>
                <span className="shrink-0 font-mono text-foreground tabular-nums">
                  {compactShortCount(s.value)}{" "}
                  <span className="text-[11px] text-muted-foreground">({pct}%)</span>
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
          { name: "非流式", value: nonStreamCount, color: "#f59e0b" },
          { name: "生图", value: imageCount, color: "#10b981" },
        ]}
      />
      <CompactProportionTile
        title="缓存命中分布"
        icon={BarChart3}
        centerValue={cacheHitRate}
        centerLabel="读取占比"
        slices={[
          { name: "缓存读取", value: cacheRead, color: "#10b981" },
          { name: "缓存创建", value: cacheCreate, color: "#f59e0b" },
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
        <span className="text-[0.75rem] text-muted-foreground">按归属 / 类型 / 状态码聚合 · 区分真实上游与已忽略噪声</span>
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
              const widthPct = Math.max(4, Math.round((fp.count / maxCount) * 100))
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
                    "space-y-1.5 rounded-[var(--ui-radius)] border border-border/75 bg-background/70 px-3 py-2",
                    fp.ignored && "opacity-65",
                  )}
                >
                  <div className="flex flex-wrap items-center justify-between gap-2">
                    <div className="flex flex-wrap items-center gap-1.5">
                      <Badge variant="outline" className={cn("px-1.5 py-0 text-[0.75rem]", meta.cls)}>
                        {meta.label}
                      </Badge>
                      <span className="font-mono text-xs font-semibold text-foreground">{codeText}</span>
                      {fp.error_type ? (
                        <span className="text-[0.75rem] text-muted-foreground">{fp.error_type}</span>
                      ) : null}
                      {fp.ignored ? (
                        <Badge variant="outline" className="border-dashed px-1.5 py-0 text-[0.75rem] text-muted-foreground">
                          已忽略
                        </Badge>
                      ) : null}
                    </div>
                    <div className="flex items-center gap-2 text-xs">
                      <span className="text-[0.75rem] text-muted-foreground">
                        {fp.affected_accounts > 0 ? `${fp.affected_accounts} 号` : "网关"} · {relativeTime(fp.latest_at)}
                      </span>
                      <span className="font-mono font-bold text-foreground">{compactCount(fp.count)}</span>
                    </div>
                  </div>
                  <div className="h-1.5 w-full overflow-hidden rounded-[2px] bg-muted/55">
                    <div
                      className={cn(
                        "h-full rounded-[2px] transition-[width,opacity]",
                        fp.ignored ? "bg-muted-foreground/45" : fp.category === "rate_limit" ? "bg-warning/80" : "bg-danger/80",
                      )}
                      style={{ width: `${widthPct}%` }}
                    />
                  </div>
                  {fp.sample_message ? (
                    <p className="truncate text-[0.75rem] text-muted-foreground" title={fp.sample_message}>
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
