import { cn } from "@/lib/utils"

export function BusinessFinanceMetric({
  label,
  value,
  hint,
  tone = "muted",
}: {
  label: string
  value: string
  hint?: string
  tone?: "muted" | "brand" | "success" | "warning" | "danger"
}) {
  const toneClass = {
    muted: "text-foreground",
    brand: "text-brand",
    success: "text-success",
    warning: "text-warning",
    danger: "text-danger",
  }[tone]
  const compactValue = value.length >= 10
  return (
    <div className="min-w-0 rounded-lg border border-border/60 bg-card/85 px-3 py-2.5 shadow-sm shadow-black/5 dark:bg-muted/20">
      <p className="truncate text-xs text-muted-foreground">{label}</p>
      <p
        className={cn(
          "mt-1 whitespace-nowrap font-mono font-semibold leading-5 tabular-nums tracking-tight",
          compactValue ? "text-xs" : "text-sm",
          toneClass,
        )}
        title={value}
      >
        {value}
      </p>
      {hint ? (
        <p className="mt-1 truncate text-xs text-muted-foreground" title={hint}>
          {hint}
        </p>
      ) : null}
    </div>
  )
}
