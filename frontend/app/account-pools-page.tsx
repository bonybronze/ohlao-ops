import { deferredDelete } from "@/lib/undo-stack"
import { useCallback, useMemo, useState } from "react"
import { toast } from "sonner"
import { CheckCircle2, Database, Layers3, Plus, SlidersHorizontal } from "lucide-react"
import { Button } from "@/components/ui/button"
import { useConfirm } from "@/components/ui/confirm-dialog"
import { KpiMetricCard } from "@/components/ui/kpi-metric-card"
import { PageHeader } from "@/components/ui/page-header"
import { checkOwnedSiteById, deleteOwnedSiteById } from "@/features/pools/api"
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
  const { isMainInstance } = useOpsWorkspace()
  const capabilities = useSystemCapabilities()
  const sub2Connected = capabilities.data ? capabilities.data.sub2api_connected : true
  const queriesEnabled = isMainInstance && sub2Connected

  const runtime = useOHLaoRuntimeSnapshot("5m", true, queriesEnabled)
  const scheduler = useOHLaoSchedulerAccounts("", 200, queriesEnabled)
  const ownedSites = useOwnedSites()
  const { openAddPool, openEditPool } = useAddOwnedSite()
  const { confirm, dialog: confirmDialog } = useConfirm()
  const [checking, setChecking] = useState<number | null>(null)
  const [kindFilter, setKindFilter] = useState<string>("all")
  const [countdownResetKey, setCountdownResetKey] = useState(0)
  const [pendingDeletedSiteIDs, setPendingDeletedSiteIDs] = useState<number[]>([])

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
    () => (ownedSites.data ?? []).filter((s) => isAccountPoolSite(s) && !pendingDeletedSiteIDs.includes(s.id)),
    [ownedSites.data, pendingDeletedSiteIDs],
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
  const mainPoolStats = queriesEnabled ? runtime.data?.account_pool : undefined

  async function checkOwnedSite(site: OwnedSite) {
    setChecking(site.id)
    try {
      await checkOwnedSiteById(site.id)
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
    setPendingDeletedSiteIDs((prev) => (prev.includes(site.id) ? prev : [...prev, site.id]))
    const restore = () => {
      setPendingDeletedSiteIDs((prev) => prev.filter((id) => id !== site.id))
    }
    deferredDelete({
      label: "号池入口已删除",
      execute: async () => { await deleteOwnedSiteById(site.id) },
      onDone: () => {
        void refreshLocalData().finally(restore)
      },
      onUndo: restore,
      onError: (err) => {
        restore()
        toast.error(err instanceof Error ? err.message : "删除失败")
      },
    })
  }

  const isBusy = manualRefreshing || runtime.loading || scheduler.loading || ownedSites.loading

  return (
    <div className="space-y-4">
      <PageHeader
        icon={<Layers3 className="size-4" />}
        title="自有号池"
        actions={
          <Button size="sm" className="h-8 gap-1.5 ops-radius text-xs" onClick={openAddPool}>
            <Plus className="size-3.5" />
            新增号池
          </Button>
        }
        onRefresh={() => void triggerRefresh()}
        refreshing={isBusy}
      />

      {/* 协议筛选栏（独立于 KPI 指标条，职责清晰） */}
      <div className="ops-surface flex flex-wrap items-center justify-between gap-2 ops-panel-radius border px-3 py-2">
        <div className="flex flex-wrap items-center gap-1.5">
          <span className="inline-flex items-center gap-1.5 pr-1 text-xs text-muted-foreground">
            <SlidersHorizontal className="size-3.5" />
            <span>按号池协议筛选</span>
          </span>
          <button
            type="button"
            aria-pressed={kindFilter === "all"}
            className={cn(
              "ops-radius cursor-pointer border px-2.5 py-0.5 text-xs font-medium transition-colors",
              kindFilter === "all"
                ? "border-primary bg-primary text-primary-foreground"
                : "border-border bg-muted/25 text-muted-foreground hover:text-foreground",
            )}
            onClick={() => setKindFilter("all")}
          >
            全部 ({accountPoolSites.length})
          </button>
          {kindBuckets.map(([label, cnt]) => (
            <button
              key={label}
              type="button"
              aria-pressed={kindFilter === label}
              className={cn(
                "ops-radius cursor-pointer border px-2.5 py-0.5 text-xs font-medium transition-colors",
                kindFilter === label
                  ? "border-primary bg-primary text-primary-foreground"
                  : "border-border bg-muted/25 text-muted-foreground hover:text-foreground",
              )}
              onClick={() => setKindFilter((prev) => (prev === label ? "all" : label))}
            >
              {label} {cnt}
            </button>
          ))}
        </div>
        <span className="font-mono text-xs text-muted-foreground tabular-nums">
          显示 {filteredPoolSites.length} / {accountPoolSites.length}
        </span>
      </div>

      {/* 整体态势汇总 3-KPI 指标条 */}
      <div className="grid grid-cols-1 gap-2.5 sm:grid-cols-3">
        <KpiMetricCard
          className="ops-surface"
          label={queriesEnabled ? "主站 Sub2API 账号池" : "共享上游号池"}
          icon={<Database className="size-3.5 text-brand" />}
          value={
            queriesEnabled
              ? mainPoolStats
                ? `${mainPoolStats.schedulable} / ${mainPoolStats.total}`
                : `${scheduler.data?.items?.length ?? 0}`
              : `${accountPoolSites.length} 个`
          }
          hint={
            queriesEnabled
              ? mainPoolStats
                ? `冷却 ${mainPoolStats.cooling} · 异常 ${mainPoolStats.abnormal}`
                : "可调度账号 / 总数"
              : "NewAPI、Sub2API 及其他号池"
          }
          progressPercent={queriesEnabled && mainPoolStats && mainPoolStats.total > 0 ? (mainPoolStats.schedulable / mainPoolStats.total) * 100 : null}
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
        deleting={null}
        onEdit={openEditPool}
        onCheck={checkOwnedSite}
        onDelete={deleteOwnedSite}
      />
      {confirmDialog}
    </div>
  )
}
