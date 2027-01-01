import { useEffect, useId, useMemo, useRef, useState } from "react"
import { Clock3, Search, X } from "lucide-react"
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
  showShortcutHint?: boolean
  /** 联想候选（渠道名/模型名等）；与历史词合并展示 */
  suggestions?: string[]
  /** 历史词存储键，默认按 placeholder 区分 */
  historyKey?: string
}

const MAX_HISTORY = 8

function loadHistory(key: string): string[] {
  try {
    const raw = localStorage.getItem(`ohlao-ops:search-history:${key}`)
    const parsed = raw ? (JSON.parse(raw) as unknown) : []
    return Array.isArray(parsed) ? parsed.filter((v): v is string => typeof v === "string") : []
  } catch {
    return []
  }
}

function saveHistory(key: string, term: string) {
  const trimmed = term.trim()
  if (!trimmed) return
  const next = [trimmed, ...loadHistory(key).filter((v) => v !== trimmed)].slice(0, MAX_HISTORY)
  try {
    localStorage.setItem(`ohlao-ops:search-history:${key}`, JSON.stringify(next))
  } catch {
    /* ignore */
  }
}

/**
 * 全站标准搜索框：联想下拉（历史词 + 候选）、方向键选择、Enter 记历史、Esc 清空/关闭。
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
  suggestions,
  historyKey,
}: SearchInputProps) {
  const inputRef = useRef<HTMLInputElement>(null)
  const listboxId = useId()
  const [focused, setFocused] = useState(false)
  const [history, setHistory] = useState<string[]>([])
  const [activeIdx, setActiveIdx] = useState(-1)
  const key = historyKey ?? ariaLabel ?? placeholder
  const showClear = value.length > 0 && !disabled
  const showSlash = showShortcutHint && !showClear && !disabled

  useEffect(() => {
    if (focused) setHistory(loadHistory(key))
  }, [focused, key])

  const options = useMemo(() => {
    const query = value.trim().toLowerCase()
    const pool = [...history, ...(suggestions ?? [])]
    const seen = new Set<string>()
    const result: Array<{ term: string; fromHistory: boolean }> = []
    for (const term of pool) {
      if (!term || seen.has(term) || term === value) continue
      if (query && !term.toLowerCase().includes(query)) continue
      seen.add(term)
      result.push({ term, fromHistory: history.includes(term) })
      if (result.length >= 8) break
    }
    return result
  }, [history, suggestions, value])

  const open = focused && !disabled && options.length > 0

  const pick = (term: string) => {
    onChange(term)
    saveHistory(key, term)
    setHistory(loadHistory(key))
    setActiveIdx(-1)
    inputRef.current?.focus()
  }

  return (
    <div data-slot="search-input" className={cn("group relative", className)}>
      <Search
        className="pointer-events-none absolute top-1/2 left-2.5 z-10 size-3.5 -translate-y-1/2 text-muted-foreground transition-colors duration-[var(--ops-dur-fast)] group-focus-within:text-brand"
        aria-hidden="true"
      />
      <Input
        ref={inputRef}
        data-ops-search-input="true"
        type="text"
        role="combobox"
        aria-expanded={open}
        aria-controls={open ? listboxId : undefined}
        aria-autocomplete="list"
        value={value}
        onChange={(event) => {
          onChange(event.target.value)
          setActiveIdx(-1)
        }}
        onFocus={() => setFocused(true)}
        onBlur={() => {
          saveHistory(key, value)
          window.setTimeout(() => setFocused(false), 120)
        }}
        onKeyDown={(event) => {
          if (event.nativeEvent.isComposing || event.keyCode === 229) return
          if (event.key === "ArrowDown" && open) {
            event.preventDefault()
            setActiveIdx((i) => Math.min(options.length - 1, i + 1))
          } else if (event.key === "ArrowUp" && open) {
            event.preventDefault()
            setActiveIdx((i) => Math.max(-1, i - 1))
          } else if (event.key === "Enter") {
            if (open && activeIdx >= 0) {
              event.preventDefault()
              pick(options[activeIdx].term)
            } else {
              saveHistory(key, value)
              setHistory(loadHistory(key))
            }
          } else if (event.key === "Escape" && !disabled) {
            if (open) {
              event.preventDefault()
              event.stopPropagation()
              setFocused(false)
            } else if (value.length > 0) {
              event.preventDefault()
              event.stopPropagation()
              onChange("")
            }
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
          className="absolute top-1/2 right-1.5 z-10 flex size-5 -translate-y-1/2 cursor-pointer items-center justify-center rounded-[max(0px,calc(var(--ops-radius-control)-4px))] text-muted-foreground transition-colors hover:bg-[var(--ops-state-hover)] hover:text-foreground"
        >
          <X className="size-3" aria-hidden="true" />
        </button>
      ) : showSlash ? (
        <kbd
          aria-hidden="true"
          className="ops-kbd-key pointer-events-none absolute top-1/2 right-2 hidden h-4.5 min-w-4.5 -translate-y-1/2 items-center justify-center rounded-[max(0px,calc(var(--ops-radius-control)-4px))] border border-[var(--ui-btn-border,var(--border))] bg-[var(--ops-surface-panel)] px-1 font-mono ops-text-2xs text-muted-foreground shadow-[0_1px_0_var(--ui-btn-border,var(--border))] transition-opacity duration-[var(--ops-dur-fast)] group-focus-within:opacity-0 sm:inline-flex"
        >
          /
        </kbd>
      ) : null}
      {open ? (
        <ul
          id={listboxId}
          role="listbox"
          aria-label="搜索联想"
          className="absolute inset-x-0 top-full z-50 mt-1 overflow-hidden rounded-[calc(var(--ops-radius-control)+4px)] border border-border bg-popover p-1 shadow-lg"
        >
          {options.map((option, idx) => (
            <li key={option.term}>
              <button
                type="button"
                role="option"
                aria-selected={idx === activeIdx}
                onMouseDown={(event) => {
                  event.preventDefault()
                  pick(option.term)
                }}
                onMouseEnter={() => setActiveIdx(idx)}
                className={cn(
                  "flex w-full items-center gap-2 rounded-[var(--ops-radius-control)] px-2 py-1.5 text-left text-xs text-foreground",
                  idx === activeIdx && "bg-[var(--ops-state-hover)]",
                )}
              >
                {option.fromHistory ? (
                  <Clock3 className="size-3 shrink-0 text-muted-foreground" aria-hidden="true" />
                ) : (
                  <Search className="size-3 shrink-0 text-muted-foreground" aria-hidden="true" />
                )}
                <span className="min-w-0 flex-1 truncate">{option.term}</span>
              </button>
            </li>
          ))}
        </ul>
      ) : null}
    </div>
  )
}
