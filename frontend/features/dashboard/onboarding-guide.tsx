import { useState } from "react"
import { BellRing, CheckCircle2, Database, Plus, Server, Sparkles, Wand2, X } from "lucide-react"
import { Link } from "react-router-dom"
import { UiBadge } from "@ai-design-system/react/core"
import { Button } from "@/components/ui/button"
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card"
import { QuickBootstrapDialog } from "@/components/monitor/quick-bootstrap-dialog"
import { useAddChannel } from "@/lib/add-channel-context"
import { openMainInstanceConfigDialog, useOptionalAddOwnedSite } from "@/lib/add-owned-site-context"
import { useChannels, useNotificationChannels, useSystemCapabilities } from "@/lib/queries"
import { safeStorageGet, safeStorageSet } from "@/lib/utils"

const ONBOARDING_DISMISSED_KEY = "ohlao_ops_onboarding_dismissed_v1"

function readDismissed() {
  return safeStorageGet(ONBOARDING_DISMISSED_KEY) === "1"
}

export function OnboardingGuide() {
  const { openAdd } = useAddChannel()
  const addOwnedSite = useOptionalAddOwnedSite()
  const channels = useChannels()
  const notifies = useNotificationChannels()
  const capabilities = useSystemCapabilities()
  const [dismissed, setDismissed] = useState(readDismissed)
  const [quickBootstrapOpen, setQuickBootstrapOpen] = useState(false)

  if (dismissed || channels.loading || capabilities.loading) return null

  const channelCount = channels.data?.length ?? 0
  const notifyCount = notifies.data?.length ?? 0
  const sub2Connected = capabilities.data?.sub2api_connected ?? false
  const newapiConnected = Boolean(capabilities.data?.newapi_configured)
  const mainGatewayConnected = sub2Connected || newapiConnected
  const modeBadgeLabel =
    sub2Connected && newapiConnected
      ? "双主站联动模式"
      : sub2Connected
        ? "完整主站联动模式"
        : newapiConnected
          ? "NewAPI 主站联动模式"
          : "纯上游监控模式"
  const gatewayStepDetail =
    sub2Connected && newapiConnected
      ? `已连接 Sub2API 主站 + NewAPI（${capabilities.data?.newapi_primary_site_name || "已配置"}）`
      : sub2Connected
        ? "已连接 Sub2API 主站"
        : newapiConnected
          ? `已连接 NewAPI 主站（${capabilities.data?.newapi_primary_site_name || "已配置"}）`
          : "按你的网关直接接入 Sub2API 或 NewAPI 主站，解锁实时监控、调控与日结。"

  // When core upstream channels & notifications are already set up, hide automatically.
  if (channelCount > 0 && notifyCount > 0) return null

  function dismiss() {
    setDismissed(true)
    safeStorageSet(ONBOARDING_DISMISSED_KEY, "1")
  }

  const steps = [
    {
      title: "1. 添加首个上游渠道",
      done: channelCount > 0,
      detail: channelCount > 0 ? `已接入 ${channelCount} 个上游` : "输入 URL 与账密一键同步，或手工添加。",
      action: (
        <div className="flex flex-wrap items-center gap-2">
          <Button type="button" size="sm" variant={channelCount > 0 ? "outline" : "default"} className="h-8 gap-1.5 text-xs" onClick={() => setQuickBootstrapOpen(true)}>
            <Wand2 className="size-3.5" />
            一键登录同步
          </Button>
          <Button type="button" size="sm" variant="outline" className="h-8 gap-1.5 text-xs" onClick={openAdd}>
            <Plus className="size-3.5" />
            {channelCount > 0 ? "手工添加" : "手工配置"}
          </Button>
        </div>
      ),
    },
    {
      title: "2. 配置告警通知",
      done: notifyCount > 0,
      detail: notifyCount > 0 ? `已启用 ${notifyCount} 个通道` : "支持 TG、飞书、企微、钉钉与 Webhook。",
      action: (
        <Button asChild size="sm" variant="outline" className="h-8 gap-1.5 text-xs">
          <Link to="/notifications">
            <BellRing className="size-3.5" />
            去配置
          </Link>
        </Button>
      ),
    },
    {
      title: "3. 可选：接入主站联动",
      done: mainGatewayConnected,
      detail: gatewayStepDetail,
      action: (
        <div className="flex flex-wrap items-center gap-2">
          <Button
            type="button"
            size="sm"
            variant="outline"
            className="h-8 gap-1.5 text-xs"
            onClick={() => openMainInstanceConfigDialog()}
          >
            <Database className="size-3.5" />
            {sub2Connected ? "编辑 Sub2API" : "配置 Sub2API"}
          </Button>
          {addOwnedSite ? (
            <Button
              type="button"
              size="sm"
              variant="outline"
              className="h-8 gap-1.5 text-xs"
              onClick={addOwnedSite.openAddSite}
            >
              <Server className="size-3.5" />
              添加 NewAPI
            </Button>
          ) : null}
        </div>
      ),
    },
  ]

  return (
    <Card className="ops-surface rounded-[var(--ui-panel-radius)] border shadow-none">
      <CardHeader className="flex flex-row items-start justify-between gap-3 pb-2">
        <div className="space-y-1">
          <div className="flex flex-wrap items-center gap-2">
            <Sparkles className="size-4 text-brand" />
            <CardTitle className="text-sm font-semibold">站长快速上手向导</CardTitle>
            <UiBadge tone={mainGatewayConnected ? "success" : "info"}>
              {modeBadgeLabel}
            </UiBadge>
            {capabilities.data?.database_driver === "sqlite" ? (
              <UiBadge tone="warning">SQLite 轻量模式</UiBadge>
            ) : null}
          </div>
        </div>
        <Button type="button" variant="ghost" size="icon" className="size-7 shrink-0" aria-label="关闭上手向导" onClick={dismiss}>
          <X className="size-3.5" />
        </Button>
      </CardHeader>
      <CardContent className="grid grid-cols-1 gap-3 pt-1 md:grid-cols-3">
        {steps.map((step) => (
          <div
            key={step.title}
            className="flex flex-col justify-between gap-3 rounded-[var(--ui-radius)] border border-border/80 bg-background/60 p-3"
          >
            <div className="space-y-1.5">
              <div className="flex items-center justify-between gap-2">
                <span className="text-xs font-semibold text-foreground">{step.title}</span>
                {step.done ? <CheckCircle2 className="size-4 shrink-0 text-success" /> : null}
              </div>
              <p className="text-xs leading-5 text-muted-foreground">{step.detail}</p>
            </div>
            <div>{step.action}</div>
          </div>
        ))}
      </CardContent>
      <QuickBootstrapDialog open={quickBootstrapOpen} onOpenChange={setQuickBootstrapOpen} />
    </Card>
  )
}
