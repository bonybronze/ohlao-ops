"use client"

import { useCallback, useEffect, useMemo, useState } from "react"
import { Server } from "lucide-react"
import { Badge } from "@/components/ui/badge"
import { AutoRefreshCountdown } from "@/components/ui/countdown-timer"
import { PageHeader } from "@/components/ui/page-header"
import { InstanceDataNotice } from "@/components/monitor/instance-data-notice"
import { Sub2APIRequiredNotice } from "@/components/monitor/sub2api-required-notice"
import { GroupStatusCards, type GroupStatusWindow } from "@/features/pools/group-status-cards"
import { NewAPIStatusWorkspace } from "@/features/pools/newapi-status-workspace"
import { OfficialStatusStrip } from "@/features/pools/official-telemetry-widgets"
import { resolveActiveNewAPISite } from "@/features/ledger/newapi-analysis-workspace"
import { buildAccountGroupStatuses } from "@/features/pools/shared"
import { formatShanghaiTime, relativeTime } from "@/lib/date"
import { useIgnoredErrorClasses } from "@/lib/error-ignore-filter"
import { useOpsWorkspace } from "@/lib/ops-workspace-context"
import {
  useOHLaoGroupStatuses,
  useOHLaoOfficialTelemetry,
  useOHLaoRuntimeSnapshot,
  useOHLaoSchedulerAccounts,
  useOwnedSites,
  useSystemCapabilities,
} from "@/lib/queries"
import { useManualRefresh } from "@/lib/use-manual-refresh"
import { safeStorageGet, safeStorageSet } from "@/lib/utils"

const STATUS_WINDOW_STORAGE_KEY = "ohlao_ops_group_status_window_v1"

function readStoredStatusWindow(): GroupStatusWindow {
  const raw = safeStorageGet(STATUS_WINDOW_STORAGE_KEY)
  if (raw === "1h" || raw === "6h" || raw === "24h") return raw
  return "6h"
}

export default function GroupStatusPage() {
  const { isMainInstance, selectedInstanceID } = useOpsWorkspace()
  const capabilities = useSystemCapabilities()
  const ownedSites = useOwnedSites()
  const { selected: ignoredErrors, queryValue: ignoreErrorsQuery, toggleClass, resetDefaults } = useIgnoredErrorClasses()
  const [windowKey, setWindowKey] = useState<GroupStatusWindow>(() => readStoredStatusWindow())
  const [countdownResetKey, setCountdownResetKey] = useState(0)

  useEffect(() => {
    safeStorageSet(STATUS_WINDOW_STORAGE_KEY, windowKey)
  }, [windowKey])

  const sub2Connected = capabilities.data ? capabilities.data.sub2api_connected : true
  const queriesEnabled = isMainInstance && sub2Connected

  const groupStatuses = useOHLaoGroupStatuses(windowKey, queriesEnabled, ignoreErrorsQuery)
  const officialTelemetry = useOHLaoOfficialTelemetry(windowKey, queriesEnabled)
  const scheduler = useOHLaoSchedulerAccounts("", 200, queriesEnabled)
  const needRuntimeSourceFallback = queriesEnabled && !scheduler.loading && !scheduler.data?.source
  const runtime = useOHLaoRuntimeSnapshot("1h", false, needRuntimeSourceFallback)

  const handleAutoRefresh = useCallback(() => {
    void groupStatuses.refetch()
    void officialTelemetry.refetch()
    void scheduler.refetch()
  }, [groupStatuses.refetch, officialTelemetry.refetch, scheduler.refetch])

  const { refreshing: manualRefreshing, triggerRefresh } = useManualRefresh({
    onRefresh: async () => {
      await Promise.all([groupStatuses.forceRefetch(), officialTelemetry.forceRefetch(), scheduler.refetch()])
      setCountdownResetKey((k) => k + 1)
    },
    loading: groupStatuses.loading || groupStatuses.fetching || scheduler.loading || scheduler.fetching,
    successMessage: "分组状态已刷新",
  })

  const groupRows = useMemo(
    () => buildAccountGroupStatuses(scheduler.data?.items ?? [], scheduler.data?.groups ?? []),
    [scheduler.data?.groups, scheduler.data?.items],
  )

  const activeNewAPISite = resolveActiveNewAPISite(isMainInstance, selectedInstanceID, ownedSites.data, capabilities.data)
  if (activeNewAPISite) {
    return <NewAPIStatusWorkspace site={activeNewAPISite} />
  }

  if (!isMainInstance) {
    return (
      <div className="space-y-4">
        <InstanceDataNotice
          title="当前副站尚未接入分组状态接口"
          detail={`当前选择的实例（${selectedInstanceID}）不会回退展示主站的分组状态与时段健康条。`}
        />
      </div>
    )
  }

  if (capabilities.data && !capabilities.data.sub2api_connected) {
    return (
      <div className="space-y-4">
        <Sub2APIRequiredNotice
          feature="分组状态监控"
          description="接入主站后查看分组实时态势。"
        />
      </div>
    )
  }

  const source = scheduler.data?.source ?? runtime.data?.source ?? null
  const sourceOK = Boolean(source?.connected) && !source?.error
  const loading = manualRefreshing || groupStatuses.loading || scheduler.loading
  const generatedAt = groupStatuses.generatedAt

  return (
    <div className="space-y-4">
      <PageHeader
        icon={<Server className="size-4" />}
        title="分组状态监控"
        status={
          <>
            {generatedAt ? (
              <span className="hidden whitespace-nowrap xl:inline" title={formatShanghaiTime(generatedAt)}>
                采集于 {relativeTime(generatedAt)}
              </span>
            ) : null}
            {groupStatuses.error ? (
              <Badge variant="outline" className="whitespace-nowrap border-warning/40 bg-warning/10 text-warning" title={groupStatuses.error}>
                时段条暂不可用
              </Badge>
            ) : null}
            <Badge variant="outline" className={`whitespace-nowrap ${sourceOK ? "border-success/30 text-success" : "border-danger/30 text-danger"}`}>
              {sourceOK ? "数据源正常" : "数据源异常"}
            </Badge>
            <Badge variant="outline" className="whitespace-nowrap border-border bg-muted/20 text-xs tabular-nums text-muted-foreground">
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

      <OfficialStatusStrip
        items={officialTelemetry.data?.official_status}
        guardActiveVendors={officialTelemetry.data?.guard_active_vendors}
        loading={officialTelemetry.loading}
      />

      <GroupStatusCards
        apiStatuses={groupStatuses.data ?? []}
        groupRows={groupRows}
        catalogGroups={scheduler.data?.groups ?? []}
        fingerprintsByGroup={officialTelemetry.data?.by_group}
        windowKey={windowKey}
        onWindowChange={setWindowKey}
        ignoredErrors={ignoredErrors}
        onToggleIgnoredError={toggleClass}
        onResetIgnoredErrors={resetDefaults}
        loading={loading}
      />
    </div>
  )
}
