import {
  Activity,
  CreditCard,
  Flame,
  KeyRound,
  Lock,
  ServerCrash,
  UserPlus,
  Wallet,
} from "lucide-react"
import { cn } from "@/lib/utils"
import type { SecurityCategory, SecuritySeverity } from "@/lib/api-types"

export const WINDOW_OPTIONS = [
  { value: "15m", label: "15 分钟" },
  { value: "1h", label: "1 小时" },
  { value: "6h", label: "6 小时" },
  { value: "24h", label: "24 小时" },
  { value: "7d", label: "7 天" },
  { value: "30d", label: "30 天" },
] as const

export function severityBadgeClass(sev: SecuritySeverity | string) {
  switch (sev) {
    case "critical":
      return "border-danger/45 bg-danger/12 text-danger"
    case "high":
      return "border-danger/35 bg-danger/10 text-danger"
    case "warning":
      return "border-warning/45 bg-warning/12 text-warning"
    default:
      return "border-border bg-muted/40 text-muted-foreground"
  }
}

export function severityTone(sev: SecuritySeverity | string): "danger" | "warning" | "neutral" {
  switch (sev) {
    case "critical":
    case "high":
      return "danger"
    case "warning":
      return "warning"
    default:
      return "neutral"
  }
}

export function severityLabel(sev: SecuritySeverity | string) {
  switch (sev) {
    case "critical":
      return "严重"
    case "high":
      return "高危"
    case "warning":
      return "预警"
    default:
      return "提示"
  }
}

export function cardIcon(cat: SecurityCategory) {
  switch (cat) {
    case "server_anomaly":
      return ServerCrash
    case "ddos_flood":
      return Flame
    case "brute_force":
      return Lock
    case "bulk_register":
      return UserPlus
    case "fund_anomaly":
      return Wallet
    case "payment_anomaly":
      return CreditCard
    case "key_abuse":
      return KeyRound
    default:
      return Activity
  }
}

export function statusBorderClass(status: string, active: boolean) {
  const ring = active ? "ring-2 ring-brand/60" : ""
  if (status === "critical") return cn("border-danger/45 bg-danger/5", ring)
  if (status === "warning") return cn("border-warning/45 bg-warning/5", ring)
  return cn("border-border/75", ring)
}
