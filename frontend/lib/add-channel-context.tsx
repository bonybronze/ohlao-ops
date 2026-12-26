import { createContext, useContext } from "react"
import type { Channel } from "@/lib/api-types"

/**
 * AddChannelContext 让渠道列表等入口触发"新建/编辑渠道"对话框，
 * 实际 Dialog Provider 在 app/providers/global-dialogs-provider.tsx 中挂载。
 */
export interface AddChannelContextValue {
  openAdd: () => void
  openEdit: (channel: Channel) => void
}

export const AddChannelContext = createContext<AddChannelContextValue | null>(null)

export function useAddChannel(): AddChannelContextValue {
  const ctx = useContext(AddChannelContext)
  if (!ctx) {
    throw new Error("useAddChannel must be used inside AddChannelProvider")
  }
  return ctx
}
