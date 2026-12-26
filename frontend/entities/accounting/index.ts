import { shanghaiDate, shanghaiMonth } from "@/lib/date"
import { formatCompactNumber } from "@/lib/format"
import type { OHLaoBusinessAnalysisItem, OHLaoRateMonitorBilling } from "@/lib/api-types"

export { formatCompactNumber }
export { BusinessFinanceMetric } from "./business-finance-metric"

export type AnalysisRangeKey = "today" | "7d" | "month" | "last_month" | "custom"
export type HistoryAnalysisRangeKey = Exclude<AnalysisRangeKey, "today">
export type BillingRangeKey = "today" | "yesterday" | "month" | "last_month" | "total" | "7d" | "30d" | "custom"

export function buildClosureQuery(range: HistoryAnalysisRangeKey, customStart: string, customEnd: string) {
  const params = new URLSearchParams({ include_details: "false" })
  if (range === "7d") {
    params.set("range", "custom")
    params.set("start", shanghaiDate(-7))
    params.set("end", shanghaiDate(-1))
  } else if (range === "month") {
    params.set("range", "month")
    params.set("month", shanghaiMonth())
  } else if (range === "last_month") {
    params.set("range", "last_month")
  } else {
    params.set("range", "custom")
    params.set("start", customStart)
    params.set("end", customEnd)
  }
  return params.toString()
}

export function percentText(value?: number | null) {
  if (value == null || !Number.isFinite(value)) return "—"
  return `${(value * 100).toFixed(1)}%`
}

export function isBusinessCostUnverified(item: OHLaoBusinessAnalysisItem) {
  return item.profit_comparable === false || Boolean(item.cost_disputed) || Boolean(item.cost_coverage_incomplete)
}

export function todayMargin(
  billing: OHLaoRateMonitorBilling | undefined,
  channels: OHLaoBusinessAnalysisItem[] | null | undefined,
) {
  const safeChannels = Array.isArray(channels) ? channels : []
  const count = billing?.unverified_cost_channels ?? safeChannels.filter(isBusinessCostUnverified).length
  const costNotice = count > 0 ? `${count} 个渠道成本未齐` : billing?.profit_verified === false ? "成本未核定" : null
  return { costNotice, profitRate: costNotice ? null : billing?.today_profit_rate ?? null }
}

export function businessProfitTextClass(value: number) {
  if (value < -0.000001) return "text-danger"
  if (value > 0.000001) return "text-success"
  return "text-muted-foreground"
}

export function formatPercent(value: number | null | undefined) {
  if (value == null || Number.isNaN(value)) return "-"
  return `${(value * 100).toFixed(1)}%`
}
