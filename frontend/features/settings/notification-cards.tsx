"use client"

import { PencilLine, RefreshCw, Send, Trash2 } from "lucide-react"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Switch } from "@/components/ui/switch"
import type { NotificationChannel, NotificationLog } from "@/lib/api-types"
import { relativeTime } from "@/lib/format"
import { cn } from "@/lib/utils"
import {
  notifyIcon,
  subscriptionEventLabels,
  subscriptionScopeText,
  typeLabel,
} from "@/features/settings/shared"

export function NotificationRouteCard({
  channel,
  onEdit,
}: {
  channel: NotificationChannel;
  onEdit: () => void;
}) {
  const Icon = notifyIcon(channel.type);
  const labels = subscriptionEventLabels(channel.subscriptions);
  return (
    <div className="rounded-2xl border border-border bg-background/80 p-4 shadow-sm shadow-black/5">
      <div className="flex flex-col gap-3 sm:flex-row sm:items-start sm:justify-between">
        <div className="flex min-w-0 items-start gap-3">
          <div
            className={cn(
              "mt-0.5 flex size-9 shrink-0 items-center justify-center rounded-xl border",
              channel.enabled
                ? "border-amber-200 bg-amber-50 text-amber-700 dark:border-amber-500/30 dark:bg-amber-500/10 dark:text-amber-200"
                : "border-border bg-muted/40 text-muted-foreground",
            )}
          >
            <Icon className="size-4" />
          </div>
          <div className="min-w-0 space-y-2">
            <div className="flex flex-wrap items-center gap-2">
              <p className="truncate text-sm font-semibold text-foreground">{channel.name}</p>
              <Badge variant="outline" className="border-border bg-muted/40">
                {typeLabel(channel.type)}
              </Badge>
              <Badge
                variant="outline"
                className={cn(
                  "border-transparent",
                  channel.enabled
                    ? "bg-emerald-50 text-emerald-700 dark:bg-emerald-500/10 dark:text-emerald-200"
                    : "bg-slate-100 text-slate-500 dark:bg-muted dark:text-muted-foreground",
                )}
              >
                {channel.enabled ? "推送开" : "推送关"}
              </Badge>
            </div>
            <p className="text-xs text-muted-foreground">{subscriptionScopeText(channel.subscriptions)}</p>
            <div className="flex flex-wrap gap-1.5">
              {labels.map((label) => (
                <Badge key={label} variant="outline" className="border-border bg-muted/30 text-[0.75rem]">
                  {label}
                </Badge>
              ))}
            </div>
          </div>
        </div>
        <Button size="sm" variant="outline" onClick={onEdit}>
          编辑消息
        </Button>
      </div>
    </div>
  );
}

export function NotificationDeliveryCard({
  channel,
  busy,
  onTest,
  onEditDelivery,
  onDelete,
}: {
  channel: NotificationChannel;
  busy: boolean;
  onTest: () => void;
  onEditDelivery: () => void;
  onDelete: () => void;
}) {
  const Icon = notifyIcon(channel.type);
  return (
    <div className="rounded-2xl border border-border bg-background/80 p-4 shadow-sm shadow-black/5">
      <div className="flex flex-col gap-3 sm:flex-row sm:items-start sm:justify-between">
        <div className="flex min-w-0 items-start gap-3">
          <div
            className={cn(
              "mt-0.5 flex size-9 shrink-0 items-center justify-center rounded-xl border",
              channel.enabled
                ? "border-violet-200 bg-violet-50 text-violet-700 dark:border-violet-500/30 dark:bg-violet-500/10 dark:text-violet-200"
                : "border-border bg-muted/40 text-muted-foreground",
            )}
          >
            <Icon className="size-4" />
          </div>
          <div className="min-w-0 space-y-1">
            <div className="flex flex-wrap items-center gap-2">
              <p className="truncate text-sm font-semibold text-foreground">{channel.name}</p>
              <Badge variant="outline" className="border-border bg-muted/40">
                {typeLabel(channel.type)}
              </Badge>
              <Badge
                variant="outline"
                className={cn(
                  "border-transparent",
                  channel.enabled
                    ? "bg-emerald-50 text-emerald-700 dark:bg-emerald-500/10 dark:text-emerald-200"
                    : "bg-slate-100 text-slate-500 dark:bg-muted dark:text-muted-foreground",
                )}
              >
                {channel.enabled ? "启用中" : "已关闭"}
              </Badge>
              {channel.proxy_enabled ? (
                <Badge variant="outline" className="border-transparent bg-cyan-50 text-cyan-700 dark:bg-cyan-500/10 dark:text-cyan-200">
                  代理
                </Badge>
              ) : null}
            </div>
            <p className="text-xs text-muted-foreground">
              消息范围在“消息订阅”里配置，当前 {subscriptionScopeText(channel.subscriptions)}
            </p>
          </div>
        </div>
        <div className="flex flex-wrap items-center gap-2">
          <Button size="sm" variant="outline" disabled={busy} onClick={onTest}>
            测试发送
          </Button>
          <Button size="icon-sm" variant="ghost" onClick={onEditDelivery}>
            <PencilLine className="size-4" />
          </Button>
          <Button
            size="icon-sm"
            variant="ghost"
            className="text-destructive hover:bg-destructive/10 hover:text-destructive"
            disabled={busy}
            onClick={onDelete}
          >
            <Trash2 className="size-4" />
          </Button>
        </div>
      </div>
    </div>
  );
}
