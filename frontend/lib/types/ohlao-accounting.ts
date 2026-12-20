import type { ChannelType, OHLaoSourceState } from "@/lib/types/common"

export interface OHLaoRateMonitorEntry {
  channel_id: number
  channel_name: string
  channel_type: ChannelType | string
  channel_url: string
  channel_monitor_enabled?: boolean
  account_id: number
  account_name: string
  schedulable: boolean
  rate_guard_exempt?: boolean
  platform: string
  base_url?: string
  local_group: string
  local_ratio: number
  key_tail?: string
  upstream_key_id?: number
  upstream_key_name?: string
  upstream_group?: string
  upstream_group_description?: string
  upstream_ratio?: number
  margin?: number
  channel_discount_rate?: number
  channel_quota_cny_rate?: number
  effective_upstream_ratio?: number
  effective_margin?: number
  matched: boolean
  match_source: string
}

export interface OHLaoRateMonitorError {
  channel_id: number
  channel_name: string
  message: string
}

export interface OHLaoRateMonitorSnapshot {
  has_snapshot: boolean
  refreshing: boolean
  refresh_error?: string
  next_retry_at?: string
  generated_at: string
  source: OHLaoSourceState
  billing: OHLaoRateMonitorBilling
  business: OHLaoBusinessAnalysisItem[]
  business_channels?: OHLaoBusinessAnalysisItem[]
  items: OHLaoRateMonitorEntry[]
  errors?: OHLaoRateMonitorError[]
  can_write: boolean
  cache_status?: string
  cached_at?: string
  cache_token?: string
  reconcile_diff?: OHLaoReconcileDiff
}

export interface OHLaoReconcileDiff {
  previous_cached_at?: string
  user_billed_delta: number
  channel_cost_delta: number
  local_pool_billed_delta: number
  requests_delta: number
  business_rows_delta: number
  business_channels_delta: number
}

export interface OHLaoBusinessExternalCostItem {
  id: number
  cost_date: string
  amount: number
  currency: string
  cost_category?: string
  attribution_kind?: "api_key_url" | "oauth_pool" | "owned_pool" | "channel" | "ignore" | string
  account_kind?: "api_key" | "oauth" | string
  channel_id?: number
  site_id?: number
  account_id?: number
  account_name?: string
  base_url?: string
  entity_kind?: string
  entity_key?: string
  label?: string
  note?: string
  created_at: string
  updated_at: string
}

export interface OHLaoBusinessExternalCostSnapshot {
  items: OHLaoBusinessExternalCostItem[]
  total: number
  range_key: string
  range_label: string
  range_start: string
  range_end: string
}

export interface OHLaoRateMonitorBilling {
  profit_verified?: boolean
  unverified_cost_channels?: number
  today_actual_cost: number
  today_billed_cost: number
  today_standard_cost?: number
  today_user_billed_cost?: number
  today_internal_billed_cost?: number
  today_upstream_cost?: number
  today_external_cost?: number
  today_local_pool_billed_cost?: number
  today_local_pool_cost?: number
  today_local_pool_requests?: number
  today_profit: number
  today_profit_rate?: number
  today_requests: number
  total_actual_cost: number
  total_billed_cost: number
  total_standard_cost?: number
  total_user_billed_cost?: number
  total_internal_billed_cost?: number
  total_upstream_cost?: number
  total_external_cost?: number
  total_local_pool_billed_cost?: number
  total_local_pool_cost?: number
  total_local_pool_requests?: number
  total_profit: number
  total_profit_rate?: number
  total_requests: number
  range_user_billed_cost?: number
  range_channel_balance_cost?: number
  range_local_pool_billed_cost?: number
  range_profit?: number
  range_profit_rate?: number
  range_requests?: number
  range_key?: string
  range_label?: string
  range_start?: string
  range_end?: string
}

export interface OwnedSiteNewAPIInstanceSnapshot {
  generated_at: string
  source: OHLaoSourceState
  source_mode?: string
  version?: string
  can_write?: boolean
  write_disabled_reason?: string
  site_id: number
  site_name: string
  summary: {
    customers: number
    active_customers: number
    today_active_customers?: number
    channels: number
    active_channels: number
    tokens: number
    today_requests: number
    today_revenue: number
    today_errors: number
  }
  channels: Array<{
    id: number
    name: string
    type?: number
    group?: string
    status: number
    priority?: number
    weight?: number
    balance: number
    used_quota: number
    response_time: number
    test_time?: number
    models: string
  }>
  recent_usage: Array<{
    id: number
    created_at: number
    username: string
    model: string
    channel_name: string
    amount: number
    duration_ms: number
    stream: boolean
  }>
  recent_errors?: Array<{
    id: number
    created_at: number
    username: string
    model: string
    channel_name: string
    content: string
  }>
}

export interface OwnedSiteNewAPIDailyRow {
  date: string
  customer_revenue: number
  internal_usage: number
  total_usage: number
  upstream_cost: number
  external_cost: number
  channel_margin: number
  operating_profit: number
  margin_rate: number
  requests: number
  errors: number
  topup_inflow: number
}

export interface OwnedSiteNewAPIChannelProfit {
  channel_id: number
  channel_name: string
  group: string
  status: number
  balance: number
  requests: number
  errors: number
  customer_revenue: number
  internal_usage: number
  total_usage: number
  upstream_cost: number
  channel_margin: number
  margin_rate: number
  matched_ops_channel_id?: number
  matched_ops_channel_name?: string
  cost_basis: string
}

export interface OwnedSiteNewAPIAnalysisResponse {
  generated_at: string
  site_id: number
  site_name: string
  source_mode: string
  version?: string
  range_key: string
  range_label: string
  start_date: string
  end_date: string
  sampled: boolean
  cost_basis_note: string
  summary: {
    customer_revenue: number
    internal_usage: number
    total_usage: number
    upstream_cost: number
    external_cost: number
    channel_margin: number
    operating_profit: number
    margin_rate: number
    requests: number
    errors: number
    active_days: number
    topup_inflow: number
    upstream_recharge_outflow: number
    net_cashflow: number
  }
  daily: OwnedSiteNewAPIDailyRow[]
  channels: OwnedSiteNewAPIChannelProfit[]
}

export interface OwnedSiteNewAPIStatusBucket {
  start_unix: number
  requests: number
  errors: number
  avg_latency_ms: number
  avg_tps: number
  status: "healthy" | "degraded" | "down" | "idle"
}

export interface OwnedSiteNewAPIStatusChannel {
  id: number
  name: string
  group: string
  status: number
  health: "healthy" | "degraded" | "down" | "idle"
  balance: number
  models_count: number
  response_time: number
  requests: number
  errors: number
  success_rate: number
  avg_latency_ms: number
  avg_tps: number
  buckets: OwnedSiteNewAPIStatusBucket[]
}

export interface OwnedSiteNewAPIStatusResponse {
  generated_at: string
  site_id: number
  site_name: string
  source_mode: string
  version?: string
  window_key: string
  window_label: string
  bucket_seconds: number
  summary: {
    total_channels: number
    enabled_channels: number
    healthy_channels: number
    degraded_channels: number
    down_channels: number
    requests: number
    errors: number
    success_rate: number
    avg_latency_ms: number
    avg_tps: number
  }
  official_status: import("./ohlao-runtime").OHLaoOfficialProviderStatus[]
  channels: OwnedSiteNewAPIStatusChannel[]
}

export interface OHLaoRateGuardExemptionUpdate {
  ok: boolean
  id: number
  name: string
  exempt: boolean
  restored_groups: number
}

export interface OHLaoRechargeLedgerChannel {
  channel_id: number
  channel_name: string
  archived?: boolean
  monitor_enabled?: boolean
  total_amount: number
  balance?: number
  consumed_total?: number
  range_recharge: number
  range_consumption?: number
  opening_balance?: number
  ending_balance?: number
  ending_balance_at?: string
  consumption_complete: boolean
  completed_orders: number
  source?: string
  complete: boolean
  sampled_at?: string
  records: number
}

export interface OHLaoRechargeLedgerItem {
  id: number
  channel_id: number
  channel_name: string
  kind: string
  delta_amount: number
  total_amount: number
  balance?: number
  consumed_total?: number
  completed_orders: number
  observed_items: number
  source: string
  complete: boolean
  sampled_at: string
  created_at: string
}

export interface OHLaoRechargeLedgerSnapshot {
  start_date?: string
  end_date?: string
  summary: {
    total_recharge: number
    current_balance: number
    consumed_total: number
    range_recharge: number
    range_consumption: number
    ending_balance: number
    channels: number
    balance_complete: boolean
    ending_balance_complete: boolean
    consumption_complete: boolean
    last_synced_at?: string
  }
  channels: OHLaoRechargeLedgerChannel[]
  items: OHLaoRechargeLedgerItem[]
}

export interface OHLaoRechargeLedgerSyncSnapshot {
  items: Array<{
    channel_id: number
    channel_name: string
    supported: boolean
    recorded: boolean
    kind?: string
    delta_amount: number
    total_amount: number
    balance_error?: string
    error?: string
  }>
  synced: number
  recorded: number
  failed: number
}

export interface OHLaoActiveSubscription {
  id: number
  user_email: string
  group_name?: string
  status: string
  daily_usage_usd: number
  weekly_usage_usd: number
  monthly_usage_usd: number
  daily_limit_usd?: number
  weekly_limit_usd?: number
  monthly_limit_usd?: number
  starts_at?: string
  expires_at?: string
  notes?: string
}

export interface OHLaoSubscriptionLedgerSnapshot {
  range_key: string
  range_label: string
  range_start: string
  range_end: string
  generated_at: string
  summary: {
    payment_revenue: number
    usage_cost: number
    usage_requests: number
    orders: number
    active_subscriptions?: number
  }
  days: Array<{
    date: string
    payment_revenue: number
    usage_cost: number
    usage_requests: number
    orders: number
  }>
  orders: Array<{
    id: number
    user_email: string
    plan_id?: number
    subscription_group_id?: number
    plan_name?: string
    amount: number
    refund_amount: number
    completed_at?: string
  }>
  active_subscriptions?: OHLaoActiveSubscription[]
}

export interface OHLaoBusinessAnalysisItem {
  channel_id: number
  channel_name: string
  channel_type: string
  account_id: number
  account_name: string
  base_url?: string
  account_kind?: "api_key" | "oauth" | string
  is_local_pool?: boolean
  user_email?: string
  internal_user?: boolean
  platform: string
  schedulable: boolean
  requests: number
  image_requests: number
  images: number
  output_tokens?: number
  avg_first_token_ms?: number
  avg_duration_ms?: number
  tokens_per_second?: number
  actual_cost: number
  billed_cost: number
  standard_cost?: number
  cost_source?: string
  ledger_category?: string
  cost_category?: string
  entity_kind?: string
  entity_key?: string
  cost_allocated?: boolean
  cost_coverage_start?: string
  cost_coverage_end?: string
  cost_coverage_incomplete?: boolean
  upstream_reported_cost?: number
  internal_cost?: number
  internal_billed_cost?: number
  unclassified_cost?: number
  local_usage_cost?: number
  cost_discrepancy?: number
  cost_disputed?: boolean
  profit_comparable?: boolean
  reconciliation_id?: number
  reconciliation_cost?: number
  reconciliation_recorded_upstream_cost?: number
  reconciliation_recorded_external_billed_cost?: number
  reconciliation_recorded_internal_billed_cost?: number
  reconciliation_note?: string
  reconciliation_updated_at?: string
  profit: number
  profit_rate?: number
  cost_per_request?: number
  profit_per_request?: number
  last_used_at?: string
  unclassified?: boolean
  attribution_signature?: string
  attribution_signatures?: string[]
  attribution_kind?: "api_key_url" | "oauth_pool" | "owned_pool" | "channel" | "ignore" | string
  attribution_label?: string
  attribution_channel_id?: number
  attribution_note?: string
}

export interface OHLaoDailyAccountingChannelDetail {
  channel_id: number
  channel_name: string
  channel_type?: string
  customer_revenue: number
  administrator_cost: number
  channel_cost: number
  channel_margin: number
  requests: number
  image_requests?: number
  images?: number
  cost_source?: string
  cost_coverage_complete: boolean
  upstream_requests?: number
  upstream_usage_url?: string
  upstream_collected_at?: string
  collection_error?: string
}

export interface OHLaoDailyAccountingUpstreamStatsItem {
  channel_id: number
  channel_name: string
  channel_type: string
  cost: number
  requests: number
  usage_url?: string
  collected_at?: string
  success: boolean
  error?: string
}

export interface OHLaoDailyAccountingUpstreamStats {
  business_date: string
  collected_at: string
  succeeded: number
  failed: number
  items: OHLaoDailyAccountingUpstreamStatsItem[]
}

export interface OHLaoDailyAccountingClosure {
  id: number
  business_date: string
  customer_revenue: number
  channel_cost: number
  external_cost: number
  administrator_cost: number
  channel_margin: number
  operating_profit: number
  profit_rate?: number
  channel_details: OHLaoDailyAccountingChannelDetail[]
  source_generated_at?: string
  note?: string
  version: number
  confirmed_at: string
  updated_at: string
  raw_snapshot?: OHLaoDailyAccountingRawSnapshot
  latest_raw_snapshot?: OHLaoDailyAccountingRawSnapshot
}

export interface OHLaoDailyAccountingRawSnapshot {
  id: number
  business_date: string
  customer_revenue: number
  channel_cost: number
  external_cost: number
  administrator_cost: number
  channel_margin: number
  operating_profit: number
  profit_rate?: number
  channel_details: OHLaoDailyAccountingChannelDetail[]
  source_generated_at?: string
  verified_channels: number
  warning_channels: number
  collection_status?: string
  collection_error?: string
  collected_at: string
  updated_at: string
}

export interface OHLaoDailyAccountingChannelSummary {
  channel_id: number
  channel_name: string
  channel_type?: string
  customer_revenue: number
  administrator_cost: number
  channel_cost: number
  channel_margin: number
  profit_rate?: number
  requests: number
  days: number
}

export interface OHLaoDailyAccountingSnapshot {
  generated_at: string
  range_key: string
  range_label: string
  range_start?: string
  range_end?: string
  summary: {
    confirmed_days: number
    customer_revenue: number
    channel_cost: number
    external_cost: number
    administrator_cost: number
    channel_margin: number
    operating_profit: number
    profit_rate?: number
  }
  channel_summary?: OHLaoDailyAccountingChannelSummary[]
  pending_dates: string[]
  unconfirmed_raw_attempts?: OHLaoDailyAccountingRawSnapshot[]
  items: OHLaoDailyAccountingClosure[]
}

export interface OHLaoChannelProfitReconciliation {
  id: number
  channel_id: number
  channel_name: string
  range_key: string
  range_start: string
  range_end: string
  confirmed_cost: number
  recorded_upstream_cost: number
  recorded_external_billed_cost: number
  recorded_internal_billed_cost: number
  currency: string
  note?: string
  created_at: string
  updated_at: string
}

export interface OHLaoRateGuardUnknownBreakdown {
  channel_disabled: number
  channel_fetch_error: number
  no_channel_match: number
  unmapped_key: number
  missing_upstream_ratio: number
}

export interface OHLaoRateGuardUnknownSample {
  account_id: number
  account_name: string
  group_id: number
  group_name: string
  channel_id?: number
  channel_name?: string
  reason: "channel_disabled" | "channel_fetch_error" | "no_channel_match" | "unmapped_key" | "missing_upstream_ratio" | string
  detail?: string
}

export interface OHLaoRateGuardStatus {
  state: "unknown" | "healthy" | "degraded" | "partial" | "failed" | "stale" | "disabled"
  last_run_at?: string
  last_scan_at?: string
  last_success_at?: string
  last_completed_at?: string
  next_scheduled_at?: string
  duration_ms: number
  write_disabled: boolean
  write_disabled_reason?: string
  rate_guard_enabled?: boolean
  consecutive_failures: number
  total_relations: number
  covered_relations: number
  unknown_relations: number
  inverted_accounts?: number
  unknown_breakdown?: OHLaoRateGuardUnknownBreakdown
  unknown_samples?: OHLaoRateGuardUnknownSample[]
  active_relations: number
  recovery_relations: number
  exempt_relations: number
  coverage_percent: number | null
  candidate_relations: number
  attempted_relations: number
  deferred_relations: number
  failed_relations: number
  paused_groups: number
  recovered_groups: number
  resume_after_account_id?: number
  resume_after_group_id?: number
  legacy_candidate_accounts: number
  legacy_attempted_accounts: number
  legacy_deferred_accounts: number
  legacy_failed_accounts: number
  legacy_resume_after_account_id?: number
  channel_errors: number
  channels: {
    channel_id: number
    channel_name: string
    failed: boolean
    error?: string
    consecutive_failures: number
    failure_since?: string
    last_success_at?: string
  }[]
}

export interface OHLaoCashflowChannelItem {
  channel_id: number
  channel_name: string
  discount_rate: number
  raw_recharge: number
  discounted_paid: number
  records: number
}

export interface OHLaoCashflowSummary {
  range_key: string
  range_label: string
  range_start: string
  range_end: string
  generated_at: string
  sub2api_connected: boolean
  sub2api_error?: string
  cash_in: {
    balance_recharge_revenue: number
    balance_orders: number
    subscription_revenue: number
    subscription_orders: number
    online_revenue?: number
    online_orders?: number
    cdk_redeem_revenue?: number
    cdk_redeem_orders?: number
    admin_manual_revenue?: number
    admin_manual_orders?: number
    order_bonus_amount?: number
    promo_bonus_amount?: number
    promo_bonus_records?: number
    affiliate_transfer_amount?: number
    affiliate_transfer_records?: number
    affiliate_accrued_amount?: number
    bonus_credit_total?: number
    bonus_credit_records?: number
    total_revenue: number
    total_orders: number
  }
  cash_out: {
    raw_channel_recharge: number
    discounted_channel_recharge: number
    recharge_records: number
    external_purchase_cost: number
    external_cost_records: number
    total_paid: number
  }
  net_cashflow: number
  channels: OHLaoCashflowChannelItem[]
}

export interface OHLaoRealPricingExchangeRates {
  default_quota_cny_rate: number
  local_quota_cny_rate: number
  official_usd_cny_rate: number
  using_custom_preview: boolean
}

export interface OHLaoRealPricingSummary {
  total_captured_upstream_quota: number
  total_expected_upstream_quota: number
  total_real_cost_cny: number
  total_expected_cost_cny: number
  total_official_cost_usd: number
  total_customer_billed_quota: number
  total_customer_billed_cny: number
  total_profit_cny: number
  profit_rate?: number | null
  avg_cny_per_official_usd?: number | null
  avg_official_discount_ratio?: number | null
  real_capture_channels: number
  nominal_fallback_channels: number
  drift_alert_channels: number
  abnormal_channels: number
  fluctuating_channels: number
  healthy_channels: number
}

export interface OHLaoRealChannelGroupBreakdown {
  group_name: string
  billing_kind?: "token" | "per_unit" | string
  avg_unit_cost?: number | null
  per_unit_requests?: number
  upstream_ratio: number
  real_upstream_ratio?: number | null
  ratio_drift_pct?: number | null
  captured_upstream_quota: number
  official_cost_usd: number
  expected_upstream_quota: number
  official_discount_ratio?: number | null
  requests: number
  sample_limit?: number
  rate_changed_at?: string | null
  share_pct: number
}

export interface OHLaoChannelLatestFeed {
  channel_id: number
  channel_name: string
  kind: "rate_up" | "rate_down" | "notice" | string
  tag: string
  text: string
  occurred_at: string
}

export interface OHLaoRealChannelPricingSummary {
  channel_id: number
  channel_name: string
  channel_type: string
  site_host?: string
  external_recharge_url?: string
  last_balance?: number | null
  quota_cny_rate_custom?: number | null
  base_quota_cny_rate: number
  discount_rate: number
  effective_quota_cny_rate: number
  captured_upstream_quota: number
  expected_upstream_quota: number
  real_cost_cny: number
  expected_cost_cny: number
  official_cost_usd: number
  unmatched_official_usd?: number
  customer_billed_quota: number
  customer_billed_cny: number
  profit_cny: number
  profit_rate?: number | null
  nominal_upstream_ratio?: number | null
  real_upstream_ratio?: number | null
  ratio_drift_pct?: number | null
  cny_per_official_usd?: number | null
  official_discount_ratio?: number | null
  pricing_source: "real_capture" | "nominal_fallback" | string
  cost_source?: string
  coverage_incomplete: boolean
  health_status: "abnormal" | "fluctuating" | "healthy" | "idle" | string
  abnormal_reasons?: string[]
  requests: number
  total_tokens: number
  model_count: number
  group_count: number
  groups: OHLaoRealChannelGroupBreakdown[]
  daily_trend?: number[]
  latest_feed?: OHLaoChannelLatestFeed | null
}

export interface OHLaoRealModelPricingSnapshot {
  range_key: string
  range_label: string
  range_start: string
  range_end: string
  sample_limit?: number
  generated_at: string
  sub2api_connected: boolean
  sub2api_error?: string
  exchange_rates: OHLaoRealPricingExchangeRates
  summary: OHLaoRealPricingSummary
  channels: OHLaoRealChannelPricingSummary[]
  recent_feeds?: OHLaoChannelLatestFeed[]
}

export interface QuickBootstrapInput {
  site_url: string
  platform?: "auto" | "sub2api" | "newapi"
  username?: string
  password?: string
  access_token?: string
  quota_cny_rate?: number
}

export interface QuickBootstrapCreatedChannel {
  channel_id: number
  name: string
  type: string
  site_url: string
  credential_mode: string
  synced: boolean
  sync_error?: string
}

export interface QuickBootstrapResult {
  site_url: string
  detected_platform: string
  mode: "admin_import" | "single_channel" | string
  owned_site_created: boolean
  scanned_upstream_accounts: number
  created_channels: QuickBootstrapCreatedChannel[]
  existing_skipped: number
  official_or_local_skipped: number
  synced_count: number
  sync_warnings: string[]
}
