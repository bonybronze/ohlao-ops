import { cn } from "@/lib/utils"

interface PlatformVisualMeta {
  key: string
  label: string
  badgeClass: string
  iconClass: string
}

export function normalizePlatformKey(platform?: string | null): string {
  const raw = (platform ?? "").trim().toLowerCase()
  if (!raw) return ""
  if (raw === "openai" || raw.includes("gpt") || raw.includes("codex")) return "openai"
  if (raw === "anthropic" || raw.includes("claude")) return "anthropic"
  if (raw === "gemini" || raw.includes("google")) return "gemini"
  if (raw === "antigravity") return "antigravity"
  if (raw.includes("deepseek")) return "deepseek"
  if (raw === "xai" || raw.includes("grok")) return "xai"
  return raw
}

export function getPlatformVisualMeta(platform?: string | null): PlatformVisualMeta {
  const key = normalizePlatformKey(platform)
  switch (key) {
    case "openai":
      return {
        key,
        label: "OpenAI",
        badgeClass:
          "border-[var(--ops-status-success-border)] bg-[var(--ops-status-success-bg)] text-[var(--ops-status-success-fg)]",
        iconClass: "text-[var(--ops-status-success-fg)]",
      }
    case "anthropic":
      return {
        key,
        label: "Anthropic",
        badgeClass:
          "border-[var(--ops-status-warning-border)] bg-[var(--ops-status-warning-bg)] text-[var(--ops-status-warning-fg)]",
        iconClass: "text-[var(--ops-status-warning-fg)]",
      }
    case "gemini":
      return {
        key,
        label: "Gemini",
        badgeClass:
          "border-[var(--ops-status-info-border)] bg-[var(--ops-status-info-bg)] text-[var(--ops-status-info-fg)]",
        iconClass: "text-[var(--ops-status-info-fg)]",
      }
    case "antigravity":
      return {
        key,
        label: "Antigravity",
        badgeClass:
          "border-[color-mix(in_srgb,var(--ui-category-violet-ink)_28%,transparent)] bg-[var(--ui-category-violet-soft)] text-[var(--ui-category-violet-ink)]",
        iconClass: "text-[var(--ui-category-violet-ink)]",
      }
    case "deepseek":
      return {
        key,
        label: "DeepSeek",
        badgeClass:
          "border-[var(--ops-status-info-border)] bg-[var(--ops-status-info-bg)] text-[var(--ops-status-info-fg)]",
        iconClass: "text-[var(--ops-status-info-fg)]",
      }
    case "xai":
      return {
        key,
        label: "xAI",
        badgeClass:
          "border-border bg-muted/55 text-foreground/85 dark:border-white/15 dark:bg-white/[0.06] dark:text-foreground",
        iconClass: "text-foreground/75",
      }
    default: {
      const clean = (platform ?? "").trim()
      return {
        key: key || "generic",
        label: clean ? clean.charAt(0).toUpperCase() + clean.slice(1) : "通用",
        badgeClass: "border-border/80 bg-muted/45 text-muted-foreground",
        iconClass: "text-muted-foreground",
      }
    }
  }
}

export function PlatformIcon({
  platform,
  className,
}: {
  platform?: string | null
  className?: string
}) {
  const meta = getPlatformVisualMeta(platform)
  const cls = cn("size-3.5 shrink-0", meta.iconClass, className)

  switch (meta.key) {
    case "openai":
      return (
        <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.75" strokeLinecap="round" strokeLinejoin="round" className={cls} aria-hidden="true">
          <path d="M12 3.2a4.4 4.4 0 0 1 4.1 2.8 4.4 4.4 0 0 1 4.1 5.9 4.4 4.4 0 0 1-1.9 5.5 4.4 4.4 0 0 1-6.3 2.8 4.4 4.4 0 0 1-6.3-2.8 4.4 4.4 0 0 1-1.9-5.5A4.4 4.4 0 0 1 7.9 6 4.4 4.4 0 0 1 12 3.2Z" />
          <path d="M9.4 9.5 14.6 6.5M14.6 9.5l-5.2-3M9.4 14.5l5.2 3M14.6 14.5l-5.2 3M12 6.5v11" />
        </svg>
      )
    case "anthropic":
      return (
        <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2.1" strokeLinecap="round" className={cls} aria-hidden="true">
          <path d="M12 3.5v6.2M12 14.3v6.2M3.5 12h6.2M14.3 12h6.2M6 6l4.4 4.4M13.6 13.6 18 18M18 6l-4.4 4.4M10.4 13.6 6 18" />
        </svg>
      )
    case "gemini":
      return (
        <svg viewBox="0 0 24 24" fill="currentColor" className={cls} aria-hidden="true">
          <path d="M12 2.5c.8 5.2 4.3 8.7 9.5 9.5-5.2.8-8.7 4.3-9.5 9.5-.8-5.2-4.3-8.7-9.5-9.5 5.2-.8 8.7-4.3 9.5-9.5Z" />
        </svg>
      )
    case "antigravity":
      return (
        <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round" className={cls} aria-hidden="true">
          <path d="M5.5 18.5 12 4.5l6.5 14" />
          <path d="M8.5 14.5c2.2-1.4 4.8-1.4 7 0" />
          <circle cx="12" cy="9.5" r="1.2" fill="currentColor" stroke="none" />
        </svg>
      )
    case "deepseek":
      return (
        <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.9" strokeLinecap="round" strokeLinejoin="round" className={cls} aria-hidden="true">
          <path d="M4 13.5c1.8-4.2 5.4-6.5 9.5-6.5 3.1 0 5.5 1.8 6.5 4.2-1.6.4-2.8 1.5-3.4 3.1-.9 2.3-3.1 3.7-6 3.7-3.6 0-6.1-1.9-6.6-4.5Z" />
          <circle cx="13.5" cy="11.5" r="1" fill="currentColor" stroke="none" />
        </svg>
      )
    case "xai":
      return (
        <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2.1" strokeLinecap="round" className={cls} aria-hidden="true">
          <path d="M5 19 19 5M6.5 5.5l4.8 4.8M12.7 13.7l4.8 4.8" />
        </svg>
      )
    default:
      return (
        <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.9" strokeLinecap="round" strokeLinejoin="round" className={cls} aria-hidden="true">
          <rect x="4.5" y="4.5" width="15" height="15" rx="4" />
          <circle cx="12" cy="12" r="2.2" fill="currentColor" stroke="none" />
        </svg>
      )
  }
}

export function PlatformBadge({
  platform,
  compact = false,
  plain = false,
  className,
}: {
  platform?: string | null
  compact?: boolean
  /** Plain text form: platform icon + label only, no capsule border/background. */
  plain?: boolean
  className?: string
}) {
  if (!platform || !platform.trim()) return null
  const meta = getPlatformVisualMeta(platform)
  if (plain) {
    return (
      <span
        data-platform={meta.key}
        title={`平台：${meta.label}`}
        className={cn(
          "inline-flex shrink-0 items-center gap-1 font-medium whitespace-nowrap text-foreground/75",
          compact ? "ops-text-2xs leading-4" : "text-[0.72rem] leading-4",
          className,
        )}
      >
        <PlatformIcon platform={platform} className={compact ? "size-3" : "size-3.5"} />
        <span>{meta.label}</span>
      </span>
    )
  }
  return (
    <span
      data-platform={meta.key}
      title={`平台：${meta.label}`}
      className={cn(
        "inline-flex shrink-0 items-center gap-1 ops-badge-radius border font-medium whitespace-nowrap",
        compact ? "px-1.5 py-px ops-text-2xs leading-4" : "px-2 py-0.5 text-[0.72rem] leading-4",
        meta.badgeClass,
        className,
      )}
    >
      <PlatformIcon platform={platform} className={compact ? "size-3" : "size-3.5"} />
      <span>{meta.label}</span>
    </span>
  )
}
