import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import { AdaptiveDispatchPanel } from '@/features/scheduler/adaptive-dispatch-panel'
import type { OHLaoAdaptiveDispatchSnapshot, OHLaoSchedulerGroup } from '@/lib/api-types'
import * as apiModule from '@/lib/api'

const mockSnapshot: OHLaoAdaptiveDispatchSnapshot = {
  generated_at: '2026-11-29T08:00:00Z',
  can_write: true,
  applied_count: 1,
  counts: {
    healthy: 1,
    observe: 1,
    degraded: 0,
    open: 0,
    half_open: 0,
  },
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
    half_open_probe_enabled: true,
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
    last_run_at: '2026-11-29T07:59:30Z',
    mode: 'observe',
    write_enabled: true,
    accounts: 2,
    decisions: 2,
    applied: 0,
    blocked: 0,
    planned_changes: 1,
    duration_ms: 42,
  },
  states: [
    {
      account_id: 1,
      account_name: 'DemoUpstream-01',
      platform: 'newapi',
      state: 'healthy',
      recommended_state: 'observe',
      action_applied: false,
      baseline_priority: 20,
      auto_priority: 0,
      has_baseline_priority: true,
      priority_applied: true,
      pause_applied: false,
      actual_priority: 20,
      actual_available: true,
      planned_priority: 300,
      planned_available: true,
      planned_action: 'priority',
      planned_reason: '低余额提前平滑降权',
      planned_changed: true,
      planned_blocked: false,
      consecutive_failures: 0,
      probe_successes: 0,
      attempts_1m: 20,
      successes_1m: 20,
      hard_errors_1m: 0,
      soft_errors_1m: 0,
      rate_limit_errors_1m: 0,
      model_errors_1m: 0,
      source_error_rate_1m: 0,
      attempts_15m: 100,
      successes_15m: 100,
      source_errors_15m: 0,
      source_error_rate_15m: 0,
      short_ttft_p90_ms: 850,
      long_ttft_p90_ms: 900,
      short_slow: false,
      long_slow: false,
      profit_known: true,
      profit_margin_1h: 0.365,
      profit_per_request_1h: 0.012,
      cost_source: 'ledger_daily',
      discount_rate: 0.7,
      updated_at: '2026-11-29T07:59:30Z',
    },
  ],
  events: [
    {
      id: 10,
      account_id: 1,
      account_name: 'DemoUpstream-01',
      group_names: 'default-group',
      action: 'priority',
      previous_priority: 20,
      target_priority: 300,
      reason: '低余额平滑降权',
      mode: 'priority',
      created_at: '2026-11-29T07:55:00Z',
    },
  ],
}

const mockGroups: OHLaoSchedulerGroup[] = [
  { id: 10, name: 'group-alpha', platform: 'openai', status: 'active', rate_multiplier: 1 },
  { id: 20, name: 'group-beta', platform: 'anthropic', status: 'active', rate_multiplier: 1 },
]

describe('AdaptiveDispatchPanel', () => {
  it('renders presets, gray group chips, audit events, rollback button, and excludes shadow mode', async () => {
    const confirm = vi.fn().mockResolvedValue(true)
    const onSaved = vi.fn()
    const apiSpy = vi.spyOn(apiModule, 'apiFetch').mockResolvedValue({
      rolled_back: 1,
      failed: 0,
      errors: [],
      snapshot: { ...mockSnapshot, applied_count: 0 },
    })

    render(
      <AdaptiveDispatchPanel
        snapshot={mockSnapshot}
        groups={mockGroups}
        loading={false}
        confirm={confirm}
        onSaved={onSaved}
      />,
    )

    expect(screen.queryByText(/影子/)).not.toBeInTheDocument()
    expect(screen.getByText(/近期自动变更审计流水/)).toBeInTheDocument()
    expect(screen.getByText(/五态健康池分布/)).toBeInTheDocument()
    expect(screen.getByText('36.5%')).toBeInTheDocument()
    expect(screen.getByText('日账实测 · 0.70x')).toBeInTheDocument()
    expect(screen.getByText('P20 → P300')).toBeInTheDocument()

    // Expand progressive strategy controls, switch preset to aggressive and verify threshold hint/state changes
    fireEvent.click(screen.getByRole('button', { name: /策略参数/ }))
    fireEvent.click(screen.getByRole('button', { name: '激进' }))
    expect(screen.getByText(/30s 确认/)).toBeInTheDocument()

    // Toggle gray group chip
    fireEvent.click(screen.getByRole('button', { name: 'group-alpha' }))
    expect(screen.getByText(/仅对已选 1 个分组生效/)).toBeInTheDocument()

    // Click recalibrate baseline button
    fireEvent.click(screen.getByRole('button', { name: /校准基线/ }))
    await waitFor(() => {
      expect(apiSpy).toHaveBeenCalledWith('/ohlao/scheduler/adaptive/recalibrate', { method: 'POST' })
    })

    // Wait for recalibrate finally flush to clear busy before clicking rollback
    const rollbackBtn = screen.getByRole('button', { name: /一键回滚人工基线/ })
    await waitFor(() => {
      expect(rollbackBtn).toBeEnabled()
    })

    // Click rollback baseline button
    fireEvent.click(rollbackBtn)
    await waitFor(() => {
      expect(apiSpy).toHaveBeenCalledWith('/ohlao/scheduler/adaptive/rollback', { method: 'POST' })
    })
    expect(onSaved).toHaveBeenCalled()
    apiSpy.mockRestore()
  }, 15_000)
})
