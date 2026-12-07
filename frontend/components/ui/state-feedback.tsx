import type { ReactNode } from "react"
import { AlertCircle, Inbox, RefreshCw, type LucideIcon } from "lucide-react"
import { Button } from "@/components/ui/button"
import { Skeleton } from "@/components/ui/skeleton"
import { cn } from "@/lib/utils"

/**
 * 全站路由懒加载与页面切换共享骨架屏：统一跟随全局圆角与卡片边框令牌。
 */
export function PageLoading({ className }: { className?: string } = {}) {
  return (
    <div role="status" aria-live="polite" className={cn("space-y-3", className)}>
      <span className="sr-only">加载页面中...</span>
      <div className="ops-surface flex items-center justify-between gap-3 rounded-[var(--ui-panel-radius)] border px-3 py-2.5">
        <Skeleton className="h-4 w-40 rounded-[var(--ui-radius)]" />
        <Skeleton className="h-7 w-28 rounded-[var(--ui-radius)]" />
      </div>
      <div className="grid grid-cols-2 gap-2.5 sm:grid-cols-4">
        <Skeleton className="h-20 rounded-[var(--ui-panel-radius)]" />
        <Skeleton className="h-20 rounded-[var(--ui-panel-radius)]" />
        <Skeleton className="h-20 rounded-[var(--ui-panel-radius)]" />
        <Skeleton className="h-20 rounded-[var(--ui-panel-radius)]" />
      </div>
      <div className="grid gap-3 xl:grid-cols-2">
        <Skeleton className="h-56 rounded-[var(--ui-panel-radius)]" />
        <Skeleton className="h-56 rounded-[var(--ui-panel-radius)]" />
      </div>
    </div>
  )
}

/**
 * 全站统一空态提示容器：支持紧凑模式或标准卡片留白，遵循主题圆角变量。
 */
export function EmptyState({
  icon: Icon = Inbox,
  title,
  description,
  action,
  compact = false,
  className,
}: {
  icon?: LucideIcon
  title: string
  description?: string
  action?: ReactNode
  compact?: boolean
  className?: string
}) {
  return (
    <div
      className={cn(
        "flex flex-col items-center justify-center rounded-[var(--ui-panel-radius)] border border-dashed border-border bg-background/65 text-center",
        compact ? "px-4 py-6" : "px-6 py-10",
        className,
      )}
    >
      <span className="mb-2 inline-flex size-8 items-center justify-center rounded-[var(--ui-radius)] border border-border/70 bg-muted/40 text-muted-foreground">
        <Icon className="size-4" aria-hidden="true" />
      </span>
      <p className="text-xs font-medium text-foreground">{title}</p>
      {description ? <p className="mt-1 max-w-md text-xs leading-5 text-muted-foreground">{description}</p> : null}
      {action ? <div className="mt-3 flex flex-wrap items-center justify-center gap-2">{action}</div> : null}
    </div>
  )
}

/**
 * 全站统一接口错误横幅：统一语义色边框/底色，并可选提供重试按钮。
 */
export function ErrorAlert({
  title,
  message,
  onRetry,
  retrying = false,
  className,
}: {
  title?: string
  message: string
  onRetry?: () => void
  retrying?: boolean
  className?: string
}) {
  return (
    <div
      role="alert"
      className={cn(
        "flex flex-wrap items-center justify-between gap-2 rounded-[var(--ui-radius)] border border-destructive/30 bg-destructive/10 px-3.5 py-2.5 text-xs text-destructive",
        className,
      )}
    >
      <div className="flex min-w-0 items-start gap-2">
        <AlertCircle className="mt-0.5 size-4 shrink-0" aria-hidden="true" />
        <div className="min-w-0 space-y-0.5">
          {title ? <p className="font-medium">{title}</p> : null}
          <p className="break-words">{message}</p>
        </div>
      </div>
      {onRetry ? (
        <Button
          type="button"
          variant="outline"
          size="sm"
          disabled={retrying}
          onClick={onRetry}
          className="h-7 shrink-0 gap-1 rounded-[var(--ui-radius)] border-destructive/30 bg-background/80 px-2.5 text-xs text-destructive hover:bg-destructive/10 hover:text-destructive"
        >
          <RefreshCw className={cn("size-3", retrying && "animate-spin")} aria-hidden="true" />
          重试
        </Button>
      ) : null}
    </div>
  )
}
