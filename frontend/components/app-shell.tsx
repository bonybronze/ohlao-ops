import { createScrollRestoration } from "@ai-design-system/effects"
import { useOpsWorkspace } from "@/lib/ops-workspace-context"
import { workspaceRouteAvailable } from "@/lib/ops-navigation"
import { Navigate, Outlet, useLocation } from "react-router-dom"
import { useEffect, useRef, useState, type CSSProperties } from "react"
import { ArrowUp } from "lucide-react"
import { WorkspaceErrorBoundary } from "@/components/error-boundary"
import { MonitorHeader } from "@/components/shell/monitor-header"
import { CommandPalette } from "@/components/command-palette"
import { KeyboardNavigationLayer } from "@/components/keyboard-navigation-layer"
import { NetworkStatusBanner } from "@/components/network-status-banner"
import { ShortcutHelpDialog } from "@/components/shortcut-help-dialog"
import { Button } from "@/components/ui/button"
import { SidebarProvider } from "@/components/ui/sidebar"
import { MobileKineticBottomNav } from "@/components/mobile-bottom-nav"
import { WorkspaceSidebar } from "@/components/workspace-sidebar"
import { TopbarPageSlotProvider } from "@/lib/topbar-page-slot-context"

export function AppShell() {
  const location = useLocation()
  const { selectedInstanceID, isMainInstance, showOverview } = useOpsWorkspace()
  const available = workspaceRouteAvailable(location.pathname, isMainInstance, showOverview)
  const contentRef = useRef<HTMLDivElement>(null)
  const scrollRestorerRef = useRef<ReturnType<typeof createScrollRestoration> | null>(null)
  const prevPathRef = useRef(location.pathname)
  const [scrolled, setScrolled] = useState(false)
  const [showBackToTop, setShowBackToTop] = useState(false)

  if (!scrollRestorerRef.current) {
    scrollRestorerRef.current = createScrollRestoration({ storageKey: "ohlao-ops:scroll:v1" })
  }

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
    setShowBackToTop(top > 560)
  }, [location.pathname])

  useEffect(() => {
    const el = contentRef.current
    if (!el) return
    let rafId = 0
    let saveTimer = 0
    let scrollingTimer = 0
    let prevScrolled = false
    let prevBackToTop = false

    const syncScroll = () => {
      rafId = 0
      const top = el.scrollTop || 0
      const nextScrolled = top > 8
      const nextBackToTop = top > 560
      if (nextScrolled !== prevScrolled) {
        prevScrolled = nextScrolled
        setScrolled(nextScrolled)
      }
      if (nextBackToTop !== prevBackToTop) {
        prevBackToTop = nextBackToTop
        setShowBackToTop(nextBackToTop)
      }
    }

    const onScroll = (event: Event) => {
      if (document.documentElement.dataset.opsScrolling !== "true") {
        document.documentElement.dataset.opsScrolling = "true"
      }
      if (scrollingTimer) window.clearTimeout(scrollingTimer)
      scrollingTimer = window.setTimeout(() => {
        scrollingTimer = 0
        delete document.documentElement.dataset.opsScrolling
      }, 260)
      if (event.target !== el) return
      if (saveTimer) window.clearTimeout(saveTimer)
      saveTimer = window.setTimeout(() => {
        saveTimer = 0
        scrollRestorerRef.current?.save(prevPathRef.current, el)
      }, 180)
      if (!rafId) rafId = requestAnimationFrame(syncScroll)
    }

    syncScroll()
    el.addEventListener("scroll", onScroll, { capture: true, passive: true })
    return () => {
      if (rafId) cancelAnimationFrame(rafId)
      if (saveTimer) window.clearTimeout(saveTimer)
      if (scrollingTimer) window.clearTimeout(scrollingTimer)
      delete document.documentElement.dataset.opsScrolling
      scrollRestorerRef.current?.save(prevPathRef.current, el)
      el.removeEventListener("scroll", onScroll, { capture: true })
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
      className="ops-shell ui-viewport-dvh h-dvh overflow-hidden bg-background text-foreground antialiased"
      style={{ "--sidebar-width": "14rem" } as CSSProperties}
    >
      <a
        href="#workspace-content"
        className="sr-only focus:not-sr-only focus:fixed focus:top-3 focus:left-3 focus:z-[70] focus:rounded-lg focus:border focus:border-ring focus:bg-background focus:px-3 focus:py-2 focus:text-xs focus:font-medium focus:text-foreground focus:shadow-lg"
      >
        跳到主内容
      </a>
      <WorkspaceSidebar />
      <CommandPalette />
      <KeyboardNavigationLayer />
      <ShortcutHelpDialog />
      <div className="relative flex min-h-0 min-w-0 flex-1 flex-col">
        <TopbarPageSlotProvider>
          <MonitorHeader key={selectedInstanceID} scrolled={scrolled} />
          <NetworkStatusBanner />
          <div ref={contentRef} className="ops-workspace-scroll min-h-0 flex-1 overflow-auto" data-slot="workspace-scroll">
            <main id="workspace-content" tabIndex={-1} className="@container flex w-full flex-col px-4 pb-[calc(5.5rem+env(safe-area-inset-bottom,0px))] pt-4 outline-none sm:px-5 sm:pt-4 md:pb-[calc(4rem+env(safe-area-inset-bottom,0px))]">
              <div className="flex min-h-0 flex-1 flex-col gap-[var(--ops-shell-gap,1rem)]">
                <WorkspaceErrorBoundary key={`${selectedInstanceID}:${location.pathname}`}>
                  <div key={location.pathname} className="ops-page-transition flex min-h-0 flex-1 flex-col">
                    {selectedInstanceID === "pending" ? <p role="status">正在读取主站配置…</p> : available ? <Outlet /> : <Navigate to="/" replace />}
                  </div>
                </WorkspaceErrorBoundary>
              </div>
            </main>
          </div>
        </TopbarPageSlotProvider>
        {showBackToTop ? (
          /* 锚定内容区右下：absolute 相对内容列（relative），不用 fixed——
             Button/GlassButton 基类带 relative，会覆盖 fixed 使按钮留在流内贴侧栏。 */
          <div className="absolute right-5 bottom-[calc(5.25rem+env(safe-area-inset-bottom,0px))] z-30 md:bottom-[calc(1.25rem+env(safe-area-inset-bottom,0px))]">
              <Button
                type="button"
                variant="outline"
                size="icon"
                onClick={scrollToTop}
                aria-label="回到顶部"
                title="回到顶部"
                className="ops-surface ops-back-to-top size-10 rounded-full shadow-lg backdrop-blur-md animate-in fade-in-0 zoom-in-95 duration-[var(--ops-dur-fast)]"
              >
                <ArrowUp className="size-4.5" aria-hidden="true" />
              </Button>
          </div>
        ) : null}
        <MobileKineticBottomNav />
      </div>
    </SidebarProvider>
  )
}
