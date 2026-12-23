import type {
  ChannelKeyLinkedAccount,
  ChannelKeyUpstreamGroupItem,
  ChannelKeyWorkspaceItem,
  ChannelKeyWorkspaceResponse,
} from "@/lib/api-types"
import { dateTime, decimal } from "@/lib/format"

export type SyncFilter = "all" | "synced" | "unsynced" | "active" | "disabled"
export type DeleteLinkAction = "disable_and_unbind" | "delete_account" | "none"
export type BulkGroupMode = "add" | "remove" | "replace"

export interface BulkRunResult {
  done: number
  total: number
  success: number
  failed: Array<{ label: string; error: string }>
}

export interface BulkGroupConflictItem {
  account: ChannelKeyLinkedAccount
  targetGroupIDs: number[]
  error: string
}

export interface BulkSyncConflictItem {
  item: ChannelKeyWorkspaceItem
  payload: Record<string, unknown>
  error: string
}

export interface KeyFormState {
  name: string
  custom_key: string
  status: "active" | "disabled"
  group: string
  group_id: string
  remain_quota: string
  quota: string
  unlimited_quota: boolean
  expired_time: string
  expires_in_days: string
  expires_at: string
  model_limits_enabled: boolean
  model_limits: string
  allow_ips: string
  ip_whitelist: string
  ip_blacklist: string
  cross_group_retry: boolean
  rate_limit_5h: string
  rate_limit_1d: string
  rate_limit_7d: string
  sync_to_sub2api: boolean
  sub2_name: string
  sub2_platform: string
  sub2_base_url: string
  sub2_group_ids: number[]
  sub2_concurrency: string
  sub2_priority: string
  sub2_rate_multiplier: string
  sub2_notes: string
  sub2_confirm_mixed: boolean
}

export const emptyKeyForm: KeyFormState = {
  name: "",
  custom_key: "",
  status: "active",
  group: "",
  group_id: "",
  remain_quota: "",
  quota: "",
  unlimited_quota: true,
  expired_time: "-1",
  expires_in_days: "",
  expires_at: "",
  model_limits_enabled: false,
  model_limits: "",
  allow_ips: "",
  ip_whitelist: "",
  ip_blacklist: "",
  cross_group_retry: false,
  rate_limit_5h: "",
  rate_limit_1d: "",
  rate_limit_7d: "",
  sync_to_sub2api: true,
  sub2_name: "",
  sub2_platform: "openai",
  sub2_base_url: "",
  sub2_group_ids: [],
  sub2_concurrency: "10",
  sub2_priority: "10",
  sub2_rate_multiplier: "",
  sub2_notes: "",
  sub2_confirm_mixed: false,
}

export const PLATFORM_OPTIONS = [
  { value: "openai", label: "OpenAI" },
  { value: "anthropic", label: "Anthropic (Claude)" },
  { value: "gemini", label: "Gemini" },
  { value: "antigravity", label: "Antigravity" },
]

export function maskDisplayKey(key: ChannelKeyWorkspaceItem) {
  return key.key_masked_view || key.key || "—"
}

export function statusDotMeta(status: string): { label: string; dotCls: string } {
  switch (status) {
    case "active":
      return { label: "启用", dotCls: "bg-success" }
    case "disabled":
    case "inactive":
      return { label: "停用", dotCls: "bg-muted-foreground/45" }
    case "expired":
    case "quota_exhausted":
    case "error":
      return {
        label: status === "expired" ? "已过期" : status === "quota_exhausted" ? "耗尽" : "异常",
        dotCls: "bg-warning",
      }
    default:
      return { label: status || "未知", dotCls: "bg-muted-foreground/45" }
  }
}

export function formatQuotaAndExpiry(item: ChannelKeyWorkspaceItem): string {
  const isUnlimited = item.unlimited_quota || (item.status !== "quota_exhausted" && item.quota <= 0 && item.expired_time === 0)
  const exhausted = !isUnlimited && (item.status === "quota_exhausted" || (item.quota > 0 && item.quota_used >= item.quota) || item.quota <= 0)
  const quotaText = isUnlimited
    ? item.quota_used > 0
      ? `已用 $${decimal(item.quota_used, 2)} / 无限`
      : "无限"
    : exhausted
      ? `$${decimal(item.quota_used, 2)} / $${decimal(item.quota, 2)}（已耗尽）`
      : `$${decimal(item.quota_used, 2)} / $${decimal(item.quota, 2)}`
  const expiryText = item.expires_at
    ? `到期 ${dateTime(item.expires_at)}`
    : item.expired_time > 0
      ? `到期 ${dateTime(new Date(item.expired_time * 1000).toISOString())}`
      : "永不过期"
  return `${quotaText} · ${expiryText}`
}

export function buildUpstreamUpdatePayloadFromItem(
  channelType: string,
  item: ChannelKeyWorkspaceItem,
  status: "active" | "disabled",
): Record<string, unknown> {
  if (channelType === "newapi") {
    return { status }
  }
  return {
    name: item.name,
    status,
    group_id: item.group_id ?? undefined,
    quota: item.quota ?? 0,
    expires_at: item.expires_at ?? "",
    ip_whitelist: item.ip_whitelist ?? [],
    ip_blacklist: item.ip_blacklist ?? [],
    rate_limit_5h: item.rate_limit_5h ?? 0,
    rate_limit_1d: item.rate_limit_1d ?? 0,
    rate_limit_7d: item.rate_limit_7d ?? 0,
  }
}

export function resolveKeyPlatform(item: ChannelKeyWorkspaceItem, groups: ChannelKeyUpstreamGroupItem[]): string {
  const groupName = item.group_name || item.group || ""
  const matched = groups.find(
    (g) => (item.group_id != null && g.id === item.group_id) || (groupName && g.name === groupName),
  )
  return matched?.inferred_platform || "openai"
}

export function defaultForPlatform(ws: ChannelKeyWorkspaceResponse | null, platform: string) {
  const p = platform.trim().toLowerCase()
  const matched = ws?.platform_defaults?.find((item) => item.platform.toLowerCase() === p)
  if (matched) return matched
  const siteBase = (ws?.channel?.site_url ?? "").replace(/\/+$/, "")
  return {
    platform: p || "openai",
    base_url: siteBase,
    proxy_id: null,
    concurrency: 10,
    priority: 10,
  }
}

export function singlePlatformGroupIDs(ws: ChannelKeyWorkspaceResponse | null, platform: string): number[] {
  const p = platform.trim().toLowerCase()
  const matched = (ws?.sub2api_groups ?? []).filter((g) => !p || p === "auto" || g.platform.toLowerCase() === p)
  return matched.length === 1 ? [matched[0].id] : []
}
