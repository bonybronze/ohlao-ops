import type {
  Channel,
  NotificationLog,
  OHLaoSourceState,
  UpstreamAnnouncement,
} from "@/lib/types/common"

export interface SystemAuthConfig {
  enabled: boolean
  username: string
  password: string
  passwordConfigured?: boolean
  viewerUsername?: string
  viewerPassword?: string
  viewerPasswordConfigured?: boolean
  tokenSecret: string
  tokenSecretConfigured?: boolean
  sessionTTLHours: number
}

export interface TOTPStatusResponse {
  auth_enabled: boolean
  enabled: boolean
  pending: boolean
  enabled_at?: string | null
  recovery_remaining: number
  viewer_configured: boolean
  viewer_username?: string
}

export interface TOTPSetupResponse {
  secret: string
  otpauth_uri: string
  issuer: string
  account: string
}

export interface TOTPEnableResponse {
  enabled: boolean
  enabled_at?: string
  recovery_codes: string[]
  recovery_remaining: number
}

export interface AppConfig {
  title: string
  showInstanceOverview?: boolean
  notificationPrefix: string
  repoURL?: string
  latestReleaseURL?: string
}

export interface OHLaoBillingSummary {
  generated_at: string
  source: OHLaoSourceState
  today_customer_revenue: number
  today_internal_revenue: number
  today_requests: number
}

export interface SystemSchedulerRetentionConfig {
  cron: string
  monitorLogsDays: number
  balanceSnapshotsDays: number
  notificationLogsDays: number
  announcementsDays: number
  aiAdvisorRunsDays: number
  dispatchEventsDays: number
  captchaSnapshotsDays: number
  usageRecordsCleanupCron: string
  usageRecordsDays: number
}

export interface SystemCPUGuardConfig {
  enabled: boolean
  intervalSeconds: number
  cpuThreshold: number
  loadThreshold: number
  cooldownSeconds: number
  retentionDays: number
}

export interface SchedulerPriorityPreset {
  label: string
  priority: number
}

export type AdaptiveDispatchMode = "observe" | "priority" | "full"

export type AdaptiveDispatchPreset = "conservative" | "balanced" | "aggressive" | "custom"

export interface SystemAdaptiveDispatchConfig {
  enabled: boolean
  cron: string
  mode: AdaptiveDispatchMode
  preset: AdaptiveDispatchPreset
  priorityProfile: "performance" | "balanced" | "profit"
  enabled_group_ids?: number[]
  autoPriority: boolean
  autoPause: boolean
  autoRecover: boolean
  balance_guard_enabled: boolean
  half_open_probe_enabled: boolean
  emergencyManual: boolean
  emergencyAuto: boolean
  rateGuardRecoveryMargin: number
  queueGuardEnabled: boolean
  minAvailablePerGroup: number
  queueDepthThreshold: number
  minRequests1m: number
  observeErrors1m: number
  observeErrorRate: number
  degradeErrors1m: number
  degradeErrorRate: number
  openErrors1m: number
  openErrorRate: number
  degradeConsecutive: number
  openConsecutive: number
  probeSuccesses1m: number
  stableSuccesses15m: number
  recoveryErrorRate15m: number
  shortSlowMinRequests1m: number
  shortSlowTTFTP90Ms: number
  longSlowMinRequests15m: number
  longSlowTTFTP90Ms: number
  confirmationSeconds: number
  cooldownSeconds: number
  observePriority: number
  degradedPriority: number
  openPriority: number
  runTimeoutSeconds: number
}

export interface SystemSchedulerConfig {
  balanceCron: string
  rateCron: string
  rateGuardCron?: string
  dailyAccountingCron: string
  dailyReconcileCron: string
  concurrency: number
  priorityPresets: SchedulerPriorityPreset[]
  cpuGuard: SystemCPUGuardConfig
  adaptive: SystemAdaptiveDispatchConfig
  retention: SystemSchedulerRetentionConfig
}

export interface SystemNotificationsConfig {
  batchRateChanges: boolean
  minChangePct: number
  balanceLowEnabled: boolean
  balanceLowCooldownMinutes: number
  rateMarginInversionCooldownMinutes: number
  balanceBurnRateEnabled: boolean
  balanceBurnRateWindowMinutes: number
  balanceBurnRateMinDrop: number
  balanceBurnRateMaxHours: number
  activeGroupBalanceRiskEnabled: boolean
  activeGroupRemainingThresholdPct: number
  subscriptionDailyRemainingThresholdPct: number
  subscriptionWeeklyRemainingThresholdPct: number
  subscriptionMonthlyRemainingThresholdPct: number
  subscriptionExpiryThresholdHours: number
  subscriptionAlertCooldownMinutes: number
  schedulerKeyErrorRateThresholdPct: number
  schedulerKeyErrorMinRequests1m: number
  schedulerKeyAlertCooldownMinutes: number
  quietHoursEnabled?: boolean
  quietHoursStart?: string
  quietHoursEnd?: string
  relevanceFilterEnabled?: boolean
  autopilotAlertCooldownMinutes?: number
  morningDigestCron?: string
  eveningDigestCron?: string
  sendMaxAttempts: number
}

export interface SystemProxyConfig {
  enabled: boolean
  versionCheckEnabled: boolean
  protocol: "http" | "https" | "socks5"
  host: string
  port: number
  username: string
  password: string
  passwordConfigured?: boolean
}

export interface SystemUpstreamConfig {
  timeoutSeconds: number
  userAgent: string
}

export interface SystemAccountingConfig {
  sub2APIHost: string
  sub2APIPort: number
  internalUserEmails?: string[]
  internalUserEmailsConfigured?: boolean
  defaultQuotaCNYRate?: number
  localQuotaCNYRate?: number
  officialUSDCNYRate?: number
}

export interface MainInstanceConfig {
  display_name?: string
  api_base_url: string
  admin_api_key_configured: boolean
  database_host: string
  database_port: number
  database_dsn_configured?: boolean
  database_dsn_from_env?: boolean
  write_disabled?: boolean
}

export interface MainInstanceKeyCapabilities {
  scoped_key: boolean
  groups_read: boolean
  accounts_read: boolean
  account_health_read: boolean
  summary?: string
}

export interface MainInstanceTestResult {
  ok: boolean
  db_configured: boolean
  db_ok: boolean
  db_error?: string
  db_tables_ok?: boolean
  missing_tables?: string[]
  api_configured: boolean
  api_ok: boolean
  api_error?: string
  group_count?: number
  write_disabled?: boolean
  capabilities?: MainInstanceKeyCapabilities
}

export interface SystemBackupRemoteConfig {
  enabled: boolean
  provider: string
  endpoint: string
  region: string
  bucket: string
  prefix: string
  accessKeyID: string
  secretAccessKey: string
  secretAccessKeyConfigured?: boolean
}

export interface SystemBackupConfig {
  objectLine: string
  remote: SystemBackupRemoteConfig
}

export interface SystemConfig {
  app: AppConfig
  accounting: SystemAccountingConfig
  auth: SystemAuthConfig
  scheduler: SystemSchedulerConfig
  notifications: SystemNotificationsConfig
  proxy: SystemProxyConfig
  upstream: SystemUpstreamConfig
  backup: SystemBackupConfig
}

export interface SystemConfigResponse {
  config_path: string
  auth_environment: Partial<Record<keyof SystemAuthConfig, string>>
  config: SystemConfig
}

export interface SystemBackupFile {
  name: string
  size_bytes: number
  created_at: string
  download_path: string
}

export interface SystemBackupStatus {
  config_path: string
  database_driver: string
  database_path?: string
  backup_dir: string
  object_line: string
  remote: SystemBackupRemoteStatus
  lines: SystemBackupLine[]
  backups: SystemBackupFile[]
  latest_backup?: SystemBackupFile | null
  note: string
}

export interface SystemBackupRemoteStatus {
  enabled: boolean
  provider: string
  endpoint?: string
  bucket?: string
  prefix?: string
  region?: string
  object_prefix?: string
  configured: boolean
}

export interface SystemBackupLine {
  key: string
  name: string
  owner: string
  source: string
  local_path?: string
  remote_prefix?: string
  mode: string
  note: string
}

export interface SystemBackupRemoteUpload {
  enabled: boolean
  attempted: boolean
  ok: boolean
  provider?: string
  bucket?: string
  object_key?: string
  error?: string
}

export interface SystemBackupCreateResult {
  message: string
  backup: SystemBackupFile
  remote_upload: SystemBackupRemoteUpload
  status: SystemBackupStatus
}

export interface SelfUpdateStatus {
  request_id?: string
  state: "idle" | "queued" | "pulling" | "deploying" | "succeeded" | "failed" | string
  target_tag?: string
  from_version?: string
  message?: string
  requested_at?: string
  updated_at?: string
}

export interface AppVersion {
  name: string
  title: string
  author?: string
  version: string
  latest_version?: string
  update_available?: boolean
  repo_url?: string
  release_url?: string
  update_error?: string
  can_self_update?: boolean
  update_status?: SelfUpdateStatus | null
}

export interface ApplyConfigResult {
  applied?: boolean
  applied_sections?: string[]
  apply_error?: string
  message: string
}

export interface ChannelRedeemResult {
  message: string
  type: string
  value: number
  new_balance?: number
  new_concurrency?: number
  group_name?: string
  validity_days?: number
}

export type RechargePaymentMethod = "alipay" | "wxpay"
export type SubscriptionPaymentMethod =
  | "balance"
  | "alipay"
  | "wxpay"
  | "stripe"
  | "creem"
  | "waffo_pancake"
  | string

export interface ChannelRechargeMethod {
  type: RechargePaymentMethod
  name: string
  min_amount: number
  max_amount: number
}

export interface ChannelRechargeInfo {
  amount_label: string
  amount_step: number
  min_amount: number
  max_amount: number
  preset_amounts: number[]
  help_text?: string
  help_image_url?: string
  alipay_force_qrcode: boolean
  methods: ChannelRechargeMethod[]
}

export interface ChannelRechargeLaunch {
  mode: "qrcode" | "redirect" | "url" | "form" | "success"
  qr_code?: string
  pay_url?: string
  form_action?: string
  form_fields?: Record<string, string>
  expires_at?: string
}

export interface ChannelSubscriptionMethod {
  type: SubscriptionPaymentMethod
  name: string
}

export interface ChannelSubscriptionPlan {
  id: string
  name: string
  description?: string
  price: number
  currency?: string
  validity?: string
  group_name?: string
  quota?: number
  daily_limit_usd?: number | null
  weekly_limit_usd?: number | null
  monthly_limit_usd?: number | null
  features?: string[]
  payment_methods?: string[]
}

export interface ChannelSubscriptionInfo {
  plans: ChannelSubscriptionPlan[]
  methods: ChannelSubscriptionMethod[]
}

export type ChannelSubscriptionLaunch = ChannelRechargeLaunch

export interface ChannelSubscriptionUsageWindow {
  limit_usd: number
  used_usd: number
  remaining_usd: number
  remaining_percent: number
  used_percent: number
  window_start?: string | null
  resets_at?: string | null
  resets_in_seconds: number
}

export interface ChannelSubscriptionUsage {
  id: number
  group_id: number
  group_name: string
  status: string
  starts_at?: string | null
  expires_at?: string | null
  expires_in_days: number
  daily?: ChannelSubscriptionUsageWindow | null
  weekly?: ChannelSubscriptionUsageWindow | null
  monthly?: ChannelSubscriptionUsageWindow | null
}

export interface ChannelSubscriptionUsageInfo {
  items: ChannelSubscriptionUsage[]
}

export type ChannelAPIKeyStatus = "active" | "disabled" | "expired" | "quota_exhausted" | "unknown"

export interface ChannelAPIKey {
  id: number
  key: string
  name: string
  status: ChannelAPIKeyStatus | string
  group?: string
  group_name?: string
  group_description?: string
  group_ratio: number
  group_id?: number | null
  quota: number
  quota_used: number
  unlimited_quota: boolean
  expired_time: number
  expires_at?: string | null
  created_at?: string | null
  updated_at?: string | null
  last_used_at?: string | null
  allow_ips?: string
  ip_whitelist?: string[]
  ip_blacklist?: string[]
  model_limits_enabled: boolean
  model_limits?: string
  cross_group_retry: boolean
  rate_limit_5h: number
  rate_limit_1d: number
  rate_limit_7d: number
  usage_5h: number
  usage_1d: number
  usage_7d: number
}

export interface ChannelAPIKeyPage {
  items: ChannelAPIKey[]
  total: number
  page: number
  page_size: number
  pages: number
}

export interface NotificationLogPage {
  items: NotificationLog[]
  total: number
  page: number
  page_size: number
  pages: number
}

export interface UpstreamAnnouncementPage {
  items: UpstreamAnnouncement[]
  total: number
  page: number
  page_size: number
  pages: number
}

export interface ChannelAPIKeyGroup {
  id?: number | null
  name: string
  description?: string
  ratio: number
}

export interface ChannelAPIKeyReveal {
  key: string
}

export interface ChannelKeySub2APIGroupItem {
  id: number
  name: string
  platform: string
  rate_multiplier: number
}

export interface ChannelKeySub2APIGroupOption {
  id: number
  name: string
  platform: string
  status: string
  rate_multiplier: number
  default_mapped_model?: string
}

export interface ChannelKeyLinkedAccount {
  id: number
  name: string
  platform: string
  base_url: string
  status: string
  schedulable: boolean
  proxy_id?: number | null
  concurrency: number
  priority: number
  rate_multiplier?: number | null
  match_source: string
  groups: ChannelKeySub2APIGroupItem[]
}

export interface ChannelKeyUpstreamGroupItem {
  id?: number | null
  name: string
  description?: string
  ratio: number
  rate_verified: boolean
  max_ratio: number
  inferred_platform: string
  key_count?: number
  covered?: boolean
}

export interface NewAPIChannelOption {
  id: number
  name: string
  type?: number
  group?: string
  groups: string[]
  status: number
  base_url?: string
  models?: string
  same_domain?: boolean
}

export interface NewAPILinkedChannel {
  id: number
  name?: string
  status?: number
  base_url?: string
  groups?: string[]
  match_source?: string
  claimed?: boolean
}

export interface NewAPISuggestedChannel {
  id: number
  name: string
  status: number
  groups: string[]
}

export interface ChannelKeyWorkspaceItem extends ChannelAPIKey {
  linked_channel_ids?: number[]
  linked_newapi_channels?: NewAPILinkedChannel[]
  suggested_newapi_channel?: NewAPISuggestedChannel | null
  sales_groups?: string[]
  standby_ready?: boolean
  key_masked_view: string
  linked_accounts: ChannelKeyLinkedAccount[]
  synced_to_sub2api: boolean
  dual_gateway_shared?: boolean
  upstream_group_status?: "exists" | "removed" | "ungrouped" | string
  coverage_flag?: "ok" | "orphan_group_key" | "ungrouped_key" | string
}

export interface ChannelKeyPlatformDefault {
  platform: string
  base_url: string
  proxy_id?: number | null
  concurrency: number
  priority: number
}

export interface ChannelKeyWorkspaceSummary {
  total_keys: number
  synced_keys: number
  unsynced_keys: number
  upstream_group_count: number
  missing_group_count?: number
  orphan_group_keys?: number
  ungrouped_key_count?: number
  duplicate_group_keys?: number
  renameable_keys?: number
  stale_accounts?: number
  dual_shared_keys?: number
}

export interface LocalSub2APIGroup {
  id: number
  name: string
  description?: string
  platform?: string
  rate_multiplier: number
  is_exclusive?: boolean
  status?: string
  subscription_type?: string
}

export interface ChannelKeyWorkspaceResponse {
  channel: Channel
  synced_at?: string | null
  rate_sync_error?: string
  sub2api_connected: boolean
  sub2api_error?: string
  can_write: boolean
  write_disabled_reason?: string
  upstream_groups: ChannelKeyUpstreamGroupItem[]
  items: ChannelKeyWorkspaceItem[]
  sub2api_groups: ChannelKeySub2APIGroupOption[]
  platform_defaults: ChannelKeyPlatformDefault[]
  newapi_connected?: boolean
  newapi_error?: string
  newapi_source_mode?: string
  newapi_key_read_blocked?: boolean
  newapi_key_read_hint?: string
  newapi_can_write?: boolean
  newapi_write_disabled_reason?: string
  newapi_channels?: NewAPIChannelOption[]
  newapi_groups?: string[]
  summary: ChannelKeyWorkspaceSummary
}

export interface ChannelGroupSyncPolicy {
  channel_id: number
  enabled: boolean
  mode: "observe" | "apply" | string
  group_pattern: string
  group_names?: string[]
  interval_minutes?: number
  auto_rename_keys?: boolean
  auto_cleanup_stale_accounts?: boolean
  platform: string
  base_url: string
  group_ids: number[]
  priority: number
  concurrency: number
  key_prefix: string
  confirm_mixed_channel_risk: boolean
  auto_delete_orphan_keys?: boolean
  last_run_at?: string | null
  last_result?: ChannelGroupSyncResult | null
  updated_at?: string | null
}

export interface ChannelGroupSyncPolicyInput {
  enabled: boolean
  mode: "observe" | "apply"
  group_pattern: string
  group_names?: string[]
  interval_minutes?: number
  auto_rename_keys?: boolean
  auto_cleanup_stale_accounts?: boolean
  platform: string
  base_url: string
  group_ids: number[]
  priority: number
  concurrency: number
  key_prefix: string
  confirm_mixed_channel_risk: boolean
  auto_delete_orphan_keys?: boolean
}

export interface ChannelGroupSyncItem {
  upstream_group_id?: number | null
  upstream_group_name: string
  ratio: number
  platform?: string
  base_url?: string
  key_name?: string
  account_name?: string
  local_group_ids?: number[]
  status: "planned" | "provisioned" | "orphan_key" | "deleted" | "skipped" | "failed" | string
  reason?: string
  upstream_key_id?: number
  sub2api_account_id?: number
  linked_account_ids?: number[]
}

export interface ChannelGroupSyncResult {
  dry_run: boolean
  channel_id: number
  scanned_groups: number
  covered_groups: number
  matched_groups: number
  new_groups: number
  existing_unsynced_groups: number
  orphan_keys?: number
  deleted_keys?: number
  provisioned: number
  keys_renamed?: number
  accounts_renamed?: number
  stale_accounts_deleted?: number
  failed: number
  skipped: number
  warnings?: string[]
  items: ChannelGroupSyncItem[]
  ran_at: string
  applied: boolean
  skipped_reason?: string
}

export interface ChannelKeyProvisionResponse {
  upstream_key: ChannelKeyWorkspaceItem | null
  sub2api_account?: {
    id: number
    name: string
    platform: string
    status: string
    group_ids?: number[]
  } | null
  partial: boolean
  sync_error?: string
  mixed_channel_conflict?: boolean
}

export interface SystemCapabilities {
  app_title: string
  show_instance_overview?: boolean
  version: string
  database_driver: string
  auth_enabled: boolean
  sub2api_configured: boolean
  sub2api_connected: boolean
  sub2api_error?: string
  sub2api_writer_mode: string
  newapi_configured?: boolean
  newapi_primary_site_id?: number
  newapi_primary_site_name?: string
  redis_hot_state_enabled: boolean
  jobs: Array<{
    name: string
    running: boolean
    last_started_at?: string
    last_finished_at?: string
    last_success_at?: string
    last_duration_ms: number
    last_error?: string
    consecutive_failures: number
  }>
}
