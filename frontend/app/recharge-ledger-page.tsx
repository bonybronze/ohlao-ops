"use client"

import { useNavigate } from "react-router-dom"
import { RechargeLedgerView } from "@/app/recharge-ledger-view"
import { useOpsWorkspace } from "@/lib/ops-workspace-context"
import { useSystemCapabilities } from "@/lib/queries"
import { InstanceDataNotice } from "@/components/monitor/instance-data-notice"
import { Sub2APIRequiredNotice } from "@/components/monitor/sub2api-required-notice"

export default function RechargeLedgerPage() {
  const navigate = useNavigate()
  const { isMainInstance, selectedInstanceID } = useOpsWorkspace()
  const capabilities = useSystemCapabilities()
  if (!isMainInstance) {
    return (
      <div className="flex flex-1 flex-col gap-3">
        <InstanceDataNotice
          title="当前副站尚未接入独立充值账本"
          detail={`当前选择的实例（${selectedInstanceID}）不会回退展示主站充值记录。接入副站账本后，这里会显示副站自己的充值数据。`}
        />
      </div>
    )
  }
  if (capabilities.data && !capabilities.data.sub2api_connected) {
    return <Sub2APIRequiredNotice feature="渠道充值与资金核对" />
  }
  return (
    <div className="flex flex-1 flex-col gap-3">
      <RechargeLedgerView view="summary" onOpenEvents={() => navigate("/ledger/recharges/events")} />
    </div>
  )
}
