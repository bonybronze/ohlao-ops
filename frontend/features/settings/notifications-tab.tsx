"use client"

import { Bell, Plus, Send } from "lucide-react"
import { Button } from "@/components/ui/button"
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs"
import type { NotificationChannel } from "@/lib/api-types"
import { relativeTime } from "@/lib/format"
import { NOTIFICATION_EVENT_GROUPS } from "@/features/settings/shared"
import { EmptyLine } from "@/features/settings/shared"
import { EmptyPanel, MiniMetric, SectionCard } from "@/features/settings/primitives"
import { NotificationDeliveryCard, NotificationRouteCard } from "@/features/settings/notification-cards"

interface SettingsNotificationsTabProps {
  notificationScope: string
  changeNotificationScope: (next: string) => void
  enabledNotificationCount: number
  visibleNotifications: NotificationChannel[]
  routedEventCount: number
  lastSent?: string
  recentFailed: number
  loading: boolean
  busyNotificationID: number | null
  onOpenSubscriptions: (channel: NotificationChannel) => void
  onOpenNewDelivery: () => void
  onTestNotification: (channel: NotificationChannel) => void
  onEditDelivery: (channel: NotificationChannel) => void
  onDeleteNotification: (channel: NotificationChannel) => void
}

export function SettingsNotificationsTab({
  notificationScope,
  changeNotificationScope,
  enabledNotificationCount,
  visibleNotifications,
  routedEventCount,
  lastSent,
  recentFailed,
  loading,
  busyNotificationID,
  onOpenSubscriptions,
  onOpenNewDelivery,
  onTestNotification,
  onEditDelivery,
  onDeleteNotification,
}: SettingsNotificationsTabProps) {
  return (
        <div className="space-y-4">
          <Tabs value={notificationScope} onValueChange={changeNotificationScope} className="space-y-4">
            <TabsList className="ops-surface h-auto w-fit justify-start overflow-x-auto rounded-lg border p-1 shadow-none">
              <TabsTrigger value="routes" className="px-4 py-2">
                消息订阅
              </TabsTrigger>
              <TabsTrigger value="delivery" className="px-4 py-2">
                推送方式
              </TabsTrigger>
            </TabsList>

            <TabsContent value="routes" className="space-y-4">
              <SectionCard
                icon={<Bell className="size-4 text-warning" />}
                title="消息订阅"
                description="选择各出口接收的事件。"
              >
                <div className="mb-4 grid gap-3 md:grid-cols-4">
                  <MiniMetric title="推送方式" value={`${enabledNotificationCount}/${visibleNotifications.length}`} />
                  <MiniMetric title="已订阅风险项" value={`${routedEventCount}/${NOTIFICATION_EVENT_GROUPS.length}`} />
                  <MiniMetric title="最近发送" value={lastSent ? relativeTime(lastSent) : "—"} />
                  <MiniMetric title="最近失败" value={String(recentFailed)} danger={recentFailed > 0} />
                </div>
                {loading ? (
                  <EmptyLine text="通知配置加载中..." />
                ) : visibleNotifications.length === 0 ? (
                  <EmptyPanel
                    title="还没有推送方式"
                    description="先新增一个 TG、飞书、企微或 Webhook 出口，默认即会接收全部告警，之后可按需细化订阅范围。"
                    action={
                      <Button size="sm" onClick={onOpenNewDelivery} className="gap-1.5">
                        <Plus className="size-3.5" />
                        新增推送方式
                      </Button>
                    }
                  />
                ) : (
                  <div className="grid gap-3 xl:grid-cols-2">
                    {visibleNotifications.map((channel) => (
                      <NotificationRouteCard
                        key={channel.id}
                        channel={channel}
                        onEdit={() => {
                          onOpenSubscriptions(channel);
                        }}
                      />
                    ))}
                  </div>
                )}
              </SectionCard>
            </TabsContent>

            <TabsContent value="delivery" className="space-y-4">
              <SectionCard
                icon={<Send className="size-4 text-brand" />}
                title="推送方式"
                description="配置 TG、飞书、企微、钉钉、PushPlus、Server酱、邮件与 Webhook。"
                action={
                  <Button
                    size="sm"
                    variant="outline"
                    className="border-border bg-background"
                    onClick={() => {
                      onOpenNewDelivery();
                    }}
                  >
                    <Plus className="size-3.5" />
                    新增方式
                  </Button>
                }
              >
                <div className="mb-4 grid gap-3 md:grid-cols-3">
                  <MiniMetric title="方式总数" value={String(visibleNotifications.length)} />
                  <MiniMetric title="启用中" value={String(enabledNotificationCount)} />
                  <MiniMetric title="最近失败" value={String(recentFailed)} danger={recentFailed > 0} />
                </div>
                {loading ? (
                  <EmptyLine text="推送方式加载中..." />
                ) : visibleNotifications.length === 0 ? (
                  <EmptyPanel
                    title="还没有推送方式"
                    description="新增一个 TG、飞书、企微或 Webhook 出口；支持弹窗内先测试发送，验通即启用。"
                    action={
                      <Button size="sm" onClick={onOpenNewDelivery} className="gap-1.5">
                        <Plus className="size-3.5" />
                        新增推送方式
                      </Button>
                    }
                  />
                ) : (
                  <div className="space-y-3">
                    {visibleNotifications.map((channel) => (
                      <NotificationDeliveryCard
                        key={channel.id}
                        channel={channel}
                        busy={busyNotificationID === channel.id}
                        onTest={() => onTestNotification(channel)}
                        onEditDelivery={() => {
                          onEditDelivery(channel);
                        }}
                        onDelete={() => onDeleteNotification(channel)}
                      />
                    ))}
                  </div>
                )}
              </SectionCard>
            </TabsContent>
          </Tabs>
        </div>
  )
}
