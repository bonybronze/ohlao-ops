import { createContext, useCallback, useContext, useEffect, useLayoutEffect, useMemo, useState, type ReactNode } from "react"
import { RequestInstanceContext, resolveWorkspaceID, workspaceInstances } from "@/lib/instance-scope"
import { setRequestInstance } from "@/lib/api"
import { useOwnedSites, useSystemCapabilities } from "@/lib/queries"
import { safeStorageGet, safeStorageSet } from "@/lib/utils"

const SELECTED_INSTANCE_KEY = "ohlao_ops_selected_instance_v1"

export interface OpsWorkspaceInstanceOption {
  id: string
  label: string
  kind: "sub2api" | "newapi"
}

interface OpsWorkspaceValue {
  selectedInstanceID: string
  isDual: boolean
  showOverview: boolean
  isMainInstance: boolean
  sub2Connected?: boolean
  instances?: OpsWorkspaceInstanceOption[]
  selectInstance: (id: string) => void
}

const OpsWorkspaceContext = createContext<OpsWorkspaceValue | null>(null)

export interface OpsWorkspaceUnavailableProps {
  message: string
  onRetry: () => void
  retrying: boolean
}

export function OpsWorkspaceProvider({
  children,
  renderUnavailable,
}: {
  children: ReactNode
  renderUnavailable?: (props: OpsWorkspaceUnavailableProps) => ReactNode
}) {
  const [requested, setSelectedInstanceID] = useState(() => readSelectedInstanceID())
  const ownedSites = useOwnedSites()
  const capabilities = useSystemCapabilities()

  const selectInstance = useCallback((id: string) => {
    const next = id.trim() || "main"
    setSelectedInstanceID(next)
    safeStorageSet(SELECTED_INSTANCE_KEY, next)
    if (typeof window !== "undefined") {
      window.dispatchEvent(new CustomEvent("ohlao-ops:selected-instance", { detail: { id: next } }))
    }
  }, [])

  useEffect(() => {
    function syncFromExternalStore(event?: Event) {
      const detail = event instanceof CustomEvent ? event.detail as { id?: string } : undefined
      setSelectedInstanceID(detail?.id?.trim() || readSelectedInstanceID())
    }
    window.addEventListener("ohlao-ops:selected-instance", syncFromExternalStore)
    return () => {
      window.removeEventListener("ohlao-ops:selected-instance", syncFromExternalStore)
    }
  }, [])

  // The persisted choice initializes new tabs. An open tab keeps its own
  // selection, including when another tab edits the default.
  const ready = Boolean(capabilities.data && ownedSites.data)
  const selectedInstanceID = ready
    ? resolveWorkspaceID(requested, ownedSites.data ?? [], capabilities.data)
    : capabilities.error || ownedSites.error ? "unavailable" : "pending"

  useLayoutEffect(() => {
    setRequestInstance(selectedInstanceID)
    return () => setRequestInstance(null)
  }, [selectedInstanceID])

  useEffect(() => {
    if (ready && selectedInstanceID !== "unconfigured" && selectedInstanceID !== requested) {
      selectInstance(selectedInstanceID)
    }
  }, [ready, requested, selectedInstanceID, selectInstance])

  const { sub2, newapi, dual: isDual, showOverview } = workspaceInstances(ownedSites.data ?? [], capabilities.data)
  const sub2Connected = capabilities.data?.sub2api_connected === true
  const instances = useMemo<OpsWorkspaceInstanceOption[]>(() => {
    const list: OpsWorkspaceInstanceOption[] = []
    if (sub2) list.push({ id: "main", label: "Sub2API 主站", kind: "sub2api" })
    for (const site of newapi) {
      list.push({ id: `site:${site.id}`, label: site.name, kind: "newapi" })
    }
    return list
  }, [sub2, newapi])
  const value = useMemo(
    () => ({
      selectedInstanceID,
      isDual,
      showOverview,
      isMainInstance: selectedInstanceID === "main",
      sub2Connected,
      instances,
      selectInstance,
    }),
    [selectInstance, selectedInstanceID, isDual, showOverview, sub2Connected, instances],
  )

  if (selectedInstanceID === "unavailable") {
    const message =
      capabilities.error || ownedSites.error || "未能连接 OPS 后端读取实例清单，请确认服务正常后重试。"
    const onRetry = () => void Promise.allSettled([capabilities.refetch(), ownedSites.refetch()])
    const retrying = capabilities.fetching || ownedSites.fetching
    if (renderUnavailable) {
      return <>{renderUnavailable({ message, onRetry, retrying })}</>
    }
    return (
      <div role="alert" className="mx-auto max-w-xl p-6 text-sm">
        <p className="font-semibold text-destructive">无法读取主站配置</p>
        <p className="mt-1 text-muted-foreground">{message}</p>
        <button
          type="button"
          className="mt-3 rounded border border-border px-3 py-1.5 text-xs"
          onClick={onRetry}
          disabled={retrying}
        >
          {retrying ? "重试中..." : "重试"}
        </button>
      </div>
    )
  }
  return (
    <OpsWorkspaceContext.Provider value={value}>
      <RequestInstanceContext.Provider value={selectedInstanceID}>{children}</RequestInstanceContext.Provider>
    </OpsWorkspaceContext.Provider>
  )
}

export function useOpsWorkspace() {
  const value = useContext(OpsWorkspaceContext)
  if (!value) throw new Error("useOpsWorkspace must be used inside OpsWorkspaceProvider")
  return value
}

export function useOptionalOpsWorkspace() {
  return useContext(OpsWorkspaceContext)
}

function readSelectedInstanceID() {
  return safeStorageGet(SELECTED_INSTANCE_KEY) || "main"
}
