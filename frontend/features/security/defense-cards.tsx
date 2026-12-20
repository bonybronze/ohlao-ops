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
  scoreColorClass,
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
      <Card className="ops-kpi-hero rounded-[var(--ui-panel-radius)] border py-0 shadow-none" aria-busy="true">
        <CardContent className="flex items-center gap-4 p-3.5">
          <Skeleton className="size-16 shrink-0 rounded-[var(--ui-panel-radius)]" />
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

  return (
    <Card className="ops-kpi-hero ops-card-motion rounded-[var(--ui-panel-radius)] border py-0 shadow-none">
      <CardContent className="flex flex-col gap-3 p-3.5 lg:flex-row lg:items-center lg:justify-between">
        <div className="flex min-w-0 flex-1 items-start gap-4">
          <div className="flex size-16 shrink-0 flex-col items-center justify-center rounded-[var(--ui-panel-radius)] border border-border/80 bg-background/70">
            <span className={cn("font-mono text-2xl font-bold leading-none tabular-nums", scoreColorClass(score))}>
              {score}
            </span>
            <span className="mt-1 text-[0.75rem] text-muted-foreground">安全分</span>
          </div>
          <div className="min-w-0 space-y-1.5">
            <div className="flex flex-wrap items-center gap-2">
              <Badge
                variant="outline"
                className={cn(
                  "shrink-0 whitespace-nowrap text-[0.75rem]",
                  data?.overall_status === "critical"
                    ? "border-danger/40 bg-danger/10 text-danger"
                    : data?.overall_status === "attention"
                      ? "border-warning/40 bg-warning/10 text-warning"
                      : "border-success/40 bg-success/10 text-success",
                )}
              >
                {data?.overall_status === "critical"
                  ? "发现严重威胁"
                  : data?.overall_status === "attention"
                    ? "存在需关注告警"
                    : "防线运行平稳"}
              </Badge>
              <Badge variant="outline" className="border-border/70 bg-background/60 text-[0.75rem] text-muted-foreground">
                {data?.capabilities?.sub2api_connected ? "Sub2API 只读遥测" : "纯上游防线模式"}
              </Badge>
            </div>
            <div className="flex flex-wrap items-center gap-2 pt-0.5 text-[0.75rem]">
              <span className="inline-flex items-center gap-1 rounded border border-danger/30 bg-danger/10 px-2 py-0.5 font-medium text-danger tabular-nums">
                严重 {data?.critical_count ?? 0}
              </span>
              <span className="inline-flex items-center gap-1 rounded border border-danger/25 bg-danger/10 px-2 py-0.5 font-medium text-danger tabular-nums">
                高危 {data?.high_count ?? 0}
              </span>
              <span className="inline-flex items-center gap-1 rounded border border-warning/30 bg-warning/10 px-2 py-0.5 font-medium text-warning tabular-nums">
                预警 {data?.warning_count ?? 0}
              </span>
              <Link to="/settings?tab=notifications" className="text-muted-foreground underline underline-offset-2 hover:text-foreground">
                去配置 TG / 飞书安全通知出口
              </Link>
            </div>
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
      aria-pressed={active}
      onClick={() => onToggle(card.category)}
      className={cn(
        "ops-surface ops-card-motion flex flex-col justify-between gap-2 rounded-[var(--ui-panel-radius)] border p-3.5 text-left transition-colors",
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
            "shrink-0 whitespace-nowrap text-[0.75rem] tabular-nums",
            card.alert_count > 0 ? severityBadgeClass(card.status) : "border-success/35 bg-success/10 text-success",
          )}
        >
          {card.alert_count > 0 ? `${card.alert_count} 项告警` : "正常"}
        </Badge>
      </div>
      <div>
        <p className="font-mono text-sm font-semibold text-foreground tabular-nums">{card.primary_value}</p>
        <p className="mt-0.5 truncate text-[0.75rem] text-muted-foreground" title={card.sub_text}>
          {card.sub_text}
        </p>
      </div>
      <p className="border-t border-border/50 pt-1.5 text-[0.75rem] leading-4 text-muted-foreground">
        {card.plain_tip}
      </p>
    </button>
  )
})
