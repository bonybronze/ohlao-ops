import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select"
import { cn } from "@/lib/utils"

export interface DataPaginationProps {
  page: number
  pageSize: number
  total: number
  pageSizeOptions?: number[]
  allowAllOption?: boolean
  onPageChange: (page: number) => void
  onPageSizeChange?: (pageSize: number) => void
  itemLabel?: string
  className?: string
}

const DEFAULT_PAGE_SIZE_OPTIONS = [10, 20, 50]

/**
 * 全站标准表格/列表底部分页条：展示总数、当前页码、可选每页条数切换与上/下一页控制。
 */
export function DataPagination({
  page,
  pageSize,
  total,
  pageSizeOptions = DEFAULT_PAGE_SIZE_OPTIONS,
  allowAllOption = false,
  onPageChange,
  onPageSizeChange,
  itemLabel = "条",
  className,
}: DataPaginationProps) {
  const showAll = allowAllOption && pageSize === 0
  const safePageSize = showAll ? Math.max(1, total) : Math.max(1, pageSize)
  const totalPages = showAll ? 1 : Math.max(1, Math.ceil(Math.max(0, total) / safePageSize))
  const currentPage = showAll ? 1 : Math.min(Math.max(1, page), totalPages)

  return (
    <div
      className={cn(
        "flex flex-wrap items-center justify-between gap-3 border-t border-border/75 bg-muted/20 px-4 py-2.5 text-xs text-muted-foreground",
        className,
      )}
    >
      <span className="tabular-nums">
        {showAll ? `共 ${total} ${itemLabel} · 已显示全部` : `共 ${total} ${itemLabel} · 第 ${currentPage} / ${totalPages} 页`}
      </span>
      <div className="flex items-center gap-2">
        {onPageSizeChange ? (
          <>
            <Badge variant="outline" className="text-[0.75rem] font-normal">
              每页
            </Badge>
            <Select
              value={showAll ? "all" : String(safePageSize)}
              onValueChange={(nextValue) => {
                if (allowAllOption && nextValue === "all") {
                  onPageSizeChange(0)
                  return
                }
                const parsed = Number(nextValue)
                if (Number.isFinite(parsed) && parsed > 0) {
                  onPageSizeChange(parsed)
                }
              }}
            >
              <SelectTrigger
                size="sm"
                aria-label="每页显示条数"
                className="h-7 w-20 rounded-[var(--ui-radius)] bg-background text-xs"
              >
                <SelectValue />
              </SelectTrigger>
              <SelectContent align="end">
                {pageSizeOptions.map((option) => (
                  <SelectItem key={option} value={String(option)}>
                    {option}
                  </SelectItem>
                ))}
                {allowAllOption ? (
                  <SelectItem value="all">全部</SelectItem>
                ) : null}
              </SelectContent>
            </Select>
          </>
        ) : null}
        <Button
          type="button"
          variant="outline"
          size="sm"
          className="h-7 rounded-[var(--ui-radius)] px-2.5 text-xs"
          disabled={currentPage <= 1}
          onClick={() => onPageChange(Math.max(1, currentPage - 1))}
        >
          上一页
        </Button>
        <Button
          type="button"
          variant="outline"
          size="sm"
          className="h-7 rounded-[var(--ui-radius)] px-2.5 text-xs"
          disabled={currentPage >= totalPages}
          onClick={() => onPageChange(Math.min(totalPages, currentPage + 1))}
        >
          下一页
        </Button>
      </div>
    </div>
  )
}
