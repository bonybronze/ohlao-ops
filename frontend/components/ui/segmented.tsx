import type { ReactNode } from "react"
import { Button } from "@/components/ui/button"
import { cn } from "@/lib/utils"

export interface SegmentedOption<T extends string = string> {
  value: T
  label: ReactNode
  icon?: ReactNode
  disabled?: boolean
}

export interface SegmentedProps<T extends string = string> {
  value: T
  onValueChange: (value: T) => void
  options: ReadonlyArray<SegmentedOption<T>>
  ariaLabel?: string
  className?: string
}

/**
 * 全站标准分段选择器：统一令牌容器边框与内嵌 h-7 胶囊选项。
 */
export function Segmented<T extends string = string>({
  value,
  onValueChange,
  options,
  ariaLabel,
  className,
}: SegmentedProps<T>) {
  return (
    <div
      role="group"
      aria-label={ariaLabel}
      className={cn(
        "inline-flex flex-wrap items-center gap-0.5 rounded-[var(--ui-radius)] border border-border/70 bg-muted/25 p-0.5",
        className,
      )}
    >
      {options.map((option) => {
        const active = value === option.value
        return (
          <Button
            key={option.value}
            type="button"
            size="sm"
            variant={active ? "default" : "ghost"}
            disabled={option.disabled}
            aria-pressed={active}
            onClick={() => onValueChange(option.value)}
            className="h-7 gap-1.5 rounded-[max(0px,calc(var(--ui-radius)-2px))] px-2.5 text-xs"
          >
            {option.icon ? <span className="flex shrink-0 items-center">{option.icon}</span> : null}
            <span>{option.label}</span>
          </Button>
        )
      })}
    </div>
  )
}
