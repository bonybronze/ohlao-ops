"use client"

import { useCallback, useEffect, useMemo, useRef, useState } from "react"
import { RefreshCw, Server } from "lucide-react"
import { toast } from "sonner"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { AutoRefreshCountdown } from "@/components/ui/countdown-timer"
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
  const [countdownResetKey, setCountdownResetKey] = useState(0)
  const [syncing, setSyncing] = useState(false)
  const syncTimerRef = useRef<number | null>(null)
  const refresh = useTriggerRefresh()

  useEffect(() => {
    return () => {
      if (syncTimerRef.current != null) window.clearTimeout(syncTimerRef.current)
    }
  }, [])

  const groupStatuses = useOHLaoGroupStatuses(windowKey, isMainInstance, ignoreErrorsQuery)
  const scheduler = useOHLaoSchedulerAccounts("", 200, isMainInstance)
  const needRuntimeSourceFallback = isMainInstance && !scheduler.loading && !scheduler.data?.source
  const runtime = useOHLaoRuntimeSnapshot("1h", false, needRuntimeSourceFallback)

  const handleAutoRefresh = useCallback(() => {
    groupStatuses.refetch()
    scheduler.refetch()
  }, [groupStatuses.refetch, scheduler.refetch])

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
    setCountdownResetKey((k) => k + 1)
    toast.success("分组状态已触发刷新")
    if (syncTimerRef.current != null) window.clearTimeout(syncTimerRef.current)
    syncTimerRef.current = window.setTimeout(() => {
      setSyncing(false)
      syncTimerRef.current = null
    }, 700)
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
            <Badge variant="outline" className="border-border bg-muted/20 text-[0.75rem] tabular-nums text-muted-foreground">
              <AutoRefreshCountdown
                intervalSeconds={15}
                resetKey={countdownResetKey}
                onTrigger={handleAutoRefresh}
                suffix=" 秒自动刷新"
              />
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
