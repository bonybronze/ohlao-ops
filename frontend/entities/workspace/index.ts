export {
  DEDICATED_POOL_KINDS,
  accountPoolTypeLabel,
  buildManagedSites,
  channelBelongsToSite,
  inferSiteType,
  isAccountPoolSite,
  isActiveNewAPI,
  isOwnedAccountPoolSite,
  isPlatformSite,
  ownedPoolKindLabel,
  parseSelectedSiteID,
  resolveActiveNewAPISite,
  type ManagedSiteKind,
  type ManagedSiteType,
  type ManagedSiteView,
} from "@/lib/site-predicates"

export {
  RequestInstanceContext,
  resolveWorkspaceID,
  workspaceInstances,
} from "@/lib/instance-scope"

export {
  OpsWorkspaceProvider,
  useOpsWorkspace,
  useOptionalOpsWorkspace,
  type OpsWorkspaceInstanceOption,
} from "@/lib/ops-workspace-context"

export { InstanceDataNotice } from "./instance-data-notice"
export { InstanceGate, type InstanceGateProps } from "./instance-gate"
export { Sub2APIRequiredNotice } from "./sub2api-required-notice"
