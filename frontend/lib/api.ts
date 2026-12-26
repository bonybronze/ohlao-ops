/**
 * 极简后端 API 客户端：自动附带 Authorization 头，401 触发全局登出。
 *
 * 设计目标：
 *   - 不引入 axios，沿用浏览器自带 fetch
 *   - 记住登录时 token 存 localStorage，否则只存 sessionStorage
 *   - 401 时触发 onUnauthorized，让上层清空 state、回到登录页
 */

import { withAppBase } from "@/lib/base-path"
import { safeStorageGet, safeStorageRemove, safeStorageSet } from "@/lib/utils"

const TOKEN_KEY = "uh_token"
export const REMEMBERED_USERNAME_KEY = "uh_remembered_username"

function resolveApiUrl(path: string): string {
  if (path.startsWith("http://") || path.startsWith("https://")) {
    return path
  }
  if (path.startsWith("/api")) {
    return withAppBase(path)
  }
  return withAppBase(`/api${path.startsWith("/") ? path : `/${path}`}`)
}

let unauthorizedHandler: (() => void) | null = null
let tokenLoaded = false
let cachedToken: string | null = null
let storageListenerRegistered = false

function isTestRuntime(): boolean {
  return typeof import.meta !== "undefined" && import.meta.env?.MODE === "test"
}

function readTokenFromStorage(): string | null {
  return safeStorageGet(TOKEN_KEY, "session") ?? safeStorageGet(TOKEN_KEY, "local")
}

function ensureTokenStorageListener() {
  if (isTestRuntime() || storageListenerRegistered || typeof window === "undefined") return
  storageListenerRegistered = true
  window.addEventListener("storage", (event: StorageEvent) => {
    if (event.key !== null && event.key !== TOKEN_KEY) return
    cachedToken = readTokenFromStorage()
    tokenLoaded = true
  })
}

export function resetTokenMirrorForTest() {
  tokenLoaded = false
  cachedToken = null
}

export function setUnauthorizedHandler(fn: (() => void) | null) {
  unauthorizedHandler = fn
}

export function getToken(): string | null {
  if (typeof window === "undefined") return null
  if (isTestRuntime()) {
    return readTokenFromStorage()
  }
  ensureTokenStorageListener()
  if (!tokenLoaded) {
    cachedToken = readTokenFromStorage()
    tokenLoaded = true
  }
  return cachedToken
}

export function setToken(token: string | null, rememberMe = true) {
  if (typeof window === "undefined") return
  ensureTokenStorageListener()
  if (token) {
    const target = rememberMe ? "local" : "session"
    const other = rememberMe ? "session" : "local"
    safeStorageSet(TOKEN_KEY, token, target)
    safeStorageRemove(TOKEN_KEY, other)
    cachedToken = token
  } else {
    safeStorageRemove(TOKEN_KEY, "local")
    safeStorageRemove(TOKEN_KEY, "session")
    cachedToken = null
  }
  tokenLoaded = true
}

/** 通知全局已注册的 unauthorizedHandler：清 token 并触发回到登录页。 */
export function notifyUnauthorized() {
  setToken(null)
  unauthorizedHandler?.()
}

/** 仅当当前 token 仍与发请求时的快照一致时触发全局登出，避免并发/慢请求 401 误杀新登录会话。 */
export function notifyUnauthorizedIfTokenMatches(requestToken: string | null): boolean {
  if (getToken() !== requestToken) {
    return false
  }
  notifyUnauthorized()
  return true
}

/** 监听跨标签页 localStorage 中的 token 变更事件并同步内存镜像。 */
export function subscribeTokenStorage(listener: (token: string | null) => void): () => void {
  if (typeof window === "undefined") return () => {}
  const onStorage = (event: StorageEvent) => {
    if (event.key !== null && event.key !== TOKEN_KEY) return
    const nextToken = readTokenFromStorage()
    cachedToken = nextToken
    tokenLoaded = true
    listener(nextToken)
  }
  window.addEventListener("storage", onStorage)
  return () => window.removeEventListener("storage", onStorage)
}

export interface ApiError extends Error {
  status: number
  body?: unknown
}

// Browser tab only. Never use localStorage as a live request target while a form is open.
let requestInstance: string | null = null
export function getRequestInstance() { return requestInstance }
export function setRequestInstance(id: string | null) {
  requestInstance = id
}

export interface FetchOptions extends RequestInit {
  // 标记是登录请求本身，不要在 401 时触发登出回调（让 LoginPage 自己显示错误）。
  skipAuthErrorHandler?: boolean
  /** Abort a request that cannot finish within the caller's expected window. */
  timeoutMs?: number
}

export type DemoTransport = <T = unknown>(path: string, options?: FetchOptions) => Promise<T>

let demoTransport: DemoTransport | null = null

export function registerDemoTransport(handler: DemoTransport | null) {
  demoTransport = handler
}

/**
 * apiFetch 自动拼 /api 前缀、加 Authorization 头、统一解包 { data } 或抛错。
 */
export async function apiFetch<T = unknown>(
  path: string,
  options: FetchOptions = {},
): Promise<T> {
  if (import.meta.env.VITE_DEMO_MODE === "true" && demoTransport) {
    return demoTransport<T>(path, options)
  }

  const url = resolveApiUrl(path)

  const headers = new Headers(options.headers)
  if (requestInstance && !headers.has("X-OPS-Instance")) headers.set("X-OPS-Instance", requestInstance)
  headers.set("Accept", "application/json")
  if (options.body && !headers.has("Content-Type")) {
    headers.set("Content-Type", "application/json")
  }
  const requestToken = getToken()
  if (requestToken && !headers.has("Authorization")) {
    headers.set("Authorization", `Bearer ${requestToken}`)
  }

  const { skipAuthErrorHandler, timeoutMs, ...requestOptions } = options
  const timeoutController = timeoutMs && timeoutMs > 0 ? new AbortController() : null
  let timeoutHandle: ReturnType<typeof setTimeout> | undefined
  let removeParentAbort: (() => void) | undefined
  if (timeoutController) {
    timeoutHandle = setTimeout(() => timeoutController.abort(), timeoutMs)
    if (requestOptions.signal) {
      const abortFromParent = () => timeoutController.abort()
      if (requestOptions.signal.aborted) {
        timeoutController.abort()
      } else {
        requestOptions.signal.addEventListener("abort", abortFromParent, { once: true })
        removeParentAbort = () => requestOptions.signal?.removeEventListener("abort", abortFromParent)
      }
    }
  }

  let res: Response
  try {
    res = await fetch(url, {
      ...requestOptions,
      headers,
      signal: timeoutController?.signal ?? requestOptions.signal,
    })
  } catch (error) {
    if (timeoutController?.signal.aborted && !requestOptions.signal?.aborted) {
      const seconds = Math.max(1, Math.ceil((timeoutMs ?? 0) / 1000))
      throw new Error(`请求超时（${seconds} 秒）`)
    }
    throw error
  } finally {
    if (timeoutHandle) clearTimeout(timeoutHandle)
    removeParentAbort?.()
  }

  if (res.status === 401 && !skipAuthErrorHandler) {
    notifyUnauthorizedIfTokenMatches(requestToken)
  }

  let body: unknown = undefined
  const text = await res.text()
  if (text) {
    try {
      body = JSON.parse(text)
    } catch {
      body = text
    }
  }

  if (!res.ok) {
    const err: ApiError = Object.assign(
      new Error(
        (body as { error?: string })?.error ??
          (typeof body === "string" ? body : `HTTP ${res.status}`),
      ),
      { status: res.status, body },
    )
    throw err
  }

  // 习惯上后端返回 { data }，但部分端点直接返回扁平 JSON。两种都兼容。
  if (body && typeof body === "object" && "data" in (body as Record<string, unknown>)) {
    return (body as { data: T }).data
  }
  return body as T
}

export async function apiDownload(path: string): Promise<Blob> {
  const url = resolveApiUrl(path)
  const headers = new Headers({ Accept: "application/octet-stream" })
  if (requestInstance) headers.set("X-OPS-Instance", requestInstance)
  const requestToken = getToken()
  if (requestToken) headers.set("Authorization", `Bearer ${requestToken}`)
  const res = await fetch(url, { headers })
  if (res.status === 401) notifyUnauthorizedIfTokenMatches(requestToken)
  if (!res.ok) throw new Error(`HTTP ${res.status}`)
  return res.blob()
}
