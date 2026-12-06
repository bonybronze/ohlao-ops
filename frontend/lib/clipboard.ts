import { toast } from "sonner"

/**
 * 复制文本到剪贴板，优先使用异步 Clipboard API，受限环境下自动降级到隐藏 textarea。
 * 复制成功后自动弹出成功提示，失败时抛出错误。
 */
export async function copyText(text: string, label = "已复制"): Promise<void> {
  if (typeof navigator !== "undefined") {
    const writeClipboard = navigator.clipboard?.writeText?.bind(navigator.clipboard)
    if (writeClipboard) {
      try {
        await writeClipboard(text)
        toast.success(label)
        return
      } catch {
        // 浏览器权限受限或非安全上下文时回退到 execCommand
      }
    }
  }

  if (typeof document === "undefined") {
    throw new Error("复制失败")
  }

  const textarea = document.createElement("textarea")
  textarea.value = text
  textarea.setAttribute("readonly", "")
  textarea.style.position = "fixed"
  textarea.style.left = "-9999px"
  textarea.style.top = "0"
  document.body.appendChild(textarea)
  textarea.select()
  textarea.setSelectionRange(0, text.length)
  try {
    const copied = document.execCommand("copy")
    if (!copied) {
      throw new Error("复制失败")
    }
  } finally {
    document.body.removeChild(textarea)
  }
  toast.success(label)
}
