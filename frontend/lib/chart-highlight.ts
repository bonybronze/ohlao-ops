import { useSyncExternalStore } from "react"

/** 跨图联动高亮：同一实体名（如渠道名）在排行条/表格/占比间同步高亮。 */
let highlighted: string | null = null
const listeners = new Set<() => void>()

export function setChartHighlight(name: string | null) {
  if (highlighted === name) return
  highlighted = name
  listeners.forEach((fn) => fn())
}

export function useChartHighlight(): string | null {
  return useSyncExternalStore(
    (fn) => {
      listeners.add(fn)
      return () => listeners.delete(fn)
    },
    () => highlighted,
    () => null,
  )
}
