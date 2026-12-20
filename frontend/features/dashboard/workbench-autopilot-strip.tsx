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
      className="ops-surface grid grid-cols-1 gap-2.5 rounded-[var(--ui-panel-radius)] border px-4 py-2.5 xl:grid-cols-[minmax(0,1fr)_auto] xl:items-center"
    >
      <div className="flex flex-wrap items-center gap-x-4 gap-y-2 text-xs">
        {/* 官方状态快报 */}
        <Link
          to="/status"
          className="group flex flex-wrap items-center gap-2 rounded-[var(--ui-radius)] py-0.5 transition-colors hover:text-foreground"
        >
          <span className="inline-flex items-center gap-1.5 font-medium text-foreground">
            <Globe2 className="size-3.5 text-muted-foreground" />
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
            <Badge variant="outline" className="h-5 rounded-[var(--ui-radius)] border-warning/40 bg-warning/10 px-1.5 text-xs text-warning">
              防误杀保护中
            </Badge>
          ) : null}
        </Link>

        <span className="hidden h-4 w-px bg-border/75 sm:inline-block" aria-hidden="true" />

        {/* 智能调控与密钥池意图直达态势 */}
        <div className="flex flex-wrap items-center gap-2.5">
          <span className="inline-flex items-center gap-1.5 font-medium text-foreground">
            <Bot className="size-3.5 text-muted-foreground" />
            智能调控
          </span>
          {autopilot.loading && !autopilot.data ? (
            <span className="text-xs text-muted-foreground">读取中…</span>
          ) : (
            <Badge
              variant="outline"
              className={cn(
                "h-5 px-1.5 text-xs",
                apPolicy?.enabled ? "border-brand/30 bg-brand/8 text-brand" : "text-muted-foreground",
              )}
            >
              {autopilotModeText(apPolicy?.mode, apPolicy?.enabled)}
            </Badge>
          )}
          <Link
            to={p0Count > 0 ? "/autopilot?tab=pending&severity=p0" : "/autopilot"}
            className="inline-flex items-center gap-1 rounded-[var(--ui-radius)] px-1.5 py-0.5 text-muted-foreground transition-colors hover:bg-muted/60 hover:text-foreground tabular-nums"
            title={p0Count > 0 ? "直达 P0 紧急止损待办" : "前往智能调控变动待办箱"}
          >
            {pendingCount > 0 ? (
              <ShieldAlert className={cn("size-3.5", p0Count > 0 ? "text-danger" : "text-warning")} />
            ) : (
              <ShieldCheck className="size-3.5 text-muted-foreground/75" />
            )}
            <span>
              待办{" "}
              <strong className={cn("font-mono", p0Count > 0 ? "text-danger" : pendingCount > 0 ? "text-warning" : "text-foreground")}>
                {pendingCount}
              </strong>
              {p0Count > 0 ? `（含 ${p0Count} P0）` : ""}
            </span>
          </Link>
          <Link
            to="/autopilot?tab=audit"
            className="rounded-[var(--ui-radius)] px-1.5 py-0.5 text-muted-foreground transition-colors hover:bg-muted/60 hover:text-foreground tabular-nums"
            title="查看最近 24 小时自动止损审计与一键回滚"
          >
            24h 自动止损 <strong className="font-mono text-foreground">{autoApplied24h}</strong>
          </Link>
          {hubSummary ? (
            <span className="inline-flex flex-wrap items-center gap-1.5 text-muted-foreground tabular-nums">
              <Link
                to="/channels/key-hub"
                className="rounded-[var(--ui-radius)] px-1 py-0.5 transition-colors hover:bg-muted/60 hover:text-foreground"
              >
                密钥池 {hubSummary.total_keys}
              </Link>
              {invalidKeys > 0 ? (
                <Link
                  to="/channels/key-hub?filter=invalid"
                  className="inline-flex items-center rounded-[var(--ui-radius)] bg-danger/10 px-1.5 py-0.5 font-medium text-danger transition-colors hover:bg-danger/18"
                  title="直达已删/失效密钥清理视图"
                >
                  失效 {invalidKeys}
                </Link>
              ) : null}
              {arbitrageKeys > 0 ? (
                <Link
                  to="/channels/key-hub?filter=arbitrage"
                  className="inline-flex items-center rounded-[var(--ui-radius)] bg-success/10 px-1.5 py-0.5 font-medium text-success transition-colors hover:bg-success/18"
                  title="直达低价未接入替补机会池"
                >
                  低价 {arbitrageKeys}
                </Link>
              ) : null}
            </span>
          ) : null}
        </div>
      </div>

      <div className="flex shrink-0 flex-wrap items-center justify-end gap-1">
        <Button asChild variant="ghost" size="sm" className="h-7 gap-1 rounded-[var(--ui-radius)] px-2 text-xs text-muted-foreground hover:text-foreground">
          <Link to="/channels/key-hub">
            <Database className="size-3.5" />
            全网密钥池
          </Link>
        </Button>
        <Button
          asChild
          variant={pendingCount > 0 ? "default" : "ghost"}
          size="sm"
          className={cn(
            "h-7 gap-1 rounded-[var(--ui-radius)] px-2.5 text-xs",
            pendingCount === 0 && "text-foreground hover:bg-muted/75",
          )}
        >
          <Link to={p0Count > 0 ? "/autopilot?tab=pending&severity=p0" : "/autopilot"}>
            <span>
              {p0Count > 0
                ? `处理 P0 止损 (${p0Count})`
                : pendingCount > 0
                  ? `处理待办 (${pendingCount})`
                  : "智能调控"}
            </span>
            <ArrowRight className="size-3.5" />
          </Link>
        </Button>
      </div>
    </section>
  )
})
