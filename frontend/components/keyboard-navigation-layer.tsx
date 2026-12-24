import { useEffect, useRef, useState } from "react"
import { useNavigate } from "react-router-dom"
import { toast } from "sonner"
import { isUndoHotkeyEvent } from "@ai-design-system/effects"
import { useTriggerRefresh } from "@/lib/refresh-context"
import { triggerLatestUndo } from "@/lib/undo-stack"
import { runViewTransition } from "@/lib/view-transition"

interface ChordRoute {
  key: string
  display: string
  label: string
  path: string
}

export const CHORD_NAV_ROUTES: readonly ChordRoute[] = [
  { key: "h", display: "H", label: "工作台", path: "/" },
  { key: "a", display: "A", label: "智能调控", path: "/autopilot" },
  { key: "k", display: "K", label: "密钥池", path: "/channels/key-hub" },
  { key: "m", display: "M", label: "模型广场", path: "/channels/models" },
  { key: "c", display: "C", label: "渠道列表", path: "/channels" },
  { key: "p", display: "P", label: "倍率守卫", path: "/scheduler?tab=rates" },
  { key: "d", display: "D", label: "分组运营", path: "/scheduler" },
  { key: "b", display: "B", label: "经营分析", path: "/analysis" },
  { key: "l", display: "L", label: "经营账本", path: "/ledger" },
  { key: "x", display: "X", label: "安全防护", path: "/security" },
  { key: "r", display: "R", label: "运行总览", path: "/runtime" },
  { key: "s", display: "S", label: "状态监控", path: "/status" },
  { key: ",", display: ",", label: "系统设置", path: "/settings" },
]

function isEditableElement(target: EventTarget | null): boolean {
  if (!(target instanceof HTMLElement)) return false
  if (target.isContentEditable) return true
  const tag = target.tagName
  return tag === "INPUT" || tag === "TEXTAREA" || tag === "SELECT"
}

function hasOpenModal(): boolean {
  if (typeof document === "undefined") return false
  return Boolean(document.querySelector('[role="dialog"], [role="alertdialog"]'))
}

function focusPrimarySearchInput(): boolean {
  if (typeof document === "undefined") return false
  const inputs = Array.from(
    document.querySelectorAll<HTMLInputElement>('input[data-ops-search-input="true"]:not(:disabled)'),
  )
  const visible = inputs.find((el) => {
    const rect = el.getBoundingClientRect()
    return rect.width > 0 && rect.height > 0
  }) ?? inputs[0]
  if (!visible) return false
  visible.focus()
  visible.select?.()
  return true
}

/**
 * 全站键盘优先导航层：
 * - `/` 一键聚焦当前页主搜索框
 * - `G` + 字母键 850ms 弦键直达核心工作台（附轻量底部按键提示）
 * - `R` 触发当前视图即时刷新（带节流，不拦截浏览器 Ctrl/Cmd+R）
 */
export function KeyboardNavigationLayer() {
  const navigate = useNavigate()
  const triggerRefresh = useTriggerRefresh()
  const [chordActive, setChordActive] = useState(false)
  const chordTimerRef = useRef<number | null>(null)
  const lastRefreshAtRef = useRef(0)

  useEffect(() => {
    const clearChord = () => {
      if (chordTimerRef.current !== null) {
        window.clearTimeout(chordTimerRef.current)
        chordTimerRef.current = null
      }
      setChordActive(false)
    }

    function handleKeyDown(event: KeyboardEvent) {
      if (isUndoHotkeyEvent(event)) {
        if (!hasOpenModal() && triggerLatestUndo()) {
          event.preventDefault()
        }
        return
      }
      if (event.metaKey || event.ctrlKey || event.altKey) return
      if (event.isComposing || event.keyCode === 229) return
      if (isEditableElement(event.target)) return
      if (hasOpenModal()) {
        if (chordTimerRef.current !== null) clearChord()
        return
      }

      const lower = event.key.toLowerCase()

      if (chordTimerRef.current !== null) {
        if (event.key === "Escape") {
          event.preventDefault()
          clearChord()
          return
        }
        const matched = CHORD_NAV_ROUTES.find((item) => item.key === lower)
        clearChord()
        if (matched) {
          event.preventDefault()
          runViewTransition(() => navigate(matched.path), { focusSelector: "#workspace-content" })
        }
        return
      }

      if (event.key === "/") {
        if (focusPrimarySearchInput()) {
          event.preventDefault()
        }
        return
      }

      if (lower === "g" && !event.shiftKey) {
        event.preventDefault()
        setChordActive(true)
        chordTimerRef.current = window.setTimeout(() => {
          chordTimerRef.current = null
          setChordActive(false)
        }, 1200)
        return
      }

      if (lower === "r" && !event.shiftKey) {
        const now = Date.now()
        if (now - lastRefreshAtRef.current < 1500) return
        lastRefreshAtRef.current = now
        event.preventDefault()
        triggerRefresh()
        toast.info("正在刷新当前视图数据…", { duration: 1600 })
      }
    }

    window.addEventListener("keydown", handleKeyDown)
    return () => {
      window.removeEventListener("keydown", handleKeyDown)
      clearChord()
    }
  }, [navigate, triggerRefresh])

  if (!chordActive) return null

  return (
    <div
      role="status"
      aria-live="polite"
      aria-label="快捷导航弦键提示"
      className="ops-surface fixed bottom-4 left-1/2 z-40 flex -translate-x-1/2 flex-wrap items-center gap-2 ops-panel-radius border border-brand/35 bg-card/95 px-3.5 py-2 text-xs shadow-lg backdrop-blur-xs animate-in fade-in-0 slide-in-from-bottom-2 duration-[var(--ops-dur-fast)]"
    >
      <span className="font-medium text-brand">前往</span>
      <span className="h-3.5 w-px bg-border" aria-hidden="true" />
      {CHORD_NAV_ROUTES.map((item) => (
        <span key={item.key} className="inline-flex items-center gap-1 text-muted-foreground">
          <kbd className="inline-flex h-5 min-w-5 items-center justify-center rounded border border-border bg-muted px-1 font-mono text-[0.6875rem] font-semibold text-foreground">
            {item.display}
          </kbd>
          <span>{item.label}</span>
        </span>
      ))}
    </div>
  )
}
