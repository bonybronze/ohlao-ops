import { lazy, Suspense, useState, type Dispatch, type SetStateAction } from "react";
import { Link } from "react-router-dom";
import { Clock3, Plus, RefreshCw, Sparkles, Trash2 } from "lucide-react";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { useOHLaoSchedulerAccounts, useSystemCapabilities } from "@/lib/queries";
import { useTriggerRefresh } from "@/lib/refresh-context";
import type {
  DashboardSummary,
  SchedulerPriorityPreset,
  SystemConfig,
} from "@/lib/api-types";
import type { ConfirmFn } from "@/features/scheduler/shared";
import {
  num,
  priorityPresetRows,
  type AdaptiveNumberKey,
  type SystemSettingScope,
} from "@/features/settings/shared";
import {
  CompactNumberField,
  Field,
  InlineSwitch,
  SectionCard,
} from "@/features/settings/primitives";

const SchedulerStrategyPanel = lazy(() =>
  import("@/features/scheduler/strategy-panel").then((m) => ({
    default: m.SchedulerStrategyPanel,
  })),
);

export interface SettingsSchedulerSectionProps {
  form: SystemConfig;
  setForm: Dispatch<SetStateAction<SystemConfig | null>>;
  systemScope: SystemSettingScope;
  summary: { data?: DashboardSummary | null };
  updateCPUGuard: (patch: Partial<SystemConfig["scheduler"]["cpuGuard"]>) => void;
  updateAdaptiveNumber: (key: AdaptiveNumberKey, value: number) => void;
  updatePriorityPreset: (index: number, patch: Partial<SchedulerPriorityPreset>) => void;
  addPriorityPreset: () => void;
  removePriorityPreset: (index: number) => void;
  resetPriorityPresets: () => void;
  confirm?: ConfirmFn;
}

export function SettingsSchedulerSection({
  form,
  setForm,
  systemScope,
  updateCPUGuard,
  updatePriorityPreset,
  addPriorityPreset,
  removePriorityPreset,
  resetPriorityPresets,
  confirm,
}: SettingsSchedulerSectionProps) {
  const priorityPresets = priorityPresetRows(form.scheduler.priorityPresets);
  const [gatewayOpen, setGatewayOpen] = useState(false);
  const capabilities = useSystemCapabilities();
  const sub2Connected = capabilities.data ? capabilities.data.sub2api_connected : false;
  const schedulerSnapshot = useOHLaoSchedulerAccounts("", 1, systemScope === "scheduler" && gatewayOpen && sub2Connected);
  const refreshGlobal = useTriggerRefresh();
  const fallbackConfirm: ConfirmFn = confirm ?? (async () => true);
  return (
            <SectionCard
              icon={<Clock3 className="size-4 text-brand" />}
              title="调度与保留策略"
              description="管理余额采集、倍率采集和历史清理任务。"
              className={systemScope !== "scheduler" ? "hidden" : undefined}
            >
              <div className="grid gap-4 md:grid-cols-2">
                <Field
                  label="余额采集 Cron"
                  description="控制余额与消费同步的执行周期。"
                >
                  <Input
                    value={form.scheduler.balanceCron}
                    onChange={(e) =>
                      setForm((prev) =>
                        prev
                          ? {
                              ...prev,
                              scheduler: {
                                ...prev.scheduler,
                                balanceCron: e.target.value,
                              },
                            }
                          : prev,
                      )
                    }
                  />
                </Field>
                <Field
                  label="倍率采集 Cron"
                  description="控制分组倍率扫描的执行周期。"
                >
                  <Input
                    value={form.scheduler.rateCron}
                    onChange={(e) =>
                      setForm((prev) =>
                        prev
                          ? {
                              ...prev,
                              scheduler: {
                                ...prev.scheduler,
                                rateCron: e.target.value,
                              },
                            }
                          : prev,
                      )
                    }
                  />
                </Field>
                <Field
                  label="昨日账冻结 Cron"
                  description="默认北京时间 00:01 冻结昨日原始账，仅采集一次。后续仅手动补采。"
                >
                  <Input
                    value={form.scheduler.dailyAccountingCron}
                    onChange={(e) =>
                      setForm((prev) =>
                        prev
                          ? { ...prev, scheduler: { ...prev.scheduler, dailyAccountingCron: e.target.value } }
                          : prev,
                      )
                    }
                  />
                </Field>
                <Field
                  label="并发数"
                  description="调度器每轮最多同时处理的任务数。"
                >
                  <Input
                    type="number"
                    value={String(form.scheduler.concurrency)}
                    onChange={(e) =>
                      setForm((prev) =>
                        prev
                          ? {
                              ...prev,
                              scheduler: {
                                ...prev.scheduler,
                                concurrency: num(e.target.value),
                              },
                            }
                          : prev,
                      )
                    }
                  />
                </Field>
                <Field
                  label="清理任务 Cron"
                  description="留空则不执行历史数据清理。"
                >
                  <Input
                    value={form.scheduler.retention.cron}
                    onChange={(e) =>
                      setForm((prev) =>
                        prev
                          ? {
                              ...prev,
                              scheduler: {
                                ...prev.scheduler,
                                retention: {
                                  ...prev.scheduler.retention,
                                  cron: e.target.value,
                                },
                              },
                            }
                          : prev,
                      )
                    }
                  />
                </Field>
              </div>
              <div className="mt-3 rounded-lg border border-border/70 bg-background/60 p-3">
                <div className="flex flex-col gap-2 sm:flex-row sm:items-center sm:justify-between">
                  <div>
                    <p className="text-sm font-medium text-foreground">账号优先级档位</p>
                    <p className="mt-1 text-xs text-muted-foreground">
                      智能调度页会使用这里的名称和数值；数值越小越优先，保存并应用后生效。
                    </p>
                  </div>
                  <div className="flex shrink-0 items-center gap-2">
                    <Button type="button" variant="outline" size="sm" className="gap-1.5" onClick={resetPriorityPresets}>
                      <RefreshCw className="size-3.5" />
                      默认
                    </Button>
                    <Button type="button" variant="outline" size="sm" className="gap-1.5" onClick={addPriorityPreset}>
                      <Plus className="size-3.5" />
                      新增
                    </Button>
                  </div>
                </div>
                <div className="mt-3 space-y-2">
                  {priorityPresetRows(form.scheduler.priorityPresets).map((item, index) => (
                    <div
                      key={index}
                      className="grid gap-2 sm:grid-cols-[minmax(0,1fr)_128px_auto]"
                    >
                      <Input
                        value={item.label}
                        onChange={(e) => updatePriorityPreset(index, { label: e.target.value })}
                        placeholder="档位名称"
                      />
                      <Input
                        type="number"
                        min={0}
                        max={999}
                        value={String(item.priority)}
                        onChange={(e) => updatePriorityPreset(index, { priority: num(e.target.value) })}
                      />
                      <Button
                        type="button"
                        variant="outline"
                        size="icon"
                        className="justify-self-start text-muted-foreground hover:text-destructive"
                        onClick={() => removePriorityPreset(index)}
                        disabled={priorityPresetRows(form.scheduler.priorityPresets).length <= 1}
                        aria-label={`删除 ${item.label}`}
                      >
                        <Trash2 className="size-4" />
                      </Button>
                    </div>
                  ))}
                </div>
              </div>

              <div className="mt-3 rounded-lg border border-border/70 bg-background/60 p-3">
                <div className="flex flex-col gap-2 sm:flex-row sm:items-center sm:justify-between">
                  <div>
                    <p className="text-sm font-medium text-foreground">CPU Guard</p>
                    <p className="mt-0.5 text-xs text-muted-foreground">高负载时自动保存容器与系统快照。</p>
                  </div>
                  <InlineSwitch
                    id="cpu-guard-enabled"
                    label="资源守护"
                    description="应用后热更新，无需重启 OPS。"
                    checked={form.scheduler.cpuGuard.enabled}
                    onCheckedChange={(enabled) => updateCPUGuard({ enabled })}
                  />
                </div>
                <div className="mt-3 grid gap-3 sm:grid-cols-2 xl:grid-cols-5">
                  <CompactNumberField label="检查间隔 (秒)" value={form.scheduler.cpuGuard.intervalSeconds} min={1} onChange={(intervalSeconds) => updateCPUGuard({ intervalSeconds })} />
                  <CompactNumberField label="CPU 阈值 (%)" value={form.scheduler.cpuGuard.cpuThreshold} min={1} max={100} step={0.1} onChange={(cpuThreshold) => updateCPUGuard({ cpuThreshold })} />
                  <CompactNumberField label="Load1 阈值" value={form.scheduler.cpuGuard.loadThreshold} min={0.1} step={0.1} onChange={(loadThreshold) => updateCPUGuard({ loadThreshold })} />
                  <CompactNumberField label="抓取冷却 (秒)" value={form.scheduler.cpuGuard.cooldownSeconds} min={1} onChange={(cooldownSeconds) => updateCPUGuard({ cooldownSeconds })} />
                  <CompactNumberField label="快照保留 (天)" value={form.scheduler.cpuGuard.retentionDays} min={1} onChange={(retentionDays) => updateCPUGuard({ retentionDays })} />
                </div>
              </div>

              <div className="mt-3 flex flex-col gap-3 rounded-lg border border-border/70 bg-background/60 p-3 sm:flex-row sm:items-center sm:justify-between">
                <div className="min-w-0 space-y-1">
                  <div className="flex flex-wrap items-center gap-2">
                    <p className="text-sm font-medium text-foreground">自动化调控与故障避险规则</p>
                    <Badge variant="outline" className="text-xs">
                      {form.scheduler.adaptive.enabled ? form.scheduler.adaptive.mode : "已关闭"}
                    </Badge>
                  </div>
                  <p className="text-xs text-muted-foreground">
                    为消除双头配置冲突，倍率守卫、自动调价、故障避险（自适应健康阈值）与成本提权均已统一收口至「智能调控」实时生效。
                  </p>
                </div>
                <Button asChild variant="outline" size="sm" className="h-8 shrink-0 gap-1.5 text-xs">
                  <Link to="/autopilot?focus=adaptive">
                    <Sparkles className="size-3.5" />
                    前往智能调控配置
                  </Link>
                </Button>
              </div>

              {sub2Connected ? (
                <details
                  className="mt-3 rounded-lg border border-border/70 bg-background/60 p-3"
                  open={gatewayOpen}
                  onToggle={(e) => setGatewayOpen(e.currentTarget.open)}
                >
                  <summary className="cursor-pointer text-sm font-medium text-foreground">
                    Sub2API 网关底层调度参数（高级调度 / TopK / 粘性加权 / Fast 策略）
                  </summary>
                  <p className="mt-1 text-xs text-muted-foreground">
                    低频内核级配置，直接写入 Sub2API settings 表；日常运营无需改动。
                  </p>
                  {gatewayOpen ? (
                    <div className="mt-3">
                      <Suspense fallback={<div className="py-4 text-xs text-muted-foreground">加载 Sub2API 网关参数…</div>}>
                        <SchedulerStrategyPanel
                          strategy={schedulerSnapshot.data?.strategy}
                          canWrite={schedulerSnapshot.data?.can_write ?? false}
                          confirm={fallbackConfirm}
                          onSaved={() => {
                            refreshGlobal();
                            void schedulerSnapshot.refetch();
                          }}
                        />
                      </Suspense>
                    </div>
                  ) : null}
                </details>
              ) : null}

              <div className="mt-3 grid gap-3 md:grid-cols-2 xl:grid-cols-4">
                <Field
                  label="监控日志保留天数"
                  description="超过该天数的监控日志会被清理。"
                >
                  <Input
                    type="number"
                    value={String(form.scheduler.retention.monitorLogsDays)}
                    onChange={(e) =>
                      setForm((prev) =>
                        prev
                          ? {
                              ...prev,
                              scheduler: {
                                ...prev.scheduler,
                                retention: {
                                  ...prev.scheduler.retention,
                                  monitorLogsDays: num(e.target.value),
                                },
                              },
                            }
                          : prev,
                      )
                    }
                  />
                </Field>
                <Field
                  label="余额快照保留天数"
                  description="余额与消费趋势依赖这部分历史快照。"
                >
                  <Input
                    type="number"
                    value={String(
                      form.scheduler.retention.balanceSnapshotsDays,
                    )}
                    onChange={(e) =>
                      setForm((prev) =>
                        prev
                          ? {
                              ...prev,
                              scheduler: {
                                ...prev.scheduler,
                                retention: {
                                  ...prev.scheduler.retention,
                                  balanceSnapshotsDays: num(e.target.value),
                                },
                              },
                            }
                          : prev,
                      )
                    }
                  />
                </Field>
                <Field
                  label="通知日志保留天数"
                  description="通知发送结果的历史留存时长。"
                >
                  <Input
                    type="number"
                    value={String(
                      form.scheduler.retention.notificationLogsDays,
                    )}
                    onChange={(e) =>
                      setForm((prev) =>
                        prev
                          ? {
                              ...prev,
                              scheduler: {
                                ...prev.scheduler,
                                retention: {
                                  ...prev.scheduler.retention,
                                  notificationLogsDays: num(e.target.value),
                                },
                              },
                            }
                          : prev,
                      )
                    }
                  />
                </Field>
                <Field
                  label="上游公告保留天数"
                  description="超过该天数的公告会在清理任务中删除。"
                >
                  <Input
                    type="number"
                    value={String(form.scheduler.retention.announcementsDays)}
                    onChange={(e) =>
                      setForm((prev) =>
                        prev
                          ? {
                              ...prev,
                              scheduler: {
                                ...prev.scheduler,
                                retention: {
                                  ...prev.scheduler.retention,
                                  announcementsDays: num(e.target.value),
                                },
                              },
                            }
                          : prev,
                      )
                    }
                  />
                </Field>
                <Field
                  label="AI 顾问记录保留天数"
                  description="清理超过该天数的历史 AI 诊断记录（0 表示永久保留）。"
                >
                  <Input
                    type="number"
                    value={String(form.scheduler.retention.aiAdvisorRunsDays ?? 14)}
                    onChange={(e) =>
                      setForm((prev) =>
                        prev
                          ? {
                              ...prev,
                              scheduler: {
                                ...prev.scheduler,
                                retention: {
                                  ...prev.scheduler.retention,
                                  aiAdvisorRunsDays: num(e.target.value),
                                },
                              },
                            }
                          : prev,
                      )
                    }
                  />
                </Field>
                <Field
                  label="调度审计流水保留天数"
                  description="清理超过该天数的自动调度与人工回滚事件流水。"
                >
                  <Input
                    type="number"
                    value={String(form.scheduler.retention.dispatchEventsDays ?? 14)}
                    onChange={(e) =>
                      setForm((prev) =>
                        prev
                          ? {
                              ...prev,
                              scheduler: {
                                ...prev.scheduler,
                                retention: {
                                  ...prev.scheduler.retention,
                                  dispatchEventsDays: num(e.target.value),
                                },
                              },
                            }
                          : prev,
                      )
                    }
                  />
                </Field>
                <Field
                  label="打码余额快照保留天数"
                  description="清理超过该天数的验证码服务余额快照。"
                >
                  <Input
                    type="number"
                    value={String(form.scheduler.retention.captchaSnapshotsDays ?? 30)}
                    onChange={(e) =>
                      setForm((prev) =>
                        prev
                          ? {
                              ...prev,
                              scheduler: {
                                ...prev.scheduler,
                                retention: {
                                  ...prev.scheduler.retention,
                                  captchaSnapshotsDays: num(e.target.value),
                                },
                              },
                            }
                          : prev,
                      )
                    }
                  />
                </Field>
                <Field
                  label="上游明细保留天数"
                  description="只清理已有确认日账且超过该天数的明细；总账与日汇总保留。"
                >
                  <Input
                    type="number"
                    value={String(form.scheduler.retention.usageRecordsDays)}
                    onChange={(e) =>
                      setForm((prev) =>
                        prev
                          ? {
                              ...prev,
                              scheduler: {
                                ...prev.scheduler,
                                retention: {
                                  ...prev.scheduler.retention,
                                  usageRecordsDays: num(e.target.value),
                                },
                              },
                            }
                          : prev,
                      )
                    }
                  />
                </Field>
                <Field
                  label="上游明细清理 Cron"
                  description="默认每天凌晨执行（0 25 4 * * *），清理已确认旧明细。"
                >
                  <Input
                    value={form.scheduler.retention.usageRecordsCleanupCron}
                    onChange={(e) =>
                      setForm((prev) =>
                        prev
                          ? {
                              ...prev,
                              scheduler: {
                                ...prev.scheduler,
                                retention: {
                                  ...prev.scheduler.retention,
                                  usageRecordsCleanupCron: e.target.value,
                                },
                              },
                            }
                          : prev,
                      )
                    }
                  />
                </Field>
              </div>
            </SectionCard>
  );
}
