import { Link, useLocation } from "react-router-dom"
import { Settings, X } from "lucide-react"
import { Button } from "@/components/ui/button"
import {
  Sidebar,
  SidebarContent,
  SidebarFooter,
  SidebarHeader,
  SidebarMenu,
  SidebarMenuButton,
  SidebarMenuItem,
  useSidebar,
} from "@/components/ui/sidebar"
import { useAppVersion, useSystemCapabilities } from "@/lib/queries"
import { workspaceNavigationGroups, workspaceSection } from "@/lib/ops-navigation"
import { cn } from "@/lib/utils"

export function WorkspaceSidebar() {
  const location = useLocation()
  const { setOpenMobile } = useSidebar()
  const version = useAppVersion()
  const capabilities = useSystemCapabilities()
  const appTitle = version.data?.title?.trim() || "OHLao Ops"
  const activeSection = workspaceSection(location.pathname, location.search)
  const sub2apiConnected = capabilities.data?.sub2api_connected ?? false

  return (
    <Sidebar collapsible="icon" className="ops-workspace-sidebar">
      <SidebarHeader className="h-14 shrink-0 flex-row items-center justify-between gap-2 border-b border-sidebar-border px-4 py-0 group-data-[collapsible=icon]:justify-center group-data-[collapsible=icon]:px-2">
        <Link to="/" className="flex min-w-0 items-center gap-3 group-data-[collapsible=icon]:justify-center" onClick={() => setOpenMobile(false)} aria-label={`${appTitle} 首页`}>
          <span className="ops-brand-mark" aria-hidden="true">OPS</span>
          <span className="min-w-0 group-data-[collapsible=icon]:hidden">
            <span className="block truncate text-sm font-semibold tracking-tight">{appTitle}</span>
            <span className="mt-0.5 block font-mono text-[10px] tracking-[0.12em] text-muted-foreground">WORKSPACE</span>
          </span>
        </Link>
        <Button variant="ghost" size="icon" className="ml-auto size-8 shrink-0 md:hidden" aria-label="关闭导航" onClick={() => setOpenMobile(false)}>
          <X className="size-4" />
        </Button>
      </SidebarHeader>
      <SidebarContent className="px-3 py-4 group-data-[collapsible=icon]:px-2">
        <nav id="ops-navigation" aria-label="主导航" className="space-y-4">
          {workspaceNavigationGroups.map((group) => (
            <div key={group.label}>
              <p className="mb-1.5 px-3 text-[11px] font-medium text-muted-foreground group-data-[collapsible=icon]:hidden">{group.label}</p>
              <SidebarMenu className="gap-1">
                {group.items.map((item) => (
                  <SidebarMenuItem key={item.path}>
                    <SidebarMenuButton asChild isActive={activeSection === item.path} tooltip={item.label} className="ops-navigation-link">
                      <Link to={item.path} aria-current={activeSection === item.path ? "page" : undefined} onClick={() => setOpenMobile(false)}>
                        <item.icon strokeWidth={1.6} />
                        <span>{item.label}</span>
                      </Link>
                    </SidebarMenuButton>
                  </SidebarMenuItem>
                ))}
              </SidebarMenu>
            </div>
          ))}
        </nav>
      </SidebarContent>
      <SidebarFooter className="gap-2.5 border-t border-sidebar-border p-3 group-data-[collapsible=icon]:p-2">
        <div
          className="flex items-center gap-2 rounded-md border border-sidebar-border bg-sidebar-accent/40 px-2.5 py-1.5 text-[11px] text-muted-foreground group-data-[collapsible=icon]:justify-center group-data-[collapsible=icon]:px-1.5"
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
            {sub2apiConnected ? "Sub2API 已连接" : "Sub2API 未连接"}
          </span>
        </div>
        <SidebarMenu>
          <SidebarMenuItem>
            <SidebarMenuButton asChild isActive={activeSection === "/settings"} tooltip="系统设置" className="ops-navigation-link">
              <Link to="/settings" aria-current={activeSection === "/settings" ? "page" : undefined} onClick={() => setOpenMobile(false)}>
                <Settings strokeWidth={1.6} /><span>系统设置</span>
              </Link>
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
