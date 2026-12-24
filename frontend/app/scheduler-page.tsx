"use client"

import { lazy, Suspense, useCallback, useEffect, useMemo, useRef, useState } from "react"
import { Link, useSearchParams } from "react-router-dom"
import { toast } from "sonner"
import {
  Activity,
  Clock3,
  Layers3,
  RefreshCw,
  Route,
  ShieldCheck,
  Sparkles,
  Target,
} from "lucide-react"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { useConfirm } from "@/components/ui/confirm-dialog"
import { PageHeader } from "@/components/ui/page-header"
import { Segmented } from "@/components/ui/segmented"
import { InstanceDataNotice } from "@/components/monitor/instance-data-notice"
import { RateGuardStatus } from "@/components/monitor/rate-guard-status"
import { Sub2APIRequiredNotice } from "@/components/monitor/sub2api-required-notice"
import { apiFetch } from "@/lib/api"
import { todayShanghaiDate } from "@/lib/date"
import { toastWithUndo } from "@/lib/undo-stack"
import { useOpsWorkspace } from "@/lib/ops-workspace-context"
import {
  useChannels,
  useOHLaoAdaptiveDispatch,
  useOHLaoRateGuardStatus,
  useOHLaoRateMonitor,
  useOHLaoSchedulerAccounts,
  useSystemCapabilities,
} from "@/lib/queries"
import { useTriggerRefresh } from "@/lib/refresh-context"
import { checkSchedulerGroupAccountsStream } from "@/lib/sync-stream"
import { useManualRefresh } from "@/lib/use-manual-refresh"
import { safeStorageGet, safeStorageSet } from "@/lib/utils"
import type {
  Channel,
  OHLaoAutopilotOverview,
  OHLaoGroupEconomicsRow,
  OHLaoRateGuardExemptionUpdate,
  OHLaoRateMonitorEntry,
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
  SCHEDULER_VIEW_MODE_KEY,
  updateSchedulerAccountActive,
  updateSchedulerAccountPriority,
  updateSchedulerAccountRateGuardExemption,
  updateSchedulerAccountSchedulable,
  type GroupAccountCheckState,
  type GroupMode,
  type GroupRiskFilter,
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
import { GroupAccountManagerDialog } from "@/features/scheduler/group-account-manager-dialog"
import { LocalGroupManagerDialog } from "@/features/scheduler/local-group-manager-dialog"
import { GroupRateMonitorPanel } from "@/features/operations/rate-monitor-panel"

const ChannelAPIKeysDialog = lazy(() =>
  import("@/components/monitor/channel-api-keys-dialog").then((m) => ({
    default: m.ChannelAPIKeysDialog,
  })),
)
const ChannelFormDialog = lazy(() =>
  import("@/components/monitor/channel-form-dialog").then((m) => ({
    default: m.ChannelFormDialog,
  })),
)

export default function SchedulerPage() {
  const { isMainInstance, selectedInstanceID } = useOpsWorkspace()
  const [searchParams, setSearchParams] = useSearchParams()
  const rawTab = (searchParams.get("tab") || "").toLowerCase()
  const initialTab: SchedulerTab = rawTab === "rates" ? "rates" : "groups"
  const highlightGroupID = Number(searchParams.get("group_id") || 0) || null

  const [input, setInput] = useState("")
  const [query, setQuery] = useState("")
  const [groupMode, setGroupMode] = useState<GroupMode>("group")
  const [viewMode, setViewMode] = useState<ViewMode>("list")
  const [riskFilter, setRiskFilter] = useState<GroupRiskFilter>("all")
  const [activeTab, setActiveTab] = useState<SchedulerTab>(initialTab)
  const [expandedSection, setExpandedSection] = useState<string | null>(null)
  const initializedSection = useRef(false)
  const [prioritySavingID, setPrioritySavingID] = useState<number | null>(null)
  const [activeSavingID, setActiveSavingID] = useState<number | null>(null)
  const [scheduleSavingID, setScheduleSavingID] = useState<number | null>(null)
  const [rateGuardSavingID, setRateGuardSavingID] = useState<number | null>(null)
  const [busyLockGroupID, setBusyLockGroupID] = useState<number | null>(null)
  const [manageGroupID, setManageGroupID] = useState<number | null>(null)
  const [localGroupManagerOpen, setLocalGroupManagerOpen] = useState(false)
  const [verifyingUpstream, setVerifyingUpstream] = useState(false)
  const [deletingAccountID, setDeletingAccountID] = useState<number | null>(null)
  const [economicsRows, setEconomicsRows] = useState<OHLaoGroupEconomicsRow[]>([])
  const [guardChannel, setGuardChannel] = useState<Channel | null>(null)
  const [apiKeysChannel, setApiKeysChannel] = useState<Channel | null>(null)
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
  const today = todayShanghaiDate()

  const snapshot = useOHLaoSchedulerAccounts(query, 180, queriesEnabled)
  const adaptive = useOHLaoAdaptiveDispatch(queriesEnabled)
  const rateGuard = useOHLaoRateGuardStatus(queriesEnabled)
  const rateMonitor = useOHLaoRateMonitor([], "today", today, today, true, queriesEnabled)
  const channels = useChannels()
  const refreshGlobal = useTriggerRefresh()
  const { confirm, dialog } = useConfirm()

  const loadEconomics = useCallback(async () => {
    if (!queriesEnabled) return
    try {
      const ov = await apiFetch<OHLaoAutopilotOverview>("/ohlao/autopilot/overview")
      if (mountedRef.current && Array.isArray(ov?.matrix)) {
        setEconomicsRows(ov.matrix)
      }
    } catch {
      // Non-blocking enrichment: scheduler view still renders cleanly without economics matrix.
    }
  }, [queriesEnabled])

  useEffect(() => {
    void loadEconomics()
  }, [loadEconomics])

  useEffect(() => {
    if (rawTab === "rates" || rawTab === "groups") {
      setActiveTab(rawTab)
    }
  }, [rawTab])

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
      await Promise.all([
        snapshot.refetch(),
        rateGuard.refetch(),
        rateMonitor.forceRefetchNow(),
        loadEconomics(),
      ])
    },
    successMessage: "分组运营数据已刷新",
  })

  const items = snapshot.data?.items ?? []
  const strategy = snapshot.data?.strategy
  const canWrite = snapshot.data?.can_write ?? false
  const priorityPresets = useMemo(() => normalizePriorityPresets(strategy?.priority_presets), [strategy?.priority_presets])
  const sections = useMemo(
    () => groupAccounts(items, groupMode, snapshot.data?.groups ?? [], query),
    [items, groupMode, snapshot.data?.groups, query],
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

  const groupSummary = useMemo(() => {
    const groups = snapshot.data?.groups ?? []
    const filtered = Boolean(query.trim())
    const groupedNames = new Set(
      items.flatMap((a) => (a.groups ?? []).map((name) => name.trim())).filter(Boolean),
    )
    return {
      filtered,
      matchedGroups: sections.length,
      totalGroups: groups.length,
      emptyGroups: filtered ? 0 : groups.filter((g) => !groupedNames.has(g.name.trim())).length,
      ungroupedAccounts: items.filter((a) => !(a.groups ?? []).some((name) => name.trim().length > 0)).length,
      totalAccounts: items.length,
    }
  }, [items, query, sections.length, snapshot.data?.groups])

  const manageGroup = useMemo<OHLaoSchedulerGroup | null>(() => {
    if (manageGroupID === null) return null
    if (manageGroupID === 0) {
      return { id: 0, name: "未分组", platform: "", status: "", rate_multiplier: 0 }
    }
    return (snapshot.data?.groups ?? []).find((g) => g.id === manageGroupID) ?? null
  }, [manageGroupID, snapshot.data?.groups])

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
          reason: "manual priority update from OPS",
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
          reason: `manual ${next ? "enable" : "disable"} from OPS`,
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

  async function toggleAccountSchedulable(account: OHLaoSchedulerAccount, skipUndoToast = false) {
    if (!canWrite || scheduleSavingID !== null) return
    const next = !account.schedulable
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
            reason: `manual ${next ? "resume" : "pause"} from OPS`,
          }),
        },
      )
      const label = account.name || `#${result.id}`
      if (skipUndoToast) {
        toast.success(`已撤销，${label} 已${result.schedulable ? "恢复调度" : "暂停调度"}`)
      } else {
        toastWithUndo(`${label} 已${result.schedulable ? "恢复调度" : "暂停调度"}`, {
          duration: 5200,
          undo: () => toggleAccountSchedulable({ ...account, schedulable: next }, true),
        })
      }
      void snapshot.refetch()
    } catch (err) {
      if (previous) snapshot.setData(previous)
      toast.error(err instanceof Error ? err.message : "调度状态保存失败")
    } finally {
      setScheduleSavingID(null)
    }
  }

  async function toggleRateGuardExemption(account: OHLaoSchedulerAccount, skipUndoToast = false) {
    if (!canWrite || rateGuardSavingID !== null) return
    const next = !account.rate_guard_exempt
    const previous = snapshot.data
    if (previous) snapshot.setData(updateSchedulerAccountRateGuardExemption(previous, account.id, next))
    setRateGuardSavingID(account.id)
    try {
      const result = await apiFetch<OHLaoRateGuardExemptionUpdate>(`/ohlao/scheduler/accounts/${account.id}/rate-guard-exemption`, {
        method: "PATCH",
        body: JSON.stringify({
          exempt: next,
          reason: "manual account exemption from OPS",
        }),
      })
      const label = account.name || `#${result.id}`
      const restored = result.restored_groups > 0 ? `，已恢复 ${result.restored_groups} 个守卫移除分组` : ""
      if (skipUndoToast) {
        toast.success(`已撤销，${label} 已${result.exempt ? "开启" : "取消"}倍率豁免${restored}`)
      } else {
        toastWithUndo(`${label} 已${result.exempt ? "开启" : "取消"}倍率豁免${restored}`, {
          duration: 5200,
          undo: () => toggleRateGuardExemption({ ...account, rate_guard_exempt: next }, true),
        })
      }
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
    if (highlightGroupID) {
      const target = sections.find((s) => s.group?.id === highlightGroupID)
      if (target) {
        initializedSection.current = true
        setExpandedSection(target.name)
        return
      }
    }
    if (!initializedSection.current) {
      initializedSection.current = true
      setExpandedSection(sections[0].name)
      return
    }
    if (expandedSection && !sections.some((section) => section.name === expandedSection)) {
      setExpandedSection(sections[0].name)
    }
  }, [expandedSection, highlightGroupID, sections])

  const rateByKey = useMemo(() => {
    const map = new Map<string, OHLaoRateMonitorEntry>()
    for (const entry of rateMonitor.data?.items ?? []) {
      if (entry.account_id > 0 && entry.local_group) {
        map.set(`${entry.account_id}:${entry.local_group}`, entry)
      }
      if (entry.account_id > 0 && !map.has(String(entry.account_id))) {
        map.set(String(entry.account_id), entry)
      }
    }
    return map
  }, [rateMonitor.data?.items])

  const economicsByGroupID = useMemo(() => {
    const map = new Map<number, OHLaoGroupEconomicsRow>()
    for (const row of economicsRows) {
      map.set(row.group_id, row)
    }
    return map
  }, [economicsRows])

  async function handleTogglePriorityLock(groupID: number, groupName: string, platform: string, lock: boolean) {
    setBusyLockGroupID(groupID)
    try {
      await apiFetch(`/ohlao/autopilot/contracts/${groupID}`, {
        method: "PUT",
        body: JSON.stringify({ group_name: groupName, platform, priority_order_locked: lock }),
      })
      setEconomicsRows((prev) =>
        prev.map((row) =>
          row.group_id === groupID ? { ...row, priority_order_locked: lock } : row,
        ),
      )
      toast.success(lock ? `已锁定「${groupName}」手工顺位` : `已解锁「${groupName}」顺位`)
      refreshGlobal()
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "更新分组顺位锁失败")
    } finally {
      setBusyLockGroupID(null)
    }
  }

  async function handleVerifyUpstreamStatus() {
    setVerifyingUpstream(true)
    try {
      const res = await apiFetch<{ failed: number; channels: Array<{ channel_name: string; group_count: number; error?: string }> }>("/ohlao/upstream-status/verify", {
        method: "POST",
      })
      const failed = res.failed ?? 0
      if (failed > 0) {
        toast.warning(`已校验 ${res.channels?.length ?? 0} 个渠道，${failed} 个失败`)
      } else {
        toast.success(`已校验 ${res.channels?.length ?? 0} 个渠道的上游分组状态`)
      }
      await Promise.all([snapshot.refetch(), loadEconomics()])
      refreshGlobal()
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "校验上游状态失败")
    } finally {
      setVerifyingUpstream(false)
    }
  }

  async function handleDeleteAccount(account: OHLaoSchedulerAccount) {
    const ok = await confirm({
      title: `彻底删除 Sub2API 账号「${account.name}」？`,
      description: `账号 #${account.id} 删除后不可恢复，将不再参与任何分组调度。`,
      confirmLabel: "彻底删除",
      destructive: true,
    })
    if (!ok) return
    setDeletingAccountID(account.id)
    try {
      await apiFetch(`/ohlao/scheduler/accounts/${account.id}/delete`, { method: "POST" })
      toast.success(`已删除账号「${account.name}」`)
      await Promise.all([snapshot.refetch(), loadEconomics(), rateMonitor.forceRefetchNow()])
      refreshGlobal()
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "删除账号失败")
    } finally {
      setDeletingAccountID(null)
    }
  }

  function handleTabChange(next: SchedulerTab) {
    setActiveTab(next)
    const params = new URLSearchParams(searchParams)
    if (next === "rates") {
      params.set("tab", "rates")
    } else {
      params.delete("tab")
    }
    setSearchParams(params, { replace: true })
  }

  const rgActive = Boolean(rateGuard.data && !rateGuard.data.write_disabled)

  if (!isMainInstance) {
    return (
      <InstanceDataNotice
        title="当前副站尚未接入分组运营接口"
        detail={`当前选择的实例（${selectedInstanceID}）不会回退展示 Sub2API 主站分组运营与倍率守护。`}
      />
    )
  }

  if (capabilities.data && !capabilities.data.sub2api_connected) {
    return <Sub2APIRequiredNotice feature="分组运营、倍率守护与账号优先级控制" />
  }

  return (
    <div className="space-y-4">
      <PageHeader
        icon={<Route className="size-4" />}
        title="分组运营"
        filters={
          <Segmented
            ariaLabel="分组运营视图"
            value={activeTab}
            onValueChange={(v) => handleTabChange(v as SchedulerTab)}
            options={[
              { value: "groups", label: "分组与账号", icon: <Route className="size-3.5" /> },
              { value: "rates", label: "倍率守卫与对照", icon: <ShieldCheck className="size-3.5" /> },
            ]}
          />
        }
        status={
          <>
            <Badge
              variant="outline"
              className={snapshot.data?.source?.connected ? "border-success/30 text-success" : "border-danger/30 text-danger"}
              title={`高级调度：${strategy?.advanced_enabled ? "已开启" : "未开启"} · sticky：${strategy?.sticky_weighted_enabled ? "开" : "关"} · TopK ${formatOptionalNumber(strategy?.lb_top_k)}`}
            >
              {snapshot.data?.source?.connected ? "Sub2API 已连接" : "数据源未连接"}
            </Badge>
            <Badge
              variant="outline"
              className={rgActive ? "border-success/30 text-success" : "border-warning/35 text-warning"}
              title={rateGuard.data?.write_disabled_reason || (rgActive ? "倒挂账号将按规则自动移出对应分组" : "当前仅观测，不自动移出")}
            >
              倍率守卫 {rateGuard.data ? (rgActive ? "生效中" : "仅观测") : "读取中"}
            </Badge>
            <Badge variant="outline" className={adaptive.data?.config?.mode ? adaptiveModeTone(adaptive.data.config.mode) : "text-muted-foreground"}>
              故障避险 {adaptive.data?.config?.mode ? adaptiveModeLabel(adaptive.data.config.mode) : "读取中"}
            </Badge>
          </>
        }
        actions={
          <>
            <Button
              type="button"
              variant="outline"
              size="sm"
              className="h-8 gap-1.5 rounded-[var(--ui-radius)] text-xs"
              disabled={!queriesEnabled}
              onClick={() => setLocalGroupManagerOpen(true)}
              title="查询、新建、修改名称/倍率/状态或删除本地 Sub2API 销售分组"
            >
              <Layers3 className="size-3.5" />
              本地分组管理
            </Button>
            <Button
              type="button"
              variant="outline"
              size="sm"
              className="h-8 gap-1.5 rounded-[var(--ui-radius)] text-xs"
              disabled={verifyingUpstream || !queriesEnabled}
              onClick={() => void handleVerifyUpstreamStatus()}
              title="立即拉取所有上游渠道的分组目录，更新账号的上游分组存在/已删除状态"
            >
              <RefreshCw className={verifyingUpstream ? "size-3.5 animate-spin" : "size-3.5"} />
              {verifyingUpstream ? "校验中..." : "校验上游状态"}
            </Button>
            <Button asChild variant="outline" size="sm" className="h-8 gap-1.5 rounded-[var(--ui-radius)] text-xs">
              <Link to="/autopilot">
                <Sparkles className="size-3.5" />
                智能调控规则
              </Link>
            </Button>
          </>
        }
        onRefresh={() => void triggerRefresh()}
        refreshing={manualRefreshing || snapshot.loading}
      />

      {activeTab === "rates" ? (
        <div className="space-y-4">
          <RateGuardStatus
            channels={channels.data ?? []}
            onEditChannel={setGuardChannel}
            onManageKeys={setApiKeysChannel}
            onShowRates={rateMonitor.forceRefetch}
            enabled={queriesEnabled}
          />
          {guardChannel ? (
            <Suspense fallback={null}>
              <ChannelFormDialog
                open
                onOpenChange={(open) => {
                  if (!open) setGuardChannel(null)
                }}
                channel={guardChannel}
              />
            </Suspense>
          ) : null}
          {apiKeysChannel ? (
            <Suspense fallback={null}>
              <ChannelAPIKeysDialog
                open
                onOpenChange={(open) => {
                  if (!open) setApiKeysChannel(null)
                }}
                channel={apiKeysChannel}
              />
            </Suspense>
          ) : null}
          <GroupRateMonitorPanel
            entries={rateMonitor.data?.items ?? []}
            errors={rateMonitor.data?.errors ?? []}
            canWrite={rateMonitor.data?.can_write ?? false}
            loading={rateMonitor.loading}
            onRefresh={rateMonitor.forceRefetch}
          />
        </div>
      ) : (
        <>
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

          <SchedulerGroupSectionsPanel
            groupMode={groupMode}
            onGroupModeChange={setGroupMode}
            viewMode={viewMode}
            onViewModeChange={setViewMode}
            riskFilter={riskFilter}
            onRiskFilterChange={setRiskFilter}
            groupSummary={groupSummary}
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
            onManageGroupAccounts={(group) => setManageGroupID(group.id)}
            onDeleteAccount={(account) => void handleDeleteAccount(account)}
            deletingAccountID={deletingAccountID}
            rateByKey={rateByKey}
            economicsByGroupID={economicsByGroupID}
            busyLockGroupID={busyLockGroupID}
            onTogglePriorityLock={(gid, name, plat, lock) => void handleTogglePriorityLock(gid, name, plat, lock)}
          />
        </>
      )}

      <GroupAccountCheckDialog
        state={groupCheck}
        onOpenChange={(open) => setGroupCheck((current) => ({ ...current, open }))}
        onRun={(group) => void checkGroupAccounts(group)}
      />
      <GroupAccountManagerDialog
        open={manageGroupID !== null}
        onOpenChange={(open) => {
          if (!open) setManageGroupID(null)
        }}
        group={manageGroup}
        groups={snapshot.data?.groups ?? []}
        accounts={snapshot.data?.items ?? []}
        canWrite={canWrite}
        onChanged={async () => {
          await Promise.all([snapshot.refetch(), loadEconomics(), rateMonitor.forceRefetchNow()])
          refreshGlobal()
        }}
      />
      <LocalGroupManagerDialog
        open={localGroupManagerOpen}
        onOpenChange={setLocalGroupManagerOpen}
        canWrite={canWrite}
        accounts={snapshot.data?.items ?? []}
        onChanged={async () => {
          await Promise.all([snapshot.refetch(), loadEconomics(), rateMonitor.forceRefetchNow()])
          refreshGlobal()
        }}
      />
      {dialog}
    </div>
  )
}
