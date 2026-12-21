import { useState, type Dispatch, type SetStateAction } from "react";
import { Archive, Copy, Database, Download, Network, Plus, RefreshCw, Server, ShieldCheck, UserX, X } from "lucide-react";
import { toast } from "sonner";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { apiFetch } from "@/lib/api";
import type {
  AccountingSourcePreflightReport,
  SystemBackupFile,
  SystemBackupStatus,
  SystemConfig,
} from "@/lib/api-types";
import { relativeTime } from "@/lib/format";
import { openMainInstanceConfigDialog, useOptionalAddOwnedSite } from "@/lib/add-owned-site-context";
import { useOptionalOpsWorkspace } from "@/lib/ops-workspace-context";
import { useSystemCapabilities, type AccountingSourceStatus, type QueryState } from "@/lib/queries";
import { cn } from "@/lib/utils";
import {
  compactPath,
  EmptyLine,
  formatBytes,
  num,
  previewBackupObjectPath,
  type SystemSettingScope,
} from "@/features/settings/shared";
import {
  EmptyPanel,
  Field,
  InlineSwitch,
  MiniMetric,
  NoteBox,
  SectionCard,
  StatusBox,
} from "@/features/settings/primitives";

export interface SettingsBackupProxySectionsProps {
  form: SystemConfig;
  setForm: Dispatch<SetStateAction<SystemConfig | null>>;
  systemScope: SystemSettingScope;
  accountingSource: QueryState<AccountingSourceStatus>;
  backupStatus: QueryState<SystemBackupStatus>;
  backupInfo: SystemBackupStatus | null | undefined;
  testingProxy: boolean;
  creatingBackup: boolean;
  downloadingBackup: string | null;
  handleTestProxy: () => void;
  handleCreateBackup: () => void;
  handleDownloadBackup: (file: SystemBackupFile) => void;
}

export function SettingsBackupProxySections({
  form,
  setForm,
  systemScope,
  accountingSource,
  backupStatus,
  backupInfo,
  testingProxy,
  creatingBackup,
  downloadingBackup,
  handleTestProxy,
  handleCreateBackup,
  handleDownloadBackup,
}: SettingsBackupProxySectionsProps) {
  const [internalEmailDraft, setInternalEmailDraft] = useState("");
  const [internalEmailError, setInternalEmailError] = useState<string | null>(null);
  const [preflightBusy, setPreflightBusy] = useState(false);
  const [preflight, setPreflight] = useState<AccountingSourcePreflightReport | null>(null);
  const [preflightError, setPreflightError] = useState<string | null>(null);
  const internalEmails = form.accounting.internalUserEmails ?? [];
  const capabilities = useSystemCapabilities();
  const workspace = useOptionalOpsWorkspace();
  const addOwnedSite = useOptionalAddOwnedSite();
  const sub2Active = Boolean(capabilities.data?.sub2api_configured || capabilities.data?.sub2api_connected || accountingSource.data?.connected);
  const newapiInstances = (workspace?.instances ?? []).filter((item) => item.kind === "newapi");

  async function handleRunDBPreflight() {
    setPreflightBusy(true);
    setPreflightError(null);
    try {
      const report = await apiFetch<AccountingSourcePreflightReport>("/settings/accounting-source/preflight");
      setPreflight(report);
      if (report.ok) {
        toast.success(`只读权限自检通过（已核验 ${report.checked_tables} 张表）`);
      } else {
        toast.warning(`发现 ${report.issues.length} 项表/列只读权限或结构差异`);
      }
    } catch (e) {
      setPreflightError((e as Error).message || "只读权限自检失败");
    } finally {
      setPreflightBusy(false);
    }
  }

  function handleAddInternalEmails() {
    const tokens = internalEmailDraft
      .split(/[\s,;]+/)
      .map((item) => item.trim().toLowerCase())
      .filter(Boolean);
    if (tokens.length === 0) {
      setInternalEmailError("请输入至少一个需要屏蔽的管理员或测试账号邮箱。");
      return;
    }
    const invalid = tokens.filter((item) => !/^[^\s@]+@[^\s@]+\.[^\s@]+$/.test(item));
    if (invalid.length > 0) {
      setInternalEmailError(`邮箱格式无效：${invalid.join("、")}`);
      return;
    }
    setForm((prev) => {
      if (!prev) return prev;
      const existing = prev.accounting.internalUserEmails ?? [];
      const merged = Array.from(new Set([...existing.map((e) => e.trim().toLowerCase()), ...tokens]));
      return {
        ...prev,
        accounting: {
          ...prev.accounting,
          internalUserEmails: merged,
          internalUserEmailsConfigured: true,
        },
      };
    });
    setInternalEmailDraft("");
    setInternalEmailError(null);
  }

  function handleRemoveInternalEmail(targetEmail: string) {
    setForm((prev) => {
      if (!prev) return prev;
      const next = (prev.accounting.internalUserEmails ?? []).filter((item) => item !== targetEmail);
      return {
        ...prev,
        accounting: {
          ...prev.accounting,
          internalUserEmails: next,
          internalUserEmailsConfigured: true,
        },
      };
    });
    toast.success(`已移出内部屏蔽邮箱 ${targetEmail}`, {
      duration: 5000,
      action: {
        label: "撤销",
        onClick: () => {
          setForm((prev) => {
            if (!prev) return prev;
            const existing = prev.accounting.internalUserEmails ?? [];
            if (existing.includes(targetEmail)) return prev;
            return {
              ...prev,
              accounting: {
                ...prev.accounting,
                internalUserEmails: [...existing, targetEmail],
                internalUserEmailsConfigured: true,
              },
            };
          });
        },
      },
    });
  }

  return (
    <>
          <SectionCard
            icon={<Server className="size-4 text-brand" />}
            title="上游请求"
            description="上游超时、屏蔽号与汇率基准。"
            className={systemScope !== "upstream" ? "hidden" : undefined}
          >
            <div className="mb-4 rounded-md border border-border/70 bg-background/50 p-3">
              <div className="mb-3 flex flex-wrap items-start justify-between gap-2">
                <div className="flex items-center gap-2">
                  <Database className="size-4 text-success" />
                  <div>
                    <p className="text-sm font-medium text-foreground">
                      {!sub2Active && newapiInstances.length > 0 ? "主站数据源状态（NewAPI 模式）" : "主站数据源状态"}
                    </p>
                    <p className="mt-0.5 text-xs text-muted-foreground">
                      {!sub2Active && newapiInstances.length > 0
                        ? `当前已接入 ${newapiInstances.length} 个 NewAPI 实例，可在顶部切换实例或直接新增实例。`
                        : "支持接入 Sub2API 主站或添加独立 NewAPI 实例。"}
                    </p>
                  </div>
                </div>
                <div className="flex flex-wrap items-center gap-2">
                  <Button
                    type="button"
                    size="sm"
                    variant="outline"
                    className="h-7 gap-1 px-2.5 text-xs"
                    onClick={() => openMainInstanceConfigDialog()}
                  >
                    <Database className="size-3.5" />
                    {sub2Active ? "编辑 Sub2API 连接" : "配置 Sub2API"}
                  </Button>
                  {addOwnedSite ? (
                    <Button
                      type="button"
                      size="sm"
                      variant="outline"
                      className="h-7 gap-1 px-2.5 text-xs"
                      onClick={addOwnedSite.openAddSite}
                    >
                      <Server className="size-3.5" />
                      添加 NewAPI 实例
                    </Button>
                  ) : null}
                  {sub2Active ? (
                    <>
                      <Button
                        type="button"
                        size="sm"
                        variant="outline"
                        className="h-7 gap-1 px-2.5 text-xs"
                        disabled={preflightBusy}
                        onClick={() => void handleRunDBPreflight()}
                      >
                        <ShieldCheck className={cn("size-3.5", preflightBusy && "animate-pulse")} />
                        {preflightBusy ? "自检中..." : "只读权限自检"}
                      </Button>
                      <Badge variant="outline" className={accountingSource.data?.connected ? "border-success/30 text-success" : "border-warning/30 text-warning"}>
                        {accountingSource.data?.connected ? "已连接" : "未连接"}
                      </Badge>
                    </>
                  ) : (
                    <Badge variant="outline" className={newapiInstances.length > 0 ? "border-success/30 text-success" : "text-muted-foreground"}>
                      {newapiInstances.length > 0 ? `NewAPI × ${newapiInstances.length}` : "纯上游监控模式"}
                    </Badge>
                  )}
                </div>
              </div>
              {sub2Active ? (
                <div className="mt-3 grid gap-2 rounded-md border border-border/60 bg-muted/15 px-3 py-2 text-xs text-muted-foreground sm:grid-cols-2">
                  <span>当前连接：{accountingSource.data?.host ? `${accountingSource.data.host}:${accountingSource.data.port}` : "—"}</span>
                  <span>最新客户用量：{accountingSource.data?.latest_usage_at ? relativeTime(accountingSource.data.latest_usage_at) : "—"}</span>
                </div>
              ) : null}
              {preflightError ? (
                <p role="alert" className="mt-2.5 rounded-md border border-danger/30 bg-danger/5 px-3 py-2 text-xs text-danger">
                  {preflightError}
                </p>
              ) : null}
              {preflight ? (
                <div className={cn(
                  "mt-2.5 space-y-2 rounded-md border px-3 py-2.5 text-xs",
                  preflight.ok ? "border-success/30 bg-success/5" : "border-warning/35 bg-warning/5",
                )}>
                  <div className="flex flex-wrap items-center justify-between gap-2">
                    <span className="font-medium text-foreground">
                      {preflight.ok
                        ? `只读权限完整：已在只读事务中核验 ${preflight.checked_tables} 张表（角色 ${preflight.role || "—"}，模式 ${preflight.schema || "public"}）`
                        : `发现 ${preflight.issues.length} 项权限或表结构缺口（角色 ${preflight.role || "—"}，模式 ${preflight.schema || "public"}）`}
                    </span>
                    {preflight.minimal_grant_sql ? (
                      <Button
                        type="button"
                        size="sm"
                        variant="outline"
                        className="h-7 gap-1 px-2 text-xs"
                        onClick={() => {
                          void navigator.clipboard?.writeText(preflight.minimal_grant_sql || "")
                          toast.success("已复制最小列级授权 SQL（不含连接串与业务数据）")
                        }}
                      >
                        <Copy className="size-3" />
                        复制最小授权 SQL
                      </Button>
                    ) : null}
                  </div>
                  {preflight.error ? <p className="text-danger">{preflight.error}</p> : null}
                  {preflight.issues.length > 0 ? (
                    <ul className="space-y-1 text-muted-foreground">
                      {preflight.issues.map((item, idx) => (
                        <li key={`${item.table}-${item.kind}-${idx}`}>
                          <span className="font-medium text-foreground">[{item.table}]</span> {item.message}
                          {item.features?.length ? `（影响：${item.features.join("、")}）` : ""}
                        </li>
                      ))}
                    </ul>
                  ) : null}
                  {preflight.minimal_grant_sql ? (
                    <pre className="overflow-x-auto rounded border border-border/70 bg-background/80 p-2 font-mono text-[0.72rem] leading-5 text-foreground">
                      {preflight.minimal_grant_sql}
                    </pre>
                  ) : null}
                </div>
              ) : null}
            </div>
            <div className="mb-4 rounded-md border border-border/70 bg-background/50 p-3">
              <div className="flex flex-wrap items-start justify-between gap-2">
                <div className="flex items-start gap-2">
                  <UserX className="mt-0.5 size-4 text-warning" />
                  <div>
                    <p className="text-sm font-medium text-foreground">内部屏蔽账号</p>
                    <p className="mt-0.5 text-xs text-muted-foreground">
                      经营与监控自动剔除以下邮箱，支持逗号/空格批量粘贴。
                    </p>
                  </div>
                </div>
                <Badge variant="outline" className="text-[0.75rem]">
                  已屏蔽 {internalEmails.length} 个
                </Badge>
              </div>
              <div className="mt-3 flex flex-wrap gap-1.5">
                {internalEmails.length === 0 ? (
                  <span className="text-xs text-muted-foreground">
                    当前未屏蔽任何内部账号，所有用户均计入客户收入与请求统计。
                  </span>
                ) : (
                  internalEmails.map((email) => (
                    <span
                      key={email}
                      className="inline-flex items-center gap-1 rounded-full border border-border/80 bg-muted/40 py-0.5 pl-2.5 pr-1 text-xs text-foreground"
                    >
                      <span className="font-mono">{email}</span>
                      <button
                        type="button"
                        aria-label={`移除屏蔽账号 ${email}`}
                        onClick={() => handleRemoveInternalEmail(email)}
                        className="inline-flex size-4 items-center justify-center rounded-full text-muted-foreground transition-colors hover:bg-destructive/15 hover:text-destructive"
                      >
                        <X className="size-3" />
                      </button>
                    </span>
                  ))
                )}
              </div>
              <div className="mt-3 flex flex-col gap-2 sm:flex-row sm:items-center">
                <Input
                  value={internalEmailDraft}
                  placeholder="输入管理员或测试号邮箱，如 test@example.com（支持逗号或空格分隔批量添加）"
                  onChange={(e) => {
                    setInternalEmailDraft(e.target.value);
                    if (internalEmailError) setInternalEmailError(null);
                  }}
                  onKeyDown={(e) => {
                    if (e.nativeEvent.isComposing || e.keyCode === 229) return
                    if (e.key === "Enter") {
                      e.preventDefault();
                      handleAddInternalEmails();
                    }
                  }}
                  className="h-8 flex-1 text-xs"
                />
                <Button
                  type="button"
                  size="sm"
                  variant="outline"
                  onClick={handleAddInternalEmails}
                  className="h-8 shrink-0 gap-1"
                >
                  <Plus className="size-3.5" />
                  添加屏蔽账号
                </Button>
              </div>
              {internalEmailError ? (
                <p className="mt-1.5 text-xs text-destructive">{internalEmailError}</p>
              ) : null}
            </div>
            <div className="mb-4 rounded-md border border-border/70 bg-background/50 p-3">
              <div className="mb-3">
                <p className="text-sm font-medium text-foreground">1 刀人民币汇率基准</p>
                <p className="mt-0.5 text-xs text-muted-foreground">
                  全局默认 1 刀 = 1.00 RMB；可在单个上游中独立覆盖。
                </p>
              </div>
              <div className="grid gap-3 md:grid-cols-3">
                <Field label="上游默认 1 刀 = ¥ (RMB)" description="全局默认（默认 1.00）">
                  <Input
                    type="number"
                    step="any"
                    min="0.001"
                    max="100"
                    value={String(form.accounting.defaultQuotaCNYRate ?? 1)}
                    onChange={(e) =>
                      setForm((prev) =>
                        prev
                          ? {
                              ...prev,
                              accounting: {
                                ...prev.accounting,
                                defaultQuotaCNYRate: Number(e.target.value) || 0,
                              },
                            }
                          : prev,
                      )
                    }
                  />
                </Field>
                <Field label="我方售卖 1 刀 = ¥ (RMB)" description="主站默认（默认 1.00）">
                  <Input
                    type="number"
                    step="any"
                    min="0.001"
                    max="100"
                    value={String(form.accounting.localQuotaCNYRate ?? 1)}
                    onChange={(e) =>
                      setForm((prev) =>
                        prev
                          ? {
                              ...prev,
                              accounting: {
                                ...prev.accounting,
                                localQuotaCNYRate: Number(e.target.value) || 0,
                              },
                            }
                          : prev,
                      )
                    }
                  />
                </Field>
                <Field label="官方美金参考汇率 ($1 = ¥)" description="用于计算相当于官方几折（默认 7.25）">
                  <Input
                    type="number"
                    step="0.01"
                    min="1"
                    max="50"
                    value={String(form.accounting.officialUSDCNYRate ?? 7.25)}
                    onChange={(e) =>
                      setForm((prev) =>
                        prev
                          ? {
                              ...prev,
                              accounting: {
                                ...prev.accounting,
                                officialUSDCNYRate: Number(e.target.value) || 0,
                              },
                            }
                          : prev,
                      )
                    }
                  />
                </Field>
              </div>
            </div>
            <div className="mb-4 grid gap-4 md:grid-cols-2">
              <InlineSwitch
                id="multi-instance-monitoring"
                label="启用多实例监控"
                description="开启后顶部实例选择会显示副站；未接入 collector 的副站会提示先部署副站采集服务。"
                checked={Boolean(form.upstream.multiInstanceMonitoringEnabled)}
                onCheckedChange={(checked) =>
                  setForm((prev) =>
                    prev
                      ? {
                          ...prev,
                          upstream: {
                            ...prev.upstream,
                            multiInstanceMonitoringEnabled: checked,
                          },
                        }
                      : prev,
                  )
                }
              />
              <InlineSwitch
                id="collector-secure-link"
                label="要求安全链路"
                description="副站 collector 必须走 HTTPS、内网隧道或 WireGuard，并使用独立密钥鉴权。"
                checked={form.upstream.collectorRequireSecureLink !== false}
                onCheckedChange={(checked) =>
                  setForm((prev) =>
                    prev
                      ? {
                          ...prev,
                          upstream: {
                            ...prev.upstream,
                            collectorRequireSecureLink: checked,
                          },
                        }
                      : prev,
                  )
                }
              />
              <NoteBox title="副站接入">
                开启后需在副站部署 collector 并配置密钥，未接入不会混用主站数据。
              </NoteBox>
            </div>
            <div className="grid gap-4 md:grid-cols-2">
              <Field label="超时时间（秒）" description="小于等于 0 时使用默认 30 秒。">
                <Input
                  type="number"
                  min={0}
                  value={String(form.upstream.timeoutSeconds)}
                  onChange={(e) =>
                    setForm((prev) =>
                      prev
                        ? {
                            ...prev,
                            upstream: {
                              ...prev.upstream,
                              timeoutSeconds: num(e.target.value),
                            },
                          }
                        : prev,
                    )
                  }
                />
              </Field>
              <Field label="User-Agent" description="为空时使用 upstream-ops/0.1。">
                <Input
                  value={form.upstream.userAgent}
                  placeholder="upstream-ops/0.1"
                  onChange={(e) =>
                    setForm((prev) =>
                      prev
                        ? {
                            ...prev,
                            upstream: {
                              ...prev.upstream,
                              userAgent: e.target.value,
                            },
                          }
                        : prev,
                    )
                  }
                />
              </Field>
            </div>
          </SectionCard>

          <SectionCard
            icon={<Network className="size-4 text-brand" />}
            title="代理 IP"
            description="配置渠道上游请求使用的全局代理。只有渠道里开启代理 IP 的账号会使用这里的配置。"
            className={systemScope !== "proxy" ? "hidden" : undefined}
            action={
              <Button
                size="sm"
                variant="outline"
                className="border-border bg-background"
                onClick={handleTestProxy}
                disabled={testingProxy}
              >
                <RefreshCw
                  className={cn("size-3.5", testingProxy ? "animate-spin" : "")}
                />
                {testingProxy ? "测试中..." : "测试代理"}
              </Button>
            }
          >
            <div className="grid gap-4 md:grid-cols-2 xl:grid-cols-3">
              <InlineSwitch
                id="proxy-enabled"
                label="启用全局代理"
                description="关闭后所有已勾选代理 IP 的对象也会保持直连。"
                checked={form.proxy.enabled}
                onCheckedChange={(checked) =>
                  setForm((prev) =>
                    prev
                      ? {
                          ...prev,
                          proxy: { ...prev.proxy, enabled: checked },
                        }
                      : prev,
                  )
                }
              />
              <InlineSwitch
                id="proxy-version-check"
                label="检测更新走代理"
                description="开启后顶部自动检测更新和这里的检测更新会使用代理。"
                checked={form.proxy.versionCheckEnabled}
                onCheckedChange={(checked) =>
                  setForm((prev) =>
                    prev
                      ? {
                          ...prev,
                          proxy: {
                            ...prev.proxy,
                            versionCheckEnabled: checked,
                          },
                        }
                      : prev,
                  )
                }
              />
              <Field label="协议" description="支持 HTTP、HTTPS 和 SOCKS5。">
                <Select
                  value={form.proxy.protocol}
                  onValueChange={(value) =>
                    setForm((prev) =>
                      prev
                        ? {
                            ...prev,
                            proxy: {
                              ...prev.proxy,
                              protocol: value as "http" | "https" | "socks5",
                            },
                          }
                        : prev,
                    )
                  }
                >
                  <SelectTrigger className="w-full">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value="http">HTTP</SelectItem>
                    <SelectItem value="https">HTTPS</SelectItem>
                    <SelectItem value="socks5">SOCKS5</SelectItem>
                  </SelectContent>
                </Select>
              </Field>
              <Field label="主机" description="代理服务器地址，不含协议。">
                <Input
                  value={form.proxy.host}
                  placeholder="127.0.0.1"
                  onChange={(e) =>
                    setForm((prev) =>
                      prev
                        ? {
                            ...prev,
                            proxy: { ...prev.proxy, host: e.target.value },
                          }
                        : prev,
                    )
                  }
                />
              </Field>
              <Field label="端口" description="代理服务监听端口。">
                <Input
                  type="number"
                  value={String(form.proxy.port || "")}
                  placeholder="7890"
                  onChange={(e) =>
                    setForm((prev) =>
                      prev
                        ? {
                            ...prev,
                            proxy: { ...prev.proxy, port: num(e.target.value) },
                          }
                        : prev,
                    )
                  }
                />
              </Field>
              <Field label="账号（可选）" description="代理认证用户名。">
                <Input
                  value={form.proxy.username}
                  onChange={(e) =>
                    setForm((prev) =>
                      prev
                        ? {
                            ...prev,
                            proxy: { ...prev.proxy, username: e.target.value },
                          }
                        : prev,
                    )
                  }
                />
              </Field>
              <Field label="密码（可选）" description="代理认证密码。">
                <Input
                  type="password"
                  value={form.proxy.password}
                  placeholder={form.proxy.passwordConfigured ? "已配置（留空不改）" : undefined}
                  onChange={(e) =>
                    setForm((prev) =>
                      prev
                        ? {
                            ...prev,
                            proxy: { ...prev.proxy, password: e.target.value },
                          }
                        : prev,
                    )
                  }
                />
              </Field>
            </div>
          </SectionCard>

          <SectionCard
            icon={<Archive className="size-4 text-muted-foreground" />}
            title="OPS 数据备份"
            description="备份 OPS 自身的 SQLite 数据、配置文件和元信息，用于回滚设置、迁移监控数据或上线前留档。"
            className={systemScope !== "backup" ? "hidden" : undefined}
            action={
              <Button
                size="sm"
                variant="outline"
                className="border-border bg-background"
                onClick={handleCreateBackup}
                disabled={creatingBackup}
              >
                <Archive
                  className={cn(
                    "size-3.5",
                    creatingBackup ? "animate-pulse" : "",
                  )}
                />
                {creatingBackup ? "备份中..." : "创建备份"}
              </Button>
            }
          >
            {backupStatus.loading && !backupInfo ? (
              <EmptyLine text="备份状态加载中..." />
            ) : backupStatus.error ? (
              <EmptyPanel
                title="备份状态读取失败"
                description={backupStatus.error}
              />
            ) : backupInfo ? (
              <div className="space-y-4">
                <div className="grid gap-3 md:grid-cols-2 xl:grid-cols-4">
                  <MiniMetric
                    title="备份对象线"
                    value={backupInfo.object_line}
                    hint="OPS 自身，不是 Sub2API 主库"
                  />
                  <MiniMetric
                    title="数据库类型"
                    value={(backupInfo.database_driver ?? "").toUpperCase() || "—"}
                    hint={backupInfo.database_path || "非文件型数据库"}
                  />
                  <MiniMetric
                    title="最新备份"
                    value={
                      backupInfo.latest_backup
                        ? relativeTime(backupInfo.latest_backup.created_at)
                        : "暂无"
                    }
                    hint={
                      backupInfo.latest_backup
                        ? formatBytes(backupInfo.latest_backup.size_bytes)
                        : "点击右上角创建"
                    }
                  />
                  <MiniMetric
                    title="备份数量"
                    value={String((backupInfo.backups ?? []).length)}
                    hint={backupInfo.backup_dir}
                  />
                </div>

                <NoteBox title="边界说明">{backupInfo.note}</NoteBox>
                <div className="grid gap-3 xl:grid-cols-2">
                  {(backupInfo.lines ?? []).map((line) => (
                    <div
                      key={line.key}
                      className="rounded-lg border border-border bg-background/80 p-4"
                    >
                      <div className="flex flex-wrap items-center gap-2">
                        <Badge
                          variant="outline"
                          className="border-border bg-muted/40"
                        >
                          {line.key}
                        </Badge>
                        <p className="text-sm font-semibold text-foreground">
                          {line.name}
                        </p>
                      </div>
                      <div className="mt-3 grid gap-2 text-xs text-muted-foreground sm:grid-cols-2">
                        <span>负责人：{line.owner}</span>
                        <span>模式：{line.mode}</span>
                        <span className="sm:col-span-2">来源：{line.source}</span>
                        {line.remote_prefix ? (
                          <span className="sm:col-span-2">
                            R2 前缀：{line.remote_prefix}
                          </span>
                        ) : null}
                      </div>
                      <p className="mt-3 text-xs leading-5 text-muted-foreground">
                        {line.note}
                      </p>
                    </div>
                  ))}
                </div>

                <div className="rounded-lg border border-border bg-background/75 p-4">
                  <div className="mb-4 flex flex-col gap-2 sm:flex-row sm:items-start sm:justify-between">
                    <div>
                      <p className="text-sm font-semibold text-foreground">
                        OPS 自身备份远端存储
                      </p>
                      <p className="mt-1 text-xs leading-5 text-muted-foreground">
                        这里配置的是 OPS 自身备份包同步到 CF/R2，不是 Sub2API 主库备份配置。
                      </p>
                    </div>
                    <Badge
                      variant="outline"
                      className={cn(
                        "w-fit border-transparent",
                        backupInfo.remote.enabled && backupInfo.remote.configured
                          ? "bg-success/12 text-success"
                          : backupInfo.remote.enabled
                            ? "bg-warning/12 text-warning"
                            : "bg-muted text-muted-foreground",
                      )}
                    >
                      {backupInfo.remote.enabled
                        ? backupInfo.remote.configured
                          ? "远端已配置"
                          : "缺少远端参数"
                        : "仅本地备份"}
                    </Badge>
                  </div>
                  <div className="grid gap-4 md:grid-cols-2 xl:grid-cols-3">
                    <Field label="备份对象线" description="用于标识这条备份线，建议固定为 ops-self。">
                      <Input
                        value={form.backup.objectLine}
                        placeholder="ops-self"
                        onChange={(e) =>
                          setForm((prev) =>
                            prev
                              ? {
                                  ...prev,
                                  backup: {
                                    ...prev.backup,
                                    objectLine: e.target.value,
                                  },
                                }
                              : prev,
                          )
                        }
                      />
                    </Field>
                    <InlineSwitch
                      id="backup-remote-enabled"
                      label="同步到 CF/R2"
                      description="创建 OPS 本地备份后，自动上传同一个 tar.gz 到远端对象存储。"
                      checked={form.backup.remote.enabled}
                      onCheckedChange={(checked) =>
                        setForm((prev) =>
                          prev
                            ? {
                                ...prev,
                                backup: {
                                  ...prev.backup,
                                  remote: {
                                    ...prev.backup.remote,
                                    enabled: checked,
                                  },
                                },
                              }
                            : prev,
                        )
                      }
                    />
                    <Field label="存储类型" description="Cloudflare R2 使用 S3 兼容协议。">
                      <Select
                        value={form.backup.remote.provider || "r2"}
                        onValueChange={(value) =>
                          setForm((prev) =>
                            prev
                              ? {
                                  ...prev,
                                  backup: {
                                    ...prev.backup,
                                    remote: {
                                      ...prev.backup.remote,
                                      provider: value,
                                    },
                                  },
                                }
                              : prev,
                          )
                        }
                      >
                        <SelectTrigger className="w-full">
                          <SelectValue />
                        </SelectTrigger>
                        <SelectContent>
                          <SelectItem value="r2">Cloudflare R2</SelectItem>
                          <SelectItem value="s3">S3 兼容</SelectItem>
                        </SelectContent>
                      </Select>
                    </Field>
                    <Field label="Region" description="R2 通常使用 auto。">
                      <Input
                        value={form.backup.remote.region}
                        placeholder="auto"
                        onChange={(e) =>
                          setForm((prev) =>
                            prev
                              ? {
                                  ...prev,
                                  backup: {
                                    ...prev.backup,
                                    remote: {
                                      ...prev.backup.remote,
                                      region: e.target.value,
                                    },
                                  },
                                }
                              : prev,
                          )
                        }
                      />
                    </Field>
                    <Field label="S3 API Endpoint" description="例如 Cloudflare R2 的 account endpoint。">
                      <Input
                        value={form.backup.remote.endpoint}
                        placeholder="https://xxxx.r2.cloudflarestorage.com"
                        onChange={(e) =>
                          setForm((prev) =>
                            prev
                              ? {
                                  ...prev,
                                  backup: {
                                    ...prev.backup,
                                    remote: {
                                      ...prev.backup.remote,
                                      endpoint: e.target.value,
                                    },
                                  },
                                }
                              : prev,
                          )
                        }
                      />
                    </Field>
                    <Field label="Bucket" description="R2 桶名称。">
                      <Input
                        value={form.backup.remote.bucket}
                        onChange={(e) =>
                          setForm((prev) =>
                            prev
                              ? {
                                  ...prev,
                                  backup: {
                                    ...prev.backup,
                                    remote: {
                                      ...prev.backup.remote,
                                      bucket: e.target.value,
                                    },
                                  },
                                }
                              : prev,
                          )
                        }
                      />
                    </Field>
                    <Field label="OPS 远端前缀" description="建议固定为 backups/ops-self，和 Sub2API 的 backups/ 根线分开。">
                      <Input
                        value={form.backup.remote.prefix}
                        placeholder="backups/ops-self"
                        onChange={(e) =>
                          setForm((prev) =>
                            prev
                              ? {
                                  ...prev,
                                  backup: {
                                    ...prev.backup,
                                    remote: {
                                      ...prev.backup.remote,
                                      prefix: e.target.value,
                                    },
                                  },
                                }
                              : prev,
                          )
                        }
                      />
                    </Field>
                    <Field label="Access Key ID" description="仅用于 OPS 自身备份上传。">
                      <Input
                        value={form.backup.remote.accessKeyID}
                        onChange={(e) =>
                          setForm((prev) =>
                            prev
                              ? {
                                  ...prev,
                                  backup: {
                                    ...prev.backup,
                                    remote: {
                                      ...prev.backup.remote,
                                      accessKeyID: e.target.value,
                                    },
                                  },
                                }
                              : prev,
                          )
                        }
                      />
                    </Field>
                    <Field label="Secret Access Key" description="保存到 OPS 配置文件，页面不把它当 Sub2API 密钥使用。">
                      <Input
                        type="password"
                        value={form.backup.remote.secretAccessKey}
                        placeholder={form.backup.remote.secretAccessKeyConfigured ? "已配置（留空不改）" : undefined}
                        onChange={(e) =>
                          setForm((prev) =>
                            prev
                              ? {
                                  ...prev,
                                  backup: {
                                    ...prev.backup,
                                    remote: {
                                      ...prev.backup.remote,
                                      secretAccessKey: e.target.value,
                                    },
                                  },
                                }
                              : prev,
                          )
                        }
                      />
                    </Field>
                  </div>
                  <div className="mt-4 grid gap-3 lg:grid-cols-2">
                    <StatusBox
                      title="当前远端对象线"
                      value={form.backup.objectLine || "ops-self"}
                      hint="只代表 OPS 自身备份线；Sub2API 主库由 Sub2API 备份任务负责。"
                    />
                    <StatusBox
                      title="R2 对象路径预览"
                      value={compactPath(previewBackupObjectPath(form))}
                      hint={previewBackupObjectPath(form)}
                    />
                  </div>
                </div>

                <div className="grid gap-3 lg:grid-cols-2">
                  <StatusBox
                    title="配置文件"
                    value={compactPath(backupInfo.config_path)}
                    hint={backupInfo.config_path}
                  />
                  <StatusBox
                    title="备份目录"
                    value={compactPath(backupInfo.backup_dir)}
                    hint={backupInfo.backup_dir}
                  />
                </div>

                {(backupInfo.backups ?? []).length === 0 ? (
                  <EmptyPanel
                    title="还没有 OPS 备份"
                    description="建议在升级、迁移、批量导入渠道或调整通知规则之前手动创建一份。"
                  />
                ) : (
                  <div className="overflow-hidden rounded-lg border border-border">
                    <div className="grid grid-cols-[minmax(0,1fr)_120px_120px] gap-3 border-b border-border bg-muted/35 px-3 py-2 text-[0.75rem] font-medium text-muted-foreground">
                      <span>备份文件</span>
                      <span>大小</span>
                      <span className="text-right">操作</span>
                    </div>
                    <div className="divide-y divide-border">
                      {(backupInfo.backups ?? []).slice(0, 8).map((file) => (
                        <div
                          key={file.name}
                          className="grid grid-cols-[minmax(0,1fr)_120px_120px] items-center gap-3 px-3 py-2.5 text-sm"
                        >
                          <div className="min-w-0">
                            <p className="truncate font-medium text-foreground">
                              {file.name}
                            </p>
                            <p className="text-[0.75rem] text-muted-foreground">
                              {relativeTime(file.created_at)}
                            </p>
                          </div>
                          <span className="text-xs text-muted-foreground">
                            {formatBytes(file.size_bytes)}
                          </span>
                          <div className="flex justify-end">
                            <Button
                              size="sm"
                              variant="ghost"
                              className="h-8 px-2"
                              onClick={() => handleDownloadBackup(file)}
                              disabled={downloadingBackup === file.name}
                            >
                              <Download
                                className={cn(
                                  "size-3.5",
                                  downloadingBackup === file.name
                                    ? "animate-bounce"
                                    : "",
                                )}
                              />
                              下载
                            </Button>
                          </div>
                        </div>
                      ))}
                    </div>
                  </div>
                )}
              </div>
            ) : null}
          </SectionCard>
    </>
  );
}
