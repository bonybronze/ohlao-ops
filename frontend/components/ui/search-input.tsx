import { useRef } from "react"
import { Search, X } from "lucide-react"
import { Input } from "@/components/ui/input"
import { cn } from "@/lib/utils"

export interface SearchInputProps {
  value: string
  onChange: (value: string) => void
  placeholder?: string
  className?: string
  inputClassName?: string
  ariaLabel?: string
  disabled?: boolean
  /** 是否在空态未聚焦时展示 `/` 键盘直达徽章，默认开启 */
  showShortcutHint?: boolean
}

/**
 * 全站标准搜索框：统一 h-8 高度、令牌圆角、聚焦放大镜高亮、`/` 键盘直达提示及一键清空交互（支持 Escape 清空）。
 */
export function SearchInput({
  value,
  onChange,
  placeholder = "搜索…",
  className,
  inputClassName,
  ariaLabel,
  disabled = false,
  showShortcutHint = true,
}: SearchInputProps) {
  const inputRef = useRef<HTMLInputElement>(null)
  const showClear = value.length > 0 && !disabled
  const showSlash = showShortcutHint && !showClear && !disabled

  return (
    <div className={cn("group relative", className)}>
      <Search
        className="pointer-events-none absolute top-1/2 left-2.5 size-3.5 -translate-y-1/2 text-muted-foreground transition-colors duration-[var(--ops-dur-fast)] group-focus-within:text-brand"
        aria-hidden="true"
      />
      <Input
        ref={inputRef}
        data-ops-search-input="true"
        type="text"
        value={value}
        onChange={(event) => onChange(event.target.value)}
        onKeyDown={(event) => {
          if (event.key === "Escape" && value.length > 0 && !disabled) {
            event.preventDefault()
            event.stopPropagation()
            onChange("")
          }
        }}
        placeholder={placeholder}
        aria-label={ariaLabel ?? placeholder}
        disabled={disabled}
        className={cn(
          "h-8 ops-radius bg-card pl-8 text-xs text-ellipsis transition-colors",
          (showClear || showSlash) && "pr-9",
          inputClassName,
        )}
      />
      {showClear ? (
        <button
          type="button"
          aria-label="清空搜索"
          title="清空搜索 (Esc)"
          onClick={() => {
            onChange("")
            inputRef.current?.focus()
          }}
          className="absolute top-1/2 right-1.5 flex size-5 -translate-y-1/2 cursor-pointer items-center justify-center rounded-[max(0px,calc(var(--ui-radius)-4px))] text-muted-foreground transition-colors hover:bg-[var(--ops-state-hover)] hover:text-foreground"
        >
          <X className="size-3" aria-hidden="true" />
        </button>
      ) : showSlash ? (
        <kbd
          aria-hidden="true"
          className="ops-kbd-key pointer-events-none absolute top-1/2 right-2 hidden h-4.5 min-w-4.5 -translate-y-1/2 items-center justify-center rounded-[max(0px,calc(var(--ui-radius)-4px))] border border-border/80 bg-muted/75 px-1 font-mono text-[0.6875rem] text-muted-foreground transition-opacity duration-[var(--ops-dur-fast)] group-focus-within:opacity-0 sm:inline-flex"
        >
          /
        </kbd>
      ) : null}
    </div>
  )
}
