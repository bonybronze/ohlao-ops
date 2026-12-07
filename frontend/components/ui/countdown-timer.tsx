"use client"

import { useEffect, useRef, useState } from "react"

/**
 * 独立秒级倒计时叶子组件：把 1s 定时器隔离在最小 <span> 内，
 * 避免父页面（图表、表格、数十张业务卡片）每秒全量重渲染。
 * 页面切到后台（document.hidden）时自动暂停，回前台后恢复。
 */
export function AutoRefreshCountdown({
  intervalSeconds,
  onTrigger,
  resetKey = 0,
  suffix = " 秒自动刷新",
  className,
}: {
  intervalSeconds: number
  onTrigger: () => void
  resetKey?: number | string
  suffix?: string
  className?: string
}) {
  const safeInterval = Math.max(1, Math.floor(intervalSeconds))
  const [remaining, setRemaining] = useState(safeInterval)
  const remainingRef = useRef(safeInterval)
  const triggerRef = useRef(onTrigger)
  triggerRef.current = onTrigger

  useEffect(() => {
    remainingRef.current = safeInterval
    setRemaining(safeInterval)
  }, [safeInterval, resetKey])

  useEffect(() => {
    if (intervalSeconds <= 0) return
    const id = window.setInterval(() => {
      if (typeof document !== "undefined" && document.hidden) return
      if (remainingRef.current <= 1) {
        remainingRef.current = safeInterval
        setRemaining(safeInterval)
        triggerRef.current()
      } else {
        remainingRef.current -= 1
        setRemaining(remainingRef.current)
      }
    }, 1000)
    return () => window.clearInterval(id)
  }, [intervalSeconds, safeInterval, resetKey])

  if (intervalSeconds <= 0) return null
  return <span className={className}>{`${remaining}${suffix}`}</span>
}

/**
 * 目标时间戳倒计时叶子组件：当 targetMs 为 null（例如手动模式）时不启动任何定时器。
 */
export function TargetCountdown({
  targetMs,
  idleLabel = "",
  suffix = "s",
  className,
}: {
  targetMs: number | null
  idleLabel?: string
  suffix?: string
  className?: string
}) {
  const compute = (target: number | null) =>
    target == null ? null : Math.max(0, Math.ceil((target - Date.now()) / 1000))

  const [seconds, setSeconds] = useState<number | null>(() => compute(targetMs))

  useEffect(() => {
    setSeconds(compute(targetMs))
    if (targetMs == null) return
    const id = window.setInterval(() => {
      if (typeof document !== "undefined" && document.hidden) return
      setSeconds(compute(targetMs))
    }, 1000)
    return () => window.clearInterval(id)
  }, [targetMs])

  if (targetMs == null) {
    return idleLabel ? <span className={className}>{idleLabel}</span> : null
  }
  return <span className={className}>{`${seconds ?? 0}${suffix}`}</span>
}
