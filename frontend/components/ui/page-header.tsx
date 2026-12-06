import type { ReactNode } from "react"
import { RefreshActionButton } from "@/components/ui/refresh-button"
import { cn } from "@/lib/utils"

export interface PageHeaderProps {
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
 * 全站标准数据页页头：裸画布横排 + 底部分隔线；左侧标题与主筛选，右侧状态副条 + 辅助操作 + 标准刷新按钮。
 */
export function PageHeader({
  icon,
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

  return (
    <div
      className={cn(
        "flex flex-wrap items-center justify-between gap-3 border-b border-border/70 pb-3",
        className,
      )}
    >
      <div className="flex min-w-0 flex-wrap items-center gap-2.5">
        <div className="flex min-w-0 items-center gap-2">
          {icon ? <span className="flex shrink-0 items-center text-brand">{icon}</span> : null}
          <div className="min-w-0">
            <h2 className="truncate text-sm font-semibold text-foreground">{title}</h2>
            {description ? (
              <p className="truncate text-xs text-muted-foreground">{description}</p>
            ) : null}
          </div>
        </div>
        {filters ? <div className="flex flex-wrap items-center gap-2">{filters}</div> : null}
      </div>

      {hasRight ? (
        <div className="flex flex-wrap items-center justify-end gap-2">
          {status ? (
            <div
              role="status"
              className="flex flex-wrap items-center gap-2 text-xs text-muted-foreground"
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
  )
}
