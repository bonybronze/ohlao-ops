import type { ReactNode } from "react"
import { useOpsWorkspace } from "@/lib/ops-workspace-context"
import { useOwnedSites, useSystemCapabilities } from "@/lib/queries"
import type { OwnedSite } from "@/lib/api-types"
import { resolveActiveNewAPISite } from "@/lib/site-predicates"
import { InstanceDataNotice } from "./instance-data-notice"
import { Sub2APIRequiredNotice } from "./sub2api-required-notice"

export interface InstanceGateProps {
  /** 功能名，用于主站未接入时的引导文案。 */
  feature: string
  /** 未接入主站时的补充说明。 */
  sub2Description?: string
  /** 副站无此功能时显示的隔离说明。 */
  detachedTitle?: string
  detachedDetail?: string
  /** 若该页支持 NewAPI 副站独立视图，传入渲染函数即可自动分流。 */
  renderNewAPI?: (site: OwnedSite) => ReactNode
  /** 主站 Sub2API 视图内容。 */
  children: ReactNode
}

/**
 * 统一实例能力闸门：集中处理 NewAPI 副站分流、非主站隔离提示与 Sub2API 未接入引导，
 * 避免各路由页重复手写 selectedInstanceID / capabilities 条件分支。
 */
export function InstanceGate({
  feature,
  sub2Description,
  detachedTitle,
  detachedDetail,
  renderNewAPI,
  children,
}: InstanceGateProps) {
  const { isMainInstance, selectedInstanceID } = useOpsWorkspace()
  const capabilities = useSystemCapabilities()
  const ownedSites = useOwnedSites()

  const activeNewAPISite = resolveActiveNewAPISite(
    isMainInstance,
    selectedInstanceID,
    ownedSites.data,
    capabilities.data,
  )
  if (activeNewAPISite && renderNewAPI) {
    return <>{renderNewAPI(activeNewAPISite)}</>
  }

  if (!isMainInstance) {
    return (
      <div className="space-y-3">
        <InstanceDataNotice
          title={detachedTitle || `当前实例不支持${feature}`}
          detail={detachedDetail || `${feature}当前仅面向 Sub2API 主站实例开放，可切回主站或返回当前实例工作台。`}
        />
      </div>
    )
  }

  if (capabilities.data && !capabilities.data.sub2api_connected) {
    return (
      <div className="space-y-4">
        <Sub2APIRequiredNotice
          feature={feature}
          description={sub2Description}
        />
      </div>
    )
  }

  return <>{children}</>
}
