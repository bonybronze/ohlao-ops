import type {
  OHLaoGroupStatusItem,
  OHLaoSchedulerSnapshot,
} from "@/lib/api-types"
import {
  DEMO_BUSINESS_CHANNELS,
  DEMO_SYSTEM_CONFIG_RESPONSE,
  DEMO_UNHANDLED,
  buildRuntimeSnapshot,
  dateDaysAgo,
  isoMinutesAgo,
} from "./fixtures"

export function handleDemoRuntimeGet<T>(pathname: string, params: URLSearchParams): T | typeof DEMO_UNHANDLED {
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
  return DEMO_UNHANDLED
}
