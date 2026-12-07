"use client"

import { useCallback, useMemo, useState } from "react"
import { Server } from "lucide-react"
import { Badge } from "@/components/ui/badge"
import { Card, CardContent } from "@/components/ui/card"
import { AutoRefreshCountdown } from "@/components/ui/countdown-timer"
import { PageHeader } from "@/components/ui/page-header"
import { InstanceDataNotice } from "@/components/monitor/instance-data-notice"
import { Sub2APIRequiredNotice } from "@/components/monitor/sub2api-required-notice"
import { GroupStatusCards, type GroupStatusWindow } from "@/features/pools/group-status-cards"
import { buildAccountGroupStatuses } from "@/features/pools/shared"
import { formatShanghaiTime, relativeTime } from "@/lib/date"
import { useIgnoredErrorClasses } from "@/lib/error-ignore-filter"
import { useOpsWorkspace } from "@/lib/ops-workspace-context"
import {
  useOHLaoGroupStatuses,
  useOHLaoRuntimeSnapshot,
  useOHLaoSchedulerAccounts,
  useSystemCapabilities,
} from "@/lib/queries"
import { useManualRefresh } from "@/lib/use-manual-refresh"

export default function GroupStatusPage() {
  const { isMainInstance, selectedInstanceID } = useOpsWorkspace()
  const capabilities = useSystemCapabilities()
  const { selected: ignoredErrors, queryValue: ignoreErrorsQuery, toggleClass, resetDefaults } = useIgnoredErrorClasses()
  const [windowKey, setWindowKey] = useState<GroupStatusWindow>("6h")
  const [countdownResetKey, setCountdownResetKey] = useState(0)

  const sub2Connected = capabilities.data ? capabilities.data.sub2api_connected : true
  const queriesEnabled = isMainInstance && sub2Connected

  const groupStatuses = useOHLaoGroupStatuses(windowKey, queriesEnabled, ignoreErrorsQuery)
  const scheduler = useOHLaoSchedulerAccounts("", 200, queriesEnabled)
  const needRuntimeSourceFallback = queriesEnabled && !scheduler.loading && !scheduler.data?.source
  const runtime = useOHLaoRuntimeSnapshot("1h", false, needRuntimeSourceFallback)

  const handleAutoRefresh = useCallback(() => {
    void groupStatuses.refetch()
    void scheduler.refetch()
  }, [groupStatuses.refetch, scheduler.refetch])

  const { refreshing: manualRefreshing, triggerRefresh } = useManualRefresh({
    onRefresh: async () => {
      await Promise.all([groupStatuses.forceRefetch(), scheduler.refetch()])
      setCountdownResetKey((k) => k + 1)
    },
    loading: groupStatuses.loading || groupStatuses.fetching || scheduler.loading || scheduler.fetching,
    successMessage: "分组状态已刷新",
  })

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

  if (capabilities.data && !capabilities.data.sub2api_connected) {
    return (
      <div className="space-y-3">
        <Sub2APIRequiredNotice
          feature="分组状态监控"
          description="分组状态与时段健康柱依赖 Sub2API 主站遥测与账号调度数据，接入主站后即可查看各分组实时运行态势。"
        />
      </div>
    )
  }

  const source = scheduler.data?.source ?? runtime.data?.source ?? null
  const sourceOK = Boolean(source?.connected) && !source?.error
  const loading = manualRefreshing || groupStatuses.loading || scheduler.loading
  const generatedAt = groupStatuses.generatedAt

  return (
    <div className="space-y-3">
      <PageHeader
        icon={<Server className="size-4" />}
        title="分组状态监控"
        status={
          <>
            {generatedAt ? (
              <span title={formatShanghaiTime(generatedAt)}>
                采集于 {relativeTime(generatedAt)}
              </span>
            ) : null}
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
          </>
        }
        onRefresh={() => void triggerRefresh()}
        refreshing={loading}
      />

      <Card className="ops-surface rounded-[var(--ui-panel-radius)] border shadow-none">
        <CardContent className="pt-4">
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
