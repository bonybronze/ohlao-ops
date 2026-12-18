import {
  Activity,
  AlertTriangle,
  Bell,
  Bot,
  Boxes,
  ChartNoAxesCombined,
  Coins,
  Database,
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
  Sparkles,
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
    items: [
      { path: "/", label: "工作台", icon: Gauge },
      { path: "/overview", label: "综合总览", icon: ChartNoAxesCombined },
      { path: "/autopilot", label: "智能调控", icon: Sparkles },
    ],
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
          { path: "/channels/key-hub", label: "密钥管理", icon: KeyRound },
          { path: "/channels/models", label: "上游模型广场", icon: Boxes },
          { path: "/rates", label: "倍率与调价", icon: ShieldCheck },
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

const sub2Only = new Set(["/scheduler", "/security", "/rates", "/rates/auto-pricing", "/ledger/subscriptions"])

export function workspaceRouteAvailable(path: string, main: boolean, showOverview = false) {
  const route = path.toLowerCase().replace(/\/+$/, "")
  if (route === "/overview") return showOverview
  return main || !sub2Only.has(route)
}

export const workspaceNavigation: WorkspaceNavItem[] = workspaceNavigationGroups.flatMap((group) => group.items)

const ROUTE_COMMAND_META: Record<string, { subtitle: string; keywords: string }> = {
  "/": { subtitle: "本站余额、官方状态、智能调控快览与急需处理告警", keywords: "home dashboard workbench 工作台 首页 总览" },
  "/overview": { subtitle: "双主站收入与上游成本，只读", keywords: "综合总览 overview" },
  "/autopilot": {
    subtitle: "无人值守止损护栏、变动待办箱、分组利润容灾矩阵与一键回滚",
    keywords: "autopilot inbox stop loss 智能调控 自动止损 暗涨 熔断 待办 容灾 矩阵 回滚",
  },
  "/runtime": { subtitle: "运行水位、分组并发与队列健康", keywords: "runtime monitor 实时监控 运行总览 运行态" },
  "/runtime/alerts": { subtitle: "热态账号追踪与最新错误日志", keywords: "runtime alerts errors 异常 热态 错误" },
  "/status": { subtitle: "官方状态对照、分组健康与实时心电图", keywords: "status group monitor 状态监控 分组 渠道监控 心电图 官方状态" },
  "/pools": { subtitle: "共享上游号池、主站核账关联与入口维护", keywords: "pools 号池 账号" },
  "/scheduler": { subtitle: "自适应调度策略与事件流", keywords: "scheduler adaptive 动态调度 策略" },
  "/security": { subtitle: "实时威胁雷达、DDoS/爆破/资金风控与新手白话百科", keywords: "security ddos brute force 安全防护 爆破 恶意注册 支付 资金" },
  "/channels": { subtitle: "上游账号配置、折扣率与连接同步", keywords: "channels 渠道 折扣 渠道列表" },
  "/channels/key-hub": {
    subtitle: "跨渠道全网上游密钥统一资产池、低价发现、失效清理与预备池核准",
    keywords: "key hub keys pool 全网密钥池 密钥池 资产池 预备池 低价 失效 /v1/models",
  },
  "/channels/keys": {
    subtitle: "单渠道密钥管理、分组绑定与批量同步至 Sub2API",
    keywords: "channels keys api key 密钥管理 单渠道密钥 上游密钥 分组 同步",
  },
  "/channels/models": {
    subtitle: "跨渠道模型聚合比价、价格异动颜色追踪与全网密钥池/Sub2API 接入联动",
    keywords: "models plaza upstream 上游模型广场 模型广场 聚合 比价 涨价 降价 新增 下架 变更 联动",
  },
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
    path: "/channels/keys",
    title: "单渠道密钥",
    subtitle: ROUTE_COMMAND_META["/channels/keys"].subtitle,
    keywords: ROUTE_COMMAND_META["/channels/keys"].keywords,
    icon: KeyRound,
    group: "渠道与倍率",
    section: "/channels",
  },
  {
    path: "/channels/pricing",
    title: "上游倍率核验",
    subtitle: ROUTE_COMMAND_META["/channels/pricing"].subtitle,
    keywords: ROUTE_COMMAND_META["/channels/pricing"].keywords,
    icon: Coins,
    group: "渠道与倍率",
    section: "/channels",
  },
  {
    path: "/rates/auto-pricing",
    title: "自动调价",
    subtitle: ROUTE_COMMAND_META["/rates/auto-pricing"].subtitle,
    keywords: ROUTE_COMMAND_META["/rates/auto-pricing"].keywords,
    icon: TrendingUp,
    group: "渠道与倍率",
    section: "/channels",
  },
  {
    path: "/proxy-pools",
    title: "代理池管理",
    subtitle: "出站代理通道、测速与节点占用",
    keywords: "proxy 代理池 代理池管理 出站代理",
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
    subtitle: "密码安全、同步调度、通知策略、备份恢复与全局配置",
    keywords: "settings 设置 系统 全局配置 系统设置",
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
  if (pathname === "/autopilot" || (pathname === "/channels/keys" && new URLSearchParams(search).get("view") === "inbox")) {
    return "/autopilot"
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
    "/autopilot": "智能调控",
    "/settings": "系统设置",
    "/proxy-pools": "代理池",
    "/captcha": "验证码服务",
    "/notifications": "通知管理",
    "/runtime/alerts": "实时监控 · 异常与热态",
    "/pools": "号池管理",
    "/status": "状态监控",
    "/analysis/channels": "经营分析 · 渠道毛利排行",
    "/channels/key-hub": "渠道管理 · 全网密钥池",
    "/channels/keys": "渠道管理 · 单渠道密钥",
    "/channels/models": "渠道管理 · 上游模型广场",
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

/** 将合并到同一侧边栏入口的视图子路由映射回侧边栏对应的父级子菜单 path，保证导航激活态不丢。 */
export function workspaceSidebarSubPath(pathname: string): string {
  switch (pathname) {
    case "/ledger/today":
      return "/analysis"
    case "/channels/keys":
      return "/channels/key-hub"
    case "/channels/pricing":
    case "/rates/pricing":
      return "/channels/models"
    case "/rates/auto-pricing":
      return "/rates"
    default:
      return pathname
  }
}

export function workspaceBreadcrumb(
  pathname: string,
  search = "",
): { group: string; page: string; sub?: string; parentPath?: string } {
  const normalizedPath =
    pathname === "/ledger/today"
      ? "/analysis"
      : pathname === "/rates/pricing"
        ? "/channels/pricing"
        : pathname
  const sidebarSubPath = workspaceSidebarSubPath(normalizedPath)
  const mergedSubLabels: Record<string, string> = {
    "/channels/keys": "密钥管理 · 单渠道密钥",
    "/channels/pricing": "上游模型广场 · 实扣核验",
    "/rates/auto-pricing": "倍率与调价 · 自动调价",
  }
  if (workspaceSection(pathname, search) === "/settings") {
    const title = workspaceTitle(pathname, search)
    return {
      group: "系统设置",
      page: title === "系统设置" ? "系统设置" : title,
    }
  }
  const section = workspaceSection(pathname, search)
  for (const group of workspaceNavigationGroups) {
    for (const item of group.items) {
      if (item.path === section) {
        const subItem = item.children?.find((sub) => sub.path === normalizedPath || sub.path === sidebarSubPath)
        return {
          group: group.label,
          page: item.label,
          sub: mergedSubLabels[normalizedPath] ?? (subItem ? subItem.label : undefined),
          parentPath: subItem && item.path !== normalizedPath ? item.path : undefined,
        }
      }
    }
  }
  return { group: "核心", page: workspaceTitle(pathname, search) }
}
