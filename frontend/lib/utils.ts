import { clsx, type ClassValue } from 'clsx'
import { twMerge } from 'tailwind-merge'

export function cn(...inputs: ClassValue[]) {
  return twMerge(clsx(inputs))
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
