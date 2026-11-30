"use client"

import { useNavigate } from "react-router-dom"
import { LedgerSectionTabs } from "@/components/ledger/ledger-section-tabs"
import { RechargeLedgerView } from "@/app/recharge-ledger-view"
import { useOpsWorkspace } from "@/lib/ops-workspace-context"
import { useSystemCapabilities } from "@/lib/queries"
import { InstanceDataNotice } from "@/components/monitor/instance-data-notice"
import { Sub2APIRequiredNotice } from "@/components/monitor/sub2api-required-notice"

export default function RechargeEventsPage() {
  const navigate = useNavigate()
  const { isMainInstance, selectedInstanceID } = useOpsWorkspace()
  const capabilities = useSystemCapabilities()

  if (!isMainInstance) {
    return (
      <div className="flex flex-1 flex-col gap-3">
        <LedgerSectionTabs value="recharge-events" />
        <InstanceDataNotice
          title="当前副站尚未接入独立充值明细"
          detail={`当前选择的实例（${selectedInstanceID}）不会回退展示主站充值变化明细。接入副站账本后，这里会显示副站自己的明细流水。`}
        />
      </div>
    )
  }
  if (capabilities.data && !capabilities.data.sub2api_connected) {
    return <Sub2APIRequiredNotice feature="期间充值明细" />
  }
  return (
    <div className="flex flex-1 flex-col gap-3">
      <LedgerSectionTabs value="recharge-events" />
      <RechargeLedgerView view="events" onOpenSummary={() => navigate("/ledger/recharges")} />
    </div>
  )
}
