import { lazy, Suspense, useCallback, useState, type ReactNode } from "react"
import { AddChannelContext } from "@/lib/add-channel-context"
import { AddOwnedSiteContext } from "@/lib/add-owned-site-context"
import type { Channel, OwnedSite } from "@/lib/api-types"

const ChannelFormDialog = lazy(() =>
  import("@/components/monitor/channel-form-dialog").then((m) => ({
    default: m.ChannelFormDialog,
  })),
)

const OwnedSiteFormDialog = lazy(() =>
  import("@/components/monitor/owned-site-form-dialog").then((m) => ({
    default: m.OwnedSiteFormDialog,
  })),
)

type OwnedSiteDialogIntent = "site" | "pool"

export function AddChannelProvider({ children }: { children: ReactNode }) {
  const [open, setOpen] = useState(false)
  const [mounted, setMounted] = useState(false)
  const [editing, setEditing] = useState<Channel | null>(null)

  const openAdd = useCallback(() => {
    setEditing(null)
    setMounted(true)
    setOpen(true)
  }, [])
  const openEdit = useCallback((c: Channel) => {
    setEditing(c)
    setMounted(true)
    setOpen(true)
  }, [])

  return (
    <AddChannelContext.Provider value={{ openAdd, openEdit }}>
      {children}
      {mounted ? (
        <Suspense fallback={null}>
          <ChannelFormDialog
            open={open}
            onOpenChange={(v) => {
              setOpen(v)
              if (!v) setEditing(null)
            }}
            channel={editing}
          />
        </Suspense>
      ) : null}
    </AddChannelContext.Provider>
  )
}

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
