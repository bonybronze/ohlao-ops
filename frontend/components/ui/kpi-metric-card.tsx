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
  onClick?: () => void
  active?: boolean
  disabled?: boolean
  title?: string
  ariaLabel?: string
}

const TONE_CLASS: Record<NonNullable<KpiMetricCardProps["tone"]>, string> = {
  default: "",
  brand: "border-brand/30",
  success: "ops-card-breathe-success",
  warning: "ops-card-breathe-warning",
  danger: "ops-card-breathe-danger",
}

/**
 * 全站标准 KPI 指标卡：强制 py-0 消除 Card 默认上下留白叠加，统一令牌圆角、等宽数字与可选状态微光；
 * 传入 onClick 时自动渲染为无障碍语义按钮，支持悬停/按下/聚焦/选中态联动筛选。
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
  onClick,
  active,
  disabled = false,
  title,
  ariaLabel,
}: KpiMetricCardProps) {
  const showProgress = progressPercent != null && Number.isFinite(progressPercent)
  const clampedPercent = showProgress ? Math.max(0, Math.min(100, Math.round(progressPercent))) : 0

  if (onClick) {
    return (
      <button
        type="button"
        data-slot="card"
        data-interactive="true"
        data-active={active ? "true" : undefined}
        aria-pressed={active}
        aria-label={ariaLabel}
        title={title}
        disabled={disabled}
        onClick={onClick}
        className={cn(
          "ops-card-motion ops-surface text-card-foreground flex w-full cursor-pointer flex-col rounded-[var(--ui-panel-radius)] border py-0 text-left transition-[color,background-color,border-color,transform,box-shadow]",
          "hover:border-brand/45 hover:-translate-y-[0.5px] active:translate-y-0 active:scale-[0.995]",
          "focus-visible:border-ring focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring/40",
          "disabled:pointer-events-none disabled:cursor-not-allowed disabled:opacity-50",
          TONE_CLASS[tone],
          active && "border-brand/60 bg-brand/[0.045] ring-1 ring-brand/20",
          className,
        )}
      >
        <span data-slot="card-content" className="block w-full space-y-1 px-3.5 py-2.5">
          <span className="flex items-center justify-between gap-2 text-[0.75rem] font-medium tracking-[0.01em] text-muted-foreground">
            <span className="truncate">{label}</span>
            {icon ? <span className="flex shrink-0 items-center text-muted-foreground/85">{icon}</span> : null}
          </span>
          <span className={cn("block font-mono text-[1.25rem] font-semibold tracking-[-0.025em] leading-tight tabular-nums text-foreground", valueClassName)}>
            {value}
          </span>
          {hint != null || showProgress ? (
            <span className="flex items-center justify-between gap-1.5 text-[0.75rem] text-muted-foreground">
              <span className="truncate">{hint}</span>
              {showProgress ? (
                <span className="h-1 w-10 shrink-0 overflow-hidden rounded-full bg-muted/85 xl:w-14" aria-hidden="true">
                  <span
                    className={cn("block h-full rounded-full bg-brand/85 transition-[width] duration-300 ease-out", progressClassName)}
                    style={{ width: `${clampedPercent}%` }}
                  />
                </span>
              ) : null}
            </span>
          ) : null}
        </span>
      </button>
    )
  }

  return (
    <Card
      title={title}
      className={cn("rounded-[var(--ui-panel-radius)] py-0", TONE_CLASS[tone], className)}
    >
      <CardContent className="space-y-1 px-3.5 py-2.5">
        <div className="flex items-center justify-between gap-2 text-[0.75rem] font-medium tracking-[0.01em] text-muted-foreground">
          <span className="truncate">{label}</span>
          {icon ? <span className="flex shrink-0 items-center text-muted-foreground/85">{icon}</span> : null}
        </div>
        <p className={cn("font-mono text-[1.25rem] font-semibold tracking-[-0.025em] leading-tight tabular-nums text-foreground", valueClassName)}>
          {value}
        </p>
        {hint != null || showProgress ? (
          <div className="flex items-center justify-between gap-1.5 text-[0.75rem] text-muted-foreground">
            <span className="truncate">{hint}</span>
            {showProgress ? (
              <span className="h-1 w-10 shrink-0 overflow-hidden rounded-full bg-muted/85 xl:w-14" aria-hidden="true">
                <span
                  className={cn("block h-full rounded-full bg-brand/85 transition-[width] duration-300 ease-out", progressClassName)}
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
