"use client"

import { memo } from "react"
import { Link } from "react-router-dom"
import { Badge } from "@/components/ui/badge"
import { Card, CardContent } from "@/components/ui/card"
import { Skeleton } from "@/components/ui/skeleton"
import { cn } from "@/lib/utils"
import type { SecurityCategory, SecurityOverviewResponse } from "@/lib/api-types"
import {
  cardIcon,
  severityBadgeClass,
  statusBorderClass,
} from "@/features/security/shared"

export const SecurityHeroSummary = memo(function SecurityHeroSummary({
  data,
  loading = false,
}: {
  data?: SecurityOverviewResponse | null
  loading?: boolean
}) {
  if (loading && !data) {
    return (
      <Card className="ops-kpi-hero ops-panel-radius border py-0 shadow-none" aria-busy="true">
        <CardContent className="flex items-center gap-4 p-3.5">
          <Skeleton className="size-16 shrink-0 ops-panel-radius" />
          <div className="min-w-0 flex-1 space-y-2">
            <Skeleton className="h-5 w-44" />
            <Skeleton className="h-5 w-72" />
          </div>
        </CardContent>
      </Card>
    )
  }
  if (!data) return null
  const score = data.score ?? 100

  const scoreOnInverse =
    score < 60
      ? "text-[var(--ops-status-danger-on-inverse)]"
      : score < 85
        ? "text-[var(--ops-status-warning-on-inverse)]"
        : "text-[var(--ops-status-success-on-inverse)]"
  const overallBadgeTone =
    data?.overall_status === "critical"
      ? "border-[color-mix(in_srgb,var(--ops-status-danger-on-inverse)_38%,transparent)] bg-[color-mix(in_srgb,var(--ops-status-danger-solid)_24%,transparent)] text-[var(--ops-status-danger-on-inverse)]"
      : data?.overall_status === "attention"
        ? "border-[color-mix(in_srgb,var(--ops-status-warning-on-inverse)_38%,transparent)] bg-[color-mix(in_srgb,var(--ops-status-warning-solid)_24%,transparent)] text-[var(--ops-status-warning-on-inverse)]"
        : "border-[color-mix(in_srgb,var(--ops-status-success-on-inverse)_34%,transparent)] bg-[color-mix(in_srgb,var(--ops-status-success-solid)_20%,transparent)] text-[var(--ops-status-success-on-inverse)]"
  const overallDotTone =
    data?.overall_status === "critical"
      ? "bg-[var(--ops-status-danger-on-inverse)]"
      : data?.overall_status === "attention"
        ? "bg-[var(--ops-status-warning-on-inverse)]"
        : "bg-[var(--ops-status-success-on-inverse)]"
  const criticalCount = data?.critical_count ?? 0
  const highCount = data?.high_count ?? 0
  const warningCount = data?.warning_count ?? 0

  return (
    <Card className="ops-kpi-hero ops-card-motion ops-panel-radius border py-0 shadow-none">
      <CardContent className="flex flex-col gap-4 p-4 lg:flex-row lg:items-center lg:justify-between">
        <div className="flex min-w-0 flex-1 items-center gap-4">
          <div className="flex size-16 shrink-0 flex-col items-center justify-center ops-inner-radius border border-[var(--ops-inverse-border)] bg-[var(--ops-surface-inverse-raised)] shadow-[var(--ui-rim-top)]">
            <span className={cn("font-mono text-2xl font-bold leading-none tabular-nums", scoreOnInverse)}>
              {score}
            </span>
            <span className="mt-1 text-xs font-medium text-[var(--ops-on-inverse-muted)]">安全分</span>
          </div>
          <div className="min-w-0 space-y-2">
            <div className="flex flex-wrap items-center gap-2">
              <span
                className={cn(
                  "inline-flex shrink-0 items-center gap-1.5 whitespace-nowrap ops-badge-radius border px-2.5 py-0.5 text-xs font-medium",
                  overallBadgeTone,
                )}
              >
                <span className={cn("size-1.5 rounded-full", overallDotTone)} aria-hidden="true" />
                {data?.overall_status === "critical"
                  ? "发现严重威胁"
                  : data?.overall_status === "attention"
                    ? "存在需关注告警"
                    : "防线运行平稳"}
              </span>
              <span className="inline-flex items-center ops-badge-radius border border-white/14 bg-white/[0.07] px-2.5 py-0.5 text-xs font-medium text-[var(--ops-on-inverse)]">
                {data?.capabilities?.sub2api_connected ? "Sub2API 只读遥测" : "纯上游防线模式"}
              </span>
            </div>
            <div className="flex flex-wrap items-center gap-3 text-xs">
              <Link
                to="/settings?tab=notifications"
                className="text-[var(--ops-on-inverse-muted)] underline decoration-white/30 underline-offset-4 transition-colors hover:text-[var(--ops-on-inverse)]"
              >
                去配置 TG / 飞书安全通知出口
              </Link>
            </div>
          </div>
        </div>

        <div className="grid shrink-0 grid-cols-3 gap-2 sm:gap-2.5">
          <div className="flex min-w-[78px] flex-col justify-between ops-inner-radius border border-white/10 bg-white/[0.06] px-3 py-2">
            <span className="text-xs text-[var(--ops-on-inverse-muted)]">严重</span>
            <span
              className={cn(
                "mt-1 font-mono text-lg font-semibold leading-none tabular-nums",
                criticalCount > 0 ? "text-[var(--ops-status-danger-on-inverse)]" : "text-[var(--ops-on-inverse)]",
              )}
            >
              <span className="sr-only">严重 </span>
              {criticalCount}
            </span>
          </div>
          <div className="flex min-w-[78px] flex-col justify-between ops-inner-radius border border-white/10 bg-white/[0.06] px-3 py-2">
            <span className="text-xs text-[var(--ops-on-inverse-muted)]">高危</span>
            <span
              className={cn(
                "mt-1 font-mono text-lg font-semibold leading-none tabular-nums",
                highCount > 0 ? "text-[var(--ops-status-danger-on-inverse)]" : "text-[var(--ops-on-inverse)]",
              )}
            >
              <span className="sr-only">高危 </span>
              {highCount}
            </span>
          </div>
          <div className="flex min-w-[78px] flex-col justify-between ops-inner-radius border border-white/10 bg-white/[0.06] px-3 py-2">
            <span className="text-xs text-[var(--ops-on-inverse-muted)]">预警</span>
            <span
              className={cn(
                "mt-1 font-mono text-lg font-semibold leading-none tabular-nums",
                warningCount > 0 ? "text-[var(--ops-status-warning-on-inverse)]" : "text-[var(--ops-on-inverse)]",
              )}
            >
              <span className="sr-only">预警 </span>
              {warningCount}
            </span>
          </div>
        </div>
      </CardContent>
    </Card>
  )
})

export const DefenseCardTile = memo(function DefenseCardTile({
  card,
  active,
  onToggle,
}: {
  card: {
    category: SecurityCategory
    label: string
    status: string
    alert_count: number
    primary_value: string
    sub_text: string
    plain_tip: string
  }
  active: boolean
  onToggle: (cat: SecurityCategory) => void
}) {
  const Icon = cardIcon(card.category)
  return (
    <button
      type="button"
      data-slot="card"
      data-interactive="true"
      data-active={active ? "true" : undefined}
      aria-pressed={active}
      onClick={() => onToggle(card.category)}
      className={cn(
        "ops-surface ops-card-motion flex flex-col justify-between gap-2 ops-panel-radius border p-3.5 text-left transition-colors",
        statusBorderClass(card.status, active),
        card.status === "critical"
          ? "ops-card-breathe-danger"
          : card.status === "warning"
            ? "ops-card-breathe-warning"
            : "ops-card-breathe-success",
      )}
    >
      <div className="flex items-start justify-between gap-2">
        <div className="flex items-center gap-2">
          <span
            className={cn(
              "flex size-7 shrink-0 items-center justify-center rounded-md",
              card.status === "critical"
                ? "bg-danger/15 text-danger"
                : card.status === "warning"
                  ? "bg-warning/15 text-warning"
                  : "bg-brand/12 text-brand",
            )}
          >
            <Icon className="size-4" />
          </span>
          <span className="text-xs font-semibold text-foreground">{card.label}</span>
        </div>
        <Badge
          variant="outline"
          className={cn(
            "shrink-0 whitespace-nowrap text-xs tabular-nums",
            card.alert_count > 0 ? severityBadgeClass(card.status) : "border-success/35 bg-success/10 text-success",
          )}
        >
          {card.alert_count > 0 ? `${card.alert_count} 项告警` : "正常"}
        </Badge>
      </div>
      <div>
        <p className="font-mono text-sm font-semibold text-foreground tabular-nums">{card.primary_value}</p>
        <p className="mt-0.5 truncate text-xs text-muted-foreground" title={card.sub_text}>
          {card.sub_text}
        </p>
      </div>
      <p className="border-t border-border/50 pt-1.5 text-xs leading-4 text-muted-foreground">
        {card.plain_tip}
      </p>
    </button>
  )
})
