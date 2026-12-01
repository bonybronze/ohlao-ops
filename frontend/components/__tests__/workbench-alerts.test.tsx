import { fireEvent, render, screen } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import { describe, expect, it } from 'vitest'
import { WorkbenchAlertsCenter } from '@/app/page'
import type { Channel } from '@/lib/api-types'

const sampleChannels: Channel[] = [
  {
    id: 1,
    name: 'Demo-Channel-Err',
    type: 'sub2api',
    site_url: 'https://demo.example.com',
    username: 'ops@example.com',
    credential_mode: 'token',
    monitor_enabled: true,
    last_balance: 0,
    last_error: 'timeout',
    balance_threshold: 10,
    created_at: '2026-12-01T00:00:00Z',
    updated_at: '2026-12-01T00:00:00Z',
  } as Channel,
]

describe('WorkbenchAlertsCenter', () => {
  it('shows only numeric summary by default and expands details on click', () => {
    render(
      <MemoryRouter>
        <WorkbenchAlertsCenter
          sub2Connected={true}
          channels={sampleChannels}
          schedulerAccounts={[]}
          schedulerGroups={[]}
          groupStatuses={[]}
          rateGuard={null}
          captchas={[]}
          loading={false}
        />
      </MemoryRouter>,
    )

    expect(screen.getByText('告警与急需处理')).toBeInTheDocument()
    expect(screen.getByText('急需处理 2')).toBeInTheDocument()
    expect(screen.getByText('共 2 项')).toBeInTheDocument()
    expect(screen.queryByText('1 个上游渠道采集 / 登录失败')).not.toBeInTheDocument()

    const toggleBtn = screen.getByRole('button', { expanded: false })
    fireEvent.click(toggleBtn)

    expect(screen.getByRole('button', { expanded: true })).toBeInTheDocument()
    expect(screen.getByText('1 个上游渠道采集 / 登录失败')).toBeInTheDocument()
    expect(screen.getByText('1 个渠道可用余额已归零或透支')).toBeInTheDocument()

    fireEvent.click(screen.getByRole('button', { expanded: true }))
    expect(screen.queryByText('1 个上游渠道采集 / 登录失败')).not.toBeInTheDocument()
  })

  it('shows calm 0-item badge when there are no alerts', () => {
    render(
      <MemoryRouter>
        <WorkbenchAlertsCenter
          sub2Connected={false}
          channels={[]}
          schedulerAccounts={[]}
          schedulerGroups={[]}
          groupStatuses={[]}
          rateGuard={null}
          captchas={[]}
          loading={false}
        />
      </MemoryRouter>,
    )

    expect(screen.getByText('0 项待处理 · 运行平稳')).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: /展开全部/ })).not.toBeInTheDocument()
  })
})
