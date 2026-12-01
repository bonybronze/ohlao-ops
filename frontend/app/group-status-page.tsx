"use client"

import { useEffect, useMemo, useState } from "react"
import { RefreshCw, Server } from "lucide-react"
import { toast } from "sonner"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card"
import { InstanceDataNotice } from "@/components/monitor/instance-data-notice"
import { GroupStatusCards, type GroupStatusWindow } from "@/features/pools/group-status-cards"
import { buildAccountGroupStatuses } from "@/features/pools/shared"
import { useIgnoredErrorClasses } from "@/lib/error-ignore-filter"
import { useOpsWorkspace } from "@/lib/ops-workspace-context"
import { useOHLaoGroupStatuses, useOHLaoRuntimeSnapshot, useOHLaoSchedulerAccounts } from "@/lib/queries"
import { useTriggerRefresh } from "@/lib/refresh-context"
import { cn } from "@/lib/utils"

export default function GroupStatusPage() {
  const { isMainInstance, selectedInstanceID } = useOpsWorkspace()
  const { selected: ignoredErrors, queryValue: ignoreErrorsQuery, toggleClass, resetDefaults } = useIgnoredErrorClasses()
  const [windowKey, setWindowKey] = useState<GroupStatusWindow>("6h")
  const [refreshCountdown, setRefreshCountdown] = useState(15)
  const [syncing, setSyncing] = useState(false)
  const refresh = useTriggerRefresh()

  const groupStatuses = useOHLaoGroupStatuses(windowKey, isMainInstance, ignoreErrorsQuery)
  const runtime = useOHLaoRuntimeSnapshot("1h", true, isMainInstance)
  const scheduler = useOHLaoSchedulerAccounts("", 200, isMainInstance)

  useEffect(() => {
    const timer = window.setInterval(() => setRefreshCountdown((v) => v - 1), 1000)
    return () => window.clearInterval(timer)
  }, [])

  useEffect(() => {
    if (refreshCountdown > 0) return
    groupStatuses.refetch()
    scheduler.refetch()
    setRefreshCountdown(15)
  }, [groupStatuses, refreshCountdown, scheduler])

  const groupRows = useMemo(
    () => buildAccountGroupStatuses(scheduler.data?.items ?? [], scheduler.data?.groups ?? []),
    [scheduler.data?.groups, scheduler.data?.items],
  )

  if (!isMainInstance) {
    return (
      <div className="space-y-3">
        <InstanceDataNotice
          title="当前副站尚未接入分组状态接口"
          detail={`当前选择的实例（${selectedInstanceID}）不会回退展示主站的分组状态与时段健康条。`}
        />
      </div>
    )
  }

  const source = scheduler.data?.source ?? runtime.data?.source ?? null
  const sourceOK = Boolean(source?.connected) && !source?.error
  const loading = syncing || groupStatuses.loading || scheduler.loading

  function handleRefresh() {
    setSyncing(true)
    refresh()
    groupStatuses.refetch()
    scheduler.refetch()
    setRefreshCountdown(15)
    toast.success("分组状态已触发刷新")
    window.setTimeout(() => setSyncing(false), 700)
  }

  return (
    <div className="space-y-3">
      <Card className="border border-border shadow-none">
        <CardHeader className="flex flex-col gap-2 pb-2 lg:flex-row lg:items-center lg:justify-between">
          <div>
            <CardTitle className="flex items-center gap-2 text-base font-semibold">
              <Server className="size-4" />
              分组状态监控
            </CardTitle>
            <p className="mt-1 text-xs text-muted-foreground">
              展示各分组当前可用实例数、近时段（1h / 6h / 24h）请求与错误时间条；点击卡片可下钻查看组内账号明细。
            </p>
          </div>
          <div className="flex flex-wrap items-center justify-end gap-2">
            {groupStatuses.error ? (
              <Badge variant="outline" className="border-warning/40 bg-warning/10 text-warning" title={groupStatuses.error}>
                时段条暂不可用
              </Badge>
            ) : null}
            <Badge variant="outline" className={sourceOK ? "border-success/30 text-success" : "border-danger/30 text-danger"}>
              {sourceOK ? "数据源正常" : "数据源异常"}
            </Badge>
            <Badge variant="outline" className="border-border bg-muted/20 text-[11px] tabular-nums text-muted-foreground">
              {refreshCountdown} 秒自动刷新
            </Badge>
            <Button variant="outline" size="sm" className="h-8 gap-1.5" onClick={handleRefresh}>
              <RefreshCw className={cn("size-3.5", loading && "animate-spin")} />
              刷新
            </Button>
          </div>
        </CardHeader>
        <CardContent>
          <GroupStatusCards
            apiStatuses={groupStatuses.data ?? []}
            groupRows={groupRows}
            catalogGroups={scheduler.data?.groups ?? []}
            windowKey={windowKey}
            onWindowChange={setWindowKey}
            ignoredErrors={ignoredErrors}
            onToggleIgnoredError={toggleClass}
            onResetIgnoredErrors={resetDefaults}
            loading={loading}
          />
        </CardContent>
      </Card>
    </div>
  )
}
