"use client"

import { useEffect, useRef, useState } from "react"
import { RefreshCw, type LucideIcon } from "lucide-react"
import { Button } from "@/components/ui/button"
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select"
import { cn } from "@/lib/utils"
import {
  PANEL_REFRESH_INTERVALS,
  type PanelRefreshIntervalKey,
} from "@/features/operations/shared"

export function BusinessFinanceMetric({
  label,
  value,
  hint,
  tone = "muted",
}: {
  label: string
  value: string
  hint?: string
  tone?: "muted" | "brand" | "success" | "warning" | "danger"
}) {
  const toneClass = {
    muted: "text-foreground",
    brand: "text-brand",
    success: "text-success",
    warning: "text-warning",
    danger: "text-danger",
  }[tone]
  const compactValue = value.length >= 10
  return (
    <div className="min-w-0 rounded-lg border border-border/60 bg-card/85 px-3 py-2.5 shadow-sm shadow-black/5 dark:bg-muted/20">
      <p className="truncate text-[11px] text-muted-foreground">{label}</p>
      <p
        className={cn(
          "mt-1 whitespace-nowrap font-mono font-semibold leading-5 tabular-nums tracking-tight",
          compactValue ? "text-[12px]" : "text-sm",
          toneClass,
        )}
        title={value}
      >
        {value}
      </p>
      {hint ? <p className="mt-1 truncate text-[10px] text-muted-foreground" title={hint}>{hint}</p> : null}
    </div>
  )
}

export function usePanelAutoRefresh(onRefresh: () => void, defaultKey: PanelRefreshIntervalKey) {
  const [intervalKey, setIntervalKey] = useState<PanelRefreshIntervalKey>(defaultKey)
  const [nowMs, setNowMs] = useState(() => Date.now())
  const [refreshing, setRefreshing] = useState(false)
  const refreshTimer = useRef<number | null>(null)
  const interval = PANEL_REFRESH_INTERVALS.find((item) => item.key === intervalKey) ?? PANEL_REFRESH_INTERVALS[0]
  const [nextRefreshAt, setNextRefreshAt] = useState(() => Date.now() + interval.ms)
  const countdownSeconds = interval.ms > 0 ? Math.max(0, Math.ceil((nextRefreshAt - nowMs) / 1000)) : null

  function showRefreshFeedback() {
    setRefreshing(true)
    if (refreshTimer.current) window.clearTimeout(refreshTimer.current)
    refreshTimer.current = window.setTimeout(() => {
      setRefreshing(false)
      refreshTimer.current = null
    }, 1200)
  }

  function runRefresh() {
    showRefreshFeedback()
    onRefresh()
    if (interval.ms > 0) setNextRefreshAt(Date.now() + interval.ms)
  }

  useEffect(() => {
    return () => {
      if (refreshTimer.current) window.clearTimeout(refreshTimer.current)
    }
  }, [])

  useEffect(() => {
    const id = window.setInterval(() => setNowMs(Date.now()), 1000)
    return () => window.clearInterval(id)
  }, [])

  useEffect(() => {
    if (interval.ms <= 0) return
    setNextRefreshAt(Date.now() + interval.ms)
  }, [interval.ms])

  useEffect(() => {
    if (interval.ms <= 0) return
    const id = window.setInterval(() => {
      if (typeof document !== "undefined" && document.hidden) return
      showRefreshFeedback()
      onRefresh()
      setNextRefreshAt(Date.now() + interval.ms)
    }, interval.ms)
    return () => window.clearInterval(id)
  }, [interval.ms, onRefresh])

  return {
    intervalKey,
    setIntervalKey,
    countdownSeconds,
    refreshing,
    runRefresh,
  }
}

export function PanelRefreshControl({
  label,
  loading,
  control,
  manualOnly = false,
}: {
  label: string
  loading: boolean
  control: ReturnType<typeof usePanelAutoRefresh>
  manualOnly?: boolean
}) {
  const refreshing = loading || control.refreshing
  return (
    <div className={cn("flex flex-wrap items-center gap-1.5 rounded-lg border border-border bg-background p-1 transition-colors", refreshing ? "border-brand/40 bg-brand/5" : "")}>
      <Button variant="outline" size="sm" className="h-7 min-w-[76px] justify-center gap-1.5 px-2 text-xs" onClick={control.runRefresh} aria-busy={refreshing}>
        <RefreshCw className={cn("size-3.5", refreshing ? "animate-spin" : "")} />
        {refreshing ? "刷新中" : label}
      </Button>
      {!manualOnly ? <Select value={control.intervalKey} onValueChange={(value) => control.setIntervalKey(value as PanelRefreshIntervalKey)}>
        <SelectTrigger size="sm" className="h-7 w-[84px] border-0 bg-muted/40 px-2 text-xs shadow-none">
          <SelectValue />
        </SelectTrigger>
        <SelectContent align="end">
          {PANEL_REFRESH_INTERVALS.map((item) => (
            <SelectItem key={item.key} value={item.key}>
              {item.label}
            </SelectItem>
          ))}
        </SelectContent>
      </Select> : null}
      {!manualOnly && control.countdownSeconds != null ? (
        <span className="min-w-8 px-1 text-[11px] text-muted-foreground">
          {control.countdownSeconds}s
        </span>
      ) : null}
    </div>
  )
}

export function Segmented({
  value,
  items,
  onChange,
}: {
  value: string
  items: Array<{ value: string; label: string; icon?: LucideIcon }>
  onChange: (value: string) => void
}) {
  return (
    <div className="flex rounded-lg border border-border bg-muted/30 p-1">
      {items.map((item) => {
        const Icon = item.icon
        const active = value === item.value
        return (
          <Button
            key={item.value}
            type="button"
            size="sm"
            variant={active ? "default" : "ghost"}
            className="h-7 gap-1.5 px-2 text-xs"
            onClick={() => onChange(item.value)}
          >
            {Icon ? <Icon className="size-3.5" /> : null}
            {item.label}
          </Button>
        )
      })}
    </div>
  )
}

export function Metric({ label, value }: { label: string; value: string }) {
  return (
    <div className="rounded-md border border-border/50 bg-muted/30 px-2.5 py-2 dark:bg-muted/20">
      <p className="text-[11px] text-muted-foreground">{label}</p>
      <p className="mt-1 truncate font-mono text-xs font-semibold">{value}</p>
    </div>
  )
}
