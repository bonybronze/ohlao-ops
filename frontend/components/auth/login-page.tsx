"use client"

import { useEffect, useState, type FormEvent } from "react"
import { Activity, Eye, EyeOff, ReceiptText, ShieldCheck } from "lucide-react"
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card"
import { Input } from "@/components/ui/input"
import { Label } from "@/components/ui/label"
import { Button } from "@/components/ui/button"
import { Checkbox } from "@/components/ui/checkbox"
import { useAuth } from "@/lib/auth-context"
import { useAppVersion } from "@/lib/queries"
import { REMEMBERED_USERNAME_KEY, type ApiError } from "@/lib/api"

export function LoginPage() {
  const { login } = useAuth()
  const appVersion = useAppVersion()
  const [username, setUsername] = useState("")
  const [password, setPassword] = useState("")
  const [rememberMe, setRememberMe] = useState(false)
  const [submitting, setSubmitting] = useState(false)
  const [showPassword, setShowPassword] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const appTitle = appVersion.data?.title?.trim() || "OHLao Ops"

  useEffect(() => {
    const savedUsername = window.localStorage.getItem(REMEMBERED_USERNAME_KEY)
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
      <div className="grid w-full max-w-4xl overflow-hidden rounded-[var(--ui-panel-radius)] border border-border bg-card shadow-sm lg:grid-cols-12">
        <div className="hidden flex-col justify-between border-r border-border bg-muted/25 p-8 lg:col-span-6 lg:flex">
          <div className="space-y-4">
            <div className="flex items-center gap-3">
              <span className="ops-brand-mark" aria-hidden="true">OPS</span>
              <div>
                <p className="text-sm font-semibold tracking-tight text-foreground">{appTitle}</p>
                <p className="font-mono text-[10px] tracking-[0.14em] text-muted-foreground">OPERATIONS COMMAND</p>
              </div>
            </div>
            <div className="space-y-2 pt-2">
              <h2 className="text-2xl font-semibold tracking-tight text-foreground">
                上游渠道观测与经营对账控制台
              </h2>
              <p className="text-xs leading-5 text-muted-foreground">
                统一管理多上游渠道余额快照、倍率倒挂守卫与双轨财务核账，为日常调度提供可验证的实时基线。
              </p>
            </div>
          </div>

          <div className="space-y-3 pt-6">
            <div className="flex items-start gap-3 rounded-[var(--ui-radius)] border border-border/70 bg-background/70 p-3">
              <ShieldCheck className="mt-0.5 size-4 shrink-0 text-brand" />
              <div>
                <p className="text-xs font-medium text-foreground">倍率守护与自动隔离</p>
                <p className="mt-0.5 text-[11px] text-muted-foreground">结合采购折扣折算真实毛利，倒挂自动暂停并发出告警</p>
              </div>
            </div>
            <div className="flex items-start gap-3 rounded-[var(--ui-radius)] border border-border/70 bg-background/70 p-3">
              <Activity className="mt-0.5 size-4 shrink-0 text-success" />
              <div>
                <p className="text-xs font-medium text-foreground">号池与调度健康观测</p>
                <p className="mt-0.5 text-[11px] text-muted-foreground">实时汇总分发成功率、首字延迟与队列并发水位</p>
              </div>
            </div>
            <div className="flex items-start gap-3 rounded-[var(--ui-radius)] border border-border/70 bg-background/70 p-3">
              <ReceiptText className="mt-0.5 size-4 shrink-0 text-warning" />
              <div>
                <p className="text-xs font-medium text-foreground">消耗与现金双轨对账</p>
                <p className="mt-0.5 text-[11px] text-muted-foreground">严格区分账面消耗利润与实际现金流结余，防止数据幻觉</p>
              </div>
            </div>
          </div>
        </div>

        <Card className="border-0 shadow-none lg:col-span-6 lg:p-4">
          <CardHeader className="space-y-1.5">
            <div className="flex items-center gap-2.5 lg:hidden">
              <span className="ops-brand-mark" aria-hidden="true">OPS</span>
              <span className="font-mono text-[10px] tracking-[0.14em] text-muted-foreground">WORKSPACE</span>
            </div>
            <CardTitle className="text-2xl">{appTitle}</CardTitle>
            <CardDescription>登录后台，管理上游、余额、倍率和通知。</CardDescription>
          </CardHeader>
          <CardContent>
            <form onSubmit={handleSubmit} className="space-y-4">
              <div className="space-y-2">
                <Label htmlFor="username">账号</Label>
                <Input
                  id="username"
                  name="username"
                  autoComplete="username"
                  value={username}
                  onChange={(e) => setUsername(e.target.value)}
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
                    required
                    disabled={submitting}
                  />
                  <button
                    type="button"
                    aria-label={showPassword ? "隐藏密码" : "显示密码"}
                    onClick={() => setShowPassword((prev) => !prev)}
                    className="absolute inset-y-0 right-0 flex w-9 items-center justify-center text-muted-foreground hover:text-foreground"
                    tabIndex={-1}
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
                <p className="text-sm text-destructive" role="alert">
                  {error}
                </p>
              ) : null}
              <Button type="submit" className="w-full" disabled={submitting}>
                {submitting ? "登录中…" : "登录"}
              </Button>
            </form>
          </CardContent>
        </Card>
      </div>
    </div>
  )
}
