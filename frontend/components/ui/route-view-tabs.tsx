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
        "ops-spring-track inline-flex w-fit max-w-full flex-nowrap items-center gap-0.5 overflow-x-auto rounded-[var(--ops-radius-track)] border-0 bg-transparent p-[2px] [scrollbar-width:none] [&::-webkit-scrollbar]:hidden",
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
              "inline-flex h-7 items-center gap-1.5 rounded-[var(--ops-radius-control)] border border-transparent px-3 text-xs transition-[color,background-color] whitespace-nowrap",
              active
                ? "border-[var(--ui-btn-border,var(--ops-base-border))] bg-[image:var(--ui-btn-bg)] bg-[var(--ops-surface-panel)] font-medium text-[var(--ops-text-strong)] shadow-[var(--ui-btn-shadow,0_1px_2px_rgba(15,23,42,0.06))]"
                : "font-normal text-muted-foreground hover:text-[var(--ops-text-strong)]",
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
