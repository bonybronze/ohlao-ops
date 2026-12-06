"use client"

import { useEffect, useMemo, useState } from "react"
import { Check, Layers, Loader2 } from "lucide-react"
import { toast } from "sonner"
import { Button } from "@/components/ui/button"
import { Checkbox } from "@/components/ui/checkbox"
import { Popover, PopoverContent, PopoverTrigger } from "@/components/ui/popover"
import { SearchInput } from "@/components/ui/search-input"
import { apiFetch } from "@/lib/api"
import type {
  ChannelKeyLinkedAccount,
  ChannelKeySub2APIGroupOption,
} from "@/lib/api-types"
import { formatRatio } from "@/lib/format"
import { cn } from "@/lib/utils"

/**
 * 密钥关联 Sub2API 账号的行内分组快速编辑 Popover。
 */
export function AccountGroupsPopover({
  channelId,
  account,
  allGroups,
  canWrite,
  writeDisabledReason,
  onUpdated,
}: {
  channelId: number
  account: ChannelKeyLinkedAccount
  allGroups: ChannelKeySub2APIGroupOption[]
  canWrite: boolean
  writeDisabledReason?: string
  onUpdated: () => void
}) {
  const [open, setOpen] = useState(false)
  const [search, setSearch] = useState("")
  const [selectedIDs, setSelectedIDs] = useState<number[]>(() => account.groups.map((g) => g.id))
  const [saving, setSaving] = useState(false)
  const [mixedConflictMsg, setMixedConflictMsg] = useState<string | null>(null)

  useEffect(() => {
    if (open) {
      setSelectedIDs(account.groups.map((g) => g.id))
      setSearch("")
      setMixedConflictMsg(null)
    }
  }, [open, account])

  const filteredGroups = useMemo(() => {
    const plat = account.platform.trim().toLowerCase()
    const kw = search.trim().toLowerCase()
    return allGroups.filter((g) => {
      const gPlat = g.platform.trim().toLowerCase()
      if (plat && gPlat && gPlat !== plat) return false
      if (!kw) return true
      return g.name.toLowerCase().includes(kw) || String(g.id).includes(kw)
    })
  }, [account.platform, allGroups, search])

  function toggleGroup(id: number, checked: boolean) {
    setMixedConflictMsg(null)
    setSelectedIDs((prev) => {
      if (checked) {
        return prev.includes(id) ? prev : [...prev, id]
      }
      return prev.filter((item) => item !== id)
    })
  }

  async function saveGroups(confirmMixed = false) {
    setSaving(true)
    setMixedConflictMsg(null)
    try {
      await apiFetch(`/channels/${channelId}/keys-workspace/accounts/${account.id}/groups`, {
        method: "PUT",
        body: JSON.stringify({
          group_ids: selectedIDs,
          confirm_mixed_channel_risk: confirmMixed,
        }),
      })
      toast.success(`账号 #${account.id} 分组已更新`)
      setOpen(false)
      onUpdated()
    } catch (e) {
      const err = e as Error & { body?: { mixed_channel_conflict?: boolean } }
      if (err.body?.mixed_channel_conflict) {
        setMixedConflictMsg(err.message || "检测到混合渠道风险，请确认后再保存")
      } else {
        toast.error(err.message || "更新分组失败")
      }
    } finally {
      setSaving(false)
    }
  }

  return (
    <Popover open={open} onOpenChange={setOpen}>
      <PopoverTrigger asChild>
        <Button
          type="button"
          size="sm"
          variant="outline"
          className="h-6 gap-1 rounded-[var(--ui-radius)] px-1.5 text-[11px]"
          aria-label="管理分组"
          disabled={!canWrite}
          title={canWrite ? "快速勾选或取消我方 Sub2API 分组" : writeDisabledReason || "当前只读模式"}
        >
          <Layers className="size-3" />
          {account.groups.length > 0 ? "改组" : "绑定分组"}
        </Button>
      </PopoverTrigger>
      <PopoverContent align="start" className="w-80 p-3">
        <div className="space-y-2.5">
          <div className="flex items-center justify-between gap-2">
            <div className="min-w-0">
              <p className="truncate text-xs font-semibold text-foreground">
                #{account.id} {account.name}
              </p>
              <p className="text-[0.72rem] text-muted-foreground">
                平台 {account.platform.toUpperCase()} · 已选 {selectedIDs.length} 个分组
              </p>
            </div>
          </div>
          <SearchInput
            value={search}
            onChange={setSearch}
            placeholder="筛选我方分组..."
            inputClassName="h-7 text-xs"
          />
          <div className="max-h-52 space-y-1 overflow-y-auto pr-1">
            {filteredGroups.length === 0 ? (
              <p className="py-4 text-center text-xs text-muted-foreground">暂无同平台可用分组</p>
            ) : (
              filteredGroups.map((g) => {
                const checked = selectedIDs.includes(g.id)
                return (
                  <label
                    key={g.id}
                    className={cn(
                      "flex cursor-pointer items-center justify-between gap-2 rounded-[var(--ui-radius)] border px-2 py-1.5 text-xs transition-colors",
                      checked ? "border-brand/40 bg-brand/8" : "border-transparent hover:bg-muted/60",
                    )}
                  >
                    <span className="flex min-w-0 items-center gap-2">
                      <Checkbox
                        checked={checked}
                        onCheckedChange={(v) => toggleGroup(g.id, v === true)}
                        aria-label={`选择分组 ${g.name}`}
                      />
                      <span className="truncate font-medium text-foreground">{g.name}</span>
                    </span>
                    <span className="shrink-0 font-mono text-[0.7rem] text-muted-foreground tabular-nums">
                      ×{formatRatio(g.rate_multiplier)}
                    </span>
                  </label>
                )
              })
            )}
          </div>
          {selectedIDs.length === 0 ? (
            <p className="rounded bg-warning/10 px-2 py-1 text-[0.72rem] text-warning">
              提示：清空全部分组后，该账号将不再参与任何分组调度。
            </p>
          ) : null}
          {mixedConflictMsg ? (
            <div className="space-y-1.5 rounded-[var(--ui-radius)] border border-warning/40 bg-warning/10 p-2 text-xs text-warning">
              <p className="font-medium">{mixedConflictMsg}</p>
              <Button
                type="button"
                size="sm"
                variant="outline"
                className="h-6 border-warning/50 text-xs text-warning hover:bg-warning/15"
                disabled={saving}
                onClick={() => void saveGroups(true)}
              >
                {saving ? "确认中…" : "确认混合渠道风险并保存"}
              </Button>
            </div>
          ) : null}
          <div className="flex items-center justify-end gap-1.5 border-t border-border pt-2">
            <Button type="button" size="sm" variant="ghost" className="h-7 px-2 text-xs" onClick={() => setOpen(false)}>
              取消
            </Button>
            <Button type="button" size="sm" className="h-7 px-3 text-xs" disabled={saving} onClick={() => void saveGroups(false)}>
              {saving ? <Loader2 className="mr-1 size-3 animate-spin" /> : <Check className="mr-1 size-3" />}
              保存
            </Button>
          </div>
        </div>
      </PopoverContent>
    </Popover>
  )
}
