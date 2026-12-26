import { useEffect, useMemo, useState } from "react"
import { Link, useLocation } from "react-router-dom"
import { ChevronRight, Database, Keyboard, Search, Server, X } from "lucide-react"
import { openCommandPalette } from "@/components/command-palette"
import { openShortcutHelp } from "@/components/shortcut-help-dialog"
import { Button } from "@/components/ui/button"
import { openMainInstanceConfigDialog, useOptionalAddOwnedSite } from "@/lib/add-owned-site-context"
import {
  Sidebar,
  SidebarContent,
  SidebarFooter,
  SidebarHeader,
  SidebarMenu,
  SidebarMenuAction,
  SidebarMenuButton,
  SidebarMenuItem,
  SidebarMenuSub,
  SidebarMenuSubButton,
  SidebarMenuSubItem,
  useSidebar,
} from "@/components/ui/sidebar"
import { toast } from "sonner"
import { checkAppVersion } from "@/lib/system-api"
import { useOpsWorkspace } from "@/lib/ops-workspace-context"
import { useAppVersion, useOHLaoAutopilotOverview, useSystemCapabilities } from "@/lib/queries"
import { workspaceRouteAvailable, workspaceNavigationGroups, workspaceSection, workspaceSidebarSubPath } from "@/lib/ops-navigation"
import { cn, safeStorageGet, safeStorageSet } from "@/lib/utils"

const SIDEBAR_GROUPS_STORAGE_KEY = "ohlao_ops_sidebar_groups_v2"
const DEFAULT_EXPANDED_GROUPS: Record<string, boolean> = {}

function readStoredSidebarGroups(): Record<string, boolean> {
  try {
    const raw = safeStorageGet(SIDEBAR_GROUPS_STORAGE_KEY)
    if (!raw) return DEFAULT_EXPANDED_GROUPS
    const parsed = JSON.parse(raw) as Record<string, unknown>
    if (!parsed || typeof parsed !== "object") return DEFAULT_EXPANDED_GROUPS
    return {
      ...DEFAULT_EXPANDED_GROUPS,
      ...Object.fromEntries(
        Object.entries(parsed).filter(([, v]) => typeof v === "boolean"),
      ),
    } as Record<string, boolean>
  } catch {
    return DEFAULT_EXPANDED_GROUPS
  }
}

const GATEWAY_REQUIRED_PATHS = new Set([
  "/autopilot",
  "/runtime",
  "/status",
  "/analysis",
  "/analysis/channels",
  "/ledger",
])

export function WorkspaceSidebar() {
  const location = useLocation()
  const { setOpenMobile, state, isMobile } = useSidebar()
  const { isMainInstance, selectedInstanceID, showOverview } = useOpsWorkspace()
  const addOwnedSite = useOptionalAddOwnedSite()
  const isUnconfigured = selectedInstanceID === "unconfigured"
  const available = (item: { path: string }) => {
    if (!workspaceRouteAvailable(item.path, isMainInstance, showOverview)) return false
    if (isUnconfigured && GATEWAY_REQUIRED_PATHS.has(item.path)) return false
    return true
  }
  const isIconCollapsed = state === "collapsed" && !isMobile
  const isMac = useMemo(
    () => typeof navigator !== "undefined" && /Mac|iPhone|iPad|iPod/i.test(navigator.platform || navigator.userAgent || ""),
    [],
  )
  const version = useAppVersion()
  const capabilities = useSystemCapabilities()
  const autopilotEnabled = Boolean(isMainInstance && capabilities.data?.sub2api_connected)
  const autopilot = useOHLaoAutopilotOverview(autopilotEnabled)
  const pendingAutopilotCount = autopilot.data?.summary?.pending_action_count ?? 0
  const p0AutopilotCount = autopilot.data?.summary?.p0_pending_count ?? 0
  const [checkingVersion, setCheckingVersion] = useState(false)
  const appTitle = version.data?.title?.trim() || "OPS"
  const appVersionText = version.data?.version?.trim().replace(/^v/i, "")
  const rawAuthor = version.data?.author?.trim()
  const appAuthor = rawAuthor && rawAuthor.toLowerCase() !== "ops" && rawAuthor.toLowerCase() !== appTitle.toLowerCase() ? rawAuthor : ""
  const activeSection = workspaceSection(location.pathname, location.search)

  async function handleCheckVersion() {
    setCheckingVersion(true)
    try {
      const result = await checkAppVersion()
      version.setData?.(result)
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
  const [expandedGroups, setExpandedGroups] = useState<Record<string, boolean>>(() => readStoredSidebarGroups())

  useEffect(() => {
    safeStorageSet(SIDEBAR_GROUPS_STORAGE_KEY, JSON.stringify(expandedGroups))
  }, [expandedGroups])

  function toggleGroupExpanded(path: string) {
    setExpandedGroups((current) => ({ ...current, [path]: !(current[path] ?? false) }))
  }

  return (
    <Sidebar variant="sidebar" collapsible="icon" className="ops-workspace-sidebar">
      <SidebarHeader className="h-14 shrink-0 flex-row items-center justify-between gap-2 border-b border-sidebar-border px-3.5 group-data-[collapsible=icon]:justify-center group-data-[collapsible=icon]:px-0">
        <div className="flex min-w-0 items-center gap-2.5 group-data-[collapsible=icon]:justify-center">
          <Link to="/" className="shrink-0" onClick={() => setOpenMobile(false)} aria-label={`${appTitle} 工作台`}>
            <span className="ops-brand-mark ops-brand-mark-lg" aria-hidden="true">
              <svg viewBox="0 0 16 16" fill="none" className="size-[18px]" aria-hidden="true">
                <rect x="2" y="9" width="2.5" height="5" rx="0.75" fill="currentColor" opacity="0.65" />
                <rect x="6.75" y="5" width="2.5" height="9" rx="0.75" fill="currentColor" />
                <rect x="11.5" y="2" width="2.5" height="12" rx="0.75" fill="currentColor" opacity="0.85" />
              </svg>
            </span>
          </Link>
          <div className="flex min-w-0 flex-col items-start justify-center gap-0.5 group-data-[collapsible=icon]:hidden">
            <Link
              to="/"
              className="truncate text-[1.0625rem] font-bold leading-none tracking-[-0.02em] text-foreground hover:text-foreground/85"
              onClick={() => setOpenMobile(false)}
            >
              {appTitle}
            </Link>
            <button
              type="button"
              onClick={handleCheckVersion}
              disabled={checkingVersion}
              title="点击检测更新"
              className="inline-flex cursor-pointer items-center gap-1 font-mono text-[0.65rem] font-medium leading-none text-muted-foreground transition-colors hover:text-foreground disabled:text-muted-foreground/65"
            >
              <span className="size-1.5 shrink-0 rounded-full bg-success" aria-hidden="true" />
              <span>
                {checkingVersion
                  ? "检测中…"
                  : `${appVersionText ? `v${appVersionText}` : "OPS"}${appAuthor ? ` · ${appAuthor}` : ""}`}
              </span>
            </button>
          </div>
        </div>
        <Button variant="ghost" size="icon" className="ml-auto size-8 shrink-0 ops-radius md:hidden" aria-label="关闭导航" onClick={() => setOpenMobile(false)}>
          <X className="size-4" />
        </Button>
      </SidebarHeader>
      <SidebarContent className="px-2.5 py-3 group-data-[collapsible=icon]:px-0">
        <nav id="ops-navigation" aria-label="主导航" className="space-y-3 group-data-[collapsible=icon]:space-y-2">
          {workspaceNavigationGroups.map((group, groupIndex) => {
            const groupItems = group.items
              .map((item) => {
                const visibleChildren = item.children ? item.children.filter(available) : undefined
                const selfVisible = available(item)
                if (!selfVisible && (!visibleChildren || visibleChildren.length === 0)) {
                  return null
                }
                return {
                  ...item,
                  resolvedPath: selfVisible ? item.path : (visibleChildren?.[0]?.path ?? item.path),
                  visibleChildren,
                }
              })
              .filter((item): item is NonNullable<typeof item> => item !== null)
            if (groupItems.length === 0) return null
            return (
            <div
              key={group.label}
              className={cn(
                groupIndex > 0 && "border-t border-sidebar-border/60 pt-3 group-data-[collapsible=icon]:border-t-0 group-data-[collapsible=icon]:pt-0",
              )}
            >
              <p className="mb-1.5 px-2.5 text-[0.65rem] font-semibold tracking-[0.08em] text-muted-foreground/70 group-data-[collapsible=icon]:hidden">{group.label}</p>
              <SidebarMenu className="gap-0.5 group-data-[collapsible=icon]:items-center">
                {groupItems.map((item) => {
                  const hasChildren = Boolean(item.visibleChildren && item.visibleChildren.length > 0)
                  const inSection = activeSection === item.path
                  const normalizedPath = workspaceSidebarSubPath(location.pathname)
                  const matchedChild = item.visibleChildren?.some((sub) => sub.path === normalizedPath) ?? false
                  const isOpen = hasChildren && (inSection || Boolean(expandedGroups[item.path]))
                  return (
                    <SidebarMenuItem key={item.path} className="group-data-[collapsible=icon]:flex group-data-[collapsible=icon]:w-full group-data-[collapsible=icon]:justify-center">
                      <SidebarMenuButton
                        asChild
                        isActive={inSection && (isIconCollapsed || !matchedChild)}
                        data-parent-active={matchedChild ? "true" : undefined}
                        tooltip={item.label}
                        className={cn(
                          "ui-optical-nav ops-navigation-link group-data-[collapsible=icon]:size-[34px]! group-data-[collapsible=icon]:p-0! group-data-[collapsible=icon]:gap-0 group-data-[collapsible=icon]:justify-center",
                          matchedChild && "font-medium text-foreground",
                        )}
                      >
                        <Link
                          to={item.resolvedPath}
                          aria-current={inSection && !hasChildren ? "page" : undefined}
                          onClick={() => {
                            if (hasChildren) {
                              setExpandedGroups((current) => ({ ...current, [item.path]: true }))
                            }
                            setOpenMobile(false)
                          }}
                        >
                          <span
                            className={cn(
                              "flex size-5 shrink-0 items-center justify-center rounded-[5px] transition-colors",
                              matchedChild && "bg-brand/12 text-brand",
                            )}
                          >
                            <item.icon className="size-3.5" strokeWidth={matchedChild ? 2 : 1.8} />
                          </span>
                          <span className="flex-1 truncate group-data-[collapsible=icon]:hidden">{item.label}</span>
                          {hasChildren && !isOpen ? (
                            <span className="mr-4 font-mono text-[11px] text-muted-foreground/65 tabular-nums group-data-[collapsible=icon]:hidden">
                              {item.visibleChildren!.length}
                            </span>
                          ) : null}
                          {item.path === "/autopilot" && pendingAutopilotCount > 0 ? (
                            <>
                              <span
                                className={cn(
                                  "ml-auto inline-flex h-[18px] min-w-[18px] shrink-0 items-center justify-center ops-badge-radius px-1 font-mono text-[11px] font-semibold tabular-nums group-data-[collapsible=icon]:hidden",
                                  p0AutopilotCount > 0
                                    ? "ops-status-solid-danger ring-1 ring-[var(--ops-status-danger-border)]"
                                    : "ops-status-solid-warning ring-1 ring-[var(--ops-status-warning-border)]",
                                )}
                                title={
                                  p0AutopilotCount > 0
                                    ? `${pendingAutopilotCount} 条待办（含 ${p0AutopilotCount} 条 P0 紧急）`
                                    : `${pendingAutopilotCount} 条智能调控待办建议`
                                }
                              >
                                {pendingAutopilotCount > 99 ? "99+" : pendingAutopilotCount}
                              </span>
                              <span
                                className={cn(
                                  "pointer-events-none absolute top-1 right-1 hidden size-2 rounded-full group-data-[collapsible=icon]:block",
                                  p0AutopilotCount > 0 ? "bg-danger" : "bg-warning",
                                )}
                                aria-hidden="true"
                              />
                            </>
                          ) : null}
                        </Link>
                      </SidebarMenuButton>
                      {hasChildren ? (
                        <SidebarMenuAction
                          type="button"
                          aria-label={`${isOpen ? "收起" : "展开"}${item.label}二级菜单`}
                          aria-expanded={isOpen}
                          onClick={(event) => {
                            event.preventDefault()
                            event.stopPropagation()
                            toggleGroupExpanded(item.path)
                          }}
                        >
                          <ChevronRight className={cn("size-3.5 transition-transform duration-200 ease-out", isOpen && "rotate-90")} />
                        </SidebarMenuAction>
                      ) : null}
                      {hasChildren && isOpen ? (
                        <SidebarMenuSub className="ml-2 mr-0 mt-1 gap-0.5 border-l border-sidebar-border/75 py-0.5 pl-1.5 pr-0">
                          {item.visibleChildren!.map((sub) => {
                            const subActive = normalizedPath === sub.path
                            return (
                              <SidebarMenuSubItem key={sub.path}>
                                <SidebarMenuSubButton asChild size="md" isActive={subActive} className="ui-optical-nav ops-navigation-sublink">
                                  <Link
                                    to={sub.path}
                                    aria-current={subActive ? "page" : undefined}
                                    onClick={() => setOpenMobile(false)}
                                  >
                                    {sub.icon ? (
                                      <span className="flex size-5 shrink-0 items-center justify-center rounded-[5px] transition-colors">
                                        <sub.icon className="size-3.5" strokeWidth={subActive ? 2 : 1.8} />
                                      </span>
                                    ) : null}
                                    <span>{sub.label}</span>
                                  </Link>
                                </SidebarMenuSubButton>
                              </SidebarMenuSubItem>
                            )
                          })}
                        </SidebarMenuSub>
                      ) : null}
                    </SidebarMenuItem>
                  )
                })}
              </SidebarMenu>
            </div>
            )
          })}
          {isUnconfigured ? (
            <div className="mx-1 rounded-lg border border-dashed border-border/80 bg-muted/25 p-2.5 ops-text-2xs leading-relaxed text-muted-foreground group-data-[collapsible=icon]:hidden">
              <p className="font-medium text-foreground">纯上游监控模式</p>
              <p className="mt-0.5">接入主站解锁监控、调控、分析与日结。</p>
              <div className="mt-2 flex flex-wrap gap-1.5">
                <Button
                  type="button"
                  size="sm"
                  variant="outline"
                  className="h-6 gap-1 px-2 ops-text-2xs"
                  onClick={() => {
                    setOpenMobile(false)
                    openMainInstanceConfigDialog()
                  }}
                >
                  <Database className="size-3" />
                  配 Sub2API
                </Button>
                {addOwnedSite ? (
                  <Button
                    type="button"
                    size="sm"
                    variant="outline"
                    className="h-6 gap-1 px-2 ops-text-2xs"
                    onClick={() => {
                      setOpenMobile(false)
                      addOwnedSite.openAddSite()
                    }}
                  >
                    <Server className="size-3" />
                    加 NewAPI
                  </Button>
                ) : null}
              </div>
            </div>
          ) : null}
        </nav>
      </SidebarContent>
      <SidebarFooter className="hidden border-t border-sidebar-border/60 p-2 md:block group-data-[collapsible=icon]:px-1.5">
        <div data-ui-spotlight="soft" className="ops-sidebar-dock flex items-center justify-between gap-1 rounded-[var(--ops-radius-control)] border border-sidebar-border/75 bg-muted/40 px-2 py-1.5 text-[0.72rem] text-muted-foreground group-data-[collapsible=icon]:justify-center group-data-[collapsible=icon]:border-0 group-data-[collapsible=icon]:bg-transparent group-data-[collapsible=icon]:p-0">
          <button
            type="button"
            onClick={() => {
              setOpenMobile(false)
              openCommandPalette()
            }}
            className="inline-flex min-w-0 flex-1 cursor-pointer items-center justify-between gap-1 font-medium text-muted-foreground transition-colors hover:text-foreground group-data-[collapsible=icon]:size-[34px] group-data-[collapsible=icon]:flex-none group-data-[collapsible=icon]:justify-center group-data-[collapsible=icon]:rounded-[var(--ui-radius)] group-data-[collapsible=icon]:hover:bg-[var(--ops-state-hover)]"
            aria-label="打开命令面板"
            title={`快速跳转 (${isMac ? "⌘K" : "Ctrl+K"})`}
          >
            <span className="inline-flex min-w-0 items-center gap-1.5">
              <Search className="size-3.5 shrink-0" aria-hidden="true" />
              <span className="whitespace-nowrap group-data-[collapsible=icon]:hidden">快速跳转</span>
            </span>
            <kbd className="ops-kbd-key shrink-0 rounded-[var(--ui-radius-sm,4px)] border border-border/80 bg-card px-1.5 py-0.5 font-mono text-[0.65rem] leading-none text-muted-foreground group-data-[collapsible=icon]:hidden">
              {isMac ? "⌘K" : "^K"}
            </kbd>
          </button>
          <button
            type="button"
            onClick={openShortcutHelp}
            title="查看键盘快捷键 (?)"
            aria-label="查看键盘快捷键"
            className="inline-flex shrink-0 cursor-pointer items-center gap-1 rounded border border-border/80 bg-card px-1.5 py-0.5 text-[0.65rem] leading-none text-muted-foreground transition-colors hover:border-[var(--ops-state-hover-border)] hover:text-foreground group-data-[collapsible=icon]:hidden"
          >
            <Keyboard className="size-3" aria-hidden="true" />
            <kbd className="font-mono">?</kbd>
          </button>
        </div>
      </SidebarFooter>
    </Sidebar>
  )
}
