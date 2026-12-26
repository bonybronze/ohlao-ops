import { createContext, useContext } from "react"
import type { OwnedSite } from "@/lib/api-types"

export interface AddOwnedSiteContextValue {
  openAddSite: () => void
  openAddPool: () => void
  openEditSite: (site: OwnedSite) => void
  openEditPool: (site: OwnedSite) => void
}

export const AddOwnedSiteContext = createContext<AddOwnedSiteContextValue | null>(null)

export function openMainInstanceConfigDialog() {
  if (typeof window !== "undefined") {
    window.dispatchEvent(new CustomEvent("ohlao-ops:open-main-instance-config"))
  }
}

export function useOptionalAddOwnedSite(): AddOwnedSiteContextValue | null {
  return useContext(AddOwnedSiteContext)
}

export function useAddOwnedSite(): AddOwnedSiteContextValue {
  const ctx = useContext(AddOwnedSiteContext)
  if (!ctx) {
    throw new Error("useAddOwnedSite must be used inside AddOwnedSiteProvider")
  }
  return ctx
}
