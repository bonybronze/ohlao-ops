"use client"

import { KeyRound, PencilLine, Plus, RefreshCw, Trash2 } from "lucide-react"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { TabsContent } from "@/components/ui/tabs"
import type { CaptchaConfig } from "@/lib/api-types"
import { relativeTime } from "@/lib/format"
import { cn } from "@/lib/utils"
import {
  captchaLabel,
  captchaSpendHint,
  captchaSpendUnit,
  EmptyLine,
  formatCaptchaBalance,
  formatCaptchaSpendSummary,
  formatCaptchaSpendValue,
} from "@/features/settings/shared"
import { CaptchaSpendMetric, EmptyPanel, MiniMetric, SectionCard } from "@/features/settings/primitives"

interface SettingsCaptchaTabProps {
  items: CaptchaConfig[]
  loading: boolean
  busyCaptchaID: number | null
  onCreate: () => void
  onEdit: (item: CaptchaConfig) => void
  onRefreshBalance: (item: CaptchaConfig) => void
  onDelete: (item: CaptchaConfig) => void
}

export function SettingsCaptchaTab({
  items,
  loading,
  busyCaptchaID,
  onCreate,
  onEdit,
  onRefreshBalance,
  onDelete,
}: SettingsCaptchaTabProps) {
  return (
        <TabsContent value="captcha">
          <SectionCard
            icon={<KeyRound className="size-4 text-rose-600" />}
            title="验证码服务"
            description="管理用于处理 Turnstile 的打码平台，供渠道登录时自动调用。"
            action={
              <Button
                size="sm"
                variant="outline"
                className="border-border bg-background"
                onClick={() => {
                  onCreate();
                }}
              >
                <Plus className="size-3.5" />
                新增服务
              </Button>
            }
          >
            <div className="mb-4 grid gap-3 md:grid-cols-3">
              <MiniMetric
                title="服务数量"
                value={String(items.length)}
              />
              <MiniMetric
                title="今日跳码消耗"
                value={formatCaptchaSpendSummary(items, "today_spend")}
                hint="按余额下降估算"
              />
              <MiniMetric
                title="用途"
                value="登录验证"
                hint="渠道启用 Turnstile 时调用"
              />
            </div>
            {loading ? (
              <EmptyLine text="验证码服务加载中..." />
            ) : items.length === 0 ? (
              <EmptyPanel
                title="还没有验证码服务"
                description="如果某些渠道登录需要 Turnstile 验证，在这里接入 CapSolver、2Captcha 等服务。"
              />
            ) : (
              <div className="space-y-3">
                {items.map((item) => (
                  <div
                    key={item.id}
                    className="rounded-2xl border border-border bg-background/80 p-4"
                  >
                    <div className="flex flex-col gap-3 sm:flex-row sm:items-start sm:justify-between">
                      <div className="space-y-1">
                        <div className="flex flex-wrap items-center gap-2">
                          <p className="text-sm font-semibold text-foreground">
                            {item.name}
                          </p>
                          <Badge
                            variant="outline"
                            className="border-border bg-muted/40"
                          >
                            {captchaLabel(item.type)}
                          </Badge>
                          <Badge
                            variant="outline"
                            className={cn(
                              "border-transparent",
                              item.enabled
                                ? "bg-emerald-50 text-emerald-700"
                                : "bg-slate-100 text-slate-500",
                            )}
                          >
                            {item.enabled ? "启用中" : "已禁用"}
                          </Badge>
                          {item.proxy_enabled ? (
                            <Badge
                              variant="outline"
                              className="border-transparent bg-cyan-50 text-cyan-700"
                            >
                              代理 IP
                            </Badge>
                          ) : null}
                        </div>
                        <p className="text-xs text-muted-foreground">
                          {item.endpoint
                            ? `自定义 Endpoint：${item.endpoint}`
                            : "使用平台默认 Endpoint"}
                        </p>
                        <p
                          className={cn(
                            "text-xs",
                            item.balance_error
                              ? "text-destructive"
                              : "text-muted-foreground",
                          )}
                        >
                          剩余额度：{formatCaptchaBalance(item)}
                          {item.balance_error
                            ? ` · ${item.balance_error}`
                            : item.balance_at
                              ? ` · 更新于 ${relativeTime(item.balance_at)}`
                              : " · 未更新"}
                        </p>
                        <div className="mt-3 grid gap-2 sm:grid-cols-4">
                          <CaptchaSpendMetric
                            label="今日消耗"
                            value={formatCaptchaSpendValue(item.spend?.today_spend, captchaSpendUnit(item))}
                            tone={item.spend?.today_spend ? "danger" : "muted"}
                          />
                          <CaptchaSpendMetric
                            label="7日消耗"
                            value={formatCaptchaSpendValue(item.spend?.seven_day_spend, captchaSpendUnit(item))}
                          />
                          <CaptchaSpendMetric
                            label="累计估算"
                            value={formatCaptchaSpendValue(item.spend?.total_spend, captchaSpendUnit(item))}
                          />
                          <CaptchaSpendMetric
                            label="最近一次"
                            value={formatCaptchaSpendValue(item.spend?.last_spend, captchaSpendUnit(item))}
                            hint={item.spend?.last_spend_at ? relativeTime(item.spend.last_spend_at) : captchaSpendHint(item)}
                          />
                        </div>
                      </div>
                      <div className="flex flex-wrap items-center gap-2">
                        <Button
                          size="icon-sm"
                          variant="ghost"
                          disabled={busyCaptchaID === item.id}
                          onClick={() => onRefreshBalance(item)}
                        >
                          <RefreshCw
                            className={cn(
                              "size-4",
                              busyCaptchaID === item.id ? "animate-spin" : "",
                            )}
                          />
                        </Button>
                        <Button
                          size="icon-sm"
                          variant="ghost"
                          onClick={() => {
                            onEdit(item);
                          }}
                        >
                          <PencilLine className="size-4" />
                        </Button>
                        <Button
                          size="icon-sm"
                          variant="ghost"
                          className="text-destructive hover:bg-destructive/10 hover:text-destructive"
                          disabled={busyCaptchaID === item.id}
                          onClick={() => onDelete(item)}
                        >
                          <Trash2 className="size-4" />
                        </Button>
                      </div>
                    </div>
                  </div>
                ))}
              </div>
            )}
          </SectionCard>
        </TabsContent>
  )
}
