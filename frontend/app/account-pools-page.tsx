"use client"

import { useEffect, useMemo, useRef, useState } from "react"
import { toast } from "sonner"
import { CheckCircle2, Database, Layers3, Plus, RefreshCw, SlidersHorizontal } from "lucide-react"
import { Badge, badgeVariants } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card"
import { useConfirm } from "@/components/ui/confirm-dialog"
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
  const { confirm, dialog: confirmDialog } = useConfirm()
  const [checking, setChecking] = useState<number | null>(null)
  const [deleting, setDeleting] = useState<number | null>(null)
  const [syncing, setSyncing] = useState(false)
  const [kindFilter, setKindFilter] = useState<string>("all")
  const [countdownResetKey, setCountdownResetKey] = useState(0)
  const syncTimerRef = useRef<number | null>(null)

  useEffect(() => {
    return () => {
      if (syncTimerRef.current != null) window.clearTimeout(syncTimerRef.current)
    }
  }, [])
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
    setCountdownResetKey((k) => k + 1)
    runtime.refetch()
    scheduler.refetch()
    ownedSites.refetch()
  }

  async function syncAll() {
    setSyncing(true)
    refreshAll()
    toast.success("整体状态同步已触发")
    if (syncTimerRef.current != null) window.clearTimeout(syncTimerRef.current)
    syncTimerRef.current = window.setTimeout(() => {
      setSyncing(false)
      syncTimerRef.current = null
    }, 900)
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
    const ok = await confirm({
      title: `删除号池入口「${site.name}」？`,
      description: "删除后将不再聚合展示该号池的探测状态和账户账本。",
      confirmLabel: "删除",
      destructive: true,
    })
    if (!ok) return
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
          <h2 className="text-sm font-semibold text-foreground">账号池与节点总览</h2>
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
          <CardContent className="space-y-1.5 px-3 py-2.5">
            <div className="flex items-center justify-between text-[0.75rem] text-muted-foreground">
              <span>主站 Sub2API 账号池</span>
              <Database className="size-3.5 text-brand" />
            </div>
            <p className="font-mono text-lg font-bold leading-tight text-foreground tabular-nums">
              {mainPoolStats ? `${mainPoolStats.schedulable} / ${mainPoolStats.total}` : `${scheduler.data?.items?.length ?? 0}`}
            </p>
            <div className="flex items-center justify-between gap-2 text-[0.75rem] text-muted-foreground">
              <span className="truncate">
                {mainPoolStats ? `冷却 ${mainPoolStats.cooling} · 异常 ${mainPoolStats.abnormal}` : "可调度账号 / 总数"}
              </span>
              {mainPoolStats && mainPoolStats.total > 0 ? (
                <span className="h-1 w-14 shrink-0 overflow-hidden rounded-full bg-muted/60" aria-hidden="true">
                  <span
                    className="block h-full rounded-full bg-brand/80"
                    style={{ width: `${Math.min(100, Math.round((mainPoolStats.schedulable / mainPoolStats.total) * 100))}%` }}
                  />
                </span>
              ) : null}
            </div>
          </CardContent>
        </Card>
        <Card className="ops-surface border shadow-none">
          <CardContent className="space-y-1.5 px-3 py-2.5">
            <div className="flex items-center justify-between text-[0.75rem] text-muted-foreground">
              <span>外部接入号池总数</span>
              <Layers3 className="size-3.5 text-muted-foreground" />
            </div>
            <p className="font-mono text-lg font-bold leading-tight text-foreground tabular-nums">
              {accountPoolSites.length} <span className="font-sans text-xs font-normal text-muted-foreground">个项目</span>
            </p>
            <p className="text-[0.75rem] text-muted-foreground">已接入 {kindBuckets.length} 类号池协议</p>
          </CardContent>
        </Card>
        <Card className="ops-surface border shadow-none">
          <CardContent className="space-y-1.5 px-3 py-2.5">
            <div className="flex items-center justify-between text-[0.75rem] text-muted-foreground">
              <span>号池在线健康状态</span>
              <CheckCircle2 className={cn("size-3.5", failedPools > 0 ? "text-danger" : "text-success")} />
            </div>
            <p className="font-mono text-lg font-bold leading-tight text-success tabular-nums">
              {healthyPools} <span className="font-sans text-xs font-normal text-muted-foreground">正常</span>
              {failedPools > 0 ? <span className="ml-2 text-danger">{failedPools} 异常</span> : null}
            </p>
            <div className="flex items-center justify-between gap-2 text-[0.75rem] text-muted-foreground">
              <span>周期探测核验</span>
              {accountPoolSites.length > 0 ? (
                <span className="h-1 w-14 shrink-0 overflow-hidden rounded-full bg-muted/60" aria-hidden="true">
                  <span
                    className={cn("block h-full rounded-full", failedPools > 0 ? "bg-warning/80" : "bg-success/80")}
                    style={{ width: `${Math.min(100, Math.round((healthyPools / accountPoolSites.length) * 100))}%` }}
                  />
                </span>
              ) : null}
            </div>
          </CardContent>
        </Card>
        <Card className="ops-surface border shadow-none">
          <CardContent className="space-y-1.5 px-3 py-2.5">
            <div className="flex items-center justify-between text-[0.75rem] text-muted-foreground">
              <span>按号池协议筛选</span>
              <SlidersHorizontal className="size-3.5 text-muted-foreground" />
            </div>
            <div className="flex flex-wrap gap-1 pt-0.5">
              <button
                type="button"
                aria-pressed={kindFilter === "all"}
                className={cn(badgeVariants({ variant: kindFilter === "all" ? "default" : "outline" }), "cursor-pointer text-[0.75rem]")}
                onClick={() => setKindFilter("all")}
              >
                全部 ({accountPoolSites.length})
              </button>
              {kindBuckets.map(([label, cnt]) => (
                <button
                  key={label}
                  type="button"
                  aria-pressed={kindFilter === label}
                  className={cn(badgeVariants({ variant: kindFilter === label ? "default" : "outline" }), "cursor-pointer text-[0.75rem]")}
                  onClick={() => setKindFilter((prev) => (prev === label ? "all" : label))}
                >
                  {label} {cnt}
                </button>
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
        countdownResetKey={countdownResetKey}
        onAutoRefresh={refresh}
        loading={runtime.loading || scheduler.loading || ownedSites.loading}
        checking={checking}
        deleting={deleting}
        onEdit={openEditPool}
        onCheck={checkOwnedSite}
        onDelete={deleteOwnedSite}
      />
      {confirmDialog}
    </div>
  )
}

