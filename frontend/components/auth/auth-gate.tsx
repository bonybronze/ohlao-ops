"use client"

import { RefreshCw, WifiOff } from "lucide-react"
import { useAuth } from "@/lib/auth-context"
import { LoginPage } from "@/components/auth/login-page"
import { Button } from "@/components/ui/button"
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card"
import type { ReactNode } from "react"

/**
 * AuthGate 把根渲染分成四态：
 *   loading       本地有 token 但还没验完 — 显示占位
 *   error         非 401 启动连接失败 — 保留凭证并提供重连入口
 *   anonymous     未登录 — 显示登录页
 *   authenticated 已登录 — 显示业务内容
 */
export function AuthGate({ children }: { children: ReactNode }) {
  const { status, connectionError, retryAuth, logout } = useAuth()

  if (status === "loading") {
    return (
      <div className="flex min-h-screen items-center justify-center text-sm text-muted-foreground">
        加载中…
      </div>
    )
  }
  if (status === "error") {
    return (
      <div className="ops-shell flex min-h-screen items-center justify-center bg-background px-4 py-8">
        <Card className="w-full max-w-md">
          <CardHeader className="space-y-1.5">
            <div className="flex items-center gap-2 text-warning">
              <WifiOff className="size-4 shrink-0" />
              <CardTitle className="text-base">服务连接暂时中断</CardTitle>
            </div>
            <CardDescription>
              未能完成会话校验，本地登录状态已保留，请检查后端服务后重试。
            </CardDescription>
          </CardHeader>
          <CardContent className="space-y-4">
            {connectionError ? (
              <p className="rounded-md border border-border bg-muted/40 px-3 py-2 text-xs text-muted-foreground">
                {connectionError}
              </p>
            ) : null}
            <div className="flex flex-wrap items-center gap-2">
              <Button type="button" onClick={retryAuth} className="gap-1.5">
                <RefreshCw className="size-3.5" />
                重新连接
              </Button>
              <Button type="button" variant="outline" onClick={logout}>
                返回登录页
              </Button>
            </div>
          </CardContent>
        </Card>
      </div>
    )
  }
  if (status === "anonymous") {
    return <LoginPage />
  }
  return <>{children}</>
}
