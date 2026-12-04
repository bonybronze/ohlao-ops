"use client"

import { lazy, Suspense, useEffect, useMemo, useRef, useState } from "react"
import { toast } from "sonner"
import {
  Activity,
  ChevronRight,
  Clock3,
  KeyRound,
  LayoutGrid,
  Layers3,
  List,
  ListChecks,
  RefreshCw,
  Route,
  Search,
  SlidersHorizontal,
  Target,
  X,
} from "lucide-react"
import { apiFetch } from "@/lib/api"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card"
import { Input } from "@/components/ui/input"
import { useConfirm } from "@/components/ui/confirm-dialog"
import { Sub2APIRequiredNotice } from "@/components/monitor/sub2api-required-notice"
import { useOHLaoAdaptiveDispatch, useOHLaoAIAdvisor, useOHLaoSchedulerAccounts, useSystemCapabilities } from "@/lib/queries"
import { useTriggerRefresh } from "@/lib/refresh-context"
import { checkSchedulerGroupAccountsStream } from "@/lib/sync-stream"
import { cn, safeStorageGet, safeStorageSet } from "@/lib/utils"
import { money } from "@/lib/format"
import type {
  OHLaoRateGuardExemptionUpdate,
  OHLaoSchedulerAccount,
  OHLaoSchedulerActiveUpdate,
  OHLaoSchedulerGroup,
  OHLaoSchedulerGroupAccountCheckResult,
  OHLaoSchedulerPriorityUpdate,
  OHLaoSchedulerScheduleUpdate,
} from "@/lib/api-types"
import {
  adaptiveModeLabel,
  adaptiveModeTone,
  DEFAULT_ACCOUNT_PRIORITY_PRESETS,
  formatOptionalNumber,
  groupAccounts,
  isBlockedAccount,
  isCoolingAccount,
  isMainCandidate,
  isReserveCandidate,
  isSlowAccount,
  normalizePriorityPresets,
  percent,
  rate,
  rateGuardScheduleLabel,
  SCHEDULER_VIEW_MODE_KEY,
  updateSchedulerAccountActive,
  updateSchedulerAccountPriority,
  updateSchedulerAccountRateGuardExemption,
  updateSchedulerAccountSchedulable,
  type GroupAccountCheckState,
  type GroupMode,
  type SchedulerTab,
  type ViewMode,
} from "@/features/scheduler/shared"
import {
  AccountCards,
  AccountChecklist,
  AccountTable,
  GroupAccountCheckDialog,
  isGroupAccountCheckResult,
  isGroupAccountCheckSummary,
  SchedulerSkeleton,
  SchedulerStat,
  SectionPoolSummary,
  Segmented,
} from "@/features/scheduler/account-views"

const AdaptiveDispatchPanel = lazy(() =>
  import("@/features/scheduler/adaptive-dispatch-panel").then((m) => ({
    default: m.AdaptiveDispatchPanel,
  })),
)
const AIAdvisorPanel = lazy(() =>
  import("@/features/scheduler/ai-advisor-panel").then((m) => ({
    default: m.AIAdvisorPanel,
  })),
)
const SchedulerStrategyPanel = lazy(() =>
  import("@/features/scheduler/strategy-panel").then((m) => ({
    default: m.SchedulerStrategyPanel,
  })),
)

export default function SchedulerPage() {
  const [input, setInput] = useState("")
  const [query, setQuery] = useState("")
  const [groupMode, setGroupMode] = useState<GroupMode>("group")
  // The list is the operational default: it keeps the V2-style scan density
  // while leaving cards/checklist available for account-level work.
  const [viewMode, setViewMode] = useState<ViewMode>("list")
  const [activeTab, setActiveTab] = useState<SchedulerTab>("groups")
  const [expandedSection, setExpandedSection] = useState<string | null>(null)
  const initializedSection = useRef(false)
  const [manualRefreshing, setManualRefreshing] = useState(false)
  const [prioritySavingID, setPrioritySavingID] = useState<number | null>(null)
  const [activeSavingID, setActiveSavingID] = useState<number | null>(null)
  const [scheduleSavingID, setScheduleSavingID] = useState<number | null>(null)
  const [rateGuardSavingID, setRateGuardSavingID] = useState<number | null>(null)
  const [groupCheck, setGroupCheck] = useState<GroupAccountCheckState>({
    open: false,
    group: null,
    running: false,
    total: 0,
    completed: 0,
    healthy: 0,
    failed: 0,
    results: {},
  })
  const refreshFeedbackTimer = useRef<number | null>(null)
  const groupCheckAbortRef = useRef<AbortController | null>(null)
  const mountedRef = useRef(true)
  const capabilities = useSystemCapabilities()
  const sub2Connected = capabilities.data ? capabilities.data.sub2api_connected : true
  const snapshot = useOHLaoSchedulerAccounts(query, 180, sub2Connected)
  const adaptive = useOHLaoAdaptiveDispatch(sub2Connected && activeTab === "strategy")
  const aiAdvisor = useOHLaoAIAdvisor(sub2Connected && activeTab === "strategy")
  const refresh = useTriggerRefresh()
  const { confirm, dialog } = useConfirm()

  useEffect(() => {
    const stored = safeStorageGet(SCHEDULER_VIEW_MODE_KEY)
    if (stored === "cards" || stored === "list" || stored === "checklist") {
      setViewMode(stored)
    }
  }, [])

  useEffect(() => {
    safeStorageSet(SCHEDULER_VIEW_MODE_KEY, viewMode)
  }, [viewMode])

  const items = snapshot.data?.items ?? []
  const strategy = snapshot.data?.strategy
  const canWrite = snapshot.data?.can_write ?? false
  const priorityPresets = useMemo(() => normalizePriorityPresets(strategy?.priority_presets), [strategy?.priority_presets])
  const sections = useMemo(
    () => groupAccounts(items, groupMode, snapshot.data?.groups ?? []),
    [items, groupMode, snapshot.data?.groups],
  )
  const stats = useMemo(() => {
    return {
      schedulable: items.filter((a) => a.schedulable).length,
      paused: items.filter((a) => !a.schedulable).length,
      blocked: items.filter(isBlockedAccount).length,
      requests: items.reduce((sum, a) => sum + a.requests_1h, 0),
      errors: items.reduce((sum, a) => sum + a.errors_1h, 0),
      main: items.filter(isMainCandidate).length,
      reserve: items.filter(isReserveCandidate).length,
      cooling: items.filter(isCoolingAccount).length,
      slow: items.filter(isSlowAccount).length,
    }
  }, [items])

  function toggleSection(name: string) {
    setExpandedSection((current) => current === name ? null : name)
  }

  function refreshScheduler() {
    setManualRefreshing(true)
    if (refreshFeedbackTimer.current) window.clearTimeout(refreshFeedbackTimer.current)
    refreshFeedbackTimer.current = window.setTimeout(() => {
      setManualRefreshing(false)
      refreshFeedbackTimer.current = null
    }, 1200)
    snapshot.refetch()
    if (activeTab === "strategy") {
      adaptive.refetch()
      aiAdvisor.refetch()
    }
  }

  async function updateAccountPriority(account: OHLaoSchedulerAccount, priority: number) {
    if (!canWrite || priority === account.priority) return
    const previous = snapshot.data
    if (previous) {
      snapshot.setData(updateSchedulerAccountPriority(previous, account.id, priority))
    }
    setPrioritySavingID(account.id)
    try {
      const result = await apiFetch<OHLaoSchedulerPriorityUpdate>(`/ohlao/scheduler/accounts/${account.id}/priority`, {
        method: "PATCH",
        body: JSON.stringify({
          priority,
          reason: "manual priority update from OHLao Ops",
        }),
      })
      toast.success(`${account.name || `#${result.id}`} 优先级已设为 ${result.priority}`)
      snapshot.refetch()
    } catch (err) {
      if (previous) snapshot.setData(previous)
      toast.error(err instanceof Error ? err.message : "优先级保存失败")
    } finally {
      setPrioritySavingID(null)
    }
  }

  async function toggleAccountActive(account: OHLaoSchedulerAccount) {
    if (!canWrite || activeSavingID !== null) return
    const next = account.status !== "active"
    const previous = snapshot.data
    if (previous) snapshot.setData(updateSchedulerAccountActive(previous, account.id, next))
    setActiveSavingID(account.id)
    try {
      const result = await apiFetch<OHLaoSchedulerActiveUpdate>(`/ohlao/scheduler/accounts/${account.id}/active`, {
        method: "PATCH",
        body: JSON.stringify({
          active: next,
          reason: `manual ${next ? "enable" : "disable"} from OHLao Ops`,
        }),
      })
      toast.success(`${account.name || `#${result.id}`} 已${result.active ? "启用" : "停用"}`)
      snapshot.refetch()
    } catch (err) {
      if (previous) snapshot.setData(previous)
      toast.error(err instanceof Error ? err.message : "账号状态保存失败")
    } finally {
      setActiveSavingID(null)
    }
  }

  async function toggleAccountSchedulable(account: OHLaoSchedulerAccount) {
    if (!canWrite || scheduleSavingID !== null) return
    const next = !account.schedulable
    if (!next) {
      const ok = await confirm({
        title: `暂停调度 ${account.name || `#${account.id}`}？`,
        description: "暂停后该账号将退出调度池，不再接收新流量，直到手动恢复。已在处理的请求不受影响。",
        confirmLabel: "暂停调度",
        destructive: true,
      })
      if (!ok) return
    }
    const previous = snapshot.data
    if (previous) {
      snapshot.setData(updateSchedulerAccountSchedulable(previous, account.id, next))
    }
    setScheduleSavingID(account.id)
    try {
      const result = await apiFetch<OHLaoSchedulerScheduleUpdate>(
        `/ohlao/scheduler/accounts/${account.id}/${next ? "resume" : "pause"}`,
        {
          method: "POST",
          body: JSON.stringify({
            reason: `manual ${next ? "resume" : "pause"} from OHLao Ops`,
          }),
        },
      )
      toast.success(`${account.name || `#${result.id}`} 已${result.schedulable ? "恢复调度" : "暂停调度"}`)
      snapshot.refetch()
    } catch (err) {
      if (previous) snapshot.setData(previous)
      toast.error(err instanceof Error ? err.message : "调度状态保存失败")
    } finally {
      setScheduleSavingID(null)
    }
  }

  async function toggleRateGuardExemption(account: OHLaoSchedulerAccount) {
	if (!canWrite || rateGuardSavingID !== null) return
	const next = !account.rate_guard_exempt
	if (!next) {
	  const ok = await confirm({
		title: `取消 ${account.name || `#${account.id}`} 的倍率豁免？`,
		description: "取消后，倍率守卫会在下一次扫描时重新检查该账号，并可能移除倒挂分组。账号并发、优先级和手动调度状态不变。",
		confirmLabel: "取消豁免",
		destructive: true,
	  })
	  if (!ok) return
	}
	const previous = snapshot.data
	if (previous) snapshot.setData(updateSchedulerAccountRateGuardExemption(previous, account.id, next))
	setRateGuardSavingID(account.id)
	try {
	  const result = await apiFetch<OHLaoRateGuardExemptionUpdate>(`/ohlao/scheduler/accounts/${account.id}/rate-guard-exemption`, {
		method: "PATCH",
		body: JSON.stringify({
		  exempt: next,
		  reason: "manual account exemption from OHLao Ops",
		}),
	  })
	  const restored = result.restored_groups > 0 ? `，已恢复 ${result.restored_groups} 个守卫移除分组` : ""
	  toast.success(`${account.name || `#${result.id}`} 已${result.exempt ? "开启" : "取消"}倍率豁免${restored}`)
	  snapshot.refetch()
	} catch (err) {
	  if (previous) snapshot.setData(previous)
	  toast.error(err instanceof Error ? err.message : "倍率豁免保存失败")
	} finally {
	  setRateGuardSavingID(null)
	}
  }

  async function checkGroupAccounts(group: OHLaoSchedulerGroup) {
    if (groupCheck.running) return
    groupCheckAbortRef.current?.abort()
    const controller = new AbortController()
    groupCheckAbortRef.current = controller
    setGroupCheck({
      open: true,
      group,
      running: true,
      total: 0,
      completed: 0,
      healthy: 0,
      failed: 0,
      results: {},
    })

    try {
      await checkSchedulerGroupAccountsStream(group.id, {
        signal: controller.signal,
        onEvent: (event) => {
          if (controller.signal.aborted || !mountedRef.current) return
          const data = event.data
          if (isGroupAccountCheckResult(data)) {
            setGroupCheck((current) => {
              const results = { ...current.results, [data.account_id]: data }
              const values = Object.values(results)
              return {
                ...current,
                total: Math.max(current.total, event.total ?? 0),
                completed: values.filter((item) => item.status !== "checking").length,
                healthy: values.filter((item) => item.status === "healthy").length,
                failed: values.filter((item) => item.status === "failed").length,
                results,
              }
            })
            return
          }
          if (isGroupAccountCheckSummary(data)) {
            setGroupCheck((current) => ({
              ...current,
              total: data.total,
              completed: data.total,
              healthy: data.healthy,
              failed: data.failed,
            }))
            if (data.failed > 0) {
              toast.warning(`${data.group_name}：可用 ${data.healthy}，异常 ${data.failed}`)
            } else {
              toast.success(`${data.group_name}：账号检查完成`)
            }
          }
        },
      })
    } catch (error) {
      if (controller.signal.aborted || !mountedRef.current) return
      const message = error instanceof Error ? error.message : "账号可用性检查失败"
      setGroupCheck((current) => ({ ...current, error: message }))
      toast.error(message)
    } finally {
      if (groupCheckAbortRef.current === controller) {
        groupCheckAbortRef.current = null
      }
      if (!controller.signal.aborted && mountedRef.current) {
        setGroupCheck((current) => ({ ...current, running: false }))
      }
    }
  }

  useEffect(() => {
    mountedRef.current = true
    return () => {
      mountedRef.current = false
      groupCheckAbortRef.current?.abort()
      if (refreshFeedbackTimer.current) window.clearTimeout(refreshFeedbackTimer.current)
    }
  }, [])

  useEffect(() => {
    if (sections.length === 0) {
      setExpandedSection(null)
      return
    }
    if (!initializedSection.current) {
      initializedSection.current = true
      setExpandedSection(sections[0].name)
      return
    }
    if (expandedSection && !sections.some((section) => section.name === expandedSection)) {
      setExpandedSection(sections[0].name)
    }
  }, [expandedSection, sections])

  if (capabilities.data && !capabilities.data.sub2api_connected) {
    return <Sub2APIRequiredNotice feature="动态调度与账号优先级控制" />
  }

  return (
    <div className="space-y-3">
      <div className="grid grid-cols-2 gap-2 xl:grid-cols-5">
        <SchedulerStat
          icon={Layers3}
          label="主池候选"
          value={`${stats.main}`}
          hint={`可调度 ${stats.schedulable} / 展示 ${items.length}`}
          tone="success"
          ratioPct={items.length > 0 ? Math.round((stats.main / items.length) * 100) : 0}
        />
        <SchedulerStat
          icon={Target}
          label="观察保底"
          value={`${stats.reserve}`}
          hint="可用但需要观察的账号"
          tone={stats.reserve > 0 ? "warning" : "success"}
          ratioPct={items.length > 0 ? Math.round((stats.reserve / items.length) * 100) : 0}
        />
        <SchedulerStat
          icon={Clock3}
          label="慢源候选"
          value={`${stats.slow}`}
          hint="P90 或慢首Token触发"
          tone={stats.slow > 0 ? "danger" : "success"}
          ratioPct={items.length > 0 ? Math.round((stats.slow / items.length) * 100) : 0}
        />
        <SchedulerStat
          icon={Clock3}
          label="暂停 / 冷却"
          value={`${stats.blocked}`}
          hint={`暂停 ${stats.paused} · 冷却 ${stats.cooling}`}
          tone={stats.blocked > 0 ? "warning" : "success"}
          ratioPct={items.length > 0 ? Math.round((stats.blocked / items.length) * 100) : 0}
        />
        <SchedulerStat
          icon={Activity}
          label="近 1 小时"
          value={`${stats.requests}`}
          hint={`错误 ${stats.errors} · ${percent(rate(stats.errors, stats.requests))}`}
          tone={stats.errors > 0 ? "danger" : "success"}
          ratioPct={stats.requests > 0 ? Math.round((1 - rate(stats.errors, stats.requests)) * 100) : 100}
        />
      </div>

      <div className="ops-surface flex flex-col gap-2 rounded-lg border p-2 xl:flex-row xl:items-center xl:justify-between">
        <Segmented
          value={activeTab}
          items={[
            { value: "groups", label: "分组运营", icon: Route },
            { value: "strategy", label: "策略配置", icon: SlidersHorizontal },
          ]}
          onChange={(v) => setActiveTab(v as SchedulerTab)}
        />
        <div className="flex flex-wrap items-center gap-1.5 px-1">
          <Badge variant="outline" className={snapshot.data?.source?.connected ? "border-success/30 text-success" : "border-danger/30 text-danger"}>
            {snapshot.data?.source?.connected ? "Sub2API 已连接" : "数据源未连接"}
          </Badge>
          <Badge variant="outline" className={strategy?.advanced_enabled ? "border-success/30 text-success" : "border-warning/30 text-warning"}>
            高级调度 {strategy?.advanced_enabled ? "已开启" : "未开启"}
          </Badge>
          <Badge variant="outline" className={strategy?.sticky_weighted_enabled ? "border-success/30 text-success" : "text-muted-foreground"}>
            sticky {strategy?.sticky_weighted_enabled ? "开" : "关"}
          </Badge>
          <Badge variant="outline" className="text-muted-foreground">
            TopK {formatOptionalNumber(strategy?.lb_top_k)}
          </Badge>
          <Badge variant="outline" className={adaptive.data?.config?.mode ? adaptiveModeTone(adaptive.data.config.mode) : "text-muted-foreground"}>
            健康策略 {adaptive.data?.config?.mode ? adaptiveModeLabel(adaptive.data.config.mode) : "策略页查看"}
          </Badge>
          <Badge
            variant="outline"
            className={strategy?.rate_guard_cron ? "border-success/30 text-success" : "text-muted-foreground"}
            title="服务器配置 scheduler.rateGuardCron；账号开启倍率豁免后不移除、不告警"
          >
            倍率守卫 {rateGuardScheduleLabel(strategy?.rate_guard_cron)}
          </Badge>
          <Button variant="outline" size="sm" className="h-7 gap-1.5 px-2.5 text-xs" onClick={refreshScheduler} aria-busy={manualRefreshing || snapshot.loading}>
            <RefreshCw className={cn("size-3", (manualRefreshing || snapshot.loading) ? "animate-spin motion-reduce:animate-none" : "")} />
            {manualRefreshing || snapshot.loading ? "刷新中" : "刷新"}
          </Button>
        </div>
      </div>

      {activeTab === "strategy" ? (
        <Suspense fallback={null}>
          <div className="space-y-4">
            <AdaptiveDispatchPanel
              snapshot={adaptive.data}
              groups={snapshot.data?.groups ?? []}
              loading={adaptive.loading}
              confirm={confirm}
              onSaved={(next) => {
                adaptive.setData(next)
                refresh()
                snapshot.refetch()
              }}
            />
            <AIAdvisorPanel
              snapshot={aiAdvisor.data}
              loading={aiAdvisor.loading}
              confirm={confirm}
              onChanged={() => {
                aiAdvisor.refetch()
                adaptive.refetch()
                snapshot.refetch()
              }}
            />
            <SchedulerStrategyPanel
              strategy={strategy}
              canWrite={canWrite}
              confirm={confirm}
              onSaved={() => {
                refresh()
                snapshot.refetch()
              }}
            />
          </div>
        </Suspense>
      ) : null}

      {activeTab === "groups" ? (
      <Card className="border border-border shadow-none">
        <CardHeader className="flex flex-col gap-3 pb-3 2xl:flex-row 2xl:items-center 2xl:justify-between">
          <div className="flex flex-col gap-2 xl:flex-row xl:items-center">
            <div>
              <CardTitle className="text-base font-semibold">分组调度池</CardTitle>
            </div>
            <Segmented
              value={groupMode}
              items={[
                { value: "group", label: "按分组" },
                { value: "channel", label: "按渠道" },
              ]}
              onChange={(v) => setGroupMode(v as GroupMode)}
            />
            <Segmented
              value={viewMode}
              items={[
                { value: "cards", label: "卡片", icon: LayoutGrid },
                { value: "list", label: "列表", icon: List },
                { value: "checklist", label: "清单", icon: ListChecks },
              ]}
              onChange={(v) => setViewMode(v as ViewMode)}
            />
          </div>
          <form
            className="flex w-full gap-2 2xl:w-96"
            onSubmit={(e) => {
              e.preventDefault()
              setQuery(input.trim())
            }}
          >
            <div className="relative min-w-0 flex-1">
              <Search className="pointer-events-none absolute left-2.5 top-2.5 size-4 text-muted-foreground" />
              <Input
                value={input}
                onChange={(e) => setInput(e.target.value)}
                className={cn("pl-8", input ? "pr-8" : "")}
                placeholder="搜索账号、平台、状态"
              />
              {input ? (
                <button
                  type="button"
                  onClick={() => {
                    setInput("")
                    setQuery("")
                  }}
                  className="absolute right-2 top-2 flex size-5 items-center justify-center rounded text-muted-foreground transition-colors duration-200 hover:bg-muted hover:text-foreground"
                  aria-label="清除搜索"
                >
                  <X className="size-3.5" />
                </button>
              ) : null}
            </div>
            <Button type="submit" variant="outline">搜索</Button>
          </form>
        </CardHeader>
        <CardContent className="px-4 pb-4">
          {snapshot.data?.source?.error ? (
            <div className="mb-3 rounded-lg border border-danger/30 bg-danger/5 px-3 py-2 text-sm text-danger">
              {snapshot.data?.source?.error}
            </div>
          ) : null}

          <div
            className={cn(
              "max-h-[720px] overflow-y-auto pr-1",
              viewMode === "cards"
                ? "grid grid-cols-1 items-start gap-3 md:grid-cols-2 xl:grid-cols-3"
                : "space-y-3",
            )}
          >
            {snapshot.loading && sections.length === 0 ? (
              <div className={viewMode === "cards" ? "md:col-span-2 xl:col-span-3" : undefined}>
                <SchedulerSkeleton />
              </div>
            ) : null}
            {sections.map((section) => {
              const isCollapsed = expandedSection !== section.name
              const slowCount = section.accounts.filter(isSlowAccount).length
              if (viewMode === "cards" && isCollapsed) {
                const statusDotClass =
                  section.errors > 0
                    ? "bg-danger"
                    : section.schedulable > 0
                      ? "bg-success"
                      : "bg-warning"
                return (
                  <div
                    key={section.name}
                    className="ops-surface ops-card-motion group flex flex-col justify-between gap-2.5 rounded-lg border p-3 text-left transition-colors hover:border-brand/45"
                  >
                    <button
                      type="button"
                      onClick={() => toggleSection(section.name)}
                      className="flex w-full flex-col gap-2.5 text-left"
                    >
                      <div className="flex items-start justify-between gap-2">
                        <div className="flex min-w-0 items-center gap-2">
                          <span className={cn("size-2 shrink-0 rounded-full", statusDotClass)} />
                          <p className="truncate text-sm font-semibold text-foreground" title={section.name}>
                            {section.name}
                          </p>
                        </div>
                        <Badge
                          variant="outline"
                          className={cn(
                            "shrink-0 px-1.5 py-0 text-[0.75rem] tabular-nums",
                            section.errors > 0 ? "border-danger/30 text-danger" : "border-success/30 text-success",
                          )}
                        >
                          请求 {section.requests}
                        </Badge>
                      </div>

                      <div className="grid grid-cols-4 gap-1.5 rounded-md border border-border/70 bg-background/55 px-2 py-1.5 text-center">
                        <div>
                          <p className="text-[0.75rem] text-muted-foreground">可调度</p>
                          <p className="font-mono text-xs font-semibold text-success tabular-nums">{section.schedulable}</p>
                        </div>
                        <div>
                          <p className="text-[0.75rem] text-muted-foreground">已暂停</p>
                          <p className="font-mono text-xs font-semibold text-muted-foreground tabular-nums">{section.paused}</p>
                        </div>
                        <div>
                          <p className="text-[0.75rem] text-muted-foreground">错误</p>
                          <p className={cn("font-mono text-xs font-semibold tabular-nums", section.errors > 0 ? "text-danger" : "text-foreground")}>
                            {section.errors}
                          </p>
                        </div>
                        <div>
                          <p className="text-[0.75rem] text-muted-foreground">慢源</p>
                          <p className={cn("font-mono text-xs font-semibold tabular-nums", slowCount > 0 ? "text-warning" : "text-foreground")}>
                            {slowCount}
                          </p>
                        </div>
                      </div>
                    </button>

                    <div className="flex flex-wrap items-center justify-between gap-2 pt-0.5 text-xs">
                      <button
                        type="button"
                        onClick={() => toggleSection(section.name)}
                        className="inline-flex items-center gap-1 text-muted-foreground tabular-nums hover:text-foreground"
                      >
                        <ChevronRight className="size-3.5 text-muted-foreground transition-transform group-hover:translate-x-0.5" />
                        共 {section.accounts.length} 个账号
                      </button>
                      {groupMode === "group" && section.group && (section.group.available_balance_usd != null || section.group.avg_quota_remaining_pct != null) ? (
                        <div className="flex flex-wrap items-center gap-1">
                          {section.group.available_balance_usd != null ? (
                            <span
                              className={cn(
                                "rounded border px-1.5 py-px font-mono text-[0.75rem] font-medium tabular-nums",
                                (section.group.low_balance_channel_count ?? 0) > 0
                                  ? "border-warning/35 bg-warning/10 text-warning"
                                  : "border-emerald-500/30 bg-emerald-500/10 text-emerald-700 dark:text-emerald-300",
                              )}
                              title={`按组去重聚合 ${section.group.balance_channel_count ?? 0} 个绑定渠道可用余额${(section.group.low_balance_channel_count ?? 0) > 0 ? `（含 ${section.group.low_balance_channel_count} 个低余额）` : ""}`}
                            >
                              可用 {money(section.group.available_balance_usd)} · {section.group.balance_channel_count ?? 0}渠道
                            </span>
                          ) : null}
                          {section.group.avg_quota_remaining_pct != null ? (
                            <span className="rounded border border-sky-500/30 bg-sky-500/10 px-1.5 py-px font-mono text-[0.75rem] font-medium text-sky-700 tabular-nums dark:text-sky-300">
                              配额余量 {section.group.avg_quota_remaining_pct.toFixed(0)}%
                            </span>
                          ) : null}
                        </div>
                      ) : null}
                      {groupMode === "group" && section.group ? (
                        <Button
                          type="button"
                          variant="outline"
                          size="sm"
                          className="h-7 gap-1 px-2 text-[0.75rem]"
                          disabled={groupCheck.running}
                          onClick={() => void checkGroupAccounts(section.group!)}
                        >
                          <Activity className={cn("size-3", groupCheck.running && groupCheck.group?.id === section.group.id && "animate-pulse")} />
                          {groupCheck.running && groupCheck.group?.id === section.group.id
                            ? `检查中 ${groupCheck.completed}/${groupCheck.total || "-"}`
                            : "检查账号"}
                        </Button>
                      ) : null}
                    </div>
                  </div>
                )
              }

              return (
                <div
                  key={section.name}
                  className={cn(
                    "overflow-hidden rounded-lg border border-border bg-background/50",
                    viewMode === "cards" && !isCollapsed && "md:col-span-2 xl:col-span-3",
                  )}
                >
                  <div className="flex flex-col gap-2 border-b border-border bg-muted/30 px-3 py-2.5 sm:flex-row sm:items-center">
                    <button
                      type="button"
                      onClick={() => toggleSection(section.name)}
                      className="flex min-w-0 flex-1 items-center gap-2 rounded px-1 py-0.5 text-left transition-colors duration-200 hover:text-primary"
                    >
                      <ChevronRight className={cn("size-4 shrink-0 text-muted-foreground transition-transform duration-200 motion-reduce:transition-none", !isCollapsed && "rotate-90")} />
                      <div className="min-w-0">
                        <div className="flex flex-wrap items-center gap-2">
                          <p className="truncate text-sm font-semibold">{section.name}</p>
                          {groupMode === "group" && section.group?.available_balance_usd != null ? (
                            <Badge
                              variant="outline"
                              className={cn(
                                "px-1.5 py-0 font-mono text-[0.75rem] tabular-nums",
                                (section.group.low_balance_channel_count ?? 0) > 0
                                  ? "border-warning/35 bg-warning/10 text-warning"
                                  : "border-emerald-500/30 bg-emerald-500/10 text-emerald-700 dark:text-emerald-300",
                              )}
                            >
                              可用总额 {money(section.group.available_balance_usd)} · {section.group.balance_channel_count ?? 0} 渠道
                            </Badge>
                          ) : null}
                          {groupMode === "group" && section.group?.avg_quota_remaining_pct != null ? (
                            <Badge variant="outline" className="border-sky-500/30 bg-sky-500/10 px-1.5 py-0 font-mono text-[0.75rem] text-sky-700 tabular-nums dark:text-sky-300">
                              OAuth 余量 {section.group.avg_quota_remaining_pct.toFixed(0)}%
                            </Badge>
                          ) : null}
                          {groupMode === "group" && section.group?.priority_min != null && section.group?.priority_max != null ? (
                            <span className="rounded bg-muted px-1.5 py-px font-mono text-[0.75rem] text-muted-foreground tabular-nums">
                              P{section.group.priority_min}–P{section.group.priority_max}
                              {section.group.scheduling_mode === "weighted_lb" ? " · 加权LB" : ""}
                            </span>
                          ) : null}
                        </div>
                        <p className="text-xs text-muted-foreground">
                          {section.accounts.length} 个账号 · 可调度 {section.schedulable} · 已暂停 {section.paused} · 错误 {section.errors} · 慢源 {slowCount}
                        </p>
                      </div>
                    </button>
                    <div className="flex shrink-0 items-center gap-2 pl-7 sm:pl-0">
                      <Badge variant="outline" className={section.errors > 0 ? "border-danger/30 text-danger" : "border-success/30 text-success"}>
                        请求 {section.requests}
                      </Badge>
                      {groupMode === "group" && section.group ? (
                        <Button
                          type="button"
                          variant="outline"
                          size="sm"
                          className="h-7 gap-1.5"
                          disabled={groupCheck.running}
                          onClick={() => void checkGroupAccounts(section.group!)}
                        >
                          <Activity className={cn("size-3.5", groupCheck.running && groupCheck.group?.id === section.group.id && "animate-pulse")} />
                          {groupCheck.running && groupCheck.group?.id === section.group.id
                            ? `检查中 ${groupCheck.completed}/${groupCheck.total || "-"}`
                            : "检查账号"}
                        </Button>
                      ) : null}
                    </div>
                  </div>

                  {isCollapsed ? null : (
                    <div className="p-2.5">
                      <SectionPoolSummary section={section} />
                      {viewMode === "cards" ? (
                        <AccountCards
                          section={section}
                          mode={groupMode}
                          canWrite={canWrite}
                          priorityPresets={priorityPresets}
                          savingPriorityID={prioritySavingID}
                          activeSavingID={activeSavingID}
                          onPriorityChange={updateAccountPriority}
                          onToggleActive={toggleAccountActive}
                          scheduleSavingID={scheduleSavingID}
                          onToggleSchedulable={toggleAccountSchedulable}
                          rateGuardSavingID={rateGuardSavingID}
                          onToggleRateGuardExemption={toggleRateGuardExemption}
                        />
                      ) : null}
                      {viewMode === "list" ? (
                        <AccountTable
                          section={section}
                          mode={groupMode}
                          canWrite={canWrite}
                          priorityPresets={priorityPresets}
                          savingPriorityID={prioritySavingID}
                          activeSavingID={activeSavingID}
                          onPriorityChange={updateAccountPriority}
                          onToggleActive={toggleAccountActive}
                          scheduleSavingID={scheduleSavingID}
                          onToggleSchedulable={toggleAccountSchedulable}
                          rateGuardSavingID={rateGuardSavingID}
                          onToggleRateGuardExemption={toggleRateGuardExemption}
                        />
                      ) : null}
                      {viewMode === "checklist" ? (
                        <AccountChecklist
                          section={section}
                          mode={groupMode}
                          canWrite={canWrite}
                          priorityPresets={priorityPresets}
                          savingPriorityID={prioritySavingID}
                          activeSavingID={activeSavingID}
                          onPriorityChange={updateAccountPriority}
                          onToggleActive={toggleAccountActive}
                          scheduleSavingID={scheduleSavingID}
                          onToggleSchedulable={toggleAccountSchedulable}
                          rateGuardSavingID={rateGuardSavingID}
                          onToggleRateGuardExemption={toggleRateGuardExemption}
                        />
                      ) : null}
                    </div>
                  )}
                </div>
              )
            })}

            {!snapshot.loading && sections.length === 0 ? (
              <div className={cn("flex flex-col items-center gap-2 rounded-lg border border-dashed border-border px-6 py-10 text-center", viewMode === "cards" && "md:col-span-2 xl:col-span-3")}>
                {query ? (
                  <>
                    <Search className="size-6 text-muted-foreground/60" />
                    <p className="text-sm text-muted-foreground">没有匹配“{query}”的账号</p>
                    <button
                      type="button"
                      onClick={() => {
                        setInput("")
                        setQuery("")
                      }}
                      className="text-xs text-primary hover:underline"
                    >
                      清除搜索条件
                    </button>
                  </>
                ) : (
                  <>
                    <Layers3 className="size-6 text-muted-foreground/60" />
                    <p className="text-sm text-muted-foreground">
                      {snapshot.data?.source?.connected ? "暂无可展示的调度账号" : "数据源未连接，暂时无法拉取账号"}
                    </p>
                  </>
                )}
              </div>
            ) : null}
          </div>
        </CardContent>
      </Card>
      ) : null}
      <GroupAccountCheckDialog
        state={groupCheck}
        onOpenChange={(open) => setGroupCheck((current) => ({ ...current, open }))}
        onRun={(group) => void checkGroupAccounts(group)}
      />
      {dialog}
    </div>
  )
}
