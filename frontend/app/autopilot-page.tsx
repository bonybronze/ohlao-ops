"use client"

import { Link, useSearchParams } from "react-router-dom"
import { Database, ShieldCheck, Sparkles } from "lucide-react"
import { Button } from "@/components/ui/button"
import { PageHeader } from "@/components/ui/page-header"
import { InstanceDataNotice } from "@/components/monitor/instance-data-notice"
import { Sub2APIRequiredNotice } from "@/components/monitor/sub2api-required-notice"
import { AutopilotInboxPanel } from "@/features/channel-keys/autopilot-inbox-panel"
import { useOpsWorkspace } from "@/lib/ops-workspace-context"
import { useSystemCapabilities } from "@/lib/queries"

export default function AutopilotPage() {
  const { isMainInstance } = useOpsWorkspace()
  const capabilities = useSystemCapabilities()
  const [searchParams] = useSearchParams()
  const highlightGroupID = Number(searchParams.get("group_id") || 0) || null
  const rawTab = (searchParams.get("tab") || "").toLowerCase()
  const initialTab = rawTab === "pending" || rawTab === "matrix" || rawTab === "audit" ? rawTab : undefined
  const rawSeverity = (searchParams.get("severity") || "").toLowerCase()
  const initialSeverity = rawSeverity === "p0" || rawSeverity === "p1" || rawSeverity === "all" ? rawSeverity : undefined

  if (!isMainInstance) {
    return (
      <div className="space-y-4">
        <InstanceDataNotice
          title="智能调控中心仅作用于 Sub2API 主站"
          detail="当前处于副站实例视图，自动止损、变动待办与分组容灾矩阵仅面向 Sub2API 主站账号池，请切回「Sub2API 主站」管理。"
        />
      </div>
    )
  }

  if (capabilities.data && !capabilities.data.sub2api_connected) {
    return (
      <div className="space-y-4">
        <Sub2APIRequiredNotice
          feature="智能调控与无人值守止损"
          description="智能调控引擎依赖 Sub2API 主站分组、账号与实测日志来执行倒挂止损、暗涨熔断、多厂商容灾与一键回滚。"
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
      />
    </div>
  )
}
