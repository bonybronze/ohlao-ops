import { fireEvent, render, screen } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { OnboardingGuide } from '@/components/monitor/onboarding-guide'

const mockOpenAdd = vi.fn()

vi.mock('@/lib/add-channel-context', () => ({
  useAddChannel: () => ({ openAdd: mockOpenAdd, openEdit: vi.fn() }),
}))

vi.mock('@/lib/queries', () => ({
  useChannels: () => ({ data: [], loading: false }),
  useNotificationChannels: () => ({ data: [], loading: false }),
  useSystemCapabilities: () => ({
    loading: false,
    data: {
      app_title: 'OHLao Ops',
      version: '0.0.36',
      database_driver: 'sqlite',
      auth_enabled: true,
      sub2api_configured: false,
      sub2api_connected: false,
      sub2api_writer_mode: 'db',
      redis_hot_state_enabled: false,
      jobs: [],
    },
  }),
}))

describe('OnboardingGuide', () => {
  beforeEach(() => {
    window.localStorage.clear()
    mockOpenAdd.mockReset()
  })

  it('shows 3-step onboarding card for fresh stations and allows dismissing', () => {
    render(
      <MemoryRouter>
        <OnboardingGuide />
      </MemoryRouter>,
    )

    expect(screen.getByText('站长快速上手向导')).toBeInTheDocument()
    expect(screen.getByText('纯上游监控模式')).toBeInTheDocument()
    expect(screen.getByText('SQLite 轻量模式')).toBeInTheDocument()
    expect(screen.getByText('1. 添加首个上游渠道')).toBeInTheDocument()

    fireEvent.click(screen.getByRole('button', { name: '手工配置' }))
    expect(mockOpenAdd).toHaveBeenCalledTimes(1)

    fireEvent.click(screen.getByRole('button', { name: '关闭上手向导' }))
    expect(screen.queryByText('站长快速上手向导')).not.toBeInTheDocument()
    expect(window.localStorage.getItem('ohlao_ops_onboarding_dismissed_v1')).toBe('1')
  })

  it('opens quick bootstrap dialog when clicking 一键登录同步', () => {
    render(
      <MemoryRouter>
        <OnboardingGuide />
      </MemoryRouter>,
    )

    fireEvent.click(screen.getByRole('button', { name: '一键登录同步' }))
    expect(screen.getByText('开箱一键登录并自动同步')).toBeInTheDocument()
  })
})
