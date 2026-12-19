"use client"

import { KeyRound, PencilLine, Plus, RefreshCw, Trash2, Wallet } from "lucide-react"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import type { CaptchaConfig } from "@/lib/api-types"
import { relativeTime } from "@/lib/format"
import { cn } from "@/lib/utils"
import {
  captchaCurrencyBadgeLabel,
  captchaLabel,
  captchaSpendHint,
  captchaSpendUnit,
  EmptyLine,
  formatCaptchaBalance,
  formatCaptchaBalanceSummary,
  formatCaptchaSpendSummary,
  formatCaptchaSpendValue,
  normalizeCaptchaUnit,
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
        <div className="space-y-4">
          <SectionCard
            icon={<KeyRound className="size-4 text-brand" />}
            title="验证码服务"
            description="配置 Turnstile 自动打码平台。"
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
                title="可用总余额"
                value={formatCaptchaBalanceSummary(items)}
                tone="success"
                hint="各启用打码平台剩余额度合计"
              />
              <MiniMetric
                title="今日跳码消耗"
                value={formatCaptchaSpendSummary(items, "today_spend")}
                hint="按余额下降估算"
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
                {items.map((item) => {
                  const unit = normalizeCaptchaUnit(item.balance_unit, item.type, item.currency);
                  const isLowBalance =
                    !item.balance_error &&
                    item.last_balance != null &&
                    unit !== "points" &&
                    item.last_balance < (unit === "cny" ? 5 : 1);
                  return (
                  <div
                    key={item.id}
                    className="rounded-[var(--ui-panel-radius)] border border-border bg-background/80 p-4"
                  >
                    <div className="flex flex-col gap-3 sm:flex-row sm:items-start sm:justify-between">
                      <div className="min-w-0 flex-1 space-y-2">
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
                            className="border-border bg-background font-mono text-[0.7rem]"
                          >
                            {captchaCurrencyBadgeLabel(item)}
                          </Badge>
                          <Badge
                            variant="outline"
                            className={cn(
                              "border-transparent",
                              item.enabled
                                ? "bg-success/12 text-success"
                                : "bg-muted text-muted-foreground",
                            )}
                          >
                            {item.enabled ? "启用中" : "已禁用"}
                          </Badge>
                          {item.proxy_enabled ? (
                            <Badge
                              variant="outline"
                              className="border-transparent bg-brand/12 text-brand"
                            >
                              代理 IP
                            </Badge>
                          ) : null}
                          <span className="text-xs text-muted-foreground">
                            {item.endpoint
                              ? `自定义 Endpoint：${item.endpoint}`
                              : "平台默认 Endpoint"}
                          </span>
                        </div>
                        <div className="grid gap-2 sm:grid-cols-2 xl:grid-cols-5">
                          <div
                            className={cn(
                              "rounded-[var(--ui-radius)] border px-3 py-2",
                              item.balance_error
                                ? "border-destructive/40 bg-destructive/5"
                                : isLowBalance
                                  ? "border-warning/40 bg-warning/5"
                                  : "border-success/35 bg-success/5",
                            )}
                          >
                            <p className="inline-flex items-center gap-1 text-[0.75rem] text-muted-foreground">
                              <Wallet className="size-3" />
                              当前余额
                            </p>
                            <p
                              className={cn(
                                "mt-1 truncate font-mono text-sm font-bold tabular-nums",
                                item.balance_error
                                  ? "text-destructive"
                                  : isLowBalance
                                    ? "text-warning"
                                    : "text-success",
                              )}
                            >
                              {formatCaptchaBalance(item)}
                            </p>
                            <p
                              className={cn(
                                "mt-0.5 truncate text-[0.75rem]",
                                item.balance_error ? "text-destructive" : "text-muted-foreground",
                              )}
                              title={item.balance_error || undefined}
                            >
                              {item.balance_error
                                ? item.balance_error
                                : item.balance_at
                                  ? `更新于 ${relativeTime(item.balance_at)}`
                                  : "点击右侧刷新余额"}
                            </p>
                          </div>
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
                      <div className="flex shrink-0 flex-wrap items-center gap-1.5">
                        <Button
                          size="sm"
                          variant="outline"
                          className="h-8 gap-1.5 px-2.5 text-xs"
                          disabled={busyCaptchaID === item.id}
                          onClick={() => onRefreshBalance(item)}
                        >
                          <RefreshCw
                            className={cn(
                              "size-3.5",
                              busyCaptchaID === item.id ? "animate-spin" : "",
                            )}
                          />
                          刷新余额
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
                );})}
              </div>
            )}
          </SectionCard>
        </div>
  )
}
