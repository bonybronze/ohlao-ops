"use client"

import { memo, useCallback, useEffect, useMemo, useRef, useState } from "react"
import { toast } from "sonner"
import {
  Activity,
  Bell,
  BookOpen,
  Check,
  CheckCircle2,
  Copy,
  CreditCard,
  Flame,
  KeyRound,
  Lock,
  RefreshCw,
  Search,
  Send,
  ServerCrash,
  ShieldAlert,
  ShieldCheck,
  SlidersHorizontal,
  UserPlus,
  Users,
  Wallet,
  X,
} from "lucide-react"
import { Link } from "react-router-dom"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { AutoRefreshCountdown } from "@/components/ui/countdown-timer"
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card"
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog"
import { Input } from "@/components/ui/input"
import { Label } from "@/components/ui/label"
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select"
import { Switch } from "@/components/ui/switch"
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs"
import { Textarea } from "@/components/ui/textarea"
import { apiFetch } from "@/lib/api"
import { money, relativeTime } from "@/lib/format"
import { useOHLaoSecurityOverview } from "@/lib/queries"
import { cn } from "@/lib/utils"
import type {
  SecurityCategory,
  SecurityOverviewResponse,
  SecurityPolicy,
  SecuritySeverity,
  SecurityThreatAlert,
} from "@/lib/api-types"

const WINDOW_OPTIONS = [
  { value: "15m", label: "15 分钟" },
  { value: "1h", label: "1 小时" },
  { value: "6h", label: "6 小时" },
  { value: "24h", label: "24 小时" },
] as const

function severityBadgeClass(sev: SecuritySeverity | string) {
  switch (sev) {
    case "critical":
      return "border-danger/45 bg-danger/12 text-danger"
    case "high":
      return "border-orange-500/45 bg-orange-500/12 text-orange-600 dark:text-orange-400"
    case "warning":
      return "border-warning/45 bg-warning/12 text-warning"
    default:
      return "border-border bg-muted/40 text-muted-foreground"
  }
}

function severityLabel(sev: SecuritySeverity | string) {
  switch (sev) {
    case "critical":
      return "严重"
    case "high":
      return "高危"
    case "warning":
      return "预警"
    default:
      return "提示"
  }
}

const DefenseCardTile = memo(function DefenseCardTile({
  card,
  active,
  onToggle,
}: {
  card: {
    category: SecurityCategory
    label: string
    status: string
    alert_count: number
    primary_value: string
    sub_text: string
    plain_tip: string
  }
  active: boolean
  onToggle: (cat: SecurityCategory) => void
}) {
  const Icon = cardIcon(card.category)
  return (
    <button
      type="button"
      aria-pressed={active}
      onClick={() => onToggle(card.category)}
      className={cn(
        "ops-surface ops-card-motion flex flex-col justify-between gap-2 rounded-xl border p-3.5 text-left transition-colors",
        statusBorderClass(card.status, active),
        card.status === "critical"
          ? "ops-card-breathe-danger"
          : card.status === "warning"
            ? "ops-card-breathe-warning"
            : "ops-card-breathe-success",
      )}
    >
      <div className="flex items-start justify-between gap-2">
        <div className="flex items-center gap-2">
          <span
            className={cn(
              "flex size-7 shrink-0 items-center justify-center rounded-md",
              card.status === "critical"
                ? "bg-danger/15 text-danger"
                : card.status === "warning"
                  ? "bg-warning/15 text-warning"
                  : "bg-brand/12 text-brand",
            )}
          >
            <Icon className="size-4" />
          </span>
          <span className="text-xs font-semibold text-foreground">{card.label}</span>
        </div>
        <Badge
          variant="outline"
          className={cn(
            "shrink-0 whitespace-nowrap text-[0.75rem] tabular-nums",
            card.alert_count > 0 ? severityBadgeClass(card.status) : "border-success/35 bg-success/10 text-success",
          )}
        >
          {card.alert_count > 0 ? `${card.alert_count} 项告警` : "正常"}
        </Badge>
      </div>
      <div>
        <p className="font-mono text-sm font-semibold text-foreground tabular-nums">{card.primary_value}</p>
        <p className="mt-0.5 truncate text-[0.75rem] text-muted-foreground">{card.sub_text}</p>
      </div>
      <p className="border-t border-border/50 pt-1.5 text-[0.75rem] leading-4 text-muted-foreground">
        {card.plain_tip}
      </p>
    </button>
  )
})

function cardIcon(cat: SecurityCategory) {
  switch (cat) {
    case "server_anomaly":
      return ServerCrash
    case "ddos_flood":
      return Flame
    case "brute_force":
      return Lock
    case "bulk_register":
      return UserPlus
    case "fund_anomaly":
      return Wallet
    case "payment_anomaly":
      return CreditCard
    case "key_abuse":
      return KeyRound
    default:
      return Activity
  }
}

function statusBorderClass(status: string, active: boolean) {
  const ring = active ? "ring-2 ring-brand/60" : ""
  if (status === "critical") return cn("border-danger/45 bg-danger/5", ring)
  if (status === "warning") return cn("border-warning/45 bg-warning/5", ring)
  return cn("border-border/75", ring)
}

function scoreColorClass(score: number) {
  if (score >= 85) return "text-success"
  if (score >= 60) return "text-warning"
  return "text-danger"
}

export default function SecurityPage() {
  const [windowKey, setWindowKey] = useState<string>("1h")
  const overview = useOHLaoSecurityOverview(windowKey, true)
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
  const [policyDraft, setPolicyDraft] = useState<SecurityPolicy | null>(null)
  const [trustedIPsText, setTrustedIPsText] = useState("")
  const [savingPolicy, setSavingPolicy] = useState(false)
  const [updatingTrustedIP, setUpdatingTrustedIP] = useState<string | null>(null)
  const copyTimerRef = useRef<number | null>(null)

  useEffect(() => {
    return () => {
      if (copyTimerRef.current != null) window.clearTimeout(copyTimerRef.current)
    }
  }, [])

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
      overview.refetch()
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "更新状态失败")
    } finally {
      setAckingId(null)
    }
  }

  async function copyNginxDeny(ip: string, snippet: string) {
    try {
      if (typeof navigator === "undefined" || !navigator.clipboard?.writeText) {
        toast.error("当前环境不支持一键复制，请手动选中规则复制")
        return
      }
      await navigator.clipboard.writeText(snippet)
      setCopiedIP(ip)
      toast.success(`已复制封禁规则：${snippet}`)
      if (copyTimerRef.current != null) window.clearTimeout(copyTimerRef.current)
      copyTimerRef.current = window.setTimeout(() => {
        setCopiedIP(null)
        copyTimerRef.current = null
      }, 1800)
    } catch {
      toast.error("复制失败，请检查浏览器剪贴板权限")
    }
  }

  function openPolicyDialog() {
    if (data?.policy) {
      setPolicyDraft({ ...data.policy })
      setTrustedIPsText((data.policy.trusted_ips ?? []).join("\n"))
    }
    setPolicyOpen(true)
  }

  async function savePolicy() {
    if (!policyDraft) return
    setSavingPolicy(true)
    try {
      const trusted_ips = Array.from(
        new Set(
          trustedIPsText
            .split(/[\s,;]+/)
            .map((item) => item.trim())
            .filter(Boolean),
        ),
      )
      await apiFetch<SecurityPolicy>("/ohlao/security/policy", {
        method: "PUT",
        body: JSON.stringify({ ...policyDraft, trusted_ips }),
      })
      toast.success("安全防护阈值与报警策略已保存")
      setPolicyOpen(false)
      overview.refetch()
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
      overview.refetch()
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
      overview.refetch()
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "移除白名单失败")
    } finally {
      setUpdatingTrustedIP(null)
    }
  }

  const score = data?.score ?? 100

  return (
    <div className="space-y-3">
      {/* 顶部态势主卡与控制带 */}
      <Card className="ops-kpi-hero ops-card-motion border shadow-none">
        <CardContent className="flex flex-col gap-3 p-3.5 lg:flex-row lg:items-center lg:justify-between">
          <div className="flex min-w-0 flex-1 items-start gap-4">
            <div className="flex size-16 shrink-0 flex-col items-center justify-center rounded-2xl border border-border/80 bg-background/70">
              <span className={cn("font-mono text-2xl font-bold leading-none tabular-nums", scoreColorClass(score))}>
                {score}
              </span>
              <span className="mt-1 text-[0.75rem] text-muted-foreground">安全分</span>
            </div>
            <div className="min-w-0 space-y-1.5">
              <div className="flex flex-wrap items-center gap-2">
                <h2 className="text-base font-semibold text-foreground">实时安全防护与威胁响应中心</h2>
                <Badge
                  variant="outline"
                  className={cn(
                    "shrink-0 whitespace-nowrap text-[0.75rem]",
                    data?.overall_status === "critical"
                      ? "border-danger/40 bg-danger/10 text-danger"
                      : data?.overall_status === "attention"
                        ? "border-warning/40 bg-warning/10 text-warning"
                        : "border-success/40 bg-success/10 text-success",
                  )}
                >
                  {data?.overall_status === "critical"
                    ? "发现严重威胁"
                    : data?.overall_status === "attention"
                      ? "存在需关注告警"
                      : "防线运行平稳"}
                </Badge>
                <Badge variant="outline" className="border-border/70 bg-background/60 text-[0.75rem] text-muted-foreground">
                  {data?.capabilities?.sub2api_connected ? "Sub2API 只读遥测" : "纯上游防线模式"}
                </Badge>
              </div>
              <div className="flex flex-wrap items-center gap-2 pt-0.5 text-[0.75rem]">
                <span className="inline-flex items-center gap-1 rounded border border-danger/30 bg-danger/10 px-2 py-0.5 font-medium text-danger tabular-nums">
                  严重 {data?.critical_count ?? 0}
                </span>
                <span className="inline-flex items-center gap-1 rounded border border-orange-500/30 bg-orange-500/10 px-2 py-0.5 font-medium text-orange-600 dark:text-orange-400 tabular-nums">
                  高危 {data?.high_count ?? 0}
                </span>
                <span className="inline-flex items-center gap-1 rounded border border-warning/30 bg-warning/10 px-2 py-0.5 font-medium text-warning tabular-nums">
                  预警 {data?.warning_count ?? 0}
                </span>
                <span className="text-muted-foreground">
                  <AutoRefreshCountdown
                    intervalSeconds={15}
                    resetKey={countdownResetKey}
                    onTrigger={overview.refetch}
                    suffix=" 秒后自动刷新"
                  />{" "}·{" "}
                  <Link to="/settings?tab=notifications" className="underline underline-offset-2 hover:text-foreground">
                    去配置 TG / 飞书安全通知出口
                  </Link>
                </span>
              </div>
            </div>
          </div>

          <div className="flex shrink-0 flex-wrap items-center gap-2 lg:justify-end xl:flex-nowrap">
            <div className="flex shrink-0 rounded-md border border-border/70 bg-background/60 p-0.5">
              {WINDOW_OPTIONS.map((opt) => (
                <Button
                  key={opt.value}
                  type="button"
                  size="sm"
                  variant={windowKey === opt.value ? "default" : "ghost"}
                  className="h-7 shrink-0 whitespace-nowrap px-2.5 text-xs"
                  onClick={() => setWindowKey(opt.value)}
                >
                  {opt.label}
                </Button>
              ))}
            </div>
            <Button variant="outline" size="sm" className="h-8 shrink-0 whitespace-nowrap gap-1.5" onClick={openPolicyDialog} disabled={!data}>
              <SlidersHorizontal className="size-3.5" />
              防护阈值
            </Button>
            <Button variant="outline" size="sm" className="h-8 shrink-0 whitespace-nowrap gap-1.5" onClick={() => triggerScan(false)} disabled={scanning}>
              <RefreshCw className={cn("size-3.5", scanning && "animate-spin")} />
              立即扫描
            </Button>
            <Button size="sm" className="h-8 shrink-0 whitespace-nowrap gap-1.5" onClick={() => triggerScan(true)} disabled={scanning}>
              <Send className="size-3.5" />
              扫描并报警
            </Button>
          </div>
        </CardContent>
      </Card>

      {data && !data.capabilities?.sub2api_connected ? (
        <div className="flex flex-col justify-between gap-2 rounded-lg border border-warning/35 bg-warning/8 px-3.5 py-2 text-xs sm:flex-row sm:items-center">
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

      {/* 下方实战标签页 */}
      <Tabs value={activeTab} onValueChange={setActiveTab} className="space-y-3">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <TabsList className="ops-surface h-auto flex-wrap justify-start rounded-lg border p-1 shadow-none">
            <TabsTrigger value="threats" className="gap-1.5 px-3 py-1.5 text-xs">
              <ShieldAlert className="size-3.5" />
              实时威胁与止血 ({filteredAlerts.length})
            </TabsTrigger>
            <TabsTrigger value="ips" className="gap-1.5 px-3 py-1.5 text-xs">
              <Flame className="size-3.5" />
              可疑攻击 IP 榜 ({data?.suspicious_ips?.length ?? 0})
            </TabsTrigger>
            <TabsTrigger value="finance" className="gap-1.5 px-3 py-1.5 text-xs">
              <Wallet className="size-3.5" />
              资金与支付异动 ({(data?.fund_anomalies?.length ?? 0) + (data?.payment_anomalies?.length ?? 0)})
            </TabsTrigger>
            <TabsTrigger value="register" className="gap-1.5 px-3 py-1.5 text-xs">
              <Users className="size-3.5" />
              批量注册与审计 ({(data?.bulk_registrations?.length ?? 0) + (data?.admin_audits?.length ?? 0)})
            </TabsTrigger>
            <TabsTrigger value="beginner" className="gap-1.5 px-3 py-1.5 text-xs">
              <BookOpen className="size-3.5" />
              新手体检与 Sub2API 白话百科
            </TabsTrigger>
          </TabsList>

          {selectedCategory !== "all" ? (
            <Button variant="ghost" size="sm" className="h-7 text-xs" onClick={() => setSelectedCategory("all")}>
              清除维度筛选
            </Button>
          ) : null}
        </div>

        {/* 1. 实时威胁与止血 */}
        <TabsContent value="threats" className="space-y-2.5">
          <div className="flex items-center justify-between rounded-lg border border-border/70 bg-background/50 px-3 py-2 text-xs">
            <span className="text-muted-foreground">
              统计周期：{data?.window_label ?? "近 1 小时"} · 每 2 分钟后台静默巡检并按规则冷却推送
            </span>
            <label className="flex cursor-pointer items-center gap-2 text-muted-foreground">
              <Switch checked={showAcked} onCheckedChange={setShowAcked} />
              <span>显示已标记处理的历史告警</span>
            </label>
          </div>

          {filteredAlerts.length === 0 ? (
            <Card className="ops-surface border shadow-none">
              <CardContent className="flex items-center gap-3 py-8 text-sm text-muted-foreground">
                <CheckCircle2 className="size-5 text-success" />
                <span>当前筛选范围下暂无未处理的风险告警，防线状态健康。</span>
              </CardContent>
            </Card>
          ) : (
            <div className={cn("grid grid-cols-1 gap-2.5", filteredAlerts.length > 1 && "2xl:grid-cols-2")}>
              {filteredAlerts.map((item) => (
                <Card
                  key={item.fingerprint}
                  className={cn(
                    "ops-surface border shadow-none",
                    item.acknowledged && "opacity-65",
                  )}
                >
                  <CardContent className="space-y-2.5 p-4">
                    <div className="flex flex-col justify-between gap-2 sm:flex-row sm:items-start">
                      <div className="space-y-1">
                        <div className="flex flex-wrap items-center gap-2">
                          <Badge variant="outline" className={cn("shrink-0 whitespace-nowrap text-[0.75rem]", severityBadgeClass(item.severity))}>
                            {severityLabel(item.severity)}
                          </Badge>
                          <Badge variant="outline" className="shrink-0 whitespace-nowrap border-border bg-background/70 text-[0.75rem]">
                            {item.category_label}
                          </Badge>
                          <h3 className="text-sm font-semibold text-foreground">{item.title}</h3>
                          {item.acknowledged ? (
                            <Badge variant="outline" className="border-success/30 bg-success/10 text-[0.75rem] text-success">
                              已处理
                            </Badge>
                          ) : null}
                        </div>
                        <p className="text-xs text-muted-foreground">{item.summary}</p>
                      </div>
                      <div className="flex shrink-0 items-center gap-2">
                        <span className="text-[0.75rem] text-muted-foreground tabular-nums">
                          命中 {item.occurrence_count} 次 · {relativeTime(item.last_seen_at)}
                        </span>
                        <Button
                          variant="outline"
                          size="sm"
                          className="h-7 gap-1 px-2.5 text-xs"
                          disabled={ackingId === item.id}
                          onClick={() => toggleAck(item)}
                        >
                          <Check className="size-3.5" />
                          {item.acknowledged ? "取消已处理" : "标记已处理"}
                        </Button>
                      </div>
                    </div>

                    <div className="grid grid-cols-1 gap-3 rounded-lg border border-border/60 bg-background/55 p-3 text-xs md:grid-cols-2">
                      <p className="leading-5 text-muted-foreground">{item.plain_explain}</p>
                      <p className="leading-5 text-foreground/90">{item.action_guide}</p>
                    </div>
                  </CardContent>
                </Card>
              ))}
            </div>
          )}
        </TabsContent>

        {/* 2. 可疑攻击 IP 榜 */}
        <TabsContent value="ips">
          <Card className="ops-surface border shadow-none">
            <CardHeader className="flex flex-row flex-wrap items-center justify-between gap-2 pb-2">
              <div className="flex flex-wrap items-center gap-2">
                <CardTitle className="text-sm font-semibold">可疑来源 IP（点击复制 Nginx 封禁）</CardTitle>
                {(data?.policy?.trusted_ips ?? []).length > 0 ? (
                  <Badge variant="outline" className="border-success/35 bg-success/10 text-[0.75rem] text-success">
                    白名单 {(data?.policy?.trusted_ips ?? []).length} 项
                  </Badge>
                ) : null}
              </div>
              <Button variant="outline" size="sm" className="h-7 px-2.5 text-xs" onClick={openPolicyDialog}>
                <ShieldCheck className="mr-1.5 size-3.5 text-success" />
                管理白名单
              </Button>
            </CardHeader>
            <CardContent className="space-y-2.5">
              {(data?.policy?.trusted_ips ?? []).length > 0 ? (
                <div className="rounded-lg border border-success/25 bg-success/5 p-2.5">
                  <div className="mb-1.5 flex items-center gap-1.5 text-xs font-medium text-success">
                    <ShieldCheck className="size-3.5 shrink-0" />
                    <span>已启用可信白名单（自动跳过 401/拒绝/高频检测，本机环回默认放行）</span>
                  </div>
                  <div className="flex flex-wrap gap-1.5">
                    {(data?.policy?.trusted_ips ?? []).map((tip) => (
                      <Badge
                        key={tip}
                        variant="outline"
                        className="gap-1 border-success/30 bg-background/80 pr-1 font-mono text-[0.75rem] text-foreground"
                      >
                        <span>{tip}</span>
                        <button
                          type="button"
                          aria-label={`移除白名单 ${tip}`}
                          disabled={updatingTrustedIP === tip}
                          onClick={() => void removeTrustedIP(tip)}
                          className="rounded p-0.5 text-muted-foreground hover:bg-muted hover:text-danger disabled:opacity-50"
                        >
                          <X className="size-3" />
                        </button>
                      </Badge>
                    ))}
                  </div>
                </div>
              ) : null}
              {(data?.suspicious_ips ?? []).length === 0 ? (
                <p className="py-6 text-center text-xs text-muted-foreground">当前窗口内未发现触发阈值的高风险攻击 IP。</p>
              ) : (
                (data?.suspicious_ips ?? []).map((ip) => (
                  <div
                    key={ip.client_ip}
                    className="flex flex-col justify-between gap-3 rounded-lg border border-border/70 bg-background/60 p-3 md:flex-row md:items-center"
                  >
                    <div className="min-w-0 space-y-1">
                      <div className="flex flex-wrap items-center gap-2">
                        <span className="font-mono text-sm font-semibold text-foreground">{ip.client_ip}</span>
                        <Badge variant="outline" className={cn("text-[0.75rem]", severityBadgeClass(ip.risk_level))}>
                          {severityLabel(ip.risk_level)}
                        </Badge>
                        {ip.ops_blocked ? (
                          <Badge variant="outline" className="border-danger/40 bg-danger/10 text-[0.75rem] text-danger">
                            OPS 已 429 封锁
                          </Badge>
                        ) : null}
                        {(ip.reasons ?? []).map((r) => (
                          <Badge key={r} variant="outline" className="border-border bg-muted/30 text-[0.75rem]">
                            {r}
                          </Badge>
                        ))}
                      </div>
                      <p className="text-xs text-muted-foreground">{ip.plain_hint}</p>
                      <p className="font-mono text-[0.75rem] text-muted-foreground tabular-nums">
                        总命中 {ip.total_hits} · 网关拒绝 {ip.reject_hits} · 登录401 {ip.auth_401_hits} · 无效Key {ip.invalid_key_hits} · 接口调用 {ip.usage_requests} · 最近 {relativeTime(ip.last_seen_at)}
                      </p>
                    </div>
                    <div className="flex shrink-0 flex-wrap items-center gap-2">
                      <Button
                        variant="outline"
                        size="sm"
                        className="h-8 gap-1.5 border-success/35 text-xs text-success hover:bg-success/10 hover:text-success"
                        disabled={updatingTrustedIP === ip.client_ip}
                        onClick={() => void addTrustedIP(ip.client_ip)}
                      >
                        <ShieldCheck className="size-3.5" />
                        {updatingTrustedIP === ip.client_ip ? "加白中..." : "加入白名单"}
                      </Button>
                      <Button
                        variant="outline"
                        size="sm"
                        className="h-8 shrink-0 gap-1.5 font-mono text-xs"
                        onClick={() => void copyNginxDeny(ip.client_ip, ip.nginx_deny_snippet)}
                      >
                        {copiedIP === ip.client_ip ? <Check className="size-3.5 text-success" /> : <Copy className="size-3.5" />}
                        {ip.nginx_deny_snippet}
                      </Button>
                    </div>
                  </div>
                ))
              )}
            </CardContent>
          </Card>
        </TabsContent>

        {/* 3. 资金与支付异动 */}
        <TabsContent value="finance" className="grid grid-cols-1 gap-3 lg:grid-cols-2">
          <Card className="ops-surface border shadow-none">
            <CardHeader className="pb-2">
              <CardTitle className="text-sm font-semibold">资金与额度异动（调账 / 兑换 / 高耗 / 渠道耗尽）</CardTitle>
            </CardHeader>
            <CardContent className="space-y-2">
              {(data?.fund_anomalies ?? []).length === 0 ? (
                <p className="py-6 text-center text-xs text-muted-foreground">暂无异常人工调账或超额消耗记录。</p>
              ) : (
                (data?.fund_anomalies ?? []).map((item, idx) => (
                  <div key={`${item.kind}-${idx}`} className="rounded-lg border border-border/70 bg-background/60 p-3 text-xs">
                    <div className="flex items-center justify-between gap-2">
                      <div className="flex items-center gap-2">
                        <Badge variant="outline" className={severityBadgeClass(item.severity)}>
                          {severityLabel(item.severity)}
                        </Badge>
                        <span className="font-semibold text-foreground">{item.subject}</span>
                      </div>
                      <span className="font-mono font-semibold text-foreground tabular-nums">{money(item.amount_usd)}</span>
                    </div>
                    <p className="mt-1 text-muted-foreground">{item.detail}</p>
                    <p className="mt-1 text-[0.75rem] text-muted-foreground">{item.plain_explain}</p>
                  </div>
                ))
              )}
            </CardContent>
          </Card>

          <Card className="ops-surface border shadow-none">
            <CardHeader className="pb-2">
              <CardTitle className="text-sm font-semibold">支付回调、退款与高频取消刷单</CardTitle>
            </CardHeader>
            <CardContent className="space-y-2">
              {(data?.payment_anomalies ?? []).length === 0 ? (
                <p className="py-6 text-center text-xs text-muted-foreground">近期支付订单回调与退款状态平稳。</p>
              ) : (
                (data?.payment_anomalies ?? []).map((item, idx) => (
                  <div key={`${item.kind}-${item.order_id ?? idx}`} className="rounded-lg border border-border/70 bg-background/60 p-3 text-xs">
                    <div className="flex items-center justify-between gap-2">
                      <div className="flex flex-wrap items-center gap-1.5">
                        <Badge variant="outline" className={severityBadgeClass(item.severity)}>
                          {item.status}
                        </Badge>
                        {item.order_id ? <span className="font-mono font-semibold">订单 #{item.order_id}</span> : null}
                        {item.client_ip ? <span className="font-mono text-muted-foreground">{item.client_ip}</span> : null}
                      </div>
                      {item.amount > 0 ? (
                        <span className="font-mono font-semibold tabular-nums">{money(item.amount)}</span>
                      ) : null}
                    </div>
                    {item.detail ? <p className="mt-1 text-muted-foreground">{item.detail}</p> : null}
                    <p className="mt-1 text-[0.75rem] text-muted-foreground">{item.plain_explain}</p>
                  </div>
                ))
              )}
            </CardContent>
          </Card>
        </TabsContent>

        {/* 4. 批量注册、Key盗刷与后台审计 */}
        <TabsContent value="register" className="grid grid-cols-1 gap-3 lg:grid-cols-2">
          <Card className="ops-surface border shadow-none">
            <CardHeader className="pb-2">
              <CardTitle className="text-sm font-semibold">恶意批量注册 & Key 多 IP 并发盗刷</CardTitle>
            </CardHeader>
            <CardContent className="space-y-2.5">
              {(data?.bulk_registrations ?? []).map((cl) => (
                <div key={`${cl.cluster_type}-${cl.pattern}`} className="rounded-lg border border-warning/35 bg-warning/5 p-3 text-xs">
                  <div className="flex items-center justify-between gap-2">
                    <span className="font-mono font-semibold text-foreground">{cl.pattern}</span>
                    <Badge variant="outline" className={severityBadgeClass(cl.severity)}>
                      批量注册 {cl.account_count} 个
                    </Badge>
                  </div>
                  <p className="mt-1 text-muted-foreground">{cl.plain_explain}</p>
                  {cl.sample_emails && cl.sample_emails.length > 0 ? (
                    <p className="mt-1 font-mono text-[0.75rem] text-muted-foreground">样本（已脱敏）：{cl.sample_emails.join(" · ")}</p>
                  ) : null}
                </div>
              ))}

              {(data?.key_abuses ?? []).map((k) => (
                <div key={k.api_key_id} className="rounded-lg border border-border/70 bg-background/60 p-3 text-xs">
                  <div className="flex items-center justify-between gap-2">
                    <span className="font-semibold text-foreground">
                      API Key #{k.api_key_id}（用户 #{k.user_id}）
                    </span>
                    <Badge variant="outline" className="border-warning/40 bg-warning/10 text-warning tabular-nums">
                      {k.distinct_ips} 个并发 IP · {money(k.actual_cost_usd)}
                    </Badge>
                  </div>
                  <p className="mt-1 text-muted-foreground">{k.plain_explain}</p>
                </div>
              ))}

              {(data?.bulk_registrations ?? []).length === 0 && (data?.key_abuses ?? []).length === 0 ? (
                <p className="py-6 text-center text-xs text-muted-foreground">未发现异常批量注册军团或单 Key 多地盗刷。</p>
              ) : null}
            </CardContent>
          </Card>

          <Card className="ops-surface border shadow-none">
            <CardHeader className="pb-2">
              <CardTitle className="text-sm font-semibold">Sub2API 近期高危管理操作与删 Key 审计</CardTitle>
            </CardHeader>
            <CardContent className="space-y-1.5">
              {(data?.admin_audits ?? []).length === 0 ? (
                <p className="py-6 text-center text-xs text-muted-foreground">当前窗口内暂无后台高危管理与删除记录。</p>
              ) : (
                (data?.admin_audits ?? []).slice(0, 12).map((au, idx) => (
                  <div
                    key={`${au.action}-${idx}`}
                    className="flex items-center justify-between gap-2 rounded-md border border-border/60 bg-background/55 px-2.5 py-2 text-xs"
                  >
                    <div className="min-w-0">
                      <div className="flex items-center gap-1.5">
                        <span className="font-medium text-foreground">{au.plain_label}</span>
                        <span className="font-mono text-[0.75rem] text-muted-foreground">{au.actor_masked || "system"}</span>
                      </div>
                      <p className="truncate font-mono text-[0.75rem] text-muted-foreground">
                        {au.action} · {au.client_ip} · HTTP {au.status_code}
                      </p>
                    </div>
                    <span className="shrink-0 text-[0.75rem] text-muted-foreground">{relativeTime(au.created_at)}</span>
                  </div>
                ))
              )}
            </CardContent>
          </Card>
        </TabsContent>

        {/* 5. 新手体检与 Sub2API 白话百科 */}
        <TabsContent value="beginner" className="space-y-3">
          <Card className="ops-surface border shadow-none">
            <CardHeader className="pb-2">
              <CardTitle className="text-sm font-semibold">新手站长 5 项安全配置自检清单</CardTitle>
            </CardHeader>
            <CardContent className="grid grid-cols-1 gap-2.5 md:grid-cols-2">
              {(data?.posture_checks ?? []).map((chk) => (
                <div key={chk.key} className="rounded-lg border border-border/70 bg-background/60 p-3 text-xs">
                  <div className="flex items-center justify-between gap-2">
                    <span className="font-semibold text-foreground">{chk.title}</span>
                    <Badge
                      variant="outline"
                      className={cn(
                        "text-[0.75rem]",
                        chk.status === "pass"
                          ? "border-success/40 bg-success/10 text-success"
                          : chk.status === "warn"
                            ? "border-warning/40 bg-warning/10 text-warning"
                            : "border-danger/40 bg-danger/10 text-danger",
                      )}
                    >
                      {chk.status === "pass" ? "已达标" : chk.status === "warn" ? "建议优化" : "亟待修复"}
                    </Badge>
                  </div>
                  <p className="mt-1 text-foreground/90">{chk.summary}</p>
                  <p className="mt-1 text-[0.75rem] text-muted-foreground">操作指引：{chk.beginner_tip}</p>
                </div>
              ))}
            </CardContent>
          </Card>

          <Card className="ops-surface border shadow-none">
            <CardHeader className="space-y-2.5 pb-2">
              <div className="flex flex-col gap-2 sm:flex-row sm:items-center sm:justify-between">
                <CardTitle className="flex items-center gap-2 text-sm font-semibold">
                  <span>Sub2API 与常见报错术语百科</span>
                  <Badge variant="outline" className="text-[0.75rem] font-normal text-muted-foreground">
                    {filteredGlossary.length === allGlossary.length
                      ? `共 ${allGlossary.length} 条`
                      : `命中 ${filteredGlossary.length} / ${allGlossary.length} 条`}
                  </Badge>
                </CardTitle>
                <div className="relative w-full sm:w-72">
                  <Search className="pointer-events-none absolute left-2.5 top-2 size-3.5 text-muted-foreground" />
                  <Input
                    value={glossarySearch}
                    onChange={(e) => setGlossarySearch(e.target.value)}
                    placeholder="搜索状态码或报错，如 403 / 405 / 502 / 限流..."
                    className="h-8 pl-8 pr-7 text-xs"
                  />
                  {glossarySearch ? (
                    <button
                      type="button"
                      aria-label="清空百科搜索"
                      onClick={() => setGlossarySearch("")}
                      className="absolute right-2 top-2 rounded p-0.5 text-muted-foreground hover:text-foreground"
                    >
                      <X className="size-3.5" />
                    </button>
                  ) : null}
                </div>
              </div>

              {glossaryCategories.length > 0 ? (
                <div className="flex flex-wrap items-center gap-1.5">
                  <button
                    type="button"
                    onClick={() => setGlossaryCategory("all")}
                    className={cn(
                      "rounded-full border px-2.5 py-0.5 text-[0.75rem] transition-colors",
                      glossaryCategory === "all"
                        ? "border-primary bg-primary text-primary-foreground"
                        : "border-border bg-muted/25 text-muted-foreground hover:text-foreground",
                    )}
                  >
                    全部 ({allGlossary.length})
                  </button>
                  {glossaryCategories.map(([cat, count]) => (
                    <button
                      key={cat}
                      type="button"
                      onClick={() => setGlossaryCategory((prev) => (prev === cat ? "all" : cat))}
                      className={cn(
                        "rounded-full border px-2.5 py-0.5 text-[0.75rem] transition-colors",
                        glossaryCategory === cat
                          ? "border-primary bg-primary text-primary-foreground"
                          : "border-border bg-muted/25 text-muted-foreground hover:text-foreground",
                      )}
                    >
                      {cat} ({count})
                    </button>
                  ))}
                </div>
              ) : null}
            </CardHeader>
            <CardContent className="grid grid-cols-1 gap-2.5 md:grid-cols-2">
              {filteredGlossary.length > 0 ? (
                filteredGlossary.map((g) => (
                  <div key={g.term} className="flex flex-col justify-between rounded-lg border border-border/70 bg-background/60 p-3 text-xs">
                    <div>
                      <div className="flex flex-wrap items-center justify-between gap-2">
                        <span className="font-mono font-semibold text-foreground">{g.term}</span>
                        <Badge variant="outline" className="border-border bg-muted/30 text-[0.75rem]">
                          {g.category}
                        </Badge>
                      </div>
                      <p className="mt-1 font-medium text-foreground">{g.plain_title}</p>
                      <p className="mt-1 leading-5 text-muted-foreground">{g.explanation}</p>
                    </div>
                    <p className="mt-2 border-t border-border/50 pt-1.5 text-[0.75rem] text-brand">
                      处置建议：{g.action_tip}
                    </p>
                  </div>
                ))
              ) : (
                <div className="col-span-full flex flex-col items-center justify-center gap-2 rounded-lg border border-dashed border-border/70 py-8 text-xs text-muted-foreground">
                  <p>未找到匹配的报错码或术语，可试试「403」「405」「502」或「余额」。</p>
                  <Button
                    type="button"
                    size="sm"
                    variant="outline"
                    className="h-7 px-2.5 text-xs"
                    onClick={() => {
                      setGlossarySearch("")
                      setGlossaryCategory("all")
                    }}
                  >
                    重置筛选
                  </Button>
                </div>
              )}
            </CardContent>
          </Card>
        </TabsContent>
      </Tabs>

      {/* 安全策略与报警阈值弹窗 */}
      <Dialog open={policyOpen} onOpenChange={setPolicyOpen}>
        <DialogContent className="max-h-[85vh] w-[calc(100vw-2rem)] overflow-y-auto sm:max-w-2xl">
          <DialogHeader>
            <DialogTitle className="flex items-center gap-2">
              <Bell className="size-4" />
              安全防护阈值与多渠道报警策略
            </DialogTitle>
            <DialogDescription>
              命中高危项后通过已配置通知渠道推送告警。
            </DialogDescription>
          </DialogHeader>

          {policyDraft ? (
            <div className="space-y-4 py-1 text-xs">
              <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
                <div className="flex items-center justify-between rounded-lg border border-border p-3">
                  <div>
                    <p className="font-medium text-foreground">启用定时安全巡检</p>
                    <p className="text-[0.75rem] text-muted-foreground">每 2 分钟只读检查全部风险维度</p>
                  </div>
                  <Switch
                    checked={policyDraft.enabled}
                    onCheckedChange={(v) => setPolicyDraft({ ...policyDraft, enabled: v })}
                  />
                </div>
                <div className="flex items-center justify-between rounded-lg border border-border p-3">
                  <div>
                    <p className="font-medium text-foreground">自动多渠道推送报警</p>
                    <p className="text-[0.75rem] text-muted-foreground">发现高危风险主动向手机发通知</p>
                  </div>
                  <Switch
                    checked={policyDraft.auto_notify}
                    onCheckedChange={(v) => setPolicyDraft({ ...policyDraft, auto_notify: v })}
                  />
                </div>
              </div>

              <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
                <div className="grid gap-1.5">
                  <Label>最低触发报警等级</Label>
                  <Select
                    value={policyDraft.notify_min_severity}
                    onValueChange={(v) =>
                      setPolicyDraft({
                        ...policyDraft,
                        notify_min_severity: v as SecurityPolicy["notify_min_severity"],
                      })
                    }
                  >
                    <SelectTrigger>
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      <SelectItem value="critical">仅严重（减少打扰）</SelectItem>
                      <SelectItem value="high">高危及以上（推荐）</SelectItem>
                      <SelectItem value="warning">全部预警及以上</SelectItem>
                    </SelectContent>
                  </Select>
                </div>
                <div className="grid gap-1.5">
                  <Label htmlFor="sec-cooldown">同指纹告警冷却时间（分钟）</Label>
                  <Input
                    id="sec-cooldown"
                    type="number"
                    value={policyDraft.cooldown_minutes}
                    onChange={(e) => setPolicyDraft({ ...policyDraft, cooldown_minutes: Number(e.target.value) || 15 })}
                  />
                </div>
                <div className="grid gap-1.5">
                  <Label htmlFor="sec-cpu">服务器 CPU 警戒 (%)</Label>
                  <Input
                    id="sec-cpu"
                    type="number"
                    value={policyDraft.cpu_percent_threshold}
                    onChange={(e) => setPolicyDraft({ ...policyDraft, cpu_percent_threshold: Number(e.target.value) || 85 })}
                  />
                </div>
                <div className="grid gap-1.5">
                  <Label htmlFor="sec-qps">DDoS QPS 突增阈值</Label>
                  <Input
                    id="sec-qps"
                    type="number"
                    value={policyDraft.qps_anomaly_threshold}
                    onChange={(e) => setPolicyDraft({ ...policyDraft, qps_anomaly_threshold: Number(e.target.value) || 80 })}
                  />
                </div>
                <div className="grid gap-1.5">
                  <Label htmlFor="sec-401">单 IP 401 爆破阈值（次）</Label>
                  <Input
                    id="sec-401"
                    type="number"
                    value={policyDraft.brute_force_401_threshold}
                    onChange={(e) => setPolicyDraft({ ...policyDraft, brute_force_401_threshold: Number(e.target.value) || 60 })}
                  />
                </div>
                <div className="grid gap-1.5">
                  <Label htmlFor="sec-key">单 IP 无效 Key 试探阈值</Label>
                  <Input
                    id="sec-key"
                    type="number"
                    value={policyDraft.invalid_key_reject_threshold}
                    onChange={(e) => setPolicyDraft({ ...policyDraft, invalid_key_reject_threshold: Number(e.target.value) || 80 })}
                  />
                </div>
                <div className="grid gap-1.5">
                  <Label htmlFor="sec-reg">同域批量注册预警阈值</Label>
                  <Input
                    id="sec-reg"
                    type="number"
                    value={policyDraft.bulk_register_domain_threshold}
                    onChange={(e) => setPolicyDraft({ ...policyDraft, bulk_register_domain_threshold: Number(e.target.value) || 5 })}
                  />
                </div>
                <div className="grid gap-1.5">
                  <Label htmlFor="sec-multiip">单 Key 多 IP 并发盗刷阈值</Label>
                  <Input
                    id="sec-multiip"
                    type="number"
                    value={policyDraft.key_multi_ip_threshold}
                    onChange={(e) => setPolicyDraft({ ...policyDraft, key_multi_ip_threshold: Number(e.target.value) || 5 })}
                  />
                </div>
              </div>

              <div className="grid gap-1.5">
                <Label htmlFor="sec-trusted-ips">可信 IP / 网段白名单（每行一个 IP 或 CIDR）</Label>
                <Textarea
                  id="sec-trusted-ips"
                  rows={3}
                  value={trustedIPsText}
                  onChange={(e) => setTrustedIPsText(e.target.value)}
                  placeholder={"例如：\n198.51.100.10\n10.0.0.0/8"}
                  className="font-mono text-xs"
                />
                <p className="text-[0.75rem] text-muted-foreground">
                  命中白名单或本机环回地址的流量将自动跳过登录 401 爆破、入口拒绝与单 IP 突发检测。
                </p>
              </div>
            </div>
          ) : null}

          <DialogFooter>
            <Button variant="outline" onClick={() => setPolicyOpen(false)}>
              取消
            </Button>
            <Button onClick={savePolicy} disabled={savingPolicy}>
              {savingPolicy ? "保存中..." : "保存策略"}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </div>
  )
}
