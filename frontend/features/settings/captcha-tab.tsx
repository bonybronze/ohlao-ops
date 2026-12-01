"use client"

import { KeyRound, PencilLine, Plus, RefreshCw, Trash2, Wallet } from "lucide-react"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import type { CaptchaConfig } from "@/lib/api-types"
import { relativeTime } from "@/lib/format"
import { cn } from "@/lib/utils"
import {
  captchaLabel,
  captchaSpendHint,
  captchaSpendUnit,
  EmptyLine,
  formatCaptchaBalance,
  formatCaptchaBalanceSummary,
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
        <div className="space-y-4">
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
                  const isLowBalance =
                    !item.balance_error &&
                    item.last_balance != null &&
                    item.balance_unit !== "points" &&
                    item.last_balance < 1;
                  return (
                  <div
                    key={item.id}
                    className="rounded-2xl border border-border bg-background/80 p-4"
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
                            className={cn(
                              "border-transparent",
                              item.enabled
                                ? "bg-emerald-50 text-emerald-700 dark:bg-emerald-950/50 dark:text-emerald-300"
                                : "bg-slate-100 text-slate-500 dark:bg-slate-800/60 dark:text-slate-400",
                            )}
                          >
                            {item.enabled ? "启用中" : "已禁用"}
                          </Badge>
                          {item.proxy_enabled ? (
                            <Badge
                              variant="outline"
                              className="border-transparent bg-cyan-50 text-cyan-700 dark:bg-cyan-950/50 dark:text-cyan-300"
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
                              "rounded-xl border px-3 py-2",
                              item.balance_error
                                ? "border-destructive/40 bg-destructive/5"
                                : isLowBalance
                                  ? "border-amber-500/40 bg-amber-500/5"
                                  : "border-emerald-500/35 bg-emerald-500/5",
                            )}
                          >
                            <p className="inline-flex items-center gap-1 text-[11px] text-muted-foreground">
                              <Wallet className="size-3" />
                              当前余额
                            </p>
                            <p
                              className={cn(
                                "mt-1 truncate font-mono text-sm font-bold tabular-nums",
                                item.balance_error
                                  ? "text-destructive"
                                  : isLowBalance
                                    ? "text-amber-700 dark:text-amber-400"
                                    : "text-emerald-700 dark:text-emerald-400",
                              )}
                            >
                              {formatCaptchaBalance(item)}
                            </p>
                            <p
                              className={cn(
                                "mt-0.5 truncate text-[10px]",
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
