import type { Dispatch, SetStateAction } from "react"
import {
  Archive,
  Bell,
  Clock3,
  Copy,
  Database,
  Download,
  ExternalLink,
  MonitorCog,
  Network,
  RefreshCw,
  Server,
  ShieldCheck,
} from "lucide-react"
import { toast } from "sonner"
import { UiBadge } from "@ai-design-system/react/core"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { Popover, PopoverContent, PopoverTrigger } from "@/components/ui/popover"
import { useOpsWorkspace } from "@/lib/ops-workspace-context"
import { relativeTime } from "@/lib/format"
import { cn } from "@/lib/utils"
import { useSystemCapabilities, type useAccountingSourceStatus } from "@/lib/queries"
import type {
  AppVersion,
  CaptchaConfig,
  SystemBackupStatus,
  SystemConfig,
  SystemNotificationsConfig,
} from "@/lib/api-types"
import { formatCaptchaBalanceSummary, num, type SystemSettingScope } from "@/features/settings/shared"
import { CompactNumberField, Field, InlineSwitch, NoteBox, SectionCard } from "@/features/settings/primitives"
import { TotpSecurityPanel } from "@/features/settings/totp-security-card"

export function SettingsBasicOverviewSections({
  form,
  setForm,
  systemScope,
  setSystemScope,
  changeSettingsTab,
  versionInfo,
  checkingVersion,
  selfUpdating,
  handleCheckVersion,
  handleTriggerSelfUpdate,
  enabledNotificationCount,
  recentFailed,
  lastSent,
  accountingSource,
  captchas,
  backupInfo,
}: {
  form: SystemConfig
  setForm: Dispatch<SetStateAction<SystemConfig | null>>
  systemScope: SystemSettingScope
  setSystemScope: (scope: SystemSettingScope) => void
  changeSettingsTab: (tab: string) => void
  versionInfo: AppVersion | null
  checkingVersion: boolean
  selfUpdating?: boolean
  handleCheckVersion: () => void
  handleTriggerSelfUpdate?: () => void
  enabledNotificationCount: number
  recentFailed: number
  lastSent: string | null
  accountingSource?: ReturnType<typeof useAccountingSourceStatus>["data"]
  captchas: CaptchaConfig[]
  backupInfo?: SystemBackupStatus
}) {
  const { isDual, instances } = useOpsWorkspace()
  const capabilities = useSystemCapabilities()
  const sub2Active = Boolean(capabilities.data?.sub2api_configured || capabilities.data?.sub2api_connected || accountingSource?.connected)
  const newapiCount = (instances ?? []).filter((item) => item.kind === "newapi").length
  const activeUpdateState = versionInfo?.update_status?.state
  const isUpdateRunning = Boolean(
    selfUpdating ||
      activeUpdateState === "queued" ||
      activeUpdateState === "pulling" ||
      activeUpdateState === "deploying",
  )
  const latestTag = versionInfo?.latest_version?.trim() || ""
  const manualUpgradeCommand = latestTag
    ? `docker pull ghcr.io/ohlao/ohlao-ops:${latestTag} && docker tag ghcr.io/ohlao/ohlao-ops:${latestTag} ohlao-ops:${latestTag} && sudo /opt/ohlao-ops/bin/ops-release-deploy.sh ${latestTag} ohlao-ops:${latestTag}`
    : "sudo ./deploy/install-host-updater.sh"
  return (
    <>
      <SectionCard
        icon={<MonitorCog className="size-4 text-brand" />}
        title="应用信息"
        description="应用标题、通知前缀与工作台显示。"
        className={systemScope !== "basic" ? "hidden" : undefined}
      >
        <div className="mb-4 flex flex-wrap items-center gap-2 text-xs">
          <UiBadge variant="compound" prefix="当前版本" mono>
            {versionInfo?.version || "加载中"}
          </UiBadge>
          {versionInfo?.author ? (
            <UiBadge variant="compound" prefix="作者" mono>
              {versionInfo.author}
            </UiBadge>
          ) : null}
          {versionInfo?.update_error ? (
            <UiBadge
              variant="dot"
              tone="warning"
              title={versionInfo.update_error}
            >
              检测失败
            </UiBadge>
          ) : versionInfo?.latest_version ? (
            <UiBadge
              variant="dot"
              tone={versionInfo.update_available ? "warning" : "success"}
            >
              {versionInfo.update_available
                ? `可更新 ${versionInfo.latest_version}`
                : "已是最新"}
            </UiBadge>
          ) : null}
          <Button
            size="sm"
            variant="outline"
            className="h-7 border-border bg-background px-2 text-xs"
            onClick={handleCheckVersion}
            disabled={checkingVersion || isUpdateRunning}
          >
            <RefreshCw
              className={cn(
                "size-3.5",
                checkingVersion ? "animate-spin" : "",
              )}
            />
            {checkingVersion ? "检测中..." : "检测更新"}
          </Button>
          {versionInfo?.update_available && latestTag ? (
            versionInfo.can_self_update && handleTriggerSelfUpdate ? (
              <Button
                size="sm"
                variant="default"
                className="h-7 gap-1.5 px-2.5 text-xs"
                onClick={handleTriggerSelfUpdate}
                disabled={isUpdateRunning}
              >
                <Download className={cn("size-3.5", isUpdateRunning ? "animate-bounce" : "")} />
                {isUpdateRunning
                  ? activeUpdateState === "pulling"
                    ? "拉取镜像中…"
                    : activeUpdateState === "deploying"
                      ? "备份并切换中…"
                      : "更新中…"
                  : `一键更新至 ${latestTag}`}
              </Button>
            ) : (
              <Popover>
                <PopoverTrigger asChild>
                  <Button
                    size="sm"
                    variant="outline"
                    className="h-7 gap-1.5 border-warning/40 bg-warning/10 px-2.5 text-xs text-warning hover:bg-warning/15"
                  >
                    <Download className="size-3.5" />
                    {"升级命令"}
                  </Button>
                </PopoverTrigger>
                <PopoverContent align="start" className="w-[min(28rem,calc(100vw-2rem))] space-y-2.5 p-3 text-xs">
                  <div className="space-y-1">
                    <p className="font-medium text-foreground">{"当前宿主机未启用一键更新守护"}</p>
                    <p className="leading-5 text-muted-foreground">
                      {"OPS 不挂载 docker.sock，也不会自动后台更新。可在宿主机执行一次 "}
                      <code className="rounded bg-muted px-1 py-0.5 font-mono">sudo ./deploy/install-host-updater.sh</code>
                      {" 开启按钮一键更新，或直接复制下方命令手动升级："}
                    </p>
                  </div>
                  <pre className="overflow-x-auto rounded-md border border-border bg-muted/50 p-2 font-mono text-[0.7rem] leading-5 text-foreground">
                    {manualUpgradeCommand}
                  </pre>
                  <div className="flex items-center justify-between gap-2">
                    <Button
                      type="button"
                      size="sm"
                      variant="outline"
                      className="h-7 gap-1.5 px-2 text-xs"
                      onClick={() => {
                        void navigator.clipboard.writeText(manualUpgradeCommand)
                        toast.success("升级命令已复制")
                      }}
                    >
                      <Copy className="size-3.5" />
                      {"复制命令"}
                    </Button>
                    {versionInfo.release_url && /^https?:\/\//i.test(versionInfo.release_url) ? (
                      <a
                        href={versionInfo.release_url}
                        target="_blank"
                        rel="noopener noreferrer"
                        className="inline-flex items-center gap-1 text-xs text-brand hover:underline"
                      >
                        {"查看 Release 说明"}
                        <ExternalLink className="size-3" />
                      </a>
                    ) : null}
                  </div>
                </PopoverContent>
              </Popover>
            )
          ) : null}
        </div>
        {versionInfo?.update_status &&
        (isUpdateRunning || versionInfo.update_status.state === "failed") ? (
          <div
            className={cn(
              "mb-4 ops-radius border px-3 py-2 text-xs",
              versionInfo.update_status.state === "failed"
                ? "border-destructive/40 bg-destructive/5 text-destructive"
                : "border-brand/35 bg-brand/5 text-foreground",
            )}
          >
            <p className="font-medium">
              {versionInfo.update_status.state === "failed"
                ? `更新 ${versionInfo.update_status.target_tag || ""} 失败`
                : `正在更新至 ${versionInfo.update_status.target_tag || latestTag}`}
            </p>
            {versionInfo.update_status.message ? (
              <p className="mt-0.5 text-muted-foreground">{versionInfo.update_status.message}</p>
            ) : null}
          </div>
        ) : null}
        <div className="grid gap-4 md:grid-cols-2">
          <Field
            label="应用标题"
            description="用于顶部标题和浏览器标签标题。"
          >
            <Input
              value={form.app.title}
              onChange={(e) =>
                setForm((prev) =>
                  prev
                    ? {
                        ...prev,
                        app: { ...prev.app, title: e.target.value },
                      }
                    : prev,
                )
              }
            />
          </Field>
          <Field
            label="通知前缀"
            description="为空时通知标题不添加前缀。"
          >
            <Input
              value={form.app.notificationPrefix}
              onChange={(e) =>
                setForm((prev) =>
                  prev
                    ? {
                        ...prev,
                        app: {
                          ...prev.app,
                          notificationPrefix: e.target.value,
                        },
                      }
                    : prev,
                )
              }
            />
          </Field>
          <Field
            label="更新仓库"
            description="检测更新和跳转发布页使用的仓库主页。"
          >
            <Input
              value={form.app.repoURL ?? ""}
              placeholder="https://github.com/ohlao/ohlao-ops"
              onChange={(e) =>
                setForm((prev) =>
                  prev
                    ? {
                        ...prev,
                        app: {
                          ...prev.app,
                          repoURL: e.target.value,
                        },
                      }
                    : prev,
                )
              }
            />
          </Field>
          <Field
            label="版本接口"
            description="GitHub 私仓需要服务器环境变量 OPS_GITHUB_TOKEN。"
          >
            <Input
              value={form.app.latestReleaseURL ?? ""}
              placeholder="https://api.github.com/repos/ohlao/ohlao-ops/releases/latest"
              onChange={(e) =>
                setForm((prev) =>
                  prev
                    ? {
                        ...prev,
                        app: {
                          ...prev.app,
                          latestReleaseURL: e.target.value,
                        },
                      }
                    : prev,
                )
              }
            />
          </Field>
        </div>
        {isDual && (
          <div className="mt-4">
            <InlineSwitch
              id="show-instance-overview"
              label="显示综合总览"
              description="在侧栏显示双主站的只读收入与成本汇总。顶栏仍用于切换主站。"
              checked={form.app.showInstanceOverview === true}
              onCheckedChange={(showInstanceOverview) =>
                setForm((prev) => prev && { ...prev, app: { ...prev.app, showInstanceOverview } })
              }
            />
          </div>
        )}
      </SectionCard>

      {systemScope === "basic" ? (
        <SectionCard
          icon={<Server className="size-4 text-brand" />}
          title="系统运行概览"
          description="点击卡片快捷跳转配置。"
        >
          <div className="grid gap-3 sm:grid-cols-2 xl:grid-cols-3">
            <button
              type="button"
              onClick={() => setSystemScope("auth")}
              className="group flex flex-col justify-between gap-2 ops-radius border border-border/75 bg-background/60 p-3.5 text-left transition-colors hover:border-[var(--ops-state-hover-border)] hover:bg-background/90"
            >
              <div className="flex items-center justify-between gap-2">
                <span className="inline-flex items-center gap-1.5 text-xs font-semibold text-foreground">
                  <ShieldCheck className="size-3.5 text-success" />
                  登录鉴权与会话
                </span>
                <UiBadge
                  variant="dot"
                  tone={form.auth.enabled ? "success" : "warning"}
                >
                  {form.auth.enabled ? "已开启" : "未开启"}
                </UiBadge>
              </div>
              <p className="font-mono text-xs text-muted-foreground">
                管理员 {form.auth.username || "未设置"} · 有效期 {form.auth.sessionTTLHours}h
              </p>
            </button>

            <button
              type="button"
              onClick={() => setSystemScope("scheduler")}
              className="group flex flex-col justify-between gap-2 ops-radius border border-border/75 bg-background/60 p-3.5 text-left transition-colors hover:border-[var(--ops-state-hover-border)] hover:bg-background/90"
            >
              <div className="flex items-center justify-between gap-2">
                <span className="inline-flex items-center gap-1.5 text-xs font-semibold text-foreground">
                  <Clock3 className="size-3.5 text-brand" />
                  采集与网关调度
                </span>
                <UiBadge
                  variant="dot"
                  tone={form.scheduler.adaptive.enabled ? "success" : "neutral"}
                  mono
                >
                  {form.scheduler.adaptive.enabled ? form.scheduler.adaptive.mode : "已关闭"}
                </UiBadge>
              </div>
              <p className="font-mono text-xs text-muted-foreground">
                并发 {form.scheduler.concurrency} · 用量留存 {form.scheduler.retention?.usageRecordsDays ?? 7} 天
              </p>
            </button>

            <button
              type="button"
              onClick={() => changeSettingsTab("notifications")}
              className="group flex flex-col justify-between gap-2 ops-radius border border-border/75 bg-background/60 p-3.5 text-left transition-colors hover:border-[var(--ops-state-hover-border)] hover:bg-background/90"
            >
              <div className="flex flex-wrap items-center justify-between gap-2">
                <span className="inline-flex shrink-0 items-center gap-1.5 whitespace-nowrap text-xs font-semibold text-foreground">
                  <Bell className="size-3.5 shrink-0 text-warning" />
                  多渠道通知出口
                </span>
                <UiBadge
                  variant="dot"
                  tone={recentFailed > 0 ? "warning" : "success"}
                  mono
                >
                  {enabledNotificationCount} 启用 · {recentFailed} 失败
                </UiBadge>
              </div>
              <p className="text-xs text-muted-foreground">
                最近投递：{lastSent ? relativeTime(lastSent) : "暂无投递记录"}
              </p>
            </button>

            <button
              type="button"
              onClick={() => setSystemScope("upstream")}
              className="group flex flex-col justify-between gap-2 ops-radius border border-border/75 bg-background/60 p-3.5 text-left transition-colors hover:border-[var(--ops-state-hover-border)] hover:bg-background/90"
            >
              <div className="flex items-center justify-between gap-2">
                <span className="inline-flex items-center gap-1.5 text-xs font-semibold text-foreground">
                  <Database className="size-3.5 text-brand" />
                  {!sub2Active && newapiCount > 0 ? "主站数据源（NewAPI）" : "Sub2API 账务数据源"}
                </span>
                <UiBadge
                  variant="dot"
                  tone={
                    accountingSource?.connected || (!sub2Active && newapiCount > 0)
                      ? "success"
                      : "warning"
                  }
                >
                  {!sub2Active && newapiCount > 0
                    ? `已接入 ${newapiCount} 个实例`
                    : accountingSource?.connected
                      ? "已连接"
                      : "未连接"}
                </UiBadge>
              </div>
              <p className="truncate font-mono text-xs text-muted-foreground">
                {!sub2Active && newapiCount > 0
                  ? "使用独立 NewAPI 实例数据源，无需配置 Sub2API 主库"
                  : accountingSource?.host
                    ? `${accountingSource.host}:${accountingSource.port}`
                    : "按需接入 Sub2API 或 NewAPI 主站"}
              </p>
            </button>

            <button
              type="button"
              onClick={() => changeSettingsTab("captcha")}
              className="group flex flex-col justify-between gap-2 ops-radius border border-border/75 bg-background/60 p-3.5 text-left transition-colors hover:border-[var(--ops-state-hover-border)] hover:bg-background/90"
            >
              <div className="flex items-center justify-between gap-2">
                <span className="inline-flex items-center gap-1.5 text-xs font-semibold text-foreground">
                  <Network className="size-3.5 text-brand" />
                  验证码与代理池
                </span>
                <UiBadge variant="quiet" mono>
                  {captchas.length} 个打码服务
                </UiBadge>
              </div>
              <p className="truncate text-xs text-muted-foreground">
                {captchas.length > 0
                  ? `余额概览：${formatCaptchaBalanceSummary(captchas)}`
                  : "可配置打码平台与全局出口代理"}
              </p>
            </button>

            <button
              type="button"
              onClick={() => setSystemScope("backup")}
              className="group flex flex-col justify-between gap-2 ops-radius border border-border/75 bg-background/60 p-3.5 text-left transition-colors hover:border-[var(--ops-state-hover-border)] hover:bg-background/90"
            >
              <div className="flex flex-wrap items-center justify-between gap-2">
                <span className="inline-flex shrink-0 items-center gap-1.5 whitespace-nowrap text-xs font-semibold text-foreground">
                  <Archive className="size-3.5 shrink-0 text-muted-foreground" />
                  OPS 数据备份
                </span>
                <UiBadge variant="quiet" mono>
                  {backupInfo?.database_driver ? backupInfo.database_driver.toUpperCase() : "DB"} · {backupInfo?.backups?.length ?? 0} 份
                </UiBadge>
              </div>
              <p className="truncate text-xs text-muted-foreground">
                {backupInfo?.latest_backup
                  ? `最新备份：${relativeTime(backupInfo.latest_backup.created_at)}`
                  : "支持本地快照与异地自动备份"}
              </p>
            </button>
          </div>
        </SectionCard>
      ) : null}
    </>
  )
}

export function SettingsAuthSection({
  form,
  setForm,
  systemScope,
  authEnvironment,
}: {
  form: SystemConfig
  setForm: Dispatch<SetStateAction<SystemConfig | null>>
  systemScope: SystemSettingScope
  authEnvironment: Record<string, string>
}) {
  return (
    <SectionCard
      icon={<ShieldCheck className="size-4 text-success" />}
      title="登录鉴权"
      description="登录开关与令牌配置。"
      className={systemScope !== "auth" ? "hidden" : undefined}
    >
      <div className="grid gap-4 md:grid-cols-2">
        <InlineSwitch
          id="auth-enabled"
          label="启用登录鉴权"
          description={authEnvironment.enabled ? `由环境 ${authEnvironment.enabled} 控制` : "关闭后前端将直接进入系统，不显示登录页。"}
          disabled={Boolean(authEnvironment.enabled)}
          checked={form.auth.enabled}
          onCheckedChange={(checked) =>
            setForm((prev) =>
              prev
                ? { ...prev, auth: { ...prev.auth, enabled: checked } }
                : prev,
            )
          }
        />
        <NoteBox title="热应用说明">
          环境配置优先，受环境控制的项目只读。保存并应用其他设置不会关闭登录校验。
        </NoteBox>
      </div>
      <div
        className={cn(
          "mt-4 rounded-lg border px-3 py-2.5 text-xs leading-5",
          form.auth.enabled
            ? "border-success/25 bg-success/[0.04] text-muted-foreground"
            : "border-warning/30 bg-warning/10 text-warning",
        )}
      >
        {form.auth.enabled
          ? "内置登录鉴权已开启；公网入口仍建议保留反代访问控制。"
          : "登录鉴权已关闭，勿直接暴露公网。"}
      </div>
      <div className="mt-4 grid gap-4 md:grid-cols-2">
        <Field
          label="管理员账号"
          description={authEnvironment.username ? `由环境 ${authEnvironment.username} 控制` : "用于后台登录的固定账号。"}
        >
          <Input
            value={form.auth.username}
            disabled={Boolean(authEnvironment.username)}
            onChange={(e) =>
              setForm((prev) =>
                prev
                  ? {
                      ...prev,
                      auth: { ...prev.auth, username: e.target.value },
                    }
                  : prev,
              )
            }
          />
        </Field>
        <Field
          label="登录有效期（小时）"
          description={authEnvironment.sessionTTLHours ? `由环境 ${authEnvironment.sessionTTLHours} 控制` : "登录后令牌的有效时长。"}
        >
          <Input
            type="number"
            value={String(form.auth.sessionTTLHours)}
            disabled={Boolean(authEnvironment.sessionTTLHours)}
            onChange={(e) =>
              setForm((prev) =>
                prev
                  ? {
                      ...prev,
                      auth: {
                        ...prev.auth,
                        sessionTTLHours: num(e.target.value),
                      },
                    }
                  : prev,
              )
            }
          />
        </Field>
        <Field
          label="管理员密码"
          description={authEnvironment.password ? `由环境 ${authEnvironment.password} 控制` : "保存后写入配置文件，应用后用于新登录。"}
        >
          <Input
            type="password"
            value={form.auth.password}
            disabled={Boolean(authEnvironment.password)}
            placeholder={authEnvironment.password ? "已由环境配置" : form.auth.passwordConfigured ? "已配置（留空不改）" : undefined}
            onChange={(e) =>
              setForm((prev) =>
                prev
                  ? {
                      ...prev,
                      auth: { ...prev.auth, password: e.target.value },
                    }
                  : prev,
              )
            }
          />
        </Field>
        <Field
          label="令牌签名密钥"
          description={authEnvironment.tokenSecret ? `由环境 ${authEnvironment.tokenSecret} 控制` : "留空时回退使用安全主密钥。"}
        >
          <Input
            type="password"
            value={form.auth.tokenSecret}
            disabled={Boolean(authEnvironment.tokenSecret)}
            placeholder={authEnvironment.tokenSecret ? "已由环境配置" : form.auth.tokenSecretConfigured ? "已配置（留空不改）" : undefined}
            onChange={(e) =>
              setForm((prev) =>
                prev
                  ? {
                      ...prev,
                      auth: {
                        ...prev.auth,
                        tokenSecret: e.target.value,
                      },
                    }
                  : prev,
              )
            }
          />
        </Field>
        <Field
          label="只读观察员账号"
          description={authEnvironment.viewerUsername ? `由环境 ${authEnvironment.viewerUsername} 控制` : "可选；只读查看看板与账目，禁止写操作与查看明文密钥。"}
        >
          <Input
            value={form.auth.viewerUsername ?? ""}
            disabled={Boolean(authEnvironment.viewerUsername)}
            placeholder="留空不启用（如 viewer）"
            onChange={(e) =>
              setForm((prev) =>
                prev
                  ? {
                      ...prev,
                      auth: {
                        ...prev.auth,
                        viewerUsername: e.target.value,
                      },
                    }
                  : prev,
              )
            }
          />
        </Field>
        <Field
          label="只读观察员密码"
          description={authEnvironment.viewerPassword ? `由环境 ${authEnvironment.viewerPassword} 控制` : "与观察员账号同时配置后生效。"}
        >
          <Input
            type="password"
            value={form.auth.viewerPassword ?? ""}
            disabled={Boolean(authEnvironment.viewerPassword)}
            placeholder={
              authEnvironment.viewerPassword
                ? "已由环境配置"
                : form.auth.viewerPasswordConfigured
                  ? "已配置（留空不改）"
                  : "至少 8 位密码"
            }
            onChange={(e) =>
              setForm((prev) =>
                prev
                  ? {
                      ...prev,
                      auth: {
                        ...prev.auth,
                        viewerPassword: e.target.value,
                      },
                    }
                  : prev,
              )
            }
          />
        </Field>
      </div>
      <TotpSecurityPanel />
    </SectionCard>
  )
}

export function SettingsNotifyPolicySection({
  form,
  setForm,
  systemScope,
  updateNotifications,
}: {
  form: SystemConfig
  setForm: Dispatch<SetStateAction<SystemConfig | null>>
  systemScope: SystemSettingScope
  updateNotifications: (patch: Partial<SystemNotificationsConfig>) => void
}) {
  const capabilities = useSystemCapabilities()
  const showSub2SubscriptionAlerts = !capabilities.data || Boolean(capabilities.data.sub2api_configured || capabilities.data.sub2api_connected)
  return (
    <SectionCard
      icon={<Bell className="size-4 text-warning" />}
      title="通知策略"
      description="告警合并、冷却与阈值。"
      className={systemScope !== "notify-policy" ? "hidden" : undefined}
    >
      <div className="grid gap-4 md:grid-cols-2 xl:grid-cols-4">
        <InlineSwitch
          id="batch-rate"
          label="合并倍率变化"
          description="同一次扫描中的多条倍率变化合并发送。"
          checked={form.notifications.batchRateChanges}
          onCheckedChange={(checked) =>
            setForm((prev) =>
              prev
                ? {
                    ...prev,
                    notifications: {
                      ...prev.notifications,
                      batchRateChanges: checked,
                    },
                  }
                : prev,
            )
          }
        />
        <Field
          label="最小涨跌幅百分比"
          description="低于该值的倍率变化不发送通知。"
        >
          <Input
            type="number"
            step="0.01"
            value={String(form.notifications.minChangePct)}
            onChange={(e) =>
              setForm((prev) =>
                prev
                  ? {
                      ...prev,
                      notifications: {
                        ...prev.notifications,
                        minChangePct: Number(e.target.value || 0),
                      },
                    }
                  : prev,
              )
            }
          />
        </Field>
        <Field
          label="余额不足冷却分钟"
          description="同一渠道重复告警的抑制时间。"
        >
          <Input
            type="number"
            value={String(form.notifications.balanceLowCooldownMinutes)}
            onChange={(e) =>
              setForm((prev) =>
                prev
                  ? {
                      ...prev,
                      notifications: {
                        ...prev.notifications,
                        balanceLowCooldownMinutes: num(e.target.value),
                      },
                    }
                  : prev,
              )
            }
          />
        </Field>
        <Field
          label="倍率倒挂重复提醒分钟"
          description="倒挂未解决时的重复提醒间隔，默认 10 分钟；与余额提醒独立。"
        >
          <Input
            type="number"
            min="0"
            value={String(form.notifications.rateMarginInversionCooldownMinutes)}
            onChange={(e) =>
              setForm((prev) =>
                prev
                  ? {
                      ...prev,
                      notifications: {
                        ...prev.notifications,
                        rateMarginInversionCooldownMinutes: num(e.target.value),
                      },
                    }
                  : prev,
              )
            }
          />
        </Field>
        {showSub2SubscriptionAlerts ? (
          <>
        <Field
          label="每日剩余提醒百分比"
          description="Sub2API 订阅每日剩余额度低于该百分比时提醒，0 为关闭。"
        >
          <Input
            type="number"
            step="0.1"
            value={String(form.notifications.subscriptionDailyRemainingThresholdPct)}
            onChange={(e) =>
              setForm((prev) =>
                prev
                  ? {
                      ...prev,
                      notifications: {
                        ...prev.notifications,
                        subscriptionDailyRemainingThresholdPct: Number(e.target.value || 0),
                      },
                    }
                  : prev,
              )
            }
          />
        </Field>
        <Field
          label="每周剩余提醒百分比"
          description="Sub2API 订阅每周剩余额度低于该百分比时提醒，0 为关闭。"
        >
          <Input
            type="number"
            step="0.1"
            value={String(form.notifications.subscriptionWeeklyRemainingThresholdPct)}
            onChange={(e) =>
              setForm((prev) =>
                prev
                  ? {
                      ...prev,
                      notifications: {
                        ...prev.notifications,
                        subscriptionWeeklyRemainingThresholdPct: Number(e.target.value || 0),
                      },
                    }
                  : prev,
              )
            }
          />
        </Field>
        <Field
          label="每月剩余提醒百分比"
          description="Sub2API 订阅每月剩余额度低于该百分比时提醒，0 为关闭。"
        >
          <Input
            type="number"
            step="0.1"
            value={String(form.notifications.subscriptionMonthlyRemainingThresholdPct)}
            onChange={(e) =>
              setForm((prev) =>
                prev
                  ? {
                      ...prev,
                      notifications: {
                        ...prev.notifications,
                        subscriptionMonthlyRemainingThresholdPct: Number(e.target.value || 0),
                      },
                    }
                  : prev,
              )
            }
          />
        </Field>
        <Field
          label="订阅到期提醒小时"
          description="Sub2API 订阅剩余小时数低于该值时提醒，0 为关闭。"
        >
          <Input
            type="number"
            value={String(form.notifications.subscriptionExpiryThresholdHours)}
            onChange={(e) =>
              setForm((prev) =>
                prev
                  ? {
                      ...prev,
                      notifications: {
                        ...prev.notifications,
                        subscriptionExpiryThresholdHours: num(e.target.value),
                      },
                    }
                  : prev,
              )
            }
          />
        </Field>
        <Field
          label="订阅提醒冷却分钟"
          description="同一渠道同一类订阅提醒的冷却时间。"
        >
          <Input
            type="number"
            value={String(form.notifications.subscriptionAlertCooldownMinutes)}
            onChange={(e) =>
              setForm((prev) =>
                prev
                  ? {
                      ...prev,
                      notifications: {
                        ...prev.notifications,
                        subscriptionAlertCooldownMinutes: num(e.target.value),
                      },
                    }
                  : prev,
              )
            }
          />
        </Field>
          </>
        ) : (
          <p className="col-span-full rounded-md border border-border/60 bg-muted/20 px-3 py-2 text-xs text-muted-foreground">
            未接主站，专属告警项已收起。
          </p>
        )}
        <div className={cn("col-span-full grid gap-3 border-t border-border/60 pt-4", showSub2SubscriptionAlerts ? "md:grid-cols-3" : "md:grid-cols-2")}>
          <InlineSwitch
            id="balance-low-alert"
            label="余额不足提醒"
            description="仅检查监控已开启且配置了余额阈值的渠道。"
            checked={form.notifications.balanceLowEnabled}
            onCheckedChange={(balanceLowEnabled) => updateNotifications({ balanceLowEnabled })}
          />
          <InlineSwitch
            id="balance-burn-rate-alert"
            label="余额下降过快提醒"
            description="按持久化余额快照计算下降速度，不使用单次请求错误。"
            checked={form.notifications.balanceBurnRateEnabled}
            onCheckedChange={(balanceBurnRateEnabled) => updateNotifications({ balanceBurnRateEnabled })}
          />
          {showSub2SubscriptionAlerts ? (
            <InlineSwitch
              id="active-group-balance-alert"
              label="在用分组额度提醒"
              description="只检查状态为 active 的 Sub2API 订阅分组。"
              checked={form.notifications.activeGroupBalanceRiskEnabled}
              onCheckedChange={(activeGroupBalanceRiskEnabled) => updateNotifications({ activeGroupBalanceRiskEnabled })}
            />
          ) : null}
        </div>
        <div className="col-span-full grid gap-3 border-t border-border/60 pt-4 sm:grid-cols-2 xl:grid-cols-4">
          <CompactNumberField
            label="余额消耗观察窗口(分钟)"
            value={form.notifications.balanceBurnRateWindowMinutes}
            min={1}
            disabled={!form.notifications.balanceBurnRateEnabled}
            onChange={(balanceBurnRateWindowMinutes) => updateNotifications({ balanceBurnRateWindowMinutes })}
          />
          <CompactNumberField
            label="余额快速下降最小额"
            value={form.notifications.balanceBurnRateMinDrop}
            min={0}
            step={0.01}
            disabled={!form.notifications.balanceBurnRateEnabled}
            onChange={(balanceBurnRateMinDrop) => updateNotifications({ balanceBurnRateMinDrop })}
          />
          <CompactNumberField
            label="预计耗尽小时数"
            value={form.notifications.balanceBurnRateMaxHours}
            min={0}
            disabled={!form.notifications.balanceBurnRateEnabled}
            onChange={(balanceBurnRateMaxHours) => updateNotifications({ balanceBurnRateMaxHours })}
          />
          <CompactNumberField
            label="在用订阅分组剩余(%)"
            value={form.notifications.activeGroupRemainingThresholdPct}
            min={0}
            max={100}
            step={0.1}
            disabled={!form.notifications.activeGroupBalanceRiskEnabled}
            onChange={(activeGroupRemainingThresholdPct) => updateNotifications({ activeGroupRemainingThresholdPct })}
          />
          <CompactNumberField
            label="调度 Key 错误率(%)"
            value={form.notifications.schedulerKeyErrorRateThresholdPct}
            min={0}
            max={100}
            step={0.1}
            onChange={(schedulerKeyErrorRateThresholdPct) => updateNotifications({ schedulerKeyErrorRateThresholdPct })}
          />
          <CompactNumberField
            label="调度 Key 最小样本(1分钟)"
            value={form.notifications.schedulerKeyErrorMinRequests1m}
            min={1}
            onChange={(schedulerKeyErrorMinRequests1m) => updateNotifications({ schedulerKeyErrorMinRequests1m })}
          />
          <CompactNumberField
            label="调度 Key 告警冷却(分钟)"
            value={form.notifications.schedulerKeyAlertCooldownMinutes}
            min={0}
            onChange={(schedulerKeyAlertCooldownMinutes) => updateNotifications({ schedulerKeyAlertCooldownMinutes })}
          />
          <p className="self-end text-xs leading-5 text-muted-foreground">
            资金提醒需在订阅中勾选；阈值设 0 关闭对应预警。
          </p>
        </div>
        <div className="col-span-full grid gap-3 border-t border-border/60 pt-4 md:grid-cols-2">
          <InlineSwitch
            id="quiet-hours-enabled"
            label="夜间免打扰（P0 紧急止损仍穿透）"
            description="免打扰仅放行 P0 与简报，其余汇总晨报。"
            checked={Boolean(form.notifications.quietHoursEnabled)}
            onCheckedChange={(quietHoursEnabled) => updateNotifications({ quietHoursEnabled })}
          />
          <InlineSwitch
            id="relevance-filter-enabled"
            label="相关度智能降噪"
            description="仅推送关联我方在用账号或具备套利机会的上游变动，静默无关冷门噪音。"
            checked={Boolean(form.notifications.relevanceFilterEnabled)}
            onCheckedChange={(relevanceFilterEnabled) => updateNotifications({ relevanceFilterEnabled })}
          />
        </div>
        <div className="col-span-full grid gap-3 sm:grid-cols-2 xl:grid-cols-5">
          <Field label="免打扰开始 (HH:MM)" description="北京时间，如 23:30">
            <Input
              value={form.notifications.quietHoursStart ?? "23:30"}
              disabled={!form.notifications.quietHoursEnabled}
              onChange={(e) => updateNotifications({ quietHoursStart: e.target.value })}
            />
          </Field>
          <Field label="免打扰结束 (HH:MM)" description="北京时间，如 08:30">
            <Input
              value={form.notifications.quietHoursEnd ?? "08:30"}
              disabled={!form.notifications.quietHoursEnabled}
              onChange={(e) => updateNotifications({ quietHoursEnd: e.target.value })}
            />
          </Field>
          <Field label="智能调控告警冷却(分钟)" description="同类止损事件冷却窗口，默认 15 分钟">
            <Input
              type="number"
              min={1}
              value={String(form.notifications.autopilotAlertCooldownMinutes ?? 15)}
              onChange={(e) =>
                updateNotifications({
                  autopilotAlertCooldownMinutes: Math.max(1, Number(e.target.value || 15)),
                })
              }
            />
          </Field>
          <Field label="晨间值班简报 Cron" description="默认每天 09:00">
            <Input
              value={form.notifications.morningDigestCron ?? "0 0 9 * * *"}
              onChange={(e) => updateNotifications({ morningDigestCron: e.target.value })}
            />
          </Field>
          <Field label="晚间经营快报 Cron" description="默认每天 22:00">
            <Input
              value={form.notifications.eveningDigestCron ?? "0 0 22 * * *"}
              onChange={(e) => updateNotifications({ eveningDigestCron: e.target.value })}
            />
          </Field>
        </div>
        <Field
          label="通知最大重试次数"
          description="发送失败后的最大尝试次数。"
        >
          <Input
            type="number"
            value={String(form.notifications.sendMaxAttempts)}
            onChange={(e) =>
              setForm((prev) =>
                prev
                  ? {
                      ...prev,
                      notifications: {
                        ...prev.notifications,
                        sendMaxAttempts: num(e.target.value),
                      },
                    }
                  : prev,
              )
            }
          />
        </Field>
      </div>
    </SectionCard>
  )
}
