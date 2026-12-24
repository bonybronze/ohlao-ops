import type { ReactNode } from "react"
import { RefreshActionButton } from "@/components/ui/refresh-button"
import { cn } from "@/lib/utils"

export interface PageHeaderProps {
  /** 保留兼容旧调用；页面标题已由顶栏面包屑唯一呈现，不再重复渲染图标。 */
  icon?: ReactNode
  title: ReactNode
  description?: ReactNode
  filters?: ReactNode
  status?: ReactNode
  actions?: ReactNode
  onRefresh?: () => void
  refreshing?: boolean
  refreshLabel?: string
  refreshLoadingLabel?: string
  refreshDisabled?: boolean
  className?: string
}

/**
 * 全站标准数据页工具行：页面标题只在顶栏出现一次（此处 sr-only 保留语义）。
 * 筛选靠左、状态/操作/刷新靠右，同一行锚定在底部分隔线上，不悬空。
 */
export function PageHeader({
  title,
  description,
  filters,
  status,
  actions,
  onRefresh,
  refreshing = false,
  refreshLabel,
  refreshLoadingLabel,
  refreshDisabled = false,
  className,
}: PageHeaderProps) {
  const hasRight = Boolean(status || actions || onRefresh)
  const hasVisible = Boolean(description || filters || hasRight)

  if (!hasVisible) {
    return <h2 className="sr-only">{title}</h2>
  }

  return (
    <div
      className={cn(
        "flex flex-col gap-2 border-b border-border/75 pb-3",
        className,
      )}
    >
      <h2 className="sr-only">{title}</h2>
      {filters && description ? (
        <p className="min-w-0 truncate text-xs text-muted-foreground">{description}</p>
      ) : null}

      {filters || hasRight || (!filters && description) ? (
        <div
          data-slot="page-header-row"
          className="flex min-w-0 flex-wrap items-center gap-x-3 gap-y-2"
        >
          {filters ? (
            <div data-slot="page-header-filters" className="flex min-w-0 flex-wrap items-center gap-2">
              {filters}
            </div>
          ) : description ? (
            <p className="min-w-0 truncate text-xs text-muted-foreground">{description}</p>
          ) : null}

          {hasRight ? (
            <div className="ml-auto flex max-w-full flex-wrap items-center justify-end gap-2">
              {status ? (
                <div
                  role="status"
                  className="flex flex-wrap items-center justify-end gap-x-2 gap-y-1 text-xs text-muted-foreground"
                >
                  {status}
                </div>
              ) : null}
              {actions}
              {onRefresh ? (
                <RefreshActionButton
                  refreshing={refreshing}
                  onClick={onRefresh}
                  label={refreshLabel}
                  loadingLabel={refreshLoadingLabel}
                  disabled={refreshDisabled}
                />
              ) : null}
            </div>
          ) : null}
        </div>
      ) : null}
    </div>
  )
}
