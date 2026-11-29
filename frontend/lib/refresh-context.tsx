"use client"

import {
  createContext,
  useContext,
  useState,
  useCallback,
  useEffect,
  useRef,
  type ReactNode,
} from "react"

interface RefreshContextValue {
  tick: number
  bump: () => void
}

const RefreshContext = createContext<RefreshContextValue>({
  tick: 0,
  bump: () => {},
})

/** 全局后台轮询周期；后端 cron 是分钟级，这里 30s 已足够"显得活着"。 */
const POLL_INTERVAL_MS = 30_000
/** 窗口聚焦/切回标签页时的最小刷新间隔，避免切屏引发全页请求风暴。 */
const FOCUS_REFRESH_MIN_GAP_MS = 15_000

export function RefreshProvider({ children }: { children: ReactNode }) {
  const [tick, setTick] = useState(0)
  const lastRefreshAtRef = useRef(0)
  const bump = useCallback(() => {
    lastRefreshAtRef.current = Date.now()
    setTick((t) => t + 1)
  }, [])

  // 30 秒静默 polling。页面在后台标签时（document.hidden）不轮询，避免后台浪费请求。
  useEffect(() => {
    const id = setInterval(() => {
      if (typeof document !== "undefined" && document.hidden) return
      lastRefreshAtRef.current = Date.now()
      setTick((t) => t + 1)
    }, POLL_INTERVAL_MS)
    return () => clearInterval(id)
  }, [])

  useEffect(() => {
    if (typeof document === "undefined") return
    const refreshWhenVisible = () => {
      if (document.hidden) return
      const now = Date.now()
      if (now - lastRefreshAtRef.current < FOCUS_REFRESH_MIN_GAP_MS) return
      lastRefreshAtRef.current = now
      setTick((t) => t + 1)
    }
    document.addEventListener("visibilitychange", refreshWhenVisible)
    window.addEventListener("focus", refreshWhenVisible)
    return () => {
      document.removeEventListener("visibilitychange", refreshWhenVisible)
      window.removeEventListener("focus", refreshWhenVisible)
    }
  }, [])

  return (
    <RefreshContext.Provider value={{ tick, bump }}>
      {children}
    </RefreshContext.Provider>
  )
}

/** useRefreshTick 在 tick 变化时让组件重新拉数据。 */
export function useRefreshTick() {
  return useContext(RefreshContext).tick
}

/** useTriggerRefresh 返回手动 bump 的方法，比如点头部的"刷新"按钮。 */
export function useTriggerRefresh() {
  return useContext(RefreshContext).bump
}
