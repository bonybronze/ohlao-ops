"use client"

import { createContext, useCallback, useContext, useState, type ReactNode } from "react"
import { OwnedSiteFormDialog } from "@/components/monitor/owned-site-form-dialog"
import type { OwnedSite } from "@/lib/api-types"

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
  const [editing, setEditing] = useState<OwnedSite | null>(null)
  const [intent, setIntent] = useState<OwnedSiteDialogIntent>("site")

  const openAddSite = useCallback(() => {
    setEditing(null)
    setIntent("site")
    setOpen(true)
  }, [])

  const openAddPool = useCallback(() => {
    setEditing(null)
    setIntent("pool")
    setOpen(true)
  }, [])

  const openEditSite = useCallback((site: OwnedSite) => {
    setEditing(site)
    setIntent("site")
    setOpen(true)
  }, [])

  const openEditPool = useCallback((site: OwnedSite) => {
    setEditing(site)
    setIntent("pool")
    setOpen(true)
  }, [])

  return (
    <AddOwnedSiteContext.Provider value={{ openAddSite, openAddPool, openEditSite, openEditPool }}>
      {children}
      <OwnedSiteFormDialog
        open={open}
        onOpenChange={(nextOpen) => {
          setOpen(nextOpen)
          if (!nextOpen) setEditing(null)
        }}
        site={editing}
        intent={intent}
      />
    </AddOwnedSiteContext.Provider>
  )
}

export function useAddOwnedSite(): AddOwnedSiteContextValue {
  const ctx = useContext(AddOwnedSiteContext)
  if (!ctx) {
    throw new Error("useAddOwnedSite must be used inside AddOwnedSiteProvider")
  }
  return ctx
}
