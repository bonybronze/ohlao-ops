import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { MemoryRouter, Route, Routes } from 'react-router-dom'
import { beforeAll, beforeEach, describe, expect, it, vi } from 'vitest'
import { TooltipProvider } from '@/components/ui/tooltip'
import { LoginPage } from '@/components/auth/login-page'
import AccountPoolsPage from '@/app/account-pools-page'
import GroupStatusPage from '@/app/group-status-page'
import SchedulerPage from '@/app/scheduler-page'
import { ChannelCards } from '@/components/monitor/channel-cards'

const mockApiFetch = vi.fn()
const mockRefresh = vi.fn()
const mockLogin = vi.fn()
let mockIsMainInstance = true
let mockSub2Connected = true

beforeAll(() => {
  globalThis.ResizeObserver = class ResizeObserver {
    observe() {}
    unobserve() {}
    disconnect() {}
  }
})

vi.mock('@/lib/api', () => ({
  REMEMBERED_USERNAME_KEY: 'uh_remembered_username',
  apiFetch: (...args: unknown[]) => mockApiFetch(...args),
}))

vi.mock('@/lib/auth-context', () => ({
  useAuth: () => ({
    login: mockLogin,
    username: 'admin',
    authDisabled: false,
    logout: vi.fn(),
  }),
}))

vi.mock('@/lib/refresh-context', () => ({
  useTriggerRefresh: () => mockRefresh,
}))

vi.mock('@/lib/ops-workspace-context', () => ({
  useOpsWorkspace: () => ({
    selectedInstanceID: mockIsMainInstance ? 'main' : 'site:7',
    isMainInstance: mockIsMainInstance,
    selectInstance: vi.fn(),
  }),
}))

vi.mock('@/lib/add-owned-site-context', () => ({
  openMainInstanceConfigDialog: vi.fn(),
  useOptionalAddOwnedSite: () => ({
    openAddSite: vi.fn(),
    openAddPool: vi.fn(),
    openEditPool: vi.fn(),
    openEditSite: vi.fn(),
  }),
  useAddOwnedSite: () => ({
    openAddSite: vi.fn(),
    openAddPool: vi.fn(),
    openEditPool: vi.fn(),
    openEditSite: vi.fn(),
  }),
}))

vi.mock('@/lib/queries', () => ({
  useAppVersion: () => ({ data: { title: 'OPS' }, loading: false }),
  useChannels: () => ({
    data: [
      {
        id: 1,
        name: '合法渠道',
        type: 'sub2api',
        site_url: 'https://valid.example.com',
        auth_mode: 'password',
        monitor_enabled: true,
        balance_threshold: 10,
        last_balance: 50,
        today_cost: 1,
        total_cost: 20,
        sort_order: 1,
        updated_at: '2026-12-04T08:00:00Z',
      },
      {
        id: 2,
        name: '危险链接渠道',
        type: 'newapi',
        site_url: 'javascript:alert(1)',
        auth_mode: 'password',
        monitor_enabled: true,
        balance_threshold: 10,
        last_balance: 30,
        today_cost: 0,
        total_cost: 5,
        sort_order: 2,
        updated_at: '2026-12-04T08:00:00Z',
      },
    ],
    loading: false,
    fetching: false,
    error: null,
  }),
  useChannelRates: () => ({ data: [], loading: false }),
  useRateChanges: () => ({ data: { items: [] }, loading: false }),
  useCaptchaConfigs: () => ({ data: [], loading: false }),
  useProxyPools: () => ({ data: [], loading: false }),
  useSystemCapabilities: () => ({
    data: { sub2api_configured: mockSub2Connected, sub2api_connected: mockSub2Connected, },
    loading: false,
  }),
  useOHLaoGroupStatuses: () => ({
    data: [],
    generatedAt: '2026-12-06T09:00:00Z',
    loading: false,
    fetching: false,
    error: null,
    refetch: vi.fn(),
    forceRefetch: vi.fn().mockResolvedValue(undefined),
    setData: vi.fn(),
  }),
  useOHLaoOfficialTelemetry: () => ({
    data: null,
    loading: false,
    fetching: false,
    error: null,
    refetch: vi.fn(),
    forceRefetch: vi.fn().mockResolvedValue(undefined),
    setData: vi.fn(),
  }),
  useOHLaoAdaptiveDispatch: () => ({ data: null, loading: false, refetch: vi.fn(), setData: vi.fn() }),
  useOHLaoRateGuardStatus: () => ({ data: null, loading: false, fetching: false, error: null, refetch: vi.fn(), forceRefetch: vi.fn() }),
  useOHLaoRateMonitor: () => ({ data: null, loading: false, refreshing: false, error: null, refetch: vi.fn(), forceRefetch: vi.fn(), forceRefetchNow: vi.fn() }),
  useOHLaoAIAdvisor: () => ({ data: null, loading: false, refetch: vi.fn() }),
  useOHLaoRuntimeSnapshot: () => ({
    data: { account_pool: { schedulable: 4, total: 5, cooling: 0, abnormal: 1 } },
    loading: false,
    fetching: false,
    refetch: vi.fn(),
    forceRefetch: vi.fn().mockResolvedValue(undefined),
  }),
  useOHLaoSchedulerAccounts: () => ({ data: { items: [], groups: [], source: { connected: true } }, loading: false, refetch: vi.fn() }),
  useOwnedSites: () => ({
    data: [
      {
        id: 11,
        name: 'CPA 号池甲',
        url: 'https://pool.example.com',
        site_kind: 'cpa',
        site_role: 'account_pool',
        expected_status: 200,
        enabled: true,
        sort_order: 1,
        collector_enabled: false,
        collector_secret_configured: false,
        created_at: '2026-12-04T00:00:00Z',
        updated_at: '2026-12-04T08:00:00Z',
      },
    ],
    loading: false,
    refetch: vi.fn(),
  }),
  useOwnedSiteAccountLedger: () => ({ data: null, loading: false, refetch: vi.fn() }),
}))

describe('Accessibility, safe dialogs, and error resilience', () => {
  beforeEach(() => {
    mockApiFetch.mockReset()
    mockRefresh.mockReset()
    mockLogin.mockReset()
    mockIsMainInstance = true
    mockSub2Connected = true
  })

  it('keeps password visibility toggle keyboard reachable with aria-pressed on LoginPage', () => {
    render(<LoginPage />)
    const passwordInput = screen.getByLabelText('密码') as HTMLInputElement
    const toggleBtn = screen.getByRole('button', { name: '显示密码' })

    expect(toggleBtn).not.toHaveAttribute('tabindex', '-1')
    expect(toggleBtn).toHaveAttribute('aria-pressed', 'false')
    expect(passwordInput.type).toBe('password')

    fireEvent.click(toggleBtn)
    expect(screen.getByRole('button', { name: '隐藏密码' })).toHaveAttribute('aria-pressed', 'true')
    expect(passwordInput.type).toBe('text')
  })

  it('renders native button filters with aria-pressed and uses AlertDialog instead of window.confirm on AccountPoolsPage', async () => {
    const confirmSpy = vi.spyOn(window, 'confirm').mockImplementation(() => true)
    mockApiFetch.mockResolvedValue({})

    try {
      render(
        <MemoryRouter>
          <AccountPoolsPage />
        </MemoryRouter>,
      )

      const allFilter = screen.getByRole('button', { name: /全部 \(1\)/ })
      expect(allFilter).toHaveAttribute('aria-pressed', 'true')

      const cpaFilter = screen.getByRole('button', { name: /CPA \/ CLIProxy 1/ })
      fireEvent.click(cpaFilter)
      expect(cpaFilter).toHaveAttribute('aria-pressed', 'true')
      expect(allFilter).toHaveAttribute('aria-pressed', 'false')

      const deleteBtn = screen.getByRole('button', { name: /删除/ })
      fireEvent.click(deleteBtn)

      expect(confirmSpy).not.toHaveBeenCalled()
      expect(await screen.findByRole('alertdialog')).toBeInTheDocument()
      expect(screen.getByText(/删除号池入口「CPA 号池甲」/)).toBeInTheDocument()

      vi.useFakeTimers()
      try {
        fireEvent.click(screen.getByRole('button', { name: '删除' }))
        expect(mockApiFetch).not.toHaveBeenCalled()
        await vi.advanceTimersByTimeAsync(6100)
        expect(mockApiFetch).toHaveBeenCalledWith('/owned-sites/11', { method: 'DELETE' })
      } finally {
        vi.useRealTimers()
      }
    } finally {
      confirmSpy.mockRestore()
    }
  })

  it('disables unsafe javascript: site URLs and keeps partial ChannelGroupsDialog results when one channel fails', async () => {
    mockApiFetch.mockImplementation((path: string) => {
      if (path === '/channels/1/rates') {
        return Promise.resolve([
          { id: 101, channel_id: 1, model_name: 'claude-sonnet', ratio: 0.5, last_seen_at: '2026-12-04T08:00:00Z' },
        ])
      }
      if (path === '/channels/2/rates') {
        return Promise.reject(new Error('upstream timeout'))
      }
      return Promise.resolve([])
    })

    render(
      <MemoryRouter>
        <TooltipProvider>
          <Routes>
            <Route path="/" element={<ChannelCards />} />
          </Routes>
        </TooltipProvider>
      </MemoryRouter>,
    )

    expect(screen.getByRole('link', { name: '新窗口打开 合法渠道 站点地址' })).toHaveAttribute('href', 'https://valid.example.com/')
    expect(screen.getByRole('button', { name: '危险链接渠道 站点地址不可用' })).toBeDisabled()

    fireEvent.click(screen.getByRole('button', { name: '分组' }))
    expect(await screen.findByText('claude-sonnet')).toBeInTheDocument()
    expect(screen.getByText('部分渠道（1 个）分组加载失败')).toBeInTheDocument()
  })

  it('enforces P0-3 instance/Sub2API gates and shows generatedAt status on GroupStatusPage without calling global refresh', async () => {
    render(
      <MemoryRouter>
        <GroupStatusPage />
      </MemoryRouter>,
    )
    expect(screen.getByText('分组状态监控')).toBeInTheDocument()
    expect(screen.getByRole('status')).toHaveTextContent(/采集于/)
    const refreshBtn = screen.getByRole('button', { name: '刷新' })
    fireEvent.click(refreshBtn)
    await waitFor(() => {
      expect(refreshBtn).not.toBeDisabled()
    })
    expect(mockRefresh).not.toHaveBeenCalled()

    mockSub2Connected = false
    const { rerender } = render(
      <MemoryRouter>
        <GroupStatusPage />
      </MemoryRouter>,
    )
    expect(screen.getByText(/分组状态监控需接入主站数据源/)).toBeInTheDocument()

    render(
      <MemoryRouter>
        <AccountPoolsPage />
      </MemoryRouter>,
    )
    expect(screen.getByText('共享上游号池')).toBeInTheDocument()
    expect(screen.getByText('CPA 号池甲')).toBeInTheDocument()

    mockIsMainInstance = false
    rerender(
      <MemoryRouter>
        <SchedulerPage />
      </MemoryRouter>,
    )
    expect(screen.getByText('当前副站尚未接入分组运营接口')).toBeInTheDocument()
  })
})
