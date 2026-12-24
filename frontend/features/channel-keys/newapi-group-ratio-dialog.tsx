"use client"

import { useEffect, useState } from "react"
import { Loader2, Plus, Save, SlidersHorizontal, Trash2 } from "lucide-react"
import { toast } from "sonner"
import { Button } from "@/components/ui/button"
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
  DialogTrigger,
} from "@/components/ui/dialog"
import { Input } from "@/components/ui/input"
import { apiFetch } from "@/lib/api"

interface GroupRatioRow {
  name: string
  ratio: string
}

export function NewAPIGroupRatioDialog({
  siteID,
  onSaved,
}: {
  siteID: number
  onSaved: () => void | Promise<void>
}) {
  const [open, setOpen] = useState(false)
  const [loading, setLoading] = useState(false)
  const [saving, setSaving] = useState(false)
  const [canWrite, setCanWrite] = useState(false)
  const [reason, setReason] = useState("")
  const [rows, setRows] = useState<GroupRatioRow[]>([])
  const [newName, setNewName] = useState("")
  const [newRatio, setNewRatio] = useState("1")

  useEffect(() => {
    if (!open) return
    let cancelled = false
    setLoading(true)
    void apiFetch<{ ratios: Record<string, number>; can_write: boolean; write_disabled_reason?: string }>(
      `/owned-sites/${siteID}/newapi/group-ratios`,
    )
      .then((res) => {
        if (cancelled) return
        setCanWrite(Boolean(res.can_write))
        setReason(res.write_disabled_reason || "")
        const list = Object.entries(res.ratios ?? {})
          .sort(([a], [b]) => a.localeCompare(b))
          .map(([name, val]) => ({ name, ratio: String(val) }))
        setRows(list)
      })
      .catch((err) => {
        if (!cancelled) toast.error(err instanceof Error ? err.message : "读取销售组倍率失败")
      })
      .finally(() => {
        if (!cancelled) setLoading(false)
      })
    return () => {
      cancelled = true
    }
  }, [open, siteID])

  function addRow() {
    const trimmed = newName.trim()
    const num = Number(newRatio)
    if (!trimmed) {
      toast.error("请输入销售组名称")
      return
    }
    if (!Number.isFinite(num) || num < 0) {
      toast.error("请输入有效的分组倍率（≥ 0）")
      return
    }
    if (rows.some((r) => r.name === trimmed)) {
      toast.error(`分组「${trimmed}」已存在`)
      return
    }
    setRows((prev) => [...prev, { name: trimmed, ratio: String(num) }])
    setNewName("")
    setNewRatio("1")
  }

  async function handleSave() {
    if (!canWrite) return
    const payload: Record<string, number> = {}
    for (const r of rows) {
      const name = r.name.trim()
      const num = Number(r.ratio)
      if (!name) continue
      if (!Number.isFinite(num) || num < 0) {
        toast.error(`分组「${name}」倍率无效`)
        return
      }
      payload[name] = num
    }
    if (Object.keys(payload).length === 0) {
      toast.error("至少保留一个有效销售组")
      return
    }
    setSaving(true)
    try {
      await apiFetch(`/owned-sites/${siteID}/newapi/group-ratios`, {
        method: "PUT",
        body: JSON.stringify({ ratios: payload }),
      })
      toast.success("NewAPI 销售组倍率（GroupRatio）已保存")
      setOpen(false)
      await onSaved()
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "保存销售组倍率失败")
    } finally {
      setSaving(false)
    }
  }

  return (
    <Dialog open={open} onOpenChange={(next) => !saving && setOpen(next)}>
      <DialogTrigger asChild>
        <Button type="button" size="sm" variant="outline" className="gap-1.5">
          <SlidersHorizontal className="size-3.5" />
          校准组倍率
        </Button>
      </DialogTrigger>
      <DialogContent className="max-h-[86vh] overflow-y-auto sm:max-w-lg">
        <DialogHeader>
          <DialogTitle>NewAPI 销售组倍率（GroupRatio）校准</DialogTitle>
          <DialogDescription>
            直接读取并调整 NewAPI 全局 options.GroupRatio 配置，无需切回主站后台。
          </DialogDescription>
        </DialogHeader>
        {loading ? (
          <div className="flex items-center justify-center py-8 text-xs text-muted-foreground">
            <Loader2 className="mr-2 size-4 animate-spin" />
            读取 GroupRatio…
          </div>
        ) : (
          <div className="space-y-3 text-xs">
            {!canWrite && reason ? (
              <p className="rounded-md border border-warning/35 bg-warning/10 px-3 py-2 text-warning">{reason}</p>
            ) : null}
            <div className="max-h-64 space-y-2 overflow-y-auto rounded-md border border-border p-2.5">
              {rows.length === 0 ? (
                <p className="py-4 text-center text-muted-foreground">暂无销售组倍率配置</p>
              ) : (
                rows.map((row, idx) => (
                  <div key={row.name} className="flex items-center gap-2">
                    <span className="min-w-0 flex-1 truncate font-medium text-foreground">{row.name}</span>
                    <Input
                      type="number"
                      step="0.01"
                      min={0}
                      className="h-8 w-28 font-mono text-xs"
                      value={row.ratio}
                      disabled={!canWrite || saving}
                      onChange={(e) =>
                        setRows((prev) => prev.map((item, i) => (i === idx ? { ...item, ratio: e.target.value } : item)))
                      }
                    />
                    {canWrite ? (
                      <Button
                        type="button"
                        size="icon"
                        variant="ghost"
                        className="size-8 text-muted-foreground hover:text-danger"
                        disabled={saving}
                        onClick={() => setRows((prev) => prev.filter((_, i) => i !== idx))}
                        aria-label={`移除分组 ${row.name}`}
                      >
                        <Trash2 className="size-3.5" />
                      </Button>
                    ) : null}
                  </div>
                ))
              )}
            </div>
            {canWrite ? (
              <div className="flex items-center gap-2">
                <Input
                  value={newName}
                  onChange={(e) => setNewName(e.target.value)}
                  placeholder="新增销售组名（如 vip）"
                  className="h-8 flex-1 text-xs"
                  disabled={saving}
                />
                <Input
                  type="number"
                  step="0.01"
                  min={0}
                  value={newRatio}
                  onChange={(e) => setNewRatio(e.target.value)}
                  placeholder="倍率"
                  className="h-8 w-24 text-xs"
                  disabled={saving}
                />
                <Button type="button" size="sm" variant="outline" className="h-8 gap-1 px-2.5 text-xs" disabled={saving} onClick={addRow}>
                  <Plus className="size-3.5" />
                  添加
                </Button>
              </div>
            ) : null}
          </div>
        )}
        <DialogFooter>
          <Button type="button" variant="outline" disabled={saving} onClick={() => setOpen(false)}>
            取消
          </Button>
          <Button type="button" disabled={!canWrite || loading || saving} onClick={() => void handleSave()}>
            {saving ? <Loader2 className="mr-1.5 size-3.5 animate-spin" /> : <Save className="mr-1.5 size-3.5" />}
            保存到 NewAPI
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
