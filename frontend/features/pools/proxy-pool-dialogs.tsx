"use client"

import { useEffect, useState, type ReactNode } from "react"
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
import type { ProxyOutlet, ProxyPool } from "@/lib/api-types"

type PoolForm = {
  name: string
  provider: string
  base_url: string
  description: string
  enabled: boolean
  sort_order: string
}

type OutletForm = {
  name: string
  protocol: string
  host: string
  port: string
  username: string
  password: string
  tags: string
  quality_score: string
  fraud_score: string
  used_account_count: string
  enabled: boolean
}

const emptyPoolForm: PoolForm = {
  name: "",
  provider: "resin",
  base_url: "",
  description: "",
  enabled: true,
  sort_order: "1",
}

const emptyOutletForm: OutletForm = {
  name: "",
  protocol: "socks5",
  host: "",
  port: "",
  username: "",
  password: "",
  tags: "",
  quality_score: "80",
  fraud_score: "20",
  used_account_count: "0",
  enabled: true,
}

export function PoolDialog({
  open,
  pool,
  onOpenChange,
  onSaved,
}: {
  open: boolean
  pool: ProxyPool | null
  onOpenChange: (open: boolean) => void
  onSaved: () => void
}) {
  const [form, setForm] = useState<PoolForm>(emptyPoolForm)
  const [saving, setSaving] = useState(false)

  useEffect(() => {
    if (!open) return
    setForm(pool ? {
      name: pool.name,
      provider: pool.provider || "custom",
      base_url: pool.base_url || "",
      description: pool.description || "",
      enabled: pool.enabled,
      sort_order: String(pool.sort_order || 1),
    } : emptyPoolForm)
  }, [open, pool])

  async function save() {
    if (!form.name.trim()) {
      toast.error("请填写代理池名称")
      return
    }
    setSaving(true)
    try {
      const payload = {
        name: form.name.trim(),
        provider: form.provider,
        base_url: form.base_url.trim(),
        description: form.description.trim(),
        enabled: form.enabled,
        sort_order: Number(form.sort_order) || 1,
      }
      if (pool) {
        await apiFetch(`/proxy-pools/${pool.id}`, { method: "PUT", body: JSON.stringify(payload) })
      } else {
        await apiFetch("/proxy-pools", { method: "POST", body: JSON.stringify(payload) })
      }
      toast.success(pool ? "代理池已更新" : "代理池已新增")
      onSaved()
      onOpenChange(false)
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "保存失败")
    } finally {
      setSaving(false)
    }
  }

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="max-h-[85vh] w-[calc(100vw-2rem)] overflow-y-auto sm:max-w-2xl">
        <DialogHeader>
          <DialogTitle>{pool ? "编辑代理池" : "新增代理池"}</DialogTitle>
          <DialogDescription>代理池是出口节点的分组，例如一套 Resin、JF 订阅或自定义代理服务。</DialogDescription>
        </DialogHeader>
        <div className="space-y-4 py-2">
          <Field label="代理池名称">
            <Input value={form.name} onChange={(event) => setForm({ ...form, name: event.target.value })} placeholder="例如：Resin 主池" />
          </Field>
          <div className="grid grid-cols-2 gap-3">
            <Field label="类型">
              <Select value={form.provider} onValueChange={(value) => setForm({ ...form, provider: value })}>
                <SelectTrigger><SelectValue /></SelectTrigger>
                <SelectContent>
                  <SelectItem value="resin">Resin</SelectItem>
                  <SelectItem value="jf">JF / 订阅</SelectItem>
                  <SelectItem value="custom">自定义</SelectItem>
                </SelectContent>
              </Select>
            </Field>
            <Field label="排序">
              <Input inputMode="numeric" value={form.sort_order} onChange={(event) => setForm({ ...form, sort_order: event.target.value })} />
            </Field>
          </div>
          <Field label="管理地址（可选）">
            <Input value={form.base_url} onChange={(event) => setForm({ ...form, base_url: event.target.value })} placeholder="https://proxy.example.com" />
          </Field>
          <Field label="备注">
            <Input value={form.description} onChange={(event) => setForm({ ...form, description: event.target.value })} placeholder="例如：洛杉矶粘性出口，给 CPA 登录使用" />
          </Field>
          <div className="flex items-center justify-between rounded-lg border border-border px-3 py-2.5">
            <div>
              <p className="text-sm font-medium">启用代理池</p>
              <p className="text-xs text-muted-foreground">关闭后保留配置，但页面会标记为停用。</p>
            </div>
            <Switch checked={form.enabled} onCheckedChange={(checked) => setForm({ ...form, enabled: checked })} />
          </div>
        </div>
        <DialogFooter>
          <Button variant="outline" onClick={() => onOpenChange(false)}>取消</Button>
          <Button onClick={save} disabled={saving}>{saving ? "保存中..." : "保存"}</Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}

export function OutletDialog({
  open,
  pool,
  outlet,
  onOpenChange,
  onSaved,
}: {
  open: boolean
  pool: ProxyPool | null
  outlet: ProxyOutlet | null
  onOpenChange: (open: boolean) => void
  onSaved: () => void
}) {
  const [form, setForm] = useState<OutletForm>(emptyOutletForm)
  const [saving, setSaving] = useState(false)

  useEffect(() => {
    if (!open) return
    setForm(outlet ? {
      name: outlet.name,
      protocol: outlet.protocol || "socks5",
      host: outlet.host,
      port: String(outlet.port || ""),
      username: outlet.username || "",
      password: "",
      tags: outlet.tags || "",
      quality_score: String(outlet.quality_score || 0),
      fraud_score: String(outlet.fraud_score || 0),
      used_account_count: String(outlet.used_account_count || 0),
      enabled: outlet.enabled,
    } : emptyOutletForm)
  }, [open, outlet])

  async function save() {
    if (!pool) return
    if (!form.name.trim() || !form.host.trim() || !Number(form.port)) {
      toast.error("请填写出口名称、主机和端口")
      return
    }
    setSaving(true)
    try {
      const payload: Record<string, unknown> = {
        name: form.name.trim(),
        protocol: form.protocol,
        host: form.host.trim(),
        port: Number(form.port),
        username: form.username.trim(),
        tags: form.tags.trim(),
        quality_score: Number(form.quality_score) || 0,
        fraud_score: Number(form.fraud_score) || 0,
        used_account_count: Number(form.used_account_count) || 0,
        enabled: form.enabled,
      }
      if (!outlet || form.password.trim()) payload.password = form.password
      if (outlet) {
        await apiFetch(`/proxy-outlets/${outlet.id}`, { method: "PUT", body: JSON.stringify(payload) })
      } else {
        await apiFetch(`/proxy-pools/${pool.id}/outlets`, { method: "POST", body: JSON.stringify(payload) })
      }
      toast.success(outlet ? "出口已更新" : "出口已新增")
      onSaved()
      onOpenChange(false)
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "保存失败")
    } finally {
      setSaving(false)
    }
  }

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="max-h-[85vh] w-[calc(100vw-2rem)] overflow-y-auto sm:max-w-3xl">
        <DialogHeader>
          <DialogTitle>{outlet ? "编辑出口" : "新增出口"}</DialogTitle>
          <DialogDescription>
            {pool ? `归属代理池：${pool.name}` : "请先选择代理池"}。密码留空表示不修改，页面不会回显密码。
          </DialogDescription>
        </DialogHeader>
        <div className="grid gap-4 py-2 md:grid-cols-2">
          <Field label="出口名称">
            <Input value={form.name} onChange={(event) => setForm({ ...form, name: event.target.value })} placeholder="例如：US-HOME4 洛杉矶" />
          </Field>
          <Field label="协议">
            <Select value={form.protocol} onValueChange={(value) => setForm({ ...form, protocol: value })}>
              <SelectTrigger><SelectValue /></SelectTrigger>
              <SelectContent>
                <SelectItem value="socks5">SOCKS5</SelectItem>
                <SelectItem value="http">HTTP</SelectItem>
                <SelectItem value="https">HTTPS</SelectItem>
              </SelectContent>
            </Select>
          </Field>
          <Field label="主机">
            <Input value={form.host} onChange={(event) => setForm({ ...form, host: event.target.value })} placeholder="127.0.0.1 或 resin" />
          </Field>
          <Field label="端口">
            <Input inputMode="numeric" value={form.port} onChange={(event) => setForm({ ...form, port: event.target.value })} placeholder="2260" />
          </Field>
          <Field label="账号（可选）">
            <Input value={form.username} onChange={(event) => setForm({ ...form, username: event.target.value })} placeholder="代理用户名" />
          </Field>
          <Field label={outlet ? "新密码（留空不改）" : "密码（可选）"}>
            <Input type="password" value={form.password} onChange={(event) => setForm({ ...form, password: event.target.value })} placeholder={outlet ? "留空保持原密码" : "代理密码"} />
          </Field>
          <Field label="质量分">
            <Input inputMode="numeric" value={form.quality_score} onChange={(event) => setForm({ ...form, quality_score: event.target.value })} />
          </Field>
          <Field label="欺诈分">
            <Input inputMode="numeric" value={form.fraud_score} onChange={(event) => setForm({ ...form, fraud_score: event.target.value })} />
          </Field>
          <Field label="使用账号数">
            <Input inputMode="numeric" value={form.used_account_count} onChange={(event) => setForm({ ...form, used_account_count: event.target.value })} />
          </Field>
          <Field label="标签">
            <Input value={form.tags} onChange={(event) => setForm({ ...form, tags: event.target.value })} placeholder="洛杉矶, 粘性, CPA" />
          </Field>
          <div className="flex items-center justify-between rounded-lg border border-border px-3 py-2.5 md:col-span-2">
            <div>
              <p className="text-sm font-medium">启用出口</p>
              <p className="text-xs text-muted-foreground">关闭后保留配置，但不会作为可用出口展示。</p>
            </div>
            <Switch checked={form.enabled} onCheckedChange={(checked) => setForm({ ...form, enabled: checked })} />
          </div>
        </div>
        <DialogFooter>
          <Button variant="outline" onClick={() => onOpenChange(false)}>取消</Button>
          <Button onClick={save} disabled={saving || !pool}>{saving ? "保存中..." : "保存"}</Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}

function Field({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div className="grid gap-2">
      <Label>{label}</Label>
      {children}
    </div>
  )
}

export function providerLabel(provider: string) {
  const value = (provider ?? "").toLowerCase()
  if (value === "resin") return "Resin 代理池"
  if (value === "jf") return "JF / 订阅代理池"
  return "自定义代理池"
}

export function qualityTone(score: number): "success" | "warning" | "danger" {
  if (score >= 80) return "success"
  if (score >= 60) return "warning"
  return "danger"
}

export function fraudTone(score: number): "success" | "warning" | "danger" {
  if (score <= 30) return "success"
  if (score <= 60) return "warning"
  return "danger"
}

export function latencyTone(value?: number | null) {
  if (value == null) return "text-muted-foreground"
  if (value <= 600) return "text-success"
  if (value <= 1500) return "text-warning"
  return "text-danger"
}
