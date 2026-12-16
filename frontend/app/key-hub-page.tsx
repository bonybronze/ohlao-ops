"use client"

import { Link, useNavigate, useSearchParams } from "react-router-dom"
import { Boxes, Database, KeyRound, Sparkles } from "lucide-react"
import { Button } from "@/components/ui/button"
import { PageHeader } from "@/components/ui/page-header"
import { RouteViewTabs } from "@/components/ui/route-view-tabs"
import { InstanceDataNotice } from "@/components/monitor/instance-data-notice"
import { Sub2APIRequiredNotice } from "@/components/monitor/sub2api-required-notice"
import { KeyHubPanel, type KeyHubFilter } from "@/features/channel-keys/key-hub-panel"
import { useOpsWorkspace } from "@/lib/ops-workspace-context"
import { useSystemCapabilities } from "@/lib/queries"
import { runViewTransition } from "@/lib/view-transition"

const VALID_FILTERS = new Set<KeyHubFilter>(["all", "linked", "invalid", "arbitrage", "inverted", "unlinked", "standby"])

export default function KeyHubPage() {
  const { isMainInstance } = useOpsWorkspace()
  const capabilities = useSystemCapabilities()
  const navigate = useNavigate()
  const [searchParams] = useSearchParams()
  const rawFilter = (searchParams.get("filter") || "").toLowerCase() as KeyHubFilter
  const initialFilter = VALID_FILTERS.has(rawFilter) ? rawFilter : undefined
  const initialSearch = searchParams.get("q") || undefined

  if (!isMainInstance) {
    return (
      <div className="space-y-4">
        <InstanceDataNotice
          title="全网密钥资产池仅作用于 Sub2API 主站"
          detail="当前处于副站实例视图，全网上游密钥快照、预备池审批与 Sub2API 联动仅面向主站。请切回「Sub2API 主站」查看。"
        />
      </div>
    )
  }

  if (capabilities.data && !capabilities.data.sub2api_connected) {
    return (
      <div className="space-y-4">
        <Sub2APIRequiredNotice
          feature="全网密钥资产池"
          description="全网密钥资产池跨渠道盘点所有上游 Key，自动比对 Sub2API 绑定状态、识别失效与低价机会并核准自动补位预备池。"
        />
      </div>
    )
  }

  return (
    <div className="space-y-4">
      <PageHeader
        icon={<Database className="size-4" />}
        title="全网密钥池"
        description="跨渠道统一盘点上游 Key 绑定、失效清理、低价机会与 T1 补位预备池"
        filters={
          <RouteViewTabs
            ariaLabel="密钥管理视图切换"
            activePath="/channels/key-hub"
            items={[
              { to: "/channels/key-hub", label: "全网密钥池", icon: Database },
              { to: "/channels/keys", label: "单渠道密钥", icon: KeyRound },
            ]}
          />
        }
        actions={
          <>
            <Button asChild variant="outline" size="sm" className="h-8 gap-1.5 rounded-[var(--ui-radius)] text-xs">
              <Link to="/autopilot">
                <Sparkles className="size-3.5" />
                智能调控
              </Link>
            </Button>
            <Button asChild variant="outline" size="sm" className="h-8 gap-1.5 rounded-[var(--ui-radius)] text-xs">
              <Link to="/channels/models">
                <Boxes className="size-3.5" />
                上游模型广场
              </Link>
            </Button>
          </>
        }
      />

      <KeyHubPanel
        initialFilter={initialFilter}
        initialSearch={initialSearch}
        onOpenChannel={(chID) =>
          runViewTransition(() => navigate(`/channels/keys?channel_id=${chID}`), {
            focusSelector: "#workspace-content",
          })
        }
      />
    </div>
  )
}
