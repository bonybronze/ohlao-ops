import { createContext, useContext, useEffect, useMemo, useState, type Dispatch, type ReactNode, type SetStateAction } from "react"

export interface TopbarLiftedMeta {
  hasRefresh: boolean
  hasStatus: boolean
  hasActions: boolean
}

interface TopbarPageSlotContextValue {
  slotEl: HTMLDivElement | null
  setSlotEl: (el: HTMLDivElement | null) => void
  liftedMeta: TopbarLiftedMeta | null
  setLiftedMeta: Dispatch<SetStateAction<TopbarLiftedMeta | null>>
  pageHasRefresh: boolean
  setPageHasRefresh: Dispatch<SetStateAction<boolean>>
  isDesktop: boolean
}

const DESKTOP_LIFT_QUERY = "(min-width: 1024px)"

function readIsDesktop(): boolean {
  if (typeof window === "undefined" || typeof window.matchMedia !== "function") {
    return false
  }
  return window.matchMedia(DESKTOP_LIFT_QUERY).matches
}

const TopbarPageSlotContext = createContext<TopbarPageSlotContextValue | null>(null)

export function TopbarPageSlotProvider({ children }: { children: ReactNode }) {
  const [slotEl, setSlotEl] = useState<HTMLDivElement | null>(null)
  const [liftedMeta, setLiftedMeta] = useState<TopbarLiftedMeta | null>(null)
  const [pageHasRefresh, setPageHasRefresh] = useState<boolean>(false)
  const [isDesktop, setIsDesktop] = useState<boolean>(readIsDesktop)

  useEffect(() => {
    if (typeof window === "undefined" || typeof window.matchMedia !== "function") return
    const mq = window.matchMedia(DESKTOP_LIFT_QUERY)
    const sync = () => setIsDesktop(mq.matches)
    sync()
    if (typeof mq.addEventListener === "function") {
      mq.addEventListener("change", sync)
      return () => mq.removeEventListener("change", sync)
    }
    mq.addListener(sync)
    return () => mq.removeListener(sync)
  }, [])

  const value = useMemo<TopbarPageSlotContextValue>(
    () => ({ slotEl, setSlotEl, liftedMeta, setLiftedMeta, pageHasRefresh, setPageHasRefresh, isDesktop }),
    [slotEl, liftedMeta, pageHasRefresh, isDesktop],
  )

  return <TopbarPageSlotContext.Provider value={value}>{children}</TopbarPageSlotContext.Provider>
}

export function useTopbarPageSlot(): TopbarPageSlotContextValue | null {
  return useContext(TopbarPageSlotContext)
}
