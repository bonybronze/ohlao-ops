"use client"

import { PencilLine, Trash2 } from "lucide-react"
import { UiBadge } from "@ai-design-system/react/core"
import { Button } from "@/components/ui/button"
import type { NotificationChannel } from "@/lib/api-types"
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
    <div className="ops-panel-radius border border-border bg-background/80 p-4 shadow-sm shadow-black/5">
      <div className="flex flex-col gap-3 sm:flex-row sm:items-start sm:justify-between">
        <div className="flex min-w-0 items-start gap-3">
          <div
            className={cn(
              "mt-0.5 flex size-9 shrink-0 items-center justify-center ops-radius border",
              channel.enabled
                ? "border-warning/30 bg-warning/10 text-warning"
                : "border-border bg-muted/40 text-muted-foreground",
            )}
          >
            <Icon className="size-4" />
          </div>
          <div className="min-w-0 space-y-2">
            <div className="flex flex-wrap items-center gap-2">
              <p className="truncate text-sm font-semibold text-foreground">{channel.name}</p>
              <UiBadge variant="quiet">
                {typeLabel(channel.type)}
              </UiBadge>
              <UiBadge variant="dot" tone={channel.enabled ? "success" : "neutral"}>
                {channel.enabled ? "推送开" : "推送关"}
              </UiBadge>
            </div>
            <p className="text-xs text-muted-foreground">{subscriptionScopeText(channel.subscriptions)}</p>
            <div className="flex flex-wrap gap-1.5">
              {labels.map((label) => (
                <UiBadge key={label} variant="quiet">
                  {label}
                </UiBadge>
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
    <div className="ops-panel-radius border border-border bg-background/80 p-4 shadow-sm shadow-black/5">
      <div className="flex flex-col gap-3 sm:flex-row sm:items-start sm:justify-between">
        <div className="flex min-w-0 items-start gap-3">
          <div
            className={cn(
              "mt-0.5 flex size-9 shrink-0 items-center justify-center ops-radius border",
              channel.enabled
                ? "border-brand/30 bg-brand/10 text-brand"
                : "border-border bg-muted/40 text-muted-foreground",
            )}
          >
            <Icon className="size-4" />
          </div>
          <div className="min-w-0 space-y-1">
            <div className="flex flex-wrap items-center gap-2">
              <p className="truncate text-sm font-semibold text-foreground">{channel.name}</p>
              <UiBadge variant="quiet">
                {typeLabel(channel.type)}
              </UiBadge>
              <UiBadge variant="dot" tone={channel.enabled ? "success" : "neutral"}>
                {channel.enabled ? "启用中" : "已关闭"}
              </UiBadge>
              {channel.proxy_enabled ? (
                <UiBadge variant="quiet" tone="accent">
                  代理
                </UiBadge>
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
