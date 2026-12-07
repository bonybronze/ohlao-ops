"use client"

import { lazy, Suspense, useEffect, useMemo, useRef, useState } from "react"
import { toast } from "sonner"
import {
  Activity,
  Clock3,
  Layers3,
  Route,
  SlidersHorizontal,
  Target,
} from "lucide-react"
import { Badge } from "@/components/ui/badge"
import { useConfirm } from "@/components/ui/confirm-dialog"
import { PageHeader } from "@/components/ui/page-header"
import { Segmented } from "@/components/ui/segmented"
import { InstanceDataNotice } from "@/components/monitor/instance-data-notice"
import { Sub2APIRequiredNotice } from "@/components/monitor/sub2api-required-notice"
import { apiFetch } from "@/lib/api"
import { useOpsWorkspace } from "@/lib/ops-workspace-context"
import {
  useOHLaoAdaptiveDispatch,
  useOHLaoAIAdvisor,
  useOHLaoSchedulerAccounts,
  useSystemCapabilities,
} from "@/lib/queries"
import { useTriggerRefresh } from "@/lib/refresh-context"
import { checkSchedulerGroupAccountsStream } from "@/lib/sync-stream"
import { useManualRefresh } from "@/lib/use-manual-refresh"
import { safeStorageGet, safeStorageSet } from "@/lib/utils"
import type {
  OHLaoRateGuardExemptionUpdate,
  OHLaoSchedulerAccount,
  OHLaoSchedulerActiveUpdate,
  OHLaoSchedulerGroup,
  OHLaoSchedulerPriorityUpdate,
  OHLaoSchedulerScheduleUpdate,
} from "@/lib/api-types"
import {
  adaptiveModeLabel,
  adaptiveModeTone,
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
  GroupAccountCheckDialog,
  isGroupAccountCheckResult,
  isGroupAccountCheckSummary,
  SchedulerStat,
} from "@/features/scheduler/account-views"
import { SchedulerGroupSectionsPanel } from "@/features/scheduler/group-sections-panel"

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
  const { isMainInstance, selectedInstanceID } = useOpsWorkspace()
  const [input, setInput] = useState("")
  const [query, setQuery] = useState("")
  const [groupMode, setGroupMode] = useState<GroupMode>("group")
  const [viewMode, setViewMode] = useState<ViewMode>("list")
  const [activeTab, setActiveTab] = useState<SchedulerTab>("groups")
  const [expandedSection, setExpandedSection] = useState<string | null>(null)
  const initializedSection = useRef(false)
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
  const groupCheckAbortRef = useRef<AbortController | null>(null)
  const mountedRef = useRef(true)
  const capabilities = useSystemCapabilities()
  const sub2Connected = capabilities.data ? capabilities.data.sub2api_connected : true
  const queriesEnabled = isMainInstance && sub2Connected

  const snapshot = useOHLaoSchedulerAccounts(query, 180, queriesEnabled)
  const adaptive = useOHLaoAdaptiveDispatch(queriesEnabled && activeTab === "strategy")
  const aiAdvisor = useOHLaoAIAdvisor(queriesEnabled && activeTab === "strategy")
  const refreshGlobal = useTriggerRefresh()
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

  const { refreshing: manualRefreshing, triggerRefresh } = useManualRefresh({
    onRefresh: async () => {
      const tasks: Promise<unknown>[] = [snapshot.refetch()]
      if (activeTab === "strategy") {
        tasks.push(adaptive.refetch(), aiAdvisor.refetch())
      }
      await Promise.all(tasks)
    },
    successMessage: "调度状态已刷新",
  })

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
      void snapshot.refetch()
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
      void snapshot.refetch()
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
      void snapshot.refetch()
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
      void snapshot.refetch()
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

  if (!isMainInstance) {
    return (
      <InstanceDataNotice
        title="当前副站尚未接入动态调度接口"
        detail={`当前选择的实例（${selectedInstanceID}）不会回退展示 Sub2API 主站账号调度与策略。`}
      />
    )
  }

  if (capabilities.data && !capabilities.data.sub2api_connected) {
    return <Sub2APIRequiredNotice feature="动态调度与账号优先级控制" />
  }

  return (
    <div className="space-y-3">
      <PageHeader
        icon={<Route className="size-4" />}
        title="动态调度工作台"
        filters={
          <Segmented
            ariaLabel="调度页面视图"
            value={activeTab}
            onValueChange={(v) => setActiveTab(v as SchedulerTab)}
            options={[
              { value: "groups", label: "分组运营", icon: <Route className="size-3.5" /> },
              { value: "strategy", label: "策略配置", icon: <SlidersHorizontal className="size-3.5" /> },
            ]}
          />
        }
        status={
          <>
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
          </>
        }
        onRefresh={() => void triggerRefresh()}
        refreshing={manualRefreshing || snapshot.loading}
      />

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
                refreshGlobal()
                void snapshot.refetch()
              }}
            />
            <AIAdvisorPanel
              snapshot={aiAdvisor.data}
              loading={aiAdvisor.loading}
              confirm={confirm}
              onChanged={() => {
                void aiAdvisor.refetch()
                void adaptive.refetch()
                void snapshot.refetch()
              }}
            />
            <SchedulerStrategyPanel
              strategy={strategy}
              canWrite={canWrite}
              confirm={confirm}
              onSaved={() => {
                refreshGlobal()
                void snapshot.refetch()
              }}
            />
          </div>
        </Suspense>
      ) : (
        <SchedulerGroupSectionsPanel
          groupMode={groupMode}
          onGroupModeChange={setGroupMode}
          viewMode={viewMode}
          onViewModeChange={setViewMode}
          input={input}
          onInputChange={setInput}
          query={query}
          onSearchSubmit={(val) => setQuery(val)}
          onSearchClear={() => {
            setInput("")
            setQuery("")
          }}
          sourceConnected={snapshot.data?.source?.connected}
          sourceError={snapshot.data?.source?.error}
          loading={snapshot.loading}
          sections={sections}
          expandedSection={expandedSection}
          onToggleSection={toggleSection}
          canWrite={canWrite}
          priorityPresets={priorityPresets}
          prioritySavingID={prioritySavingID}
          activeSavingID={activeSavingID}
          scheduleSavingID={scheduleSavingID}
          rateGuardSavingID={rateGuardSavingID}
          onPriorityChange={updateAccountPriority}
          onToggleActive={toggleAccountActive}
          onToggleSchedulable={toggleAccountSchedulable}
          onToggleRateGuardExemption={toggleRateGuardExemption}
          groupCheck={groupCheck}
          onCheckGroupAccounts={(group) => void checkGroupAccounts(group)}
        />
      )}

      <GroupAccountCheckDialog
        state={groupCheck}
        onOpenChange={(open) => setGroupCheck((current) => ({ ...current, open }))}
        onRun={(group) => void checkGroupAccounts(group)}
      />
      {dialog}
    </div>
  )
}
