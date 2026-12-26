import { lazy, Suspense } from "react"
import { Link, useSearchParams } from "react-router-dom"
import { Route, Sparkles } from "lucide-react"
import { Button } from "@/components/ui/button"
import { PageHeader } from "@/components/ui/page-header"
import { NewAPISupplyPanel } from "@/features/channel-keys/newapi-supply-panel"
import { Sub2APIRequiredNotice } from "@/components/monitor/sub2api-required-notice"
import { AutopilotInboxPanel } from "@/features/channel-keys/autopilot-inbox-panel"
import { useOpsWorkspace } from "@/lib/ops-workspace-context"
import { useSystemCapabilities } from "@/lib/queries"

const AutoPricingPanel = lazy(() =>
  import("@/features/pricing/auto-pricing-panel").then((m) => ({
    default: m.AutoPricingPage,
  })),
)
const AdaptiveDispatchPanel = lazy(() =>
  import("@/features/scheduler/adaptive-dispatch-panel").then((m) => ({
    default: m.AdaptiveDispatchPanel,
  })),
)
const AIAdvisorPanel = lazy(() =>
  import("@/features/scheduler/ai-advisor-panel").then((m) => ({
    default: m.AIAdvisorPanel,
  })),
)

export default function AutopilotPage() {
  const { isMainInstance, selectedInstanceID } = useOpsWorkspace()
  const capabilities = useSystemCapabilities()
  const [searchParams] = useSearchParams()
  const highlightGroupID = Number(searchParams.get("group_id") || 0) || null
  const rawTab = (searchParams.get("tab") || "").toLowerCase()
  const initialTab = rawTab === "pending" || rawTab === "matrix" || rawTab === "audit" ? rawTab : undefined
  const rawSeverity = (searchParams.get("severity") || "").toLowerCase()
  const initialSeverity = rawSeverity === "p0" || rawSeverity === "p1" || rawSeverity === "all" ? rawSeverity : undefined
  const initialFocus = (searchParams.get("focus") || "").toLowerCase() || undefined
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
          description="需接入 Sub2API 主站。"
        />
      </div>
    )
  }

  return (
    <div className="space-y-4">
      <PageHeader
        icon={<Sparkles className="size-4" />}
        title="智能调控"
        actions={
          <Button asChild variant="outline" size="sm" className="h-8 gap-1.5 ops-radius text-xs">
            <Link to="/scheduler">
              <Route className="size-3.5" />
              分组运营
            </Link>
          </Button>
        }
      />

      <AutopilotInboxPanel
        highlightGroupID={highlightGroupID}
        initialTab={initialTab}
        initialSeverity={initialSeverity}
        initialFocus={initialFocus}
        initialSupplyOpen={initialSupplyOpen}
        initialSupplyQuery={initialSupplyQuery}
        renderAutoPricingPanel={() => (
          <Suspense fallback={<div className="py-6 text-center text-xs text-muted-foreground">加载自动调价面板…</div>}>
            <AutoPricingPanel embedded />
          </Suspense>
        )}
        renderAdaptiveDispatchPanel={(slotProps) => (
          <Suspense fallback={<div className="py-6 text-center text-xs text-muted-foreground">加载故障避险细调面板…</div>}>
            <AdaptiveDispatchPanel {...slotProps} />
          </Suspense>
        )}
        renderAIAdvisorPanel={(slotProps) => (
          <Suspense fallback={<div className="py-6 text-center text-xs text-muted-foreground">加载 AI 诊断顾问…</div>}>
            <AIAdvisorPanel {...slotProps} />
          </Suspense>
        )}
      />
    </div>
  )
}
