"use client"

import { createScrollRestoration } from "@ai-design-system/effects"
import { Outlet, useLocation } from "react-router-dom"
import { useEffect, useRef, useState, type CSSProperties } from "react"
import { ArrowUp } from "lucide-react"
import { WorkspaceErrorBoundary } from "@/components/error-boundary"
import { MonitorHeader } from "@/components/monitor/monitor-header"
import { CommandPalette } from "@/components/command-palette"
import { KeyboardNavigationLayer } from "@/components/keyboard-navigation-layer"
import { NetworkStatusBanner } from "@/components/network-status-banner"
import { ShortcutHelpDialog } from "@/components/shortcut-help-dialog"
import { Button } from "@/components/ui/button"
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
  const scrollRestorerRef = useRef<ReturnType<typeof createScrollRestoration> | null>(null)
  const prevPathRef = useRef(location.pathname)
  const frameless = isFramelessDesktopWindow()
  const [maximized, setMaximized] = useState(false)
  const [scrolled, setScrolled] = useState(false)
  const [showBackToTop, setShowBackToTop] = useState(false)

  if (!scrollRestorerRef.current) {
    scrollRestorerRef.current = createScrollRestoration({ storageKey: "ohlao-ops:scroll:v1" })
  }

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
    const restorer = scrollRestorerRef.current
    if (!el) return
    if (prevPathRef.current !== location.pathname) {
      restorer?.save(prevPathRef.current, el)
      prevPathRef.current = location.pathname
    }
    const restored = restorer?.restore(location.pathname, el) ?? false
    if (!restored && el.scrollTop > 0) {
      el.scrollTo({ top: 0, behavior: "instant" })
    }
    const top = el.scrollTop || 0
    setScrolled(top > 8)
    setShowBackToTop(top > 420)
  }, [location.pathname])

  useEffect(() => {
    const el = contentRef.current
    if (!el) return
    let rafId = 0
    const syncScroll = () => {
      rafId = 0
      const top = el.scrollTop || 0
      setScrolled(top > 8)
      setShowBackToTop(top > 420)
      scrollRestorerRef.current?.save(prevPathRef.current, el)
    }
    const onScroll = () => {
      if (!rafId) rafId = requestAnimationFrame(syncScroll)
    }
    syncScroll()
    el.addEventListener("scroll", onScroll, { passive: true })
    return () => {
      if (rafId) cancelAnimationFrame(rafId)
      el.removeEventListener("scroll", onScroll)
    }
  }, [])

  function scrollToTop() {
    const el = contentRef.current
    if (!el) return
    const reduce = window.matchMedia?.("(prefers-reduced-motion: reduce)")?.matches
    el.scrollTo({ top: 0, behavior: reduce ? "auto" : "smooth" })
  }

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
      <KeyboardNavigationLayer />
      <ShortcutHelpDialog />
      <div className="relative flex min-h-0 min-w-0 flex-1 flex-col">
        <MonitorHeader scrolled={scrolled} />
        <NetworkStatusBanner />
        <div ref={contentRef} className="ops-workspace-scroll min-h-0 flex-1 overflow-auto" data-slot="workspace-scroll">
          <main id="workspace-content" tabIndex={-1} className="@container flex w-full flex-col px-3 pb-[calc(4rem+env(safe-area-inset-bottom,0px))] pt-3 outline-none sm:px-4 sm:pt-3.5">
            <div className="flex min-h-0 flex-1 flex-col gap-[var(--ops-shell-gap,1rem)]">
              <WorkspaceErrorBoundary key={location.pathname}>
                <div key={location.pathname} className="ops-page-transition flex min-h-0 flex-1 flex-col">
                  <Outlet />
                </div>
              </WorkspaceErrorBoundary>
            </div>
          </main>
        </div>
        {showBackToTop ? (
          <Button
            type="button"
            variant="outline"
            size="icon"
            onClick={scrollToTop}
            aria-label="回到顶部"
            title="回到顶部"
            className="ops-surface fixed right-3.5 bottom-[calc(1rem+env(safe-area-inset-bottom,0px))] z-20 size-9 rounded-full border-border/80 bg-card/90 shadow-md backdrop-blur-xs animate-in fade-in-0 zoom-in-95 duration-150 sm:right-5"
          >
            <ArrowUp className="size-4 text-brand" aria-hidden="true" />
          </Button>
        ) : null}
      </div>
    </SidebarProvider>
  )
}
