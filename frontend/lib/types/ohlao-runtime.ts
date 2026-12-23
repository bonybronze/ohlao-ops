import type { ChannelType, OHLaoSourceState } from "@/lib/types/common"
import type {
  AdaptiveDispatchMode,
  AdaptiveDispatchPreset,
  SchedulerPriorityPreset,
  SystemAdaptiveDispatchConfig,
} from "@/lib/types/system"

export interface OHLaoPlatformCount {
  platform: string
  total: number
  active: number
  schedulable: number
  unschedulable: number
}

export interface OHLaoAccountPool {
  total: number
  active: number
  schedulable: number
  unschedulable: number
  abnormal: number
  cooling: number
  by_platform: OHLaoPlatformCount[]
}

export interface OHLaoRuntimeWindow {
  key: "1m" | "5m" | "30m" | "1h" | "6h" | "24h" | string
  label: string
  minutes: number
}

export interface OHLaoTrafficStats {
  requests: number
  errors: number
  raw_errors?: number
  ignored_errors?: number
  ignored_classes?: string[]
  stream: number
  non_stream: number
  image_requests: number
  cache_read_tokens: number
  cache_create_tokens: number
  error_rate: number
  requests_5m: number
  requests_1h: number
  errors_5m: number
  errors_1h: number
  stream_1h: number
  non_stream_1h: number
  image_requests_1h: number
  cache_read_tokens_1h: number
  cache_create_tokens_1h: number
  ttft_p50_ms?: number
  ttft_p90_ms?: number
  error_rate_1h: number
}

export interface OHLaoOpsStats {
  samples: number
  window_start?: string
  window_end?: string
  success_count: number
  error_count_total: number
  business_limited_count: number
  upstream_error_count_excl_429_529: number
  upstream_429_count: number
  upstream_529_count: number
  token_consumed: number
  account_switch_count: number
  avg_qps?: number
  max_qps?: number
  avg_tps?: number
  max_tps?: number
  duration_p50_ms?: number
  duration_p90_ms?: number
  ttft_p50_ms?: number
  ttft_p90_ms?: number
  error_rate: number
}

export interface OHLaoServerStatus {
  sampled_at?: string
  healthy: boolean
  stale: boolean
  cpu_usage_percent?: number
  memory_used_mb?: number
  memory_total_mb?: number
  memory_usage_percent?: number
  db_ok?: boolean
  redis_ok?: boolean
  db_conn_active?: number
  db_conn_idle?: number
  db_conn_waiting?: number
  goroutine_count?: number
  concurrency_queue_depth?: number
  redis_conn_total?: number
  redis_conn_idle?: number
}

export interface OHLaoJobHeartbeat {
  job_name: string
  last_run_at?: string
  last_success_at?: string
  last_error_at?: string
  last_error?: string
  last_duration_ms?: number
  updated_at?: string
  last_result?: string
}

export interface OHLaoGroupStat {
  group_id?: number
  group_name: string
  platform?: string
  has_sample?: boolean
  requests: number
  errors: number
  error_rate: number
  ttft_p50_ms?: number
  ttft_p90_ms?: number
  non_stream_requests: number
  image_requests: number
  cache_read_tokens: number
  cache_create_tokens: number
}

export interface OHLaoErrorLog {
  id: number
  account_id?: number
  account_name?: string
  group_id?: number
  group_name?: string
  platform?: string
  model?: string
  status_code?: number
  error_type?: string
  error_owner?: string
  severity?: string
  message?: string
  created_at: string
}

export interface OHLaoHotAccount {
  account_id: number
  name: string
  platform: string
  status: string
  schedulable: boolean
  groups: string[]
  channels: string[]
  requests: number
  errors: number
  error_rate: number
  ttft_p50_ms?: number
  latest_error?: string
  latest_error_at?: string
}

export interface OHLaoRuntimeTimelinePoint {
  bucket_start: string
  label: string
  requests: number
  errors: number
  raw_errors: number
  error_rate: number
  ttft_p90_ms?: number
}

export interface OHLaoErrorFingerprint {
  key: string
  category: "client" | "model" | "rate_limit" | "recovered" | "upstream" | string
  ignored: boolean
  error_owner?: string
  error_type?: string
  status_code?: number
  upstream_status_code?: number
  count: number
  affected_accounts: number
  sample_message?: string
  latest_at: string
}

export interface OHLaoRuntimeSnapshot {
  generated_at: string
  window: OHLaoRuntimeWindow
  source: OHLaoSourceState
  account_pool: OHLaoAccountPool
  traffic: OHLaoTrafficStats
  groups: OHLaoGroupStat[]
  errors: OHLaoErrorLog[]
  hot_accounts: OHLaoHotAccount[]
  ops: OHLaoOpsStats
  server: OHLaoServerStatus
  heartbeats: OHLaoJobHeartbeat[]
  timeline?: OHLaoRuntimeTimelinePoint[]
  error_fingerprints?: OHLaoErrorFingerprint[]
  ignored_error_classes?: string[]
}

export interface OHLaoRuntimeHotStateRedis {
  enabled: boolean
  configured: boolean
  connected: boolean
  hit: boolean
  wrote: boolean
  stale: boolean
  age_seconds?: number
  key?: string
  ttl_seconds: number
  error?: string
}

export interface OHLaoRuntimeHotStateSummary {
  requests: number
  errors: number
  error_rate: number
  stream: number
  non_stream: number
  image_requests: number
  cache_read_tokens: number
  cache_create_tokens: number
  output_tokens: number
  ttft_p50_ms?: number
  ttft_p90_ms?: number
  ttft_p95_ms?: number
  avg_tps?: number
  tps_p50?: number
  tps_p90?: number
}

export interface OHLaoRuntimeHotStateItem {
  key: string
  account_id?: number
  account_name?: string
  channel_id?: number
  model?: string
  requests: number
  errors: number
  error_rate: number
  output_tokens: number
  cache_read_tokens: number
  cache_create_tokens: number
  ttft_p50_ms?: number
  ttft_p90_ms?: number
  avg_tps?: number
  tps_p50?: number
}

export interface OHLaoRuntimeHotStateSnapshot {
  generated_at: string
  window: OHLaoRuntimeWindow
  source: OHLaoSourceState
  redis: OHLaoRuntimeHotStateRedis
  summary: OHLaoRuntimeHotStateSummary
  by_account: OHLaoRuntimeHotStateItem[]
  by_model: OHLaoRuntimeHotStateItem[]
  by_channel: OHLaoRuntimeHotStateItem[]
}

export interface OHLaoSchedulerAccount {
  id: number
  name: string
  platform: string
  base_url?: string
  status: string
  schedulable: boolean
  concurrency: number
  priority: number
  rate_guard_exempt: boolean
  groups: string[]
  group_rates: OHLaoSchedulerGroupRate[]
  channels: string[]
  error_message?: string
  temp_unschedulable_until?: string
  temp_unschedulable_reason?: string
  rate_limit_reset_at?: string
  overload_until?: string
  requests_1h: number
  errors_1h: number
  error_rate_1h: number
  ttft_p50_ms?: number
  ttft_p90_ms?: number
  stream_requests_1h: number
  slow_ttft_1h: number
  latest_error_status?: number
  latest_error_type?: string
  latest_error_message?: string
  latest_error_at?: string
  ewma_error_rate?: number
  ewma_ttft_ms?: number
  native_cooldown_until?: string
  native_cooldown_reason?: string
  group_ttft_baseline_ms?: number
  quota_remaining_pct?: number
  quota_reset_at?: string
  channel_key?: string
  channel_degraded?: boolean
  upstream_channel_id?: number
  upstream_channel_name?: string
  upstream_key_id?: number
  upstream_key_name?: string
  upstream_group?: string
  upstream_group_current?: string
  upstream_group_id?: number
  upstream_group_status?: "exists" | "removed" | "renamed" | "unknown" | "not_linked" | string
  upstream_key_status?: "enabled" | "disabled" | "removed" | string
  upstream_key_health?: string
  upstream_status_source?: string
  upstream_verified_at?: string
  error_class?: string
  error_title?: string
  error_advice?: string
  recommended_action?: string
  updated_at: string
}

export interface OHLaoSchedulerGroupRate {
  id?: number
  name: string
  rate_multiplier: number
  guard_paused?: boolean
}

export interface OHLaoSchedulerSnapshot {
  generated_at: string
  source: OHLaoSourceState
  total: number
  strategy: OHLaoSchedulerStrategy
  items: OHLaoSchedulerAccount[]
  groups?: OHLaoSchedulerGroup[]
  can_write: boolean
}

export interface OHLaoSchedulerGroup {
  id: number
  name: string
  platform: string
  status: string
  rate_multiplier: number
  default_mapped_model?: string
  available_balance_usd?: number | null
  balance_channel_count?: number
  low_balance_channel_count?: number
  quota_account_count?: number
  avg_quota_remaining_pct?: number | null
  priority_min?: number | null
  priority_max?: number | null
  scheduling_mode?: string
}

export interface OHLaoSchedulerGroupAccountCheckResult {
  group_id: number
  group_name: string
  account_id: number
  account_name: string
  platform: string
  schedulable: boolean
  model_id?: string
  status: "checking" | "healthy" | "failed"
  ok: boolean
  latency_ms: number
  error?: string
  checked_at: string
}

export interface OHLaoSchedulerGroupAccountCheckSummary {
  group_id: number
  group_name: string
  model_id?: string
  total: number
  healthy: number
  failed: number
  checked_at: string
}

export interface OHLaoAdaptiveDispatchRun {
  id: number
  last_run_at?: string
  last_success_at?: string
  last_error_at?: string
  last_error?: string
  last_result?: string
  mode: AdaptiveDispatchMode
  write_enabled: boolean
  accounts: number
  decisions: number
  applied: number
  blocked: number
  planned_changes: number
  duration_ms: number
  updated_at?: string
}

export interface OHLaoAdaptiveDispatchState {
  account_id: number
  account_name: string
  platform: string
  state: string
  recommended_state: string
  last_action?: string
  last_reason?: string
  action_applied: boolean
  baseline_priority: number
  auto_priority: number
  has_baseline_priority: boolean
  priority_applied: boolean
  pause_applied: boolean
  last_transition_at?: string
  last_action_at?: string
  candidate_state?: string
  candidate_since?: string
  actual_priority: number
  actual_available: boolean
  planned_priority: number
  planned_available: boolean
  planned_action?: string
  planned_reason?: string
  planned_changed: boolean
  planned_blocked: boolean
  consecutive_failures: number
  probe_successes: number
  attempts_1m: number
  successes_1m: number
  hard_errors_1m: number
  soft_errors_1m: number
  rate_limit_errors_1m: number
  model_errors_1m: number
  source_error_rate_1m: number
  attempts_15m: number
  successes_15m: number
  source_errors_15m: number
  source_error_rate_15m: number
  short_ttft_p90_ms: number
  long_ttft_p90_ms: number
  short_slow: boolean
  long_slow: boolean
  profit_known?: boolean
  profit_margin_1h?: number
  profit_per_request_1h?: number
  cost_source?: string
  discount_rate?: number
  ewma_error_rate?: number
  ewma_ttft_ms?: number
  native_cooldown_until?: string
  native_cooldown_reason?: string
  group_ttft_baseline_ms?: number
  quota_remaining_pct?: number | null
  quota_reset_at?: string
  channel_key?: string
  channel_degraded?: boolean
  created_at?: string
  updated_at: string
}

export interface OHLaoAdaptiveDispatchEvent {
  id: number
  account_id: number
  account_name: string
  group_names?: string
  action: string
  previous_priority: number
  target_priority: number
  reason?: string
  mode: string
  created_at: string
}

export interface OHLaoAdaptiveDispatchSnapshot {
  generated_at: string
  config: SystemAdaptiveDispatchConfig
  run: OHLaoAdaptiveDispatchRun
  states: OHLaoAdaptiveDispatchState[]
  counts: Record<string, number>
  events: OHLaoAdaptiveDispatchEvent[]
  applied_count: number
  can_write: boolean
}

export interface OHLaoAdaptiveRollbackResult {
  rolled_back: number
  failed: number
  errors: string[]
  snapshot: OHLaoAdaptiveDispatchSnapshot
}

export interface OHLaoAdaptiveRecalibrateResult {
  recalibrated: number
  snapshot: OHLaoAdaptiveDispatchSnapshot
}

export interface OHLaoAdaptiveDispatchPatch {
  enabled?: boolean
  mode?: AdaptiveDispatchMode
  preset?: AdaptiveDispatchPreset
  priority_profile?: "performance" | "balanced" | "profit"
  enabled_group_ids?: number[]
  auto_priority?: boolean
  auto_pause?: boolean
  auto_recover?: boolean
  balance_guard_enabled?: boolean
  half_open_probe_enabled?: boolean
  emergency_manual?: boolean
  emergency_auto?: boolean
  min_available_per_group?: number
  queue_guard_enabled?: boolean
  queue_depth_threshold?: number
  interval_seconds?: number
  confirmation_seconds?: number
  cooldown_seconds?: number
  observe_priority?: number
  degraded_priority?: number
  open_priority?: number
}

export type AIAdvisorAuthority = "advisory" | "approval" | "guarded_auto"

export interface OHLaoAIAdvisorRecommendation {
  account_id: number
  account_name?: string
  action: string
  target_priority?: number
  confidence: number
  eligible: boolean
  requires_approval: boolean
  reason: string
}

export interface OHLaoAIAdvisorEvaluationResult {
  generated_at: string
  summary: string
  confidence: number
  recommendations: OHLaoAIAdvisorRecommendation[]
  automatic_actions_applied: boolean
}

export interface OHLaoAIAdvisorRun {
  id: number
  trigger: string
  status: string
  model: string
  started_at: string
  finished_at?: string
  duration_ms: number
  input_accounts: number
  prompt_tokens: number
  completion_tokens: number
  total_tokens: number
  summary?: string
  error_message?: string
  result?: OHLaoAIAdvisorEvaluationResult
}

export interface OHLaoAIAdvisorConfig {
  enabled: boolean
  auto_schedule: boolean
  base_url: string
  model: string
  api_key_configured: boolean
  authority: AIAdvisorAuthority
  effective_authority: AIAdvisorAuthority
  automatic_actions_enabled: boolean
  interval_minutes: number
  timeout_seconds: number
  max_output_tokens: number
  daily_token_budget: number
  daily_tokens_used: number
  confidence_threshold: number
  next_run_at?: string
  updated_at?: string
  last_run?: OHLaoAIAdvisorRun
  recent_runs: OHLaoAIAdvisorRun[]
}

export interface OHLaoAIAdvisorTestResult {
  ok: boolean
  latency_ms: number
  model: string
  response_model?: string
  message?: string
}

export interface OHLaoSchedulerStrategy {
  advanced_enabled: boolean
  sticky_weighted_enabled: boolean
  subscription_priority_enabled: boolean
  allow_ungrouped_key_scheduling: boolean
  default_concurrency?: number
  lb_top_k?: number
  weights: OHLaoSchedulerWeight[]
  priority_presets: SchedulerPriorityPreset[]
  outbox_backlog: number
  latest_outbox_at?: string
  runtime: OHLaoSchedulerRuntimeStrategy
  openai_fast_policy: OHLaoOpenAIFastPolicy
  rate_guard_cron?: string
}

export interface OHLaoSchedulerStrategyPayload {
  advanced_enabled: boolean
  sticky_weighted_enabled: boolean
  subscription_priority_enabled: boolean
  allow_ungrouped_key_scheduling: boolean
  default_concurrency: number | null
  lb_top_k: number | null
  fast_policy_force_priority: boolean
  weights: Record<string, number | null>
}

export interface OHLaoSchedulerStrategyUpdate {
  strategy: OHLaoSchedulerStrategy
  updated: string[]
}

export interface OHLaoSchedulerPriorityUpdate {
  ok: boolean
  id: number
  priority: number
}

export interface OHLaoSchedulerScheduleUpdate {
	ok: boolean
	id: number
	schedulable: boolean
}

export interface OHLaoSchedulerActiveUpdate {
	ok: boolean
	id: number
	active: boolean
	status: string
	schedulable: boolean
}

export interface OHLaoSchedulerWeight {
  key: string
  label: string
  value?: number
}

export interface OHLaoSchedulerRuntimeStrategy {
  sampled_at?: string
  concurrency_queue_depth?: number
  account_switch_count?: number
}

export interface OHLaoOpenAIFastPolicy {
  enabled: boolean
  force_priority: boolean
  rule_count: number
  summary: string
  error?: string
  rules: OHLaoOpenAIFastPolicyRule[]
}

export interface OHLaoOpenAIFastPolicyRule {
  service_tier: string
  action: string
  scope: string
  model_whitelist?: string[]
  fallback_action?: string
}

export interface OHLaoOfficialProviderStatus {
  provider: string
  display_name: string
  official_status: "operational" | "degraded" | "major_outage" | "unknown" | string
  official_description: string
  official_page_url: string
  official_checked_at: string
  local_status: "healthy" | "degraded" | "outage" | "idle" | string
  local_success_rate: number
  avg_ttft_ms: number
  avg_tps: number
  cache_hit_rate: number
  sample_count: number
  error_count: number
  verdict: "both_healthy" | "official_issue_routed" | "official_issue_impacted" | "local_degraded" | "idle" | string
  verdict_label: string
  verdict_detail: string
  autopilot_guard_active: boolean
}

export interface OHLaoVerificationFingerprint {
  sample_count: number
  checked_count: number
  mismatch_count: number
  model_match_rate: number
  cache_hit_rate: number
  ultrafast_rate: number
  stream_complete_rate: number
  avg_ttft_ms: number
  p90_ttft_ms?: number
  avg_tps: number
  verified: boolean
  status: "verified" | "suspect" | "mismatch" | "degraded" | "idle" | string
  status_label: string
  issues?: string[]
}

export interface OHLaoOfficialTelemetryOverview {
  window_key: string
  window_minutes: number
  official_status: OHLaoOfficialProviderStatus[]
  guard_active_vendors: string[]
  by_group: Record<string, OHLaoVerificationFingerprint>
  generated_at: string
}

export interface OHLaoGroupStatusTimelinePoint {
  status: string
  checked_at?: string
  bucket_start?: string
  requests?: number
  errors?: number
  error_rate?: number
  p90_ttft_ms?: number
  avg_ttft_ms?: number
  avg_tps?: number
}

export interface OHLaoGroupStatusItem {
  group_id: number
  group_name: string
  platform?: string
  rate_multiplier: number
  total_accounts: number
  available_accounts: number
  available_balance_usd?: number | null
  balance_channel_count?: number
  low_balance_channel_count?: number
  quota_account_count?: number
  avg_quota_remaining_pct?: number | null
  status: string
  status_source: string
  status_reason?: string
  monitor_checked_at?: string
  monitor_window_minutes?: number
  monitor_requests?: number
  monitor_error_rate?: number
  p90_ttft_ms?: number
  avg_tps?: number
  window_key?: string
  bucket_seconds?: number
  window_errors?: number
  timeline?: OHLaoGroupStatusTimelinePoint[]
  fingerprint?: OHLaoVerificationFingerprint | null
  observed_at: string
}

export interface AutoPricingGroupRule {
  group_id: number
  group_name: string
  enabled?: boolean
  min_available_accounts?: number
  markup_percent?: number
  min_margin?: number
  max_rate_multiplier?: number
  pinned_baseline_rate?: number
}

export interface OHLaoAutoPricingPolicy {
  enabled: boolean
  mode: "observe" | "apply"
  min_available_accounts: number
  markup_percent: number
  min_margin: number
  max_rate_multiplier: number
  round_step: number
  cooldown_seconds: number
  auto_restore_baseline: boolean
  notify_on_adjust: boolean
  group_rules: AutoPricingGroupRule[]
}

export interface OHLaoAutoPricingCandidate {
  account_id: number
  account_name: string
  channel_id: number
  channel_name: string
  upstream_ratio: number
  effective_upstream_ratio: number
  required_rate: number
  guard_paused: boolean
  within_cap: boolean
}

export interface OHLaoAutoPricingGroupEvaluation {
  group_id: number
  group_name: string
  platform: string
  rule_enabled: boolean
  has_custom_rule: boolean
  current_rate: number
  baseline_rate: number
  elevated: boolean
  min_available_target: number
  markup_percent: number
  min_margin: number
  max_rate_multiplier: number
  healthy_available_count: number
  oauth_available_count: number
  key_healthy_count: number
  guard_paused_recoverable: number
  shortfall: number
  status: "recommend_raise" | "capped_blocked" | "no_candidate" | "recommend_restore" | "elevated_holding" | "healthy" | "disabled"
  recommended_action: "none" | "raise" | "restore_baseline"
  recommended_rate?: number
  recoverable_count: number
  projected_available: number
  cooldown_active: boolean
  cooldown_remaining_sec: number
  anchor_candidate?: OHLaoAutoPricingCandidate
  reason: string
  last_adjusted_at?: string
  last_action?: string
}

export interface OHLaoAutoPricingEvent {
  id: number
  group_id: number
  group_name: string
  action: string
  trigger_source: string
  previous_rate: number
  new_rate: number
  baseline_rate: number
  available_before: number
  min_available_target: number
  recovered_accounts: number
  anchor_channel_name?: string
  anchor_account_name?: string
  anchor_upstream_ratio?: number
  reason: string
  created_at: string
}

export interface OHLaoAutoPricingSummary {
  total_groups: number
  needs_raise_count: number
  elevated_groups_count: number
  restore_ready_count: number
  capped_blocked_count: number
  recent_recovered_total: number
}

export interface OHLaoAutoPricingOverview {
  generated_at: string
  sub2api_connected: boolean
  sub2api_error?: string
  can_write: boolean
  policy: OHLaoAutoPricingPolicy
  summary: OHLaoAutoPricingSummary
  groups: OHLaoAutoPricingGroupEvaluation[]
  events: OHLaoAutoPricingEvent[]
}
