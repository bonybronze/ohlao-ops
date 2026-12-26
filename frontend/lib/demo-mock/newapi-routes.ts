import {
  DEMO_OWNED_SITES,
  DEMO_UNHANDLED,
  dateDaysAgo,
  isoMinutesAgo,
} from "./fixtures"

export function handleDemoNewAPIGet<T>(pathname: string, params: URLSearchParams): T | typeof DEMO_UNHANDLED {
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
  const newapiAnalysisMatch = pathname.match(/^\/owned-sites\/(\d+)\/newapi-analysis$/)
  if (newapiAnalysisMatch) {
    const siteID = Number(newapiAnalysisMatch[1]) || 3
    const rangeKey = params.get("range") || "today"
    const siteName = DEMO_OWNED_SITES.find((s) => s.id === siteID)?.name || "NewAPI 分站"
    const dayCount =
      rangeKey === "today"
        ? 1
        : rangeKey === "7d"
          ? 7
          : rangeKey === "30d"
            ? 30
            : rangeKey === "last_month"
              ? 14
              : rangeKey === "month"
                ? 12
                : 10
    const rangeLabel =
      rangeKey === "today"
        ? "今日实时"
        : rangeKey === "7d"
          ? "近 7 天"
          : rangeKey === "30d"
            ? "近 30 天"
            : rangeKey === "month"
              ? "本月"
              : rangeKey === "last_month"
                ? "上月"
                : "自定义区间"
    const daily = Array.from({ length: dayCount }, (_, idx) => {
      const offset = dayCount - 1 - idx
      const wave = 1 + ((idx * 5) % 9 - 4) * 0.045
      const customer_revenue = Number((580 * wave).toFixed(2))
      const internal_usage = Number((44 * wave).toFixed(2))
      const total_usage = Number((customer_revenue + internal_usage).toFixed(2))
      const upstream_cost = Number((customer_revenue * 0.64).toFixed(2))
      const external_cost = idx % 3 === 0 ? 12.5 : 0
      const channel_margin = Number((customer_revenue - upstream_cost).toFixed(2))
      const operating_profit = Number((channel_margin - external_cost).toFixed(2))
      const requests = Math.round(16800 * wave)
      const errors = Math.max(8, Math.round(requests * 0.0022))
      const topup_inflow = Number((customer_revenue * 1.12).toFixed(2))
      return {
        date: dateDaysAgo(offset),
        customer_revenue,
        internal_usage,
        total_usage,
        upstream_cost,
        external_cost,
        channel_margin,
        operating_profit,
        margin_rate: customer_revenue > 0 ? Number(((operating_profit / customer_revenue) * 100).toFixed(1)) : 0,
        requests,
        errors,
        topup_inflow,
      }
    })
    const sumRevenue = Number(daily.reduce((s, r) => s + r.customer_revenue, 0).toFixed(2))
    const sumInternal = Number(daily.reduce((s, r) => s + r.internal_usage, 0).toFixed(2))
    const sumUpstream = Number(daily.reduce((s, r) => s + r.upstream_cost, 0).toFixed(2))
    const sumExternal = Number(daily.reduce((s, r) => s + r.external_cost, 0).toFixed(2))
    const sumMargin = Number((sumRevenue - sumUpstream).toFixed(2))
    const sumProfit = Number((sumMargin - sumExternal).toFixed(2))
    const sumRequests = daily.reduce((s, r) => s + r.requests, 0)
    const sumErrors = daily.reduce((s, r) => s + r.errors, 0)
    const sumTopup = Number(daily.reduce((s, r) => s + r.topup_inflow, 0).toFixed(2))
    const sumRechargeOutflow = Number((sumUpstream * 0.92).toFixed(2))
    const scale = sumRevenue > 0 ? sumRevenue / 580 : dayCount
    const channels = [
      {
        channel_id: 1,
        channel_name: "Acme Relay · NewAPI",
        group: "default,vip",
        status: 1,
        balance: 1482.5,
        requests: Math.round(7840 * scale),
        errors: Math.round(14 * scale),
        customer_revenue: Number((274.2 * scale).toFixed(2)),
        internal_usage: Number((18.6 * scale).toFixed(2)),
        total_usage: Number((292.8 * scale).toFixed(2)),
        upstream_cost: Number((172.7 * scale).toFixed(2)),
        channel_margin: Number((101.5 * scale).toFixed(2)),
        margin_rate: 37.0,
        matched_ops_channel_id: 101,
        matched_ops_channel_name: "Acme Relay",
        cost_basis: "已关联 OPS 渠道 0.78× 折后结算",
      },
      {
        channel_id: 2,
        channel_name: "CloudPeak API",
        group: "default",
        status: 1,
        balance: 920.4,
        requests: Math.round(4620 * scale),
        errors: Math.round(11 * scale),
        customer_revenue: Number((156.4 * scale).toFixed(2)),
        internal_usage: Number((12.4 * scale).toFixed(2)),
        total_usage: Number((168.8 * scale).toFixed(2)),
        upstream_cost: Number((101.7 * scale).toFixed(2)),
        channel_margin: Number((54.7 * scale).toFixed(2)),
        margin_rate: 35.0,
        matched_ops_channel_id: 102,
        matched_ops_channel_name: "CloudPeak API",
        cost_basis: "已关联 OPS 渠道 0.80× 折后结算",
      },
      {
        channel_id: 3,
        channel_name: "NovaGate Claude",
        group: "vip",
        status: 1,
        balance: 742.9,
        requests: Math.round(4340 * scale),
        errors: Math.round(9 * scale),
        customer_revenue: Number((149.4 * scale).toFixed(2)),
        internal_usage: Number((13.0 * scale).toFixed(2)),
        total_usage: Number((162.4 * scale).toFixed(2)),
        upstream_cost: Number((96.8 * scale).toFixed(2)),
        channel_margin: Number((52.6 * scale).toFixed(2)),
        margin_rate: 35.2,
        matched_ops_channel_id: 103,
        matched_ops_channel_name: "NovaGate AI",
        cost_basis: "已关联 OPS 渠道 0.72× 折后结算",
      },
    ]
    return {
      generated_at: isoMinutesAgo(1),
      site_id: siteID,
      site_name: siteName,
      source_mode: "hybrid",
      version: "v1.0.2",
      range_key: rangeKey,
      range_label: rangeLabel,
      start_date: params.get("start") || daily[0]?.date || dateDaysAgo(0),
      end_date: params.get("end") || daily[daily.length - 1]?.date || dateDaysAgo(0),
      sampled: false,
      cost_basis_note: "按 NewAPI 只读 PG 全量流水核算，上游成本依据已关联 OPS 渠道折后倍率折算（演示数据）。",
      summary: {
        customer_revenue: sumRevenue,
        internal_usage: sumInternal,
        total_usage: Number((sumRevenue + sumInternal).toFixed(2)),
        upstream_cost: sumUpstream,
        external_cost: sumExternal,
        channel_margin: sumMargin,
        operating_profit: sumProfit,
        margin_rate: sumRevenue > 0 ? Number(((sumProfit / sumRevenue) * 100).toFixed(1)) : 0,
        requests: sumRequests,
        errors: sumErrors,
        active_days: daily.length,
        topup_inflow: sumTopup,
        upstream_recharge_outflow: sumRechargeOutflow,
        net_cashflow: Number((sumTopup - sumRechargeOutflow - sumExternal).toFixed(2)),
      },
      daily,
      channels,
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
  return DEMO_UNHANDLED
}
