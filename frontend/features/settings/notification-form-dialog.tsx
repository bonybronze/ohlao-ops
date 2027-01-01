import { useEffect, useState, type FormEvent } from "react"
import { Loader2, Plus, Send } from "lucide-react"
import { toast } from "sonner"
import {
  Dialog,
  DialogBody,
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
import { Switch } from "@/components/ui/switch"
import { apiFetch } from "@/lib/api"
import { useTriggerRefresh } from "@/lib/refresh-context"
import { useChannels } from "@/lib/queries"
import type {
  NotificationChannel,
  NotificationChannelType,
} from "@/lib/api-types"
import {
  buildConfigByType,
  emptyConfig,
  hasRateEvents,
  initialState,
  useActiveKeySelector,
  type ConfigState,
  type FormState,
  type SubRow,
} from "./notification-form-helpers"
import { ConfigFields } from "./notification-config-fields"
import { SubRowEditor } from "./notification-sub-row-editor"

interface NotificationFormDialogProps {
  open: boolean
  onOpenChange: (v: boolean) => void
  channel?: NotificationChannel | null
  mode?: "delivery" | "subscriptions"
}

export function NotificationFormDialog({
  open,
  onOpenChange,
  channel,
  mode = "delivery",
}: NotificationFormDialogProps) {
  const [form, setForm] = useState<FormState>(() => initialState(channel))
  const [submitting, setSubmitting] = useState(false)
  const [testing, setTesting] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const refresh = useTriggerRefresh()
  const channels = useChannels()
  const channelOptions = channels.data ?? []
  const activeKeySelector = useActiveKeySelector(channelOptions)

  useEffect(() => {
    if (open) {
      setForm(initialState(channel))
      setError(null)
    }
  }, [open, channel])

  const isEdit = !!channel
  const showDelivery = mode === "delivery"
  const showSubscriptions = mode === "subscriptions"

  function updateCfg(patch: Partial<ConfigState>) {
    setForm((f) => ({ ...f, cfg: { ...f.cfg, ...patch } }))
  }

  function addSub() {
    setForm((f) => ({
      ...f,
      subs: [...f.subs, { channel_ids: [], active_only: true, event_mode: "all", events: [], mode: "all", groups: [] }],
    }))
  }

  function updateSub(idx: number, patch: Partial<SubRow>) {
    setForm((f) => {
      const next = f.subs.slice()
      next[idx] = { ...next[idx], ...patch }
      return { ...f, subs: next }
    })
  }

  function removeSub(idx: number) {
    setForm((f) => ({ ...f, subs: f.subs.filter((_, i) => i !== idx) }))
  }

  function buildDeliveryConfigJSON(): string {
    const requireConfig = showDelivery && !isEdit
    const hasConfigInput = (() => {
      if (!showDelivery) return false
      switch (form.type) {
        case "telegram":
          return !!(form.cfg.bot_token.trim() || form.cfg.chat_id.trim())
        case "webhook":
          return !!(
            form.cfg.url.trim() ||
            (form.cfg.method && form.cfg.method !== "POST") ||
            form.cfg.headers.trim() ||
            form.cfg.payload_format !== "default" ||
            form.cfg.source.trim() ||
            form.cfg.bot_mode !== "direct" ||
            form.cfg.bot_channel.trim() ||
            form.cfg.bot_target.trim() ||
            form.cfg.body_template.trim()
          )
        case "email":
          return !!(
            form.cfg.host.trim() ||
            form.cfg.port.trim() ||
            form.cfg.username.trim() ||
            form.cfg.password ||
            form.cfg.from.trim() ||
            form.cfg.to.trim() ||
            form.cfg.use_tls
          )
        case "dingtalk":
        case "feishu":
          return !!(form.cfg.webhook_url.trim() || form.cfg.secret)
        case "pushplus":
          return !!form.cfg.pushplus_token.trim()
        case "serverchan":
          return !!form.cfg.serverchan_sendkey.trim()
        default:
          return !!form.cfg.webhook_url.trim()
      }
    })()

    if (requireConfig || hasConfigInput) {
      return buildConfigByType(form.type, form.cfg, isEdit)
    }
    return ""
  }

  async function handleTestDraft() {
    setError(null)
    setTesting(true)
    try {
      const configJSON = buildDeliveryConfigJSON()
      const res = await apiFetch<{ ok: boolean; error?: string }>("/notifications/channels/test-draft", {
        method: "POST",
        body: JSON.stringify({
          id: channel?.id ?? 0,
          name: form.name.trim() || "测试通道",
          type: form.type,
          proxy_enabled: form.proxy_enabled,
          config: configJSON,
        }),
      })
      if (res.ok) {
        toast.success("测试消息已发送，请查收确认")
      } else {
        const msg = res.error || "测试发送失败"
        setError(msg)
        toast.error(msg)
      }
    } catch (e) {
      const msg = e instanceof Error ? e.message : "测试发送失败"
      setError(msg)
      toast.error(msg)
    } finally {
      setTesting(false)
    }
  }

  async function handleSubmit(e: FormEvent<HTMLFormElement>) {
    e.preventDefault()
    setError(null)
    setSubmitting(true)
    try {
      if (showSubscriptions) {
        for (const s of form.subs) {
          if (s.channel_ids.length === 0) {
            throw new Error("订阅列表里有未选择上游的规则，请补全或删除")
          }
          if (s.event_mode === "custom" && s.events.length === 0) {
            throw new Error("指定事件模式下至少选择一个事件")
          }
        }
      }

      const configJSON = buildDeliveryConfigJSON()

      const subscriptions = JSON.stringify(
        form.subs.map((s) => {
          const rateEventsEnabled = hasRateEvents(s)
          const mode = rateEventsEnabled ? s.mode : "all"
          return {
            channel_ids: s.channel_ids,
            active_only: s.active_only,
            mode,
            groups: mode === "groups" ? s.groups : [],
            events: s.event_mode === "custom" ? s.events : [],
          }
        }),
      )

      const body: Record<string, unknown> = {
        name: form.name,
        type: form.type,
        enabled: form.enabled,
        proxy_enabled: form.proxy_enabled,
        subscriptions,
      }
      if (configJSON) body.config = configJSON

      if (isEdit) {
        await apiFetch(`/notifications/channels/${channel!.id}`, {
          method: "PUT",
          body: JSON.stringify(body),
        })
      } else {
        await apiFetch(`/notifications/channels`, {
          method: "POST",
          body: JSON.stringify(body),
        })
      }
      onOpenChange(false)
      refresh()
    } catch (e) {
      const err = e as Error
      setError(err.message || "保存失败")
    } finally {
      setSubmitting(false)
    }
  }

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent placement="top" stickyLayout className="max-h-[88vh] w-[calc(100vw-2rem)] sm:max-w-3xl">
        <DialogHeader className="shrink-0 border-b border-border/70 px-4 py-3.5 sm:px-6">
          <DialogTitle>
            {showSubscriptions
              ? `${channel?.name ?? "通知渠道"} · 消息订阅`
              : isEdit
                ? "编辑推送方式"
                : "新增推送方式"}
          </DialogTitle>
          <DialogDescription>
            {showSubscriptions
              ? "只选推送范围；通道在推送方式里配。"
              : "配置发送出口，保存即启用。"}
          </DialogDescription>
        </DialogHeader>

        <form onSubmit={handleSubmit} className="flex min-h-0 flex-1 flex-col overflow-hidden">
          <DialogBody className="space-y-3">
          {showDelivery ? (
            <>
              <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
                <div className="space-y-1.5">
                  <Label htmlFor="notify-name">名称</Label>
                  <Input
                    id="notify-name"
                    placeholder="例如：TG-运维群"
                    value={form.name}
                    onChange={(e) => setForm({ ...form, name: e.target.value })}
                    required
                    disabled={submitting}
                  />
                </div>

                <div className="space-y-1.5">
                  <Label htmlFor="notify-type">推送方式</Label>
                  <Select
                    value={form.type}
                    onValueChange={(v) =>
                      setForm({ ...form, type: v as NotificationChannelType, cfg: emptyConfig() })
                    }
                    disabled={isEdit || submitting}
                  >
                    <SelectTrigger id="notify-type" className="w-full">
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      <SelectItem value="telegram">Telegram</SelectItem>
                      <SelectItem value="webhook">Webhook</SelectItem>
                      <SelectItem value="email">Email</SelectItem>
                      <SelectItem value="wecom">企业微信</SelectItem>
                      <SelectItem value="dingtalk">钉钉</SelectItem>
                      <SelectItem value="feishu">飞书</SelectItem>
                      <SelectItem value="pushplus">PushPlus（微信）</SelectItem>
                      <SelectItem value="serverchan">Server酱（微信）</SelectItem>
                    </SelectContent>
                  </Select>
                  {isEdit ? (
                    <p className="text-xs text-muted-foreground">推送方式创建后不可修改</p>
                  ) : null}
                </div>
              </div>

              <ConfigFields
                type={form.type}
                cfg={form.cfg}
                updateCfg={updateCfg}
                disabled={submitting}
                isEdit={isEdit}
              />

              <div className="grid gap-2 sm:grid-cols-2">
                <div className="flex items-center justify-between rounded-lg border border-border px-3 py-2">
                  <div>
                    <Label htmlFor="notification-enabled" className="text-sm font-medium">启用推送</Label>
                    <p className="text-xs text-muted-foreground">关闭后不会自动发送</p>
                  </div>
                  <Switch
                    id="notification-enabled"
                    checked={form.enabled}
                    onCheckedChange={(v) => setForm({ ...form, enabled: v })}
                    disabled={submitting}
                  />
                </div>

                <div className="flex items-center justify-between rounded-lg border border-border px-3 py-2">
                  <div>
                    <Label htmlFor="notification-proxy-enabled" className="text-sm font-medium">走系统代理</Label>
                    <p className="text-xs text-muted-foreground">适合 TG 等需要代理的出口</p>
                  </div>
                  <Switch
                    id="notification-proxy-enabled"
                    checked={form.proxy_enabled}
                    onCheckedChange={(v) => setForm({ ...form, proxy_enabled: v })}
                    disabled={submitting}
                  />
                </div>
              </div>
            </>
          ) : (
            <div className="rounded-lg border border-border bg-muted/20 px-3 py-2">
              <p className="text-sm font-medium text-foreground">{form.name}</p>
              <p className="text-xs text-muted-foreground">
                当前只编辑消息订阅，不会改动推送密钥、Webhook 或代理配置。
              </p>
            </div>
          )}

          {showSubscriptions ? (
            <div className="space-y-2 rounded-lg border border-border p-3">
            <div className="flex items-center justify-between">
              <div>
                <p className="text-sm font-medium">订阅规则</p>
                <p className="text-xs text-muted-foreground">
                  留空 = 收到所有上游的所有事件；添加规则后只收命中的
                </p>
              </div>
              <Button
                type="button"
                size="sm"
                variant="outline"
                className="h-7 gap-1 text-xs"
                onClick={addSub}
                disabled={submitting}
              >
                <Plus className="size-3" />
                添加
              </Button>
            </div>

            {form.subs.length === 0 ? (
              <p className="rounded border border-dashed border-border px-3 py-2 text-xs text-muted-foreground">
                暂无订阅，所有事件都会收到
              </p>
            ) : (
              <div className="space-y-2">
                {form.subs.map((row, idx) => (
                  <SubRowEditor
                    key={idx}
                    rowIndex={idx}
                    row={row}
                    channels={channelOptions}
                    activeKeySelector={activeKeySelector}
                    onChange={(patch) => updateSub(idx, patch)}
                    onRemove={() => removeSub(idx)}
                    disabled={submitting}
                  />
                ))}
              </div>
            )}
            </div>
          ) : null}

          {error ? (
            <p className="text-sm text-danger" role="alert">
              {error}
            </p>
          ) : null}
          </DialogBody>

          <DialogFooter className="shrink-0 gap-2 border-t border-border/70 px-4 py-3 sm:justify-between sm:px-6">
            {showDelivery ? (
              <Button
                type="button"
                variant="outline"
                className="gap-1.5"
                onClick={() => void handleTestDraft()}
                disabled={submitting || testing}
              >
                {testing ? <Loader2 className="size-3.5 animate-spin" /> : <Send className="size-3.5" />}
                {testing ? "发送中…" : "测试发送"}
              </Button>
            ) : <span />}
            <div className="flex items-center gap-2">
              <Button
                type="button"
                variant="outline"
                onClick={() => onOpenChange(false)}
                disabled={submitting || testing}
              >
                取消
              </Button>
              <Button type="submit" disabled={submitting || testing}>
                {submitting ? "保存中…" : "保存"}
              </Button>
            </div>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  )
}

