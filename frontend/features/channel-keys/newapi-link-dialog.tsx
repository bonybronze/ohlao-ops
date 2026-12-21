"use client"

import { useEffect, useMemo, useState, type FormEvent } from "react"
import { AlertTriangle, Check, Link2, Loader2, Send, Unlink } from "lucide-react"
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
import { RadioGroup, RadioGroupItem } from "@/components/ui/radio-group"
import { SearchInput } from "@/components/ui/search-input"
import { Segmented } from "@/components/ui/segmented"
import { apiFetch } from "@/lib/api"
import type {
  Channel,
  ChannelKeyWorkspaceItem,
  ChannelKeyWorkspaceResponse,
  NewAPILinkedChannel,
} from "@/lib/api-types"
import { cn } from "@/lib/utils"
import { maskDisplayKey } from "@/features/channel-keys/shared"

type LinkDialogTab = "bind" | "push"

const TAB_OPTIONS: ReadonlyArray<{ value: LinkDialogTab; label: string }> = [
  { value: "bind", label: "关联已有渠道" },
  { value: "push", label: "推送新建渠道" },
]

function newAPIStatusDot(status?: number): { cls: string; label: string } {
  switch (status) {
    case 1:
      return { cls: "bg-success", label: "已启用" }
    case 2:
      return { cls: "bg-muted-foreground/50", label: "已停用" }
    case 3:
      return { cls: "bg-danger", label: "自动禁用" }
    default:
      return { cls: "bg-muted-foreground/35", label: "未知状态" }
  }
}

export interface NewAPILinkDialogProps {
  item: ChannelKeyWorkspaceItem | null
  channel: Channel | null
  workspace: ChannelKeyWorkspaceResponse | null
  onConfigureAccess?: () => void
  onClose: () => void
  onUpdated: () => Promise<void> | void
}

export function NewAPILinkDialog({
  item,
  channel,
  workspace,
  onConfigureAccess,
  onClose,
  onUpdated,
}: NewAPILinkDialogProps) {
  const [tab, setTab] = useState<LinkDialogTab>("bind")
  const [search, setSearch] = useState("")
  const [manualChannelID, setManualChannelID] = useState("")
  const [busyAction, setBusyAction] = useState<string | null>(null)
  const [error, setError] = useState<string | null>(null)

  // Push-new-channel form state
  const [pushName, setPushName] = useState("")
  const [pushGroups, setPushGroups] = useState("")
  const [pushBaseURL, setPushBaseURL] = useState("")
  const [pushModels, setPushModels] = useState("")
  const [pushEnabled, setPushEnabled] = useState<"disabled" | "enabled">("disabled")

  const availableChannels = workspace?.newapi_channels ?? []
  const availableGroups = workspace?.newapi_groups ?? []
  const canWrite = Boolean(workspace?.newapi_can_write)

  useEffect(() => {
    if (!item || !channel) return
    setTab("bind")
    setSearch("")
    setManualChannelID("")
    setError(null)
    setBusyAction(null)
    const defaultName = item.name ? `${channel.name} · ${item.name}` : channel.name
    setPushName(defaultName)
    const defaultGroup =
      availableGroups.includes("default")
        ? "default"
        : availableGroups[0] || "default"
    setPushGroups(defaultGroup)
    setPushBaseURL((channel.site_url || "").replace(/\/+$/, ""))
    setPushModels("")
    setPushEnabled("disabled")
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [item?.id, channel?.id])

  const linkedIDSet = useMemo(
    () => new Set(item?.linked_channel_ids ?? []),
    [item?.linked_channel_ids],
  )

  const linkedChannels = useMemo<NewAPILinkedChannel[]>(() => {
    if (!item) return []
    if (item.linked_newapi_channels && item.linked_newapi_channels.length > 0) {
      return item.linked_newapi_channels
    }
    return (item.linked_channel_ids ?? []).map((id) => ({
      id,
      name: "",
      status: 0,
      groups: item.sales_groups ?? [],
      claimed: false,
    }))
  }, [item])

  const filteredChannels = useMemo(() => {
    const kw = search.trim().toLowerCase()
    if (!kw) return availableChannels
    return availableChannels.filter((ch) => {
      const hay = `#${ch.id} ${ch.id} ${ch.name} ${(ch.groups ?? []).join(" ")} ${ch.base_url ?? ""}`.toLowerCase()
      return hay.includes(kw)
    })
  }, [availableChannels, search])

  const selectedPushGroupSet = useMemo(
    () =>
      new Set(
        pushGroups
          .split(",")
          .map((s) => s.trim())
          .filter(Boolean),
      ),
    [pushGroups],
  )

  function togglePushGroup(groupName: string) {
    const next = new Set(selectedPushGroupSet)
    if (next.has(groupName)) {
      next.delete(groupName)
    } else {
      next.add(groupName)
    }
    setPushGroups(Array.from(next).join(","))
  }

  async function handleBindChannel(targetChannelID: number, groups?: string[]) {
    if (!item || !channel) return
    setBusyAction(`bind:${targetChannelID}`)
    setError(null)
    try {
      await apiFetch(`/channels/${channel.id}/keys-workspace/newapi-link`, {
        method: "PUT",
        body: JSON.stringify({
          upstream_key_id: item.id,
          newapi_channel_id: targetChannelID,
          sales_groups: groups ?? [],
        }),
      })
      toast.success(`已将密钥「${item.name}」关联至 NewAPI 渠道 #${targetChannelID}`)
      await onUpdated()
      onClose()
    } catch (e) {
      setError((e as Error).message || "关联 NewAPI 渠道失败")
    } finally {
      setBusyAction(null)
    }
  }

  async function handleUnlinkChannel(targetChannelID: number) {
    if (!item || !channel) return
    setBusyAction(`unlink:${targetChannelID}`)
    setError(null)
    try {
      await apiFetch(`/channels/${channel.id}/keys-workspace/newapi-link`, {
        method: "PUT",
        body: JSON.stringify({
          upstream_key_id: item.id,
          newapi_channel_id: targetChannelID,
          unlink: true,
        }),
      })
      toast.success(`已解除 NewAPI 渠道 #${targetChannelID} 关联`)
      await onUpdated()
    } catch (e) {
      setError((e as Error).message || "解除关联失败")
    } finally {
      setBusyAction(null)
    }
  }

  async function handleSubmitManualID(e: FormEvent) {
    e.preventDefault()
    const parsed = Number(manualChannelID.trim())
    if (!Number.isInteger(parsed) || parsed <= 0) {
      setError("请输入有效的 NewAPI 渠道 ID（正整数）")
      return
    }
    await handleBindChannel(parsed)
  }

  async function handlePushSubmit(e: FormEvent) {
    e.preventDefault()
    if (!item || !channel) return
    const trimmedGroup = pushGroups
      .split(",")
      .map((s) => s.trim())
      .filter(Boolean)
      .join(",")
    if (!trimmedGroup) {
      setError("请至少填写或选择一个销售组")
      return
    }
    setBusyAction("push")
    setError(null)
    try {
      const res = await apiFetch<{ channel_id?: number; name?: string }>(
        `/channels/${channel.id}/keys-workspace/newapi-push`,
        {
          method: "POST",
          body: JSON.stringify({
            upstream_key_id: item.id,
            name: pushName.trim(),
            group: trimmedGroup,
            base_url: pushBaseURL.trim(),
            models: pushModels.trim(),
            enabled: pushEnabled === "enabled",
          }),
        },
      )
      const cid = res?.channel_id ? ` #${res.channel_id}` : ""
      toast.success(`已推送并关联到 NewAPI 新渠道${cid}`)
      await onUpdated()
      onClose()
    } catch (e) {
      setError((e as Error).message || "推送 NewAPI 渠道失败")
    } finally {
      setBusyAction(null)
    }
  }

  return (
    <Dialog open={item != null} onOpenChange={(next) => !next && !busyAction && onClose()}>
      <DialogContent className="max-h-[90vh] overflow-y-auto sm:max-w-xl">
        <DialogHeader>
          <DialogTitle className="flex items-center gap-2">
            <Link2 className="size-4 text-brand" />
            <span>关联 NewAPI 渠道</span>
          </DialogTitle>
          <DialogDescription>
            {item ? (
              <span>
                上游密钥 <span className="font-medium text-foreground">{item.name}</span>（
                <span className="font-mono">{maskDisplayKey(item)}</span>）
              </span>
            ) : null}
          </DialogDescription>
        </DialogHeader>

        <div className="space-y-4">
          <Segmented
            value={tab}
            onValueChange={(v) => {
              setTab(v)
              setError(null)
            }}
            options={TAB_OPTIONS}
            ariaLabel="NewAPI 渠道关联方式"
          />

          {error ? (
            <div className="flex items-start gap-2 rounded-[var(--ui-radius)] border border-danger/35 bg-danger/10 px-3 py-2 text-xs text-danger">
              <AlertTriangle className="mt-0.5 size-3.5 shrink-0" />
              <span>{error}</span>
            </div>
          ) : null}

          {tab === "bind" ? (
            <div className="space-y-3">
              {linkedChannels.length > 0 ? (
                <div className="space-y-1.5 rounded-[var(--ui-radius)] border border-border/70 bg-muted/25 p-2.5">
                  <p className="text-xs font-medium text-muted-foreground">当前已关联的 NewAPI 渠道</p>
                  <div className="space-y-1.5">
                    {linkedChannels.map((lc) => {
                      const dot = newAPIStatusDot(lc.status)
                      return (
                        <div
                          key={lc.id}
                          className="flex items-center justify-between gap-2 rounded-[var(--ui-radius)] border border-border/60 bg-background/80 px-2.5 py-1.5 text-xs"
                        >
                          <div className="min-w-0">
                            <div className="flex items-center gap-1.5">
                              <span className={cn("size-2 shrink-0 rounded-full", dot.cls)} title={dot.label} />
                              <span className="font-mono font-semibold text-foreground tabular-nums">#{lc.id}</span>
                              {lc.name ? <span className="truncate font-medium text-foreground">{lc.name}</span> : null}
                              {lc.match_source ? (
                                <span className="rounded bg-muted px-1.5 py-0.5 text-[0.68rem] text-muted-foreground">
                                  {lc.match_source}
                                </span>
                              ) : null}
                            </div>
                            {(lc.groups?.length ?? 0) > 0 ? (
                              <p className="mt-0.5 pl-3.5 text-[0.72rem] text-muted-foreground">
                                销售组：{(lc.groups ?? []).join("、")}
                              </p>
                            ) : null}
                          </div>
                          {lc.claimed ? (
                            <Button
                              type="button"
                              size="sm"
                              variant="ghost"
                              className="h-7 shrink-0 gap-1 px-2 text-xs text-danger hover:bg-danger/10 hover:text-danger"
                              disabled={busyAction != null}
                              onClick={() => void handleUnlinkChannel(lc.id)}
                            >
                              {busyAction === `unlink:${lc.id}` ? (
                                <Loader2 className="size-3 animate-spin" />
                              ) : (
                                <Unlink className="size-3" />
                              )}
                              解除关联
                            </Button>
                          ) : null}
                        </div>
                      )
                    })}
                  </div>
                </div>
              ) : null}

              {availableChannels.length > 0 ? (
                <>
                  <SearchInput
                    value={search}
                    onChange={setSearch}
                    placeholder="搜索 NewAPI 渠道 ID、名称、分组或域名…"
                    className="w-full"
                  />
                  <div className="max-h-64 space-y-1.5 overflow-y-auto pr-1">
                    {filteredChannels.length === 0 ? (
                      <p className="py-6 text-center text-xs text-muted-foreground">暂无匹配的 NewAPI 渠道</p>
                    ) : (
                      filteredChannels.map((ch) => {
                        const dot = newAPIStatusDot(ch.status)
                        const alreadyLinked = linkedIDSet.has(ch.id)
                        const isBusy = busyAction === `bind:${ch.id}`
                        return (
                          <div
                            key={ch.id}
                            className={cn(
                              "flex items-center justify-between gap-3 rounded-[var(--ui-radius)] border px-3 py-2 text-xs transition-colors",
                              ch.same_domain
                                ? "border-brand/30 bg-brand/[0.04]"
                                : "border-border/70 bg-background/60",
                            )}
                          >
                            <div className="min-w-0 space-y-0.5">
                              <div className="flex flex-wrap items-center gap-1.5">
                                <span className={cn("size-2 shrink-0 rounded-full", dot.cls)} title={dot.label} />
                                <span className="font-mono font-semibold text-foreground tabular-nums">#{ch.id}</span>
                                <span className="truncate font-medium text-foreground">{ch.name || `渠道 #${ch.id}`}</span>
                                {ch.same_domain ? (
                                  <span className="rounded-full bg-brand/15 px-1.5 py-0.5 text-[0.65rem] font-medium text-brand">
                                    同域名推荐
                                  </span>
                                ) : null}
                              </div>
                              <div className="flex flex-wrap items-center gap-1 pl-3.5">
                                {(ch.groups ?? []).map((g) => (
                                  <span
                                    key={g}
                                    className="rounded bg-muted/70 px-1.5 py-0.5 text-[0.68rem] text-foreground"
                                  >
                                    {g}
                                  </span>
                                ))}
                                {ch.base_url ? (
                                  <span className="truncate font-mono text-[0.68rem] text-muted-foreground">
                                    {ch.base_url}
                                  </span>
                                ) : null}
                              </div>
                            </div>
                            <Button
                              type="button"
                              size="sm"
                              variant={alreadyLinked ? "ghost" : "outline"}
                              className="h-7 shrink-0 gap-1 px-2.5 text-xs"
                              disabled={alreadyLinked || busyAction != null}
                              onClick={() => void handleBindChannel(ch.id, ch.groups)}
                            >
                              {isBusy ? (
                                <Loader2 className="size-3 animate-spin" />
                              ) : alreadyLinked ? (
                                <Check className="size-3 text-success" />
                              ) : null}
                              {alreadyLinked ? "已关联" : "关联"}
                            </Button>
                          </div>
                        )
                      })
                    )}
                  </div>
                </>
              ) : (
                <form onSubmit={(e) => void handleSubmitManualID(e)} className="space-y-2.5 rounded-[var(--ui-radius)] border border-border/70 p-3">
                  <p className="text-xs text-muted-foreground">
                    {workspace?.newapi_error
                      ? `暂未读取到 NewAPI 渠道列表（${workspace.newapi_error}），可直接输入 NewAPI 渠道 ID 完成关联：`
                      : "未读取到现有 NewAPI 渠道，可切换「推送新建渠道」或手动填写渠道 ID："}
                  </p>
                  <div className="flex items-center gap-2">
                    <Input
                      value={manualChannelID}
                      onChange={(e) => setManualChannelID(e.target.value)}
                      placeholder="例如 23"
                      className="h-8 text-xs"
                    />
                    <Button type="submit" size="sm" className="h-8 shrink-0 text-xs" disabled={busyAction != null}>
                      关联渠道
                    </Button>
                  </div>
                </form>
              )}

              {workspace?.newapi_key_read_blocked && workspace.newapi_key_read_hint ? (
                <p className="rounded-[var(--ui-radius)] border border-border/60 bg-muted/30 px-2.5 py-2 text-[0.72rem] leading-relaxed text-muted-foreground">
                  {workspace.newapi_key_read_hint}
                </p>
              ) : null}
            </div>
          ) : (
            <form onSubmit={(e) => void handlePushSubmit(e)} className="space-y-3">
              {!canWrite ? (
                <div className="flex flex-wrap items-center justify-between gap-2 rounded-[var(--ui-radius)] border border-warning/40 bg-warning/10 px-3 py-2.5 text-xs text-warning">
                  <div className="flex min-w-0 flex-1 items-start gap-2">
                    <AlertTriangle className="mt-0.5 size-4 shrink-0" />
                    <span>
                      {workspace?.newapi_write_disabled_reason ||
                        "当前 NewAPI 实例为只读模式，请在实例设置配置 Admin API 凭据后再推送新建渠道。"}
                    </span>
                  </div>
                  {onConfigureAccess ? (
                    <Button
                      type="button"
                      size="sm"
                      variant="outline"
                      className="h-7 shrink-0 border-warning/40 bg-background/85 px-2.5 text-xs text-foreground"
                      onClick={() => {
                        onClose()
                        onConfigureAccess()
                      }}
                    >
                      补充 Admin API
                    </Button>
                  ) : null}
                </div>
              ) : null}

              <div className="space-y-1.5">
                <Label htmlFor="newapi-push-name" className="text-xs">渠道名称</Label>
                <Input
                  id="newapi-push-name"
                  value={pushName}
                  onChange={(e) => setPushName(e.target.value)}
                  placeholder="例如 XT · vip"
                  className="h-8 text-xs"
                  disabled={!canWrite || busyAction != null}
                />
              </div>

              <div className="space-y-1.5">
                <Label htmlFor="newapi-push-groups" className="text-xs">NewAPI 销售组（逗号分隔）</Label>
                <Input
                  id="newapi-push-groups"
                  value={pushGroups}
                  onChange={(e) => setPushGroups(e.target.value)}
                  placeholder="default,vip"
                  className="h-8 text-xs"
                  disabled={!canWrite || busyAction != null}
                />
                {availableGroups.length > 0 ? (
                  <div className="flex flex-wrap gap-1.5 pt-0.5">
                    {availableGroups.map((g) => {
                      const active = selectedPushGroupSet.has(g)
                      return (
                        <button
                          key={g}
                          type="button"
                          disabled={!canWrite || busyAction != null}
                          onClick={() => togglePushGroup(g)}
                          className={cn(
                            "rounded-full border px-2 py-0.5 text-[0.72rem] transition-colors",
                            active
                              ? "border-brand/50 bg-brand/15 font-medium text-brand"
                              : "border-border/70 bg-muted/40 text-muted-foreground hover:text-foreground",
                          )}
                        >
                          {g}
                        </button>
                      )
                    })}
                  </div>
                ) : null}
              </div>

              <div className="space-y-1.5">
                <Label htmlFor="newapi-push-baseurl" className="text-xs">上游 Base URL</Label>
                <Input
                  id="newapi-push-baseurl"
                  value={pushBaseURL}
                  onChange={(e) => setPushBaseURL(e.target.value)}
                  placeholder="https://upstream.example.com"
                  className="h-8 font-mono text-xs"
                  disabled={!canWrite || busyAction != null}
                />
              </div>

              <div className="space-y-1.5">
                <Label htmlFor="newapi-push-models" className="text-xs">模型列表（可选，逗号分隔）</Label>
                <Input
                  id="newapi-push-models"
                  value={pushModels}
                  onChange={(e) => setPushModels(e.target.value)}
                  placeholder="留空自动带入该上游渠道已采模型"
                  className="h-8 font-mono text-xs"
                  disabled={!canWrite || busyAction != null}
                />
              </div>

              <div className="space-y-1.5">
                <Label className="text-xs">创建后状态</Label>
                <RadioGroup
                  value={pushEnabled}
                  onValueChange={(v) => setPushEnabled(v === "enabled" ? "enabled" : "disabled")}
                  className="flex items-center gap-4"
                >
                  <label className="flex cursor-pointer items-center gap-1.5 text-xs text-foreground">
                    <RadioGroupItem value="disabled" disabled={!canWrite || busyAction != null} />
                    <span>停用（安全备用，推荐）</span>
                  </label>
                  <label className="flex cursor-pointer items-center gap-1.5 text-xs text-foreground">
                    <RadioGroupItem value="enabled" disabled={!canWrite || busyAction != null} />
                    <span>立即启用接入流量</span>
                  </label>
                </RadioGroup>
              </div>

              <DialogFooter className="pt-2">
                <Button type="button" variant="outline" size="sm" onClick={onClose} disabled={busyAction != null}>
                  取消
                </Button>
                <Button
                  type="submit"
                  size="sm"
                  className="gap-1.5"
                  disabled={!canWrite || busyAction != null}
                >
                  {busyAction === "push" ? (
                    <Loader2 className="size-3.5 animate-spin" />
                  ) : (
                    <Send className="size-3.5" />
                  )}
                  推送并关联
                </Button>
              </DialogFooter>
            </form>
          )}
        </div>
      </DialogContent>
    </Dialog>
  )
}
