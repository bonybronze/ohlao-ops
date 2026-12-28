export type ModelChangeStatus = "" | "added" | "price_up" | "price_down" | "changed" | "removed"
export type ModelPlazaViewMode = "aggregated" | "detail" | "changes"
export type ModelKeyLinkStatus = "linked" | "has_key" | "none"
export type PriceVsOfficialStatus =
  | "default_official"
  | "match"
  | "peak_valley"
  | "mismatch_high"
  | "mismatch_low"
  | "mismatch_mixed"
  | "unknown"
  | ""

export interface ModelPlazaDiffSummary {
  added: number
  price_up: number
  price_down: number
  changed: number
  removed: number
}

export interface EnrichedUpstreamModelOffer {
  ID: number
  ChannelID: number
  ChannelName: string
  SiteURL?: string
  GroupName: string
  GroupID: number
  ModelName: string
  Platform: string
  Vendor: string
  Description: string
  BillingMode: string
  BillingExpr: string
  Category: string
  BillingKind: string
  Endpoints: string
  GroupRatio: number
  InputPrice: number
  OutputPrice: number
  CacheReadPrice: number
  CacheWritePrice: number
  PerRequestPrice: number
  ModelRatio: number
  CompletionRatio: number
  ModelPrice: number
  QuotaType: number
  PricingJSON: string
  OfficialJSON: string
  RawJSON: string
  ChangeStatus: ModelChangeStatus
  ChangeSummary: string
  PrevGroupRatio: number
  PrevInputPrice: number
  PrevOutputPrice: number
  PrevModelRatio: number
  PrevModelPrice: number
  ChangedAt?: string | null
  FetchedAt: string

  // 后端实时关联与官价核验增强字段
  channel_type: string
  channel_balance?: number | null
  channel_discount_rate: number
  channel_exchange_factor: number
  effective_group_ratio: number
  effective_multiplier: number
  standard_input_per_1m: number
  standard_output_per_1m: number
  is_default_official: boolean
  reference_input_per_1m: number
  reference_output_per_1m: number
  reference_source?: "local_sub2api" | "consensus" | "official" | string
  price_vs_official_status: PriceVsOfficialStatus
  price_vs_official_delta_pct: number
  price_vs_official_note?: string
  standard_price_multiplier: number
  effective_official_ratio: number
  is_cn_model: boolean
  cn_conversion_mode?: "cny_1to1" | "fx_usd" | "custom" | string
  effective_input_per_1m: number
  effective_output_per_1m: number
  official_input_per_1m: number
  official_output_per_1m: number
  effective_unit_price: number
  price_currency: "USD" | "CNY" | string
  comparable_price: number
  is_cheapest: boolean
  key_status: ModelKeyLinkStatus
  key_count: number
  linked_account_count: number
  linked_group_count: number
  standby_count: number
  key_health_flag?: string
  key_names?: string[]
}

export interface AggregatedUpstreamModel {
  model_key: string
  model_name: string
  category: string
  vendor: string
  billing_kind: string
  is_cn_model: boolean
  cn_conversion_mode?: "cny_1to1" | "fx_usd" | "custom" | string
  reference_input_per_1m: number
  reference_output_per_1m: number
  reference_source?: "local_sub2api" | "consensus" | "official" | string
  has_price_mismatch: boolean
  mismatch_offer_count: number
  mismatch_channels?: string[]
  channel_count: number
  group_count: number
  offer_count: number
  channels: string[]
  linked_offer_count: number
  key_offer_count: number
  linkage_status: ModelKeyLinkStatus
  best_offer_unlinked: boolean
  has_change: boolean
  primary_change?: ModelChangeStatus
  change_counts: ModelPlazaDiffSummary
  latest_changed_at?: string | null
  best_offer?: EnrichedUpstreamModelOffer | null
  price_spread_ratio: number
  offers: EnrichedUpstreamModelOffer[]
}

export interface UpstreamModelChangeItem {
  id: number
  channel_id: number
  channel_name: string
  group_id: number
  group_name: string
  model_name: string
  vendor: string
  category: string
  change_type: Exclude<ModelChangeStatus, "">
  change_summary: string
  before_metric: string
  after_metric: string
  delta_pct: number
  detected_at: string
}

export interface GroupSummary {
  channel_id: number
  channel_name: string
  group_name: string
  models: number
}

export interface VendorSummary {
  vendor: string
  models: number
  distinct_models?: number
}

export interface FacetSummary {
  key: string
  models: number
}

export interface AutoSyncState {
  enabled: boolean
  cron?: string
  intervalText?: string
  lastRunAt?: string
  lastError?: string
  lastSaved?: number
  lastDiff?: ModelPlazaDiffSummary
  notEnabledChannels?: string[]
}

export interface GroupsResponse {
  groups: GroupSummary[]
  vendors: VendorSummary[]
  categories?: FacetSummary[]
  billings?: FacetSummary[]
  distinctModels?: number
  totalOffers?: number
  linkedModels?: number
  opportunityModels?: number
  mismatchModels?: number
  mismatchOffers?: number
  localRefCount?: number
  changeCounts?: ModelPlazaDiffSummary
  lastSyncAt?: string | null
  autoSync?: AutoSyncState
}

export const CATEGORY_LABELS: Record<string, string> = {
  text: "文本",
  image: "图片",
  video: "视频",
  audio: "音频",
  embedding: "向量",
  other: "其他",
}

export const BILLING_KIND_LABELS: Record<string, string> = {
  token: "按 Token",
  per_request: "按次",
  per_second: "按秒",
  expr: "表达式",
  other: "其他",
}

export const REFERENCE_SOURCE_LABELS: Record<string, string> = {
  local_sub2api: "我方主站基准",
  official: "官方标准价",
  consensus: "多渠道共识价",
}

export const CHANGE_STYLE_META: Record<
  Exclude<ModelChangeStatus, "">,
  { label: string; badgeCls: string; rowCls: string; dotCls: string }
> = {
  price_up: {
    label: "涨价",
    badgeCls: "border-[var(--ops-status-danger-border)] bg-[var(--ops-status-danger-bg)] text-[var(--ops-status-danger-fg)]",
    rowCls: "border-l-2 border-l-danger bg-danger/[0.04] hover:bg-danger/[0.08]",
    dotCls: "bg-danger",
  },
  price_down: {
    label: "降价",
    badgeCls: "border-[var(--ops-status-success-border)] bg-[var(--ops-status-success-bg)] text-[var(--ops-status-success-fg)]",
    rowCls: "border-l-2 border-l-success bg-success/[0.04] hover:bg-success/[0.08]",
    dotCls: "bg-success",
  },
  added: {
    label: "新增",
    badgeCls: "border-[var(--ui-accent-border)] bg-[var(--ui-accent-soft)] text-brand",
    rowCls: "border-l-2 border-l-brand bg-brand/[0.04] hover:bg-brand/[0.08]",
    dotCls: "bg-brand",
  },
  changed: {
    label: "变更",
    badgeCls: "border-[var(--ops-status-warning-border)] bg-[var(--ops-status-warning-bg)] text-[var(--ops-status-warning-fg)]",
    rowCls: "border-l-2 border-l-warning bg-warning/[0.04] hover:bg-warning/[0.08]",
    dotCls: "bg-warning",
  },
  removed: {
    label: "下架",
    badgeCls: "border-[var(--ops-status-danger-border)] bg-muted/70 text-[var(--ops-status-danger-fg)]",
    rowCls: "border-l-2 border-l-danger/60 bg-danger/[0.03] hover:bg-danger/[0.06]",
    dotCls: "bg-danger/70",
  },
}

export const KEY_HEALTH_BADGE: Record<string, { label: string; cls: string; hint: string }> = {
  inverted: {
    label: "净毛利倒挂",
    cls: "border-[var(--ops-status-danger-border)] bg-[var(--ops-status-danger-bg)] text-[var(--ops-status-danger-fg)]",
    hint: "折后上游成本高于我方净售价，继续放量会亏损，建议降权或替换该分组密钥",
  },
  disabled: {
    label: "密钥失效",
    cls: "border-[var(--ops-status-danger-border)] bg-[var(--ops-status-danger-bg)] text-[var(--ops-status-danger-fg)]",
    hint: "上游已停用、删除或额度耗尽，请及时检查并解绑失效密钥",
  },
  thin_margin: {
    label: "毛利偏薄",
    cls: "border-[var(--ops-status-warning-border)] bg-[var(--ops-status-warning-bg)] text-[var(--ops-status-warning-fg)]",
    hint: "净毛利低于安全红线，建议对比同模型更低等效倍率分组",
  },
  arbitrage: {
    label: "低价机会",
    cls: "border-[var(--ops-status-success-border)] bg-[var(--ops-status-success-bg)] text-[var(--ops-status-success-fg)]",
    hint: "折后成本低于当前在用渠道且尚未接入，适合作为低价备选或补位来源",
  },
}

export function isPriceMismatchStatus(status?: PriceVsOfficialStatus): boolean {
  return status === "mismatch_high" || status === "mismatch_low" || status === "mismatch_mixed"
}
