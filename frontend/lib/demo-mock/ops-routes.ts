import type {
  OHLaoAIAdvisorConfig,
  OHLaoAdaptiveDispatchSnapshot,
  OHLaoAutoPricingOverview,
  OHLaoRealModelPricingSnapshot,
} from "@/lib/api-types"
import {
  DEMO_ADAPTIVE_CONFIG,
  DEMO_AUTOPILOT_OVERVIEW,
  DEMO_MODEL_PLAZA_AGG,
  DEMO_SECURITY_OVERVIEW,
  DEMO_UNHANDLED,
  dateDaysAgo,
  dismissedAutopilotIds,
  isoDaysAgo,
  isoMinutesAgo,
} from "./fixtures"

export function handleDemoOpsGet<T>(pathname: string, params: URLSearchParams): T | typeof DEMO_UNHANDLED {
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

  return DEMO_UNHANDLED
}
