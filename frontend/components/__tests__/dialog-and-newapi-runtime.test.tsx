import { render, screen } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import { beforeAll, describe, expect, it, vi } from 'vitest'
import { Dialog, DialogContent, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { RuntimeWorkspace } from '@/app/runtime-page'
import type { OwnedSite, OwnedSiteNewAPIInstanceSnapshot } from '@/lib/api-types'

beforeAll(() => {
  globalThis.ResizeObserver = class ResizeObserver {
    observe() {}
    unobserve() {}
    disconnect() {}
  }
})

const newapiSite: OwnedSite = {
  id: 7,
  name: 'NewAPI 独立演示站',
  url: 'https://newapi-demo.example.com',
  site_kind: 'newapi',
  site_role: 'site',
  expected_status: 200,
  enabled: true,
  sort_order: 1,
  collector_enabled: true,
  collector_secret_configured: false,
  created_at: '2026-12-03T00:00:00Z',
  updated_at: '2026-12-03T05:00:00Z',
}

const newapiSnapshot: OwnedSiteNewAPIInstanceSnapshot = {
  generated_at: '2026-12-03T05:30:00Z',
  source: { connected: true },
  site_id: 7,
  site_name: 'NewAPI 独立演示站',
  summary: {
    customers: 24,
    active_customers: 12,
    channels: 4,
    active_channels: 3,
    tokens: 38,
    today_requests: 1200,
    today_revenue: 65.4,
    today_errors: 12,
  },
  channels: [
    {
      id: 1,
      name: '主力通道A',
      status: 1,
      balance: 210.5,
      used_quota: 40,
      response_time: 320,
      models: 'gpt-4o,claude-sonnet-4',
    },
  ],
  recent_usage: [
    {
      id: 901,
      created_at: 1796275800,
      username: 'alice',
      model: 'gpt-4o',
      channel_name: '主力通道A',
      amount: 0.45,
      duration_ms: 410,
      stream: true,
    },
  ],
}

let mockIsMainInstance = false
let mockSub2apiConnected = true

vi.mock('@/lib/ops-workspace-context', () => ({
  useOpsWorkspace: () => ({
    selectedInstanceID: mockIsMainInstance ? 'main' : 'site:7',
    isMainInstance: mockIsMainInstance,
    selectInstance: vi.fn(),
  }),
}))

vi.mock('@/lib/refresh-context', () => ({
  useTriggerRefresh: () => vi.fn(),
}))

vi.mock('@/lib/queries', () => ({
  useOwnedSites: () => ({
    data: [newapiSite],
    loading: false,
    fetching: false,
    error: null,
    refetch: vi.fn(),
  }),
  useOwnedSiteNewAPIInstanceSnapshot: (siteID: number | null, enabled = true) => ({
    data: siteID === 7 && enabled ? newapiSnapshot : null,
    loading: false,
    fetching: false,
    error: null,
    refetch: vi.fn(async () => undefined),
  }),
  useSystemCapabilities: () => ({
    data: { sub2api_configured: mockSub2apiConnected, sub2api_connected: mockSub2apiConnected, desktop_mode: false },
    loading: false,
  }),
  useOHLaoRuntimeSnapshot: () => ({
    data: null,
    loading: false,
    error: null,
    refetch: vi.fn(),
  }),
  useOHLaoRuntimeHotState: () => ({
    data: null,
    loading: false,
    error: null,
    refetch: vi.fn(),
  }),
}))

describe('DialogContent overflow guard and NewAPI runtime dashboard', () => {
  it('applies single-column grid and horizontal overflow clipping on DialogContent', () => {
    render(
      <Dialog open>
        <DialogContent>
          <DialogHeader>
            <DialogTitle>充值</DialogTitle>
          </DialogHeader>
          <div>内容区</div>
        </DialogContent>
      </Dialog>,
    )

    const dialog = screen.getByRole('dialog')
    expect(dialog).toHaveClass('grid-cols-1', 'overflow-x-hidden')
  })

  it('renders NewAPI runtime monitoring title and metrics instead of hardcoded Sub2API when NewAPI instance is selected', () => {
    render(
      <MemoryRouter>
        <RuntimeWorkspace view="overview" />
      </MemoryRouter>,
    )

    expect(screen.getByText('NewAPI 运维监控数据')).toBeInTheDocument()
    expect(screen.getByText('NewAPI 渠道运行状态')).toBeInTheDocument()
    expect(screen.queryByText('Sub2API 运维监控数据')).not.toBeInTheDocument()
    expect(screen.getByText('1,200')).toBeInTheDocument()
    expect(screen.getByText('主力通道A')).toBeInTheDocument()
  })

  it('maintains consistent hooks order when transitioning from disconnected guard to active main workspace', () => {
    mockIsMainInstance = true
    mockSub2apiConnected = false

    const { rerender } = render(
      <MemoryRouter>
        <RuntimeWorkspace view="overview" />
      </MemoryRouter>,
    )

    expect(screen.getByText(/Sub2API/)).toBeInTheDocument()

    mockSub2apiConnected = true
    expect(() => {
      rerender(
        <MemoryRouter>
          <RuntimeWorkspace view="overview" />
        </MemoryRouter>,
      )
    }).not.toThrow()

    expect(screen.getByText('Sub2API 运维监控数据')).toBeInTheDocument()
    mockIsMainInstance = false
  })
})
