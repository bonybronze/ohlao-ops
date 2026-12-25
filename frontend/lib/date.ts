import { dateTime, relativeTime } from "@/lib/format"

export const SHANGHAI_TIME_ZONE = "Asia/Shanghai"

const SHANGHAI_DATE_FORMATTER = new Intl.DateTimeFormat("en-CA", {
  timeZone: SHANGHAI_TIME_ZONE,
  year: "numeric",
  month: "2-digit",
  day: "2-digit",
})

const SHANGHAI_DEFAULT_TIME_FORMATTER = new Intl.DateTimeFormat("zh-CN", {
  timeZone: SHANGHAI_TIME_ZONE,
  hour: "2-digit",
  minute: "2-digit",
  second: "2-digit",
  hour12: false,
})

export { dateTime, relativeTime }

export function isFutureTime(value?: string | null): boolean {
  if (!value) return false
  const time = new Date(value).getTime()
  return Number.isFinite(time) && time > Date.now()
}

/** 返回上海时区（Asia/Shanghai）的 YYYY-MM-DD 日期字符串。 */
export function shanghaiDate(offsetDays = 0, baseDate: Date = new Date()): string {
  const target = new Date(baseDate.getTime())
  target.setDate(target.getDate() + offsetDays)
  return SHANGHAI_DATE_FORMATTER.format(target)
}

/** 返回上海时区今天的 YYYY-MM-DD 日期字符串。 */
export function todayShanghaiDate(): string {
  return shanghaiDate(0)
}

/** 返回上海时区的 YYYY-MM 月份字符串。 */
export function shanghaiMonth(offsetMonths = 0): string {
  const today = todayShanghaiDate()
  const [year, month] = today.split("-").map(Number)
  const dt = new Date(Date.UTC(year, month - 1 + offsetMonths, 1))
  return `${dt.getUTCFullYear()}-${String(dt.getUTCMonth() + 1).padStart(2, "0")}`
}

/** 按上海时区格式化时间（默认 HH:mm:ss）。 */
export function formatShanghaiTime(
  value: Date | string | number = new Date(),
  options?: Intl.DateTimeFormatOptions,
): string {
  const date = value instanceof Date ? value : new Date(value)
  if (Number.isNaN(date.getTime())) return "—"
  if (!options) {
    return SHANGHAI_DEFAULT_TIME_FORMATTER.format(date)
  }
  return date.toLocaleTimeString("zh-CN", {
    hour: "2-digit",
    minute: "2-digit",
    second: "2-digit",
    hour12: false,
    timeZone: SHANGHAI_TIME_ZONE,
    ...options,
  })
}

/** 对有限数字保留 4 位小数；空值或非有限值回退为 0。 */
export function safeRound4(value?: number | null): number {
  return value != null && Number.isFinite(value) ? Number(value.toFixed(4)) : 0
}
