import {
  Activity,
  AlertTriangle,
  Bot,
  ChartNoAxesCombined,
  Coins,
  Gauge,
  KeyRound,
  Layers,
  ListChecks,
  PackageCheck,
  ReceiptText,
  Server,
  ShieldAlert,
  ShieldCheck,
  TrendingUp,
  WalletCards,
  type LucideIcon,
} from "lucide-react"

export interface WorkspaceNavSubItem {
  path: string
  label: string
  icon?: LucideIcon
}

export interface WorkspaceNavItem {
  path: string
  label: string
  icon: LucideIcon
  children?: WorkspaceNavSubItem[]
}

export interface WorkspaceNavGroup {
  label: string
  items: WorkspaceNavItem[]
}

export const workspaceNavigationGroups: WorkspaceNavGroup[] = [
  {
    label: "核心",
    items: [{ path: "/", label: "工作台", icon: Gauge }],
  },
  {
    label: "监控与调度",
    items: [
      {
        path: "/runtime",
        label: "实时监控",
        icon: Activity,
        children: [
          { path: "/runtime", label: "运行总览", icon: Activity },
          { path: "/runtime/alerts", label: "异常与热态", icon: AlertTriangle },
          { path: "/status", label: "状态监控", icon: Server },
          { path: "/pools", label: "号池管理", icon: Layers },
        ],
      },
      { path: "/scheduler", label: "动态调度", icon: Bot },
      { path: "/security", label: "安全防护", icon: ShieldAlert },
    ],
  },
  {
    label: "渠道与倍率",
    items: [
      {
        path: "/channels",
        label: "渠道管理",
        icon: Server,
        children: [
          { path: "/channels", label: "渠道列表", icon: Server },
          { path: "/channels/keys", label: "密钥管理", icon: KeyRound },
          { path: "/channels/pricing", label: "上游倍率核验", icon: Coins },
          { path: "/rates", label: "倍率守护", icon: ShieldCheck },
          { path: "/rates/auto-pricing", label: "自动调价", icon: TrendingUp },
        ],
      },
    ],
  },
  {
    label: "经营与财务",
    items: [
      {
        path: "/analysis",
        label: "经营分析",
        icon: ChartNoAxesCombined,
        children: [
          { path: "/analysis", label: "经营总览", icon: ChartNoAxesCombined },
          { path: "/analysis/channels", label: "渠道毛利排行", icon: TrendingUp },
        ],
      },
      {
        path: "/ledger",
        label: "财务核账",
        icon: ReceiptText,
        children: [
          { path: "/ledger", label: "历史日结", icon: ChartNoAxesCombined },
          { path: "/ledger/subscriptions", label: "套餐账", icon: PackageCheck },
          { path: "/ledger/recharges", label: "充值汇总", icon: WalletCards },
          { path: "/ledger/recharges/events", label: "充值明细", icon: ListChecks },
        ],
      },
    ],
  },
]

export const workspaceNavigation: WorkspaceNavItem[] = workspaceNavigationGroups.flatMap((group) => group.items)

export function workspaceSection(pathname: string, search = "") {
  if (pathname === "/runtime" && new URLSearchParams(search).get("view") === "scheduler") {
    return "/scheduler"
  }
  if (pathname.startsWith("/analysis") || pathname === "/ledger/today") return "/analysis"
  if (pathname.startsWith("/ledger")) return "/ledger"
  if (pathname.startsWith("/runtime") || ["/pools", "/status"].includes(pathname)) return "/runtime"
  if (pathname === "/scheduler") return "/scheduler"
  if (pathname.startsWith("/security")) return "/security"
  if (pathname === "/operations" || pathname.startsWith("/channels") || pathname.startsWith("/rates")) return "/channels"
  if (["/settings", "/proxy-pools", "/captcha", "/notifications"].includes(pathname)) return "/settings"
  return pathname
}

export function workspaceTitle(pathname: string, search = "") {
  const auxiliary: Record<string, string> = {
    "/settings": "系统设置",
    "/proxy-pools": "代理池",
    "/captcha": "验证码服务",
    "/notifications": "通知管理",
    "/runtime/alerts": "实时监控 · 异常与热态",
    "/pools": "号池管理",
    "/status": "状态监控",
    "/analysis/channels": "经营分析 · 渠道毛利排行",
    "/channels/keys": "渠道管理 · 密钥管理",
    "/channels/pricing": "渠道管理 · 上游倍率核验",
    "/rates": "渠道管理 · 倍率守护",
    "/rates/pricing": "渠道管理 · 上游倍率核验",
    "/rates/auto-pricing": "渠道管理 · 自动调价",
    "/ledger/subscriptions": "财务核账 · 套餐账",
    "/ledger/recharges": "财务核账 · 充值汇总",
    "/ledger/recharges/events": "财务核账 · 充值明细",
  }
  if (auxiliary[pathname]) return auxiliary[pathname]
  const section = workspaceSection(pathname, search)
  return workspaceNavigation.find((item) => item.path === section)?.label ?? "工作台"
}

export function workspaceBreadcrumb(
  pathname: string,
  search = "",
): { group: string; page: string; sub?: string } {
  const normalizedPath =
    pathname === "/ledger/today"
      ? "/analysis"
      : pathname === "/rates/pricing"
        ? "/channels/pricing"
        : pathname
  if (workspaceSection(pathname, search) === "/settings") {
    const title = workspaceTitle(pathname, search)
    return {
      group: "系统设置",
      page: title === "系统设置" ? "全局配置" : title,
    }
  }
  const section = workspaceSection(pathname, search)
  for (const group of workspaceNavigationGroups) {
    for (const item of group.items) {
      if (item.path === section) {
        const subItem = item.children?.find((sub) => sub.path === normalizedPath)
        return {
          group: group.label,
          page: item.label,
          sub: subItem ? subItem.label : undefined,
        }
      }
    }
  }
  return { group: "核心", page: workspaceTitle(pathname, search) }
}
