"use client"

import { memo, useMemo, useState } from "react"
import { Activity, ExternalLink, Fingerprint, Globe2, ShieldCheck } from "lucide-react"
import { Badge } from "@/components/ui/badge"
import { PlatformIcon } from "@/components/ui/platform-badge"
import { cn } from "@/lib/utils"
import type {
  OHLaoGroupStatusTimelinePoint,
  OHLaoOfficialProviderStatus,
  OHLaoVerificationFingerprint,
} from "@/lib/api-types"
import type { StatusTone } from "@/features/pools/shared"

function officialStatusTone(status: string): StatusTone {
  switch (status) {
    case "operational":
      return "success"
    case "degraded":
      return "warning"
    case "major_outage":
      return "danger"
    default:
      return "idle"
  }
}

function officialStatusText(status: string): string {
  switch (status) {
    case "operational":
      return "正常"
    case "degraded":
      return "波动"
    case "major_outage":
      return "故障"
    default:
      return "未知"
  }
}

function localStatusTone(status: string): StatusTone {
  switch (status) {
    case "healthy":
      return "success"
    case "degraded":
      return "warning"
    case "outage":
      return "danger"
    default:
      return "idle"
  }
}

function localStatusText(status: string, successRate: number, sampleCount: number): string {
  if (sampleCount <= 0 || status === "idle") return "待命"
  const pct = `${successRate.toFixed(1)}%`
  switch (status) {
    case "healthy":
      return `正常 · ${pct}`
    case "degraded":
      return `波动 · ${pct}`
    case "outage":
      return `异常 · ${pct}`
    default:
      return pct
  }
}

function verdictBadgeClass(verdict: string): string {
  switch (verdict) {
    case "both_healthy":
      return "border-success/35 bg-success/10 text-success"
    case "official_issue_routed":
      return "border-brand/40 bg-brand/10 text-brand"
    case "official_issue_impacted":
      return "border-warning/40 bg-warning/10 text-warning"
    case "local_degraded":
      return "border-danger/40 bg-danger/10 text-danger"
    default:
      return "border-border bg-muted/40 text-muted-foreground"
  }
}

function dotClass(tone: StatusTone): string {
  switch (tone) {
    case "success":
      return "bg-success"
    case "warning":
      return "bg-warning"
    case "danger":
      return "bg-danger"
    default:
      return "bg-muted-foreground/50"
  }
}

function textToneClass(tone: StatusTone): string {
  switch (tone) {
    case "success":
      return "text-success"
    case "warning":
      return "text-warning"
    case "danger":
      return "text-danger"
    default:
      return "text-muted-foreground"
  }
}

export const OfficialStatusStrip = memo(function OfficialStatusStrip({
  items,
  guardActiveVendors = [],
  loading = false,
  compact = false,
}: {
  items?: OHLaoOfficialProviderStatus[] | null
  guardActiveVendors?: string[]
  loading?: boolean
  compact?: boolean
}) {
  const list = items ?? []
  const hasGuard = guardActiveVendors.length > 0 || list.some((i) => i.autopilot_guard_active)

  return (
    <div className="ops-surface ops-panel-radius border p-3 space-y-2.5">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex flex-wrap items-center gap-2">
          <span className="inline-flex items-center gap-1.5 text-xs font-semibold text-foreground">
            <Globe2 className="size-3.5 text-brand" />
            官方状态
          </span>
          <span className="text-xs text-muted-foreground">
            上游官方状态页 vs 本站网关双轨对照（每 60s 同步）
          </span>
          {hasGuard ? (
            <Badge
              variant="outline"
              className="gap-1 border-warning/40 bg-warning/10 px-2 py-0 text-xs text-warning"
            >
              <ShieldCheck className="size-3" />
              官方故障防误杀保护已启用
            </Badge>
          ) : null}
        </div>
        {loading && list.length === 0 ? (
          <span className="text-xs text-muted-foreground">正在同步官方状态…</span>
        ) : null}
      </div>

      {list.length === 0 ? (
        <div className="grid grid-cols-1 gap-2 md:grid-cols-3">
          {["OpenAI", "Anthropic", "Google (Gemini)"].map((name) => (
            <div
              key={name}
              className="h-[74px] animate-pulse ops-radius border border-border/60 bg-muted/20"
            />
          ))}
        </div>
      ) : (
        <div className="grid grid-cols-1 gap-2.5 md:grid-cols-3">
          {list.map((item) => {
            const offTone = officialStatusTone(item.official_status)
            const locTone = localStatusTone(item.local_status)
            const ttftLabel =
              item.avg_ttft_ms > 0
                ? item.avg_ttft_ms >= 1000
                  ? `${(item.avg_ttft_ms / 1000).toFixed(2)}s`
                  : `${item.avg_ttft_ms}ms`
                : "-"
            const tpsLabel = item.avg_tps > 0 ? `${item.avg_tps.toFixed(1)} tok/s` : "-"

            return (
              <div
                key={item.provider}
                title={item.verdict_detail || item.official_description}
                className="space-y-1.5 rounded-[min(var(--ui-radius),8px)] border border-border/65 bg-muted/20 px-3 py-2.5"
              >
                <div className="flex items-center justify-between gap-2">
                  <div className="flex min-w-0 items-center gap-1.5">
                    <PlatformIcon platform={item.provider} className="size-3.5" />
                    <span className="truncate text-xs font-semibold text-foreground">{item.display_name}</span>
                    {item.official_page_url ? (
                      <a
                        href={item.official_page_url}
                        target="_blank"
                        rel="noreferrer"
                        className="text-muted-foreground hover:text-brand"
                        title={`查看 ${item.display_name} 官方状态页`}
                      >
                        <ExternalLink className="size-3" />
                      </a>
                    ) : null}
                  </div>
                  <Badge
                    variant="outline"
                    className={cn("shrink-0 px-1.5 py-0 ops-text-2xs", verdictBadgeClass(item.verdict))}
                  >
                    {item.verdict_label}
                  </Badge>
                </div>

                <div className="flex flex-wrap items-center justify-between gap-x-2 gap-y-1 ops-text-2xs">
                  <div className="flex flex-wrap items-center gap-x-2.5 gap-y-0.5">
                    <span className="inline-flex items-center gap-1 text-muted-foreground">
                      官方
                      <span className={cn("size-1.5 shrink-0 rounded-full", dotClass(offTone))} />
                      <strong className={cn("font-medium", textToneClass(offTone))}>
                        {officialStatusText(item.official_status)}
                      </strong>
                    </span>
                    <span className="inline-flex items-center gap-1 text-muted-foreground tabular-nums">
                      本站
                      <span className={cn("size-1.5 shrink-0 rounded-full", dotClass(locTone))} />
                      <strong className={cn("font-medium", textToneClass(locTone))}>
                        {localStatusText(item.local_status, item.local_success_rate, item.sample_count)}
                      </strong>
                    </span>
                  </div>
                  {!compact ? (
                    <span className="shrink-0 font-mono text-muted-foreground tabular-nums">
                      {ttftLabel} · {tpsLabel}
                    </span>
                  ) : null}
                </div>
              </div>
            )
          })}
        </div>
      )}
    </div>
  )
})

export function fingerprintBadgeMeta(status?: string, label?: string): { label: string; cls: string; dotCls: string; textCls: string } {
  switch (status) {
    case "verified":
      return {
        label: label || "指纹一致",
        cls: "border-success/35 bg-success/10 text-success",
        dotCls: "bg-success",
        textCls: "text-success",
      }
    case "mismatch":
      return {
        label: label || "模型不一致",
        cls: "border-danger/40 bg-danger/10 text-danger",
        dotCls: "bg-danger",
        textCls: "text-danger",
      }
    case "suspect":
      return {
        label: label || "轻微漂移",
        cls: "border-warning/40 bg-warning/10 text-warning",
        dotCls: "bg-warning",
        textCls: "text-warning",
      }
    case "degraded":
      return {
        label: label || "体验偏慢",
        cls: "border-warning/40 bg-warning/10 text-warning",
        dotCls: "bg-warning",
        textCls: "text-warning",
      }
    default:
      return {
        label: label || "暂无采样",
        cls: "border-border bg-muted/40 text-muted-foreground",
        dotCls: "bg-muted-foreground/40",
        textCls: "text-muted-foreground",
      }
  }
}

export const FingerprintBadge = memo(function FingerprintBadge({
  fingerprint,
  compact = false,
  plain = false,
}: {
  fingerprint?: OHLaoVerificationFingerprint | null
  compact?: boolean
  /** Plain text form: status dot + label only, no capsule border/background. */
  plain?: boolean
}) {
  if (!fingerprint) return null
  const meta = fingerprintBadgeMeta(fingerprint.status, fingerprint.status_label)
  const tipParts = [
    `协议指纹：${meta.label}`,
    `采样 ${fingerprint.sample_count} 笔`,
    fingerprint.checked_count > 0
      ? `模型一致率 ${fingerprint.model_match_rate.toFixed(1)}% (${fingerprint.checked_count - fingerprint.mismatch_count}/${fingerprint.checked_count})`
      : "模型一致率：暂无核验样本",
    `缓存命中 ${fingerprint.cache_hit_rate.toFixed(1)}%`,
    fingerprint.avg_tps > 0 ? `均速 ${fingerprint.avg_tps.toFixed(1)} tok/s` : null,
    fingerprint.ultrafast_rate > 0 ? `UltraFast ${fingerprint.ultrafast_rate.toFixed(1)}%` : null,
    fingerprint.issues && fingerprint.issues.length > 0 ? `异常项：${fingerprint.issues.join("；")}` : null,
  ].filter(Boolean)

  if (plain) {
    return (
      <span
        className={cn(
          "inline-flex shrink-0 items-center gap-1.5 ops-text-2xs font-medium whitespace-nowrap tabular-nums",
          meta.textCls,
        )}
        title={tipParts.join("\n")}
      >
        <span className={cn("size-1.5 shrink-0 rounded-full", meta.dotCls)} />
        <span>{meta.label}</span>
        {!compact && fingerprint.checked_count > 0 && fingerprint.status !== "verified" ? (
          <span>{fingerprint.model_match_rate.toFixed(0)}%</span>
        ) : null}
      </span>
    )
  }

  return (
    <Badge
      variant="outline"
      className={cn(
        "inline-flex shrink-0 items-center gap-1 ops-badge-radius px-1.5 py-0 ops-text-2xs font-medium tabular-nums",
        meta.cls,
      )}
      title={tipParts.join("\n")}
    >
      <Fingerprint className="size-3 shrink-0" />
      <span>{meta.label}</span>
      {!compact && fingerprint.checked_count > 0 && fingerprint.status !== "verified" ? (
        <span>{fingerprint.model_match_rate.toFixed(0)}%</span>
      ) : null}
    </Badge>
  )
})

function formatISOHHMMShort(iso?: string) {
  if (!iso) return ""
  const d = new Date(iso)
  if (Number.isNaN(d.getTime())) return ""
  const hh = d.getHours() < 10 ? `0${d.getHours()}` : String(d.getHours())
  const mm = d.getMinutes() < 10 ? `0${d.getMinutes()}` : String(d.getMinutes())
  return `${hh}:${mm}`
}

export const GroupHeartbeatChart = memo(function GroupHeartbeatChart({
  timeline,
  metric,
  tone,
  windowStartLabel,
}: {
  timeline: OHLaoGroupStatusTimelinePoint[]
  metric: "tps" | "ttft"
  tone: StatusTone
  windowStartLabel: string
}) {
  const [hoveredIdx, setHoveredIdx] = useState<number | null>(null)

  const series = useMemo(() => {
    return timeline.map((pt) => {
      const val =
        metric === "tps"
          ? pt.avg_tps != null && pt.avg_tps > 0
            ? pt.avg_tps
            : null
          : pt.avg_ttft_ms != null && pt.avg_ttft_ms > 0
            ? pt.avg_ttft_ms
            : pt.p90_ttft_ms != null && pt.p90_ttft_ms > 0
              ? pt.p90_ttft_ms
              : null
      return { pt, val }
    })
  }, [metric, timeline])

  const validValues = useMemo(
    () => series.map((s) => s.val).filter((v): v is number => v != null && Number.isFinite(v)),
    [series],
  )

  const strokeColor =
    tone === "danger"
      ? "var(--danger)"
      : tone === "warning"
        ? "var(--warning)"
        : metric === "tps"
          ? "var(--success)"
          : "var(--brand)"

  const geometry = useMemo(() => {
    if (validValues.length === 0 || series.length === 0) return null
    const width = 240
    const height = 36
    const padX = 4
    const padY = 4
    const minV = Math.min(...validValues) * 0.85
    const maxV = Math.max(...validValues) * 1.15
    const span = Math.max(maxV - minV, 1)
    const denom = Math.max(series.length - 1, 1)

    const coords: Array<{ idx: number; x: number; y: number; val: number }> = []
    series.forEach((s, idx) => {
      if (s.val == null) return
      const x = padX + (idx / denom) * (width - padX * 2)
      const y = height - padY - ((s.val - minV) / span) * (height - padY * 2)
      coords.push({ idx, x, y, val: s.val })
    })
    if (coords.length === 0) return null
    const linePath = coords
      .map((c, i) => `${i === 0 ? "M" : "L"} ${c.x.toFixed(1)} ${c.y.toFixed(1)}`)
      .join(" ")
    const areaPath =
      coords.length >= 2
        ? `${linePath} L ${coords[coords.length - 1].x.toFixed(1)} ${height} L ${coords[0].x.toFixed(1)} ${height} Z`
        : ""
    const last = coords[coords.length - 1]
    return { width, height, coords, linePath, areaPath, last }
  }, [series, validValues])

  const hovered = hoveredIdx != null ? series[hoveredIdx] ?? null : null
  const latestVal = validValues.length > 0 ? validValues[validValues.length - 1] : null

  const formatMetric = (v: number | null) => {
    if (v == null) return "-"
    if (metric === "tps") return `${v.toFixed(1)} tok/s`
    return v >= 1000 ? `${(v / 1000).toFixed(2)}s` : `${Math.round(v)}ms`
  }

  return (
    <div className="space-y-1" onMouseLeave={() => setHoveredIdx(null)}>
      <div className="relative h-9 w-full overflow-hidden rounded-[4px] border border-border/50 bg-muted/20 px-1 py-0.5">
        {geometry ? (
          <svg
            viewBox={`0 0 ${geometry.width} ${geometry.height}`}
            preserveAspectRatio="none"
            className="h-full w-full overflow-visible"
            aria-label={metric === "tps" ? "吐字速率心电图" : "首字延迟心电图"}
          >
            <line
              x1="0"
              y1={geometry.height * 0.5}
              x2={geometry.width}
              y2={geometry.height * 0.5}
              stroke="var(--border)"
              strokeWidth="1"
              strokeDasharray="3 3"
            />
            {geometry.areaPath ? (
              <path d={geometry.areaPath} fill={strokeColor} fillOpacity="0.14" />
            ) : null}
            <path
              d={geometry.linePath}
              fill="none"
              stroke={strokeColor}
              strokeWidth="1.8"
              strokeLinecap="round"
              strokeLinejoin="round"
              vectorEffect="non-scaling-stroke"
            />
            <circle cx={geometry.last.x} cy={geometry.last.y} r="2.8" fill={strokeColor} />
          </svg>
        ) : (
          <div className="flex h-full items-center justify-center ops-text-2xs text-muted-foreground">
            当前时段暂无心电采样
          </div>
        )}

        {series.length > 0 ? (
          <div className="absolute inset-0 flex">
            {series.map((s, idx) => (
              <div
                key={idx}
                className="flex-1"
                onMouseEnter={() => setHoveredIdx(idx)}
                title={`${formatISOHHMMShort(s.pt.bucket_start)}-${formatISOHHMMShort(s.pt.checked_at)} · ${
                  metric === "tps" ? "吐字" : "首字"
                } ${formatMetric(s.val)}`}
              />
            ))}
          </div>
        ) : null}
      </div>

      <div className="flex h-4 items-center justify-between text-xs text-muted-foreground">
        {hovered ? (
          <span className="truncate font-mono text-foreground tabular-nums">
            {formatISOHHMMShort(hovered.pt.bucket_start)}-{formatISOHHMMShort(hovered.pt.checked_at)} ·{" "}
            {metric === "tps" ? "吐字" : "首字"} {formatMetric(hovered.val)}
          </span>
        ) : (
          <>
            <span>{windowStartLabel}</span>
            <span className="inline-flex items-center gap-1 font-mono tabular-nums">
              <Activity className="size-2.5 text-muted-foreground/70" />
              {latestVal != null ? formatMetric(latestVal) : "现在"}
            </span>
          </>
        )}
      </div>
    </div>
  )
})
