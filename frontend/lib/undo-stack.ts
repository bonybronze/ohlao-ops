import type { CSSProperties } from "react"
import { toast } from "sonner"

interface UndoEntry {
  id: number
  label: string
  expiresAt: number
  undo: () => void | Promise<void>
}

let nextUndoID = 1
const undoStack: UndoEntry[] = []

function pruneExpired(now = Date.now()) {
  for (let i = undoStack.length - 1; i >= 0; i -= 1) {
    if (undoStack[i].expiresAt <= now) {
      undoStack.splice(i, 1)
    }
  }
}

export function registerUndoAction(
  label: string,
  undo: () => void | Promise<void>,
  ttlMs = 6000,
): () => void {
  const now = Date.now()
  pruneExpired(now)
  const id = nextUndoID++
  undoStack.push({ id, label, expiresAt: now + ttlMs, undo })
  if (undoStack.length > 10) {
    undoStack.shift()
  }
  return () => {
    const idx = undoStack.findIndex((item) => item.id === id)
    if (idx >= 0) {
      undoStack.splice(idx, 1)
    }
  }
}

export function triggerLatestUndo(): boolean {
  pruneExpired()
  const entry = undoStack.pop()
  if (!entry) return false
  void entry.undo()
  return true
}

export function clearUndoStackForTest() {
  undoStack.length = 0
}

export function toastWithUndo(
  message: string,
  options: {
    label?: string
    duration?: number
    undo: () => void | Promise<void>
  },
) {
  const duration = options.duration ?? 5500
  let consumed = false
  let unregister: () => void = () => {}

  const runOnce = () => {
    if (consumed) return
    consumed = true
    unregister()
    void options.undo()
  }

  unregister = registerUndoAction(message, runOnce, duration + 500)

  return toast.success(message, {
    duration,
    className: "ops-undo-toast",
    style: { "--ops-undo-dur": `${duration}ms` } as CSSProperties,
    action: {
      label: options.label ?? "撤销 (⌘Z)",
      onClick: runOnce,
    },
    onDismiss: () => unregister(),
    onAutoClose: () => unregister(),
  })
}

/**
 * 删除撤销（延迟执行）：确认后不立即调删除接口，6 秒窗口内点撤销/⌘Z 取消，
 * 窗口过后才真正执行。无需后端恢复接口，撤销即未删。
 */
export function deferredDelete(options: {
  label: string
  execute: () => Promise<void>
  onDone?: () => void
  onUndo?: () => void
  onError?: (error: unknown) => void
  duration?: number
}) {
  const duration = options.duration ?? 6000
  let cancelled = false
  let executed = false
  const timer = setTimeout(() => {
    if (cancelled || executed) return
    executed = true
    options
      .execute()
      .then(() => {
        toast.success(options.label)
        options.onDone?.()
      })
      .catch((error) => {
        if (options.onError) options.onError(error)
        else toast.error(error instanceof Error ? error.message : "删除失败")
      })
  }, duration)
  toastWithUndo(`${options.label}（${Math.round(duration / 1000)} 秒后生效）`, {
    duration,
    undo: () => {
      cancelled = true
      clearTimeout(timer)
      options.onUndo?.()
      toast.success("已撤销删除")
    },
  })
}
