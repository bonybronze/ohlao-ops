import { lazy, Suspense, useEffect, useMemo, useRef, useState } from "react"
import { Link, useLocation, useNavigate } from "react-router-dom"
import { Check, ChevronDown, ExternalLink, Loader2, LogOut, Moon, MoreHorizontal, Palette, Pencil, Plus, RefreshCw, Settings, Sun, Wifi } from "lucide-react"
import { useTheme } from "next-themes"
import { withThemeTransition } from "@/lib/theme-transition"
import { SidebarTrigger } from "@/components/ui/sidebar"
import { workspaceBreadcrumb, workspaceSection, workspaceTitle } from "@/lib/ops-navigation"
import { Button } from "@/components/ui/button"
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuSeparator,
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
  Popover,
  PopoverContent,
  PopoverTrigger,
} from "@/components/ui/popover"
import {
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from "@/components/ui/tooltip"
import { cn, safeExternalURL, safeStorageGet, safeStorageSet } from "@/lib/utils"
import { useAuth } from "@/lib/auth-context"
import { apiFetch } from "@/lib/api"
import { useAddOwnedSite } from "@/lib/add-owned-site-context"
import { useOpsWorkspace } from "@/lib/ops-workspace-context"
import { useTopbarPageSlot } from "@/lib/topbar-page-slot-context"
import { useTriggerRefresh } from "@/lib/refresh-context"
import { useManualRefresh } from "@/lib/use-manual-refresh"
import { useAppVersion, useChannels, useMainInstanceConfig, useOwnedSites, useSystemCapabilities } from "@/lib/queries"
import type { ChannelType, MainInstanceTestResult, OwnedSite } from "@/lib/api-types"
import { channelTypeLabel, relativeTime } from "@/lib/format"
import { workspaceInstances } from "@/lib/instance-scope"
import { toast } from "sonner"

const LazyAppearancePickerPanel = lazy(() => import("@/components/monitor/appearance-picker-panel"))

const MAIN_INSTANCE_NAME_KEY = "ohlao_ops_main_instance_name_v1"
const DEFAULT_MAIN_INSTANCE_NAME = "Sub2API 主站"

type HeaderInstanceType = ChannelType | "mixed"

interface HeaderInstance {
  id: string
  name: string
  type: HeaderInstanceType
  enabled?: boolean
  connected?: boolean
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

function isMacPlatform() {
  if (typeof navigator === "undefined") return false
  return /Mac|iPhone|iPad|iPod/i.test(navigator.platform || navigator.userAgent || "")
}

export function MonitorHeader({ scrolled = false }: { scrolled?: boolean } = {}) {
  const isMac = useMemo(() => isMacPlatform(), [])
  const { resolvedTheme, setTheme } = useTheme()
  const isDarkTheme = resolvedTheme === "dark"
  const location = useLocation()
  const navigate = useNavigate()
  const { username, authDisabled, logout } = useAuth()
  const { openAddSite, openAddPool, openEditSite } = useAddOwnedSite()
  const { selectedInstanceID, selectInstance: setSelectedInstanceID } = useOpsWorkspace()
  const topbarPageSlot = useTopbarPageSlot()
  const liftedMeta = topbarPageSlot?.isDesktop ? topbarPageSlot.liftedMeta : null
  const refresh = useTriggerRefresh()
  const channels = useChannels()
  const ownedSites = useOwnedSites()
  const mainInstanceConfig = useMainInstanceConfig(selectedInstanceID === "main" || selectedInstanceID === "unconfigured")
  const appVersion = useAppVersion()
  const capabilities = useSystemCapabilities()
  const [appearanceOpen, setAppearanceOpen] = useState(false)
  const [appearanceLoaded, setAppearanceLoaded] = useState(false)
  const appearanceTriggerRef = useRef<HTMLButtonElement | null>(null)
  const [mainInstanceName, setMainInstanceName] = useState(() => readMainInstanceName())
  const [mainInstanceNameDraft, setMainInstanceNameDraft] = useState("")
  const [mainInstanceURLDraft, setMainInstanceURLDraft] = useState("")
  const [mainInstanceAdminKeyDraft, setMainInstanceAdminKeyDraft] = useState("")
  const [clearMainInstanceAdminKey, setClearMainInstanceAdminKey] = useState(false)
  const [mainInstanceDSNDraft, setMainInstanceDSNDraft] = useState("")
  const [clearMainInstanceDSN, setClearMainInstanceDSN] = useState(false)
  const [mainInstanceDatabaseHostDraft, setMainInstanceDatabaseHostDraft] = useState("")
  const [mainInstanceDatabasePortDraft, setMainInstanceDatabasePortDraft] = useState("")
  const [savingMainInstance, setSavingMainInstance] = useState(false)
  const [testingMainInstance, setTestingMainInstance] = useState(false)
  const [mainInstanceTestResult, setMainInstanceTestResult] = useState<MainInstanceTestResult | null>(null)
  const [mainInstanceDialogOpen, setMainInstanceDialogOpen] = useState(false)

  useEffect(() => {
    const serverName = mainInstanceConfig.data?.display_name?.trim()
    if (serverName && serverName !== mainInstanceName) {
      setMainInstanceName(serverName)
      safeStorageSet(MAIN_INSTANCE_NAME_KEY, serverName)
    }
  }, [mainInstanceConfig.data?.display_name, mainInstanceName])

  const appTitle = appVersion.data?.title?.trim() || "OPS"
  const latestVersion = appVersion.data?.latest_version?.trim()
  const updateAvailable = Boolean(appVersion.data?.update_available && latestVersion)
  const updateURL = safeExternalURL(appVersion.data?.release_url) || safeExternalURL(appVersion.data?.repo_url)
  const repoURL = safeExternalURL(appVersion.data?.repo_url) || "https://github.com/margetrp-hub/ohlao-ops"
  const sub2apiConnected = capabilities.data?.sub2api_connected ?? false
  const { sub2, newapi } = workspaceInstances(ownedSites.data ?? [], capabilities.data)
  const current = newapi.find(site => `site:${site.id}` === selectedInstanceID)
  const connected = current ? !current.last_error && Boolean(current.collector_secret_configured || current.last_checked_at) : sub2apiConnected
  const statusText = current ? (current.last_error ? "NewAPI 异常" : "NewAPI 已配置") : sub2apiConnected ? "Sub2API 已连接" : "Sub2API 未连接"

  function handleAppearanceOpenChange(nextOpen: boolean) {
    if (nextOpen) {
      setAppearanceLoaded(true)
    }
    setAppearanceOpen(nextOpen)
  }

  const crumb = workspaceBreadcrumb(location.pathname, location.search)
  const pageTitle = workspaceTitle(location.pathname, location.search)

  useEffect(() => {
    document.title = pageTitle ? `${pageTitle} · ${appTitle}` : appTitle
  }, [appTitle, pageTitle])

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

  const instances = buildHeaderInstances(newapi, sub2, mainInstanceName, sub2apiConnected)
  const selectedInstance = instances.find(item => item.id === selectedInstanceID) ?? instances[0]

  const { refreshing: syncing, triggerRefresh: handleRefresh } = useManualRefresh({
    onRefresh: async () => {
      refresh()
      await Promise.all([channels.refetch(), ownedSites.refetch()])
    },
    loading: Boolean(channels.fetching || ownedSites.fetching),
    successMessage: "工作台数据已刷新",
    errorMessage: "工作台数据刷新失败",
  })

  function selectInstance(id: string) {
    setSelectedInstanceID(id)
    if (/^\/overview\/*$/i.test(location.pathname)) navigate("/", { replace: true })
    else if (id !== selectedInstanceID && (location.search || location.hash)) navigate(location.pathname, { replace: true })
  }

  function openMainInstanceDialog() {
    setMainInstanceNameDraft(mainInstanceConfig.data?.display_name?.trim() || mainInstanceName)
    setMainInstanceURLDraft(mainInstanceConfig.data?.api_base_url ?? "")
    setMainInstanceAdminKeyDraft("")
    setClearMainInstanceAdminKey(false)
    setMainInstanceDSNDraft("")
    setClearMainInstanceDSN(false)
    setMainInstanceDatabaseHostDraft(mainInstanceConfig.data?.database_host ?? "")
    setMainInstanceDatabasePortDraft(mainInstanceConfig.data?.database_port ? String(mainInstanceConfig.data.database_port) : "")
    setMainInstanceTestResult(null)
    setMainInstanceDialogOpen(true)
  }

  useEffect(() => {
    const handler = () => openMainInstanceDialog()
    window.addEventListener("ohlao-ops:open-main-instance-config", handler)
    return () => window.removeEventListener("ohlao-ops:open-main-instance-config", handler)
  })

  function editCurrentInstance() {
    if (!selectedInstance) return
    if (selectedInstance.site) {
      openEditSite(selectedInstance.site)
      return
    }
    openMainInstanceDialog()
  }

  function buildMainInstancePayload() {
    return {
      display_name: mainInstanceNameDraft.trim() || DEFAULT_MAIN_INSTANCE_NAME,
      api_base_url: mainInstanceURLDraft.trim(),
      admin_api_key: mainInstanceAdminKeyDraft.replace(/[\u200B-\u200D\uFEFF]/g, "").trim().replace(/^Bearer\s+/i, "").trim(),
      clear_admin_api_key: clearMainInstanceAdminKey,
      database_dsn: mainInstanceDSNDraft.trim(),
      clear_database_dsn: clearMainInstanceDSN,
      database_host: mainInstanceDatabaseHostDraft.trim(),
      database_port: Number(mainInstanceDatabasePortDraft || 0),
    }
  }

  async function testMainInstance() {
    setTestingMainInstance(true)
    setMainInstanceTestResult(null)
    try {
      const res = await apiFetch<MainInstanceTestResult>("/instances/main/test-connection", {
        method: "POST",
        body: JSON.stringify(buildMainInstancePayload()),
      })
      setMainInstanceTestResult(res)
      if (res.ok) {
        toast.success("Sub2API 连接测试通过")
      } else {
        toast.warning("连接测试存在异常，请查看弹窗内详情")
      }
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "连接测试失败")
    } finally {
      setTestingMainInstance(false)
    }
  }

  async function saveMainInstance() {
    const nextName = mainInstanceNameDraft.trim() || DEFAULT_MAIN_INSTANCE_NAME
    setSavingMainInstance(true)
    try {
      await apiFetch("/instances/main/config", {
        method: "PUT",
        body: JSON.stringify(buildMainInstancePayload()),
      })
      setMainInstanceName(nextName)
      safeStorageSet(MAIN_INSTANCE_NAME_KEY, nextName)
      void mainInstanceConfig.refetch?.()
      void capabilities.refetch?.()
      refresh()
      setMainInstanceDialogOpen(false)
      toast.success("主实例配置已保存并生效")
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "保存主实例配置失败")
    } finally {
      setSavingMainInstance(false)
    }
  }

  const poolPage = location.pathname === "/pools" || location.pathname === "/status"
  const globalPage = workspaceSection(location.pathname) === "/settings"

  return (
    <header
      data-scrolled={scrolled ? "true" : undefined}
      className="ops-workspace-header z-20 flex min-h-12 shrink-0 flex-wrap items-center gap-x-2.5 gap-y-1.5 px-4 py-1.5 sm:h-12 sm:flex-nowrap sm:gap-2 sm:px-4 sm:py-0 md:gap-2.5 md:px-5"
    >
      <SidebarTrigger
        title={`切换侧边栏 (${isMac ? "⌘B" : "Ctrl+B"})`}
        className="size-7.5 shrink-0 ops-radius text-muted-foreground hover:bg-[var(--ops-state-hover)] hover:text-foreground"
      />
      <div className="flex min-w-0 flex-1 items-center gap-2 sm:flex-none sm:max-w-[220px] xl:max-w-[260px]">
        <nav aria-label="当前位置" className="flex min-w-0 items-center text-[0.875rem]">
          <h1
            className="min-w-0 truncate font-semibold tracking-[-0.015em] text-foreground"
            title={crumb.sub ? `${crumb.group} / ${crumb.page} / ${crumb.sub}` : `${crumb.group} / ${crumb.page}`}
          >
            {crumb.sub || crumb.page}
          </h1>
        </nav>
        {import.meta.env.VITE_DEMO_MODE === "true" ? (
          <span
            className="hidden shrink-0 items-center gap-1.5 ops-badge-radius border border-brand/25 bg-brand/[0.09] px-2 py-[2px] ops-text-2xs font-medium leading-[1.35] text-brand md:inline-flex"
            title="GitHub Pages 在线演示 · 全部为脱敏模拟数据，支持自由切换外观与图表交互"
          >
            <span className="size-1.5 rounded-full bg-brand" aria-hidden="true" />
            在线演示
          </span>
        ) : null}
        {updateAvailable ? (
          <div className="hidden shrink-0 items-center gap-1.5 ops-badge-radius border border-success/30 bg-success/10 px-2 py-0.5 text-xs leading-4 text-success xl:flex">
            {updateURL ? (
              <a href={updateURL} target="_blank" rel="noopener noreferrer" className="hover:underline">
                新版本 {latestVersion}
              </a>
            ) : <span>新版本 {latestVersion}</span>}
            {appVersion.data?.can_self_update ? (
              <button
                type="button"
                onClick={() => navigate("/settings?tab=system&scope=basic")}
                className="rounded bg-success/18 px-1.5 py-0.5 ops-text-2xs font-medium text-success transition-colors hover:bg-success/28"
              >
                去更新
              </button>
            ) : null}
          </div>
        ) : null}
      </div>

      {globalPage ? (
        <div className="hidden sm:block sm:flex-1" />
      ) : (
        <div className="order-last flex w-full items-center border-t border-border/45 pt-1.5 sm:order-none sm:w-auto sm:min-w-0 sm:flex-1 sm:overflow-hidden sm:border-t-0 sm:pt-0 sm:pl-1">
          <DropdownMenu>
            <DropdownMenuTrigger asChild>
              <Button
                variant="ghost"
                size="sm"
                className="h-7.5 w-full min-w-0 max-w-full shrink justify-between gap-1.5 ops-radius px-2 text-left text-foreground hover:bg-[var(--ops-state-hover)] sm:w-auto sm:min-w-0 sm:max-w-[250px] sm:justify-start xl:max-w-[290px]"
                disabled={!selectedInstance}
                aria-label={`选择平台实例：${selectedInstance?.name ?? "读取中"}`}
              >
                <span className="flex min-w-0 items-center gap-1.5 sm:gap-2">
                  <span className="hidden shrink-0 text-xs font-normal text-muted-foreground 2xl:inline">实例</span>
                  {selectedInstance ? (
                    <>
                      <span className={cn("size-1.5 shrink-0 rounded-full", instanceDotClass(selectedInstance))} />
                      <span className="min-w-0 truncate text-xs font-medium">{selectedInstance.name}</span>
                      <span className="hidden shrink-0 text-xs text-muted-foreground 2xl:inline">{instanceTypeLabel(selectedInstance.type)}</span>
                      <span className="shrink-0 font-mono text-xs text-muted-foreground sm:hidden md:inline">{channels.data ? channels.data.length : "—"}</span>
                    </>
                  ) : <span className="text-xs text-muted-foreground">实例</span>}
                </span>
                <ChevronDown className="size-3 shrink-0 text-muted-foreground" />
              </Button>
            </DropdownMenuTrigger>
            <DropdownMenuContent align="start" className="w-80 max-w-[calc(100vw-2rem)]">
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
                      {item.id === selectedInstanceID && channels.data && <span>{channels.data.length} 个本站上游</span>}
                      <span>{instanceStatusText(item)}</span>
                    </span>
                  </span>
                  {item.id === selectedInstanceID ? <Check className="mt-0.5 size-4 shrink-0" /> : null}
                </DropdownMenuItem>
              ))}
            </DropdownMenuContent>
          </DropdownMenu>
        </div>
      )}

      <div className="ml-auto flex shrink-0 items-center gap-1 sm:gap-1.5">
        {topbarPageSlot ? (
          <div
            ref={topbarPageSlot.setSlotEl}
            data-slot="topbar-page-slot"
            className={cn(
              "hidden min-w-0 items-center justify-end gap-1.5 lg:flex",
              !liftedMeta && "lg:hidden",
            )}
          />
        ) : null}
        {liftedMeta ? (
          <span aria-hidden="true" className="mx-0.5 hidden h-3.5 w-px bg-border lg:inline-block" />
        ) : null}
        {!globalPage && !(liftedMeta?.hasRefresh || liftedMeta?.hasStatus) ? (
          <span className="hidden shrink-0 items-center gap-1 text-xs text-muted-foreground 2xl:inline-flex">
            <span>上次采集</span>
            <span className="text-foreground">{relativeTime(lastCollectedAt)}</span>
          </span>
        ) : null}
        {!(liftedMeta?.hasRefresh || liftedMeta?.hasStatus) ? (
          <Tooltip delayDuration={200}>
            <TooltipTrigger asChild>
              <Button variant="ghost" size="icon" className="size-8 ops-radius" onClick={() => void handleRefresh()} disabled={syncing} aria-label="刷新视图">
                <RefreshCw className={cn("size-3.5", syncing && "animate-spin")} />
              </Button>
            </TooltipTrigger>
            <TooltipContent side="bottom" className="max-w-xs text-xs">
              读取最新快照；立即采集请在对应渠道点击“同步”。
            </TooltipContent>
          </Tooltip>
        ) : null}
        {!(poolPage && liftedMeta?.hasActions) ? (
          <Tooltip delayDuration={200}>
            <TooltipTrigger asChild>
              <Button
                variant="ghost"
                size="sm"
                className="h-7.5 gap-1.5 ops-radius bg-brand px-2.5 text-xs font-medium text-brand-foreground shadow-sm hover:bg-brand/90"
                onClick={poolPage ? openAddPool : openAddSite}
                aria-label={poolPage ? "新增监控项" : "添加实例"}
              >
                <Plus className="size-3.5" />
                <span className="hidden xl:inline">{poolPage ? "新增监控项" : "添加实例"}</span>
              </Button>
            </TooltipTrigger>
            <TooltipContent side="bottom" className="text-xs xl:hidden">
              {poolPage ? "新增监控项" : "添加实例"}
            </TooltipContent>
          </Tooltip>
        ) : null}
        {!liftedMeta?.hasStatus ? (
          <Tooltip delayDuration={200}>
            <TooltipTrigger asChild>
              <div
                className="hidden h-7.5 items-center gap-1.5 px-2 text-xs font-medium text-muted-foreground xl:inline-flex"
                aria-label={statusText}
              >
                <span
                  className={cn(
                    "size-1.5 shrink-0 rounded-full",
                    connected ? "bg-success" : "bg-muted-foreground/45",
                  )}
                  aria-hidden="true"
                />
                <span className="whitespace-nowrap">
                  {statusText}
                </span>
              </div>
            </TooltipTrigger>
            <TooltipContent side="bottom" className="text-xs">
              {statusText}
            </TooltipContent>
          </Tooltip>
        ) : null}
        <span aria-hidden="true" className="mx-0.5 hidden h-3.5 w-px bg-border sm:inline-block" />
        <Tooltip delayDuration={200}>
          <TooltipTrigger asChild>
            <Button
              asChild
              variant="ghost"
              size="icon"
              className={cn("hidden size-8 sm:inline-flex", globalPage && "bg-primary/15 text-foreground")}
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
            <Button asChild variant="ghost" size="icon" className="hidden size-7.5 text-muted-foreground/75 hover:text-foreground sm:inline-flex">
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
        <Tooltip delayDuration={200}>
          <TooltipTrigger asChild>
            <Button
              type="button"
              variant="ghost"
              size="icon"
              className="ops-theme-toggle size-8 ops-radius"
              onClick={() => withThemeTransition(() => setTheme(isDarkTheme ? "light" : "dark"))}
              aria-label={isDarkTheme ? "切换浅色模式" : "切换深色模式"}
            >
              {isDarkTheme ? <Sun className="ops-theme-icon-in size-3.5" /> : <Moon className="ops-theme-icon-in size-3.5" />}
            </Button>
          </TooltipTrigger>
          <TooltipContent side="bottom" className="text-xs">
            {isDarkTheme ? "切换浅色模式" : "切换深色模式"}
          </TooltipContent>
        </Tooltip>
        <Popover modal open={appearanceOpen} onOpenChange={handleAppearanceOpenChange}>
          <PopoverTrigger asChild>
            <Button
              ref={appearanceTriggerRef}
              variant="ghost"
              size="icon"
              className="size-8"
              aria-label="外观与主题"
              aria-haspopup="dialog"
              aria-expanded={appearanceOpen}
            >
              <Palette className="size-3.5" />
            </Button>
          </PopoverTrigger>
          {appearanceLoaded ? (
            <PopoverContent
              align="end"
              sideOffset={8}
              aria-label="外观设置"
              className="ops-appearance-popover w-auto border-0 bg-transparent p-0 shadow-none"
              onCloseAutoFocus={(event) => {
                event.preventDefault()
                appearanceTriggerRef.current?.focus()
              }}
            >
              <Suspense
                fallback={
                  <div className="ops-panel flex h-44 w-[min(376px,calc(100vw-16px))] items-center justify-center ops-panel-radius text-xs text-muted-foreground">
                    加载外观设置…
                  </div>
                }
              >
                <LazyAppearancePickerPanel />
              </Suspense>
            </PopoverContent>
          ) : null}
        </Popover>
        {authDisabled ? null : (
          <Tooltip delayDuration={200}>
            <TooltipTrigger asChild>
              <Button variant="ghost" size="icon" className="hidden size-8 sm:inline-flex" onClick={logout} aria-label="退出登录">
                <LogOut className="size-3.5" />
              </Button>
            </TooltipTrigger>
            <TooltipContent side="bottom" className="text-xs">{username ? `${username} · 退出登录` : "退出登录"}</TooltipContent>
          </Tooltip>
        )}
        <DropdownMenu>
          <DropdownMenuTrigger asChild>
            <Button variant="ghost" size="icon" className="size-8 sm:hidden" aria-label="更多顶栏操作">
              <MoreHorizontal className="size-4" />
            </Button>
          </DropdownMenuTrigger>
          <DropdownMenuContent align="end" className="w-52">
            <DropdownMenuLabel className="flex items-center gap-2 text-xs text-muted-foreground">
              <span
                className={cn(
                  "size-2 shrink-0 rounded-full",
                  sub2apiConnected ? "bg-success" : "bg-muted-foreground/50",
                )}
                aria-hidden="true"
              />
              <span className="truncate">
                {statusText}
              </span>
            </DropdownMenuLabel>
            <DropdownMenuSeparator />
            <DropdownMenuItem asChild className="cursor-pointer gap-2 text-xs">
              <Link to="/settings">
                <Settings className="size-3.5" />
                系统设置
              </Link>
            </DropdownMenuItem>
            <DropdownMenuItem asChild className="cursor-pointer gap-2 text-xs">
              <a href={repoURL} target="_blank" rel="noopener noreferrer">
                <ExternalLink className="size-3.5" />
                GitHub 项目仓库
              </a>
            </DropdownMenuItem>
            {!authDisabled ? (
              <DropdownMenuItem className="cursor-pointer gap-2 text-xs" onSelect={logout}>
                <LogOut className="size-3.5" />
                {username ? `${username} · 退出登录` : "退出登录"}
              </DropdownMenuItem>
            ) : null}
          </DropdownMenuContent>
        </DropdownMenu>
      </div>
      <Dialog open={mainInstanceDialogOpen} onOpenChange={setMainInstanceDialogOpen}>
        <DialogContent className="max-h-[88vh] w-[calc(100vw-2rem)] overflow-y-auto sm:max-w-2xl">
          <DialogHeader>
            <DialogTitle>编辑主实例</DialogTitle>
            <DialogDescription>
              直接填写 Sub2API 地址、Admin API Key 与只读 PostgreSQL 连接串即可生效，无需重启容器。
            </DialogDescription>
          </DialogHeader>
          <div className="grid gap-4 py-2">
            <div className="grid gap-4 sm:grid-cols-2">
              <div className="grid gap-2">
                <Label htmlFor="main-instance-name">实例名称</Label>
                <Input
                  id="main-instance-name"
                  value={mainInstanceNameDraft}
                  onChange={(event) => setMainInstanceNameDraft(event.target.value)}
                  placeholder={DEFAULT_MAIN_INSTANCE_NAME}
                />
              </div>
              <div className="grid gap-2">
                <Label htmlFor="main-instance-api-base-url">Sub2API 管理地址</Label>
                <Input
                  id="main-instance-api-base-url"
                  value={mainInstanceURLDraft}
                  onChange={(event) => setMainInstanceURLDraft(event.target.value)}
                  placeholder="https://sub2api.example.com"
                  autoComplete="url"
                />
              </div>
            </div>

            <div className="grid gap-2">
              <div className="flex items-center justify-between gap-3">
                <Label htmlFor="main-instance-admin-key">Sub2API Admin API Key（写通道 · 推送 Key / 分组管理）</Label>
                <Badge variant="outline" className={mainInstanceConfig.data?.admin_api_key_configured ? "border-success/30 text-success" : "text-muted-foreground"}>
                  {mainInstanceConfig.data?.admin_api_key_configured ? "已配置" : "未配置"}
                </Badge>
              </div>
              <Input
                id="main-instance-admin-key"
                type="password"
                value={mainInstanceAdminKeyDraft}
                onChange={(event) => {
                  setMainInstanceAdminKeyDraft(event.target.value)
                  if (event.target.value.trim()) setClearMainInstanceAdminKey(false)
                }}
                placeholder={mainInstanceConfig.data?.admin_api_key_configured ? "留空保持当前 Key；输入新 Key 覆盖" : "粘贴 Sub2API 管理员 API Key"}
                autoComplete="new-password"
              />
              <div className="flex flex-wrap items-center justify-between gap-2 text-xs text-muted-foreground">
                <span>用于自动推送上游 Key、分组运营与调权；保存后不回显明文。</span>
                {mainInstanceConfig.data?.admin_api_key_configured ? (
                  <label className="inline-flex cursor-pointer items-center gap-1.5 text-foreground/80">
                    <input
                      type="checkbox"
                      checked={clearMainInstanceAdminKey}
                      onChange={(e) => setClearMainInstanceAdminKey(e.target.checked)}
                    />
                    清空已保存 Key
                  </label>
                ) : null}
              </div>
            </div>

            <div className="grid gap-2">
              <div className="flex items-center justify-between gap-3">
                <Label htmlFor="main-instance-dsn">PostgreSQL 只读连接串（读通道 · 实时监控 / 日结账务）</Label>
                <Badge
                  variant="outline"
                  className={
                    mainInstanceConfig.data?.database_dsn_configured
                      ? "border-success/30 text-success"
                      : mainInstanceConfig.data?.database_dsn_from_env
                        ? "border-brand/30 text-brand"
                        : "text-muted-foreground"
                  }
                >
                  {mainInstanceConfig.data?.database_dsn_configured
                    ? "已通过页面配置"
                    : mainInstanceConfig.data?.database_dsn_from_env
                      ? "使用环境变量"
                      : "未配置"}
                </Badge>
              </div>
              <Input
                id="main-instance-dsn"
                type="password"
                value={mainInstanceDSNDraft}
                onChange={(event) => {
                  setMainInstanceDSNDraft(event.target.value)
                  if (event.target.value.trim()) setClearMainInstanceDSN(false)
                }}
                placeholder={
                  mainInstanceConfig.data?.database_dsn_configured || mainInstanceConfig.data?.database_dsn_from_env
                    ? "留空保持当前连接串；输入新 DSN 覆盖（如 postgres://readonly:pass@host:5432/sub2api?sslmode=disable）"
                    : "postgres://readonly:password@127.0.0.1:5432/sub2api?sslmode=disable"
                }
                autoComplete="new-password"
                className="font-mono text-xs"
              />
              <div className="flex flex-wrap items-center justify-between gap-2 text-xs text-muted-foreground">
                <span>推荐使用只读账号；保存后自动写入持久化配置并立即热切换，不回显密码。</span>
                {mainInstanceConfig.data?.database_dsn_configured ? (
                  <label className="inline-flex cursor-pointer items-center gap-1.5 text-foreground/80">
                    <input
                      type="checkbox"
                      checked={clearMainInstanceDSN}
                      onChange={(e) => setClearMainInstanceDSN(e.target.checked)}
                    />
                    清除页面覆盖（回退环境变量）
                  </label>
                ) : null}
              </div>
            </div>

            <details className="rounded-lg border border-border/75 bg-muted/20 px-3 py-2 text-xs">
              <summary className="cursor-pointer select-none font-medium text-muted-foreground hover:text-foreground">
                高级：仅覆盖数据库主机 / 端口（沿用环境变量 DSN 账号密码时使用）
              </summary>
              <div className="mt-3 grid gap-3 sm:grid-cols-2">
                <div className="grid gap-1.5">
                  <Label htmlFor="main-instance-database-host" className="text-xs">数据库主机</Label>
                  <Input
                    id="main-instance-database-host"
                    value={mainInstanceDatabaseHostDraft}
                    onChange={(event) => setMainInstanceDatabaseHostDraft(event.target.value)}
                    placeholder="127.0.0.1 或内网地址"
                    autoComplete="off"
                  />
                </div>
                <div className="grid gap-1.5">
                  <Label htmlFor="main-instance-database-port" className="text-xs">数据库端口</Label>
                  <Input
                    id="main-instance-database-port"
                    type="number"
                    min={1}
                    max={65535}
                    value={mainInstanceDatabasePortDraft}
                    onChange={(event) => setMainInstanceDatabasePortDraft(event.target.value)}
                    placeholder="5432"
                    autoComplete="off"
                  />
                </div>
              </div>
            </details>

            {mainInstanceTestResult ? (
              <div
                className={cn(
                  "space-y-1.5 rounded-lg border px-3 py-2.5 text-xs",
                  mainInstanceTestResult.ok
                    ? "border-success/35 bg-success/8 text-foreground"
                    : "border-warning/40 bg-warning/8 text-foreground",
                )}
              >
                <div className="font-medium">
                  {mainInstanceTestResult.ok ? "连接测试通过" : "连接测试发现问题"}
                </div>
                {mainInstanceTestResult.db_configured ? (
                  <p className={mainInstanceTestResult.db_ok && mainInstanceTestResult.db_tables_ok !== false ? "text-success" : "text-destructive"}>
                    PostgreSQL 读通道：
                    {mainInstanceTestResult.db_ok
                      ? mainInstanceTestResult.db_tables_ok === false
                        ? "数据库已连通，但核心表缺失或无权限"
                        : "已连通，4 张核心只读表核验通过"
                      : mainInstanceTestResult.db_error || "连接失败"}
                    {mainInstanceTestResult.missing_tables && mainInstanceTestResult.missing_tables.length > 0
                      ? `（缺少：${mainInstanceTestResult.missing_tables.join("、")}）`
                      : ""}
                  </p>
                ) : (
                  <p className="text-muted-foreground">PostgreSQL 读通道：未填写连接串（已跳过）</p>
                )}
                {mainInstanceTestResult.api_configured ? (
                  <div className="space-y-1">
                    <p className={mainInstanceTestResult.api_ok ? "text-success" : "text-destructive"}>
                      Admin API 写通道：
                      {mainInstanceTestResult.api_ok
                        ? `鉴权通过（读取到 ${mainInstanceTestResult.group_count ?? 0} 个本地分组）`
                        : mainInstanceTestResult.api_error || "鉴权失败"}
                    </p>
                    {mainInstanceTestResult.capabilities ? (
                      <div className="flex flex-wrap items-center gap-1.5 pt-0.5 ops-text-2xs">
                        <Badge variant="outline" className="h-5 px-1.5 text-[11px]">
                          {mainInstanceTestResult.capabilities.scoped_key ? "受限 Scope Key" : "全局 Admin Key"}
                        </Badge>
                        <Badge
                          variant="outline"
                          className={cn(
                            "h-5 px-1.5 text-[11px]",
                            mainInstanceTestResult.capabilities.accounts_read ? "border-success/35 text-success" : "text-muted-foreground",
                          )}
                        >
                          账号读写 {mainInstanceTestResult.capabilities.accounts_read ? "✓" : "—"}
                        </Badge>
                        <Badge
                          variant="outline"
                          className={cn(
                            "h-5 px-1.5 text-[11px]",
                            mainInstanceTestResult.capabilities.account_health_read ? "border-success/35 text-success" : "border-warning/35 text-warning",
                          )}
                        >
                          健康分/防封体检 {mainInstanceTestResult.capabilities.account_health_read ? "✓" : "受限/未开启"}
                        </Badge>
                        {mainInstanceTestResult.capabilities.summary ? (
                          <p className="w-full ops-text-2xs text-muted-foreground">{mainInstanceTestResult.capabilities.summary}</p>
                        ) : null}
                      </div>
                    ) : null}
                  </div>
                ) : (
                  <p className="text-muted-foreground">Admin API 写通道：未填写地址或 Key（已跳过）</p>
                )}
              </div>
            ) : null}
          </div>
          <DialogFooter className="gap-2 sm:justify-between">
            <Button
              type="button"
              variant="outline"
              className="gap-1.5"
              onClick={() => void testMainInstance()}
              disabled={savingMainInstance || testingMainInstance}
            >
              {testingMainInstance ? <Loader2 className="size-3.5 animate-spin" /> : <Wifi className="size-3.5" />}
              {testingMainInstance ? "测试中..." : "测试连接"}
            </Button>
            <div className="flex items-center gap-2">
              <Button variant="outline" onClick={() => setMainInstanceDialogOpen(false)} disabled={savingMainInstance || testingMainInstance}>
                取消
              </Button>
              <Button onClick={saveMainInstance} disabled={savingMainInstance || testingMainInstance}>
                {savingMainInstance ? "保存中..." : "保存并生效"}
              </Button>
            </div>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </header>
  )
}

function readMainInstanceName() {
  return safeStorageGet(MAIN_INSTANCE_NAME_KEY) || DEFAULT_MAIN_INSTANCE_NAME
}

function buildHeaderInstances(sites: OwnedSite[], sub2: boolean, mainInstanceName: string, connected: boolean): HeaderInstance[] {
  const result: HeaderInstance[] = sites.map(site => ({
    id: `site:${site.id}`, name: site.name, type: "newapi",
    enabled: site.enabled, lastError: site.last_error, site,
  }))
  if (sub2 || result.length === 0) {
    result.unshift({ id: "main", connected, name: sub2 ? mainInstanceName : "配置 Sub2API", type: "sub2api" })
  }
  return result
}

function instanceTypeLabel(type: HeaderInstanceType) {
  if (type === "mixed") return "多类型"
  return channelTypeLabel(type)
}

function instanceStatusText(item: HeaderInstance) {
  if (item.id === "main") return item.connected ? "已连接" : "未连接"
  if (item.enabled === false) return "停用"
  if (item.lastError) return "异常"
  return "正常"
}

function instanceDotClass(item: HeaderInstance) {
  if (item.enabled === false || item.connected === false) return "bg-warning"
  if (item.lastError) return "bg-danger"
  return "bg-success"
}
