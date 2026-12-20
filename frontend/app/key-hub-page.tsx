"use client"

import { Link, useNavigate, useSearchParams } from "react-router-dom"
import { Boxes, Database, KeyRound, Sparkles } from "lucide-react"
import { Button } from "@/components/ui/button"
import { PageHeader } from "@/components/ui/page-header"
import { RouteViewTabs } from "@/components/ui/route-view-tabs"
import { KeyHubPanel, type KeyHubFilter } from "@/features/channel-keys/key-hub-panel"
import { useOpsWorkspace } from "@/lib/ops-workspace-context"
import { useSystemCapabilities } from "@/lib/queries"
import { runViewTransition } from "@/lib/view-transition"

const VALID_FILTERS = new Set<KeyHubFilter>(["all", "linked", "invalid", "arbitrage", "inverted", "unlinked", "standby"])

export default function KeyHubPage() {
  const { isMainInstance, selectedInstanceID } = useOpsWorkspace()
  const capabilities = useSystemCapabilities()
  const navigate = useNavigate()
  const [searchParams] = useSearchParams()
  const rawFilter = (searchParams.get("filter") || "").toLowerCase() as KeyHubFilter
  const initialFilter = VALID_FILTERS.has(rawFilter) ? rawFilter : undefined
  const initialSearch = searchParams.get("q") || undefined
  const sub2Connected = Boolean(capabilities.data?.sub2api_connected)

  return (
    <div className="space-y-4">
      {!isMainInstance || !sub2Connected ? (
        <div className="rounded-[var(--ui-radius)] border border-brand/25 bg-brand/5 px-3 py-2 text-xs text-muted-foreground">
          {selectedInstanceID?.startsWith("site:") ? "只展示本站上游密钥。进入智能调控，按 NewAPI 销售组复用 Key、接入备用渠道或审批放量。" : "当前可盘点上游密钥、额度与失效状态。"}
        </div>
      ) : null}
      <PageHeader
        icon={<Database className="size-4" />}
        title="全网密钥池"
        description={isMainInstance ? "盘点本站上游 Key 绑定、失效清理、低价机会与 T1 补位预备池" : "核对 NewAPI 渠道、销售组和备用密钥"}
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
            {(selectedInstanceID?.startsWith("site:") || (isMainInstance && sub2Connected)) && <Button asChild variant="outline" size="sm" className="h-8 gap-1.5 rounded-[var(--ui-radius)] text-xs">
              <Link to="/autopilot">
                <Sparkles className="size-3.5" />
                智能调控
              </Link>
            </Button>}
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
        key={selectedInstanceID}
        newAPI={selectedInstanceID?.startsWith("site:")}
        onSupply={() => navigate("/autopilot")}
        sub2Enabled={isMainInstance && sub2Connected}
        initialFilter={initialFilter}
        initialSearch={initialSearch}
        onOpenChannel={(chID, keyQuery) => {
          const qs = new URLSearchParams({ channel_id: String(chID) })
          if (keyQuery) qs.set("q", keyQuery)
          runViewTransition(() => navigate(`/channels/keys?${qs.toString()}`), {
            focusSelector: "#workspace-content",
          })
        }}
      />
    </div>
  )
}
