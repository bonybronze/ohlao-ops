import { useState } from "react"
import { Link, useLocation } from "react-router-dom"
import { ChevronRight, Keyboard, X } from "lucide-react"
import { openShortcutHelp } from "@/components/shortcut-help-dialog"
import { Button } from "@/components/ui/button"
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
import { apiFetch } from "@/lib/api"
import type { AppVersion } from "@/lib/api-types"
import { useAppVersion } from "@/lib/queries"
import { normalizeBrandTitle } from "@/lib/desktop-window"
import { workspaceNavigationGroups, workspaceSection } from "@/lib/ops-navigation"
import { cn } from "@/lib/utils"

export function WorkspaceSidebar() {
  const location = useLocation()
  const { setOpenMobile, state, isMobile } = useSidebar()
  const isIconCollapsed = state === "collapsed" && !isMobile
  const version = useAppVersion()
  const [checkingVersion, setCheckingVersion] = useState(false)
  const appTitle = normalizeBrandTitle(version.data?.title)
  const appVersionText = version.data?.version?.trim()
  const appAuthor = version.data?.author?.trim()
  const activeSection = workspaceSection(location.pathname, location.search)

  async function handleCheckVersion() {
    setCheckingVersion(true)
    try {
      const result = await apiFetch<AppVersion>("/version?force=1")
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
  const [expandedGroups, setExpandedGroups] = useState<Record<string, boolean>>({
    "/runtime": true,
    "/channels": true,
    "/analysis": true,
    "/ledger": true,
  })

  function toggleGroupExpanded(path: string) {
    setExpandedGroups((current) => ({ ...current, [path]: !(current[path] ?? false) }))
  }

  return (
    <Sidebar variant="floating" collapsible="icon" className="ops-workspace-sidebar">
      <SidebarHeader className="shrink-0 flex-row items-center justify-between gap-2 px-3.5 pb-2 pt-3.5 group-data-[collapsible=icon]:justify-center group-data-[collapsible=icon]:px-0">
        <div className="flex min-w-0 items-center gap-2.5 group-data-[collapsible=icon]:justify-center">
          <Link to="/" className="shrink-0" onClick={() => setOpenMobile(false)} aria-label={`${appTitle} 工作台`}>
            <span className="ops-brand-mark" aria-hidden="true">OPS</span>
          </Link>
          <div className="min-w-0 group-data-[collapsible=icon]:hidden">
            <Link
              to="/"
              className="block truncate text-[0.9375rem] font-semibold tracking-tight text-foreground hover:text-foreground/90"
              onClick={() => setOpenMobile(false)}
            >
              {appTitle}
            </Link>
            <button
              type="button"
              onClick={handleCheckVersion}
              disabled={checkingVersion}
              title="点击检测更新"
              className="mt-1 inline-flex items-center gap-1 rounded-[var(--ui-badge-radius,99px)] border border-border/70 bg-background/65 px-2 py-px font-mono text-[0.75rem] font-medium text-muted-foreground transition-colors hover:border-border hover:text-foreground disabled:opacity-60"
            >
              {checkingVersion
                ? "检测中…"
                : `${appVersionText ? `v${appVersionText}` : "OPS"}${appAuthor ? ` · ${appAuthor}` : ""}`}
            </button>
          </div>
        </div>
        <Button variant="ghost" size="icon" className="ml-auto size-8 shrink-0 rounded-[var(--ui-radius)] md:hidden" aria-label="关闭导航" onClick={() => setOpenMobile(false)}>
          <X className="size-4" />
        </Button>
      </SidebarHeader>
      <SidebarContent className="px-2.5 py-2.5 group-data-[collapsible=icon]:px-0">
        <nav id="ops-navigation" aria-label="主导航" className="space-y-4 group-data-[collapsible=icon]:space-y-2">
          {workspaceNavigationGroups.map((group) => (
            <div key={group.label}>
              <p className="mb-1.5 px-3 text-[0.75rem] font-semibold tracking-wide text-muted-foreground/85 group-data-[collapsible=icon]:hidden">{group.label}</p>
              <SidebarMenu className="gap-1 group-data-[collapsible=icon]:items-center">
                {group.items.map((item) => {
                  const hasChildren = Boolean(item.children && item.children.length > 0)
                  const inSection = activeSection === item.path
                  const normalizedPath =
                    location.pathname === "/ledger/today"
                      ? "/analysis"
                      : location.pathname === "/rates/pricing"
                        ? "/channels/pricing"
                        : location.pathname
                  const matchedChild = item.children?.some((sub) => sub.path === normalizedPath) ?? false
                  const isOpen = hasChildren && (inSection || Boolean(expandedGroups[item.path]))
                  return (
                    <SidebarMenuItem key={item.path} className="group-data-[collapsible=icon]:flex group-data-[collapsible=icon]:w-full group-data-[collapsible=icon]:justify-center">
                      <SidebarMenuButton
                        asChild
                        isActive={inSection && (isIconCollapsed || !matchedChild)}
                        tooltip={item.label}
                        className={cn(
                          "ops-navigation-link group-data-[collapsible=icon]:size-[34px]! group-data-[collapsible=icon]:p-0! group-data-[collapsible=icon]:gap-0 group-data-[collapsible=icon]:justify-center",
                          matchedChild && "text-foreground",
                        )}
                      >
                        <Link
                          to={item.path}
                          aria-current={inSection && !hasChildren ? "page" : undefined}
                          onClick={() => {
                            if (hasChildren) {
                              setExpandedGroups((current) => ({ ...current, [item.path]: true }))
                            }
                            setOpenMobile(false)
                          }}
                        >
                          <item.icon strokeWidth={1.8} />
                          <span className="group-data-[collapsible=icon]:hidden">{item.label}</span>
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
                          <ChevronRight className={cn("size-3.5 transition-transform duration-150", isOpen && "rotate-90")} />
                        </SidebarMenuAction>
                      ) : null}
                      {hasChildren && isOpen ? (
                        <SidebarMenuSub className="mx-3.5 mt-0.5 gap-0.5 border-l border-sidebar-border/75 py-0.5 pl-2.5 pr-0">
                          {item.children!.map((sub) => {
                            const subActive = normalizedPath === sub.path
                            return (
                              <SidebarMenuSubItem key={sub.path}>
                                <SidebarMenuSubButton asChild size="md" isActive={subActive} className="ops-navigation-sublink">
                                  <Link
                                    to={sub.path}
                                    aria-current={subActive ? "page" : undefined}
                                    onClick={() => setOpenMobile(false)}
                                  >
                                    {sub.icon ? <sub.icon className="size-3.5 shrink-0 opacity-80" strokeWidth={1.8} /> : null}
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
          ))}
        </nav>
      </SidebarContent>
      <SidebarFooter className="hidden border-t border-sidebar-border/45 px-2.5 pb-2.5 pt-2 group-data-[collapsible=icon]:hidden md:block">
        <div className="flex items-center justify-between gap-2 px-1 text-[0.75rem] text-muted-foreground">
          <span className="inline-flex items-center gap-1.5">
            <span>折叠侧栏</span>
            <kbd className="rounded border border-border/70 bg-muted/60 px-1 font-mono text-[0.6875rem]">⌘B</kbd>
          </span>
          <button
            type="button"
            onClick={openShortcutHelp}
            title="查看键盘快捷键 (?)"
            aria-label="查看键盘快捷键"
            className="inline-flex cursor-pointer items-center gap-1 rounded px-1 py-0.5 text-[0.75rem] text-muted-foreground transition-colors hover:bg-muted/70 hover:text-foreground"
          >
            <Keyboard className="size-3" aria-hidden="true" />
            <kbd className="font-mono text-[0.6875rem]">?</kbd>
          </button>
        </div>
      </SidebarFooter>
    </Sidebar>
  )
}
