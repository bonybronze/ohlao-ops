"use client"

import { memo, useId, useMemo, type ReactElement } from "react"
import {
  Bar,
  CartesianGrid,
  Cell,
  ComposedChart,
  Line,
  Pie,
  PieChart,
  ResponsiveContainer,
  Tooltip,
  XAxis,
  YAxis,
} from "recharts"
import { Activity, AlertTriangle, BarChart3, Clock3, Layers3, PieChart as PieChartIcon } from "lucide-react"
import { Badge } from "@/components/ui/badge"
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card"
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
    <div className="min-w-44 rounded-lg border border-border/80 bg-popover/95 px-3 py-2 text-xs shadow-lg backdrop-blur-md">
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

export const RuntimeTrafficTrendChart = memo(function RuntimeTrafficTrendChart({
  timeline,
  windowLabel,
}: {
  timeline: OHLaoRuntimeTimelinePoint[]
  windowLabel: string
}) {
  const hasAny = timeline.some((pt) => pt.requests > 0 || pt.errors > 0 || pt.raw_errors > 0)
  return (
    <Card className="ops-surface border shadow-none">
      <CardHeader className="flex flex-row flex-wrap items-center justify-between gap-2 pb-2">
        <CardTitle className="flex items-center gap-2 text-sm font-semibold">
          <Activity className="size-4 text-brand" />
          近 {windowLabel} 请求、错误与首字延迟趋势
        </CardTitle>
        <div className="flex flex-wrap items-center gap-3 text-[0.75rem] text-muted-foreground">
          <span className="inline-flex items-center gap-1.5">
            <span className="size-2 rounded-sm bg-brand/80" />
            成功请求
          </span>
          <span className="inline-flex items-center gap-1.5">
            <span className="size-2 rounded-sm bg-rose-500/85" />
            有效错误
          </span>
          <span className="inline-flex items-center gap-1.5">
            <span className="h-0.5 w-3 rounded bg-amber-500" />
            P90 TTFT
          </span>
        </div>
      </CardHeader>
      <CardContent className="pb-3 pt-0">
        {!hasAny ? (
          <div className="flex h-44 items-center justify-center rounded-lg border border-dashed border-border text-xs text-muted-foreground">
            当前 {windowLabel} 窗口暂无时序样本
          </div>
        ) : (
          <SafeChartBox heightClass="h-52">
            <ComposedChart data={timeline} margin={{ top: 8, right: 12, left: 0, bottom: 0 }}>
              <CartesianGrid strokeDasharray="3 3" vertical={false} stroke="var(--border)" strokeOpacity={0.5} />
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
                fill="var(--brand)"
                fillOpacity={0.78}
                radius={[3, 3, 0, 0]}
                maxBarSize={18}
                isAnimationActive={false}
              />
              <Bar
                yAxisId="left"
                dataKey="errors"
                name="有效错误"
                fill="#ef4444"
                fillOpacity={0.85}
                radius={[3, 3, 0, 0]}
                maxBarSize={14}
                isAnimationActive={false}
              />
              <Line
                yAxisId="right"
                type="monotone"
                dataKey="ttft_p90_ms"
                name="P90 TTFT"
                stroke="#f59e0b"
                strokeWidth={2}
                dot={{ r: 2, strokeWidth: 0, fill: "#f59e0b" }}
                connectNulls
                isAnimationActive={false}
              />
            </ComposedChart>
          </SafeChartBox>
        )}
      </CardContent>
    </Card>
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

export const OpsHealthDonutChart = memo(function OpsHealthDonutChart({
  slices,
  centerValue,
  centerLabel,
}: {
  slices: OpsPieSlice[]
  centerValue: string
  centerLabel: string
}) {
  const uid = useId()
  const { nonZero, chartData, total } = useMemo(() => {
    const nz = slices.filter((s) => s.value > 0)
    return {
      nonZero: nz,
      chartData: nz.length > 0 ? nz : [{ name: "暂无流量", value: 1, color: "var(--muted)" }],
      total: nz.reduce((sum, s) => sum + s.value, 0),
    }
  }, [slices])

  return (
    <div className="flex flex-col gap-3 rounded-lg border border-border/75 bg-muted/15 p-3 sm:flex-row sm:items-center">
      <div className="relative h-32 w-full shrink-0 sm:w-36">
        <SafeChartBox heightClass="h-32">
          <PieChart>
            <Pie
              data={chartData}
              dataKey="value"
              nameKey="name"
              cx="50%"
              cy="50%"
              innerRadius={38}
              outerRadius={54}
              paddingAngle={nonZero.length > 1 ? 2 : 0}
              stroke="none"
              isAnimationActive={false}
            >
              {chartData.map((entry, idx) => (
                <Cell key={`${uid}-h-${idx}`} fill={entry.color} />
              ))}
            </Pie>
            <Tooltip
              formatter={(value: number | string) => [compactCount(Number(value)), "次数"]}
              contentStyle={{
                borderRadius: "8px",
                borderColor: "var(--border)",
                background: "var(--popover)",
                fontSize: "12px",
              }}
            />
          </PieChart>
        </SafeChartBox>
        <div className="pointer-events-none absolute inset-0 flex flex-col items-center justify-center">
          <span className="font-mono text-base font-bold text-foreground tabular-nums">{centerValue}</span>
          <span className="text-[0.75rem] text-muted-foreground">{centerLabel}</span>
        </div>
      </div>

      <div className="min-w-0 flex-1 space-y-2">
        <div className="flex items-center justify-between text-[0.75rem] font-medium text-muted-foreground">
          <span className="inline-flex items-center gap-1">
            <PieChartIcon className="size-3.5 text-brand" />
            调用构成分布
          </span>
          <span className="font-mono tabular-nums">总计 {compactCount(total)}</span>
        </div>
        <div className="space-y-1.5">
          {slices.map((s) => {
            const rawPct = total > 0 ? (s.value / total) * 100 : 0
            const pct = rawPct.toFixed(1)
            const barWidth = s.value > 0 ? Math.max(3, Math.min(100, rawPct)) : 0
            return (
              <div key={s.name} className="grid grid-cols-[5.75rem_minmax(0,1fr)_5.75rem] items-center gap-2 text-xs">
                <span className="inline-flex min-w-0 items-center gap-1.5 text-muted-foreground">
                  <span className="size-2 shrink-0 rounded-full" style={{ backgroundColor: s.color }} />
                  <span className="truncate">{s.name}</span>
                </span>
                <div className="h-1.5 w-full overflow-hidden rounded-full bg-muted/65" aria-hidden="true">
                  {barWidth > 0 ? (
                    <div
                      className="h-full rounded-full"
                      style={{ width: `${barWidth}%`, backgroundColor: s.color }}
                    />
                  ) : null}
                </div>
                <span className="text-right font-mono text-foreground tabular-nums">
                  {compactCount(s.value)} <span className="text-[0.75rem] text-muted-foreground">({pct}%)</span>
                </span>
              </div>
            )
          })}
        </div>
      </div>
    </div>
  )
})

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
    <div className={cn("flex flex-1 flex-col justify-between rounded-lg border border-border/75 bg-muted/15 p-3", className)}>
      <div className="mb-2 flex items-center justify-between gap-2 text-xs">
        <span className="inline-flex items-center gap-1.5 font-medium text-foreground">
          <Clock3 className="size-3.5 text-brand" />
          延迟分位对比 (P50 / P90)
        </span>
        <div className="flex items-center gap-3 text-[0.75rem] text-muted-foreground">
          <span className="inline-flex items-center gap-1">
            <span className="size-2 rounded-sm bg-brand" />
            P50 中位
          </span>
          <span className="inline-flex items-center gap-1">
            <span className="size-2 rounded-sm bg-sky-500" />
            P90 长尾
          </span>
        </div>
      </div>
      {!hasAny ? (
        <div className="flex flex-1 items-center justify-center py-6 text-xs text-muted-foreground">暂无延迟样本</div>
      ) : (
        <div className="flex flex-1 flex-col justify-between gap-2.5">
          <div className="space-y-2.5">
            {groups.map((item) => {
              const p50Width = item.p50 > 0 ? Math.max(2, Math.min(100, (item.p50 / maxVal) * 100)) : 0
              const p90Width = item.p90 > 0 ? Math.max(2, Math.min(100, (item.p90 / maxVal) * 100)) : 0
              const tailDelta = Math.max(0, item.p90 - item.p50)
              const ratioText = item.p50 > 0 && item.p90 > 0 ? `×${(item.p90 / item.p50).toFixed(1)}` : "—"
              return (
                <div key={item.metric} className="rounded-md border border-border/65 bg-background/65 px-2.5 py-2">
                  <div className="mb-1.5 flex flex-wrap items-center justify-between gap-2 text-xs">
                    <span className="font-medium text-foreground">{item.metric}</span>
                    <div className="flex items-center gap-2 font-mono text-[0.75rem] text-muted-foreground tabular-nums">
                      <span>尾差 +{formatLatencyValue(tailDelta)}</span>
                      <span className="rounded border border-border/70 bg-muted/40 px-1.5 py-0 text-[0.75rem] text-foreground">
                        P90/P50 {ratioText}
                      </span>
                    </div>
                  </div>
                  <div className="space-y-1.5">
                    <div className="grid grid-cols-[2.25rem_minmax(0,1fr)_4.5rem] items-center gap-2 text-[0.75rem]">
                      <span className="font-mono text-muted-foreground">P50</span>
                      <div className="h-2 w-full overflow-hidden rounded-full bg-muted/65">
                        {p50Width > 0 ? (
                          <div className="h-full rounded-full bg-brand" style={{ width: `${p50Width}%` }} />
                        ) : null}
                      </div>
                      <span className="text-right font-mono font-semibold text-foreground tabular-nums">
                        {formatLatencyValue(item.p50)}
                      </span>
                    </div>
                    <div className="grid grid-cols-[2.25rem_minmax(0,1fr)_4.5rem] items-center gap-2 text-[0.75rem]">
                      <span className="font-mono text-muted-foreground">P90</span>
                      <div className="h-2 w-full overflow-hidden rounded-full bg-muted/65">
                        {p90Width > 0 ? (
                          <div className="h-full rounded-full bg-sky-500" style={{ width: `${p90Width}%` }} />
                        ) : null}
                      </div>
                      <span className="text-right font-mono font-semibold text-sky-600 dark:text-sky-400 tabular-nums">
                        {formatLatencyValue(item.p90)}
                      </span>
                    </div>
                  </div>
                </div>
              )
            })}
          </div>
          <div className="flex items-center justify-between border-t border-border/55 pt-1.5 font-mono text-[0.75rem] text-muted-foreground tabular-nums">
            {axisTicks.map((tick, idx) => (
              <span key={idx}>{formatLatencyValue(tick)}</span>
            ))}
          </div>
        </div>
      )}
    </div>
  )
})

function CompactDonutTile({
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
  const uid = useId()
  const nonZero = slices.filter((s) => s.value > 0)
  const chartData = nonZero.length > 0 ? nonZero : [{ name: "暂无数据", value: 1, color: "var(--muted)" }]
  const total = nonZero.reduce((sum, s) => sum + s.value, 0)

  return (
    <div className="rounded-lg border border-border/75 bg-muted/15 p-3">
      <div className="mb-1.5 flex items-center justify-between gap-2 text-xs">
        <span className="inline-flex items-center gap-1.5 font-medium text-foreground">
          <Icon className="size-3.5 text-brand" />
          {title}
        </span>
        {badgeText ? (
          <Badge variant="outline" className="border-border bg-background/70 px-1.5 py-0 font-mono text-[0.75rem]">
            {badgeText}
          </Badge>
        ) : null}
      </div>
      <div className="flex items-center gap-2.5">
        <div className="relative h-24 w-24 shrink-0">
          <SafeChartBox heightClass="h-24">
            <PieChart>
              <Pie
                data={chartData}
                dataKey="value"
                nameKey="name"
                cx="50%"
                cy="50%"
                innerRadius={25}
                outerRadius={39}
                paddingAngle={nonZero.length > 1 ? 2 : 0}
                stroke="none"
                isAnimationActive={false}
              >
                {chartData.map((entry, idx) => (
                  <Cell key={`${uid}-tile-${idx}`} fill={entry.color} />
                ))}
              </Pie>
              <Tooltip
                formatter={(value: number | string) => [compactCount(Number(value)), "数量"]}
                contentStyle={{
                  borderRadius: "8px",
                  borderColor: "var(--border)",
                  background: "var(--popover)",
                  fontSize: "12px",
                }}
              />
            </PieChart>
          </SafeChartBox>
          <div className="pointer-events-none absolute inset-0 flex flex-col items-center justify-center">
            <span className="font-mono text-xs font-bold text-foreground">{centerValue}</span>
            <span className="text-[0.6875rem] text-muted-foreground">{centerLabel}</span>
          </div>
        </div>

        <div className="min-w-0 flex-1 space-y-2">
          {slices.map((s) => {
            const rawPct = total > 0 ? (s.value / total) * 100 : 0
            const pct = rawPct.toFixed(0)
            const barWidth = s.value > 0 ? Math.max(4, Math.min(100, rawPct)) : 0
            return (
              <div key={s.name} className="space-y-0.5 text-[0.75rem]" title={`${s.name}: ${compactCount(s.value)} (${pct}%)`}>
                <div className="flex items-center justify-between gap-2">
                  <span className="inline-flex min-w-0 items-center gap-1.5 text-muted-foreground">
                    <span className="size-2 shrink-0 rounded-full" style={{ backgroundColor: s.color }} />
                    <span className="truncate">{s.name}</span>
                  </span>
                  <span className="shrink-0 font-mono text-foreground tabular-nums">
                    {compactShortCount(s.value)} <span className="text-[0.75rem] text-muted-foreground">({pct}%)</span>
                  </span>
                </div>
                <div className="h-1 w-full overflow-hidden rounded-full bg-muted/65" aria-hidden="true">
                  {barWidth > 0 ? (
                    <div className="h-full rounded-full" style={{ width: `${barWidth}%`, backgroundColor: s.color }} />
                  ) : null}
                </div>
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
      <CompactDonutTile
        title="请求类型构成"
        icon={Layers3}
        centerValue={compactCount(mixTotal)}
        centerLabel="总请求"
        badgeText={`Max ${maxQpsText}`}
        slices={[
          { name: "流式", value: streamCount, color: "var(--brand)" },
          { name: "非流式", value: nonStreamCount, color: "#f59e0b" },
          { name: "生图", value: imageCount, color: "#10b981" },
        ]}
      />
      <CompactDonutTile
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
      return { label: "已重试200", cls: "border-emerald-500/30 bg-emerald-500/10 text-emerald-700 dark:text-emerald-400" }
    case "rate_limit":
      return { label: "限流429/529", cls: "border-amber-500/35 bg-amber-500/10 text-amber-700 dark:text-amber-400" }
    default:
      return { label: "上游故障", cls: "border-rose-500/35 bg-rose-500/10 text-rose-700 dark:text-rose-400" }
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
    <Card className="ops-surface border shadow-none">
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
                    "space-y-1.5 rounded-lg border border-border/75 bg-background/70 px-3 py-2",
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
                  <div className="h-1.5 w-full overflow-hidden rounded-full bg-muted/55">
                    <div
                      className={cn(
                        "h-full rounded-full transition-all",
                        fp.ignored ? "bg-muted-foreground/45" : fp.category === "rate_limit" ? "bg-amber-500/80" : "bg-rose-500/80",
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
