import type { Dispatch, SetStateAction } from "react";
import { Clock3, Plus, RefreshCw, Trash2 } from "lucide-react";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import type {
  DashboardSummary,
  SchedulerPriorityPreset,
  SystemAdaptiveDispatchConfig,
  SystemConfig,
} from "@/lib/api-types";
import {
  ADAPTIVE_SETTING_GROUPS,
  num,
  priorityPresetRows,
  type AdaptiveNumberKey,
  type SystemSettingScope,
} from "@/features/settings/shared";
import {
  CompactNumberField,
  Field,
  InlineSwitch,
  NoteBox,
  SectionCard,
} from "@/features/settings/primitives";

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
}

export function SettingsSchedulerSection({
  form,
  setForm,
  systemScope,
  summary,
  updateCPUGuard,
  updateAdaptiveNumber,
  updatePriorityPreset,
  addPriorityPreset,
  removePriorityPreset,
  resetPriorityPresets,
}: SettingsSchedulerSectionProps) {
  const priorityPresets = priorityPresetRows(form.scheduler.priorityPresets);
  return (
            <SectionCard
              icon={<Clock3 className="size-4 text-sky-600" />}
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
                  description="每天冻结前一天的原始账；默认 00:01，后续采集只保留最新重采。"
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
                  label="每日对账 Cron"
                  description="保留现有渠道对账任务，与原始账冻结分开。"
                >
                  <Input
                    value={form.scheduler.dailyReconcileCron}
                    onChange={(e) =>
                      setForm((prev) =>
                        prev
                          ? { ...prev, scheduler: { ...prev.scheduler, dailyReconcileCron: e.target.value } }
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

              <details className="mt-3 rounded-lg border border-border/70 bg-background/60 p-3">
                <summary className="cursor-pointer text-sm font-medium text-foreground">自适应健康阈值</summary>
                <div className="mt-3 grid gap-3 md:grid-cols-2 xl:grid-cols-4">
                  <InlineSwitch
                    id="adaptive-enabled"
                    label="启用自适应调度"
                    description="按健康阈值调整优先级、暂停和恢复。"
                    checked={form.scheduler.adaptive.enabled}
                    onCheckedChange={(enabled) =>
                      setForm((prev) =>
                        prev
                          ? {
                              ...prev,
                              scheduler: {
                                ...prev.scheduler,
                                adaptive: { ...prev.scheduler.adaptive, enabled },
                              },
                            }
                          : prev,
                      )
                    }
                  />
                  <Field label="运行模式" description="observe 只观察；其他模式才会执行自动动作。">
                    <Select
                      value={form.scheduler.adaptive.mode}
                      onValueChange={(mode) =>
                        setForm((prev) =>
                          prev
                            ? {
                                ...prev,
                                scheduler: {
                                  ...prev.scheduler,
                                  adaptive: {
                                    ...prev.scheduler.adaptive,
                                    mode: mode as SystemAdaptiveDispatchConfig["mode"],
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
                        <SelectItem value="observe">observe · 观察演练</SelectItem>
                        <SelectItem value="priority">priority · 调整优先级</SelectItem>
                        <SelectItem value="full">full · 完整自动动作</SelectItem>
                      </SelectContent>
                    </Select>
                  </Field>
                  <Field label="优先级策略" description="只影响自适应计算，不改账号手工优先级。">
                    <Select
                      value={form.scheduler.adaptive.priorityProfile}
                      onValueChange={(priorityProfile) =>
                        setForm((prev) =>
                          prev
                            ? {
                                ...prev,
                                scheduler: {
                                  ...prev.scheduler,
                                  adaptive: {
                                    ...prev.scheduler.adaptive,
                                    priorityProfile: priorityProfile as SystemAdaptiveDispatchConfig["priorityProfile"],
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
                        <SelectItem value="balanced">balanced · 平衡</SelectItem>
                        <SelectItem value="profit">profit · 利润优先</SelectItem>
                        <SelectItem value="performance">performance · 稳定优先</SelectItem>
                      </SelectContent>
                    </Select>
                  </Field>
                  <Field label="执行 Cron">
                    <Input
                      value={form.scheduler.adaptive.cron}
                      onChange={(e) =>
                        setForm((prev) =>
                          prev
                            ? {
                                ...prev,
                                scheduler: {
                                  ...prev.scheduler,
                                  adaptive: { ...prev.scheduler.adaptive, cron: e.target.value },
                                },
                              }
                            : prev,
                        )
                      }
                    />
                  </Field>
                </div>
                <div className="mt-3 grid gap-3 md:grid-cols-2 xl:grid-cols-4">
                  <InlineSwitch
                    id="adaptive-auto-priority"
                    label="自动调整优先级"
                    description="允许健康状态改变账号调度优先级。"
                    checked={form.scheduler.adaptive.autoPriority}
                    onCheckedChange={(autoPriority) =>
                      setForm((prev) =>
                        prev
                          ? {
                              ...prev,
                              scheduler: {
                                ...prev.scheduler,
                                adaptive: { ...prev.scheduler.adaptive, autoPriority },
                              },
                            }
                          : prev,
                      )
                    }
                  />
                  <InlineSwitch
                    id="adaptive-auto-pause"
                    label="自动暂停风险账号"
                    description="错误阶梯命中后暂停对应账号或分组。"
                    checked={form.scheduler.adaptive.autoPause}
                    onCheckedChange={(autoPause) =>
                      setForm((prev) =>
                        prev
                          ? {
                              ...prev,
                              scheduler: {
                                ...prev.scheduler,
                                adaptive: { ...prev.scheduler.adaptive, autoPause },
                              },
                            }
                          : prev,
                      )
                    }
                  />
                  <InlineSwitch
                    id="adaptive-auto-recover"
                    label="自动恢复账号"
                    description="恢复窗口达标后解除自动暂停。"
                    checked={form.scheduler.adaptive.autoRecover}
                    onCheckedChange={(autoRecover) =>
                      setForm((prev) =>
                        prev
                          ? {
                              ...prev,
                              scheduler: {
                                ...prev.scheduler,
                                adaptive: { ...prev.scheduler.adaptive, autoRecover },
                              },
                            }
                          : prev,
                      )
                    }
                  />
                  <InlineSwitch
                    id="adaptive-queue-guard"
                    label="队列保护"
                    description="队列过深时降低自动调度动作的激进程度。"
                    checked={form.scheduler.adaptive.queueGuardEnabled}
                    onCheckedChange={(queueGuardEnabled) =>
                      setForm((prev) =>
                        prev
                          ? {
                              ...prev,
                              scheduler: {
                                ...prev.scheduler,
                                adaptive: { ...prev.scheduler.adaptive, queueGuardEnabled },
                              },
                            }
                          : prev,
                      )
                    }
                  />
                </div>
                <div className="mt-3 grid gap-3 sm:grid-cols-2 lg:grid-cols-4">
                  <CompactNumberField
                    label="每组最少可用账号"
                    value={form.scheduler.adaptive.minAvailablePerGroup}
                    min={1}
                    onChange={(minAvailablePerGroup) => updateAdaptiveNumber("minAvailablePerGroup", minAvailablePerGroup)}
                  />
                  <CompactNumberField
                    label="队列深度阈值"
                    value={form.scheduler.adaptive.queueDepthThreshold}
                    min={1}
                    onChange={(queueDepthThreshold) => updateAdaptiveNumber("queueDepthThreshold", queueDepthThreshold)}
                  />
                  <InlineSwitch
                    id="adaptive-emergency-manual"
                    label="允许手动应急"
                    description="保留人工临时干预入口。"
                    checked={form.scheduler.adaptive.emergencyManual}
                    onCheckedChange={(emergencyManual) =>
                      setForm((prev) =>
                        prev
                          ? {
                              ...prev,
                              scheduler: {
                                ...prev.scheduler,
                                adaptive: { ...prev.scheduler.adaptive, emergencyManual },
                              },
                            }
                          : prev,
                      )
                    }
                  />
                  <InlineSwitch
                    id="adaptive-emergency-auto"
                    label="启用自动应急"
                    description="生产环境建议保持关闭，避免大范围自动动作。"
                    checked={form.scheduler.adaptive.emergencyAuto}
                    onCheckedChange={(emergencyAuto) =>
                      setForm((prev) =>
                        prev
                          ? {
                              ...prev,
                              scheduler: {
                                ...prev.scheduler,
                                adaptive: { ...prev.scheduler.adaptive, emergencyAuto },
                              },
                            }
                          : prev,
                      )
                    }
                  />
                </div>
                {ADAPTIVE_SETTING_GROUPS.map((group) => (
                  <div key={group.title} className="mt-3 border-t border-border/60 pt-3">
                    <p className="mb-2 text-xs font-semibold text-foreground">{group.title}</p>
                    <div className="grid gap-3 sm:grid-cols-2 lg:grid-cols-3 xl:grid-cols-5">
                      {group.fields.map((field) => (
                        <CompactNumberField
                          key={field.key}
                          label={field.label}
                          value={form.scheduler.adaptive[field.key]}
                          min={field.min}
                          max={field.max}
                          step={field.step}
                          onChange={(value) => updateAdaptiveNumber(field.key, value)}
                        />
                      ))}
                    </div>
                  </div>
                ))}
              </details>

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
