import { deferredDelete } from "@/lib/undo-stack"
import { Suspense, lazy, useEffect, useMemo, useRef, useState, type ReactNode } from "react"
import { useSearchParams } from "react-router-dom"
import { toast } from "sonner"
import { Archive, CheckCircle2, CircleAlert, Loader2, MonitorCog, RefreshCw, RotateCcw, Save } from "lucide-react"
import { Button } from "@/components/ui/button"
import { useConfirm, type ConfirmFn } from "@/components/ui/confirm-dialog"
import { PageHeader } from "@/components/ui/page-header"
import { ErrorAlert, PageLoading } from "@/components/ui/state-feedback"
import { getToken } from "@/lib/api"
import {
  applySystemConfig,
  checkAppVersion,
  createSystemBackup,
  deleteCaptchaConfig,
  deleteNotificationChannel,
  refreshCaptchaBalance,
  saveSystemConfig,
  testNotificationChannel,
  testSystemProxy,
  triggerSystemSelfUpdate,
} from "./api"
import { withAppBase } from "@/lib/base-path"
import {
  useAccountingSourceStatus,
  useAppVersion,
  useCaptchaConfigs,
  useDashboardSummary,
  useNotificationChannels,
  useNotificationLogs,
  useSystemBackupStatus,
  useSystemConfig,
} from "@/lib/queries"
import { usePageCommands, type PageContextCommand } from "@/lib/page-context-actions"
import { useTriggerRefresh } from "@/lib/refresh-context"
import { useManualRefresh } from "@/lib/use-manual-refresh"
import { cn } from "@/lib/utils"
import type {
  AppVersion,
  CaptchaConfig,
  NotificationChannel,
  OHLaoSchedulerStrategy,
  SchedulerPriorityPreset,
  SystemBackupFile,
  SystemConfig,
  SystemNotificationsConfig,
} from "@/lib/api-types"
import {
  countRoutedEventGroups,
  DEFAULT_PRIORITY_PRESETS,
  formatCaptchaBalanceSummary,
  priorityPresetRows,
  scopeSnapshot,
  SYSTEM_SETTING_SCOPES,
  validateSystemConfig,
  type AdaptiveNumberKey,
  type SystemSettingScope,
} from "@/features/settings/shared"
import { SystemSettingsScopeTabs } from "@/features/settings/primitives"
import { SettingsNotificationsTab } from "@/features/settings/notifications-tab"
import { SettingsCaptchaTab } from "@/features/settings/captcha-tab"
import { SettingsSchedulerSection } from "@/features/settings/scheduler-adaptive-section"
import { SettingsBackupProxySections } from "@/features/settings/backup-proxy-sections"
import {
  SettingsAuthSection,
  SettingsBasicOverviewSections,
  SettingsNotifyPolicySection,
} from "@/features/settings/system-sections"

const CaptchaFormDialog = lazy(() =>
  import("@/features/settings/captcha-form-dialog").then((m) => ({
    default: m.CaptchaFormDialog,
  })),
)
const NotificationFormDialog = lazy(() =>
  import("@/features/settings/notification-form-dialog").then((m) => ({
    default: m.NotificationFormDialog,
  })),
)
export interface SettingsWorkspaceProps {
  renderProxyPools?: () => ReactNode
  renderStrategyPanel?: (props: {
    strategy?: OHLaoSchedulerStrategy
    canWrite: boolean
    confirm: ConfirmFn
    onSaved: () => void
  }) => ReactNode
}

type SettingsTopTab = "system" | "notifications" | "captcha" | "proxy-pools"

export function SettingsWorkspace({ renderProxyPools, renderStrategyPanel }: SettingsWorkspaceProps) {
  const [searchParams, setSearchParams] = useSearchParams()
  const rawTabParam = searchParams.get("tab")
  const rawScopeParam = searchParams.get("scope")
  const isValidSystemScope = (v: string | null): v is SystemSettingScope =>
    Boolean(v && SYSTEM_SETTING_SCOPES.some((item) => item.value === v))
  const requestedTab: SettingsTopTab =
    rawTabParam === "notifications"
      ? "notifications"
      : rawTabParam === "captcha"
        ? "captcha"
        : rawTabParam === "proxy-pools"
          ? "proxy-pools"
          : "system"
  const requestedSystemScope: SystemSettingScope = isValidSystemScope(rawTabParam)
    ? rawTabParam
    : isValidSystemScope(rawScopeParam)
      ? rawScopeParam
      : "basic"
  const requestedNotificationScope = rawScopeParam === "delivery" ? "delivery" : "routes"
  const [activeTab, setActiveTab] = useState<SettingsTopTab>(requestedTab)
  const query = useSystemConfig()
  const authEnvironment = query.data?.auth_environment ?? {}
  const notifications = useNotificationChannels()
  const captchas = useCaptchaConfigs(activeTab !== "notifications")
  const summary = useDashboardSummary(activeTab === "system")
  const notificationLogs = useNotificationLogs(1, 10, activeTab !== "captcha")
  const appVersion = useAppVersion()
  const accountingSource = useAccountingSourceStatus()
  const backupStatus = useSystemBackupStatus(activeTab === "system")
  const refreshGlobal = useTriggerRefresh()
  const { confirm, dialog: confirmDialog } = useConfirm()
  const [form, setForm] = useState<SystemConfig | null>(null)
  const [initialForm, setInitialForm] = useState<SystemConfig | null>(null)
  const [saving, setSaving] = useState(false)
  const [applying, setApplying] = useState(false)
  const [configSavedPendingApply, setConfigSavedPendingApply] = useState(false)
  const [testingProxy, setTestingProxy] = useState(false)
  const [checkingVersion, setCheckingVersion] = useState(false)
  const [selfUpdating, setSelfUpdating] = useState(false)
  const selfUpdatePollRef = useRef<number | null>(null)
  const [creatingBackup, setCreatingBackup] = useState(false)
  const [downloadingBackup, setDownloadingBackup] = useState<string | null>(null)
  const [editingNotification, setEditingNotification] = useState<NotificationChannel | null>(null)
  const [notificationOpen, setNotificationOpen] = useState(false)
  const [notificationDialogMounted, setNotificationDialogMounted] = useState(false)
  const [editingCaptcha, setEditingCaptcha] = useState<CaptchaConfig | null>(null)
  const [captchaOpen, setCaptchaOpen] = useState(false)
  const [captchaDialogMounted, setCaptchaDialogMounted] = useState(false)
  const [busyNotificationID, setBusyNotificationID] = useState<number | null>(null)
  const [busyCaptchaID, setBusyCaptchaID] = useState<number | null>(null)
  const [pendingDeletedNotificationIDs, setPendingDeletedNotificationIDs] = useState<number[]>([])
  const [pendingDeletedCaptchaIDs, setPendingDeletedCaptchaIDs] = useState<number[]>([])
  const [systemScope, setSystemScope] = useState<SystemSettingScope>(requestedSystemScope)
  const [notificationScope, setNotificationScope] = useState(requestedNotificationScope)
  const [notificationDialogMode, setNotificationDialogMode] = useState<"delivery" | "subscriptions">("delivery")
  const [versionInfo, setVersionInfo] = useState<AppVersion | null>(null)
  const settingsActionsRef = useRef<{
    save: () => Promise<void>
    apply: () => Promise<void>
    checkVersion: () => Promise<void>
    createBackup: () => Promise<void>
  }>({
    save: async () => {},
    apply: async () => {},
    checkVersion: async () => {},
    createBackup: async () => {},
  })

  const settingsPageCommands = useMemo<PageContextCommand[]>(
    () => [
      {
        id: "settings-save",
        title: "保存并应用系统设置",
        subtitle: "将当前表单改动写入配置并立即热重载生效（Ctrl/⌘+S）",
        keywords: "save apply settings 保存 应用 设置 配置 生效",
        icon: Save,
        action: () => void settingsActionsRef.current.save(),
      },
      {
        id: "settings-apply",
        title: "重新热重载配置",
        subtitle: "手动触发配置文件热重载以刷新调度与通知策略",
        keywords: "apply reload 应用 热重载 生效",
        icon: CheckCircle2,
        action: () => void settingsActionsRef.current.apply(),
      },
      {
        id: "settings-check-version",
        title: "检测 OPS 最新版本",
        subtitle: "检查 GitHub Releases 是否有新版本可一键更新",
        keywords: "version update upgrade 版本 更新 检查",
        icon: RefreshCw,
        action: () => void settingsActionsRef.current.checkVersion(),
      },
      {
        id: "settings-backup-now",
        title: "立即创建本地配置与数据库备份",
        subtitle: "生成带时间戳的备份压缩包供下载或恢复",
        keywords: "backup snapshot 备份 导出 快照",
        icon: Archive,
        action: () => void settingsActionsRef.current.createBackup(),
      },
    ],
    [],
  )
  usePageCommands("settings-page", settingsPageCommands)

  useEffect(() => {
    if (query.data?.config) {
      setForm(query.data.config)
      setInitialForm(query.data.config)
    }
  }, [query.data])

  useEffect(() => {
    if (appVersion.data) {
      setVersionInfo(appVersion.data)
    }
  }, [appVersion.data])

  useEffect(() => {
    setActiveTab(requestedTab)
    if (requestedTab === "system" && (isValidSystemScope(rawTabParam) || isValidSystemScope(rawScopeParam))) {
      setSystemScope(requestedSystemScope)
    }
    if (requestedTab === "notifications") {
      setNotificationScope(requestedNotificationScope)
    }
  }, [rawScopeParam, rawTabParam, requestedNotificationScope, requestedSystemScope, requestedTab])

  useEffect(() => {
    if (notificationOpen) setNotificationDialogMounted(true)
  }, [notificationOpen])

  useEffect(() => {
    if (captchaOpen) setCaptchaDialogMounted(true)
  }, [captchaOpen])

  const { refreshing: manualRefreshing, triggerRefresh } = useManualRefresh({
    onRefresh: async () => {
      const tasks: Promise<unknown>[] = [
        query.refetch(),
        notifications.refetch(),
        accountingSource.refetch(),
      ]
      if (activeTab !== "notifications") tasks.push(captchas.refetch())
      if (activeTab !== "captcha") tasks.push(notificationLogs.refetch())
      if (activeTab === "system") tasks.push(backupStatus.refetch())
      await Promise.all(tasks)
    },
    successMessage: "配置状态已刷新",
  })

  function changeSettingsTab(value: string) {
    const nextTab: SettingsTopTab =
      value === "notifications"
        ? "notifications"
        : value === "captcha"
          ? "captcha"
          : value === "proxy-pools"
            ? "proxy-pools"
            : "system"
    setActiveTab(nextTab)
    if (nextTab === "notifications") {
      setSearchParams({ tab: "notifications", scope: notificationScope })
    } else if (nextTab === "captcha") {
      setSearchParams({ tab: "captcha" })
    } else if (nextTab === "proxy-pools") {
      setSearchParams({ tab: "proxy-pools" })
    } else {
      setSearchParams({})
    }
  }

  function changeNotificationScope(value: string) {
    const nextScope = value === "delivery" ? "delivery" : "routes"
    setNotificationScope(nextScope)
    setSearchParams({ tab: "notifications", scope: nextScope })
  }

  const saveShortcutRef = useRef<{
    activeTab: SettingsTopTab
    isDirty: boolean
    saving: boolean
    applying: boolean
    onSave: () => Promise<void>
  }>({
    activeTab: "system",
    isDirty: false,
    saving: false,
    applying: false,
    onSave: async () => {},
  })

  useEffect(() => {
    function onKeyDown(event: KeyboardEvent) {
      if (!(event.ctrlKey || event.metaKey) || event.altKey) return
      if (event.key.toLowerCase() !== "s") return
      const cur = saveShortcutRef.current
      if (cur.activeTab !== "system") return
      event.preventDefault()
      if (cur.saving || cur.applying) return
      if (!cur.isDirty) {
        toast.info("当前配置已是最新，无需保存")
        return
      }
      void cur.onSave()
    }
    window.addEventListener("keydown", onKeyDown)
    return () => window.removeEventListener("keydown", onKeyDown)
  }, [])

  useEffect(() => {
    return () => {
      if (selfUpdatePollRef.current != null) {
        window.clearInterval(selfUpdatePollRef.current)
        selfUpdatePollRef.current = null
      }
    }
  }, [])

  if (query.loading && !form) {
    return <PageLoading />
  }

  if (query.error && !form) {
    return <ErrorAlert message={query.error} onRetry={() => void triggerRefresh()} retrying={manualRefreshing} />
  }

  if (!form) return null

  const recentLogs = notificationLogs.data?.items ?? []
  const visibleNotifications = (notifications.data ?? []).filter(
    (channel) => channel.type !== "serverchan3" && !pendingDeletedNotificationIDs.includes(channel.id),
  )
  const visibleCaptchas = (captchas.data ?? []).filter(
    (item) => !pendingDeletedCaptchaIDs.includes(item.id),
  )
  const lastSent = recentLogs[0]?.sent_at ?? null
  const recentFailed = recentLogs.filter((item) => !item.success).length
  const enabledNotificationCount = visibleNotifications.filter((channel) => channel.enabled).length
  const routedEventCount = countRoutedEventGroups(visibleNotifications)
  const backupInfo = backupStatus.data
  const activeScope = SYSTEM_SETTING_SCOPES.find((item) => item.value === systemScope)
  const isDirty = initialForm ? JSON.stringify(form) !== JSON.stringify(initialForm) : false
  const dirtyScopes: Partial<Record<SystemSettingScope, boolean>> = {}
  if (initialForm) {
    for (const item of SYSTEM_SETTING_SCOPES) {
      dirtyScopes[item.value] =
        JSON.stringify(scopeSnapshot(form, item.value)) !==
        JSON.stringify(scopeSnapshot(initialForm, item.value))
    }
  }
  const isCurrentScopeDirty = Boolean(dirtyScopes[systemScope])

  function handleDeleteNotification(channel: NotificationChannel) {
    setPendingDeletedNotificationIDs((prev) => (prev.includes(channel.id) ? prev : [...prev, channel.id]))
    const restore = () => {
      setPendingDeletedNotificationIDs((prev) => prev.filter((id) => id !== channel.id))
    }
    deferredDelete({
      label: `已删除 ${channel.name}`,
      execute: async () => { await deleteNotificationChannel(channel.id) },
      onDone: () => {
        refreshGlobal()
        void notifications.refetch().finally(restore)
      },
      onUndo: restore,
      onError: (err) => {
        restore()
        toast.error(err instanceof Error ? err.message : "删除失败")
      },
    })
  }

  async function handleTestNotification(channel: NotificationChannel) {
    setBusyNotificationID(channel.id)
    try {
      const res = await testNotificationChannel(channel.id)
      if (res.ok) {
        toast.success(`已发送测试消息到 ${channel.name}`)
      } else {
        toast.error(res.error ?? "测试失败")
      }
      void notificationLogs.refetch()
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "测试失败")
      void notificationLogs.refetch()
    } finally {
      setBusyNotificationID(null)
    }
  }

  function handleDeleteCaptcha(item: CaptchaConfig) {
    setPendingDeletedCaptchaIDs((prev) => (prev.includes(item.id) ? prev : [...prev, item.id]))
    const restore = () => {
      setPendingDeletedCaptchaIDs((prev) => prev.filter((id) => id !== item.id))
    }
    deferredDelete({
      label: `已删除 ${item.name}`,
      execute: async () => { await deleteCaptchaConfig(item.id) },
      onDone: () => {
        refreshGlobal()
        void captchas.refetch().finally(restore)
      },
      onUndo: restore,
      onError: (err) => {
        restore()
        toast.error(err instanceof Error ? err.message : "删除失败")
      },
    })
  }

  async function handleRefreshCaptchaBalance(item: CaptchaConfig) {
    setBusyCaptchaID(item.id)
    try {
      await refreshCaptchaBalance(item.id)
      toast.success(`已更新 ${item.name} 剩余额度`)
      void captchas.refetch()
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "更新失败")
      void captchas.refetch()
    } finally {
      setBusyCaptchaID(null)
    }
  }

  async function handleSave() {
    if (!form) return
    const validationErrors = validateSystemConfig(form)
    if (validationErrors.length > 0) {
      toast.error("配置未保存", {
        description: validationErrors.slice(0, 3).join("；"),
      })
      return
    }
    setSaving(true)
    try {
      const result = await saveSystemConfig(form)
      const savedSnapshot = JSON.parse(JSON.stringify(form)) as SystemConfig
      setInitialForm(savedSnapshot)
      if (result.apply_error || result.applied === false) {
        setConfigSavedPendingApply(true)
        toast.warning("配置已写入文件，但热重载未完成", {
          description: result.apply_error || "可点击「重新应用」重试",
        })
      } else {
        setConfigSavedPendingApply(false)
        toast.success(result.message || "配置已保存并立即生效")
      }
      void query.refetch()
      refreshGlobal()
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "保存失败")
    } finally {
      setSaving(false)
    }
  }

  function resetCurrentScope() {
    if (!initialForm) return
    setForm((prev) => {
      if (!prev) return prev
      switch (systemScope) {
        case "basic":
          return { ...prev, app: initialForm.app }
        case "auth":
          return { ...prev, auth: initialForm.auth }
        case "scheduler":
          return { ...prev, scheduler: initialForm.scheduler }
        case "notify-policy":
          return { ...prev, notifications: initialForm.notifications }
        case "upstream":
          return { ...prev, upstream: initialForm.upstream, accounting: initialForm.accounting }
        case "proxy":
          return { ...prev, proxy: initialForm.proxy }
        case "backup":
          return { ...prev, backup: initialForm.backup }
        default:
          return prev
      }
    })
    toast.success(`已撤销“${activeScope?.label ?? "当前"}”未保存修改`)
  }

  function updatePriorityPreset(index: number, patch: Partial<SchedulerPriorityPreset>) {
    setForm((prev) => {
      if (!prev) return prev
      const priorityPresets = priorityPresetRows(prev.scheduler.priorityPresets).map((item, idx) =>
        idx === index ? { ...item, ...patch } : item,
      )
      return {
        ...prev,
        scheduler: {
          ...prev.scheduler,
          priorityPresets,
        },
      }
    })
  }

  function addPriorityPreset() {
    setForm((prev) => {
      if (!prev) return prev
      return {
        ...prev,
        scheduler: {
          ...prev.scheduler,
          priorityPresets: [
            ...priorityPresetRows(prev.scheduler.priorityPresets),
            { label: "新档位", priority: 100 },
          ],
        },
      }
    })
  }

  function removePriorityPreset(index: number) {
    setForm((prev) => {
      if (!prev) return prev
      const priorityPresets = priorityPresetRows(prev.scheduler.priorityPresets).filter((_, idx) => idx !== index)
      return {
        ...prev,
        scheduler: {
          ...prev.scheduler,
          priorityPresets: priorityPresets.length > 0 ? priorityPresets : DEFAULT_PRIORITY_PRESETS,
        },
      }
    })
  }

  function resetPriorityPresets() {
    setForm((prev) =>
      prev
        ? {
            ...prev,
            scheduler: {
              ...prev.scheduler,
              priorityPresets: DEFAULT_PRIORITY_PRESETS,
            },
          }
        : prev,
    )
  }

  function updateCPUGuard(patch: Partial<SystemConfig["scheduler"]["cpuGuard"]>) {
    setForm((prev) =>
      prev
        ? {
            ...prev,
            scheduler: {
              ...prev.scheduler,
              cpuGuard: { ...prev.scheduler.cpuGuard, ...patch },
            },
          }
        : prev,
    )
  }

  function updateNotifications(patch: Partial<SystemNotificationsConfig>) {
    setForm((prev) =>
      prev
        ? {
            ...prev,
            notifications: { ...prev.notifications, ...patch },
          }
        : prev,
    )
  }

  function updateAdaptiveNumber(key: AdaptiveNumberKey, value: number) {
    setForm((prev) =>
      prev
        ? {
            ...prev,
            scheduler: {
              ...prev.scheduler,
              adaptive: { ...prev.scheduler.adaptive, [key]: value },
            },
          }
        : prev,
    )
  }

  async function handleApply() {
    setApplying(true)
    try {
      const result = await applySystemConfig()
      toast.success(result.message)
      setConfigSavedPendingApply(false)
      void query.refetch()
      refreshGlobal()
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "应用失败")
    } finally {
      setApplying(false)
    }
  }

  async function handleTestProxy() {
    setTestingProxy(true)
    try {
      const result = await testSystemProxy(form?.proxy ?? {})
      if (result.ok) {
        toast.success(
          `代理可用，出口 IP ${result.ip}，延迟 ${result.latency_ms}ms`,
        )
      } else {
        toast.error(result.error ?? "代理测试失败")
      }
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "代理测试失败")
    } finally {
      setTestingProxy(false)
    }
  }

  function stopSelfUpdatePolling() {
    if (selfUpdatePollRef.current != null) {
      window.clearInterval(selfUpdatePollRef.current)
      selfUpdatePollRef.current = null
    }
  }

  function startSelfUpdatePolling(targetTag: string) {
    stopSelfUpdatePolling()
    const startedAt = Date.now()
    const normalizedTarget = targetTag.replace(/^v/i, "")
    selfUpdatePollRef.current = window.setInterval(async () => {
      if (Date.now() - startedAt > 120_000) {
        stopSelfUpdatePolling()
        setSelfUpdating(false)
        toast.warning("等待容器重启超时，请刷新页面确认当前版本")
        return
      }
      try {
        const result = await checkAppVersion()
        setVersionInfo(result)
        appVersion.setData(result)
        const currentNorm = result.version.replace(/^v/i, "")
        const state = result.update_status?.state
        if (currentNorm === normalizedTarget || state === "succeeded") {
          stopSelfUpdatePolling()
          setSelfUpdating(false)
          toast.success(`已成功更新至 ${result.version.startsWith("v") ? result.version : `v${result.version}`}`)
          refreshGlobal()
          return
        }
        if (state === "failed") {
          stopSelfUpdatePolling()
          setSelfUpdating(false)
          toast.error(result.update_status?.message || "宿主机更新失败，已自动保持或回滚上一版本")
        }
      } catch {
        // Container restart briefly drops HTTP connections; keep polling.
      }
    }, 2500)
  }

  async function handleTriggerSelfUpdate() {
    const targetTag = versionInfo?.latest_version?.trim()
    if (!targetTag) return
    const ok = await confirm({
      title: `一键更新至 ${targetTag}`,
      description:
        "更新由宿主机守护按本次手动点击执行（不会在后台自动升级）：将自动执行数据库 pg_dump 备份、拉取官方镜像并重建 OPS 容器，期间页面会短暂断开约 5–15 秒，失败会自动回滚上一版本。",
      confirmLabel: `确认更新至 ${targetTag}`,
      cancelLabel: "取消",
    })
    if (!ok) return
    setSelfUpdating(true)
    try {
      const status = await triggerSystemSelfUpdate(targetTag)
      setVersionInfo((prev) => (prev ? { ...prev, update_status: status } : prev))
      toast.info(status.message || `已提交更新至 ${targetTag}，正在等待宿主机执行…`)
      startSelfUpdatePolling(targetTag)
    } catch (err) {
      setSelfUpdating(false)
      toast.error(err instanceof Error ? err.message : "提交一键更新失败")
    }
  }

  async function handleCheckVersion() {
    setCheckingVersion(true)
    try {
      const result = await checkAppVersion()
      setVersionInfo(result)
      appVersion.setData(result)
      if (result.update_error) {
        toast.error(result.update_error)
      } else if (result.update_available && result.latest_version) {
        toast.warning(`发现新版本 ${result.latest_version}`)
      } else {
        toast.success("当前已是最新版本")
      }
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "检测更新失败")
    } finally {
      setCheckingVersion(false)
    }
  }

  async function handleCreateBackup() {
    setCreatingBackup(true)
    try {
      const result = await createSystemBackup()
      backupStatus.setData(result.status)
      if (result.remote_upload?.enabled && !result.remote_upload.ok) {
        toast.warning(result.message, {
          description: result.remote_upload.error,
        })
      } else {
        toast.success(result.message)
      }
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "创建备份失败")
    } finally {
      setCreatingBackup(false)
    }
  }

  settingsActionsRef.current = {
    save: handleSave,
    apply: handleApply,
    checkVersion: handleCheckVersion,
    createBackup: handleCreateBackup,
  }

  async function handleDownloadBackup(file: SystemBackupFile) {
    setDownloadingBackup(file.name)
    try {
      const res = await fetch(withAppBase(`/api${file.download_path}`), {
        headers: getToken()
          ? {
              Authorization: `Bearer ${getToken()}`,
            }
          : undefined,
      })
      if (!res.ok) {
        throw new Error(`下载失败 HTTP ${res.status}`)
      }
      const blob = await res.blob()
      const url = window.URL.createObjectURL(blob)
      const link = document.createElement("a")
      link.href = url
      link.download = file.name
      document.body.appendChild(link)
      link.click()
      link.remove()
      window.URL.revokeObjectURL(url)
      toast.success("备份文件已开始下载")
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "下载备份失败")
    } finally {
      setDownloadingBackup(null)
    }
  }

  saveShortcutRef.current = {
    activeTab,
    isDirty,
    saving,
    applying,
    onSave: handleSave,
  }

  function scrollSettingsTop() {
    const el = document.querySelector<HTMLElement>('[data-slot="workspace-scroll"]')
    if (el && el.scrollTop > 24) {
      el.scrollTo({ top: 0, behavior: "smooth" })
    }
  }

  return (
    <section className="space-y-4">
      <PageHeader
        icon={<MonitorCog className="size-4" />}
        title="系统设置"
        onRefresh={() => void triggerRefresh()}
        refreshing={manualRefreshing || query.loading}
      />

      <div className="flex flex-col gap-4 lg:flex-row lg:items-start">
        <SystemSettingsScopeTabs
          value={systemScope}
          onChange={(nextScope) => {
            setSystemScope(nextScope)
            scrollSettingsTop()
          }}
          dirtyScopes={dirtyScopes}
          activeSection={activeTab}
          onSelectSection={(nextTab, scope) => {
            if (scope) setSystemScope(scope)
            changeSettingsTab(nextTab)
            scrollSettingsTop()
          }}
          notificationHint={`${enabledNotificationCount} 启用 · ${recentFailed} 失败`}
          captchaHint={
            visibleCaptchas.length > 0
              ? `${visibleCaptchas.length} 个 · ${formatCaptchaBalanceSummary(visibleCaptchas)}`
              : "暂未配置"
          }
          adaptiveStatusText={form.scheduler.adaptive.enabled ? form.scheduler.adaptive.mode : "已关闭"}
          configStatusText={isDirty ? "存在未保存" : configSavedPendingApply ? "待应用" : "已同步"}
          configPending={isDirty || configSavedPendingApply}
        />

        <div className="min-w-0 flex-1 space-y-4">
          {activeTab === "system" ? (
            <>
              <SettingsBasicOverviewSections
                form={form}
                setForm={setForm}
                systemScope={systemScope}
                setSystemScope={setSystemScope}
                changeSettingsTab={changeSettingsTab}
                versionInfo={versionInfo}
                checkingVersion={checkingVersion}
                selfUpdating={selfUpdating}
                handleCheckVersion={() => void handleCheckVersion()}
                handleTriggerSelfUpdate={() => void handleTriggerSelfUpdate()}
                enabledNotificationCount={enabledNotificationCount}
                recentFailed={recentFailed}
                lastSent={lastSent}
                accountingSource={accountingSource.data ?? undefined}
                captchas={visibleCaptchas}
                backupInfo={backupInfo ?? undefined}
              />

              <div className={cn("grid grid-cols-1 gap-4", systemScope !== "auth" && systemScope !== "scheduler" ? "hidden" : "")}>
                <SettingsAuthSection
                  form={form}
                  setForm={setForm}
                  systemScope={systemScope}
                  authEnvironment={authEnvironment}
                />

                <SettingsSchedulerSection
                  form={form}
                  setForm={setForm}
                  systemScope={systemScope}
                  summary={summary}
                  updateCPUGuard={updateCPUGuard}
                  updateAdaptiveNumber={updateAdaptiveNumber}
                  updatePriorityPreset={updatePriorityPreset}
                  addPriorityPreset={addPriorityPreset}
                  removePriorityPreset={removePriorityPreset}
                  resetPriorityPresets={resetPriorityPresets}
                  confirm={confirm}
                  renderStrategyPanel={renderStrategyPanel}
                />
              </div>

              <SettingsNotifyPolicySection
                form={form}
                setForm={setForm}
                systemScope={systemScope}
                updateNotifications={updateNotifications}
              />

              <SettingsBackupProxySections
                form={form}
                setForm={setForm}
                systemScope={systemScope}
                accountingSource={accountingSource}
                backupStatus={backupStatus}
                backupInfo={backupInfo}
                testingProxy={testingProxy}
                creatingBackup={creatingBackup}
                downloadingBackup={downloadingBackup}
                handleTestProxy={() => void handleTestProxy()}
                handleCreateBackup={() => void handleCreateBackup()}
                handleDownloadBackup={(file) => void handleDownloadBackup(file)}
              />

              <div
                className={cn(
                  "ops-surface flex flex-col gap-3 ops-panel-radius border bg-card px-4 py-3 sm:flex-row sm:items-center sm:justify-between",
                  isDirty || configSavedPendingApply
                    ? "sticky bottom-2 z-20 border-warning/40 shadow-md"
                    : "shadow-none",
                )}
              >
                <div className="flex min-w-0 items-center gap-2 text-xs">
                  {isDirty || configSavedPendingApply ? (
                    <CircleAlert className="size-3.5 shrink-0 text-warning" />
                  ) : (
                    <CheckCircle2 className="size-3.5 shrink-0 text-success" />
                  )}
                  <span
                    className={cn(
                      "truncate",
                      isDirty || configSavedPendingApply
                        ? "font-medium text-warning"
                        : "text-muted-foreground",
                    )}
                  >
                    {isDirty
                      ? `“${activeScope?.label ?? "当前"}”有未保存修改`
                      : configSavedPendingApply
                        ? "已写入文件，但热重载未完成，可点击“重新应用”"
                        : "已保存并生效"}
                  </span>
                </div>

                <div className="flex shrink-0 flex-wrap items-center justify-end gap-2 sm:pr-14">
                  <Button
                    type="button"
                    size="sm"
                    variant="ghost"
                    className="gap-1.5 text-xs"
                    onClick={resetCurrentScope}
                    disabled={!isCurrentScopeDirty || saving || applying}
                    title="只撤销当前分类的未保存修改"
                  >
                    <RotateCcw className="size-3.5" />
                    撤销本节
                  </Button>
                  <Button
                    size="sm"
                    variant={isDirty ? "default" : "outline"}
                    className="min-w-[6.75rem] gap-1.5"
                    onClick={() => void handleSave()}
                    disabled={saving || applying || !isDirty}
                    aria-busy={saving}
                    title="快捷键 Ctrl+S / ⌘+S（保存并立即热重载生效）"
                  >
                    {saving ? <Loader2 className="size-3.5 animate-spin" /> : <Save className="size-3.5" />}
                    {saving ? "保存并生效中..." : "保存并生效"}
                  </Button>
                  {configSavedPendingApply ? (
                    <Button
                      size="sm"
                      variant="outline"
                      className="min-w-[5.75rem] gap-1.5"
                      onClick={() => void handleApply()}
                      disabled={saving || applying}
                      aria-busy={applying}
                    >
                      {applying ? <Loader2 className="size-3.5 animate-spin" /> : <RefreshCw className="size-3.5" />}
                      {applying ? "应用中..." : "重新应用"}
                    </Button>
                  ) : null}
                </div>
              </div>
            </>
          ) : activeTab === "notifications" ? (
            <SettingsNotificationsTab
              notificationScope={notificationScope}
              changeNotificationScope={changeNotificationScope}
              enabledNotificationCount={enabledNotificationCount}
              visibleNotifications={visibleNotifications}
              routedEventCount={routedEventCount}
              lastSent={lastSent ?? undefined}
              recentFailed={recentFailed}
              loading={notifications.loading}
              busyNotificationID={busyNotificationID}
              onOpenSubscriptions={(channel) => {
                setNotificationDialogMode("subscriptions")
                setEditingNotification(channel)
                setNotificationOpen(true)
              }}
              onOpenNewDelivery={() => {
                setNotificationDialogMode("delivery")
                setEditingNotification(null)
                setNotificationOpen(true)
              }}
              onTestNotification={(channel) => void handleTestNotification(channel)}
              onEditDelivery={(channel) => {
                setNotificationDialogMode("delivery")
                setEditingNotification(channel)
                setNotificationOpen(true)
              }}
              onDeleteNotification={(channel) => handleDeleteNotification(channel)}
            />
          ) : activeTab === "proxy-pools" ? (
            renderProxyPools?.()
          ) : (
            <SettingsCaptchaTab
              items={visibleCaptchas}
              loading={captchas.loading}
              busyCaptchaID={busyCaptchaID}
              onCreate={() => {
                setEditingCaptcha(null)
                setCaptchaOpen(true)
              }}
              onEdit={(item) => {
                setEditingCaptcha(item)
                setCaptchaOpen(true)
              }}
              onRefreshBalance={(item) => void handleRefreshCaptchaBalance(item)}
              onDelete={(item) => handleDeleteCaptcha(item)}
            />
          )}
        </div>
      </div>

      {notificationDialogMounted ? (
        <Suspense fallback={null}>
          <NotificationFormDialog
            open={notificationOpen}
            onOpenChange={(open) => {
              setNotificationOpen(open)
              if (!open) setEditingNotification(null)
            }}
            channel={editingNotification}
            mode={notificationDialogMode}
          />
        </Suspense>
      ) : null}

      {captchaDialogMounted ? (
        <Suspense fallback={null}>
          <CaptchaFormDialog
            open={captchaOpen}
            onOpenChange={(open) => {
              setCaptchaOpen(open)
              if (!open) setEditingCaptcha(null)
            }}
            config={editingCaptcha}
          />
        </Suspense>
      ) : null}

      {confirmDialog}
    </section>
  )
}
