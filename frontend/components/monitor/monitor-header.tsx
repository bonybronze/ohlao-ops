import { useEffect, useMemo, useState } from "react"
import { useLocation } from "react-router-dom"
import { useTheme } from "next-themes"
import { Check, ChevronDown, LogOut, Palette, Pencil, Plus, RefreshCw, Search, Sun, Moon } from "lucide-react"
import { openCommandPalette } from "@/components/command-palette"
import { SidebarTrigger } from "@/components/ui/sidebar"
import { workspaceBreadcrumb, workspaceSection } from "@/lib/ops-navigation"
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
import { useAppVersion, useChannels, useMainInstanceConfig, useOwnedSites, useSystemConfig } from "@/lib/queries"
import type { AppVersion, Channel, ChannelType, OwnedSite } from "@/lib/api-types"
import { channelTypeLabel, relativeTime } from "@/lib/format"
import { DENSITY_PRESETS, DESIGN_PRESETS, PALETTE_PRESETS, THEME_BUNDLES, useDesignPreferences } from "@/components/theme-provider"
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

export function MonitorHeader() {
  const location = useLocation()
  const { resolvedTheme, setTheme } = useTheme()
  const { design, palette, density, setDesign, setPalette, setDensity } = useDesignPreferences()
  const { username, authDisabled, logout } = useAuth()
  const { openAddSite, openAddPool, openEditSite } = useAddOwnedSite()
  const { selectedInstanceID, selectInstance: setSelectedInstanceID } = useOpsWorkspace()
  const refresh = useTriggerRefresh()
  const channels = useChannels()
  const ownedSites = useOwnedSites()
  const systemConfig = useSystemConfig()
  const mainInstanceConfig = useMainInstanceConfig()
  const appVersion = useAppVersion()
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

  const appTitle = appVersion.data?.title?.trim() || "OHLao Ops"
  const version = appVersion.data?.version?.trim()
  const latestVersion = appVersion.data?.latest_version?.trim()
  const updateAvailable = Boolean(appVersion.data?.update_available && latestVersion)
  const updateURL = appVersion.data?.release_url?.trim() || appVersion.data?.repo_url?.trim()
  const multiInstanceEnabled = Boolean(systemConfig.data?.config?.upstream?.multiInstanceMonitoringEnabled)

  useEffect(() => setMounted(true), [])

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
    <header className="ops-workspace-header z-20 mx-2.5 mt-2 flex h-13 shrink-0 items-center gap-2 rounded-2xl border px-3 sm:mx-3.5 sm:gap-3 sm:px-3.5">
      <SidebarTrigger className="size-8 shrink-0 rounded-xl border border-border/60 bg-background/55 hover:bg-muted/70" />
      <div className="flex min-w-0 shrink-0 items-center gap-2">
        <nav aria-label="当前位置" className="flex min-w-0 items-center gap-1.5 text-xs sm:text-[13px]">
          <span className="hidden text-muted-foreground sm:inline">{crumb.group}</span>
          <span className="hidden text-muted-foreground/60 sm:inline">›</span>
          <h1 className="truncate font-semibold text-foreground">{crumb.page}</h1>
          {crumb.sub ? (
            <>
              <span className="text-muted-foreground/60">›</span>
              <span className="truncate font-medium text-brand">{crumb.sub}</span>
            </>
          ) : null}
        </nav>
        {version ? (
          <div className="hidden items-center gap-1.5 rounded-full border border-border/60 bg-background/50 px-2 py-0.5 text-[10px] leading-4 text-muted-foreground sm:flex">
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

      <div className="flex min-w-0 flex-1 items-center sm:pl-2">
        {globalPage ? null : <DropdownMenu>
          <DropdownMenuTrigger asChild>
            <Button
              variant="outline"
              size="sm"
              className="h-8 min-w-0 max-w-[260px] gap-1.5 rounded-xl border-border/60 bg-background/55 px-2 text-left shadow-none hover:bg-background/85 sm:gap-2 sm:px-2.5"
              disabled={!selectedInstance}
              aria-label={`选择平台实例：${selectedInstance?.name ?? "读取中"}`}
            >
              <span className="hidden text-[11px] font-normal text-muted-foreground lg:inline">实例</span>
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
        {!globalPage ? <span className="hidden text-[11px] text-muted-foreground xl:inline">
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
        <DropdownMenu>
          <DropdownMenuTrigger asChild>
            <Button variant="ghost" size="icon" className="size-8" aria-label="外观与主题">
              <Palette className="size-3.5" />
            </Button>
          </DropdownMenuTrigger>
          <DropdownMenuContent align="end" className="max-h-[min(78vh,460px)] w-[304px] overflow-y-auto p-2.5">
            <DropdownMenuLabel className="px-1 pb-1 pt-0 text-[11px] font-medium text-muted-foreground">精选主题组合</DropdownMenuLabel>
            <div className="grid grid-cols-3 gap-1.5 pb-2">
              {THEME_BUNDLES.map((bundle) => {
                const active =
                  design === bundle.design &&
                  palette === bundle.palette &&
                  (!mounted || (resolvedTheme === "dark" ? "dark" : "light") === bundle.mode)
                return (
                  <button
                    key={bundle.id}
                    type="button"
                    title={bundle.description}
                    onClick={() => {
                      setDesign(bundle.design)
                      setPalette(bundle.palette)
                      setTheme(bundle.mode)
                    }}
                    className={cn(
                      "flex flex-col items-start gap-1 rounded-xl border px-2 py-1.5 text-left transition-colors",
                      active
                        ? "border-primary/55 bg-primary/12 text-foreground"
                        : "border-border/60 bg-background/40 hover:border-border hover:bg-muted/60",
                    )}
                  >
                    <div className="flex w-full items-center justify-between gap-1">
                      <span className="flex shrink-0 overflow-hidden rounded-full border border-border/80">
                        <span className="h-3 w-1.5" style={{ backgroundColor: bundle.swatches[0] }} />
                        <span className="h-3 w-1.5" style={{ backgroundColor: bundle.swatches[1] }} />
                      </span>
                      {active ? <Check className="size-3 shrink-0 text-primary" /> : null}
                    </div>
                    <span className="w-full truncate text-[11px] font-medium leading-tight">
                      {bundle.label.split("·")[0].trim()}
                    </span>
                  </button>
                )
              })}
            </div>

            <DropdownMenuSeparator />
            <div className="grid grid-cols-2 gap-2 py-1.5">
              <div>
                <p className="mb-1 px-0.5 text-[10px] font-medium text-muted-foreground">明暗模式</p>
                <div className="grid grid-cols-2 gap-1 rounded-lg border border-border/60 bg-muted/35 p-0.5">
                  <button
                    type="button"
                    onClick={() => setTheme("light")}
                    className={cn(
                      "inline-flex items-center justify-center gap-1 rounded-md py-1 text-[11px] font-medium transition-colors",
                      mounted && resolvedTheme !== "dark" ? "bg-background text-foreground shadow-xs" : "text-muted-foreground hover:text-foreground",
                    )}
                  >
                    <Sun className="size-3" />浅色
                  </button>
                  <button
                    type="button"
                    onClick={() => setTheme("dark")}
                    className={cn(
                      "inline-flex items-center justify-center gap-1 rounded-md py-1 text-[11px] font-medium transition-colors",
                      mounted && resolvedTheme === "dark" ? "bg-background text-foreground shadow-xs" : "text-muted-foreground hover:text-foreground",
                    )}
                  >
                    <Moon className="size-3" />深色
                  </button>
                </div>
              </div>
              <div>
                <p className="mb-1 px-0.5 text-[10px] font-medium text-muted-foreground">信息密度</p>
                <div className="grid grid-cols-2 gap-1 rounded-lg border border-border/60 bg-muted/35 p-0.5">
                  {DENSITY_PRESETS.map((item) => (
                    <button
                      key={item.value}
                      type="button"
                      onClick={() => setDensity(item.value)}
                      className={cn(
                        "inline-flex items-center justify-center rounded-md py-1 text-[11px] font-medium transition-colors",
                        density === item.value ? "bg-background text-foreground shadow-xs" : "text-muted-foreground hover:text-foreground",
                      )}
                    >
                      {item.label.split("（")[0]}
                    </button>
                  ))}
                </div>
              </div>
            </div>

            <DropdownMenuSeparator />
            <div className="py-1.5">
              <p className="mb-1.5 px-0.5 text-[10px] font-medium text-muted-foreground">主题配色</p>
              <div className="grid grid-cols-3 gap-1">
                {PALETTE_PRESETS.map((item) => {
                  const active = palette === item.value
                  return (
                    <button
                      key={item.value}
                      type="button"
                      onClick={() => setPalette(item.value)}
                      className={cn(
                        "inline-flex items-center gap-1.5 rounded-lg border px-2 py-1 text-[11px] transition-colors",
                        active ? "border-primary/50 bg-primary/10 font-medium text-foreground" : "border-border/50 text-muted-foreground hover:bg-muted/60 hover:text-foreground",
                      )}
                    >
                      <span className="size-2 shrink-0 rounded-full border border-border" style={{ backgroundColor: item.swatch }} />
                      <span className="truncate">{item.label.replace("（默认）", "")}</span>
                    </button>
                  )
                })}
              </div>
            </div>

            <DropdownMenuSeparator />
            <div className="pt-1.5">
              <p className="mb-1.5 px-0.5 text-[10px] font-medium text-muted-foreground">视觉语言</p>
              <div className="grid grid-cols-2 gap-1">
                {DESIGN_PRESETS.map((item) => {
                  const active = design === item.value
                  return (
                    <button
                      key={item.value}
                      type="button"
                      onClick={() => setDesign(item.value)}
                      className={cn(
                        "inline-flex items-center justify-between gap-1 rounded-lg border px-2 py-1 text-[11px] transition-colors",
                        active ? "border-primary/50 bg-primary/10 font-medium text-foreground" : "border-border/50 text-muted-foreground hover:bg-muted/60 hover:text-foreground",
                      )}
                    >
                      <span className="truncate">{item.label.replace("（默认）", "")}</span>
                      {active ? <Check className="size-3 shrink-0 text-primary" /> : null}
                    </button>
                  )
                })}
              </div>
            </div>
          </DropdownMenuContent>
        </DropdownMenu>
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
