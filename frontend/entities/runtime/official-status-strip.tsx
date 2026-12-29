import { memo } from "react"
import { ExternalLink, Globe2 } from "lucide-react"
import { UiBadge } from "@ai-design-system/react/core"
import { UiSkeleton } from "@ai-design-system/react/primitives"
import { PlatformIcon } from "@/components/ui/platform-badge"
import { cn } from "@/lib/utils"
import type { OHLaoOfficialProviderStatus } from "@/lib/api-types"

type OfficialTone = "success" | "warning" | "danger" | "idle"

function officialStatusTone(status: string): OfficialTone {
  switch (status) {
    case "operational":
      return "success"
    case "degraded":
      return "warning"
    case "major_outage":
      return "danger"
    default:
      return "idle"
  }
}

function officialStatusText(status: string): string {
  switch (status) {
    case "operational":
      return "正常"
    case "degraded":
      return "波动"
    case "major_outage":
      return "故障"
    default:
      return "未知"
  }
}

function localStatusTone(status: string): OfficialTone {
  switch (status) {
    case "healthy":
      return "success"
    case "degraded":
      return "warning"
    case "outage":
      return "danger"
    default:
      return "idle"
  }
}

function localStatusText(status: string, successRate: number, sampleCount: number): string {
  if (sampleCount <= 0 || status === "idle") return "待命"
  const pct = `${successRate.toFixed(1)}%`
  switch (status) {
    case "healthy":
      return `正常 · ${pct}`
    case "degraded":
      return `波动 · ${pct}`
    case "outage":
      return `异常 · ${pct}`
    default:
      return pct
  }
}

function verdictUiTone(verdict: string): "success" | "accent" | "warning" | "danger" | "neutral" {
  switch (verdict) {
    case "both_healthy":
      return "success"
    case "official_issue_routed":
      return "accent"
    case "official_issue_impacted":
      return "warning"
    case "local_degraded":
      return "danger"
    default:
      return "neutral"
  }
}

function dotClass(tone: OfficialTone): string {
  switch (tone) {
    case "success":
      return "bg-success"
    case "warning":
      return "bg-warning"
    case "danger":
      return "bg-danger"
    default:
      return "bg-muted-foreground/50"
  }
}

function textToneClass(tone: OfficialTone): string {
  switch (tone) {
    case "success":
      return "text-success"
    case "warning":
      return "text-warning"
    case "danger":
      return "text-danger"
    default:
      return "text-muted-foreground"
  }
}

export const OfficialStatusStrip = memo(function OfficialStatusStrip({
  items,
  guardActiveVendors = [],
  loading = false,
  compact = false,
}: {
  items?: OHLaoOfficialProviderStatus[] | null
  guardActiveVendors?: string[]
  loading?: boolean
  compact?: boolean
}) {
  const list = items ?? []
  const hasGuard = guardActiveVendors.length > 0 || list.some((i) => i.autopilot_guard_active)

  return (
    <div className="ops-surface ops-panel-radius border p-3 space-y-2.5">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex flex-wrap items-center gap-2">
          <span className="inline-flex items-center gap-1.5 text-xs font-semibold text-foreground">
            <Globe2 className="size-3.5 text-brand" />
            官方状态
          </span>
          <span className="text-xs text-muted-foreground">
            上游官方状态页 vs 本站网关双轨对照（每 60s 同步）
          </span>
          {hasGuard ? (
            <UiBadge variant="dot" tone="warning">
              官方故障防误杀保护已启用
            </UiBadge>
          ) : null}
        </div>
        {loading && list.length === 0 ? (
          <span className="text-xs text-muted-foreground">正在同步官方状态…</span>
        ) : null}
      </div>

      {list.length === 0 ? (
        <div className="grid grid-cols-1 gap-2 md:grid-cols-3" aria-hidden="true">
          {["OpenAI", "Anthropic", "Google (Gemini)"].map((name) => (
            <UiSkeleton
              key={name}
              variant="block"
              height={74}
              delayMs={0}
              minDurationMs={0}
              className="block w-full ops-radius"
            />
          ))}
        </div>
      ) : (
        <div className="grid grid-cols-1 gap-2.5 md:grid-cols-3">
          {list.map((item) => {
            const offTone = officialStatusTone(item.official_status)
            const locTone = localStatusTone(item.local_status)
            const ttftLabel =
              item.avg_ttft_ms > 0
                ? item.avg_ttft_ms >= 1000
                  ? `${(item.avg_ttft_ms / 1000).toFixed(2)}s`
                  : `${item.avg_ttft_ms}ms`
                : "-"
            const tpsLabel = item.avg_tps > 0 ? `${item.avg_tps.toFixed(1)} tok/s` : "-"

            return (
              <div
                key={item.provider}
                title={item.verdict_detail || item.official_description}
                className="space-y-1.5 rounded-[min(var(--ui-radius),8px)] border border-border/65 bg-muted/20 px-3 py-2.5"
              >
                <div className="flex items-center justify-between gap-2">
                  <div className="flex min-w-0 items-center gap-1.5">
                    <PlatformIcon platform={item.provider} className="size-3.5" />
                    <span className="truncate text-xs font-semibold text-foreground">{item.display_name}</span>
                    {item.official_page_url ? (
                      <a
                        href={item.official_page_url}
                        target="_blank"
                        rel="noreferrer"
                        className="text-muted-foreground hover:text-brand"
                        title={`查看 ${item.display_name} 官方状态页`}
                      >
                        <ExternalLink className="size-3" />
                      </a>
                    ) : null}
                  </div>
                  <UiBadge
                    variant="dot"
                    tone={verdictUiTone(item.verdict)}
                    className="shrink-0"
                  >
                    {item.verdict_label}
                  </UiBadge>
                </div>

                <div className="flex flex-wrap items-center justify-between gap-x-2 gap-y-1 ops-text-2xs">
                  <div className="flex flex-wrap items-center gap-x-2.5 gap-y-0.5">
                    <span className="inline-flex items-center gap-1 text-muted-foreground">
                      官方
                      <span className={cn("size-1.5 shrink-0 rounded-full", dotClass(offTone))} />
                      <strong className={cn("font-medium", textToneClass(offTone))}>
                        {officialStatusText(item.official_status)}
                      </strong>
                    </span>
                    <span className="inline-flex items-center gap-1 text-muted-foreground tabular-nums">
                      本站
                      <span className={cn("size-1.5 shrink-0 rounded-full", dotClass(locTone))} />
                      <strong className={cn("font-medium", textToneClass(locTone))}>
                        {localStatusText(item.local_status, item.local_success_rate, item.sample_count)}
                      </strong>
                    </span>
                  </div>
                  {!compact ? (
                    <span className="shrink-0 font-mono text-muted-foreground tabular-nums">
                      {ttftLabel} · {tpsLabel}
                    </span>
                  ) : null}
                </div>
              </div>
            )
          })}
        </div>
      )}
    </div>
  )
})
