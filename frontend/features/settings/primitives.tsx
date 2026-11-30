"use client"

import type { ReactNode } from "react"
import type { LucideIcon } from "lucide-react"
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
    <div className="space-y-1.5">
      <div className="space-y-1">
        <Label className="text-xs font-medium text-foreground">{label}</Label>
        {description ? (
          <p className="text-[11px] leading-5 text-muted-foreground">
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
}: {
  value: SystemSettingScope;
  onChange: (value: SystemSettingScope) => void;
  dirtyScopes?: Partial<Record<SystemSettingScope, boolean>>;
}) {
  return (
    <nav
      aria-label="系统设置分类"
      className="ops-surface flex flex-row gap-1 overflow-x-auto rounded-[var(--ui-panel-radius)] border p-1.5 lg:flex-col lg:overflow-visible"
    >
      {SYSTEM_SETTING_SCOPES.map((item) => {
        const Icon = item.icon as LucideIcon;
        const active = value === item.value;
        const dirty = Boolean(dirtyScopes?.[item.value]);
        return (
          <button
            key={item.value}
            type="button"
            onClick={() => onChange(item.value)}
            className={cn(
              "group flex shrink-0 items-center gap-2.5 rounded-[var(--ui-radius)] border px-2.5 py-2 text-left transition-colors lg:w-full",
              active
                ? "border-brand/35 bg-brand/10 text-foreground"
                : "border-transparent bg-transparent text-muted-foreground hover:border-border/70 hover:bg-muted/40 hover:text-foreground",
            )}
          >
            <span
              className={cn(
                "flex size-7 shrink-0 items-center justify-center rounded-md transition-colors",
                active
                  ? "bg-brand text-brand-foreground"
                  : "bg-muted/80 text-muted-foreground group-hover:text-foreground",
              )}
            >
              <Icon className="size-3.5" />
            </span>
            <span className="min-w-0 flex-1">
              <span className="block truncate text-xs font-semibold">{item.label}</span>
              <span className="hidden truncate text-[11px] text-muted-foreground lg:block">{item.hint}</span>
            </span>
            {dirty ? (
              <span className="size-1.5 shrink-0 rounded-full bg-warning" title="本节有未保存修改" />
            ) : null}
          </button>
        );
      })}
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
    <section className={cn("ops-surface rounded-[var(--ui-panel-radius)] border p-4 shadow-none", className)}>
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
        <p className="text-[11px] leading-5 text-muted-foreground">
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
      <p className="text-[11px] text-muted-foreground">{title}</p>
      <p
        className={cn(
          "mt-1 text-sm font-semibold",
          danger ? "text-destructive" : "text-foreground",
        )}
      >
        {value}
      </p>
      <p className="mt-1 text-[11px] text-muted-foreground">{hint}</p>
    </div>
  );
}

export function MiniMetric({
  title,
  value,
  hint,
  danger = false,
}: {
  title: string;
  value: string;
  hint?: string;
  danger?: boolean;
}) {
  return (
    <div className="rounded-[var(--ui-radius)] border border-border/75 bg-background/60 px-3.5 py-2.5">
      <p className="text-[11px] text-muted-foreground">{title}</p>
      <p
        className={cn(
          "mt-1 text-sm font-semibold",
          danger ? "text-destructive" : "text-foreground",
        )}
      >
        {value}
      </p>
      {hint ? (
        <p className="mt-1 text-[11px] text-muted-foreground">{hint}</p>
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
      <p className="text-[11px] text-muted-foreground">{label}</p>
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
        <p className="mt-0.5 truncate text-[10px] text-muted-foreground">{hint}</p>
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
