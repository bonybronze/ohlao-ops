/**
 * 表单文本解析与本地日期时间转换公共纯函数。
 */

/** 归一化全角字符、零宽字符与常见粘贴修饰符。 */
export function normalizeForgivingNumberText(value: string): string {
  return value
    .replace(/[\u200B-\u200D\uFEFF]/g, "")
    .replace(/[\uFF01-\uFF5E]/g, (ch) => String.fromCharCode(ch.charCodeAt(0) - 0xfee0))
    .replace(/\u3000/g, " ")
    .replace(/[，,]/g, "")
    .replace(/^[¥￥$]+/, "")
    .replace(/[×xX]+$/, "")
    .trim()
}

/** 宽容清洗 API Key / Token：去零宽字符、全角空白与误粘贴的 Bearer 前缀。 */
export function normalizeSecretInput(value: string): string {
  return value
    .replace(/[\u200B-\u200D\uFEFF]/g, "")
    .replace(/\u3000/g, " ")
    .trim()
    .replace(/^Bearer\s+/i, "")
    .trim()
}

/** 按换行、中英文逗号、顿号或分号切分文本并清理空白与空项。 */
export function splitLines(value: string): string[] {
  return value
    .replace(/[\u200B-\u200D\uFEFF]/g, "")
    .split(/\r?\n|[,，、;；]/)
    .map((item) => item.trim())
    .filter(Boolean)
}

/** 解析可选整数字段；空字符串返回 undefined，非法输入抛出提示错误。 */
export function optionalInt(value: string): number | undefined {
  const trimmed = normalizeForgivingNumberText(value)
  if (!trimmed) return undefined
  const n = Number(trimmed)
  if (!Number.isFinite(n)) throw new Error("请输入有效整数")
  return Math.trunc(n)
}

/** 解析可选浮点数字段；空字符串返回 undefined，非法输入抛出提示错误。 */
export function optionalFloat(value: string): number | undefined {
  const trimmed = normalizeForgivingNumberText(value)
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
