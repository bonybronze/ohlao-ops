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

const BTT_RING_RADIUS = 19
const BTT_RING_CIRCUMFERENCE = Number((2 * Math.PI * BTT_RING_RADIUS).toFixed(2))

export function AppShell() {
  const location = useLocation()
  const { selectedInstanceID, isMainInstance, showOverview } = useOpsWorkspace()
  const available = workspaceRouteAvailable(location.pathname, isMainInstance, showOverview)
  const contentRef = useRef<HTMLDivElement>(null)
  const backToTopProgressRef = useRef<SVGCircleElement>(null)
  const launchTimerRef = useRef(0)
  const scrollRestorerRef = useRef<ReturnType<typeof createScrollRestoration> | null>(null)
  const prevPathRef = useRef(location.pathname)
  const [scrolled, setScrolled] = useState(false)
  const [showBackToTop, setShowBackToTop] = useState(false)
  const [launchingBackToTop, setLaunchingBackToTop] = useState(false)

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
    let lastDashOffset = BTT_RING_CIRCUMFERENCE

    const syncScroll = () => {
      rafId = 0
      const top = el.scrollTop || 0
      const max = Math.max(0, el.scrollHeight - el.clientHeight)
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
      if (backToTopProgressRef.current) {
        const ratio = max > 0 ? Math.min(1, Math.max(0, top / max)) : 0
        const nextOffset = Number((BTT_RING_CIRCUMFERENCE * (1 - ratio)).toFixed(2))
        if (nextOffset !== lastDashOffset) {
          lastDashOffset = nextOffset
          backToTopProgressRef.current.style.strokeDashoffset = String(nextOffset)
        }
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
      if (launchTimerRef.current) window.clearTimeout(launchTimerRef.current)
      delete document.documentElement.dataset.opsScrolling
      scrollRestorerRef.current?.save(prevPathRef.current, el)
      el.removeEventListener("scroll", onScroll, { capture: true })
    }
  }, [])

  function scrollToTop() {
    const el = contentRef.current
    if (!el) return
    const reduce = window.matchMedia?.("(prefers-reduced-motion: reduce)")?.matches
    if (!reduce) {
      setLaunchingBackToTop(true)
      if (launchTimerRef.current) window.clearTimeout(launchTimerRef.current)
      launchTimerRef.current = window.setTimeout(() => {
        launchTimerRef.current = 0
        setLaunchingBackToTop(false)
      }, 460)
    }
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
        {/* 锚定内容区右下：absolute 相对内容列（relative），常驻以承接进出场弹簧动效与滚动进度环 */}
        <div className="pointer-events-none absolute right-5 bottom-[calc(5.25rem+env(safe-area-inset-bottom,0px))] z-30 md:bottom-[calc(1.25rem+env(safe-area-inset-bottom,0px))]">
          <Button
            type="button"
            variant="outline"
            size="icon"
            data-ui-shape="circle"
            data-visible={showBackToTop ? "true" : undefined}
            data-launching={launchingBackToTop ? "true" : undefined}
            aria-hidden={!showBackToTop || undefined}
            tabIndex={showBackToTop ? 0 : -1}
            onClick={scrollToTop}
            aria-label="回到顶部"
            title="回到顶部"
            className="ops-surface ops-back-to-top ui-circle relative size-10 rounded-full p-0 shadow-lg backdrop-blur-md"
          >
            <svg className="ops-btt-ring" viewBox="0 0 44 44" aria-hidden="true">
              <circle className="ops-btt-track" cx="22" cy="22" r={BTT_RING_RADIUS} />
              <circle
                ref={backToTopProgressRef}
                className="ops-btt-progress"
                cx="22"
                cy="22"
                r={BTT_RING_RADIUS}
                strokeDasharray={BTT_RING_CIRCUMFERENCE}
                strokeDashoffset={BTT_RING_CIRCUMFERENCE}
              />
            </svg>
            <span className="ops-btt-arrows" aria-hidden="true">
              <ArrowUp className="ops-btt-icon size-4" />
              <ArrowUp className="ops-btt-icon ops-btt-icon-relay size-4" />
            </span>
          </Button>
        </div>
        <MobileKineticBottomNav />
      </div>
    </SidebarProvider>
  )
}
