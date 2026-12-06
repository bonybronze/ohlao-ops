import { fireEvent, render, screen } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import { describe, expect, it, vi } from 'vitest'
import { RateGuardStatus } from '@/components/monitor/rate-guard-status'
import type { Channel, OHLaoRateGuardStatus } from '@/lib/api-types'

const mockStatus: OHLaoRateGuardStatus = {
  state: 'degraded',
  write_disabled: false,
  last_run_at: '2026-11-29T07:00:00Z',
  duration_ms: 600,
  consecutive_failures: 0,
  covered_relations: 72,
  total_relations: 123,
  coverage_percent: 58.5,
  active_relations: 55,
  recovery_relations: 23,
  exempt_relations: 2,
  unknown_relations: 51,
  inverted_accounts: 11,
  unknown_breakdown: {
    channel_disabled: 0,
    channel_fetch_error: 0,
    no_channel_match: 1,
    unmapped_key: 33,
    missing_upstream_ratio: 17,
  },
  unknown_samples: [
    {
      account_id: 9,
      account_name: 'DEMO-01',
      channel_id: 1,
      channel_name: 'DemoUpstream',
      group_id: 2,
      group_name: 'pro',
      reason: 'unmapped_key',
    },
  ],
  deferred_relations: 0,
  failed_relations: 0,
  candidate_relations: 0,
  attempted_relations: 0,
  legacy_candidate_accounts: 0,
  legacy_attempted_accounts: 0,
  legacy_deferred_accounts: 0,
  legacy_failed_accounts: 0,
  paused_groups: 0,
  recovered_groups: 0,
  channel_errors: 0,
  channels: [],
}

const mockUseOHLaoRateGuardStatus = vi.fn()
const mockUseOHLaoAdaptiveDispatch = vi.fn()

vi.mock('@/lib/queries', () => ({
  useOHLaoRateGuardStatus: (enabled = true) => {
    mockUseOHLaoRateGuardStatus(enabled)
    return {
      data: mockStatus,
      loading: false,
      fetching: false,
      error: null,
      refetch: vi.fn(),
    }
  },
  useOHLaoAdaptiveDispatch: (enabled = true) => {
    mockUseOHLaoAdaptiveDispatch(enabled)
    return {
      data: {
        config: {
          emergencyAuto: false,
          emergencyManual: false,
        },
      },
      loading: false,
      fetching: false,
      error: null,
      refetch: vi.fn(),
      setData: vi.fn(),
    }
  },
}))

describe('RateGuardStatus', () => {
  it('renders structured unknown breakdown, inverted account count, emergency controls, and triggers channel edit/keys', () => {
    const onEditChannel = vi.fn()
    const onManageKeys = vi.fn()
    const channel: Channel = {
      id: 1,
      name: 'DemoUpstream',
      type: 'newapi',
      site_url: 'https://demo.example.com',
      username: 'demo',
      sort_order: 1,
      credential_mode: 'password',
      login_extra_params: '',
      turnstile_enabled: false,
      ignore_announcements: false,
      subscription_enabled: false,
      proxy_enabled: false,
      balance_threshold: 0,
      discount_rate: 1,
      recharge_multiplier_mode: 'divide',
      non_beijing_day_reset: false,
      monitor_enabled: true,
      last_balance: 100,
      today_cost: 0,
      total_cost: 0,
      created_at: '',
      updated_at: '',
    }

    render(
      <MemoryRouter>
        <RateGuardStatus channels={[channel]} onEditChannel={onEditChannel} onManageKeys={onManageKeys} onShowRates={vi.fn()} />
      </MemoryRouter>,
    )

    expect(screen.getByText(/51 条关系未覆盖/)).toBeInTheDocument()
    expect(screen.getByText(/11 个账号存在倒挂/)).toBeInTheDocument()

    fireEvent.click(screen.getByRole('button', { name: /详情与处理/ }))
    expect(screen.getByText(/Key 未入上游列表/)).toBeInTheDocument()
    expect(screen.getByText(/上游缺失倍率/)).toBeInTheDocument()
    expect(screen.getByText(/应急放行倒挂来源/)).toBeInTheDocument()
    expect(screen.getByRole('switch', { name: '手动应急放行' })).toBeInTheDocument()

    fireEvent.click(screen.getByRole('button', { name: /原因明细/ }))
    fireEvent.click(screen.getByRole('button', { name: /管理渠道 Key/ }))
    expect(onManageKeys).toHaveBeenCalledWith(channel)

    fireEvent.click(screen.getByRole('button', { name: /检查渠道/ }))
    expect(onEditChannel).toHaveBeenCalledWith(channel)
    expect(mockUseOHLaoRateGuardStatus).toHaveBeenCalledWith(true)
    expect(mockUseOHLaoAdaptiveDispatch).toHaveBeenCalledWith(true)
  })

  it('forwards enabled=false to rate guard queries when gated', () => {
    mockUseOHLaoRateGuardStatus.mockClear()
    mockUseOHLaoAdaptiveDispatch.mockClear()

    render(
      <MemoryRouter>
        <RateGuardStatus
          channels={[]}
          onEditChannel={vi.fn()}
          onShowRates={vi.fn()}
          enabled={false}
        />
      </MemoryRouter>,
    )

    expect(mockUseOHLaoRateGuardStatus).toHaveBeenCalledWith(false)
    expect(mockUseOHLaoAdaptiveDispatch).toHaveBeenCalledWith(false)
  })
})
