"use client"

import { useEffect, useState, type FormEvent } from "react"
import { Activity, AlertCircle, Eye, EyeOff, Loader2, ReceiptText, ShieldCheck } from "lucide-react"
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card"
import { Input } from "@/components/ui/input"
import { Label } from "@/components/ui/label"
import { Button } from "@/components/ui/button"
import { Checkbox } from "@/components/ui/checkbox"
import { useAuth } from "@/lib/auth-context"
import { useAppVersion } from "@/lib/queries"
import { REMEMBERED_USERNAME_KEY, type ApiError } from "@/lib/api"
import { safeStorageGet } from "@/lib/utils"

const IS_DEMO_MODE = import.meta.env.VITE_DEMO_MODE === "true"
const DEMO_USERNAME = "demo"
const DEMO_PASSWORD = "demo123456"

export function LoginPage() {
  const { login } = useAuth()
  const appVersion = useAppVersion()
  const [username, setUsername] = useState(IS_DEMO_MODE ? DEMO_USERNAME : "")
  const [password, setPassword] = useState(IS_DEMO_MODE ? DEMO_PASSWORD : "")
  const [rememberMe, setRememberMe] = useState(IS_DEMO_MODE)
  const [submitting, setSubmitting] = useState(false)
  const [showPassword, setShowPassword] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const appTitle = appVersion.data?.title?.trim() || "OPS"

  useEffect(() => {
    if (IS_DEMO_MODE) return
    const savedUsername = safeStorageGet(REMEMBERED_USERNAME_KEY)
    if (savedUsername !== null) {
      setUsername(savedUsername)
      setRememberMe(true)
    }
  }, [])

  useEffect(() => {
    document.title = appTitle
  }, [appTitle])

  async function handleSubmit(e: FormEvent<HTMLFormElement>) {
    e.preventDefault()
    setError(null)
    setSubmitting(true)
    try {
      await login(username.trim(), password, rememberMe)
    } catch (err) {
      const e = err as ApiError
      if (e.status === 401) {
        setError("账号或密码错误")
      } else {
        setError(e.message || "登录失败")
      }
    } finally {
      setSubmitting(false)
    }
  }

  return (
    <div className="ops-shell ops-workspace-scroll flex min-h-screen items-center justify-center bg-background px-4 py-8">
      <div className="grid w-full max-w-4xl overflow-hidden rounded-[var(--ui-panel-radius)] border border-border bg-card shadow-[var(--ops-shadow-overlay)] lg:grid-cols-12">
        <div
          className="relative hidden flex-col justify-between overflow-hidden border-r border-border bg-muted/25 p-8 lg:col-span-6 lg:flex"
          style={{
            backgroundImage:
              "radial-gradient(circle at 12% 8%, color-mix(in srgb, var(--brand) 11%, transparent) 0%, transparent 56%), linear-gradient(to right, color-mix(in srgb, var(--border) 42%, transparent) 1px, transparent 1px), linear-gradient(to bottom, color-mix(in srgb, var(--border) 42%, transparent) 1px, transparent 1px)",
            backgroundSize: "100% 100%, 28px 28px, 28px 28px",
          }}
        >
          <div className="space-y-4">
            <div className="flex items-center gap-3">
              <span className="ops-brand-mark" aria-hidden="true">OPS</span>
              <div>
                <p className="text-sm font-semibold tracking-[-0.015em] text-foreground">{appTitle}</p>
                <p className="font-mono text-[0.6875rem] tracking-[0.16em] text-muted-foreground">OPERATIONS COMMAND</p>
              </div>
            </div>
            <div className="space-y-2 pt-2">
              <h2 className="text-2xl font-semibold tracking-[-0.025em] text-foreground">
                API 运维与经营核账工作台
              </h2>
            </div>
          </div>

          <div className="space-y-2.5 pt-6">
            <div className="flex items-start gap-3 rounded-[var(--ui-radius)] border border-border/80 bg-card/90 p-3 shadow-[var(--ops-shadow-control)]">
              <ShieldCheck className="mt-0.5 size-4 shrink-0 text-brand" />
              <div>
                <p className="text-xs font-medium text-foreground">倍率守护与自动保供</p>
              </div>
            </div>
            <div className="flex items-start gap-3 rounded-[var(--ui-radius)] border border-border/80 bg-card/90 p-3 shadow-[var(--ops-shadow-control)]">
              <Activity className="mt-0.5 size-4 shrink-0 text-success" />
              <div>
                <p className="text-xs font-medium text-foreground">号池与调度健康观测</p>
              </div>
            </div>
            <div className="flex items-start gap-3 rounded-[var(--ui-radius)] border border-border/80 bg-card/90 p-3 shadow-[var(--ops-shadow-control)]">
              <ReceiptText className="mt-0.5 size-4 shrink-0 text-warning" />
              <div>
                <p className="text-xs font-medium text-foreground">消耗与现金双轨核账</p>
              </div>
            </div>
          </div>
        </div>

        <Card className="border-0 shadow-none lg:col-span-6 lg:p-4">
          <CardHeader className="space-y-1.5">
            <div className="flex items-center gap-2.5 lg:hidden">
              <span className="ops-brand-mark" aria-hidden="true">OPS</span>
              <span className="font-mono text-[0.75rem] tracking-[0.14em] text-muted-foreground">WORKSPACE</span>
            </div>
            <CardTitle className="text-2xl">{appTitle}</CardTitle>
            <CardDescription>登录工作台</CardDescription>
          </CardHeader>
          <CardContent>
            {IS_DEMO_MODE ? (
              <div className="mb-4 flex items-center justify-between gap-2 rounded-[var(--ui-radius)] border border-brand/25 bg-brand/[0.06] px-3 py-2.5 text-xs">
                <div className="space-y-0.5">
                  <div className="flex items-center gap-1.5 font-medium text-foreground">
                    <span className="size-1.5 rounded-full bg-brand" aria-hidden="true" />
                    <span>在线演示模式（纯静态脱敏数据）</span>
                  </div>
                  <p className="text-muted-foreground">
                    演示账号：<code className="rounded bg-background/80 px-1 py-0.5 font-mono text-foreground">{DEMO_USERNAME}</code>
                    {" / "}
                    <code className="rounded bg-background/80 px-1 py-0.5 font-mono text-foreground">{DEMO_PASSWORD}</code>
                  </p>
                </div>
                <Button
                  type="button"
                  size="sm"
                  variant="ghost"
                  className="h-7 shrink-0 px-2 text-xs text-brand hover:bg-brand/10 hover:text-brand"
                  onClick={() => {
                    setUsername(DEMO_USERNAME)
                    setPassword(DEMO_PASSWORD)
                    setError(null)
                  }}
                >
                  重置填入
                </Button>
              </div>
            ) : null}
            <form onSubmit={handleSubmit} className="space-y-4">
              <div className="space-y-2">
                <Label htmlFor="username">账号</Label>
                <Input
                  id="username"
                  name="username"
                  autoComplete="username"
                  value={username}
                  onChange={(e) => setUsername(e.target.value)}
                  aria-invalid={Boolean(error)}
                  required
                  disabled={submitting}
                />
              </div>
              <div className="space-y-2">
                <Label htmlFor="password">密码</Label>
                <div className="relative">
                  <Input
                    id="password"
                    name="password"
                    type={showPassword ? "text" : "password"}
                    autoComplete="current-password"
                    value={password}
                    onChange={(e) => setPassword(e.target.value)}
                    className="pr-9"
                    aria-invalid={Boolean(error)}
                    required
                    disabled={submitting}
                  />
                  <button
                    type="button"
                    aria-label={showPassword ? "隐藏密码" : "显示密码"}
                    aria-pressed={showPassword}
                    onClick={() => setShowPassword((prev) => !prev)}
                    className="absolute inset-y-0 right-0 flex w-9 cursor-pointer items-center justify-center rounded-r-md text-muted-foreground transition-colors hover:text-foreground"
                  >
                    {showPassword ? <EyeOff className="size-4" /> : <Eye className="size-4" />}
                  </button>
                </div>
              </div>
              <div className="flex items-start gap-2.5">
                <Checkbox
                  id="remember-me"
                  name="remember_me"
                  checked={rememberMe}
                  onCheckedChange={(checked) => setRememberMe(checked === true)}
                  disabled={submitting}
                  aria-describedby="remember-me-description"
                  className="mt-0.5"
                />
                <div className="space-y-1">
                  <Label htmlFor="remember-me" className="cursor-pointer">记住密码</Label>
                  <p id="remember-me-description" className="text-xs text-muted-foreground">
                    在此设备上保持登录 30 天
                  </p>
                </div>
              </div>
              {error ? (
                <div
                  role="alert"
                  className="flex items-center gap-2 rounded-[var(--ui-radius)] border border-destructive/35 bg-destructive/10 px-3 py-2 text-xs text-destructive animate-in fade-in-0 slide-in-from-top-1 duration-150"
                >
                  <AlertCircle className="size-3.5 shrink-0" aria-hidden="true" />
                  <span>{error}</span>
                </div>
              ) : null}
              <Button type="submit" className="w-full" disabled={submitting}>
                {submitting ? (
                  <>
                    <Loader2 className="size-4 animate-spin" aria-hidden="true" />
                    <span>登录中…</span>
                  </>
                ) : (
                  "登录"
                )}
              </Button>
            </form>
          </CardContent>
        </Card>
      </div>
    </div>
  )
}
