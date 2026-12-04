"use client"

import { useEffect, useMemo, useState } from "react"
import type { ReactNode } from "react"
import { toast } from "sonner"
import { Gauge, Pencil, Plus, RefreshCw, Router, ShieldCheck, Trash2, Wifi } from "lucide-react"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card"
import { useConfirm } from "@/components/ui/confirm-dialog"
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
import { relativeTime } from "@/lib/format"
import { useProxyPools } from "@/lib/queries"
import { useTriggerRefresh } from "@/lib/refresh-context"
import { cn } from "@/lib/utils"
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

export default function ProxyPoolsPage() {
  const pools = useProxyPools()
  const refresh = useTriggerRefresh()
  const { confirm, dialog: confirmDialog } = useConfirm()
  const [activePoolID, setActivePoolID] = useState<number | null>(null)
  const [poolDialog, setPoolDialog] = useState<{ open: boolean; pool: ProxyPool | null }>({ open: false, pool: null })
  const [outletDialog, setOutletDialog] = useState<{ open: boolean; outlet: ProxyOutlet | null }>({ open: false, outlet: null })
  const [checkingOutletID, setCheckingOutletID] = useState<number | null>(null)
  const [deletingID, setDeletingID] = useState<string | null>(null)

  const list = pools.data ?? []
  const activePool = useMemo(
    () => list.find((pool) => pool.id === activePoolID) ?? list[0] ?? null,
    [activePoolID, list],
  )

  useEffect(() => {
    if (!activePool && list.length > 0) setActivePoolID(list[0].id)
  }, [activePool, list])

  function refreshAll() {
    refresh()
    pools.refetch()
  }

  async function checkOutlet(outlet: ProxyOutlet) {
    setCheckingOutletID(outlet.id)
    try {
      await apiFetch(`/proxy-outlets/${outlet.id}/check`, { method: "POST" })
      toast.success(`${outlet.name} 测速完成`)
      refreshAll()
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "测速失败")
      refreshAll()
    } finally {
      setCheckingOutletID(null)
    }
  }

  async function deletePool(pool: ProxyPool) {
    const ok = await confirm({
      title: `删除代理池「${pool.name}」？`,
      description: "池下所有出口节点也会一起删除，且无法恢复。",
      confirmLabel: "删除",
      destructive: true,
    })
    if (!ok) return
    setDeletingID(`pool:${pool.id}`)
    try {
      await apiFetch(`/proxy-pools/${pool.id}`, { method: "DELETE" })
      toast.success("代理池已删除")
      if (activePoolID === pool.id) setActivePoolID(null)
      refreshAll()
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "删除失败")
    } finally {
      setDeletingID(null)
    }
  }

  async function deleteOutlet(outlet: ProxyOutlet) {
    const ok = await confirm({
      title: `删除出口「${outlet.name}」？`,
      description: "删除后将不再显示该出口节点及测速信息。",
      confirmLabel: "删除",
      destructive: true,
    })
    if (!ok) return
    setDeletingID(`outlet:${outlet.id}`)
    try {
      await apiFetch(`/proxy-outlets/${outlet.id}`, { method: "DELETE" })
      toast.success("出口已删除")
      refreshAll()
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "删除失败")
    } finally {
      setDeletingID(null)
    }
  }

  return (
    <div className="space-y-3">
      <div className="flex flex-col gap-3 lg:flex-row lg:items-end lg:justify-between">
        <div>
          <p className="text-xs text-muted-foreground">
            出站代理池只做连通测速与占用展示。
          </p>
        </div>
        <div className="flex flex-wrap items-center gap-2">
          <Button variant="outline" size="sm" className="gap-1.5" onClick={refreshAll}>
            <RefreshCw className={cn("size-3.5", pools.loading ? "animate-spin" : "")} />
            刷新
          </Button>
          <Button size="sm" className="gap-1.5" onClick={() => setPoolDialog({ open: true, pool: null })}>
            <Plus className="size-3.5" />
            新增代理池
          </Button>
        </div>
      </div>

      <div className="grid grid-cols-1 gap-3 xl:grid-cols-[340px_minmax(0,1fr)]">
        <Card className="border border-border shadow-none">
          <CardHeader className="pb-3">
            <CardTitle className="flex items-center gap-2 text-base font-semibold">
              <Router className="size-4" />
              代理池
            </CardTitle>
          </CardHeader>
          <CardContent className="space-y-2">
            {list.length === 0 ? (
              <div className="rounded-lg border border-dashed border-border px-4 py-8 text-center">
                <p className="text-sm font-medium">还没有代理池</p>
                <p className="mt-1 text-xs text-muted-foreground">先新增一个 Resin 或自定义代理池，再添加出口节点。</p>
                <Button className="mt-3 gap-1.5" size="sm" onClick={() => setPoolDialog({ open: true, pool: null })}>
                  <Plus className="size-3.5" />
                  新增代理池
                </Button>
              </div>
            ) : (
              list.map((pool) => (
                <PoolCard
                  key={pool.id}
                  pool={pool}
                  active={activePool?.id === pool.id}
                  deleting={deletingID === `pool:${pool.id}`}
                  onSelect={() => setActivePoolID(pool.id)}
                  onEdit={() => setPoolDialog({ open: true, pool })}
                  onDelete={() => deletePool(pool)}
                />
              ))
            )}
          </CardContent>
        </Card>

        <Card className="border border-border shadow-none">
          <CardHeader className="flex flex-col gap-3 pb-3 lg:flex-row lg:items-center lg:justify-between">
            <div>
              <CardTitle className="flex items-center gap-2 text-base font-semibold">
                <Wifi className="size-4" />
                出口节点
              </CardTitle>
              <p className="mt-1 text-xs text-muted-foreground">
                {activePool ? `当前代理池：${activePool.name}` : "选择一个代理池后管理出口节点。"}
              </p>
            </div>
            <Button
              size="sm"
              className="h-8 gap-1.5"
              disabled={!activePool}
              onClick={() => setOutletDialog({ open: true, outlet: null })}
            >
              <Plus className="size-3.5" />
              新增出口
            </Button>
          </CardHeader>
          <CardContent>
            {activePool ? (
              <OutletGrid
                outlets={activePool.outlets ?? []}
                checkingOutletID={checkingOutletID}
                deletingID={deletingID}
                onCheck={checkOutlet}
                onEdit={(outlet) => setOutletDialog({ open: true, outlet })}
                onDelete={deleteOutlet}
              />
            ) : (
              <div className="rounded-lg border border-dashed border-border px-6 py-10 text-center text-sm text-muted-foreground">
                暂无代理池
              </div>
            )}
          </CardContent>
        </Card>
      </div>

      <PoolDialog
        open={poolDialog.open}
        pool={poolDialog.pool}
        onOpenChange={(open) => setPoolDialog({ open, pool: open ? poolDialog.pool : null })}
        onSaved={refreshAll}
      />
      <OutletDialog
        open={outletDialog.open}
        pool={activePool}
        outlet={outletDialog.outlet}
        onOpenChange={(open) => setOutletDialog({ open, outlet: open ? outletDialog.outlet : null })}
        onSaved={refreshAll}
      />
      {confirmDialog}
    </div>
  )
}

function PoolCard({
  pool,
  active,
  deleting,
  onSelect,
  onEdit,
  onDelete,
}: {
  pool: ProxyPool
  active: boolean
  deleting: boolean
  onSelect: () => void
  onEdit: () => void
  onDelete: () => void
}) {
  const outlets = pool.outlets ?? []
  const healthy = outlets.filter((outlet) => outlet.enabled && !outlet.last_error).length
  const accountCount = outlets.reduce((sum, outlet) => sum + (outlet.used_account_count || 0), 0)
  return (
    <div
      className={cn(
        "w-full rounded-lg border bg-background p-3 text-left transition-colors hover:border-foreground/30",
        active ? "border-foreground shadow-sm" : "border-border",
      )}
    >
      <button type="button" onClick={onSelect} className="w-full text-left">
        <div className="flex items-start justify-between gap-2">
          <div className="min-w-0">
            <p className="truncate text-sm font-semibold text-foreground">{pool.name}</p>
            <p className="mt-0.5 text-xs text-muted-foreground">{providerLabel(pool.provider)}</p>
          </div>
          <Badge variant="outline" className={pool.enabled ? "border-success/30 text-success" : "border-muted-foreground/30 text-muted-foreground"}>
            {pool.enabled ? "启用" : "停用"}
          </Badge>
        </div>
        {pool.description ? (
          <p className="mt-2 line-clamp-2 text-xs leading-5 text-muted-foreground">{pool.description}</p>
        ) : null}
        <div className="mt-3 grid grid-cols-3 gap-2">
          <MiniMetric label="出口" value={String(outlets.length)} />
          <MiniMetric label="可用" value={String(healthy)} tone={healthy > 0 ? "success" : "warning"} />
          <MiniMetric label="账号" value={String(accountCount)} />
        </div>
      </button>
      <div className="mt-3 flex items-center justify-end gap-2">
        <Button type="button" variant="outline" size="sm" className="h-8 gap-1.5" onClick={onEdit}>
          <Pencil className="size-3.5" />
          编辑
        </Button>
        <Button
          type="button"
          variant="ghost"
          size="sm"
          className="h-8 gap-1.5 text-danger hover:text-danger"
          disabled={deleting}
          onClick={onDelete}
        >
          <Trash2 className="size-3.5" />
          删除
        </Button>
      </div>
    </div>
  )
}

function OutletGrid({
  outlets,
  checkingOutletID,
  deletingID,
  onCheck,
  onEdit,
  onDelete,
}: {
  outlets: ProxyOutlet[]
  checkingOutletID: number | null
  deletingID: string | null
  onCheck: (outlet: ProxyOutlet) => void
  onEdit: (outlet: ProxyOutlet) => void
  onDelete: (outlet: ProxyOutlet) => void
}) {
  if (outlets.length === 0) {
    return (
      <div className="rounded-lg border border-dashed border-border px-6 py-10 text-center">
        <p className="text-sm font-medium">当前代理池还没有出口</p>
        <p className="mt-1 text-xs text-muted-foreground">新增出口后可以测速并记录质量、欺诈分和使用账号数。</p>
      </div>
    )
  }
  return (
    <div className="grid grid-cols-1 gap-2 lg:grid-cols-2 xl:grid-cols-3">
      {outlets.map((outlet) => (
        <OutletCard
          key={outlet.id}
          outlet={outlet}
          checking={checkingOutletID === outlet.id}
          deleting={deletingID === `outlet:${outlet.id}`}
          onCheck={() => onCheck(outlet)}
          onEdit={() => onEdit(outlet)}
          onDelete={() => onDelete(outlet)}
        />
      ))}
    </div>
  )
}

function OutletCard({
  outlet,
  checking,
  deleting,
  onCheck,
  onEdit,
  onDelete,
}: {
  outlet: ProxyOutlet
  checking: boolean
  deleting: boolean
  onCheck: () => void
  onEdit: () => void
  onDelete: () => void
}) {
  return (
    <div className="rounded-lg border border-border bg-background p-3">
      <div className="flex items-start justify-between gap-2">
        <div className="min-w-0">
          <p className="truncate text-sm font-semibold text-foreground">{outlet.name}</p>
          <p className="mt-0.5 truncate font-mono text-[0.75rem] text-muted-foreground">
            {outlet.protocol}://{outlet.username ? `${outlet.username}@` : ""}{outlet.host}:{outlet.port}
          </p>
        </div>
        <Badge variant="outline" className={outlet.enabled ? "border-success/30 text-success" : "border-muted-foreground/30 text-muted-foreground"}>
          {outlet.enabled ? "启用" : "停用"}
        </Badge>
      </div>

      <div className="mt-2.5 grid grid-cols-3 gap-2">
        <MiniMetric label="质量" value={`${outlet.quality_score || 0}`} tone={qualityTone(outlet.quality_score)} />
        <MiniMetric label="欺诈" value={`${outlet.fraud_score || 0}`} tone={fraudTone(outlet.fraud_score)} />
        <MiniMetric label="账号" value={`${outlet.used_account_count || 0}`} />
      </div>

      <div className="mt-2.5 rounded-lg border border-border bg-muted/20 p-2">
        <div className="flex items-center justify-between gap-2">
          <span className="text-[0.75rem] text-muted-foreground">出口 IP</span>
          <span className="truncate font-mono text-xs font-medium text-foreground">{outlet.last_ip || "未检测"}</span>
        </div>
        <div className="mt-1 flex items-center justify-between gap-2">
          <span className="text-[0.75rem] text-muted-foreground">延迟</span>
          <span className={cn("text-xs font-semibold tabular-nums", latencyTone(outlet.last_latency_ms))}>
            {outlet.last_latency_ms == null ? "—" : `${outlet.last_latency_ms}ms`}
          </span>
        </div>
        <div className="mt-1 flex items-center justify-between gap-2">
          <span className="text-[0.75rem] text-muted-foreground">刷新</span>
          <span className="text-xs text-muted-foreground">{relativeTime(outlet.last_checked_at)}</span>
        </div>
      </div>

      {outlet.tags ? (
        <div className="mt-2 flex flex-wrap gap-1">
          {outlet.tags.split(/[,，\s]+/).filter(Boolean).slice(0, 6).map((tag) => (
            <span key={tag} className="rounded bg-muted px-1.5 py-0.5 text-[0.75rem] text-muted-foreground">{tag}</span>
          ))}
        </div>
      ) : null}

      {outlet.last_error ? (
        <p className="mt-2 line-clamp-2 rounded-md bg-danger/5 px-2.5 py-2 text-xs leading-5 text-danger" title={outlet.last_error}>
          {outlet.last_error}
        </p>
      ) : null}

      <div className="mt-3 flex flex-wrap items-center justify-end gap-2">
        <Button variant="outline" size="sm" className="h-8 gap-1.5" disabled={checking} onClick={onCheck}>
          <RefreshCw className={cn("size-3.5", checking ? "animate-spin" : "")} />
          测速
        </Button>
        <Button variant="outline" size="sm" className="h-8 gap-1.5" onClick={onEdit}>
          <Pencil className="size-3.5" />
          编辑
        </Button>
        <Button variant="ghost" size="sm" className="h-8 gap-1.5 text-danger hover:text-danger" disabled={deleting} onClick={onDelete}>
          <Trash2 className="size-3.5" />
          删除
        </Button>
      </div>
    </div>
  )
}

function PoolDialog({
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

function OutletDialog({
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

function MiniMetric({ label, value, tone = "default" }: { label: string; value: string; tone?: "default" | "success" | "warning" | "danger" }) {
  const toneClass = {
    default: "text-foreground",
    success: "text-success",
    warning: "text-warning",
    danger: "text-danger",
  }[tone]
  return (
    <div className="rounded-md bg-muted/30 px-2.5 py-2">
      <p className="text-[0.75rem] text-muted-foreground">{label}</p>
      <p className={cn("mt-1 text-sm font-bold tabular-nums", toneClass)}>{value}</p>
    </div>
  )
}

function providerLabel(provider: string) {
  const value = (provider ?? "").toLowerCase()
  if (value === "resin") return "Resin 代理池"
  if (value === "jf") return "JF / 订阅代理池"
  return "自定义代理池"
}

function qualityTone(score: number): "success" | "warning" | "danger" {
  if (score >= 80) return "success"
  if (score >= 60) return "warning"
  return "danger"
}

function fraudTone(score: number): "success" | "warning" | "danger" {
  if (score <= 30) return "success"
  if (score <= 60) return "warning"
  return "danger"
}

function latencyTone(value?: number | null) {
  if (value == null) return "text-muted-foreground"
  if (value <= 600) return "text-success"
  if (value <= 1500) return "text-warning"
  return "text-danger"
}
