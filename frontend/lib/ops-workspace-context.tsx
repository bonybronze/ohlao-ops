import { createContext, useCallback, useContext, useEffect, useMemo, useState, type ReactNode } from "react"
import { safeStorageGet, safeStorageSet } from "@/lib/utils"

const SELECTED_INSTANCE_KEY = "ohlao_ops_selected_instance_v1"

interface OpsWorkspaceValue {
  selectedInstanceID: string
  isMainInstance: boolean
  selectInstance: (id: string) => void
}

const OpsWorkspaceContext = createContext<OpsWorkspaceValue | null>(null)

export function OpsWorkspaceProvider({ children }: { children: ReactNode }) {
  const [selectedInstanceID, setSelectedInstanceID] = useState(() => readSelectedInstanceID())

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
    window.addEventListener("storage", syncFromExternalStore)
    return () => {
      window.removeEventListener("ohlao-ops:selected-instance", syncFromExternalStore)
      window.removeEventListener("storage", syncFromExternalStore)
    }
  }, [])

  const value = useMemo(
    () => ({ selectedInstanceID, isMainInstance: selectedInstanceID === "main", selectInstance }),
    [selectInstance, selectedInstanceID],
  )

  return <OpsWorkspaceContext.Provider value={value}>{children}</OpsWorkspaceContext.Provider>
}

export function useOpsWorkspace() {
  const value = useContext(OpsWorkspaceContext)
  if (!value) throw new Error("useOpsWorkspace must be used inside OpsWorkspaceProvider")
  return value
}

function readSelectedInstanceID() {
  return safeStorageGet(SELECTED_INSTANCE_KEY) || "main"
}
