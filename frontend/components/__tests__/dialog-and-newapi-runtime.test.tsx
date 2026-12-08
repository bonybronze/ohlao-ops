import { fireEvent, render, screen } from '@testing-library/react'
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
let mockRuntimeSnapshot: unknown = null
let mockHotStateSnapshot: unknown = null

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
    data: mockRuntimeSnapshot,
    loading: false,
    error: null,
    refetch: vi.fn(),
  }),
  useOHLaoRuntimeHotState: () => ({
    data: mockHotStateSnapshot,
    loading: false,
    error: null,
    refetch: vi.fn(),
  }),
  useOHLaoOfficialTelemetry: () => ({
    data: null,
    loading: false,
    fetching: false,
    error: null,
    refetch: vi.fn(),
    forceRefetch: vi.fn(),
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

  it('renders /runtime alerts view safely when backend arrays or hot account groups/channels are null', () => {
    mockIsMainInstance = true
    mockSub2apiConnected = true
    mockRuntimeSnapshot = {
      generated_at: '2026-12-04T14:00:00Z',
      window: { key: '5m', label: '5 分钟' },
      source: { connected: true },
      traffic: { requests: 12, stream: 10, non_stream: 2, image_requests: 0, error_rate: 0, ignored_classes: null },
      account_pool: { total: 5, active: 5, schedulable: 5, unschedulable: 0, abnormal: 0, cooling: 0, by_platform: null },
      ops: { avg_qps: 0.1, avg_tps: 10, token_consumed: 100, account_switch_count: 0 },
      groups: null,
      errors: null,
      error_fingerprints: null,
      heartbeats: null,
      timeline: null,
      hot_accounts: [
        {
          account_id: 901,
          name: 'orphan-account',
          platform: 'openai',
          status: 'active',
          schedulable: true,
          groups: null,
          channels: null,
          requests: 8,
          errors: 0,
          error_rate: 0,
        },
      ],
    }
    mockHotStateSnapshot = {
      generated_at: '2026-12-04T14:00:00Z',
      window: { key: '5m', label: '5 分钟' },
      source: { connected: true },
      redis: { enabled: true, configured: true, connected: true, hit: true, wrote: false, stale: false, ttl_seconds: 60 },
      summary: { requests: 8, errors: 0, error_rate: 0, stream: 8, non_stream: 0, image_requests: 0, cache_read_tokens: 0, cache_create_tokens: 0, output_tokens: 0 },
      by_account: null,
      by_model: null,
      by_channel: null,
    }

    expect(() => {
      render(
        <MemoryRouter>
          <RuntimeWorkspace view="alerts" />
        </MemoryRouter>,
      )
    }).not.toThrow()

    expect(screen.getByText('高频/异常账号')).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: '展开' }))
    expect(screen.getByText('未分组')).toBeInTheDocument()
    expect(screen.getByText('orphan-account')).toBeInTheDocument()
    expect(screen.getByText('openai')).toBeInTheDocument()

    mockIsMainInstance = false
    mockRuntimeSnapshot = null
    mockHotStateSnapshot = null
  })
})
