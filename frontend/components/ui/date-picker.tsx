"use client"

import { useEffect, useMemo, useState } from "react"
import { CalendarDays, ChevronDown, ChevronLeft, ChevronRight } from "lucide-react"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Popover, PopoverContent, PopoverTrigger } from "@/components/ui/popover"
import { cn } from "@/lib/utils"

function pad2(n: number) {
  return String(n).padStart(2, "0")
}

export function shanghaiToday(offsetDays = 0) {
  const date = new Date()
  date.setDate(date.getDate() + offsetDays)
  return date.toLocaleDateString("en-CA", { timeZone: "Asia/Shanghai" })
}

export function shanghaiMonth(offsetMonths = 0) {
  const today = shanghaiToday(0)
  const [y, m] = today.split("-").map(Number)
  const dt = new Date(Date.UTC(y, m - 1 + offsetMonths, 1))
  return `${dt.getUTCFullYear()}-${pad2(dt.getUTCMonth() + 1)}`
}

function parseYMD(value: string): { year: number; month: number; day: number } | null {
  const m = /^(\d{4})-(\d{2})-(\d{2})$/.exec(value.trim())
  if (!m) return null
  return { year: Number(m[1]), month: Number(m[2]), day: Number(m[3]) }
}

function formatYMD(year: number, month: number, day: number) {
  return `${year}-${pad2(month)}-${pad2(day)}`
}

function daysBetweenInclusive(start: string, end: string) {
  const s = parseYMD(start)
  const e = parseYMD(end)
  if (!s || !e) return 0
  const utcS = Date.UTC(s.year, s.month - 1, s.day)
  const utcE = Date.UTC(e.year, e.month - 1, e.day)
  const diff = Math.round((utcE - utcS) / 86_400_000) + 1
  return diff > 0 ? diff : 0
}

function buildCalendarCells(year: number, month: number) {
  const firstDay = new Date(Date.UTC(year, month - 1, 1))
  // Monday = 0 ... Sunday = 6
  const startOffset = (firstDay.getUTCDay() + 6) % 7
  const daysInMonth = new Date(Date.UTC(year, month, 0)).getUTCDate()
  const cells: Array<{ date: string; day: number; inMonth: boolean }> = []

  // Leading days from previous month
  if (startOffset > 0) {
    const prevDays = new Date(Date.UTC(year, month - 1, 0)).getUTCDate()
    const prevDate = new Date(Date.UTC(year, month - 2, 1))
    const py = prevDate.getUTCFullYear()
    const pm = prevDate.getUTCMonth() + 1
    for (let i = startOffset - 1; i >= 0; i--) {
      const d = prevDays - i
      cells.push({ date: formatYMD(py, pm, d), day: d, inMonth: false })
    }
  }

  for (let d = 1; d <= daysInMonth; d++) {
    cells.push({ date: formatYMD(year, month, d), day: d, inMonth: true })
  }

  // Trailing days to complete 42 cells (or 35 if exact 5 rows)
  const totalCells = cells.length <= 35 ? 35 : 42
  const nextDate = new Date(Date.UTC(year, month, 1))
  const ny = nextDate.getUTCFullYear()
  const nm = nextDate.getUTCMonth() + 1
  for (let d = 1; cells.length < totalCells; d++) {
    cells.push({ date: formatYMD(ny, nm, d), day: d, inMonth: false })
  }
  return cells
}

function formatMonthDisplay(value: string) {
  const m = /^(\d{4})-(\d{2})$/.exec(value.trim())
  if (!m) return value || "选择月份"
  return `${m[1]}年${m[2]}月`
}

const WEEKDAYS_CN = ["一", "二", "三", "四", "五", "六", "日"]
const MONTHS_CN = ["1月", "2月", "3月", "4月", "5月", "6月", "7月", "8月", "9月", "10月", "11月", "12月"]

export function MonthPickerPopover({
  value,
  onChange,
  maxMonth = shanghaiMonth(0),
  ariaLabel = "选择月份",
  className,
}: {
  value: string
  onChange: (month: string) => void
  maxMonth?: string
  ariaLabel?: string
  className?: string
}) {
  const [open, setOpen] = useState(false)
  const currentYear = Number(value.slice(0, 4)) || Number(shanghaiMonth(0).slice(0, 4))
  const [panelYear, setPanelYear] = useState(currentYear)
  const maxYear = Number(maxMonth.slice(0, 4)) || 2099

  useEffect(() => {
    if (open) {
      setPanelYear(Number(value.slice(0, 4)) || Number(shanghaiMonth(0).slice(0, 4)))
    }
  }, [open, value])

  const thisMonth = shanghaiMonth(0)
  const lastMonth = shanghaiMonth(-1)

  return (
    <Popover open={open} onOpenChange={setOpen}>
      <PopoverTrigger asChild>
        <Button
          type="button"
          variant="outline"
          size="sm"
          aria-label={ariaLabel}
          className={cn(
            "h-9 gap-2 rounded-xl border-border/75 bg-background/70 px-3 text-xs font-medium shadow-none hover:bg-background",
            className,
          )}
        >
          <CalendarDays className="size-3.5 text-brand" />
          <span className="font-mono tabular-nums">{formatMonthDisplay(value)}</span>
          <ChevronDown className="size-3.5 text-muted-foreground" />
        </Button>
      </PopoverTrigger>
      <PopoverContent align="start" className="w-[272px] rounded-2xl p-3">
        <div className="mb-2.5 flex items-center justify-between">
          <Button
            type="button"
            variant="ghost"
            size="icon"
            className="size-7 rounded-lg"
            aria-label="上一年"
            onClick={() => setPanelYear((y) => y - 1)}
          >
            <ChevronLeft className="size-4" />
          </Button>
          <span className="font-mono text-sm font-semibold text-foreground">{panelYear} 年</span>
          <Button
            type="button"
            variant="ghost"
            size="icon"
            className="size-7 rounded-lg"
            aria-label="下一年"
            disabled={panelYear >= maxYear}
            onClick={() => setPanelYear((y) => y + 1)}
          >
            <ChevronRight className="size-4" />
          </Button>
        </div>

        <div className="grid grid-cols-3 gap-1.5">
          {MONTHS_CN.map((label, idx) => {
            const ym = `${panelYear}-${pad2(idx + 1)}`
            const active = ym === value
            const disabled = Boolean(maxMonth && ym > maxMonth)
            return (
              <button
                key={ym}
                type="button"
                disabled={disabled}
                onClick={() => {
                  onChange(ym)
                  setOpen(false)
                }}
                className={cn(
                  "h-8 rounded-xl text-xs font-medium transition-all",
                  active
                    ? "bg-brand text-brand-foreground shadow-xs"
                    : disabled
                      ? "cursor-not-allowed text-muted-foreground/35"
                      : "text-foreground hover:bg-muted/70",
                )}
              >
                {label}
              </button>
            )
          })}
        </div>

        <div className="mt-2.5 flex items-center justify-between gap-1.5 border-t border-border/60 pt-2">
          <Button
            type="button"
            variant="ghost"
            size="sm"
            className="h-7 flex-1 rounded-lg text-[0.75rem]"
            disabled={Boolean(maxMonth && lastMonth > maxMonth)}
            onClick={() => {
              onChange(lastMonth)
              setOpen(false)
            }}
          >
            上月
          </Button>
          <Button
            type="button"
            variant="ghost"
            size="sm"
            className="h-7 flex-1 rounded-lg text-[0.75rem]"
            disabled={Boolean(maxMonth && thisMonth > maxMonth)}
            onClick={() => {
              onChange(thisMonth)
              setOpen(false)
            }}
          >
            本月
          </Button>
        </div>
      </PopoverContent>
    </Popover>
  )
}

export interface DateRangePreset {
  id: string
  label: string
  start: string
  end: string
}

export function DateRangePickerPopover({
  start,
  end,
  onChange,
  minDate,
  maxDate,
  presets,
  ariaLabel = "选择日期范围",
  className,
}: {
  start: string
  end: string
  onChange: (nextStart: string, nextEnd: string) => void
  minDate?: string
  maxDate?: string
  presets?: DateRangePreset[]
  ariaLabel?: string
  className?: string
}) {
  const [open, setOpen] = useState(false)
  const anchor = parseYMD(end) ?? parseYMD(start) ?? parseYMD(shanghaiToday(0))!
  const [viewYear, setViewYear] = useState(anchor.year)
  const [viewMonth, setViewMonth] = useState(anchor.month)
  const [pickingStart, setPickingStart] = useState<string | null>(null)
  const [hoverDate, setHoverDate] = useState<string | null>(null)

  useEffect(() => {
    if (open) {
      const target = parseYMD(end) ?? parseYMD(start) ?? parseYMD(shanghaiToday(0))!
      setViewYear(target.year)
      setViewMonth(target.month)
      setPickingStart(null)
      setHoverDate(null)
    }
  }, [end, open, start])

  const defaultPresets = useMemo<DateRangePreset[]>(() => {
    const cap = maxDate || shanghaiToday(0)
    const yesterday = shanghaiToday(-1)
    const clamp = (d: string) => (cap && d > cap ? cap : d)
    const monthStart = `${shanghaiMonth(0)}-01`
    const prevMonth = shanghaiMonth(-1)
    const [py, pm] = prevMonth.split("-").map(Number)
    const prevMonthEnd = formatYMD(py, pm, new Date(Date.UTC(py, pm, 0)).getUTCDate())
    return [
      { id: "yesterday", label: "昨日", start: yesterday, end: yesterday },
      { id: "7d", label: "近7天", start: shanghaiToday(-7), end: clamp(yesterday) },
      { id: "14d", label: "近14天", start: shanghaiToday(-14), end: clamp(yesterday) },
      { id: "30d", label: "近30天", start: shanghaiToday(-30), end: clamp(yesterday) },
      ...(monthStart <= cap ? [{ id: "month", label: "本月至今", start: monthStart, end: cap }] : []),
      { id: "last_month", label: "上月整月", start: `${prevMonth}-01`, end: prevMonthEnd },
    ]
  }, [maxDate])

  const presetList = (presets ?? defaultPresets).filter(
    (p) => (!maxDate || p.end <= maxDate) && (!minDate || p.start >= minDate) && p.start <= p.end,
  )

  const cells = useMemo(() => buildCalendarCells(viewYear, viewMonth), [viewYear, viewMonth])
  const totalDays = daysBetweenInclusive(start, end)

  function shiftMonth(delta: number) {
    const dt = new Date(Date.UTC(viewYear, viewMonth - 1 + delta, 1))
    setViewYear(dt.getUTCFullYear())
    setViewMonth(dt.getUTCMonth() + 1)
  }

  function handleDayClick(date: string) {
    if (!pickingStart) {
      setPickingStart(date)
      return
    }
    const nextStart = date < pickingStart ? date : pickingStart
    const nextEnd = date < pickingStart ? pickingStart : date
    setPickingStart(null)
    setHoverDate(null)
    onChange(nextStart, nextEnd)
    setOpen(false)
  }

  const activeStart = pickingStart
    ? (hoverDate && hoverDate < pickingStart ? hoverDate : pickingStart)
    : start
  const activeEnd = pickingStart
    ? (hoverDate && hoverDate >= pickingStart ? hoverDate : pickingStart)
    : end

  return (
    <Popover open={open} onOpenChange={setOpen}>
      <PopoverTrigger asChild>
        <Button
          type="button"
          variant="outline"
          size="sm"
          aria-label={ariaLabel}
          className={cn(
            "h-9 gap-2 rounded-xl border-border/75 bg-background/70 px-3 text-xs font-medium shadow-none hover:bg-background",
            className,
          )}
        >
          <CalendarDays className="size-3.5 shrink-0 text-brand" />
          <span className="font-mono tabular-nums">{start}</span>
          <span className="text-muted-foreground">~</span>
          <span className="font-mono tabular-nums">{end}</span>
          {totalDays > 0 ? (
            <Badge variant="outline" className="ml-0.5 h-5 rounded-md border-border/70 bg-muted/50 px-1.5 font-mono text-[0.75rem] font-normal text-muted-foreground">
              {totalDays}天
            </Badge>
          ) : null}
        </Button>
      </PopoverTrigger>
      <PopoverContent align="start" className="w-[332px] rounded-2xl p-3.5">
        {presetList.length > 0 ? (
          <div className="mb-3 flex flex-wrap gap-1 border-b border-border/60 pb-2.5">
            {presetList.map((preset) => {
              const matched = !pickingStart && preset.start === start && preset.end === end
              return (
                <button
                  key={preset.id}
                  type="button"
                  onClick={() => {
                    setPickingStart(null)
                    onChange(preset.start, preset.end)
                    setOpen(false)
                  }}
                  className={cn(
                    "rounded-lg border px-2 py-1 text-[0.75rem] font-medium transition-colors",
                    matched
                      ? "border-brand/40 bg-brand text-brand-foreground"
                      : "border-border/70 bg-background/60 text-muted-foreground hover:bg-muted/70 hover:text-foreground",
                  )}
                >
                  {preset.label}
                </button>
              )
            })}
          </div>
        ) : null}

        <div className="mb-2 flex items-center justify-between">
          <Button
            type="button"
            variant="ghost"
            size="icon"
            className="size-7 rounded-lg"
            aria-label="上一月"
            onClick={() => shiftMonth(-1)}
          >
            <ChevronLeft className="size-4" />
          </Button>
          <span className="font-mono text-xs font-semibold text-foreground">
            {viewYear} 年 {pad2(viewMonth)} 月
          </span>
          <Button
            type="button"
            variant="ghost"
            size="icon"
            className="size-7 rounded-lg"
            aria-label="下一月"
            onClick={() => shiftMonth(1)}
          >
            <ChevronRight className="size-4" />
          </Button>
        </div>

        <div className="mb-1 grid grid-cols-7 text-center text-[0.75rem] font-medium text-muted-foreground">
          {WEEKDAYS_CN.map((w) => (
            <span key={w} className="py-1">{w}</span>
          ))}
        </div>

        <div className="grid grid-cols-7 gap-y-1">
          {cells.map((cell) => {
            const disabled = Boolean((maxDate && cell.date > maxDate) || (minDate && cell.date < minDate))
            const isStart = cell.date === activeStart
            const isEnd = cell.date === activeEnd
            const inRange = cell.date > activeStart && cell.date < activeEnd
            return (
              <button
                key={cell.date}
                type="button"
                disabled={disabled}
                aria-label={cell.date}
                onMouseEnter={() => {
                  if (pickingStart) setHoverDate(cell.date)
                }}
                onClick={() => handleDayClick(cell.date)}
                className={cn(
                  "h-8 w-full font-mono text-xs tabular-nums transition-colors",
                  disabled
                    ? "cursor-not-allowed text-muted-foreground/30"
                    : isStart || isEnd
                      ? "rounded-lg bg-brand font-semibold text-brand-foreground shadow-xs"
                      : inRange
                        ? "bg-brand/12 text-foreground hover:bg-brand/20"
                        : cell.inMonth
                          ? "rounded-lg text-foreground hover:bg-muted/75"
                          : "rounded-lg text-muted-foreground/55 hover:bg-muted/50",
                )}
              >
                {cell.day}
              </button>
            )
          })}
        </div>

        <div className="mt-2.5 flex items-center justify-between border-t border-border/60 pt-2 text-[0.75rem] text-muted-foreground">
          <span>
            {pickingStart
              ? `已选起点 ${pickingStart}，请点击结束日期`
              : `${start} 至 ${end}`}
          </span>
          {pickingStart ? (
            <button
              type="button"
              className="text-brand hover:underline"
              onClick={() => {
                setPickingStart(null)
                setHoverDate(null)
              }}
            >
              取消重选
            </button>
          ) : null}
        </div>
      </PopoverContent>
    </Popover>
  )
}

export function SingleDatePickerPopover({
  value,
  onChange,
  minDate,
  maxDate,
  ariaLabel = "选择日期",
  className,
}: {
  value: string
  onChange: (date: string) => void
  minDate?: string
  maxDate?: string
  ariaLabel?: string
  className?: string
}) {
  const [open, setOpen] = useState(false)
  const anchor = parseYMD(value) ?? parseYMD(shanghaiToday(-1))!
  const [viewYear, setViewYear] = useState(anchor.year)
  const [viewMonth, setViewMonth] = useState(anchor.month)

  useEffect(() => {
    if (open) {
      const target = parseYMD(value) ?? parseYMD(shanghaiToday(-1))!
      setViewYear(target.year)
      setViewMonth(target.month)
    }
  }, [open, value])

  const cells = useMemo(() => buildCalendarCells(viewYear, viewMonth), [viewYear, viewMonth])

  function shiftMonth(delta: number) {
    const dt = new Date(Date.UTC(viewYear, viewMonth - 1 + delta, 1))
    setViewYear(dt.getUTCFullYear())
    setViewMonth(dt.getUTCMonth() + 1)
  }

  return (
    <Popover open={open} onOpenChange={setOpen}>
      <PopoverTrigger asChild>
        <Button
          type="button"
          variant="outline"
          size="sm"
          aria-label={ariaLabel}
          className={cn(
            "h-8 gap-1.5 rounded-xl border-border/75 bg-background/70 px-2.5 text-xs font-medium shadow-none hover:bg-background",
            className,
          )}
        >
          <CalendarDays className="size-3.5 text-brand" />
          <span className="font-mono tabular-nums">{value}</span>
        </Button>
      </PopoverTrigger>
      <PopoverContent align="end" className="w-[292px] rounded-2xl p-3">
        <div className="mb-2 flex items-center justify-between">
          <Button
            type="button"
            variant="ghost"
            size="icon"
            className="size-7 rounded-lg"
            aria-label="上一月"
            onClick={() => shiftMonth(-1)}
          >
            <ChevronLeft className="size-4" />
          </Button>
          <span className="font-mono text-xs font-semibold text-foreground">
            {viewYear} 年 {pad2(viewMonth)} 月
          </span>
          <Button
            type="button"
            variant="ghost"
            size="icon"
            className="size-7 rounded-lg"
            aria-label="下一月"
            onClick={() => shiftMonth(1)}
          >
            <ChevronRight className="size-4" />
          </Button>
        </div>

        <div className="mb-1 grid grid-cols-7 text-center text-[0.75rem] font-medium text-muted-foreground">
          {WEEKDAYS_CN.map((w) => (
            <span key={w} className="py-1">{w}</span>
          ))}
        </div>

        <div className="grid grid-cols-7 gap-y-1">
          {cells.map((cell) => {
            const disabled = Boolean((maxDate && cell.date > maxDate) || (minDate && cell.date < minDate))
            const active = cell.date === value
            return (
              <button
                key={cell.date}
                type="button"
                disabled={disabled}
                aria-label={cell.date}
                onClick={() => {
                  onChange(cell.date)
                  setOpen(false)
                }}
                className={cn(
                  "h-8 w-full rounded-lg font-mono text-xs tabular-nums transition-colors",
                  disabled
                    ? "cursor-not-allowed text-muted-foreground/30"
                    : active
                      ? "bg-brand font-semibold text-brand-foreground shadow-xs"
                      : cell.inMonth
                        ? "text-foreground hover:bg-muted/75"
                        : "text-muted-foreground/55 hover:bg-muted/50",
                )}
              >
                {cell.day}
              </button>
            )
          })}
        </div>
      </PopoverContent>
    </Popover>
  )
}
