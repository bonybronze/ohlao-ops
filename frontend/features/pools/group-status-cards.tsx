import { memo, useCallback, useEffect, useMemo, useState } from "react"
import { Activity, ChevronRight, Layers } from "lucide-react"
import { UiBadge } from "@ai-design-system/react/core"
import { UiSkeleton } from "@ai-design-system/react/primitives"
import { Card, CardContent } from "@/components/ui/card"
import { PlatformBadge } from "@/components/ui/platform-badge"
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog"
import { SearchInput } from "@/components/ui/search-input"
import { Segmented } from "@/components/ui/segmented"
import { cn, safeStorageGet, safeStorageSet } from "@/lib/utils"
import type {
  OHLaoGroupStatusItem,
  OHLaoGroupStatusTimelinePoint,
  OHLaoSchedulerGroup,
  OHLaoVerificationFingerprint,
} from "@/lib/api-types"
import {
  FingerprintBadge,
  GroupHeartbeatChart,
} from "@/features/pools/official-telemetry-widgets"
import {
  accountChannelLabel,
  formatCompactNumber,
  formatMs,
  formatPercent,
  formatRateMultiplier,
  hasMonitorStatusSample,
  isMonitorStatusRowEnabled,
  toneDotClass,
  toneTextClass,
  toneUiTone,
  type AccountGroupStatus,
  type StatusFilter,
  type StatusTone,
} from "@/features/pools/shared"
import { ErrorIgnoreChips } from "@/entities/runtime/error-ignore-chips"
import type { IgnoredErrorClassKey } from "@/lib/error-ignore-filter"
import { StatusOverviewMetric } from "@/features/pools/pool-cards"

export type GroupStatusWindow = "1h" | "6h" | "24h"
type SortMode = "attention" | "platform"
type TimelineDisplayMode = "bars" | "tps" | "ttft"

const WINDOW_OPTIONS: Array<{ key: GroupStatusWindow; label: string; startLabel: string }> = [
  { key: "1h", label: "1小时", startLabel: "1小时前" },
  { key: "6h", label: "6小时", startLabel: "6小时前" },
  { key: "24h", label: "24小时", startLabel: "24小时前" },
]

interface MergedGroupCardModel {
  key: string
  groupId?: number
  name: string
  platform: string
  rateMultiplier?: number
  availableAccounts: number
  totalAccounts: number
  availableBalanceUSD?: number | null
  balanceChannelCount?: number
  lowBalanceChannelCount?: number
  avgQuotaRemainingPct?: number | null
  requests: number
  errors: number
  errorRate: number
  hasTraffic: boolean
  p90TTFTMs: number | null
  avgTPS: number | null
  tone: StatusTone
  statusLabel: string
  timeline: OHLaoGroupStatusTimelinePoint[]
  fingerprint?: OHLaoVerificationFingerprint | null
  detailGroup?: AccountGroupStatus
}

function platformOrder(platform?: string, name?: string) {
  const p = `${platform ?? ""} ${name ?? ""}`.toLowerCase()
  if (p.includes("openai") || p.includes("gpt") || p.includes("codex")) return 0
  if (p.includes("anthropic") || p.includes("claude") || p.includes("kiro")) return 1
  if (p.includes("gemini") || p.includes("google") || p.includes("antigravity")) return 2
  if (p.includes("grok") || p.includes("xai")) return 3
  return 4
}

function platformLabel(platform?: string) {
  switch ((platform ?? "").toLowerCase()) {
    case "openai":
      return "OpenAI"
    case "anthropic":
      return "Claude"
    case "gemini":
      return "Gemini"
    case "antigravity":
      return "Antigravity"
    default:
      return platform ? platform.toUpperCase() : "通用"
  }
}

function toneFromBackendStatus(
  status: string,
  totalAccounts: number,
  availableAccounts: number,
  requests: number,
  errorRate: number,
): { tone: StatusTone; label: string } {
  if (totalAccounts > 0 && availableAccounts === 0) {
    return { tone: "danger", label: "无可用号" }
  }
  switch (status) {
    case "unavailable":
      return { tone: "danger", label: "异常" }
    case "degraded":
      return { tone: "warning", label: "波动" }
    case "operational":
      return { tone: "success", label: "正常" }
    default:
      if (requests > 0) {
        if (errorRate >= 20) return { tone: "danger", label: "异常" }
        if (errorRate >= 5) return { tone: "warning", label: "波动" }
        return { tone: "success", label: "正常" }
      }
      return { tone: "idle", label: availableAccounts > 0 ? "待命" : "无账号" }
  }
}

function barColorClass(status: string) {
  switch (status) {
    case "operational":
      return "bg-success/85 hover:bg-success"
    case "degraded":
      return "bg-warning/85 hover:bg-warning"
    case "unavailable":
      return "bg-danger/85 hover:bg-danger"
    default:
      return "bg-muted-foreground/20 hover:bg-muted-foreground/35"
  }
}

const ISO_HHMM_CACHE = new Map<string, string>()

function pad2(value: number) {
  return value < 10 ? `0${value}` : String(value)
}

function formatISOHHMM(iso?: string) {
  if (!iso) return ""
  const cached = ISO_HHMM_CACHE.get(iso)
  if (cached !== undefined) return cached
  const d = new Date(iso)
  const formatted = Number.isNaN(d.getTime()) ? "" : `${pad2(d.getHours())}:${pad2(d.getMinutes())}`
  if (ISO_HHMM_CACHE.size >= 512) ISO_HHMM_CACHE.clear()
  ISO_HHMM_CACHE.set(iso, formatted)
  return formatted
}

function formatBucketRange(point: OHLaoGroupStatusTimelinePoint) {
  const s = formatISOHHMM(point.bucket_start)
  const e = formatISOHHMM(point.checked_at)
  if (s && e) return `${s}-${e}`
  return e || s || "时段"
}

export function GroupStatusCards({
  apiStatuses,
  groupRows,
  catalogGroups = [],
  fingerprintsByGroup,
  windowKey,
  onWindowChange,
  ignoredErrors,
  onToggleIgnoredError,
  onResetIgnoredErrors,
  loading,
}: {
  apiStatuses: OHLaoGroupStatusItem[]
  groupRows: AccountGroupStatus[]
  catalogGroups?: OHLaoSchedulerGroup[]
  fingerprintsByGroup?: Record<string, OHLaoVerificationFingerprint>
  windowKey: GroupStatusWindow
  onWindowChange: (next: GroupStatusWindow) => void
  ignoredErrors?: IgnoredErrorClassKey[]
  onToggleIgnoredError?: (key: IgnoredErrorClassKey) => void
  onResetIgnoredErrors?: () => void
  loading: boolean
}) {
  const [statusFilter, setStatusFilter] = useState<StatusFilter>("all")
  const [sortMode, setSortMode] = useState<SortMode>(() => {
    const raw = safeStorageGet("ohlao_ops_group_status_sort_v1")
    return raw === "attention" || raw === "platform" ? raw : "platform"
  })
  const [timelineMode, setTimelineMode] = useState<TimelineDisplayMode>(() => {
    const raw = safeStorageGet("ohlao_ops_group_status_timeline_v1")
    return raw === "bars" || raw === "tps" || raw === "ttft" ? raw : "bars"
  })
  const [searchQuery, setSearchQuery] = useState("")
  const [selectedGroupName, setSelectedGroupName] = useState<string | null>(null)

  useEffect(() => {
    safeStorageSet("ohlao_ops_group_status_sort_v1", sortMode)
  }, [sortMode])

  useEffect(() => {
    safeStorageSet("ohlao_ops_group_status_timeline_v1", timelineMode)
  }, [timelineMode])

  const cards = useMemo(() => {
    const detailByName = new Map<string, AccountGroupStatus>()
    for (const g of groupRows ?? []) {
      const name = (g.name ?? "").trim()
      if (name) detailByName.set(name, g)
    }
    const platformByName = new Map<string, string>()
    for (const g of catalogGroups ?? []) {
      if (g.name?.trim()) platformByName.set(g.name.trim(), g.platform ?? "")
    }

    const merged: MergedGroupCardModel[] = []
    const seen = new Set<string>()

    for (const apiItem of apiStatuses ?? []) {
      const name = (apiItem.group_name ?? "").trim()
      if (!name) continue
      seen.add(name)
      const detail = detailByName.get(name)
      const totalAccounts = apiItem.total_accounts
      const availableAccounts = apiItem.available_accounts
      const requests = apiItem.monitor_requests ?? detail?.requests ?? 0
      const errors = apiItem.window_errors ?? detail?.errors ?? 0
      const errorRate =
        apiItem.monitor_error_rate != null
          ? apiItem.monitor_error_rate * 100
          : requests > 0
            ? (errors / requests) * 100
            : 0
      const resolved = toneFromBackendStatus(
        apiItem.status,
        totalAccounts,
        availableAccounts,
        requests,
        errorRate,
      )
      const fallbackFp = fingerprintsByGroup?.[String(apiItem.group_id)] ?? null
      const fp = apiItem.fingerprint ?? fallbackFp
      const avgTPS = apiItem.avg_tps ?? (fp && fp.avg_tps > 0 ? fp.avg_tps : null)
      merged.push({
        key: `g:${apiItem.group_id}:${name}`,
        groupId: apiItem.group_id,
        name,
        platform: apiItem.platform || platformByName.get(name) || "",
        rateMultiplier: apiItem.rate_multiplier || detail?.rateMultiplier,
        availableAccounts,
        totalAccounts,
        availableBalanceUSD: apiItem.available_balance_usd,
        balanceChannelCount: apiItem.balance_channel_count,
        lowBalanceChannelCount: apiItem.low_balance_channel_count,
        avgQuotaRemainingPct: apiItem.avg_quota_remaining_pct,
        requests,
        errors,
        errorRate,
        hasTraffic: requests > 0,
        p90TTFTMs: apiItem.p90_ttft_ms ?? detail?.ttftMs ?? null,
        avgTPS,
        tone: resolved.tone,
        statusLabel: resolved.label,
        timeline: apiItem.timeline ?? [],
        fingerprint: fp,
        detailGroup: detail,
      })
    }

    // Fallback: if API statuses are still loading/empty, derive from groupRows
    if (merged.length === 0 && groupRows.length > 0) {
      for (const detail of groupRows) {
        if (seen.has(detail.name)) continue
        merged.push({
          key: detail.id,
          name: detail.name,
          platform: platformByName.get(detail.name) || "",
          rateMultiplier: detail.rateMultiplier,
          availableAccounts: detail.activeRows.length,
          totalAccounts: detail.rows.length,
          requests: detail.requests,
          errors: detail.errors,
          errorRate: detail.errorRate,
          hasTraffic: detail.requests > 0,
          p90TTFTMs: detail.ttftMs ?? null,
          avgTPS: null,
          tone: detail.tone,
          statusLabel: detail.statusLabel,
          timeline: [],
          fingerprint: null,
          detailGroup: detail,
        })
      }
    }

    const tonePriority: Record<StatusTone, number> = {
      danger: 3,
      warning: 2,
      success: 1,
      idle: 0,
    }
    return merged.sort((a, b) => {
      if (sortMode === "attention") {
        return (
          tonePriority[b.tone] - tonePriority[a.tone] ||
          b.requests - a.requests ||
          a.name.localeCompare(b.name)
        )
      }
      const pDiff = platformOrder(a.platform, a.name) - platformOrder(b.platform, b.name)
      if (pDiff !== 0) return pDiff
      const rA = a.rateMultiplier ?? Number.MAX_SAFE_INTEGER
      const rB = b.rateMultiplier ?? Number.MAX_SAFE_INTEGER
      if (rA !== rB) return rA - rB
      return a.name.localeCompare(b.name)
    })
  }, [apiStatuses, catalogGroups, fingerprintsByGroup, groupRows, sortMode])

  const {
    dangerCount,
    warningCount,
    healthyCount,
    idleCount,
    totalAvail,
    totalAcc,
    overallErrRate,
  } = useMemo(() => {
    let danger = 0
    let warning = 0
    let healthy = 0
    let idle = 0
    let avail = 0
    let acc = 0
    let reqs = 0
    let errs = 0
    for (const c of cards) {
      if (c.tone === "danger") danger += 1
      else if (c.tone === "warning") warning += 1
      else if (c.tone === "success") healthy += 1
      else idle += 1
      avail += c.availableAccounts
      acc += c.totalAccounts
      reqs += c.requests
      errs += c.errors
    }
    return {
      dangerCount: danger,
      warningCount: warning,
      healthyCount: healthy,
      idleCount: idle,
      totalAvail: avail,
      totalAcc: acc,
      overallErrRate: reqs > 0 ? (errs / reqs) * 100 : 0,
    }
  }, [cards])

  const normalizedQuery = searchQuery.trim().toLowerCase()
  const filteredCards = useMemo(
    () =>
      cards.filter((card) => {
        const matchFilter =
          statusFilter === "all" ||
          (statusFilter === "attention" && (card.tone === "danger" || card.tone === "warning")) ||
          (statusFilter === "healthy" && card.tone === "success") ||
          (statusFilter === "paused" && card.tone === "idle")
        if (!matchFilter) return false
        if (!normalizedQuery) return true
        if (card.name.toLowerCase().includes(normalizedQuery)) return true
        if (card.platform.toLowerCase().includes(normalizedQuery)) return true
        if (card.detailGroup) {
          return (
            card.detailGroup.rows.some((r) => r.name.toLowerCase().includes(normalizedQuery)) ||
            card.detailGroup.channelGroups.some((ch) => ch.name.toLowerCase().includes(normalizedQuery))
          )
        }
        return false
      }),
    [cards, normalizedQuery, statusFilter],
  )

  const handleOpenDetail = useCallback((groupName: string) => {
    setSelectedGroupName(groupName)
  }, [])

  const windowMeta = WINDOW_OPTIONS.find((w) => w.key === windowKey) ?? WINDOW_OPTIONS[1]
  const selectedCard = selectedGroupName
    ? cards.find((c) => c.name === selectedGroupName) ?? null
    : null

  const totalGroupsCount = cards.length
  const pctBadge = (count: number, cls: string) => (
    <span className={cn("ops-badge-radius px-1.5 py-px font-mono text-[11.5px] font-medium tabular-nums", cls)}>
      {totalGroupsCount > 0 ? `${Math.round((count / totalGroupsCount) * 100)}%` : "0%"}
    </span>
  )
  const availPct = totalAcc > 0 ? Math.round((totalAvail / totalAcc) * 100) : 0

  return (
    <div className="space-y-3">
      <div className="grid grid-cols-2 gap-2.5 md:grid-cols-5">
        <StatusOverviewMetric
          label="异常分组"
          value={String(dangerCount)}
          badge={pctBadge(dangerCount, dangerCount > 0 ? "border border-[var(--ops-status-danger-border)] bg-[var(--ops-status-danger-bg)] text-[var(--ops-status-danger-fg)]" : "border border-[var(--ops-status-success-border)] bg-[var(--ops-status-success-bg)] text-[var(--ops-status-success-fg)]")}
          tone={dangerCount > 0 ? "danger" : "success"}
          active={statusFilter === "attention"}
          title="点击筛选异常/波动分组"
          onClick={() => setStatusFilter((prev) => (prev === "attention" ? "all" : "attention"))}
        />
        <StatusOverviewMetric
          label="需观察/波动"
          value={String(warningCount)}
          badge={pctBadge(warningCount, warningCount > 0 ? "border border-[var(--ops-status-warning-border)] bg-[var(--ops-status-warning-bg)] text-[var(--ops-status-warning-fg)]" : "border border-[var(--ops-status-success-border)] bg-[var(--ops-status-success-bg)] text-[var(--ops-status-success-fg)]")}
          tone={warningCount > 0 ? "warning" : "success"}
          active={statusFilter === "attention"}
          title="点击筛选异常/波动分组"
          onClick={() => setStatusFilter((prev) => (prev === "attention" ? "all" : "attention"))}
        />
        <StatusOverviewMetric
          label="正常分组"
          value={String(healthyCount)}
          badge={pctBadge(healthyCount, "border border-[var(--ops-status-success-border)] bg-[var(--ops-status-success-bg)] text-[var(--ops-status-success-fg)]")}
          tone="success"
          active={statusFilter === "healthy"}
          title="点击筛选正常分组"
          onClick={() => setStatusFilter((prev) => (prev === "healthy" ? "all" : "healthy"))}
        />
        <StatusOverviewMetric
          label="分组可用实例合计"
          value={`${totalAvail}/${totalAcc}`}
          badge={
            <span className="ops-badge-radius bg-muted/65 px-1.5 py-px font-mono text-[11.5px] font-medium text-muted-foreground tabular-nums">
              {availPct}%
            </span>
          }
          tone={totalAvail > 0 ? "brand" : "warning"}
          active={statusFilter === "all"}
          title="点击查看全部分组"
          onClick={() => setStatusFilter("all")}
        />
        <StatusOverviewMetric
          label={`近 ${windowMeta.label}错误率`}
          value={formatPercent(overallErrRate)}
          badge={
            <span className="ops-badge-radius bg-muted/65 px-1.5 py-px font-mono text-[11.5px] font-medium text-muted-foreground">
              {windowMeta.label}
            </span>
          }
          tone={overallErrRate >= 10 ? "danger" : overallErrRate > 1 ? "warning" : "success"}
        />
      </div>

      <div className="ops-surface flex flex-col gap-2 ops-panel-radius border p-2.5 xl:flex-row xl:items-center xl:justify-between">
        <div className="flex flex-wrap items-center gap-2">
          <Segmented
            ariaLabel="分组健康状态筛选"
            value={statusFilter}
            onValueChange={setStatusFilter}
            options={[
              { value: "all", label: "全部", count: cards.length },
              { value: "attention", label: "异常/波动", count: dangerCount + warningCount, alert: true },
              { value: "healthy", label: "正常", count: healthyCount },
              { value: "paused", label: "待命/无号", count: idleCount },
            ]}
          />

          <Segmented
            ariaLabel="统计时段"
            value={windowKey}
            onValueChange={onWindowChange}
            options={WINDOW_OPTIONS.map((opt) => ({ value: opt.key, label: opt.label }))}
          />

          <Segmented
            ariaLabel="分组排序"
            value={sortMode}
            onValueChange={setSortMode}
            options={[
              { value: "platform", label: "按平台" },
              { value: "attention", label: "异常优先" },
            ]}
          />

          <Segmented
            ariaLabel="卡片心电视图"
            value={timelineMode}
            onValueChange={setTimelineMode}
            options={[
              { value: "bars", label: "健康柱" },
              { value: "tps", label: "吐字心电" },
              { value: "ttft", label: "首字心电" },
            ]}
          />
        </div>

        <SearchInput
          value={searchQuery}
          onChange={setSearchQuery}
          className="w-full xl:w-72"
          placeholder="搜索分组、平台、账号或渠道"
        />
      </div>

      {ignoredErrors && onToggleIgnoredError ? (
        <div className="flex flex-wrap items-center justify-between gap-2 px-0.5">
          <ErrorIgnoreChips
            selected={ignoredErrors}
            onToggle={onToggleIgnoredError}
            onReset={onResetIgnoredErrors}
          />
          <span className="text-xs text-muted-foreground">
            可用率与 24 根健康柱实时按过滤口径计算
          </span>
        </div>
      ) : null}

      {loading && cards.length === 0 ? (
        <div className="grid grid-cols-1 gap-3 sm:grid-cols-2 lg:grid-cols-3 2xl:grid-cols-4" aria-hidden="true">
          {Array.from({ length: 8 }).map((_, idx) => (
            <div key={idx} className="ui-skel-card min-h-40 space-y-2.5">
              <UiSkeleton variant="block" width="48%" height={14} delayMs={0} minDurationMs={0} className="block rounded-sm" />
              <UiSkeleton variant="block" width="32%" height={24} delayMs={0} minDurationMs={0} className="block rounded-sm" />
              <UiSkeleton variant="block" width="100%" height={12} delayMs={0} minDurationMs={0} className="block rounded-sm" />
              <UiSkeleton variant="block" width="76%" height={12} delayMs={0} minDurationMs={0} className="block rounded-sm" />
            </div>
          ))}
        </div>
      ) : filteredCards.length === 0 ? (
        <div className="rounded-lg border border-dashed border-border px-4 py-12 text-center text-sm text-muted-foreground">
          当前筛选条件下没有匹配的分组
        </div>
      ) : (
        <div className="grid grid-cols-1 gap-3 sm:grid-cols-2 lg:grid-cols-3 2xl:grid-cols-4">
          {filteredCards.map((card) => (
            <GroupHealthMiniCard
              key={card.key}
              card={card}
              timelineMode={timelineMode}
              windowStartLabel={windowMeta.startLabel}
              onOpenDetail={handleOpenDetail}
            />
          ))}
        </div>
      )}

      <Dialog open={Boolean(selectedCard)} onOpenChange={(open) => !open && setSelectedGroupName(null)}>
        <DialogContent className="max-h-[85vh] overflow-hidden sm:max-w-4xl">
          <DialogHeader>
            <DialogTitle className="flex items-center gap-2">
              {selectedCard ? <span className={cn("size-2.5 rounded-full", toneDotClass(selectedCard.tone))} /> : null}
              <span>{selectedCard?.name}</span>
              {selectedCard?.rateMultiplier != null && selectedCard.rateMultiplier > 0 ? (
                <UiBadge variant="quiet" mono>x{formatRateMultiplier(selectedCard.rateMultiplier)}</UiBadge>
              ) : null}
              {selectedCard ? (
                <UiBadge variant="dot" tone={toneUiTone(selectedCard.tone)}>
                  {selectedCard.statusLabel}
                </UiBadge>
              ) : null}
              {selectedCard?.fingerprint ? <FingerprintBadge fingerprint={selectedCard.fingerprint} /> : null}
            </DialogTitle>
            <DialogDescription>
              {selectedCard
                ? `近 ${windowMeta.label} 请求 ${formatCompactNumber(selectedCard.requests)} · 错误 ${formatCompactNumber(selectedCard.errors)} · 错误率 ${formatPercent(selectedCard.errorRate)} · 可用账号 ${selectedCard.availableAccounts}/${selectedCard.totalAccounts}`
                : ""}
            </DialogDescription>
          </DialogHeader>

          {selectedCard ? (
            <div className="max-h-[62vh] space-y-3 overflow-y-auto pr-1">
              {selectedCard.fingerprint && selectedCard.fingerprint.sample_count > 0 ? (
                <div className="ops-radius border border-border/70 bg-muted/20 p-3 space-y-2">
                  <div className="flex flex-wrap items-center justify-between gap-2 text-xs">
                    <span className="font-semibold text-foreground">协议硬特征被动核验（近 {windowMeta.label} · 零额外探针消耗）</span>
                    <span className="font-mono ops-text-2xs text-muted-foreground tabular-nums">
                      样本 {formatCompactNumber(selectedCard.fingerprint.sample_count)} 笔
                    </span>
                  </div>
                  <div className="grid grid-cols-2 gap-2 sm:grid-cols-4 text-xs">
                    <div className="rounded border border-border/60 bg-background/70 px-2.5 py-1.5">
                      <div className="ops-text-2xs text-muted-foreground">模型一致率</div>
                      <div className={cn("mt-0.5 font-mono font-semibold tabular-nums", selectedCard.fingerprint.verified ? "text-success" : "text-danger")}>
                        {selectedCard.fingerprint.checked_count > 0
                          ? `${selectedCard.fingerprint.model_match_rate.toFixed(1)}%`
                          : "-"}
                      </div>
                    </div>
                    <div className="rounded border border-border/60 bg-background/70 px-2.5 py-1.5">
                      <div className="ops-text-2xs text-muted-foreground">Prompt Cache 命中</div>
                      <div className="mt-0.5 font-mono font-semibold text-foreground tabular-nums">
                        {selectedCard.fingerprint.cache_hit_rate.toFixed(1)}%
                      </div>
                    </div>
                    <div className="rounded border border-border/60 bg-background/70 px-2.5 py-1.5">
                      <div className="ops-text-2xs text-muted-foreground">平均吐字速率</div>
                      <div className="mt-0.5 font-mono font-semibold text-foreground tabular-nums">
                        {selectedCard.fingerprint.avg_tps > 0 ? `${selectedCard.fingerprint.avg_tps.toFixed(1)} tok/s` : "-"}
                      </div>
                    </div>
                    <div className="rounded border border-border/60 bg-background/70 px-2.5 py-1.5">
                      <div className="ops-text-2xs text-muted-foreground">流式完整 / UltraFast</div>
                      <div className="mt-0.5 font-mono font-semibold text-foreground tabular-nums">
                        {selectedCard.fingerprint.stream_complete_rate.toFixed(1)}%
                        {selectedCard.fingerprint.ultrafast_rate > 0 ? ` · ${selectedCard.fingerprint.ultrafast_rate.toFixed(0)}%` : ""}
                      </div>
                    </div>
                  </div>
                  {selectedCard.fingerprint.issues && selectedCard.fingerprint.issues.length > 0 ? (
                    <div className="rounded border border-danger/35 bg-danger/10 px-2.5 py-1 text-xs text-danger">
                      异常项：{selectedCard.fingerprint.issues.join("；")}
                    </div>
                  ) : null}
                </div>
              ) : null}

              {selectedCard.detailGroup && selectedCard.detailGroup.channelGroups.length > 0 ? (
                <div className="flex flex-wrap gap-1.5">
                  {selectedCard.detailGroup.channelGroups.map((channel) => (
                    <UiBadge
                      key={`${selectedCard.key}:${channel.name}`}
                      variant="dot"
                      tone={toneUiTone(channel.tone)}
                      mono
                    >
                      {channel.name} · {channel.rows.length} 路
                    </UiBadge>
                  ))}
                </div>
              ) : null}

              {selectedCard.detailGroup && selectedCard.detailGroup.rows.length > 0 ? (
                <div className="overflow-x-auto rounded-md border border-border">
                  <div className="min-w-[680px]">
                    <div className="grid grid-cols-[minmax(190px,2fr)_78px_minmax(130px,1.2fr)_76px_64px_72px_80px] items-center gap-2 border-b border-border bg-muted/30 px-3 py-1.5 text-xs font-medium text-muted-foreground">
                      <span>账号 / Key</span>
                      <span>状态</span>
                      <span>渠道</span>
                      <span>1h请求</span>
                      <span>1h错误</span>
                      <span>错误率</span>
                      <span>TTFT</span>
                    </div>
                    {selectedCard.detailGroup.rows.map((row) => (
                      <div
                        key={`${selectedCard.key}:${row.id}`}
                        className="grid grid-cols-[minmax(190px,2fr)_78px_minmax(130px,1.2fr)_76px_64px_72px_80px] items-center gap-2 border-b border-border px-3 py-2 text-xs last:border-b-0"
                      >
                        <div className="min-w-0">
                          <p className="truncate font-medium text-foreground">{row.name}</p>
                          <p
                            className={cn("mt-0.5 truncate text-xs", row.errorText ? toneTextClass(row.tone) : "text-muted-foreground")}
                            title={row.errorText || row.subline}
                          >
                            {row.errorText || row.subline}
                          </p>
                        </div>
                        <UiBadge
                          variant="dot"
                          tone={toneUiTone(hasMonitorStatusSample(row) ? row.tone : "idle")}
                        >
                          {hasMonitorStatusSample(row) ? row.statusLabel : isMonitorStatusRowEnabled(row) ? "无调用" : "已暂停"}
                        </UiBadge>
                        <span className="truncate text-muted-foreground" title={row.account ? accountChannelLabel(row.account) : row.sourceLabel}>
                          {row.account ? accountChannelLabel(row.account) : row.sourceLabel}
                        </span>
                        <span className="tabular-nums text-foreground">{formatCompactNumber(row.requests)}</span>
                        <span className={cn("tabular-nums", (row.errors ?? 0) > 0 ? "text-warning" : "text-foreground")}>
                          {formatCompactNumber(row.errors)}
                        </span>
                        <span
                          className={cn(
                            "tabular-nums",
                            (row.errorRate ?? 0) >= 10 ? "text-danger" : (row.errorRate ?? 0) > 1 ? "text-warning" : "text-success",
                          )}
                        >
                          {hasMonitorStatusSample(row) && row.errorRate != null ? formatPercent(row.errorRate) : "-"}
                        </span>
                        <span className="tabular-nums text-foreground">{formatMs(row.ttftMs ?? row.latencyMs)}</span>
                      </div>
                    ))}
                  </div>
                </div>
              ) : (
                <div className="rounded-md border border-dashed border-border px-4 py-8 text-center text-xs text-muted-foreground">
                  当前分组下暂无关联账号明细（或未开启对应账号拉取）
                </div>
              )}
            </div>
          ) : null}
        </DialogContent>
      </Dialog>
    </div>
  )
}

const GroupTimelineBars = memo(function GroupTimelineBars({
  timeline,
  windowStartLabel,
}: {
  timeline: OHLaoGroupStatusTimelinePoint[]
  windowStartLabel: string
}) {
  const [hoveredIdx, setHoveredIdx] = useState<number | null>(null)
  const hoveredPoint = hoveredIdx != null ? timeline[hoveredIdx] ?? null : null

  return (
    <div
      className="space-y-1"
      onMouseLeave={() => setHoveredIdx(null)}
    >
      <div className="flex h-5 items-stretch gap-[3px]">
        {timeline.length > 0 ? (
          timeline.map((pt, idx) => {
            const reqs = pt.requests ?? 0
            const errs = pt.errors ?? 0
            const errRatePct = pt.error_rate != null ? `${(pt.error_rate * 100).toFixed(1)}%` : "-"
            const tip = `${formatBucketRange(pt)} · 请求 ${reqs} · 错误 ${errs} (${errRatePct})${pt.p90_ttft_ms != null ? ` · P90 ${pt.p90_ttft_ms}ms` : ""}`
            return (
              <div
                key={idx}
                title={tip}
                onMouseEnter={() => setHoveredIdx(idx)}
                className={cn(
                  "flex-1 rounded-[2px] transition-transform duration-[var(--ops-dur-instant)]",
                  barColorClass(pt.status),
                  hoveredIdx === idx && "scale-y-110 ring-1 ring-foreground/40",
                )}
              />
            )
          })
        ) : (
          Array.from({ length: 20 }).map((_, idx) => (
            <div key={idx} className="flex-1 rounded-[2px] bg-muted-foreground/15" />
          ))
        )}
      </div>
      <div className="flex h-4 items-center justify-between text-xs text-muted-foreground">
        {hoveredPoint ? (
          <span className="truncate font-mono text-foreground">
            {formatBucketRange(hoveredPoint)} · {hoveredPoint.requests ?? 0} req / {hoveredPoint.errors ?? 0} err
            {hoveredPoint.p90_ttft_ms != null ? ` · ${hoveredPoint.p90_ttft_ms}ms` : ""}
          </span>
        ) : (
          <>
            <span>{windowStartLabel}</span>
            <span className="inline-flex items-center gap-1">
              <Activity className="size-2.5 text-muted-foreground/70" />
              现在
            </span>
          </>
        )}
      </div>
    </div>
  )
})

const GroupHealthMiniCard = memo(function GroupHealthMiniCard({
  card,
  timelineMode,
  windowStartLabel,
  onOpenDetail,
}: {
  card: MergedGroupCardModel
  timelineMode: TimelineDisplayMode
  windowStartLabel: string
  onOpenDetail: (groupName: string) => void
}) {
  const availRate = card.hasTraffic ? Math.max(0, 100 - card.errorRate) : null

  return (
    <Card
      className={cn(
        "ops-surface ops-card-motion ops-cv-card group h-full cursor-pointer ops-panel-radius border py-0 transition-colors hover:border-[var(--ops-state-hover-border)]",
        card.tone === "danger"
          ? "border-danger/35"
          : card.tone === "warning"
            ? "border-warning/35"
            : "border-border",
      )}
      onClick={() => onOpenDetail(card.name)}
    >
      <CardContent className="flex h-full flex-col justify-between gap-2.5 p-3">
        <div className="flex items-start justify-between gap-2">
          <div className="min-w-0 flex-1">
            <div className="flex items-center gap-1.5">
              <span className={cn("size-2 shrink-0 rounded-full", toneDotClass(card.tone))} />
              <p className="truncate text-sm font-semibold text-foreground" title={card.name}>
                {card.name}
              </p>
            </div>
            {/* Plain meta line: text + separators only, no capsule tags. */}
            <div className="mt-1.5 flex flex-wrap items-center gap-x-2 gap-y-0.5 text-[0.72rem] text-muted-foreground">
              <PlatformBadge platform={card.platform || platformLabel(card.platform)} compact plain />
              {card.rateMultiplier != null && card.rateMultiplier > 0 ? (
                <>
                  <span aria-hidden="true" className="text-muted-foreground/40">·</span>
                  <span className="font-mono tabular-nums">×{formatRateMultiplier(card.rateMultiplier)}</span>
                </>
              ) : null}
              <span aria-hidden="true" className="text-muted-foreground/40">·</span>
              <span className="inline-flex items-center gap-0.5 font-mono tabular-nums" title="可用账号 / 总账号">
                <Layers className="size-2.5" />
                {card.availableAccounts}/{card.totalAccounts}
              </span>
              {card.availableBalanceUSD != null ? (
                <>
                  <span aria-hidden="true" className="text-muted-foreground/40">·</span>
                  <span
                    className={cn(
                      "font-mono font-medium tabular-nums",
                      (card.lowBalanceChannelCount ?? 0) > 0 ? "text-warning" : "text-success",
                    )}
                    title={`绑定 ${card.balanceChannelCount ?? 0} 个渠道去重可用余额`}
                  >
                    ${card.availableBalanceUSD >= 1000 ? `${(card.availableBalanceUSD / 1000).toFixed(1)}k` : card.availableBalanceUSD.toFixed(2)}
                  </span>
                </>
              ) : null}
              {card.avgQuotaRemainingPct != null ? (
                <>
                  <span aria-hidden="true" className="text-muted-foreground/40">·</span>
                  <span className="font-mono font-medium text-brand tabular-nums">
                    余量 {card.avgQuotaRemainingPct.toFixed(0)}%
                  </span>
                </>
              ) : null}
            </div>
          </div>

          <div className="flex shrink-0 items-center gap-2 pt-0.5">
            {card.fingerprint && card.fingerprint.sample_count > 0 ? (
              <FingerprintBadge fingerprint={card.fingerprint} compact plain />
            ) : null}
            <span className={cn("inline-flex items-center gap-1.5 ops-text-2xs font-medium whitespace-nowrap", toneTextClass(card.tone))}>
              <span className={cn("size-1.5 shrink-0 rounded-full", toneDotClass(card.tone))} />
              {card.statusLabel}
            </span>
            <ChevronRight className="size-3.5 text-muted-foreground/70 transition-[transform,color] group-hover:translate-x-0.5 group-hover:text-foreground" />
          </div>
        </div>

        <div className="grid grid-cols-3 gap-2 border-y border-border/65 py-2 text-xs">
          <div>
            <p className="text-xs text-muted-foreground">请求 / 错</p>
            <p className="font-mono font-semibold text-foreground">
              {formatCompactNumber(card.requests)}
              <span className="text-muted-foreground">/</span>
              <span className={card.errors > 0 ? "text-danger" : "text-muted-foreground"}>
                {formatCompactNumber(card.errors)}
              </span>
            </p>
          </div>
          <div>
            <p className="text-xs text-muted-foreground">可用率</p>
            <p
              className={cn(
                "font-mono font-semibold",
                availRate == null
                  ? "text-muted-foreground"
                  : availRate >= 95
                    ? "text-success"
                    : availRate >= 80
                      ? "text-warning"
                      : "text-danger",
              )}
            >
              {availRate == null ? "-" : formatPercent(availRate)}
            </p>
          </div>
          <div>
            <p className="text-xs text-muted-foreground">
              {timelineMode === "tps" ? "均速 / 首字" : "P90 TTFT / 均速"}
            </p>
            <p
              className={cn(
                "truncate font-mono font-semibold tabular-nums",
                (card.p90TTFTMs ?? 0) > 12_000
                  ? "text-danger"
                  : (card.p90TTFTMs ?? 0) > 6_000
                    ? "text-warning"
                    : "text-foreground",
              )}
              title={`P90 TTFT: ${formatMs(card.p90TTFTMs)}${card.avgTPS ? ` · 平均吐字: ${card.avgTPS.toFixed(1)} tok/s` : ""}`}
            >
              {timelineMode === "tps"
                ? `${card.avgTPS != null && card.avgTPS > 0 ? `${card.avgTPS.toFixed(0)}t/s` : "-"}`
                : formatMs(card.p90TTFTMs)}
              {timelineMode === "tps" && card.p90TTFTMs != null ? (
                <span className="ml-1 ops-text-2xs font-normal text-muted-foreground">
                  {formatMs(card.p90TTFTMs)}
                </span>
              ) : timelineMode !== "tps" && card.avgTPS != null && card.avgTPS > 0 ? (
                <span className="ml-1 ops-text-2xs font-normal text-muted-foreground">
                  {card.avgTPS.toFixed(0)}t/s
                </span>
              ) : null}
            </p>
          </div>
        </div>

        {timelineMode === "bars" ? (
          <GroupTimelineBars timeline={card.timeline} windowStartLabel={windowStartLabel} />
        ) : (
          <GroupHeartbeatChart
            timeline={card.timeline}
            metric={timelineMode}
            tone={card.tone}
            windowStartLabel={windowStartLabel}
          />
        )}
      </CardContent>
    </Card>
  )
})
