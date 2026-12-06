import { RefreshCw } from "lucide-react"
import { Button } from "@/components/ui/button"
import { cn } from "@/lib/utils"

export interface RefreshActionButtonProps {
  refreshing: boolean
  onClick: () => void
  label?: string
  loadingLabel?: string
  className?: string
  disabled?: boolean
  ariaLabel?: string
  title?: string
}

/**
 * 全站标准刷新按钮：统一高度、最小宽度、令牌圆角、禁用防连点与无障碍忙碌状态。
 */
export function RefreshActionButton({
  refreshing,
  onClick,
  label = "刷新",
  loadingLabel = "刷新中",
  className,
  disabled = false,
  ariaLabel,
  title,
}: RefreshActionButtonProps) {
  return (
    <Button
      type="button"
      variant="outline"
      size="sm"
      disabled={refreshing || disabled}
      aria-busy={refreshing}
      aria-label={ariaLabel}
      title={title}
      onClick={onClick}
      className={cn(
        "h-8 min-w-[5.25rem] justify-center gap-1.5 rounded-[var(--ui-radius)] px-2.5 text-xs",
        className,
      )}
    >
      <RefreshCw className={cn("size-3.5 shrink-0", refreshing && "animate-spin")} aria-hidden="true" />
      <span>{refreshing ? loadingLabel : label}</span>
    </Button>
  )
}
