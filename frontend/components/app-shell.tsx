"use client"

import { Outlet, useLocation } from "react-router-dom"
import { useLayoutEffect, useRef, type CSSProperties } from "react"
import { MonitorHeader } from "@/components/monitor/monitor-header"
import { CommandPalette } from "@/components/command-palette"
import { SidebarProvider } from "@/components/ui/sidebar"
import { WorkspaceSidebar } from "@/components/workspace-sidebar"

export function AppShell() {
  const location = useLocation()
  const contentRef = useRef<HTMLDivElement>(null)

  useLayoutEffect(() => {
    contentRef.current?.scrollTo({ top: 0, behavior: "instant" })
  }, [location.pathname])

  return (
    <SidebarProvider
      className="ops-shell h-svh overflow-hidden bg-background text-foreground antialiased"
      style={{ "--sidebar-width": "14rem" } as CSSProperties}
    >
      <WorkspaceSidebar />
      <CommandPalette />
      <div className="flex min-h-0 min-w-0 flex-1 flex-col">
        <MonitorHeader />
        <div ref={contentRef} className="ops-workspace-scroll min-h-0 flex-1 overflow-auto" data-slot="workspace-scroll">
          <main id="workspace-content" tabIndex={-1} className="@container mx-auto flex w-full max-w-360 flex-col px-3 pb-6 pt-3 outline-none sm:px-4 sm:pt-4">
            <div key={location.pathname} className="ops-page-transition flex min-h-0 flex-1 flex-col gap-[var(--ops-shell-gap,0.75rem)]">
              <Outlet />
            </div>
          </main>
        </div>
      </div>
    </SidebarProvider>
  )
}
