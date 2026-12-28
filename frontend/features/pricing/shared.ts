import type { OHLaoRealChannelPricingSummary } from "@/lib/api-types"

export function formatDriftPct(drift?: number | null): string {
  if (drift == null || !Number.isFinite(drift)) return "—"
  const sign = drift > 0 ? "+" : ""
  return `${sign}${drift.toFixed(1)}%`
}

export function compactRatio(val?: number | null): string {
  if (val == null || !Number.isFinite(val)) return "—"
  const digits = val > 0 && val < 0.01 ? 4 : 3
  return Number(val.toFixed(digits)).toString()
}

export function statusMeta(status: OHLaoRealChannelPricingSummary["health_status"]): {
  label: string
  tone: "danger" | "warning" | "success" | "neutral"
  dot: string
  badge: string
  cardBorder: string
  sparkColor: string
} {
  switch (status) {
    case "abnormal":
      return {
        label: "异常",
        tone: "danger",
        dot: "bg-danger",
        badge: "border-[var(--ops-status-danger-border)] bg-[var(--ops-status-danger-bg)] text-[var(--ops-status-danger-fg)]",
        cardBorder: "border-danger/45",
        sparkColor: "var(--danger)",
      }
    case "fluctuating":
      return {
        label: "有波动",
        tone: "warning",
        dot: "bg-warning",
        badge: "border-[var(--ops-status-warning-border)] bg-[var(--ops-status-warning-bg)] text-[var(--ops-status-warning-fg)]",
        cardBorder: "border-warning/40",
        sparkColor: "var(--warning)",
      }
    case "healthy":
      return {
        label: "稳定",
        tone: "success",
        dot: "bg-success",
        badge: "border-[var(--ops-status-success-border)] bg-[var(--ops-status-success-bg)] text-[var(--ops-status-success-fg)]",
        cardBorder: "border-border/80",
        sparkColor: "var(--success)",
      }
    default:
      return {
        label: "无样本",
        tone: "neutral",
        dot: "bg-muted-foreground/50",
        badge: "border-border bg-muted/40 text-muted-foreground",
        cardBorder: "border-border/70",
        sparkColor: "var(--muted-foreground)",
      }
  }
}

export function feedTagTone(kind: string): "danger" | "success" | "neutral" {
  if (kind === "rate_up") return "danger"
  if (kind === "rate_down") return "success"
  return "neutral"
}

export function channelMonogram(name: string) {
  const ch = (name.trim()[0] || "U").toUpperCase()
  const palette = [
    "from-brand/20 to-brand/5 text-brand border-brand/30",
    "from-success/20 to-success/5 text-success border-success/30",
    "from-warning/20 to-warning/5 text-warning border-warning/30",
    "from-primary/20 to-primary/5 text-primary border-primary/30",
  ]
  let hash = 0
  for (let i = 0; i < name.length; i += 1) {
    hash = (hash * 31 + name.charCodeAt(i)) >>> 0
  }
  return { letter: ch, cls: palette[hash % palette.length] }
}
