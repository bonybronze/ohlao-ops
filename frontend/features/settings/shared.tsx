import {
  Bell,
  Clock3,
  Database,
  Globe2,
  Mail,
  MessageSquare,
  MonitorCog,
  Network,
  Archive,
  Send,
  Server,
  ShieldCheck,
  Webhook,
} from "lucide-react"
import type { LucideIcon } from "lucide-react"
import { cnyMoney, decimal, money } from "@/lib/format"
import type {
  CaptchaConfig,
  NotificationChannel,
  NotificationChannelType,
  NotificationEvent,
  SchedulerPriorityPreset,
  SystemAdaptiveDispatchConfig,
  SystemConfig,
} from "@/lib/api-types"

export function num(v: string) {
  return Number(v || 0);
}

export interface ProxyTestResult {
  ok: boolean;
  latency_ms: number;
  ip: string;
  provider: string;
  error?: string;
}

export const SYSTEM_SETTING_SCOPES = [
  { value: "basic", label: "基础", hint: "标题与版本", icon: MonitorCog },
  { value: "auth", label: "登录", hint: "账号与令牌", icon: ShieldCheck },
  { value: "scheduler", label: "调度", hint: "采集与保留", icon: Clock3 },
  { value: "notify-policy", label: "策略", hint: "告警阈值", icon: Bell },
  { value: "upstream", label: "上游", hint: "连接、多站与账务", icon: Server },
  { value: "proxy", label: "代理", hint: "出口与测速", icon: Network },
  { value: "backup", label: "备份", hint: "OPS 数据", icon: Archive },
] as const;

export type SystemSettingScope = (typeof SYSTEM_SETTING_SCOPES)[number]["value"];

export type AdaptiveNumberKey = {
  [K in keyof SystemAdaptiveDispatchConfig]-?: SystemAdaptiveDispatchConfig[K] extends number ? K : never
}[keyof SystemAdaptiveDispatchConfig];

export const ADAPTIVE_SETTING_GROUPS: Array<{
  title: string;
  fields: Array<{
    key: AdaptiveNumberKey;
    label: string;
    min?: number;
    max?: number;
    step?: number;
  }>;
}> = [
  {
    title: "错误阶梯",
    fields: [
      { key: "minRequests1m", label: "1分钟最少请求", min: 1 },
      { key: "observeErrors1m", label: "观察错误数", min: 1 },
      { key: "observeErrorRate", label: "观察错误率", min: 0.01, max: 1, step: 0.01 },
      { key: "degradeErrors1m", label: "降级错误数", min: 1 },
      { key: "degradeErrorRate", label: "降级错误率", min: 0.01, max: 1, step: 0.01 },
      { key: "openErrors1m", label: "临停错误数", min: 1 },
      { key: "openErrorRate", label: "临停错误率", min: 0.01, max: 1, step: 0.01 },
      { key: "degradeConsecutive", label: "连续降级次数", min: 1 },
      { key: "openConsecutive", label: "连续临停次数", min: 1 },
    ],
  },
  {
    title: "速度与恢复",
    fields: [
      { key: "shortSlowMinRequests1m", label: "短慢最少请求", min: 1 },
      { key: "shortSlowTTFTP90Ms", label: "短慢 P90 (ms)", min: 1 },
      { key: "longSlowMinRequests15m", label: "长慢最少请求", min: 1 },
      { key: "longSlowTTFTP90Ms", label: "长慢 P90 (ms)", min: 1 },
      { key: "probeSuccesses1m", label: "探测成功数", min: 1 },
      { key: "stableSuccesses15m", label: "稳定成功数", min: 1 },
      { key: "recoveryErrorRate15m", label: "恢复错误率", min: 0.01, max: 1, step: 0.01 },
      { key: "confirmationSeconds", label: "确认窗口 (秒)", min: 1 },
      { key: "cooldownSeconds", label: "冷却秒数", min: 1 },
    ],
  },
  {
    title: "倍率守卫",
    fields: [
      { key: "rateGuardRecoveryMargin", label: "恢复差额阈值", min: 0.001, max: 100, step: 0.001 },
    ],
  },
  {
    title: "调度档位",
    fields: [
      { key: "observePriority", label: "观察优先级", min: 1, max: 999 },
      { key: "degradedPriority", label: "降级优先级", min: 1, max: 999 },
      { key: "openPriority", label: "临停优先级", min: 1, max: 999 },
      { key: "runTimeoutSeconds", label: "单轮超时秒数", min: 1 },
    ],
  },
];

export const DEFAULT_PRIORITY_PRESETS: SchedulerPriorityPreset[] = [
  { label: "保供", priority: 1 },
  { label: "高优先", priority: 20 },
  { label: "正常", priority: 100 },
  { label: "观察", priority: 300 },
  { label: "备用", priority: 999 },
];

export const NOTIFICATION_EVENT_GROUPS: Array<{ id: string; label: string; events: NotificationEvent[] }> = [
  {
    id: "balance_low",
    label: "使用中渠道余额不足",
    events: ["balance_low"],
  },
  {
    id: "balance_burn_rate",
    label: "使用中渠道余额下降过快",
    events: ["balance_burn_rate_high"],
  },
  {
    id: "active_group_balance",
    label: "使用中分组额度不足/耗尽",
    events: ["active_group_balance_risk"],
  },
  {
    id: "scheduler_health",
    label: "调度健康",
    events: ["scheduler_key_error_rate_high"],
  },
  {
    id: "rate_changed",
    label: "倍率变化/倒挂",
    events: ["rate_changed", "rate_margin_inverted", "rate_guard_paused", "rate_guard_recovered", "rate_auto_adjusted"],
  },
  {
    id: "rate_group_changed",
    label: "分组变动",
    events: ["rate_structure_changed", "rate_added", "rate_removed"],
  },
  { id: "announcement", label: "上游公告", events: ["announcement"] },
  { id: "login_failed", label: "登录失败", events: ["login_failed"] },
  { id: "captcha_failed", label: "验证码失败", events: ["captcha_failed"] },
  { id: "monitor_failed", label: "采集失败", events: ["monitor_failed"] },
  {
    id: "subscription_notice",
    label: "订阅通知",
    events: [
      "subscription_daily_remaining_low",
      "subscription_weekly_remaining_low",
      "subscription_monthly_remaining_low",
      "subscription_expiring",
    ],
  },
  {
    id: "security_guard",
    label: "安全防护告警（DDoS/爆破/资金/支付/注册）",
    events: [
      "security_alert",
      "security_fund_anomaly",
      "security_traffic_attack",
    ],
  },
  {
    id: "autopilot_stop_loss",
    label: "智能调控止损（暗涨熔断/删号失效/单上游/补位/套利）",
    events: [
      "real_cost_surge_paused",
      "upstream_key_invalidated",
      "group_redundancy_degraded",
      "autopilot_standby_promoted",
      "model_catalog_drift",
      "arbitrage_opportunity",
      "autopilot_blast_breaker",
    ],
  },
  {
    id: "autopilot_digest",
    label: "定时值班简报（早间值班/晚间经营快报）",
    events: ["daily_autopilot_digest"],
  },
];

export function validateSystemConfig(config: SystemConfig | null) {
  if (!config) return ["配置尚未加载完成"];

  const errors: string[] = [];
  const scheduler = config.scheduler;
  const adaptive = scheduler.adaptive;
  const notifications = config.notifications;

  if (!Number.isInteger(scheduler.concurrency) || scheduler.concurrency < 1 || scheduler.concurrency > 32) {
    errors.push("调度并发数必须是 1 到 32 的整数");
  }
  if (scheduler.cpuGuard.cpuThreshold < 0 || scheduler.cpuGuard.cpuThreshold > 100) {
    errors.push("CPU Guard 阈值必须在 0 到 100 之间");
  }
  if (scheduler.cpuGuard.loadThreshold < 0 || scheduler.cpuGuard.intervalSeconds < 0 || scheduler.cpuGuard.cooldownSeconds < 0) {
    errors.push("CPU Guard 的间隔、负载阈值和冷却时间不能为负数");
  }

  const adaptiveRates = [adaptive.observeErrorRate, adaptive.degradeErrorRate, adaptive.openErrorRate];
  if (adaptiveRates.some((value) => value < 0 || value > 1)) {
    errors.push("自适应错误率必须在 0 到 1 之间");
  }
  if (adaptive.observeErrorRate > 0 && adaptive.degradeErrorRate > 0 && adaptive.observeErrorRate > adaptive.degradeErrorRate) {
    errors.push("观察错误率不能高于降级错误率");
  }
  if (adaptive.degradeErrorRate > 0 && adaptive.openErrorRate > 0 && adaptive.degradeErrorRate > adaptive.openErrorRate) {
    errors.push("降级错误率不能高于临停错误率");
  }
  if (adaptive.observeErrors1m > 0 && adaptive.degradeErrors1m > 0 && adaptive.observeErrors1m > adaptive.degradeErrors1m) {
    errors.push("观察错误数不能高于降级错误数");
  }
  if (adaptive.degradeErrors1m > 0 && adaptive.openErrors1m > 0 && adaptive.degradeErrors1m > adaptive.openErrors1m) {
    errors.push("降级错误数不能高于临停错误数");
  }
  if (adaptive.observePriority > 0 && adaptive.degradedPriority > 0 && adaptive.observePriority > adaptive.degradedPriority) {
    errors.push("观察优先级不能高于降级优先级");
  }
  if (adaptive.degradedPriority > 0 && adaptive.openPriority > 0 && adaptive.degradedPriority > adaptive.openPriority) {
    errors.push("降级优先级不能高于临停优先级");
  }

  if (notifications.minChangePct < 0 || notifications.minChangePct > 100) {
    errors.push("倍率变化过滤百分比必须在 0 到 100 之间");
  }
  if (notifications.sendMaxAttempts < 1 || notifications.sendMaxAttempts > 10) {
    errors.push("通知最大重试次数必须在 1 到 10 之间");
  }
  if (config.proxy.enabled && (!config.proxy.host.trim() || config.proxy.port < 1 || config.proxy.port > 65535)) {
    errors.push("启用全局代理时必须填写有效的主机和端口");
  }
  if (config.backup.remote.enabled) {
    const remote = config.backup.remote;
    if (!remote.endpoint.trim() || !remote.bucket.trim() || !remote.accessKeyID.trim() || (!remote.secretAccessKey.trim() && !remote.secretAccessKeyConfigured)) {
      errors.push("启用远端备份时必须填写 Endpoint、Bucket 和访问密钥");
    }
  }

  return errors;
}

export function scopeSnapshot(config: SystemConfig | null, scope: SystemSettingScope) {
  if (!config) return null;
  switch (scope) {
    case "basic":
      return config.app;
    case "auth":
      return config.auth;
    case "scheduler":
      return config.scheduler;
    case "notify-policy":
      return config.notifications;
    case "upstream":
      return { upstream: config.upstream, accounting: config.accounting };
    case "proxy":
      return config.proxy;
    case "backup":
      return config.backup;
    default:
      return config;
  }
}

export function priorityPresetRows(rows?: SchedulerPriorityPreset[]) {
  return rows && rows.length > 0 ? rows : DEFAULT_PRIORITY_PRESETS;
}

export function EmptyLine({ text }: { text: string }) {
  return <p className="text-sm text-muted-foreground">{text}</p>;
}

export function typeLabel(type: NotificationChannelType) {
  const map: Partial<Record<NotificationChannelType, string>> = {
    telegram: "Telegram",
    webhook: "Webhook",
    email: "邮件",
    wecom: "企业微信",
    dingtalk: "钉钉",
    feishu: "飞书",
    pushplus: "PushPlus",
    serverchan: "Server酱",
  };
  return map[type] ?? type;
}

export function captchaLabel(type: CaptchaConfig["type"]) {
  const map: Record<CaptchaConfig["type"], string> = {
    capsolver: "CapSolver",
    "2captcha": "2Captcha",
    anticaptcha: "AntiCaptcha",
    yescaptcha: "YesCaptcha",
  };
  return map[type] ?? type;
}

export function normalizeCaptchaUnit(unit?: string | null, type?: CaptchaConfig["type"], currency?: string | null): "usd" | "cny" | "points" {
  const candidates = [currency, unit];
  for (const raw of candidates) {
    const normalized = (raw ?? "").trim().toLowerCase();
    if (normalized === "cny" || normalized === "rmb") return "cny";
    if (normalized === "points" || normalized === "point") return "points";
    if (normalized === "usd") return "usd";
  }
  return type === "yescaptcha" ? "points" : "usd";
}

export function captchaCurrencyBadgeLabel(item: CaptchaConfig) {
  const unit = normalizeCaptchaUnit(item.balance_unit, item.type, item.currency);
  if (unit === "cny") return "CNY ¥";
  if (unit === "points") return "点数";
  return "USD $";
}

export function formatCaptchaBalance(item: CaptchaConfig) {
  if (item.last_balance == null) return "—";
  const unit = normalizeCaptchaUnit(item.balance_unit, item.type, item.currency);
  return formatCaptchaSpendValue(item.last_balance, unit);
}

export function formatCaptchaBalanceSummary(items: CaptchaConfig[]) {
  const candidates = items.some((item) => item.enabled && item.last_balance != null)
    ? items.filter((item) => item.enabled && item.last_balance != null)
    : items.filter((item) => item.last_balance != null);
  if (candidates.length === 0) return "未获取";
  const totals = new Map<"usd" | "cny" | "points", number>();
  for (const item of candidates) {
    const unit = normalizeCaptchaUnit(item.balance_unit, item.type, item.currency);
    totals.set(unit, (totals.get(unit) ?? 0) + (item.last_balance ?? 0));
  }
  const order: Array<"usd" | "cny" | "points"> = ["usd", "cny", "points"];
  return order
    .filter((unit) => totals.has(unit))
    .map((unit) => formatCaptchaSpendValue(totals.get(unit), unit))
    .join(" / ");
}

export function formatBytes(value: number) {
  if (!Number.isFinite(value) || value <= 0) return "0 B";
  const units = ["B", "KB", "MB", "GB"];
  let size = value;
  let index = 0;
  while (size >= 1024 && index < units.length - 1) {
    size /= 1024;
    index += 1;
  }
  return `${size >= 10 || index === 0 ? size.toFixed(0) : size.toFixed(1)} ${units[index]}`;
}

export function compactPath(path?: string) {
  if (!path) return "—";
  const normalized = path.replace(/\\/g, "/");
  const parts = normalized.split("/").filter(Boolean);
  if (parts.length <= 3) return normalized;
  return `.../${parts.slice(-3).join("/")}`;
}

export function previewBackupObjectPath(form: SystemConfig) {
  const bucket = form.backup.remote.bucket || "<bucket>";
  const prefix = cleanObjectPrefix(form.backup.remote.prefix || "backups/ops-self");
  const sample = "ohlao-ops-backup-YYYYMMDD-HHMMSS.tar.gz";
  return [bucket, prefix, sample].filter(Boolean).join("/");
}

export function cleanObjectPrefix(prefix: string) {
  return prefix
    .trim()
    .replace(/^\/+|\/+$/g, "")
    .replace(/\/{2,}/g, "/");
}

export function captchaSpendUnit(item: CaptchaConfig) {
  return normalizeCaptchaUnit(item.spend?.spend_unit || item.balance_unit, item.type, item.currency);
}

export function captchaSpendHint(item: CaptchaConfig) {
  if (!item.spend || item.spend.samples < 2) return "等待快照";
  return "无扣费";
}

export function formatCaptchaSpendValue(value: number | null | undefined, unit: string) {
  if (value == null || !Number.isFinite(value)) return "—";
  const normalized = unit.trim().toLowerCase();
  if (normalized === "points" || normalized === "point") return `${decimal(value, 0)} 点`;
  if (normalized === "cny" || normalized === "rmb") return cnyMoney(value, { precise: true });
  return money(value, { precise: true });
}

export function formatCaptchaSpendSummary(items: CaptchaConfig[], key: "today_spend" | "seven_day_spend" | "total_spend") {
  if (items.length === 0) return "—";
  const totals = new Map<"usd" | "cny" | "points", number>();
  let hasStats = false;
  for (const item of items) {
    const unit = captchaSpendUnit(item);
    const value = item.spend?.[key];
    if (value != null && Number.isFinite(value)) {
      hasStats = true;
      totals.set(unit, (totals.get(unit) ?? 0) + value);
    }
  }
  if (!hasStats) return "等待快照";
  const order: Array<"usd" | "cny" | "points"> = ["usd", "cny", "points"];
  return order
    .filter((unit) => totals.has(unit))
    .map((unit) => formatCaptchaSpendValue(totals.get(unit), unit))
    .join(" / ");
}

export function notifyIcon(type: NotificationChannelType) {
  const map: Partial<Record<NotificationChannelType, typeof Send>> = {
    telegram: Send,
    webhook: Send,
    email: Send,
    wecom: Send,
    dingtalk: Send,
    feishu: Send,
    pushplus: Send,
    serverchan: Send,
  };
  return map[type] ?? Send;
}

export interface ParsedNotificationSubscription {
  channel_ids?: number[];
  channel_id?: number;
  active_only?: boolean;
  events?: NotificationEvent[];
  mode?: "all" | "groups";
  groups?: string[];
}

export function parseNotificationSubscriptions(raw?: string): ParsedNotificationSubscription[] {
  if (!raw || raw === "null") return [];
  try {
    const arr = JSON.parse(raw) as ParsedNotificationSubscription[];
    return Array.isArray(arr) ? arr : [];
  } catch {
    return [];
  }
}

export function subscriptionChannelIDs(item: ParsedNotificationSubscription) {
  if (Array.isArray(item.channel_ids) && item.channel_ids.length > 0) return item.channel_ids;
  return item.channel_id ? [item.channel_id] : [];
}

export function subscriptionEventLabels(raw?: string) {
  const subs = parseNotificationSubscriptions(raw);
  if (subs.length === 0) return ["全部消息"];
  const selected = new Set<NotificationEvent>();
  let hasAllEvents = false;
  for (const sub of subs) {
    if (!sub.events || sub.events.length === 0) {
      hasAllEvents = true;
      break;
    }
    for (const event of sub.events) selected.add(event);
  }
  if (hasAllEvents) return NOTIFICATION_EVENT_GROUPS.map((group) => group.label);
  const labels = NOTIFICATION_EVENT_GROUPS
    .filter((group) => group.events.some((event) => selected.has(event)))
    .map((group) => group.label);
  return labels.length > 0 ? labels : ["未选择消息"];
}

export function subscriptionScopeText(raw?: string) {
  const subs = parseNotificationSubscriptions(raw);
  if (subs.length === 0) return "全部渠道 · 全部消息";
  const channelIDs = new Set<number>();
  let activeOnly = true;
  let groupRules = 0;
  for (const sub of subs) {
    for (const id of subscriptionChannelIDs(sub)) channelIDs.add(id);
    if (sub.active_only === false) activeOnly = false;
    if (sub.mode === "groups") groupRules += 1;
  }
  const parts = [`${subs.length} 条规则`, `${channelIDs.size} 个渠道`];
  parts.push(activeOnly ? "仅启用中" : "含关闭渠道");
  if (groupRules > 0) parts.push(`${groupRules} 条分组规则`);
  return parts.join(" · ");
}

export function countRoutedEventGroups(channels: NotificationChannel[]) {
  const events = new Set<NotificationEvent>();
  for (const channel of channels) {
    if (!channel.enabled) continue;
    const subs = parseNotificationSubscriptions(channel.subscriptions);
    if (subs.length === 0) return NOTIFICATION_EVENT_GROUPS.length;
    for (const sub of subs) {
      if (!sub.events || sub.events.length === 0) return NOTIFICATION_EVENT_GROUPS.length;
      for (const event of sub.events) events.add(event);
    }
  }
  return NOTIFICATION_EVENT_GROUPS.filter((group) =>
    group.events.some((event) => events.has(event)),
  ).length;
}
