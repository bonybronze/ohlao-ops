import { clsx, type ClassValue } from 'clsx'
import { twMerge } from 'tailwind-merge'

export function cn(...inputs: ClassValue[]) {
  return twMerge(clsx(inputs))
}

export function prefersReducedMotion(): boolean {
  if (typeof window === 'undefined' || typeof window.matchMedia !== 'function') {
    return true
  }
  return window.matchMedia('(prefers-reduced-motion: reduce)').matches
}

/** 安全读取浏览器 Storage，隐私模式或配额受限时静默返回 null。 */
export function safeStorageGet(key: string, storage: 'local' | 'session' = 'local'): string | null {
  if (typeof window === 'undefined') return null
  try {
    const store = storage === 'session' ? window.sessionStorage : window.localStorage
    return store.getItem(key)
  } catch {
    return null
  }
}

/** 安全写入浏览器 Storage，忽略隐私模式或配额异常。 */
export function safeStorageSet(key: string, value: string, storage: 'local' | 'session' = 'local'): void {
  if (typeof window === 'undefined') return
  try {
    const store = storage === 'session' ? window.sessionStorage : window.localStorage
    store.setItem(key, value)
  } catch {
    // 忽略无痕模式或存储受限策略异常
  }
}

/** 安全移除浏览器 Storage 键，忽略隐私模式或存储受限异常。 */
export function safeStorageRemove(key: string, storage: 'local' | 'session' = 'local'): void {
  if (typeof window === 'undefined') return
  try {
    const store = storage === 'session' ? window.sessionStorage : window.localStorage
    store.removeItem(key)
  } catch {
    // ignore
  }
}

/** 仅放行 http: / https: 协议的外部链接，阻断 javascript:/data:/vbscript: 等危险协议。 */
export function safeExternalURL(raw?: string | null): string | null {
  const value = (raw ?? '').trim()
  if (!value) return null
  try {
    const u = new URL(value)
    if (u.protocol === 'http:' || u.protocol === 'https:') return u.toString()
  } catch {
    return null
  }
  return null
}

/** 校验自动提交表单的目标地址：仅允许 http:/https: 且严禁指向当前站点同源域（防止诱导跨站自提交 CSRF）。 */
export function safeExternalFormAction(raw?: string | null): string | null {
  const safe = safeExternalURL(raw)
  if (!safe) return null
  try {
    const target = new URL(safe)
    if (typeof window !== 'undefined' && window.location?.origin) {
      if (target.origin.toLowerCase() === window.location.origin.toLowerCase()) {
        return null
      }
    }
    return target.toString()
  } catch {
    return null
  }
}
