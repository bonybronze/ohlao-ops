import { useEffect, useState, type FormEvent } from "react"
import { Activity, AlertCircle, ArrowLeft, ArrowRight, Check, Eye, EyeOff, KeyRound, Loader2, ReceiptText, ShieldCheck } from "lucide-react"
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
  const [succeeded, setSucceeded] = useState(false)
  const [showPassword, setShowPassword] = useState(false)
  const [totpRequired, setTotpRequired] = useState(false)
  const [totpCode, setTotpCode] = useState("")
  const [recoveryCode, setRecoveryCode] = useState("")
  const [useRecoveryMode, setUseRecoveryMode] = useState(false)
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
      const secondFactor = totpRequired
        ? useRecoveryMode
          ? { recoveryCode: recoveryCode.trim() }
          : { totpCode: totpCode.trim() }
        : undefined
      const result = await login(username.trim(), password, rememberMe, secondFactor)
      if (result?.requiresTotp) {
        setTotpRequired(true)
        setError(null)
        return
      }
      setSucceeded(true)
    } catch (err) {
      const e = err as ApiError
      if (e.status === 401) {
        setError(totpRequired ? (useRecoveryMode ? "恢复码无效或已使用" : "动态验证码错误或已过期") : "账号或密码错误")
      } else {
        setError(e.message || "登录失败")
      }
    } finally {
      setSubmitting(false)
    }
  }

  return (
    <div className="ops-shell ops-login ops-workspace-scroll relative flex min-h-dvh items-center justify-center overflow-hidden px-4 py-8 sm:px-6">
      <div data-ui-spotlight="soft" className="ops-login-card relative z-10 grid w-full max-w-4xl overflow-hidden lg:grid-cols-12">
        <div className="ops-login-brand relative hidden flex-col justify-between overflow-hidden p-9 lg:col-span-6 lg:flex">
          <div className="space-y-4">
            <div className="flex items-center gap-3">
              <span className="ops-brand-mark" aria-hidden="true">OPS</span>
              <div>
                <p className="text-sm font-semibold tracking-[-0.015em] text-foreground">{appTitle}</p>
                <p className="font-mono ops-text-2xs tracking-[0.16em] text-muted-foreground">OPERATIONS COMMAND</p>
              </div>
            </div>
            <div className="space-y-2 pt-2">
              <h2 className="text-[1.7rem] leading-tight font-semibold tracking-[-0.03em] text-foreground">
                API 运维与<br />经营核账工作台
              </h2>
              <p className="max-w-xs text-sm leading-relaxed text-muted-foreground">
                倍率、号池、双轨账，一处看清。登录后继续今天的运营。
              </p>
            </div>
          </div>

          <div className="space-y-2.5 pt-6">
            <div data-ui-spotlight="soft" className="ops-login-feature flex items-center gap-3 p-3">
              <span className="ops-login-feature-icon text-brand"><ShieldCheck className="size-4" /></span>
              <div>
                <p className="text-xs font-medium text-foreground">倍率守护与自动保供</p>
              </div>
            </div>
            <div data-ui-spotlight="soft" className="ops-login-feature flex items-center gap-3 p-3">
              <span className="ops-login-feature-icon text-success"><Activity className="size-4" /></span>
              <div>
                <p className="text-xs font-medium text-foreground">号池与调度健康观测</p>
              </div>
            </div>
            <div data-ui-spotlight="soft" className="ops-login-feature flex items-center gap-3 p-3">
              <span className="ops-login-feature-icon text-warning"><ReceiptText className="size-4" /></span>
              <div>
                <p className="text-xs font-medium text-foreground">消耗与现金双轨核账</p>
              </div>
            </div>
          </div>
        </div>

        <Card className="ops-login-form border-0 bg-transparent shadow-none lg:col-span-6 lg:p-5">
          <CardHeader className="space-y-1.5">
            <div className="flex items-center gap-2.5 lg:hidden">
              <span className="ops-brand-mark" aria-hidden="true">OPS</span>
              <span className="font-mono text-xs tracking-[0.14em] text-muted-foreground">WORKSPACE</span>
            </div>
            <CardTitle className="text-[1.65rem] tracking-[-0.03em]">{appTitle}</CardTitle>
            <CardDescription>登录工作台</CardDescription>
          </CardHeader>
          <CardContent>
            {IS_DEMO_MODE ? (
              <div className="mb-4 flex items-center justify-between gap-2 ops-radius border border-brand/25 bg-brand/[0.06] px-3 py-2.5 text-xs">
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
            <form onSubmit={handleSubmit} className={`space-y-4 ${error ? "ops-login-shake" : ""}`}>
              {totpRequired ? (
                <div className="space-y-4">
                  <div className="flex items-center justify-between gap-2 ops-radius border border-brand/25 bg-brand/[0.06] px-3 py-2.5 text-xs">
                    <div className="flex items-center gap-2 text-foreground">
                      <KeyRound className="size-3.5 shrink-0 text-brand" aria-hidden="true" />
                      <span>已开启双因素认证（{username.trim()}）</span>
                    </div>
                    <button
                      type="button"
                      onClick={() => {
                        setTotpRequired(false)
                        setTotpCode("")
                        setRecoveryCode("")
                        setUseRecoveryMode(false)
                        setError(null)
                      }}
                      className="inline-flex cursor-pointer items-center gap-1 text-xs text-muted-foreground transition-colors hover:text-foreground"
                    >
                      <ArrowLeft className="size-3" aria-hidden="true" />
                      返回
                    </button>
                  </div>

                  {useRecoveryMode ? (
                    <div className="space-y-2">
                      <Label htmlFor="recovery-code">一次性恢复码</Label>
                      <Input
                        id="recovery-code"
                        name="recovery_code"
                        autoComplete="one-time-code"
                        value={recoveryCode}
                        onChange={(e) => setRecoveryCode(e.target.value)}
                        aria-invalid={Boolean(error)}
                        required
                        disabled={submitting}
                        placeholder="XXXX-XXXX-XX"
                        className="ops-login-input h-11 font-mono"
                      />
                    </div>
                  ) : (
                    <div className="space-y-2">
                      <Label htmlFor="totp-code">6 位动态验证码</Label>
                      <Input
                        id="totp-code"
                        name="totp_code"
                        inputMode="numeric"
                        autoComplete="one-time-code"
                        value={totpCode}
                        onChange={(e) => setTotpCode(e.target.value)}
                        aria-invalid={Boolean(error)}
                        required
                        disabled={submitting}
                        placeholder="输入验证器 6 位数字"
                        className="ops-login-input h-11 font-mono tracking-widest"
                      />
                    </div>
                  )}

                  <div className="flex items-center justify-end">
                    <button
                      type="button"
                      onClick={() => {
                        setUseRecoveryMode((prev) => !prev)
                        setError(null)
                      }}
                      className="cursor-pointer text-xs text-brand hover:underline"
                    >
                      {useRecoveryMode ? "改用 6 位动态验证码" : "无法使用验证器？改用恢复码"}
                    </button>
                  </div>
                </div>
              ) : (
                <>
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
                      placeholder="输入账号"
                      className="ops-login-input h-11"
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
                        className="ops-login-input h-11 pr-10" placeholder="输入密码"
                        aria-invalid={Boolean(error)}
                        required
                        disabled={submitting}
                      />
                      <button
                        type="button"
                        aria-label={showPassword ? "隐藏密码" : "显示密码"}
                        aria-pressed={showPassword}
                        onClick={() => setShowPassword((prev) => !prev)}
                        className="absolute inset-y-0 right-0 flex w-10 cursor-pointer items-center justify-center text-muted-foreground transition-colors hover:text-foreground"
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
                </>
              )}
              {error ? (
                <div
                  role="alert"
                  className="flex items-center gap-2 ops-radius border border-destructive/35 bg-destructive/10 px-3 py-2 text-xs text-destructive animate-in fade-in-0 slide-in-from-top-1 duration-[var(--ops-dur-fast)]"
                >
                  <AlertCircle className="size-3.5 shrink-0" aria-hidden="true" />
                  <span>{error}</span>
                </div>
              ) : null}
              <Button type="submit" className="ops-login-submit h-11 w-full text-[0.95rem]" disabled={submitting || succeeded} data-state={succeeded ? "success" : submitting ? "submitting" : "idle"}>
                {succeeded ? (
                  <>
                    <Check className="size-4 ops-login-check" aria-hidden="true" />
                    <span>登录成功</span>
                  </>
                ) : submitting ? (
                  <>
                    <Loader2 className="size-4 animate-spin" aria-hidden="true" />
                    <span>{totpRequired ? "校验中…" : "登录中…"}</span>
                  </>
                ) : (
                  <>
                    <span>{totpRequired ? "验证并登录" : "登录"}</span>
                    <ArrowRight className="size-4 ops-login-arrow" aria-hidden="true" />
                  </>
                )}
              </Button>
            </form>
          </CardContent>
        </Card>
      </div>
    </div>
  )
}
