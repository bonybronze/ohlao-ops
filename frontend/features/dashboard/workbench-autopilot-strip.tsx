"use client"

import { memo } from "react"
import { Link } from "react-router-dom"
import { ArrowRight, Bot, Database, Globe2, ShieldAlert, ShieldCheck } from "lucide-react"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import {
  useOHLaoAutopilotOverview,
  useOHLaoKeyHubOverview,
  useOHLaoOfficialTelemetry,
} from "@/lib/queries"
import { cn } from "@/lib/utils"

function vendorDotClass(status?: string) {
  switch (status) {
    case "major_outage":
      return "bg-danger"
    case "degraded":
      return "bg-warning"
    case "operational":
      return "bg-success"
    default:
      return "bg-muted-foreground/45"
  }
}

function vendorStatusText(status?: string) {
  switch (status) {
    case "major_outage":
      return "故障"
    case "degraded":
      return "波动"
    case "operational":
      return "正常"
    default:
      return "待检"
  }
}

function autopilotModeText(mode?: string, enabled?: boolean) {
  if (!enabled) return "已暂停"
  if (mode === "autopilot") return "T1 止损+补位"
  if (mode === "stop_loss") return "T0 自动止损"
  return "演练建议"
}

export const WorkbenchAutopilotStrip = memo(function WorkbenchAutopilotStrip({
  enabled,
}: {
  enabled: boolean
}) {
  const official = useOHLaoOfficialTelemetry("1h", enabled)
  const autopilot = useOHLaoAutopilotOverview(enabled)
  const keyHub = useOHLaoKeyHubOverview(enabled)

  if (!enabled) return null

  const vendors = official.data?.official_status ?? []
  const guardVendors = official.data?.guard_active_vendors ?? []
  const apSummary = autopilot.data?.summary
  const apPolicy = autopilot.data?.policy
  const hubSummary = keyHub.data?.summary
  const pendingCount = apSummary?.pending_action_count ?? 0
  const p0Count = apSummary?.p0_pending_count ?? 0
  const autoApplied24h = apSummary?.auto_applied_24h ?? 0
  const invalidKeys = hubSummary?.invalid_keys ?? 0
  const arbitrageKeys = hubSummary?.arbitrage_keys ?? 0

  return (
    <section
      aria-label="智能调控与官方状态快览"
      className="ops-surface grid grid-cols-1 gap-2.5 rounded-[var(--ui-panel-radius)] border px-3.5 py-2.5 xl:grid-cols-[minmax(0,1fr)_auto] xl:items-center"
    >
      <div className="flex flex-wrap items-center gap-x-4 gap-y-2 text-xs">
        {/* 官方状态快报 */}
        <Link
          to="/status"
          className="group flex flex-wrap items-center gap-2 rounded-[var(--ui-radius)] py-0.5 transition-colors hover:text-foreground"
        >
          <span className="inline-flex items-center gap-1.5 font-medium text-foreground">
            <Globe2 className="size-3.5 text-brand" />
            官方状态
          </span>
          {vendors.length > 0 ? (
            <span className="flex flex-wrap items-center gap-2">
              {vendors.map((v) => (
                <span
                  key={v.provider}
                  className="inline-flex items-center gap-1 text-[0.75rem] text-muted-foreground"
                  title={v.verdict_detail || v.official_description || v.display_name}
                >
                  <span
                    className={cn(
                      "size-1.5 rounded-full",
                      vendorDotClass(v.official_status),
                      v.official_status === "major_outage" && "ops-dot-breathe",
                    )}
                  />
                  <span className="font-medium text-foreground/90">{v.display_name}</span>
                  <span
                    className={cn(
                      v.official_status === "major_outage"
                        ? "font-medium text-danger"
                        : v.official_status === "degraded"
                          ? "font-medium text-warning"
                          : "text-muted-foreground",
                    )}
                  >
                    {vendorStatusText(v.official_status)}
                  </span>
                </span>
              ))}
            </span>
          ) : (
            <span className="text-muted-foreground">{official.loading ? "检测中…" : "暂无官方遥测"}</span>
          )}
          {guardVendors.length > 0 ? (
            <Badge variant="outline" className="h-5 rounded-[var(--ui-radius)] border-warning/40 bg-warning/10 px-1.5 text-[11px] text-warning">
              防误杀保护中
            </Badge>
          ) : null}
        </Link>

        <span className="hidden h-4 w-px bg-border/75 sm:inline-block" aria-hidden="true" />

        {/* 智能调控与密钥池态势 */}
        <div className="flex flex-wrap items-center gap-2.5">
          <span className="inline-flex items-center gap-1.5 font-medium text-foreground">
            <Bot className="size-3.5 text-brand" />
            智能调控
          </span>
          <Badge
            variant="outline"
            className={cn(
              "h-5 rounded-[var(--ui-radius)] px-1.5 text-[11px]",
              apPolicy?.enabled ? "border-brand/35 bg-brand/8 text-brand" : "text-muted-foreground",
            )}
          >
            {autopilot.loading && !autopilot.data ? "读取中…" : autopilotModeText(apPolicy?.mode, apPolicy?.enabled)}
          </Badge>
          <span className="inline-flex items-center gap-1 text-muted-foreground tabular-nums">
            {pendingCount > 0 ? (
              <ShieldAlert className={cn("size-3.5", p0Count > 0 ? "text-danger" : "text-warning")} />
            ) : (
              <ShieldCheck className="size-3.5 text-success" />
            )}
            <span>
              待办{" "}
              <strong className={cn("font-mono", p0Count > 0 ? "text-danger" : pendingCount > 0 ? "text-warning" : "text-foreground")}>
                {pendingCount}
              </strong>
              {p0Count > 0 ? `（含 ${p0Count} P0）` : ""}
            </span>
          </span>
          <span className="text-muted-foreground tabular-nums">
            24h 自动止损 <strong className="font-mono text-foreground">{autoApplied24h}</strong>
          </span>
          {hubSummary ? (
            <span className="text-muted-foreground tabular-nums">
              密钥池 {hubSummary.total_keys}
              {invalidKeys > 0 ? <span className="ml-1 font-medium text-danger">· 失效 {invalidKeys}</span> : null}
              {arbitrageKeys > 0 ? <span className="ml-1 font-medium text-success">· 低价 {arbitrageKeys}</span> : null}
            </span>
          ) : null}
        </div>
      </div>

      <div className="flex shrink-0 flex-wrap items-center justify-end gap-1.5">
        <Button asChild variant="outline" size="sm" className="h-7 gap-1 rounded-[var(--ui-radius)] px-2.5 text-xs">
          <Link to="/channels/key-hub">
            <Database className="size-3.5" />
            全网密钥池
          </Link>
        </Button>
        <Button
          asChild
          variant={pendingCount > 0 ? "default" : "outline"}
          size="sm"
          className="h-7 gap-1 rounded-[var(--ui-radius)] px-2.5 text-xs"
        >
          <Link to="/autopilot">
            <span>{pendingCount > 0 ? `处理待办 (${pendingCount})` : "智能调控"}</span>
            <ArrowRight className="size-3.5" />
          </Link>
        </Button>
      </div>
    </section>
  )
})
