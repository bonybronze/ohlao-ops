import { useEffect, useRef, useState, type ComponentProps, type ReactNode } from "react"
import { Check, Copy } from "lucide-react"
import { Button } from "@/components/ui/button"
import { copyText } from "@/lib/clipboard"
import { cn } from "@/lib/utils"

export interface CopyButtonProps
  extends Omit<ComponentProps<typeof Button>, "onCopy" | "onClick" | "children"> {
  text?: string
  toastLabel?: string
  onCopy?: () => Promise<boolean | void> | boolean | void
  label?: ReactNode
  copiedLabel?: ReactNode
  title?: string
  copiedTitle?: string
  ariaLabel?: string
  resetDelayMs?: number
}

/**
 * 产品级复制按钮（借鉴 Lucian #008）：点击复制成功后图标丝滑切换为绿色勾选态并在 1.6s 后复原。
 */
export function CopyButton({
  text,
  toastLabel = "已复制",
  onCopy,
  label,
  copiedLabel,
  title = "复制",
  copiedTitle = "已复制",
  ariaLabel,
  resetDelayMs = 1600,
  variant = "ghost",
  size = "icon",
  className,
  disabled,
  ...props
}: CopyButtonProps) {
  const [copied, setCopied] = useState(false)
  const timerRef = useRef<number | null>(null)

  useEffect(() => {
    return () => {
      if (timerRef.current !== null) {
        window.clearTimeout(timerRef.current)
      }
    }
  }, [])

  async function handleClick() {
    if (disabled) return
    try {
      if (onCopy) {
        const result = await onCopy()
        if (result === false) return
      } else if (text != null) {
        await copyText(text, toastLabel)
      } else {
        return
      }
      setCopied(true)
      if (timerRef.current !== null) {
        window.clearTimeout(timerRef.current)
      }
      timerRef.current = window.setTimeout(() => {
        setCopied(false)
        timerRef.current = null
      }, resetDelayMs)
    } catch {
      // copyText / 调用方回调已处理失败提示
    }
  }

  const effectiveLabel = copied ? (copiedLabel ?? label) : label
  const effectiveTitle = copied ? copiedTitle : title

  return (
    <Button
      type="button"
      variant={variant}
      size={size}
      disabled={disabled}
      title={effectiveTitle}
      aria-label={ariaLabel ?? effectiveTitle}
      data-copied={copied ? "true" : "false"}
      onClick={() => void handleClick()}
      className={cn(
        "transition-colors duration-[var(--ops-dur-fast)]",
        copied
          ? "text-success hover:bg-success/10 hover:text-success"
          : "text-muted-foreground hover:text-foreground",
        className,
      )}
      {...props}
    >
      {copied ? (
        <Check className="ops-copy-check-enter size-3.5 shrink-0" aria-hidden="true" />
      ) : (
        <Copy className="ops-copy-icon-enter size-3.5 shrink-0" aria-hidden="true" />
      )}
      {effectiveLabel ? <span>{effectiveLabel}</span> : null}
    </Button>
  )
}
