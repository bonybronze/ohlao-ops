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
 * 全站标准数据页页头：裸画布双层结构 + 底部分隔线；
 * 主行固定左侧标题、右侧状态副条/辅助操作/刷新按钮，避免筛选条变宽时把右侧控制区挤到末行产生大片留白；
 * 传入 filters 时在主行下方渲染紧凑独立的筛选行。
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
        "flex flex-col gap-2.5 border-b border-border/75 pb-3",
        className,
      )}
    >
      <div className="flex flex-wrap items-center justify-between gap-x-4 gap-y-2">
        <div className="flex min-w-0 items-center gap-2.5">
          {icon ? (
            <span className="flex size-7.5 shrink-0 items-center justify-center rounded-[min(var(--ui-radius),8px)] border border-border/80 bg-card text-brand shadow-[var(--ops-shadow-control)]">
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

      {filters ? (
        <div data-slot="page-header-filters" className="flex min-w-0 flex-wrap items-center gap-2">
          {filters}
        </div>
      ) : null}
    </div>
  )
}
