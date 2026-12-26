import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import { beforeAll, beforeEach, describe, expect, it, vi } from 'vitest'
import Page from '@/app/page'
import { RuntimeWorkspace } from '@/app/runtime-page'
import AutoPricingPage from '@/app/auto-pricing-page'
import AnalysisPage from '@/app/analysis-page'
import AnalysisChannelsPage from '@/app/analysis-channels-page'
import { RechargeLedgerView } from '@/features/ledger/recharge-ledger-view'
import { AdaptiveDispatchPanel } from '@/features/scheduler/adaptive-dispatch-panel'
import { AIAdvisorPanel } from '@/features/scheduler/ai-advisor-panel'
import { SchedulerStrategyPanel } from '@/features/scheduler/strategy-panel'
import { UpstreamActivityCard } from '@/features/operations/upstream-activity-card'
import { ANNOUNCEMENT_DISMISSED_KEY, ANNOUNCEMENT_READ_KEY } from '@/features/operations/shared'
import { AccountPoolPanel } from '@/features/pools/pool-detail-drawer'
import { OwnedMonitorManageRow } from '@/features/pools/pool-cards'
import type {
  OHLaoAdaptiveDispatchSnapshot,
  OHLaoAIAdvisorConfig,
  OHLaoAutoPricingOverview,
  OHLaoSchedulerStrategy,
  OwnedSite,
  OwnedSiteNewAPIInstanceSnapshot,
} from '@/lib/api-types'

beforeAll(() => {
  globalThis.ResizeObserver = class ResizeObserver {
    observe() {}
    unobserve() {}
    disconnect() {}
  }
})

const mockApiFetch = vi.fn()
const mockUseOwnedSiteAccountLedger = vi.fn()

let mockIsMainInstance = true
let mockSelectedInstanceID = 'main'
let mockAutoPricingOverview: OHLaoAutoPricingOverview
let mockNewapiSnapshot: OwnedSiteNewAPIInstanceSnapshot

const newapiSite: OwnedSite = {
  id: 7,
  name: 'NewAPI 测试站',
  url: 'https://newapi.example.com',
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

vi.mock('@/lib/api', () => ({
  apiFetch: (...args: unknown[]) => mockApiFetch(...args),
  apiDownload: vi.fn(),
}))

vi.mock('@/lib/ops-workspace-context', () => ({
  useOptionalOpsWorkspace: () => ({ selectedInstanceID: mockSelectedInstanceID }),
  useOpsWorkspace: () => ({
    selectedInstanceID: mockSelectedInstanceID,
    isMainInstance: mockIsMainInstance,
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
    useChannels: () => ({ data: [], loading: false, fetching: false, error: null, refetch: vi.fn() }),
  useOwnedSites: () => ({ data: [newapiSite], loading: false, fetching: false, error: null, refetch: vi.fn() }),
  useSystemCapabilities: () => ({
    data: { sub2api_configured: true, sub2api_connected: true, },
    loading: false,
    fetching: false,
    error: null,
    refetch: vi.fn(),
  }),
  useOwnedSiteNewAPIInstanceSnapshot: (siteID: number | null, enabled = true) => ({
    data: siteID === 7 && enabled ? mockNewapiSnapshot : null,
    loading: false,
    fetching: false,
    error: null,
    refetch: vi.fn(),
  }),
  useOHLaoRuntimeSnapshot: () => ({ data: null, loading: false, error: null, refetch: vi.fn() }),
  useOHLaoRuntimeHotState: () => ({ data: null, loading: false, error: null, refetch: vi.fn() }),
  useOHLaoOfficialTelemetry: () => ({ data: null, loading: false, fetching: false, error: null, refetch: vi.fn(), forceRefetch: vi.fn() }),
  useOHLaoAutopilotOverview: () => ({ data: null, loading: false, fetching: false, error: null, refetch: vi.fn(), setData: vi.fn() }),
  useOHLaoKeyHubOverview: () => ({ data: null, loading: false, fetching: false, error: null, refetch: vi.fn(), setData: vi.fn() }),
  useOHLaoAutoPricingOverview: () => ({
    data: mockAutoPricingOverview,
    loading: false,
    fetching: false,
    error: null,
    refetch: vi.fn(),
    setData: vi.fn(),
  }),
  useOHLaoRateMonitor: () => ({
    data: null,
    loading: false,
    fetching: false,
    refreshing: false,
    error: null,
    refetch: vi.fn(),
    forceRefetch: vi.fn(),
    forceRefetchNow: vi.fn(),
  }),
  useOHLaoCashflowSummary: () => ({
    data: null,
    loading: false,
    fetching: false,
    error: null,
    refetch: vi.fn(),
    forceRefetch: vi.fn().mockResolvedValue(undefined),
  }),
  useOwnedSiteAccountLedger: (...args: unknown[]) => {
    mockUseOwnedSiteAccountLedger(...args)
    return { data: null, loading: false, fetching: false, error: null, refetch: vi.fn() }
  },
  useOHLaoRechargeLedger: () => ({
    data: {
      generated_at: '2026-12-04T08:00:00Z',
      range_start: '2026-12-01',
      range_end: '2026-12-04',
      summary: {
        channel_count: 1,
        complete_channels: 1,
        pending_channels: 0,
        range_recharge: 10,
        range_consumption: 4,
        ending_balance: 6,
        total_recharged: 10,
        negative_channels: 0,
      },
      channels: [],
      items: [
        {
          id: 1,
          channel_id: 1,
          channel_name: '上游A',
          channel_type: 'newapi',
          kind: 'recharge',
          delta_amount: 10,
          balance_after: 10,
          recorded_at: 'invalid-date-string',
          source: 'payment_orders',
        },
      ],
    },
    loading: false,
    fetching: false,
    error: null,
    refetch: vi.fn(),
  }),
  useMonitorLogs: () => ({ data: [], loading: false, fetching: false, error: null, refetch: vi.fn() }),
  useCaptchaConfigs: () => ({ data: [], loading: false, fetching: false, error: null, refetch: vi.fn() }),
  useOHLaoSchedulerAccounts: () => ({ data: null, loading: false, fetching: false, error: null, refetch: vi.fn() }),
  useOHLaoGroupStatuses: () => ({ data: [], generatedAt: null, loading: false, fetching: false, error: null, refetch: vi.fn() }),
  useOHLaoRateGuardStatus: () => ({ data: null, loading: false, fetching: false, error: null, refetch: vi.fn() }),
  useOHLaoSecurityOverview: () => ({ data: null, loading: false, fetching: false, error: null, refetch: vi.fn() }),
  }
})

const baseAdaptiveSnapshot: OHLaoAdaptiveDispatchSnapshot = {
  generated_at: '2026-12-04T08:00:00Z',
  can_write: true,
  applied_count: 0,
  counts: { healthy: 1, observe: 0, degraded: 0, open: 0, half_open: 0 },
  config: {
    enabled: true,
    cron: '*/30 * * * * *',
    mode: 'observe',
    preset: 'balanced',
    priorityProfile: 'profit',
    enabled_group_ids: [],
    autoPriority: true,
    autoPause: true,
    autoRecover: true,
    balance_guard_enabled: true,
    half_open_probe_enabled: false,
    emergencyManual: false,
    emergencyAuto: false,
    rateGuardRecoveryMargin: 0.01,
    queueGuardEnabled: true,
    minAvailablePerGroup: 2,
    queueDepthThreshold: 100,
    minRequests1m: 10,
    observeErrors1m: 3,
    observeErrorRate: 0.1,
    degradeErrors1m: 5,
    degradeErrorRate: 0.2,
    openErrors1m: 10,
    openErrorRate: 0.5,
    degradeConsecutive: 3,
    openConsecutive: 8,
    probeSuccesses1m: 3,
    stableSuccesses15m: 10,
    recoveryErrorRate15m: 0.05,
    shortSlowMinRequests1m: 3,
    shortSlowTTFTP90Ms: 20000,
    longSlowMinRequests15m: 5,
    longSlowTTFTP90Ms: 12000,
    confirmationSeconds: 60,
    cooldownSeconds: 300,
    observePriority: 300,
    degradedPriority: 600,
    openPriority: 999,
    runTimeoutSeconds: 8,
  },
  run: {
    id: 1,
    last_run_at: '2026-12-04T08:00:00Z',
    mode: 'observe',
    write_enabled: true,
    accounts: 0,
    decisions: 0,
    applied: 0,
    blocked: 0,
    planned_changes: 0,
    duration_ms: 10,
  },
  states: [],
  events: [],
}

const baseAdvisorConfig: OHLaoAIAdvisorConfig = {
  enabled: true,
  auto_schedule: false,
  base_url: 'https://api.openai.com/v1',
  model: 'gpt-4o-mini',
  api_key_configured: true,
  authority: 'advisory',
  effective_authority: 'advisory',
  automatic_actions_enabled: false,
  interval_minutes: 5,
  timeout_seconds: 30,
  max_output_tokens: 800,
  daily_token_budget: 500000,
  daily_tokens_used: 0,
  confidence_threshold: 0.75,
  recent_runs: [],
  last_run: {
    id: 1,
    trigger: 'manual',
    model: 'gpt-4o-mini',
    started_at: '2026-12-04T08:00:00Z',
    duration_ms: 120,
    input_accounts: 0,
    prompt_tokens: 0,
    completion_tokens: 0,
    total_tokens: 0,
    status: 'completed',
    result: {
      generated_at: '2026-12-04T08:00:00Z',
      summary: '评估完成',
      confidence: 0.88,
      automatic_actions_applied: false,
      recommendations: null as unknown as [],
    },
  },
}

const baseStrategy: OHLaoSchedulerStrategy = {
  advanced_enabled: false,
  sticky_weighted_enabled: false,
  subscription_priority_enabled: false,
  allow_ungrouped_key_scheduling: false,
  default_concurrency: 5,
  lb_top_k: 4,
  weights: [{ key: 'load', label: '负载', value: 1 }],
  priority_presets: [],
  outbox_backlog: 0,
  runtime: {
    sampled_at: '2026-12-04T08:00:00Z',
    concurrency_queue_depth: 0,
    account_switch_count: 0,
  },
  openai_fast_policy: {
    enabled: false,
    force_priority: false,
    rule_count: 0,
    summary: '',
    rules: [],
  },
}

const baseAutoPricingOverview: OHLaoAutoPricingOverview = {
  generated_at: '2026-12-04T08:00:00Z',
  sub2api_connected: true,
  can_write: true,
  policy: {
    enabled: false,
    mode: 'observe',
    min_available_accounts: 2,
    markup_percent: 10,
    min_margin: 0.05,
    max_rate_multiplier: 5,
    round_step: 0.01,
    cooldown_seconds: 300,
    auto_restore_baseline: true,
    notify_on_adjust: true,
    group_rules: [],
  },
  summary: {
    total_groups: 0,
    needs_raise_count: 0,
    elevated_groups_count: 0,
    restore_ready_count: 0,
    capped_blocked_count: 0,
    recent_recovered_total: 0,
  },
  groups: [],
  events: [],
}

describe('audit-pages-resilience', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    mockIsMainInstance = true
    mockSelectedInstanceID = 'main'
    mockAutoPricingOverview = structuredClone(baseAutoPricingOverview)
    mockNewapiSnapshot = {
      generated_at: '2026-12-04T08:00:00Z',
      source: { connected: true },
      site_id: 7,
      site_name: 'NewAPI 测试站',
      summary: {
        customers: 1,
        active_customers: 1,
        channels: 1,
        active_channels: 1,
        tokens: 1,
        today_requests: 1,
        today_revenue: 0.5,
        today_errors: 0,
      },
      channels: [],
      recent_usage: [
        {
          id: 1,
          created_at: null as unknown as number,
          username: 'alice',
          model: 'gpt-4o',
          channel_name: '通道A',
          amount: 0.1,
          duration_ms: 200,
          stream: true,
        },
        {
          id: 2,
          created_at: Number.NaN,
          username: 'bob',
          model: 'claude-3-7',
          channel_name: '通道B',
          amount: 0.2,
          duration_ms: 300,
          stream: false,
        },
      ],
    }
  })

  it('P0-1: guards invalid/null created_at timestamps in NewAPI home and runtime views without RangeError', () => {
    mockIsMainInstance = false
    mockSelectedInstanceID = 'site:7'

    expect(() => {
      render(
        <MemoryRouter>
          <Page />
        </MemoryRouter>,
      )
    }).not.toThrow()
    expect(screen.getAllByText('—').length).toBeGreaterThanOrEqual(2)

    expect(() => {
      render(
        <MemoryRouter>
          <RuntimeWorkspace view="overview" />
        </MemoryRouter>,
      )
    }).not.toThrow()
    expect(screen.getByText(/通道A · —/)).toBeInTheDocument()
  })

  it('P0-2: preserves dirty form drafts across background snapshot refreshes and guards null AI recommendations', () => {
    const confirm = vi.fn().mockResolvedValue(true)

    // 1. AdaptiveDispatchPanel
    const { rerender: rerenderAdaptive } = render(
      <AdaptiveDispatchPanel
        snapshot={baseAdaptiveSnapshot}
        groups={[]}
        loading={false}
        confirm={confirm}
        onSaved={vi.fn()}
      />,
    )
    fireEvent.click(screen.getByRole('button', { name: /策略参数/ }))
    fireEvent.click(screen.getByRole('button', { name: '激进' }))
    expect(screen.getByText(/30s 确认/)).toBeInTheDocument()

    // Background refresh returns a fresh snapshot object with slightly changed server config
    rerenderAdaptive(
      <AdaptiveDispatchPanel
        snapshot={{
          ...structuredClone(baseAdaptiveSnapshot),
          generated_at: '2026-12-04T08:01:00Z',
          config: { ...baseAdaptiveSnapshot.config, confirmationSeconds: 75 },
        }}
        groups={[]}
        loading={false}
        confirm={confirm}
        onSaved={vi.fn()}
      />,
    )
    expect(screen.getByText(/30s 确认/)).toBeInTheDocument()

    // 2. AIAdvisorPanel (with recommendations: null)
    const { rerender: rerenderAdvisor } = render(
      <AIAdvisorPanel
        snapshot={baseAdvisorConfig}
        loading={false}
        onChanged={vi.fn()}
      />,
    )
    expect(screen.getByText('0 条建议')).toBeInTheDocument()
    const baseUrlInput = screen.getByDisplayValue('https://api.openai.com/v1')
    fireEvent.change(baseUrlInput, { target: { value: 'https://custom.example.com/v1' } })

    rerenderAdvisor(
      <AIAdvisorPanel
        snapshot={{ ...structuredClone(baseAdvisorConfig), model: 'gpt-4.1' }}
        loading={false}
        onChanged={vi.fn()}
      />,
    )
    expect(screen.getByDisplayValue('https://custom.example.com/v1')).toBeInTheDocument()

    // 3. SchedulerStrategyPanel
    const { rerender: rerenderStrategy } = render(
      <SchedulerStrategyPanel
        strategy={baseStrategy}
        canWrite={true}
        confirm={confirm}
        onSaved={vi.fn()}
      />,
    )
    fireEvent.click(screen.getByRole('button', { name: /均衡/ }))
    expect(screen.getByText('草稿未保存')).toBeInTheDocument()

    rerenderStrategy(
      <SchedulerStrategyPanel
        strategy={{ ...structuredClone(baseStrategy), lb_top_k: 6 }}
        canWrite={true}
        confirm={confirm}
        onSaved={vi.fn()}
      />,
    )
    expect(screen.getByText('草稿未保存')).toBeInTheDocument()

    // 4. AutoPricingPage
    const { rerender: rerenderPricing } = render(
      <MemoryRouter>
        <AutoPricingPage />
      </MemoryRouter>,
    )
    const minAvailInput = screen.getByLabelText('最低可用账号数') as HTMLInputElement
    fireEvent.change(minAvailInput, { target: { value: '7' } })
    expect(minAvailInput.value).toBe('7')

    mockAutoPricingOverview = {
      ...structuredClone(baseAutoPricingOverview),
      generated_at: '2026-12-04T08:02:00Z',
      policy: { ...baseAutoPricingOverview.policy, min_available_accounts: 4 },
    }
    rerenderPricing(
      <MemoryRouter>
        <AutoPricingPage />
      </MemoryRouter>,
    )
    expect((screen.getByLabelText('最低可用账号数') as HTMLInputElement).value).toBe('7')
  })

  it('P0-3: survives corrupted non-array or non-string localStorage in UpstreamActivityCard', () => {
    window.localStorage.setItem(ANNOUNCEMENT_READ_KEY, JSON.stringify({ corrupted: true }))
    window.localStorage.setItem(ANNOUNCEMENT_DISMISSED_KEY, JSON.stringify([123, null, 'valid-id']))

    expect(() => {
      render(
        <UpstreamActivityCard
          announcements={[
            {
              id: 1,
              channel_id: 1,
              source_key: 'rss',
              title: '系统公告',
              content: '正常内容',
              link: 'https://status.example.com/1',
              published_at: '2026-12-04T08:00:00Z',
              first_seen_at: '2026-12-04T08:00:00Z',
            },
          ]}
          changes={[]}
          channels={[]}
          loading={false}
          onRefresh={vi.fn()}
        />,
      )
    }).not.toThrow()

    expect(screen.getByText('系统公告')).toBeInTheDocument()

    // Also verify invalid raw JSON string
    window.localStorage.setItem(ANNOUNCEMENT_READ_KEY, '{bad-json')
    expect(() => {
      render(
        <UpstreamActivityCard
          announcements={[]}
          changes={[]}
          channels={[]}
          loading={false}
          onRefresh={vi.fn()}
        />,
      )
    }).not.toThrow()
  })

  it('P0-4: disables export button and avoids crash when items is null in AnalysisPage and AnalysisChannelsPage', async () => {
    mockApiFetch.mockResolvedValue({
      generated_at: '2026-12-04T08:00:00Z',
      range_key: 'month',
      range_label: '本月',
      range_start: '2026-12-01',
      range_end: '2026-12-04',
      pending_dates: [],
      items: null,
      channel_summary: null,
      summary: null,
    })

    render(
      <MemoryRouter>
        <AnalysisPage />
      </MemoryRouter>,
    )
    fireEvent.click(screen.getByRole('button', { name: '本月' }))
    await waitFor(() => {
      expect(mockApiFetch).toHaveBeenCalled()
    })
    const analysisExportBtn = screen.getByRole('button', { name: /导出 Excel/ })
    expect(analysisExportBtn).toBeDisabled()

    mockApiFetch.mockClear()
    render(
      <MemoryRouter>
        <AnalysisChannelsPage />
      </MemoryRouter>,
    )
    await waitFor(() => {
      expect(mockApiFetch).toHaveBeenCalled()
    })
    const channelsExportBtns = screen.getAllByRole('button', { name: /导出 Excel/ })
    for (const btn of channelsExportBtns) {
      expect(btn).toBeDisabled()
    }
  })

  it('P1/P2: lazy-mounts AccountLedgerTab on expand, filters javascript: pool links, and handles invalid RechargeLedger dates', () => {
    // 1. AccountPoolPanel lazy ledger mount
    render(
      <AccountPoolPanel
        accounts={[]}
        groups={[]}
        source={{ connected: true }}
        accountPoolSites={[newapiSite]}
        loading={false}
        checking={null}
        deleting={null}
        onEdit={vi.fn()}
        onCheck={vi.fn()}
        onDelete={vi.fn()}
      />,
    )
    expect(mockUseOwnedSiteAccountLedger).not.toHaveBeenCalled()

    const detailsEl = screen.getByText('开源号池与网关联合总账').closest('details')
    expect(detailsEl).not.toBeNull()
    if (detailsEl) {
      detailsEl.open = true
      fireEvent(detailsEl, new Event('toggle'))
    }
    expect(mockUseOwnedSiteAccountLedger).toHaveBeenCalled()

    // 2. OwnedMonitorManageRow blocks javascript: URL
    const unsafeSite: OwnedSite = {
      ...newapiSite,
      id: 99,
      name: 'Unsafe Pool',
      url: 'javascript:alert(1)',
    }
    const { container } = render(
      <OwnedMonitorManageRow
        site={unsafeSite}
        checking={null}
        deleting={null}
        onEdit={vi.fn()}
        onCheck={vi.fn()}
        onDelete={vi.fn()}
      />,
    )
    expect(container.querySelector('a[href^="javascript:"]')).toBeNull()
    expect(screen.getByText('javascript:alert(1)')).toBeInTheDocument()

    // 3. RechargeLedgerView handles invalid date string in events view without RangeError
    expect(() => {
      render(
        <MemoryRouter>
          <RechargeLedgerView view="events" />
        </MemoryRouter>,
      )
    }).not.toThrow()
    expect(screen.getAllByText('—').length).toBeGreaterThanOrEqual(1)
  })
})
