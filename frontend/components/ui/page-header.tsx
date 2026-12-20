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
        "flex flex-wrap items-center justify-between gap-x-4 gap-y-2.5 border-b border-border/75 pb-3.5",
        className,
      )}
    >
      <div className="flex min-w-0 flex-wrap items-center gap-3">
        <div className="flex min-w-0 items-center gap-2.5">
          {icon ? (
            <span className="flex size-7.5 shrink-0 items-center justify-center rounded-[var(--ui-radius)] border border-border/80 bg-card text-brand shadow-[var(--ops-shadow-control)]">
              {icon}
            </span>
          ) : null}
          <div className="min-w-0">
            <h2 className="truncate text-[1rem] font-semibold tracking-[-0.02em] text-foreground">{title}</h2>
            {description ? (
              <p className="mt-0.5 truncate text-xs text-muted-foreground">{description}</p>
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
