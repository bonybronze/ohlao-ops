import type {
  ChannelSubscriptionUsage,
  ChannelSubscriptionUsageInfo,
  ChannelSubscriptionUsageWindow,
} from "@/lib/api-types"

export function normalizeUsageWindow(value: unknown): ChannelSubscriptionUsageWindow | null {
  if (!value || typeof value !== "object") return null
  const raw = value as Record<string, unknown>
  const limit = Number(raw.limit_usd)
  if (!Number.isFinite(limit) || limit <= 0) return null
  const used = Number(raw.used_usd) || 0
  const usedPct = Math.max(0, Math.min(100, Number(raw.used_percent) || 0))
  const remainingPct = Math.max(0, Math.min(100, Number(raw.remaining_percent) || (100 - usedPct)))
  return {
    limit_usd: limit,
    used_usd: used,
    remaining_usd: Math.max(0, Number(raw.remaining_usd) || 0),
    remaining_percent: remainingPct,
    used_percent: usedPct,
    window_start: raw.window_start == null ? null : String(raw.window_start),
    resets_at: raw.resets_at == null ? null : String(raw.resets_at),
    resets_in_seconds: Number(raw.resets_in_seconds) || 0,
  }
}

export function normalizeSubscriptionUsageInfo(value: unknown): ChannelSubscriptionUsageInfo {
  const wrapped = value && typeof value === "object" && "data" in value
    ? (value as { data?: unknown }).data
    : value
  const root = wrapped && typeof wrapped === "object" ? wrapped as Record<string, unknown> : {}
  const items = Array.isArray(root.items) ? root.items : []
  return {
    items: items.map((item) => {
      const raw = item && typeof item === "object" ? item as Record<string, unknown> : {}
      return {
        id: Number(raw.id) || 0,
        group_id: Number(raw.group_id) || 0,
        group_name: String(raw.group_name ?? ""),
        status: String(raw.status ?? ""),
        starts_at: raw.starts_at == null ? null : String(raw.starts_at),
        expires_at: raw.expires_at == null ? null : String(raw.expires_at),
        expires_in_days: Number(raw.expires_in_days) || 0,
        daily: normalizeUsageWindow(raw.daily),
        weekly: normalizeUsageWindow(raw.weekly),
        monthly: normalizeUsageWindow(raw.monthly),
      }
    }).filter((item) => item.id > 0),
  }
}

export function usageWindowItems(item: ChannelSubscriptionUsage) {
  return [
    { key: "daily", label: "今日", value: item.daily },
    { key: "weekly", label: "本周", value: item.weekly },
    { key: "monthly", label: "本月", value: item.monthly },
  ].filter(
    (entry): entry is { key: string; label: string; value: ChannelSubscriptionUsageWindow } =>
      !!entry.value && entry.value.limit_usd > 0,
  )
}

export function subscriptionStatusLabel(status: string) {
  const map: Record<string, string> = {
    active: "生效中",
    expired: "已过期",
    revoked: "已撤销",
    disabled: "已停用",
  }
  return map[status] ?? (status || "未知")
}
