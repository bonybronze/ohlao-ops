"use client"

import { Check, Filter, RotateCcw } from "lucide-react"
import {
  DEFAULT_IGNORED_ERROR_CLASSES,
  ERROR_IGNORE_OPTIONS,
  type IgnoredErrorClassKey,
} from "@/lib/error-ignore-filter"
import { cn } from "@/lib/utils"

export function ErrorIgnoreChips({
  selected,
  onToggle,
  onReset,
  ignoredCount,
  className,
}: {
  selected: IgnoredErrorClassKey[]
  onToggle: (key: IgnoredErrorClassKey) => void
  onReset?: () => void
  ignoredCount?: number
  className?: string
}) {
  const isDefault =
    selected.length === DEFAULT_IGNORED_ERROR_CLASSES.length &&
    DEFAULT_IGNORED_ERROR_CLASSES.every((item) => selected.includes(item))

  return (
    <div className={cn("flex flex-wrap items-center gap-1.5", className)}>
      <span className="inline-flex items-center gap-1 text-[0.75rem] font-medium text-muted-foreground">
        <Filter className="size-3 text-brand" />
        忽略错误
      </span>
      {ERROR_IGNORE_OPTIONS.map((option) => {
        const active = selected.includes(option.key)
        return (
          <button
            key={option.key}
            type="button"
            aria-pressed={active}
            title={option.hint}
            onClick={() => onToggle(option.key)}
            className={cn(
              "inline-flex h-6 items-center gap-1 rounded-[var(--ops-badge-radius,6px)] border px-2 text-[0.75rem] font-medium transition-colors",
              active
                ? "border-brand/40 bg-brand/10 text-brand"
                : "border-dashed border-border bg-transparent text-muted-foreground hover:border-border hover:text-foreground",
            )}
          >
            <Check className={cn("size-3", active ? "opacity-100" : "opacity-25")} />
            <span>{option.label}</span>
          </button>
        )
      })}
      {typeof ignoredCount === "number" ? (
        <span className="rounded-[var(--ops-badge-radius,6px)] bg-muted/45 px-1.5 py-0.5 font-mono text-[0.75rem] text-muted-foreground tabular-nums">
          已滤 {ignoredCount}
        </span>
      ) : null}
      {onReset && !isDefault ? (
        <button
          type="button"
          onClick={onReset}
          title="恢复默认忽略项（客户端 4xx + 模型 404）"
          className="inline-flex h-6 items-center gap-1 rounded-[var(--ops-badge-radius,6px)] px-1.5 text-[0.75rem] text-muted-foreground hover:bg-muted/50 hover:text-foreground"
        >
          <RotateCcw className="size-3" />
          默认
        </button>
      ) : null}
    </div>
  )
}
