"use client"

import { useEffect, useMemo, useState } from "react"
import { toast } from "sonner"
import { Plus, RefreshCw } from "lucide-react"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card"
import { Input } from "@/components/ui/input"
import { apiFetch } from "@/lib/api"
import { useAddOwnedSite } from "@/lib/add-owned-site-context"
import { relativeTime } from "@/lib/format"
import { useOHLaoRuntimeSnapshot, useOHLaoSchedulerAccounts, useOwnedSiteAccountLedger, useOwnedSites } from "@/lib/queries"
import { useTriggerRefresh } from "@/lib/refresh-context"
import { cn } from "@/lib/utils"
import { useOpsWorkspace } from "@/lib/ops-workspace-context"
import { InstanceDataNotice } from "@/components/monitor/instance-data-notice"
import type { OHLaoSchedulerAccount, OHLaoSchedulerGroup, OHLaoSourceState, OwnedPoolAccountLedgerItem, OwnedSite } from "@/lib/api-types"

import { accountPoolTypeLabel, isAccountPoolSite } from "@/features/pools/shared"
import { AccountPoolPanel } from "@/features/pools/pool-detail-drawer"

export default function AccountPoolsPage() {
  const { isMainInstance, selectedInstanceID } = useOpsWorkspace()
  const runtime = useOHLaoRuntimeSnapshot("5m", true, isMainInstance)
  const scheduler = useOHLaoSchedulerAccounts("", 200, isMainInstance)
  const ownedSites = useOwnedSites()
  const refresh = useTriggerRefresh()
  const { openAddPool, openEditPool } = useAddOwnedSite()
  const [checking, setChecking] = useState<number | null>(null)
  const [deleting, setDeleting] = useState<number | null>(null)
  const [syncing, setSyncing] = useState(false)
  const [kindFilter, setKindFilter] = useState<string>("all")
  const [refreshCountdown, setRefreshCountdown] = useState(15)
  const accountPoolSites = useMemo(
    () => (ownedSites.data ?? []).filter(isAccountPoolSite),
    [ownedSites.data],
  )
  const kindBuckets = useMemo(() => {
    const counts = new Map<string, number>()
    for (const s of accountPoolSites) {
      const lbl = accountPoolTypeLabel(s)
      counts.set(lbl, (counts.get(lbl) ?? 0) + 1)
    }
    return Array.from(counts.entries())
  }, [accountPoolSites])
  const filteredPoolSites = useMemo(() => {
    if (kindFilter === "all") return accountPoolSites
    return accountPoolSites.filter((s) => accountPoolTypeLabel(s) === kindFilter)
  }, [accountPoolSites, kindFilter])
  const healthyPools = accountPoolSites.filter((s) => s.enabled && !s.last_error && (s.last_status == null || s.last_status < 400)).length
  const failedPools = accountPoolSites.filter((s) => s.enabled && (Boolean(s.last_error) || (s.last_status != null && s.last_status >= 400))).length
  const mainPoolStats = runtime.data?.account_pool

  useEffect(() => {
    const timer = window.setInterval(() => setRefreshCountdown((value) => value - 1), 1000)
    return () => window.clearInterval(timer)
  }, [])

  useEffect(() => {
    if (refreshCountdown > 0) return
    refresh()
    setRefreshCountdown(15)
  }, [refresh, refreshCountdown])

  if (!isMainInstance) {
    return (
      <div className="space-y-3">
        <InstanceDataNotice
          title="当前副站尚未接入账号池状态接口"
          detail={`当前选择的实例（${selectedInstanceID}）不会回退展示 Sub2API 主站的账号和号池数据。接入副站采集器后，这里会显示副站自己的状态。`}
        />
      </div>
    )
  }

  function refreshAll() {
    refresh()
    setRefreshCountdown(15)
    runtime.refetch()
    scheduler.refetch()
    ownedSites.refetch()
  }

  async function syncAll() {
    setSyncing(true)
    refreshAll()
    toast.success("整体状态同步已触发")
    window.setTimeout(() => setSyncing(false), 900)
  }

  async function checkOwnedSite(site: OwnedSite) {
    setChecking(site.id)
    try {
      await apiFetch(`/owned-sites/${site.id}/check`, { method: "POST" })
      toast.success(`${site.name} 检测完成`)
      refreshAll()
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "检测失败")
      refreshAll()
    } finally {
      setChecking(null)
    }
  }

  async function deleteOwnedSite(site: OwnedSite) {
    if (!window.confirm(`确定删除号池入口「${site.name}」吗？`)) return
    setDeleting(site.id)
    try {
      await apiFetch(`/owned-sites/${site.id}`, { method: "DELETE" })
      toast.success("号池入口已删除")
      refreshAll()
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "删除失败")
    } finally {
      setDeleting(null)
    }
  }

  return (
    <div className="space-y-3">
      <div className="flex flex-col gap-2 sm:flex-row sm:items-center sm:justify-between">
        <div>
          <h2 className="text-sm font-semibold text-foreground">全开源生态号池整体总览</h2>
          <p className="text-xs text-muted-foreground">
            把 Sub2API 主站与 NewAPI、One-API、Veloera、Codex2API、CPA、CRS、LiteLLM、GPT-Load 统一拉齐查看整体可用性。
          </p>
        </div>
        <div className="flex flex-wrap items-center gap-2">
          <Button variant="outline" size="sm" className="gap-1.5" onClick={syncAll}>
            <RefreshCw className={cn("size-3.5", syncing || runtime.loading || scheduler.loading || ownedSites.loading ? "animate-spin" : "")} />
            刷新
          </Button>
          <Button size="sm" className="gap-1.5" onClick={openAddPool}>
            <Plus className="size-3.5" />
            新增号池
          </Button>
        </div>
      </div>

      {/* 整体态势汇总卡片 */}
      <div className="grid grid-cols-2 gap-2.5 lg:grid-cols-4">
        <Card className="ops-surface border shadow-none">
          <CardContent className="p-3.5">
            <p className="text-[11px] text-muted-foreground">主站 Sub2API 账号池</p>
            <p className="mt-1 font-mono text-xl font-semibold text-foreground tabular-nums">
              {mainPoolStats ? `${mainPoolStats.schedulable} / ${mainPoolStats.total}` : `${scheduler.data?.items?.length ?? 0}`}
            </p>
            <p className="mt-0.5 text-[11px] text-muted-foreground">
              {mainPoolStats ? `冷却 ${mainPoolStats.cooling} · 异常 ${mainPoolStats.abnormal}` : "可调度账号 / 总数"}
            </p>
          </CardContent>
        </Card>
        <Card className="ops-surface border shadow-none">
          <CardContent className="p-3.5">
            <p className="text-[11px] text-muted-foreground">外部接入号池总数</p>
            <p className="mt-1 font-mono text-xl font-semibold text-foreground tabular-nums">
              {accountPoolSites.length} <span className="text-xs font-normal text-muted-foreground">个项目</span>
            </p>
            <p className="mt-0.5 text-[11px] text-muted-foreground">覆盖 {kindBuckets.length} 种 GitHub 开源生态</p>
          </CardContent>
        </Card>
        <Card className="ops-surface border shadow-none">
          <CardContent className="p-3.5">
            <p className="text-[11px] text-muted-foreground">号池在线健康状态</p>
            <p className="mt-1 font-mono text-xl font-semibold text-success tabular-nums">
              {healthyPools} <span className="text-xs font-normal text-muted-foreground">正常</span>
              {failedPools > 0 ? <span className="ml-2 text-danger">{failedPools} 异常</span> : null}
            </p>
            <p className="mt-0.5 text-[11px] text-muted-foreground">基于周期健康探测与状态码核验</p>
          </CardContent>
        </Card>
        <Card className="ops-surface border shadow-none">
          <CardContent className="p-3.5">
            <p className="text-[11px] text-muted-foreground">整体生态筛选（按项目类型）</p>
            <div className="mt-1.5 flex flex-wrap gap-1">
              <Badge
                variant={kindFilter === "all" ? "default" : "outline"}
                className="cursor-pointer text-[10px]"
                onClick={() => setKindFilter("all")}
              >
                全部 ({accountPoolSites.length})
              </Badge>
              {kindBuckets.map(([label, cnt]) => (
                <Badge
                  key={label}
                  variant={kindFilter === label ? "default" : "outline"}
                  className="cursor-pointer text-[10px]"
                  onClick={() => setKindFilter((prev) => (prev === label ? "all" : label))}
                >
                  {label} {cnt}
                </Badge>
              ))}
            </div>
          </CardContent>
        </Card>
      </div>

      <AccountPoolPanel
        accounts={scheduler.data?.items ?? []}
        groups={scheduler.data?.groups ?? []}
        source={scheduler.data?.source ?? runtime.data?.source ?? null}
        accountPoolSites={filteredPoolSites}
        refreshCountdown={refreshCountdown}
        loading={runtime.loading || scheduler.loading || ownedSites.loading}
        checking={checking}
        deleting={deleting}
        onEdit={openEditPool}
        onCheck={checkOwnedSite}
        onDelete={deleteOwnedSite}
      />
    </div>
  )
}

