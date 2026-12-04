"use client"

import type { ReactNode } from "react"
import { Bell, KeyRound, type LucideIcon } from "lucide-react"
import { Input } from "@/components/ui/input"
import { Label } from "@/components/ui/label"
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
  const extraItems: Array<{
    tab: "notifications" | "captcha";
    label: string;
    hint: string;
    icon: LucideIcon;
  }> = [
    {
      tab: "notifications",
      label: "通知渠道",
      hint: notificationHint || "订阅与出口",
      icon: Bell,
    },
    {
      tab: "captcha",
      label: "验证码服务",
      hint: captchaHint || "余额与自动过码",
      icon: KeyRound,
    },
  ];

  return (
    <nav
      aria-label="系统设置分类"
      className="ops-surface flex flex-col gap-2 rounded-[var(--ui-panel-radius)] border p-2 xl:flex-row xl:items-center xl:justify-between"
    >
      <div className="flex flex-wrap items-center gap-1">
        {SYSTEM_SETTING_SCOPES.map((item) => {
          const Icon = item.icon as LucideIcon;
          const active = activeSection === "system" && value === item.value;
          const dirty = Boolean(dirtyScopes?.[item.value]);
          return (
            <button
              key={item.value}
              type="button"
              title={item.hint}
              onClick={() => {
                onChange(item.value);
                onSelectSection?.("system", item.value);
              }}
              className={cn(
                "group inline-flex shrink-0 items-center gap-1.5 rounded-xl border px-2.5 py-1.5 text-xs font-medium transition-all",
                active
                  ? "border-brand/35 bg-brand text-brand-foreground shadow-xs"
                  : "border-transparent bg-transparent text-muted-foreground hover:border-border/70 hover:bg-background/70 hover:text-foreground",
              )}
            >
              <Icon className="size-3.5 shrink-0" />
              <span>{item.label}</span>
              {dirty ? (
                <span className="size-1.5 shrink-0 rounded-full bg-warning" title="本节有未保存修改" />
              ) : null}
            </button>
          );
        })}

        <span className="mx-1 hidden h-5 w-px bg-border/75 sm:inline-block" aria-hidden="true" />

        {extraItems.map((item) => {
          const Icon = item.icon;
          const active = activeSection === item.tab;
          return (
            <button
              key={item.tab}
              type="button"
              title={item.hint}
              onClick={() => onSelectSection?.(item.tab)}
              className={cn(
                "group inline-flex shrink-0 items-center gap-1.5 rounded-xl border px-2.5 py-1.5 text-xs font-medium transition-all",
                active
                  ? "border-brand/35 bg-brand text-brand-foreground shadow-xs"
                  : "border-transparent bg-transparent text-muted-foreground hover:border-border/70 hover:bg-background/70 hover:text-foreground",
              )}
            >
              <Icon className="size-3.5 shrink-0" />
              <span>{item.label}</span>
              <span
                className={cn(
                  "hidden rounded-md px-1.5 py-px text-[0.75rem] font-normal md:inline-block",
                  active ? "bg-brand-foreground/15 text-brand-foreground" : "bg-muted/70 text-muted-foreground",
                )}
              >
                {item.hint}
              </span>
            </button>
          );
        })}
      </div>

      {(adaptiveStatusText || configStatusText) ? (
        <div className="flex shrink-0 flex-wrap items-center gap-1.5 px-1 text-[0.75rem]">
          {adaptiveStatusText ? (
            <span className="inline-flex items-center gap-1 rounded-lg border border-border/65 bg-background/60 px-2 py-0.5 text-muted-foreground">
              <span>动态调度</span>
              <span className="font-mono font-semibold text-foreground">{adaptiveStatusText}</span>
            </span>
          ) : null}
          {configStatusText ? (
            <span
              className={cn(
                "inline-flex items-center gap-1 rounded-lg border px-2 py-0.5 font-medium",
                configPending
                  ? "border-warning/35 bg-warning/10 text-warning"
                  : "border-success/35 bg-success/10 text-success",
              )}
            >
              {configStatusText}
            </span>
          ) : null}
        </div>
      ) : null}
    </nav>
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
    <div className="rounded-xl border border-border bg-background px-3 py-2.5">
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
        ? "text-emerald-700 dark:text-emerald-400"
        : resolvedTone === "warning"
          ? "text-amber-700 dark:text-amber-400"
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
    <div className="rounded-xl border border-border bg-muted/20 px-3 py-2">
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
  return (
    <div className="rounded-2xl border border-dashed border-border bg-background/70 px-4 py-6">
      <p className="text-sm font-medium text-foreground">{title}</p>
      <p className="mt-1 text-xs leading-5 text-muted-foreground">
        {description}
      </p>
    </div>
  );
}
