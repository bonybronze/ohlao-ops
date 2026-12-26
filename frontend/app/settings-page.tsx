import { Suspense, lazy } from "react"
import { PageLoading } from "@/components/ui/state-feedback"
import { SettingsWorkspace } from "@/features/settings/settings-workspace"

const ProxyPoolsEmbeddedView = lazy(() => import("@/features/pools/proxy-pools-view"))
const SchedulerStrategyPanel = lazy(() =>
  import("@/features/scheduler/strategy-panel").then((m) => ({
    default: m.SchedulerStrategyPanel,
  })),
)

export default function SettingsPage() {
  return (
    <SettingsWorkspace
      renderProxyPools={() => (
        <Suspense fallback={<PageLoading />}>
          <ProxyPoolsEmbeddedView embedded />
        </Suspense>
      )}
      renderStrategyPanel={(slotProps) => (
        <Suspense fallback={<div className="py-4 text-xs text-muted-foreground">加载 Sub2API 网关参数…</div>}>
          <SchedulerStrategyPanel {...slotProps} />
        </Suspense>
      )}
    />
  )
}
