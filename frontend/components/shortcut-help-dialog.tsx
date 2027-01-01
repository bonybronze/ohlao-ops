import { useEffect, useState } from "react"
import { Keyboard } from "lucide-react"
import {
  Dialog,
  DialogBody,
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
      title: "全局指令与快速操作",
      items: [
        { keys: [mod, "K"], label: "命令面板", description: "意图直达、页内操作或切渠道" },
        { keys: ["/"], label: "聚焦搜索框", description: "直达当前列表搜索" },
        { keys: ["R"], label: "刷新视图", description: "重拉当前页最新快照" },
        { keys: [mod, "Z"], label: "撤销操作", description: "回滚最近一次可撤销变更" },
        { keys: [mod, "B"], label: "折叠侧边栏", description: "切换完整 / 图标模式" },
        { keys: ["?"], label: "快捷键速查", description: "打开或关闭本面板" },
      ],
    },
    {
      title: "弦键跳转（先按 G 再按次键）",
      items: [
        { keys: ["G", "H"], label: "工作台", description: "全局余额与待办态势" },
        { keys: ["G", "A"], label: "智能调控", description: "止损待办与体检矩阵" },
        { keys: ["G", "K"], label: "全网密钥池", description: "跨渠道密钥与预备池" },
        { keys: ["G", "M"], label: "模型广场", description: "比价与 72h 异动" },
        { keys: ["G", "C"], label: "渠道列表", description: "渠道同步、倍率与余额" },
        { keys: ["G", "P"], label: "倍率守卫", description: "倒挂暂停与豁免对照" },
        { keys: ["G", "D"], label: "分组运营", description: "分组账号与顺位锁定" },
        { keys: ["G", "B"], label: "经营总览", description: "消耗毛利与现金流双轨" },
        { keys: ["G", "L"], label: "财务核账", description: "冻结日结与充值台账" },
        { keys: ["G", "X"], label: "安全防护", description: "威胁雷达与白名单" },
        { keys: ["G", "R"], label: "运行与异常", description: "实时水位与错误热态" },
        { keys: ["G", "S"], label: "状态监控", description: "官方对照与心电图" },
        { keys: ["G", ","], label: "系统设置", description: "调度、告警与备份" },
      ],
    },
    {
      title: "表单、抽屉与列表",
      items: [
        { keys: [mod, "S"], label: "保存设置", description: "系统设置页即时写入" },
        { keys: ["[", "]"], label: "抽屉翻页", description: "详情抽屉切换上 / 下一条" },
        { keys: ["←", "→"], label: "切换分段", description: "分段控件与页签方向漫游" },
        { keys: ["Esc"], label: "关闭 / 清空", description: "关闭浮层、清空搜索或选中" },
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
      <DialogContent
        placement="top"
        stickyLayout
        className="top-[13vh] translate-y-0 max-h-[80dvh] sm:top-[13vh] sm:max-h-[80dvh] sm:max-w-2xl"
        aria-label="键盘快捷键速查"
      >
        <DialogHeader className="shrink-0 border-b border-border/70 px-4 py-3.5 sm:px-6">
          <DialogTitle className="flex items-center gap-2 text-base">
            <Keyboard className="size-4 text-brand" aria-hidden="true" />
            <span>键盘快捷键速查</span>
          </DialogTitle>
          <DialogDescription className="sr-only">键盘快捷键列表。</DialogDescription>
        </DialogHeader>

        <DialogBody className="space-y-3.5">
          {shortcutGroups.map((group) => (
            <div key={group.title} className="space-y-1.5">
              <p className="text-xs font-medium text-muted-foreground">{group.title}</p>
              <div className="grid grid-cols-1 gap-1.5 sm:grid-cols-2">
                {group.items.map((item) => (
                  <div
                    key={item.label}
                    className="flex items-center justify-between gap-2 ops-radius border border-border/70 bg-muted/15 px-2.5 py-2"
                  >
                    <div className="min-w-0">
                      <p className="truncate text-[0.8125rem] font-medium text-foreground">{item.label}</p>
                      <p className="truncate text-xs text-muted-foreground">{item.description}</p>
                    </div>
                    <div className="flex shrink-0 items-center gap-1">
                      {item.keys.map((keyLabel) => (
                        <kbd
                          key={keyLabel}
                          className="inline-flex h-5.5 min-w-5.5 items-center justify-center rounded-[max(0px,calc(var(--ui-radius)-4px))] border border-border bg-background px-1.5 font-mono ops-text-2xs font-medium text-foreground shadow-2xs"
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
        </DialogBody>
      </DialogContent>
    </Dialog>
  )
}
