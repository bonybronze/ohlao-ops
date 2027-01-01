import { useCallback, useEffect, useMemo, useRef, useState } from "react"
import {
  AlertTriangle,
  Bot,
  Check,
  ChevronDown,
  ChevronUp,
  ExternalLink,
  Lock,
  Mail,
  PanelRightOpen,
  Play,
  RotateCcw,
  ShieldAlert,
  ShieldCheck,
  Trash2,
  Unlock,
  X,
} from "lucide-react"
import { toast } from "sonner"
import { ModelSyncDialog } from "./model-sync-dialog"
import { UiBadge } from "@ai-design-system/react/core"
import { UiDrawer } from "@ai-design-system/react/primitives"
import { Button } from "@/components/ui/button"
import { Card, CardContent, CardHeader } from "@/components/ui/card"
import { DataPagination } from "@/components/ui/data-pagination"
import { KpiMetricCard } from "@/components/ui/kpi-metric-card"
import { SearchInput } from "@/components/ui/search-input"
import { Segmented } from "@/components/ui/segmented"
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select"
import { RouterSafeLink } from "@/components/ui/router-safe-link"
import { EmptyState, ErrorAlert, PageLoading } from "@/components/ui/state-feedback"
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table"
import { apiFetch } from "@/lib/api"
import type {
  OHLaoAutopilotAction,
  OHLaoAutopilotOverview,
  OHLaoAutopilotPolicy,
  OHLaoAutopilotRunResult,
} from "@/lib/api-types"
import { relativeTime } from "@/lib/format"
import { usePageCommands, type PageContextCommand } from "@/lib/page-context-actions"
import { useOHLaoAdaptiveDispatch, useOHLaoAutoPricingOverview } from "@/lib/queries"
import { useManualRefreshTick } from "@/lib/refresh-context"
import { toastWithUndo } from "@/lib/undo-stack"
import { cn } from "@/lib/utils"
import { runViewTransition } from "@/lib/view-transition"
import { SupplyDialog } from "./supply-dialog"
import { costHintCategory, costHintSampleTime } from "./autopilot-cost-hints"
import { AutopilotRulesPanel, type AutopilotPanelSlots } from "./autopilot-rules-panel"

const SEVERITY_TONE: Record<string, "danger" | "warning" | "neutral"> = {
  p0: "danger",
  p1: "warning",
  p2: "neutral",
}

const MODE_LABELS: Record<string, string> = {
  observe: "演练建议",
  stop_loss: "T0 自动止损",
  autopilot: "T1 自动止损 + 补位",
}

const ACTION_KIND_LABELS: Record<string, string> = {
  priority_inverted: "优先级倒挂",
  cost_drag: "贵杂号拖累",
  single_provider: "单点上游风险",
  single_provider_risk: "单点上游风险",
  invalid_key: "上游失效密钥",
  upstream_key_invalid: "上游失效密钥",
  real_cost_surge: "实耗成本异常",
  loss_making: "策略成本亏损",
  low_margin: "低毛利预警",
  price_increase: "上游暗涨/涨价",
  model_drift: "空白模型映射",
  empty_model_mapping: "空白模型映射",
  standby_promote: "备用池补位",
  rate_guard_paused: "倍率守卫移出",
  rate_guard_recovered: "倍率守卫恢复",
}

export type AutopilotWorkspaceTab = "pending" | "matrix" | "audit"
type WorkspaceTab = AutopilotWorkspaceTab
type AuditSourceFilter = "all" | "autopilot" | "adaptive" | "auto_pricing"
type PendingKindFilter = "all" | "loss" | "low_margin" | "margin_observation" | "price_increase" | "legacy_cost" | "single_provider" | "priority" | "cost_drag" | "other"

function pendingKindBucket(action: OHLaoAutopilotAction): Exclude<PendingKindFilter, "all"> {
  const costCategory = costHintCategory(action)
  if (costCategory) return costCategory
  const k = `${action.kind} ${action.title}`.toLowerCase()
  if (k.includes("single_provider") || k.includes("单点")) return "single_provider"
  if (k.includes("priority") || k.includes("优先级")) return "priority"
  if (k.includes("cost_drag") || k.includes("贵杂")) return "cost_drag"
  return "other"
}

function parseActionOp(action: Pick<OHLaoAutopilotAction, "action_payload_json">): string {
  try {
    const parsed = JSON.parse(action.action_payload_json || "{}") as { op?: unknown }
    return typeof parsed?.op === "string" ? parsed.op : ""
  } catch {
    return ""
  }
}

function isExecutableAutopilotAction(action: OHLaoAutopilotAction): boolean {
  if (action.kind === "upstream_removed" || Boolean(costHintCategory(action))) {
    return false
  }
  const op = parseActionOp(action)
  if (op === "single_provider_alert" || op === "arbitrage_review" || op === "cost_hint" || op === "price_hint") {
    return false
  }
  if (action.kind === "arbitrage_opportunity") {
    return false
  }
  return true
}

function parseActionUpstreamGroup(action: OHLaoAutopilotAction): string {
  if (!action.action_payload_json) return ""
  try {
    const parsed = JSON.parse(action.action_payload_json) as { upstream_group?: string }
    return typeof parsed.upstream_group === "string" ? parsed.upstream_group.trim() : ""
  } catch {
    return ""
  }
}

function advisoryActionDestination(action: OHLaoAutopilotAction): { to: string; label: string; openSupply?: boolean } | null {
  const op = parseActionOp(action)
  if (action.kind === "arbitrage_opportunity" || op === "arbitrage_review") {
    return {
      to: action.deep_link && action.deep_link.startsWith("/") ? action.deep_link : "/autopilot?tab=matrix",
      label: "核对并入备用池",
      openSupply: action.group_id > 0,
    }
  }
  if (action.kind === "single_provider_risk" && op === "single_provider_alert") {
    return {
      to: "/channels/key-hub",
      label: "去密钥池",
    }
  }
  return null
}

const PENDING_PAGE_SIZES = [8, 15, 30]
const TABLE_PAGE_SIZES = [10, 20, 50]

export function AutopilotInboxPanel({
  highlightGroupID,
  initialTab,
  initialSeverity,
  initialFocus,
  initialSupplyOpen,
  initialSupplyQuery,
  renderAutoPricingPanel,
  renderAdaptiveDispatchPanel,
  renderAIAdvisorPanel,
}: {
  highlightGroupID?: number | null
  initialTab?: AutopilotWorkspaceTab
  initialSeverity?: "all" | "p0" | "p1"
  initialFocus?: string
  initialSupplyOpen?: boolean
  initialSupplyQuery?: string
} & AutopilotPanelSlots) {
  const [overview, setOverview] = useState<OHLaoAutopilotOverview | null>(null)
  const [modelGroup, setModelGroup] = useState<OHLaoAutopilotAction | null>(null)
  const [policyDraft, setPolicyDraft] = useState<OHLaoAutopilotPolicy | null>(null)
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState<string | null>(null)
  const [savingPolicy, setSavingPolicy] = useState(false)
  const [runningCycle, setRunningCycle] = useState(false)
  const [clearingPending, setClearingPending] = useState(false)
  const [busyActionID, setBusyActionID] = useState<number | null>(null)
  const [busyLockGroupID, setBusyLockGroupID] = useState<number | null>(null)
  const [sendingDigest, setSendingDigest] = useState<string | null>(null)
  const [expandedActionIDs, setExpandedActionIDs] = useState<Record<number, boolean>>({})
  const [inspectedActionID, setInspectedActionID] = useState<number | null>(null)
  const [workspaceTab, setWorkspaceTab] = useState<WorkspaceTab>(initialTab ?? "pending")
  const [auditSource, setAuditSource] = useState<AuditSourceFilter>("all")
  const [matrixFilter, setMatrixFilter] = useState<"all" | "issues" | "single">("all")
  const [matrixSearch, setMatrixSearch] = useState("")
  const [matrixPage, setMatrixPage] = useState(1)
  const [matrixPageSize, setMatrixPageSize] = useState(10)
  const [pendingFilter, setPendingFilter] = useState<"all" | "p0" | "p1">(initialSeverity ?? "all")
  const [pendingKind, setPendingKind] = useState<PendingKindFilter>("all")
  const [pendingSearch, setPendingSearch] = useState("")
  const [pendingPage, setPendingPage] = useState(1)
  const [pendingPageSize, setPendingPageSize] = useState(8)
  const [auditPage, setAuditPage] = useState(1)
  const [auditPageSize, setAuditPageSize] = useState(10)
  const [supplyAutoOpenGroupID, setSupplyAutoOpenGroupID] = useState<number | null>(
    initialSupplyOpen && highlightGroupID ? highlightGroupID : null,
  )
  const [supplyInitialQuery, setSupplyInitialQuery] = useState<string>(initialSupplyQuery ?? "")
  const highlightedRowRef = useRef<HTMLTableRowElement | null>(null)
  const scrolledToHighlightRef = useRef<number | null>(null)
  const pendingDismissTimersRef = useRef<Map<number, { timer: number; flush: () => void }>>(new Map())
  const adaptiveAudit = useOHLaoAdaptiveDispatch(workspaceTab === "audit")
  const autoPricingAudit = useOHLaoAutoPricingOverview(workspaceTab === "audit")
  const pendingClearTimerRef = useRef<{ timer: number; flush: () => void } | null>(null)

  useEffect(() => {
    if (initialTab) setWorkspaceTab(initialTab)
  }, [initialTab])

  useEffect(() => {
    if (initialSeverity) setPendingFilter(initialSeverity)
  }, [initialSeverity])

  useEffect(() => {
    return () => {
      for (const entry of pendingDismissTimersRef.current.values()) {
        window.clearTimeout(entry.timer)
        entry.flush()
      }
      pendingDismissTimersRef.current.clear()
      if (pendingClearTimerRef.current) {
        const pending = pendingClearTimerRef.current
        pendingClearTimerRef.current = null
        window.clearTimeout(pending.timer)
        pending.flush()
      }
    }
  }, [])

  const policyDirty = useMemo(() => {
    if (!overview?.policy || !policyDraft) return false
    return JSON.stringify(overview.policy) !== JSON.stringify(policyDraft)
  }, [overview?.policy, policyDraft])

  const loadOverview = useCallback(async (silent = false) => {
    if (!silent) setLoading(true)
    setError(null)
    try {
      const res = await apiFetch<OHLaoAutopilotOverview>("/ohlao/autopilot/overview")
      setOverview(res)
      setPolicyDraft((prev) => (silent && prev ? prev : res.policy))
    } catch (e) {
      if (!silent) {
        setError((e as Error).message || "加载智能调控止损与体检矩阵失败")
      }
    } finally {
      if (!silent) setLoading(false)
    }
  }, [])

  const manualRefreshTick = useManualRefreshTick()
  const lastManualTickRef = useRef(manualRefreshTick)

  useEffect(() => {
    void loadOverview()
  }, [loadOverview])

  useEffect(() => {
    if (manualRefreshTick === lastManualTickRef.current) return
    lastManualTickRef.current = manualRefreshTick
    void loadOverview()
  }, [manualRefreshTick, loadOverview])

  const handleSavePolicy = useCallback(
    async (overridePolicy?: OHLaoAutopilotPolicy, label?: string) => {
      const target = overridePolicy ?? policyDraft
      if (!target) return
      const prevPolicy = overview?.policy ?? policyDraft
      if (overridePolicy) {
        setPolicyDraft(overridePolicy)
      }
      setSavingPolicy(true)
      try {
        const saved = await apiFetch<OHLaoAutopilotPolicy>("/ohlao/autopilot/policy", {
          method: "PUT",
          body: JSON.stringify(target),
        })
        const effectiveSaved = saved && typeof saved === "object" && "mode" in saved ? saved : target
        setPolicyDraft(effectiveSaved)
        setOverview((prev) => (prev ? { ...prev, policy: effectiveSaved } : prev))
        toast.success(
          label || `智能调控策略已保存（模式：${MODE_LABELS[effectiveSaved.mode] ?? effectiveSaved.mode}）`,
        )
        await loadOverview(true)
      } catch (e) {
        if (overridePolicy && prevPolicy) {
          setPolicyDraft(prevPolicy)
        }
        toast.error((e as Error).message || "保存智能调控策略失败")
      } finally {
        setSavingPolicy(false)
      }
    },
    [loadOverview, overview?.policy, policyDraft],
  )

  const handleRunNow = useCallback(async () => {
    setRunningCycle(true)
    try {
      const res = await apiFetch<OHLaoAutopilotRunResult>("/ohlao/autopilot/run", { method: "POST" })
      toast.success(
        `巡检完成，自动执行 ${res.auto_applied_count} 项，新增提示与待办 ${res.pending_created} 项`,
      )
      await loadOverview(true)
    } catch (e) {
      toast.error((e as Error).message || "执行巡检失败")
    } finally {
      setRunningCycle(false)
    }
  }, [loadOverview])

  const handleClearPending = useCallback(() => {
    const total = overview?.pending_actions?.length ?? 0
    if (total === 0) {
      toast.info("当前没有待办建议")
      return
    }
    if (pendingClearTimerRef.current) {
      window.clearTimeout(pendingClearTimerRef.current.timer)
      pendingClearTimerRef.current = null
    }
    const snapshot = overview
    setOverview((prev) =>
      prev
        ? {
            ...prev,
            pending_actions: [],
            summary: {
              ...prev.summary,
              pending_action_count: 0,
              p0_pending_count: 0,
            },
          }
        : prev,
    )

    const commitClear = () => {
      pendingClearTimerRef.current = null
      setClearingPending(true)
      void apiFetch<{ cleared: number; dismissed_until: string }>("/ohlao/autopilot/clear", {
        method: "POST",
        body: JSON.stringify({}),
      })
        .then(() => loadOverview(true))
        .catch((e) => {
          if (snapshot) setOverview(snapshot)
          toast.error((e as Error).message || "清理待办失败，已自动恢复")
        })
        .finally(() => {
          setClearingPending(false)
        })
    }

    const timer = window.setTimeout(commitClear, 5200)
    pendingClearTimerRef.current = { timer, flush: commitClear }
    toastWithUndo(`已清理全部 ${total} 条待办建议（24 小时内静默）`, {
      label: "撤销清理",
      duration: 5200,
      undo: () => {
        const pending = pendingClearTimerRef.current
        if (pending) {
          window.clearTimeout(pending.timer)
          pendingClearTimerRef.current = null
          if (snapshot) setOverview(snapshot)
          toast.success(`已撤销，恢复 ${total} 条待办建议`)
        }
      },
    })
  }, [loadOverview, overview])

  const handleAction = useCallback(
    async (action: OHLaoAutopilotAction, op: "apply" | "rollback" | "dismiss") => {
      if (op === "dismiss") {
        // 撤销优于确认：先乐观移除，留出 5 秒撤销窗口，超时后再静默提交至后端
        const snapshot = overview
        setOverview((prev) => {
          if (!prev) return prev
          const remaining = (prev.pending_actions ?? []).filter((item) => item.id !== action.id)
          const removedP0 = action.severity === "p0" ? 1 : 0
          return {
            ...prev,
            pending_actions: remaining,
            summary: {
              ...prev.summary,
              pending_action_count: Math.max(0, prev.summary.pending_action_count - 1),
              p0_pending_count: Math.max(0, prev.summary.p0_pending_count - removedP0),
            },
          }
        })

        const commitDismiss = () => {
          pendingDismissTimersRef.current.delete(action.id)
          void apiFetch(`/ohlao/autopilot/actions/${action.id}/dismiss`, { method: "POST" })
            .then(() => loadOverview(true))
            .catch((e) => {
              if (snapshot) setOverview(snapshot)
              toast.error((e as Error).message || "关闭待办失败，已自动恢复")
            })
        }

        const timer = window.setTimeout(commitDismiss, 5000)
        pendingDismissTimersRef.current.set(action.id, { timer, flush: commitDismiss })
        toastWithUndo(`已关闭待办「${action.title}」`, {
          label: "撤销关闭",
          duration: 5000,
          undo: () => {
            const entry = pendingDismissTimersRef.current.get(action.id)
            if (entry) {
              window.clearTimeout(entry.timer)
              pendingDismissTimersRef.current.delete(action.id)
              if (snapshot) setOverview(snapshot)
              toast.success("已恢复该待办")
            }
          },
        })
        return
      }

      const snapshot = overview
      setBusyActionID(action.id)
      // 乐观更新：即刻响应界面，失败精准回滚
      if (op === "apply") {
        setOverview((prev) => {
          if (!prev) return prev
          const remaining = (prev.pending_actions ?? []).filter((item) => item.id !== action.id)
          const removedP0 = action.severity === "p0" ? 1 : 0
          const appliedEntry: OHLaoAutopilotAction = {
            ...action,
            status: "applied",
            can_rollback: false,
            updated_at: new Date().toISOString(),
          }
          return {
            ...prev,
            pending_actions: remaining,
            recent_auto_actions: [appliedEntry, ...(prev.recent_auto_actions ?? []).filter((item) => item.id !== action.id)],
            summary: {
              ...prev.summary,
              pending_action_count: Math.max(0, prev.summary.pending_action_count - 1),
              p0_pending_count: Math.max(0, prev.summary.p0_pending_count - removedP0),
            },
          }
        })
      } else if (op === "rollback") {
        setOverview((prev) =>
          prev
            ? {
                ...prev,
                recent_auto_actions: (prev.recent_auto_actions ?? []).map((item) =>
                  item.id === action.id ? { ...item, status: "rolled_back", can_rollback: false } : item,
                ),
              }
            : prev,
        )
      }

      try {
        await apiFetch(`/ohlao/autopilot/actions/${action.id}/${op}`, { method: "POST" })
        if (op === "apply") {
          toast.success("已执行该优化动作", {
            duration: 6000,
            action: {
              label: "一键回滚",
              onClick: () => {
                void handleAction({ ...action, can_rollback: true }, "rollback")
              },
            },
          })
        } else {
          toast.success("已一键回滚至操作前状态")
        }
        await loadOverview(true)
      } catch (e) {
        if (snapshot) setOverview(snapshot)
        toast.error((e as Error).message || "操作结果待核对，请查看执行审计")
        await loadOverview(true)
      } finally {
        setBusyActionID(null)
      }
    },
    [loadOverview, overview],
  )

  const handleTogglePriorityLock = useCallback(
    async (groupID: number, groupName: string, platform: string, nextLocked: boolean) => {
      if (groupID <= 0) return
      const snapshot = overview
      setBusyLockGroupID(groupID)
      setOverview((prev) => {
        if (!prev) return prev
        const prevPending = prev.pending_actions ?? []
        const remainingPending = nextLocked
          ? prevPending.filter((item) => !(item.kind === "priority_inverted" && item.group_id === groupID))
          : prevPending
        const removedCount = prevPending.length - remainingPending.length
        const nextMatrix = (prev.matrix ?? []).map((row) => {
          if (row.group_id !== groupID) return row
          const rowIssues = row.issues ?? []
          return {
            ...row,
            priority_order_locked: nextLocked,
            priority_inverted: nextLocked ? false : row.priority_inverted,
            issues: nextLocked ? rowIssues.filter((msg) => !msg.includes("优先级倒挂")) : rowIssues,
          }
        })
        return {
          ...prev,
          matrix: nextMatrix,
          pending_actions: remainingPending,
          summary: {
            ...prev.summary,
            pending_action_count: Math.max(0, prev.summary.pending_action_count - removedCount),
            priority_invert_count: nextMatrix.filter((r) => r.priority_inverted).length,
          },
        }
      })
      try {
        await apiFetch(`/ohlao/autopilot/contracts/${groupID}`, {
          method: "PUT",
          body: JSON.stringify({
            group_name: groupName,
            platform,
            priority_order_locked: nextLocked,
          }),
        })
        toast.success(
          nextLocked ? `已锁定「${groupName || `#${groupID}`}」当前优先级编排` : `已解锁「${groupName || `#${groupID}`}」优先级编排`,
          {
            duration: 5000,
            action: {
              label: "撤销",
              onClick: () => {
                void handleTogglePriorityLock(groupID, groupName, platform, !nextLocked)
              },
            },
          },
        )
        await loadOverview(true)
      } catch (e) {
        if (snapshot) setOverview(snapshot)
        toast.error((e as Error).message || "更新分组编排锁失败")
      } finally {
        setBusyLockGroupID(null)
      }
    },
    [loadOverview, overview],
  )

  const handleSendDigest = useCallback(async (kind: "morning" | "evening") => {
    setSendingDigest(kind)
    try {
      const res = await apiFetch<{ subject: string; sent: boolean }>("/ohlao/autopilot/digest/send", {
        method: "POST",
        body: JSON.stringify({ kind, send: true }),
      })
      toast.success(`已发送：${res.subject}`)
    } catch (e) {
      toast.error((e as Error).message || "发送简报失败")
    } finally {
      setSendingDigest(null)
    }
  }, [])

  const switchWorkspaceTab = useCallback((next: WorkspaceTab) => {
    runViewTransition(() => setWorkspaceTab(next))
  }, [])

  const pageCommands = useMemo<PageContextCommand[]>(
    () => [
      {
        id: "autopilot-run-now",
        title: "立即执行一次智能调控巡检",
        subtitle: "扫描客户样本毛利、上游报价变动与单点风险",
        keywords: "run patrol 巡检 扫描 立即 止损",
        icon: Play,
        action: () => void handleRunNow(),
      },
      {
        id: "autopilot-only-p0",
        title: "仅查看 P0 紧急待办",
        subtitle: "切换到变动待办箱并过滤 P0 紧急止损项",
        keywords: "p0 urgent 紧急 止损 待办",
        icon: ShieldAlert,
        action: () => {
          switchWorkspaceTab("pending")
          setPendingFilter("p0")
        },
      },
      {
        id: "autopilot-tab-matrix",
        title: "切换到分组体检矩阵",
        subtitle: "审阅全站分组最坏毛利与独立上游厂商数量",
        keywords: "matrix 分组 体检 矩阵 单点 容灾",
        icon: AlertTriangle,
        action: () => switchWorkspaceTab("matrix"),
      },
      {
        id: "autopilot-tab-audit",
        title: "切换到执行审计与回滚",
        subtitle: "查看近期自动止损与人工采纳记录，支持一键回滚",
        keywords: "audit rollback 审计 回滚 记录",
        icon: RotateCcw,
        action: () => switchWorkspaceTab("audit"),
      },
      {
        id: "autopilot-send-morning",
        title: "发送值班晨报",
        subtitle: "立即向已配置通知通道推送智能调控汇总简报",
        keywords: "digest morning 晨报 简报 通知",
        icon: Mail,
        action: () => void handleSendDigest("morning"),
      },
    ],
    [handleRunNow, handleSendDigest, switchWorkspaceTab],
  )
  usePageCommands("autopilot", pageCommands)

  const pendingActions = overview?.pending_actions ?? []
  const filteredPending = useMemo(() => {
    const kw = pendingSearch.trim().toLowerCase()
    return pendingActions.filter((item) => {
      if (pendingFilter !== "all" && item.severity !== pendingFilter) return false
      if (pendingKind !== "all" && pendingKindBucket(item) !== pendingKind) return false
      if (!kw) return true
      return `${item.title} ${item.summary} ${item.group_name ?? ""} ${item.channel_name ?? ""}`.toLowerCase().includes(kw)
    })
  }, [pendingActions, pendingFilter, pendingKind, pendingSearch])

  const matrixRows = overview?.matrix ?? []
  const filteredMatrix = useMemo(() => {
    const kw = matrixSearch.trim().toLowerCase()
    return matrixRows.filter((row) => {
      if (matrixFilter === "single" && !row.single_provider_risk) return false
      if (matrixFilter === "issues" && !((row.issues?.length ?? 0) > 0 || row.single_provider_risk)) return false
      if (!kw) return true
      return `${row.group_name} ${row.platform} #${row.group_id} ${(row.issues ?? []).join(" ")}`.toLowerCase().includes(kw)
    })
  }, [matrixFilter, matrixRows, matrixSearch])

  const auditActions = overview?.recent_auto_actions ?? []

  useEffect(() => {
    setPendingPage(1)
  }, [pendingFilter, pendingKind, pendingSearch, pendingPageSize])

  useEffect(() => {
    setMatrixPage(1)
  }, [matrixFilter, matrixSearch, matrixPageSize])

  useEffect(() => {
    if (!highlightGroupID || !overview || scrolledToHighlightRef.current === highlightGroupID) return
    const inPending = pendingActions.some((a) => a.group_id === highlightGroupID)
    const matrixIndex = matrixRows.findIndex((r) => r.group_id === highlightGroupID)
    if (!inPending && matrixIndex >= 0) {
      setWorkspaceTab("matrix")
      setMatrixPage(Math.floor(matrixIndex / matrixPageSize) + 1)
    } else if (inPending) {
      const pendingIndex = pendingActions.findIndex((a) => a.group_id === highlightGroupID)
      if (pendingIndex >= 0) {
        setPendingPage(Math.floor(pendingIndex / pendingPageSize) + 1)
      }
    }
    scrolledToHighlightRef.current = highlightGroupID
  }, [highlightGroupID, overview, pendingActions, matrixRows, matrixPageSize, pendingPageSize])

  useEffect(() => {
    if (!highlightGroupID || workspaceTab !== "matrix") return
    const target = highlightedRowRef.current
    if (target && typeof target.scrollIntoView === "function") {
      target.scrollIntoView({ behavior: "smooth", block: "center" })
    }
  }, [highlightGroupID, workspaceTab, matrixPage])

  const pendingTotalPages = Math.max(1, Math.ceil(filteredPending.length / pendingPageSize))
  const safePendingPage = Math.min(pendingPage, pendingTotalPages)
  const visiblePending = filteredPending.slice(
    (safePendingPage - 1) * pendingPageSize,
    safePendingPage * pendingPageSize,
  )

  const inspectedIndex = useMemo(
    () => (inspectedActionID == null ? -1 : filteredPending.findIndex((item) => item.id === inspectedActionID)),
    [filteredPending, inspectedActionID],
  )
  const inspectedAction = inspectedIndex >= 0 ? filteredPending[inspectedIndex] : null

  const advanceAfterTriage = useCallback(
    (currentId: number) => {
      const idx = filteredPending.findIndex((item) => item.id === currentId)
      if (idx < 0) {
        setInspectedActionID(null)
        return
      }
      const next = filteredPending[idx + 1] ?? filteredPending[idx - 1] ?? null
      setInspectedActionID(next ? next.id : null)
    },
    [filteredPending],
  )

  const matrixTotalPages = Math.max(1, Math.ceil(filteredMatrix.length / matrixPageSize))
  const safeMatrixPage = Math.min(matrixPage, matrixTotalPages)
  const visibleMatrix = filteredMatrix.slice(
    (safeMatrixPage - 1) * matrixPageSize,
    safeMatrixPage * matrixPageSize,
  )

  const auditTotalPages = Math.max(1, Math.ceil(auditActions.length / auditPageSize))
  const safeAuditPage = Math.min(auditPage, auditTotalPages)
  const visibleAudits = auditActions.slice(
    (safeAuditPage - 1) * auditPageSize,
    safeAuditPage * auditPageSize,
  )

  if (loading && !overview) {
    return <PageLoading />
  }
  if (error && !overview) {
    return <ErrorAlert title="读取智能调控状态失败" message={error} onRetry={() => void loadOverview()} />
  }

  const sum = overview?.summary ?? {
    total_groups: 0,
    single_provider_count: 0,
    priority_invert_count: 0,
    cost_drag_count: 0,
    empty_model_map_count: 0,
    pending_action_count: 0,
    p0_pending_count: 0,
    auto_applied_24h: 0,
  }

  return (
    <div className="space-y-4">
      {(overview?.guard_active_vendors?.length ?? 0) > 0 ? (
        <div className="flex flex-wrap items-center gap-2 ops-panel-radius border border-warning/35 bg-warning/10 px-3.5 py-2 text-xs text-warning">
          <ShieldCheck className="size-4 shrink-0" />
          <span>
            官方状态异常保护生效中：{overview!.guard_active_vendors!.map((v) => v.toUpperCase()).join(" / ")}（已暂停非确凿波动类误杀，仅保留成本倒挂与上游确凿失效止损）
          </span>
        </div>
      ) : null}

      {/* 紧凑 Hero 态势条：主次分明（待办/P0 Hero + 24h 自动止损 + 4 项风险快筛胶囊），抬升变动待办箱至首屏 */}
      <div className="grid grid-cols-1 gap-2.5 lg:grid-cols-12">
        <div
          className={cn(
            "ops-surface flex flex-col justify-between gap-2 ops-panel-radius border px-4 py-3 lg:col-span-5",
            workspaceTab === "pending" && pendingKind === "all"
              ? "border-brand/45"
              : "border-border/80",
          )}
        >
          <div className="flex items-start justify-between gap-3">
            <button
              type="button"
              onClick={() => {
                setWorkspaceTab("pending")
                setPendingFilter("all")
                setPendingKind("all")
              }}
              title="点击查看全部待办变动建议"
              className="group min-w-0 flex-1 cursor-pointer text-left focus-visible:outline-none"
            >
              <div className="flex items-center gap-1.5 text-xs text-muted-foreground">
                <ShieldAlert className={cn("size-3.5", sum.p0_pending_count > 0 ? "text-danger" : "text-warning")} />
                <span>待办建议</span>
                <span className="text-muted-foreground/65">· {sum.total_groups} 个盈利分组</span>
              </div>
              <div className="mt-1 flex flex-wrap items-baseline gap-2.5">
                <span
                  className={cn(
                    "font-mono text-2xl font-semibold leading-none tracking-tight tabular-nums",
                    sum.p0_pending_count > 0
                      ? "text-danger"
                      : sum.pending_action_count > 0
                        ? "text-warning"
                        : "text-success",
                  )}
                >
                  {sum.pending_action_count}
                </span>
                <span className="text-xs text-muted-foreground">
                  {sum.p0_pending_count > 0 ? `含 ${sum.p0_pending_count} 条 P0 紧急` : "可一键采纳"}
                </span>
              </div>
            </button>
            <div className="flex shrink-0 items-center gap-1.5">
              {sum.p0_pending_count > 0 ? (
                <Button
                  type="button"
                  size="sm"
                  variant={workspaceTab === "pending" && pendingFilter === "p0" ? "default" : "outline"}
                  className={cn(
                    "h-7 gap-1 ops-radius px-2.5 text-xs",
                    !(workspaceTab === "pending" && pendingFilter === "p0") && "border-danger/40 text-danger hover:bg-danger/10",
                  )}
                  onClick={() => {
                    setWorkspaceTab("pending")
                    setPendingFilter((prev) => (prev === "p0" ? "all" : "p0"))
                    setPendingKind("all")
                  }}
                >
                  P0 紧急 {sum.p0_pending_count}
                </Button>
              ) : null}
            </div>
          </div>
        </div>

        <KpiMetricCard
          className="ops-surface lg:col-span-3"
          label="24h 自动止损"
          value={sum.auto_applied_24h}
          tone="brand"
          hint={`10m 熔断配额 ${overview?.blast_radius_used_10m ?? 0}/${policyDraft?.blast_radius_max_per_10m ?? 6}`}
          icon={<Bot className="size-3.5 text-brand" />}
          title="点击查看执行审计与回滚记录"
          active={workspaceTab === "audit"}
          onClick={() => setWorkspaceTab("audit")}
        />

        <div className="ops-surface flex flex-col justify-between gap-1.5 ops-panel-radius border px-3 py-2.5 lg:col-span-4">
          <div className="flex items-center justify-between text-xs text-muted-foreground">
            <span>分组健康风险快筛</span>
            <ShieldCheck className="size-3.5 text-success" />
          </div>
          <div className="grid grid-cols-2 gap-1.5">
            {(
              [
                {
                  key: "single",
                  label: "单点上游",
                  count: sum.single_provider_count,
                  tone: sum.single_provider_count > 0 ? "text-danger" : "text-success",
                  active: workspaceTab === "matrix" && matrixFilter === "single",
                  title: "点击查看分组体检矩阵中的单点上游组",
                  onClick: () => {
                    setWorkspaceTab("matrix")
                    setMatrixFilter("single")
                  },
                },
                {
                  key: "priority",
                  label: "优先级倒挂",
                  count: sum.priority_invert_count,
                  tone: sum.priority_invert_count > 0 ? "text-warning" : "text-muted-foreground",
                  active: workspaceTab === "pending" && pendingKind === "priority",
                  title: "点击筛选优先级倒挂待办建议",
                  onClick: () => {
                    setWorkspaceTab("pending")
                    setPendingKind((prev) => (prev === "priority" ? "all" : "priority"))
                  },
                },
                {
                  key: "cost_drag",
                  label: "贵杂号拖累",
                  count: sum.cost_drag_count,
                  tone: sum.cost_drag_count > 0 ? "text-warning" : "text-muted-foreground",
                  active: workspaceTab === "pending" && pendingKind === "cost_drag",
                  title: "点击筛选贵杂号拖累待办建议",
                  onClick: () => {
                    setWorkspaceTab("pending")
                    setPendingKind((prev) => (prev === "cost_drag" ? "all" : "cost_drag"))
                  },
                },
                {
                  key: "empty_map",
                  label: "空白映射",
                  count: sum.empty_model_map_count,
                  tone: sum.empty_model_map_count > 0 ? "text-warning" : "text-muted-foreground",
                  active: workspaceTab === "matrix" && matrixFilter === "issues",
                  title: "点击查看分组体检矩阵中的异常分组",
                  onClick: () => {
                    setWorkspaceTab("matrix")
                    setMatrixFilter("issues")
                  },
                },
              ] as const
            ).map((pill) => (
              <button
                key={pill.key}
                type="button"
                title={pill.title}
                aria-pressed={pill.active}
                onClick={pill.onClick}
                className={cn(
                  "flex cursor-pointer items-center justify-between gap-1.5 ops-radius border px-2 py-1 text-xs transition-colors",
                  pill.active
                    ? "border-brand/50 bg-brand/10 font-medium text-foreground"
                    : "border-border/70 bg-background/60 text-muted-foreground hover:bg-[var(--ops-state-hover)] hover:text-foreground",
                )}
              >
                <span className="truncate">{pill.label}</span>
                <span className={cn("font-mono font-semibold tabular-nums", pill.tone)}>{pill.count}</span>
              </button>
            ))}
          </div>
        </div>
      </div>

      {/* 统一自动化规则总控：3 档场景预设 + 4 块平级独立护栏卡片 */}
      {policyDraft ? (
        <AutopilotRulesPanel
          policyDraft={policyDraft}
          setPolicyDraft={setPolicyDraft}
          policyDirty={policyDirty}
          savingPolicy={savingPolicy}
          onSavePolicy={(next, label) => void handleSavePolicy(next, label)}
          onResetPolicy={() => overview?.policy && setPolicyDraft(overview.policy)}
          blastRadiusTripped={Boolean(overview?.blast_radius_tripped)}
          writeDisabled={Boolean(overview?.write_disabled)}
          runningCycle={runningCycle}
          onRunNow={() => void handleRunNow()}
          sendingDigest={sendingDigest}
          onSendDigest={(kind) => void handleSendDigest(kind)}
          initialFocus={initialFocus}
          renderAutoPricingPanel={renderAutoPricingPanel}
          renderAdaptiveDispatchPanel={renderAdaptiveDispatchPanel}
          renderAIAdvisorPanel={renderAIAdvisorPanel}
        />
      ) : null}

      {/* 聚焦三页签主工作区：彻底收拢长页面，一屏掌控待办、体检矩阵与审计回滚 */}
      <Card className="ops-surface gap-0 ops-panel-radius border py-0 shadow-none">
        <CardHeader className="flex flex-col gap-3 border-b border-border/70 px-4 py-3 lg:flex-row lg:items-center lg:justify-between">
          <Segmented
            ariaLabel="智能调控主工作区"
            value={workspaceTab}
            onValueChange={switchWorkspaceTab}
            options={[
              {
                value: "pending",
                label: (
                  <span className="inline-flex items-center gap-1.5">
                    <span>变动待办箱</span>
                    <span className="font-mono text-xs opacity-80 tabular-nums">{pendingActions.length}</span>
                  </span>
                ),
              },
              {
                value: "matrix",
                label: (
                  <span className="inline-flex items-center gap-1.5">
                    <span>分组体检矩阵</span>
                    <span className="font-mono text-xs opacity-80 tabular-nums">{matrixRows.length}</span>
                  </span>
                ),
              },
              {
                value: "audit",
                label: (
                  <span className="inline-flex items-center gap-1.5">
                    <span>执行审计与回滚</span>
                    <span className="font-mono text-xs opacity-80 tabular-nums">{auditActions.length}</span>
                  </span>
                ),
              },
            ]}
          />

          {workspaceTab === "pending" ? (
            <div className="flex flex-wrap items-center gap-2">
              <SearchInput
                value={pendingSearch}
                onChange={setPendingSearch}
                placeholder="搜分组、账号或建议…"
                className="w-44"
              />
              <Select value={pendingKind} onValueChange={(v) => setPendingKind(v as PendingKindFilter)}>
                <SelectTrigger size="sm" className="h-8 min-w-28 ops-radius text-xs" aria-label="按建议类型筛选">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent align="end">
                  <SelectItem value="all">全部类型</SelectItem>
                  <SelectItem value="loss">客户样本亏损</SelectItem>
                  <SelectItem value="low_margin">客户样本低毛利</SelectItem>
                  <SelectItem value="margin_observation">轻微负毛利观察</SelectItem>
                  <SelectItem value="price_increase">上游涨价</SelectItem>
                  <SelectItem value="legacy_cost">旧口径成本记录</SelectItem>
                  <SelectItem value="single_provider">单点风险</SelectItem>
                  <SelectItem value="priority">优先级倒挂</SelectItem>
                  <SelectItem value="cost_drag">贵杂号拖累</SelectItem>
                  <SelectItem value="other">其他建议</SelectItem>
                </SelectContent>
              </Select>
              <Segmented
                value={pendingFilter}
                onValueChange={setPendingFilter}
                ariaLabel="待办紧急度筛选"
                options={[
                  { value: "all", label: "全部" },
                  { value: "p0", label: "仅 P0" },
                  { value: "p1", label: "仅 P1" },
                ]}
              />
              <Button
                type="button"
                variant="outline"
                size="sm"
                className="h-8 gap-1.5 ops-radius text-xs text-danger hover:text-danger"
                disabled={clearingPending || pendingActions.length === 0}
                title="清理当前全部待办建议；24 小时内不重复生成，不修改上游"
                onClick={() => void handleClearPending()}
              >
                <Trash2 className="size-3.5" />
                {clearingPending ? "清理中…" : "一键清理"}
              </Button>
            </div>
          ) : workspaceTab === "matrix" ? (
            <div className="flex flex-wrap items-center gap-2">
              <SearchInput
                value={matrixSearch}
                onChange={setMatrixSearch}
                placeholder="搜分组名或平台…"
                className="w-44"
              />
              <Segmented
                value={matrixFilter}
                onValueChange={setMatrixFilter}
                ariaLabel="体检矩阵筛选"
                options={[
                  { value: "all", label: "全部分组" },
                  { value: "issues", label: "仅看风险" },
                  { value: "single", label: "单点上游" },
                ]}
              />
            </div>
          ) : (
            <span className="text-xs text-muted-foreground">
            最近自动止损、人工采纳与关闭流水；执行记录支持安全回滚
            </span>
          )}
        </CardHeader>

        {workspaceTab === "pending" ? (
          <CardContent className="p-0">
            {filteredPending.length === 0 ? (
              <div className="p-4">
                <EmptyState
                  compact
                  title={pendingActions.length === 0 ? "当前无待处理变动建议" : "当前筛选条件下无待办"}
                  description={
                    pendingActions.length === 0
                      ? "当前没有待处理提示，采样不足的分组尚不作毛利结论。"
                      : "可重置筛选条件查看全部待办建议。"
                  }
                  action={
                    pendingActions.length > 0 ? (
                      <Button
                        type="button"
                        variant="outline"
                        size="sm"
                        onClick={() => {
                          setPendingFilter("all")
                          setPendingKind("all")
                          setPendingSearch("")
                        }}
                      >
                        重置筛选
                      </Button>
                    ) : undefined
                  }
                />
              </div>
            ) : (
              <>
                <div className="divide-y divide-border/60">
                  {(() => {
                    const firstExecutableID = visiblePending.find(
                      (a) => !(a.kind === "model_drift" || parseActionOp(a) === "sync_group_models") && isExecutableAutopilotAction(a),
                    )?.id
                    return visiblePending.map((act) => {
                    const isHighlighted = Boolean(highlightGroupID && act.group_id === highlightGroupID)
                    const isPrimaryExecutable = act.id === firstExecutableID
                    const hasDetail = Boolean(act.group_name || act.channel_name || act.account_name || act.account_id)
                    const expanded = Boolean(expandedActionIDs[act.id])
                    return (
                      <div
                        key={act.id}
                        className={cn(
                          "flex flex-col gap-2.5 px-4 py-3 transition-colors hover:bg-[var(--ops-state-hover)] sm:flex-row sm:items-center sm:justify-between",
                          isHighlighted && "bg-brand/6 ring-1 ring-inset ring-brand/35",
                        )}
                      >
                        <div className="min-w-0 space-y-1">
                          <div className="flex flex-wrap items-center gap-2">
                            <UiBadge
                              variant="dot"
                              tone={SEVERITY_TONE[act.severity] ?? "neutral"}
                              className="uppercase"
                            >
                              {act.severity}
                            </UiBadge>
                            <span className="text-sm font-medium text-foreground">{act.kind === "real_cost_surge" ? `旧口径成本记录 · ${act.account_name || act.group_name}` : act.title}</span>
                            {isHighlighted ? (
                              <UiBadge variant="dot" tone="accent">
                                通知定位
                              </UiBadge>
                            ) : null}
                            <span className="text-xs text-muted-foreground" title={costHintSampleTime(act) ?? act.updated_at}>
                              {costHintSampleTime(act) ? `最新样本 ${relativeTime(costHintSampleTime(act)!)}` : `记录更新 ${relativeTime(act.updated_at)}`}
                            </span>
                            {hasDetail ? (
                              <button
                                type="button"
                                aria-expanded={expanded}
                                onClick={() =>
                                  setExpandedActionIDs((prev) => ({ ...prev, [act.id]: !prev[act.id] }))
                                }
                                className="inline-flex cursor-pointer items-center gap-0.5 rounded px-1.5 py-0.5 text-xs text-muted-foreground transition-colors hover:bg-[var(--ops-state-hover)] hover:text-foreground"
                              >
                                <span>{expanded ? "收起详情" : "详情"}</span>
                                {expanded ? <ChevronUp className="size-3" /> : <ChevronDown className="size-3" />}
                              </button>
                            ) : null}
                          </div>
                          <p className="text-[0.8125rem] leading-5 text-muted-foreground">
                            {act.kind === "real_cost_surge" ? "该记录由旧版成本偏移规则生成，不能代表当前亏损或上游涨价。新巡检取得对应客户样本后会重新分类并结案。" : act.summary}
                          </p>
                          {expanded ? (
                            <div className="mt-1.5 flex flex-wrap items-center gap-x-4 gap-y-1 ops-radius border border-border/60 bg-muted/25 px-3 py-2 text-xs text-muted-foreground">
                              {act.group_name ? (
                                <span>
                                  目标分组：<strong className="font-medium text-foreground">{act.group_name}</strong>
                                  {act.group_id ? ` (#${act.group_id})` : ""}
                                </span>
                              ) : null}
                              {act.channel_name ? (
                                <span>
                                  上游渠道：<strong className="font-medium text-foreground">{act.channel_name}</strong>
                                </span>
                              ) : null}
                              {act.account_name || act.account_id ? (
                                <span>
                                  关联账号：
                                  <strong className="font-mono font-medium text-foreground">
                                    {act.account_name || `#${act.account_id}`}
                                  </strong>
                                </span>
                              ) : null}
                              <span>规则类型：{ACTION_KIND_LABELS[act.kind] ?? act.kind}</span>
                            </div>
                          ) : null}
                        </div>
                        <div className="flex shrink-0 items-center gap-1.5">
                          <Button
                            type="button"
                            size="sm"
                            variant="ghost"
                            className="h-8 gap-1 ops-radius px-2 text-xs text-muted-foreground hover:text-foreground"
                            onClick={() => setInspectedActionID(act.id)}
                            aria-label={`抽屉巡检 ${act.title}`}
                            title="打开右侧抽屉逐条巡检（支持 [ / ] 切换）"
                          >
                            <PanelRightOpen className="size-3.5" />
                            <span>巡检</span>
                          </Button>
                          {act.kind === "model_drift" || parseActionOp(act) === "sync_group_models" ? (
                            <Button size="sm" variant="outline" disabled={!(act.group_id > 0)} onClick={() => setModelGroup(act)}>
                              检查上游模型
                            </Button>
                          ) : isExecutableAutopilotAction(act) ? (
                            <Button
                              type="button"
                              size="sm"
                              variant={isPrimaryExecutable ? "default" : "outline"}
                              className="h-8 gap-1.5 ops-radius px-3 text-xs"
                              disabled={busyActionID === act.id || overview?.write_disabled}
                              title={overview?.write_disabled ? "当前已开启 Sub2API 只读保护，暂不可执行写回" : "采纳该建议"}
                              onClick={() => void handleAction(act, "apply")}
                            >
                              <Check className="size-3.5" />
                              一键采纳
                            </Button>
                          ) : (() => {
                            const dest = advisoryActionDestination(act)
                            if (!dest) return null
                            if (dest.openSupply && act.group_id > 0) {
                              return (
                                <Button
                                  type="button"
                                  size="sm"
                                  variant="outline"
                                  className="h-8 gap-1.5 ops-radius px-3 text-xs"
                                  onClick={() => {
                                    setSupplyInitialQuery(parseActionUpstreamGroup(act))
                                    setSupplyAutoOpenGroupID(act.group_id)
                                    switchWorkspaceTab("matrix")
                                  }}
                                >
                                  <ExternalLink className="size-3.5" />
                                  {dest.label}
                                </Button>
                              )
                            }
                            return (
                              <Button
                                asChild
                                size="sm"
                                variant="outline"
                                className="h-8 gap-1.5 ops-radius px-3 text-xs"
                              >
                                <RouterSafeLink to={dest.to}>
                                  <ExternalLink className="size-3.5" />
                                  {dest.label}
                                </RouterSafeLink>
                              </Button>
                            )
                          })()}
                          {act.kind === "priority_inverted" && act.group_id > 0 ? (
                            <Button
                              type="button"
                              size="sm"
                              variant="outline"
                              className="h-8 gap-1 ops-radius px-2.5 text-xs text-muted-foreground hover:text-foreground"
                              disabled={busyLockGroupID === act.group_id}
                              title="尊重当前手工优先级顺序，锁定后巡检不再提醒该组优先级倒挂"
                              onClick={() => {
                                const matrixRow = matrixRows.find((r) => r.group_id === act.group_id)
                                void handleTogglePriorityLock(
                                  act.group_id,
                                  act.group_name || matrixRow?.group_name || "",
                                  matrixRow?.platform || "",
                                  true,
                                )
                              }}
                            >
                              <Lock className="size-3.5" />
                              锁定编排
                            </Button>
                          ) : null}
                          <Button
                            type="button"
                            size="sm"
                            variant="ghost"
                            className="h-8 ops-radius px-2 text-xs text-muted-foreground"
                            disabled={busyActionID === act.id}
                            onClick={() => void handleAction(act, "dismiss")}
                            aria-label="关闭该待办"
                            title="关闭该待办；保留审计记录，不会修改上游（5 秒内可撤销）"
                          >
                            <X className="size-3.5" />
                          </Button>
                        </div>
                      </div>
                    )
                  })
                  })()}
                </div>
                <DataPagination
                  page={safePendingPage}
                  pageSize={pendingPageSize}
                  total={filteredPending.length}
                  pageSizeOptions={PENDING_PAGE_SIZES}
                  onPageChange={setPendingPage}
                  onPageSizeChange={(next) => {
                    setPendingPageSize(next)
                    setPendingPage(1)
                  }}
                  itemLabel="条待办"
                />
              </>
            )}
          </CardContent>
        ) : workspaceTab === "matrix" ? (
          <CardContent className="p-0">
            {filteredMatrix.length === 0 ? (
              <div className="p-4">
                <EmptyState
                  compact
                  title={matrixRows.length === 0 ? "暂无活跃盈利分组数据" : "当前筛选下无异常分组"}
                  description={matrixRows.length === 0 ? (overview?.sub2api_error || "请检查 Sub2API 数据库连接。") : "所有分组均满足当前筛选健康标准。"}
                />
              </div>
            ) : (
              <>
                <div className="overflow-x-auto">
                  <Table className="w-full min-w-[940px] table-fixed" ariaLabel="分组体检矩阵">
                    <colgroup>
                      <col className="w-[24%]" />
                      <col className="w-[12%]" />
                      <col className="w-[17%]" />
                      <col className="w-[14%]" />
                      <col className="w-[33%]" />
                    </colgroup>
                    <TableHeader className="bg-muted/35">
                      <TableRow>
                        <TableHead className="pl-4">分组 / 平台</TableHead>
                        <TableHead className="text-right">售价 / 净售价</TableHead>
                        <TableHead className="text-right">成本区间 (最坏毛利)</TableHead>
                        <TableHead className="text-center">独立上游厂商</TableHead>
                        <TableHead className="pr-4">体检诊断与推荐备胎</TableHead>
                      </TableRow>
                    </TableHeader>
                    <TableBody>
                      {visibleMatrix.map((row) => {
                        const isHighlighted = Boolean(highlightGroupID && highlightGroupID === row.group_id)
                        return (
                          <TableRow
                            key={row.group_id}
                            ref={isHighlighted ? highlightedRowRef : undefined}
                            className={cn(isHighlighted && "bg-brand/8 ring-1 ring-inset ring-brand/40")}
                          >
                            <TableCell className="whitespace-normal pl-4 align-middle">
                              <div className="flex flex-wrap items-center gap-1.5 text-sm font-medium text-foreground">
                                <span className="truncate" title={row.group_name}>{row.group_name}</span>
                                <UiBadge variant="quiet" mono>
                                  #{row.group_id} · {row.platform}
                                </UiBadge>
                                {isHighlighted ? (
                                  <UiBadge variant="dot" tone="accent">
                                    通知定位
                                  </UiBadge>
                                ) : null}
                                {row.priority_order_locked ? (
                                  <button
                                    type="button"
                                    disabled={busyLockGroupID === row.group_id}
                                    onClick={() => void handleTogglePriorityLock(row.group_id, row.group_name, row.platform, false)}
                                    title="当前已锁定手工优先级顺序，点击解锁恢复倒挂检测"
                                    className="inline-flex cursor-pointer items-center gap-1 ops-radius border border-border/80 bg-muted/50 px-2 py-0.5 text-xs text-muted-foreground transition-colors hover:border-[var(--ops-state-hover-border)] hover:text-foreground"
                                  >
                                    <Lock className="size-3" />
                                    编排已锁定
                                    <Unlock className="size-3 text-muted-foreground" />
                                  </button>
                                ) : null}
                              </div>
                              {(row.capability_tags?.length ?? 0) > 0 ? (
                                <div className="mt-1 flex flex-wrap gap-1.5">
                                  {(row.capability_tags ?? []).map((t) => (
                                    <span key={t} className="text-xs text-muted-foreground">
                                      #{t}
                                    </span>
                                  ))}
                                </div>
                              ) : null}
                            </TableCell>
                            <TableCell className="text-right align-middle tabular-nums">
                              <div className="font-mono text-sm font-semibold text-foreground">{row.sell_rate.toFixed(4)}×</div>
                              <div className="mt-0.5 font-mono text-xs text-muted-foreground">净 {row.net_sell_rate.toFixed(4)}×</div>
                            </TableCell>
                            <TableCell className="text-right align-middle tabular-nums">
                              <div className="font-mono text-sm text-foreground">
                                {row.min_cost.toFixed(3)} ~ {row.max_cost.toFixed(3)}×
                              </div>
                              <div
                                className={cn(
                                  "mt-0.5 text-xs font-semibold",
                                  row.worst_net_margin_pct < (policyDraft?.min_net_margin_pct ?? 5)
                                    ? "text-danger"
                                    : row.worst_net_margin_pct < 15
                                      ? "text-warning"
                                      : "text-success",
                                )}
                              >
                                默认毛利 {row.worst_net_margin_pct.toFixed(1)}%
                              </div>
                              <div className="mt-1 text-xs font-semibold">
                                保守毛利 {row.conservative_margin_pct == null ? "待核" : `${row.conservative_margin_pct.toFixed(1)}%`}
                              </div>
                            </TableCell>
                            <TableCell className="text-center align-middle tabular-nums">
                              <UiBadge
                                variant="dot"
                                mono
                                tone={row.single_provider_risk ? "danger" : "success"}
                              >
                                {row.unique_providers} / {row.min_unique_providers} 家 ({row.active_accounts}号)
                              </UiBadge>
                            </TableCell>
                            <TableCell className="whitespace-normal pr-4 align-middle text-[0.8125rem] leading-5">
                              <SupplyDialog
                                row={row}
                                refresh={() => loadOverview(true)}
                                hintCount={pendingActions.filter((a) => a.kind === "arbitrage_opportunity" && a.group_id === row.group_id).length}
                                autoOpen={supplyAutoOpenGroupID === row.group_id}
                                initialSearch={supplyAutoOpenGroupID === row.group_id ? supplyInitialQuery : undefined}
                                onAutoOpened={() => setSupplyAutoOpenGroupID(null)}
                              />
                              {(row.issues?.length ?? 0) === 0 ? (
                                <span className="font-medium text-success">多厂商且毛利健康</span>
                              ) : (
                                <div className="space-y-1">
                                  {(row.issues ?? []).map((issue) => {
                                    const match = issue.match(/^([^：:]+[：:])\s*(.+)$/)
                                    let displayText = issue
                                    if (match) {
                                      const parts = match[2].split(/[、,，]\s*/).filter(Boolean)
                                      if (parts.length > 3) {
                                        displayText = `${match[1]} ${parts.slice(0, 3).join("、")} 等 ${parts.length} 项`
                                      }
                                    }
                                    return (
                                      <div key={issue} className="text-warning" title={displayText !== issue ? issue : undefined}>
                                        · {displayText}
                                      </div>
                                    )
                                  })}
                                  {row.standby_candidates?.length > 0 ? (
                                    <div className="text-xs text-muted-foreground">
                                      候选备胎：{row.standby_candidates[0].channel_name}·{row.standby_candidates[0].upstream_group}（折后{" "}
                                      {row.standby_candidates[0].effective_ratio.toFixed(4)}×）
                                    </div>
                                  ) : null}
                                  {row.priority_inverted && !row.priority_order_locked ? (
                                    <div className="pt-0.5">
                                      <Button
                                        type="button"
                                        size="sm"
                                        variant="outline"
                                        className="h-6 gap-1 ops-radius px-2 text-xs text-muted-foreground hover:text-foreground"
                                        disabled={busyLockGroupID === row.group_id}
                                        onClick={() => void handleTogglePriorityLock(row.group_id, row.group_name, row.platform, true)}
                                      >
                                        <Lock className="size-3" />
                                        锁定当前顺序
                                      </Button>
                                    </div>
                                  ) : null}
                                </div>
                              )}
                            </TableCell>
                          </TableRow>
                        )
                      })}
                    </TableBody>
                  </Table>
                </div>
                <DataPagination
                  page={safeMatrixPage}
                  pageSize={matrixPageSize}
                  total={filteredMatrix.length}
                  pageSizeOptions={TABLE_PAGE_SIZES}
                  onPageChange={setMatrixPage}
                  onPageSizeChange={(next) => {
                    setMatrixPageSize(next)
                    setMatrixPage(1)
                  }}
                  itemLabel="个分组"
                />
              </>
            )}
          </CardContent>
        ) : (
          <CardContent className="p-0">
            <div className="flex flex-wrap items-center justify-between gap-2 border-b border-border/60 px-4 py-2.5">
              <Segmented
                ariaLabel="审计来源筛选"
                value={auditSource}
                onValueChange={(v) => {
                  setAuditSource(v as AuditSourceFilter)
                  setAuditPage(1)
                }}
                options={[
                  { value: "all", label: "全部来源" },
                  { value: "autopilot", label: `止损与守卫 (${auditActions.length})` },
                  { value: "adaptive", label: `故障避险 (${adaptiveAudit.data?.events?.length ?? 0})` },
                  { value: "auto_pricing", label: `自动调价 (${autoPricingAudit.data?.events?.length ?? 0})` },
                ]}
              />
              <span className="text-xs text-muted-foreground">所有自动写入 Sub2API 的操作统一留痕</span>
            </div>
            {auditSource === "adaptive" ? (
              (adaptiveAudit.data?.events?.length ?? 0) === 0 ? (
                <div className="p-4">
                  <EmptyState compact title="暂无故障避险事件" description="自适应健康调度触发降权、临停或恢复后将在此留痕。" />
                </div>
              ) : (
                <div className="divide-y divide-border/60">
                  {(adaptiveAudit.data?.events ?? []).slice(0, 30).map((ev) => (
                    <div key={ev.id} className="flex flex-col gap-1 px-4 py-2.5 text-xs sm:flex-row sm:items-center sm:justify-between">
                      <div className="min-w-0 space-y-0.5">
                        <div className="flex flex-wrap items-center gap-2">
                          <UiBadge variant="compound" prefix="故障避险">{ev.action}</UiBadge>
                          <span className="font-medium text-foreground">{ev.account_name || `#${ev.account_id}`}</span>
                          <span className="text-muted-foreground">{relativeTime(ev.created_at)}</span>
                        </div>
                        <p className="text-muted-foreground">{ev.reason || `优先级 ${ev.previous_priority} → ${ev.target_priority}`}</p>
                      </div>
                      <UiBadge variant="dot" tone={ev.mode === "observe" ? "neutral" : "success"}>
                        {ev.mode === "observe" ? "演练" : "已生效"}
                      </UiBadge>
                    </div>
                  ))}
                </div>
              )
            ) : auditSource === "auto_pricing" ? (
              (autoPricingAudit.data?.events?.length ?? 0) === 0 ? (
                <div className="p-4">
                  <EmptyState compact title="暂无自动调价记录" description="缺号自动加价或回落原价执行后将在此展示。" />
                </div>
              ) : (
                <div className="divide-y divide-border/60">
                  {(autoPricingAudit.data?.events ?? []).slice(0, 30).map((ev) => (
                    <div key={ev.id} className="flex flex-col gap-1 px-4 py-2.5 text-xs sm:flex-row sm:items-center sm:justify-between">
                      <div className="min-w-0 space-y-0.5">
                        <div className="flex flex-wrap items-center gap-2">
                          <UiBadge variant="compound" prefix="自动调价">{ev.action}</UiBadge>
                          <span className="font-medium text-foreground">{ev.group_name || `分组 #${ev.group_id}`}</span>
                          <span className="font-mono tabular-nums text-muted-foreground">{ev.previous_rate}× → {ev.new_rate}×</span>
                          <span className="text-muted-foreground">{relativeTime(ev.created_at)}</span>
                        </div>
                        <p className="text-muted-foreground">{ev.reason}</p>
                      </div>
                    </div>
                  ))}
                </div>
              )
            ) : auditActions.length === 0 && (adaptiveAudit.data?.events?.length ?? 0) === 0 && (autoPricingAudit.data?.events?.length ?? 0) === 0 ? (
              <div className="p-4">
                <EmptyState
                  compact
                  title="暂无自动处置或自动结案记录"
                  description="自动执行与人工采纳记录汇总于此。"
                />
              </div>
            ) : (
              <>
                <div className="divide-y divide-border/60">
                  {visibleAudits.map((act) => (
                    <div key={act.id} className="flex flex-col gap-2.5 px-4 py-3 sm:flex-row sm:items-center sm:justify-between">
                      <div className="min-w-0 space-y-1">
                        <div className="flex flex-wrap items-center gap-2">
                          <UiBadge
                            variant="dot"
                            tone={
                              act.status === "applying"
                                ? "warning"
                                : act.status === "resolved" || act.status === "auto_applied"
                                  ? "success"
                                  : "neutral"
                            }
                          >
                            {act.status === "resolved"
                              ? "已自动结案"
                              : act.status === "applying"
                                ? "结果待核对 · 自动写入已冻结"
                                : act.status === "auto_applied"
                                  ? ACTION_KIND_LABELS[act.kind] || "自动执行"
                                  : act.status === "rolled_back"
                                    ? "已回滚"
                                    : act.status === "dismissed"
                                      ? "已关闭 · 记录保留"
                                      : "人工采纳"}
                          </UiBadge>
                          <span className="text-sm font-medium text-foreground">{act.title}</span>
                          <span className="text-xs text-muted-foreground">{relativeTime(act.updated_at)}</span>
                        </div>
                        <p className="text-[0.8125rem] leading-5 text-muted-foreground">{act.summary}</p>
                      </div>
                      {act.status === "applying" ? (
                        <Button type="button" size="sm" variant="outline"
                          disabled={busyActionID === act.id}
                          onClick={() => {
                            setBusyActionID(act.id)
                            void apiFetch(`/ohlao/autopilot/actions/${act.id}/dismiss`, {
                              method: "POST", body: JSON.stringify({ reconciled: true }),
                            }).then(() => loadOverview(true))
                              .catch((e) => toast.error((e as Error).message || "解除冻结失败"))
                              .finally(() => setBusyActionID(null))
                          }}>
                          已核对实际状态，解除冻结
                        </Button>
                      ) : act.can_rollback ? (
                        <Button
                          type="button"
                          size="sm"
                          variant="outline"
                          className="h-8 shrink-0 gap-1.5 ops-radius px-2.5 text-xs"
                          disabled={busyActionID === act.id || overview?.write_disabled}
                          onClick={() => void handleAction(act, "rollback")}
                        >
                          <RotateCcw className="size-3.5" />
                          一键回滚
                        </Button>
                      ) : null}
                    </div>
                  ))}
                </div>
                <DataPagination
                  page={safeAuditPage}
                  pageSize={auditPageSize}
                  total={auditActions.length}
                  pageSizeOptions={TABLE_PAGE_SIZES}
                  onPageChange={setAuditPage}
                  onPageSizeChange={(next) => {
                    setAuditPageSize(next)
                    setAuditPage(1)
                  }}
                  itemLabel="条审计"
                />
              </>
            )}
          </CardContent>
        )}
      </Card>
      <UiDrawer
        side="right"
        open={inspectedAction !== null}
        onOpenChange={(open) => {
          if (!open) setInspectedActionID(null)
        }}
        title={
          inspectedAction
            ? inspectedAction.kind === "real_cost_surge"
              ? `旧口径成本记录 · ${inspectedAction.account_name || inspectedAction.group_name}`
              : inspectedAction.title
            : "待办巡检"
        }
        className="w-[min(36rem,95vw)]"
        pager={
          inspectedAction
            ? {
                current: inspectedIndex + 1,
                total: filteredPending.length,
                prevLabel: "上一条",
                nextLabel: "下一条",
                hasPrev: inspectedIndex > 0,
                hasNext: inspectedIndex >= 0 && inspectedIndex < filteredPending.length - 1,
              }
            : undefined
        }
        onPrev={() => {
          if (inspectedIndex > 0) setInspectedActionID(filteredPending[inspectedIndex - 1].id)
        }}
        onNext={() => {
          if (inspectedIndex >= 0 && inspectedIndex < filteredPending.length - 1) {
            setInspectedActionID(filteredPending[inspectedIndex + 1].id)
          }
        }}
        footer={
          inspectedAction ? (
            <div className="flex w-full flex-wrap items-center justify-between gap-2">
              <Button
                type="button"
                size="sm"
                variant="outline"
                className="h-8 gap-1.5 ops-radius text-xs text-muted-foreground hover:text-foreground"
                disabled={busyActionID === inspectedAction.id}
                onClick={() => {
                  const target = inspectedAction
                  advanceAfterTriage(target.id)
                  void handleAction(target, "dismiss")
                }}
              >
                <X className="size-3.5" />
                关闭待办
              </Button>
              <div className="flex flex-wrap items-center gap-2">
                {inspectedAction.kind === "model_drift" || parseActionOp(inspectedAction) === "sync_group_models" ? (
                  <Button
                    type="button"
                    size="sm"
                    variant="outline"
                    disabled={!(inspectedAction.group_id > 0)}
                    onClick={() => {
                      setModelGroup(inspectedAction)
                      setInspectedActionID(null)
                    }}
                  >
                    检查上游模型
                  </Button>
                ) : isExecutableAutopilotAction(inspectedAction) ? (
                  <Button
                    type="button"
                    size="sm"
                    className="h-8 gap-1.5 ops-radius px-3 text-xs"
                    disabled={busyActionID === inspectedAction.id || overview?.write_disabled}
                    onClick={() => {
                      const target = inspectedAction
                      advanceAfterTriage(target.id)
                      void handleAction(target, "apply")
                    }}
                  >
                    <Check className="size-3.5" />
                    一键采纳
                  </Button>
                ) : (() => {
                  const dest = advisoryActionDestination(inspectedAction)
                  if (!dest) return null
                  if (dest.openSupply && inspectedAction.group_id > 0) {
                    return (
                      <Button
                        type="button"
                        size="sm"
                        variant="outline"
                        className="h-8 gap-1.5 ops-radius px-3 text-xs"
                        onClick={() => {
                          setSupplyInitialQuery(parseActionUpstreamGroup(inspectedAction))
                          setSupplyAutoOpenGroupID(inspectedAction.group_id)
                          setInspectedActionID(null)
                          switchWorkspaceTab("matrix")
                        }}
                      >
                        <ExternalLink className="size-3.5" />
                        {dest.label}
                      </Button>
                    )
                  }
                  return (
                    <Button asChild size="sm" variant="outline" className="h-8 gap-1.5 ops-radius px-3 text-xs">
                      <RouterSafeLink to={dest.to} onClick={() => setInspectedActionID(null)}>
                        <ExternalLink className="size-3.5" />
                        {dest.label}
                      </RouterSafeLink>
                    </Button>
                  )
                })()}
              </div>
            </div>
          ) : undefined
        }
      >
        {inspectedAction ? (
          <div className="space-y-4">
            <div className="flex flex-wrap items-center gap-2">
              <UiBadge
                variant="dot"
                tone={SEVERITY_TONE[inspectedAction.severity] ?? "neutral"}
                className="uppercase"
              >
                {inspectedAction.severity}
              </UiBadge>
              <UiBadge variant="quiet">
                {ACTION_KIND_LABELS[inspectedAction.kind] ?? inspectedAction.kind}
              </UiBadge>
              <span className="font-mono text-xs text-muted-foreground">
                {costHintSampleTime(inspectedAction)
                  ? `最新样本 ${relativeTime(costHintSampleTime(inspectedAction)!)}`
                  : `更新于 ${relativeTime(inspectedAction.updated_at)}`}
              </span>
            </div>

            <div className="ops-radius border border-border/70 bg-muted/20 p-3 text-xs leading-5 text-foreground/90">
              {inspectedAction.kind === "real_cost_surge"
                ? "该记录由旧版成本偏移规则生成，不能代表当前亏损或上游涨价。新巡检取得对应客户样本后会重新分类并结案。"
                : inspectedAction.summary}
            </div>

            <dl className="grid grid-cols-1 gap-2 sm:grid-cols-2">
              <div className="ops-radius border border-border/60 bg-background/60 px-3 py-2">
                <dt className="text-xs text-muted-foreground">目标分组</dt>
                <dd className="mt-0.5 text-sm font-medium text-foreground">
                  {inspectedAction.group_name ? `${inspectedAction.group_name}${inspectedAction.group_id ? ` (#${inspectedAction.group_id})` : ""}` : "—"}
                </dd>
              </div>
              <div className="ops-radius border border-border/60 bg-background/60 px-3 py-2">
                <dt className="text-xs text-muted-foreground">上游渠道</dt>
                <dd className="mt-0.5 text-sm font-medium text-foreground">
                  {inspectedAction.channel_name || "—"}
                </dd>
              </div>
              <div className="ops-radius border border-border/60 bg-background/60 px-3 py-2">
                <dt className="text-xs text-muted-foreground">关联账号</dt>
                <dd className="mt-0.5 font-mono text-sm font-medium text-foreground">
                  {inspectedAction.account_name || (inspectedAction.account_id ? `#${inspectedAction.account_id}` : "—")}
                </dd>
              </div>
              <div className="ops-radius border border-border/60 bg-background/60 px-3 py-2">
                <dt className="text-xs text-muted-foreground">规则分类</dt>
                <dd className="mt-0.5 text-sm font-medium text-foreground">
                  {ACTION_KIND_LABELS[inspectedAction.kind] ?? inspectedAction.kind}
                </dd>
              </div>
            </dl>

            <p className="text-xs text-muted-foreground">
              快捷键：<kbd className="rounded border border-border px-1 py-0.5 font-mono text-[11px]">[</kbd> 上一条 ·{" "}
              <kbd className="rounded border border-border px-1 py-0.5 font-mono text-[11px]">]</kbd> 下一条 · 筛选条件保持不变
            </p>
          </div>
        ) : null}
      </UiDrawer>

      {modelGroup && <ModelSyncDialog groupId={modelGroup.group_id} groupName={modelGroup.group_name}
        onClose={() => setModelGroup(null)} />}
    </div>
  )
}
