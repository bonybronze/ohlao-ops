"use client"

import { createContext, lazy, Suspense, useCallback, useContext, useState, type ReactNode } from "react"
import type { OwnedSite } from "@/lib/api-types"

const OwnedSiteFormDialog = lazy(() =>
  import("@/components/monitor/owned-site-form-dialog").then((m) => ({
    default: m.OwnedSiteFormDialog,
  })),
)

interface AddOwnedSiteContextValue {
  openAddSite: () => void
  openAddPool: () => void
  openEditSite: (site: OwnedSite) => void
  openEditPool: (site: OwnedSite) => void
}

const AddOwnedSiteContext = createContext<AddOwnedSiteContextValue | null>(null)
type OwnedSiteDialogIntent = "site" | "pool"

export function AddOwnedSiteProvider({ children }: { children: ReactNode }) {
  const [open, setOpen] = useState(false)
  const [mounted, setMounted] = useState(false)
  const [editing, setEditing] = useState<OwnedSite | null>(null)
  const [intent, setIntent] = useState<OwnedSiteDialogIntent>("site")

  const openAddSite = useCallback(() => {
    setEditing(null)
    setIntent("site")
    setMounted(true)
    setOpen(true)
  }, [])

  const openAddPool = useCallback(() => {
    setEditing(null)
    setIntent("pool")
    setMounted(true)
    setOpen(true)
  }, [])

  const openEditSite = useCallback((site: OwnedSite) => {
    setEditing(site)
    setIntent("site")
    setMounted(true)
    setOpen(true)
  }, [])

  const openEditPool = useCallback((site: OwnedSite) => {
    setEditing(site)
    setIntent("pool")
    setMounted(true)
    setOpen(true)
  }, [])

  return (
    <AddOwnedSiteContext.Provider value={{ openAddSite, openAddPool, openEditSite, openEditPool }}>
      {children}
      {mounted ? (
        <Suspense fallback={null}>
          <OwnedSiteFormDialog
            open={open}
            onOpenChange={(nextOpen) => {
              setOpen(nextOpen)
              if (!nextOpen) setEditing(null)
            }}
            site={editing}
            intent={intent}
          />
        </Suspense>
      ) : null}
    </AddOwnedSiteContext.Provider>
  )
}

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
