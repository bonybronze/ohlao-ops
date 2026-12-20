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
  Play,
  RotateCcw,
  Save,
  ShieldAlert,
  ShieldCheck,
  SlidersHorizontal,
  Trash2,
  Unlock,
  X,
} from "lucide-react"
import { toast } from "sonner"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card"
import { DataPagination } from "@/components/ui/data-pagination"
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu"
import { Input } from "@/components/ui/input"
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
import { Switch } from "@/components/ui/switch"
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
  AutopilotMode,
  OHLaoAutopilotAction,
  OHLaoAutopilotOverview,
  OHLaoAutopilotPolicy,
  OHLaoAutopilotRunResult,
} from "@/lib/api-types"
import { relativeTime } from "@/lib/format"
import { usePageCommands, type PageContextCommand } from "@/lib/page-context-actions"
import { useManualRefreshTick } from "@/lib/refresh-context"
import { toastWithUndo } from "@/lib/undo-stack"
import { cn } from "@/lib/utils"
import { runViewTransition } from "@/lib/view-transition"
import { SupplyDialog } from "./supply-dialog"
import { costHintCategory, costHintSampleTime } from "./autopilot-cost-hints"

const SEVERITY_BADGE: Record<string, string> = {
  p0: "border-danger/50 bg-danger/15 text-danger",
  p1: "border-warning/50 bg-warning/15 text-warning",
  p2: "border-border bg-muted/50 text-muted-foreground",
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
  empty_model_mapping: "空白模型映射",
  standby_promote: "备用池补位",
}

const MODE_OPTIONS: Array<{ value: AutopilotMode; label: string }> = [
  { value: "observe", label: "演练建议 (Observe)" },
  { value: "stop_loss", label: "T0 自动止损" },
  { value: "autopilot", label: "T1 自动止损 + 补位" },
]

export type AutopilotWorkspaceTab = "pending" | "matrix" | "audit"
type WorkspaceTab = AutopilotWorkspaceTab
type PendingKindFilter = "all" | "loss" | "low_margin" | "margin_observation" | "price_increase" | "legacy_cost" | "single_provider" | "priority" | "cost_drag" | "other"

function policyModeExplanation(policy: OHLaoAutopilotPolicy): { tone: "muted" | "brand" | "warning"; text: string } {
  if (!policy.enabled) {
    return {
      tone: "muted",
      text: "总开关已关闭：仅周期扫描并生成待办建议，绝不会自动修改任何 Sub2API 账号、优先级或分组。",
    }
  }
  if (policy.mode === "observe") {
    return {
      tone: "muted",
      text: "演练建议模式，仅生成亏损、低毛利、上游涨价与单点风险提示，未自动执行变更。",
    }
  }
  if (policy.mode === "stop_loss") {
    return {
      tone: "brand",
      text: `T0 自动止损生效中，上游失效与策略成本亏损按已开启规则处理，10 分钟上限 ${policy.blast_radius_max_per_10m} 次。客户样本亏损、低毛利与涨价当前仅提示。`,
    }
  }
  return {
    tone: "warning",
    text: `T1 自动止损 + 补位生效中，亏损或失效源按已开启规则处理，独立上游不足 ${policy.min_unique_providers} 家时从已核准预备池补位，10 分钟上限 ${policy.blast_radius_max_per_10m} 次。客户样本毛利与涨价当前仅提示。`,
  }
}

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
  initialSupplyOpen,
  initialSupplyQuery,
}: {
  highlightGroupID?: number | null
  initialTab?: AutopilotWorkspaceTab
  initialSeverity?: "all" | "p0" | "p1"
  initialSupplyOpen?: boolean
  initialSupplyQuery?: string
}) {
  const [overview, setOverview] = useState<OHLaoAutopilotOverview | null>(null)
  const [policyDraft, setPolicyDraft] = useState<OHLaoAutopilotPolicy | null>(null)
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState<string | null>(null)
  const [savingPolicy, setSavingPolicy] = useState(false)
  const [runningCycle, setRunningCycle] = useState(false)
  const [clearingPending, setClearingPending] = useState(false)
  const [busyActionID, setBusyActionID] = useState<number | null>(null)
  const [busyLockGroupID, setBusyLockGroupID] = useState<number | null>(null)
  const [sendingDigest, setSendingDigest] = useState<string | null>(null)
  const [policyExpanded, setPolicyExpanded] = useState(false)
  const [expandedActionIDs, setExpandedActionIDs] = useState<Record<number, boolean>>({})
  const [workspaceTab, setWorkspaceTab] = useState<WorkspaceTab>(initialTab ?? "pending")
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

  const handleSavePolicy = useCallback(async () => {
    if (!policyDraft) return
    setSavingPolicy(true)
    try {
      const saved = await apiFetch<OHLaoAutopilotPolicy>("/ohlao/autopilot/policy", {
        method: "PUT",
        body: JSON.stringify(policyDraft),
      })
      setPolicyDraft(saved)
      setOverview((prev) => (prev ? { ...prev, policy: saved } : prev))
      toast.success(`智能调控策略已保存（模式：${MODE_LABELS[saved.mode] ?? saved.mode}）`)
      await loadOverview(true)
    } catch (e) {
      toast.error((e as Error).message || "保存智能调控策略失败")
    } finally {
      setSavingPolicy(false)
    }
  }, [loadOverview, policyDraft])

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
        id: "autopilot-toggle-params",
        title: policyExpanded ? "收起护栏详细参数" : "展开护栏详细参数",
        subtitle: "调整低毛利提示线、卖方折损与调控开关",
        keywords: "params policy 护栏 参数 阈值 配置",
        icon: SlidersHorizontal,
        action: () => setPolicyExpanded((prev) => !prev),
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
    [handleRunNow, handleSendDigest, policyExpanded, switchWorkspaceTab],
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
        <div className="flex flex-wrap items-center gap-2 rounded-[var(--ui-panel-radius)] border border-warning/35 bg-warning/10 px-3.5 py-2 text-xs text-warning">
          <ShieldCheck className="size-4 shrink-0" />
          <span>
            官方状态异常保护生效中：{overview!.guard_active_vendors!.map((v) => v.toUpperCase()).join(" / ")}（已暂停非确凿波动类误杀，仅保留成本倒挂与上游确凿失效止损）
          </span>
        </div>
      ) : null}

      <div className="grid grid-cols-2 gap-2.5 sm:grid-cols-3 lg:grid-cols-6">
        <KpiMetricCard
          label="待办建议"
          value={sum.pending_action_count}
          tone={sum.p0_pending_count > 0 ? "danger" : sum.pending_action_count > 0 ? "warning" : "success"}
          hint={sum.p0_pending_count > 0 ? `含 ${sum.p0_pending_count} 条 P0 紧急` : "可一键采纳"}
          icon={<ShieldAlert className="size-3.5 text-warning" />}
          title="点击查看全部待办变动建议"
          active={workspaceTab === "pending" && pendingFilter === "all" && pendingKind === "all"}
          onClick={() => {
            setWorkspaceTab("pending")
            setPendingFilter("all")
            setPendingKind("all")
          }}
        />
        <KpiMetricCard
          label="24h 自动止损"
          value={sum.auto_applied_24h}
          tone="brand"
          hint={`10m 熔断配额 ${overview?.blast_radius_used_10m ?? 0}/${policyDraft?.blast_radius_max_per_10m ?? 6}`}
          icon={<Bot className="size-3.5 text-brand" />}
          title="点击查看执行审计与回滚记录"
          active={workspaceTab === "audit"}
          onClick={() => setWorkspaceTab("audit")}
        />
        <KpiMetricCard
          label="单点上游组"
          value={sum.single_provider_count}
          tone={sum.single_provider_count > 0 ? "danger" : "success"}
          hint={`共 ${sum.total_groups} 个盈利分组`}
          icon={<AlertTriangle className="size-3.5 text-danger" />}
          title="点击查看分组体检矩阵中的单点上游组"
          active={workspaceTab === "matrix" && matrixFilter === "single"}
          onClick={() => {
            setWorkspaceTab("matrix")
            setMatrixFilter("single")
          }}
        />
        <KpiMetricCard
          label="优先级倒挂组"
          value={sum.priority_invert_count}
          tone={sum.priority_invert_count > 0 ? "warning" : "default"}
          hint="便宜号排在贵号后"
          title="点击筛选优先级倒挂待办建议"
          active={workspaceTab === "pending" && pendingKind === "priority"}
          onClick={() => {
            setWorkspaceTab("pending")
            setPendingKind((prev) => (prev === "priority" ? "all" : "priority"))
          }}
        />
        <KpiMetricCard
          label="贵杂号拖累组"
          value={sum.cost_drag_count}
          tone={sum.cost_drag_count > 0 ? "warning" : "default"}
          hint="移出可大幅提毛利"
          title="点击筛选贵杂号拖累待办建议"
          active={workspaceTab === "pending" && pendingKind === "cost_drag"}
          onClick={() => {
            setWorkspaceTab("pending")
            setPendingKind((prev) => (prev === "cost_drag" ? "all" : "cost_drag"))
          }}
        />
        <KpiMetricCard
          label="空白模型映射"
          value={sum.empty_model_map_count}
          tone={sum.empty_model_map_count > 0 ? "warning" : "default"}
          hint="404→503 高危口子"
          icon={<ShieldCheck className="size-3.5 text-success" />}
          title="点击查看分组体检矩阵中的异常分组"
          active={workspaceTab === "matrix" && matrixFilter === "issues"}
          onClick={() => {
            setWorkspaceTab("matrix")
            setMatrixFilter("issues")
          }}
        />
      </div>

      {/* 紧凑护栏指挥条：默认收起细节参数，确保首屏直达变动待办与利润容灾矩阵 */}
      {policyDraft ? (
        <Card className="ops-surface rounded-[var(--ui-panel-radius)] border shadow-none">
          <CardHeader className="flex flex-col gap-3 px-4 py-3 xl:flex-row xl:items-center xl:justify-between">
            <div className="flex flex-wrap items-center gap-3">
              <div className="flex items-center gap-2">
                <Switch
                  checked={policyDraft.enabled}
                  onCheckedChange={(enabled) => setPolicyDraft({ ...policyDraft, enabled })}
                  aria-label="启用智能调控止损"
                />
                <CardTitle className="text-sm font-semibold">无人值守止损护栏</CardTitle>
              </div>
              <Segmented
                value={policyDraft.mode}
                onValueChange={(mode) => setPolicyDraft({ ...policyDraft, mode })}
                options={MODE_OPTIONS}
                ariaLabel="智能调控模式"
              />
              {!policyExpanded ? (
                <div className="flex flex-wrap items-center gap-1.5 text-xs text-muted-foreground tabular-nums">
                  <Badge variant="outline" className="rounded-[var(--ui-radius)] text-xs font-normal">
                    低毛利提示线 {policyDraft.min_net_margin_pct}%
                  </Badge>
                  <Badge variant="outline" className="rounded-[var(--ui-radius)] text-xs font-normal">
                    厂商≥{policyDraft.min_unique_providers}家
                  </Badge>
                  <Badge variant="outline" className="rounded-[var(--ui-radius)] text-xs font-normal">
                    10m熔断≤{policyDraft.blast_radius_max_per_10m}
                  </Badge>
                </div>
              ) : null}
            </div>
            <div className="flex flex-wrap items-center gap-2">
              <Button
                type="button"
                variant="outline"
                size="sm"
                className="h-8 gap-1.5 rounded-[var(--ui-radius)] text-xs"
                onClick={() => setPolicyExpanded((prev) => !prev)}
                aria-expanded={policyExpanded}
              >
                <SlidersHorizontal className="size-3.5" />
                {policyExpanded ? "收起参数" : "护栏参数"}
                {policyExpanded ? <ChevronUp className="size-3.5" /> : <ChevronDown className="size-3.5" />}
              </Button>
              <DropdownMenu>
                <DropdownMenuTrigger asChild>
                  <Button
                    type="button"
                    variant="outline"
                    size="sm"
                    className="h-8 gap-1.5 rounded-[var(--ui-radius)] text-xs"
                    disabled={sendingDigest !== null}
                  >
                    <Mail className="size-3.5" />
                    {sendingDigest ? "发送中…" : "发送简报"}
                    <ChevronDown className="size-3" />
                  </Button>
                </DropdownMenuTrigger>
                <DropdownMenuContent align="end" className="w-36">
                  <DropdownMenuItem onSelect={() => void handleSendDigest("morning")}>
                    <Mail className="size-3.5" />
                    发送早间晨报
                  </DropdownMenuItem>
                  <DropdownMenuItem onSelect={() => void handleSendDigest("evening")}>
                    <Mail className="size-3.5" />
                    发送晚间快报
                  </DropdownMenuItem>
                </DropdownMenuContent>
              </DropdownMenu>
              <Button
                type="button"
                variant="outline"
                size="sm"
                className="h-8 gap-1.5 rounded-[var(--ui-radius)] text-xs"
                disabled={runningCycle}
                onClick={() => void handleRunNow()}
              >
                <Play className="size-3.5" />
                {runningCycle ? "巡检中…" : "立即巡检"}
              </Button>
              {policyDirty ? (
                <Button
                  type="button"
                  variant="ghost"
                  size="sm"
                  className="h-8 rounded-[var(--ui-radius)] px-2.5 text-xs text-muted-foreground hover:text-foreground"
                  onClick={() => overview?.policy && setPolicyDraft(overview.policy)}
                >
                  放弃修改
                </Button>
              ) : null}
              <Button
                type="button"
                size="sm"
                variant={policyDirty ? "default" : "outline"}
                className="h-8 gap-1.5 rounded-[var(--ui-radius)] text-xs"
                disabled={savingPolicy}
                onClick={() => void handleSavePolicy()}
              >
                <Save className="size-3.5" />
                {policyDirty ? "保存策略 *" : "保存策略"}
              </Button>
            </div>
          </CardHeader>
          {(() => {
            const explain = overview?.blast_radius_tripped
              ? { tone: "warning", text: "自动写入已冻结：存在结果待核对的操作，或已达到 10 分钟操作上限。请查看执行审计；未核对前不会继续自动调控。" }
              : policyModeExplanation(policyDraft)
            return (
              <div
                className={cn(
                  "flex flex-wrap items-center justify-between gap-2 border-t border-border/50 px-4 py-2 text-xs",
                  explain.tone === "warning"
                    ? "bg-warning/[0.06] text-warning"
                    : explain.tone === "brand"
                      ? "bg-brand/[0.05] text-foreground/85"
                      : "bg-muted/20 text-muted-foreground",
                )}
              >
                <span>{explain.text}</span>
                {policyDirty ? (
                  <span className="shrink-0 font-medium text-brand">有未保存更改，点击「保存策略」后生效</span>
                ) : null}
              </div>
            )
          })()}
          {policyExpanded ? (
            <CardContent className="grid gap-3 border-t border-border/60 px-4 py-3 sm:grid-cols-2 lg:grid-cols-5">
              <label className="space-y-1 text-xs">
                <span className="text-muted-foreground">低毛利提示线 (%)</span>
                <Input
                  type="number"
                  step="0.5"
                  value={String(policyDraft.min_net_margin_pct)}
                  onChange={(e) => setPolicyDraft({ ...policyDraft, min_net_margin_pct: Number(e.target.value || 0) })}
                  className="h-8 text-xs tabular-nums"
                />
              </label>
              <label className="space-y-1 text-xs">
                <span className="text-muted-foreground">卖方折损预留 (%)</span>
                <Input
                  type="number"
                  step="0.5"
                  value={String(policyDraft.seller_discount_factor_pct)}
                  onChange={(e) => setPolicyDraft({ ...policyDraft, seller_discount_factor_pct: Number(e.target.value || 0) })}
                  className="h-8 text-xs tabular-nums"
                />
              </label>
              <label className="space-y-1 text-xs">
                <span className="text-muted-foreground">最少独立上游厂商数</span>
                <Input
                  type="number"
                  min={1}
                  max={10}
                  value={String(policyDraft.min_unique_providers)}
                  onChange={(e) => setPolicyDraft({ ...policyDraft, min_unique_providers: Number(e.target.value || 2) })}
                  className="h-8 text-xs tabular-nums"
                />
              </label>
              <label className="space-y-1 text-xs">
                <span className="text-muted-foreground">毛利提示最少客户样本</span>
                <div className="flex gap-1.5">
                  <Input
                    type="number"
                    min={1}
                    value={String(policyDraft.real_cost_min_samples)}
                    onChange={(e) => setPolicyDraft({ ...policyDraft, real_cost_min_samples: Number(e.target.value || 5) })}
                    className="h-8 text-xs tabular-nums"
                    max={200}
                    title="同一账号、分组和密钥的有效客户请求数，最多 200 笔；管理员与订阅不计入"
                  />
                </div>
              </label>
              <label className="space-y-1 text-xs">
                <span className="text-muted-foreground">10 分钟爆炸半径熔断上限</span>
                <Input
                  type="number"
                  min={1}
                  max={100}
                  value={String(policyDraft.blast_radius_max_per_10m)}
                  onChange={(e) => setPolicyDraft({ ...policyDraft, blast_radius_max_per_10m: Number(e.target.value || 6) })}
                  className="h-8 text-xs tabular-nums"
                />
              </label>

              <div className="col-span-full flex flex-wrap items-center gap-x-5 gap-y-2 border-t border-border/50 pt-2.5 text-xs">
                <label className="flex cursor-pointer items-center gap-2">
                  <Switch
                    checked={policyDraft.sync_account_cost_enabled}
                    onCheckedChange={(sync_account_cost_enabled) => setPolicyDraft({ ...policyDraft, sync_account_cost_enabled })}
                  />
                  <span>自动回写折后成本至 Sub2API（喂给毫秒利润门）</span>
                </label>
                <label className="flex cursor-pointer items-center gap-2">
                  <Switch
                    checked={policyDraft.real_cost_breaker_enabled}
                    onCheckedChange={(real_cost_breaker_enabled) => setPolicyDraft({ ...policyDraft, real_cost_breaker_enabled })}
                  />
                  <span>客户样本亏损与低毛利提示</span>
                </label>
                <label className="flex cursor-pointer items-center gap-2">
                  <Switch
                    checked={policyDraft.auto_rebalance_priority}
                    onCheckedChange={(auto_rebalance_priority) => setPolicyDraft({ ...policyDraft, auto_rebalance_priority })}
                  />
                  <span>组内便宜号自动提权</span>
                </label>
                <label className="flex cursor-pointer items-center gap-2">
                  <Switch
                    checked={policyDraft.auto_disable_invalid_keys}
                    onCheckedChange={(auto_disable_invalid_keys) => setPolicyDraft({ ...policyDraft, auto_disable_invalid_keys })}
                  />
                  <span>失效/已删上游 Key 自动临停</span>
                </label>
                <label className="flex cursor-pointer items-center gap-2">
                  <Switch
                    checked={policyDraft.auto_standby_promote_enabled}
                    onCheckedChange={(auto_standby_promote_enabled) => setPolicyDraft({ ...policyDraft, auto_standby_promote_enabled })}
                  />
                  <span>T1 单点风险自动从预备池补位</span>
                </label>
                <label className="flex cursor-pointer items-center gap-2">
                  <Switch
                    checked={policyDraft.official_outage_guard_enabled ?? true}
                    onCheckedChange={(official_outage_guard_enabled) => setPolicyDraft({ ...policyDraft, official_outage_guard_enabled })}
                  />
                  <span>官方状态异常防误杀保护</span>
                </label>
              </div>
            </CardContent>
          ) : null}
        </Card>
      ) : null}

      {/* 聚焦三页签主工作区：彻底收拢长页面，一屏掌控待办、体检矩阵与审计回滚 */}
      <Card className="ops-surface gap-0 rounded-[var(--ui-panel-radius)] border py-0 shadow-none">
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
                <SelectTrigger size="sm" className="h-8 min-w-28 rounded-[var(--ui-radius)] bg-background text-xs" aria-label="按建议类型筛选">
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
                className="h-8 gap-1.5 rounded-[var(--ui-radius)] text-xs text-danger hover:text-danger"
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
                  {visiblePending.map((act) => {
                    const isHighlighted = Boolean(highlightGroupID && act.group_id === highlightGroupID)
                    const hasDetail = Boolean(act.group_name || act.channel_name || act.account_name || act.account_id)
                    const expanded = Boolean(expandedActionIDs[act.id])
                    return (
                      <div
                        key={act.id}
                        className={cn(
                          "flex flex-col gap-2.5 px-4 py-3 transition-colors hover:bg-muted/20 sm:flex-row sm:items-center sm:justify-between",
                          isHighlighted && "bg-brand/6 ring-1 ring-inset ring-brand/35",
                        )}
                      >
                        <div className="min-w-0 space-y-1">
                          <div className="flex flex-wrap items-center gap-2">
                            <span
                              className={cn(
                                "inline-flex rounded-[var(--ui-radius)] border px-2 py-0.5 text-xs font-semibold uppercase",
                                SEVERITY_BADGE[act.severity] ?? SEVERITY_BADGE.p2,
                              )}
                            >
                              {act.severity}
                            </span>
                            <span className="text-sm font-medium text-foreground">{act.kind === "real_cost_surge" ? `旧口径成本记录 · ${act.account_name || act.group_name}` : act.title}</span>
                            {isHighlighted ? (
                              <Badge variant="outline" className="rounded-[var(--ui-radius)] border-brand/45 bg-brand/12 px-2 py-0.5 text-xs text-brand">
                                通知定位
                              </Badge>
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
                                className="inline-flex cursor-pointer items-center gap-0.5 rounded px-1.5 py-0.5 text-xs text-muted-foreground transition-colors hover:bg-muted/60 hover:text-foreground"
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
                            <div className="mt-1.5 flex flex-wrap items-center gap-x-4 gap-y-1 rounded-[var(--ui-radius)] border border-border/60 bg-muted/25 px-3 py-2 text-xs text-muted-foreground">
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
                          {isExecutableAutopilotAction(act) ? (
                            <Button
                              type="button"
                              size="sm"
                              className="h-8 gap-1.5 rounded-[var(--ui-radius)] px-3 text-xs"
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
                                  className="h-8 gap-1.5 rounded-[var(--ui-radius)] px-3 text-xs"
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
                                className="h-8 gap-1.5 rounded-[var(--ui-radius)] px-3 text-xs"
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
                              className="h-8 gap-1 rounded-[var(--ui-radius)] px-2.5 text-xs text-muted-foreground hover:text-foreground"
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
                            className="h-8 rounded-[var(--ui-radius)] px-2 text-xs text-muted-foreground"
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
                  })}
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
                                <Badge variant="outline" className="rounded-[var(--ui-radius)] px-2 py-0.5 text-xs font-normal">
                                  #{row.group_id} · {row.platform}
                                </Badge>
                                {isHighlighted ? (
                                  <Badge variant="outline" className="rounded-[var(--ui-radius)] border-brand/45 bg-brand/12 px-2 py-0.5 text-xs text-brand">
                                    通知定位
                                  </Badge>
                                ) : null}
                                {row.priority_order_locked ? (
                                  <button
                                    type="button"
                                    disabled={busyLockGroupID === row.group_id}
                                    onClick={() => void handleTogglePriorityLock(row.group_id, row.group_name, row.platform, false)}
                                    title="当前已锁定手工优先级顺序，点击解锁恢复倒挂检测"
                                    className="inline-flex cursor-pointer items-center gap-1 rounded-[var(--ui-radius)] border border-border/80 bg-muted/50 px-2 py-0.5 text-xs text-muted-foreground transition-colors hover:border-brand/45 hover:text-foreground"
                                  >
                                    <Lock className="size-3" />
                                    编排已锁定
                                    <Unlock className="size-3 opacity-70" />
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
                              <span
                                className={cn(
                                  "inline-flex rounded-[var(--ui-radius)] border px-2.5 py-0.5 text-xs font-semibold",
                                  row.single_provider_risk
                                    ? "border-danger/40 bg-danger/10 text-danger"
                                    : "border-success/40 bg-success/10 text-success",
                                )}
                              >
                                {row.unique_providers} / {row.min_unique_providers} 家 ({row.active_accounts}号)
                              </span>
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
                                  {(row.issues ?? []).map((issue) => (
                                    <div key={issue} className="text-warning">
                                      · {issue}
                                    </div>
                                  ))}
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
                                        className="h-6 gap-1 rounded-[var(--ui-radius)] px-2 text-xs text-muted-foreground hover:text-foreground"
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
            {auditActions.length === 0 ? (
              <div className="p-4">
                <EmptyState
                  compact
                  title="暂无自动处置或自动结案记录"
                  description="自动处置、识别分组改名或一键采纳后的记录会出现在这里。"
                />
              </div>
            ) : (
              <>
                <div className="divide-y divide-border/60">
                  {visibleAudits.map((act) => (
                    <div key={act.id} className="flex flex-col gap-2.5 px-4 py-3 sm:flex-row sm:items-center sm:justify-between">
                      <div className="min-w-0 space-y-1">
                        <div className="flex flex-wrap items-center gap-2">
                          <Badge variant="outline" className="rounded-[var(--ui-radius)] px-2 py-0.5 text-xs">
                            {act.status === "resolved"
                              ? "已自动结案"
                              : act.status === "applying"
                                ? "结果待核对 · 自动写入已冻结"
                                : act.status === "auto_applied"
                                ? "自动执行"
                                : act.status === "rolled_back"
                                  ? "已回滚"
                                  : act.status === "dismissed"
                                    ? "已关闭 · 记录保留"
                                    : "人工采纳"}
                          </Badge>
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
                          className="h-8 shrink-0 gap-1.5 rounded-[var(--ui-radius)] px-2.5 text-xs"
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
    </div>
  )
}
