import { Suspense, lazy, useRef, type KeyboardEvent, type ReactNode } from "react"
import { Button } from "@/components/ui/button"
import { useLiquidGlassEnabled } from "@/lib/liquid-glass-preference"
import { useDualSpringIndicator } from "@/lib/ui-motion"
import { cn } from "@/lib/utils"

const LazyLiquidSegmented = lazy(() =>
  import("@/components/liquid-glass-pilot").then((m) => ({ default: m.LiquidSegmented })),
)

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
 * 全站标准分段选择器：集成双弹簧物理滑块（未就绪时自动回退静态底色）与键盘方向键漫游。
 */
export function Segmented<T extends string = string>({
  value,
  onValueChange,
  options,
  ariaLabel,
  className,
}: SegmentedProps<T>) {
  const liquidGlass = useLiquidGlassEnabled()
  const trackRef = useRef<HTMLDivElement>(null)
  const optionsSignature = options
    .map((item) => `${item.value}:${typeof item.label === "string" || typeof item.label === "number" ? String(item.label) : ""}`)
    .join("|")
  useDualSpringIndicator(trackRef, {
    selector: '[aria-pressed="true"]',
    syncKey: `${value}::${optionsSignature}`,
  })

  const enabledIndices = options
    .map((item, idx) => (!item.disabled ? idx : -1))
    .filter((idx) => idx >= 0)
  const currentIdx = options.findIndex((item) => item.value === value)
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
    const targetOption = options[nextOptionIdx]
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
        "ops-spring-track inline-flex w-fit max-w-full flex-nowrap items-center gap-0.5 overflow-x-auto rounded-[min(var(--ui-radius),8px)] border border-border/75 bg-muted/65 p-0.5 ops-shadow-track [scrollbar-width:none] [&::-webkit-scrollbar]:hidden dark:bg-muted/35",
        "[&[data-indicator-ready='true']>button[aria-pressed='true']]:border-transparent [&[data-indicator-ready='true']>button[aria-pressed='true']]:bg-transparent [&[data-indicator-ready='true']>button[aria-pressed='true']]:shadow-none [&[data-indicator-ready='true']>button[aria-pressed='true']]:hover:bg-transparent",
        className,
      )}
    >
      <span
        aria-hidden="true"
        className={cn(
          "ops-spring-indicator rounded-[max(0px,calc(min(var(--ui-radius),8px)-2px))] border border-border/75 bg-card shadow-[0_1px_2px_rgba(15,23,42,0.08)] dark:border-white/12 dark:bg-popover dark:shadow-[0_1px_2px_rgba(0,0,0,0.4)]",
        )}
        style={{
          top: "var(--ui-tab-indicator-y, 2px)",
          height: "var(--ui-tab-indicator-h, calc(100% - 4px))",
        }}
      />
      {options.map((option, idx) => {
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
              "min-h-7 h-auto w-auto max-w-none shrink-0 gap-1.5 whitespace-nowrap rounded-[max(0px,calc(min(var(--ui-radius),8px)-2px))] border border-transparent px-2.5 py-1 text-xs transition-[color,transform] duration-[var(--ops-dur-fast)] active:scale-[0.97]",
              active
                ? "border-border/75 bg-card font-semibold text-foreground ops-shadow-control hover:bg-card dark:border-white/10 dark:bg-popover dark:hover:bg-popover"
                : "text-muted-foreground hover:bg-transparent hover:text-foreground",
            )}
          >
            {option.icon ? <span className="flex shrink-0 items-center">{option.icon}</span> : null}
            <span>{option.label}</span>
          </Button>
        )
      })}
    </div>
  )

  // 液态玻璃试点：开启且无禁用项时用 GlassTabs 透镜，CSS 版作加载兜底。
  if (liquidGlass && !options.some((option) => option.disabled)) {
    return (
      <Suspense fallback={cssTrack}>
        <LazyLiquidSegmented
          value={value}
          onValueChange={(next) => onValueChange(next as T)}
          options={options}
          ariaLabel={ariaLabel}
          className={className}
        />
      </Suspense>
    )
  }
  return cssTrack
}
