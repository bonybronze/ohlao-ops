import type { ReactNode } from "react"
import { Card, CardContent } from "@/components/ui/card"
import { cn } from "@/lib/utils"

export interface KpiMetricCardProps {
  label: ReactNode
  value: ReactNode
  hint?: ReactNode
  icon?: ReactNode
  tone?: "default" | "brand" | "success" | "warning" | "danger"
  valueClassName?: string
  progressPercent?: number | null
  progressClassName?: string
  className?: string
}

const TONE_CLASS: Record<NonNullable<KpiMetricCardProps["tone"]>, string> = {
  default: "",
  brand: "border-brand/30",
  success: "ops-card-breathe-success",
  warning: "ops-card-breathe-warning",
  danger: "ops-card-breathe-danger",
}

/**
 * 全站标准 KPI 指标卡：强制 py-0 消除 Card 默认上下留白叠加，统一令牌圆角、等宽数字与可选状态微光。
 */
export function KpiMetricCard({
  label,
  value,
  hint,
  icon,
  tone = "default",
  valueClassName,
  progressPercent,
  progressClassName,
  className,
}: KpiMetricCardProps) {
  const showProgress = progressPercent != null && Number.isFinite(progressPercent)
  const clampedPercent = showProgress ? Math.max(0, Math.min(100, Math.round(progressPercent))) : 0

  return (
    <Card className={cn("rounded-[var(--ui-panel-radius)] border-border/70 py-0 shadow-none", TONE_CLASS[tone], className)}>
      <CardContent className="space-y-1 px-3 py-2.5">
        <div className="flex items-center justify-between gap-2 text-[0.75rem] text-muted-foreground">
          <span className="truncate">{label}</span>
          {icon ? <span className="flex shrink-0 items-center">{icon}</span> : null}
        </div>
        <p className={cn("font-mono text-lg font-bold leading-tight tabular-nums text-foreground", valueClassName)}>
          {value}
        </p>
        {hint != null || showProgress ? (
          <div className="flex items-center justify-between gap-2 text-[0.75rem] text-muted-foreground">
            <span className="truncate">{hint}</span>
            {showProgress ? (
              <span className="h-1 w-14 shrink-0 overflow-hidden rounded-full bg-muted/60" aria-hidden="true">
                <span
                  className={cn("block h-full rounded-full bg-brand/80 transition-[width] duration-300 ease-out", progressClassName)}
                  style={{ width: `${clampedPercent}%` }}
                />
              </span>
            ) : null}
          </div>
        ) : null}
      </CardContent>
    </Card>
  )
}
