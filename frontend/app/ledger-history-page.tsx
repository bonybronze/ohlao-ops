import { InstanceGate, useOpsWorkspace } from "@/entities/workspace"
import DailyAccountingView from "@/features/ledger/daily-accounting-view"
import { NewAPIAnalysisWorkspace } from "@/features/ledger/newapi-analysis-workspace"

export default function LedgerHistoryPage() {
  const { selectedInstanceID } = useOpsWorkspace()
  return (
    <InstanceGate
      feature="财务核账与历史日结"
      detachedTitle="当前副站尚未接入独立账本"
      detachedDetail={`当前选择的实例（${selectedInstanceID}）不会回退展示 Sub2API 主站的历史账本。接入副站账本后，这里会显示副站自己的核账数据。`}
      renderNewAPI={(site) => <NewAPIAnalysisWorkspace site={site} mode="ledger" />}
    >
      <DailyAccountingView />
    </InstanceGate>
  )
}
