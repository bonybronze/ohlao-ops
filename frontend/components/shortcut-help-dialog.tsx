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

const SHORTCUT_GROUPS: Array<{ title: string; items: ShortcutRow[] }> = [
  {
    title: "全局导航与面板",
    items: [
      { keys: ["Ctrl / ⌘", "K"], label: "快速跳转与命令面板", description: "跨页面、渠道与主题快捷切换" },
      { keys: ["Ctrl / ⌘", "B"], label: "折叠 / 展开侧边栏", description: "切换桌面端侧栏与图标紧凑模式" },
      { keys: ["?"], label: "键盘快捷键速查", description: "打开当前工作台快捷键帮助弹窗" },
    ],
  },
  {
    title: "列表、筛选与弹层交互",
    items: [
      { keys: ["←", "→"], label: "切换分段筛选与标签页", description: "在分段控件或 Tabs 上按方向键漫游切换" },
      { keys: ["Home", "End"], label: "跳到首项 / 末项", description: "快速移动分段筛选或标签焦点" },
      { keys: ["Esc"], label: "关闭浮层 / 清空输入或选中", description: "依次关闭面板、清空搜索词或取消表格批量勾选" },
    ],
  },
]

function isEditableTarget(target: EventTarget | null): boolean {
  if (!(target instanceof HTMLElement)) return false
  if (target.isContentEditable) return true
  const tag = target.tagName
  return tag === "INPUT" || tag === "TEXTAREA" || tag === "SELECT"
}

export function ShortcutHelpDialog() {
  const [open, setOpen] = useState(false)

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
          {SHORTCUT_GROUPS.map((group) => (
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
