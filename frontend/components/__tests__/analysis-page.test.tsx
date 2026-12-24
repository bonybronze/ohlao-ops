import { fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import { beforeAll, beforeEach, describe, expect, it, vi } from 'vitest'
import AnalysisPage from '@/app/analysis-page'
import { todayDateString } from '@/features/operations/shared'
import type { OHLaoDailyAccountingSnapshot, OHLaoRateMonitorSnapshot } from '@/lib/api-types'

const mockApiFetch = vi.fn()
const mockUseOHLaoRateMonitor = vi.fn()
const mockUseOwnedSiteAccountLedger = vi.fn()
const mockUseOHLaoCashflowSummary = vi.fn()

beforeAll(() => {
  globalThis.ResizeObserver = class ResizeObserver {
    observe() {}
    unobserve() {}
    disconnect() {}
  }
})

vi.mock('@/lib/api', () => ({
  apiFetch: (...args: unknown[]) => mockApiFetch(...args),
  apiDownload: vi.fn(),
}))

vi.mock('@/lib/ops-workspace-context', () => ({
  useOptionalOpsWorkspace: () => ({ selectedInstanceID: 'main' }),
  useOpsWorkspace: () => ({
    isMainInstance: true,
    selectedInstanceID: 'main',
    selectInstance: vi.fn(),
  }),
}))

vi.mock('@/lib/refresh-context', () => ({
  useTriggerRefresh: () => vi.fn(),
  useRefreshTick: () => 0,
  useManualRefreshTick: () => 0,
}))

vi.mock('@/lib/queries', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@/lib/queries')>()
  return {
    ...actual,
    useChannels: () => ({
      data: [],
      loading: false,
      fetching: false,
      error: null,
      refetch: vi.fn(),
    }),
    useOwnedSites: () => ({
      data: [
        {
          id: 11,
          name: 'CPA Pool Demo',
          url: 'https://cpa.example.com',
          site_kind: 'cpa',
          enabled: true,
          collector_enabled: true,
          check_interval_minutes: 5,
          status: 'online',
        },
      ],
      loading: false,
      fetching: false,
      error: null,
      refetch: vi.fn(),
    }),
    useSystemCapabilities: () => ({
      data: { sub2api_connected: true },
      loading: false,
      fetching: false,
      error: null,
      refetch: vi.fn(),
    }),
    useOHLaoRateMonitor: (...args: unknown[]) => mockUseOHLaoRateMonitor(...args),
    useOwnedSiteAccountLedger: (...args: unknown[]) => mockUseOwnedSiteAccountLedger(...args),
    useOHLaoCashflowSummary: (...args: unknown[]) => mockUseOHLaoCashflowSummary(...args),
  }
})

describe('AnalysisPage', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    const today = todayDateString()
    const monitorSnapshot: OHLaoRateMonitorSnapshot = {
      generated_at: '2026-11-29T07:00:00Z',
      has_snapshot: true,
      refreshing: false,
      source: { connected: true },
      can_write: true,
      items: [],
      business: [],
      business_channels: [
        {
          channel_id: 1,
          channel_name: 'DemoUpstream',
          channel_type: 'newapi',
          account_id: 1,
          account_name: 'DemoUpstream-01',
          platform: 'openai',
          schedulable: true,
          requests: 100,
          image_requests: 0,
          images: 0,
          actual_cost: 12.5,
          billed_cost: 25,
          profit: 12.5,
          profit_rate: 0.5,
          local_usage_cost: 25,
          cost_disputed: false,
        },
      ],
      billing: {
        range_key: 'today',
        range_start: today,
        range_end: today,
        range_label: '今日',
        today_actual_cost: 12.5,
        today_billed_cost: 25,
        today_user_billed_cost: 25,
        today_internal_billed_cost: 75,
        today_profit: 12.5,
        profit_verified: true,
        unverified_cost_channels: 0,
        today_profit_rate: 0.5,
        today_requests: 100,
        total_actual_cost: 12.5,
        total_billed_cost: 25,
        total_profit: 12.5,
        total_requests: 100,
        range_user_billed_cost: 25,
        range_channel_balance_cost: 12.5,
        range_profit: 12.5,
        range_requests: 100,
      },
    }

    mockUseOHLaoRateMonitor.mockReturnValue({
      data: monitorSnapshot,
      loading: false,
      fetching: false,
      refreshing: false,
      error: null,
      refetch: vi.fn(),
      forceRefetch: vi.fn(),
      forceRefetchNow: vi.fn(),
    })

    mockUseOwnedSiteAccountLedger.mockReturnValue({
      data: { items: [], summary: { total_accounts: 0, billed_cost_usd: 0, cost_usd: 0 } },
      loading: false,
      fetching: false,
      error: null,
      refetch: vi.fn(),
    })

    mockUseOHLaoCashflowSummary.mockReturnValue({
      data: {
        range_key: 'today',
        range_label: '今日',
        range_start: today,
        range_end: today,
        generated_at: '2026-11-29T07:00:00Z',
        sub2api_connected: true,
        cash_in: {
          balance_recharge_revenue: 150,
          balance_orders: 3,
          subscription_revenue: 50,
          subscription_orders: 1,
          online_revenue: 200,
          online_orders: 4,
          cdk_redeem_revenue: 40,
          cdk_redeem_orders: 2,
          admin_manual_revenue: 60,
          admin_manual_orders: 1,
          bonus_credit_total: 25,
          bonus_credit_records: 2,
          total_revenue: 300,
          total_orders: 7,
        },
        cash_out: {
          raw_channel_recharge: 100,
          discounted_channel_recharge: 70,
          recharge_records: 2,
          external_purchase_cost: 15,
          external_cost_records: 1,
          total_paid: 85,
        },
        net_cashflow: 215,
        channels: [],
      },
      loading: false,
      fetching: false,
      error: null,
      refetch: vi.fn(),
      forceRefetch: vi.fn().mockResolvedValue(undefined),
    })

    const monthlySnapshot: OHLaoDailyAccountingSnapshot = {
      generated_at: '2026-11-29T07:00:00Z',
      range_key: 'month',
      range_label: '本月',
      range_start: '2026-11-01',
      range_end: '2026-11-28',
      pending_dates: [],
      items: [
        {
          id: 101,
          business_date: '2026-11-28',
          customer_revenue: 120,
          channel_cost: 40,
          external_cost: 10,
          administrator_cost: 0,
          channel_margin: 80,
          operating_profit: 70,
          profit_rate: 70 / 120,
          channel_details: [],
          version: 1,
          confirmed_at: '2026-11-29T01:00:00Z',
          updated_at: '2026-11-29T01:00:00Z',
        },
      ],
      channel_summary: [
        {
          channel_id: 1,
          channel_name: 'DemoUpstream',
          channel_type: 'newapi',
          days: 1,
          requests: 320,
          customer_revenue: 120,
          administrator_cost: 0,
          channel_cost: 40,
          channel_margin: 80,
          profit_rate: 80 / 120,
        },
      ],
      summary: {
        confirmed_days: 1,
        customer_revenue: 120,
        channel_cost: 40,
        external_cost: 10,
        administrator_cost: 0,
        channel_margin: 80,
        operating_profit: 70,
        profit_rate: 70 / 120,
      },
    }
    mockApiFetch.mockResolvedValue(monthlySnapshot)
  })

  it('renders today dashboard with CDK/manual defaults, bonus toggle recalculation, and collapsed owned pool panel', () => {
    window.localStorage.removeItem('ohlao.cashflow.inclusions.v1')
    render(
      <MemoryRouter>
        <AnalysisPage />
      </MemoryRouter>,
    )

    expect(mockUseOHLaoRateMonitor).toHaveBeenCalledWith([], 'today', expect.any(String), expect.any(String), 'business')
    expect(screen.getByRole('heading', { name: '渠道经营分析' })).toBeTruthy()
    const statusEl = screen.getByRole('status')
    const dualTrackSection = screen.getByRole('region', { name: '双轨经营对照' })
    expect(statusEl.textContent).toContain('实时看板 · 数据采集于')
    // P0-2: 采集时间条必须位于顶部 PageHeader 内（在双轨主卡片之前），禁止掉落在主卡片下方
    expect(
      Boolean(statusEl.compareDocumentPosition(dualTrackSection) & Node.DOCUMENT_POSITION_FOLLOWING),
    ).toBe(true)
    expect(screen.getByText('消耗核算口径')).toBeTruthy()
    expect(within(dualTrackSection).getByText('账面毛利')).toBeTruthy()
    expect(within(dualTrackSection).getByText('毛利率 50.0%')).toBeTruthy()
    expect(screen.getByText('现金收支口径')).toBeTruthy()
    expect(screen.getByText('今日渠道收支对比')).toBeTruthy()
    expect(screen.getByText('今日用量分布')).toBeTruthy()
    expect(screen.getByText('管理员占比')).toBeTruthy()
    expect(screen.getAllByText('75.0%').length).toBeGreaterThanOrEqual(1)
    expect(screen.getAllByText('25.0%').length).toBeGreaterThanOrEqual(1)
    expect(screen.getByText('$300.0000')).toBeTruthy()
    expect(screen.getByText('$85.0000')).toBeTruthy()
    expect(screen.getByText('$215.0000')).toBeTruthy()
    expect(screen.getByText('自建号池分析')).toBeTruthy()
    expect(screen.getByText('展开账号成本明细（按需加载）')).toBeTruthy()
    expect(mockUseOwnedSiteAccountLedger).not.toHaveBeenCalled()

    // Toggle bonus inclusion on -> cash_in 300 + 25 = 325, net = 240.
    fireEvent.click(screen.getByRole('button', { name: '赠金' }))
    expect(screen.getByText('$325.0000')).toBeTruthy()
    expect(screen.getByText('$240.0000')).toBeTruthy()

    // Toggle admin manual off -> 325 - 60 = 265, net = 180.
    fireEvent.click(screen.getByRole('button', { name: '管理员手动' }))
    expect(screen.getByText('$265.0000')).toBeTruthy()
    expect(screen.getByText('$180.0000')).toBeTruthy()
  })

  it('keeps the real-time margin provisional when the server reports missing costs outside the visible rows', () => {
    const monitor = mockUseOHLaoRateMonitor()
    Object.assign(monitor.data.billing, { profit_verified: false, unverified_cost_channels: 1, today_profit_rate: undefined })
    render(<MemoryRouter><AnalysisPage /></MemoryRouter>)
    const comparison = within(screen.getByRole('region', { name: '双轨经营对照' }))
    expect(comparison.getByText('预估毛利')).toBeTruthy()
    expect(comparison.getByText('1 个渠道成本未齐')).toBeTruthy()
    expect(comparison.queryByText('账面毛利')).toBeNull()
    expect(screen.queryByText(/^毛利率 /)).toBeNull()
    expect(screen.getAllByText(/1 个渠道成本未齐/)).toHaveLength(2)
  })

  it('does not present missing snapshot values as zero revenue, cost or profit', () => {
    const monitor = mockUseOHLaoRateMonitor()
    monitor.data.has_snapshot = false
    render(<MemoryRouter><AnalysisPage /></MemoryRouter>)
    const comparison = within(screen.getByRole('region', { name: '双轨经营对照' }))
    expect(comparison.getAllByText('—')).toHaveLength(3)
    expect(comparison.queryByText('$0.0000')).toBeNull()
  })

  it('switches to monthly range, requests closures with include_details=false, and links to channel ranking page', async () => {
    const monitor = mockUseOHLaoRateMonitor()
    Object.assign(monitor.data.billing, { profit_verified: false, unverified_cost_channels: 1 })
    render(
      <MemoryRouter>
        <AnalysisPage />
      </MemoryRouter>,
    )

    fireEvent.click(screen.getByRole('button', { name: '本月' }))

    await waitFor(() => {
      expect(mockApiFetch).toHaveBeenCalledTimes(1)
    })
    const requestedPath = String(mockApiFetch.mock.calls[0]?.[0] ?? '')
    expect(requestedPath).toContain('/ohlao/daily-accounting-closures?')
    expect(requestedPath).toContain('include_details=false')
    expect(requestedPath).toContain('range=month')

    expect(await screen.findByText('每日收入、成本与利润趋势')).toBeTruthy()
    const comparison = within(screen.getByRole('region', { name: '双轨经营对照' }))
    expect(comparison.getByText('账面毛利')).toBeTruthy()
    expect(comparison.getByText('毛利率 58.3%')).toBeTruthy()
    expect(comparison.queryByText('1 个渠道成本未齐')).toBeNull()
    expect(screen.getByText('账期收支与成本结构')).toBeTruthy()
    expect(screen.getByText('渠道累计毛利分布')).toBeTruthy()
    const rankLink = screen.getByRole('link', { name: /查看全部渠道排行/ })
    expect(rankLink.getAttribute('href')).toBe('/analysis/channels')
    expect(screen.queryByText('渠道累计毛利排行')).toBeNull()
  })

  it('does not crash when cashflow summary returns null channels after midnight reset', () => {
    const current = mockUseOHLaoCashflowSummary()
    mockUseOHLaoCashflowSummary.mockReturnValue({
      ...current,
      data: {
        ...current.data,
        channels: null as unknown as [],
      },
    })

    render(
      <MemoryRouter>
        <AnalysisPage />
      </MemoryRouter>,
    )

    expect(screen.getByRole('heading', { name: '渠道经营分析' })).toBeTruthy()
    expect(screen.getByTitle('当前区间暂无上游充值变动')).toBeTruthy()
  })
})
