/**
 * 表单文本解析与本地日期时间转换公共纯函数。
 */

/** 按换行或英文逗号切分文本并清理空白与空项。 */
export function splitLines(value: string): string[] {
  return value
    .split(/\r?\n|,/)
    .map((item) => item.trim())
    .filter(Boolean)
}

/** 解析可选整数字段；空字符串返回 undefined，非法输入抛出提示错误。 */
export function optionalInt(value: string): number | undefined {
  const trimmed = value.trim()
  if (!trimmed) return undefined
  const n = Number(trimmed)
  if (!Number.isFinite(n)) throw new Error("请输入有效整数")
  return Math.trunc(n)
}

/** 解析可选浮点数字段；空字符串返回 undefined，非法输入抛出提示错误。 */
export function optionalFloat(value: string): number | undefined {
  const trimmed = value.trim()
  if (!trimmed) return undefined
  const n = Number(trimmed)
  if (!Number.isFinite(n)) throw new Error("请输入有效数字")
  return n
}

/** 将 ISO 时间字符串转为 `<input type="datetime-local">` 所需的本地时间字符串。 */
export function toDateTimeLocal(iso: string): string {
  if (!iso) return ""
  const d = new Date(iso)
  if (Number.isNaN(d.getTime())) return ""
  const pad = (n: number) => String(n).padStart(2, "0")
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}T${pad(d.getHours())}:${pad(d.getMinutes())}`
}

/** 将 `<input type="datetime-local">` 字符串转为 ISO 8601；空值返回 undefined。 */
export function localDateTimeToISO(value: string): string | undefined {
  if (!value.trim()) return undefined
  const d = new Date(value)
  if (Number.isNaN(d.getTime())) throw new Error("过期时间格式无效")
  return d.toISOString()
}
