import { useState } from "react"
import { Link, useLocation } from "react-router-dom"
import { ArrowUpRight, ChevronRight, Power, Settings, X } from "lucide-react"
import { toast } from "sonner"
import { apiFetch } from "@/lib/api"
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
import { useAppVersion, useSystemCapabilities } from "@/lib/queries"
import { workspaceNavigationGroups, workspaceSection } from "@/lib/ops-navigation"
import { cn } from "@/lib/utils"

function GitHubMark() {
  return (
    <svg viewBox="0 0 24 24" fill="currentColor" className="size-4 shrink-0" aria-hidden="true">
      <path d="M12 2C6.477 2 2 6.484 2 12.017c0 4.425 2.865 8.18 6.839 9.504.5.092.682-.217.682-.483 0-.237-.008-.868-.013-1.703-2.782.605-3.369-1.343-3.369-1.343-.454-1.158-1.11-1.466-1.11-1.466-.908-.62.069-.608.069-.608 1.003.07 1.53 1.032 1.53 1.032.892 1.53 2.341 1.088 2.91.832.092-.647.35-1.088.636-1.338-2.22-.253-4.555-1.113-4.555-4.951 0-1.093.39-1.988 1.029-2.688-.103-.253-.446-1.272.098-2.65 0 0 .84-.27 2.75 1.026A9.564 9.564 0 0 1 12 6.844a9.59 9.59 0 0 1 2.504.337c1.909-1.296 2.747-1.027 2.747-1.027.546 1.379.202 2.398.1 2.651.64.7 1.028 1.595 1.028 2.688 0 3.848-2.339 4.695-4.566 4.943.359.309.678.92.678 1.855 0 1.338-.012 2.419-.012 2.747 0 .268.18.58.688.482A10.02 10.02 0 0 0 22 12.017C22 6.484 17.522 2 12 2Z" />
    </svg>
  )
}

export function WorkspaceSidebar() {
  const location = useLocation()
  const { setOpenMobile } = useSidebar()
  const version = useAppVersion()
  const capabilities = useSystemCapabilities()
  const appTitle = version.data?.title?.trim() || "OHLao Ops"
  const appVersionText = version.data?.version?.trim()
  const appAuthor = version.data?.author?.trim()
  const repoURL = version.data?.repo_url?.trim() || "https://github.com/margetrp-hub/ohlao-ops"
  const activeSection = workspaceSection(location.pathname, location.search)
  const sub2apiConnected = capabilities.data?.sub2api_connected ?? false
  const desktopMode = capabilities.data?.desktop_mode ?? false
  const [expandedGroups, setExpandedGroups] = useState<Record<string, boolean>>({
    "/runtime": true,
    "/rates": true,
    "/analysis": true,
    "/ledger": true,
  })

  async function handleDesktopQuit() {
    try {
      await apiFetch<{ ok: boolean }>("/desktop/quit", { method: "POST" })
      toast.info("桌面端正在安全退出…")
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "退出失败")
    }
  }

  function toggleGroupExpanded(path: string) {
    setExpandedGroups((current) => ({ ...current, [path]: !(current[path] ?? false) }))
  }

  return (
    <Sidebar variant="floating" collapsible="icon" className="ops-workspace-sidebar">
      <SidebarHeader className="shrink-0 flex-row items-center justify-between gap-2 px-3.5 pb-2 pt-3.5 group-data-[collapsible=icon]:justify-center group-data-[collapsible=icon]:px-2">
        <Link to="/" className="flex min-w-0 items-center gap-2.5 group-data-[collapsible=icon]:justify-center" onClick={() => setOpenMobile(false)} aria-label={`${appTitle} 工作台`}>
          <span className="ops-brand-mark" aria-hidden="true">OPS</span>
          <span className="min-w-0 group-data-[collapsible=icon]:hidden">
            <span className="block truncate text-[15px] font-semibold tracking-tight text-foreground">{appTitle}</span>
            <span className="mt-1 inline-flex items-center rounded-full border border-border/70 bg-background/65 px-2 py-px font-mono text-[10px] font-medium text-muted-foreground">
              {appVersionText ? `v${appVersionText}` : "WORKBENCH"}{appAuthor ? ` · ${appAuthor}` : ""}
            </span>
          </span>
        </Link>
        <Button variant="ghost" size="icon" className="ml-auto size-8 shrink-0 rounded-xl md:hidden" aria-label="关闭导航" onClick={() => setOpenMobile(false)}>
          <X className="size-4" />
        </Button>
      </SidebarHeader>
      <SidebarContent className="px-2.5 py-2.5 group-data-[collapsible=icon]:px-1.5">
        <nav id="ops-navigation" aria-label="主导航" className="space-y-4">
          {workspaceNavigationGroups.map((group) => (
            <div key={group.label}>
              <p className="mb-1.5 px-3 text-[11px] font-medium text-muted-foreground group-data-[collapsible=icon]:hidden">{group.label}</p>
              <SidebarMenu className="gap-1">
                {group.items.map((item) => {
                  const hasChildren = Boolean(item.children && item.children.length > 0)
                  const inSection = activeSection === item.path
                  const normalizedPath = location.pathname === "/ledger/today" ? "/analysis" : location.pathname
                  const matchedChild = item.children?.some((sub) => sub.path === normalizedPath) ?? false
                  const isOpen = hasChildren && (inSection || Boolean(expandedGroups[item.path]))
                  return (
                    <SidebarMenuItem key={item.path}>
                      <SidebarMenuButton
                        asChild
                        isActive={inSection && !matchedChild}
                        tooltip={item.label}
                        className="ops-navigation-link"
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
                          <item.icon strokeWidth={1.6} />
                          <span>{item.label}</span>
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
                        <SidebarMenuSub>
                          {item.children!.map((sub) => {
                            const subActive = normalizedPath === sub.path
                            return (
                              <SidebarMenuSubItem key={sub.path}>
                                <SidebarMenuSubButton asChild size="sm" isActive={subActive}>
                                  <Link
                                    to={sub.path}
                                    aria-current={subActive ? "page" : undefined}
                                    onClick={() => setOpenMobile(false)}
                                  >
                                    {sub.icon ? <sub.icon className="size-3.5" strokeWidth={1.6} /> : null}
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
      <SidebarFooter className="gap-2 border-t border-sidebar-border/45 px-2.5 pb-3 pt-2.5 group-data-[collapsible=icon]:p-2">
        <div
          className="flex items-center gap-2 rounded-xl border border-sidebar-border/65 bg-background/55 px-2.5 py-1.5 text-[11px] text-muted-foreground group-data-[collapsible=icon]:justify-center group-data-[collapsible=icon]:px-1.5"
          title={sub2apiConnected ? "Sub2API 数据库已连接" : "Sub2API 数据库未连接（仅本地运行态）"}
        >
          <span
            className={cn(
              "size-2 shrink-0 rounded-full",
              sub2apiConnected ? "bg-success ops-status-live" : "bg-muted-foreground/50",
            )}
            aria-hidden="true"
          />
          <span className="truncate group-data-[collapsible=icon]:hidden">
            {desktopMode ? (sub2apiConnected ? "桌面版 · Sub2API 已连接" : "桌面版 · 本地 SQLite") : (sub2apiConnected ? "Sub2API 已连接" : "Sub2API 未连接")}
          </span>
        </div>
        <SidebarMenu className="gap-1">
          {desktopMode ? (
            <SidebarMenuItem>
              <SidebarMenuButton tooltip="安全退出桌面端" className="ops-navigation-link text-muted-foreground hover:text-destructive" onClick={() => void handleDesktopQuit()}>
                <Power strokeWidth={1.6} /><span>退出桌面端</span>
              </SidebarMenuButton>
            </SidebarMenuItem>
          ) : null}
          <SidebarMenuItem>
            <SidebarMenuButton asChild isActive={activeSection === "/settings"} tooltip="系统设置" className="ops-navigation-link">
              <Link to="/settings" aria-current={activeSection === "/settings" ? "page" : undefined} onClick={() => setOpenMobile(false)}>
                <Settings strokeWidth={1.6} /><span>系统设置</span>
              </Link>
            </SidebarMenuButton>
          </SidebarMenuItem>
          <SidebarMenuItem>
            <SidebarMenuButton asChild tooltip="GitHub 项目仓库" className="ops-navigation-link">
              <a
                href={repoURL}
                target="_blank"
                rel="noopener noreferrer"
                aria-label="打开 GitHub 项目仓库"
                onClick={() => setOpenMobile(false)}
              >
                <GitHubMark />
                <span>GitHub</span>
                <ArrowUpRight className="ml-auto size-3.5 text-muted-foreground/70 group-data-[collapsible=icon]:hidden" />
              </a>
            </SidebarMenuButton>
          </SidebarMenuItem>
        </SidebarMenu>
        <p className="hidden items-center justify-between px-3 pb-1 text-[10px] text-muted-foreground group-data-[collapsible=icon]:hidden md:flex">
          <span>显示 / 隐藏导航</span><kbd className="font-mono">Ctrl / ⌘ B</kbd>
        </p>
      </SidebarFooter>
    </Sidebar>
  )
}
