"use client"

import { useCallback, useEffect, useRef, useState } from "react"
import { toast } from "sonner"
import { formatShanghaiTime } from "@/lib/date"

export interface UseManualRefreshOptions {
  /** 本页局部刷新回调；严禁在内部隐式绑定全局刷新上下文。 */
  onRefresh: () => void | Promise<unknown>
  /** 外部查询的加载态，与内部刷新态合并返回。 */
  loading?: boolean
  /** 刷新成功提示文案前缀（启用 toastOnSuccess 时附带上海时间戳）。 */
  successMessage?: string
  /** 是否在成功时弹出带时间戳的 toast；传入 successMessage 时默认 true，否则默认 false。 */
  toastOnSuccess?: boolean
  /** 异常兜底提示文案。 */
  errorMessage?: string
  /** 连续点击节流间隔（毫秒），默认 250ms。 */
  debounceMs?: number
}

export interface UseManualRefreshResult {
  refreshing: boolean
  triggerRefresh: () => Promise<void>
}

/**
 * 页面局部手动刷新防抖 Hook：提供并发互斥、防连点节流、统一错误提示与可选时间戳 toast。
 */
export function useManualRefresh({
  onRefresh,
  loading = false,
  successMessage,
  toastOnSuccess,
  errorMessage = "刷新失败",
  debounceMs = 250,
}: UseManualRefreshOptions): UseManualRefreshResult {
  const [pending, setPending] = useState(false)
  const mountedRef = useRef(true)
  const inFlightRef = useRef(false)
  const lastTriggeredAtRef = useRef(0)
  const onRefreshRef = useRef(onRefresh)
  onRefreshRef.current = onRefresh

  useEffect(() => {
    mountedRef.current = true
    return () => {
      mountedRef.current = false
    }
  }, [])

  const shouldToastSuccess = toastOnSuccess ?? Boolean(successMessage)

  const triggerRefresh = useCallback(async () => {
    const now = Date.now()
    if (inFlightRef.current || loading) return
    if (debounceMs > 0 && now - lastTriggeredAtRef.current < debounceMs) return

    lastTriggeredAtRef.current = now
    inFlightRef.current = true
    if (mountedRef.current) setPending(true)

    try {
      await onRefreshRef.current()
      if (shouldToastSuccess) {
        const label = successMessage?.trim() || "已刷新"
        toast.success(`${label} · ${formatShanghaiTime()}`)
      }
    } catch (err) {
      toast.error(err instanceof Error ? err.message : errorMessage)
    } finally {
      inFlightRef.current = false
      if (mountedRef.current) setPending(false)
    }
  }, [debounceMs, errorMessage, loading, shouldToastSuccess, successMessage])

  return {
    refreshing: pending || loading,
    triggerRefresh,
  }
}
