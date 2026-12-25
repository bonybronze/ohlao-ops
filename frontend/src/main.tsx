import { lazy, StrictMode, Suspense, type ComponentType } from 'react'
import { createRoot } from 'react-dom/client'
import { BrowserRouter, HashRouter, Navigate, Route, Routes, useLocation } from 'react-router-dom'
import '@/app/fonts.css'
import { ThemeProvider } from '@/components/theme-provider'
import { AuthProvider } from '@/lib/auth-context'
import { RefreshProvider } from '@/lib/refresh-context'
import { OpsWorkspaceProvider } from '@/lib/ops-workspace-context'
import { AddChannelProvider } from '@/lib/add-channel-context'
import { AddOwnedSiteProvider } from '@/lib/add-owned-site-context'
import { AuthGate } from '@/components/auth/auth-gate'
import { AppShell } from '@/components/app-shell'
import { WorkspaceErrorBoundary } from '@/components/error-boundary'
import { PageLoading } from '@/components/ui/state-feedback'
import { Toaster } from '@/components/ui/sonner'
import { TooltipProvider } from '@/components/ui/tooltip'
import { getRouterBasename } from '@/lib/base-path'
import '@/app/globals.css'
import { initBaseSurface } from '@/lib/base-surface-preference'

initBaseSurface()

// 液态玻璃高光跟随：全局委托 pointermove 写 --ops-mx/--ops-my 到命中的发光层（rAF 取最新坐标，滚动中自动跳过防重排）
if (typeof window !== 'undefined' && window.matchMedia('(hover: hover) and (prefers-reduced-motion: no-preference)').matches) {
  const GLOW_SELECTOR =
    ".ops-login-card,.ops-login-feature,.ops-chart-detail,[data-slot='sidebar-inner'],.ops-workspace-header,.ops-sidebar-dock,[data-slot='button']"
  let raf = 0
  let latestEvent: PointerEvent | null = null
  const flushGlow = () => {
    raf = 0
    const ev = latestEvent
    latestEvent = null
    if (!ev || document.documentElement.dataset.opsScrolling === 'true') return
    let node: Element | null =
      ev.target instanceof Element ? ev.target : (ev.target as Node | null)?.parentElement ?? null
    let depth = 0
    while (node && depth < 3) {
      const hit: HTMLElement | null = node.closest(GLOW_SELECTOR)
      if (!hit) break
      const r = hit.getBoundingClientRect()
      if (r.width > 0 && r.height > 0) {
        hit.style.setProperty('--ops-mx', `${Math.round(ev.clientX - r.left)}px`)
        hit.style.setProperty('--ops-my', `${Math.round(ev.clientY - r.top)}px`)
      }
      node = hit.parentElement
      depth += 1
    }
  }
  window.addEventListener(
    'pointermove',
    (e) => {
      if (document.documentElement.dataset.opsScrolling === 'true') return
      latestEvent = e
      if (!raf) raf = requestAnimationFrame(flushGlow)
    },
    { passive: true },
  )
}

const DashboardPage = lazy(() => import('@/app/page'))
const AutopilotPage = lazy(() => import('@/app/autopilot-page'))
const RealModelPricingPage = lazy(() => import('@/app/real-model-pricing-page'))
const ChannelsPage = lazy(() => import('@/app/channels-page'))
const ChannelKeysPage = lazy(() => import('@/app/channel-keys-page'))
const KeyHubPage = lazy(() => import('@/app/key-hub-page'))
const OverviewPage = lazy(() => import('@/app/overview-page'))
const AnalysisPage = lazy(() => import('@/app/analysis-page'))
const LedgerHistoryPage = lazy(() => import('@/app/ledger-history-page'))
const GroupStatusPage = lazy(() => import('@/app/group-status-page'))
const AccountPoolsPage = lazy(() => import('@/app/account-pools-page'))
const RuntimePage = lazy(() => import('@/app/runtime-page'))
const RuntimeAlertsPage = lazy(() => import('@/app/runtime-alerts-page'))
const SchedulerPage = lazy(() => import('@/app/scheduler-page'))
const SecurityPage = lazy(() => import('@/app/security-page'))
const SettingsPage = lazy(() => import('@/app/settings-page'))
const RechargeLedgerPage = lazy(() => import('@/app/recharge-ledger-page'))
const RechargeEventsPage = lazy(() => import('@/app/recharge-events-page'))
const SubscriptionLedgerPage = lazy(() => import('@/app/subscription-ledger-page'))
const AnalysisChannelsPage = lazy(() => import('@/app/analysis-channels-page'))
const ModelPlazaPage = lazy(() => import('@/app/model-plaza-page'))

const routerBase = getRouterBasename()
const isDemoMode = import.meta.env.VITE_DEMO_MODE === 'true'

function lazyPage(Component: ComponentType) {
  return (
    <Suspense fallback={<PageLoading />}>
      <Component />
    </Suspense>
  )
}

function OperationsRedirect() {
  const location = useLocation()
  const tab = new URLSearchParams(location.search).get('tab')
  return <Navigate to={tab === 'channels' ? '/channels' : '/scheduler?tab=rates'} replace />
}

function RatesRedirect() {
  const location = useLocation()
  const params = new URLSearchParams(location.search)
  params.set('tab', 'rates')
  return <Navigate to={`/scheduler?${params.toString()}`} replace />
}

createRoot(document.getElementById('root')!).render(
  <StrictMode>
    <ThemeProvider attribute="class" defaultTheme="light" enableSystem disableTransitionOnChange>
      <TooltipProvider delayDuration={150}>
        <AuthProvider>
        <AuthGate>
          <RefreshProvider>
            <OpsWorkspaceProvider>
              {isDemoMode ? (
                <HashRouter>
                  <AddOwnedSiteProvider>
                    <AddChannelProvider>
                      <WorkspaceErrorBoundary>
                        <Routes>
                          <Route element={<AppShell />}>
                            <Route index element={lazyPage(DashboardPage)} />
                            <Route path="autopilot" element={lazyPage(AutopilotPage)} />
                            <Route path="runtime" element={lazyPage(RuntimePage)} />
                            <Route path="runtime/alerts" element={lazyPage(RuntimeAlertsPage)} />
                            <Route path="scheduler" element={lazyPage(SchedulerPage)} />
                            <Route path="security" element={lazyPage(SecurityPage)} />
                            <Route path="rates" element={<RatesRedirect />} />
                            <Route path="rates/pricing" element={<Navigate to="/channels/pricing" replace />} />
                            <Route path="rates/auto-pricing" element={<Navigate to="/autopilot?focus=auto-pricing" replace />} />
                            <Route path="channels" element={lazyPage(ChannelsPage)} />
                            <Route path="channels/key-hub" element={lazyPage(KeyHubPage)} />
                            <Route path="channels/keys" element={lazyPage(ChannelKeysPage)} />
                            <Route path="channels/pricing" element={lazyPage(RealModelPricingPage)} />
                            <Route path="channels/models" element={lazyPage(ModelPlazaPage)} />
                            <Route path="operations" element={<OperationsRedirect />} />
                            <Route path="pools" element={lazyPage(AccountPoolsPage)} />
                            <Route path="status" element={lazyPage(GroupStatusPage)} />
                            <Route path="proxy-pools" element={<Navigate to="/settings?tab=proxy-pools" replace />} />
                            <Route path="overview" element={lazyPage(OverviewPage)} />
                            <Route path="analysis" element={lazyPage(AnalysisPage)} />
                            <Route path="analysis/channels" element={lazyPage(AnalysisChannelsPage)} />
                            <Route path="ledger" element={lazyPage(LedgerHistoryPage)} />
                            <Route path="ledger/today" element={lazyPage(AnalysisPage)} />
                            <Route path="ledger/usage" element={<Navigate to="/ledger" replace />} />
                            <Route path="ledger/subscriptions" element={lazyPage(SubscriptionLedgerPage)} />
                            <Route path="ledger/recharges" element={lazyPage(RechargeLedgerPage)} />
                            <Route path="ledger/recharges/events" element={lazyPage(RechargeEventsPage)} />
                            <Route path="ledger/reconcile" element={<Navigate to="/ledger" replace />} />
                            <Route path="captcha" element={<Navigate to="/settings?tab=captcha" replace />} />
                            <Route path="notifications" element={<Navigate to="/settings?tab=notifications&scope=routes" replace />} />
                            <Route path="settings" element={lazyPage(SettingsPage)} />
                            <Route path="*" element={<Navigate to="/" replace />} />
                          </Route>
                        </Routes>
                      </WorkspaceErrorBoundary>
                    </AddChannelProvider>
                  </AddOwnedSiteProvider>
                </HashRouter>
              ) : (
                <BrowserRouter basename={routerBase}>
                  <AddOwnedSiteProvider>
                    <AddChannelProvider>
                      <WorkspaceErrorBoundary>
                        <Routes>
                          <Route element={<AppShell />}>
                            <Route index element={lazyPage(DashboardPage)} />
                            <Route path="autopilot" element={lazyPage(AutopilotPage)} />
                            <Route path="runtime" element={lazyPage(RuntimePage)} />
                            <Route path="runtime/alerts" element={lazyPage(RuntimeAlertsPage)} />
                            <Route path="scheduler" element={lazyPage(SchedulerPage)} />
                            <Route path="security" element={lazyPage(SecurityPage)} />
                            <Route path="rates" element={<RatesRedirect />} />
                            <Route path="rates/pricing" element={<Navigate to="/channels/pricing" replace />} />
                            <Route path="rates/auto-pricing" element={<Navigate to="/autopilot?focus=auto-pricing" replace />} />
                            <Route path="channels" element={lazyPage(ChannelsPage)} />
                            <Route path="channels/key-hub" element={lazyPage(KeyHubPage)} />
                            <Route path="channels/keys" element={lazyPage(ChannelKeysPage)} />
                            <Route path="channels/pricing" element={lazyPage(RealModelPricingPage)} />
                            <Route path="channels/models" element={lazyPage(ModelPlazaPage)} />
                            <Route path="operations" element={<OperationsRedirect />} />
                            <Route path="pools" element={lazyPage(AccountPoolsPage)} />
                            <Route path="status" element={lazyPage(GroupStatusPage)} />
                            <Route path="proxy-pools" element={<Navigate to="/settings?tab=proxy-pools" replace />} />
                            <Route path="overview" element={lazyPage(OverviewPage)} />
                            <Route path="analysis" element={lazyPage(AnalysisPage)} />
                            <Route path="analysis/channels" element={lazyPage(AnalysisChannelsPage)} />
                            <Route path="ledger" element={lazyPage(LedgerHistoryPage)} />
                            <Route path="ledger/today" element={lazyPage(AnalysisPage)} />
                            <Route path="ledger/usage" element={<Navigate to="/ledger" replace />} />
                            <Route path="ledger/subscriptions" element={lazyPage(SubscriptionLedgerPage)} />
                            <Route path="ledger/recharges" element={lazyPage(RechargeLedgerPage)} />
                            <Route path="ledger/recharges/events" element={lazyPage(RechargeEventsPage)} />
                            <Route path="ledger/reconcile" element={<Navigate to="/ledger" replace />} />
                            <Route path="captcha" element={<Navigate to="/settings?tab=captcha" replace />} />
                            <Route path="notifications" element={<Navigate to="/settings?tab=notifications&scope=routes" replace />} />
                            <Route path="settings" element={lazyPage(SettingsPage)} />
                            <Route path="*" element={<Navigate to="/" replace />} />
                          </Route>
                        </Routes>
                      </WorkspaceErrorBoundary>
                    </AddChannelProvider>
                  </AddOwnedSiteProvider>
                </BrowserRouter>
              )}
            </OpsWorkspaceProvider>
          </RefreshProvider>
          <Toaster richColors closeButton />
        </AuthGate>
      </AuthProvider>
      </TooltipProvider>
    </ThemeProvider>
  </StrictMode>,
)
