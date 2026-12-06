import { lazy, StrictMode, Suspense, type ComponentType } from 'react'
import { createRoot } from 'react-dom/client'
import { BrowserRouter, Navigate, Route, Routes, useLocation } from 'react-router-dom'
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
import { Skeleton } from '@/components/ui/skeleton'
import { Toaster } from '@/components/ui/sonner'
import { TooltipProvider } from '@/components/ui/tooltip'
import { getRouterBasename } from '@/lib/base-path'
import '@/app/globals.css'

const DashboardPage = lazy(() => import('@/app/page'))
const RatesPage = lazy(() => import('@/app/rates-page'))
const RealModelPricingPage = lazy(() => import('@/app/real-model-pricing-page'))
const AutoPricingPage = lazy(() => import('@/app/auto-pricing-page'))
const ChannelsPage = lazy(() => import('@/app/channels-page'))
const ChannelKeysPage = lazy(() => import('@/app/channel-keys-page'))
const AnalysisPage = lazy(() => import('@/app/analysis-page'))
const LedgerHistoryPage = lazy(() => import('@/app/ledger-history-page'))
const GroupStatusPage = lazy(() => import('@/app/group-status-page'))
const AccountPoolsPage = lazy(() => import('@/app/account-pools-page'))
const ProxyPoolsPage = lazy(() => import('@/app/proxy-pools-page'))
const RuntimePage = lazy(() => import('@/app/runtime-page'))
const RuntimeAlertsPage = lazy(() => import('@/app/runtime-alerts-page'))
const SchedulerPage = lazy(() => import('@/app/scheduler-page'))
const SecurityPage = lazy(() => import('@/app/security-page'))
const SettingsPage = lazy(() => import('@/app/settings-page'))
const RechargeLedgerPage = lazy(() => import('@/app/recharge-ledger-page'))
const RechargeEventsPage = lazy(() => import('@/app/recharge-events-page'))
const SubscriptionLedgerPage = lazy(() => import('@/app/subscription-ledger-page'))
const AnalysisChannelsPage = lazy(() => import('@/app/analysis-channels-page'))

const routerBase = getRouterBasename()

function PageLoading() {
  return (
    <div role="status" aria-live="polite" className="space-y-3">
      <span className="sr-only">加载页面中...</span>
      <div className="ops-surface flex items-center justify-between gap-3 rounded-xl border px-3 py-2.5">
        <Skeleton className="h-4 w-40" />
        <Skeleton className="h-7 w-28 rounded-lg" />
      </div>
      <div className="grid grid-cols-2 gap-2.5 sm:grid-cols-4">
        <Skeleton className="h-20 rounded-xl" />
        <Skeleton className="h-20 rounded-xl" />
        <Skeleton className="h-20 rounded-xl" />
        <Skeleton className="h-20 rounded-xl" />
      </div>
      <div className="grid gap-3 xl:grid-cols-2">
        <Skeleton className="h-56 rounded-xl" />
        <Skeleton className="h-56 rounded-xl" />
      </div>
    </div>
  )
}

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
  return <Navigate to={tab === 'channels' ? '/channels' : '/rates'} replace />
}

createRoot(document.getElementById('root')!).render(
  <StrictMode>
    <ThemeProvider attribute="class" defaultTheme="light" enableSystem disableTransitionOnChange>
      <TooltipProvider delayDuration={150}>
        <AuthProvider>
        <AuthGate>
          <RefreshProvider>
            <OpsWorkspaceProvider>
              <BrowserRouter basename={routerBase}>
                <AddOwnedSiteProvider>
                  <AddChannelProvider>
                    <WorkspaceErrorBoundary>
                      <Routes>
                        <Route element={<AppShell />}>
                          <Route index element={lazyPage(DashboardPage)} />
                          <Route path="runtime" element={lazyPage(RuntimePage)} />
                          <Route path="runtime/alerts" element={lazyPage(RuntimeAlertsPage)} />
                          <Route path="scheduler" element={lazyPage(SchedulerPage)} />
                          <Route path="security" element={lazyPage(SecurityPage)} />
                          <Route path="rates" element={lazyPage(RatesPage)} />
                          <Route path="rates/pricing" element={<Navigate to="/channels/pricing" replace />} />
                          <Route path="rates/auto-pricing" element={lazyPage(AutoPricingPage)} />
                          <Route path="channels" element={lazyPage(ChannelsPage)} />
                          <Route path="channels/keys" element={lazyPage(ChannelKeysPage)} />
                          <Route path="channels/pricing" element={lazyPage(RealModelPricingPage)} />
                          <Route path="operations" element={<OperationsRedirect />} />
                          <Route path="pools" element={lazyPage(AccountPoolsPage)} />
                          <Route path="status" element={lazyPage(GroupStatusPage)} />
                          <Route path="proxy-pools" element={lazyPage(ProxyPoolsPage)} />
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
                        </Route>
                      </Routes>
                    </WorkspaceErrorBoundary>
                  </AddChannelProvider>
                </AddOwnedSiteProvider>
              </BrowserRouter>
            </OpsWorkspaceProvider>
          </RefreshProvider>
          <Toaster richColors closeButton position="top-right" />
        </AuthGate>
      </AuthProvider>
      </TooltipProvider>
    </ThemeProvider>
  </StrictMode>,
)
