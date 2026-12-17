"use client"

import { useState, type FormEvent } from "react"
import { CheckCircle2, ChevronDown, Loader2, Sparkles, Wand2 } from "lucide-react"
import { toast } from "sonner"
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
import { Button } from "@/components/ui/button"
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select"
import { Badge } from "@/components/ui/badge"
import { apiFetch } from "@/lib/api"
import { channelTypeLabel } from "@/lib/format"
import { useTriggerRefresh } from "@/lib/refresh-context"
import type { QuickBootstrapResult } from "@/lib/api-types"
import { cn } from "@/lib/utils"

interface QuickBootstrapDialogProps {
  open: boolean
  onOpenChange: (open: boolean) => void
}

export function QuickBootstrapDialog({ open, onOpenChange }: QuickBootstrapDialogProps) {
  const refresh = useTriggerRefresh()
  const [siteURL, setSiteURL] = useState("")
  const [username, setUsername] = useState("")
  const [password, setPassword] = useState("")
  const [platform, setPlatform] = useState<"auto" | "sub2api" | "newapi">("auto")
  const [quotaCNYRate, setQuotaCNYRate] = useState("1")
  const [accessToken, setAccessToken] = useState("")
  const [showAdvanced, setShowAdvanced] = useState(false)
  const [submitting, setSubmitting] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const [result, setResult] = useState<QuickBootstrapResult | null>(null)

  function resetForm() {
    setError(null)
    setResult(null)
  }

  async function handleSubmit(e: FormEvent) {
    e.preventDefault()
    const trimmedURL = siteURL.trim()
    if (!trimmedURL) {
      setError("请输入站点 URL（例如 https://api.example.com）")
      return
    }
    if (!accessToken.trim() && (!username.trim() || !password)) {
      setError("请输入账号与密码（或展开高级选项填写访问令牌 / API Key）")
      return
    }

    const parsedRate = quotaCNYRate.trim() ? Number(quotaCNYRate.trim()) : undefined
    if (parsedRate !== undefined && (!Number.isFinite(parsedRate) || parsedRate < 0.001 || parsedRate > 100)) {
      setError("默认 1 刀人民币汇率必须在 0.001 ~ 100 之间")
      return
    }

    setSubmitting(true)
    setError(null)
    try {
      const data = await apiFetch<QuickBootstrapResult>("/ohlao/quick-bootstrap", {
        method: "POST",
        body: JSON.stringify({
          site_url: trimmedURL,
          platform,
          username: username.trim(),
          password,
          ...(accessToken.trim() ? { access_token: accessToken.trim() } : {}),
          ...(parsedRate !== undefined ? { quota_cny_rate: parsedRate } : {}),
        }),
      })
      setResult(data)
      setPassword("")
      setAccessToken("")
      refresh()
      toast.success(
        (data.created_channels ?? []).length > 0
          ? `已自动导入 ${(data.created_channels ?? []).length} 个渠道并同步 ${data.synced_count} 个`
          : `已完成校验与同步（跳过 ${data.existing_skipped} 个已存在渠道）`,
      )
    } catch (err) {
      setError(err instanceof Error ? err.message : "一键登录与自动同步失败")
    } finally {
      setSubmitting(false)
    }
  }

  return (
    <Dialog
      open={open}
      onOpenChange={(next) => {
        if (!next) {
          resetForm()
        }
        onOpenChange(next)
      }}
    >
      <DialogContent className="max-h-[90vh] overflow-y-auto sm:max-w-xl">
        <DialogHeader>
          <DialogTitle className="flex items-center gap-2 text-base">
            <Wand2 className="size-4 text-brand" />
            开箱一键登录并自动同步
          </DialogTitle>
          <DialogDescription className="text-xs leading-5">
            输入 Sub2API / NewAPI 站点 URL 与账密：管理员自动导入全部上游，普通号按单渠道接入。
          </DialogDescription>
        </DialogHeader>

        <form onSubmit={handleSubmit} className="space-y-4">
          <div className="space-y-1.5">
            <Label htmlFor="quick-bootstrap-url">站点 URL</Label>
            <Input
              id="quick-bootstrap-url"
              placeholder="https://your-site.example.com"
              value={siteURL}
              onChange={(e) => setSiteURL(e.target.value)}
              disabled={submitting}
              autoComplete="url"
            />
          </div>

          <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
            <div className="space-y-1.5">
              <Label htmlFor="quick-bootstrap-user">管理员 / 渠道账号（NewAPI 令牌模式填数字 User ID）</Label>
              <Input
                id="quick-bootstrap-user"
                placeholder="邮箱、用户名或 NewAPI 数字 User ID（如 1）"
                value={username}
                onChange={(e) => setUsername(e.target.value)}
                disabled={submitting}
                autoComplete="username"
              />
            </div>
            <div className="space-y-1.5">
              <Label htmlFor="quick-bootstrap-pass">登录密码</Label>
              <Input
                id="quick-bootstrap-pass"
                type="password"
                placeholder="仅加密存本地，不外传"
                value={password}
                onChange={(e) => setPassword(e.target.value)}
                disabled={submitting}
                autoComplete="current-password"
              />
            </div>
          </div>

          <div className="rounded-lg border border-border/70 bg-muted/20 px-3 py-2">
            <button
              type="button"
              onClick={() => setShowAdvanced((v) => !v)}
              className="flex w-full items-center justify-between text-xs font-medium text-muted-foreground hover:text-foreground"
            >
              <span>高级选项（平台识别、1 刀 = ¥X RMB 默认汇率、免密令牌）</span>
              <ChevronDown className={cn("size-3.5 transition-transform", showAdvanced && "rotate-180")} />
            </button>
            {showAdvanced ? (
              <div className="mt-3 space-y-3 border-t border-border/60 pt-3">
                <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
                  <div className="space-y-1.5">
                    <Label htmlFor="quick-bootstrap-platform">平台类型</Label>
                    <Select
                      value={platform}
                      onValueChange={(v) => setPlatform(v as "auto" | "sub2api" | "newapi")}
                      disabled={submitting}
                    >
                      <SelectTrigger id="quick-bootstrap-platform">
                        <SelectValue />
                      </SelectTrigger>
                      <SelectContent>
                        <SelectItem value="auto">自动识别（推荐）</SelectItem>
                        <SelectItem value="sub2api">Sub2API</SelectItem>
                        <SelectItem value="newapi">NewAPI / OneAPI</SelectItem>
                      </SelectContent>
                    </Select>
                  </div>
                  <div className="space-y-1.5">
                    <Label htmlFor="quick-bootstrap-cny">默认 1 刀 = 人民币 (¥)</Label>
                    <Input
                      id="quick-bootstrap-cny"
                      type="number"
                      step="0.01"
                      min="0.001"
                      max="100"
                      value={quotaCNYRate}
                      onChange={(e) => setQuotaCNYRate(e.target.value)}
                      disabled={submitting}
                    />
                  </div>
                </div>
                <div className="space-y-1.5">
                  <Label htmlFor="quick-bootstrap-token">可选：访问令牌 / JWT / API Key (sk-...)</Label>
                  <Input
                    id="quick-bootstrap-token"
                    type="password"
                    placeholder="若站点开启人机验证可改填令牌或 sk- 密钥"
                    value={accessToken}
                    onChange={(e) => setAccessToken(e.target.value)}
                    disabled={submitting}
                  />
                </div>
              </div>
            ) : null}
          </div>

          {error ? (
            <p role="alert" className="rounded-md border border-destructive/30 bg-destructive/5 px-3 py-2 text-xs text-destructive">
              {error}
            </p>
          ) : null}

          {result ? (
            <div className="space-y-2 rounded-lg border border-success/30 bg-success/5 p-3 text-xs">
              <div className="flex flex-wrap items-center gap-2">
                <CheckCircle2 className="size-4 text-success" />
                <span className="font-semibold text-foreground">
                  {result.mode === "admin_import" ? "主站管理模式自动导入完成" : "单渠道接入与首次同步完成"}
                </span>
                <Badge variant="outline">{channelTypeLabel(result.detected_platform)}</Badge>
                {result.owned_site_created ? <Badge variant="outline">已记录为主站实例</Badge> : null}
              </div>
              <p className="text-muted-foreground">
                扫描 {result.scanned_upstream_accounts} 个条目 · 新导入 {(result.created_channels ?? []).length} 个渠道 · 成功同步 {result.synced_count} 个
                {result.existing_skipped > 0 ? ` · 跳过已存在 ${result.existing_skipped} 个` : ""}
                {result.official_or_local_skipped > 0 ? ` · 略过官方/本地直连 ${result.official_or_local_skipped} 个` : ""}
              </p>
              {(result.created_channels ?? []).length > 0 ? (
                <ul className="max-h-36 space-y-1 overflow-y-auto pt-1">
                  {(result.created_channels ?? []).map((item) => (
                    <li key={item.channel_id} className="flex items-center justify-between rounded border border-border/60 bg-background/80 px-2.5 py-1.5">
                      <span className="truncate font-medium">
                        {item.name} <span className="font-normal text-muted-foreground">({item.site_url})</span>
                      </span>
                      <Badge variant="outline" className={item.synced ? "border-success/40 text-success" : "border-warning/40 text-warning"}>
                        {item.synced ? "已同步" : "待重试"}
                      </Badge>
                    </li>
                  ))}
                </ul>
              ) : null}
            </div>
          ) : null}

          <DialogFooter className="gap-2 pt-1">
            <Button type="button" variant="outline" onClick={() => onOpenChange(false)} disabled={submitting}>
              {result ? "完成" : "取消"}
            </Button>
            <Button type="submit" disabled={submitting} className="gap-1.5">
              {submitting ? <Loader2 className="size-3.5 animate-spin" /> : <Sparkles className="size-3.5" />}
              {submitting ? "正在登录并同步..." : "登录并自动同步"}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  )
}
