import { createContext, useCallback, useContext, useEffect, useMemo, useState, type ReactNode } from "react"
import type { OwnedSite } from "@/lib/api-types"
import { useOwnedSites, useSystemCapabilities, useSystemConfig } from "@/lib/queries"
import { safeStorageGet, safeStorageSet } from "@/lib/utils"

const SELECTED_INSTANCE_KEY = "ohlao_ops_selected_instance_v1"

const DEDICATED_POOL_KINDS = new Set([
  "codex2api",
  "cpa",
  "claude_relay",
  "litellm",
  "gptload",
  "openai_pool",
])

function isPlatformOwnedSite(site: OwnedSite): boolean {
  const role = String(site.site_role || "").toLowerCase()
  if (role === "pool") return false
  if (role === "site") return true
  const kind = String(site.site_kind || "").toLowerCase()
  if (DEDICATED_POOL_KINDS.has(kind)) return false
  if (["sub2api", "newapi", "oneapi", "veloera"].includes(kind)) return true
  const text = `${site.name} ${site.url}`.toLowerCase()
  return (
    text.includes("newapi") ||
    text.includes("sub2api") ||
    text.includes("oneapi") ||
    text.includes("veloera") ||
    text.includes("副站")
  )
}

interface OpsWorkspaceValue {
  selectedInstanceID: string
  isMainInstance: boolean
  selectInstance: (id: string) => void
}

const OpsWorkspaceContext = createContext<OpsWorkspaceValue | null>(null)

export function OpsWorkspaceProvider({ children }: { children: ReactNode }) {
  const [selectedInstanceID, setSelectedInstanceID] = useState(() => readSelectedInstanceID())
  const ownedSites = useOwnedSites()
  const systemConfig = useSystemConfig()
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
    window.addEventListener("storage", syncFromExternalStore)
    return () => {
      window.removeEventListener("ohlao-ops:selected-instance", syncFromExternalStore)
      window.removeEventListener("storage", syncFromExternalStore)
    }
  }, [])

  // 单点维护非法 selectedInstanceID 自动回退 "main" 的逻辑，
  // 并在纯单 NewAPI 模式（未连接 Sub2API 且用户未手动固定选择）时默认切入首个 NewAPI 实例。
  useEffect(() => {
    if (systemConfig.loading || ownedSites.loading) return
    if (systemConfig.data == null || ownedSites.data == null) return

    const platformSites = ownedSites.data.filter(isPlatformOwnedSite)
    const sub2Connected = capabilities.data ? capabilities.data.sub2api_connected : true
    const multiInstanceEnabled =
      Boolean(systemConfig.data.config?.upstream?.multiInstanceMonitoringEnabled) ||
      (!sub2Connected && platformSites.length > 0)

    if (selectedInstanceID === "main") {
      const hasStoredSelection = Boolean(safeStorageGet(SELECTED_INSTANCE_KEY))
      if (!hasStoredSelection && capabilities.data && !capabilities.data.sub2api_connected) {
        const primaryID = capabilities.data.newapi_primary_site_id
        if (primaryID && platformSites.some((site) => site.id === primaryID)) {
          selectInstance(`site:${primaryID}`)
        }
      }
      return
    }

    if (!multiInstanceEnabled) {
      selectInstance("main")
      return
    }

    const validSiteIDs = new Set(platformSites.map((site) => `site:${site.id}`))
    if (!validSiteIDs.has(selectedInstanceID)) {
      selectInstance("main")
    }
  }, [
    capabilities.data,
    ownedSites.data,
    ownedSites.loading,
    selectInstance,
    selectedInstanceID,
    systemConfig.data,
    systemConfig.loading,
  ])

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

export function useOptionalOpsWorkspace() {
  return useContext(OpsWorkspaceContext)
}

function readSelectedInstanceID() {
  return safeStorageGet(SELECTED_INSTANCE_KEY) || "main"
}
