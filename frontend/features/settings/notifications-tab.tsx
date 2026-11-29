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
        <TabsContent value="notifications" className="space-y-4">
          <Tabs value={notificationScope} onValueChange={changeNotificationScope} className="space-y-4">
            <TabsList className="h-auto w-full justify-start overflow-x-auto rounded-lg border border-border/70 bg-card/85 p-1 shadow-sm shadow-black/5 dark:bg-card/70">
              <TabsTrigger value="routes" className="px-4 py-2">
                消息订阅
              </TabsTrigger>
              <TabsTrigger value="delivery" className="px-4 py-2">
                推送方式
              </TabsTrigger>
            </TabsList>

            <TabsContent value="routes" className="space-y-4">
              <SectionCard
                icon={<Bell className="size-4 text-amber-600" />}
                title="消息订阅"
                description="这里决定哪些消息会推送；TG、飞书、Webhook 等出口在推送方式里配置。"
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
                    description="先到推送方式里新增 TG、飞书或 Webhook，再回来选择消息范围。"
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
                icon={<Send className="size-4 text-violet-600" />}
                title="推送方式"
                description="配置 Telegram、Webhook、邮件、企业微信、钉钉、飞书等发送出口。"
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
                    description="新增一个 TG、飞书或 Webhook 后，可以在消息订阅里选择具体推送内容。"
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
        </TabsContent>
  )
}
