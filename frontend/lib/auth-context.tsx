import {
  createContext,
  useCallback,
  useContext,
  useEffect,
  useMemo,
  useRef,
  useState,
  type ReactNode,
} from "react"
import {
  apiFetch,
  getToken,
  setToken,
  setUnauthorizedHandler,
  subscribeTokenStorage,
  REMEMBERED_USERNAME_KEY,
  type ApiError,
} from "@/lib/api"
import { resetQuerySnapshotCache } from "@/lib/queries"
import { safeStorageRemove, safeStorageSet } from "@/lib/utils"

export type AuthStatus = "loading" | "anonymous" | "authenticated" | "error"
export type AuthRole = "admin" | "viewer"

export interface LoginResult {
  requiresTotp?: boolean
}

interface AuthContextValue {
  status: AuthStatus
  username: string | null
  role: AuthRole
  isViewer: boolean
  totpEnabled: boolean
  /** 后端关闭了鉴权（AUTH_ENABLED=false），整套 UI 当作"已登录"渲染。 */
  authDisabled: boolean
  connectionError: string | null
  login: (
    username: string,
    password: string,
    rememberMe: boolean,
    secondFactor?: { totpCode?: string; recoveryCode?: string },
  ) => Promise<LoginResult>
  logout: () => void
  retryAuth: () => void
}

const AuthContext = createContext<AuthContextValue | null>(null)

interface LoginResponse {
  token?: string
  expires_at?: number
  username: string
  role?: AuthRole
  totp_enabled?: boolean
  requires_totp?: boolean
  auth_disabled?: boolean
}

interface MeResponse {
  username: string
  role?: AuthRole
  totp_enabled?: boolean
  auth_disabled?: boolean
}

export function AuthProvider({ children }: { children: ReactNode }) {
  // 启动时无论有没有 token 都先 /auth/me 探测一次，因为后端可能开了"无鉴权模式"。
  const [status, setStatus] = useState<AuthStatus>("loading")
  const [username, setUsername] = useState<string | null>(null)
  const [role, setRole] = useState<AuthRole>("admin")
  const [totpEnabled, setTotpEnabled] = useState(false)
  const [authDisabled, setAuthDisabled] = useState(false)
  const [connectionError, setConnectionError] = useState<string | null>(null)
  const sessionEpochRef = useRef(0)
  const abortControllerRef = useRef<AbortController | null>(null)
  const authDisabledRef = useRef(false)
  const lastTokenRef = useRef<string | null>(getToken())

  const verifySession = useCallback(async () => {
    abortControllerRef.current?.abort()
    const controller = new AbortController()
    abortControllerRef.current = controller
    const epoch = ++sessionEpochRef.current

    try {
      const me = await apiFetch<MeResponse>("/auth/me", {
        skipAuthErrorHandler: true,
        signal: controller.signal,
      })
      if (epoch !== sessionEpochRef.current || controller.signal.aborted) return
      if (me.auth_disabled) {
        // 后端关了鉴权：清掉本地任何遗留 token，避免下次开启时困惑
        lastTokenRef.current = null
        setToken(null)
        authDisabledRef.current = true
        setAuthDisabled(true)
        setUsername(me.username)
        setRole("admin")
        setTotpEnabled(false)
        setConnectionError(null)
        setStatus("authenticated")
        return
      }
      // 后端开启鉴权：me 成功说明现有 token 仍有效
      authDisabledRef.current = false
      setAuthDisabled(false)
      setUsername(me.username)
      setRole(me.role === "viewer" ? "viewer" : "admin")
      setTotpEnabled(Boolean(me.totp_enabled))
      setConnectionError(null)
      setStatus("authenticated")
    } catch (error) {
      if (epoch !== sessionEpochRef.current || controller.signal.aborted) return
      const apiErr = error as ApiError
      if ((error as { name?: string })?.name === "AbortError") return
      // 只有明确的 401 才清除凭证，临时断网或服务错误保留凭证并提供明确重连入口。
      if (apiErr?.status === 401) {
        lastTokenRef.current = null
        setToken(null)
        resetQuerySnapshotCache()
        setUsername(null)
        setConnectionError(null)
        setStatus("anonymous")
        return
      }
      setUsername(null)
      setConnectionError(apiErr?.message || "无法连接服务，请稍后重试")
      setStatus("error")
    }
  }, [])

  useEffect(() => {
    void verifySession()
    return () => {
      sessionEpochRef.current += 1
      abortControllerRef.current?.abort()
    }
  }, [verifySession])

  // 注册全局 401 回调：让 apiFetch 在任何业务请求 401 时把我们打回登录页。
  // 鉴权关闭时不可能拿到 401，这里也无害。
  useEffect(() => {
    setUnauthorizedHandler(() => {
      sessionEpochRef.current += 1
      abortControllerRef.current?.abort()
      lastTokenRef.current = null
      resetQuerySnapshotCache()
      setUsername(null)
      setConnectionError(null)
      setStatus("anonymous")
    })
    return () => setUnauthorizedHandler(null)
  }, [])

  // 跨标签页登录/登出状态同步：响应 localStorage token 变更并清理失效缓存。
  useEffect(() => {
    return subscribeTokenStorage((nextToken) => {
      if (authDisabledRef.current) return
      if (nextToken === lastTokenRef.current) return
      lastTokenRef.current = nextToken
      if (!nextToken) {
        sessionEpochRef.current += 1
        abortControllerRef.current?.abort()
        resetQuerySnapshotCache()
        setUsername(null)
        setConnectionError(null)
        setStatus("anonymous")
        return
      }
      resetQuerySnapshotCache()
      setConnectionError(null)
      setStatus("loading")
      void verifySession()
    })
  }, [verifySession])

  const login = useCallback(
    async (
      u: string,
      p: string,
      rememberMe: boolean,
      secondFactor?: { totpCode?: string; recoveryCode?: string },
    ): Promise<LoginResult> => {
      const res = await apiFetch<LoginResponse>("/auth/login", {
        method: "POST",
        body: JSON.stringify({
          username: u,
          password: p,
          remember_me: rememberMe,
          totp_code: secondFactor?.totpCode || undefined,
          recovery_code: secondFactor?.recoveryCode || undefined,
        }),
        skipAuthErrorHandler: true,
      })
      if (res.requires_totp && !res.token) {
        return { requiresTotp: true }
      }
      sessionEpochRef.current += 1
      abortControllerRef.current?.abort()
      if (res.token) {
        lastTokenRef.current = res.token
        setToken(res.token, rememberMe)
      }
      if (rememberMe && res.token) {
        safeStorageSet(REMEMBERED_USERNAME_KEY, res.username)
      } else {
        safeStorageRemove(REMEMBERED_USERNAME_KEY)
      }
      if (res.auth_disabled) {
        authDisabledRef.current = true
        setAuthDisabled(true)
        setRole("admin")
        setTotpEnabled(false)
      } else {
        authDisabledRef.current = false
        setAuthDisabled(false)
        setRole(res.role === "viewer" ? "viewer" : "admin")
        setTotpEnabled(Boolean(res.totp_enabled))
      }
      setUsername(res.username)
      setConnectionError(null)
      setStatus("authenticated")
      return { requiresTotp: false }
    },
    [],
  )

  const logout = useCallback(() => {
    // 鉴权关闭时 logout 按钮在 UI 上不会展示，这里仍保留兜底逻辑
    sessionEpochRef.current += 1
    abortControllerRef.current?.abort()
    apiFetch("/auth/logout", { method: "POST", skipAuthErrorHandler: true }).catch(() => {})
    lastTokenRef.current = null
    setToken(null)
    resetQuerySnapshotCache()
    setUsername(null)
    setConnectionError(null)
    setStatus("anonymous")
  }, [])

  const retryAuth = useCallback(() => {
    setConnectionError(null)
    setStatus("loading")
    void verifySession()
  }, [verifySession])

  const value = useMemo(
    () => ({
      status,
      username,
      role,
      isViewer: role === "viewer" && !authDisabled,
      totpEnabled,
      authDisabled,
      connectionError,
      login,
      logout,
      retryAuth,
    }),
    [status, username, role, totpEnabled, authDisabled, connectionError, login, logout, retryAuth],
  )
  return <AuthContext.Provider value={value}>{children}</AuthContext.Provider>
}

export function useAuth(): AuthContextValue {
  const ctx = useContext(AuthContext)
  if (!ctx) {
    throw new Error("useAuth must be used within AuthProvider")
  }
  return ctx
}
