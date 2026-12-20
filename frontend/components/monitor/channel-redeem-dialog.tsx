"use client"

import { useEffect, useState, type FormEvent } from "react"
import { AlertCircle, Settings2 } from "lucide-react"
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
import { Button } from "@/components/ui/button"
import { apiFetch } from "@/lib/api"
import { formatChannelDisplayName } from "@/lib/format"
import { useTriggerRefresh } from "@/lib/refresh-context"
import type { Channel, ChannelRedeemResult } from "@/lib/api-types"

interface ChannelRedeemDialogProps {
  open: boolean
  onOpenChange: (v: boolean) => void
  channel: Channel | null
  onSuccess?: (result: ChannelRedeemResult) => void
  onEditChannel?: (channel: Channel) => void
}

function isCredentialGuidanceError(message: string): boolean {
  const lower = message.toLowerCase()
  return (
    lower.includes("personal api key") ||
    message.includes("个人只读令牌") ||
    message.includes("仅填写普通 API Key") ||
    message.includes("凭据已失效") ||
    message.includes("账密登录")
  )
}

export function ChannelRedeemDialog({
  open,
  onOpenChange,
  channel,
  onSuccess,
  onEditChannel,
}: ChannelRedeemDialogProps) {
  const [code, setCode] = useState("")
  const [submitting, setSubmitting] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const refresh = useTriggerRefresh()

  useEffect(() => {
    if (open) {
      setCode("")
      setError(null)
    }
  }, [open, channel])

  async function handleSubmit(e: FormEvent<HTMLFormElement>) {
    e.preventDefault()
    if (!channel) return
    setSubmitting(true)
    setError(null)
    try {
      const result = await apiFetch<ChannelRedeemResult>(`/channels/${channel.id}/redeem`, {
        method: "POST",
        body: JSON.stringify({ code }),
      })
      onSuccess?.(result)
      onOpenChange(false)
      refresh()
    } catch (e) {
      const err = e as Error
      setError(err.message || "兑换失败")
    } finally {
      setSubmitting(false)
    }
  }

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="sm:max-w-lg">
        <DialogHeader>
          <DialogTitle>兑换码</DialogTitle>
          <DialogDescription>
            {channel ? formatChannelDisplayName(channel.name, channel.type) : "输入兑换码后立即在线兑换。"}
          </DialogDescription>
        </DialogHeader>

        <form onSubmit={handleSubmit} className="space-y-3">
          <div className="space-y-1.5">
            <Label htmlFor="redeem-code">兑换码</Label>
            <Input
              id="redeem-code"
              value={code}
              onChange={(e) => setCode(e.target.value)}
              placeholder="请输入兑换码"
              required
              disabled={submitting}
            />
            <p className="text-[0.75rem] text-muted-foreground">区分大小写，提交后会直接调用上游在线兑换接口。</p>
          </div>

          {error ? (
            <div
              role="alert"
              className="space-y-2.5 rounded-[var(--ui-radius)] border border-destructive/35 bg-destructive/10 px-3.5 py-3 text-destructive"
            >
              <div className="flex items-start gap-2">
                <AlertCircle className="mt-0.5 size-4 shrink-0" aria-hidden="true" />
                <p className="min-w-0 break-words text-xs leading-5">{error}</p>
              </div>
              {channel && onEditChannel && isCredentialGuidanceError(error) ? (
                <div className="pl-6">
                  <Button
                    type="button"
                    size="sm"
                    variant="outline"
                    className="h-7 gap-1.5 rounded-[var(--ui-radius)] border-destructive/35 bg-background/85 px-2.5 text-xs text-foreground hover:bg-background"
                    onClick={() => {
                      onOpenChange(false)
                      onEditChannel(channel)
                    }}
                  >
                    <Settings2 className="size-3.5" aria-hidden="true" />
                    去编辑渠道凭据
                  </Button>
                </div>
              ) : null}
            </div>
          ) : null}

          <DialogFooter className="pt-1">
            <Button type="button" variant="outline" onClick={() => onOpenChange(false)} disabled={submitting}>
              取消
            </Button>
            <Button type="submit" disabled={submitting || !code.trim()}>
              {submitting ? "兑换中…" : "立即兑换"}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  )
}
