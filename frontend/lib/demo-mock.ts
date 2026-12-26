/**
 * GitHub Pages 免费在线交互演示专用模拟数据源（仅在 VITE_DEMO_MODE=true 时打包启用）。
 *
 * 严格遵循开源隐私原则：所有站点、账号、金额、密钥掩码与 RFC 5737 演示 IP 均为完全虚构数据，
 * 生产构建下由 Vite 静态条件编译完全剔除（0 字节进入生产包）。
 */

import type {
  Channel,
  ChannelKeyWorkspaceResponse,
  OHLaoAIAdvisorConfig,
  OHLaoAdaptiveDispatchSnapshot,
  OHLaoAutoPricingOverview,
  OHLaoGroupStatusItem,
  OHLaoModelSyncSelection,
  OHLaoRealModelPricingSnapshot,
  OHLaoSchedulerSnapshot,
  OHLaoSubscriptionLedgerSnapshot,
  SystemAdaptiveDispatchConfig,
  SystemBackupStatus,
  SystemCapabilities,
  SystemConfigResponse,
} from "@/lib/api-types"
import type { AccountingSourceStatus } from "@/lib/queries"

export const DEMO_AUTH_USERNAME = "demo"
export const DEMO_AUTH_PASSWORD = "demo123456"
const DEMO_AUTH_TOKEN = "ops-demo-session-v1"
const DEMO_TOKEN_STORAGE_KEY = "uh_token"

function readDemoSessionToken(): string | null {
  if (typeof window === "undefined") return null
  try {
    return (
      window.sessionStorage.getItem(DEMO_TOKEN_STORAGE_KEY) ??
      window.localStorage.getItem(DEMO_TOKEN_STORAGE_KEY)
    )
  } catch {
    return null
  }
}

function demoUnauthorizedError(message = "Unauthorized"): Error & { status: number } {
  const err = new Error(message) as Error & { status: number }
  err.status = 401
  return err
}

function isoDaysAgo(daysAgo: number, hour = 10, minute = 0): string {
  const d = new Date()
  d.setUTCDate(d.getUTCDate() - daysAgo)
  d.setUTCHours(hour, minute, 0, 0)
  return d.toISOString()
}

function dateDaysAgo(daysAgo: number): string {
  const d = new Date(Date.now() + 8 * 3600 * 1000)
  d.setUTCDate(d.getUTCDate() - daysAgo)
  return d.toISOString().slice(0, 10)
}

function isoMinutesAgo(minutesAgo: number): string {
  return new Date(Date.now() - minutesAgo * 60 * 1000).toISOString()
}

const DEMO_CHANNELS = [
  {
    id: 101,
    name: "Acme Relay",
    type: "sub2api",
    site_url: "https://relay.acme-demo.example",
    username: "ops-acme",
    sort_order: 1,
    credential_mode: "password",
    token_kind: "access_token",
    login_extra_params: "",
    turnstile_enabled: false,
    ignore_announcements: false,
    subscription_enabled: false,
    proxy_enabled: false,
    balance_threshold: 300,
    recharge_multiplier: 1,
    recharge_multiplier_mode: "auto",
    discount_rate: 0.78,
    non_beijing_day_reset: false,
    monitor_enabled: true,
    last_balance: 1482.5,
    last_balance_at: isoMinutesAgo(2),
    today_cost: 412.8,
    total_cost: 14280.4,
    created_at: isoDaysAgo(90),
    updated_at: isoMinutesAgo(2),
  },
  {
    id: 102,
    name: "CloudPeak API",
    type: "newapi",
    site_url: "https://api.cloudpeak-demo.example",
    username: "ops-peak",
    sort_order: 2,
    credential_mode: "password",
    token_kind: "access_token",
    login_extra_params: "",
    turnstile_enabled: false,
    ignore_announcements: false,
    subscription_enabled: false,
    proxy_enabled: false,
    balance_threshold: 200,
    recharge_multiplier: 1,
    recharge_multiplier_mode: "auto",
    discount_rate: 0.82,
    non_beijing_day_reset: false,
    monitor_enabled: true,
    last_balance: 968.2,
    last_balance_at: isoMinutesAgo(3),
    today_cost: 286.4,
    total_cost: 9640.8,
    created_at: isoDaysAgo(78),
    updated_at: isoMinutesAgo(3),
  },
  {
    id: 103,
    name: "NovaGate AI",
    type: "newapi",
    site_url: "https://hub.novagate-demo.example",
    username: "ops-nova",
    sort_order: 3,
    credential_mode: "token",
    token_kind: "access_token",
    login_extra_params: "",
    turnstile_enabled: false,
    ignore_announcements: false,
    subscription_enabled: false,
    proxy_enabled: true,
    balance_threshold: 200,
    recharge_multiplier: 1,
    recharge_multiplier_mode: "auto",
    discount_rate: 0.85,
    non_beijing_day_reset: false,
    monitor_enabled: true,
    last_balance: 742.9,
    last_balance_at: isoMinutesAgo(2),
    today_cost: 214.6,
    total_cost: 6812.5,
    created_at: isoDaysAgo(64),
    updated_at: isoMinutesAgo(2),
  },
  {
    id: 104,
    name: "Solaris LLM",
    type: "third_party_media",
    site_url: "https://gateway.solaris-demo.example",
    username: "ops-solaris",
    sort_order: 4,
    credential_mode: "token",
    token_kind: "api_key",
    login_extra_params: "",
    turnstile_enabled: false,
    ignore_announcements: false,
    subscription_enabled: false,
    proxy_enabled: false,
    balance_threshold: 150,
    recharge_multiplier: 1,
    recharge_multiplier_mode: "auto",
    discount_rate: 0.75,
    non_beijing_day_reset: false,
    monitor_enabled: true,
    last_balance: 528.4,
    last_balance_at: isoMinutesAgo(4),
    today_cost: 128.2,
    total_cost: 4185.0,
    created_at: isoDaysAgo(52),
    updated_at: isoMinutesAgo(4),
  },
  {
    id: 105,
    name: "VertexPool",
    type: "openai_compat",
    site_url: "https://v1.vertexpool-demo.example",
    username: "ops-vertex",
    sort_order: 5,
    credential_mode: "token",
    token_kind: "api_key",
    login_extra_params: "",
    turnstile_enabled: false,
    ignore_announcements: false,
    subscription_enabled: false,
    proxy_enabled: false,
    balance_threshold: 100,
    recharge_multiplier: 1,
    recharge_multiplier_mode: "auto",
    discount_rate: 0.88,
    non_beijing_day_reset: false,
    monitor_enabled: true,
    last_balance: 418.6,
    last_balance_at: isoMinutesAgo(3),
    today_cost: 84.9,
    total_cost: 2490.2,
    created_at: isoDaysAgo(40),
    updated_at: isoMinutesAgo(3),
  },
  {
    id: 106,
    name: "OpenRoute Hub",
    type: "sub2api",
    site_url: "https://edge.openroute-demo.example",
    username: "ops-openroute",
    sort_order: 6,
    credential_mode: "password",
    token_kind: "access_token",
    login_extra_params: "",
    turnstile_enabled: false,
    ignore_announcements: false,
    subscription_enabled: false,
    proxy_enabled: false,
    balance_threshold: 200,
    recharge_multiplier: 1,
    recharge_multiplier_mode: "auto",
    discount_rate: 0.92,
    non_beijing_day_reset: false,
    monitor_enabled: true,
    last_balance: 140.0,
    last_balance_at: isoMinutesAgo(2),
    today_cost: 59.5,
    total_cost: 1531.6,
    created_at: isoDaysAgo(28),
    updated_at: isoMinutesAgo(2),
  },
]

const DEMO_OWNED_SITES = [
  {
    id: 1,
    name: "Atlas CPA 号池",
    url: "https://atlas-cpa.demo.example",
    site_kind: "cpa",
    site_role: "pool",
    expected_status: 200,
    enabled: true,
    sort_order: 1,
    collector_url: "https://atlas-cpa.demo.example/api/usage",
    collector_enabled: true,
    collector_secret_configured: true,
    last_status: 200,
    last_latency_ms: 84,
    last_checked_at: isoMinutesAgo(2),
    last_pool_checked_at: isoMinutesAgo(2),
    created_at: isoDaysAgo(60),
    updated_at: isoMinutesAgo(2),
  },
  {
    id: 2,
    name: "Nebula Codex2API",
    url: "https://nebula-codex.demo.example",
    site_kind: "codex2api",
    site_role: "pool",
    expected_status: 200,
    enabled: true,
    sort_order: 2,
    collector_url: "https://nebula-codex.demo.example/admin/stats",
    collector_enabled: true,
    collector_secret_configured: true,
    last_status: 200,
    last_latency_ms: 112,
    last_checked_at: isoMinutesAgo(3),
    last_pool_checked_at: isoMinutesAgo(3),
    created_at: isoDaysAgo(45),
    updated_at: isoMinutesAgo(3),
  },
  {
    id: 3,
    name: "NewAPI 分站",
    url: "https://newapi.demo.example/api/status",
    site_kind: "newapi",
    site_role: "site",
    expected_status: 200,
    enabled: true,
    sort_order: 3,
    collector_url: "https://newapi.demo.example",
    collector_enabled: true,
    collector_secret_configured: true,
    collector_api_configured: true,
    collector_db_configured: true,
    collector_auth_kind: "token",
    last_status: 200,
    last_latency_ms: 68,
    last_checked_at: isoMinutesAgo(1),
    created_at: isoDaysAgo(30),
    updated_at: isoMinutesAgo(1),
  },
]

const DEMO_BUSINESS_CHANNELS = [
  {
    channel_id: 101,
    channel_name: "Acme Relay",
    channel_type: "sub2api",
    account_id: 11,
    account_name: "acme-claude-main",
    platform: "anthropic",
    schedulable: true,
    requests: 14820,
    image_requests: 120,
    images: 145,
    actual_cost: 412.8,
    billed_cost: 598.4,
    internal_billed_cost: 46.2,
    profit: 185.6,
    profit_rate: 185.6 / 598.4,
    profit_comparable: true,
    local_usage_cost: 598.4,
    cost_disputed: false,
    cost_coverage_incomplete: false,
  },
  {
    channel_id: 102,
    channel_name: "CloudPeak API",
    channel_type: "newapi",
    account_id: 12,
    account_name: "cloudpeak-openai-01",
    platform: "openai",
    schedulable: true,
    requests: 11240,
    image_requests: 340,
    images: 410,
    actual_cost: 286.4,
    billed_cost: 408.5,
    internal_billed_cost: 34.8,
    profit: 122.1,
    profit_rate: 122.1 / 408.5,
    profit_comparable: true,
    local_usage_cost: 408.5,
    cost_disputed: false,
    cost_coverage_incomplete: false,
  },
  {
    channel_id: 103,
    channel_name: "NovaGate AI",
    channel_type: "newapi",
    account_id: 13,
    account_name: "novagate-gemini-pro",
    platform: "gemini",
    schedulable: true,
    requests: 8640,
    image_requests: 80,
    images: 92,
    actual_cost: 214.6,
    billed_cost: 294.2,
    internal_billed_cost: 28.4,
    profit: 79.6,
    profit_rate: 79.6 / 294.2,
    profit_comparable: true,
    local_usage_cost: 294.2,
    cost_disputed: false,
    cost_coverage_incomplete: false,
  },
  {
    channel_id: 104,
    channel_name: "Solaris LLM",
    channel_type: "third_party_media",
    account_id: 14,
    account_name: "solaris-deepseek",
    platform: "openai",
    schedulable: true,
    requests: 6420,
    image_requests: 0,
    images: 0,
    actual_cost: 128.2,
    billed_cost: 189.6,
    internal_billed_cost: 19.6,
    profit: 61.4,
    profit_rate: 61.4 / 189.6,
    profit_comparable: true,
    local_usage_cost: 189.6,
    cost_disputed: false,
    cost_coverage_incomplete: false,
  },
  {
    channel_id: 105,
    channel_name: "VertexPool",
    channel_type: "openai_compat",
    account_id: 15,
    account_name: "vertex-codex-pool",
    platform: "openai",
    schedulable: true,
    requests: 3180,
    image_requests: 0,
    images: 0,
    actual_cost: 84.9,
    billed_cost: 104.3,
    internal_billed_cost: 14.5,
    profit: 19.4,
    profit_rate: 19.4 / 104.3,
    profit_comparable: true,
    local_usage_cost: 104.3,
    cost_disputed: false,
    cost_coverage_incomplete: false,
  },
  {
    channel_id: 106,
    channel_name: "OpenRoute Hub",
    channel_type: "sub2api",
    account_id: 16,
    account_name: "openroute-backup",
    platform: "anthropic",
    schedulable: true,
    requests: 1940,
    image_requests: 0,
    images: 0,
    actual_cost: 59.5,
    billed_cost: 47.8,
    internal_billed_cost: 11.2,
    profit: -11.7,
    profit_rate: -11.7 / 47.8,
    profit_comparable: true,
    local_usage_cost: 47.8,
    cost_disputed: false,
    cost_coverage_incomplete: false,
  },
]

function buildBalanceTrend(days: number) {
  const count = Math.max(7, Math.min(30, days))
  const base = [4120, 4680, 4410, 3890, 4950, 4520, 4280.6]
  return Array.from({ length: count }, (_, idx) => {
    const wave = Math.sin(idx * 0.7) * 420 + Math.cos(idx * 0.35) * 210
    const bal = idx >= count - 7 ? base[idx - (count - 7)] : Number((4200 + wave).toFixed(2))
    return {
      day: dateDaysAgo(count - 1 - idx),
      balance: bal,
    }
  })
}

function buildCostTrend(days: number) {
  const count = Math.max(7, Math.min(30, days))
  const tail = [980.4, 1142.8, 1295.6, 1468.2, 1210.5, 1084.9, 1186.4]
  return Array.from({ length: count }, (_, idx) => {
    const wave = Math.sin(idx * 0.65) * 185 + Math.cos(idx * 0.4) * 90
    const cost = idx >= count - 7 ? tail[idx - (count - 7)] : Number((1120 + wave).toFixed(2))
    return {
      day: dateDaysAgo(count - 1 - idx),
      cost,
    }
  })
}

function buildDailyClosures(count = 20) {
  const items = Array.from({ length: count }, (_, idx) => {
    const daysAgo = idx + 1
    const date = dateDaysAgo(daysAgo)
    const rev = Number((1360 + Math.sin(idx * 0.8) * 320 + (idx % 4 === 0 ? 280 : 0)).toFixed(2))
    const chCost = Number((rev * (0.69 + (idx % 5) * 0.018)).toFixed(2))
    const extCost = idx % 3 === 0 ? 45 : 20
    const adminCost = Number((rev * 0.075).toFixed(2))
    const chMargin = Number((rev - chCost).toFixed(2))
    const opProfit = Number((rev - chCost - extCost).toFixed(2))
    const profitRate = rev > 0 ? opProfit / rev : 0
    const mismatch = idx === 6
    const rawChCost = mismatch ? Number((chCost + 18.4).toFixed(2)) : chCost
    const rawProfit = Number((rev - rawChCost - extCost).toFixed(2))
    return {
      id: 9000 - idx,
      business_date: date,
      customer_revenue: rev,
      channel_cost: chCost,
      external_cost: extCost,
      administrator_cost: adminCost,
      channel_margin: chMargin,
      operating_profit: opProfit,
      profit_rate: profitRate,
      channel_details: DEMO_BUSINESS_CHANNELS.slice(0, 4).map((ch, cIdx) => ({
        channel_id: ch.channel_id,
        channel_name: ch.channel_name,
        channel_type: ch.channel_type,
        customer_revenue: Number((rev * [0.38, 0.28, 0.20, 0.14][cIdx]).toFixed(2)),
        administrator_cost: Number((adminCost * [0.35, 0.30, 0.20, 0.15][cIdx]).toFixed(2)),
        channel_cost: Number((chCost * [0.36, 0.29, 0.21, 0.14][cIdx]).toFixed(2)),
        channel_margin: Number((chMargin * [0.40, 0.27, 0.19, 0.14][cIdx]).toFixed(2)),
        requests: Math.round(ch.requests * 0.85),
        cost_coverage_complete: true,
      })),
      version: 1,
      confirmed_at: isoDaysAgo(daysAgo - 1, 0, 15),
      updated_at: isoDaysAgo(daysAgo - 1, 0, 18),
      raw_snapshot: {
        id: 5000 - idx,
        business_date: date,
        customer_revenue: rev,
        channel_cost: rawChCost,
        external_cost: extCost,
        administrator_cost: adminCost,
        channel_margin: Number((rev - rawChCost).toFixed(2)),
        operating_profit: rawProfit,
        profit_rate: rev > 0 ? rawProfit / rev : 0,
        channel_details: [],
        verified_channels: 6,
        warning_channels: mismatch ? 1 : 0,
        collection_status: "success",
        collected_at: isoDaysAgo(daysAgo - 1, 0, 1),
        updated_at: isoDaysAgo(daysAgo - 1, 0, 1),
      },
    }
  })

  const sumRev = items.reduce((s, x) => s + x.customer_revenue, 0)
  const sumChCost = items.reduce((s, x) => s + x.channel_cost, 0)
  const sumExt = items.reduce((s, x) => s + x.external_cost, 0)
  const sumAdmin = items.reduce((s, x) => s + x.administrator_cost, 0)
  const sumMargin = sumRev - sumChCost
  const sumProfit = sumRev - sumChCost - sumExt

  return {
    generated_at: isoMinutesAgo(1),
    range_key: count <= 7 ? "7d" : "month",
    range_label: count <= 7 ? "近 7 天" : "本月",
    range_start: items[items.length - 1]?.business_date ?? dateDaysAgo(count),
    range_end: items[0]?.business_date ?? dateDaysAgo(1),
    summary: {
      confirmed_days: items.length,
      customer_revenue: Number(sumRev.toFixed(2)),
      channel_cost: Number(sumChCost.toFixed(2)),
      external_cost: Number(sumExt.toFixed(2)),
      administrator_cost: Number(sumAdmin.toFixed(2)),
      channel_margin: Number(sumMargin.toFixed(2)),
      operating_profit: Number(sumProfit.toFixed(2)),
      profit_rate: sumRev > 0 ? sumProfit / sumRev : 0,
    },
    channel_summary: DEMO_BUSINESS_CHANNELS.map((ch) => ({
      channel_id: ch.channel_id,
      channel_name: ch.channel_name,
      channel_type: ch.channel_type,
      customer_revenue: Number((ch.billed_cost * count * 0.92).toFixed(2)),
      administrator_cost: Number((ch.internal_billed_cost * count * 0.9).toFixed(2)),
      channel_cost: Number((ch.actual_cost * count * 0.92).toFixed(2)),
      channel_margin: Number((ch.profit * count * 0.92).toFixed(2)),
      profit_rate: ch.profit_rate,
      requests: Math.round(ch.requests * count * 0.9),
      days: count,
    })),
    pending_dates: [],
    items,
  }
}

function buildRuntimeSnapshot(windowKey = "1h") {
  const buckets = Array.from({ length: 12 }, (_, idx) => {
    const req = Math.round(310 + Math.sin(idx * 0.7) * 95 + (idx === 8 ? 140 : 0))
    const err = idx === 8 ? 5 : idx === 3 ? 2 : idx % 5 === 0 ? 1 : 0
    const dt = new Date(Date.now() - (11 - idx) * 5 * 60 * 1000)
    const hh = String(dt.getHours()).padStart(2, "0")
    const mm = String(dt.getMinutes()).padStart(2, "0")
    return {
      bucket_start: dt.toISOString(),
      label: `${hh}:${mm}`,
      requests: req,
      errors: err,
      raw_errors: err,
      error_rate: req > 0 ? err / req : 0,
      ttft_p90_ms: Math.round(820 + Math.sin(idx * 0.5) * 210),
    }
  })

  return {
    generated_at: isoMinutesAgo(0),
    window: { key: windowKey, label: windowKey === "5m" ? "5 分钟" : "1 小时", minutes: windowKey === "5m" ? 5 : 60 },
    source: { connected: true },
    account_pool: {
      total: 26,
      active: 24,
      schedulable: 23,
      unschedulable: 1,
      abnormal: 1,
      cooling: 1,
      by_platform: [
        { platform: "anthropic", count: 10 },
        { platform: "openai", count: 9 },
        { platform: "gemini", count: 5 },
        { platform: "deepseek", count: 2 },
      ],
    },
    traffic: {
      requests: 4280,
      errors: 18,
      raw_errors: 24,
      ignored_errors: 6,
      stream: 3420,
      non_stream: 710,
      image_requests: 150,
      cache_read_tokens: 18_420_000,
      cache_create_tokens: 3_340_000,
      error_rate: 18 / 4280,
      requests_5m: 386,
      requests_1h: 4280,
      errors_5m: 1,
      errors_1h: 18,
      stream_1h: 3420,
      non_stream_1h: 710,
      image_requests_1h: 150,
      cache_read_tokens_1h: 18_420_000,
      cache_create_tokens_1h: 3_340_000,
      ttft_p50_ms: 420,
      ttft_p90_ms: 1180,
      error_rate_1h: 18 / 4280,
    },
    ops: {
      samples: 4280,
      success_count: 4262,
      error_count_total: 18,
      business_limited_count: 3,
      upstream_error_count_excl_429_529: 4,
      upstream_429_count: 8,
      upstream_529_count: 3,
      token_consumed: 48_900_000,
      account_switch_count: 14,
      avg_qps: 1.42,
      max_qps: 4.8,
      avg_tps: 58.4,
      max_tps: 112.0,
      duration_p50_ms: 2840,
      duration_p90_ms: 8620,
      ttft_p50_ms: 420,
      ttft_p90_ms: 1180,
      error_rate: 18 / 4280,
    },
    server: {
      sampled_at: isoMinutesAgo(0),
      healthy: true,
      stale: false,
      cpu_usage_percent: 18.4,
      memory_used_mb: 1680,
      memory_total_mb: 4096,
      memory_usage_percent: 41.2,
      db_ok: true,
      redis_ok: true,
      db_conn_active: 3,
      db_conn_idle: 9,
      db_conn_waiting: 0,
      goroutine_count: 246,
      concurrency_queue_depth: 1,
      redis_conn_total: 32,
      redis_conn_idle: 32,
    },
    heartbeats: [
      { job_name: "ops_alert_evaluator", last_success_at: isoMinutesAgo(1), last_duration_ms: 24, last_result: "ok" },
      { job_name: "ops_metrics_collector", last_success_at: isoMinutesAgo(1), last_duration_ms: 16, last_result: "ok" },
      { job_name: "ops_preaggregation_hourly", last_success_at: isoMinutesAgo(4), last_duration_ms: 42, last_result: "ok" },
      { job_name: "ops_preaggregation_daily", last_success_at: isoMinutesAgo(12), last_duration_ms: 85, last_result: "ok" },
      { job_name: "ops_cleanup", last_success_at: isoMinutesAgo(28), last_duration_ms: 312, last_result: "ok" },
    ],
    groups: [
      { group_id: 1, group_name: "Claude-Pro", platform: "anthropic", has_sample: true, requests: 1840, errors: 5, error_rate: 5 / 1840, ttft_p50_ms: 460, ttft_p90_ms: 1240, non_stream_requests: 190, image_requests: 20, cache_read_tokens: 9_800_000, cache_create_tokens: 1_900_000 },
      { group_id: 2, group_name: "OpenAI-Flagship", platform: "openai", has_sample: true, requests: 1420, errors: 4, error_rate: 4 / 1420, ttft_p50_ms: 380, ttft_p90_ms: 980, non_stream_requests: 320, image_requests: 110, cache_read_tokens: 5_100_000, cache_create_tokens: 840_000 },
      { group_id: 3, group_name: "Gemini-2.5-Pro", platform: "gemini", has_sample: true, requests: 690, errors: 2, error_rate: 2 / 690, ttft_p50_ms: 510, ttft_p90_ms: 1420, non_stream_requests: 140, image_requests: 20, cache_read_tokens: 2_600_000, cache_create_tokens: 420_000 },
      { group_id: 4, group_name: "DeepSeek-R1", platform: "openai", has_sample: true, requests: 330, errors: 7, error_rate: 7 / 330, ttft_p50_ms: 690, ttft_p90_ms: 2150, non_stream_requests: 60, image_requests: 0, cache_read_tokens: 920_000, cache_create_tokens: 180_000 },
    ],
    errors: [
      { id: 1, account_id: 16, account_name: "openroute-backup", group_name: "Claude-Pro", platform: "anthropic", model: "claude-sonnet-4-5", status_code: 429, error_type: "upstream_rate_limit", error_owner: "upstream", severity: "warning", message: "Upstream rate limit exceeded; auto-switched to Acme Relay", created_at: isoMinutesAgo(6) },
      { id: 2, account_id: 14, account_name: "solaris-deepseek", group_name: "DeepSeek-R1", platform: "openai", model: "deepseek-r1", status_code: 529, error_type: "upstream_overloaded", error_owner: "upstream", severity: "warning", message: "Upstream capacity busy (529), retried cleanly", created_at: isoMinutesAgo(19) },
    ],
    hot_accounts: [
      { account_id: 11, name: "acme-claude-main", platform: "anthropic", status: "active", schedulable: true, groups: ["Claude-Pro"], channels: ["Acme Relay"], requests: 1420, errors: 2, error_rate: 2 / 1420, ttft_p50_ms: 430 },
      { account_id: 12, name: "cloudpeak-openai-01", platform: "openai", status: "active", schedulable: true, groups: ["OpenAI-Flagship"], channels: ["CloudPeak API"], requests: 1180, errors: 3, error_rate: 3 / 1180, ttft_p50_ms: 360 },
      { account_id: 16, name: "openroute-backup", platform: "anthropic", status: "active", schedulable: true, groups: ["Claude-Pro"], channels: ["OpenRoute Hub"], requests: 420, errors: 8, error_rate: 8 / 420, ttft_p50_ms: 810, latest_error: "HTTP 429 rate limited", latest_error_at: isoMinutesAgo(6) },
    ],
    timeline: buckets,
    error_fingerprints: [
      { key: "upstream:429", category: "rate_limit", ignored: false, error_owner: "upstream", error_type: "rate_limit", status_code: 429, count: 8, affected_accounts: 2, sample_message: "Rate limit reached on backup upstream", latest_at: isoMinutesAgo(6) },
      { key: "upstream:529", category: "upstream", ignored: false, error_owner: "upstream", error_type: "overloaded", status_code: 529, count: 3, affected_accounts: 1, sample_message: "Upstream temporarily overloaded", latest_at: isoMinutesAgo(19) },
    ],
    ignored_error_classes: [],
  }
}

const DEMO_AUTOPILOT_OVERVIEW = {
  policy: {
    enabled: true,
    mode: "observe",
    rate_guard_enabled: true,
    min_net_margin_pct: 15,
    recovery_margin_pct: 22,
    seller_discount_factor_pct: 100,
    min_unique_providers: 2,
    sync_account_cost_enabled: true,
    auto_rebalance_priority: true,
    real_cost_breaker_enabled: true,
    real_cost_min_samples: 8,
    real_cost_min_spend_usd: 2,
    real_cost_max_drift_pct: 18,
    auto_disable_invalid_keys: true,
    auto_model_sync_enabled: false,
    auto_standby_promote_enabled: false,
    official_outage_guard_enabled: true,
    hourly_loss_cap_usd: 30,
    blast_radius_max_per_10m: 3,
    operator_lock_minutes: 60,
    arbitrage_min_savings_pct: 12,
  },
  write_disabled: false,
  blast_radius_used_10m: 0,
  blast_radius_tripped: false,
  sub2api_connected: true,
  official_statuses: [
    { vendor: "openai", name: "OpenAI", status: "operational", indicator: "none", description: "All Systems Operational", updated_at: isoMinutesAgo(3) },
    { vendor: "anthropic", name: "Anthropic", status: "operational", indicator: "none", description: "All Systems Operational", updated_at: isoMinutesAgo(3) },
    { vendor: "google", name: "Google AI", status: "operational", indicator: "none", description: "All Systems Operational", updated_at: isoMinutesAgo(3) },
  ],
  guard_active_vendors: [],
  matrix: [
    {
      group_id: 1,
      group_name: "Claude-Pro",
      platform: "anthropic",
      sell_rate: 1.0,
      net_sell_rate: 1.0,
      min_cost: 0.68,
      max_cost: 1.04,
      worst_spread: -0.04,
      worst_net_margin_pct: -4.0,
      active_accounts: 3,
      unique_providers: 2,
      min_unique_providers: 2,
      single_provider_risk: false,
      priority_inverted: true,
      empty_model_mapping_count: 0,
      health_level: "warning",
      issues: ["检测到备胎渠道成本高于主线且优先级倒挂"],
      capability_tags: ["claude", "thinking"],
      accounts: [
        { account_id: 11, account_name: "acme-claude-main", provider_host: "relay.acme-demo.example", account_type: "apikey", priority: 1, group_priority: 1, rate_multiplier: 0.78, effective_cost: 0.68, net_margin_pct: 32.0, model_mapping_count: 14, channel_id: 101, channel_name: "Acme Relay" },
        { account_id: 16, account_name: "openroute-backup", provider_host: "edge.openroute-demo.example", account_type: "apikey", priority: 2, group_priority: 2, rate_multiplier: 1.04, effective_cost: 1.04, net_margin_pct: -4.0, model_mapping_count: 12, channel_id: 106, channel_name: "OpenRoute Hub" },
      ],
      standby_candidates: [
        { channel_id: 103, channel_name: "NovaGate AI", upstream_key_id: 301, key_name: "novagate-claude-standby", upstream_group: "claude-tier1", effective_ratio: 0.72, projected_margin_pct: 28.0, standby_approved: true },
      ],
    },
    {
      group_id: 2,
      group_name: "OpenAI-Flagship",
      platform: "openai",
      sell_rate: 1.0,
      net_sell_rate: 1.0,
      min_cost: 0.66,
      max_cost: 0.78,
      worst_spread: 0.22,
      worst_net_margin_pct: 22.0,
      active_accounts: 3,
      unique_providers: 3,
      min_unique_providers: 2,
      single_provider_risk: false,
      priority_inverted: false,
      empty_model_mapping_count: 0,
      health_level: "healthy",
      issues: [],
      capability_tags: ["gpt-5", "vision"],
      accounts: [
        { account_id: 12, account_name: "cloudpeak-openai-01", provider_host: "api.cloudpeak-demo.example", account_type: "apikey", priority: 1, group_priority: 1, rate_multiplier: 0.72, effective_cost: 0.66, net_margin_pct: 34.0, model_mapping_count: 22, channel_id: 102, channel_name: "CloudPeak API" },
      ],
      standby_candidates: [],
    },
  ],
  pending_actions: [
    {
      id: 401,
      dedup_key: "demo-invert-106",
      kind: "rate_inversion_stop_loss",
      severity: "p0",
      status: "pending",
      title: "OpenRoute Hub 折后成本高于售价（倒挂 -4.0%）",
      summary: "建议将 OpenRoute Hub 移出主路由或切换至已审核备用密钥 novagate-claude-standby（预计毛利 +28.0%）。",
      deep_link: "/autopilot?tab=inbox",
      channel_id: 106,
      channel_name: "OpenRoute Hub",
      account_id: 16,
      account_name: "openroute-backup",
      group_id: 1,
      group_name: "Claude-Pro",
      upstream_key_id: 301,
      estimated_impact: 18.5,
      action_payload_json: "{}",
      before_json: "{}",
      after_json: "{}",
      error_message: "",
      can_rollback: true,
      created_at: isoMinutesAgo(18),
      updated_at: isoMinutesAgo(18),
    },
    {
      id: 402,
      dedup_key: "demo-arbitrage-103",
      kind: "cheaper_key_arbitrage",
      severity: "p1",
      status: "pending",
      title: "发现更优价货源：NovaGate AI（Claude-Pro 可降本 14.2%）",
      summary: "NovaGate AI 的 claude-tier1 分组折后倍率 0.72×，低于当前次优上游 0.84×。",
      deep_link: "/channels/key-hub",
      channel_id: 103,
      channel_name: "NovaGate AI",
      account_id: 0,
      account_name: "",
      group_id: 1,
      group_name: "Claude-Pro",
      upstream_key_id: 301,
      estimated_impact: 42.0,
      action_payload_json: "{}",
      before_json: "{}",
      after_json: "{}",
      error_message: "",
      can_rollback: true,
      created_at: isoMinutesAgo(45),
      updated_at: isoMinutesAgo(45),
    },
  ],
  recent_auto_actions: [],
  summary: {
    total_groups: 4,
    single_provider_count: 0,
    priority_invert_count: 1,
    cost_drag_count: 1,
    empty_model_map_count: 0,
    pending_action_count: 2,
    p0_pending_count: 1,
    auto_applied_24h: 3,
  },
  generated_at: isoMinutesAgo(1),
}

const DEMO_SECURITY_OVERVIEW = {
  generated_at: isoMinutesAgo(1),
  window: "24h",
  window_label: "近 24 小时",
  score: 94,
  overall_status: "healthy",
  critical_count: 0,
  high_count: 0,
  warning_count: 1,
  active_alert_count: 1,
  capabilities: { sub2api_connected: true, audit_logs_available: true, ingress_logs_available: true },
  policy: { enabled: true },
  server_health: {
    sampled_at: isoMinutesAgo(1),
    healthy: true,
    cpu_usage_percent: 18.4,
    memory_usage_percent: 41.2,
    db_ok: true,
    redis_ok: true,
    db_conn_waiting: 0,
    concurrency_queue_depth: 1,
    goroutine_count: 246,
    qps: 1.42,
    upstream_429_count: 8,
    upstream_529_count: 3,
    ops_mem_alloc_mb: 64,
    ops_goroutines: 48,
  },
  defense_cards: [
    { category: "auth_brute", label: "账号防爆破", status: "healthy", alert_count: 0, primary_value: "0 次高危", sub_text: "近 24h 无真实账号撞库", plain_tip: "登录限流与失败审计正常" },
    { category: "api_abuse", label: "异常 Key 探测", status: "warning", alert_count: 1, primary_value: "1 个观察 IP", sub_text: "旧客户端失效 Key 匀速重试", plain_tip: "已按峰值速率与历史正常调用豁免误报" },
    { category: "fund_safety", label: "资金与兑换安全", status: "healthy", alert_count: 0, primary_value: "0 笔异常", sub_text: "在线支付与兑换码全量交叉核验通过", plain_tip: "未发现孤立异常入账" },
    { category: "admin_audit", label: "管理操作审计", status: "healthy", alert_count: 0, primary_value: "6 条记录", sub_text: "均为授权管理员例行变更", plain_tip: "所有写操作均留痕可回滚" },
  ],
  alerts: [
    {
      id: 701,
      fingerprint: "demo-stale-key-1",
      category: "api_abuse",
      category_label: "异常 Key 探测",
      severity: "warning",
      title: "检测到旧客户端持失效 Key 持续重试",
      summary: "来自 198.51.100.42 的客户端在近 24 小时发起 38 次无效 Key 请求（峰值 2 次/分钟），已匹配历史正常调用。",
      plain_explain: "更可能是用户旧 IDE 插件未更新已轮换的 API Key，并非高频字典爆破。",
      action_guide: "可先忽略观察，或通知对应客户替换新密钥。",
      source_ips: ["198.51.100.42"],
      metric_value: 38,
      threshold: 20,
      occurrence_count: 1,
      acknowledged: false,
      first_seen_at: isoMinutesAgo(160),
      last_seen_at: isoMinutesAgo(12),
    },
  ],
  suspicious_ips: [
    {
      client_ip: "198.51.100.42",
      total_hits: 38,
      reject_hits: 38,
      auth_401_hits: 0,
      invalid_key_hits: 38,
      active_minutes: 19,
      peak_hits_per_min: 2,
      historical_usage_30d: 420,
      usage_requests: 420,
      ops_login_failures: 0,
      ops_blocked: false,
      risk_level: "warning",
      verdict_kind: "old_client_retry",
      status_label: "老客户端失效 Key 重试",
      reasons: ["invalid_api_key"],
      plain_hint: "近 30 天有 420 次正常调用记录，低速匀速重试特征明显，无需直接封 IP。",
      nginx_deny_snippet: "deny 198.51.100.42;",
      last_seen_at: isoMinutesAgo(12),
    },
  ],
  fund_anomalies: [],
  payment_anomalies: [],
  bulk_registrations: [],
  key_abuses: [],
  admin_audits: [],
  posture_checks: [
    { key: "auth", title: "OPS 登录鉴权", status: "pass", summary: "已启用管理员鉴权与登录限流", beginner_tip: "建议定期轮换密码" },
    { key: "backup", title: "自动备份策略", status: "pass", summary: "每日自动备份最近 7 份快照", beginner_tip: "升级前建议额外留存远端副本" },
  ],
  glossary: [],
}

const DEMO_MODEL_PLAZA_AGG: Array<Record<string, unknown> & { best_offer?: Record<string, unknown>; offers: Record<string, unknown>[] }> = [
  {
    model_key: "claude-sonnet-4-5",
    model_name: "claude-sonnet-4-5",
    category: "text",
    vendor: "Anthropic",
    billing_kind: "token",
    is_cn_model: false,
    reference_input_per_1m: 3.0,
    reference_output_per_1m: 15.0,
    reference_source: "local_sub2api",
    has_price_mismatch: false,
    mismatch_offer_count: 0,
    channel_count: 3,
    group_count: 3,
    offer_count: 3,
    channels: ["NovaGate AI", "Acme Relay", "OpenRoute Hub"],
    linked_offer_count: 2,
    key_offer_count: 3,
    linkage_status: "linked",
    best_offer_unlinked: true,
    has_change: true,
    primary_change: "price_down",
    change_counts: { added: 0, price_up: 0, price_down: 1, changed: 0, removed: 0 },
    latest_changed_at: isoMinutesAgo(42),
    price_spread_ratio: 1.44,
    best_offer: {
      ID: 1,
      ChannelID: 103,
      ChannelName: "NovaGate AI",
      GroupName: "claude-tier1",
      GroupID: 1,
      ModelName: "claude-sonnet-4-5",
      Platform: "anthropic",
      Vendor: "Anthropic",
      Description: "Claude Sonnet 4.5",
      BillingMode: "token",
      BillingExpr: "",
      Category: "text",
      BillingKind: "token",
      Endpoints: "/v1/messages",
      GroupRatio: 0.85,
      InputPrice: 3.0,
      OutputPrice: 15.0,
      CacheReadPrice: 0.3,
      CacheWritePrice: 3.75,
      PerRequestPrice: 0,
      ModelRatio: 1.5,
      CompletionRatio: 5,
      ModelPrice: 0,
      QuotaType: 0,
      PricingJSON: "{}",
      OfficialJSON: "{}",
      RawJSON: "{}",
      ChangeStatus: "price_down",
      ChangeSummary: "折后倍率 0.81× → 0.72×",
      PrevGroupRatio: 0.95,
      PrevInputPrice: 3.0,
      PrevOutputPrice: 15.0,
      PrevModelRatio: 1.5,
      PrevModelPrice: 0,
      ChangedAt: isoMinutesAgo(42),
      FetchedAt: isoMinutesAgo(2),
      channel_type: "newapi",
      channel_balance: 742.9,
      channel_discount_rate: 0.85,
      channel_exchange_factor: 1,
      effective_group_ratio: 0.7225,
      effective_multiplier: 0.7225,
      standard_input_per_1m: 3.0,
      standard_output_per_1m: 15.0,
      is_default_official: false,
      reference_input_per_1m: 3.0,
      reference_output_per_1m: 15.0,
      reference_source: "local_sub2api",
      price_vs_official_status: "match",
      price_vs_official_delta_pct: 0,
      standard_price_multiplier: 1,
      effective_official_ratio: 0.7225,
      is_cn_model: false,
      effective_input_per_1m: 2.17,
      effective_output_per_1m: 10.84,
      official_input_per_1m: 3.0,
      official_output_per_1m: 15.0,
      effective_unit_price: 2.17,
      price_currency: "USD",
      comparable_price: 2.17,
      is_cheapest: true,
      key_status: "has_key",
      key_count: 1,
      linked_account_count: 0,
      linked_group_count: 0,
      standby_count: 1,
    },
    offers: [],
  },
  {
    model_key: "gpt-5.2",
    model_name: "gpt-5.2",
    category: "text",
    vendor: "OpenAI",
    billing_kind: "token",
    is_cn_model: false,
    reference_input_per_1m: 2.5,
    reference_output_per_1m: 10.0,
    reference_source: "local_sub2api",
    has_price_mismatch: false,
    mismatch_offer_count: 0,
    channel_count: 2,
    group_count: 2,
    offer_count: 2,
    channels: ["CloudPeak API", "VertexPool"],
    linked_offer_count: 2,
    key_offer_count: 2,
    linkage_status: "linked",
    best_offer_unlinked: false,
    has_change: false,
    change_counts: { added: 0, price_up: 0, price_down: 0, changed: 0, removed: 0 },
    price_spread_ratio: 1.33,
    best_offer: {
      ID: 2,
      ChannelID: 102,
      ChannelName: "CloudPeak API",
      GroupName: "openai-vip",
      GroupID: 2,
      ModelName: "gpt-5.2",
      Platform: "openai",
      Vendor: "OpenAI",
      Description: "GPT-5.2 Flagship",
      BillingMode: "token",
      BillingExpr: "",
      Category: "text",
      BillingKind: "token",
      Endpoints: "/v1/responses",
      GroupRatio: 0.8,
      InputPrice: 2.5,
      OutputPrice: 10.0,
      CacheReadPrice: 0.25,
      CacheWritePrice: 0,
      PerRequestPrice: 0,
      ModelRatio: 1.25,
      CompletionRatio: 4,
      ModelPrice: 0,
      QuotaType: 0,
      PricingJSON: "{}",
      OfficialJSON: "{}",
      RawJSON: "{}",
      ChangeStatus: "",
      ChangeSummary: "",
      PrevGroupRatio: 0.8,
      PrevInputPrice: 2.5,
      PrevOutputPrice: 10.0,
      PrevModelRatio: 1.25,
      PrevModelPrice: 0,
      FetchedAt: isoMinutesAgo(2),
      channel_type: "newapi",
      channel_balance: 968.2,
      channel_discount_rate: 0.82,
      channel_exchange_factor: 1,
      effective_group_ratio: 0.656,
      effective_multiplier: 0.656,
      standard_input_per_1m: 2.5,
      standard_output_per_1m: 10.0,
      is_default_official: false,
      reference_input_per_1m: 2.5,
      reference_output_per_1m: 10.0,
      reference_source: "local_sub2api",
      price_vs_official_status: "match",
      price_vs_official_delta_pct: 0,
      standard_price_multiplier: 1,
      effective_official_ratio: 0.656,
      is_cn_model: false,
      effective_input_per_1m: 1.64,
      effective_output_per_1m: 6.56,
      official_input_per_1m: 2.5,
      official_output_per_1m: 10.0,
      effective_unit_price: 1.64,
      price_currency: "USD",
      comparable_price: 1.64,
      is_cheapest: true,
      key_status: "linked",
      key_count: 2,
      linked_account_count: 2,
      linked_group_count: 1,
      standby_count: 0,
    },
    offers: [],
  },
  {
    model_key: "gemini-2.5-pro",
    model_name: "gemini-2.5-pro",
    category: "text",
    vendor: "Google",
    billing_kind: "token",
    is_cn_model: false,
    reference_input_per_1m: 1.25,
    reference_output_per_1m: 10.0,
    reference_source: "official",
    has_price_mismatch: false,
    mismatch_offer_count: 0,
    channel_count: 2,
    group_count: 2,
    offer_count: 2,
    channels: ["NovaGate AI", "Acme Relay"],
    linked_offer_count: 1,
    key_offer_count: 2,
    linkage_status: "linked",
    best_offer_unlinked: false,
    has_change: true,
    primary_change: "added",
    change_counts: { added: 1, price_up: 0, price_down: 0, changed: 0, removed: 0 },
    latest_changed_at: isoDaysAgo(1, 12, 0),
    price_spread_ratio: 1.25,
    best_offer: {
      ID: 3,
      ChannelID: 103,
      ChannelName: "NovaGate AI",
      GroupName: "gemini-direct",
      GroupID: 3,
      ModelName: "gemini-2.5-pro",
      Platform: "gemini",
      Vendor: "Google",
      Description: "Gemini 2.5 Pro",
      BillingMode: "token",
      BillingExpr: "",
      Category: "text",
      BillingKind: "token",
      Endpoints: "/v1beta/models",
      GroupRatio: 0.8,
      InputPrice: 1.25,
      OutputPrice: 10.0,
      CacheReadPrice: 0.31,
      CacheWritePrice: 0,
      PerRequestPrice: 0,
      ModelRatio: 0.625,
      CompletionRatio: 8,
      ModelPrice: 0,
      QuotaType: 0,
      PricingJSON: "{}",
      OfficialJSON: "{}",
      RawJSON: "{}",
      ChangeStatus: "added",
      ChangeSummary: "新增官方直连分组",
      PrevGroupRatio: 0,
      PrevInputPrice: 0,
      PrevOutputPrice: 0,
      PrevModelRatio: 0,
      PrevModelPrice: 0,
      ChangedAt: isoDaysAgo(1, 12, 0),
      FetchedAt: isoMinutesAgo(2),
      channel_type: "newapi",
      channel_balance: 742.9,
      channel_discount_rate: 0.85,
      channel_exchange_factor: 1,
      effective_group_ratio: 0.68,
      effective_multiplier: 0.68,
      standard_input_per_1m: 1.25,
      standard_output_per_1m: 10.0,
      is_default_official: true,
      reference_input_per_1m: 1.25,
      reference_output_per_1m: 10.0,
      reference_source: "official",
      price_vs_official_status: "default_official",
      price_vs_official_delta_pct: 0,
      standard_price_multiplier: 1,
      effective_official_ratio: 0.68,
      is_cn_model: false,
      effective_input_per_1m: 0.85,
      effective_output_per_1m: 6.8,
      official_input_per_1m: 1.25,
      official_output_per_1m: 10.0,
      effective_unit_price: 0.85,
      price_currency: "USD",
      comparable_price: 0.85,
      is_cheapest: true,
      key_status: "linked",
      key_count: 1,
      linked_account_count: 1,
      linked_group_count: 1,
      standby_count: 0,
    },
    offers: [],
  },
  {
    model_key: "deepseek-r1",
    model_name: "deepseek-r1",
    category: "text",
    vendor: "DeepSeek",
    billing_kind: "token",
    is_cn_model: true,
    cn_conversion_mode: "cny_1to1",
    reference_input_per_1m: 0.55,
    reference_output_per_1m: 2.19,
    reference_source: "official",
    has_price_mismatch: false,
    mismatch_offer_count: 0,
    channel_count: 1,
    group_count: 1,
    offer_count: 1,
    channels: ["Solaris LLM"],
    linked_offer_count: 1,
    key_offer_count: 1,
    linkage_status: "linked",
    best_offer_unlinked: false,
    has_change: false,
    change_counts: { added: 0, price_up: 0, price_down: 0, changed: 0, removed: 0 },
    price_spread_ratio: 1,
    best_offer: {
      ID: 4,
      ChannelID: 104,
      ChannelName: "Solaris LLM",
      GroupName: "cn-standard",
      GroupID: 4,
      ModelName: "deepseek-r1",
      Platform: "openai",
      Vendor: "DeepSeek",
      Description: "DeepSeek R1",
      BillingMode: "token",
      BillingExpr: "",
      Category: "text",
      BillingKind: "token",
      Endpoints: "/v1/chat/completions",
      GroupRatio: 1.0,
      InputPrice: 0.55,
      OutputPrice: 2.19,
      CacheReadPrice: 0.14,
      CacheWritePrice: 0,
      PerRequestPrice: 0,
      ModelRatio: 0.275,
      CompletionRatio: 4,
      ModelPrice: 0,
      QuotaType: 0,
      PricingJSON: "{}",
      OfficialJSON: "{}",
      RawJSON: "{}",
      ChangeStatus: "",
      ChangeSummary: "",
      PrevGroupRatio: 1.0,
      PrevInputPrice: 0.55,
      PrevOutputPrice: 2.19,
      PrevModelRatio: 0.275,
      PrevModelPrice: 0,
      FetchedAt: isoMinutesAgo(2),
      channel_type: "third_party_media",
      channel_balance: 528.4,
      channel_discount_rate: 0.75,
      channel_exchange_factor: 1,
      effective_group_ratio: 0.75,
      effective_multiplier: 0.75,
      standard_input_per_1m: 0.55,
      standard_output_per_1m: 2.19,
      is_default_official: false,
      reference_input_per_1m: 0.55,
      reference_output_per_1m: 2.19,
      reference_source: "official",
      price_vs_official_status: "peak_valley",
      price_vs_official_delta_pct: 0,
      standard_price_multiplier: 1,
      effective_official_ratio: 0.75,
      is_cn_model: true,
      cn_conversion_mode: "cny_1to1",
      effective_input_per_1m: 0.41,
      effective_output_per_1m: 1.64,
      official_input_per_1m: 0.55,
      official_output_per_1m: 2.19,
      effective_unit_price: 0.41,
      price_currency: "USD",
      comparable_price: 0.41,
      is_cheapest: true,
      key_status: "linked",
      key_count: 1,
      linked_account_count: 1,
      linked_group_count: 1,
      standby_count: 0,
    },
    offers: [],
  },
]
DEMO_MODEL_PLAZA_AGG.forEach((row) => {
  if (row.best_offer) row.offers = [row.best_offer]
})

const dismissedAutopilotIds = new Set<number>()

function parsePath(rawPath: string): { pathname: string; params: URLSearchParams } {
  const clean = rawPath.replace(/^\/api(?=\/|$)/, "")
  const [pathname, query = ""] = clean.split("?")
  return { pathname: pathname.startsWith("/") ? pathname : `/${pathname}`, params: new URLSearchParams(query) }
}

const DEMO_ADAPTIVE_CONFIG: SystemAdaptiveDispatchConfig = {
  enabled: true,
  cron: "*/30 * * * * *",
  mode: "observe",
  preset: "balanced",
  priorityProfile: "balanced",
  autoPriority: true,
  autoPause: true,
  autoRecover: true,
  balance_guard_enabled: true,
  half_open_probe_enabled: true,
  emergencyManual: false,
  emergencyAuto: true,
  rateGuardRecoveryMargin: 0.01,
  queueGuardEnabled: true,
  minAvailablePerGroup: 2,
  queueDepthThreshold: 12,
  minRequests1m: 6,
  observeErrors1m: 2,
  observeErrorRate: 0.15,
  degradeErrors1m: 4,
  degradeErrorRate: 0.35,
  openErrors1m: 6,
  openErrorRate: 0.6,
  degradeConsecutive: 2,
  openConsecutive: 3,
  probeSuccesses1m: 3,
  stableSuccesses15m: 12,
  recoveryErrorRate15m: 0.05,
  shortSlowMinRequests1m: 6,
  shortSlowTTFTP90Ms: 6500,
  longSlowMinRequests15m: 20,
  longSlowTTFTP90Ms: 5200,
  confirmationSeconds: 60,
  cooldownSeconds: 300,
  observePriority: 120,
  degradedPriority: 300,
  openPriority: 999,
  runTimeoutSeconds: 20,
}

const DEMO_SYSTEM_CONFIG_RESPONSE: SystemConfigResponse = {
  config_path: "/data/config.yaml",
  auth_environment: {},
  config: {
    app: {
      title: "OPS",
      showInstanceOverview: false,
      notificationPrefix: "OPS",
      repoURL: "https://github.com/margetrp-hub/ohlao-ops",
      latestReleaseURL: "https://github.com/margetrp-hub/ohlao-ops/releases",
    },
    accounting: {
      sub2APIHost: "postgres.demo.internal",
      sub2APIPort: 5432,
      internalUserEmails: ["ops-bot@demo.example"],
      internalUserEmailsConfigured: true,
      defaultQuotaCNYRate: 7.2,
      localQuotaCNYRate: 7.2,
      officialUSDCNYRate: 7.2,
    },
    auth: {
      enabled: true,
      username: DEMO_AUTH_USERNAME,
      password: "",
      passwordConfigured: true,
      tokenSecret: "",
      tokenSecretConfigured: true,
      sessionTTLHours: 720,
    },
    scheduler: {
      balanceCron: "37 */15 * * * *",
      rateCron: "13 */5 * * * *",
      rateGuardCron: "45 */1 * * * *",
      dailyAccountingCron: "0 1 0 * * *",
      dailyReconcileCron: "0 5 0 * * *",
      concurrency: 4,
      priorityPresets: [
        { label: "保供", priority: 1 },
        { label: "高优先", priority: 20 },
        { label: "正常", priority: 100 },
        { label: "观察", priority: 300 },
        { label: "备用", priority: 999 },
      ],
      cpuGuard: {
        enabled: true,
        intervalSeconds: 30,
        cpuThreshold: 85,
        loadThreshold: 6,
        cooldownSeconds: 180,
        retentionDays: 14,
      },
      adaptive: DEMO_ADAPTIVE_CONFIG,
      retention: {
        cron: "0 17 3 * * *",
        monitorLogsDays: 30,
        balanceSnapshotsDays: 90,
        notificationLogsDays: 30,
        announcementsDays: 60,
        aiAdvisorRunsDays: 30,
        dispatchEventsDays: 30,
        captchaSnapshotsDays: 14,
        usageRecordsCleanupCron: "0 25 4 * * *",
        usageRecordsDays: 7,
      },
    },
    notifications: {
      batchRateChanges: true,
      minChangePct: 5,
      balanceLowEnabled: true,
      balanceLowCooldownMinutes: 60,
      rateMarginInversionCooldownMinutes: 30,
      balanceBurnRateEnabled: true,
      balanceBurnRateWindowMinutes: 60,
      balanceBurnRateMinDrop: 25,
      balanceBurnRateMaxHours: 12,
      activeGroupBalanceRiskEnabled: true,
      activeGroupRemainingThresholdPct: 15,
      subscriptionDailyRemainingThresholdPct: 15,
      subscriptionWeeklyRemainingThresholdPct: 15,
      subscriptionMonthlyRemainingThresholdPct: 15,
      subscriptionExpiryThresholdHours: 48,
      subscriptionAlertCooldownMinutes: 120,
      schedulerKeyErrorRateThresholdPct: 20,
      schedulerKeyErrorMinRequests1m: 10,
      schedulerKeyAlertCooldownMinutes: 15,
      quietHoursEnabled: true,
      quietHoursStart: "00:00",
      quietHoursEnd: "08:00",
      relevanceFilterEnabled: true,
      autopilotAlertCooldownMinutes: 30,
      morningDigestCron: "0 0 9 * * *",
      eveningDigestCron: "0 0 21 * * *",
      sendMaxAttempts: 3,
    },
    proxy: {
      enabled: false,
      versionCheckEnabled: false,
      protocol: "http",
      host: "",
      port: 7890,
      username: "",
      password: "",
      passwordConfigured: false,
    },
    upstream: {
      timeoutSeconds: 20,
      userAgent: "OPS/2.6.6",
    },
    backup: {
      objectLine: "ops-main",
      remote: {
        enabled: false,
        provider: "s3",
        endpoint: "",
        region: "auto",
        bucket: "",
        prefix: "ops-backups/",
        accessKeyID: "",
        secretAccessKey: "",
        secretAccessKeyConfigured: false,
      },
    },
  },
}

const demoModelAccounts = [
  { account_id: 11, key: "101/101", account_name: "Acme Relay", platform: "anthropic", revision: 1,
    mapping: new Map([["sonnet", "claude-sonnet-4-5"], ["claude-sonnet-4-5", "claude-sonnet-4-5"], ["legacy", "claude-3-5-sonnet"], ["haiku-*", "claude-haiku-4-5"]]),
    models: ["claude-sonnet-4-5", "claude-sonnet-4-6", "claude-opus-4-6", "haiku-4-5"] },
  { account_id: 16, key: "106/601", account_name: "OpenRoute Hub", platform: "anthropic", revision: 1,
    mapping: new Map([["sonnet", "claude-sonnet-4-5"], ["claude-sonnet-4-5", "claude-sonnet-4-5"]]),
    models: ["claude-sonnet-4-5", "claude-sonnet-4-6"] },
  { account_id: 13, account_name: "NovaGate AI", platform: "openai", revision: 1,
    mapping: new Map<string, string>(), models: ["gpt-5", "gpt-5-mini"] },
]

function demoModelSync({ dry_run, group_id, fetch_upstream, selections = [] }: { dry_run: boolean; group_id?: number; fetch_upstream?: boolean; selections?: OHLaoModelSyncSelection[] }, key?: string) {
  const items = demoModelAccounts.flatMap(account => {
    if (key && account.key !== key) return []
    const { account_id, account_name, platform, mapping, revision } = account
    const models = !key || fetch_upstream ? account.models : []
    const selection = selections.find(s => s.account_id === account_id)
    if ((group_id && mapping.size) || (!dry_run && !selection)) return []
    const prev_count = mapping.size
    const missing = models.filter(m => !mapping.has(m) && ![...mapping.keys()].some(k => k.endsWith("*") && m.startsWith(k.slice(0, -1))))
    const added_models = dry_run ? missing : selection?.models ?? []
    if (!dry_run && selection) {
      if (String(revision) !== selection.version) throw new Error("演示数据已变化，请重新检查")
      const next = new Map(mapping)
      for (const name of added_models) next.set(name, name)
      for (const { source, target } of selection.mappings ?? []) next.set(source, target)
      for (const name of selection.remove_models ?? []) next.delete(name)
      account.mapping = next
      account.revision++
    }
    return [{ account_id, account_name, platform, prev_count, added_models,
      ...(dry_run ? { version: String(revision), current_mapping: Object.fromEntries(mapping), upstream_models: models }
        : { mappings: selection?.mappings, removed_models: selection?.remove_models }),
      next_count: dry_run ? prev_count + missing.length : account.mapping.size,
      status: dry_run ? (missing.length ? "pending" : "unchanged") : "updated" }]
  })
  const pending = items.filter(i => i.status === "pending").length
  return { dry_run, can_apply: true, can_edit: true, checked: items.length, pending, updated: dry_run ? 0 : items.length,
    unchanged: dry_run ? items.length - pending : 0, failed: 0, skipped: 0, synced_at: new Date().toISOString(), items }
}

const demoGroupSyncPolicies = new Map<number, Record<string, unknown>>()
const demoLocalGroups: Array<{
  id: number
  name: string
  description: string
  platform: string
  rate_multiplier: number
  status: string
}> = [
  { id: 1, name: "Claude-Pro", description: "主力 Claude 销售组", platform: "anthropic", rate_multiplier: 1.0, status: "active" },
  { id: 2, name: "OpenAI-Flagship", description: "主力 OpenAI 销售组", platform: "openai", rate_multiplier: 1.0, status: "active" },
  { id: 3, name: "Gemini-2.5-Pro", description: "Gemini 销售组", platform: "gemini", rate_multiplier: 0.9, status: "active" },
]
let demoLocalGroupNextID = 4

function getDemoGroupSyncPolicy(channelID: number) {
  return demoGroupSyncPolicies.get(channelID) ?? {
    channel_id: channelID,
    enabled: false,
    mode: "observe",
    group_pattern: "",
    group_names: [],
    interval_minutes: 0,
    auto_rename_keys: false,
    auto_cleanup_stale_accounts: false,
    platform: "auto",
    base_url: "",
    group_ids: [1],
    priority: 10,
    concurrency: 10,
    key_prefix: "",
    confirm_mixed_channel_risk: false,
    auto_delete_orphan_keys: false,
    last_result: null,
  }
}

export async function demoApiFetch<T>(rawPath: string, options: RequestInit = {}): Promise<T> {
  const method = (options.method ?? "GET").toUpperCase()
  const { pathname, params } = parsePath(rawPath)

  // Auth endpoints (enforces interactive demo login from LoginPage)
  if (pathname === "/auth/login" && method === "POST") {
    let parsed: { username?: string; password?: string } = {}
    if (typeof options.body === "string") {
      try {
        parsed = JSON.parse(options.body) as { username?: string; password?: string }
      } catch {
        parsed = {}
      }
    }
    const u = (parsed.username ?? "").trim()
    const p = parsed.password ?? ""
    if (u !== DEMO_AUTH_USERNAME || p !== DEMO_AUTH_PASSWORD) {
      throw demoUnauthorizedError("账号或密码错误（演示账号：demo / demo123456）")
    }
    return {
      token: DEMO_AUTH_TOKEN,
      username: DEMO_AUTH_USERNAME,
      auth_disabled: false,
      expires_at: Math.floor(Date.now() / 1000) + 86400 * 30,
    } as T
  }
  if (pathname === "/auth/logout" && method === "POST") {
    return { ok: true } as T
  }
  if (pathname === "/auth/me") {
    const token = readDemoSessionToken()
    if (token !== DEMO_AUTH_TOKEN) {
      throw demoUnauthorizedError("未登录演示账号")
    }
    return { username: DEMO_AUTH_USERNAME, auth_disabled: false } as T
  }

  const keyModels = pathname.match(/^\/ohlao\/key-hub\/keys\/(\d+\/\d+)\/models$/)
  if ((keyModels || pathname === "/ohlao/key-hub/sync-models") && method === "POST") {
    return demoModelSync(JSON.parse(String(options.body)), keyModels?.[1]) as T
  }

  const groupSyncPolicyMatch = pathname.match(/^\/channels\/(\d+)\/group-sync-policy$/)
  if (groupSyncPolicyMatch) {
    const channelID = Number(groupSyncPolicyMatch[1])
    if (method === "GET") {
      return getDemoGroupSyncPolicy(channelID) as T
    }
    if (method === "PUT") {
      const body = typeof options.body === "string" ? (JSON.parse(options.body) as Record<string, unknown>) : {}
      const saved = { ...getDemoGroupSyncPolicy(channelID), ...body, channel_id: channelID, updated_at: new Date().toISOString() }
      demoGroupSyncPolicies.set(channelID, saved)
      return saved as T
    }
  }
  const groupSyncRunMatch = pathname.match(/^\/channels\/(\d+)\/group-sync-policy\/(preview|run)$/)
  if (groupSyncRunMatch && method === "POST") {
    const channelID = Number(groupSyncRunMatch[1])
    const dryRun = groupSyncRunMatch[2] === "preview"
    return {
      dry_run: dryRun,
      channel_id: channelID,
      scanned_groups: 2,
      covered_groups: 1,
      matched_groups: 1,
      new_groups: 0,
      existing_unsynced_groups: 1,
      orphan_keys: 0,
      deleted_keys: 0,
      provisioned: 0,
      keys_renamed: 0,
      accounts_renamed: 0,
      stale_accounts_deleted: 0,
      failed: 0,
      skipped: 1,
      warnings: [],
      items: [
        {
          upstream_group_name: "openai-vip",
          ratio: 0.8,
          status: "planned",
          reason: "上游分组已有密钥但尚未接入 Sub2API；执行时将直接复用（演示模式）",
        },
      ],
      ran_at: new Date().toISOString(),
      applied: false,
    } as T
  }
  const keyMaintenanceMatch = pathname.match(/^\/channels\/(\d+)\/keys-workspace\/maintenance$/)
  if (keyMaintenanceMatch && method === "POST") {
    const body = typeof options.body === "string" ? (JSON.parse(options.body) as { action?: string; dry_run?: boolean }) : {}
    return {
      action: body.action || "all",
      dry_run: Boolean(body.dry_run),
      duplicate_keys: 0,
      orphan_keys: 0,
      missing_groups: 0,
      renameable_keys: 0,
      stale_accounts: 0,
      deleted: 0,
      created: 0,
      renamed: 0,
      accounts_renamed: 0,
      deleted_accounts: 0,
      failed: 0,
      items: [],
    } as T
  }
  if (pathname === "/ohlao/groups") {
    if (method === "GET") {
      return [...demoLocalGroups] as T
    }
    if (method === "POST") {
      const body = typeof options.body === "string" ? (JSON.parse(options.body) as Record<string, unknown>) : {}
      const created = {
        id: demoLocalGroupNextID++,
        name: String(body.name || "New-Group"),
        description: String(body.description || ""),
        platform: String(body.platform || "openai"),
        rate_multiplier: Number(body.rate_multiplier ?? 1),
        status: String(body.status || "active"),
      }
      demoLocalGroups.push(created)
      return created as T
    }
  }
  const localGroupItemMatch = pathname.match(/^\/ohlao\/groups\/(\d+)$/)
  if (localGroupItemMatch) {
    const gid = Number(localGroupItemMatch[1])
    const idx = demoLocalGroups.findIndex((g) => g.id === gid)
    if (method === "PUT" && idx >= 0) {
      const body = typeof options.body === "string" ? (JSON.parse(options.body) as Record<string, unknown>) : {}
      demoLocalGroups[idx] = {
        ...demoLocalGroups[idx],
        name: body.name != null ? String(body.name) : demoLocalGroups[idx].name,
        description: body.description != null ? String(body.description) : demoLocalGroups[idx].description,
        platform: body.platform != null ? String(body.platform) : demoLocalGroups[idx].platform,
        rate_multiplier: body.rate_multiplier != null ? Number(body.rate_multiplier) : demoLocalGroups[idx].rate_multiplier,
        status: body.status != null ? String(body.status) : demoLocalGroups[idx].status,
      }
      return demoLocalGroups[idx] as T
    }
    if (method === "DELETE" && idx >= 0) {
      demoLocalGroups.splice(idx, 1)
      return { ok: true, id: gid } as T
    }
  }
  if (pathname === "/ohlao/upstream-models/pricing-sync/preview" && method === "POST") {
    const body = typeof options.body === "string" ? (JSON.parse(options.body) as Record<string, unknown>) : {}
    const gid = Number(body.target_group_id || demoLocalGroups[0]?.id || 1)
    const chId = Number(body.channel_id || 101)
    const upGroup = String(body.upstream_group || "")
    const priceMode = body.price_mode === "effective" ? "effective" : "standard"
    const onlyMismatch = Boolean(body.only_mismatch_or_missing)
    const filterModels = Array.isArray(body.models) ? new Set(body.models.map((m) => String(m).toLowerCase())) : null
    const target = demoLocalGroups.find((g) => g.id === gid) ?? demoLocalGroups[0]
    const offers = DEMO_MODEL_PLAZA_AGG.flatMap((m) => m.offers).filter((o) => {
      if (Number(o.ChannelID) !== chId) return false
      if (upGroup && String(o.GroupName || "") !== upGroup) return false
      if (filterModels && !filterModels.has(String(o.ModelName || "").toLowerCase())) return false
      return true
    })
    const items = offers.map((o, idx) => {
      const stdIn = Number(o.standard_input_per_1m || 0)
      const stdOut = Number(o.standard_output_per_1m || 0)
      const effIn = Number(o.effective_input_per_1m || stdIn)
      const effOut = Number(o.effective_output_per_1m || stdOut)
      const in1m = priceMode === "effective" ? effIn : stdIn
      const out1m = priceMode === "effective" ? effOut : stdOut
      const mismatch = ["mismatch_high", "mismatch_low", "mismatch_mixed"].includes(String(o.price_vs_official_status || "")) || idx === 0
      const hasCurrent = idx === 0
      const status = in1m <= 0 && out1m <= 0 ? "skipped" : hasCurrent ? "update" : "add"
      const selected = (status === "add" || status === "update") && (!onlyMismatch || mismatch)
      return {
        model_name: String(o.ModelName),
        channel_id: chId,
        channel_name: String(o.ChannelName || "Demo Channel"),
        upstream_group: String(o.GroupName || upGroup || "default"),
        platform: String(o.Platform || target?.platform || "openai"),
        category: String(o.Category || "text"),
        status,
        price_vs_official_status: mismatch ? "mismatch_high" : "match",
        reference_source: hasCurrent ? "local_sub2api" : "official",
        mismatch_or_missing: mismatch || !hasCurrent,
        selected,
        current: hasCurrent ? { billing_mode: "token", input_per_1m: Number((in1m * 0.9).toFixed(4)), output_per_1m: Number((out1m * 0.9).toFixed(4)) } : null,
        proposed: in1m > 0 || out1m > 0 ? { billing_mode: "token", input_per_1m: in1m, output_per_1m: out1m } : null,
      }
    })
    const add = items.filter((i) => i.status === "add").length
    const update = items.filter((i) => i.status === "update").length
    const unchanged = items.filter((i) => i.status === "unchanged").length
    const skipped = items.filter((i) => i.status === "skipped").length
    const mismatchCount = items.filter((i) => i.mismatch_or_missing).length
    const selectedCount = items.filter((i) => i.selected).length
    const warnings =
      priceMode === "effective" && target && Math.abs(target.rate_multiplier - 1) > 0.001
        ? [`目标分组「${target.name}」当前倍率为 ${target.rate_multiplier}×，写入「上游折后实价」后用户结算会再乘以 ${target.rate_multiplier}×`]
        : []
    return {
      target_group: {
        id: target?.id ?? gid,
        name: target?.name ?? "Claude-Pro",
        platform: target?.platform ?? "anthropic",
        rate_multiplier: target?.rate_multiplier ?? 1,
        existing_pricing_count: 2,
      },
      price_mode: priceMode,
      only_mismatch_or_missing: onlyMismatch,
      warnings,
      summary: {
        total: items.length,
        add,
        update,
        unchanged,
        skipped,
        mismatch_or_missing: mismatchCount,
        selected_count: selectedCount,
        preserved_existing: 1,
      },
      items,
    } as T
  }
  if (pathname === "/ohlao/upstream-models/pricing-sync/apply" && method === "POST") {
    const body = typeof options.body === "string" ? (JSON.parse(options.body) as Record<string, unknown>) : {}
    const gid = Number(body.target_group_id || demoLocalGroups[0]?.id || 1)
    const target = demoLocalGroups.find((g) => g.id === gid) ?? demoLocalGroups[0]
    const models = Array.isArray(body.models) ? body.models.map((m) => String(m)) : []
    return {
      target_group: {
        id: target?.id ?? gid,
        name: target?.name ?? "Claude-Pro",
        rate_multiplier: target?.rate_multiplier ?? 1,
      },
      price_mode: body.price_mode === "effective" ? "effective" : "standard",
      applied_models: models,
      added_count: Math.max(0, models.length - 1),
      updated_count: models.length > 0 ? 1 : 0,
      skipped_count: 0,
      total_group_entries: models.length + 1,
    } as T
  }
  if (pathname === "/ohlao/upstream-status/verify" && method === "POST") {
    return {
      verified_at: new Date().toISOString(),
      channels: DEMO_CHANNELS.map((c) => ({ channel_id: c.id, channel_name: c.name, group_count: 2, verified_at: new Date().toISOString() })),
      failed: 0,
    } as T
  }
  const schedulerGroupAccMatch = pathname.match(/^\/ohlao\/scheduler\/groups\/(\d+)\/accounts(?:\/(\d+))?$/)
  if (schedulerGroupAccMatch && (method === "POST" || method === "DELETE")) {
    const groupID = Number(schedulerGroupAccMatch[1])
    if (method === "DELETE") {
      return { removed: true, group_id: groupID, account_id: Number(schedulerGroupAccMatch[2] ?? 0) } as T
    }
    const body = typeof options.body === "string" ? (JSON.parse(options.body) as { account_ids?: number[] }) : {}
    const count = Array.isArray(body.account_ids) ? body.account_ids.length : 0
    return { group_id: groupID, added: count, exists: 0, failed: 0, results: [] } as T
  }

  // Write requests succeed gracefully in-memory inside Demo Mode
  if (method !== "GET" && method !== "HEAD") {
    if (pathname === "/settings/config") {
      return {
        applied: true,
        applied_sections: ["scheduler", "notifications", "proxy", "upstream"],
        message: "在线演示模式：配置已保存并立即生效",
      } as T
    }
    if (pathname === "/settings/apply") {
      return {
        applied: true,
        applied_sections: ["scheduler", "notifications"],
        message: "在线演示模式：已模拟热重载配置",
      } as T
    }
    if (pathname === "/instances/main/test-connection") {
      return {
        ok: true,
        db_configured: true,
        db_ok: true,
        db_tables_ok: true,
        api_configured: true,
        api_ok: true,
        group_count: 6,
        write_disabled: false,
        capabilities: {
          scoped_key: false,
          groups_read: true,
          accounts_read: true,
          account_health_read: true,
          summary: "全功能权限就绪（含分组管理、账号自愈与健康分体检）",
        },
      } as T
    }
    if (/^\/ohlao\/scheduler\/accounts\/\d+\/test$/.test(pathname)) {
      return {
        ok: true,
        latency_ms: 268,
        model_id: "gpt-4o-mini",
        status: "ok",
      } as T
    }
    if (/^\/ohlao\/scheduler\/accounts\/\d+\/(?:recover-state|clear-error|clear-rate-limit)$/.test(pathname)) {
      return {
        ok: true,
        message: "在线演示模式：已完成账号状态一键恢复",
      } as T
    }
    if (/^\/owned-sites\/\d+\/newapi\/channels\/batch$/.test(pathname)) {
      return {
        action: "test",
        total: 4,
        succeeded: 4,
        failed: 0,
        results: [],
      } as T
    }
    if (/^\/owned-sites\/\d+\/newapi\/channels\/\d+\/fetch-models$/.test(pathname)) {
      return {
        models: ["gpt-4o", "gpt-4o-mini", "claude-sonnet-4-5", "gemini-2.5-pro"],
        count: 4,
      } as T
    }
    if (/^\/owned-sites\/\d+\/newapi\/autopilot\/run$/.test(pathname)) {
      return {
        scanned_channels: 4,
        created: 1,
        cleared: 0,
        active_pending: 1,
      } as T
    }
    if (pathname === "/notifications/channels/test-draft") {
      return {
        ok: true,
        message: "在线演示模式：测试消息已发送",
      } as T
    }
    if (pathname === "/settings/proxy/test") {
      return {
        ok: true,
        latency_ms: 42,
        ip: "203.0.113.10",
        provider: "Demo Edge",
      } as T
    }
    const dismissMatch = pathname.match(/^\/ohlao\/autopilot\/actions\/(\d+)\/(?:dismiss|apply|rollback)$/)
    if (dismissMatch) {
      dismissedAutopilotIds.add(Number(dismissMatch[1]))
      return {
        applied: true,
        overview: {
          ...DEMO_AUTOPILOT_OVERVIEW,
          pending_actions: DEMO_AUTOPILOT_OVERVIEW.pending_actions.filter((a) => !dismissedAutopilotIds.has(a.id)),
        },
      } as T
    }
    return {
      ok: true,
      demo: true,
      message: "在线演示模式：已模拟执行操作（未写入真实后端）",
    } as T
  }

  // Version & System
  if (pathname === "/version") {
    return {
      name: "ops",
      title: "OPS",
      author: "ops",
      version: "2.6.6",
      latest_version: "2.6.6",
      update_available: false,
      can_self_update: false,
      repo_url: "https://github.com/margetrp-hub/ohlao-ops",
      release_url: "https://github.com/margetrp-hub/ohlao-ops/releases",
    } as T
  }
  if (pathname === "/system/capabilities") {
    const caps: SystemCapabilities = {
      app_title: "OPS",
      show_instance_overview: true,
      version: "2.6.6",
      database_driver: "postgres",
      auth_enabled: true,
      sub2api_configured: true,
      sub2api_connected: true,
      sub2api_writer_mode: "admin_api",
      newapi_configured: true,
      newapi_primary_site_id: 3,
      newapi_primary_site_name: "NewAPI 分站",
      redis_hot_state_enabled: true,
      jobs: [
        { name: "balance_sync", running: false, last_success_at: isoMinutesAgo(2), last_duration_ms: 412, consecutive_failures: 0 },
        { name: "rate_sync", running: false, last_success_at: isoMinutesAgo(1), last_duration_ms: 285, consecutive_failures: 0 },
        { name: "rate_margin_guard", running: false, last_success_at: isoMinutesAgo(1), last_duration_ms: 146, consecutive_failures: 0 },
        { name: "model_plaza_sync", running: false, last_success_at: isoMinutesAgo(14), last_duration_ms: 688, consecutive_failures: 0 },
      ],
    }
    return caps as T
  }
  if (pathname === "/instances/main/config") {
    return {
      display_name: "Sub2API 主站",
      api_base_url: "https://gateway.demo.example",
      database_host: "postgres.demo.internal",
      database_port: 5432,
      admin_api_key_configured: true,
      database_dsn_configured: true,
      database_dsn_from_env: false,
      write_disabled: false,
    } as T
  }
  if (pathname === "/settings/config") {
    return DEMO_SYSTEM_CONFIG_RESPONSE as T
  }
  if (pathname === "/settings/backup/status") {
    const latest = {
      name: `ops-backup-${dateDaysAgo(0)}.sql.gz`,
      size_bytes: 1_842_910,
      created_at: isoDaysAgo(0, 3, 0),
      download_path: "/api/settings/backup/download/demo",
    }
    const status: SystemBackupStatus = {
      config_path: "/data/config.yaml",
      database_driver: "postgres",
      backup_dir: "/data/backups",
      object_line: "ops-main",
      remote: {
        enabled: false,
        provider: "s3",
        configured: false,
      },
      lines: [
        {
          key: "ops_db",
          name: "OPS 业务库",
          owner: "OPS",
          source: "postgres",
          local_path: "/data/backups",
          mode: "daily_dump",
          note: "每日凌晨自动快照",
        },
      ],
      backups: [latest],
      latest_backup: latest,
      note: "在线演示模式展示备份结构与最近快照记录，不执行真实磁盘读写。",
    }
    return status as T
  }
  if (pathname === "/settings/accounting-source/preflight") {
    return {
      ok: true,
      checked_at: isoMinutesAgo(0),
      checked_tables: 8,
      issues: [],
    } as T
  }
  if (pathname === "/settings/accounting-source") {
    const src: AccountingSourceStatus = {
      connected: true,
      host: "postgres.demo.internal",
      port: 5432,
      database: "sub2api_demo",
      latest_usage_at: isoMinutesAgo(1),
    }
    return src as T
  }

  // Dashboard
  if (pathname === "/dashboard/summary") {
    return {
      total_channels: DEMO_CHANNELS.length,
      active_channels: DEMO_CHANNELS.length,
      failed_channels: 0,
      low_balance_channels: 1,
      total_balance: Number(DEMO_CHANNELS.reduce((s, c) => s + (c.last_balance ?? 0), 0).toFixed(2)),
      today_cost: Number(DEMO_CHANNELS.reduce((s, c) => s + (c.today_cost ?? 0), 0).toFixed(2)),
      total_cost: Number(DEMO_CHANNELS.reduce((s, c) => s + (c.total_cost ?? 0), 0).toFixed(2)),
      today_rate_changes: 2,
      recent_rate_changes: [
        { id: 1, channel_id: 103, model_name: "claude-tier1", old_ratio: 0.95, new_ratio: 0.85, changed_at: isoMinutesAgo(42) },
        { id: 2, channel_id: 106, model_name: "default", old_ratio: 0.98, new_ratio: 1.13, changed_at: isoMinutesAgo(115) },
        { id: 3, channel_id: 102, model_name: "openai-vip", old_ratio: 0.85, new_ratio: 0.8, changed_at: isoDaysAgo(1, 14, 20) },
        { id: 4, channel_id: 101, model_name: "claude-pro", old_ratio: 1.0, new_ratio: 0.96, changed_at: isoDaysAgo(2, 9, 10) },
      ],
      lowest_channel: { channel_id: 106, channel_name: "OpenRoute Hub", balance: 140.0, threshold: 200 },
      channels: DEMO_CHANNELS.map((c) => ({
        channel_id: c.id,
        channel_name: c.name,
        type: c.type,
        balance: c.last_balance,
        today_cost: c.today_cost,
        total_cost: c.total_cost,
      })),
    } as T
  }
  if (pathname === "/dashboard/balance-trend") {
    return buildBalanceTrend(Number(params.get("days") || 7)) as T
  }
  if (pathname === "/dashboard/cost-trend") {
    return buildCostTrend(Number(params.get("days") || 7)) as T
  }
  if (pathname === "/ohlao/billing-summary") {
    return {
      generated_at: isoMinutesAgo(1),
      source: { connected: true },
      today_customer_revenue: 1642.8,
      today_internal_revenue: 154.7,
      today_requests: 46240,
    } as T
  }
  if (pathname === "/rate-changes") {
    return {
      items: [
        { id: 1, channel_id: 103, model_name: "claude-tier1", old_ratio: 0.95, new_ratio: 0.85, changed_at: isoMinutesAgo(42) },
        { id: 2, channel_id: 106, model_name: "default", old_ratio: 0.98, new_ratio: 1.13, changed_at: isoMinutesAgo(115) },
        { id: 3, channel_id: 102, model_name: "openai-vip", old_ratio: 0.85, new_ratio: 0.8, changed_at: isoDaysAgo(1, 14, 20) },
        { id: 4, channel_id: 101, model_name: "claude-pro", old_ratio: 1.0, new_ratio: 0.96, changed_at: isoDaysAgo(2, 9, 10) },
      ],
      total: 4,
      page: 1,
      page_size: 20,
      pages: 1,
    } as T
  }
  if (pathname === "/notifications/logs") {
    return {
      items: [
        { id: 1, event: "rate_change", title: "NovaGate AI 分组倍率下调 0.95× → 0.85×", channel_name: "Telegram 运维群", status: "sent", created_at: isoMinutesAgo(42) },
        { id: 2, event: "balance_low", title: "OpenRoute Hub 余额低于阈值 ($140.00 / $200.00)", channel_name: "飞书告警机器人", status: "sent", created_at: isoMinutesAgo(95) },
      ],
      total: 2,
    } as T
  }
  if (pathname === "/announcements") {
    return {
      items: [
        { id: 1, channel_id: 101, channel_name: "Acme Relay", title: "Claude 4.5 专属分组新增双活节点，P90 延迟降低 22%", content: "已平滑切换至新加坡与美西双活路由。", published_at: isoDaysAgo(1, 8, 0) },
        { id: 2, channel_id: 102, channel_name: "CloudPeak API", title: "OpenAI VIP 分组限时 0.80× 优惠", content: "自动同步至模型广场并已计入折后成本。", published_at: isoDaysAgo(2, 16, 30) },
      ],
      total: 2,
    } as T
  }

  // Channels & Owned Sites
  if (pathname === "/channels") {
    return DEMO_CHANNELS as T
  }
  const keysWorkspaceMatch = pathname.match(/^\/channels\/(\d+)\/keys-workspace$/)
  if (keysWorkspaceMatch) {
    const chId = Number(keysWorkspaceMatch[1])
    const ch = (DEMO_CHANNELS.find((c) => c.id === chId) ?? DEMO_CHANNELS[0]) as unknown as Channel
    const ws: ChannelKeyWorkspaceResponse = {
      channel: ch,
      synced_at: isoMinutesAgo(2),
      sub2api_connected: true,
      can_write: true,
      upstream_groups: [
        { id: 1, name: "claude-pro", description: "Claude 主力分组", ratio: 0.78, rate_verified: true, max_ratio: 1.0, inferred_platform: "anthropic" },
        { id: 2, name: "openai-vip", description: "OpenAI VIP 分组", ratio: 0.8, rate_verified: true, max_ratio: 1.0, inferred_platform: "openai" },
      ],
      sub2api_groups: [
        { id: 1, name: "Claude-Pro", platform: "anthropic", status: "active", rate_multiplier: 1.0 },
        { id: 2, name: "OpenAI-Flagship", platform: "openai", status: "active", rate_multiplier: 1.0 },
      ],
      platform_defaults: [
        { platform: "anthropic", base_url: ch.site_url, concurrency: 10, priority: 10 },
        { platform: "openai", base_url: `${ch.site_url}/v1`, concurrency: 10, priority: 10 },
      ],
      items: [
        {
          id: 1001,
          key: "sk-demo****a901",
          key_masked_view: "sk-demo****a901",
          name: `${ch.name}-primary`,
          status: "active",
          group: "claude-pro",
          group_name: "claude-pro",
          group_description: "Claude 主力分组",
          group_ratio: 0.78,
          quota: 0,
          quota_used: 412.8,
          unlimited_quota: true,
          expired_time: -1,
          model_limits_enabled: false,
          cross_group_retry: true,
          rate_limit_5h: 0,
          rate_limit_1d: 0,
          rate_limit_7d: 0,
          usage_5h: 34.2,
          usage_1d: 186.4,
          usage_7d: 942.0,
          synced_to_sub2api: true,
          linked_accounts: [
            {
              id: 11,
              name: `${ch.name} · Claude-Pro`,
              platform: "anthropic",
              base_url: ch.site_url,
              status: "active",
              schedulable: true,
              concurrency: 10,
              priority: 10,
              rate_multiplier: 0.78,
              match_source: "精确 key 匹配",
              groups: [{ id: 1, name: "Claude-Pro", platform: "anthropic", rate_multiplier: 1.0 }],
            },
          ],
        },
        {
          id: 1002,
          key: "sk-demo****b204",
          key_masked_view: "sk-demo****b204",
          name: `${ch.name}-standby`,
          status: "active",
          group: "openai-vip",
          group_name: "openai-vip",
          group_description: "OpenAI VIP 分组",
          group_ratio: 0.8,
          quota: 500,
          quota_used: 24.5,
          unlimited_quota: false,
          expired_time: -1,
          model_limits_enabled: false,
          cross_group_retry: false,
          rate_limit_5h: 0,
          rate_limit_1d: 0,
          rate_limit_7d: 0,
          usage_5h: 2.1,
          usage_1d: 11.8,
          usage_7d: 24.5,
          synced_to_sub2api: false,
          linked_accounts: [],
        },
      ],
      summary: {
        total_keys: 2,
        synced_keys: 1,
        unsynced_keys: 1,
        upstream_group_count: 2,
      },
    }
    return ws as T
  }
  if (pathname === "/channels/rates") {
    return [
      { id: 1, channel_id: 101, model_name: "claude-pro", description: "Claude 主力", ratio: 1.0, completion_ratio: 1, first_seen_at: isoDaysAgo(30), last_seen_at: isoMinutesAgo(3) },
      { id: 2, channel_id: 101, model_name: "openai-std", description: "OpenAI 标准", ratio: 0.9, completion_ratio: 1, first_seen_at: isoDaysAgo(30), last_seen_at: isoMinutesAgo(3) },
      { id: 3, channel_id: 102, model_name: "openai-vip", description: "OpenAI VIP", ratio: 0.8, completion_ratio: 1, first_seen_at: isoDaysAgo(30), last_seen_at: isoMinutesAgo(3) },
      { id: 4, channel_id: 102, model_name: "gpt-4o-mini", description: "轻量对话", ratio: 0.65, completion_ratio: 1, first_seen_at: isoDaysAgo(30), last_seen_at: isoMinutesAgo(3) },
      { id: 5, channel_id: 103, model_name: "claude-tier1", description: "Claude 优惠", ratio: 0.85, completion_ratio: 1, first_seen_at: isoDaysAgo(30), last_seen_at: isoMinutesAgo(3) },
      { id: 6, channel_id: 103, model_name: "gemini-direct", description: "Gemini 直连", ratio: 0.8, completion_ratio: 1, first_seen_at: isoDaysAgo(30), last_seen_at: isoMinutesAgo(3) },
      { id: 7, channel_id: 104, model_name: "cn-standard", description: "国模直连", ratio: 1.0, completion_ratio: 1, first_seen_at: isoDaysAgo(30), last_seen_at: isoMinutesAgo(3) },
      { id: 8, channel_id: 105, model_name: "codex-pool", description: "OpenAI 兼容", ratio: 0.88, completion_ratio: 1, first_seen_at: isoDaysAgo(30), last_seen_at: isoMinutesAgo(3) },
      { id: 9, channel_id: 106, model_name: "default", description: "备用主线", ratio: 1.13, completion_ratio: 1, first_seen_at: isoDaysAgo(30), last_seen_at: isoMinutesAgo(3) },
    ] as T
  }
  if (pathname === "/owned-sites") {
    return DEMO_OWNED_SITES as T
  }
  const poolLedgerMatch = pathname.match(/^\/owned-sites\/(\d+)\/account-ledger$/)
  if (poolLedgerMatch) {
    const siteId = Number(poolLedgerMatch[1])
    return {
      source: { connected: true },
      summary: {
        total_accounts: 3,
        active_accounts: 3,
        manual_cost: 90,
        gateway_billed_cost: 164.5,
        gateway_total_billed_cost: 428.0,
        gateway_requests: 6420,
        gateway_total_requests: 19840,
        total_tokens: 14_200_000,
        cached_tokens: 6_800_000,
        gateway_source: "sub2api",
        gateway_account_count: 3,
      },
      items: [
        {
          id: `pool-${siteId}-a1`,
          name: `demo-seat-${siteId}-01`,
          display_name: `Pool Seat #${siteId}01`,
          account_kind: "oauth",
          provider: siteId === 1 ? "anthropic" : "openai",
          plan_type: "max",
          disabled: false,
          deleted: false,
          success_requests: 2840,
          failure_requests: 4,
          total_tokens: 6_400_000,
          input_tokens: 2_100_000,
          output_tokens: 1_100_000,
          cached_tokens: 3_200_000,
          reasoning_tokens: 0,
          manual_cost: 30,
          note: "月付演示批次",
          gateway_billing_allocated: true,
          gateway_billed_cost: 74.2,
          gateway_billing_basis: "请求分摊",
          last_used_at: isoMinutesAgo(2),
          stats_updated_at: isoMinutesAgo(2),
        },
        {
          id: `pool-${siteId}-a2`,
          name: `demo-seat-${siteId}-02`,
          display_name: `Pool Seat #${siteId}02`,
          account_kind: "oauth",
          provider: siteId === 1 ? "anthropic" : "openai",
          plan_type: "pro",
          disabled: false,
          deleted: false,
          success_requests: 2120,
          failure_requests: 2,
          total_tokens: 4_800_000,
          input_tokens: 1_600_000,
          output_tokens: 900_000,
          cached_tokens: 2_300_000,
          reasoning_tokens: 0,
          manual_cost: 30,
          note: "月付演示批次",
          gateway_billing_allocated: true,
          gateway_billed_cost: 52.8,
          gateway_billing_basis: "请求分摊",
          last_used_at: isoMinutesAgo(5),
          stats_updated_at: isoMinutesAgo(2),
        },
      ],
    } as T
  }

  // Analysis & Accounting
  if (pathname === "/ohlao/rate-monitor") {
    return {
      has_snapshot: true,
      refreshing: false,
      generated_at: isoMinutesAgo(1),
      source: { connected: true },
      can_write: true,
      billing: {
        profit_verified: true,
        unverified_cost_channels: 0,
        today_actual_cost: 1186.4,
        today_billed_cost: 1642.8,
        today_user_billed_cost: 1642.8,
        today_internal_billed_cost: 154.7,
        today_local_pool_billed_cost: 164.5,
        today_profit: 456.4,
        today_profit_rate: 456.4 / 1642.8,
        today_requests: 46240,
        total_actual_cost: 38940.5,
        total_billed_cost: 52410.0,
        total_profit: 13469.5,
        total_requests: 1_420_000,
        range_key: "today",
        range_label: "今日",
        range_start: dateDaysAgo(0),
        range_end: dateDaysAgo(0),
      },
      business: DEMO_BUSINESS_CHANNELS,
      business_channels: DEMO_BUSINESS_CHANNELS,
      items: [],
      errors: [],
    } as T
  }
  if (pathname === "/ohlao/cashflow-summary") {
    const range = params.get("range") || "today"
    const mult = range === "today" ? 1 : range === "7d" ? 7 : 20
    const balanceRev = Number((1080 * mult).toFixed(2))
    const subRev = Number((340 * mult).toFixed(2))
    const onlineRev = balanceRev + subRev
    const cdkRev = Number((480 * mult).toFixed(2))
    const manualRev = Number((280 * mult).toFixed(2))
    const bonusRev = Number((120 * mult).toFixed(2))
    const rawRecharge = Number((1560 * mult).toFixed(2))
    const discRecharge = Number((1250 * mult).toFixed(2))
    const extCost = Number((90 * mult).toFixed(2))
    const totalPaid = discRecharge + extCost
    return {
      range_key: range,
      range_label: range === "today" ? "今日" : range === "7d" ? "近 7 天" : "本月",
      range_start: dateDaysAgo(mult - 1),
      range_end: dateDaysAgo(0),
      generated_at: isoMinutesAgo(1),
      sub2api_connected: true,
      cash_in: {
        balance_recharge_revenue: balanceRev,
        balance_orders: 18 * mult,
        subscription_revenue: subRev,
        subscription_orders: 6 * mult,
        online_revenue: onlineRev,
        online_orders: 24 * mult,
        cdk_redeem_revenue: cdkRev,
        cdk_redeem_orders: 8 * mult,
        admin_manual_revenue: manualRev,
        admin_manual_orders: 3 * mult,
        bonus_credit_total: bonusRev,
        bonus_credit_records: 5 * mult,
        total_revenue: onlineRev + cdkRev + manualRev,
        total_orders: 35 * mult,
      },
      cash_out: {
        raw_channel_recharge: rawRecharge,
        discounted_channel_recharge: discRecharge,
        recharge_records: 4 * mult,
        external_purchase_cost: extCost,
        external_cost_records: 1 * mult,
        total_paid: totalPaid,
      },
      net_cashflow: onlineRev + cdkRev + manualRev - totalPaid,
      channels: [
        { channel_id: 101, channel_name: "Acme Relay", discounted_paid: Number((620 * mult).toFixed(2)) },
        { channel_id: 102, channel_name: "CloudPeak API", discounted_paid: Number((410 * mult).toFixed(2)) },
        { channel_id: 103, channel_name: "NovaGate AI", discounted_paid: Number((220 * mult).toFixed(2)) },
      ],
    } as T
  }
  if (pathname === "/ohlao/daily-accounting-closures") {
    const range = params.get("range") || "month"
    return buildDailyClosures(range === "7d" ? 7 : 20) as T
  }
  if (pathname === "/ohlao/recharge-ledger") {
    return {
      generated_at: isoMinutesAgo(2),
      range_label: "近 30 天",
      summary: { total_recharged: 28400, total_discounted_paid: 22960, total_consumed: 24120, net_balance: 4280, total_records: 36 },
      channels: DEMO_CHANNELS.map((c) => ({
        channel_id: c.id,
        channel_name: c.name,
        channel_type: c.type,
        recharge: Number(((c.total_cost ?? 1000) * 0.45).toFixed(2)),
        consumption: Number(((c.total_cost ?? 1000) * 0.38).toFixed(2)),
        balance: c.last_balance ?? 0,
      })),
      items: [
        { id: 1, channel_id: 101, channel_name: "Acme Relay", amount: 1000, discounted_paid: 780, discount_rate: 0.78, created_at: isoDaysAgo(1, 11, 20), note: "在线充值" },
        { id: 2, channel_id: 102, channel_name: "CloudPeak API", amount: 600, discounted_paid: 492, discount_rate: 0.82, created_at: isoDaysAgo(2, 15, 45), note: "额度补仓" },
      ],
    } as T
  }
  if (pathname === "/ohlao/subscription-ledger") {
    const days = Array.from({ length: 14 }, (_, idx) => ({
      date: dateDaysAgo(13 - idx),
      payment_revenue: Number((260 + Math.sin(idx * 0.6) * 55).toFixed(2)),
      usage_cost: Number((150 + Math.cos(idx * 0.5) * 35).toFixed(2)),
      usage_requests: 2200 + idx * 90,
      orders: 4 + (idx % 3),
    }))
    const snap: OHLaoSubscriptionLedgerSnapshot = {
      range_key: "14d",
      range_label: "近 14 天",
      range_start: dateDaysAgo(13),
      range_end: dateDaysAgo(0),
      generated_at: isoMinutesAgo(2),
      summary: {
        payment_revenue: Number(days.reduce((s, d) => s + d.payment_revenue, 0).toFixed(2)),
        usage_cost: Number(days.reduce((s, d) => s + d.usage_cost, 0).toFixed(2)),
        usage_requests: days.reduce((s, d) => s + d.usage_requests, 0),
        orders: days.reduce((s, d) => s + d.orders, 0),
        active_subscriptions: 4,
      },
      days,
      orders: [
        { id: 801, user_email: "team-alpha@demo.example", plan_name: "Claude Pro 月卡", amount: 99, refund_amount: 0, completed_at: isoDaysAgo(1, 14, 20) },
        { id: 802, user_email: "studio-beta@demo.example", plan_name: "OpenAI Flagship 季卡", amount: 268, refund_amount: 0, completed_at: isoDaysAgo(2, 9, 45) },
        { id: 803, user_email: "lab-gamma@demo.example", plan_name: "全模型开发包", amount: 149, refund_amount: 0, completed_at: isoDaysAgo(3, 18, 10) },
      ],
      active_subscriptions: [
        { id: 1, user_email: "team-alpha@demo.example", group_name: "Claude-Pro", status: "active", daily_usage_usd: 4.82, weekly_usage_usd: 26.4, monthly_usage_usd: 68.5, daily_limit_usd: 15, weekly_limit_usd: 80, monthly_limit_usd: 240, starts_at: isoDaysAgo(12), expires_at: isoDaysAgo(-18), notes: "主力研发团队" },
        { id: 2, user_email: "studio-beta@demo.example", group_name: "OpenAI-Flagship", status: "active", daily_usage_usd: 6.15, weekly_usage_usd: 34.2, monthly_usage_usd: 92.1, daily_limit_usd: 20, weekly_limit_usd: 100, monthly_limit_usd: 300, starts_at: isoDaysAgo(20), expires_at: isoDaysAgo(-70), notes: "季卡客户" },
        { id: 3, user_email: "lab-gamma@demo.example", group_name: "Gemini-2.5-Pro", status: "active", daily_usage_usd: 2.34, weekly_usage_usd: 14.9, monthly_usage_usd: 41.2, daily_limit_usd: 12, weekly_limit_usd: 60, monthly_limit_usd: 180, starts_at: isoDaysAgo(6), expires_at: isoDaysAgo(-24) },
        { id: 4, user_email: "dev-delta@demo.example", group_name: "DeepSeek-R1", status: "active", daily_usage_usd: 1.76, weekly_usage_usd: 9.8, monthly_usage_usd: 29.6, daily_limit_usd: 10, weekly_limit_usd: 50, monthly_limit_usd: 150, starts_at: isoDaysAgo(9), expires_at: isoDaysAgo(-21) },
      ],
    }
    return snap as T
  }
  if (pathname === "/ohlao/business-external-costs") {
    return { items: [], total: 0, range_key: "month", range_label: "本月", range_start: dateDaysAgo(29), range_end: dateDaysAgo(0) } as T
  }

  // Runtime, Status, Scheduler, Autopilot, Security, Model Plaza, Key Hub
  if (pathname === "/ohlao/runtime") {
    return buildRuntimeSnapshot(params.get("window") || "1h") as T
  }
  if (pathname === "/ohlao/runtime-hot-state") {
    return {
      generated_at: isoMinutesAgo(0),
      redis: { enabled: true, configured: true, connected: true, hit: true, key: "ops:runtime:hot:1h", ttl_seconds: 120, age_seconds: 8 },
      summary: { requests: 4280, errors: 18, error_rate: 18 / 4280, ttft_p50_ms: 420, ttft_p95_ms: 1380, tps_p50: 56.2, tps_p90: 94.8 },
      by_account: [],
      by_model: [],
      by_channel: [],
    } as T
  }
  if (pathname === "/ohlao/admin/group-status") {
    const groups = [
      { name: "Claude-Pro", platform: "anthropic", total: 3, avail: 3, balance: 2225.4 },
      { name: "OpenAI-Flagship", platform: "openai", total: 3, avail: 3, balance: 1384.6 },
      { name: "Gemini-2.5-Pro", platform: "gemini", total: 2, avail: 2, balance: 742.9 },
      { name: "DeepSeek-R1", platform: "openai", total: 2, avail: 2, balance: 668.4 },
    ]
    const items: OHLaoGroupStatusItem[] = groups.map((g, idx) => {
      const reqs = 1600 - idx * 320
      const errs = idx === 3 ? 7 : 2
      return {
        group_id: idx + 1,
        group_name: g.name,
        platform: g.platform,
        rate_multiplier: 1.0,
        total_accounts: g.total,
        available_accounts: g.avail,
        available_balance_usd: g.balance,
        balance_channel_count: 2,
        low_balance_channel_count: idx === 3 ? 1 : 0,
        status: idx === 3 ? "degraded" : "healthy",
        status_source: "runtime_telemetry",
        monitor_checked_at: isoMinutesAgo(1),
        monitor_window_minutes: 360,
        monitor_requests: reqs,
        monitor_error_rate: Number(((errs / reqs) * 100).toFixed(2)),
        p90_ttft_ms: 920 + idx * 180,
        avg_tps: 64 - idx * 6,
        window_key: params.get("window") || "6h",
        bucket_seconds: 900,
        window_errors: errs,
        observed_at: isoMinutesAgo(1),
        timeline: Array.from({ length: 24 }, (_, b) => ({
          bucket_start: isoMinutesAgo((24 - b) * 15),
          checked_at: isoMinutesAgo((23 - b) * 15),
          status: idx === 3 && b === 19 ? "warning" : "healthy",
          requests: 55 + ((b * 13 + idx * 7) % 45),
          errors: idx === 3 && b === 19 ? 3 : 0,
          error_rate: idx === 3 && b === 19 ? 3.0 : 0,
          p90_ttft_ms: 820 + ((b * 37) % 340),
          avg_tps: 58 + ((b * 5) % 18),
        })),
      }
    })
    return items as T
  }
  if (pathname === "/ohlao/telemetry/official-status") {
    return {
      window_key: params.get("window") || "1h",
      window_minutes: 60,
      generated_at: isoMinutesAgo(1),
      guard_active_vendors: [],
      by_group: {},
      official_status: [
        {
          provider: "openai",
          display_name: "OpenAI",
          official_status: "operational",
          official_description: "All Systems Operational",
          official_page_url: "https://status.openai.com",
          official_checked_at: isoMinutesAgo(1),
          local_status: "healthy",
          local_success_rate: 99.7,
          avg_ttft_ms: 380,
          avg_tps: 64.2,
          cache_hit_rate: 86.4,
          sample_count: 1420,
          error_count: 4,
          verdict: "both_healthy",
          verdict_label: "双侧健康",
          verdict_detail: "官方服务与本站网关均运行平稳",
          autopilot_guard_active: false,
        },
        {
          provider: "anthropic",
          display_name: "Anthropic",
          official_status: "operational",
          official_description: "All Systems Operational",
          official_page_url: "https://status.anthropic.com",
          official_checked_at: isoMinutesAgo(1),
          local_status: "healthy",
          local_success_rate: 99.6,
          avg_ttft_ms: 460,
          avg_tps: 58.1,
          cache_hit_rate: 83.8,
          sample_count: 1840,
          error_count: 5,
          verdict: "both_healthy",
          verdict_label: "双侧健康",
          verdict_detail: "官方服务与本站网关均运行平稳",
          autopilot_guard_active: false,
        },
        {
          provider: "google",
          display_name: "Google AI",
          official_status: "operational",
          official_description: "All Systems Operational",
          official_page_url: "https://aistudio.google.com/status",
          official_checked_at: isoMinutesAgo(1),
          local_status: "healthy",
          local_success_rate: 99.7,
          avg_ttft_ms: 510,
          avg_tps: 71.5,
          cache_hit_rate: 81.2,
          sample_count: 690,
          error_count: 2,
          verdict: "both_healthy",
          verdict_label: "双侧健康",
          verdict_detail: "官方服务与本站网关均运行平稳",
          autopilot_guard_active: false,
        },
      ],
    } as T
  }
  if (pathname === "/ohlao/scheduler/accounts") {
    const groupCatalog = [
      { id: 1, name: "Claude-Pro", platform: "anthropic", status: "active", rate_multiplier: 1.0, available_balance_usd: 2225.4, balance_channel_count: 2, low_balance_channel_count: 0, priority_min: 10, priority_max: 20, scheduling_mode: "weighted_priority" },
      { id: 2, name: "OpenAI-Flagship", platform: "openai", status: "active", rate_multiplier: 1.0, available_balance_usd: 1384.6, balance_channel_count: 2, low_balance_channel_count: 0, priority_min: 10, priority_max: 20, scheduling_mode: "weighted_priority" },
      { id: 3, name: "Gemini-2.5-Pro", platform: "gemini", status: "active", rate_multiplier: 1.0, available_balance_usd: 742.9, balance_channel_count: 1, low_balance_channel_count: 0, priority_min: 10, priority_max: 10, scheduling_mode: "priority" },
      { id: 4, name: "DeepSeek-R1", platform: "openai", status: "active", rate_multiplier: 1.0, available_balance_usd: 668.4, balance_channel_count: 2, low_balance_channel_count: 1, priority_min: 10, priority_max: 30, scheduling_mode: "priority" },
      { id: 5, name: "Antigravity-Reserve", platform: "antigravity", status: "active", rate_multiplier: 0.85 },
    ]
    const assignedCatalog = groupCatalog.slice(0, 4)
    const items = [
      ...DEMO_BUSINESS_CHANNELS.map((c, idx) => {
        const grp = assignedCatalog[idx % assignedCatalog.length]
        const req1h = 320 + idx * 140
        const err1h = idx === 3 ? 4 : 1
        return {
          id: c.account_id,
          name: c.account_name,
          platform: c.platform,
          base_url: `https://api.demo-upstream-${idx + 1}.example`,
          status: "active",
          schedulable: true,
          concurrency: 10,
          priority: (idx + 1) * 10,
          rate_guard_exempt: false,
          groups: [grp.name],
          group_rates: [{ id: grp.id, name: grp.name, rate_multiplier: grp.rate_multiplier, guard_paused: false }],
          channels: [c.channel_name],
          requests_1h: req1h,
          errors_1h: err1h,
          error_rate_1h: Number((err1h / req1h).toFixed(4)),
          ttft_p50_ms: 360 + idx * 45,
          ttft_p90_ms: 820 + idx * 90,
          stream_requests_1h: Math.round(req1h * 0.85),
          slow_ttft_1h: idx === 3 ? 3 : 0,
          updated_at: isoMinutesAgo(1),
        }
      }),
      {
        id: 19,
        name: "standby-openai-ungrouped",
        platform: "openai",
        base_url: "https://api.demo-standby.example",
        status: "active",
        schedulable: false,
        concurrency: 5,
        priority: 100,
        rate_guard_exempt: false,
        groups: [],
        group_rates: [],
        channels: ["NovaGate AI"],
        requests_1h: 0,
        errors_1h: 0,
        error_rate_1h: 0,
        stream_requests_1h: 0,
        slow_ttft_1h: 0,
        updated_at: isoMinutesAgo(8),
      },
    ]
    const snapshot: OHLaoSchedulerSnapshot = {
      generated_at: isoMinutesAgo(1),
      source: { connected: true },
      total: items.length,
      can_write: false,
      strategy: {
        advanced_enabled: true,
        sticky_weighted_enabled: true,
        subscription_priority_enabled: true,
        allow_ungrouped_key_scheduling: false,
        default_concurrency: 10,
        lb_top_k: 3,
        weights: [
          { key: "cost", label: "折后成本", value: 40 },
          { key: "latency", label: "首字延迟", value: 35 },
          { key: "error", label: "错误率", value: 25 },
        ],
        priority_presets: DEMO_SYSTEM_CONFIG_RESPONSE.config.scheduler.priorityPresets,
        outbox_backlog: 0,
        runtime: { sampled_at: isoMinutesAgo(0), concurrency_queue_depth: 0, account_switch_count: 2 },
        openai_fast_policy: { enabled: false, force_priority: false, rule_count: 0, summary: "默认标准路由", rules: [] },
        rate_guard_cron: "45 */1 * * * *",
      },
      items,
      groups: groupCatalog,
    }
    return snapshot as T
  }
  if (pathname === "/ohlao/rate-guard/status") {
    return {
      enabled: true,
      checked_at: isoMinutesAgo(2),
      total_relations: 6,
      covered_relations: 5,
      inverted_accounts: 1,
      inverted_count: 1,
      healthy_count: 5,
      unknown_count: 0,
      items: [],
    } as T
  }
  if (pathname === "/ohlao/account-health") {
    return {
      available: true,
      snapshot: {
        enabled: true,
        total_accounts: 6,
        healthy_count: 5,
        degraded_count: 1,
        isolated_count: 0,
        accounts: [
          {
            account_id: 16,
            account_name: "OpenRoute-Backup-01",
            platform: "anthropic",
            score: 68,
            state: "degraded",
            isolated: false,
            reason: "近 15 分钟上游 429 波动偏高",
          },
        ],
      },
    } as T
  }
  if (pathname === "/ohlao/account-health/anti-ban-doctor") {
    return {
      available: true,
      report: {
        score: 94,
        summary: "主站防封配置整体良好，建议关注 1 个高频波动账号",
        checks: [
          { id: "tls", title: "TLS 指纹模板覆盖", status: "ok", message: "全部 OAuth 账号已绑定独立指纹" },
          { id: "rate", title: "429 冷却回避策略", status: "ok", message: "自动回避与临时不可调度已开启" },
        ],
      },
    } as T
  }
  if (pathname === "/instances/overview") {
    return {
      start_date: dateDaysAgo(0),
      end_date: dateDaysAgo(0),
      instances: [
        { id: "main", name: "Sub2API 主站", revenue: 1642.8, requests: 48210, assigned_cost: 984.2 },
        { id: "site:3", name: "NewAPI 分站", revenue: 628.4, requests: 18420, assigned_cost: 376.5 },
      ],
      costs: {
        recorded: 1360.7,
        pending: 0,
        evidence_days: 1,
        pending_days: 0,
      },
    } as T
  }
  if (pathname === "/instances/cross-impact") {
    return {
      dual_shared_count: 2,
      items: [
        {
          channel_id: 101,
          channel_name: "Acme Relay",
          host: "acme-relay.example",
          last_balance: 1482.5,
          monitor_enabled: true,
          sub2_account_count: 2,
          sub2_groups: ["Claude-Pro"],
          newapi_channel_count: 1,
          newapi_sites: ["NewAPI 分站"],
          newapi_groups: ["vip"],
          dual_shared: true,
        },
        {
          channel_id: 102,
          channel_name: "CloudPeak API",
          host: "cloudpeak.example",
          last_balance: 920.4,
          monitor_enabled: true,
          sub2_account_count: 1,
          sub2_groups: ["OpenAI-VIP"],
          newapi_channel_count: 1,
          newapi_sites: ["NewAPI 分站"],
          newapi_groups: ["default"],
          dual_shared: true,
        },
      ],
    } as T
  }
  if (/^\/owned-sites\/\d+\/newapi-snapshot$/.test(pathname)) {
    return {
      generated_at: isoMinutesAgo(0),
      source: { connected: true },
      source_mode: "hybrid",
      version: "v1.0.2",
      site_id: 3,
      site_name: "NewAPI 分站",
      can_write: true,
      summary: {
        customers: 312,
        active_customers: 284,
        channels: 4,
        active_channels: 3,
        tokens: 468,
        today_requests: 18420,
        today_revenue: 628.4,
        today_errors: 42,
        today_active_customers: 96,
      },
      channels: [
        { id: 1, name: "Acme Relay · NewAPI", type: 1, group: "default,vip", status: 1, priority: 10, weight: 5, balance: 1482.5, used_quota: 412.8, response_time: 640, test_time: Math.floor(Date.now() / 1000) - 180, models: "gpt-4o,gpt-4o-mini,claude-sonnet-4-5", base_url: "https://acme-relay.example" },
        { id: 2, name: "CloudPeak API", type: 1, group: "default", status: 1, priority: 8, weight: 3, balance: 920.4, used_quota: 218.2, response_time: 820, test_time: Math.floor(Date.now() / 1000) - 240, models: "gpt-4o,o3-mini", base_url: "https://cloudpeak.example" },
        { id: 3, name: "NovaGate Claude", type: 14, group: "vip", status: 1, priority: 9, weight: 4, balance: 742.9, used_quota: 164.0, response_time: 540, test_time: Math.floor(Date.now() / 1000) - 300, models: "claude-sonnet-4-5,claude-opus-4-1", base_url: "https://novagate.example" },
        { id: 4, name: "OpenRoute Backup", type: 1, group: "vip", status: 2, priority: 1, weight: 1, balance: 140.0, used_quota: 59.5, response_time: 1450, test_time: Math.floor(Date.now() / 1000) - 900, models: "claude-sonnet-4-5", base_url: "https://openroute.example" },
      ],
      recent_usage: [
        { id: 901, created_at: Math.floor(Date.now() / 1000) - 45, username: "demo_pro", model: "claude-sonnet-4-5", channel_name: "Acme Relay · NewAPI", amount: 0.042, duration_ms: 1420, stream: true },
        { id: 902, created_at: Math.floor(Date.now() / 1000) - 90, username: "team_ai", model: "gpt-4o", channel_name: "CloudPeak API", amount: 0.018, duration_ms: 980, stream: true },
      ],
      recent_errors: [],
    } as T
  }
  const newapiStatusMatch = pathname.match(/^\/owned-sites\/(\d+)\/newapi-status$/)
  if (newapiStatusMatch) {
    const siteID = Number(newapiStatusMatch[1]) || 3
    const winKey = params.get("window") || "6h"
    const bucketSeconds = winKey === "1h" ? 150 : winKey === "24h" ? 3600 : 900
    const windowLabel = winKey === "1h" ? "近 1 小时" : winKey === "24h" ? "近 24 小时" : "近 6 小时"
    const nowSec = Math.floor(Date.now() / 1000)
    const buildBuckets = (
      baseReq: number,
      baseLatency: number,
      baseTPS: number,
      degradedIdx: number[] = [],
      disabled = false,
    ) =>
      Array.from({ length: 24 }, (_, idx) => {
        const startUnix = nowSec - (23 - idx) * bucketSeconds
        if (disabled) {
          return {
            start_unix: startUnix,
            requests: 0,
            errors: 0,
            avg_latency_ms: 0,
            avg_tps: 0,
            status: "idle" as const,
          }
        }
        const degraded = degradedIdx.includes(idx)
        const requests = Math.max(4, baseReq + ((idx * 7) % 15))
        const errors = degraded ? Math.max(2, Math.round(requests * 0.08)) : idx % 9 === 0 ? 1 : 0
        return {
          start_unix: startUnix,
          requests,
          errors,
          avg_latency_ms: baseLatency + (degraded ? 240 : (idx % 5) * 35),
          avg_tps: Number((baseTPS + (idx % 4) * 2.1 - (degraded ? 8.5 : 0)).toFixed(1)),
          status: degraded ? ("degraded" as const) : ("healthy" as const),
        }
      })
    const channels = [
      {
        id: 1,
        name: "Acme Relay · NewAPI",
        group: "default,vip",
        status: 1,
        health: "healthy" as const,
        balance: 1482.5,
        models_count: 14,
        response_time: 640,
        requests: 960,
        errors: 4,
        success_rate: 99.6,
        avg_latency_ms: 640,
        avg_tps: 61.4,
        buckets: buildBuckets(36, 610, 59.5),
      },
      {
        id: 2,
        name: "CloudPeak API",
        group: "default",
        status: 1,
        health: "degraded" as const,
        balance: 920.4,
        models_count: 8,
        response_time: 820,
        requests: 540,
        errors: 15,
        success_rate: 97.2,
        avg_latency_ms: 820,
        avg_tps: 48.2,
        buckets: buildBuckets(20, 760, 48.0, [14, 15, 21]),
      },
      {
        id: 3,
        name: "NovaGate Claude",
        group: "vip",
        status: 1,
        health: "healthy" as const,
        balance: 742.9,
        models_count: 6,
        response_time: 540,
        requests: 680,
        errors: 2,
        success_rate: 99.7,
        avg_latency_ms: 540,
        avg_tps: 66.8,
        buckets: buildBuckets(26, 515, 65.0),
      },
      {
        id: 4,
        name: "OpenRoute Backup",
        group: "vip",
        status: 2,
        health: "idle" as const,
        balance: 140.0,
        models_count: 4,
        response_time: 1450,
        requests: 0,
        errors: 0,
        success_rate: 100,
        avg_latency_ms: 0,
        avg_tps: 0,
        buckets: buildBuckets(0, 0, 0, [], true),
      },
    ]
    return {
      generated_at: isoMinutesAgo(0),
      site_id: siteID,
      site_name: DEMO_OWNED_SITES.find((s) => s.id === siteID)?.name || "NewAPI 分站",
      source_mode: "hybrid",
      version: "v1.0.2",
      window_key: winKey,
      window_label: windowLabel,
      bucket_seconds: bucketSeconds,
      summary: {
        total_channels: 4,
        enabled_channels: 3,
        healthy_channels: 2,
        degraded_channels: 1,
        down_channels: 1,
        requests: 2180,
        errors: 21,
        success_rate: 99.0,
        avg_latency_ms: 653,
        avg_tps: 59.8,
      },
      official_status: [
        {
          provider: "openai",
          display_name: "OpenAI",
          official_status: "operational",
          official_description: "All Systems Operational",
          official_page_url: "https://status.openai.com",
          official_checked_at: isoMinutesAgo(1),
          local_status: "healthy",
          local_success_rate: 99.6,
          avg_ttft_ms: 520,
          avg_tps: 61.4,
          cache_hit_rate: 84.2,
          sample_count: 960,
          error_count: 4,
          verdict: "both_healthy",
          verdict_label: "双侧健康",
          verdict_detail: "官方服务与分站渠道均运行平稳",
          autopilot_guard_active: false,
        },
        {
          provider: "anthropic",
          display_name: "Anthropic",
          official_status: "operational",
          official_description: "All Systems Operational",
          official_page_url: "https://status.anthropic.com",
          official_checked_at: isoMinutesAgo(1),
          local_status: "healthy",
          local_success_rate: 99.7,
          avg_ttft_ms: 540,
          avg_tps: 66.8,
          cache_hit_rate: 81.9,
          sample_count: 680,
          error_count: 2,
          verdict: "both_healthy",
          verdict_label: "双侧健康",
          verdict_detail: "官方服务与分站渠道均运行平稳",
          autopilot_guard_active: false,
        },
        {
          provider: "google",
          display_name: "Google AI",
          official_status: "operational",
          official_description: "All Systems Operational",
          official_page_url: "https://aistudio.google.com/status",
          official_checked_at: isoMinutesAgo(1),
          local_status: "degraded",
          local_success_rate: 97.2,
          avg_ttft_ms: 820,
          avg_tps: 48.2,
          cache_hit_rate: 76.5,
          sample_count: 540,
          error_count: 15,
          verdict: "local_degraded",
          verdict_label: "本站上游异常",
          verdict_detail: "官方状态正常，分站部分渠道存在波动",
          autopilot_guard_active: false,
        },
      ],
      channels,
    } as T
  }
  if (/^\/owned-sites\/\d+\/newapi\/supply\/groups$/.test(pathname)) {
    return {
      source_mode: "hybrid",
      can_write: true,
      can_save_contract: true,
      groups: [
        {
          group_id: 1,
          group_name: "vip",
          platform: "newapi",
          sell_rate: 0.85,
          net_sell_rate: 0.85,
          min_cost: 0.72,
          max_cost: 1.04,
          worst_spread: -0.19,
          min_unique_providers: 2,
          min_margin_pct: 5,
          active_accounts: 2,
          unique_providers: 2,
          single_provider_risk: false,
          priority_inverted: false,
          empty_model_mapping_count: 0,
          health_level: "warning",
          issues: [],
          capability_tags: ["claude", "openai"],
          worst_net_margin_pct: 15.3,
          accounts: [],
          standby_candidates: [],
          pricing: { mode: "manual", manual_rate: 0.85, effective_rate: 0.85, conservative_rate: 0.85, active_overrides: 0, configured: 1, samples: 0, p10: 0, p50: 0, p90: 0, history_read: false },
          coverage: { models: ["claude-sonnet-4-5", "gpt-4o"], providers: { "claude-sonnet-4-5": 2, "gpt-4o": 1 }, missing: ["gpt-4o"], pending: false, source: "channels" },
        },
        {
          group_id: 2,
          group_name: "default",
          platform: "newapi",
          sell_rate: 1.0,
          net_sell_rate: 1.0,
          min_cost: 0.78,
          max_cost: 0.82,
          worst_spread: 0.18,
          min_unique_providers: 2,
          min_margin_pct: 5,
          active_accounts: 2,
          unique_providers: 2,
          single_provider_risk: false,
          priority_inverted: false,
          empty_model_mapping_count: 0,
          health_level: "healthy",
          issues: [],
          capability_tags: ["openai"],
          worst_net_margin_pct: 18.0,
          accounts: [],
          standby_candidates: [],
          pricing: { mode: "manual", manual_rate: 1.0, effective_rate: 1.0, conservative_rate: 1.0, active_overrides: 0, configured: 1, samples: 0, p10: 0, p50: 0, p90: 0, history_read: false },
          coverage: { models: ["gpt-4o", "gpt-4o-mini"], providers: { "gpt-4o": 2, "gpt-4o-mini": 2 }, missing: [], pending: false, source: "channels" },
        },
      ],
    } as T
  }
  if (/^\/owned-sites\/\d+\/newapi\/group-ratios$/.test(pathname)) {
    return {
      site_id: 2,
      ratios: { default: 1, vip: 0.85, enterprise: 0.75 },
      can_write: true,
    } as T
  }
  if (/^\/owned-sites\/\d+\/newapi\/channels\/\d+$/.test(pathname)) {
    return {
      id: 1,
      name: "Acme Relay · NewAPI",
      type: 1,
      group: "default,vip",
      status: 1,
      priority: 10,
      weight: 5,
      models: "gpt-4o,gpt-4o-mini,claude-sonnet-4-5",
      model_mapping: "",
      base_url: "https://acme-relay.example",
      response_time: 640,
    } as T
  }
  if (/^\/owned-sites\/\d+\/newapi\/autopilot\/overview$/.test(pathname)) {
    return {
      site_id: 2,
      source_mode: "hybrid",
      can_write: true,
      pending_actions: [
        {
          id: 1,
          site_id: 2,
          kind: "cost_inversion",
          severity: "p0",
          status: "pending",
          action_type: "remove_from_group",
          title: "渠道「OpenRoute Backup」在销售组 vip 存在成本倒挂",
          summary: "匹配上游折后最低成本 1.0400× 高于销售组 vip 卖价 0.8500×；建议将该渠道移出此亏损销售组。",
          channel_id: 4,
          channel_name: "OpenRoute Backup",
          group_name: "vip",
          can_rollback: false,
          updated_at: isoMinutesAgo(5),
        },
      ],
      recent_actions: [],
      summary: { pending_count: 1, p0_count: 1, applied_count: 0 },
    } as T
  }
  if (pathname === "/ohlao/autopilot/overview") {
    return {
      ...DEMO_AUTOPILOT_OVERVIEW,
      pending_actions: DEMO_AUTOPILOT_OVERVIEW.pending_actions.filter((a) => !dismissedAutopilotIds.has(a.id)),
    } as T
  }
  if (pathname === "/ohlao/key-hub/overview") {
    return {
      summary: { total_keys: 12, linked_keys: 8, unlinked_keys: 4, invalid_keys: 0, arbitrage_keys: 2, inverted_keys: 1, standby_approved: 3, channel_count: 6 },
      items: [
        { id: 1, channel_id: 101, channel_name: "Acme Relay", channel_type: "sub2api", channel_balance: 1482.5, upstream_key_id: 101, key_name: "acme-prod-claude", key_masked: "sk-demo****a901", upstream_group: "claude-pro", inferred_platform: "anthropic", upstream_ratio: 1.0, effective_ratio: 0.78, upstream_status: 1, unlimited_quota: true, remain_quota: 0, used_quota: 412.8, capability_tags: ["claude"], standby_approved: false, standby_group_ids: [], linked_account_ids: [11], linked_group_ids: [1], sales_groups: ["Claude-Pro"], health_flag: "ok", missing_streak: 0, last_seen_at: isoMinutesAgo(2) },
        { id: 2, channel_id: 103, channel_name: "NovaGate AI", channel_type: "newapi", channel_balance: 742.9, upstream_key_id: 301, key_name: "novagate-claude-standby", key_masked: "sk-demo****c301", upstream_group: "claude-tier1", inferred_platform: "anthropic", upstream_ratio: 0.85, effective_ratio: 0.72, upstream_status: 1, unlimited_quota: false, remain_quota: 480, used_quota: 20, capability_tags: ["claude"], standby_approved: true, standby_ready: true, standby_group_ids: [1], linked_account_ids: [], linked_group_ids: [], sales_groups: [], health_flag: "arbitrage", missing_streak: 0, last_seen_at: isoMinutesAgo(3) },
        { id: 3, channel_id: 106, channel_name: "OpenRoute Hub", channel_type: "sub2api", channel_balance: 140.0, upstream_key_id: 601, key_name: "openroute-backup", key_masked: "sk-demo****f601", upstream_group: "default", inferred_platform: "anthropic", upstream_ratio: 1.13, effective_ratio: 1.04, upstream_status: 1, unlimited_quota: true, remain_quota: 0, used_quota: 59.5, capability_tags: ["claude"], standby_approved: false, standby_group_ids: [], linked_account_ids: [16], linked_group_ids: [1], sales_groups: ["Claude-Pro"], health_flag: "inverted", missing_streak: 0, last_seen_at: isoMinutesAgo(2) },
      ],
      synced_at: isoMinutesAgo(3),
      generated_at: isoMinutesAgo(1),
    } as T
  }
  if (pathname === "/ohlao/security/overview") {
    return DEMO_SECURITY_OVERVIEW as T
  }
  if (pathname === "/ohlao/upstream-models/groups") {
    return {
      groups: [
        { channel_id: 101, channel_name: "Acme Relay", group_name: "claude-pro", models: 2 },
        { channel_id: 102, channel_name: "CloudPeak API", group_name: "openai-vip", models: 1 },
        { channel_id: 103, channel_name: "NovaGate AI", group_name: "claude-tier1", models: 2 },
        { channel_id: 104, channel_name: "Solaris LLM", group_name: "cn-standard", models: 1 },
      ],
      vendors: [
        { vendor: "Anthropic", models: 3, distinct_models: 1 },
        { vendor: "OpenAI", models: 2, distinct_models: 1 },
        { vendor: "Google", models: 2, distinct_models: 1 },
        { vendor: "DeepSeek", models: 1, distinct_models: 1 },
      ],
      categories: [{ key: "text", models: 4 }],
      billings: [{ key: "token", models: 4 }],
      distinctModels: DEMO_MODEL_PLAZA_AGG.length,
      totalOffers: DEMO_MODEL_PLAZA_AGG.length,
      linkedModels: 4,
      opportunityModels: 1,
      mismatchModels: 0,
      mismatchOffers: 0,
      localRefCount: 2,
      changeCounts: { added: 1, price_up: 0, price_down: 1, changed: 0, removed: 0 },
      lastSyncAt: isoMinutesAgo(2),
      autoSync: { enabled: true, intervalText: "每小时", lastRunAt: isoMinutesAgo(2), lastSaved: 4 },
    } as T
  }
  if (pathname === "/ohlao/upstream-models/aggregated") {
    return { items: DEMO_MODEL_PLAZA_AGG, total: DEMO_MODEL_PLAZA_AGG.length } as T
  }
  if (pathname === "/ohlao/upstream-models") {
    const flat = DEMO_MODEL_PLAZA_AGG.flatMap((m) => m.offers)
    return { items: flat, total: flat.length } as T
  }
  if (pathname === "/ohlao/upstream-models/changes") {
    return {
      items: [
        { id: 1, channel_id: 103, channel_name: "NovaGate AI", model_name: "claude-sonnet-4-5", group_name: "claude-tier1", change_type: "price_down", summary: "折后倍率 0.81× → 0.72×", detected_at: isoMinutesAgo(42) },
        { id: 2, channel_id: 103, channel_name: "NovaGate AI", model_name: "gemini-2.5-pro", group_name: "gemini-direct", change_type: "added", summary: "新增官方直连分组", detected_at: isoDaysAgo(1, 12, 0) },
      ],
      total: 2,
      counts: { added: 1, removed: 0, price_up: 0, price_down: 1, changed: 0 },
    } as T
  }
  if (pathname === "/ohlao/real-model-pricing") {
    const snap: OHLaoRealModelPricingSnapshot = {
      range_key: "7d",
      range_label: "近 7 天",
      range_start: dateDaysAgo(6),
      range_end: dateDaysAgo(0),
      generated_at: isoMinutesAgo(2),
      sub2api_connected: true,
      exchange_rates: {
        default_quota_cny_rate: 7.2,
        local_quota_cny_rate: 7.2,
        official_usd_cny_rate: 7.2,
        using_custom_preview: false,
      },
      summary: {
        total_captured_upstream_quota: 1420.5,
        total_expected_upstream_quota: 1398.2,
        total_real_cost_cny: 10227.6,
        total_expected_cost_cny: 10067.0,
        total_official_cost_usd: 1812.4,
        total_customer_billed_quota: 2180.0,
        total_customer_billed_cny: 15696.0,
        total_profit_cny: 5468.4,
        profit_rate: 0.3484,
        avg_cny_per_official_usd: 5.64,
        avg_official_discount_ratio: 0.783,
        real_capture_channels: 4,
        nominal_fallback_channels: 2,
        drift_alert_channels: 1,
        abnormal_channels: 0,
        fluctuating_channels: 1,
        healthy_channels: 5,
      },
      channels: [
        {
          channel_id: 101,
          channel_name: "Acme Relay",
          channel_type: "sub2api",
          site_host: "relay.acme-demo.example",
          last_balance: 1482.5,
          base_quota_cny_rate: 7.2,
          discount_rate: 0.78,
          effective_quota_cny_rate: 5.616,
          captured_upstream_quota: 842.0,
          expected_upstream_quota: 838.5,
          real_cost_cny: 6062.4,
          expected_cost_cny: 6037.2,
          official_cost_usd: 1082.0,
          customer_billed_quota: 1320.0,
          customer_billed_cny: 9504.0,
          profit_cny: 3441.6,
          profit_rate: 0.3621,
          nominal_upstream_ratio: 0.78,
          real_upstream_ratio: 0.783,
          ratio_drift_pct: 0.4,
          cny_per_official_usd: 5.6,
          official_discount_ratio: 0.778,
          pricing_source: "real_capture",
          coverage_incomplete: false,
          health_status: "healthy",
          requests: 14280,
          total_tokens: 48_920_000,
          model_count: 14,
          group_count: 2,
          groups: [
            {
              group_name: "claude-pro",
              upstream_ratio: 0.78,
              real_upstream_ratio: 0.783,
              ratio_drift_pct: 0.4,
              captured_upstream_quota: 842.0,
              official_cost_usd: 1082.0,
              expected_upstream_quota: 838.5,
              official_discount_ratio: 0.778,
              requests: 14280,
              share_pct: 100,
            },
          ],
        },
        {
          channel_id: 103,
          channel_name: "NovaGate AI",
          channel_type: "newapi",
          site_host: "api.novagate-demo.example",
          last_balance: 742.9,
          base_quota_cny_rate: 7.2,
          discount_rate: 0.72,
          effective_quota_cny_rate: 5.184,
          captured_upstream_quota: 578.5,
          expected_upstream_quota: 559.7,
          real_cost_cny: 4165.2,
          expected_cost_cny: 4029.8,
          official_cost_usd: 730.4,
          customer_billed_quota: 860.0,
          customer_billed_cny: 6192.0,
          profit_cny: 2026.8,
          profit_rate: 0.3273,
          nominal_upstream_ratio: 0.72,
          real_upstream_ratio: 0.744,
          ratio_drift_pct: 3.3,
          cny_per_official_usd: 5.7,
          official_discount_ratio: 0.792,
          pricing_source: "real_capture",
          coverage_incomplete: false,
          health_status: "fluctuating",
          requests: 9120,
          total_tokens: 31_400_000,
          model_count: 11,
          group_count: 2,
          groups: [
            {
              group_name: "claude-tier1",
              upstream_ratio: 0.72,
              real_upstream_ratio: 0.744,
              ratio_drift_pct: 3.3,
              captured_upstream_quota: 578.5,
              official_cost_usd: 730.4,
              expected_upstream_quota: 559.7,
              official_discount_ratio: 0.792,
              requests: 9120,
              share_pct: 100,
            },
          ],
        },
      ],
      recent_feeds: [],
    }
    return snap as T
  }
  if (pathname === "/ohlao/scheduler/adaptive") {
    const adaptive: OHLaoAdaptiveDispatchSnapshot = {
      generated_at: isoMinutesAgo(1),
      config: DEMO_ADAPTIVE_CONFIG,
      run: {
        id: 1,
        last_run_at: isoMinutesAgo(1),
        last_success_at: isoMinutesAgo(1),
        last_result: "ok",
        mode: "observe",
        write_enabled: false,
        accounts: 6,
        decisions: 6,
        applied: 0,
        blocked: 0,
        planned_changes: 1,
        duration_ms: 84,
      },
      states: [],
      counts: { healthy: 5, observe: 1, degraded: 0, open: 0 },
      events: [],
      applied_count: 0,
      can_write: false,
    }
    return adaptive as T
  }
  if (pathname === "/ohlao/scheduler/ai-advisor") {
    const advisor: OHLaoAIAdvisorConfig = {
      enabled: false,
      auto_schedule: false,
      base_url: "https://api.demo.example/v1",
      model: "claude-sonnet-4-5",
      api_key_configured: false,
      authority: "advisory",
      effective_authority: "advisory",
      automatic_actions_enabled: false,
      interval_minutes: 30,
      timeout_seconds: 30,
      max_output_tokens: 1500,
      daily_token_budget: 200000,
      daily_tokens_used: 0,
      confidence_threshold: 0.85,
      recent_runs: [],
    }
    return advisor as T
  }
  if (pathname === "/ohlao/auto-pricing/overview") {
    const autoPricing: OHLaoAutoPricingOverview = {
      generated_at: isoMinutesAgo(1),
      sub2api_connected: true,
      can_write: false,
      policy: {
        enabled: true,
        mode: "observe",
        min_available_accounts: 2,
        markup_percent: 12,
        min_margin: 0.05,
        max_rate_multiplier: 1.5,
        round_step: 0.01,
        cooldown_seconds: 600,
        auto_restore_baseline: true,
        notify_on_adjust: true,
        group_rules: [],
      },
      summary: {
        total_groups: 4,
        needs_raise_count: 0,
        elevated_groups_count: 0,
        restore_ready_count: 0,
        capped_blocked_count: 0,
        recent_recovered_total: 2,
      },
      groups: [],
      events: [],
    }
    return autoPricing as T
  }
  if (pathname === "/notifications/channels") {
    return [
      { id: 1, name: "Telegram 运维群", type: "telegram", enabled: true, subscriptions: [], created_at: isoDaysAgo(60), updated_at: isoDaysAgo(1) },
    ] as T
  }
  if (pathname === "/proxy-pools" || pathname === "/captcha-configs" || pathname === "/monitor-logs") {
    return [] as T
  }

  return {} as T
}
