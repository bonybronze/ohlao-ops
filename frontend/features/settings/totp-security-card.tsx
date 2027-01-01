import { useCallback, useEffect, useState, type FormEvent } from "react"
import QRCode from "qrcode"
import { KeyRound, Loader2, RefreshCw, ShieldAlert, ShieldCheck, ShieldOff } from "lucide-react"
import { toast } from "sonner"
import { UiBadge } from "@ai-design-system/react/core"
import { Button } from "@/components/ui/button"
import { CopyButton } from "@/components/ui/copy-button"
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog"
import { Input } from "@/components/ui/input"
import { Label } from "@/components/ui/label"
import { apiFetch } from "@/lib/api"
import { useAuth } from "@/lib/auth-context"
import { dateTime } from "@/lib/format"
import type { TOTPEnableResponse, TOTPSetupResponse, TOTPStatusResponse } from "@/lib/api-types"

export function TotpSecurityPanel() {
  const auth = useAuth()
  const isViewer = Boolean(auth.isViewer)
  const authDisabled = Boolean(auth.authDisabled)
  const [status, setStatus] = useState<TOTPStatusResponse | null>(null)
  const [loading, setLoading] = useState(true)

  const [setupOpen, setSetupOpen] = useState(false)
  const [setupData, setSetupData] = useState<TOTPSetupResponse | null>(null)
  const [qrDataURL, setQrDataURL] = useState<string>("")
  const [setupBusy, setSetupBusy] = useState(false)
  const [enablePassword, setEnablePassword] = useState("")
  const [enableCode, setEnableCode] = useState("")
  const [recoveryCodes, setRecoveryCodes] = useState<string[] | null>(null)

  const [disableOpen, setDisableOpen] = useState(false)
  const [disablePassword, setDisablePassword] = useState("")
  const [disableCode, setDisableCode] = useState("")
  const [disableRecovery, setDisableRecovery] = useState("")
  const [disableBusy, setDisableBusy] = useState(false)

  const [rotateOpen, setRotateOpen] = useState(false)
  const [rotateCode, setRotateCode] = useState("")
  const [rotateBusy, setRotateBusy] = useState(false)

  const loadStatus = useCallback(async () => {
    if (authDisabled || isViewer) {
      setLoading(false)
      return
    }
    setLoading(true)
    try {
      const res = await apiFetch<TOTPStatusResponse>("/auth/totp/status")
      setStatus(res)
    } catch {
      setStatus(null)
    } finally {
      setLoading(false)
    }
  }, [authDisabled, isViewer])

  useEffect(() => {
    void loadStatus()
  }, [loadStatus])

  async function startSetup() {
    setSetupBusy(true)
    setRecoveryCodes(null)
    setEnablePassword("")
    setEnableCode("")
    try {
      const res = await apiFetch<TOTPSetupResponse>("/auth/totp/setup", { method: "POST" })
      setSetupData(res)
      const url = await QRCode.toDataURL(res.otpauth_uri, { width: 184, margin: 2 })
      setQrDataURL(url)
      setSetupOpen(true)
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "生成 TOTP 密钥失败")
    } finally {
      setSetupBusy(false)
    }
  }

  async function handleEnable(e: FormEvent) {
    e.preventDefault()
    setSetupBusy(true)
    try {
      const res = await apiFetch<TOTPEnableResponse>("/auth/totp/enable", {
        method: "POST",
        body: JSON.stringify({ password: enablePassword, code: enableCode.trim() }),
      })
      setRecoveryCodes(res.recovery_codes ?? [])
      toast.success("管理员 TOTP 双因素认证已启用，请妥善保存恢复码")
      await loadStatus()
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "启用 TOTP 失败")
    } finally {
      setSetupBusy(false)
    }
  }

  async function handleDisable(e: FormEvent) {
    e.preventDefault()
    setDisableBusy(true)
    try {
      await apiFetch("/auth/totp/disable", {
        method: "POST",
        body: JSON.stringify({
          password: disablePassword,
          code: disableCode.trim(),
          recovery_code: disableRecovery.trim(),
        }),
      })
      setDisableOpen(false)
      setDisablePassword("")
      setDisableCode("")
      setDisableRecovery("")
      toast.success("已停用管理员 TOTP 双因素认证")
      await loadStatus()
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "停用 TOTP 失败")
    } finally {
      setDisableBusy(false)
    }
  }

  async function handleRotateRecovery(e: FormEvent) {
    e.preventDefault()
    setRotateBusy(true)
    try {
      const res = await apiFetch<{ recovery_codes: string[]; recovery_remaining: number }>(
        "/auth/totp/regenerate-recovery",
        {
          method: "POST",
          body: JSON.stringify({ code: rotateCode.trim() }),
        },
      )
      setRotateOpen(false)
      setRotateCode("")
      setRecoveryCodes(res.recovery_codes ?? [])
      setSetupOpen(true)
      toast.success("已生成 8 组新的恢复码，旧恢复码已失效")
      await loadStatus()
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "重置恢复码失败")
    } finally {
      setRotateBusy(false)
    }
  }

  if (authDisabled) return null

  return (
    <div className="mt-5 space-y-3 rounded-lg border border-border/80 bg-muted/20 p-4">
      <div className="flex flex-wrap items-start justify-between gap-3">
        <div className="space-y-1">
          <div className="flex flex-wrap items-center gap-2">
            <KeyRound className="size-4 text-brand" />
            <h4 className="text-sm font-semibold text-foreground">管理员双因素认证（TOTP 2FA）</h4>
            {loading ? (
              <UiBadge variant="quiet">检测中…</UiBadge>
            ) : status?.enabled ? (
              <UiBadge variant="dot" tone="success">已启用</UiBadge>
            ) : (
              <UiBadge variant="dot" tone="warning">未启用</UiBadge>
            )}
          </div>
          <p className="text-xs text-muted-foreground">
            {status?.enabled
              ? `登录时需验证 6 位动态码 · 剩余一次性恢复码 ${status.recovery_remaining} 组${status.enabled_at ? ` · 启用时间 ${dateTime(status.enabled_at)}` : ""}`
              : "支持 Google / Microsoft Authenticator、1Password 等标准验证器，保护充值、改价与密钥操作。"}
          </p>
        </div>

        {!isViewer ? (
          <div className="flex flex-wrap items-center gap-2">
            {status?.enabled ? (
              <>
                <Button
                  type="button"
                  size="sm"
                  variant="outline"
                  className="h-8 gap-1.5 text-xs"
                  onClick={() => {
                    setRotateCode("")
                    setRotateOpen(true)
                  }}
                >
                  <RefreshCw className="size-3.5" />
                  重置恢复码
                </Button>
                <Button
                  type="button"
                  size="sm"
                  variant="outline"
                  className="h-8 gap-1.5 text-xs text-danger hover:text-danger"
                  onClick={() => {
                    setDisablePassword("")
                    setDisableCode("")
                    setDisableRecovery("")
                    setDisableOpen(true)
                  }}
                >
                  <ShieldOff className="size-3.5" />
                  停用 2FA
                </Button>
              </>
            ) : (
              <Button
                type="button"
                size="sm"
                variant="outline"
                className="h-8 gap-1.5 text-xs"
                disabled={setupBusy || loading}
                onClick={() => void startSetup()}
              >
                {setupBusy ? <Loader2 className="size-3.5 animate-spin" /> : <ShieldCheck className="size-3.5" />}
                绑定验证器
              </Button>
            )}
          </div>
        ) : (
          <UiBadge variant="quiet">仅管理员可管理</UiBadge>
        )}
      </div>

      <div className="flex flex-wrap items-center justify-between gap-2 rounded-md border border-border/60 bg-background/70 px-3 py-2 text-xs text-muted-foreground">
        <span>
          轮换 <code className="font-mono text-foreground">APP_SECRET</code> 时请停服执行离线事务重加密命令：
          <code className="ml-1 font-mono text-foreground">ohlao-ops rotate-secret --dry-run</code>
        </span>
        <CopyButton
          text="ohlao-ops rotate-secret --old-secret $OLD_APP_SECRET --new-secret $NEW_APP_SECRET --dry-run"
          toastLabel="已复制密钥轮换命令"
          variant="ghost"
          size="icon-sm"
          title="复制密钥轮换命令"
          ariaLabel="复制密钥轮换命令"
        />
      </div>

      <Dialog
        open={setupOpen}
        onOpenChange={(open) => {
          setSetupOpen(open)
          if (!open) {
            setRecoveryCodes(null)
          }
        }}
      >
        <DialogContent placement="top" className="sm:max-w-lg">
          <DialogHeader>
            <DialogTitle>{recoveryCodes ? "保存一次性恢复码" : "绑定 TOTP 验证器"}</DialogTitle>
            <DialogDescription>
              {recoveryCodes
                ? "恢复码仅展示本次，请立即复制并离线妥善保存。"
                : "用验证器扫码后输入当前管理员密码与 6 位动态码完成启用。"}
            </DialogDescription>
          </DialogHeader>

          {recoveryCodes ? (
            <div className="space-y-3">
              <div className="grid grid-cols-2 gap-2 rounded-lg border border-border bg-muted/30 p-3 font-mono text-xs">
                {recoveryCodes.map((code) => (
                  <div key={code} className="rounded border border-border/60 bg-background px-2.5 py-1.5 text-center text-foreground">
                    {code}
                  </div>
                ))}
              </div>
              <DialogFooter className="gap-2 sm:justify-between">
                <CopyButton
                  text={recoveryCodes.join("\n")}
                  toastLabel="已复制全部恢复码"
                  variant="outline"
                  size="sm"
                  label="复制全部恢复码"
                  copiedLabel="已复制"
                  ariaLabel="复制全部恢复码"
                />
                <Button type="button" onClick={() => setSetupOpen(false)}>
                  我已保存
                </Button>
              </DialogFooter>
            </div>
          ) : (
            <form onSubmit={handleEnable} className="space-y-4">
              {qrDataURL ? (
                <div className="flex flex-col items-center gap-3 rounded-lg border border-border/75 bg-muted/20 p-4">
                  <img
                    src={qrDataURL}
                    alt="TOTP 验证器绑定二维码"
                    className="size-44 rounded-md border border-border"
                  />
                  {setupData ? (
                    <div className="flex items-center gap-1.5 rounded-md border border-border/70 bg-background px-2.5 py-1 font-mono text-xs text-foreground">
                      <span className="select-all">{setupData.secret}</span>
                      <CopyButton
                        text={setupData.secret}
                        toastLabel="已复制手动密钥"
                        variant="ghost"
                        size="icon-sm"
                        title="复制手动密钥"
                        ariaLabel="复制手动密钥"
                      />
                    </div>
                  ) : null}
                </div>
              ) : null}

              <div className="grid gap-3 sm:grid-cols-2">
                <div className="space-y-1.5">
                  <Label htmlFor="totp-enable-password">当前管理员密码</Label>
                  <Input
                    id="totp-enable-password"
                    type="password"
                    value={enablePassword}
                    onChange={(e) => setEnablePassword(e.target.value)}
                    required
                    disabled={setupBusy}
                  />
                </div>
                <div className="space-y-1.5">
                  <Label htmlFor="totp-enable-code">6 位动态验证码</Label>
                  <Input
                    id="totp-enable-code"
                    inputMode="numeric"
                    autoComplete="one-time-code"
                    placeholder="123456"
                    value={enableCode}
                    onChange={(e) => setEnableCode(e.target.value)}
                    required
                    disabled={setupBusy}
                  />
                </div>
              </div>

              <DialogFooter>
                <Button type="button" variant="outline" onClick={() => setSetupOpen(false)} disabled={setupBusy}>
                  取消
                </Button>
                <Button type="submit" disabled={setupBusy}>
                  {setupBusy ? "验证中…" : "验证并启用"}
                </Button>
              </DialogFooter>
            </form>
          )}
        </DialogContent>
      </Dialog>

      <Dialog open={disableOpen} onOpenChange={setDisableOpen}>
        <DialogContent placement="top" className="sm:max-w-md">
          <DialogHeader>
            <DialogTitle className="flex items-center gap-2">
              <ShieldAlert className="size-4 text-danger" />
              停用 TOTP 双因素认证
            </DialogTitle>
            <DialogDescription>停用后登录仅校验管理员密码，需确认密码与验证码。</DialogDescription>
          </DialogHeader>
          <form onSubmit={handleDisable} className="space-y-3">
            <div className="space-y-1.5">
              <Label htmlFor="totp-disable-password">当前管理员密码</Label>
              <Input
                id="totp-disable-password"
                type="password"
                value={disablePassword}
                onChange={(e) => setDisablePassword(e.target.value)}
                required
                disabled={disableBusy}
              />
            </div>
            <div className="space-y-1.5">
              <Label htmlFor="totp-disable-code">6 位动态验证码</Label>
              <Input
                id="totp-disable-code"
                inputMode="numeric"
                placeholder="留空可改填下方恢复码"
                value={disableCode}
                onChange={(e) => setDisableCode(e.target.value)}
                disabled={disableBusy}
              />
            </div>
            <div className="space-y-1.5">
              <Label htmlFor="totp-disable-recovery">或使用恢复码</Label>
              <Input
                id="totp-disable-recovery"
                placeholder="XXXX-XXXX-XX"
                value={disableRecovery}
                onChange={(e) => setDisableRecovery(e.target.value)}
                disabled={disableBusy}
              />
            </div>
            <DialogFooter>
              <Button type="button" variant="outline" onClick={() => setDisableOpen(false)} disabled={disableBusy}>
                取消
              </Button>
              <Button type="submit" variant="destructive" disabled={disableBusy}>
                {disableBusy ? "停用中…" : "确认停用"}
              </Button>
            </DialogFooter>
          </form>
        </DialogContent>
      </Dialog>

      <Dialog open={rotateOpen} onOpenChange={setRotateOpen}>
        <DialogContent placement="top" className="sm:max-w-md">
          <DialogHeader>
            <DialogTitle>重置 TOTP 恢复码</DialogTitle>
            <DialogDescription>旧恢复码将立即失效，生成 8 组新恢复码。</DialogDescription>
          </DialogHeader>
          <form onSubmit={handleRotateRecovery} className="space-y-3">
            <div className="space-y-1.5">
              <Label htmlFor="totp-rotate-code">当前 6 位动态验证码</Label>
              <Input
                id="totp-rotate-code"
                inputMode="numeric"
                autoComplete="one-time-code"
                placeholder="123456"
                value={rotateCode}
                onChange={(e) => setRotateCode(e.target.value)}
                required
                disabled={rotateBusy}
              />
            </div>
            <DialogFooter>
              <Button type="button" variant="outline" onClick={() => setRotateOpen(false)} disabled={rotateBusy}>
                取消
              </Button>
              <Button type="submit" disabled={rotateBusy}>
                {rotateBusy ? "重置中…" : "确认重置"}
              </Button>
            </DialogFooter>
          </form>
        </DialogContent>
      </Dialog>
    </div>
  )
}
