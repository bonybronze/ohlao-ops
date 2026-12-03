"use client"

import { Link, useLocation } from "react-router-dom"
import { Coins, Server, ShieldCheck, TrendingUp } from "lucide-react"
import { cn } from "@/lib/utils"

const CHANNEL_SECTION_TABS = [
  { path: "/channels", label: "渠道列表", icon: Server, aliases: ["/operations"] },
  { path: "/channels/pricing", label: "上游倍率核验", icon: Coins, aliases: ["/rates/pricing"] },
  { path: "/rates", label: "倍率守护", icon: ShieldCheck, aliases: [] as string[] },
  { path: "/rates/auto-pricing", label: "自动调价", icon: TrendingUp, aliases: [] as string[] },
] as const

export function ChannelSectionTabs({ className }: { className?: string }) {
  const location = useLocation()

  return (
    <nav
      aria-label="渠道管理子视图"
      className={cn(
        "ops-surface inline-flex flex-wrap items-center gap-1 rounded-xl border p-1",
        className,
      )}
    >
      {CHANNEL_SECTION_TABS.map((tab) => {
        const active =
          location.pathname === tab.path ||
          tab.aliases.some((alias) => location.pathname === alias)
        const Icon = tab.icon
        return (
          <Link
            key={tab.path}
            to={tab.path}
            aria-current={active ? "page" : undefined}
            className={cn(
              "inline-flex items-center gap-1.5 rounded-lg px-2.5 py-1 text-xs font-medium transition-colors",
              active
                ? "bg-primary text-primary-foreground shadow-xs"
                : "text-muted-foreground hover:bg-muted/60 hover:text-foreground",
            )}
          >
            <Icon className="size-3.5 shrink-0" />
            <span>{tab.label}</span>
          </Link>
        )
      })}
    </nav>
  )
}
