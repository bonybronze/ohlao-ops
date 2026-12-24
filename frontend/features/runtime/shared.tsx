"use client"

import type { LucideIcon } from "lucide-react"
import { ChevronDown, Cpu, Database, HardDrive, Network } from "lucide-react"
import { UiCraftCard, UiKineticRing } from "@ai-design-system/react/core"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { CardTitle } from "@/components/ui/card"
import { KpiMetricCard } from "@/components/ui/kpi-metric-card"
import { formatShanghaiTime } from "@/lib/date"
import { cn } from "@/lib/utils"
import type { OHLaoHotAccount, OHLaoServerStatus } from "@/lib/api-types"

export const WINDOWS = [
  { key: "1m", label: "1分钟" },
  { key: "5m", label: "5分钟" },
  { key: "15m", label: "15分钟" },
  { key: "30m", label: "30分钟" },
  { key: "1h", label: "1小时" },
  { key: "6h", label: "6小时" },
  { key: "24h", label: "24小时" },
  { key: "7d", label: "7天" },
  { key: "custom", label: "自定义" },
] as const

export const REFRESH_INTERVALS = [
  { key: "0", label: "手动", ms: 0 },
  { key: "10", label: "10秒", ms: 10_000 },
  { key: "30", label: "30秒", ms: 30_000 },
  { key: "60", label: "1分钟", ms: 60_000 },
  { key: "300", label: "5分钟", ms: 300_000 },
] as const

export type RuntimeWindowKey = (typeof WINDOWS)[number]["key"]
export type RefreshIntervalKey = (typeof REFRESH_INTERVALS)[number]["key"]
export type GroupMode = "group" | "channel"

export function StatusStrip({ server }: { server?: OHLaoServerStatus }) {
  return (
    <div className="flex flex-wrap items-center divide-x divide-border/70 text-xs">
      <span className="inline-flex items-center gap-1.5 pr-3">
        <span
          className={cn(
            "size-1.5 rounded-full",
            server?.healthy ? "bg-success" : "bg-warning",
          )}
          aria-hidden="true"
        />
        <span className={cn("font-medium", server?.healthy ? "text-success" : "text-warning")}>
          {server?.stale ? "采集延迟" : "服务器在线"}
        </span>
      </span>
      <span className="inline-flex items-center gap-1.5 px-3 font-mono text-muted-foreground tabular-nums">
        <Cpu className="size-3.5 text-muted-foreground/75" />
        CPU <strong className="font-medium text-foreground">{decimal(server?.cpu_usage_percent, 1)}%</strong>
      </span>
      <span className="inline-flex items-center gap-1.5 px-3 font-mono text-muted-foreground tabular-nums">
        <HardDrive className="size-3.5 text-muted-foreground/75" />
        内存 <strong className="font-medium text-foreground">{decimal(server?.memory_usage_percent, 1)}%</strong>
      </span>
      <span className="inline-flex items-center gap-1.5 px-3">
        <Database className="size-3.5 text-muted-foreground/75" />
        <span className={cn("font-medium", server?.db_ok ? "text-success" : "text-danger")}>
          DB {server?.db_ok ? "正常" : "异常"}
        </span>
      </span>
      <span className="inline-flex items-center gap-1.5 pl-3">
        <Network className="size-3.5 text-muted-foreground/75" />
        <span className={cn("font-medium", server?.redis_ok ? "text-success" : "text-danger")}>
          Redis {server?.redis_ok ? "正常" : "异常"}
        </span>
      </span>
    </div>
  )
}

export function SourceBadge({
  connected,
  error,
  platformLabel = "Sub2API",
}: {
  connected?: boolean
  error?: string
  platformLabel?: string
}) {
  if (connected) {
    return (
      <Badge
        className="shrink-0 border-success/30 bg-success/10 text-success"
        variant="outline"
        title={`${platformLabel} 数据源正常`}
      >
        数据源正常
      </Badge>
    )
  }
  return (
    <Badge className="max-w-full shrink-0 border-danger/30 bg-danger/10 text-danger" variant="outline" title={error}>
      数据源未连接
    </Badge>
  )
}

export function MetricCard({
  icon: Icon,
  label,
  value,
  hint,
  tone = "brand",
  onClick,
  title,
  active,
}: {
  icon: LucideIcon
  label: string
  value: string
  hint: string
  tone?: "brand" | "success" | "warning" | "danger"
  onClick?: () => void
  title?: string
  active?: boolean
}) {
  const toneClass = {
    brand: "text-muted-foreground/80",
    success: "text-success",
    warning: "text-warning",
    danger: "text-danger",
  }[tone]
  return (
    <KpiMetricCard
      className="ops-surface"
      label={label}
      value={value}
      hint={hint}
      onClick={onClick}
      title={title}
      active={active}
      icon={<Icon className={cn("size-3.5 shrink-0", toneClass)} />}
    />
  )
}

export function PanelTitle({
  icon: Icon,
  title,
  badge,
}: {
  icon?: LucideIcon
  title: string
  badge?: string
}) {
  return (
    <CardTitle className="flex min-w-0 items-center gap-2 text-base font-semibold">
      {Icon ? <Icon className="size-4 shrink-0 text-brand" /> : null}
      <span className="truncate">{title}</span>
      {badge ? (
        <Badge variant="outline" className="shrink-0 border-border text-muted-foreground">
          {badge}
        </Badge>
      ) : null}
    </CardTitle>
  )
}

export function CollapseButton({
  collapsed,
  onClick,
}: {
  collapsed: boolean
  onClick: () => void
}) {
  return (
    <Button
      type="button"
      size="sm"
      variant="ghost"
      className="h-8 shrink-0 gap-1.5 px-2 text-xs text-muted-foreground"
      onClick={onClick}
    >
      <ChevronDown className={cn("size-4 transition-transform", collapsed && "-rotate-90")} />
      {collapsed ? "展开" : "收起"}
    </Button>
  )
}

export function ResourceRingGaugeCard({
  icon: Icon,
  label,
  valueText,
  percent: pct,
  tone = "brand",
}: {
  icon: LucideIcon
  label: string
  valueText: string
  percent: number
  tone?: "brand" | "success" | "warning" | "danger"
}) {
  const safePct = Math.max(0, Math.min(100, Number.isFinite(pct) ? pct : 0))
  const ringColor =
    tone === "danger"
      ? "var(--danger)"
      : tone === "warning"
        ? "var(--warning)"
        : tone === "success"
          ? "var(--success)"
          : "var(--brand)"

  const ringSlices = [
    { id: "used", label, value: safePct, color: ringColor },
    {
      id: "rest",
      label: "余量",
      value: Math.max(0, 100 - safePct),
      color: "color-mix(in srgb, var(--border) 65%, transparent)",
    },
  ]

  return (
    <UiCraftCard
      surface="bento"
      feel="fluid"
      className={cn(
        "ops-inner-radius bg-muted/25",
        tone === "danger"
          ? "text-danger"
          : tone === "warning"
            ? "text-warning"
            : tone === "success"
              ? "text-success"
              : "text-foreground",
      )}
      innerClassName="flex items-center justify-between gap-2 px-2.5 py-2"
    >
      <div className="min-w-0 flex-1" title={`${label} ${valueText}（剩余 ${(100 - safePct).toFixed(1)}%）`}>
        <p className="flex min-w-0 items-center gap-1 text-xs text-muted-foreground">
          <Icon className="size-3.5 shrink-0" />
          <span className="truncate">{label}</span>
        </p>
        <p className="mt-1 whitespace-nowrap font-mono text-sm font-bold leading-tight tabular-nums">{valueText}</p>
      </div>
      <UiKineticRing
        feel="fluid"
        slices={ringSlices}
        centerLabel=""
        centerValue={`${Math.round(safePct)}`}
        centerSub=""
        className={cn(
          "pointer-events-none w-10 shrink-0 gap-0 select-none",
          "[&_.ui-kring-legend]:hidden",
          "[&_.ui-kring-visual]:size-10 [&_.ui-kring-visual]:shrink-0",
          "[&_.ui-kring-center]:p-0",
          "[&_.ui-kring-center>span]:hidden",
          "[&_.ui-kring-center-val]:mt-0 [&_.ui-kring-center-val]:text-xs [&_.ui-kring-center-val]:font-semibold [&_.ui-kring-center-val]:text-foreground",
        )}
      />
    </UiCraftCard>
  )
}

export function MiniStat({
  icon: Icon,
  label,
  value,
  hint,
  tone = "default",
}: {
  icon?: LucideIcon
  label: string
  value: string
  hint?: string
  tone?: "default" | "brand" | "success" | "warning" | "danger"
}) {
  const textClass = tone === "brand" ? "text-brand" : toneText(tone)
  return (
    <div className={cn("flex flex-col justify-center rounded-lg border border-border bg-muted/25 px-2.5 py-2", textClass)}>
      <p className="inline-flex items-center gap-1 text-xs text-muted-foreground">
        {Icon ? <Icon className="size-3 shrink-0" /> : null}
        <span className="truncate">{label}</span>
      </p>
      <p className="mt-1 truncate font-mono text-sm font-bold leading-tight tabular-nums">{value}</p>
      {hint ? <p className="mt-0.5 truncate text-xs text-muted-foreground">{hint}</p> : null}
    </div>
  )
}

export function SplitRow({ icon: Icon, label, value }: { icon?: LucideIcon; label: string; value: string }) {
  return (
    <div className="flex min-h-9 min-w-0 items-center justify-between gap-3 rounded-lg border border-border bg-background/55 px-3 py-2">
      <span className="inline-flex items-center gap-1.5 whitespace-nowrap text-xs text-muted-foreground">
        {Icon ? <Icon className="size-3.5 shrink-0" /> : null}
        {label}
      </span>
      <span className="min-w-0 text-right font-mono text-sm font-semibold leading-tight text-foreground">{value}</span>
    </div>
  )
}

export function Pill({
  icon: Icon,
  label,
  tone = "default",
}: {
  icon: LucideIcon
  label: string
  tone?: "default" | "success" | "warning" | "danger"
}) {
  return (
    <span className={cn("inline-flex items-center gap-1.5 ops-badge-radius border px-2.5 py-1", tonePill(tone))}>
      <Icon className="size-3.5" />
      {label}
    </span>
  )
}

export function groupAccounts(items: OHLaoHotAccount[] | null | undefined, mode: GroupMode) {
  const safeItems = Array.isArray(items) ? items : []
  const map = new Map<string, OHLaoHotAccount[]>()
  for (const item of safeItems) {
    const groups = Array.isArray(item.groups) ? item.groups : []
    const channels = Array.isArray(item.channels) ? item.channels : []
    const keys = mode === "group"
      ? (groups.length > 0 ? groups : ["未分组"])
      : (channels.length > 0 ? channels : [item.platform || "未知渠道"])
    for (const key of keys) {
      const list = map.get(key) ?? []
      list.push(item)
      map.set(key, list)
    }
  }
  return Array.from(map.entries())
    .map(([name, accounts]) => ({
      name,
      accounts: accounts.slice().sort((a, b) => b.errors - a.errors || b.requests - a.requests),
      errors: accounts.reduce((sum, a) => sum + a.errors, 0),
      requests: accounts.reduce((sum, a) => sum + a.requests, 0),
      schedulable: accounts.filter((a) => a.schedulable).length,
      paused: accounts.filter((a) => !a.schedulable).length,
    }))
    .sort((a, b) => b.errors - a.errors || b.requests - a.requests)
}

export function labelList(values: string[] | null | undefined, fallback: string) {
  const list = Array.isArray(values) ? values : []
  return list.length > 0 ? list.join(" / ") : fallback
}

export function errorCodeFromMessage(message?: string) {
  return message?.match(/\b([45]\d{2})\b/)?.[1]
}

export function errorStatusLabel(statusCode?: number | null, message?: string) {
  const upstreamCode = errorCodeFromMessage(message)
  if (upstreamCode && (!statusCode || statusCode < 400)) return `上游 ${upstreamCode}`
  if (statusCode) return String(statusCode)
  return upstreamCode ? `HTTP ${upstreamCode}` : "-"
}

export function compactErrorMessage(message: string) {
  return message
    .replace(/\s+/g, " ")
    .replace(/^Recovered upstream error\s*/i, "上游返回 ")
    .trim()
}

export function toneText(tone: "default" | "success" | "warning" | "danger") {
  switch (tone) {
    case "success":
      return "text-success"
    case "warning":
      return "text-warning"
    case "danger":
      return "text-danger"
    default:
      return "text-foreground"
  }
}

export function tonePill(tone: "default" | "success" | "warning" | "danger") {
  switch (tone) {
    case "success":
      return "border-success/30 bg-success/10 text-success"
    case "warning":
      return "border-warning/30 bg-warning/10 text-warning"
    case "danger":
      return "border-danger/30 bg-danger/10 text-danger"
    default:
      return "border-border bg-background/70 text-muted-foreground"
  }
}

export function jobName(name: string) {
  switch (name) {
    case "ops_metrics_collector":
      return "指标采集"
    case "ops_alert_evaluator":
      return "告警评估"
    case "ops_preaggregation_hourly":
      return "小时聚合"
    case "ops_preaggregation_daily":
      return "每日聚合"
    case "ops_cleanup":
      return "日志清理"
    default:
      return name
  }
}

export function compact(value?: number | null) {
  if (value == null || !Number.isFinite(value)) return "0"
  return value.toLocaleString("en-US", { maximumFractionDigits: 0 })
}

export function compactShort(value?: number | null) {
  if (value == null || !Number.isFinite(value)) return "0"
  if (Math.abs(value) >= 1_000_000) return `${(value / 1_000_000).toFixed(2)}M`
  if (Math.abs(value) >= 10_000) return `${(value / 1_000).toFixed(1)}k`
  return value.toLocaleString("en-US", { maximumFractionDigits: 0 })
}

export function decimal(value?: number | null, digits = 1) {
  if (value == null || !Number.isFinite(value)) return "0"
  return value.toLocaleString("en-US", {
    minimumFractionDigits: 0,
    maximumFractionDigits: digits,
  })
}

export function percent(value?: number | null) {
  if (value == null || !Number.isFinite(value)) return "0%"
  return `${(value * 100).toFixed(value > 0 && value < 0.01 ? 2 : 1)}%`
}

export function ms(value?: number | null) {
  if (value == null || !Number.isFinite(value)) return "-"
  return `${Math.round(value)}ms`
}

export function tps(value?: number | null) {
  if (value == null || !Number.isFinite(value)) return "-"
  return `${decimal(value, 1)}/s`
}

export function parseSelectedSiteID(value: string) {
  if (!value.startsWith("site:")) return null
  const id = Number(value.slice(5))
  return Number.isInteger(id) && id > 0 ? id : null
}

export function timeOnly(iso?: string | null) {
  if (!iso) return "-"
  const formatted = formatShanghaiTime(iso)
  return formatted === "—" ? "-" : formatted
}
