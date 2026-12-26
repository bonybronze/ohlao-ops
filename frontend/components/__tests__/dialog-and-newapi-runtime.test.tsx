import { fireEvent, render, screen } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import { beforeAll, describe, expect, it, vi } from 'vitest'
import { Dialog, DialogContent, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { RuntimeWorkspace } from '@/app/runtime-page'
import { NewAPIAnalysisWorkspace } from '@/features/ledger/newapi-analysis-workspace'
import { NewAPIStatusWorkspace } from '@/features/pools/newapi-status-workspace'
import type {
  OwnedSite,
  OwnedSiteNewAPIAnalysisResponse,
  OwnedSiteNewAPIInstanceSnapshot,
  OwnedSiteNewAPIStatusResponse,
} from '@/lib/api-types'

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
  source_mode: 'api',
  summary: {
    today_active_customers: 1,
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
let mockAnalysisOverride: unknown = undefined

const newapiAnalysis: OwnedSiteNewAPIAnalysisResponse = {
  generated_at: '2026-12-03T05:30:00Z',
  site_id: 7,
  site_name: 'NewAPI 独立演示站',
  source_mode: 'api',
  version: 'v1.0.0-rc.52',
  range_key: 'today',
  range_label: '今日实时',
  start_date: '2026-12-03',
  end_date: '2026-12-03',
  sampled: false,
  cost_basis_note: '测试成本说明',
  summary: {
    customer_revenue: 100,
    internal_usage: 5,
    total_usage: 105,
    upstream_cost: 60,
    external_cost: 4,
    channel_margin: 40,
    operating_profit: 36,
    margin_rate: 36,
    requests: 250,
    errors: 3,
    active_days: 1,
    topup_inflow: 150,
    upstream_recharge_outflow: 80,
    net_cashflow: 66,
  },
  daily: [
    {
      date: '2026-12-03',
      customer_revenue: 100,
      internal_usage: 5,
      total_usage: 105,
      upstream_cost: 60,
      external_cost: 4,
      channel_margin: 40,
      operating_profit: 36,
      margin_rate: 36,
      requests: 250,
      errors: 3,
      topup_inflow: 150,
    },
  ],
  channels: [
    {
      channel_id: 1,
      channel_name: '主力通道A',
      group: 'default',
      status: 1,
      balance: 210.5,
      requests: 250,
      errors: 3,
      customer_revenue: 100,
      internal_usage: 5,
      total_usage: 105,
      upstream_cost: 60,
      channel_margin: 40,
      margin_rate: 40,
      matched_ops_channel_id: 9,
      matched_ops_channel_name: '上游A',
      cost_basis: '关联上游A',
    },
  ],
}

let mockStatusOverride: OwnedSiteNewAPIStatusResponse | Record<string, unknown> | null | undefined = undefined

const newapiStatus: OwnedSiteNewAPIStatusResponse = {
  generated_at: '2026-12-03T05:30:00Z',
  site_id: 7,
  site_name: 'NewAPI 独立演示站',
  source_mode: 'api',
  version: 'v1.0.0-rc.52',
  window_key: '6h',
  window_label: '近 6 小时',
  bucket_seconds: 900,
  summary: {
    total_channels: 1,
    enabled_channels: 1,
    healthy_channels: 1,
    degraded_channels: 0,
    down_channels: 0,
    requests: 120,
    errors: 1,
    success_rate: 99.2,
    avg_latency_ms: 480,
    avg_tps: 45.6,
  },
  official_status: [
    {
      provider: 'openai',
      display_name: 'OpenAI',
      official_status: 'operational',
      official_description: 'All Systems Operational',
      official_page_url: 'https://status.openai.com',
      official_checked_at: '2026-12-03T05:30:00Z',
      local_status: 'healthy',
      local_success_rate: 99.2,
      avg_ttft_ms: 480,
      avg_tps: 45.6,
      cache_hit_rate: 0,
      sample_count: 120,
      error_count: 1,
      verdict: 'both_healthy',
      verdict_label: '正常',
      verdict_detail: '官方与本站均正常',
      autopilot_guard_active: false,
    },
  ],
  channels: [
    {
      id: 1,
      name: '主力通道A',
      group: 'default',
      status: 1,
      health: 'healthy',
      balance: 210.5,
      models_count: 2,
      response_time: 480,
      requests: 120,
      errors: 1,
      success_rate: 99.2,
      avg_latency_ms: 480,
      avg_tps: 45.6,
      buckets: Array.from({ length: 24 }, (_, idx) => ({
        start_unix: 1796254200 + idx * 900,
        requests: 5,
        errors: 0,
        avg_latency_ms: 480,
        avg_tps: 45.6,
        status: 'healthy',
      })),
    },
  ],
}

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
  useOwnedSiteNewAPIAnalysis: (siteID: number | null) => ({
    data: mockAnalysisOverride !== undefined ? mockAnalysisOverride : siteID === 7 ? newapiAnalysis : null,
    loading: false,
    fetching: false,
    error: null,
    refetch: vi.fn(async () => undefined),
  }),
  useOwnedSiteNewAPIStatus: (siteID: number | null) => ({
    data: mockStatusOverride !== undefined ? mockStatusOverride : siteID === 7 ? newapiStatus : null,
    loading: false,
    fetching: false,
    error: null,
    refetch: vi.fn(async () => undefined),
    forceRefetch: vi.fn(async () => undefined),
  }),
  useSystemCapabilities: () => ({
    data: { sub2api_configured: true, sub2api_connected: mockSub2apiConnected, },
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
    expect(screen.getByText('今日总扣费')).toBeInTheDocument()
    expect(screen.getByText('含管理员自用')).toBeInTheDocument()
    expect(screen.getByText('近期活跃用户')).toBeInTheDocument()
    expect(screen.getByText('最近 1 条调用，含管理员')).toBeInTheDocument()
  })

  it('maintains consistent hooks order when transitioning from disconnected guard to active main workspace', () => {
    mockIsMainInstance = true
    mockSub2apiConnected = false

    const { rerender } = render(
      <MemoryRouter>
        <RuntimeWorkspace view="overview" />
      </MemoryRouter>,
    )

    expect(screen.getByText(/需接入主站数据源/)).toBeInTheDocument()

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

  it('renders dedicated NewAPI alerts view when /runtime/alerts is opened for a NewAPI instance', () => {
    mockIsMainInstance = false
    newapiSnapshot.channels = [
      ...newapiSnapshot.channels,
      {
        id: 2,
        name: '已停用备用通道',
        status: 3,
        balance: 0,
        used_quota: 12,
        response_time: 0,
        models: 'gpt-4o-mini',
      },
    ]
    newapiSnapshot.recent_errors = [
      {
        id: 501,
        created_at: 1796275900,
        username: 'bob',
        model: 'gpt-4o',
        channel_name: '已停用备用通道',
        content: 'upstream rate limit exceeded',
      },
    ]

    render(
      <MemoryRouter>
        <RuntimeWorkspace view="alerts" />
      </MemoryRouter>,
    )

    expect(screen.getByText(/异常与渠道告警/)).toBeInTheDocument()
    expect(screen.getByText('已停用备用通道')).toBeInTheDocument()
    expect(screen.getByText('upstream rate limit exceeded')).toBeInTheDocument()
  })

  it('renders NewAPI analysis overview, channel ranking, daily ledger, and 24-bucket status workspaces', () => {
    const { rerender } = render(
      <MemoryRouter>
        <NewAPIAnalysisWorkspace site={newapiSite} mode="overview" />
      </MemoryRouter>,
    )
    expect(screen.getByText(/经营总览/)).toBeInTheDocument()
    expect(screen.getAllByText('客户营收').length).toBeGreaterThan(0)
    expect(screen.getByText('经营利润')).toBeInTheDocument()

    rerender(
      <MemoryRouter>
        <NewAPIAnalysisWorkspace site={newapiSite} mode="channels" />
      </MemoryRouter>,
    )
    expect(screen.getByText('NewAPI 渠道毛利排行')).toBeInTheDocument()
    expect(screen.getByText('主力通道A')).toBeInTheDocument()

    rerender(
      <MemoryRouter>
        <NewAPIAnalysisWorkspace site={newapiSite} mode="ledger" />
      </MemoryRouter>,
    )
    expect(screen.getByText('NewAPI 自然日经营日结明细')).toBeInTheDocument()
    expect(screen.getByText('2026-12-03')).toBeInTheDocument()

    rerender(
      <MemoryRouter>
        <NewAPIStatusWorkspace site={newapiSite} />
      </MemoryRouter>,
    )
    expect(screen.getByText(/状态监控/)).toBeInTheDocument()
    expect(screen.getByText('OpenAI')).toBeInTheDocument()
    expect(screen.getByRole('img', { name: '主力通道A 24 时段状态条' })).toBeInTheDocument()
  })

  it('renders empty-state fallback instead of crashing when NewAPI status payload lacks summary', async () => {
    mockStatusOverride = {}
    try {
      expect(() => {
        render(
          <MemoryRouter>
            <NewAPIStatusWorkspace site={newapiSite} />
          </MemoryRouter>,
        )
      }).not.toThrow()
      expect(screen.getByText(/暂无 .* 状态监控数据/)).toBeInTheDocument()
    } finally {
      mockStatusOverride = undefined
    }

    const { demoApiFetch } = await import('@/lib/demo-mock')
    const mockResp = await demoApiFetch<OwnedSiteNewAPIStatusResponse>('/owned-sites/3/newapi-status?window=6h')
    expect(mockResp.summary.enabled_channels).toBe(3)
    expect(mockResp.channels).toHaveLength(4)
    expect(mockResp.channels[0]?.buckets).toHaveLength(24)
    expect(mockResp.official_status).toHaveLength(3)
  })

  it('renders empty-state fallback instead of crashing when NewAPI analysis payload lacks summary and provides demo mock', async () => {
    mockAnalysisOverride = {}
    try {
      expect(() => {
        render(
          <MemoryRouter>
            <NewAPIAnalysisWorkspace site={newapiSite} mode="overview" />
          </MemoryRouter>,
        )
      }).not.toThrow()
      expect(screen.getByText(/暂无 .* 经营分析数据/)).toBeInTheDocument()
    } finally {
      mockAnalysisOverride = undefined
    }

    const { demoApiFetch } = await import('@/lib/demo-mock')
    const mockAnalysis = await demoApiFetch<OwnedSiteNewAPIAnalysisResponse>('/owned-sites/3/newapi-analysis?range=7d')
    expect(mockAnalysis.summary.customer_revenue).toBeGreaterThan(0)
    expect(mockAnalysis.daily).toHaveLength(7)
    expect(mockAnalysis.channels.length).toBeGreaterThanOrEqual(3)
  })
})
