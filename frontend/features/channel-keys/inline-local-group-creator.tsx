"use client"

import { useEffect, useState } from "react"
import { Loader2, Plus, X } from "lucide-react"
import { toast } from "sonner"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select"
import { apiFetch } from "@/lib/api"
import type { LocalSub2APIGroup } from "@/lib/api-types"
import { PLATFORM_OPTIONS } from "@/features/channel-keys/shared"

export interface InlineLocalGroupCreatorProps {
  defaultPlatform?: string
  canWrite?: boolean
  disabled?: boolean
  onCreated: (group: LocalSub2APIGroup) => void | Promise<void>
}

/**
 * 弹窗内就地新建本地 Sub2API 分组：无需切到分组管理页，建完自动刷新并勾选。
 */
export function InlineLocalGroupCreator({
  defaultPlatform = "openai",
  canWrite = true,
  disabled = false,
  onCreated,
}: InlineLocalGroupCreatorProps) {
  const normalizedDefault =
    defaultPlatform && defaultPlatform !== "auto" ? defaultPlatform.toLowerCase() : "openai"
  const [open, setOpen] = useState(false)
  const [name, setName] = useState("")
  const [platform, setPlatform] = useState(normalizedDefault)
  const [rate, setRate] = useState("1")
  const [creating, setCreating] = useState(false)

  useEffect(() => {
    if (!open) {
      setPlatform(normalizedDefault)
    }
  }, [normalizedDefault, open])

  if (!canWrite) return null

  async function handleCreate() {
    const trimmed = name.trim()
    const rateNum = Number(rate.trim())
    if (!trimmed) {
      toast.error("请输入新分组名称")
      return
    }
    if (rate.trim() === "" || !Number.isFinite(rateNum) || rateNum < 0) {
      toast.error("请输入有效的分组倍率（≥ 0）")
      return
    }
    setCreating(true)
    try {
      const created = await apiFetch<LocalSub2APIGroup>("/ohlao/groups", {
        method: "POST",
        body: JSON.stringify({
          name: trimmed,
          platform: platform || "openai",
          rate_multiplier: rateNum,
          status: "active",
        }),
      })
      toast.success(`已新建本地分组「${created.name || trimmed}」并自动选中`)
      setName("")
      setRate("1")
      setOpen(false)
      await onCreated(created)
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "新建本地分组失败")
    } finally {
      setCreating(false)
    }
  }

  if (!open) {
    return (
      <Button
        type="button"
        size="sm"
        variant="ghost"
        className="h-6 gap-1 px-2 text-[11px] text-brand hover:bg-brand/10 hover:text-brand"
        disabled={disabled}
        onClick={() => setOpen(true)}
      >
        <Plus className="size-3" />
        新建本地分组
      </Button>
    )
  }

  return (
    <div className="mt-1.5 flex flex-wrap items-center gap-1.5 rounded-[var(--ui-radius)] border border-brand/30 bg-brand/5 p-2 text-xs">
      <Input
        value={name}
        onChange={(e) => setName(e.target.value)}
        placeholder="分组名（如 openai-pro）"
        className="h-7 min-w-[120px] flex-1 bg-background text-xs"
        disabled={creating || disabled}
        onKeyDown={(e) => {
          if (e.nativeEvent.isComposing || e.keyCode === 229) return
          if (e.key === "Enter") {
            e.preventDefault()
            void handleCreate()
          }
        }}
      />
      <Select value={platform} onValueChange={setPlatform} disabled={creating || disabled}>
        <SelectTrigger className="h-7 w-28 bg-background text-xs">
          <SelectValue />
        </SelectTrigger>
        <SelectContent>
          {PLATFORM_OPTIONS.map((p) => (
            <SelectItem key={p.value} value={p.value}>
              {p.label}
            </SelectItem>
          ))}
        </SelectContent>
      </Select>
      <Input
        type="number"
        step="0.01"
        min={0}
        value={rate}
        onChange={(e) => setRate(e.target.value)}
        placeholder="倍率"
        title="分组售卖倍率"
        className="h-7 w-20 bg-background text-xs"
        disabled={creating || disabled}
      />
      <Button
        type="button"
        size="sm"
        className="h-7 gap-1 px-2.5 text-xs"
        disabled={creating || disabled}
        onClick={() => void handleCreate()}
      >
        {creating ? <Loader2 className="size-3 animate-spin" /> : <Plus className="size-3" />}
        创建
      </Button>
      <Button
        type="button"
        size="icon"
        variant="ghost"
        className="size-7"
        disabled={creating}
        onClick={() => setOpen(false)}
        aria-label="取消新建本地分组"
      >
        <X className="size-3.5" />
      </Button>
    </div>
  )
}
