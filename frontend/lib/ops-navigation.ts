import {
  Activity,
  Bot,
  ChartNoAxesCombined,
  Home,
  ReceiptText,
  Server,
  ShieldCheck,
  type LucideIcon,
} from "lucide-react"

export interface WorkspaceNavItem {
  path: string
  label: string
  icon: LucideIcon
}

export interface WorkspaceNavGroup {
  label: string
  items: WorkspaceNavItem[]
}

export const workspaceNavigationGroups: WorkspaceNavGroup[] = [
  {
    label: "总览",
    items: [{ path: "/", label: "首页", icon: Home }],
  },
  {
    label: "监控与调度",
    items: [
      { path: "/runtime", label: "实时监控", icon: Activity },
      { path: "/scheduler", label: "动态调度", icon: Bot },
    ],
  },
  {
    label: "渠道与倍率",
    items: [
      { path: "/rates", label: "倍率守护", icon: ShieldCheck },
      { path: "/channels", label: "渠道管理", icon: Server },
    ],
  },
  {
    label: "经营与财务",
    items: [
      { path: "/analysis", label: "经营分析", icon: ChartNoAxesCombined },
      { path: "/ledger", label: "财务核账", icon: ReceiptText },
    ],
  },
]

export const workspaceNavigation: WorkspaceNavItem[] = workspaceNavigationGroups.flatMap((group) => group.items)

export function workspaceSection(pathname: string, search = "") {
  if (pathname === "/runtime" && new URLSearchParams(search).get("view") === "scheduler") {
    return "/scheduler"
  }
  if (pathname === "/operations") {
    return new URLSearchParams(search).get("tab") === "channels" ? "/channels" : "/rates"
  }
  if (pathname.startsWith("/analysis") || pathname === "/ledger/today") return "/analysis"
  if (pathname.startsWith("/ledger")) return "/ledger"
  if (["/runtime", "/pools", "/status"].includes(pathname)) return "/runtime"
  if (pathname === "/scheduler") return "/scheduler"
  if (pathname.startsWith("/rates")) return "/rates"
  if (pathname.startsWith("/channels")) return "/channels"
  if (["/settings", "/proxy-pools", "/captcha", "/notifications"].includes(pathname)) return "/settings"
  return pathname
}

export function workspaceTitle(pathname: string, search = "") {
  const auxiliary: Record<string, string> = {
    "/settings": "系统设置",
    "/proxy-pools": "代理池",
    "/captcha": "验证码服务",
    "/notifications": "通知管理",
    "/pools": "号池管理",
    "/status": "状态监控",
    "/ledger/subscriptions": "财务核账 · 套餐账",
    "/ledger/recharges": "财务核账 · 充值记录",
  }
  if (auxiliary[pathname]) return auxiliary[pathname]
  const section = workspaceSection(pathname, search)
  return workspaceNavigation.find((item) => item.path === section)?.label ?? "工作台"
}
