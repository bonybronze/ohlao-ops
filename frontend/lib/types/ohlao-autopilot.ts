import type { OHLaoOfficialProviderStatus } from "./ohlao-runtime"

export type AutopilotMode = "observe" | "stop_loss" | "autopilot"

import type { NewAPILinkedChannel } from "@/lib/types/system"

export interface OHLaoAutopilotPolicy {
  enabled: boolean
  mode: AutopilotMode
  rate_guard_enabled?: boolean
  min_net_margin_pct: number
  recovery_margin_pct: number
  seller_discount_factor_pct: number
  min_unique_providers: number
  sync_account_cost_enabled: boolean
  auto_rebalance_priority: boolean
  real_cost_breaker_enabled: boolean
  real_cost_min_samples: number
  real_cost_min_spend_usd: number
  real_cost_max_drift_pct: number
  auto_disable_invalid_keys: boolean
  auto_model_sync_enabled: boolean
  auto_standby_promote_enabled: boolean
  official_outage_guard_enabled?: boolean
  hourly_loss_cap_usd: number
  blast_radius_max_per_10m: number
  operator_lock_minutes: number
  arbitrage_min_savings_pct: number
}

export interface OHLaoGroupEconomicsAccount {
  account_id: number
  account_name: string
  provider_host: string
  account_type: string
  priority: number
  group_priority: number
  rate_multiplier: number
  effective_cost: number
  net_margin_pct: number
  model_mapping_count: number
  channel_id?: number
  channel_name?: string
}

export interface OHLaoStandbyCandidate {
  channel_id: number
  channel_name: string
  upstream_key_id: number
  key_name: string
  upstream_group: string
  effective_ratio: number
  default_margin_pct?: number
  conservative_margin_pct?: number
  review?: string
  projected_margin_pct: number
  standby_approved: boolean
  linked_account_id?: number
  capability_tags?: string[]
}

export interface OHLaoGroupEconomicsRow {
  coverage?: { models: string[] | null; source: string; providers: Record<string, number>; missing: string[] | null; pending: boolean }
  pricing?: {
    mode: "default" | "minimum" | "manual"
    manual_rate: number
    effective_rate: number
    conservative_rate: number
    active_overrides: number
    configured: number
    reason?: string
    samples: number
    p10: number
    p50: number
    p90: number
    history_read: boolean
  }
  min_margin_pct?: number
  conservative_margin_pct?: number
  review_candidates?: OHLaoStandbyCandidate[]
  group_id: number
  group_name: string
  platform: string
  sell_rate: number
  net_sell_rate: number
  min_cost: number
  max_cost: number
  worst_spread: number
  worst_net_margin_pct: number
  active_accounts: number
  unique_providers: number
  min_unique_providers: number
  single_provider_risk: boolean
  priority_inverted: boolean
  cost_drag_account_id?: number
  cost_drag_account_name?: string
  cost_drag_improved_margin_pct?: number
  empty_model_mapping_count: number
  health_level: "healthy" | "warning" | "critical"
  issues: string[]
  capability_tags: string[]
  priority_order_locked?: boolean
  operator_locked_until?: string | null
  accounts: OHLaoGroupEconomicsAccount[]
  standby_candidates: OHLaoStandbyCandidate[]
}

export interface OHLaoAutopilotAction {
  id: number
  dedup_key: string
  kind: string
  severity: "p0" | "p1" | "p2" | string
  status: "pending" | "resolved" | "auto_applied" | "applied" | "rolled_back" | "dismissed" | string
  title: string
  summary: string
  deep_link: string
  channel_id: number
  channel_name: string
  account_id: number
  account_name: string
  group_id: number
  group_name: string
  upstream_key_id: number
  estimated_impact: number
  action_payload_json: string
  before_json: string
  after_json: string
  error_message: string
  can_rollback: boolean
  applied_at?: string | null
  rolled_back_at?: string | null
  created_at: string
  updated_at: string
}

export interface OHLaoAutopilotSummary {
  total_groups: number
  single_provider_count: number
  priority_invert_count: number
  cost_drag_count: number
  empty_model_map_count: number
  pending_action_count: number
  p0_pending_count: number
  auto_applied_24h: number
}

export interface OHLaoAutopilotOverview {
  policy: OHLaoAutopilotPolicy
  write_disabled: boolean
  blast_radius_used_10m: number
  blast_radius_tripped: boolean
  sub2api_connected: boolean
  sub2api_error?: string
  official_statuses?: OHLaoOfficialProviderStatus[]
  guard_active_vendors?: string[]
  matrix: OHLaoGroupEconomicsRow[]
  pending_actions: OHLaoAutopilotAction[]
  recent_auto_actions: OHLaoAutopilotAction[]
  summary: OHLaoAutopilotSummary
  generated_at: string
}

export interface OHLaoAutopilotRunResult {
  mode: string
  auto_applied_count: number
  pending_created: number
  cost_synced_count: number
  real_cost_tripped: number
  standby_promoted: number
  blast_radius_tripped: boolean
  guard_active_vendors?: string[]
  notes: string[]
  ran_at: string
}

export interface OHLaoKeyHubItem {
  linked_channel_ids?: number[]
  linked_newapi_channels?: NewAPILinkedChannel[]
  sales_groups?: string[]
  standby_ready?: boolean
  id: number
  channel_id: number
  channel_name: string
  channel_type: string
  channel_balance?: number | null
  upstream_key_id: number
  key_name: string
  key_masked: string
  upstream_group: string
  upstream_description?: string
  inferred_platform: string
  upstream_ratio: number
  effective_ratio: number
  upstream_status: number
  unlimited_quota: boolean
  remain_quota: number
  used_quota: number
  capability_tags: string[]
  standby_approved: boolean
  standby_group_ids: number[]
  linked_account_ids: number[]
  linked_group_ids: number[]
  health_flag: "ok" | "removed" | "disabled" | "inverted" | "thin_margin" | "arbitrage" | "drift" | string
  missing_streak: number
  last_seen_at: string
  upstream_group_status?: "exists" | "removed" | "unknown" | string
}

export interface OHLaoKeyHubSummary {
  total_keys: number
  linked_keys: number
  unlinked_keys: number
  invalid_keys: number
  arbitrage_keys: number
  inverted_keys: number
  standby_approved: number
  channel_count: number
  upstream_group_count?: number
  covered_group_count?: number
  missing_key_groups?: number
  orphan_group_keys?: number
  ungrouped_key_count?: number
}

export interface OHLaoKeyHubOverview {
  summary: OHLaoKeyHubSummary
  items: OHLaoKeyHubItem[]
  synced_at?: string | null
  generated_at: string
}

export interface OHLaoKeyHubSyncResult {
  channels_scanned: number
  channels_failed: number
  keys_upserted: number
  invalid_detected: number
  auto_paused_count: number
  arbitrage_found: number
  warnings: string[]
  synced_at: string
}

export interface OHLaoModelMapping {
  source: string
  target: string
}

export interface OHLaoModelSyncAccount {
  account_id: number
  account_name: string
  platform: string
  version?: string
  status: "pending" | "updated" | "unchanged" | "skipped" | "failed"
  prev_count: number
  next_count: number
  added_models?: string[]
  current_mapping?: Record<string, string>
  upstream_models?: string[]
  mappings?: OHLaoModelMapping[]
  removed_models?: string[]
  error?: string
}

export interface OHLaoModelSyncSelection {
  account_id: number
  version: string
  models?: string[]
  mappings?: OHLaoModelMapping[]
  remove_models?: string[]
}

export interface OHLaoModelSyncResult {
  dry_run: boolean
  can_apply: boolean
  can_edit: boolean
  items: OHLaoModelSyncAccount[]
  pending: number
  checked: number
  updated: number
  drifted?: number
  unchanged: number
  skipped: number
  failed: number
  skipped_reason?: string
  synced_at: string
}
