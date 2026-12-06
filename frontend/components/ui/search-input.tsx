import { Search } from "lucide-react"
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
}

/**
 * 全站标准搜索框：统一 h-8 高度、令牌圆角与绝对垂直居中放大镜图标。
 */
export function SearchInput({
  value,
  onChange,
  placeholder = "搜索…",
  className,
  inputClassName,
  ariaLabel,
  disabled = false,
}: SearchInputProps) {
  return (
    <div className={cn("relative", className)}>
      <Search
        className="pointer-events-none absolute top-1/2 left-2.5 size-3.5 -translate-y-1/2 text-muted-foreground"
        aria-hidden="true"
      />
      <Input
        type="text"
        value={value}
        onChange={(event) => onChange(event.target.value)}
        placeholder={placeholder}
        aria-label={ariaLabel ?? placeholder}
        disabled={disabled}
        className={cn(
          "h-8 rounded-[var(--ui-radius)] bg-background pl-8 text-xs",
          inputClassName,
        )}
      />
    </div>
  )
}
