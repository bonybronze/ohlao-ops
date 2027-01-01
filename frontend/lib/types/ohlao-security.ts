export type SecuritySeverity = "critical" | "high" | "warning" | "info"

export type SecurityCategory =
  | "server_anomaly"
  | "ddos_flood"
  | "brute_force"
  | "bulk_register"
  | "fund_anomaly"
  | "payment_anomaly"
  | "key_abuse"
  | "admin_audit"
  | "scanner_probe"

export interface SecuritySourceCapabilities {
  sub2api_connected: boolean
  sub2api_error?: string
  available_tables?: string[]
  missing_tables?: string[]
}

export interface SecurityPolicy {
  enabled: boolean
  auto_notify: boolean
  notify_min_severity: "critical" | "high" | "warning"
  cooldown_minutes: number
  cpu_percent_threshold: number
  memory_percent_threshold: number
  queue_depth_threshold: number
  db_waiting_threshold: number
  brute_force_401_threshold: number
  invalid_key_reject_threshold: number
  ip_burst_requests_threshold: number
  qps_anomaly_threshold: number
  bulk_register_domain_threshold: number
  bulk_register_prefix_threshold: number
  high_cost_user_usd_threshold: number
  high_value_redeem_usd_threshold: number
  payment_cancel_burst_threshold: number
  large_payment_usd_threshold: number
  key_multi_ip_threshold: number
  ops_blocked_login_threshold: number
  retain_days: number
  trusted_ips?: string[]
}

export interface SecurityDefenseCard {
  category: SecurityCategory
  label: string
  status: "healthy" | "warning" | "critical" | "degraded"
  alert_count: number
  primary_value: string
  sub_text: string
  plain_tip: string
}

export interface SecurityThreatAlert {
  id?: number
  fingerprint: string
  category: SecurityCategory
  category_label: string
  severity: SecuritySeverity
  title: string
  summary: string
  plain_explain: string
  action_guide: string
  target?: string
  target_accounts?: string[]
  source_ips?: string[]
  sample_path?: string
  sample_user_agent?: string
  nginx_deny_snippet?: string
  metric_value: number
  threshold: number
  occurrence_count: number
  acknowledged: boolean
  first_seen_at: string
  last_seen_at: string
  notified_at?: string | null
}

export interface SecuritySuspiciousIPItem {
  client_ip: string
  total_hits: number
  reject_hits: number
  auth_401_hits: number
  login_success_hits?: number
  invalid_key_hits: number
  disabled_key_hits?: number
  missing_key_hits?: number
  distinct_key_count?: number
  distinct_user_count?: number
  matched_user_count?: number
  disabled_target_count?: number
  deleted_key_hits?: number
  active_minutes?: number
  peak_hits_per_min?: number
  historical_usage_30d?: number
  route_families?: string[]
  target_accounts?: string[]
  known_audit_users?: string[]
  sample_path?: string
  sample_user_agent?: string
  group_deleted_hits?: number
  model_not_allowed_hits?: number
  usage_requests: number
  ops_login_failures: number
  ops_blocked: boolean
  risk_level: SecuritySeverity
  verdict_kind?: string
  status_label?: string
  reasons: string[]
  plain_hint: string
  nginx_deny_snippet: string
  last_seen_at: string
}

export interface SecurityFundAnomalyItem {
  source: string
  kind: string
  subject: string
  amount_usd: number
  detail: string
  plain_explain: string
  severity: SecuritySeverity
  occurred_at: string
}

export interface SecurityPaymentAnomalyItem {
  order_id?: number
  kind: string
  status: string
  payment_type?: string
  client_ip?: string
  user_masked?: string
  amount: number
  refund_amount?: number
  detail: string
  plain_explain: string
  severity: SecuritySeverity
  occurred_at: string
}

export interface SecurityBulkRegisterCluster {
  cluster_type: "domain" | "prefix" | "burst" | string
  pattern: string
  account_count: number
  sample_emails?: string[]
  plain_explain: string
  severity: SecuritySeverity
  latest_at: string
}

export interface SecurityAdminAuditItem {
  actor_masked: string
  action: string
  path: string
  client_ip: string
  status_code: number
  plain_label: string
  created_at: string
}

export interface SecurityKeyAbuseItem {
  api_key_id: number
  api_key_name?: string
  user_id: number
  user_email?: string
  distinct_ips: number
  requests: number
  actual_cost_usd: number
  plain_explain: string
  last_seen_at: string
}

export interface SecurityServerHealthSnapshot {
  sampled_at?: string | null
  healthy: boolean
  cpu_usage_percent: number
  memory_usage_percent: number
  db_ok: boolean
  redis_ok: boolean
  db_conn_waiting: number
  concurrency_queue_depth: number
  goroutine_count: number
  qps: number
  upstream_429_count: number
  upstream_529_count: number
  ops_mem_alloc_mb: number
  ops_goroutines: number
}

export interface SecurityPostureCheck {
  key: string
  title: string
  status: "pass" | "warn" | "fail"
  summary: string
  beginner_tip: string
}

export interface SecurityGlossaryEntry {
  term: string
  category: string
  plain_title: string
  explanation: string
  action_tip: string
}

export interface SecurityOverviewResponse {
  generated_at: string
  window: string
  window_label: string
  score: number
  overall_status: "healthy" | "attention" | "critical"
  critical_count: number
  high_count: number
  warning_count: number
  active_alert_count: number
  capabilities: SecuritySourceCapabilities
  policy: SecurityPolicy
  server_health: SecurityServerHealthSnapshot
  defense_cards: SecurityDefenseCard[]
  alerts: SecurityThreatAlert[]
  suspicious_ips: SecuritySuspiciousIPItem[]
  fund_anomalies: SecurityFundAnomalyItem[]
  payment_anomalies: SecurityPaymentAnomalyItem[]
  bulk_registrations: SecurityBulkRegisterCluster[]
  key_abuses: SecurityKeyAbuseItem[]
  admin_audits: SecurityAdminAuditItem[]
  posture_checks: SecurityPostureCheck[]
  glossary: SecurityGlossaryEntry[]
}

export interface OperationAuditLogItem {
  id: number
  created_at: string
  actor: string
  actor_role: string
  action: string
  method: string
  path: string
  resource_type: string
  resource_id: string
  status_code: number
  success: boolean
  client_ip: string
  user_agent: string
  duration_ms: number
  summary: string
}

export interface OperationAuditLogPage {
  items: OperationAuditLogItem[]
  total: number
  page: number
  page_size: number
  pages: number
}
