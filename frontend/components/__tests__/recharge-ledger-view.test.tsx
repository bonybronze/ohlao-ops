import { fireEvent, render, screen } from '@testing-library/react'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { RechargeLedgerView } from '@/features/ledger/recharge-ledger-view'
import type { OHLaoRechargeLedgerSnapshot } from '@/lib/api-types'

const mockUseOHLaoRechargeLedger = vi.fn()

vi.mock('@/lib/queries', () => ({
  useOHLaoRechargeLedger: (...args: unknown[]) => mockUseOHLaoRechargeLedger(...args),
}))

vi.mock('@/lib/api', () => ({
  apiFetch: vi.fn(),
}))

describe('RechargeLedgerView', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    const snapshot: OHLaoRechargeLedgerSnapshot = {
      start_date: '2026-10-31',
      end_date: '2026-11-29',
      channels: [
        {
          channel_id: 1,
          channel_name: 'MicroTailUpstream',
          total_amount: 100,
          completed_orders: 1,
          range_recharge: 0,
          range_consumption: 20,
          ending_balance: -0.05,
          ending_balance_at: '2026-11-29T07:00:00Z',
          complete: true,
          consumption_complete: true,
          source: 'user_profile_total',
          archived: false,
          monitor_enabled: true,
          records: 1,
        },
        {
          channel_id: 2,
          channel_name: 'RealNegativeUpstream',
          total_amount: 100,
          completed_orders: 1,
          range_recharge: 0,
          range_consumption: 50,
          ending_balance: -2.5,
          ending_balance_at: '2026-11-29T07:00:00Z',
          complete: true,
          consumption_complete: true,
          source: 'user_profile_total',
          archived: false,
          monitor_enabled: true,
          records: 1,
        },
      ],
      items: [],
      summary: {
        total_recharge: 200,
        current_balance: -2.55,
        consumed_total: 202.55,
        range_recharge: 0,
        range_consumption: 70,
        ending_balance: -2.55,
        channels: 2,
        balance_complete: true,
        ending_balance_complete: true,
        consumption_complete: true,
      },
    }

    mockUseOHLaoRechargeLedger.mockReturnValue({
      data: snapshot,
      loading: false,
      fetching: false,
      error: null,
      refetch: vi.fn(),
    })
  })

  it('ignores micro negative balance -0.05 while flagging -2.50 as 余额倒挂, and toggles includeArchived', () => {
    render(<RechargeLedgerView />)

    expect(mockUseOHLaoRechargeLedger).toHaveBeenLastCalledWith(
      expect.any(String),
      expect.any(String),
      undefined,
      false,
    )

    expect(screen.getByRole('heading', { name: '充值台账' })).toBeTruthy()
    expect(screen.getByRole('link', { name: '充值汇总' })).toBeTruthy()
    expect(screen.getByRole('combobox', { name: '搜索渠道名称' })).toBeTruthy()
    expect(screen.getByText(/共 2 个渠道 · 第 1 \/ 1 页/)).toBeTruthy()
    expect(screen.getAllByText('MicroTailUpstream').length).toBeGreaterThan(0)
    expect(screen.getAllByText('RealNegativeUpstream').length).toBeGreaterThan(0)
    expect(screen.getByText('渠道阶段充值 vs 消耗对比')).toBeTruthy()
    expect(screen.getByText('渠道期末余额与风险分布')).toBeTruthy()
    expect(screen.getAllByText('余额倒挂')).toHaveLength(1)
    expect(screen.getByText('正常')).toBeTruthy()

    const archiveSwitch = screen.getByRole('switch', { name: '显示已归档渠道' })
    fireEvent.click(archiveSwitch)

    expect(mockUseOHLaoRechargeLedger).toHaveBeenLastCalledWith(
      expect.any(String),
      expect.any(String),
      undefined,
      true,
    )
  })
})
