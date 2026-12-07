import {
  Activity,
  AlertTriangle,
  Bell,
  Bot,
  ChartNoAxesCombined,
  Coins,
  Gauge,
  KeyRound,
  Layers,
  ListChecks,
  Network,
  PackageCheck,
  ReceiptText,
  Server,
  Settings,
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

export interface WorkspaceRouteMeta {
  path: string
  title: string
  subtitle: string
  keywords: string
  icon: LucideIcon
  group: string
  section: string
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

const ROUTE_COMMAND_META: Record<string, { subtitle: string; keywords: string }> = {
  "/": { subtitle: "全局余额、急需处理告警与采集健康度", keywords: "home dashboard workbench 工作台 首页 总览" },
  "/runtime": { subtitle: "运行水位、分组并发与队列健康", keywords: "runtime monitor 实时监控 运行总览 运行态" },
  "/runtime/alerts": { subtitle: "热态账号追踪与最新错误日志", keywords: "runtime alerts errors 异常 热态 错误" },
  "/status": { subtitle: "分组健康小卡片与多时段历史趋势", keywords: "status group monitor 状态监控 分组 渠道监控" },
  "/pools": { subtitle: "CPA / Codex2API 号池总账与入口维护", keywords: "pools 号池 账号" },
  "/scheduler": { subtitle: "自适应调度策略与事件流", keywords: "scheduler adaptive 动态调度 策略" },
  "/security": { subtitle: "实时威胁雷达、DDoS/爆破/资金风控与新手白话百科", keywords: "security ddos brute force 安全防护 爆破 恶意注册 支付 资金" },
  "/channels": { subtitle: "上游账号配置、折扣率与连接同步", keywords: "channels 渠道 折扣 渠道列表" },
  "/channels/keys": { subtitle: "单渠道上游密钥、倍率对照与 Sub2API 分组联动", keywords: "channels keys api key 密钥管理 上游密钥 分组" },
  "/channels/pricing": { subtitle: "按上游分组聚合核验实扣偏差与毛利", keywords: "pricing model rmb cny 上游倍率核验 1刀 汇率 异常 渠道管理" },
  "/rates": { subtitle: "上下游倍率对照、倒挂告警与守卫暂停", keywords: "rates guard 倍率守护 倒挂 渠道管理" },
  "/rates/auto-pricing": { subtitle: "缺号时自动跟随上游加价保供", keywords: "auto pricing rate guard 自动调价 加价 保供 渠道管理" },
  "/analysis": { subtitle: "消耗核算 vs 现金流双轨经营对照", keywords: "analysis profit cashflow 经营分析 经营总览 双轨 毛利" },
  "/analysis/channels": { subtitle: "全渠道活跃天数、收入成本与盈亏排行", keywords: "analysis channels ranking 渠道毛利 排行 倒挂" },
  "/ledger": { subtitle: "日结快照与人工复核对账", keywords: "ledger 财务核账 历史日结 日结" },
  "/ledger/subscriptions": { subtitle: "Sub2API 订阅订单实收与用量流水", keywords: "subscriptions 套餐 订阅 套餐账" },
  "/ledger/recharges": { subtitle: "渠道充值增量汇总与阶段期末余额", keywords: "recharges 充值 汇总 台账 充值汇总" },
  "/ledger/recharges/events": { subtitle: "期间新增充值、修正事件逐笔筛选分页", keywords: "recharges events 充值明细 期间变化" },
}

const AUXILIARY_ROUTE_COMMANDS: WorkspaceRouteMeta[] = [
  {
    path: "/proxy-pools",
    title: "代理池管理",
    subtitle: "出站代理通道与健康检查",
    keywords: "proxy 代理池 代理池管理",
    icon: Network,
    group: "系统设置",
    section: "/settings",
  },
  {
    path: "/notifications",
    title: "通知管理",
    subtitle: "Telegram / Webhook / 飞书告警通道",
    keywords: "notifications 通知 告警 通知管理",
    icon: Bell,
    group: "系统设置",
    section: "/settings",
  },
  {
    path: "/captcha",
    title: "验证码服务",
    subtitle: "打码平台凭据、余额警戒与调用统计",
    keywords: "captcha 打码 验证码 验证码服务",
    icon: ShieldCheck,
    group: "系统设置",
    section: "/settings",
  },
  {
    path: "/settings",
    title: "系统设置",
    subtitle: "密码安全、同步调度与数据库配置",
    keywords: "settings 设置 系统 全局配置",
    icon: Settings,
    group: "系统设置",
    section: "/settings",
  },
]

/** 全站唯一路由目录（命令面板、导航高亮与页面标题同源派生）。 */
export const workspaceRouteCommands: WorkspaceRouteMeta[] = [
  ...workspaceNavigationGroups.flatMap((group) =>
    group.items.flatMap((item): WorkspaceRouteMeta[] => {
      if (item.children && item.children.length > 0) {
        return item.children.map((sub) => {
          const meta = ROUTE_COMMAND_META[sub.path]
          return {
            path: sub.path,
            title: sub.label,
            subtitle: meta?.subtitle ?? `${item.label} · ${sub.label}`,
            keywords: `${sub.label} ${item.label} ${meta?.keywords ?? ""} ${sub.path}`,
            icon: sub.icon ?? item.icon,
            group: group.label,
            section: item.path,
          }
        })
      }
      const meta = ROUTE_COMMAND_META[item.path]
      return [
        {
          path: item.path,
          title: item.label,
          subtitle: meta?.subtitle ?? item.label,
          keywords: `${item.label} ${meta?.keywords ?? ""} ${item.path}`,
          icon: item.icon,
          group: group.label,
          section: item.path,
        },
      ]
    }),
  ),
  ...AUXILIARY_ROUTE_COMMANDS,
]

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
