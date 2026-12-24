import { useCallback, useEffect, useRef, useState } from "react"

/**
 * 表格列宽拖拽 + localStorage 记忆。
 * 用法：const { widths, startResize } = useColumnWidths("today-channels", { name: 220, ... })
 * 表头渲染 <colgroup> + 每列右缘拖拽柄 onPointerDown={(e)=>startResize("name", e)}，双击重置。
 */
export function useColumnWidths<K extends string>(tableId: string, defaults: Record<K, number>) {
  const storageKey = `ohlao-ops:col-widths:${tableId}`
  const [widths, setWidths] = useState<Record<K, number>>(defaults)
  const defaultsRef = useRef(defaults)

  useEffect(() => {
    try {
      const raw = localStorage.getItem(storageKey)
      if (raw) {
        const saved = JSON.parse(raw) as Partial<Record<K, number>>
        setWidths({ ...defaultsRef.current, ...saved })
      }
    } catch {
      /* 忽略损坏的记忆 */
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [storageKey])

  const persist = useCallback(
    (next: Record<K, number>) => {
      try {
        localStorage.setItem(storageKey, JSON.stringify(next))
      } catch {
        /* 存储不可用时静默 */
      }
    },
    [storageKey],
  )

  const startResize = useCallback(
    (key: K, event: React.PointerEvent) => {
      event.preventDefault()
      event.stopPropagation()
      const startX = event.clientX
      const startWidth = widths[key]
      const onMove = (moveEvent: PointerEvent) => {
        const next = Math.min(560, Math.max(64, Math.round(startWidth + moveEvent.clientX - startX)))
        setWidths((prev) => ({ ...prev, [key]: next }))
      }
      const onUp = () => {
        window.removeEventListener("pointermove", onMove)
        window.removeEventListener("pointerup", onUp)
        setWidths((prev) => {
          persist(prev)
          return prev
        })
      }
      window.addEventListener("pointermove", onMove)
      window.addEventListener("pointerup", onUp)
    },
    [widths, persist],
  )

  const resetWidths = useCallback(() => {
    setWidths(defaultsRef.current)
    try {
      localStorage.removeItem(storageKey)
    } catch {
      /* ignore */
    }
  }, [storageKey])

  return { widths, startResize, resetWidths }
}
