"use client"

import { Outlet, useLocation } from "react-router-dom"
import { useEffect, useRef, useState, type CSSProperties } from "react"
import { WorkspaceErrorBoundary } from "@/components/error-boundary"
import { MonitorHeader } from "@/components/monitor/monitor-header"
import { CommandPalette } from "@/components/command-palette"
import { SidebarProvider } from "@/components/ui/sidebar"
import { WorkspaceSidebar } from "@/components/workspace-sidebar"
import {
  type DesktopResizeEdge,
  isDesktopWindowMaximized,
  isFramelessDesktopWindow,
  startDesktopWindowResize,
} from "@/lib/desktop-window"

const FRAMELESS_RESIZE_HANDLES: Array<{ edge: DesktopResizeEdge; className: string }> = [
  { edge: "n", className: "inset-x-2 top-0 h-[5px] cursor-n-resize" },
  { edge: "s", className: "inset-x-2 bottom-0 h-[5px] cursor-s-resize" },
  { edge: "w", className: "inset-y-2 left-0 w-[5px] cursor-w-resize" },
  { edge: "e", className: "inset-y-2 right-0 w-[5px] cursor-e-resize" },
  { edge: "nw", className: "top-0 left-0 size-2 cursor-nwse-resize" },
  { edge: "ne", className: "top-0 right-0 size-2 cursor-nesw-resize" },
  { edge: "sw", className: "bottom-0 left-0 size-2 cursor-nesw-resize" },
  { edge: "se", className: "bottom-0 right-0 size-2 cursor-nwse-resize" },
]

export function AppShell() {
  const location = useLocation()
  const contentRef = useRef<HTMLDivElement>(null)
  const frameless = isFramelessDesktopWindow()
  const [maximized, setMaximized] = useState(false)

  useEffect(() => {
    if (!frameless) return
    let active = true
    const syncMax = () => {
      void isDesktopWindowMaximized().then((next) => {
        if (active) setMaximized(next)
      })
    }
    syncMax()
    window.addEventListener("resize", syncMax)
    return () => {
      active = false
      window.removeEventListener("resize", syncMax)
    }
  }, [frameless])

  useEffect(() => {
    const el = contentRef.current
    if (el && el.scrollTop > 0) {
      el.scrollTo({ top: 0, behavior: "instant" })
    }
  }, [location.pathname])

  return (
    <SidebarProvider
      data-frameless={frameless ? "true" : undefined}
      className="ops-shell ui-viewport-dvh h-dvh overflow-hidden bg-background text-foreground antialiased"
      style={{ "--sidebar-width": "14rem" } as CSSProperties}
    >
      <a
        href="#workspace-content"
        className="sr-only focus:not-sr-only focus:fixed focus:top-3 focus:left-3 focus:z-[70] focus:rounded-lg focus:border focus:border-ring focus:bg-background focus:px-3 focus:py-2 focus:text-xs focus:font-medium focus:text-foreground focus:shadow-lg"
      >
        跳到主内容
      </a>
      {frameless && !maximized
        ? FRAMELESS_RESIZE_HANDLES.map((handle) => (
            <div
              key={handle.edge}
              aria-hidden="true"
              className={`fixed z-50 select-none ${handle.className}`}
              onMouseDown={(event) => {
                if (event.button !== 0) return
                event.preventDefault()
                startDesktopWindowResize(handle.edge)
              }}
            />
          ))
        : null}
      <WorkspaceSidebar />
      <CommandPalette />
      <div className="flex min-h-0 min-w-0 flex-1 flex-col">
        <MonitorHeader />
        <div ref={contentRef} className="ops-workspace-scroll min-h-0 flex-1 overflow-auto" data-slot="workspace-scroll">
          <main id="workspace-content" tabIndex={-1} className="@container mx-auto flex w-full max-w-[1600px] flex-col px-2.5 pb-[calc(1rem+env(safe-area-inset-bottom,0px))] pt-2.5 outline-none sm:px-3.5 sm:pt-3">
            <div className="flex min-h-0 flex-1 flex-col gap-[var(--ops-shell-gap,0.75rem)]">
              <WorkspaceErrorBoundary key={location.pathname}>
                <Outlet />
              </WorkspaceErrorBoundary>
            </div>
          </main>
        </div>
      </div>
    </SidebarProvider>
  )
}
