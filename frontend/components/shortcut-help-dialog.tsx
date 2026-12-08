import { useEffect, useState } from "react"
import { Keyboard } from "lucide-react"
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog"

export const OPEN_SHORTCUT_HELP_EVENT = "ohlao-ops:open-shortcut-help"

export function openShortcutHelp() {
  if (typeof window !== "undefined") {
    window.dispatchEvent(new CustomEvent(OPEN_SHORTCUT_HELP_EVENT))
  }
}

interface ShortcutRow {
  keys: string[]
  label: string
  description: string
}

function buildShortcutGroups(isMac: boolean): Array<{ title: string; items: ShortcutRow[] }> {
  const mod = isMac ? "⌘" : "Ctrl"
  return [
    {
      title: "全局导航与面板",
      items: [
        { keys: [mod, "K"], label: "快速跳转与命令面板", description: "跨页面（智能调控/密钥池/状态监控）、渠道与主题快捷切换" },
        { keys: [mod, "B"], label: "折叠 / 展开侧边栏", description: "切换桌面端侧栏与图标紧凑模式，偏好自动记忆" },
        { keys: ["?"], label: "键盘快捷键速查", description: "打开当前工作台快捷键帮助弹窗" },
      ],
    },
    {
      title: "配置保存与列表交互",
      items: [
        { keys: [mod, "S"], label: "保存当前设置修改", description: "在系统设置页直接写入修改，随后可点击「应用」热生效" },
        { keys: ["←", "→"], label: "切换分段筛选与标签页", description: "在分段控件或 Tabs 上按方向键漫游切换" },
        { keys: ["Home", "End"], label: "跳到首项 / 末项", description: "快速移动分段筛选或标签焦点" },
        { keys: ["Esc"], label: "关闭浮层 / 清空输入或选中", description: "依次关闭面板、清空搜索词或取消表格批量勾选" },
      ],
    },
  ]
}

function isEditableTarget(target: EventTarget | null): boolean {
  if (!(target instanceof HTMLElement)) return false
  if (target.isContentEditable) return true
  const tag = target.tagName
  return tag === "INPUT" || tag === "TEXTAREA" || tag === "SELECT"
}

export function ShortcutHelpDialog() {
  const [open, setOpen] = useState(false)
  const isMac = typeof navigator !== "undefined" && /Mac|iPhone|iPad|iPod/i.test(navigator.platform || navigator.userAgent || "")
  const shortcutGroups = buildShortcutGroups(isMac)

  useEffect(() => {
    function handleKeyDown(event: KeyboardEvent) {
      if (event.metaKey || event.ctrlKey || event.altKey) return
      if (event.key !== "?") return
      if (isEditableTarget(event.target)) return
      event.preventDefault()
      setOpen((prev) => !prev)
    }

    function handleOpenEvent() {
      setOpen(true)
    }

    window.addEventListener("keydown", handleKeyDown)
    window.addEventListener(OPEN_SHORTCUT_HELP_EVENT, handleOpenEvent)
    return () => {
      window.removeEventListener("keydown", handleKeyDown)
      window.removeEventListener(OPEN_SHORTCUT_HELP_EVENT, handleOpenEvent)
    }
  }, [])

  return (
    <Dialog open={open} onOpenChange={setOpen}>
      <DialogContent className="sm:max-w-lg" aria-label="键盘快捷键速查">
        <DialogHeader>
          <DialogTitle className="flex items-center gap-2 text-base">
            <Keyboard className="size-4 text-brand" aria-hidden="true" />
            <span>键盘快捷键速查</span>
          </DialogTitle>
          <DialogDescription>
            使用键盘快捷键快速导航、切换视图与高效操作列表。
          </DialogDescription>
        </DialogHeader>

        <div className="space-y-4">
          {shortcutGroups.map((group) => (
            <div key={group.title} className="space-y-2">
              <p className="text-xs font-medium text-muted-foreground">{group.title}</p>
              <div className="divide-y divide-border/70 rounded-[var(--ui-radius)] border border-border/70 bg-muted/15">
                {group.items.map((item) => (
                  <div
                    key={item.label}
                    className="flex items-center justify-between gap-3 px-3 py-2.5"
                  >
                    <div className="min-w-0">
                      <p className="text-xs font-medium text-foreground">{item.label}</p>
                      <p className="truncate text-[0.75rem] text-muted-foreground">{item.description}</p>
                    </div>
                    <div className="flex shrink-0 items-center gap-1">
                      {item.keys.map((keyLabel) => (
                        <kbd
                          key={keyLabel}
                          className="inline-flex h-6 min-w-6 items-center justify-center rounded-[max(0px,calc(var(--ui-radius)-4px))] border border-border bg-background px-1.5 font-mono text-[0.6875rem] font-medium text-foreground shadow-2xs"
                        >
                          {keyLabel}
                        </kbd>
                      ))}
                    </div>
                  </div>
                ))}
              </div>
            </div>
          ))}
        </div>
      </DialogContent>
    </Dialog>
  )
}
