"use client"

import { useEffect, useState } from "react"
import { toast } from "sonner"
import { Button } from "@/components/ui/button"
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
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select"
import { Switch } from "@/components/ui/switch"
import { apiFetch } from "@/lib/api"
import { useTriggerRefresh } from "@/lib/refresh-context"
import type { OwnedSite } from "@/lib/api-types"

interface OwnedSiteFormDialogProps {
  open: boolean
  onOpenChange: (open: boolean) => void
  site?: OwnedSite | null
  intent?: "site" | "pool"
}

interface FormState {
  site_kind: SiteKind
  name: string
  url: string
  expected_status: string
  enabled: boolean
  sort_order: string
  collector_url: string
  billing_urls: string
  collector_secret: string
  collector_enabled: boolean
}

type SiteKind = "sub2api" | "newapi" | "codex2api" | "cpa" | "custom"

const siteKindOptions: Record<SiteKind, {
  label: string
  description: string
  defaultName: string
  placeholder: string
  healthPath: string
  exampleHealth: string
  exampleConnector: string
}> = {
  sub2api: {
    label: "Sub2API 站点",
    description: "主站或 API 网关实例，用来查看该站点自己的渠道、余额和分组价格。",
    defaultName: "Sub2API 主站",
    placeholder: "https://sub2api.example.com",
    healthPath: "/studio-api/health",
    exampleHealth: "https://sub2api.example.com/studio-api/health",
    exampleConnector: "https://sub2api.example.com",
  },
  newapi: {
    label: "NewAPI 站点",
    description: "NewAPI 副站或迁移站点，适合单独查看渠道余额、公告和倍率。",
    defaultName: "NewAPI 副站",
    placeholder: "https://api.example.com/newapi-monitor",
    healthPath: "/api/status",
    exampleHealth: "https://api.example.com/newapi-monitor/api/status",
    exampleConnector: "https://api.example.com/newapi-monitor",
  },
  codex2api: {
    label: "Codex2API 号池",
    description: "Codex2API 独立授权池，适合作为单独的 Codex 长流式号池监控。",
    defaultName: "Codex2API 号池",
    placeholder: "https://api.example.com/codex2api",
    healthPath: "/codex2api-health",
    exampleHealth: "https://api.example.com/codex2api-health",
    exampleConnector: "https://api.example.com/codex2api",
  },
  cpa: {
    label: "CPA / CLI Proxy 号池",
    description: "CPA、CLIProxyAPI 或其他独立账号池。这里只登记健康检查入口和监控归属。",
    defaultName: "CPA 号池",
    placeholder: "https://api.example.com/cpa/health",
    healthPath: "/healthz",
    exampleHealth: "https://api.example.com/cpa/healthz",
    exampleConnector: "https://api.example.com/cpa",
  },
  custom: {
    label: "自定义站点",
    description: "任意需要监控的入口、商城、管理页或内部服务。",
    defaultName: "自定义站点",
    placeholder: "https://example.com/health",
    healthPath: "",
    exampleHealth: "https://example.com/health",
    exampleConnector: "https://example.com",
  },
}

const emptyForm: FormState = {
  site_kind: "sub2api",
  name: "",
  url: "",
  expected_status: "200",
  enabled: true,
  sort_order: "1",
  collector_url: "",
  billing_urls: "",
  collector_secret: "",
  collector_enabled: false,
}

export function OwnedSiteFormDialog({ open, onOpenChange, site, intent = "site" }: OwnedSiteFormDialogProps) {
  const refresh = useTriggerRefresh()
  const [form, setForm] = useState<FormState>(emptyForm)
  const [saving, setSaving] = useState(false)
  const isEdit = Boolean(site)
  const isPool = intent === "pool"

  useEffect(() => {
    if (!open) return
    if (!site) {
      setForm(isPool ? { ...emptyForm, site_kind: "codex2api", name: "", collector_enabled: true } : emptyForm)
      return
    }
    setForm({
      site_kind: (site.site_kind as SiteKind) || inferSiteKind(site.name, site.url),
      name: site.name,
      url: site.url,
      expected_status: String(site.expected_status || 200),
      enabled: site.enabled,
      sort_order: String(site.sort_order || 1),
      collector_url: site.collector_url || "",
      billing_urls: site.billing_urls || "",
      collector_secret: "",
      collector_enabled: Boolean(site.collector_enabled),
    })
  }, [open, site, isPool])

  const selectedKind = siteKindOptions[form.site_kind]

  function changeKind(site_kind: SiteKind) {
    const option = siteKindOptions[site_kind]
    setForm((next) => ({
      ...next,
      site_kind,
      name: next.name.trim() ? next.name : option.defaultName,
      url: site_kind === "custom" ? next.url : buildHealthURL(next.url, site_kind),
    }))
  }

  function fillHealthURL() {
    setForm((next) => ({
      ...next,
      name: next.name.trim() ? next.name : selectedKind.defaultName,
      url: buildHealthURL(next.url, next.site_kind),
    }))
  }

  async function submit() {
    const name = form.name.trim()
    const url = form.url.trim()
    if (!name || !url) {
      toast.error("请填写站点名称和检测地址")
      return
    }
    setSaving(true)
    try {
      const payload = {
        name,
        url,
        site_kind: form.site_kind,
        expected_status: Number(form.expected_status) || 200,
        enabled: form.enabled,
        sort_order: Number(form.sort_order) || 1,
        collector_url: form.collector_url.trim(),
        billing_urls: form.billing_urls.trim(),
        collector_secret: form.collector_secret.trim(),
        collector_enabled: form.collector_enabled,
      }
      if (site) {
        await apiFetch(`/owned-sites/${site.id}`, {
          method: "PUT",
          body: JSON.stringify(payload),
        })
      } else {
        await apiFetch("/owned-sites", {
          method: "POST",
          body: JSON.stringify(payload),
        })
      }
      toast.success(isEdit ? (isPool ? "号池已更新" : "站点已更新") : (isPool ? "号池已添加" : "站点已添加"))
      refresh()
      onOpenChange(false)
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "保存失败")
    } finally {
      setSaving(false)
    }
  }

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="w-[calc(100vw-2rem)] sm:max-w-2xl">
        <DialogHeader>
          <DialogTitle>{isEdit ? (isPool ? "编辑号池" : "编辑站点") : (isPool ? "新增号池" : "添加站点")}</DialogTitle>
          <DialogDescription>
            {isPool
              ? "登记独立授权池或独立出口池。号池监控会单独展示，不再混入实例下拉。"
              : "添加需要监控的部署实例。站点负责切换视图；连接器负责同步余额、公告和分组价格。"}
          </DialogDescription>
        </DialogHeader>

        <div className="space-y-4 py-2">
          <div className="grid gap-2">
            <Label htmlFor="owned-site-kind">{isPool ? "号池类型" : "站点类型"}</Label>
            <Select value={form.site_kind} onValueChange={(value) => changeKind(value as SiteKind)}>
              <SelectTrigger id="owned-site-kind" className="w-full">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                {(Object.keys(siteKindOptions) as SiteKind[])
                  .filter((kind) => isPool ? ["codex2api", "cpa", "custom"].includes(kind) : ["sub2api", "newapi", "custom"].includes(kind))
                  .map((kind) => (
                  <SelectItem key={kind} value={kind}>{siteKindOptions[kind].label}</SelectItem>
                ))}
              </SelectContent>
            </Select>
            <p className="rounded-lg border border-border bg-muted/30 px-3 py-2 text-xs leading-5 text-muted-foreground">
              {selectedKind.description}
            </p>
          </div>

          <div className="grid gap-2">
              <Label htmlFor="owned-site-name">{isPool ? "号池名称" : "站点名称"}</Label>
            <Input
              id="owned-site-name"
              value={form.name}
              onChange={(event) => setForm((next) => ({ ...next, name: event.target.value }))}
              placeholder={isPool ? "例如：自建号池节点" : "例如：主站实例"}
            />
          </div>
          <div className="grid gap-2">
            <div className="flex items-center justify-between gap-2">
              <Label htmlFor="owned-site-url">检测地址</Label>
              {form.site_kind !== "custom" ? (
                <Button type="button" variant="ghost" size="sm" className="h-7 px-2 text-xs" onClick={fillHealthURL}>
                  按类型补全
                </Button>
              ) : null}
            </div>
            <Input
              id="owned-site-url"
              value={form.url}
              onChange={(event) => setForm((next) => ({ ...next, url: event.target.value }))}
              placeholder={selectedKind.placeholder}
            />
            <p className="text-xs leading-5 text-muted-foreground">
              示例：{selectedKind.exampleHealth}；{isPool ? "服务入口" : "连接器地址"}可填 {selectedKind.exampleConnector}。
            </p>
          </div>
          {isPool ? (
            <div className="space-y-3 rounded-lg border border-border bg-muted/20 p-3">
              <div className="flex items-center justify-between gap-3">
                <div>
                  <p className="text-sm font-medium">账号采集接口</p>
                  <p className="text-xs text-muted-foreground">用于读取 CPA / Codex2API 的账号状态，密钥会加密保存。</p>
                </div>
                <Switch
                  checked={form.collector_enabled}
                  onCheckedChange={(checked) => setForm((next) => ({ ...next, collector_enabled: checked }))}
                />
              </div>
              <div className="grid gap-2">
                <Label htmlFor="owned-site-collector-url">采集地址</Label>
                <Input
                  id="owned-site-collector-url"
                  value={form.collector_url}
                  onChange={(event) => setForm((next) => ({ ...next, collector_url: event.target.value }))}
                  placeholder={form.site_kind === "cpa" ? "http://127.0.0.1:8317" : "http://10.77.20.2:18088"}
                />
              </div>
              <div className="grid gap-2">
                <Label htmlFor="owned-site-billing-urls">核账匹配 URL</Label>
                <textarea
                  id="owned-site-billing-urls"
                  value={form.billing_urls}
                  onChange={(event) => setForm((next) => ({ ...next, billing_urls: event.target.value }))}
                  placeholder={"http://cli-proxy-api:8317/v1\nhttp://10.77.20.2:18088"}
                  className="min-h-[72px] w-full resize-y rounded-md border border-input bg-background px-3 py-2 text-sm outline-none ring-offset-background transition focus-visible:ring-2 focus-visible:ring-ring"
                />
                <p className="text-xs leading-5 text-muted-foreground">
                  用于把 Sub2API 里的 base_url 客户扣费挂到这个号池，可一行一个。
                </p>
              </div>
              <div className="grid gap-2">
                <Label htmlFor="owned-site-collector-secret">
                  管理密钥{site?.collector_secret_configured ? "（已配置，留空不修改）" : ""}
                </Label>
                <Input
                  id="owned-site-collector-secret"
                  value={form.collector_secret}
                  type="password"
                  onChange={(event) => setForm((next) => ({ ...next, collector_secret: event.target.value }))}
                  placeholder={site?.collector_secret_configured ? "留空沿用当前密钥" : "Codex2API Admin Key / CPA Management Key"}
                />
              </div>
            </div>
          ) : null}
          <div className="grid grid-cols-2 gap-3">
            <div className="grid gap-2">
              <Label htmlFor="owned-site-status">期望状态码</Label>
              <Input
                id="owned-site-status"
                inputMode="numeric"
                value={form.expected_status}
                onChange={(event) => setForm((next) => ({ ...next, expected_status: event.target.value }))}
              />
            </div>
            <div className="grid gap-2">
              <Label htmlFor="owned-site-order">排序</Label>
              <Input
                id="owned-site-order"
                inputMode="numeric"
                value={form.sort_order}
                onChange={(event) => setForm((next) => ({ ...next, sort_order: event.target.value }))}
              />
            </div>
          </div>
          <div className="flex items-center justify-between rounded-lg border border-border px-3 py-2.5">
            <div>
              <p className="text-sm font-medium">启用检测</p>
              <p className="text-xs text-muted-foreground">关闭后仍保留配置，但不会提示为异常。</p>
            </div>
            <Switch
              checked={form.enabled}
              onCheckedChange={(checked) => setForm((next) => ({ ...next, enabled: checked }))}
            />
          </div>
        </div>

        <DialogFooter>
          <Button variant="outline" onClick={() => onOpenChange(false)}>
            取消
          </Button>
          <Button onClick={submit} disabled={saving}>
            {saving ? "保存中..." : "保存"}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}

function inferSiteKind(name: string, rawURL: string): SiteKind {
  const text = `${name} ${rawURL}`.toLowerCase()
  if (text.includes("codex2api") || text.includes("codex2api-health")) return "codex2api"
  if (text.includes("cpa") || text.includes("cli-proxy") || text.includes("cliproxy")) return "cpa"
  if (text.includes("newapi") || text.includes("/api/status")) return "newapi"
  if (text.includes("sub2api") || text.includes("studio-api")) return "sub2api"
  return "custom"
}

function buildHealthURL(rawURL: string, kind: SiteKind): string {
  const option = siteKindOptions[kind]
  if (!option.healthPath) return rawURL
  const trimmed = rawURL.trim()
  if (!trimmed) return ""
  const withScheme = trimmed.includes("://") ? trimmed : `https://${trimmed}`
  try {
    const url = new URL(withScheme)
    if (kind === "codex2api") {
      url.pathname = option.healthPath
    } else {
      const current = url.pathname.replace(/\/+$/, "")
      if (!current.endsWith(option.healthPath)) {
        url.pathname = `${current === "/" ? "" : current}${option.healthPath}`
      }
    }
    url.search = ""
    url.hash = ""
    return url.toString()
  } catch {
    return rawURL
  }
}
