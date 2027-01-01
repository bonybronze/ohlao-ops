import type {
  AccountingSourceStatus,
  Channel,
  ChannelKeyWorkspaceResponse,
  OHLaoSubscriptionLedgerSnapshot,
  SystemBackupStatus,
  SystemCapabilities,
} from "@/lib/api-types"
import {
  DEMO_BUSINESS_CHANNELS,
  DEMO_CHANNELS,
  DEMO_OPERATION_AUDIT_LOGS,
  DEMO_OWNED_SITES,
  DEMO_SYSTEM_CONFIG_RESPONSE,
  DEMO_UNHANDLED,
  buildBalanceTrend,
  buildCostTrend,
  buildDailyClosures,
  dateDaysAgo,
  isoDaysAgo,
  isoMinutesAgo,
} from "./fixtures"

export function handleDemoCoreGet<T>(pathname: string, params: URLSearchParams): T | typeof DEMO_UNHANDLED {
  // Version & System
  if (pathname === "/version") {
    return {
      name: "ops",
      title: "OPS",
      author: "ops",
      version: "27.101.2",
      latest_version: "27.101.2",
      update_available: false,
      can_self_update: false,
      repo_url: "https://github.com/ohlao/ohlao-ops",
      release_url: "https://github.com/ohlao/ohlao-ops/releases",
    } as T
  }
  if (pathname === "/system/capabilities") {
    const caps: SystemCapabilities = {
      app_title: "OPS",
      show_instance_overview: true,
      version: "27.101.2",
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
  if (pathname === "/security/audit-logs") {
    const page = Math.max(1, Number(params.get("page") || 1))
    const pageSize = Math.max(1, Math.min(100, Number(params.get("page_size") || 20)))
    const action = (params.get("action") || "").trim().toLowerCase()
    const status = (params.get("status") || "").trim().toLowerCase()
    const q = (params.get("q") || "").trim().toLowerCase()
    const filtered = DEMO_OPERATION_AUDIT_LOGS.filter((item) => {
      if (action) {
        if (action.endsWith("*")) {
          if (!item.action.toLowerCase().startsWith(action.slice(0, -1))) return false
        } else if (item.action.toLowerCase() !== action) {
          return false
        }
      }
      if (status === "success" && !item.success) return false
      if (status === "failed" && item.success) return false
      if (q) {
        const hay = `${item.actor} ${item.action} ${item.path} ${item.summary} ${item.client_ip}`.toLowerCase()
        if (!hay.includes(q)) return false
      }
      return true
    })
    const start = (page - 1) * pageSize
    return {
      items: filtered.slice(start, start + pageSize),
      total: filtered.length,
      page,
      page_size: pageSize,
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
  const demoRates = [
    { id: 1, channel_id: 101, model_name: "claude-pro", description: "Claude 主力", ratio: 1.0, completion_ratio: 1, first_seen_at: isoDaysAgo(30), last_seen_at: isoMinutesAgo(3) },
    { id: 2, channel_id: 101, model_name: "openai-std", description: "OpenAI 标准", ratio: 0.9, completion_ratio: 1, first_seen_at: isoDaysAgo(30), last_seen_at: isoMinutesAgo(3) },
    { id: 3, channel_id: 102, model_name: "openai-vip", description: "OpenAI VIP", ratio: 0.8, completion_ratio: 1, first_seen_at: isoDaysAgo(30), last_seen_at: isoMinutesAgo(3) },
    { id: 4, channel_id: 102, model_name: "gpt-4o-mini", description: "轻量对话", ratio: 0.65, completion_ratio: 1, first_seen_at: isoDaysAgo(30), last_seen_at: isoMinutesAgo(3) },
    { id: 5, channel_id: 103, model_name: "claude-tier1", description: "Claude 优惠", ratio: 0.85, completion_ratio: 1, first_seen_at: isoDaysAgo(30), last_seen_at: isoMinutesAgo(3) },
    { id: 6, channel_id: 103, model_name: "gemini-direct", description: "Gemini 直连", ratio: 0.8, completion_ratio: 1, first_seen_at: isoDaysAgo(30), last_seen_at: isoMinutesAgo(3) },
    { id: 7, channel_id: 104, model_name: "cn-standard", description: "国模直连", ratio: 1.0, completion_ratio: 1, first_seen_at: isoDaysAgo(30), last_seen_at: isoMinutesAgo(3) },
    { id: 8, channel_id: 105, model_name: "codex-pool", description: "OpenAI 兼容", ratio: 0.88, completion_ratio: 1, first_seen_at: isoDaysAgo(30), last_seen_at: isoMinutesAgo(3) },
    { id: 9, channel_id: 106, model_name: "default", description: "备用主线", ratio: 1.13, completion_ratio: 1, first_seen_at: isoDaysAgo(30), last_seen_at: isoMinutesAgo(3) },
  ]
  if (pathname === "/channels/rates") {
    return demoRates as T
  }
  const channelRatesMatch = pathname.match(/^\/channels\/(\d+)\/rates$/)
  if (channelRatesMatch) {
    const targetID = Number(channelRatesMatch[1])
    return demoRates.filter((r) => r.channel_id === targetID) as T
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

  return DEMO_UNHANDLED
}
