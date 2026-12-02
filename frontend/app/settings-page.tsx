import { Suspense, lazy, useEffect, useState } from "react";
import { useSearchParams } from "react-router-dom";
import { toast } from "sonner";
import {
  Archive,
  Bell,
  CheckCircle2,
  CircleAlert,
  Clock3,
  Database,
  Download,
  MonitorCog,
  Network,
  Plus,
  RefreshCw,
  RotateCcw,
  Server,
  ShieldCheck,
  Trash2,
} from "lucide-react";
import { Button } from "@/components/ui/button";
import { Badge } from "@/components/ui/badge";
import { Input } from "@/components/ui/input";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { useConfirm } from "@/components/ui/confirm-dialog";
import { apiFetch, getToken } from "@/lib/api";

const CaptchaFormDialog = lazy(() =>
  import("@/components/monitor/captcha-form-dialog").then((m) => ({
    default: m.CaptchaFormDialog,
  })),
);
const NotificationFormDialog = lazy(() =>
  import("@/components/monitor/notification-form-dialog").then((m) => ({
    default: m.NotificationFormDialog,
  })),
);
import { withAppBase } from "@/lib/base-path";
import { useTriggerRefresh } from "@/lib/refresh-context";
import type {
  AppVersion,
  ApplyConfigResult,
  CaptchaConfig,
  NotificationChannel,
  SchedulerPriorityPreset,
  SystemAdaptiveDispatchConfig,
  SystemBackupCreateResult,
  SystemBackupFile,
  SystemConfig,
  SystemNotificationsConfig,
} from "@/lib/api-types";
import { decimal, money, relativeTime } from "@/lib/format";
import {
  useCaptchaConfigs,
  useDashboardSummary,
  useNotificationLogs,
  useNotificationChannels,
  useAppVersion,
  useAccountingSourceStatus,
  useSystemBackupStatus,
  useSystemConfig,
} from "@/lib/queries";
import { cn } from "@/lib/utils";
import {
  ADAPTIVE_SETTING_GROUPS,
  compactPath,
  countRoutedEventGroups,
  DEFAULT_PRIORITY_PRESETS,
  EmptyLine,
  formatBytes,
  formatCaptchaBalanceSummary,
  NOTIFICATION_EVENT_GROUPS,
  num,
  previewBackupObjectPath,
  priorityPresetRows,
  scopeSnapshot,
  SYSTEM_SETTING_SCOPES,
  validateSystemConfig,
  type AdaptiveNumberKey,
  type ProxyTestResult,
  type SystemSettingScope,
} from "@/features/settings/shared";
import {
  CompactNumberField,
  Field,
  InlineSwitch,
  NoteBox,
  SectionCard,
  SystemSettingsScopeTabs,
} from "@/features/settings/primitives";
import { SettingsNotificationsTab } from "@/features/settings/notifications-tab";
import { SettingsCaptchaTab } from "@/features/settings/captcha-tab";

import { SettingsSchedulerSection } from "@/features/settings/scheduler-adaptive-section";
import { SettingsBackupProxySections } from "@/features/settings/backup-proxy-sections";

type SettingsTopTab = "system" | "notifications" | "captcha";
export default function SettingsPage() {
  const [searchParams, setSearchParams] = useSearchParams();
  const rawTabParam = searchParams.get("tab");
  const requestedTab: SettingsTopTab =
    rawTabParam === "notifications"
      ? "notifications"
      : rawTabParam === "captcha"
        ? "captcha"
        : "system";
  const requestedNotificationScope = searchParams.get("scope") === "delivery" ? "delivery" : "routes";
  const [activeTab, setActiveTab] = useState<SettingsTopTab>(requestedTab);
  const query = useSystemConfig();
  const authEnvironment = query.data?.auth_environment ?? {};
  const notifications = useNotificationChannels();
  const captchas = useCaptchaConfigs(activeTab !== "notifications");
  const summary = useDashboardSummary(activeTab === "system");
  const notificationLogs = useNotificationLogs(1, 10, activeTab !== "captcha");
  const appVersion = useAppVersion();
  const accountingSource = useAccountingSourceStatus();
  const backupStatus = useSystemBackupStatus(activeTab === "system");
  const refresh = useTriggerRefresh();
  const { confirm, dialog: confirmDialog } = useConfirm();
  const [form, setForm] = useState<SystemConfig | null>(null);
  const [initialForm, setInitialForm] = useState<SystemConfig | null>(null);
  const [saving, setSaving] = useState(false);
  const [applying, setApplying] = useState(false);
  const [configSavedPendingApply, setConfigSavedPendingApply] = useState(false);
  const [testingProxy, setTestingProxy] = useState(false);
  const [checkingVersion, setCheckingVersion] = useState(false);
  const [creatingBackup, setCreatingBackup] = useState(false);
  const [downloadingBackup, setDownloadingBackup] = useState<string | null>(
    null,
  );
  const [editingNotification, setEditingNotification] =
    useState<NotificationChannel | null>(null);
  const [notificationOpen, setNotificationOpen] = useState(false);
  const [notificationDialogMounted, setNotificationDialogMounted] = useState(false);
  const [editingCaptcha, setEditingCaptcha] = useState<CaptchaConfig | null>(
    null,
  );
  const [captchaOpen, setCaptchaOpen] = useState(false);
  const [captchaDialogMounted, setCaptchaDialogMounted] = useState(false);
  const [busyNotificationID, setBusyNotificationID] = useState<number | null>(
    null,
  );
  const [busyCaptchaID, setBusyCaptchaID] = useState<number | null>(null);
  const [systemScope, setSystemScope] = useState<SystemSettingScope>("basic");
  const [notificationScope, setNotificationScope] = useState(requestedNotificationScope);
  const [notificationDialogMode, setNotificationDialogMode] =
    useState<"delivery" | "subscriptions">("delivery");
  const [versionInfo, setVersionInfo] = useState<AppVersion | null>(null);

  useEffect(() => {
    if (query.data?.config) {
      setForm(query.data.config);
      setInitialForm(query.data.config);
    }
  }, [query.data]);

  useEffect(() => {
    if (appVersion.data) {
      setVersionInfo(appVersion.data);
    }
  }, [appVersion.data]);

  useEffect(() => {
    setActiveTab(requestedTab);
    if (requestedTab === "notifications") {
      setNotificationScope(requestedNotificationScope);
    }
  }, [requestedNotificationScope, requestedTab]);

  useEffect(() => {
    if (notificationOpen) setNotificationDialogMounted(true);
  }, [notificationOpen]);

  useEffect(() => {
    if (captchaOpen) setCaptchaDialogMounted(true);
  }, [captchaOpen]);

  function changeSettingsTab(value: string) {
    const nextTab: SettingsTopTab =
      value === "notifications"
        ? "notifications"
        : value === "captcha"
          ? "captcha"
          : "system";
    setActiveTab(nextTab);
    if (nextTab === "notifications") {
      setSearchParams({ tab: "notifications", scope: notificationScope });
    } else if (nextTab === "captcha") {
      setSearchParams({ tab: "captcha" });
    } else {
      setSearchParams({});
    }
  }

  function changeNotificationScope(value: string) {
    const nextScope = value === "delivery" ? "delivery" : "routes";
    setNotificationScope(nextScope);
    setSearchParams({ tab: "notifications", scope: nextScope });
  }

  if (query.loading && !form) {
    return (
      <section className="text-sm text-muted-foreground">加载配置中...</section>
    );
  }

  if (query.error && !form) {
    return (
      <section className="text-sm text-destructive">{query.error}</section>
    );
  }

  if (!form) return null;

  const recentLogs = notificationLogs.data?.items ?? [];
  const visibleNotifications = (notifications.data ?? []).filter((channel) => channel.type !== "serverchan3");
  const lastSent = recentLogs[0]?.sent_at ?? null;
  const recentFailed = recentLogs.filter((item) => !item.success).length;
  const enabledNotificationCount = visibleNotifications.filter((channel) => channel.enabled).length;
  const routedEventCount = countRoutedEventGroups(visibleNotifications);
  const backupInfo = backupStatus.data;
  const activeScope = SYSTEM_SETTING_SCOPES.find((item) => item.value === systemScope);
  const isDirty = initialForm ? JSON.stringify(form) !== JSON.stringify(initialForm) : false;
  const dirtyScopes: Partial<Record<SystemSettingScope, boolean>> = {};
  if (initialForm) {
    for (const item of SYSTEM_SETTING_SCOPES) {
      dirtyScopes[item.value] =
        JSON.stringify(scopeSnapshot(form, item.value)) !==
        JSON.stringify(scopeSnapshot(initialForm, item.value));
    }
  }
  const isCurrentScopeDirty = Boolean(dirtyScopes[systemScope]);

  async function handleDeleteNotification(channel: NotificationChannel) {
    const ok = await confirm({
      title: `删除通知渠道 ${channel.name}？`,
      description: "删除后该渠道将不再接收系统通知。",
      confirmLabel: "删除",
      destructive: true,
    });
    if (!ok) return;
    setBusyNotificationID(channel.id);
    try {
      await apiFetch(`/notifications/channels/${channel.id}`, {
        method: "DELETE",
      });
      toast.success(`已删除 ${channel.name}`);
      refresh();
      notifications.refetch();
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "删除失败");
    } finally {
      setBusyNotificationID(null);
    }
  }

  async function handleTestNotification(channel: NotificationChannel) {
    setBusyNotificationID(channel.id);
    try {
      const res = await apiFetch<{ ok: boolean; error?: string }>(
        `/notifications/channels/${channel.id}/test`,
        {
          method: "POST",
        },
      );
      if (res.ok) {
        toast.success(`已发送测试消息到 ${channel.name}`);
      } else {
        toast.error(res.error ?? "测试失败");
      }
      refresh();
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "测试失败");
    } finally {
      setBusyNotificationID(null);
    }
  }

  async function handleDeleteCaptcha(item: CaptchaConfig) {
    const ok = await confirm({
      title: `删除验证码服务 ${item.name}？`,
      description: "删除后引用此服务的渠道需要重新指定验证码服务。",
      confirmLabel: "删除",
      destructive: true,
    });
    if (!ok) return;
    setBusyCaptchaID(item.id);
    try {
      await apiFetch(`/captcha-configs/${item.id}`, { method: "DELETE" });
      toast.success(`已删除 ${item.name}`);
      refresh();
      captchas.refetch();
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "删除失败");
    } finally {
      setBusyCaptchaID(null);
    }
  }

  async function handleRefreshCaptchaBalance(item: CaptchaConfig) {
    setBusyCaptchaID(item.id);
    try {
      await apiFetch(`/captcha-configs/${item.id}/refresh-balance`, {
        method: "POST",
      });
      toast.success(`已更新 ${item.name} 剩余额度`);
      refresh();
      captchas.refetch();
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "更新失败");
      refresh();
      captchas.refetch();
    } finally {
      setBusyCaptchaID(null);
    }
  }

  async function handleSave() {
    const validationErrors = validateSystemConfig(form);
    if (validationErrors.length > 0) {
      toast.error("配置未保存", {
        description: validationErrors.slice(0, 3).join("；"),
      });
      return;
    }
    setSaving(true);
    try {
      await apiFetch("/settings/config", {
        method: "PUT",
        body: JSON.stringify(form),
      });
      toast.success("已写入配置文件");
      setConfigSavedPendingApply(true);
      query.refetch();
      refresh();
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "保存失败");
    } finally {
      setSaving(false);
    }
  }

  function resetCurrentScope() {
    if (!initialForm) return;
    setForm((prev) => {
      if (!prev) return prev;
      switch (systemScope) {
        case "basic":
          return { ...prev, app: initialForm.app };
        case "auth":
          return { ...prev, auth: initialForm.auth };
        case "scheduler":
          return { ...prev, scheduler: initialForm.scheduler };
        case "notify-policy":
          return { ...prev, notifications: initialForm.notifications };
        case "upstream":
          return { ...prev, upstream: initialForm.upstream, accounting: initialForm.accounting };
        case "proxy":
          return { ...prev, proxy: initialForm.proxy };
        case "backup":
          return { ...prev, backup: initialForm.backup };
        default:
          return prev;
      }
    });
    toast.success(`已撤销“${activeScope?.label ?? "当前"}”未保存修改`);
  }

  function updatePriorityPreset(index: number, patch: Partial<SchedulerPriorityPreset>) {
    setForm((prev) => {
      if (!prev) return prev;
      const priorityPresets = priorityPresetRows(prev.scheduler.priorityPresets).map((item, idx) =>
        idx === index ? { ...item, ...patch } : item,
      );
      return {
        ...prev,
        scheduler: {
          ...prev.scheduler,
          priorityPresets,
        },
      };
    });
  }

  function addPriorityPreset() {
    setForm((prev) => {
      if (!prev) return prev;
      return {
        ...prev,
        scheduler: {
          ...prev.scheduler,
          priorityPresets: [
            ...priorityPresetRows(prev.scheduler.priorityPresets),
            { label: "新档位", priority: 100 },
          ],
        },
      };
    });
  }

  function removePriorityPreset(index: number) {
    setForm((prev) => {
      if (!prev) return prev;
      const priorityPresets = priorityPresetRows(prev.scheduler.priorityPresets).filter((_, idx) => idx !== index);
      return {
        ...prev,
        scheduler: {
          ...prev.scheduler,
          priorityPresets: priorityPresets.length > 0 ? priorityPresets : DEFAULT_PRIORITY_PRESETS,
        },
      };
    });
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
    );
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
    );
  }

  function updateNotifications(patch: Partial<SystemNotificationsConfig>) {
    setForm((prev) =>
      prev
        ? {
            ...prev,
            notifications: { ...prev.notifications, ...patch },
          }
        : prev,
    );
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
    );
  }

  async function handleApply() {
    setApplying(true);
    try {
      const result = await apiFetch<ApplyConfigResult>("/settings/apply", {
        method: "POST",
      });
      toast.success(result.message);
      setConfigSavedPendingApply(false);
      query.refetch();
      refresh();
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "应用失败");
    } finally {
      setApplying(false);
    }
  }

  async function handleTestProxy() {
    setTestingProxy(true);
    try {
      const result = await apiFetch<ProxyTestResult>("/settings/proxy/test", {
        method: "POST",
        body: JSON.stringify(form?.proxy ?? {}),
      });
      if (result.ok) {
        toast.success(
          `代理可用，出口 IP ${result.ip}，延迟 ${result.latency_ms}ms`,
        );
      } else {
        toast.error(result.error ?? "代理测试失败");
      }
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "代理测试失败");
    } finally {
      setTestingProxy(false);
    }
  }

  async function handleCheckVersion() {
    setCheckingVersion(true);
    try {
      const result = await apiFetch<AppVersion>("/version?force=1");
      setVersionInfo(result);
      appVersion.setData(result);
      if (result.update_error) {
        toast.error(result.update_error);
      } else if (result.update_available && result.latest_version) {
        toast.warning(`发现新版本 ${result.latest_version}`);
      } else {
        toast.success("当前已是最新版本");
      }
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "检测更新失败");
    } finally {
      setCheckingVersion(false);
    }
  }

  async function handleCreateBackup() {
    setCreatingBackup(true);
    try {
      const result = await apiFetch<SystemBackupCreateResult>(
        "/settings/backup/create",
        { method: "POST" },
      );
      backupStatus.setData(result.status);
      if (result.remote_upload?.enabled && !result.remote_upload.ok) {
        toast.warning(result.message, {
          description: result.remote_upload.error,
        });
      } else {
        toast.success(result.message);
      }
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "创建备份失败");
    } finally {
      setCreatingBackup(false);
    }
  }

  async function handleDownloadBackup(file: SystemBackupFile) {
    setDownloadingBackup(file.name);
    try {
      const res = await fetch(withAppBase(`/api${file.download_path}`), {
        headers: getToken()
          ? {
              Authorization: `Bearer ${getToken()}`,
            }
          : undefined,
      });
      if (!res.ok) {
        throw new Error(`下载失败 HTTP ${res.status}`);
      }
      const blob = await res.blob();
      const url = window.URL.createObjectURL(blob);
      const link = document.createElement("a");
      link.href = url;
      link.download = file.name;
      document.body.appendChild(link);
      link.click();
      link.remove();
      window.URL.revokeObjectURL(url);
      toast.success("备份文件已开始下载");
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "下载备份失败");
    } finally {
      setDownloadingBackup(null);
    }
  }

  return (
    <section className="space-y-4">
      <div className="flex flex-col gap-4">
        <SystemSettingsScopeTabs
          value={systemScope}
          onChange={setSystemScope}
          dirtyScopes={dirtyScopes}
          activeSection={activeTab}
          onSelectSection={(nextTab, scope) => {
            if (scope) setSystemScope(scope);
            changeSettingsTab(nextTab);
          }}
          notificationHint={`${enabledNotificationCount} 启用 · ${recentFailed} 失败`}
          captchaHint={
            (captchas.data?.length ?? 0) > 0
              ? `${captchas.data?.length ?? 0} 个 · ${formatCaptchaBalanceSummary(captchas.data ?? [])}`
              : "暂未配置"
          }
          adaptiveStatusText={form.scheduler.adaptive.enabled ? form.scheduler.adaptive.mode : "已关闭"}
          configStatusText={isDirty ? "存在未保存" : configSavedPendingApply ? "待应用" : "已同步"}
          configPending={isDirty || configSavedPendingApply}
        />

        <div className="min-w-0 flex-1 space-y-4">
          {activeTab === "system" ? (
            <>
              <SectionCard
                icon={<MonitorCog className="size-4 text-violet-600" />}
                title="应用信息"
                description="控制页面标题和通知标题前缀。"
                className={systemScope !== "basic" ? "hidden" : undefined}
              >
                <div className="mb-4 flex flex-wrap items-center gap-2 text-xs">
                  <Badge variant="outline" className="border-border bg-background">
                    当前版本 {versionInfo?.version || "加载中"}
                  </Badge>
                  {versionInfo?.author ? (
                    <Badge variant="outline" className="border-border bg-background font-mono">
                      作者 {versionInfo.author}
                    </Badge>
                  ) : null}
                  {versionInfo?.update_error ? (
                    <Badge
                      variant="outline"
                      className="border-transparent bg-warning/10 text-warning"
                      title={versionInfo.update_error}
                    >
                      检测失败
                    </Badge>
                  ) : versionInfo?.latest_version ? (
                    <Badge
                      variant="outline"
                      className={cn(
                        "border-transparent",
                        versionInfo.update_available
                          ? "bg-amber-50 text-amber-700"
                          : "bg-emerald-50 text-emerald-700",
                      )}
                    >
                      {versionInfo.update_available
                        ? `可更新 ${versionInfo.latest_version}`
                        : "已是最新"}
                    </Badge>
                  ) : null}
                  <Button
                    size="sm"
                    variant="outline"
                    className="h-7 border-border bg-background px-2 text-xs"
                    onClick={handleCheckVersion}
                    disabled={checkingVersion}
                  >
                    <RefreshCw
                      className={cn(
                        "size-3.5",
                        checkingVersion ? "animate-spin" : "",
                      )}
                    />
                    {checkingVersion ? "检测中..." : "检测更新"}
                  </Button>
                </div>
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
                      placeholder="https://github.com/margetrp-hub/ohlao-ops"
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
                      placeholder="https://api.github.com/repos/margetrp-hub/ohlao-ops/releases/latest"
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
              </SectionCard>

              {systemScope === "basic" ? (
                <SectionCard
                  icon={<Server className="size-4 text-brand" />}
                  title="系统运行概览与快捷直达"
                  description="汇总展示安全鉴权、调度引擎、通知出口、打码余额、主站数据源与数据备份当前状态；点击任意卡片可直达对应配置。"
                >
                  <div className="grid gap-3 sm:grid-cols-2 xl:grid-cols-3">
                    <button
                      type="button"
                      onClick={() => setSystemScope("auth")}
                      className="group flex flex-col justify-between gap-2 rounded-xl border border-border/75 bg-background/60 p-3.5 text-left transition-all hover:border-brand/45 hover:bg-background/90"
                    >
                      <div className="flex items-center justify-between gap-2">
                        <span className="inline-flex items-center gap-1.5 text-xs font-semibold text-foreground">
                          <ShieldCheck className="size-3.5 text-emerald-600" />
                          登录鉴权与会话
                        </span>
                        <Badge
                          variant="outline"
                          className={form.auth.enabled ? "border-success/35 bg-success/10 text-success" : "border-warning/35 bg-warning/10 text-warning"}
                        >
                          {form.auth.enabled ? "已开启" : "未开启"}
                        </Badge>
                      </div>
                      <p className="font-mono text-xs text-muted-foreground">
                        管理员 {form.auth.username || "未设置"} · 有效期 {form.auth.sessionTTLHours}h
                      </p>
                    </button>

                    <button
                      type="button"
                      onClick={() => setSystemScope("scheduler")}
                      className="group flex flex-col justify-between gap-2 rounded-xl border border-border/75 bg-background/60 p-3.5 text-left transition-all hover:border-brand/45 hover:bg-background/90"
                    >
                      <div className="flex items-center justify-between gap-2">
                        <span className="inline-flex items-center gap-1.5 text-xs font-semibold text-foreground">
                          <Clock3 className="size-3.5 text-brand" />
                          动态调度与采集
                        </span>
                        <Badge variant="outline" className="font-mono text-[11px]">
                          {form.scheduler.adaptive.enabled ? form.scheduler.adaptive.mode : "已关闭"}
                        </Badge>
                      </div>
                      <p className="font-mono text-xs text-muted-foreground">
                        并发 {form.scheduler.concurrency} · 用量留存 {form.scheduler.retention?.usageRecordsDays ?? 7} 天
                      </p>
                    </button>

                    <button
                      type="button"
                      onClick={() => changeSettingsTab("notifications")}
                      className="group flex flex-col justify-between gap-2 rounded-xl border border-border/75 bg-background/60 p-3.5 text-left transition-all hover:border-brand/45 hover:bg-background/90"
                    >
                      <div className="flex items-center justify-between gap-2">
                        <span className="inline-flex items-center gap-1.5 text-xs font-semibold text-foreground">
                          <Bell className="size-3.5 text-amber-500" />
                          多渠道通知出口
                        </span>
                        <Badge
                          variant="outline"
                          className={recentFailed > 0 ? "border-warning/35 bg-warning/10 text-warning" : "border-success/35 bg-success/10 text-success"}
                        >
                          {enabledNotificationCount} 启用 · {recentFailed} 失败
                        </Badge>
                      </div>
                      <p className="text-xs text-muted-foreground">
                        最近投递：{lastSent ? relativeTime(lastSent) : "暂无投递记录"}
                      </p>
                    </button>

                    <button
                      type="button"
                      onClick={() => setSystemScope("upstream")}
                      className="group flex flex-col justify-between gap-2 rounded-xl border border-border/75 bg-background/60 p-3.5 text-left transition-all hover:border-brand/45 hover:bg-background/90"
                    >
                      <div className="flex items-center justify-between gap-2">
                        <span className="inline-flex items-center gap-1.5 text-xs font-semibold text-foreground">
                          <Database className="size-3.5 text-indigo-500" />
                          Sub2API 账务数据源
                        </span>
                        <Badge
                          variant="outline"
                          className={accountingSource.data?.connected ? "border-success/35 bg-success/10 text-success" : "border-warning/35 bg-warning/10 text-warning"}
                        >
                          {accountingSource.data?.connected ? "已连接" : "未连接"}
                        </Badge>
                      </div>
                      <p className="truncate font-mono text-xs text-muted-foreground">
                        {accountingSource.data?.host ? `${accountingSource.data.host}:${accountingSource.data.port}` : "待配置主库连接"}
                      </p>
                    </button>

                    <button
                      type="button"
                      onClick={() => changeSettingsTab("captcha")}
                      className="group flex flex-col justify-between gap-2 rounded-xl border border-border/75 bg-background/60 p-3.5 text-left transition-all hover:border-brand/45 hover:bg-background/90"
                    >
                      <div className="flex items-center justify-between gap-2">
                        <span className="inline-flex items-center gap-1.5 text-xs font-semibold text-foreground">
                          <Network className="size-3.5 text-sky-500" />
                          验证码与代理池
                        </span>
                        <Badge variant="outline" className="text-[11px]">
                          {(captchas.data?.length ?? 0)} 个打码服务
                        </Badge>
                      </div>
                      <p className="truncate text-xs text-muted-foreground">
                        {(captchas.data?.length ?? 0) > 0
                          ? `余额概览：${formatCaptchaBalanceSummary(captchas.data ?? [])}`
                          : "可配置打码平台与全局出口代理"}
                      </p>
                    </button>

                    <button
                      type="button"
                      onClick={() => setSystemScope("backup")}
                      className="group flex flex-col justify-between gap-2 rounded-xl border border-border/75 bg-background/60 p-3.5 text-left transition-all hover:border-brand/45 hover:bg-background/90"
                    >
                      <div className="flex items-center justify-between gap-2">
                        <span className="inline-flex items-center gap-1.5 text-xs font-semibold text-foreground">
                          <Archive className="size-3.5 text-teal-600" />
                          OPS 数据备份
                        </span>
                        <Badge variant="outline" className="font-mono text-[11px]">
                          {backupInfo?.database_driver ? backupInfo.database_driver.toUpperCase() : "DB"} · {backupInfo?.backups?.length ?? 0} 份
                        </Badge>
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

              <div className={cn("grid grid-cols-1 gap-4", systemScope !== "auth" && systemScope !== "scheduler" ? "hidden" : "")}>
            <SectionCard
              icon={<ShieldCheck className="size-4 text-emerald-600" />}
              title="登录鉴权"
              description="控制后台是否需要登录，以及登录令牌的签发方式。"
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
                  : "内置登录鉴权当前关闭；仅适合 127.0.0.1、内网或已有 Nginx/Basic Auth 保护的入口，不能直接暴露公网。"}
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
                    placeholder={authEnvironment.password ? "已由环境配置" : undefined}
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
                    placeholder={authEnvironment.tokenSecret ? "已由环境配置" : undefined}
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
              </div>
            </SectionCard>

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
            />
          </div>

          <SectionCard
            icon={<Bell className="size-4 text-amber-600" />}
            title="通知策略"
            description="这些项决定系统怎么合并、过滤和重试通知。"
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
              <div className="col-span-full grid gap-3 border-t border-border/60 pt-4 md:grid-cols-3">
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
                <InlineSwitch
                  id="active-group-balance-alert"
                  label="在用分组额度提醒"
                  description="只检查状态为 active 的 Sub2API 订阅分组。"
                  checked={form.notifications.activeGroupBalanceRiskEnabled}
                  onCheckedChange={(activeGroupBalanceRiskEnabled) => updateNotifications({ activeGroupBalanceRiskEnabled })}
                />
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
                  三类资金提醒还需在消息订阅中分别勾选。预计耗尽小时数设为 0 时不限制耗尽时间；调度 Key 错误率设为 0 时关闭对应预警。
                </p>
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
            handleTestProxy={handleTestProxy}
            handleCreateBackup={handleCreateBackup}
            handleDownloadBackup={handleDownloadBackup}
          />

          <div className="ops-surface flex flex-col gap-3 rounded-[var(--ui-panel-radius)] border px-4 py-3 sm:flex-row sm:items-center sm:justify-between">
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
                  ? `“${activeScope?.label ?? "当前"}”存在未保存修改（${isCurrentScopeDirty ? "本节可撤销" : "位于其他分类"}）。`
                  : configSavedPendingApply
                    ? "配置已写入文件，点击“应用”让运行时策略立即更新。"
                    : "配置已与文件同步；保存写入文件，应用让运行时策略立即生效。"}
              </span>
            </div>

            <div className="flex shrink-0 flex-wrap items-center justify-end gap-2">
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
              <Button size="sm" onClick={handleSave} disabled={saving || applying || !isDirty}>
                {saving ? "保存中..." : "保存"}
              </Button>
              <Button
                size="sm"
                variant="outline"
                onClick={handleApply}
                disabled={saving || applying}
              >
                {applying ? "应用中..." : "应用"}
              </Button>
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
          lastSent={lastSent}
          recentFailed={recentFailed}
          loading={notifications.loading}
          busyNotificationID={busyNotificationID}
          onOpenSubscriptions={(channel) => {
            setNotificationDialogMode("subscriptions");
            setEditingNotification(channel);
            setNotificationOpen(true);
          }}
          onOpenNewDelivery={() => {
            setNotificationDialogMode("delivery");
            setEditingNotification(null);
            setNotificationOpen(true);
          }}
          onTestNotification={handleTestNotification}
          onEditDelivery={(channel) => {
            setNotificationDialogMode("delivery");
            setEditingNotification(channel);
            setNotificationOpen(true);
          }}
          onDeleteNotification={handleDeleteNotification}
        />
          ) : (
        <SettingsCaptchaTab
          items={captchas.data ?? []}
          loading={captchas.loading}
          busyCaptchaID={busyCaptchaID}
          onCreate={() => {
            setEditingCaptcha(null);
            setCaptchaOpen(true);
          }}
          onEdit={(item) => {
            setEditingCaptcha(item);
            setCaptchaOpen(true);
          }}
          onRefreshBalance={handleRefreshCaptchaBalance}
          onDelete={handleDeleteCaptcha}
        />
          )}
        </div>
      </div>

      {notificationDialogMounted ? (
        <Suspense fallback={null}>
          <NotificationFormDialog
            open={notificationOpen}
            onOpenChange={(open) => {
              setNotificationOpen(open);
              if (!open) setEditingNotification(null);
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
              setCaptchaOpen(open);
              if (!open) setEditingCaptcha(null);
            }}
            config={editingCaptcha}
          />
        </Suspense>
      ) : null}

      {confirmDialog}
    </section>
  );
}
