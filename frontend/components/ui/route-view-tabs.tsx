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
        "ops-spring-track inline-flex w-fit max-w-full flex-nowrap items-center gap-0.5 overflow-x-auto rounded-[var(--ops-radius-track)] border-0 bg-foreground/[0.055] p-[3px] ring-1 ring-inset ring-foreground/[0.05] dark:bg-white/[0.055] dark:ring-white/[0.06] [scrollbar-width:none] [&::-webkit-scrollbar]:hidden",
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
              "inline-flex h-7 items-center gap-1.5 rounded-[var(--ops-radius-control)] border-0 px-2.5 text-xs font-medium transition-[color,background-color] whitespace-nowrap",
              active
                ? "bg-[var(--ops-surface-panel)] font-semibold text-[var(--ops-text-strong)] shadow-[0_1px_2px_rgba(15,23,42,0.08),0_0_0_0.5px_rgba(15,23,42,0.06)] dark:bg-white/[0.11] dark:shadow-[inset_0_1px_0_rgba(255,255,255,0.09),0_1px_3px_rgba(0,0,0,0.45)]"
                : "text-muted-foreground hover:bg-foreground/[0.04] hover:text-[var(--ops-text-strong)] dark:hover:bg-white/[0.05]",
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
