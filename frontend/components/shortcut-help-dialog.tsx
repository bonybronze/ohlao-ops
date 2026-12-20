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
      title: "全局指令与快速搜索",
      items: [
        { keys: [mod, "K"], label: "命令面板（上下文 + 意图直达）", description: "执行当前页操作、按意图跳转（止损/低价/排障）或直达渠道" },
        { keys: ["/"], label: "一键聚焦当前页搜索框", description: "在密钥池、智能调控、毛利排行等列表页直接开搜" },
        { keys: ["R"], label: "刷新当前视图数据", description: "即时重拉当前页最新快照（不拦截浏览器强刷）" },
        { keys: [mod, "B"], label: "折叠 / 展开侧边栏", description: "切换桌面端侧栏与图标紧凑模式，偏好自动记忆" },
        { keys: ["?"], label: "键盘快捷键速查", description: "打开或关闭本快捷键帮助面板" },
      ],
    },
    {
      title: "弦键极速跳转（先按 G，再按次键）",
      items: [
        { keys: ["G", "H"], label: "前往工作台首页", description: "查看全局余额、官方状态与待办态势" },
        { keys: ["G", "A"], label: "前往智能调控", description: "处理止损待办、体检矩阵与一键回滚" },
        { keys: ["G", "K"], label: "前往全网密钥池", description: "盘点跨渠道密钥、失效清理与低价预备池" },
        { keys: ["G", "M"], label: "前往上游模型广场", description: "对照上游标准价与官价、跟踪 72h 异动与低价机会" },
        { keys: ["G", "C"], label: "前往渠道列表", description: "管理上游渠道同步、倍率与余额" },
        { keys: ["G", "P"], label: "前往倍率守卫", description: "核对上下游倍率倒挂、守卫暂停与人工豁免" },
        { keys: ["G", "D"], label: "前往分组运营", description: "按分组管理账号启停、顺位锁定与倍率守卫" },
        { keys: ["G", "L"], label: "前往经营账本", description: "核对冻结日结、充值台账与月度毛利" },
        { keys: ["G", "R"], label: "前往运行总览", description: "查看实时流量、并发与延迟水位" },
        { keys: ["G", "S"], label: "前往状态监控", description: "官方状态对照与分组实时心电图" },
        { keys: ["G", ","], label: "前往系统设置", description: "全局运行、告警、代理池与备份恢复" },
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
      if (event.isComposing || event.keyCode === 229) return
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
                      <p className="text-[0.8125rem] font-medium text-foreground">{item.label}</p>
                      <p className="truncate text-xs text-muted-foreground">{item.description}</p>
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
