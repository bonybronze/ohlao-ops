import { useEffect, useMemo, useState } from "react"
import { Link, useLocation } from "react-router-dom"
import { useTheme } from "next-themes"
import { ALargeSmall, Check, ChevronDown, Copy, Layers, LogOut, Minus, Moon, Palette, Pencil, Plus, Power, RefreshCw, Search, Settings, SlidersHorizontal, Sparkles, Square, Sun, Type, X } from "lucide-react"
import { openCommandPalette } from "@/components/command-palette"
import {
  closeDesktopWindow,
  isDesktopWindowMaximized,
  isFramelessDesktopWindow,
  isWindowDragInteractiveTarget,
  minimizeDesktopWindow,
  normalizeBrandTitle,
  startDesktopWindowDrag,
  toggleMaximizeDesktopWindow,
} from "@/lib/desktop-window"
import { SidebarTrigger } from "@/components/ui/sidebar"
import { workspaceBreadcrumb, workspaceSection } from "@/lib/ops-navigation"
import { Button } from "@/components/ui/button"
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuSeparator,
  DropdownMenuSub,
  DropdownMenuSubContent,
  DropdownMenuSubTrigger,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu"
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog"
import { Badge } from "@/components/ui/badge"
import { Input } from "@/components/ui/input"
import { Label } from "@/components/ui/label"
import {
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from "@/components/ui/tooltip"
import { cn } from "@/lib/utils"
import { useAuth } from "@/lib/auth-context"
import { apiFetch } from "@/lib/api"
import { useAddOwnedSite } from "@/lib/add-owned-site-context"
import { useOpsWorkspace } from "@/lib/ops-workspace-context"
import { useTriggerRefresh } from "@/lib/refresh-context"
import { useAppVersion, useChannels, useMainInstanceConfig, useOwnedSites, useSystemCapabilities, useSystemConfig } from "@/lib/queries"
import type { AppVersion, Channel, ChannelType, OwnedSite } from "@/lib/api-types"
import { channelTypeLabel, relativeTime } from "@/lib/format"
import { DENSITY_PRESETS, DESIGN_PRESETS, FONT_PRESETS, FONT_SIZE_PRESETS, PALETTE_PRESETS, THEME_BUNDLES, useDesignPreferences } from "@/components/theme-provider"
import { withThemeTransition } from "@ai-design-system/effects"
import { channelBelongsToSite, isPlatformSite } from "@/features/operations/shared"
import { toast } from "sonner"

const MAIN_INSTANCE_NAME_KEY = "ohlao_ops_main_instance_name_v1"
const DEFAULT_MAIN_INSTANCE_NAME = "Sub2API 主站"

type HeaderInstanceType = ChannelType | "mixed"

interface HeaderInstance {
  id: string
  name: string
  type: HeaderInstanceType
  channelCount: number
  enabled?: boolean
  lastError?: string
  site?: OwnedSite
}

function GitHubMark() {
  return (
    <svg viewBox="0 0 24 24" fill="currentColor" className="size-3.5 shrink-0" aria-hidden="true">
      <path d="M12 2C6.477 2 2 6.484 2 12.017c0 4.425 2.865 8.18 6.839 9.504.5.092.682-.217.682-.483 0-.237-.008-.868-.013-1.703-2.782.605-3.369-1.343-3.369-1.343-.454-1.158-1.11-1.466-1.11-1.466-.908-.62.069-.608.069-.608 1.003.07 1.53 1.032 1.53 1.032.892 1.53 2.341 1.088 2.91.832.092-.647.35-1.088.636-1.338-2.22-.253-4.555-1.113-4.555-4.951 0-1.093.39-1.988 1.029-2.688-.103-.253-.446-1.272.098-2.65 0 0 .84-.27 2.75 1.026A9.564 9.564 0 0 1 12 6.844a9.59 9.59 0 0 1 2.504.337c1.909-1.296 2.747-1.027 2.747-1.027.546 1.379.202 2.398.1 2.651.64.7 1.028 1.595 1.028 2.688 0 3.848-2.339 4.695-4.566 4.943.359.309.678.92.678 1.855 0 1.338-.012 2.419-.012 2.747 0 .268.18.58.688.482A10.02 10.02 0 0 0 22 12.017C22 6.484 17.522 2 12 2Z" />
    </svg>
  )
}

export function MonitorHeader() {
  const location = useLocation()
  const { resolvedTheme, setTheme } = useTheme()
  const { design, palette, density, font, fontSize, setDesign, setPalette, setDensity, setFont, setFontSize } = useDesignPreferences()
  const { username, authDisabled, logout } = useAuth()
  const { openAddSite, openAddPool, openEditSite } = useAddOwnedSite()
  const { selectedInstanceID, selectInstance: setSelectedInstanceID } = useOpsWorkspace()
  const refresh = useTriggerRefresh()
  const channels = useChannels()
  const ownedSites = useOwnedSites()
  const systemConfig = useSystemConfig()
  const mainInstanceConfig = useMainInstanceConfig()
  const appVersion = useAppVersion()
  const capabilities = useSystemCapabilities()
  const [mounted, setMounted] = useState(false)
  const [syncing, setSyncing] = useState(false)
  const [checkingVersion, setCheckingVersion] = useState(false)
  const [mainInstanceName, setMainInstanceName] = useState(() => readMainInstanceName())
  const [mainInstanceNameDraft, setMainInstanceNameDraft] = useState("")
  const [mainInstanceURLDraft, setMainInstanceURLDraft] = useState("")
  const [mainInstanceAdminKeyDraft, setMainInstanceAdminKeyDraft] = useState("")
  const [mainInstanceDatabaseHostDraft, setMainInstanceDatabaseHostDraft] = useState("")
  const [mainInstanceDatabasePortDraft, setMainInstanceDatabasePortDraft] = useState("")
  const [savingMainInstance, setSavingMainInstance] = useState(false)
  const [mainInstanceDialogOpen, setMainInstanceDialogOpen] = useState(false)
  const [windowMaximized, setWindowMaximized] = useState(false)

  const appTitle = normalizeBrandTitle(appVersion.data?.title)
  const version = appVersion.data?.version?.trim()
  const latestVersion = appVersion.data?.latest_version?.trim()
  const updateAvailable = Boolean(appVersion.data?.update_available && latestVersion)
  const updateURL = appVersion.data?.release_url?.trim() || appVersion.data?.repo_url?.trim()
  const repoURL = appVersion.data?.repo_url?.trim() || "https://github.com/margetrp-hub/ohlao-ops"
  const sub2apiConnected = capabilities.data?.sub2api_connected ?? false
  const desktopMode = capabilities.data?.desktop_mode ?? false
  const frameless = isFramelessDesktopWindow()
  const multiInstanceEnabled = Boolean(systemConfig.data?.config?.upstream?.multiInstanceMonitoringEnabled)

  useEffect(() => setMounted(true), [])

  useEffect(() => {
    if (!frameless) return
    let active = true
    const syncMaximized = () => {
      void isDesktopWindowMaximized().then((next) => {
        if (active) setWindowMaximized(next)
      })
    }
    syncMaximized()
    window.addEventListener("resize", syncMaximized)
    return () => {
      active = false
      window.removeEventListener("resize", syncMaximized)
    }
  }, [frameless])

  useEffect(() => {
    document.title = appTitle
  }, [appTitle])

  /**
   * 找出所有渠道中最近一次采集时间——这是"上次采集"展示的依据，
   * 让用户知道页面上的余额到底是多新的快照（区别于"我刚点了刷新"）。
   */
  const lastCollectedAt = useMemo(() => {
    const list = channels.data ?? []
    let best: string | null = null
    let bestT = -Infinity
    for (const c of list) {
      if (!c.last_balance_at) continue
      const t = new Date(c.last_balance_at).getTime()
      if (Number.isFinite(t) && t > bestT) {
        bestT = t
        best = c.last_balance_at
      }
    }
    return best
  }, [channels.data])

  const instances = useMemo(
    () => buildHeaderInstances(ownedSites.data ?? [], channels.data ?? [], multiInstanceEnabled, mainInstanceName),
    [ownedSites.data, channels.data, multiInstanceEnabled, mainInstanceName],
  )
  const selectedInstance = useMemo(
    () => instances.find((item) => item.id === selectedInstanceID) ?? instances[0],
    [instances, selectedInstanceID],
  )

  useEffect(() => {
    if (ownedSites.loading || channels.loading || systemConfig.loading) return
    if (instances.length === 0) return
    if (instances.some((item) => item.id === selectedInstanceID)) return
    selectInstance(instances[0].id)
  // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [channels.loading, instances, ownedSites.loading, selectedInstanceID, systemConfig.loading])

  function handleRefresh() {
    setSyncing(true)
    refresh()
    setTimeout(() => setSyncing(false), 800)
  }

  async function handleDesktopQuit() {
    try {
      await closeDesktopWindow()
      toast.info("桌面端正在安全退出…")
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "退出失败")
    }
  }

  async function handleToggleWindowMaximize() {
    const next = await toggleMaximizeDesktopWindow()
    if (typeof next === "boolean") {
      setWindowMaximized(next)
    }
  }

  async function handleCheckVersion() {
    setCheckingVersion(true)
    try {
      const result = await apiFetch<AppVersion>("/version?force=1")
      appVersion.setData(result)
      if (result.update_error) {
        toast.error(result.update_error)
      } else if (result.update_available && result.latest_version) {
        toast.warning(`发现新版本 ${result.latest_version}`)
      } else {
        toast.success("当前已是最新版本")
      }
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "检测更新失败")
    } finally {
      setCheckingVersion(false)
    }
  }

  function selectInstance(id: string) {
    setSelectedInstanceID(id)
  }

  function editCurrentInstance() {
    if (!selectedInstance) return
    if (selectedInstance.site) {
      openEditSite(selectedInstance.site)
      return
    }
    setMainInstanceNameDraft(selectedInstance.name)
    setMainInstanceURLDraft(mainInstanceConfig.data?.api_base_url ?? "")
    setMainInstanceAdminKeyDraft("")
    setMainInstanceDatabaseHostDraft(mainInstanceConfig.data?.database_host ?? "")
    setMainInstanceDatabasePortDraft(mainInstanceConfig.data?.database_port ? String(mainInstanceConfig.data.database_port) : "")
    setMainInstanceDialogOpen(true)
  }

  async function saveMainInstance() {
    const nextName = mainInstanceNameDraft.trim() || DEFAULT_MAIN_INSTANCE_NAME
    setSavingMainInstance(true)
    try {
      await apiFetch("/instances/main/config", {
        method: "PUT",
        body: JSON.stringify({
          api_base_url: mainInstanceURLDraft.trim(),
          admin_api_key: mainInstanceAdminKeyDraft,
          database_host: mainInstanceDatabaseHostDraft.trim(),
          database_port: Number(mainInstanceDatabasePortDraft || 0),
        }),
      })
      setMainInstanceName(nextName)
      window.localStorage.setItem(MAIN_INSTANCE_NAME_KEY, nextName)
      mainInstanceConfig.refetch()
      setMainInstanceDialogOpen(false)
      toast.success("主实例配置已保存")
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "保存主实例配置失败")
    } finally {
      setSavingMainInstance(false)
    }
  }

  const poolPage = location.pathname === "/pools" || location.pathname === "/status"
  const ledgerPage = location.pathname.startsWith("/ledger") || location.pathname.startsWith("/analysis")
  const globalPage = workspaceSection(location.pathname) === "/settings"
  const crumb = workspaceBreadcrumb(location.pathname, location.search)

  return (
    <header
      className={cn(
        "ops-workspace-header z-20 mx-2.5 mt-2 flex h-13 shrink-0 items-center gap-2 rounded-2xl border px-3 sm:mx-3.5 sm:gap-2.5 sm:px-3.5",
        frameless && "select-none",
      )}
      onMouseDown={(event) => {
        if (!frameless || event.button !== 0 || event.detail > 1) return
        if (isWindowDragInteractiveTarget(event.target)) return
        startDesktopWindowDrag()
      }}
      onDoubleClick={(event) => {
        if (!frameless) return
        if (isWindowDragInteractiveTarget(event.target)) return
        void handleToggleWindowMaximize()
      }}
    >
      <SidebarTrigger className="size-8 shrink-0 rounded-xl border border-border/60 bg-background/55 hover:bg-muted/70" />
      <div className="flex min-w-0 shrink items-center gap-2">
        <nav aria-label="当前位置" className="flex min-w-0 items-center gap-1.5 text-xs sm:text-[13px]">
          <span className="hidden shrink-0 text-muted-foreground sm:inline">{crumb.group}</span>
          <span className="hidden shrink-0 text-muted-foreground/60 sm:inline">›</span>
          <h1 className="truncate font-semibold text-foreground">{crumb.page}</h1>
          {crumb.sub ? (
            <>
              <span className="shrink-0 text-muted-foreground/60">›</span>
              <span className="truncate font-medium text-brand">{crumb.sub}</span>
            </>
          ) : null}
        </nav>
        {version ? (
          <div className="hidden shrink-0 items-center gap-1.5 rounded-full border border-border/60 bg-background/50 px-2 py-0.5 text-[10px] leading-4 text-muted-foreground sm:flex">
            <button
              type="button"
              className="font-mono underline-offset-2 hover:text-foreground hover:underline"
              onClick={handleCheckVersion}
              disabled={checkingVersion}
              title="点击检测更新"
            >
              {checkingVersion ? "检测中…" : `v${version}`}
            </button>
            {updateAvailable && updateURL ? (
              <a href={updateURL} target="_blank" rel="noopener noreferrer" className="text-success hover:underline">
                新版本 {latestVersion}
              </a>
            ) : updateAvailable ? <span className="text-success">新版本 {latestVersion}</span> : null}
          </div>
        ) : null}
      </div>

      <div className="flex min-w-0 flex-1 items-center overflow-hidden sm:pl-1">
        {globalPage ? null : <DropdownMenu>
          <DropdownMenuTrigger asChild>
            <Button
              variant="outline"
              size="sm"
              className="h-8 min-w-0 max-w-full shrink overflow-hidden gap-1.5 rounded-xl border-border/60 bg-background/55 px-2 text-left shadow-none hover:bg-background/85 sm:max-w-[230px] sm:gap-2 sm:px-2.5"
              disabled={!selectedInstance}
              aria-label={`选择平台实例：${selectedInstance?.name ?? "读取中"}`}
            >
              <span className="hidden shrink-0 text-[11px] font-normal text-muted-foreground lg:inline">实例</span>
              {selectedInstance ? (
                <>
                  <span className={cn("hidden size-1.5 shrink-0 rounded-full sm:block", instanceDotClass(selectedInstance))} />
                  <span className="min-w-0 truncate text-xs font-medium">{selectedInstance.name}</span>
                  <span className="hidden text-[10px] text-muted-foreground lg:inline">{instanceTypeLabel(selectedInstance.type)}</span>
                  <span className="hidden font-mono text-[10px] text-muted-foreground md:inline">{channels.data ? selectedInstance.channelCount : "—"}</span>
                </>
              ) : <span className="text-xs text-muted-foreground">实例</span>}
              <ChevronDown className="size-3 shrink-0 text-muted-foreground" />
            </Button>
          </DropdownMenuTrigger>
          <DropdownMenuContent align="start" className="w-80">
            <DropdownMenuLabel className="text-xs text-muted-foreground">选择平台实例</DropdownMenuLabel>
            <DropdownMenuItem className="cursor-pointer gap-2 text-xs" disabled={!selectedInstance} onSelect={editCurrentInstance}>
              <Pencil className="size-3.5" />编辑当前实例
            </DropdownMenuItem>
            <DropdownMenuSeparator />
            {instances.map((item) => (
              <DropdownMenuItem key={item.id} className="cursor-pointer items-start gap-3 py-2" onSelect={() => selectInstance(item.id)}>
                <span className={cn("mt-1.5 size-1.5 shrink-0 rounded-full", instanceDotClass(item))} />
                <span className="min-w-0 flex-1">
                  <span className="block truncate text-sm font-medium">{item.name}</span>
                  <span className="mt-0.5 flex items-center gap-2 text-xs text-muted-foreground">
                    <span>{instanceTypeLabel(item.type)}</span>
                    <span>{item.channelCount} 个连接器</span>
                    <span>{instanceStatusText(item)}</span>
                  </span>
                </span>
                {item.id === selectedInstanceID ? <Check className="mt-0.5 size-4 shrink-0" /> : null}
              </DropdownMenuItem>
            ))}
          </DropdownMenuContent>
        </DropdownMenu>}
      </div>

      <div className="flex shrink-0 items-center gap-1 sm:gap-2">
        <Button
          variant="outline"
          size="sm"
          className="h-8 gap-2 rounded-xl border-border/60 bg-background/55 px-2 text-xs text-muted-foreground shadow-none hover:bg-background/85 hover:text-foreground sm:px-2.5"
          onClick={openCommandPalette}
          aria-label="打开命令面板"
        >
          <Search className="size-3.5" />
          <span className="hidden md:inline">快速跳转</span>
          <kbd className="hidden rounded border border-border bg-muted px-1 py-0.2 font-mono text-[10px] md:inline-block">⌘K</kbd>
        </Button>
        {!globalPage ? <span className="hidden shrink-0 text-[11px] text-muted-foreground 2xl:inline">
          上次采集 <span className="ml-1 text-foreground">{relativeTime(lastCollectedAt)}</span>
        </span> : null}
        {!ledgerPage ? (
          <Tooltip delayDuration={200}>
            <TooltipTrigger asChild>
              <Button variant="ghost" size="icon" className="size-8" onClick={handleRefresh} disabled={syncing} aria-label="刷新视图">
                <RefreshCw className={cn("size-3.5", syncing && "animate-spin")} />
              </Button>
            </TooltipTrigger>
            <TooltipContent side="bottom" className="max-w-xs text-xs">
              读取最新快照；立即采集请在对应渠道点击“同步”。
            </TooltipContent>
          </Tooltip>
        ) : null}
        <Button
          variant="outline"
          size="sm"
          className="h-8 gap-1.5 rounded-xl border-border/60 bg-background/55 px-2 text-xs shadow-none hover:bg-background/85 sm:px-2.5"
          onClick={poolPage ? openAddPool : openAddSite}
          aria-label={poolPage ? "新增监控项" : "添加实例"}
        >
          <Plus className="size-3.5" />
          <span className="hidden sm:inline">{poolPage ? "新增监控项" : "添加实例"}</span>
        </Button>
        <Tooltip delayDuration={200}>
          <TooltipTrigger asChild>
            <div
              className="hidden h-8 items-center gap-1.5 rounded-xl border border-border/60 bg-background/55 px-2.5 text-[11px] text-muted-foreground lg:inline-flex"
              aria-label={desktopMode ? (sub2apiConnected ? "桌面版 · Sub2API 已连接" : "桌面版 · 本地 SQLite") : (sub2apiConnected ? "Sub2API 已连接" : "Sub2API 未连接")}
            >
              <span
                className={cn(
                  "size-2 shrink-0 rounded-full",
                  sub2apiConnected ? "bg-success ops-status-live" : "bg-muted-foreground/50",
                )}
                aria-hidden="true"
              />
              <span className="whitespace-nowrap">
                {desktopMode ? (sub2apiConnected ? "桌面版 · Sub2API 已连接" : "桌面版 · 本地 SQLite") : (sub2apiConnected ? "Sub2API 已连接" : "Sub2API 未连接")}
              </span>
            </div>
          </TooltipTrigger>
          <TooltipContent side="bottom" className="text-xs">
            {sub2apiConnected ? "Sub2API 数据库已连接" : "Sub2API 数据库未连接（仅本地运行态）"}
          </TooltipContent>
        </Tooltip>
        <Tooltip delayDuration={200}>
          <TooltipTrigger asChild>
            <Button
              asChild
              variant="ghost"
              size="icon"
              className={cn("size-8", globalPage && "bg-primary/15 text-foreground")}
            >
              <Link to="/settings" aria-label="系统设置">
                <Settings className="size-3.5" />
              </Link>
            </Button>
          </TooltipTrigger>
          <TooltipContent side="bottom" className="text-xs">系统设置</TooltipContent>
        </Tooltip>
        <Tooltip delayDuration={200}>
          <TooltipTrigger asChild>
            <Button asChild variant="ghost" size="icon" className="size-8">
              <a
                href={repoURL}
                target="_blank"
                rel="noopener noreferrer"
                aria-label="打开 GitHub 项目仓库"
              >
                <GitHubMark />
              </a>
            </Button>
          </TooltipTrigger>
          <TooltipContent side="bottom" className="text-xs">GitHub 项目仓库</TooltipContent>
        </Tooltip>
        <DropdownMenu>
          <DropdownMenuTrigger asChild>
            <Button variant="ghost" size="icon" className="size-8" aria-label="外观与主题">
              <Palette className="size-3.5" />
            </Button>
          </DropdownMenuTrigger>
          <DropdownMenuContent align="end" className="w-60 p-1.5">
            <DropdownMenuLabel className="px-2 py-1 text-[11px] font-medium text-muted-foreground">
              外观设置
            </DropdownMenuLabel>

            {/* 1. 精选主题组合 */}
            <DropdownMenuSub>
              <DropdownMenuSubTrigger className="gap-2 rounded-lg px-2 py-1.5 text-xs">
                <Sparkles className="size-3.5 text-muted-foreground" />
                <span>主题组合</span>
                <span className="ml-auto max-w-[84px] truncate text-[11px] text-muted-foreground">
                  {THEME_BUNDLES.find(
                    (bundle) =>
                      design === bundle.design &&
                      palette === bundle.palette &&
                      (!mounted || (resolvedTheme === "dark" ? "dark" : "light") === bundle.mode),
                  )
                    ?.label.split("·")[0]
                    .trim() || "自定义"}
                </span>
              </DropdownMenuSubTrigger>
              <DropdownMenuSubContent sideOffset={6} alignOffset={-4} className="w-56 p-1.5">
                {THEME_BUNDLES.map((bundle) => {
                  const active =
                    design === bundle.design &&
                    palette === bundle.palette &&
                    (!mounted || (resolvedTheme === "dark" ? "dark" : "light") === bundle.mode)
                  return (
                    <DropdownMenuItem
                      key={bundle.id}
                      onSelect={(e) => {
                        e.preventDefault()
                        withThemeTransition(() => {
                          setDesign(bundle.design)
                          setPalette(bundle.palette)
                          setTheme(bundle.mode)
                        })
                      }}
                      className={cn(
                        "flex items-center gap-2 rounded-lg px-2 py-1.5 text-xs",
                        active && "bg-primary/10 font-medium text-foreground",
                      )}
                    >
                      <span className="flex shrink-0 overflow-hidden rounded-full border border-border/80">
                        <span className="h-3.5 w-1.5" style={{ backgroundColor: bundle.swatches[0] }} />
                        <span className="h-3.5 w-1.5" style={{ backgroundColor: bundle.swatches[1] }} />
                      </span>
                      <div className="min-w-0 flex-1">
                        <div className="truncate">{bundle.label.split("·")[0].trim()}</div>
                        <div className="truncate text-[10px] text-muted-foreground">{bundle.description}</div>
                      </div>
                      {active ? <Check className="size-3.5 shrink-0 text-primary" /> : null}
                    </DropdownMenuItem>
                  )
                })}
              </DropdownMenuSubContent>
            </DropdownMenuSub>

            <DropdownMenuSeparator className="my-1" />

            {/* 2. 明暗模式 */}
            <DropdownMenuSub>
              <DropdownMenuSubTrigger className="gap-2 rounded-lg px-2 py-1.5 text-xs">
                {mounted && resolvedTheme === "dark" ? (
                  <Moon className="size-3.5 text-muted-foreground" />
                ) : (
                  <Sun className="size-3.5 text-muted-foreground" />
                )}
                <span>明暗模式</span>
                <span className="ml-auto text-[11px] text-muted-foreground">
                  {mounted && resolvedTheme === "dark" ? "深色" : "浅色"}
                </span>
              </DropdownMenuSubTrigger>
              <DropdownMenuSubContent sideOffset={6} alignOffset={-4} className="w-40 p-1.5">
                <DropdownMenuItem
                  onSelect={(e) => {
                    e.preventDefault()
                    withThemeTransition(() => setTheme("light"))
                  }}
                  className={cn(
                    "flex items-center gap-2 rounded-lg px-2 py-1.5 text-xs",
                    mounted && resolvedTheme !== "dark" && "bg-primary/10 font-medium text-foreground",
                  )}
                >
                  <Sun className="size-3.5" />
                  <span className="flex-1">浅色模式</span>
                  {mounted && resolvedTheme !== "dark" ? <Check className="size-3.5 text-primary" /> : null}
                </DropdownMenuItem>
                <DropdownMenuItem
                  onSelect={(e) => {
                    e.preventDefault()
                    withThemeTransition(() => setTheme("dark"))
                  }}
                  className={cn(
                    "flex items-center gap-2 rounded-lg px-2 py-1.5 text-xs",
                    mounted && resolvedTheme === "dark" && "bg-primary/10 font-medium text-foreground",
                  )}
                >
                  <Moon className="size-3.5" />
                  <span className="flex-1">深色模式</span>
                  {mounted && resolvedTheme === "dark" ? <Check className="size-3.5 text-primary" /> : null}
                </DropdownMenuItem>
              </DropdownMenuSubContent>
            </DropdownMenuSub>

            {/* 3. 主题配色 */}
            <DropdownMenuSub>
              <DropdownMenuSubTrigger className="gap-2 rounded-lg px-2 py-1.5 text-xs">
                <span
                  className="size-3 shrink-0 rounded-full border border-border"
                  style={{
                    backgroundColor: PALETTE_PRESETS.find((item) => item.value === palette)?.swatch ?? "#0E63E5",
                  }}
                />
                <span>主题配色</span>
                <span className="ml-auto max-w-[84px] truncate text-[11px] text-muted-foreground">
                  {PALETTE_PRESETS.find((item) => item.value === palette)?.label.replace("（默认）", "") ?? palette}
                </span>
              </DropdownMenuSubTrigger>
              <DropdownMenuSubContent sideOffset={6} alignOffset={-4} className="w-48 p-1.5">
                {PALETTE_PRESETS.map((item) => {
                  const active = palette === item.value
                  return (
                    <DropdownMenuItem
                      key={item.value}
                      onSelect={(e) => {
                        e.preventDefault()
                        setPalette(item.value)
                      }}
                      className={cn(
                        "flex items-center gap-2 rounded-lg px-2 py-1.5 text-xs",
                        active && "bg-primary/10 font-medium text-foreground",
                      )}
                    >
                      <span
                        className="size-2.5 shrink-0 rounded-full border border-border"
                        style={{ backgroundColor: item.swatch }}
                      />
                      <span className="flex-1 truncate">{item.label.replace("（默认）", "")}</span>
                      {active ? <Check className="size-3.5 shrink-0 text-primary" /> : null}
                    </DropdownMenuItem>
                  )
                })}
              </DropdownMenuSubContent>
            </DropdownMenuSub>

            {/* 4. 视觉语言 */}
            <DropdownMenuSub>
              <DropdownMenuSubTrigger className="gap-2 rounded-lg px-2 py-1.5 text-xs">
                <Layers className="size-3.5 text-muted-foreground" />
                <span>视觉语言</span>
                <span className="ml-auto max-w-[84px] truncate text-[11px] text-muted-foreground">
                  {DESIGN_PRESETS.find((item) => item.value === design)?.label ?? design}
                </span>
              </DropdownMenuSubTrigger>
              <DropdownMenuSubContent sideOffset={6} alignOffset={-4} className="w-56 p-1.5">
                {DESIGN_PRESETS.map((item) => {
                  const active = design === item.value
                  return (
                    <DropdownMenuItem
                      key={item.value}
                      onSelect={(e) => {
                        e.preventDefault()
                        setDesign(item.value)
                      }}
                      className={cn(
                        "flex items-center gap-2 rounded-lg px-2 py-1.5 text-xs",
                        active && "bg-primary/10 font-medium text-foreground",
                      )}
                    >
                      <div className="min-w-0 flex-1">
                        <div className="truncate">{item.label}</div>
                        <div className="truncate text-[10px] text-muted-foreground">{item.description}</div>
                      </div>
                      {active ? <Check className="size-3.5 shrink-0 text-primary" /> : null}
                    </DropdownMenuItem>
                  )
                })}
              </DropdownMenuSubContent>
            </DropdownMenuSub>

            <DropdownMenuSeparator className="my-1" />

            {/* 5. 字体风格 */}
            <DropdownMenuSub>
              <DropdownMenuSubTrigger className="gap-2 rounded-lg px-2 py-1.5 text-xs">
                <Type className="size-3.5 text-muted-foreground" />
                <span>字体风格</span>
                <span className="ml-auto max-w-[84px] truncate text-[11px] text-muted-foreground">
                  {FONT_PRESETS.find((item) => item.value === font)?.label ?? font}
                </span>
              </DropdownMenuSubTrigger>
              <DropdownMenuSubContent sideOffset={6} alignOffset={-4} className="w-48 p-1.5">
                {FONT_PRESETS.map((item) => {
                  const active = font === item.value
                  return (
                    <DropdownMenuItem
                      key={item.value}
                      onSelect={(e) => {
                        e.preventDefault()
                        setFont(item.value)
                      }}
                      className={cn(
                        "flex items-center gap-2 rounded-lg px-2 py-1.5 text-xs",
                        active && "bg-primary/10 font-medium text-foreground",
                      )}
                    >
                      <span
                        className="inline-flex h-5 min-w-6 items-center justify-center rounded bg-muted/70 px-1 text-[10px] font-semibold text-foreground/85"
                        style={{ fontFamily: item.family }}
                      >
                        {item.sample}
                      </span>
                      <span className="flex-1 truncate" style={{ fontFamily: item.family }}>
                        {item.label}
                      </span>
                      {active ? <Check className="size-3.5 shrink-0 text-primary" /> : null}
                    </DropdownMenuItem>
                  )
                })}
              </DropdownMenuSubContent>
            </DropdownMenuSub>

            {/* 6. 字体大小 */}
            <DropdownMenuSub>
              <DropdownMenuSubTrigger className="gap-2 rounded-lg px-2 py-1.5 text-xs">
                <ALargeSmall className="size-3.5 text-muted-foreground" />
                <span>字体大小</span>
                <span className="ml-auto text-[11px] text-muted-foreground">
                  {FONT_SIZE_PRESETS.find((item) => item.value === fontSize)?.label.split("（")[0] ?? "标准"}
                </span>
              </DropdownMenuSubTrigger>
              <DropdownMenuSubContent sideOffset={6} alignOffset={-4} className="w-52 p-1.5">
                {FONT_SIZE_PRESETS.map((item) => {
                  const active = fontSize === item.value
                  return (
                    <DropdownMenuItem
                      key={item.value}
                      onSelect={(e) => {
                        e.preventDefault()
                        setFontSize(item.value)
                      }}
                      className={cn(
                        "flex items-center gap-2 rounded-lg px-2 py-1.5 text-xs",
                        active && "bg-primary/10 font-medium text-foreground",
                      )}
                    >
                      <span
                        className="inline-flex h-5 w-6 shrink-0 items-center justify-center rounded bg-muted/70 font-semibold text-foreground/85"
                        style={{ fontSize: `${Math.max(11, item.px - 3)}px` }}
                      >
                        A
                      </span>
                      <div className="min-w-0 flex-1">
                        <div className="flex items-center justify-between gap-2">
                          <span className="truncate">{item.label.split("（")[0]}</span>
                          <span className="font-mono text-[10px] text-muted-foreground">{item.px}px</span>
                        </div>
                        <div className="truncate text-[10px] text-muted-foreground">{item.description}</div>
                      </div>
                      {active ? <Check className="size-3.5 shrink-0 text-primary" /> : null}
                    </DropdownMenuItem>
                  )
                })}
              </DropdownMenuSubContent>
            </DropdownMenuSub>

            {/* 7. 信息密度 */}
            <DropdownMenuSub>
              <DropdownMenuSubTrigger className="gap-2 rounded-lg px-2 py-1.5 text-xs">
                <SlidersHorizontal className="size-3.5 text-muted-foreground" />
                <span>信息密度</span>
                <span className="ml-auto text-[11px] text-muted-foreground">
                  {DENSITY_PRESETS.find((item) => item.value === density)?.label.split("（")[0] ?? "舒适"}
                </span>
              </DropdownMenuSubTrigger>
              <DropdownMenuSubContent sideOffset={6} alignOffset={-4} className="w-44 p-1.5">
                {DENSITY_PRESETS.map((item) => {
                  const active = density === item.value
                  return (
                    <DropdownMenuItem
                      key={item.value}
                      onSelect={(e) => {
                        e.preventDefault()
                        setDensity(item.value)
                      }}
                      className={cn(
                        "flex items-center gap-2 rounded-lg px-2 py-1.5 text-xs",
                        active && "bg-primary/10 font-medium text-foreground",
                      )}
                    >
                      <span className="flex-1 truncate">{item.label}</span>
                      {active ? <Check className="size-3.5 shrink-0 text-primary" /> : null}
                    </DropdownMenuItem>
                  )
                })}
              </DropdownMenuSubContent>
            </DropdownMenuSub>
          </DropdownMenuContent>
        </DropdownMenu>
        {frameless ? (
          <div className="ml-0.5 flex items-center gap-0.5 border-l border-border/60 pl-1.5">
            <Tooltip delayDuration={200}>
              <TooltipTrigger asChild>
                <Button
                  variant="ghost"
                  size="icon"
                  className="size-8 rounded-lg text-muted-foreground hover:text-foreground"
                  onClick={() => minimizeDesktopWindow()}
                  aria-label="最小化窗口"
                >
                  <Minus className="size-3.5" />
                </Button>
              </TooltipTrigger>
              <TooltipContent side="bottom" className="text-xs">最小化</TooltipContent>
            </Tooltip>
            <Tooltip delayDuration={200}>
              <TooltipTrigger asChild>
                <Button
                  variant="ghost"
                  size="icon"
                  className="size-8 rounded-lg text-muted-foreground hover:text-foreground"
                  onClick={() => void handleToggleWindowMaximize()}
                  aria-label={windowMaximized ? "还原窗口" : "最大化窗口"}
                >
                  {windowMaximized ? <Copy className="size-3" /> : <Square className="size-3" />}
                </Button>
              </TooltipTrigger>
              <TooltipContent side="bottom" className="text-xs">{windowMaximized ? "还原" : "最大化"}</TooltipContent>
            </Tooltip>
            <Tooltip delayDuration={200}>
              <TooltipTrigger asChild>
                <Button
                  variant="ghost"
                  size="icon"
                  className="size-8 rounded-lg text-muted-foreground hover:bg-destructive hover:text-destructive-foreground"
                  onClick={() => void handleDesktopQuit()}
                  aria-label="关闭窗口"
                >
                  <X className="size-3.5" />
                </Button>
              </TooltipTrigger>
              <TooltipContent side="bottom" className="text-xs">关闭</TooltipContent>
            </Tooltip>
          </div>
        ) : desktopMode ? (
          <Tooltip delayDuration={200}>
            <TooltipTrigger asChild>
              <Button
                variant="ghost"
                size="icon"
                className="size-8 text-muted-foreground hover:text-destructive"
                onClick={() => void handleDesktopQuit()}
                aria-label="安全退出桌面端"
              >
                <Power className="size-3.5" />
              </Button>
            </TooltipTrigger>
            <TooltipContent side="bottom" className="text-xs">退出桌面端</TooltipContent>
          </Tooltip>
        ) : null}
        {authDisabled ? null : (
          <Tooltip delayDuration={200}>
            <TooltipTrigger asChild>
              <Button variant="ghost" size="icon" className="size-8" onClick={logout} aria-label="退出登录">
                <LogOut className="size-3.5" />
              </Button>
            </TooltipTrigger>
            <TooltipContent side="bottom" className="text-xs">{username ? `${username} · 退出登录` : "退出登录"}</TooltipContent>
          </Tooltip>
        )}
      </div>
      <Dialog open={mainInstanceDialogOpen} onOpenChange={setMainInstanceDialogOpen}>
        <DialogContent className="w-[calc(100vw-2rem)] sm:max-w-2xl">
          <DialogHeader>
            <DialogTitle>编辑主实例</DialogTitle>
            <DialogDescription>
              主实例的 Sub2API 地址、管理 Key 和账务数据库连接统一在这里维护。
            </DialogDescription>
          </DialogHeader>
          <div className="grid gap-4 py-2">
            <Label htmlFor="main-instance-name">实例名称</Label>
            <Input
              id="main-instance-name"
              value={mainInstanceNameDraft}
              onChange={(event) => setMainInstanceNameDraft(event.target.value)}
              placeholder={DEFAULT_MAIN_INSTANCE_NAME}
            />
            <div className="grid gap-2">
              <Label htmlFor="main-instance-api-base-url">Sub2API API 地址</Label>
              <Input
                id="main-instance-api-base-url"
                value={mainInstanceURLDraft}
                onChange={(event) => setMainInstanceURLDraft(event.target.value)}
                placeholder="https://sub2api.example.com"
                autoComplete="url"
              />
            </div>
            <div className="grid gap-4 sm:grid-cols-2">
              <div className="grid gap-2">
                <Label htmlFor="main-instance-database-host">Sub2API 数据库主机</Label>
                <Input
                  id="main-instance-database-host"
                  value={mainInstanceDatabaseHostDraft}
                  onChange={(event) => setMainInstanceDatabaseHostDraft(event.target.value)}
                  placeholder="127.0.0.1 或内网地址"
                  autoComplete="off"
                />
              </div>
              <div className="grid gap-2">
                <Label htmlFor="main-instance-database-port">数据库端口</Label>
                <Input
                  id="main-instance-database-port"
                  type="number"
                  min={1}
                  max={65535}
                  value={mainInstanceDatabasePortDraft}
                  onChange={(event) => setMainInstanceDatabasePortDraft(event.target.value)}
                  placeholder="15432"
                  autoComplete="off"
                />
              </div>
            </div>
            <div className="grid gap-2">
              <div className="flex items-center justify-between gap-3">
                <Label htmlFor="main-instance-admin-key">Sub2API Admin API Key</Label>
                <Badge variant="outline" className={mainInstanceConfig.data?.admin_api_key_configured ? "border-success/30 text-success" : "text-warning"}>
                  {mainInstanceConfig.data?.admin_api_key_configured ? "已配置" : "未配置"}
                </Badge>
              </div>
              <Input
                id="main-instance-admin-key"
                type="password"
                value={mainInstanceAdminKeyDraft}
                onChange={(event) => setMainInstanceAdminKeyDraft(event.target.value)}
                placeholder={mainInstanceConfig.data?.admin_api_key_configured ? "留空保持当前 Key" : "请输入 Admin API Key"}
                autoComplete="new-password"
              />
              <p className="text-xs leading-5 text-muted-foreground">
                已保存的 Key 不会回显；输入新 Key 后保存即可替换。
              </p>
            </div>
          </div>
          <DialogFooter>
            <Button variant="outline" onClick={() => setMainInstanceDialogOpen(false)} disabled={savingMainInstance}>
              取消
            </Button>
            <Button onClick={saveMainInstance} disabled={savingMainInstance}>
              {savingMainInstance ? "保存中..." : "保存"}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </header>
  )
}

function readMainInstanceName() {
  if (typeof window === "undefined") return DEFAULT_MAIN_INSTANCE_NAME
  return window.localStorage.getItem(MAIN_INSTANCE_NAME_KEY) || DEFAULT_MAIN_INSTANCE_NAME
}

function buildHeaderInstances(sites: OwnedSite[], channels: Channel[], multiInstanceEnabled: boolean, mainInstanceName: string): HeaderInstance[] {
  const ownedChannelIDs = new Set<number>()
  const main = {
    id: "main",
    name: mainInstanceName,
    type: "sub2api" as HeaderInstanceType,
    channelCount: channels.length,
  }
  if (!multiInstanceEnabled) {
    return [main]
  }
  const platformSites = sites.filter(isPlatformSite)
  const owned = platformSites.map((site) => {
    const matched = channels.filter((channel) => channelBelongsToSite(channel, site))
    for (const channel of matched) ownedChannelIDs.add(channel.id)
    return {
      id: `site:${site.id}`,
      name: site.name,
      type: inferInstanceType(site, matched),
      channelCount: matched.length,
      enabled: site.enabled,
      lastError: site.last_error,
      site,
    }
  })

  return [
    {
      id: "main",
      name: mainInstanceName,
      type: "sub2api",
      channelCount: channels.filter((channel) => !ownedChannelIDs.has(channel.id)).length,
    },
    ...owned,
  ]
}

function inferInstanceType(site: OwnedSite, channels: Channel[]): HeaderInstanceType {
  if (channels.length > 0) {
    const types = new Set(channels.map((channel) => channel.type))
    if (types.size === 1) return channels[0].type
    return "mixed"
  }
  const text = `${site.name} ${site.url}`.toLowerCase()
  if (text.includes("newapi")) return "newapi"
  if (text.includes("sub2")) return "sub2api"
  return "mixed"
}

function instanceTypeLabel(type: HeaderInstanceType) {
  if (type === "mixed") return "多类型"
  return channelTypeLabel(type)
}

function instanceStatusText(item: HeaderInstance) {
  if (item.id === "main") return "主实例"
  if (item.enabled === false) return "停用"
  if (item.lastError) return "异常"
  return "正常"
}

function instanceDotClass(item: HeaderInstance) {
  if (item.enabled === false) return "bg-warning"
  if (item.lastError) return "bg-danger"
  return "bg-success"
}
