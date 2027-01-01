import { deferredDelete } from "@/lib/undo-stack"
import { useEffect, useMemo, useState } from "react"
import { toast } from "sonner"
import { Pencil, Plus, RefreshCw, Router, Trash2, Wifi } from "lucide-react"
import { UiBadge } from "@ai-design-system/react/core"
import { Button } from "@/components/ui/button"
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card"
import { KpiMetricCard } from "@/components/ui/kpi-metric-card"
import { PageHeader } from "@/components/ui/page-header"
import { apiFetch } from "@/lib/api"
import { relativeTime } from "@/lib/format"
import { useProxyPools } from "@/lib/queries"
import { useManualRefresh } from "@/lib/use-manual-refresh"
import { cn } from "@/lib/utils"
import type { ProxyOutlet, ProxyPool } from "@/lib/api-types"
import {
  fraudTone,
  latencyTone,
  OutletDialog,
  PoolDialog,
  providerLabel,
  qualityTone,
} from "@/features/pools/proxy-pool-dialogs"

export default function ProxyPoolsPage({ embedded = false }: { embedded?: boolean } = {}) {
  const pools = useProxyPools()
  const [activePoolID, setActivePoolID] = useState<number | null>(null)
  const [poolDialog, setPoolDialog] = useState<{ open: boolean; pool: ProxyPool | null }>({ open: false, pool: null })
  const [outletDialog, setOutletDialog] = useState<{ open: boolean; outlet: ProxyOutlet | null }>({ open: false, outlet: null })
  const [checkingOutletID, setCheckingOutletID] = useState<number | null>(null)
  const [pendingDeletedPoolIDs, setPendingDeletedPoolIDs] = useState<number[]>([])
  const [pendingDeletedOutletIDs, setPendingDeletedOutletIDs] = useState<number[]>([])

  const list = useMemo(
    () =>
      (pools.data ?? [])
        .filter((pool) => !pendingDeletedPoolIDs.includes(pool.id))
        .map((pool) => ({
          ...pool,
          outlets: (pool.outlets ?? []).filter((outlet) => !pendingDeletedOutletIDs.includes(outlet.id)),
        })),
    [pools.data, pendingDeletedPoolIDs, pendingDeletedOutletIDs],
  )
  const activePool = useMemo(
    () => list.find((pool) => pool.id === activePoolID) ?? list[0] ?? null,
    [activePoolID, list],
  )

  useEffect(() => {
    if (!activePool && list.length > 0) setActivePoolID(list[0].id)
  }, [activePool, list])

  const { refreshing: manualRefreshing, triggerRefresh } = useManualRefresh({
    onRefresh: async () => {
      await pools.refetch()
    },
    loading: pools.loading || pools.fetching,
    successMessage: "代理池状态已刷新",
  })

  async function checkOutlet(outlet: ProxyOutlet) {
    setCheckingOutletID(outlet.id)
    try {
      await apiFetch(`/proxy-outlets/${outlet.id}/check`, { method: "POST" })
      toast.success(`${outlet.name} 测速完成`)
      void pools.refetch()
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "测速失败")
      void pools.refetch()
    } finally {
      setCheckingOutletID(null)
    }
  }

  function deletePool(pool: ProxyPool) {
    setPendingDeletedPoolIDs((prev) => (prev.includes(pool.id) ? prev : [...prev, pool.id]))
    if (activePoolID === pool.id) {
      const next = list.find((item) => item.id !== pool.id)
      setActivePoolID(next?.id ?? null)
    }
    const restore = () => {
      setPendingDeletedPoolIDs((prev) => prev.filter((id) => id !== pool.id))
    }
    deferredDelete({
      label: `已删除代理池「${pool.name}」`,
      execute: async () => { await apiFetch(`/proxy-pools/${pool.id}`, { method: "DELETE" }) },
      onDone: () => {
        void pools.refetch().finally(restore)
      },
      onUndo: restore,
      onError: (err) => {
        restore()
        toast.error(err instanceof Error ? err.message : "删除代理池失败")
      },
    })
  }

  function deleteOutlet(outlet: ProxyOutlet) {
    setPendingDeletedOutletIDs((prev) => (prev.includes(outlet.id) ? prev : [...prev, outlet.id]))
    const restore = () => {
      setPendingDeletedOutletIDs((prev) => prev.filter((id) => id !== outlet.id))
    }
    deferredDelete({
      label: `已删除出口「${outlet.name}」`,
      execute: async () => { await apiFetch(`/proxy-outlets/${outlet.id}`, { method: "DELETE" }) },
      onDone: () => {
        void pools.refetch().finally(restore)
      },
      onUndo: restore,
      onError: (err) => {
        restore()
        toast.error(err instanceof Error ? err.message : "删除出口失败")
      },
    })
  }

  const totalOutlets = list.reduce((acc, p) => acc + (p.outlets?.length ?? 0), 0)
  const healthyOutlets = list.reduce(
    (acc, p) => acc + (p.outlets ?? []).filter((o) => o.enabled !== false && !o.last_error && Boolean(o.last_checked_at)).length,
    0,
  )

  return (
    <div className="space-y-4">
      {embedded ? (
        <div className="ops-surface flex flex-wrap items-center justify-between gap-2 ops-panel-radius border px-4 py-3">
          <div className="min-w-0">
            <h3 className="flex items-center gap-2 text-sm font-semibold text-foreground">
              <Router className="size-4 text-brand" />
              出站代理池管理
            </h3>
            <p className="mt-0.5 text-xs text-muted-foreground">
              代理池测速与占用观测。
            </p>
          </div>
          <div className="flex items-center gap-2">
            <Button
              type="button"
              variant="outline"
              size="sm"
              className="h-8 gap-1.5 ops-radius text-xs"
              disabled={manualRefreshing}
              onClick={() => void triggerRefresh()}
            >
              <RefreshCw className={cn("size-3.5", manualRefreshing && "animate-spin")} />
              刷新
            </Button>
            <Button
              size="sm"
              variant={list.length === 0 ? "default" : "outline"}
              className="h-8 gap-1.5 ops-radius text-xs"
              onClick={() => setPoolDialog({ open: true, pool: null })}
            >
              <Plus className="size-3.5" />
              新增代理池
            </Button>
          </div>
        </div>
      ) : (
        <PageHeader
          icon={<Router className="size-4" />}
          title="出站代理池"
          actions={
            <Button
              size="sm"
              variant={list.length === 0 ? "default" : "outline"}
              className="h-8 gap-1.5 ops-radius text-xs"
              onClick={() => setPoolDialog({ open: true, pool: null })}
            >
              <Plus className="size-3.5" />
              新增代理池
            </Button>
          }
          onRefresh={() => void triggerRefresh()}
          refreshing={manualRefreshing}
        />
      )}

      <div className="grid grid-cols-1 gap-2.5 sm:grid-cols-3">
        <KpiMetricCard
          className="ops-surface"
          label="已纳管代理池"
          icon={<Router className="size-3.5 text-brand" />}
          value={`${list.length} 个`}
          hint={activePool ? `当前选中：${activePool.name}` : "等待新增代理池"}
        />
        <KpiMetricCard
          className="ops-surface"
          label="出口节点总数"
          icon={<Wifi className="size-3.5 text-muted-foreground" />}
          value={`${totalOutlets} 个`}
          hint={activePool ? `当前池含 ${activePool.outlets?.length ?? 0} 个节点` : "尚未配置出口节点"}
        />
        <KpiMetricCard
          className="ops-surface"
          label="连通测速健康"
          icon={<Wifi className={cn("size-3.5", totalOutlets > 0 && healthyOutlets < totalOutlets ? "text-warning" : "text-success")} />}
          valueClassName={totalOutlets > 0 && healthyOutlets < totalOutlets ? "text-warning" : "text-success"}
          value={totalOutlets > 0 ? `${healthyOutlets} / ${totalOutlets}` : "—"}
          hint={totalOutlets > 0 ? `可用率 ${Math.round((healthyOutlets / totalOutlets) * 100)}%` : "点击节点发起实时测速"}
          progressPercent={totalOutlets > 0 ? (healthyOutlets / totalOutlets) * 100 : null}
          progressClassName={totalOutlets > 0 && healthyOutlets < totalOutlets ? "bg-warning/80" : "bg-success/80"}
        />
      </div>

      <div className="grid grid-cols-1 gap-3 xl:grid-cols-[340px_minmax(0,1fr)]">
        <Card className="ops-surface ops-panel-radius border shadow-none">
          <CardHeader className="pb-3">
            <CardTitle className="flex items-center gap-2 text-base font-semibold">
              <Router className="size-4" />
              代理池
            </CardTitle>
          </CardHeader>
          <CardContent className="space-y-2">
            {list.length === 0 ? (
              <div className="flex flex-col items-center justify-center ops-radius border border-dashed border-border px-4 py-8 text-center">
                <span className="mb-2 flex size-9 items-center justify-center rounded-full bg-muted/60 text-muted-foreground">
                  <Router className="size-4" aria-hidden="true" />
                </span>
                <p className="text-sm font-medium text-foreground">还没有代理池</p>
                <p className="mt-1.5 max-w-[240px] text-xs leading-5 text-muted-foreground text-balance break-words">
                  请先新增 Resin 或自定义代理池，再添加节点。
                </p>
                <Button variant="outline" className="mt-3 gap-1.5" size="sm" onClick={() => setPoolDialog({ open: true, pool: null })}>
                  <Plus className="size-3.5" />
                  新增代理池
                </Button>
              </div>
            ) : (
              list.map((pool) => (
                <PoolCard
                  key={pool.id}
                  pool={pool}
                  active={activePool?.id === pool.id}
                  deleting={false}
                  onSelect={() => setActivePoolID(pool.id)}
                  onEdit={() => setPoolDialog({ open: true, pool })}
                  onDelete={() => deletePool(pool)}
                />
              ))
            )}
          </CardContent>
        </Card>

        <Card className="ops-surface ops-panel-radius border shadow-none">
          <CardHeader className="flex flex-col gap-3 pb-3 lg:flex-row lg:items-center lg:justify-between">
            <div>
              <CardTitle className="flex items-center gap-2 text-base font-semibold">
                <Wifi className="size-4" />
                出口节点
              </CardTitle>
              <p className="mt-1 text-xs text-muted-foreground">
                {activePool ? `当前代理池：${activePool.name}` : "选择一个代理池后管理出口节点。"}
              </p>
            </div>
            <Button
              size="sm"
              variant={activePool ? "default" : "outline"}
              className="h-8 gap-1.5 ops-radius text-xs"
              disabled={!activePool}
              onClick={() => setOutletDialog({ open: true, outlet: null })}
            >
              <Plus className="size-3.5" />
              新增出口
            </Button>
          </CardHeader>
          <CardContent>
            {activePool ? (
              <OutletGrid
                outlets={activePool.outlets ?? []}
                checkingOutletID={checkingOutletID}
                deletingID={null}
                onCheck={checkOutlet}
                onEdit={(outlet) => setOutletDialog({ open: true, outlet })}
                onDelete={deleteOutlet}
              />
            ) : (
              <div className="rounded-lg border border-dashed border-border px-6 py-10 text-center text-sm text-muted-foreground">
                暂无代理池
              </div>
            )}
          </CardContent>
        </Card>
      </div>

      <PoolDialog
        open={poolDialog.open}
        pool={poolDialog.pool}
        onOpenChange={(open) => setPoolDialog({ open, pool: open ? poolDialog.pool : null })}
        onSaved={() => void pools.refetch()}
      />
      <OutletDialog
        open={outletDialog.open}
        pool={activePool}
        outlet={outletDialog.outlet}
        onOpenChange={(open) => setOutletDialog({ open, outlet: open ? outletDialog.outlet : null })}
        onSaved={() => void pools.refetch()}
      />
    </div>
  )
}

function PoolCard({
  pool,
  active,
  deleting,
  onSelect,
  onEdit,
  onDelete,
}: {
  pool: ProxyPool
  active: boolean
  deleting: boolean
  onSelect: () => void
  onEdit: () => void
  onDelete: () => void
}) {
  const outlets = pool.outlets ?? []
  const healthy = outlets.filter((outlet) => outlet.enabled && !outlet.last_error).length
  const accountCount = outlets.reduce((sum, outlet) => sum + (outlet.used_account_count || 0), 0)
  return (
    <div
      className={cn(
        "w-full ops-radius border bg-background p-3 text-left transition-colors hover:border-foreground/30",
        active ? "border-foreground shadow-sm" : "border-border",
      )}
    >
      <button type="button" onClick={onSelect} className="w-full text-left">
        <div className="flex items-start justify-between gap-2">
          <div className="min-w-0">
            <p className="truncate text-sm font-semibold text-foreground" title={pool.name}>{pool.name}</p>
            <p className="mt-0.5 text-xs text-muted-foreground">{providerLabel(pool.provider)}</p>
          </div>
          <UiBadge variant="dot" tone={pool.enabled ? "success" : "neutral"}>
            {pool.enabled ? "启用" : "停用"}
          </UiBadge>
        </div>
        {pool.description ? (
          <p className="mt-2 line-clamp-2 text-xs leading-5 text-muted-foreground" title={pool.description}>
            {pool.description}
          </p>
        ) : null}
        <div className="mt-3 grid grid-cols-3 gap-2">
          <MiniMetric label="出口" value={String(outlets.length)} />
          <MiniMetric label="可用" value={String(healthy)} tone={healthy > 0 ? "success" : "warning"} />
          <MiniMetric label="账号" value={String(accountCount)} />
        </div>
      </button>
      <div className="mt-3 flex items-center justify-end gap-2">
        <Button type="button" variant="outline" size="sm" className="h-8 gap-1.5" onClick={onEdit}>
          <Pencil className="size-3.5" />
          编辑
        </Button>
        <Button
          type="button"
          variant="ghost"
          size="sm"
          className="h-8 gap-1.5 text-danger hover:text-danger"
          disabled={deleting}
          onClick={onDelete}
        >
          <Trash2 className="size-3.5" />
          删除
        </Button>
      </div>
    </div>
  )
}

function OutletGrid({
  outlets,
  checkingOutletID,
  deletingID,
  onCheck,
  onEdit,
  onDelete,
}: {
  outlets: ProxyOutlet[]
  checkingOutletID: number | null
  deletingID: string | null
  onCheck: (outlet: ProxyOutlet) => void
  onEdit: (outlet: ProxyOutlet) => void
  onDelete: (outlet: ProxyOutlet) => void
}) {
  if (outlets.length === 0) {
    return (
      <div className="rounded-lg border border-dashed border-border px-6 py-10 text-center">
        <p className="text-sm font-medium">当前代理池还没有出口</p>
        <p className="mt-1 text-xs text-muted-foreground">新增出口后可以测速并记录质量、欺诈分和使用账号数。</p>
      </div>
    )
  }
  return (
    <div className="grid grid-cols-1 gap-2 lg:grid-cols-2 xl:grid-cols-3">
      {outlets.map((outlet) => (
        <OutletCard
          key={outlet.id}
          outlet={outlet}
          checking={checkingOutletID === outlet.id}
          deleting={deletingID === `outlet:${outlet.id}`}
          onCheck={() => onCheck(outlet)}
          onEdit={() => onEdit(outlet)}
          onDelete={() => onDelete(outlet)}
        />
      ))}
    </div>
  )
}

function OutletCard({
  outlet,
  checking,
  deleting,
  onCheck,
  onEdit,
  onDelete,
}: {
  outlet: ProxyOutlet
  checking: boolean
  deleting: boolean
  onCheck: () => void
  onEdit: () => void
  onDelete: () => void
}) {
  return (
    <div className="ops-radius border border-border bg-background p-3">
      <div className="flex items-start justify-between gap-2">
        <div className="min-w-0">
          <p className="truncate text-sm font-semibold text-foreground" title={outlet.name}>{outlet.name}</p>
          <p
            className="mt-0.5 truncate font-mono text-xs text-muted-foreground"
            title={`${outlet.protocol}://${outlet.username ? `${outlet.username}@` : ""}${outlet.host}:${outlet.port}`}
          >
            {outlet.protocol}://{outlet.username ? `${outlet.username}@` : ""}{outlet.host}:{outlet.port}
          </p>
        </div>
        <UiBadge variant="dot" tone={outlet.enabled ? "success" : "neutral"}>
          {outlet.enabled ? "启用" : "停用"}
        </UiBadge>
      </div>

      <div className="mt-2.5 grid grid-cols-3 gap-2">
        <MiniMetric label="质量" value={`${outlet.quality_score || 0}`} tone={qualityTone(outlet.quality_score)} />
        <MiniMetric label="欺诈" value={`${outlet.fraud_score || 0}`} tone={fraudTone(outlet.fraud_score)} />
        <MiniMetric label="账号" value={`${outlet.used_account_count || 0}`} />
      </div>

      <div className="mt-2.5 rounded-lg border border-border bg-muted/20 p-2">
        <div className="flex items-center justify-between gap-2">
          <span className="text-xs text-muted-foreground">出口 IP</span>
          <span className="truncate font-mono text-xs font-medium text-foreground" title={outlet.last_ip || "未检测"}>
            {outlet.last_ip || "未检测"}
          </span>
        </div>
        <div className="mt-1 flex items-center justify-between gap-2">
          <span className="text-xs text-muted-foreground">延迟</span>
          <span className={cn("text-xs font-semibold tabular-nums", latencyTone(outlet.last_latency_ms))}>
            {outlet.last_latency_ms == null ? "—" : `${outlet.last_latency_ms}ms`}
          </span>
        </div>
        <div className="mt-1 flex items-center justify-between gap-2">
          <span className="text-xs text-muted-foreground">刷新</span>
          <span className="text-xs text-muted-foreground">{relativeTime(outlet.last_checked_at)}</span>
        </div>
      </div>

      {outlet.tags ? (
        <div className="mt-2 flex flex-wrap gap-1">
          {outlet.tags.split(/[,，\s]+/).filter(Boolean).slice(0, 6).map((tag) => (
            <UiBadge key={tag} variant="quiet">{tag}</UiBadge>
          ))}
        </div>
      ) : null}

      {outlet.last_error ? (
        <p className="mt-2 line-clamp-2 rounded-md bg-danger/5 px-2.5 py-2 text-xs leading-5 text-danger" title={outlet.last_error}>
          {outlet.last_error}
        </p>
      ) : null}

      <div className="mt-3 flex flex-wrap items-center justify-end gap-2">
        <Button variant="outline" size="sm" className="h-8 gap-1.5" disabled={checking} onClick={onCheck}>
          <RefreshCw className={cn("size-3.5", checking ? "animate-spin" : "")} />
          测速
        </Button>
        <Button variant="outline" size="sm" className="h-8 gap-1.5" onClick={onEdit}>
          <Pencil className="size-3.5" />
          编辑
        </Button>
        <Button variant="ghost" size="sm" className="h-8 gap-1.5 text-danger hover:text-danger" disabled={deleting} onClick={onDelete}>
          <Trash2 className="size-3.5" />
          删除
        </Button>
      </div>
    </div>
  )
}

function MiniMetric({ label, value, tone = "default" }: { label: string; value: string; tone?: "default" | "success" | "warning" | "danger" }) {
  const toneClass = {
    default: "text-foreground",
    success: "text-success",
    warning: "text-warning",
    danger: "text-danger",
  }[tone]
  return (
    <div className="rounded-md bg-muted/30 px-2.5 py-2">
      <p className="text-xs text-muted-foreground">{label}</p>
      <p className={cn("mt-1 text-sm font-semibold tabular-nums", toneClass)}>{value}</p>
    </div>
  )
}
