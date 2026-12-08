import { useEffect, useSyncExternalStore } from "react"
import type { LucideIcon } from "lucide-react"

export interface PageContextCommand {
  id: string
  title: string
  subtitle?: string
  keywords: string
  icon: LucideIcon
  shortcut?: string[]
  action: () => void
}

const registry = new Map<string, PageContextCommand[]>()
const listeners = new Set<() => void>()
let cachedSnapshot: PageContextCommand[] = []

function rebuildSnapshot() {
  const next: PageContextCommand[] = []
  for (const list of registry.values()) {
    for (const item of list) {
      next.push(item)
    }
  }
  cachedSnapshot = next
  listeners.forEach((listener) => listener())
}

function subscribe(listener: () => void) {
  listeners.add(listener)
  return () => {
    listeners.delete(listener)
  }
}

function getSnapshot(): PageContextCommand[] {
  return cachedSnapshot
}

/**
 * 在当前页面向全局命令面板注册「上下文专属指令」，离开页面时自动清理。
 */
export function usePageCommands(scopeId: string, commands: PageContextCommand[]) {
  useEffect(() => {
    if (commands.length === 0) {
      registry.delete(scopeId)
    } else {
      registry.set(scopeId, commands)
    }
    rebuildSnapshot()
    return () => {
      registry.delete(scopeId)
      rebuildSnapshot()
    }
  }, [scopeId, commands])
}

/**
 * 供 CommandPalette 读取当前激活页面注册的上下文指令。
 */
export function useRegisteredPageCommands(): PageContextCommand[] {
  return useSyncExternalStore(subscribe, getSnapshot, getSnapshot)
}
