import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import { afterEach, describe, expect, it, vi } from 'vitest'
import SecurityPage from '@/app/security-page'
import * as apiModule from '@/lib/api'
import type { SecurityOverviewResponse } from '@/lib/api-types'

const sampleOverview: SecurityOverviewResponse = {
  generated_at: '2026-12-01T17:30:00Z',
  window: '1h',
  window_label: '近 1 小时',
  score: 68,
  overall_status: 'critical',
  critical_count: 1,
  high_count: 1,
  warning_count: 0,
  active_alert_count: 2,
  capabilities: {
    sub2api_connected: true,
    available_tables: ['ops_system_metrics', 'audit_logs'],
  },
  policy: {
    enabled: true,
    auto_notify: true,
    notify_min_severity: 'high',
    cooldown_minutes: 15,
    cpu_percent_threshold: 85,
    memory_percent_threshold: 88,
    queue_depth_threshold: 40,
    db_waiting_threshold: 5,
    brute_force_401_threshold: 60,
    invalid_key_reject_threshold: 80,
    ip_burst_requests_threshold: 600,
    qps_anomaly_threshold: 80,
    bulk_register_domain_threshold: 5,
    bulk_register_prefix_threshold: 4,
    high_cost_user_usd_threshold: 50,
    high_value_redeem_usd_threshold: 100,
    payment_cancel_burst_threshold: 5,
    large_payment_usd_threshold: 500,
    key_multi_ip_threshold: 5,
    ops_blocked_login_threshold: 5,
    retain_days: 30,
    trusted_ips: ['198.51.100.10'],
  },
  server_health: {
    healthy: true,
    cpu_usage_percent: 42,
    memory_usage_percent: 55,
    db_ok: true,
    redis_ok: true,
    db_conn_waiting: 0,
    concurrency_queue_depth: 1,
    goroutine_count: 90,
    qps: 18.5,
    upstream_429_count: 2,
    upstream_529_count: 0,
    ops_mem_alloc_mb: 34,
    ops_goroutines: 22,
  },
  defense_cards: [
    {
      category: 'brute_force',
      label: '字典爆破',
      status: 'critical',
      alert_count: 1,
      primary_value: '1 个爆破警报',
      sub_text: '可疑来源 IP 榜共 1 个',
      plain_tip: '识别登录与 Key 爆破。',
    },
    {
      category: 'ddos_flood',
      label: 'CC 刷量防护',
      status: 'healthy',
      alert_count: 0,
      primary_value: '运行正常',
      sub_text: '近 15 分钟无异常刷量',
      plain_tip: '拦截异常高频请求。',
    },
  ],
  alerts: [
    {
      id: 11,
      fingerprint: 'sub2_auth_brute:198.51.100.20',
      category: 'brute_force',
      category_label: '字典爆破',
      severity: 'critical',
      title: 'Sub2API 账号密码爆破攻击 (198.51.100.20)',
      summary: '连续触发 120 次 401 鉴权失败。',
      plain_explain: '有外部脚本正在用字典尝试碰撞管理员与用户登录密码。',
      action_guide: '建议复制右侧 Nginx deny 命令在网关层拉黑来源 IP。',
      target: '198.51.100.20',
      target_accounts: ['admin@sub2api.local (不存在 ×120)'],
      source_ips: ['198.51.100.20 (×120)'],
      sample_path: '/api/v1/auth/login',
      sample_user_agent: 'Go-http-client/2.0',
      nginx_deny_snippet: 'deny 198.51.100.20;',
      metric_value: 120,
      threshold: 60,
      occurrence_count: 3,
      acknowledged: false,
      first_seen_at: '2026-12-01T17:10:00Z',
      last_seen_at: '2026-12-01T17:30:00Z',
    },
  ],
  suspicious_ips: [
    {
      client_ip: '198.51.100.20',
      total_hits: 120,
      reject_hits: 0,
      auth_401_hits: 120,
      invalid_key_hits: 0,
      usage_requests: 0,
      ops_login_failures: 0,
      ops_blocked: false,
      risk_level: 'high',
      reasons: ['登录连续失败 120 次'],
      known_audit_users: ['vip@example.com (#772)'],
      plain_hint: '高频 401 爆破',
      nginx_deny_snippet: 'deny 198.51.100.20;',
      last_seen_at: '2026-12-01T17:30:00Z',
    },
  ],
  fund_anomalies: [],
  payment_anomalies: [],
  bulk_registrations: [],
  key_abuses: [],
  admin_audits: [],
  posture_checks: [
    {
      key: 'ops_auth',
      title: '控制台密码保护',
      status: 'pass',
      summary: '已开启鉴权与限流',
      beginner_tip: '请使用 16 位以上强密码',
    },
  ],
  glossary: [
    {
      term: 'invalid_api_key',
      category: '安全防护与反代',
      plain_title: '无效密钥访问',
      explanation: '入口拒绝了不存在的 sk- Key。',
      action_tip: '核实 IP 是否在字典扫库',
    },
    {
      term: '403 Forbidden',
      category: 'HTTP 4xx 客户端与权限',
      plain_title: '权限不足或风控/地区拦截',
      explanation: '身份已识别但无权访问模型或遭 WAF/地区节点拒绝。',
      action_tip: '核对分组授权、IP 白名单或切换合规出口',
    },
    {
      term: '405 Method Not Allowed',
      category: 'HTTP 4xx 客户端与权限',
      plain_title: 'HTTP 请求方法不被当前接口允许',
      explanation: 'POST 接口收到 GET 请求或反代 301 重定向降级了请求方法。',
      action_tip: '填写完整 https 推理路径，避免浏览器直接 GET 访问',
    },
  ],
}

let mockedOverview: SecurityOverviewResponse = sampleOverview
let mockIsMainInstance = true
let lastRequestedWindow = ''

vi.mock('@/lib/ops-workspace-context', () => ({
  useOpsWorkspace: () => ({
    selectedInstanceID: mockIsMainInstance ? 'main' : 'site:7',
    isMainInstance: mockIsMainInstance,
    selectInstance: vi.fn(),
  }),
}))

vi.mock('@/lib/queries', () => ({
  useOHLaoSecurityOverview: (window = '24h') => {
    lastRequestedWindow = window
    return {
      data: mockedOverview,
      loading: false,
      fetching: false,
      error: null,
      refetch: vi.fn(),
      forceRefetch: vi.fn().mockResolvedValue(undefined),
      setData: vi.fn(),
    }
  },
}))

describe('SecurityPage', () => {
  afterEach(() => {
    mockIsMainInstance = true
    vi.restoreAllMocks()
  })

  it('renders security score, defense cards, plain explanation and glossary tabs', () => {
    mockedOverview = sampleOverview
    render(
      <MemoryRouter>
        <SecurityPage />
      </MemoryRouter>,
    )

    expect(screen.getByText('实时安全防护与威胁响应中心')).toBeInTheDocument()
    expect(lastRequestedWindow).toBe('24h')
    expect(screen.getByRole('button', { name: '7 天' })).toBeInTheDocument()
    expect(screen.getByRole('button', { name: '30 天' })).toBeInTheDocument()
    expect(screen.getByText('目标: admin@sub2api.local (不存在 ×120)')).toBeInTheDocument()
    expect(screen.getByText('接口: /api/v1/auth/login')).toBeInTheDocument()
    expect(screen.getByText('客户端: Go-http-client/2.0')).toBeInTheDocument()
    const criticalDefenseCard = screen.getByRole('button', { name: /字典爆破/ })
    expect(criticalDefenseCard).toHaveClass('ops-card-breathe-danger')
    const healthyDefenseCard = screen.getByRole('button', { name: /CC 刷量防护/ })
    expect(healthyDefenseCard).toHaveClass('ops-card-breathe-success')
    expect(screen.getByText('68')).toBeInTheDocument()
    expect(screen.getByText('Sub2API 账号密码爆破攻击 (198.51.100.20)')).toBeInTheDocument()
    expect(screen.getByText('有外部脚本正在用字典尝试碰撞管理员与用户登录密码。')).toBeInTheDocument()
    expect(screen.getByText('建议复制右侧 Nginx deny 命令在网关层拉黑来源 IP。')).toBeInTheDocument()
    expect(screen.queryByText('白话解释（发生了什么）')).not.toBeInTheDocument()
    expect(screen.queryByText('新手止血建议（怎么处理）')).not.toBeInTheDocument()

    // 切到可疑攻击 IP 榜
    fireEvent.mouseDown(screen.getByRole('tab', { name: /可疑攻击 IP 榜/ }))
    fireEvent.click(screen.getByRole('tab', { name: /可疑攻击 IP 榜/ }))
    expect(screen.getByText('deny 198.51.100.20;')).toBeInTheDocument()
    expect(screen.getByText('关联活跃用户: vip@example.com (#772)')).toBeInTheDocument()

    // 切到新手体检与 Sub2API 白话百科
    fireEvent.mouseDown(screen.getByRole('tab', { name: /新手体检与 Sub2API 白话百科/ }))
    fireEvent.click(screen.getByRole('tab', { name: /新手体检与 Sub2API 白话百科/ }))
    expect(screen.getByText('invalid_api_key')).toBeInTheDocument()
    expect(screen.getByText('无效密钥访问')).toBeInTheDocument()
    expect(screen.getByText('403 Forbidden')).toBeInTheDocument()
    expect(screen.getByText('405 Method Not Allowed')).toBeInTheDocument()

    // 分类胶囊筛选
    fireEvent.click(screen.getByRole('button', { name: /HTTP 4xx 客户端与权限 \(2\)/ }))
    expect(screen.queryByText('invalid_api_key')).not.toBeInTheDocument()
    expect(screen.getByText('403 Forbidden')).toBeInTheDocument()

    // 关键字搜索过滤与重置
    const searchInput = screen.getByPlaceholderText(/搜索状态码或报错/)
    fireEvent.change(searchInput, { target: { value: '405' } })
    expect(screen.getByText('405 Method Not Allowed')).toBeInTheDocument()
    expect(screen.queryByText('403 Forbidden')).not.toBeInTheDocument()

    fireEvent.change(searchInput, { target: { value: 'not-found-keyword-xyz' } })
    expect(screen.getByText(/未找到匹配的报错码或术语/)).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: '重置筛选' }))
    expect(screen.getByText('invalid_api_key')).toBeInTheDocument()
    expect(screen.getByText('403 Forbidden')).toBeInTheDocument()
  })

  it('survives null array fields returned from legacy API responses', () => {
    mockedOverview = {
      ...sampleOverview,
      defense_cards: null as unknown as SecurityOverviewResponse['defense_cards'],
      alerts: null as unknown as SecurityOverviewResponse['alerts'],
      suspicious_ips: null as unknown as SecurityOverviewResponse['suspicious_ips'],
      fund_anomalies: null as unknown as SecurityOverviewResponse['fund_anomalies'],
      payment_anomalies: null as unknown as SecurityOverviewResponse['payment_anomalies'],
      bulk_registrations: null as unknown as SecurityOverviewResponse['bulk_registrations'],
      key_abuses: null as unknown as SecurityOverviewResponse['key_abuses'],
      admin_audits: null as unknown as SecurityOverviewResponse['admin_audits'],
      posture_checks: null as unknown as SecurityOverviewResponse['posture_checks'],
      glossary: null as unknown as SecurityOverviewResponse['glossary'],
    }
    render(
      <MemoryRouter>
        <SecurityPage />
      </MemoryRouter>,
    )
    expect(screen.getByText(/可疑攻击 IP 榜 \(0\)/)).toBeInTheDocument()
    expect(screen.getByText(/资金与支付异动 \(0\)/)).toBeInTheDocument()
    expect(screen.getByText(/批量注册与审计 \(0\)/)).toBeInTheDocument()
  })

  it('supports adding suspicious IP to trusted whitelist and removing existing whitelist entry', async () => {
    mockedOverview = sampleOverview
    const apiSpy = vi.spyOn(apiModule, 'apiFetch').mockResolvedValue({
      ...sampleOverview.policy,
      trusted_ips: ['198.51.100.10', '198.51.100.20'],
    })

    render(
      <MemoryRouter>
        <SecurityPage />
      </MemoryRouter>,
    )

    fireEvent.mouseDown(screen.getByRole('tab', { name: /可疑攻击 IP 榜/ }))
    fireEvent.click(screen.getByRole('tab', { name: /可疑攻击 IP 榜/ }))

    expect(screen.getByText('198.51.100.10')).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: '加入白名单' }))

    await waitFor(() => {
      expect(apiSpy).toHaveBeenCalledWith(
        '/ohlao/security/policy',
        expect.objectContaining({
          method: 'PUT',
          body: expect.stringContaining('"198.51.100.20"'),
        }),
      )
    })

    fireEvent.click(screen.getByRole('button', { name: '移除白名单 198.51.100.10' }))
    await waitFor(() => {
      expect(apiSpy).toHaveBeenCalledTimes(2)
    })
  })

  it('shows InstanceDataNotice when detached secondary instance is selected', () => {
    mockIsMainInstance = false
    render(
      <MemoryRouter>
        <SecurityPage />
      </MemoryRouter>,
    )
    expect(screen.getByText('当前副站尚未接入安全防护中心')).toBeInTheDocument()
  })
})
