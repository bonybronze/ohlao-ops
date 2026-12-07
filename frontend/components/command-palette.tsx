import { useEffect, useMemo, useRef, useState, type KeyboardEvent } from "react"
import { useNavigate } from "react-router-dom"
import { useTheme } from "next-themes"
import {
  CornerDownLeft,
  Gauge,
  Keyboard,
  LayoutGrid,
  Moon,
  RefreshCw,
  Search,
  Server,
  Sun,
} from "lucide-react"
import { openShortcutHelp } from "@/components/shortcut-help-dialog"
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogTitle,
} from "@/components/ui/dialog"
import { Input } from "@/components/ui/input"
import { useDesignPreferences } from "@/components/theme-provider"
import { workspaceRouteCommands } from "@/lib/ops-navigation"
import { useChannels } from "@/lib/queries"
import { useTriggerRefresh } from "@/lib/refresh-context"
import { channelTypeLabel } from "@/lib/format"
import { cn } from "@/lib/utils"

export const OPEN_COMMAND_PALETTE_EVENT = "ohlao-ops:open-command-palette"

export function openCommandPalette() {
  if (typeof window !== "undefined") {
    window.dispatchEvent(new CustomEvent(OPEN_COMMAND_PALETTE_EVENT))
  }
}

interface PaletteCommand {
  id: string
  group: "页面导航" | "快捷操作" | "上游渠道"
  title: string
  subtitle?: string
  keywords: string
  icon: typeof Gauge
  action: () => void
}

function HighlightText({ text, query }: { text: string; query: string }) {
  const q = query.trim()
  if (!q) return <>{text}</>
  const idx = text.toLowerCase().indexOf(q.toLowerCase())
  if (idx < 0) return <>{text}</>
  const before = text.slice(0, idx)
  const match = text.slice(idx, idx + q.length)
  const after = text.slice(idx + q.length)
  return (
    <>
      {before}
      <mark className="rounded-[2px] bg-brand/15 px-0.5 font-semibold text-brand">{match}</mark>
      {after}
    </>
  )
}

export function CommandPalette() {
  const navigate = useNavigate()
  const { resolvedTheme, setTheme } = useTheme()
  const { density, setDensity } = useDesignPreferences()
  const triggerRefresh = useTriggerRefresh()
  const channels = useChannels()
  const [open, setOpen] = useState(false)
  const [query, setQuery] = useState("")
  const [activeIndex, setActiveIndex] = useState(0)
  const optionRefs = useRef<Array<HTMLButtonElement | null>>([])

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

  const allCommands = useMemo<PaletteCommand[]>(() => {
    const routes: PaletteCommand[] = workspaceRouteCommands.map((route) => ({
      id: `route:${route.path}`,
      group: "页面导航",
      title: route.title,
      subtitle: route.subtitle,
      keywords: route.keywords,
      icon: route.icon,
      action: () => {
        navigate(route.path)
        setOpen(false)
      },
    }))

    const quickActions: PaletteCommand[] = [
      {
        id: "action:theme",
        group: "快捷操作",
        title: resolvedTheme === "dark" ? "切换到浅色外观" : "切换到深色外观",
        subtitle: "切换工作台明暗对比主题",
        keywords: "theme light dark 浅色 深色 主题",
        icon: resolvedTheme === "dark" ? Sun : Moon,
        action: () => {
          setTheme(resolvedTheme === "dark" ? "light" : "dark")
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
        keywords: "refresh reload 刷新 数据",
        icon: RefreshCw,
        action: () => {
          triggerRefresh()
          setOpen(false)
        },
      },
      {
        id: "action:shortcuts",
        group: "快捷操作",
        title: "查看键盘快捷键速查",
        subtitle: "展示全局导航、列表与弹窗快捷键 (?)",
        keywords: "shortcut keyboard help 快捷键 帮助 ?",
        icon: Keyboard,
        action: () => {
          setOpen(false)
          openShortcutHelp()
        },
      },
    ]

    const channelItems: PaletteCommand[] = (channels.data ?? []).slice(0, 24).map((ch) => ({
      id: `channel:${ch.id}`,
      group: "上游渠道",
      title: ch.name,
      subtitle: `${channelTypeLabel(ch.type)} · 折扣系数 ${ch.discount_rate ?? 1} · 打开密钥管理`,
      keywords: `channel 渠道 密钥 ${ch.name} ${ch.site_url} ${ch.type}`,
      icon: Server,
      action: () => {
        navigate(`/channels/keys?channel_id=${ch.id}`)
        setOpen(false)
      },
    }))

    return [...routes, ...quickActions, ...channelItems]
  }, [channels.data, density, navigate, resolvedTheme, setDensity, setTheme, triggerRefresh])

  const filtered = useMemo(() => {
    const q = query.trim().toLowerCase()
    if (!q) return allCommands
    return allCommands.filter((item) => item.keywords.toLowerCase().includes(q))
  }, [allCommands, query])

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
      selected?.action()
    }
  }

  const grouped = useMemo(() => {
    const groups: Array<{ label: PaletteCommand["group"]; items: Array<{ item: PaletteCommand; index: number }> }> = []
    const map = new Map<PaletteCommand["group"], Array<{ item: PaletteCommand; index: number }>>()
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
      <DialogContent className="overflow-hidden p-0 sm:max-w-xl" aria-label="全局命令面板">
        <DialogTitle className="sr-only">全局命令面板</DialogTitle>
        <DialogDescription className="sr-only">快速搜索导航页面、上游渠道与全局工作台控制命令。</DialogDescription>
        <div className="flex items-center gap-2 border-b border-border px-3.5 py-2.5">
          <Search className="size-4 shrink-0 text-muted-foreground" />
          <Input
            autoFocus
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            onKeyDown={handleInputKeyDown}
            placeholder="搜索页面、渠道名或快捷操作…"
            aria-label="搜索工作台命令"
            className="h-8 border-0 bg-transparent px-0 text-sm shadow-none focus-visible:ring-0"
          />
          <kbd className="hidden shrink-0 rounded border border-border bg-muted px-1.5 py-0.5 font-mono text-[0.6875rem] text-muted-foreground sm:inline-block">
            ESC
          </kbd>
        </div>

        <div className="max-h-[360px] overflow-y-auto p-2">
          {grouped.length === 0 ? (
            <p className="py-8 text-center text-xs text-muted-foreground">未找到匹配的页面、渠道或命令</p>
          ) : (
            <div className="space-y-3">
              {grouped.map((section) => (
                <div key={section.label} className="space-y-1">
                  <p className="px-2.5 text-[0.75rem] font-medium text-muted-foreground">{section.label}</p>
                  <div className="space-y-0.5" role="listbox">
                    {section.items.map(({ item, index }) => {
                      const Icon = item.icon
                      const active = index === activeIndex
                      return (
                        <button
                          key={item.id}
                          ref={(node) => {
                            optionRefs.current[index] = node
                          }}
                          type="button"
                          role="option"
                          aria-selected={active}
                          onMouseEnter={() => setActiveIndex(index)}
                          onClick={item.action}
                          className={cn(
                            "flex w-full cursor-pointer items-center gap-3 rounded-md px-2.5 py-2 text-left text-xs transition-colors",
                            active ? "bg-accent text-accent-foreground" : "hover:bg-accent/60",
                          )}
                        >
                          <Icon className="size-4 shrink-0 text-muted-foreground" />
                          <span className="min-w-0 flex-1">
                            <span className="block truncate font-medium text-foreground">
                              <HighlightText text={item.title} query={query} />
                            </span>
                            {item.subtitle ? (
                              <span className="block truncate text-[0.75rem] text-muted-foreground">
                                <HighlightText text={item.subtitle} query={query} />
                              </span>
                            ) : null}
                          </span>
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

        <div className="flex items-center justify-between border-t border-border/70 bg-muted/20 px-3.5 py-2 text-[0.75rem] text-muted-foreground">
          <div className="flex items-center gap-3">
            <span className="inline-flex items-center gap-1">
              <kbd className="rounded border border-border bg-background px-1 font-mono text-[0.6875rem]">↑↓</kbd>
              <span>选择</span>
            </span>
            <span className="inline-flex items-center gap-1">
              <kbd className="rounded border border-border bg-background px-1 font-mono text-[0.6875rem]">↵</kbd>
              <span>执行</span>
            </span>
            <span className="inline-flex items-center gap-1">
              <kbd className="rounded border border-border bg-background px-1 font-mono text-[0.6875rem]">ESC</kbd>
              <span>关闭</span>
            </span>
          </div>
          <span className="tabular-nums">{filtered.length} 项匹配</span>
        </div>
      </DialogContent>
    </Dialog>
  )
}
