"use client"

import { useCallback, useEffect, useRef, useState } from "react"

export interface UseAutoRefreshIntervalOptions {
  /** 是否开启自动轮询（例如当前页受控开关或权限满足）。 */
  enabled?: boolean
  /** 轮询间隔毫秒数；<= 0 时暂停定时器并清空倒计时目标时间。 */
  intervalMs: number
  /** 到达间隔且页面可见时触发的刷新回调。 */
  onTick: () => void | Promise<unknown>
}

export interface UseAutoRefreshIntervalResult {
  /** 下次计划自动刷新的时间戳（毫秒），暂停时为 null。 */
  nextRefreshAt: number | null
  /** 重置下一次倒计时基准时间（例如手动点击刷新后重置周期）。 */
  resetTimer: (nextIntervalMs?: number) => void
}

/**
 * 页面级可配置自动轮询 Hook：统一处理标签页后台静默跳过、卸载清理定时器与倒计时目标时间同步。
 */
export function useAutoRefreshInterval({
  enabled = true,
  intervalMs,
  onTick,
}: UseAutoRefreshIntervalOptions): UseAutoRefreshIntervalResult {
  const [nextRefreshAt, setNextRefreshAt] = useState<number | null>(() =>
    enabled && intervalMs > 0 ? Date.now() + intervalMs : null,
  )
  const onTickRef = useRef(onTick)
  onTickRef.current = onTick

  const resetTimer = useCallback(
    (overrideIntervalMs?: number) => {
      const targetMs = overrideIntervalMs ?? intervalMs
      setNextRefreshAt(enabled && targetMs > 0 ? Date.now() + targetMs : null)
    },
    [enabled, intervalMs],
  )

  useEffect(() => {
    setNextRefreshAt(enabled && intervalMs > 0 ? Date.now() + intervalMs : null)
  }, [enabled, intervalMs])

  useEffect(() => {
    if (!enabled || intervalMs <= 0) return
    const id = window.setInterval(() => {
      if (typeof document !== "undefined" && document.hidden) return
      void onTickRef.current()
      setNextRefreshAt(Date.now() + intervalMs)
    }, intervalMs)
    return () => window.clearInterval(id)
  }, [enabled, intervalMs])

  return {
    nextRefreshAt,
    resetTimer,
  }
}
