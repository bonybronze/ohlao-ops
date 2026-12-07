"use client"

import {
  createContext,
  useContext,
  useState,
  useCallback,
  useEffect,
  useMemo,
  useRef,
  type ReactNode,
} from "react"

const RefreshTickContext = createContext<number>(0)
const ManualRefreshTickContext = createContext<number>(0)
const RefreshTriggerContext = createContext<() => void>(() => {})

/** 全局后台轮询周期；后端 cron 是分钟级，这里 30s 已足够"显得活着"。 */
const POLL_INTERVAL_MS = 30_000
/** 切回前台或窗口聚焦时的最小补偿阈值，避免短时间频繁切屏引发请求风暴。 */
const RESUME_REFRESH_MIN_GAP_MS = 5_000

function isDocumentVisible(): boolean {
  if (typeof document === "undefined") return true
  if (typeof document.visibilityState === "string") {
    return document.visibilityState !== "hidden"
  }
  return !document.hidden
}

export function RefreshProvider({
  children,
  autoRefresh = true,
}: {
  children: ReactNode
  autoRefresh?: boolean
}) {
  const [tick, setTick] = useState(0)
  const [manualTick, setManualTick] = useState(0)
  const lastRefreshAtRef = useRef<number | null>(null)
  const bump = useCallback(() => {
    lastRefreshAtRef.current = Date.now()
    setTick((t) => t + 1)
    setManualTick((m) => m + 1)
  }, [])

  // 30 秒静默 polling：标签页不可见（visibilityState === "hidden"）时真正暂停定时器，
  // 切回 "visible" 且距上次刷新已超周期或 >= 5000ms 时立即补偿一次 tick 并恢复调度。
  useEffect(() => {
    if (!autoRefresh) return
    if (lastRefreshAtRef.current === null) {
      lastRefreshAtRef.current = Date.now()
    }

    let intervalId: ReturnType<typeof setInterval> | null = null

    const clearPolling = () => {
      if (intervalId !== null) {
        clearInterval(intervalId)
        intervalId = null
      }
    }

    const triggerTick = (now = Date.now()) => {
      lastRefreshAtRef.current = now
      setTick((t) => t + 1)
    }

    const startPolling = () => {
      clearPolling()
      if (!isDocumentVisible()) return
      intervalId = setInterval(() => {
        if (!isDocumentVisible()) {
          clearPolling()
          return
        }
        triggerTick()
      }, POLL_INTERVAL_MS)
    }

    const syncVisibilityAndSchedule = () => {
      if (!isDocumentVisible()) {
        clearPolling()
        return
      }
      const now = Date.now()
      const lastAt = lastRefreshAtRef.current ?? now
      const elapsed = now - lastAt
      if (elapsed >= RESUME_REFRESH_MIN_GAP_MS || elapsed >= POLL_INTERVAL_MS) {
        triggerTick(now)
        startPolling()
        return
      }
      if (intervalId === null) {
        startPolling()
      }
    }

    startPolling()
    if (typeof document !== "undefined") {
      document.addEventListener("visibilitychange", syncVisibilityAndSchedule)
    }
    if (typeof window !== "undefined") {
      window.addEventListener("focus", syncVisibilityAndSchedule)
    }
    return () => {
      clearPolling()
      if (typeof document !== "undefined") {
        document.removeEventListener("visibilitychange", syncVisibilityAndSchedule)
      }
      if (typeof window !== "undefined") {
        window.removeEventListener("focus", syncVisibilityAndSchedule)
      }
    }
  }, [autoRefresh])

  return (
    <RefreshTriggerContext.Provider value={bump}>
      <ManualRefreshTickContext.Provider value={manualTick}>
        <RefreshTickContext.Provider value={tick}>
          {children}
        </RefreshTickContext.Provider>
      </ManualRefreshTickContext.Provider>
    </RefreshTriggerContext.Provider>
  )
}

/** useRefreshTick 在 tick 变化时让组件重新拉数据。 */
export function useRefreshTick() {
  return useContext(RefreshTickContext)
}

/** useManualRefreshTick 仅在用户主动触发全局刷新时递增，用于穿透 staleTimeMs 冷却。 */
export function useManualRefreshTick() {
  return useContext(ManualRefreshTickContext)
}

/** useTriggerRefresh 返回手动 bump 的方法，比如点头部的"刷新"按钮。 */
export function useTriggerRefresh() {
  return useContext(RefreshTriggerContext)
}
