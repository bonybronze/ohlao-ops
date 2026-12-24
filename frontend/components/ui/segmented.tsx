import { useRef, type KeyboardEvent, type ReactNode } from "react"
import { Check, ChevronDown } from "lucide-react"
import { Button } from "@/components/ui/button"
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu"
import { useDualSpringIndicator } from "@/lib/ui-motion"
import { cn } from "@/lib/utils"

export interface SegmentedOption<T extends string = string> {
  value: T
  label: ReactNode
  icon?: ReactNode
  disabled?: boolean
  /** 计数徽章；0 时整项弱化 */
  count?: number
  /** 异常提示红点（count>0 时显示） */
  alert?: boolean
}

export interface SegmentedProps<T extends string = string> {
  value: T
  onValueChange: (value: T) => void
  options: ReadonlyArray<SegmentedOption<T>>
  ariaLabel?: string
  className?: string
  /** 常用档外露，其余收进「更多」下拉；不传且选项 >5 时默认外露前 4 项 */
  primaryValues?: ReadonlyArray<T>
}

/**
 * 全站标准分段选择器：集成双弹簧物理滑块（未就绪时自动回退静态底色）与键盘方向键漫游。
 */
export function Segmented<T extends string = string>({
  value,
  onValueChange,
  options,
  ariaLabel,
  className,
  primaryValues,
}: SegmentedProps<T>) {
  const trackRef = useRef<HTMLDivElement>(null)
  const optionsSignature = options
    .map((item) => `${item.value}:${typeof item.label === "string" || typeof item.label === "number" ? String(item.label) : ""}`)
    .join("|")
  const primarySet = primaryValues ? new Set(primaryValues) : null
  const visibleOptions = primarySet
    ? options.filter((item) => primarySet.has(item.value))
    : options.length > 5
      ? options.slice(0, 4)
      : options
  const overflowOptions = options.filter((item) => !visibleOptions.includes(item))
  const overflowActive = overflowOptions.find((item) => item.value === value)
  useDualSpringIndicator(trackRef, {
    selector: '[aria-pressed="true"]',
    syncKey: `${value}::${optionsSignature}`,
  })

  const enabledIndices = visibleOptions
    .map((item, idx) => (!item.disabled ? idx : -1))
    .filter((idx) => idx >= 0)
  const currentIdx = visibleOptions.findIndex((item) => item.value === value)
  const fallbackTabIdx = enabledIndices[0] ?? 0

  function handleKeyDown(event: KeyboardEvent<HTMLDivElement>) {
    if (enabledIndices.length === 0) return

    const enabledPos = enabledIndices.indexOf(currentIdx)
    const safePos = enabledPos >= 0 ? enabledPos : 0
    let nextOptionIdx: number | null = null

    if (event.key === "ArrowRight") {
      nextOptionIdx = enabledIndices[(safePos + 1) % enabledIndices.length]
    } else if (event.key === "ArrowLeft") {
      nextOptionIdx =
        enabledIndices[(safePos - 1 + enabledIndices.length) % enabledIndices.length]
    } else if (event.key === "Home") {
      nextOptionIdx = enabledIndices[0]
    } else if (event.key === "End") {
      nextOptionIdx = enabledIndices[enabledIndices.length - 1]
    }

    if (nextOptionIdx === null) return
    const targetOption = visibleOptions[nextOptionIdx]
    if (!targetOption) return
    event.preventDefault()
    onValueChange(targetOption.value)
    const buttons = trackRef.current?.querySelectorAll<HTMLButtonElement>("button[data-slot='button']")
    buttons?.[nextOptionIdx]?.focus()
  }

  const cssTrack = (
    <div
      ref={trackRef}
      role="group"
      aria-label={ariaLabel}
      onKeyDown={handleKeyDown}
      className={cn(
        "ops-spring-track inline-flex w-fit max-w-full flex-nowrap items-center gap-0.5 overflow-x-auto rounded-[calc(var(--ops-radius-control)+3px)] border-0 bg-[color-mix(in_srgb,var(--ops-surface-canvas-deep)_52%,transparent)] p-[3px] [scrollbar-width:none] [&::-webkit-scrollbar]:hidden ",
        "[&[data-indicator-ready='true']>button[aria-pressed='true']]:border-transparent [&[data-indicator-ready='true']>button[aria-pressed='true']]:bg-transparent [&[data-indicator-ready='true']>button[aria-pressed='true']]:shadow-none [&[data-indicator-ready='true']>button[aria-pressed='true']]:hover:bg-transparent",
        className,
      )}
    >
      <span
        aria-hidden="true"
        className={cn(
          "ops-spring-indicator rounded-[var(--ops-radius-control)] border border-[color-mix(in_srgb,var(--ops-text-default)_18%,transparent)] bg-[var(--ops-surface-panel)] shadow-[inset_0_1px_0_rgba(255,255,255,0.65),0_1px_3px_rgba(15,23,42,0.10),0_5px_12px_-5px_rgba(15,23,42,0.16)] dark:bg-[var(--ops-surface-raised)] dark:shadow-[inset_0_1px_0_rgba(255,255,255,0.09),0_1px_3px_rgba(0,0,0,0.45),0_6px_14px_-5px_rgba(0,0,0,0.55)]",
        )}
        style={{
          top: "var(--ui-tab-indicator-y, 3px)",
          height: "var(--ui-tab-indicator-h, calc(100% - 6px))",
        }}
      />
      {visibleOptions.map((option, idx) => {
        const active = value === option.value
        const isTabStop = active || (currentIdx < 0 && idx === fallbackTabIdx)
        return (
          <Button
            key={option.value}
            type="button"
            size="sm"
            variant="ghost"
            disabled={option.disabled}
            tabIndex={option.disabled ? -1 : isTabStop ? 0 : -1}
            aria-pressed={active}
            onClick={() => onValueChange(option.value)}
            className={cn(
              "min-h-7 h-auto w-auto max-w-none shrink-0 gap-1.5 whitespace-nowrap rounded-[var(--ops-radius-control)] border-0 px-2.5 py-1 text-xs shadow-none transition-[color,background-color,transform] duration-[var(--ops-dur-fast)] active:scale-[0.97]",
              active
                ? "bg-[var(--ops-surface-panel)] font-semibold text-[var(--ops-text-strong)] shadow-[inset_0_1px_0_rgba(255,255,255,0.65),0_1px_3px_rgba(15,23,42,0.10),0_5px_12px_-5px_rgba(15,23,42,0.16)] hover:bg-[var(--ops-surface-panel)] dark:bg-[var(--ops-surface-raised)] dark:shadow-[inset_0_1px_0_rgba(255,255,255,0.09),0_1px_3px_rgba(0,0,0,0.45),0_6px_14px_-5px_rgba(0,0,0,0.55)] dark:hover:bg-[var(--ops-surface-raised)]"
                : "text-muted-foreground hover:bg-[color-mix(in_srgb,var(--ops-surface-panel)_65%,transparent)] hover:text-[var(--ops-text-strong)]",
              option.count === 0 && !active && "opacity-55",
            )}
          >
            {option.alert && (option.count ?? 0) > 0 ? (
              <span aria-hidden="true" className="size-1.5 shrink-0 rounded-full bg-red-500 shadow-[0_0_0_2px_rgba(239,68,68,0.16)]" />
            ) : null}
            {option.icon ? <span className="flex shrink-0 items-center">{option.icon}</span> : null}
            <span>{option.label}</span>
            {option.count !== undefined ? (
              <span
                className={cn(
                  "rounded-[var(--ops-badge-radius,999px)] px-1.5 py-px text-[11px] leading-4 font-medium tabular-nums",
                  active ? "bg-foreground/[0.07] text-foreground/70" : "bg-foreground/[0.055] text-muted-foreground",
                  option.count === 0 && "opacity-60",
                )}
              >
                {option.count}
              </span>
            ) : null}
          </Button>
        )
      })}
      {overflowOptions.length > 0 ? (
        <DropdownMenu>
          <DropdownMenuTrigger asChild>
            <Button
              type="button"
              size="sm"
              variant="ghost"
              aria-pressed={Boolean(overflowActive)}
              aria-label={overflowActive ? `更多选项，当前 ${typeof overflowActive.label === "string" ? overflowActive.label : ""}` : "更多选项"}
              className={cn(
                "min-h-7 h-auto w-auto max-w-none shrink-0 gap-1 whitespace-nowrap rounded-[var(--ops-radius-control)] border-0 px-2.5 py-1 text-xs shadow-none transition-[color,background-color,transform] duration-[var(--ops-dur-fast)] active:scale-[0.97]",
                overflowActive
                  ? "bg-white font-semibold text-foreground shadow-[inset_0_1px_0_rgba(255,255,255,0.65),0_1px_3px_rgba(15,23,42,0.10),0_5px_12px_-5px_rgba(15,23,42,0.16)] hover:bg-white dark:bg-popover dark:hover:bg-popover"
                  : "text-muted-foreground hover:bg-white/70 hover:text-foreground dark:hover:bg-white/[0.05]",
              )}
            >
              <span>{overflowActive ? overflowActive.label : "更多"}</span>
              <ChevronDown className="size-3.5 shrink-0 opacity-70" />
            </Button>
          </DropdownMenuTrigger>
          <DropdownMenuContent align="end" className="min-w-36">
            {overflowOptions.map((option) => (
              <DropdownMenuItem
                key={option.value}
                disabled={option.disabled}
                onSelect={() => onValueChange(option.value)}
                className="text-xs"
              >
                <span className="flex w-4 shrink-0 items-center">
                  {value === option.value ? <Check className="size-3.5" /> : null}
                </span>
                {option.icon ? <span className="flex shrink-0 items-center">{option.icon}</span> : null}
                <span className="flex-1">{option.label}</span>
                {option.count !== undefined ? (
                  <span className="text-[11px] tabular-nums text-muted-foreground">{option.count}</span>
                ) : null}
              </DropdownMenuItem>
            ))}
          </DropdownMenuContent>
        </DropdownMenu>
      ) : null}
    </div>
  )

  return cssTrack
}
