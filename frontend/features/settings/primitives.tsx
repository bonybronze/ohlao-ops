"use client"

import type { ReactNode } from "react"
import { Link } from "react-router-dom"
import { ArrowUpRight, Bell, KeyRound, Network, type LucideIcon } from "lucide-react"
import { Input } from "@/components/ui/input"
import { Label } from "@/components/ui/label"
import { EmptyState } from "@/components/ui/state-feedback"
import { Switch } from "@/components/ui/switch"
import { cn } from "@/lib/utils"
import {
  SYSTEM_SETTING_SCOPES,
  type SystemSettingScope,
} from "@/features/settings/shared"

export function Field({
  label,
  description,
  children,
}: {
  label: string;
  description?: string;
  children: React.ReactNode;
}) {
  return (
    <div className="min-w-0 space-y-1.5">
      <div className="space-y-1">
        <Label className="text-xs font-medium text-foreground">{label}</Label>
        {description ? (
          <p className="text-[0.75rem] leading-5 text-muted-foreground break-words">
            {description}
          </p>
        ) : null}
      </div>
      {children}
    </div>
  );
}

export function CompactNumberField({
  label,
  value,
  min,
  max,
  step = 1,
  disabled = false,
  onChange,
}: {
  label: string;
  value: number;
  min?: number;
  max?: number;
  step?: number;
  disabled?: boolean;
  onChange: (value: number) => void;
}) {
  return (
    <Field label={label}>
      <Input
        type="number"
        value={String(value)}
        min={min}
        max={max}
        step={step}
        disabled={disabled}
        onChange={(event) => onChange(Number(event.target.value || 0))}
      />
    </Field>
  );
}

export function SystemSettingsScopeTabs({
  value,
  onChange,
  dirtyScopes,
  activeSection = "system",
  onSelectSection,
  notificationHint,
  captchaHint,
  adaptiveStatusText,
  configStatusText,
  configPending = false,
}: {
  value: SystemSettingScope;
  onChange: (value: SystemSettingScope) => void;
  dirtyScopes?: Partial<Record<SystemSettingScope, boolean>>;
  activeSection?: "system" | "notifications" | "captcha";
  onSelectSection?: (tab: "system" | "notifications" | "captcha", scope?: SystemSettingScope) => void;
  notificationHint?: string;
  captchaHint?: string;
  adaptiveStatusText?: string;
  configStatusText?: string;
  configPending?: boolean;
}) {
  const scopeByValue = new Map(SYSTEM_SETTING_SCOPES.map((item) => [item.value, item]))

  type NavEntry =
    | { kind: "scope"; scope: SystemSettingScope; label: string; hint: string; icon: LucideIcon }
    | { kind: "tab"; tab: "notifications" | "captcha"; label: string; hint: string; icon: LucideIcon }

  const pickScope = (scope: SystemSettingScope, labelOverride?: string): NavEntry => {
    const meta = scopeByValue.get(scope)!
    return {
      kind: "scope",
      scope,
      label: labelOverride ?? meta.label,
      hint: meta.hint,
      icon: meta.icon as LucideIcon,
    }
  }

  const navGroups: Array<{ title: string; items: NavEntry[] }> = [
    {
      title: "系统运行",
      items: [
        pickScope("basic", "基础概览"),
        pickScope("auth", "登录安全"),
        pickScope("scheduler", "调度与自愈"),
        pickScope("upstream", "上游与账务"),
      ],
    },
    {
      title: "告警与风控",
      items: [
        pickScope("notify-policy", "通知策略"),
        {
          kind: "tab",
          tab: "notifications",
          label: "通知渠道",
          hint: notificationHint || "订阅与出口",
          icon: Bell,
        },
        {
          kind: "tab",
          tab: "captcha",
          label: "验证码服务",
          hint: captchaHint || "余额与自动过码",
          icon: KeyRound,
        },
      ],
    },
    {
      title: "网络与数据",
      items: [
        pickScope("proxy", "代理设置"),
        pickScope("backup", "备份与恢复"),
      ],
    },
  ]

  const flatItems = navGroups.flatMap((g) => g.items)

  const isEntryActive = (entry: NavEntry) =>
    entry.kind === "scope"
      ? activeSection === "system" && value === entry.scope
      : activeSection === entry.tab

  const handleSelectEntry = (entry: NavEntry) => {
    if (entry.kind === "scope") {
      onChange(entry.scope)
      onSelectSection?.("system", entry.scope)
    } else {
      onSelectSection?.(entry.tab)
    }
  }

  return (
    <>
      {/* 移动端与平板：横向分组胶囊导航 */}
      <nav
        aria-label="系统设置分类"
        className="ops-surface flex flex-col gap-2 rounded-[var(--ui-panel-radius)] border p-2 lg:hidden"
      >
        <div className="flex flex-wrap items-center gap-1">
          {flatItems.map((entry) => {
            const Icon = entry.icon
            const active = isEntryActive(entry)
            const dirty = entry.kind === "scope" && Boolean(dirtyScopes?.[entry.scope])
            return (
              <button
                key={entry.kind === "scope" ? entry.scope : entry.tab}
                type="button"
                title={entry.hint}
                onClick={() => handleSelectEntry(entry)}
                className={cn(
                  "group inline-flex shrink-0 items-center gap-1.5 rounded-[var(--ui-radius)] border px-2.5 py-1.5 text-xs font-medium transition-all",
                  active
                    ? "border-brand/35 bg-brand text-brand-foreground shadow-xs"
                    : "border-transparent bg-transparent text-muted-foreground hover:border-border/70 hover:bg-background/70 hover:text-foreground",
                )}
              >
                <Icon className="size-3.5 shrink-0" />
                <span>{entry.label}</span>
                {dirty ? (
                  <span className="size-1.5 shrink-0 rounded-full bg-warning" title="本节有未保存修改" />
                ) : null}
              </button>
            )
          })}
        </div>
      </nav>

      {/* 桌面端：左侧清晰分组 Rail */}
      <aside
        aria-label="系统设置分组导航"
        className="ops-surface hidden w-[232px] shrink-0 flex-col justify-between gap-3 rounded-[var(--ui-panel-radius)] border p-2.5 lg:sticky lg:top-3 lg:flex lg:self-start"
      >
        <div className="space-y-3.5">
          {navGroups.map((group) => (
            <div key={group.title} className="space-y-1">
              <p className="px-2.5 text-[11px] font-semibold tracking-wide text-muted-foreground/85">
                {group.title}
              </p>
              <div className="space-y-0.5">
                {group.items.map((entry) => {
                  const Icon = entry.icon
                  const active = isEntryActive(entry)
                  const dirty = entry.kind === "scope" && Boolean(dirtyScopes?.[entry.scope])
                  return (
                    <button
                      key={entry.kind === "scope" ? entry.scope : entry.tab}
                      type="button"
                      onClick={() => handleSelectEntry(entry)}
                      className={cn(
                        "group flex w-full items-start gap-2.5 rounded-[var(--ui-radius)] border px-2.5 py-2 text-left transition-all",
                        active
                          ? "border-brand/30 bg-brand/10 text-foreground shadow-2xs"
                          : "border-transparent bg-transparent text-muted-foreground hover:border-border/60 hover:bg-background/60 hover:text-foreground",
                      )}
                    >
                      <Icon
                        className={cn(
                          "mt-0.5 size-3.5 shrink-0",
                          active ? "text-brand" : "text-muted-foreground group-hover:text-foreground",
                        )}
                      />
                      <span className="min-w-0 flex-1">
                        <span className="flex items-center justify-between gap-1.5 text-xs font-medium leading-tight">
                          <span className="truncate">{entry.label}</span>
                          {dirty ? (
                            <span className="size-1.5 shrink-0 rounded-full bg-warning" title="本节有未保存修改" />
                          ) : null}
                        </span>
                        <span className="mt-0.5 block truncate text-[11px] text-muted-foreground/90">
                          {entry.hint}
                        </span>
                      </span>
                    </button>
                  )
                })}
              </div>
            </div>
          ))}
        </div>

        <div className="space-y-2 border-t border-border/65 pt-2.5 text-[11px]">
          <Link
            to="/proxy-pools"
            className="flex items-center justify-between rounded-[var(--ui-radius)] border border-border/60 bg-background/55 px-2.5 py-1.5 text-muted-foreground transition-colors hover:border-border hover:text-foreground"
          >
            <span className="inline-flex items-center gap-1.5">
              <Network className="size-3.5 text-brand" />
              出站代理池管理
            </span>
            <ArrowUpRight className="size-3" />
          </Link>

          {(adaptiveStatusText || configStatusText) ? (
            <div className="space-y-1.5 rounded-[var(--ui-radius)] border border-border/60 bg-muted/25 px-2.5 py-2">
              {adaptiveStatusText ? (
                <div className="flex items-center justify-between gap-2 text-muted-foreground">
                  <span>动态调度</span>
                  <span className="font-mono font-semibold text-foreground">{adaptiveStatusText}</span>
                </div>
              ) : null}
              {configStatusText ? (
                <div className="flex items-center justify-between gap-2 text-muted-foreground">
                  <span>配置状态</span>
                  <span
                    className={cn(
                      "font-medium",
                      configPending ? "text-warning" : "text-success",
                    )}
                  >
                    {configStatusText}
                  </span>
                </div>
              ) : null}
            </div>
          ) : null}
        </div>
      </aside>
    </>
  );
}

export function SectionCard({
  icon,
  title,
  description,
  action,
  className,
  children,
}: {
  icon: React.ReactNode;
  title: string;
  description: string;
  action?: React.ReactNode;
  className?: string;
  children: React.ReactNode;
}) {
  return (
    <section className={cn("ops-surface rounded-[var(--ui-panel-radius)] border p-3 shadow-none sm:p-4", className)}>
      <div className="mb-3.5 flex flex-col gap-2 sm:flex-row sm:items-start sm:justify-between">
        <div className="space-y-1">
          <div className="flex items-center gap-2 text-sm font-semibold text-foreground">
            {icon}
            {title}
          </div>
          <p className="max-w-2xl text-xs leading-5 text-muted-foreground">
            {description}
          </p>
        </div>
        {action}
      </div>
      {children}
    </section>
  );
}

export function InlineSwitch({
  id,
  label,
  description,
  checked,
  disabled,
  onCheckedChange,
}: {
  id: string;
  label: string;
  description: string;
  checked: boolean;
  disabled?: boolean;
  onCheckedChange: (checked: boolean) => void;
}) {
  return (
    <div className="flex items-start justify-between gap-3 rounded-lg border border-border bg-background/90 px-3 py-2.5">
      <div className="space-y-1">
        <Label htmlFor={id} className="text-sm font-medium text-foreground">
          {label}
        </Label>
        <p className="text-[0.75rem] leading-5 text-muted-foreground">
          {description}
        </p>
      </div>
      <Switch id={id} checked={checked} disabled={disabled} onCheckedChange={onCheckedChange} />
    </div>
  );
}

export function NoteBox({
  title,
  children,
}: {
  title: string;
  children: React.ReactNode;
}) {
  return (
    <div className="rounded-[var(--ui-radius)] border border-border/75 bg-background/60 px-4 py-3 text-sm text-muted-foreground">
      <p className="text-xs font-semibold text-foreground">
        {title}
      </p>
      <p className="mt-1 leading-6">{children}</p>
    </div>
  );
}

export function StatusBox({
  title,
  value,
  hint,
  danger = false,
}: {
  title: string;
  value: string;
  hint: string;
  danger?: boolean;
}) {
  return (
    <div className="rounded-[var(--ui-radius)] border border-border bg-background px-3 py-2.5">
      <p className="text-[0.75rem] text-muted-foreground">{title}</p>
      <p
        className={cn(
          "mt-1 text-sm font-semibold",
          danger ? "text-destructive" : "text-foreground",
        )}
      >
        {value}
      </p>
      <p className="mt-1 text-[0.75rem] text-muted-foreground">{hint}</p>
    </div>
  );
}

export function MiniMetric({
  title,
  value,
  hint,
  danger = false,
  tone,
}: {
  title: string;
  value: string;
  hint?: string;
  danger?: boolean;
  tone?: "default" | "success" | "warning" | "danger" | "brand";
}) {
  const resolvedTone = tone ?? (danger ? "danger" : "default");
  const valueClass =
    resolvedTone === "danger"
      ? "text-destructive"
      : resolvedTone === "success"
        ? "text-success"
        : resolvedTone === "warning"
          ? "text-warning"
          : resolvedTone === "brand"
            ? "text-brand"
            : "text-foreground";
  return (
    <div className="rounded-[var(--ui-radius)] border border-border/75 bg-background/60 px-3.5 py-2.5">
      <p className="text-[0.75rem] text-muted-foreground">{title}</p>
      <p
        className={cn(
          "mt-1 font-mono text-sm font-semibold tabular-nums",
          valueClass,
        )}
      >
        {value}
      </p>
      {hint ? (
        <p className="mt-1 text-[0.75rem] text-muted-foreground">{hint}</p>
      ) : null}
    </div>
  );
}

export function CaptchaSpendMetric({
  label,
  value,
  hint,
  tone = "default",
}: {
  label: string;
  value: string;
  hint?: string;
  tone?: "default" | "danger" | "muted";
}) {
  return (
    <div className="rounded-[var(--ui-radius)] border border-border bg-muted/20 px-3 py-2">
      <p className="text-[0.75rem] text-muted-foreground">{label}</p>
      <p
        className={cn(
          "mt-1 truncate text-xs font-semibold",
          tone === "danger"
            ? "text-destructive"
            : tone === "muted"
              ? "text-muted-foreground"
              : "text-foreground",
        )}
      >
        {value}
      </p>
      {hint ? (
        <p className="mt-0.5 truncate text-[0.75rem] text-muted-foreground">{hint}</p>
      ) : null}
    </div>
  );
}

export function EmptyPanel({
  title,
  description,
}: {
  title: string;
  description: string;
}) {
  return <EmptyState compact title={title} description={description} className="items-start text-left" />;
}
