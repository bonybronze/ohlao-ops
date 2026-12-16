export type ModelChangeStatus = "" | "added" | "price_up" | "price_down" | "changed" | "removed"
export type ModelPlazaViewMode = "aggregated" | "detail" | "changes"
export type ModelKeyLinkStatus = "linked" | "has_key" | "none"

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

  // 后端实时关联增强字段
  channel_type: string
  channel_balance?: number | null
  channel_discount_rate: number
  channel_exchange_factor: number
  effective_group_ratio: number
  effective_multiplier: number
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

export const CHANGE_STYLE_META: Record<
  Exclude<ModelChangeStatus, "">,
  { label: string; badgeCls: string; rowCls: string; dotCls: string }
> = {
  price_up: {
    label: "涨价",
    badgeCls: "border-danger/35 bg-danger/10 text-danger",
    rowCls: "border-l-2 border-l-danger bg-danger/[0.04] hover:bg-danger/[0.08]",
    dotCls: "bg-danger",
  },
  price_down: {
    label: "降价",
    badgeCls: "border-success/35 bg-success/10 text-success",
    rowCls: "border-l-2 border-l-success bg-success/[0.04] hover:bg-success/[0.08]",
    dotCls: "bg-success",
  },
  added: {
    label: "新增",
    badgeCls: "border-brand/35 bg-brand/10 text-brand",
    rowCls: "border-l-2 border-l-brand bg-brand/[0.04] hover:bg-brand/[0.08]",
    dotCls: "bg-brand",
  },
  changed: {
    label: "变更",
    badgeCls: "border-warning/35 bg-warning/10 text-warning",
    rowCls: "border-l-2 border-l-warning bg-warning/[0.04] hover:bg-warning/[0.08]",
    dotCls: "bg-warning",
  },
  removed: {
    label: "下架",
    badgeCls: "border-danger/30 bg-muted/70 text-danger",
    rowCls: "border-l-2 border-l-danger/60 bg-danger/[0.03] hover:bg-danger/[0.06]",
    dotCls: "bg-danger/70",
  },
}

export const KEY_HEALTH_BADGE: Record<string, { label: string; cls: string }> = {
  inverted: { label: "净毛利倒挂", cls: "border-danger/40 bg-danger/10 text-danger" },
  disabled: { label: "密钥失效", cls: "border-danger/40 bg-danger/10 text-danger" },
  thin_margin: { label: "毛利偏薄", cls: "border-warning/40 bg-warning/10 text-warning" },
  arbitrage: { label: "低价机会", cls: "border-success/40 bg-success/10 text-success" },
}
