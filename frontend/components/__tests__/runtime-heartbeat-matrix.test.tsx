import { render, screen } from '@testing-library/react'
import { describe, expect, it } from 'vitest'
import { HeartbeatMatrixPanel } from '@/app/runtime-page'
import type { OHLaoJobHeartbeat, OHLaoServerStatus } from '@/lib/api-types'

const sampleHeartbeats: OHLaoJobHeartbeat[] = [
  {
    job_name: 'ops_metrics_collector',
    last_success_at: '2026-12-03T11:55:00Z',
    last_duration_ms: 18,
    last_result: 'collected 35 rows',
  },
  {
    job_name: 'ops_alert_evaluator',
    last_success_at: '2026-12-03T11:55:00Z',
    last_duration_ms: 9,
  },
  {
    job_name: 'ops_preaggregation_hourly',
    last_success_at: '2026-12-03T11:50:00Z',
    last_duration_ms: 42,
  },
  {
    job_name: 'ops_preaggregation_daily',
    last_success_at: '2026-12-03T11:00:00Z',
    last_duration_ms: 120,
  },
  {
    job_name: 'ops_cleanup',
    last_success_at: '2026-12-03T10:00:00Z',
    last_error_at: '2026-12-03T11:58:00Z',
    last_error: 'lock timeout',
    last_duration_ms: 305,
  },
]

const sampleServer: OHLaoServerStatus = {
  healthy: true,
  stale: false,
  goroutine_count: 148,
  cpu_usage_percent: 12.5,
  memory_usage_percent: 43.2,
  redis_ok: true,
  redis_conn_idle: 8,
  redis_conn_total: 10,
  db_ok: true,
  db_conn_active: 3,
  db_conn_idle: 9,
  concurrency_queue_depth: 2,
}

describe('HeartbeatMatrixPanel', () => {
  it('renders 5 daemon job heartbeats and queue/PG tile in expanded matrix without collapsible gaps', () => {
    render(<HeartbeatMatrixPanel items={sampleHeartbeats} server={sampleServer} />)

    expect(screen.getByText('守护任务心跳')).toBeInTheDocument()
    expect(screen.getByText('4/5 正常')).toBeInTheDocument()
    expect(screen.getByText('DB 连接 3/12')).toBeInTheDocument()

    expect(screen.getByText('指标采集')).toBeInTheDocument()
    expect(screen.getByText('告警评估')).toBeInTheDocument()
    expect(screen.getByText('小时聚合')).toBeInTheDocument()
    expect(screen.getByText('每日聚合')).toBeInTheDocument()
    expect(screen.getByText('日志清理')).toBeInTheDocument()
    expect(screen.getByText('lock timeout')).toBeInTheDocument()

    expect(screen.getByText('并发队列 / PG')).toBeInTheDocument()
    expect(screen.getByText('队列 2 · 活跃 3')).toBeInTheDocument()
  })
})
