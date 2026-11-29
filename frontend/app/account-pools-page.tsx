"use client"

import { useEffect, useMemo, useState } from "react"
import { toast } from "sonner"
import { AlertTriangle, ChevronDown, Pencil, Plus, RefreshCw, Search, Server, Trash2 } from "lucide-react"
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
import { MonitorWorkspaceTabs } from "@/components/monitor/monitor-workspace-tabs"
import type { OHLaoSchedulerAccount, OHLaoSchedulerGroup, OHLaoSourceState, OwnedPoolAccountLedgerItem, OwnedSite } from "@/lib/api-types"

import { buildAccountGroupStatuses, buildMonitorStatusRows, isAccountPoolSite, type StatusFilter } from "@/features/pools/shared"
import { AccountPoolPanel, AccountLedgerTab } from "@/features/pools/pool-detail-drawer"
import { ChannelStatusSection, GroupedStatusTable, OwnedMonitorManageRow } from "@/features/pools/pool-cards"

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
  const [refreshCountdown, setRefreshCountdown] = useState(15)
  const accountPoolSites = useMemo(
    () => (ownedSites.data ?? []).filter(isAccountPoolSite),
    [ownedSites.data],
  )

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
        <MonitorWorkspaceTabs />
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
      <MonitorWorkspaceTabs />
      <div className="flex justify-end">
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

      <AccountPoolPanel
        accounts={scheduler.data?.items ?? []}
        groups={scheduler.data?.groups ?? []}
        source={scheduler.data?.source ?? runtime.data?.source ?? null}
        accountPoolSites={accountPoolSites}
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

