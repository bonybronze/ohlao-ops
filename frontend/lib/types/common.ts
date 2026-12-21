/**
 * API response shapes for UpstreamOps backend.
 * Keep in sync with backend/storage/*.go and backend/api/*.go.
 */

export type ChannelType = "newapi" | "sub2api" | "third_party_media" | "ollama" | "api_compat" | "third_party_relay"

export interface OHLaoSourceState {
  connected: boolean
  error?: string
}

export type CredentialMode = "password" | "token"

export type RechargeMultiplierMode = "divide" | "multiply"

export type NotificationChannelType =
  | "telegram"
  | "webhook"
  | "email"
  | "wecom"
  | "dingtalk"
  | "feishu"
  | "pushplus"
  | "serverchan"
  | "serverchan3"

export type CaptchaProviderType =
  | "capsolver"
  | "2captcha"
  | "anticaptcha"
  | "yescaptcha"

export type CaptchaCurrency = "usd" | "cny" | "points"

export type MonitorJob = "login" | "balance" | "rates"

export type NotificationEvent =
  | "balance_low"
  | "balance_burn_rate_high"
  | "active_group_balance_risk"
  | "scheduler_key_error_rate_high"
  | "rate_changed"
  | "rate_margin_inverted"
  | "rate_guard_paused"
  | "rate_guard_recovered"
  | "rate_auto_adjusted"
  | "rate_structure_changed"
  | "rate_added"
  | "rate_removed"
  | "announcement"
  | "login_failed"
  | "captcha_failed"
  | "monitor_failed"
  | "subscription_daily_remaining_low"
  | "subscription_weekly_remaining_low"
  | "subscription_monthly_remaining_low"
  | "subscription_expiring"
  | "security_alert"
  | "security_fund_anomaly"
  | "security_traffic_attack"
  | "real_cost_surge_paused"
  | "upstream_key_invalidated"
  | "group_redundancy_degraded"
  | "autopilot_standby_promoted"
  | "model_catalog_drift"
  | "arbitrage_opportunity"
  | "daily_autopilot_digest"
  | "autopilot_blast_breaker"

export interface ChannelWalletDupWarning {
  channel_id: number
  channel_name: string
  monitor_enabled: boolean
  level: "confirmed" | "possible"
  reason: string
}

export interface AccountingSourcePreflightIssue {
  kind: "missing_table" | "missing_column" | "missing_privilege"
  optional?: boolean
  table: string
  columns?: string[]
  features: string[]
  message: string
}

export interface AccountingSourcePreflightReport {
  connected: boolean
  ok: boolean
  checked_tables: number
  role?: string
  schema?: string
  issues: AccountingSourcePreflightIssue[]
  minimal_grant_sql?: string
  error?: string
}

export interface ChannelBalanceDetail {
  purchased_usd?: number | null
  included_usd?: number | null
  allowance_usd?: number | null
  period_from?: string
  period_until?: string
  session_remaining_pct?: number | null
  session_resets_at?: string
  weekly_remaining_pct?: number | null
  weekly_resets_at?: string
}

export interface Channel {
  assigned_key_ids?: number[]
  instance_id?: string
  id: number
  name: string
  type: ChannelType
  site_url: string
  external_recharge_url?: string
  usage_stats_path?: string
  url_aliases?: string[]
  username: string
  sort_order: number
  user_id?: string
  credential_mode: CredentialMode
  token_kind?: "api_key" | "access_token" | "cookie" | ""
  login_extra_params: string
  turnstile_enabled: boolean
  ignore_announcements: boolean
  subscription_enabled: boolean
  proxy_enabled: boolean
  captcha_config_id?: number | null
  balance_threshold: number
  recharge_multiplier?: number | null
  recharge_multiplier_mode: RechargeMultiplierMode
  discount_rate: number
  quota_cny_rate?: number | null
  non_beijing_day_reset: boolean
  monitor_enabled: boolean
  last_balance?: number | null
  last_balance_at?: string | null
  balance_detail?: ChannelBalanceDetail | null
  today_cost?: number | null
  total_cost?: number | null
  last_error?: string
  login_fail_count?: number
  login_failure_kind?: string
  login_retry_at?: string | null
  duplicate_wallet_warnings?: ChannelWalletDupWarning[]
  created_at: string
  updated_at: string
}

export interface PoolGatewayBinding {
  instance_id: string
  target_id: number
  channel_id?: number
  upstream_key_id?: number
}

export interface OwnedSite {
  gateway_bindings?: PoolGatewayBinding[]
  id: number
  name: string
  url: string
  site_kind: "sub2api" | "newapi" | "codex2api" | "cpa" | "custom" | string
  site_role?: "site" | "pool" | ""
  expected_status: number
  enabled: boolean
  sort_order: number
  collector_url?: string
  billing_urls?: string
  collector_enabled: boolean
  collector_secret_configured: boolean
  collector_api_configured?: boolean
  collector_db_configured?: boolean
  collector_auth_kind?: "token" | "password" | "" | string
  collector_user_id?: string
  collector_username?: string
  last_status?: number | null
  last_latency_ms?: number | null
  last_checked_at?: string | null
  last_error?: string
  last_pool_checked_at?: string | null
  last_pool_error?: string
  created_at: string
  updated_at: string
}

export interface OwnedPoolSummary {
  total: number
  active: number
  available: number
  unavailable: number
  error: number
  rate_limited: number
  active_requests: number
  total_requests: number
  success_requests: number
  error_requests: number
  qps?: number
  tps?: number
  error_rate?: number
}

export interface OwnedPoolAccount {
  id?: string
  name?: string
  email?: string
  status?: string
  plan_type?: string
  health_tier?: string
  available: boolean
  active_requests: number
  total_requests: number
  success_requests: number
  error_requests: number
  usage_percent_5h?: number | null
  usage_percent_7d?: number | null
  last_used_at?: string
  reset_5h_at?: string
  reset_7d_at?: string
  proxy_url?: string
  latest_error?: string
}

export interface OwnedPoolSnapshot {
  generated_at: string
  source: OHLaoSourceState
  site_id: number
  site_name: string
  kind: string
  summary: OwnedPoolSummary
  accounts: OwnedPoolAccount[]
  metrics?: Record<string, unknown>
}

export interface OwnedPoolAccountLedgerSummary {
  total_accounts: number
  active_accounts: number
  disabled_accounts: number
  total_requests: number
  success_requests: number
  failure_requests: number
  total_tokens: number
  input_tokens: number
  output_tokens: number
  reasoning_tokens: number
  cached_tokens: number
  manual_cost: number
  gateway_instance_id?: string
  gateway_range_only?: boolean
  gateway_source?: string
  gateway_range_label?: string
  gateway_requests: number
  gateway_billed_cost: number
  gateway_total_requests: number
  gateway_total_billed_cost: number
  gateway_account_count: number
  gateway_account_names?: string[]
  gateway_matched_base_url?: string
  gateway_billing_error?: string
}

export interface OwnedPoolAccountLedgerItem {
  id: string
  name: string
  display_name?: string
  account_kind?: string
  provider?: string
  plan_type?: string
  file_name?: string
  disabled: boolean
  deleted: boolean
  total_requests: number
  success_requests: number
  failure_requests: number
  input_tokens: number
  output_tokens: number
  reasoning_tokens: number
  cached_tokens: number
  total_tokens: number
  manual_cost: number
  gateway_billed_cost: number
  gateway_requests: number
  gateway_billing_allocated?: boolean
  gateway_billing_basis?: string
  currency: string
  note?: string
  first_used_at?: string
  last_used_at?: string
  stats_updated_at?: string
}

export interface OwnedPoolAccountLedger {
  generated_at: string
  source: OHLaoSourceState
  site_id: number
  site_name: string
  kind: string
  summary: OwnedPoolAccountLedgerSummary
  items: OwnedPoolAccountLedgerItem[]
}

export type ProxyOutletProtocol = "http" | "https" | "socks5" | string

export interface ProxyOutlet {
  id: number
  pool_id: number
  name: string
  protocol: ProxyOutletProtocol
  host: string
  port: number
  username?: string
  tags?: string
  quality_score: number
  fraud_score: number
  used_account_count: number
  enabled: boolean
  last_ip?: string
  last_latency_ms?: number | null
  last_checked_at?: string | null
  last_error?: string
  created_at: string
  updated_at: string
}

export interface ProxyPool {
  id: number
  name: string
  provider: string
  base_url?: string
  description?: string
  enabled: boolean
  sort_order: number
  outlets?: ProxyOutlet[]
  created_at: string
  updated_at: string
}

export interface ChannelPage {
  items: Channel[]
  total: number
  page: number
  page_size: number
  pages: number
}

export interface CaptchaConfig {
  id: number
  name: string
  type: CaptchaProviderType
  endpoint?: string
  extra?: string
  enabled: boolean
  proxy_enabled: boolean
  currency?: CaptchaCurrency
  last_balance?: number | null
  balance_unit?: string
  balance_at?: string | null
  balance_error?: string
  spend?: CaptchaSpendStats
  created_at: string
  updated_at: string
}

export interface CaptchaSpendStats {
  today_spend: number
  seven_day_spend: number
  total_spend: number
  last_spend?: number | null
  last_spend_at?: string | null
  spend_unit?: string
  samples: number
}

export interface RateSnapshot {
  id: number
  channel_id: number
  model_name: string
  description?: string
  ratio: number
  completion_ratio: number
  first_seen_at: string
  last_seen_at: string
}

export interface RateChangeLog {
  id: number
  channel_id: number
  model_name: string
  old_ratio: number | null
  new_ratio: number
  old_completion_ratio?: number | null
  new_completion_ratio?: number
  changed_at: string
}

export interface RateChangeLogPage {
  items: RateChangeLog[]
  total: number
  page: number
  page_size: number
  pages: number
}

export interface BalanceSnapshot {
  id: number
  channel_id: number
  balance: number
  sampled_at: string
}

export interface CostSnapshot {
  id: number
  channel_id: number
  today_cost: number
  total_cost?: number | null
  sampled_at: string
}

export interface NotificationSubscription {
  channel_ids: number[]
  active_only?: boolean
  mode: "all" | "groups"
  groups?: string[]
  events?: NotificationEvent[]
}

export interface NotificationChannel {
  id: number
  name: string
  type: NotificationChannelType
  enabled: boolean
  proxy_enabled: boolean
  subscriptions?: string
  created_at: string
  updated_at: string
}

export interface NotificationLog {
  id: number
  channel_id: number
  upstream_channel_id?: number
  channel_name?: string
  channel_type?: string
  event: NotificationEvent
  subject: string
  body: string
  success: boolean
  error_message?: string
  sent_at: string
}

export interface UpstreamAnnouncement {
  id: number
  channel_id: number
  source_key: string
  title?: string
  content: string
  type?: string
  link?: string
  published_at?: string | null
  source_updated_at?: string | null
  first_seen_at: string
}

export interface MonitorLog {
  id: number
  channel_id: number
  job: MonitorJob
  success: boolean
  error_message?: string
  duration_ms: number
  started_at: string
  finished_at: string
}

export interface DashboardLowest {
  channel_id: number
  name: string
  balance: number | null
}

export interface DashboardChannelStat {
  id: number
  name: string
  type: string
  monitor_enabled: boolean
  last_balance?: number | null
  today_cost?: number | null
  total_cost?: number | null
  last_error?: string
}

export interface DashboardSummary {
  total_channels: number
  active_channels: number
  failed_channels: number
  total_balance: number
  today_total_cost: number
  total_cost: number
  lowest_balance: DashboardLowest | null
  channels: DashboardChannelStat[]
  recent_rate_changes: RateChangeLog[]
  today_rate_change_count: number
}

export interface BalanceTrendPoint {
  day: string
  balance: number
}

export interface CostTrendPoint {
  day: string
  cost: number
}
