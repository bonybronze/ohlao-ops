"use client"

import { useEffect, useState } from "react"
import { Download, Loader2, Save } from "lucide-react"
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
import { Textarea } from "@/components/ui/textarea"
import { apiFetch } from "@/lib/api"

interface NewAPIChannelDetail {
  id: number
  name: string
  type: number
  group: string
  status: number
  priority: number
  weight: number
  models: string
  model_mapping: string
  base_url: string
}

export function NewAPIChannelEditDialog({
  open,
  onOpenChange,
  siteID,
  channelID,
  channelName,
  canWrite,
  onSaved,
}: {
  open: boolean
  onOpenChange: (open: boolean) => void
  siteID: number
  channelID: number | null
  channelName: string
  canWrite: boolean
  onSaved: () => void | Promise<void>
}) {
  const [loading, setLoading] = useState(false)
  const [saving, setSaving] = useState(false)
  const [fetchingModels, setFetchingModels] = useState(false)
  const [name, setName] = useState("")
  const [group, setGroup] = useState("")
  const [priority, setPriority] = useState("0")
  const [weight, setWeight] = useState("0")
  const [models, setModels] = useState("")
  const [modelMapping, setModelMapping] = useState("")
  const [error, setError] = useState<string | null>(null)

  useEffect(() => {
    if (!open || !channelID) return
    let cancelled = false
    setLoading(true)
    setError(null)
    void apiFetch<NewAPIChannelDetail>(`/owned-sites/${siteID}/newapi/channels/${channelID}`)
      .then((detail) => {
        if (cancelled) return
        setName(detail.name || channelName)
        setGroup(detail.group || "default")
        setPriority(String(detail.priority ?? 0))
        setWeight(String(detail.weight ?? 0))
        setModels(detail.models || "")
        setModelMapping(detail.model_mapping || "")
      })
      .catch((err) => {
        if (!cancelled) setError(err instanceof Error ? err.message : "读取渠道配置失败")
      })
      .finally(() => {
        if (!cancelled) setLoading(false)
      })
    return () => {
      cancelled = true
    }
  }, [open, siteID, channelID, channelName])

  async function handleFetchModels() {
    if (!channelID || !canWrite) return
    setFetchingModels(true)
    setError(null)
    try {
      const res = await apiFetch<{ models: string[]; count: number }>(
        `/owned-sites/${siteID}/newapi/channels/${channelID}/fetch-models`,
        { method: "POST" },
      )
      const fetched = res.models ?? []
      if (fetched.length === 0) {
        toast.info("上游未返回新模型")
        return
      }
      const existing = models
        .split(",")
        .map((s) => s.trim())
        .filter(Boolean)
      const seen = new Set(existing)
      let added = 0
      for (const m of fetched) {
        if (!seen.has(m)) {
          seen.add(m)
          existing.push(m)
          added++
        }
      }
      setModels(existing.join(","))
      toast.success(added > 0 ? `已增量补齐 ${added} 个上游模型（共 ${existing.length} 个）` : `模型列表已是最新（共 ${existing.length} 个）`)
    } catch (err) {
      const msg = err instanceof Error ? err.message : "拉取上游模型失败"
      setError(msg)
      toast.error(msg)
    } finally {
      setFetchingModels(false)
    }
  }

  async function handleSave() {
    if (!channelID || !canWrite) return
    setError(null)
    const trimmedMapping = modelMapping.trim()
    if (trimmedMapping) {
      try {
        const parsed = JSON.parse(trimmedMapping)
        if (!parsed || typeof parsed !== "object" || Array.isArray(parsed)) {
          throw new Error("模型映射必须是 JSON 对象")
        }
      } catch (e) {
        setError(e instanceof Error ? e.message : "模型映射 JSON 格式无效")
        return
      }
    }
    setSaving(true)
    try {
      await apiFetch(`/owned-sites/${siteID}/newapi/channels/${channelID}`, {
        method: "PUT",
        body: JSON.stringify({
          name: name.trim(),
          group: group.trim() || "default",
          priority: Math.trunc(Number(priority) || 0),
          weight: Math.max(0, Math.trunc(Number(weight) || 0)),
          models: models
            .split(/[\n,]+/)
            .map((s) => s.trim())
            .filter(Boolean)
            .join(","),
          model_mapping: trimmedMapping,
        }),
      })
      toast.success(`NewAPI 渠道「${name.trim() || `#${channelID}`}」配置已保存`)
      onOpenChange(false)
      await onSaved()
    } catch (err) {
      const msg = err instanceof Error ? err.message : "保存渠道配置失败"
      setError(msg)
      toast.error(msg)
    } finally {
      setSaving(false)
    }
  }

  return (
    <Dialog open={open} onOpenChange={(next) => !saving && onOpenChange(next)}>
      <DialogContent className="max-h-[88vh] overflow-y-auto sm:max-w-2xl">
        <DialogHeader>
          <DialogTitle>编辑 NewAPI 渠道 · {channelName || (channelID ? `#${channelID}` : "")}</DialogTitle>
          <DialogDescription>
            安全局部更新渠道分组、优先级、权重、模型白名单与模型映射（自动保护原 API Key 不被覆盖）。
          </DialogDescription>
        </DialogHeader>
        {loading ? (
          <div className="flex items-center justify-center py-8 text-xs text-muted-foreground">
            <Loader2 className="mr-2 size-4 animate-spin" />
            读取渠道详情…
          </div>
        ) : (
          <div className="space-y-3 text-xs">
            {error ? (
              <div role="alert" className="rounded-md border border-danger/35 bg-danger/10 px-3 py-2 text-danger">
                {error}
              </div>
            ) : null}
            <div className="grid gap-3 sm:grid-cols-2">
              <div className="space-y-1">
                <Label htmlFor="na-ch-name">渠道名称</Label>
                <Input id="na-ch-name" value={name} onChange={(e) => setName(e.target.value)} disabled={!canWrite || saving} />
              </div>
              <div className="space-y-1">
                <Label htmlFor="na-ch-group">销售分组（逗号分隔多组）</Label>
                <Input id="na-ch-group" value={group} onChange={(e) => setGroup(e.target.value)} placeholder="default,vip" disabled={!canWrite || saving} />
              </div>
            </div>
            <div className="grid gap-3 sm:grid-cols-2">
              <div className="space-y-1">
                <Label htmlFor="na-ch-prio">优先级（越高越优先）</Label>
                <Input id="na-ch-prio" type="number" value={priority} onChange={(e) => setPriority(e.target.value)} disabled={!canWrite || saving} />
              </div>
              <div className="space-y-1">
                <Label htmlFor="na-ch-weight">权重（≥ 0）</Label>
                <Input id="na-ch-weight" type="number" min={0} value={weight} onChange={(e) => setWeight(e.target.value)} disabled={!canWrite || saving} />
              </div>
            </div>
            <div className="space-y-1.5">
              <div className="flex items-center justify-between gap-2">
                <Label htmlFor="na-ch-models">支持模型列表（逗号分隔）</Label>
                <Button
                  type="button"
                  size="sm"
                  variant="outline"
                  className="h-7 gap-1 px-2 text-xs"
                  disabled={!canWrite || saving || fetchingModels}
                  onClick={() => void handleFetchModels()}
                >
                  {fetchingModels ? <Loader2 className="size-3 animate-spin" /> : <Download className="size-3" />}
                  拉取上游模型增量补齐
                </Button>
              </div>
              <Textarea
                id="na-ch-models"
                rows={4}
                className="font-mono text-xs"
                value={models}
                onChange={(e) => setModels(e.target.value)}
                placeholder="gpt-4o,claude-sonnet-4-5"
                disabled={!canWrite || saving}
              />
            </div>
            <div className="space-y-1">
              <Label htmlFor="na-ch-mapping">模型重定向映射 JSON（可选）</Label>
              <Textarea
                id="na-ch-mapping"
                rows={3}
                className="font-mono text-xs"
                value={modelMapping}
                onChange={(e) => setModelMapping(e.target.value)}
                placeholder='{"gpt-4o":"gpt-4o-2024-11-20"}'
                disabled={!canWrite || saving}
              />
            </div>
          </div>
        )}
        <DialogFooter>
          <Button type="button" variant="outline" disabled={saving} onClick={() => onOpenChange(false)}>
            取消
          </Button>
          <Button type="button" disabled={!canWrite || loading || saving} onClick={() => void handleSave()}>
            {saving ? <Loader2 className="mr-1.5 size-3.5 animate-spin" /> : <Save className="mr-1.5 size-3.5" />}
            保存修改
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
