import { useEffect, type ReactNode } from "react"
import { createPortal } from "react-dom"
import { RefreshActionButton } from "@/components/ui/refresh-button"
import { useTopbarPageSlot } from "@/lib/topbar-page-slot-context"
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
 * 筛选靠左、状态/操作/刷新靠右，同一行锚定在底部分隔线上；
 * 若当前页仅含右侧状态/操作/刷新（无筛选条与说明文），桌面端自动上收到顶栏槽位，避免空出一整条横向空白带。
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
  const topbarSlot = useTopbarPageSlot()
  const hasFilters = Boolean(filters)
  const hasRefresh = Boolean(onRefresh)
  const hasStatus = Boolean(status)
  const hasActions = Boolean(actions)
  const hasActionControls = hasActions || hasRefresh
  const hasRight = hasStatus || hasActionControls
  const filtersOnlyRefresh = hasFilters && !hasStatus && !hasActions && hasRefresh
  const hasVisible = Boolean(description || hasFilters || hasRight)
  const canLiftToTopbar = Boolean(
    !hasFilters && !description && hasRight && topbarSlot?.slotEl && topbarSlot.isDesktop,
  )
  const setLiftedMeta = topbarSlot?.setLiftedMeta
  const setPageHasRefresh = topbarSlot?.setPageHasRefresh

  useEffect(() => {
    if (!setPageHasRefresh || !hasRefresh) return
    setPageHasRefresh(true)
    return () => {
      setPageHasRefresh(false)
    }
  }, [setPageHasRefresh, hasRefresh])

  useEffect(() => {
    if (!setLiftedMeta || !canLiftToTopbar) return
    const nextMeta = { hasRefresh, hasStatus, hasActions }
    setLiftedMeta(nextMeta)
    return () => {
      setLiftedMeta((prev) => (prev === nextMeta ? null : prev))
    }
  }, [setLiftedMeta, canLiftToTopbar, hasRefresh, hasStatus, hasActions])

  if (!hasVisible) {
    return <h2 className="sr-only">{title}</h2>
  }

  if (canLiftToTopbar && topbarSlot?.slotEl) {
    return (
      <>
        <h2 className="sr-only">{title}</h2>
        {createPortal(
          <div
            data-slot="page-header-lifted"
            className="flex min-w-0 items-center justify-end gap-1.5"
          >
            {status ? (
              <div
                role="status"
                className="flex items-center gap-1.5 whitespace-nowrap text-xs text-muted-foreground"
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
                className="h-7.5 min-w-0 px-2.5"
              />
            ) : null}
          </div>,
          topbarSlot.slotEl,
        )}
      </>
    )
  }

  return (
    <div
      data-slot="page-header"
      className={cn(
        "@container/page-header flex flex-col gap-2 border-b border-border/75 pb-3",
        className,
      )}
    >
      <h2 className="sr-only">{title}</h2>
      {hasFilters && description ? (
        <p className="min-w-0 text-xs text-muted-foreground @min-[48rem]/page-header:truncate">{description}</p>
      ) : null}

      {hasFilters || hasRight || (!hasFilters && description) ? (
        <div
          data-slot="page-header-row"
          data-has-filters={hasFilters ? "true" : undefined}
          data-filters-only-refresh={filtersOnlyRefresh ? "true" : undefined}
          className="flex min-w-0 flex-wrap items-center justify-between gap-x-3 gap-y-2"
        >
          {hasFilters ? (
            <div data-slot="page-header-filters" className="flex min-w-0 flex-wrap items-center gap-2">
              {filters}
            </div>
          ) : description ? (
            <p className="min-w-0 text-xs text-muted-foreground @min-[48rem]/page-header:truncate">{description}</p>
          ) : null}

          {hasRight ? (
            <div
              data-slot="page-header-right"
              data-has-status={hasStatus ? "true" : undefined}
              data-has-actions={hasActionControls ? "true" : undefined}
              data-single-action={hasRefresh && !hasActions ? "true" : undefined}
              className="ml-auto flex min-w-0 max-w-full flex-wrap items-center justify-end gap-x-3 gap-y-2"
            >
              {status ? (
                <div
                  role="status"
                  data-slot="page-header-status"
                  className="flex min-w-0 flex-wrap items-center justify-end gap-x-2 gap-y-1 text-xs text-muted-foreground"
                >
                  {status}
                </div>
              ) : null}
              {hasActionControls ? (
                <div
                  data-slot="page-header-actions"
                  className="flex min-w-0 flex-wrap items-center justify-end gap-2"
                >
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
      ) : null}
    </div>
  )
}
