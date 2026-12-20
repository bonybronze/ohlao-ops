"use client"

import { useState } from "react"
import { Link } from "react-router-dom"
import { toast } from "sonner"
import { Activity, AlertTriangle, ChevronDown, Clock3, KeyRound, Pencil, RefreshCw, ShieldCheck } from "lucide-react"
import { Button } from "@/components/ui/button"
import { Skeleton } from "@/components/ui/skeleton"
import { Switch } from "@/components/ui/switch"
import { apiFetch } from "@/lib/api"
import type { Channel, OHLaoAdaptiveDispatchSnapshot, OHLaoRateGuardStatus } from "@/lib/api-types"
import { dateTime, relativeTime } from "@/lib/format"
import { useOHLaoAdaptiveDispatch, useOHLaoRateGuardStatus } from "@/lib/queries"
import { cn } from "@/lib/utils"

const states: Record<OHLaoRateGuardStatus["state"], { label: string; tone: string }> = {
  unknown: { label: "等待有效扫描", tone: "text-muted-foreground" },
  healthy: { label: "守护运行中", tone: "text-success" },
  degraded: { label: "降级运行", tone: "text-warning" },
  partial: { label: "等待下轮续跑", tone: "text-warning" },
  failed: { label: "本轮执行失败", tone: "text-danger" },
  stale: { label: "守护状态已过期", tone: "text-warning" },
  disabled: { label: "仅观测", tone: "text-muted-foreground" },
}

const unknownReasonMeta: { key: keyof NonNullable<OHLaoRateGuardStatus["unknown_breakdown"]>; label: string }[] = [
  { key: "channel_disabled", label: "渠道已关监控" },
  { key: "channel_fetch_error", label: "渠道采集失败" },
  { key: "no_channel_match", label: "未匹配渠道" },
  { key: "unmapped_key", label: "Key 未入上游列表" },
  { key: "missing_upstream_ratio", label: "上游缺失倍率" },
]

const unknownReasonLabels: Record<string, string> = {
  channel_disabled: "渠道已关监控",
  channel_fetch_error: "渠道采集失败",
  no_channel_match: "未匹配渠道",
  unmapped_key: "Key 未入上游列表",
  missing_upstream_ratio: "上游缺失倍率",
}

export function RateGuardStatus({
  channels,
  onEditChannel,
  onManageKeys,
  onShowRates,
  enabled = true,
}: {
  channels: Channel[]
  onEditChannel: (channel: Channel) => void
  onManageKeys?: (channel: Channel) => void
  onShowRates: () => void
  enabled?: boolean
}) {
  const query = useOHLaoRateGuardStatus(enabled)
  const adaptiveQuery = useOHLaoAdaptiveDispatch(enabled)
  const [expanded, setExpanded] = useState(false)
  const [showUnknownSamples, setShowUnknownSamples] = useState(false)
  const [savingEmergency, setSavingEmergency] = useState(false)
  const status = query.data
  const state = states[status?.state ?? "unknown"] ?? states.unknown
  const failures = (status?.channels ?? []).filter((channel) => channel.failed)
  const breakdownItems = status?.unknown_breakdown
    ? unknownReasonMeta
        .map((meta) => ({ ...meta, count: status.unknown_breakdown?.[meta.key] ?? 0 }))
        .filter((item) => item.count > 0)
    : []
  const unknownSamples = status?.unknown_samples ?? []
  const emergencyAuto = adaptiveQuery.data?.config?.emergencyAuto ?? false
  const emergencyManual = adaptiveQuery.data?.config?.emergencyManual ?? false

  async function updateEmergency(patch: { emergency_auto?: boolean; emergency_manual?: boolean }) {
    setSavingEmergency(true)
    try {
      const next = await apiFetch<OHLaoAdaptiveDispatchSnapshot>("/ohlao/scheduler/adaptive", {
        method: "PATCH",
        body: JSON.stringify(patch),
      })
      adaptiveQuery.setData?.(next)
      adaptiveQuery.refetch()
      query.refetch()
      toast.success(
        patch.emergency_manual !== undefined
          ? patch.emergency_manual
            ? "已开启手动应急放行"
            : "已关闭手动应急放行"
          : patch.emergency_auto
            ? "已开启无正常来源自动兜底"
            : "已关闭自动兜底",
      )
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "应急放行配置保存失败")
    } finally {
      setSavingEmergency(false)
    }
  }

  return (
    <section aria-label="主实例倍率守护" className="min-w-0 rounded-[var(--ui-panel-radius)] border border-border bg-card text-xs">
      <div className="flex flex-wrap items-center justify-between gap-2 px-4 py-3">
        <div className="flex min-w-0 flex-wrap items-center gap-x-3 gap-y-2">
          <h3 className="inline-flex items-center gap-2 font-semibold"><ShieldCheck className="size-4 text-muted-foreground" />主实例倍率守护</h3>
          <span role="status" className={cn("inline-flex items-center gap-1.5", query.error ? "text-warning" : state.tone)}>
            {status?.state === "healthy" || status?.state === "degraded" ? <Activity className="size-3.5" /> : null}
            {query.error ? "状态刷新失败" : query.loading && !status ? "读取守护状态" : state.label}
          </span>
          {failures.length > 0 || (status?.unknown_relations ?? 0) > 0 || (status?.inverted_accounts ?? 0) > 0 ? (
            <span className="text-warning">
              {[
                failures.length > 0 ? `${failures.length} 个渠道采集异常` : "",
                (status?.unknown_relations ?? 0) > 0 ? `${status?.unknown_relations} 条关系未覆盖` : "",
                (status?.inverted_accounts ?? 0) > 0 ? `${status?.inverted_accounts} 个账号存在倒挂` : "",
              ].filter(Boolean).join(" · ")}
            </span>
          ) : null}
        </div>
        <div className="flex shrink-0 items-center gap-1.5">
          <Button type="button" variant="outline" size="sm" className="h-8 gap-1.5 rounded-[var(--ui-radius)] px-2.5 text-xs" aria-expanded={expanded} aria-controls="rate-guard-details" onClick={() => setExpanded(!expanded)}>
            {expanded ? "收起详情" : "详情与处理"}<ChevronDown className={cn("size-3.5 transition-transform motion-reduce:transition-none", expanded && "rotate-180")} />
          </Button>
          <Button type="button" variant="outline" size="icon" className="size-8 rounded-[var(--ui-radius)]" title="刷新守护状态" aria-label="刷新守护状态" aria-busy={query.fetching} onClick={query.refetch} disabled={query.fetching}>
            <RefreshCw className={cn("size-3.5", query.fetching && "animate-spin motion-reduce:animate-none")} />
          </Button>
        </div>
      </div>
      {query.error ? <p role="alert" className="px-4 pb-3 text-warning">{status ? "刷新失败，以下保留上次快照。" : "暂时无法读取守护状态，请重试。"}</p> : null}
      {query.loading && !status ? <div className="grid grid-cols-3 gap-4 border-t border-border px-4 py-3" aria-hidden="true"><Skeleton className="h-10" /><Skeleton className="h-10" /><Skeleton className="h-10" /></div> : null}
      {status ? (
        <>
          <dl className="grid gap-3 border-t border-border px-4 py-3 sm:grid-cols-3 sm:gap-6">
            <div className="min-w-0">
              <dt className="flex items-center justify-between gap-2 text-muted-foreground">关系覆盖<span className="font-mono text-foreground">{typeof status.coverage_percent === "number" && Number.isFinite(status.coverage_percent) ? `${status.coverage_percent.toFixed(1)}%` : "待采样"}</span></dt>
              <dd className="mt-1.5"><span className="font-mono text-base tabular-nums">{status.covered_relations ?? 0}<span className="text-xs text-muted-foreground"> / {status.total_relations ?? 0}</span></span>
                <div className="mt-1.5 h-1.5 overflow-hidden rounded-full bg-muted" role="progressbar" aria-label="关系覆盖率" aria-valuenow={status.coverage_percent ?? undefined} aria-valuemin={0} aria-valuemax={100}><div className="h-full rounded-full bg-primary" style={{ width: `${status.coverage_percent ?? 0}%` }} /></div>
              </dd>
            </div>
            <div><dt className="text-muted-foreground">暂停待恢复</dt><dd className="mt-1.5 font-mono text-base tabular-nums">{status.recovery_relations ?? 0}<span className="ml-2 font-sans text-xs text-muted-foreground">启用 {status.active_relations ?? 0} · 豁免 {status.exempt_relations ?? 0}</span></dd></div>
            <div><dt className="text-muted-foreground">本轮处理</dt><dd className="mt-1.5 text-sm">移除 <span className="font-mono tabular-nums">{status.paused_groups ?? 0}</span><span className="mx-2 text-muted-foreground">/</span>恢复 <span className="font-mono tabular-nums">{status.recovered_groups ?? 0}</span></dd></div>
          </dl>
          <div className="flex flex-wrap items-center gap-x-4 gap-y-1.5 border-t border-border px-4 py-2 text-muted-foreground">
            <span className="inline-flex items-center gap-1.5" title={dateTime(status.last_run_at)}><Clock3 className="size-3.5" />最近执行 {status.last_run_at ? relativeTime(status.last_run_at) : "尚无记录"}</span>
            {status.next_scheduled_at ? <span>下轮计划 {dateTime(status.next_scheduled_at)}</span> : null}
            <span className="tabular-nums">本轮耗时 {typeof status.duration_ms === "number" && Number.isFinite(status.duration_ms) ? `${(status.duration_ms / 1000).toFixed(1)}s` : "—"}</span>
          </div>
          {status.write_disabled ? (
            <div className="flex flex-wrap items-center justify-between gap-2 px-4 pb-3">
              <p className="text-muted-foreground">
                {status.write_disabled_reason || "当前只采集和比较，不自动移除或恢复账号分组。"}
              </p>
              <Button asChild variant="outline" size="sm" className="h-7 px-2 text-xs">
                <Link to="/autopilot">前往智能调控开启</Link>
              </Button>
            </div>
          ) : null}
          {status.state === "stale" || status.state === "failed" || status.state === "unknown" ? (
            <div className="flex flex-wrap items-center justify-between gap-2 px-4 pb-3">
              <p className="text-muted-foreground">{status.state === "stale" ? "已超过计划执行窗口，请检查调度记录。" : status.state === "failed" ? "本轮未完成，保留最近扫描结果；请检查任务错误。" : "尚无有效扫描，请检查任务是否启用。"}</p>
              <Button asChild variant="outline" size="sm" className="h-7 px-2 text-xs"><Link to="/runtime">查看监控与调度</Link></Button>
            </div>
          ) : null}
          {status.deferred_relations > 0 || status.failed_relations > 0 || status.legacy_deferred_accounts > 0 || status.legacy_failed_accounts > 0 ? (
            <p className="px-4 pb-3 text-warning">{status.deferred_relations} 条关系待续跑，{status.failed_relations} 条失败待重试{status.legacy_deferred_accounts > 0 || status.legacy_failed_accounts > 0 ? `；旧版暂停迁移 ${status.legacy_deferred_accounts} 个待续跑、${status.legacy_failed_accounts} 个失败` : ""}。下轮重新核验后继续处理。</p>
          ) : null}
        </>
      ) : null}
      {expanded ? (
        <div id="rate-guard-details" className="space-y-3 border-t border-border px-4 py-3">
          {failures.length > 0 ? <ul className="divide-y divide-border">
            {failures.map((channel) => {
              const editable = channels.find((item) => item.id === channel.channel_id)
              return <li key={channel.channel_id} className="space-y-2 py-3 first:pt-0 last:pb-0">
                <div className="flex items-center justify-between gap-3">
                  <span className="inline-flex min-w-0 items-center gap-2 break-all font-medium"><AlertTriangle className="size-3.5 shrink-0 text-warning" />{channel.channel_name}</span>
                  {editable ? <Button type="button" variant="outline" size="sm" className="h-7 shrink-0 gap-1.5 px-2 text-xs" onClick={() => onEditChannel(editable)}><Pencil className="size-3" />检查渠道</Button> : <span className="shrink-0 text-muted-foreground">渠道已移除</span>}
                </div>
                <p className="whitespace-pre-wrap break-words text-muted-foreground [overflow-wrap:anywhere]">{channel.error || "该轮没有记录具体原因，下一次扫描后更新。"}</p>
                <div className="flex flex-wrap gap-x-4 gap-y-1 text-muted-foreground">
                  <span title={dateTime(channel.failure_since)}>异常始于 {channel.failure_since ? relativeTime(channel.failure_since) : "尚无记录"}</span>
                  <span title={dateTime(channel.last_success_at)}>最近成功 {channel.last_success_at ? relativeTime(channel.last_success_at) : "尚无记录"}</span>
                </div>
              </li>
            })}
          </ul> : <p className="text-muted-foreground">{status ? "上次扫描没有记录渠道采集异常。" : "尚无守护快照。"}</p>}
          {status && status.unknown_relations > 0 ? (
            <div className="space-y-2 border-t border-border pt-3">
              <div className="flex flex-wrap items-center justify-between gap-2">
                <p className="min-w-0 flex-1 text-muted-foreground">
                  {status.unknown_relations} 条关系缺少完整倍率或渠道匹配，暂不自动恢复。
                  {(status.inverted_accounts ?? 0) > 0 ? ` 当前另检测到 ${status.inverted_accounts} 个存在倒挂的账号。` : ""}
                </p>
                <div className="flex shrink-0 items-center gap-1.5">
                  {unknownSamples.length > 0 ? (
                    <Button
                      type="button"
                      variant="outline"
                      size="sm"
                      className="h-7 px-2 text-xs"
                      aria-expanded={showUnknownSamples}
                      onClick={() => setShowUnknownSamples((prev) => !prev)}
                    >
                      {showUnknownSamples ? "收起明细" : `原因明细 (${unknownSamples.length})`}
                    </Button>
                  ) : null}
                  <Button type="button" variant="outline" size="sm" className="h-7 px-2 text-xs" onClick={onShowRates}>查看倍率明细</Button>
                </div>
              </div>
              {breakdownItems.length > 0 ? (
                <div className="flex flex-wrap gap-1.5">
                  {breakdownItems.map((item) => (
                    <span key={item.key} className="inline-flex items-center gap-1 rounded-[var(--ui-radius)] border border-border bg-muted/40 px-2 py-0.5 text-[0.75rem] text-foreground">
                      <span className="text-muted-foreground">{item.label}</span>
                      <span className="font-mono tabular-nums font-medium">{item.count}</span>
                    </span>
                  ))}
                </div>
              ) : null}
              {showUnknownSamples && unknownSamples.length > 0 ? (
                <ul className="max-h-56 divide-y divide-border overflow-y-auto rounded-[var(--ui-radius)] border border-border bg-background/60 px-3">
                  {unknownSamples.map((sample) => {
                    const editable = sample.channel_id ? channels.find((item) => item.id === sample.channel_id) : undefined
                    return (
                      <li key={`${sample.account_id}-${sample.group_id}`} className="flex flex-wrap items-center justify-between gap-2 py-2 text-[0.75rem]">
                        <div className="min-w-0 flex-1 space-y-0.5">
                          <div className="flex flex-wrap items-center gap-1.5 font-medium">
                            <span className="break-all">{sample.account_name || `#${sample.account_id}`}</span>
                            <span className="text-muted-foreground">/</span>
                            <span className="break-all">{sample.group_name || `#${sample.group_id}`}</span>
                            <span className="rounded border border-border px-1.5 py-0 text-[0.75rem] text-warning">
                              {unknownReasonLabels[sample.reason] ?? sample.reason}
                            </span>
                          </div>
                          <p className="break-words text-muted-foreground [overflow-wrap:anywhere]">
                            {sample.channel_name ? `[${sample.channel_name}] ` : ""}
                            {sample.detail || "未获取有效倍率"}
                          </p>
                        </div>
                        <div className="flex shrink-0 items-center gap-1.5">
                          {sample.reason === "unmapped_key" && editable && onManageKeys ? (
                            <Button type="button" variant="outline" size="sm" className="h-6 shrink-0 gap-1 px-2 text-[0.75rem]" onClick={() => onManageKeys(editable)}>
                              <KeyRound className="size-2.5" />管理渠道 Key
                            </Button>
                          ) : null}
                          {editable ? (
                            <Button type="button" variant="outline" size="sm" className="h-6 shrink-0 gap-1 px-2 text-[0.75rem]" onClick={() => onEditChannel(editable)}>
                              <Pencil className="size-2.5" />检查渠道
                            </Button>
                          ) : null}
                        </div>
                      </li>
                    )
                  })}
                </ul>
              ) : null}
            </div>
          ) : null}
          <div className={cn("flex flex-wrap items-center justify-between gap-3 rounded-[var(--ui-radius)] border px-3 py-2", emergencyManual ? "border-danger/40 bg-danger/5" : "border-border/70 bg-background/60")}>
            <div className="min-w-0">
              <p className="font-medium text-foreground">应急放行倒挂来源</p>
              <p className="mt-0.5 text-[0.75rem] text-muted-foreground">
                {emergencyManual ? "已手动放行倒挂关系以优先保供；建议问题恢复后及时关闭。" : emergencyAuto ? "分组无可用正常来源时自动临时兜底放行。" : "默认拦截倒挂来源，可按需开启应急兜底。"}
              </p>
            </div>
            <div className="flex shrink-0 flex-wrap items-center gap-4">
              <label className="flex items-center gap-1.5 text-[0.75rem] text-muted-foreground">
                <span>自动兜底</span>
                <Switch
                  checked={emergencyAuto}
                  disabled={savingEmergency || adaptiveQuery.loading}
                  onCheckedChange={(checked) => void updateEmergency({ emergency_auto: checked })}
                  aria-label="自动应急放行"
                />
              </label>
              <label className="flex items-center gap-1.5 text-[0.75rem] text-muted-foreground">
                <span>手动放行</span>
                <Switch
                  checked={emergencyManual}
                  disabled={savingEmergency || adaptiveQuery.loading}
                  onCheckedChange={(checked) => void updateEmergency({ emergency_manual: checked })}
                  aria-label="手动应急放行"
                />
              </label>
            </div>
          </div>
          {status ? <div className="flex flex-wrap gap-x-4 gap-y-1 border-t border-border pt-3 text-muted-foreground">
            <span>候选处理 {status.attempted_relations}/{status.candidate_relations}</span>
            <span title={dateTime(status.last_scan_at)}>最近扫描 {status.last_scan_at ? relativeTime(status.last_scan_at) : "尚无记录"}</span>
            <span title={dateTime(status.last_completed_at)}>最近执行完成 {status.last_completed_at ? relativeTime(status.last_completed_at) : "尚无记录"}</span>
            <span title={dateTime(status.last_success_at)}>最近全覆盖正常 {status.last_success_at ? relativeTime(status.last_success_at) : "尚无记录"}</span>
            {status.legacy_candidate_accounts > 0 ? <span>旧版暂停迁移：已处理 {status.legacy_attempted_accounts}/{status.legacy_candidate_accounts} · 待续跑 {status.legacy_deferred_accounts} · 失败 {status.legacy_failed_accounts}</span> : null}
          </div> : null}
        </div>
      ) : null}
    </section>
  )
}
