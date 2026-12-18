"use client"

import { useEffect, useState } from "react"
import { Loader2, PlugZap } from "lucide-react"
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
import { isAccountPoolSite } from "@/features/pools/shared"
import { useTriggerRefresh } from "@/lib/refresh-context"
import { workspaceInstances } from "@/lib/instance-scope"
import { useOwnedSites, useSystemCapabilities } from "@/lib/queries"
import type { OwnedSite, PoolGatewayBinding } from "@/lib/api-types"

interface OwnedSiteFormDialogProps {
  open: boolean
  onOpenChange: (open: boolean) => void
  site?: OwnedSite | null
  intent?: "site" | "pool"
}

interface FormState {
  site_kind: SiteKind
  site_role: "site" | "pool"
  name: string
  url: string
  expected_status: string
  enabled: boolean
  sort_order: string
  collector_url: string
  billing_urls: string
  gateway_bindings: PoolGatewayBinding[]
  collector_secret: string
  collector_enabled: boolean
  newapi_auth_mode: "token" | "password" | "dsn"
  newapi_user_id: string
  newapi_access_token: string
  newapi_username: string
  newapi_password: string
  newapi_dsn: string
}

type SiteKind =
  | "sub2api"
  | "newapi"
  | "oneapi"
  | "veloera"
  | "codex2api"
  | "cpa"
  | "claude_relay"
  | "litellm"
  | "gptload"
  | "openai_pool"
  | "custom"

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
    label: "Sub2API 节点",
    description: "Sub2API 主站、分节点或独立号池网关，纳入整体健康探测与余额/调度核算。",
    defaultName: "Sub2API 号池节点",
    placeholder: "https://sub2api.example.com",
    healthPath: "/studio-api/health",
    exampleHealth: "https://sub2api.example.com/studio-api/health",
    exampleConnector: "https://sub2api.example.com",
  },
  newapi: {
    label: "NewAPI",
    description: "NewAPI 主站、副站或号池集群，支持监测在线健康、渠道余额、公告和倍率。",
    defaultName: "NewAPI 号池",
    placeholder: "https://api.example.com/newapi",
    healthPath: "/api/status",
    exampleHealth: "https://api.example.com/api/status",
    exampleConnector: "https://api.example.com",
  },
  oneapi: {
    label: "One-API / One-Hub / Done-Hub",
    description: "One-API 系列接口分发与号池系统，支持 /api/status 在线监测与整体账单归属。",
    defaultName: "One-API 号池",
    placeholder: "https://oneapi.example.com",
    healthPath: "/api/status",
    exampleHealth: "https://oneapi.example.com/api/status",
    exampleConnector: "https://oneapi.example.com",
  },
  veloera: {
    label: "Veloera",
    description: "基于 One/NewAPI 架构的分流号池，支持在线探测与分站核账。",
    defaultName: "Veloera 号池",
    placeholder: "https://veloera.example.com",
    healthPath: "/api/status",
    exampleHealth: "https://veloera.example.com/api/status",
    exampleConnector: "https://veloera.example.com",
  },
  codex2api: {
    label: "Codex2API（Codex OAuth 号池）",
    description: "Codex2API 独立授权号池，支持深度抓取账号池并发、5h/7d 用量与单号成本。",
    defaultName: "Codex2API 号池",
    placeholder: "https://api.example.com/codex2api",
    healthPath: "/codex2api-health",
    exampleHealth: "https://api.example.com/codex2api-health",
    exampleConnector: "https://api.example.com/codex2api",
  },
  cpa: {
    label: "CPA / CLIProxyAPI（多协议反代池）",
    description: "CLIProxyAPI / cpa-account-guard-lite 号池，支持深度采集本地文件账号详情与流水对账。",
    defaultName: "CPA 号池",
    placeholder: "https://api.example.com/cpa/health",
    healthPath: "/healthz",
    exampleHealth: "https://api.example.com/cpa/healthz",
    exampleConnector: "https://api.example.com/cpa",
  },
  claude_relay: {
    label: "Claude-Relay-Service (CRS)",
    description: "Claude Code / OAuth 中继号池服务，自动接入状态探活与整体账号汇总。",
    defaultName: "CRS 号池",
    placeholder: "https://crs.example.com",
    healthPath: "/health",
    exampleHealth: "https://crs.example.com/health",
    exampleConnector: "https://crs.example.com",
  },
  litellm: {
    label: "LiteLLM Proxy",
    description: "LiteLLM 网关代理节点，支持 /health/readiness 在线监测并计入全局号池分布视图。",
    defaultName: "LiteLLM 号池",
    placeholder: "https://litellm.example.com",
    healthPath: "/health/readiness",
    exampleHealth: "https://litellm.example.com/health/readiness",
    exampleConnector: "https://litellm.example.com",
  },
  gptload: {
    label: "GPT-Load",
    description: "GPT-Load 多密钥轮询与高可用号池，支持在线健康探测与整体延迟统计。",
    defaultName: "GPT-Load 号池",
    placeholder: "https://gptload.example.com",
    healthPath: "/health",
    exampleHealth: "https://gptload.example.com/health",
    exampleConnector: "https://gptload.example.com",
  },
  openai_pool: {
    label: "OpenAI 兼容通用号池",
    description: "适配 Chat2API、VoAPI 等暴露标准健康端点或 JSON 列表的 OpenAI 兼容号池。",
    defaultName: "OpenAI 兼容号池",
    placeholder: "https://pool.example.com",
    healthPath: "/health",
    exampleHealth: "https://pool.example.com/health",
    exampleConnector: "https://pool.example.com",
  },
  custom: {
    label: "自定义站点 / 号池",
    description: "任意需要监控的健康入口、发卡商城、管理页或内网自建服务。",
    defaultName: "自定义号池",
    placeholder: "https://example.com/health",
    healthPath: "",
    exampleHealth: "https://example.com/health",
    exampleConnector: "https://example.com",
  },
}

const emptyForm: FormState = {
  site_kind: "sub2api",
  site_role: "site",
  name: "",
  url: "",
  expected_status: "200",
  enabled: true,
  sort_order: "1",
  collector_url: "",
  billing_urls: "",
  gateway_bindings: [],
  collector_secret: "",
  collector_enabled: false,
  newapi_auth_mode: "token",
  newapi_user_id: "1",
  newapi_access_token: "",
  newapi_username: "",
  newapi_password: "",
  newapi_dsn: "",
}

export function OwnedSiteFormDialog({ open, onOpenChange, site, intent = "site" }: OwnedSiteFormDialogProps) {
  const refresh = useTriggerRefresh()
  const [form, setForm] = useState<FormState>(emptyForm)
  const [saving, setSaving] = useState(false)
  const [testingConn, setTestingConn] = useState(false)
  const isEdit = Boolean(site)
  const isPool = form.site_role === "pool"
  const isNewAPIFamily = form.site_kind === "newapi" || form.site_kind === "oneapi" || form.site_kind === "veloera"

  useEffect(() => {
    if (!open) return
    if (!site) {
      setForm(intent === "pool" ? { ...emptyForm, site_role: "pool", site_kind: "codex2api", name: "", collector_enabled: true } : emptyForm)
      return
    }
    setForm({
      site_kind: (site.site_kind as SiteKind) || inferSiteKind(site.name, site.url),
      site_role: isAccountPoolSite(site) ? "pool" : "site",
      name: site.name,
      url: site.url,
      expected_status: String(site.expected_status || 200),
      enabled: site.enabled,
      sort_order: String(site.sort_order || 1),
      collector_url: site.collector_url || "",
      billing_urls: site.billing_urls || "",
      gateway_bindings: site.gateway_bindings ?? [],
      collector_secret: "",
      collector_enabled: Boolean(site.collector_enabled),
      newapi_auth_mode: "token",
      newapi_user_id: "1",
      newapi_access_token: "",
      newapi_username: "",
      newapi_password: "",
      newapi_dsn: "",
    })
  }, [open, site, intent])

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

  function buildSerializedCollectorSecret(): string {
    if (!isNewAPIFamily) {
      return form.collector_secret.trim()
    }
    if (form.newapi_auth_mode === "token") {
      const token = form.newapi_access_token.trim()
      if (!token) return ""
      return JSON.stringify({
        mode: "api",
        user_id: form.newapi_user_id.trim() || "1",
        access_token: token,
      })
    }
    if (form.newapi_auth_mode === "password") {
      const username = form.newapi_username.trim()
      const password = form.newapi_password
      if (!username || !password) return ""
      return JSON.stringify({
        mode: "api",
        username,
        password,
      })
    }
    const dsn = form.newapi_dsn.trim()
    if (!dsn) return ""
    return JSON.stringify({
      mode: "db",
      dsn,
    })
  }

  async function testNewAPIConnection() {
    if (!site) return
    setTestingConn(true)
    try {
      const serialized = buildSerializedCollectorSecret()
      const res = await apiFetch<{
        ok: boolean
        source_mode: string
        version?: string
        channels: number
        active_channels: number
        customers: number
        can_write: boolean
      }>(`/owned-sites/${site.id}/newapi/test-connection`, {
        method: "POST",
        body: JSON.stringify({
          collector_url: form.collector_url.trim(),
          collector_secret: serialized,
        }),
      })
      const modeText = res.source_mode === "api" ? "Admin API" : "PG 直连"
      toast.success(
        `连接成功（${modeText}${res.version ? ` ${res.version}` : ""}）：${res.active_channels}/${res.channels} 渠道启用 · ${res.customers} 客户${res.can_write ? " · 支持写操作" : " · 只读"}`,
      )
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "NewAPI 连接测试失败")
    } finally {
      setTestingConn(false)
    }
  }

  async function submit() {
    const name = form.name.trim()
    const url = form.url.trim()
    if (!name || !url) {
      toast.error("请填写站点名称和检测地址")
      return
    }
    const serializedSecret = buildSerializedCollectorSecret()
    setSaving(true)
    try {
      const payload = {
        name,
        url,
        site_kind: form.site_kind,
        site_role: form.site_role,
        expected_status: Number(form.expected_status) || 200,
        enabled: form.enabled,
        sort_order: Number(form.sort_order) || 1,
        collector_url: form.collector_url.trim(),
        billing_urls: form.billing_urls.trim(),
        gateway_bindings: isPool ? form.gateway_bindings : undefined,
        collector_secret: serializedSecret,
        collector_enabled: form.collector_enabled || (isNewAPIFamily && Boolean(serializedSecret)),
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
            <Label>纳管用途</Label>
            <div className="grid grid-cols-2 gap-1.5 rounded-lg border border-border bg-muted/35 p-1">
              <button
                type="button"
                disabled={Boolean(site?.site_role)}
                onClick={() => setForm((next) => ({ ...next, site_role: "site" }))}
                className={`rounded-md px-3 py-1.5 text-xs font-medium transition-colors ${!isPool ? "bg-background text-foreground shadow-xs" : "text-muted-foreground hover:text-foreground"}`}
              >
                独立副站 / 实例
              </button>
              <button
                type="button"
                disabled={Boolean(site?.site_role)}
                onClick={() => setForm((next) => ({ ...next, site_role: "pool" }))}
                className={`rounded-md px-3 py-1.5 text-xs font-medium transition-colors ${isPool ? "bg-background text-foreground shadow-xs" : "text-muted-foreground hover:text-foreground"}`}
              >
                接入号池
              </button>
            </div>
          </div>

          <div className="space-y-2">
            <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
              <div className="grid gap-2">
                <Label htmlFor="owned-site-kind">{isPool ? "号池类型" : "站点类型"}</Label>
                <Select value={form.site_kind} onValueChange={(value) => changeKind(value as SiteKind)}>
                  <SelectTrigger id="owned-site-kind" className="w-full">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    {(Object.keys(siteKindOptions) as SiteKind[])
                      .filter((kind) => isPool ? true : ["sub2api", "newapi", "oneapi", "veloera", "custom"].includes(kind))
                      .map((kind) => (
                      <SelectItem key={kind} value={kind}>{siteKindOptions[kind].label}</SelectItem>
                    ))}
                  </SelectContent>
                </Select>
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
            </div>
            <p className="rounded-lg border border-border bg-muted/30 px-3 py-2 text-xs leading-5 text-muted-foreground">
              {selectedKind.description}
            </p>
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
          {isNewAPIFamily ? (
            <div className="space-y-3 rounded-lg border border-border bg-muted/20 p-3">
              <div className="flex flex-wrap items-center justify-between gap-2">
                <div>
                  <Label className="text-sm font-medium">
                    NewAPI 实例数据源接入{site?.collector_secret_configured ? "（已配置凭据）" : ""}
                  </Label>
                  <p className="text-xs text-muted-foreground">
                    推荐免数据库 Admin API 模式（支持渠道启停、测速、刷余额与号池采集），凭据加密存本地。
                  </p>
                </div>
                {isEdit ? (
                  <Button
                    type="button"
                    variant="outline"
                    size="sm"
                    className="h-7 gap-1 px-2.5 text-xs"
                    disabled={testingConn}
                    onClick={() => void testNewAPIConnection()}
                  >
                    {testingConn ? <Loader2 className="size-3 animate-spin" /> : <PlugZap className="size-3" />}
                    测试连接
                  </Button>
                ) : null}
              </div>

              <div className="grid grid-cols-3 gap-1 rounded-md border border-border bg-background/60 p-1">
                {(
                  [
                    { key: "token", label: "Admin API 令牌" },
                    { key: "password", label: "管理员账密" },
                    { key: "dsn", label: "PostgreSQL 只读" },
                  ] as const
                ).map((tab) => (
                  <button
                    key={tab.key}
                    type="button"
                    onClick={() => setForm((next) => ({ ...next, newapi_auth_mode: tab.key }))}
                    className={`rounded px-2 py-1 text-xs font-medium transition-colors ${
                      form.newapi_auth_mode === tab.key
                        ? "bg-brand/15 text-brand"
                        : "text-muted-foreground hover:text-foreground"
                    }`}
                  >
                    {tab.label}
                  </button>
                ))}
              </div>

              {form.newapi_auth_mode !== "dsn" ? (
                <div className="grid gap-2">
                  <Label htmlFor="owned-site-collector-url">管理端地址（可选，留空自动复用站点域名）</Label>
                  <Input
                    id="owned-site-collector-url"
                    value={form.collector_url}
                    onChange={(event) => setForm((next) => ({ ...next, collector_url: event.target.value }))}
                    placeholder="https://newapi.example.com"
                  />
                </div>
              ) : null}

              {form.newapi_auth_mode === "token" ? (
                <div className="grid grid-cols-1 gap-3 sm:grid-cols-3">
                  <div className="grid gap-2">
                    <Label htmlFor="newapi-user-id">User ID（数字）</Label>
                    <Input
                      id="newapi-user-id"
                      inputMode="numeric"
                      value={form.newapi_user_id}
                      onChange={(event) => setForm((next) => ({ ...next, newapi_user_id: event.target.value }))}
                      placeholder="1"
                    />
                  </div>
                  <div className="grid gap-2 sm:col-span-2">
                    <Label htmlFor="newapi-access-token">
                      Access Token{site?.collector_secret_configured ? "（留空沿用当前）" : ""}
                    </Label>
                    <Input
                      id="newapi-access-token"
                      type="password"
                      value={form.newapi_access_token}
                      onChange={(event) => setForm((next) => ({ ...next, newapi_access_token: event.target.value }))}
                      placeholder="NewAPI 系统访问令牌 / v1.0 个人访问令牌"
                    />
                  </div>
                </div>
              ) : null}

              {form.newapi_auth_mode === "password" ? (
                <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
                  <div className="grid gap-2">
                    <Label htmlFor="newapi-username">管理员用户名</Label>
                    <Input
                      id="newapi-username"
                      value={form.newapi_username}
                      onChange={(event) => setForm((next) => ({ ...next, newapi_username: event.target.value }))}
                      placeholder="root"
                    />
                  </div>
                  <div className="grid gap-2">
                    <Label htmlFor="newapi-password">
                      管理员密码{site?.collector_secret_configured ? "（留空沿用当前）" : ""}
                    </Label>
                    <Input
                      id="newapi-password"
                      type="password"
                      value={form.newapi_password}
                      onChange={(event) => setForm((next) => ({ ...next, newapi_password: event.target.value }))}
                      placeholder="支持 NewAPI v1.0 JWT 自动刷新与 v0.x Cookie"
                    />
                  </div>
                </div>
              ) : null}

              {form.newapi_auth_mode === "dsn" ? (
                <div className="grid gap-2">
                  <Label htmlFor="newapi-dsn">
                    PostgreSQL DSN{site?.collector_secret_configured ? "（留空沿用当前）" : ""}
                  </Label>
                  <Input
                    id="newapi-dsn"
                    type="password"
                    value={form.newapi_dsn}
                    onChange={(event) => setForm((next) => ({ ...next, newapi_dsn: event.target.value }))}
                    placeholder="postgres://user:pass@127.0.0.1:5432/newapi?sslmode=disable"
                  />
                  <p className="text-xs text-muted-foreground">单站独立 DSN，不会与其他 NewAPI 实例串库；数据库模式仅支持只读监控。</p>
                </div>
              ) : null}

              {isPool ? (
                <div className="space-y-2 border-t border-border/60 pt-2">
                  <div className="flex items-center justify-between gap-3">
                    <Label htmlFor="owned-site-collector-enabled" className="text-xs font-medium">启用号池渠道采集</Label>
                    <Switch
                      id="owned-site-collector-enabled"
                      checked={form.collector_enabled}
                      onCheckedChange={(checked) => setForm((next) => ({ ...next, collector_enabled: checked }))}
                    />
                  </div>
                  <div className="grid gap-1.5">
                    <Label htmlFor="owned-site-billing-urls">核账匹配 URL</Label>
                    <textarea
                      id="owned-site-billing-urls"
                      value={form.billing_urls}
                      onChange={(event) => setForm((next) => ({ ...next, billing_urls: event.target.value }))}
                      placeholder={"https://newapi.example.com/v1"}
                      className="min-h-[60px] w-full resize-y rounded-md border border-input bg-background px-3 py-2 text-sm outline-none ring-offset-background transition focus-visible:ring-2 focus-visible:ring-ring"
                    />
                  </div>
                </div>
              ) : null}
            </div>
          ) : isPool ? (
            <div className="space-y-3 rounded-lg border border-border bg-muted/20 p-3">
              <div className="flex items-center justify-between gap-3">
                <div>
                  <Label htmlFor="owned-site-collector-enabled" className="text-sm font-medium">账号采集接口</Label>
                  <p className="text-xs text-muted-foreground">用于读取号池的账号状态，密钥会加密保存。</p>
                </div>
                <Switch
                  id="owned-site-collector-enabled"
                  checked={form.collector_enabled}
                  onCheckedChange={(checked) => setForm((next) => ({ ...next, collector_enabled: checked }))}
                />
              </div>
              <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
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
                  未指定编号时按主站入口唯一匹配，每行一个。
                </p>
              </div>
            </div>
          ) : null}
          {open && isPool && <PoolBindings rows={form.gateway_bindings} onChange={(gateway_bindings) => setForm(prev => ({ ...prev, gateway_bindings }))} />}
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
              <Label htmlFor="owned-site-enabled" className="text-sm font-medium">启用检测</Label>
              <p className="text-xs text-muted-foreground">关闭后仍保留配置，但不会提示为异常。</p>
            </div>
            <Switch
              id="owned-site-enabled"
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
  if (text.includes("veloera")) return "veloera"
  if (text.includes("one-api") || text.includes("oneapi") || text.includes("one-hub") || text.includes("done-hub")) return "oneapi"
  if (text.includes("claude-relay") || text.includes("claude_relay") || text.includes("crs")) return "claude_relay"
  if (text.includes("litellm")) return "litellm"
  if (text.includes("gpt-load") || text.includes("gptload")) return "gptload"
  if (text.includes("chat2api") || text.includes("voapi") || text.includes("antigravity") || text.includes("openai-pool")) return "openai_pool"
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

function PoolBindings({ rows, onChange }: { rows: PoolGatewayBinding[]; onChange: (next: PoolGatewayBinding[]) => void }) {
  const sites = useOwnedSites()
  const capabilities = useSystemCapabilities()
  const { sub2, newapi } = workspaceInstances(sites.data ?? [], capabilities.data)
  const options = [
    ...(sub2 ? [{ id: "main", name: "Sub2API" }] : []),
    ...newapi.map(site => ({ id: `site:${site.id}`, name: `NewAPI · ${site.name}` })),
  ]
  function patch(index: number, value: Partial<PoolGatewayBinding>) {
    onChange(rows.map((row, i) => i === index ? { ...row, ...value } : row))
  }
  return (
    <fieldset className="min-w-0 space-y-2 rounded-lg border p-3 text-xs">
      <legend className="px-1 font-medium">主站核账关联</legend>
      <p className="text-muted-foreground">留空时按入口唯一匹配。添加后仅核算已列出的对象。共享号池可关联多个主站，指定 OPS 渠道和上游 Key 可区分成本。</p>
      {rows.map((row, index) => (
        <div key={index} className="grid grid-cols-2 items-end gap-2 border-t pt-2 sm:grid-cols-4">
          <label className="col-span-2 grid min-w-0 gap-1">主站
            <select className="h-9 min-w-0 rounded-md border bg-background px-2" value={row.instance_id}
              onChange={e => patch(index, { instance_id: e.target.value, target_id: 0, channel_id: 0, upstream_key_id: 0 })}>
              {!options.some(o => o.id === row.instance_id) && <option value={row.instance_id}>{row.instance_id} · 不可用</option>}
              {options.map(o => <option value={o.id} key={o.id}>{o.name}</option>)}
            </select>
          </label>
          <label className="grid gap-1">{row.instance_id === "main" ? "账号 ID" : "渠道 ID"}
            <Input type="number" min={1} required value={row.target_id || ""} onChange={e => patch(index, { target_id: Number(e.target.value) })} />
          </label>
          <Button type="button" variant="outline" size="sm" onClick={() => onChange(rows.filter((_, i) => i !== index))}>移除关联</Button>
          <label className="col-span-1 grid gap-1 sm:col-span-2">OPS 渠道 ID（可选）
            <Input type="number" min={1} value={row.channel_id || ""} onChange={e => patch(index, { channel_id: Number(e.target.value), upstream_key_id: 0 })} />
          </label>
          <label className="col-span-1 grid gap-1 sm:col-span-2">上游 Key ID（可选）
            <Input type="number" min={1} disabled={!row.channel_id} value={row.upstream_key_id || ""} onChange={e => patch(index, { upstream_key_id: Number(e.target.value) })} />
          </label>
        </div>
      ))}
      <Button type="button" variant="outline" size="sm" disabled={!options.length}
        onClick={() => onChange([...rows, { instance_id: options[0].id, target_id: 0 }])}>
        {options.length ? "添加主站关联" : "请先配置主站"}
      </Button>
    </fieldset>
  )
}
