import { useEffect, useRef, useState, type ReactNode } from "react"
import { ArrowUpRight } from "lucide-react"
import { UiRollingNumber } from "@ai-design-system/react/core"
import { Card, CardContent } from "@/components/ui/card"
import { cn, prefersReducedMotion } from "@/lib/utils"

export interface KpiMetricCardProps {
  label: ReactNode
  value: ReactNode
  hint?: ReactNode
  icon?: ReactNode
  tone?: "default" | "brand" | "success" | "warning" | "danger"
  valueClassName?: string
  progressPercent?: number | null
  progressClassName?: string
  rolling?: boolean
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

const NUMERIC_KPI_RE = /^[+\-−]?[$¥€£]?\d[\d,.]*[KkMmBb%]?$/

function isRollableKpiValue(value: ReactNode): value is string | number {
  if (typeof value === "number") return Number.isFinite(value)
  if (typeof value === "string") return NUMERIC_KPI_RE.test(value.trim())
  return false
}

function KpiRollingValue({ value }: { value: string }) {
  const initialRef = useRef(value)
  const [hasUpdated, setHasUpdated] = useState(false)
  const [reduced, setReduced] = useState(() =>
    typeof window === "undefined" ? true : prefersReducedMotion(),
  )

  useEffect(() => {
    setReduced(prefersReducedMotion())
  }, [])

  useEffect(() => {
    if (value !== initialRef.current) {
      setHasUpdated(true)
    }
  }, [value])

  if (reduced || !hasUpdated) {
    return <>{value}</>
  }

  return (
    <span className="inline-flex h-[1.12em] items-center align-top leading-[1.12] tabular-nums">
      <span className="sr-only tabular-nums">{value}</span>
      <UiRollingNumber value={value} />
    </span>
  )
}

/**
 * 全站标准 KPI 指标卡：强制 py-0 消除 Card 默认上下留白叠加，统一令牌圆角、等宽数字、UiRollingNumber 数值滚动与可选状态微光；
 * 传入 onClick 时自动渲染为无障碍语义按钮，支持悬停微光棱线/聚焦/选中态联动筛选（零悬停位移/放大）。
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
  rolling = true,
  className,
  onClick,
  active,
  disabled = false,
  title,
  ariaLabel,
}: KpiMetricCardProps) {
  const showProgress = progressPercent != null && Number.isFinite(progressPercent)
  const clampedPercent = showProgress ? Math.max(0, Math.min(100, Math.round(progressPercent))) : 0
  const renderedValue = rolling && isRollableKpiValue(value)
    ? <KpiRollingValue value={String(value).trim()} />
    : value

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
          "ops-card-motion ops-surface group text-card-foreground flex w-full cursor-pointer flex-col ops-panel-radius border py-0 text-left transition-[color,background-color,border-color,box-shadow]",
          "focus-visible:border-ring focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--ops-state-focus)]",
          "disabled:pointer-events-none disabled:cursor-not-allowed disabled:border-border/60 disabled:bg-muted/40 disabled:text-muted-foreground",
          TONE_CLASS[tone],
          active && "border-brand/60 bg-brand/[0.045] ring-1 ring-brand/20",
          className,
        )}
      >
        <span data-slot="card-content" className="block w-full space-y-1 px-3.5 py-2.5">
          <span className="flex items-center justify-between gap-2 text-xs font-medium tracking-[0.01em] text-muted-foreground">
            <span className="truncate">{label}</span>
            <span className="flex shrink-0 items-center gap-1 text-muted-foreground/85">
              {icon ? (
                <span className="flex items-center transition-transform duration-200 ease-out group-hover:scale-[1.08]">
                  {icon}
                </span>
              ) : null}
              {hint == null && !showProgress ? (
                <ArrowUpRight
                  className={cn(
                    "ops-kpi-cue size-3 shrink-0 transition-[opacity,transform,color] duration-200 ease-out",
                    active ? "text-brand opacity-90" : "opacity-45 group-hover:text-brand group-hover:opacity-100",
                  )}
                  aria-hidden="true"
                />
              ) : null}
            </span>
          </span>
          <span className={cn("ops-num-primary tabular-nums block font-mono text-[1.25rem] leading-tight text-[var(--ops-text-strong)]", valueClassName)}>
            {renderedValue}
          </span>
          {hint != null || showProgress ? (
            <span className="flex items-center justify-between gap-1.5 text-xs text-muted-foreground">
              <span className="truncate">{hint}</span>
              <span className="flex shrink-0 items-center gap-1.5">
                {showProgress ? (
                  <span className="h-[2.5px] w-12 shrink-0 overflow-hidden rounded-full bg-muted/65 xl:w-16" aria-hidden="true">
                    <span
                      className={cn("block h-full rounded-full bg-brand/85 transition-[width] duration-[var(--ops-dur-slow)] ease-out", progressClassName)}
                      style={{ width: `${clampedPercent}%` }}
                    />
                  </span>
                ) : null}
                <ArrowUpRight
                  className={cn(
                    "ops-kpi-cue size-3 shrink-0 transition-[opacity,transform,color] duration-200 ease-out",
                    active ? "text-brand opacity-90" : "opacity-45 group-hover:text-brand group-hover:opacity-100",
                  )}
                  aria-hidden="true"
                />
              </span>
            </span>
          ) : null}
        </span>
      </button>
    )
  }

  return (
    <Card
      title={title}
      className={cn("ops-panel-radius py-0", TONE_CLASS[tone], className)}
    >
      <CardContent className="space-y-1 px-3.5 py-2.5">
        <div className="flex items-center justify-between gap-2 text-xs font-medium tracking-[0.01em] text-muted-foreground">
          <span className="truncate">{label}</span>
          {icon ? <span className="flex shrink-0 items-center text-muted-foreground/85">{icon}</span> : null}
        </div>
        <p className={cn("ops-num-primary tabular-nums font-mono text-[1.25rem] leading-tight text-[var(--ops-text-strong)]", valueClassName)}>
          {renderedValue}
        </p>
        {hint != null || showProgress ? (
          <div className="flex items-center justify-between gap-1.5 text-xs text-muted-foreground">
            <span className="truncate">{hint}</span>
            {showProgress ? (
              <span className="h-[2.5px] w-12 shrink-0 overflow-hidden rounded-full bg-muted/65 xl:w-16" aria-hidden="true">
                <span
                  className={cn("block h-full rounded-full bg-brand/85 transition-[width] duration-[var(--ops-dur-slow)] ease-out", progressClassName)}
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
