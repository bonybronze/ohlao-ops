import { useCallback, useEffect, useMemo, useRef, useState, type KeyboardEvent } from "react"
import { useLocation, useNavigate } from "react-router-dom"
import { useTheme } from "next-themes"
import { findZeroResultSuggestions } from "@ai-design-system/effects"
import {
  AlertTriangle,
  ArrowLeftRight,
  ChartNoAxesCombined,
  Clock,
  CornerDownLeft,
  Globe2,
  Keyboard,
  LayoutGrid,
  Moon,
  RefreshCw,
  Search,
  Server,
  ShieldAlert,
  Sparkles,
  Sun,
  Trash2,
  type LucideIcon,
} from "lucide-react"
import { openShortcutHelp } from "@/components/shortcut-help-dialog"
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogTitle,
} from "@/components/ui/dialog"
import { UiBadge } from "@ai-design-system/react/core"
import { Input } from "@/components/ui/input"
import { useDesignPreferences } from "@/components/theme-provider"
import { useOptionalOpsWorkspace } from "@/lib/ops-workspace-context"
import { workspaceRouteAvailable, workspaceRouteCommands } from "@/lib/ops-navigation"
import { useRegisteredPageCommands } from "@/lib/page-context-actions"
import { useChannels } from "@/lib/queries"
import { useTriggerRefresh } from "@/lib/refresh-context"
import { withThemeTransition } from "@/lib/theme-transition"
import { runViewTransition } from "@/lib/view-transition"
import { channelSupportsKeyManagement, channelTypeLabel } from "@/lib/format"
import { cn, safeStorageGet, safeStorageSet } from "@/lib/utils"

export const OPEN_COMMAND_PALETTE_EVENT = "ohlao-ops:open-command-palette"
const RECENT_COMMANDS_STORAGE_KEY = "ohlao_ops_recent_commands_v1"
const MAX_RECENT_COMMANDS = 4

export function openCommandPalette() {
  if (typeof window !== "undefined") {
    window.dispatchEvent(new CustomEvent(OPEN_COMMAND_PALETTE_EVENT))
  }
}

type CommandGroup = "当前页面" | "最近使用" | "切换实例" | "意图直达" | "页面导航" | "快捷操作" | "上游渠道"

interface PaletteCommand {
  id: string
  group: CommandGroup
  title: string
  subtitle?: string
  keywords: string
  icon: LucideIcon
  shortcut?: string[]
  action: () => void
}

function readRecentCommandIDs(): string[] {
  const raw = safeStorageGet(RECENT_COMMANDS_STORAGE_KEY)
  if (!raw) return []
  try {
    const parsed = JSON.parse(raw)
    if (!Array.isArray(parsed)) return []
    return parsed.filter((item): item is string => typeof item === "string").slice(0, MAX_RECENT_COMMANDS)
  } catch {
    return []
  }
}

function persistRecentCommandID(id: string, prev: string[]): string[] {
  const next = [id, ...prev.filter((item) => item !== id)].slice(0, MAX_RECENT_COMMANDS)
  safeStorageSet(RECENT_COMMANDS_STORAGE_KEY, JSON.stringify(next))
  return next
}

function matchesMultiTokenQuery(item: PaletteCommand, rawQuery: string): boolean {
  const tokens = rawQuery.trim().toLowerCase().split(/\s+/).filter(Boolean)
  if (tokens.length === 0) return true
  const haystack = `${item.title} ${item.subtitle ?? ""} ${item.keywords}`.toLowerCase()
  return tokens.every((token) => haystack.includes(token))
}

function escapeRegExp(value: string): string {
  return value.replace(/[.*+?^${}()|[\]\\]/g, "\\$&")
}

function HighlightText({ text, query }: { text: string; query: string }) {
  const tokens = Array.from(
    new Set(
      query
        .trim()
        .split(/\s+/)
        .map((t) => t.trim())
        .filter(Boolean),
    ),
  ).sort((a, b) => b.length - a.length)
  if (tokens.length === 0) return <>{text}</>
  const pattern = new RegExp(`(${tokens.map(escapeRegExp).join("|")})`, "gi")
  const parts = text.split(pattern)
  if (parts.length <= 1) return <>{text}</>
  const tokenSet = new Set(tokens.map((t) => t.toLowerCase()))
  return (
    <>
      {parts.map((part, idx) =>
        part && tokenSet.has(part.toLowerCase()) ? (
          <mark key={idx} className="rounded-[2px] bg-brand/15 px-0.5 font-semibold text-brand">
            {part}
          </mark>
        ) : (
          <span key={idx}>{part}</span>
        ),
      )}
    </>
  )
}

export function CommandPalette() {
  const navigate = useNavigate()
  const location = useLocation()
  const { resolvedTheme, setTheme } = useTheme()
  const { density, setDensity } = useDesignPreferences()
  const triggerRefresh = useTriggerRefresh()
  const channels = useChannels()
  const scope = useOptionalOpsWorkspace()
  const main = scope?.isMainInstance ?? true
  const sub2Enabled = main && (scope?.sub2Connected ?? true)
  const showOverview = scope?.showOverview ?? false
  const isDual = scope?.isDual ?? false
  const selectedInstanceID = scope?.selectedInstanceID ?? "main"
  const workspaceInstanceOptions = scope?.instances ?? []
  const selectInstance = scope?.selectInstance
  const pageCommands = useRegisteredPageCommands()
  const [open, setOpen] = useState(false)
  const [query, setQuery] = useState("")
  const [activeIndex, setActiveIndex] = useState(0)
  const [recentIDs, setRecentIDs] = useState<string[]>(() => readRecentCommandIDs())
  const optionRefs = useRef<Array<HTMLButtonElement | null>>([])

  const goTo = useCallback(
    (target: string) => {
      runViewTransition(() => navigate(target), { focusSelector: "#workspace-content" })
      setOpen(false)
    },
    [navigate],
  )

  useEffect(() => {
    function handleKeyDown(event: globalThis.KeyboardEvent) {
      if ((event.metaKey || event.ctrlKey) && event.key.toLowerCase() === "k") {
        event.preventDefault()
        setOpen((prev) => !prev)
      }
    }
    function handleOpenEvent() {
      setOpen(true)
    }
    window.addEventListener("keydown", handleKeyDown)
    window.addEventListener(OPEN_COMMAND_PALETTE_EVENT, handleOpenEvent)
    return () => {
      window.removeEventListener("keydown", handleKeyDown)
      window.removeEventListener(OPEN_COMMAND_PALETTE_EVENT, handleOpenEvent)
    }
  }, [])

  useEffect(() => {
    if (!open) {
      setQuery("")
      setActiveIndex(0)
    }
  }, [open])

  const baseCommands = useMemo<PaletteCommand[]>(() => {
    const contextItems: PaletteCommand[] = pageCommands.map((cmd) => ({
      id: `ctx:${cmd.id}`,
      group: "当前页面",
      title: cmd.title,
      subtitle: cmd.subtitle,
      keywords: `当前页面 本页 ${cmd.keywords}`,
      icon: cmd.icon,
      shortcut: cmd.shortcut,
      action: () => {
        setOpen(false)
        cmd.action()
      },
    }))

    const intentItems: PaletteCommand[] = [
      {
        id: "intent:p0-stop-loss",
        group: "意图直达",
        title: "处理 P0 紧急止损待办",
        subtitle: "直达智能调控待办箱并自动筛选 P0 紧急倒挂/暗涨建议",
        keywords: "intent 止损 亏钱 倒挂 暗涨 紧急 p0 处理 待办",
        icon: ShieldAlert,
        action: () => goTo("/autopilot?tab=pending&severity=p0"),
      },
      {
        id: "intent:single-provider",
        group: "意图直达",
        title: "排查单点上游与分组容灾",
        subtitle: "直达智能调控分组体检矩阵，定位仅剩单一厂商的高危分组",
        keywords: "intent 单点 容灾 备胎 风险 体检 矩阵",
        icon: AlertTriangle,
        action: () => goTo("/autopilot?tab=matrix"),
      },
      {
        id: "intent:arbitrage-keys",
        group: "意图直达",
        title: "寻找低价未接入替补密钥",
        subtitle: "直达全网密钥池「低价未接入」视图，快速替代贵号提毛利",
        keywords: "intent 省钱 便宜 低价 替补 机会 换源 密钥池",
        icon: Sparkles,
        action: () => goTo("/channels/key-hub?filter=arbitrage"),
      },
      {
        id: "intent:invalid-keys",
        group: "意图直达",
        title: "清理上游已删与失效密钥",
        subtitle: "直达全网密钥池「已删/失效」视图，快速停用死号防报错",
        keywords: "intent 清理 失效 报错 死号 删除 停用",
        icon: Trash2,
        action: () => goTo("/channels/key-hub?filter=invalid"),
      },
      {
        id: "intent:official-status",
        group: "意图直达",
        title: "排查官方故障与线路波动",
        subtitle: "对照 OpenAI / Anthropic / Google 官方状态与分组心电图",
        keywords: "intent 排障 故障 挂了 慢 卡顿 心电图 官方状态 波动",
        icon: Globe2,
        action: () => goTo("/status"),
      },
      {
        id: "intent:profit-cashflow",
        group: "意图直达",
        title: "核对今日盈亏与净现金流",
        subtitle: "直达经营总览双轨核账，对照消耗毛利与实收现金流",
        keywords: "intent 对账 赚钱 亏钱 毛利 营收 财务 现金流",
        icon: ChartNoAxesCombined,
        action: () => goTo("/analysis"),
      },
    ]

    const instanceItems: PaletteCommand[] =
      isDual && selectInstance && workspaceInstanceOptions.length > 1
        ? workspaceInstanceOptions.map((inst) => ({
            id: `instance:${inst.id}`,
            group: "切换实例",
            title: `切换到 ${inst.label}`,
            subtitle:
              inst.id === selectedInstanceID
                ? `${inst.kind === "sub2api" ? "Sub2API" : "NewAPI"} · 当前工作区实例`
                : `将工作区上下文切换至 ${inst.label}`,
            keywords: `instance switch 切换 实例 站点 ${inst.label} ${inst.kind}`,
            icon: ArrowLeftRight,
            action: () => {
              selectInstance(inst.id)
              setOpen(false)
            },
          }))
        : []

    const routeShortcuts: Record<string, string[]> = {
      "/": ["G", "H"],
      "/autopilot": ["G", "A"],
      "/channels/key-hub": ["G", "K"],
      "/channels/models": ["G", "M"],
      "/channels": ["G", "C"],
      "/scheduler?tab=rates": ["G", "P"],
      "/scheduler": ["G", "D"],
      "/analysis": ["G", "B"],
      "/ledger": ["G", "L"],
      "/security": ["G", "X"],
      "/runtime": ["G", "R"],
      "/status": ["G", "S"],
      "/settings": ["G", ","],
    }

    const routes: PaletteCommand[] = workspaceRouteCommands.filter(route => workspaceRouteAvailable(route.path, main, showOverview)).map((route) => ({
      id: `route:${route.path}`,
      group: "页面导航",
      title: route.title,
      subtitle: route.path === location.pathname ? `${route.subtitle}（当前所在）` : route.subtitle,
      keywords: route.keywords,
      icon: route.icon,
      shortcut: routeShortcuts[route.path],
      action: () => goTo(route.path),
    }))

    const quickActions: PaletteCommand[] = [
      {
        id: "action:theme",
        group: "快捷操作",
        title: resolvedTheme === "dark" ? "切换到浅色外观" : "切换到深色外观",
        subtitle: "零闪屏切换工作台明暗对比主题",
        keywords: "theme light dark 浅色 深色 主题 明暗",
        icon: resolvedTheme === "dark" ? Sun : Moon,
        action: () => {
          withThemeTransition(() => setTheme(resolvedTheme === "dark" ? "light" : "dark"))
          setOpen(false)
        },
      },
      {
        id: "action:density",
        group: "快捷操作",
        title: density === "compact" ? "切换到舒适界面密度" : "切换到紧凑界面密度",
        subtitle: "调整表格行距与面板留白间距",
        keywords: "density compact comfortable 密度 紧凑 舒适",
        icon: LayoutGrid,
        action: () => {
          setDensity(density === "compact" ? "comfortable" : "compact")
          setOpen(false)
        },
      },
      {
        id: "action:refresh",
        group: "快捷操作",
        title: "刷新当前视图数据",
        subtitle: "触发当前激活页面的最新数据重拉",
        keywords: "refresh reload 刷新 数据 重载",
        icon: RefreshCw,
        shortcut: ["R"],
        action: () => {
          triggerRefresh()
          setOpen(false)
        },
      },
      {
        id: "action:shortcuts",
        group: "快捷操作",
        title: "查看键盘快捷键速查",
        subtitle: "展示全局导航、弦键跳转、搜索聚焦与列表快捷键",
        keywords: "shortcut keyboard help 快捷键 帮助 ?",
        icon: Keyboard,
        shortcut: ["?"],
        action: () => {
          setOpen(false)
          openShortcutHelp()
        },
      },
    ]

    const channelItems: PaletteCommand[] = (channels.data ?? []).map((ch) => {
      const supportsKeys = channelSupportsKeyManagement(ch.type)
      return {
        id: `channel:${ch.id}`,
        group: "上游渠道",
        title: ch.name,
        subtitle: `${channelTypeLabel(ch.type)} · 折扣系数 ${ch.discount_rate ?? 1} · ${supportsKeys ? "打开单渠道密钥" : "定位渠道卡片"}`,
        keywords: `channel 渠道 ${supportsKeys ? "密钥 " : ""}${ch.name} ${ch.site_url} ${ch.type}`,
        icon: Server,
        action: () =>
          goTo(
            supportsKeys
              ? `/channels/keys?channel_id=${ch.id}`
              : `/channels?q=${encodeURIComponent(ch.name)}`,
          ),
      }
    })

    const sub2OnlyIntents = new Set([
      "intent:p0-stop-loss",
      "intent:single-provider",
      "intent:arbitrage-keys",
      "intent:official-status",
      "intent:profit-cashflow",
    ])
    const availableIntents = intentItems.filter((item) => sub2Enabled || !sub2OnlyIntents.has(item.id))

    return [...contextItems, ...instanceItems, ...availableIntents, ...routes, ...quickActions, ...channelItems]
  }, [
    main,
    sub2Enabled,
    showOverview,
    isDual,
    selectedInstanceID,
    workspaceInstanceOptions,
    selectInstance,
    channels.data,
    density,
    goTo,
    location.pathname,
    pageCommands,
    resolvedTheme,
    setDensity,
    setTheme,
    triggerRefresh,
  ])

  const allCommands = useMemo<PaletteCommand[]>(() => {
    if (query.trim().length > 0 || recentIDs.length === 0) return baseCommands
    const map = new Map(baseCommands.map((cmd) => [cmd.id, cmd]))
    const recents: PaletteCommand[] = []
    for (const id of recentIDs) {
      const found = map.get(id)
      if (!found || found.group === "当前页面") continue
      recents.push({
        ...found,
        id: `recent:${found.id}`,
        group: "最近使用",
        icon: Clock,
      })
    }
    if (recents.length === 0) return baseCommands
    const firstNonContextIdx = baseCommands.findIndex((c) => c.group !== "当前页面")
    if (firstNonContextIdx < 0) return [...baseCommands, ...recents]
    return [
      ...baseCommands.slice(0, firstNonContextIdx),
      ...recents,
      ...baseCommands.slice(firstNonContextIdx),
    ]
  }, [baseCommands, query, recentIDs])

  const filtered = useMemo(() => {
    const trimmed = query.trim()
    if (!trimmed) {
      let channelCount = 0
      return allCommands.filter((item) => {
        if (item.group !== "上游渠道") return true
        channelCount += 1
        return channelCount <= 24
      })
    }
    return allCommands.filter((item) => matchesMultiTokenQuery(item, trimmed))
  }, [allCommands, query])

  const zeroResultSuggestions = useMemo(() => {
    const trimmed = query.trim()
    if (!trimmed || filtered.length > 0) return []
    return findZeroResultSuggestions(trimmed, allCommands, {
      limit: 4,
      minScore: 0.25,
      getText: (item) => [item.title, item.subtitle ?? "", item.keywords],
    })
  }, [allCommands, filtered.length, query])

  const runCommand = useCallback((cmd: PaletteCommand) => {
    const canonicalID = cmd.id.startsWith("recent:") ? cmd.id.slice(7) : cmd.id
    if (!canonicalID.startsWith("ctx:")) {
      setRecentIDs((prev) => persistRecentCommandID(canonicalID, prev))
    }
    cmd.action()
  }, [])

  useEffect(() => {
    setActiveIndex(0)
  }, [query])

  useEffect(() => {
    const el = optionRefs.current[activeIndex]
    if (el && typeof el.scrollIntoView === "function") {
      el.scrollIntoView({ block: "nearest" })
    }
  }, [activeIndex, open])

  function handleInputKeyDown(event: KeyboardEvent<HTMLInputElement>) {
    if (event.nativeEvent.isComposing || event.keyCode === 229) return
    if (event.key === "Escape" && query.trim().length > 0) {
      event.preventDefault()
      event.stopPropagation()
      setQuery("")
      return
    }
    if (filtered.length === 0) return
    if (event.key === "ArrowDown") {
      event.preventDefault()
      setActiveIndex((prev) => (prev + 1) % filtered.length)
    } else if (event.key === "ArrowUp") {
      event.preventDefault()
      setActiveIndex((prev) => (prev - 1 + filtered.length) % filtered.length)
    } else if (event.key === "Enter") {
      event.preventDefault()
      const selected = filtered[activeIndex] ?? filtered[0]
      if (selected) runCommand(selected)
    }
  }

  const grouped = useMemo(() => {
    const groups: Array<{ label: CommandGroup; items: Array<{ item: PaletteCommand; index: number }> }> = []
    const map = new Map<CommandGroup, Array<{ item: PaletteCommand; index: number }>>()
    filtered.forEach((item, index) => {
      const bucket = map.get(item.group) ?? []
      bucket.push({ item, index })
      if (!map.has(item.group)) {
        map.set(item.group, bucket)
        groups.push({ label: item.group, items: bucket })
      }
    })
    return groups
  }, [filtered])

  return (
    <Dialog open={open} onOpenChange={setOpen}>
      <DialogContent
        placement="top"
        showCloseButton={false}
        className="top-[13vh] translate-y-0 max-h-[82dvh] overflow-hidden p-0 sm:top-[13vh] sm:max-h-[82dvh] sm:max-w-xl"
        aria-label="全局命令面板"
      >
        <DialogTitle className="sr-only">全局命令面板</DialogTitle>
        <DialogDescription className="sr-only">输入运维意图、页面名、渠道名或本页操作，按回车直达执行。</DialogDescription>
        <div className="flex items-center gap-2 border-b border-border px-3.5 py-2.5">
          <Search className="size-4 shrink-0 text-muted-foreground" />
          <Input
            autoFocus
            role="combobox"
            aria-expanded={open}
            aria-controls="ops-command-palette-list"
            aria-activedescendant={filtered[activeIndex] ? `ops-cmd-opt-${activeIndex}` : undefined}
            aria-autocomplete="list"
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            onKeyDown={handleInputKeyDown}
            placeholder="输入意图（如 止损 / 低价 / 排障）、页面、渠道或本页操作…"
            aria-label="搜索工作台命令"
            className="h-8 border-0 bg-transparent px-0 text-sm shadow-none focus-visible:ring-0"
          />
          <kbd className="ops-kbd-key hidden shrink-0 rounded border border-[var(--ui-btn-border,var(--border))] bg-[var(--ops-surface-panel)] px-1.5 py-0.5 font-mono ops-text-2xs text-muted-foreground shadow-[0_1px_0_var(--ui-btn-border,var(--border))] sm:inline-block">
            ESC
          </kbd>
        </div>

        <div id="ops-command-palette-list" className="max-h-[400px] overflow-y-auto overscroll-contain p-2">
          {grouped.length === 0 ? (
            <div className="space-y-3 py-6 text-center">
              <div className="space-y-1">
                <p className="text-sm font-medium text-foreground">未找到匹配的页面、意图或渠道</p>
                <p className="text-xs text-muted-foreground">试试输入「止损」「低价」「清理」「排障」「对账」或渠道关键词</p>
              </div>
              {zeroResultSuggestions.length > 0 ? (
                <div className="mx-auto max-w-md space-y-1 px-2 text-left">
                  <p className="px-2 text-xs font-medium text-muted-foreground">你是不是想找：</p>
                  {zeroResultSuggestions.map((item) => {
                    const Icon = item.icon
                    return (
                      <button
                        key={item.id}
                        type="button"
                        onClick={() => runCommand(item)}
                        className="flex w-full cursor-pointer items-center gap-2.5 rounded-md border border-border/60 bg-background/70 px-2.5 py-1.5 text-left transition-colors hover:border-[var(--ops-state-hover-border)] hover:bg-[var(--ops-state-hover)]"
                      >
                        <Icon className="size-3.5 shrink-0 text-brand" />
                        <span className="min-w-0 flex-1 truncate text-xs font-medium text-foreground">{item.title}</span>
                        <span className="shrink-0 text-[0.7rem] text-muted-foreground">{item.group}</span>
                      </button>
                    )
                  })}
                </div>
              ) : null}
              <div className="flex flex-wrap items-center justify-center gap-2">
                {query.trim() ? (
                  <button
                    type="button"
                    onClick={() => setQuery("")}
                    className="inline-flex min-h-8 items-center rounded-md border border-brand/35 bg-brand/10 px-3 py-1 text-xs font-medium text-brand transition-colors hover:bg-brand/15"
                  >
                    清空搜索
                  </button>
                ) : null}
                <button
                  type="button"
                  onClick={() => goTo("/channels")}
                  className="inline-flex min-h-8 items-center rounded-md border border-border bg-background px-3 py-1 text-xs font-medium text-muted-foreground transition-colors hover:bg-[var(--ops-state-hover)] hover:text-foreground"
                >
                  前往渠道中心
                </button>
              </div>
            </div>
          ) : (
            <div className="space-y-3">
              {grouped.map((section) => (
                <div key={section.label} className="space-y-1">
                  <p className="flex items-center gap-1.5 px-2.5 ops-text-2xs font-semibold tracking-[0.05em] text-muted-foreground/80">
                    <span>{section.label}</span>
                    {section.label === "当前页面" ? (
                      <UiBadge variant="quiet" tone="accent">上下文</UiBadge>
                    ) : null}
                  </p>
                  <div className="space-y-0.5" role="listbox">
                    {section.items.map(({ item, index }) => {
                      const Icon = item.icon
                      const active = index === activeIndex
                      return (
                        <button
                          key={item.id}
                          id={`ops-cmd-opt-${index}`}
                          ref={(node) => {
                            optionRefs.current[index] = node
                          }}
                          type="button"
                          role="option"
                          aria-selected={active}
                          onMouseEnter={() => setActiveIndex(index)}
                          onClick={() => runCommand(item)}
                          className={cn(
                            "flex w-full cursor-pointer items-center gap-3 ops-radius px-2.5 py-2 text-left transition-colors",
                            active
                              ? "bg-muted/85 text-foreground shadow-[inset_0_0_0_1px_var(--ops-surface-border)]"
                              : "hover:bg-[var(--ops-state-hover)]",
                          )}
                        >
                          <Icon className={cn("size-4 shrink-0", active || section.label === "当前页面" || section.label === "意图直达" ? "text-brand" : "text-muted-foreground")} />
                          <span className="min-w-0 flex-1">
                            <span className="block truncate text-[0.8125rem] font-medium text-foreground">
                              <HighlightText text={item.title} query={query} />
                            </span>
                            {item.subtitle ? (
                              <span className="block truncate text-xs text-muted-foreground">
                                <HighlightText text={item.subtitle} query={query} />
                              </span>
                            ) : null}
                          </span>
                          {item.shortcut?.length ? (
                            <span className="hidden shrink-0 items-center gap-0.5 sm:inline-flex">
                              {item.shortcut.map((keyLabel) => (
                                <kbd
                                  key={keyLabel}
                                  className="ops-kbd-key inline-flex h-5 min-w-5 items-center justify-center rounded border border-border/80 bg-card px-1 font-mono ops-text-2xs text-muted-foreground"
                                >
                                  {keyLabel}
                                </kbd>
                              ))}
                            </span>
                          ) : null}
                          {active ? <CornerDownLeft className="size-3.5 shrink-0 text-muted-foreground" /> : null}
                        </button>
                      )
                    })}
                  </div>
                </div>
              ))}
            </div>
          )}
        </div>

        <div className="flex items-center justify-between border-t border-border/75 bg-muted/25 px-3.5 py-2 text-xs text-muted-foreground">
          <div className="flex items-center gap-3">
            <span className="inline-flex items-center gap-1">
              <kbd className="ops-kbd-key rounded border border-border/80 bg-card px-1 font-mono ops-text-2xs">↑↓</kbd>
              <span>选择</span>
            </span>
            <span className="inline-flex items-center gap-1">
              <kbd className="ops-kbd-key rounded border border-border/80 bg-card px-1 font-mono ops-text-2xs">↵</kbd>
              <span>执行</span>
            </span>
            <span className="inline-flex items-center gap-1">
              <kbd className="ops-kbd-key rounded border border-border/80 bg-card px-1 font-mono ops-text-2xs">ESC</kbd>
              <span>关闭</span>
            </span>
          </div>
          <span className="tabular-nums">{filtered.length} 项匹配</span>
        </div>
      </DialogContent>
    </Dialog>
  )
}
