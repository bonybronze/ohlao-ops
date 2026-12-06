"use client"

import { useCallback, useEffect, useMemo, useRef, useState } from "react"
import { toast } from "sonner"
import { RefreshCw, Send, ShieldCheck, SlidersHorizontal } from "lucide-react"
import { Link } from "react-router-dom"
import { Button } from "@/components/ui/button"
import { AutoRefreshCountdown } from "@/components/ui/countdown-timer"
import { PageHeader } from "@/components/ui/page-header"
import { Segmented } from "@/components/ui/segmented"
import { InstanceDataNotice } from "@/components/monitor/instance-data-notice"
import { apiFetch } from "@/lib/api"
import { copyText } from "@/lib/clipboard"
import { splitLines } from "@/lib/form-parsers"
import { useOpsWorkspace } from "@/lib/ops-workspace-context"
import { useOHLaoSecurityOverview } from "@/lib/queries"
import { useManualRefresh } from "@/lib/use-manual-refresh"
import { cn } from "@/lib/utils"
import type {
  SecurityCategory,
  SecurityOverviewResponse,
  SecurityPolicy,
  SecurityThreatAlert,
} from "@/lib/api-types"
import { WINDOW_OPTIONS } from "@/features/security/shared"
import { DefenseCardTile, SecurityHeroSummary } from "@/features/security/defense-cards"
import { SecurityDetailTabs } from "@/features/security/security-tabs"
import { SecurityPolicyDialog } from "@/features/security/security-policy-dialog"

export default function SecurityPage() {
  const { isMainInstance, selectedInstanceID } = useOpsWorkspace()
  const [windowKey, setWindowKey] = useState<string>("1h")
  const overview = useOHLaoSecurityOverview(windowKey, isMainInstance)
  const [selectedCategory, setSelectedCategory] = useState<string>("all")
  const [activeTab, setActiveTab] = useState<string>("threats")
  const [showAcked, setShowAcked] = useState(false)
  const [glossarySearch, setGlossarySearch] = useState("")
  const [glossaryCategory, setGlossaryCategory] = useState<string>("all")
  const [scanning, setScanning] = useState(false)
  const [ackingId, setAckingId] = useState<number | null>(null)
  const [copiedIP, setCopiedIP] = useState<string | null>(null)
  const [countdownResetKey, setCountdownResetKey] = useState(0)
  const [policyOpen, setPolicyOpen] = useState(false)
  const [savingPolicy, setSavingPolicy] = useState(false)
  const [updatingTrustedIP, setUpdatingTrustedIP] = useState<string | null>(null)
  const copyTimerRef = useRef<number | null>(null)

  useEffect(() => {
    return () => {
      if (copyTimerRef.current != null) window.clearTimeout(copyTimerRef.current)
    }
  }, [])

  const { refreshing: manualRefreshing, triggerRefresh } = useManualRefresh({
    onRefresh: async () => {
      await overview.refetch()
      setCountdownResetKey((k) => k + 1)
    },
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
      const next = await apiFetch<SecurityOverviewResponse>("/ohlao/security/scan", {
        method: "POST",
        body: JSON.stringify({ window: windowKey, notify: pushNotify }),
      })
      overview.setData(next)
      setCountdownResetKey((k) => k + 1)
      toast.success(pushNotify ? "安全扫描完成，高危项已触发多渠道报警" : "实时安全扫描已完成")
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "安全扫描失败")
    } finally {
      setScanning(false)
    }
  }

  async function toggleAck(item: SecurityThreatAlert) {
    if (!item.id) {
      toast.info("请先点击上方「立即扫描」持久化该告警后再标记已处理")
      return
    }
    setAckingId(item.id)
    try {
      await apiFetch(`/ohlao/security/events/${item.id}/ack`, {
        method: "POST",
        body: JSON.stringify({ acknowledged: !item.acknowledged }),
      })
      toast.success(item.acknowledged ? "已恢复为待处理告警" : "已标记为已处理")
      void overview.refetch()
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "更新状态失败")
    } finally {
      setAckingId(null)
    }
  }

  async function copyNginxDeny(ip: string, snippet: string) {
    try {
      await copyText(snippet, `已复制封禁规则：${snippet}`)
      setCopiedIP(ip)
      if (copyTimerRef.current != null) window.clearTimeout(copyTimerRef.current)
      copyTimerRef.current = window.setTimeout(() => {
        setCopiedIP(null)
        copyTimerRef.current = null
      }, 1800)
    } catch {
      toast.error("复制失败，请检查浏览器剪贴板权限")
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
      await apiFetch<SecurityPolicy>("/ohlao/security/policy", {
        method: "PUT",
        body: JSON.stringify({ ...draft, trusted_ips }),
      })
      toast.success("安全防护阈值与报警策略已保存")
      setPolicyOpen(false)
      void overview.refetch()
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "保存策略失败")
    } finally {
      setSavingPolicy(false)
    }
  }

  async function addTrustedIP(ip: string) {
    if (!data?.policy) return
    const target = ip.trim()
    if (!target) return
    const current = data.policy.trusted_ips ?? []
    const next = Array.from(new Set([...current, target]))
    setUpdatingTrustedIP(target)
    try {
      await apiFetch<SecurityPolicy>("/ohlao/security/policy", {
        method: "PUT",
        body: JSON.stringify({ ...data.policy, trusted_ips: next }),
      })
      toast.success(`已将 ${target} 加入可信 IP 白名单`)
      void overview.refetch()
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "加入白名单失败")
    } finally {
      setUpdatingTrustedIP(null)
    }
  }

  async function removeTrustedIP(target: string) {
    if (!data?.policy) return
    const current = data.policy.trusted_ips ?? []
    const next = current.filter((item) => item !== target)
    setUpdatingTrustedIP(target)
    try {
      await apiFetch<SecurityPolicy>("/ohlao/security/policy", {
        method: "PUT",
        body: JSON.stringify({ ...data.policy, trusted_ips: next }),
      })
      toast.success(`已将 ${target} 移出白名单`)
      void overview.refetch()
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "移除白名单失败")
    } finally {
      setUpdatingTrustedIP(null)
    }
  }

  return (
    <div className="space-y-3">
      <PageHeader
        icon={<ShieldCheck className="size-4" />}
        title="实时安全防护与威胁响应中心"
        filters={
          <Segmented
            ariaLabel="安全监控时间窗口"
            value={windowKey}
            onValueChange={setWindowKey}
            options={WINDOW_OPTIONS.map((opt) => ({ value: opt.value, label: opt.label }))}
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
              className="h-8 shrink-0 gap-1.5 rounded-[var(--ui-radius)] text-xs"
              onClick={() => setPolicyOpen(true)}
              disabled={!data}
            >
              <SlidersHorizontal className="size-3.5" />
              防护阈值
            </Button>
            <Button
              variant="outline"
              size="sm"
              className="h-8 shrink-0 gap-1.5 rounded-[var(--ui-radius)] text-xs"
              onClick={() => void triggerScan(false)}
              disabled={scanning}
            >
              <RefreshCw className={cn("size-3.5", scanning && "animate-spin")} />
              立即扫描
            </Button>
            <Button
              size="sm"
              className="h-8 shrink-0 gap-1.5 rounded-[var(--ui-radius)] text-xs"
              onClick={() => void triggerScan(true)}
              disabled={scanning}
            >
              <Send className="size-3.5" />
              扫描并报警
            </Button>
          </>
        }
        onRefresh={() => void triggerRefresh()}
        refreshing={manualRefreshing || overview.loading}
      />

      <SecurityHeroSummary data={data} />

      {data && !data.capabilities?.sub2api_connected ? (
        <div className="flex flex-col justify-between gap-2 rounded-[var(--ui-panel-radius)] border border-warning/35 bg-warning/8 px-3.5 py-2 text-xs sm:flex-row sm:items-center">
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
        {(data?.defense_cards ?? []).map((card) => (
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
        copiedIP={copiedIP}
        onAddTrustedIP={(ip) => void addTrustedIP(ip)}
        onRemoveTrustedIP={(ip) => void removeTrustedIP(ip)}
        onCopyNginxDeny={(ip, snippet) => void copyNginxDeny(ip, snippet)}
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
