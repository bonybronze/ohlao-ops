import { useCallback, useMemo, useRef, useState } from "react"
import { toast } from "sonner"
import { ChevronDown, RefreshCw, Send, ShieldCheck, SlidersHorizontal } from "lucide-react"
import { Link } from "react-router-dom"
import { Button } from "@/components/ui/button"
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu"
import { AutoRefreshCountdown } from "@/components/ui/countdown-timer"
import { PageHeader } from "@/components/ui/page-header"
import { Segmented } from "@/components/ui/segmented"
import { UiSkeleton } from "@ai-design-system/react/primitives"
import { ErrorAlert } from "@/components/ui/state-feedback"
import { InstanceDataNotice } from "@/entities/workspace/instance-data-notice"
import { ackSecurityEvent, scanSecurityOverview, updateSecurityPolicy } from "@/features/security/api"
import { splitLines } from "@/lib/form-parsers"
import { useOpsWorkspace } from "@/lib/ops-workspace-context"
import { usePageCommands, type PageContextCommand } from "@/lib/page-context-actions"
import { useOHLaoSecurityOverview } from "@/lib/queries"
import { toastWithUndo } from "@/lib/undo-stack"
import { useManualRefresh } from "@/lib/use-manual-refresh"
import { cn } from "@/lib/utils"
import type {
  SecurityCategory,
  SecurityPolicy,
  SecurityThreatAlert,
} from "@/lib/api-types"
import { WINDOW_OPTIONS } from "@/features/security/shared"
import { DefenseCardTile, SecurityHeroSummary } from "@/features/security/defense-cards"
import { SecurityDetailTabs } from "@/features/security/security-tabs"
import { SecurityPolicyDialog } from "@/features/security/security-policy-dialog"

export default function SecurityPage() {
  const { isMainInstance, selectedInstanceID } = useOpsWorkspace()
  const [windowKey, setWindowKey] = useState<string>("24h")
  const overview = useOHLaoSecurityOverview(windowKey, isMainInstance)
  const [selectedCategory, setSelectedCategory] = useState<string>("all")
  const [activeTab, setActiveTab] = useState<string>("threats")
  const [showAcked, setShowAcked] = useState(false)
  const [glossarySearch, setGlossarySearch] = useState("")
  const [glossaryCategory, setGlossaryCategory] = useState<string>("all")
  const [scanning, setScanning] = useState(false)
  const [ackingId, setAckingId] = useState<number | null>(null)
  const [countdownResetKey, setCountdownResetKey] = useState(0)
  const [policyOpen, setPolicyOpen] = useState(false)
  const [savingPolicy, setSavingPolicy] = useState(false)
  const [updatingTrustedIP, setUpdatingTrustedIP] = useState<string | null>(null)

  const { refreshing: manualRefreshing, triggerRefresh } = useManualRefresh({
    onRefresh: async () => {
      await overview.forceRefetch()
      setCountdownResetKey((k) => k + 1)
    },
    loading: overview.loading || overview.fetching,
    successMessage: "安全态势已刷新",
  })

  const toggleCategory = useCallback((cat: SecurityCategory) => {
    setSelectedCategory((prev) => (prev === cat ? "all" : cat))
  }, [])

  const data = overview.data
  const alerts = data?.alerts ?? []
  const filteredAlerts = useMemo(() => {
    return alerts.filter((a) => {
      if (!showAcked && a.acknowledged) return false
      if (selectedCategory !== "all" && a.category !== selectedCategory) return false
      return true
    })
  }, [alerts, showAcked, selectedCategory])

  const allGlossary = data?.glossary ?? []

  const glossaryCategories = useMemo(() => {
    const counts = new Map<string, number>()
    for (const item of allGlossary) {
      counts.set(item.category, (counts.get(item.category) ?? 0) + 1)
    }
    return Array.from(counts.entries())
  }, [allGlossary])

  const filteredGlossary = useMemo(() => {
    const tokens = glossarySearch.trim().toLowerCase().split(/\s+/).filter(Boolean)
    return allGlossary.filter((g) => {
      if (glossaryCategory !== "all" && g.category !== glossaryCategory) return false
      if (tokens.length === 0) return true
      const haystack = `${g.term} ${g.plain_title} ${g.explanation} ${g.action_tip} ${g.category}`.toLowerCase()
      return tokens.every((token) => haystack.includes(token))
    })
  }, [allGlossary, glossaryCategory, glossarySearch])

  const triggerScanRef = useRef<(pushNotify: boolean) => Promise<void>>(async () => {})
  const securityPageCommands = useMemo<PageContextCommand[]>(
    () =>
      isMainInstance
        ? [
            {
              id: "security-scan-now",
              title: "立即执行实时安全扫描",
              subtitle: "按当前时间窗口重扫 8 维安全雷达与可疑 IP",
              keywords: "security scan 扫描 安全 雷达 威胁",
              icon: RefreshCw,
              action: () => void triggerScanRef.current(false),
            },
            {
              id: "security-scan-notify",
              title: "执行安全扫描并推送高危告警",
              subtitle: "扫描同时将高危异常推送到已配置通知渠道",
              keywords: "security notify alert 告警 推送 报警",
              icon: Send,
              action: () => void triggerScanRef.current(true),
            },
            {
              id: "security-policy",
              title: "编辑安全防护阈值与白名单策略",
              subtitle: "配置可信 IP、资金异动及防爆破报警阈值",
              keywords: "policy whitelist threshold 策略 阈值 白名单",
              icon: SlidersHorizontal,
              action: () => setPolicyOpen(true),
            },
            {
              id: "security-toggle-acked",
              title: showAcked ? "隐藏已处理安全告警" : "显示全部（含已处理）安全告警",
              subtitle: "切换告警列表的已处理过滤条件",
              keywords: "acked filter 已处理 过滤 告警",
              icon: ShieldCheck,
              action: () => setShowAcked((prev) => !prev),
            },
          ]
        : [],
    [isMainInstance, showAcked],
  )
  usePageCommands("security-page", securityPageCommands)

  if (!isMainInstance) {
    return (
      <InstanceDataNotice
        title="当前副站尚未接入安全防护中心"
        detail={`当前选择的实例（${selectedInstanceID}）不会回退展示主站的安全遥测与威胁响应记录。`}
      />
    )
  }

  async function triggerScan(pushNotify: boolean) {
    setScanning(true)
    try {
      const next = await scanSecurityOverview(windowKey, pushNotify)
      overview.setData(next)
      setCountdownResetKey((k) => k + 1)
      toast.success(pushNotify ? "安全扫描完成，高危项已触发多渠道报警" : "实时安全扫描已完成")
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "安全扫描失败")
    } finally {
      setScanning(false)
    }
  }
  triggerScanRef.current = triggerScan

  async function toggleAck(item: SecurityThreatAlert, skipUndoToast = false) {
    let targetItem = item
    let baseData = overview.data
    if (!targetItem.id) {
      setScanning(true)
      try {
        const scanned = await scanSecurityOverview(windowKey, false)
        overview.setData(scanned)
        baseData = scanned
        const matched = (scanned.alerts ?? []).find(
          (a) =>
            typeof a.id === "number" &&
            a.id > 0 &&
            ((targetItem.fingerprint && a.fingerprint === targetItem.fingerprint) ||
              (a.category === targetItem.category && a.title === targetItem.title)),
        )
        if (!matched) {
          toast.info("该威胁在最新扫描中已自动消除")
          return
        }
        targetItem = matched
      } catch (err) {
        toast.error(err instanceof Error ? err.message : "自动落盘告警失败，请重试")
        return
      } finally {
        setScanning(false)
      }
    }
    const targetID = targetItem.id
    if (typeof targetID !== "number" || targetID <= 0) return
    const prevData = baseData
    const nextAck = !targetItem.acknowledged
    if (prevData) {
      overview.setData({
        ...prevData,
        alerts: (prevData.alerts ?? []).map((a) => (a.id === targetID ? { ...a, acknowledged: nextAck } : a)),
      })
    }
    setAckingId(targetID)
    try {
      await ackSecurityEvent(targetID, nextAck)
      if (skipUndoToast) {
        toast.success(nextAck ? "已撤销，恢复为已处理" : "已撤销，恢复为待处理告警")
      } else {
        toastWithUndo(nextAck ? "已标记为已处理" : "已恢复为待处理告警", {
          duration: 5200,
          undo: () => toggleAck({ ...targetItem, acknowledged: nextAck }, true),
        })
      }
      void overview.refetch()
    } catch (err) {
      if (prevData) overview.setData(prevData)
      toast.error(err instanceof Error ? err.message : "更新状态失败")
    } finally {
      setAckingId(null)
    }
  }

  async function savePolicy(draft: SecurityPolicy, trustedIPsText: string) {
    setSavingPolicy(true)
    try {
      const trusted_ips = Array.from(
        new Set(
          splitLines(trustedIPsText)
            .flatMap((line) => line.split(/\s+/))
            .map((item) => item.trim())
            .filter(Boolean),
        ),
      )
      await updateSecurityPolicy({ ...draft, trusted_ips })
      toast.success("安全防护阈值与报警策略已保存")
      setPolicyOpen(false)
      void overview.refetch()
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "保存策略失败")
    } finally {
      setSavingPolicy(false)
    }
  }

  async function addTrustedIP(ip: string, skipUndoToast = false) {
    if (!data?.policy) return
    const target = ip.trim()
    if (!target) return
    const prevData = overview.data
    const current = data.policy.trusted_ips ?? []
    const next = Array.from(new Set([...current, target]))
    if (prevData) {
      overview.setData({
        ...prevData,
        policy: { ...prevData.policy, trusted_ips: next },
      })
    }
    setUpdatingTrustedIP(target)
    try {
      await updateSecurityPolicy({ ...data.policy, trusted_ips: next })
      if (skipUndoToast) {
        toast.success(`已撤销，${target} 已恢复加入白名单`)
      } else {
        toastWithUndo(`已将 ${target} 加入可信 IP 白名单`, {
          undo: () => removeTrustedIP(target, true),
        })
      }
      void overview.refetch()
    } catch (err) {
      if (prevData) overview.setData(prevData)
      toast.error(err instanceof Error ? err.message : "加入白名单失败")
    } finally {
      setUpdatingTrustedIP(null)
    }
  }

  async function removeTrustedIP(target: string, skipUndoToast = false) {
    if (!data?.policy) return
    const prevData = overview.data
    const current = data.policy.trusted_ips ?? []
    const next = current.filter((item) => item !== target)
    if (prevData) {
      overview.setData({
        ...prevData,
        policy: { ...prevData.policy, trusted_ips: next },
      })
    }
    setUpdatingTrustedIP(target)
    try {
      await updateSecurityPolicy({ ...data.policy, trusted_ips: next })
      if (skipUndoToast) {
        toast.success(`已撤销，${target} 已移出白名单`)
      } else {
        toastWithUndo(`已将 ${target} 移出白名单`, {
          undo: () => addTrustedIP(target, true),
        })
      }
      void overview.refetch()
    } catch (err) {
      if (prevData) overview.setData(prevData)
      toast.error(err instanceof Error ? err.message : "移除白名单失败")
    } finally {
      setUpdatingTrustedIP(null)
    }
  }

  return (
    <div className="space-y-4">
      <PageHeader
        icon={<ShieldCheck className="size-4" />}
        title="实时安全防护与威胁响应中心"
        filters={
          <Segmented
            ariaLabel="安全监控时间窗口"
            value={windowKey}
            onValueChange={setWindowKey}
            options={WINDOW_OPTIONS.map((opt) => ({ value: opt.value, label: opt.label }))}
            primaryValues={["1h", "24h", "7d"]}
          />
        }
        status={
          <AutoRefreshCountdown
            intervalSeconds={15}
            resetKey={countdownResetKey}
            onTrigger={overview.refetch}
            suffix=" 秒后自动刷新"
          />
        }
        actions={
          <>
            <Button
              variant="outline"
              size="sm"
              className="h-8 shrink-0 gap-1.5 ops-radius text-xs"
              onClick={() => setPolicyOpen(true)}
              disabled={!data}
            >
              <SlidersHorizontal className="size-3.5" />
              防护阈值
            </Button>
            <div className="inline-flex shrink-0 items-center">
              <Button
                size="sm"
                className="h-8 gap-1.5 rounded-r-none border-r border-primary-foreground/20 px-3 text-xs"
                onClick={() => void triggerScan(false)}
                disabled={scanning}
              >
                <RefreshCw className={cn("size-3.5", scanning && "animate-spin")} />
                立即扫描
              </Button>
              <DropdownMenu>
                <DropdownMenuTrigger asChild>
                  <Button
                    size="sm"
                    className="h-8 rounded-l-none px-2 text-xs"
                    disabled={scanning}
                    aria-label="更多扫描选项"
                  >
                    <ChevronDown className="size-3.5" />
                  </Button>
                </DropdownMenuTrigger>
                <DropdownMenuContent align="end" className="w-44">
                  <DropdownMenuItem className="cursor-pointer gap-2 text-xs" onSelect={() => void triggerScan(false)}>
                    <RefreshCw className="size-3.5" />
                    立即扫描（静默）
                  </DropdownMenuItem>
                  <DropdownMenuItem className="cursor-pointer gap-2 text-xs" onSelect={() => void triggerScan(true)}>
                    <Send className="size-3.5" />
                    扫描并发送告警
                  </DropdownMenuItem>
                </DropdownMenuContent>
              </DropdownMenu>
            </div>
          </>
        }
        onRefresh={() => void triggerRefresh()}
        refreshing={manualRefreshing || overview.loading}
      />

      {overview.error && !data ? (
        <ErrorAlert
          title="读取安全态势失败"
          message={overview.error}
          onRetry={() => void overview.forceRefetch()}
        />
      ) : null}

      <SecurityHeroSummary data={data} loading={overview.loading} />

      {data && !data.capabilities?.sub2api_connected ? (
        <div className="flex flex-col justify-between gap-2 ops-panel-radius border border-warning/35 bg-warning/8 px-3.5 py-2 text-xs sm:flex-row sm:items-center">
          <div>
            <span className="font-semibold text-foreground">未连接 Sub2API 数据库：</span>
            <span className="text-muted-foreground">仅监测 OPS 防爆破与上游余额；接入后解锁全 8 维巡检。</span>
          </div>
          <Link to="/settings?tab=upstream" className="shrink-0 font-medium text-foreground underline underline-offset-2">
            去配置 →
          </Link>
        </div>
      ) : null}

      {/* 8 大防护维度状态矩阵 */}
      <div className="grid grid-cols-1 gap-2.5 sm:grid-cols-2 xl:grid-cols-4">
        {overview.loading && !data
          ? Array.from({ length: 8 }).map((_, idx) => (
              <UiSkeleton key={idx} variant="card" lines={1} />
            ))
          : (data?.defense_cards ?? []).map((card) => (
              <DefenseCardTile
                key={card.category}
                card={card}
                active={selectedCategory === card.category}
                onToggle={toggleCategory}
              />
            ))}
      </div>

      <SecurityDetailTabs
        activeTab={activeTab}
        onTabChange={setActiveTab}
        selectedCategory={selectedCategory}
        onClearCategory={() => setSelectedCategory("all")}
        data={data}
        filteredAlerts={filteredAlerts}
        showAcked={showAcked}
        onShowAckedChange={setShowAcked}
        ackingId={ackingId}
        onToggleAck={(item) => void toggleAck(item)}
        updatingTrustedIP={updatingTrustedIP}
        onAddTrustedIP={(ip) => void addTrustedIP(ip)}
        onRemoveTrustedIP={(ip) => void removeTrustedIP(ip)}
        onOpenPolicyDialog={() => setPolicyOpen(true)}
        glossarySearch={glossarySearch}
        onGlossarySearchChange={setGlossarySearch}
        glossaryCategory={glossaryCategory}
        onGlossaryCategoryChange={setGlossaryCategory}
        glossaryCategories={glossaryCategories}
        allGlossary={allGlossary}
        filteredGlossary={filteredGlossary}
      />

      <SecurityPolicyDialog
        open={policyOpen}
        onOpenChange={setPolicyOpen}
        policy={data?.policy}
        saving={savingPolicy}
        onSave={savePolicy}
      />
    </div>
  )
}
