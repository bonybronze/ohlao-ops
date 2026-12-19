"use client"

import { Link, useSearchParams } from "react-router-dom"
import { Database, ShieldCheck, Sparkles } from "lucide-react"
import { Button } from "@/components/ui/button"
import { PageHeader } from "@/components/ui/page-header"
import { NewAPISupplyPanel } from "@/features/channel-keys/newapi-supply-panel"
import { Sub2APIRequiredNotice } from "@/components/monitor/sub2api-required-notice"
import { AutopilotInboxPanel } from "@/features/channel-keys/autopilot-inbox-panel"
import { useOpsWorkspace } from "@/lib/ops-workspace-context"
import { useSystemCapabilities } from "@/lib/queries"

export default function AutopilotPage() {
  const { isMainInstance, selectedInstanceID } = useOpsWorkspace()
  const capabilities = useSystemCapabilities()
  const [searchParams] = useSearchParams()
  const highlightGroupID = Number(searchParams.get("group_id") || 0) || null
  const rawTab = (searchParams.get("tab") || "").toLowerCase()
  const initialTab = rawTab === "pending" || rawTab === "matrix" || rawTab === "audit" ? rawTab : undefined
  const rawSeverity = (searchParams.get("severity") || "").toLowerCase()
  const initialSeverity = rawSeverity === "p0" || rawSeverity === "p1" || rawSeverity === "all" ? rawSeverity : undefined
  const initialSupplyOpen = searchParams.get("supply_open") === "1"
  const initialSupplyQuery = searchParams.get("supply_q") || ""

  if (selectedInstanceID.startsWith("site:")) {
    return <NewAPISupplyPanel key={selectedInstanceID} siteID={Number(selectedInstanceID.slice(5))} />
  }

  if (!isMainInstance || (capabilities.data && !capabilities.data.sub2api_connected)) {
    return (
      <div className="space-y-4">
        <Sub2APIRequiredNotice
          feature="智能调控与无人值守止损"
          description="智能调控依赖 Sub2API 主站分组、账号与实测日志，分别展示客户样本亏损、低毛利和上游涨价提示。"
        />
      </div>
    )
  }

  return (
    <div className="space-y-4">
      <PageHeader
        icon={<Sparkles className="size-4" />}
        title="智能调控"
        description="优先聚焦变动待办与分组利润容灾体检，护栏策略按需展开配置"
        actions={
          <>
            <Button asChild variant="outline" size="sm" className="h-8 gap-1.5 rounded-[var(--ui-radius)] text-xs">
              <Link to="/channels/key-hub">
                <Database className="size-3.5" />
                全网密钥池
              </Link>
            </Button>
            <Button asChild variant="outline" size="sm" className="h-8 gap-1.5 rounded-[var(--ui-radius)] text-xs">
              <Link to="/rates">
                <ShieldCheck className="size-3.5" />
                倍率守护
              </Link>
            </Button>
          </>
        }
      />

      <AutopilotInboxPanel
        highlightGroupID={highlightGroupID}
        initialTab={initialTab}
        initialSeverity={initialSeverity}
        initialSupplyOpen={initialSupplyOpen}
        initialSupplyQuery={initialSupplyQuery}
      />
    </div>
  )
}
