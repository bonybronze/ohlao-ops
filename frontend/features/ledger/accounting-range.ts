export type AnalysisRangeKey = "today" | "7d" | "month" | "last_month" | "custom"
export type HistoryAnalysisRangeKey = Exclude<AnalysisRangeKey, "today">

export function shanghaiDate(offsetDays = 0) {
  const d = new Date()
  d.setDate(d.getDate() + offsetDays)
  return d.toLocaleDateString("en-CA", { timeZone: "Asia/Shanghai" })
}

export function shanghaiMonth() {
  return shanghaiDate(0).slice(0, 7)
}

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
