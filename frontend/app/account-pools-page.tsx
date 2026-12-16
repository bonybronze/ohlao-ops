"use client"

import { useCallback, useMemo, useState } from "react"
import { toast } from "sonner"
import { CheckCircle2, Database, Layers3, Plus, SlidersHorizontal } from "lucide-react"
import { badgeVariants } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Card, CardContent } from "@/components/ui/card"
import { useConfirm } from "@/components/ui/confirm-dialog"
import { KpiMetricCard } from "@/components/ui/kpi-metric-card"
import { PageHeader } from "@/components/ui/page-header"
import { InstanceDataNotice } from "@/components/monitor/instance-data-notice"
import { Sub2APIRequiredNotice } from "@/components/monitor/sub2api-required-notice"
import { apiFetch } from "@/lib/api"
import { useAddOwnedSite } from "@/lib/add-owned-site-context"
import { useOpsWorkspace } from "@/lib/ops-workspace-context"
import {
  useOHLaoRuntimeSnapshot,
  useOHLaoSchedulerAccounts,
  useOwnedSites,
  useSystemCapabilities,
} from "@/lib/queries"
import { useManualRefresh } from "@/lib/use-manual-refresh"
import { cn } from "@/lib/utils"
import type { OwnedSite } from "@/lib/api-types"
import { accountPoolTypeLabel, isAccountPoolSite } from "@/features/pools/shared"
import { AccountPoolPanel } from "@/features/pools/pool-detail-drawer"

export default function AccountPoolsPage() {
  const { isMainInstance, selectedInstanceID } = useOpsWorkspace()
  const capabilities = useSystemCapabilities()
  const sub2Connected = capabilities.data ? capabilities.data.sub2api_connected : true
  const queriesEnabled = isMainInstance && sub2Connected

  const runtime = useOHLaoRuntimeSnapshot("5m", true, queriesEnabled)
  const scheduler = useOHLaoSchedulerAccounts("", 200, queriesEnabled)
  const ownedSites = useOwnedSites()
  const { openAddPool, openEditPool } = useAddOwnedSite()
  const { confirm, dialog: confirmDialog } = useConfirm()
  const [checking, setChecking] = useState<number | null>(null)
  const [deleting, setDeleting] = useState<number | null>(null)
  const [kindFilter, setKindFilter] = useState<string>("all")
  const [countdownResetKey, setCountdownResetKey] = useState(0)

  const refreshLocalData = useCallback(async () => {
    setCountdownResetKey((k) => k + 1)
    await Promise.all([
      runtime.forceRefetch ? runtime.forceRefetch() : runtime.refetch(),
      scheduler.refetch(),
      ownedSites.refetch(),
    ])
  }, [ownedSites.refetch, runtime.forceRefetch, runtime.refetch, scheduler.refetch])

  const { refreshing: manualRefreshing, triggerRefresh } = useManualRefresh({
    onRefresh: refreshLocalData,
    loading: runtime.fetching || scheduler.fetching || ownedSites.fetching,
    successMessage: "号池状态已刷新",
  })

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

  if (capabilities.data && !capabilities.data.sub2api_connected) {
    return (
      <div className="space-y-3">
        <Sub2APIRequiredNotice
          feature="账号池与节点总览"
          description="主站号池运行态与联合总账依赖 Sub2API 主站连接。请前往系统设置接入主站，或先通过开源号池入口维护独立节点。"
        />
      </div>
    )
  }

  async function checkOwnedSite(site: OwnedSite) {
    setChecking(site.id)
    try {
      await apiFetch(`/owned-sites/${site.id}/check`, { method: "POST" })
      toast.success(`${site.name} 检测完成`)
      void refreshLocalData()
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "检测失败")
      void refreshLocalData()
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
      void refreshLocalData()
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "删除失败")
    } finally {
      setDeleting(null)
    }
  }

  const isBusy = manualRefreshing || runtime.loading || scheduler.loading || ownedSites.loading

  return (
    <div className="space-y-4">
      <PageHeader
        icon={<Layers3 className="size-4" />}
        title="账号池与节点总览"
        description="统一观测主站 Sub2API 账号水位与外部接入开源号池健康态势"
        actions={
          <Button size="sm" className="h-8 gap-1.5 rounded-[var(--ui-radius)] text-xs" onClick={openAddPool}>
            <Plus className="size-3.5" />
            新增号池
          </Button>
        }
        onRefresh={() => void triggerRefresh()}
        refreshing={isBusy}
      />

      {/* 整体态势汇总卡片 */}
      <div className="grid grid-cols-2 gap-2.5 lg:grid-cols-4">
        <KpiMetricCard
          className="ops-surface"
          label="主站 Sub2API 账号池"
          icon={<Database className="size-3.5 text-brand" />}
          value={mainPoolStats ? `${mainPoolStats.schedulable} / ${mainPoolStats.total}` : `${scheduler.data?.items?.length ?? 0}`}
          hint={mainPoolStats ? `冷却 ${mainPoolStats.cooling} · 异常 ${mainPoolStats.abnormal}` : "可调度账号 / 总数"}
          progressPercent={mainPoolStats && mainPoolStats.total > 0 ? (mainPoolStats.schedulable / mainPoolStats.total) * 100 : null}
        />
        <KpiMetricCard
          className="ops-surface"
          label="外部接入号池总数"
          icon={<Layers3 className="size-3.5 text-muted-foreground" />}
          value={
            <>
              {accountPoolSites.length} <span className="font-sans text-xs font-normal text-muted-foreground">个项目</span>
            </>
          }
          hint={`已接入 ${kindBuckets.length} 类号池协议`}
          active={kindFilter === "all"}
          title="点击重置筛选查看全部外部号池"
          onClick={() => setKindFilter("all")}
        />
        <KpiMetricCard
          className="ops-surface"
          label="号池在线健康状态"
          icon={<CheckCircle2 className={cn("size-3.5", failedPools > 0 ? "text-danger" : "text-success")} />}
          valueClassName="text-success"
          value={
            <>
              {healthyPools} <span className="font-sans text-xs font-normal text-muted-foreground">正常</span>
              {failedPools > 0 ? <span className="ml-2 text-danger">{failedPools} 异常</span> : null}
            </>
          }
          hint="周期探测核验"
          progressPercent={accountPoolSites.length > 0 ? (healthyPools / accountPoolSites.length) * 100 : null}
          progressClassName={failedPools > 0 ? "bg-warning/80" : "bg-success/80"}
        />
        <Card className="ops-surface rounded-[var(--ui-panel-radius)] border py-0 shadow-none">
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
        onAutoRefresh={() => {
          void refreshLocalData()
        }}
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
