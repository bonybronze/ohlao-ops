"use client"

import { createContext, lazy, Suspense, useCallback, useContext, useState, type ReactNode } from "react"
import type { Channel } from "@/lib/api-types"

const ChannelFormDialog = lazy(() =>
  import("@/components/monitor/channel-form-dialog").then((m) => ({
    default: m.ChannelFormDialog,
  })),
)

/**
 * AddChannelContext 让渠道列表等入口触发"新建渠道"对话框，
 * Dialog 本身只挂载一次，挂在 AppShell 顶层，且仅在首次打开后按需加载。
 */
interface AddChannelContextValue {
  openAdd: () => void
  openEdit: (channel: Channel) => void
}

const AddChannelContext = createContext<AddChannelContextValue | null>(null)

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

export function useAddChannel(): AddChannelContextValue {
  const ctx = useContext(AddChannelContext)
  if (!ctx) {
    throw new Error("useAddChannel must be used inside AddChannelProvider")
  }
  return ctx
}
