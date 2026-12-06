import { createContext, useCallback, useContext, useEffect, useMemo, useState, type ReactNode } from "react"
import type { OwnedSite } from "@/lib/api-types"
import { useOwnedSites, useSystemConfig } from "@/lib/queries"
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

  // 单点维护非法 selectedInstanceID 自动回退 "main" 的逻辑：
  // 仅当系统配置与站点列表已就绪时校验，避免加载过程中或离线场景误覆盖。
  useEffect(() => {
    if (selectedInstanceID === "main") return
    if (systemConfig.loading || ownedSites.loading) return
    if (systemConfig.data == null || ownedSites.data == null) return

    const multiInstanceEnabled = Boolean(systemConfig.data.config?.upstream?.multiInstanceMonitoringEnabled)
    if (!multiInstanceEnabled) {
      selectInstance("main")
      return
    }

    const validSiteIDs = new Set(
      ownedSites.data.filter(isPlatformOwnedSite).map((site) => `site:${site.id}`),
    )
    if (!validSiteIDs.has(selectedInstanceID)) {
      selectInstance("main")
    }
  }, [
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

function readSelectedInstanceID() {
  return safeStorageGet(SELECTED_INSTANCE_KEY) || "main"
}
