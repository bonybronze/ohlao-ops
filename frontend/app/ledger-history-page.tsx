"use client"

import DailyAccountingView from "@/app/daily-accounting-view"
import { LedgerSectionTabs } from "@/components/ledger/ledger-section-tabs"
import { InstanceDataNotice } from "@/components/monitor/instance-data-notice"
import { Sub2APIRequiredNotice } from "@/components/monitor/sub2api-required-notice"
import { useSystemCapabilities } from "@/lib/queries"
import { useOpsWorkspace } from "@/lib/ops-workspace-context"

export default function LedgerHistoryPage() {
  const { isMainInstance, selectedInstanceID } = useOpsWorkspace()
  const capabilities = useSystemCapabilities()
  if (!isMainInstance) {
    return (
      <div className="space-y-3">
        <LedgerSectionTabs value="business" />
        <InstanceDataNotice
          title="当前副站尚未接入独立账本"
          detail={`当前选择的实例（${selectedInstanceID}）不会回退展示 Sub2API 主站的历史账本。接入副站账本后，这里会显示副站自己的核账数据。`}
        />
      </div>
    )
  }
  if (capabilities.data && !capabilities.data.sub2api_connected) {
    return <Sub2APIRequiredNotice feature="财务核账与历史日结" />
  }
  return <DailyAccountingView />
}
