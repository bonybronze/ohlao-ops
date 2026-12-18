import { createContext, useCallback, useContext, useEffect, useLayoutEffect, useMemo, useState, type ReactNode } from "react"
import { RequestInstanceContext, resolveWorkspaceID, workspaceInstances } from "@/lib/instance-scope"
import { setRequestInstance } from "@/lib/api"
import { useOwnedSites, useSystemCapabilities } from "@/lib/queries"
import { safeStorageGet, safeStorageSet } from "@/lib/utils"

const SELECTED_INSTANCE_KEY = "ohlao_ops_selected_instance_v1"

interface OpsWorkspaceValue {
  selectedInstanceID: string
  isDual: boolean
  showOverview: boolean
  isMainInstance: boolean
  selectInstance: (id: string) => void
}

const OpsWorkspaceContext = createContext<OpsWorkspaceValue | null>(null)

export function OpsWorkspaceProvider({ children }: { children: ReactNode }) {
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

  const { dual: isDual, showOverview } = workspaceInstances(ownedSites.data ?? [], capabilities.data)
  const value = useMemo(
    () => ({ selectedInstanceID, isDual, showOverview, isMainInstance: selectedInstanceID === "main", selectInstance }),
    [selectInstance, selectedInstanceID, isDual, showOverview],
  )

  if (selectedInstanceID === "unavailable") {
    return <div role="alert" className="p-6 text-sm">无法读取主站配置。
      <button type="button" className="ml-2 underline" onClick={() => void Promise.allSettled([capabilities.refetch(), ownedSites.refetch()])}>重试</button>
    </div>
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
