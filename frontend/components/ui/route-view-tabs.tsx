import type { LucideIcon } from "lucide-react"
import { RouterSafeLink } from "@/components/ui/router-safe-link"
import { cn } from "@/lib/utils"

export interface RouteViewTabItem {
  to: string
  label: string
  icon?: LucideIcon
}

interface RouteViewTabsProps {
  items: RouteViewTabItem[]
  activePath: string
  ariaLabel?: string
  className?: string
}

/**
 * 同模块多视图顶部切换条（用于合并侧边栏后的成对页面：
 * 密钥管理 [全网密钥池 / 单渠道密钥]、上游模型广场 [模型与比价 / 实扣倍率核验]、倍率与调价 [倍率守护 / 自动调价]）。
 * 基于 RouterSafeLink，保留各视图独立 URL 与收藏能力，同时兼容无 Router 单测。
 */
export function RouteViewTabs({ items, activePath, ariaLabel = "子视图切换", className }: RouteViewTabsProps) {
  return (
    <nav
      aria-label={ariaLabel}
      className={cn(
        "inline-flex w-fit max-w-full flex-nowrap items-center gap-0.5 overflow-x-auto rounded-[min(var(--ui-radius),8px)] border border-border/75 bg-muted/65 p-0.5 shadow-[var(--ops-shadow-track)] [scrollbar-width:none] [&::-webkit-scrollbar]:hidden dark:bg-muted/35",
        className,
      )}
    >
      {items.map((item) => {
        const active = item.to === activePath
        const Icon = item.icon
        return (
          <RouterSafeLink
            key={item.to}
            to={item.to}
            aria-current={active ? "page" : undefined}
            className={cn(
              "inline-flex h-7 items-center gap-1.5 rounded-[max(0px,calc(min(var(--ui-radius),8px)-2px))] border px-2.5 text-xs font-medium transition-all whitespace-nowrap",
              active
                ? "border-border/75 bg-card font-semibold text-foreground shadow-[var(--ops-shadow-control)] dark:border-white/10 dark:bg-popover"
                : "border-transparent text-muted-foreground hover:text-foreground",
            )}
          >
            {Icon ? <Icon className="size-3.5 shrink-0" aria-hidden="true" /> : null}
            <span>{item.label}</span>
          </RouterSafeLink>
        )
      })}
    </nav>
  )
}
