"use client"

import { memo, type ReactNode } from "react"
import {
  ChevronRight,
  Pause,
  Play,
  Power,
  RefreshCw,
  ShieldCheck,
  Trash2,
  type LucideIcon,
} from "lucide-react"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Card, CardContent } from "@/components/ui/card"
import { Segmented as BaseSegmented } from "@/components/ui/segmented"
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog"
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select"
import { Switch } from "@/components/ui/switch"
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table"
import { money, relativeTime } from "@/lib/format"
import { cn } from "@/lib/utils"
import type {
  OHLaoRateMonitorEntry,
  OHLaoSchedulerAccount,
  OHLaoSchedulerGroup,
  OHLaoSchedulerGroupAccountCheckResult,
  OHLaoSchedulerGroupAccountCheckSummary,
  SchedulerPriorityPreset,
} from "@/lib/api-types"
import {
  accountCardClass,
  isActiveStatus,
  isCoolingAccount,
  isMainCandidate,
  isReserveCandidate,
  isSlowAccount,
  ms,
  percent,
  priorityOptions,
  relatedNames,
  type AccountActiveToggleHandler,
  type AccountDeleteHandler,
  type AccountPriorityChangeHandler,
  type AccountRateGuardToggleHandler,
  type AccountScheduleToggleHandler,
  type AccountSection,
  type AccountViewProps,
  type GroupAccountCheckState,
  type GroupMode,
} from "@/features/scheduler/shared"

export function GroupAccountCheckDialog({
  state,
  onOpenChange,
  onRun,
}: {
  state: GroupAccountCheckState
  onOpenChange: (open: boolean) => void
  onRun: (group: OHLaoSchedulerGroup) => void
}) {
  const results = Object.values(state.results).sort((a, b) => a.account_name.localeCompare(b.account_name) || a.account_id - b.account_id)
  const model = state.group?.default_mapped_model?.trim() || "平台默认测试模型"

  return (
    <Dialog open={state.open} onOpenChange={onOpenChange}>
      <DialogContent className="max-h-[85vh] w-[calc(100vw-2rem)] overflow-y-auto sm:max-w-4xl">
        <DialogHeader>
          <DialogTitle>{state.group?.name ?? "分组"} · 账号可用性</DialogTitle>
          <DialogDescription>
            使用 {model} 强制逐个测试该分组当前 active 账号，不会由其他账号兜底。
          </DialogDescription>
        </DialogHeader>

        <div className="flex flex-wrap items-center gap-2">
          <Badge variant="outline">账号 {state.total}</Badge>
          <Badge variant="outline" className="border-success/30 text-success">可用 {state.healthy}</Badge>
          <Badge variant="outline" className={state.failed > 0 ? "border-danger/30 text-danger" : ""}>异常 {state.failed}</Badge>
          <span className="text-xs text-muted-foreground">进度 {state.completed}/{state.total}</span>
          <Button
            type="button"
            size="sm"
            variant="outline"
            className="ml-auto gap-1.5"
            disabled={state.running || !state.group}
            onClick={() => state.group && onRun(state.group)}
          >
            <RefreshCw className={cn("size-3.5", state.running && "animate-spin motion-reduce:animate-none")} />
            {state.running ? "检查中" : "重新检查"}
          </Button>
        </div>

        {state.error ? (
          <div className="rounded-md border border-danger/30 bg-danger/5 px-3 py-2 text-sm text-danger">{state.error}</div>
        ) : null}

        <div className="max-h-[55vh] min-h-48 overflow-auto rounded-lg border border-border">
          <Table className="w-full min-w-[740px] table-fixed" ariaLabel="分组账号连通性检查结果">
            <colgroup>
              <col className="w-[20%]" />
              <col className="w-[11%]" />
              <col className="w-[13%]" />
              <col className="w-[18%]" />
              <col className="w-[10%]" />
              <col className="w-[28%]" />
            </colgroup>
            <TableHeader className="bg-muted/35">
              <TableRow>
                <TableHead>账号</TableHead>
                <TableHead>平台</TableHead>
                <TableHead>调度状态</TableHead>
                <TableHead>测试模型</TableHead>
                <TableHead>耗时</TableHead>
                <TableHead>结果</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {results.map((result) => (
                <TableRow key={result.account_id}>
                  <TableCell className="truncate font-medium" title={result.account_name || `#${result.account_id}`}>{result.account_name || `#${result.account_id}`}</TableCell>
                  <TableCell className="truncate">{result.platform || "-"}</TableCell>
                  <TableCell>{result.schedulable ? "参与调度" : "已暂停"}</TableCell>
                  <TableCell className="truncate font-mono text-xs" title={result.model_id || model}>{result.model_id || model}</TableCell>
                  <TableCell className="font-mono tabular-nums">{result.status === "checking" ? "-" : `${result.latency_ms}ms`}</TableCell>
                  <TableCell className="whitespace-normal">
                    {result.status === "checking" ? (
                      <span className="text-muted-foreground">检查中</span>
                    ) : result.ok ? (
                      <span className="text-success">可用</span>
                    ) : (
                      <span className="break-words text-danger">{result.error || "测试失败"}</span>
                    )}
                  </TableCell>
                </TableRow>
              ))}
              {results.length === 0 ? (
                <TableRow>
                  <TableCell colSpan={6} className="h-40 text-center text-muted-foreground">
                    {state.running ? "正在读取该分组账号" : state.error ? "无法开始检查" : state.total === 0 ? "该分组没有 active 账号" : "暂无检查结果"}
                  </TableCell>
                </TableRow>
              ) : null}
            </TableBody>
          </Table>
        </div>
      </DialogContent>
    </Dialog>
  )
}

export function isGroupAccountCheckResult(data: unknown): data is OHLaoSchedulerGroupAccountCheckResult {
  if (!data || typeof data !== "object") return false
  const value = data as Partial<OHLaoSchedulerGroupAccountCheckResult>
  return typeof value.group_id === "number" && typeof value.account_id === "number" && typeof value.status === "string"
}

export function isGroupAccountCheckSummary(data: unknown): data is OHLaoSchedulerGroupAccountCheckSummary {
  if (!data || typeof data !== "object") return false
  const value = data as Partial<OHLaoSchedulerGroupAccountCheckSummary>
  return typeof value.group_id === "number" && typeof value.total === "number" && typeof value.healthy === "number" && typeof value.failed === "number" && !("account_id" in value)
}

export function SectionPoolSummary({ section }: { section: AccountSection }) {
  return (
    <div className="mb-2 grid grid-cols-2 gap-1.5 lg:grid-cols-5">
      <PoolMiniStat label="主池候选" value={`${section.main.length}`} tone="success" />
      <PoolMiniStat label="观察保底" value={`${section.reserve.length}`} tone={section.reserve.length > 0 ? "warning" : "muted"} />
      <PoolMiniStat label="暂停冷却" value={`${section.blocked.length}`} tone={section.blocked.length > 0 ? "warning" : "muted"} />
      <PoolMiniStat label="错误率" value={percent(section.errorRate)} tone={section.errors > 0 ? "danger" : "success"} />
      <PoolMiniStat label="TTFT" value={ms(section.ttftP50)} tone="muted" />
    </div>
  )
}

export function PoolMiniStat({
  label,
  value,
  tone,
}: {
  label: string
  value: string
  tone: "muted" | "success" | "warning" | "danger"
}) {
  const toneClass = {
    muted: "text-foreground",
    success: "text-success",
    warning: "text-warning",
    danger: "text-danger",
  }[tone]
  return (
    <div className="min-w-0 rounded-md border border-border/60 bg-card/60 px-2 py-1.5">
      <p className="truncate text-xs text-muted-foreground">{label}</p>
      <p className={cn("mt-0.5 truncate font-mono text-sm font-semibold tabular-nums", toneClass)}>{value}</p>
    </div>
  )
}

function lookupAccountRate(
  rateByKey: Map<string, OHLaoRateMonitorEntry> | undefined,
  accountID: number,
  groupName?: string,
): OHLaoRateMonitorEntry | undefined {
  if (!rateByKey || rateByKey.size === 0) return undefined
  if (groupName) {
    const exact = rateByKey.get(`${accountID}:${groupName}`)
    if (exact) return exact
  }
  return rateByKey.get(String(accountID))
}

function AccountRateMarginBadge({ entry }: { entry?: OHLaoRateMonitorEntry }) {
  if (!entry) return null
  if (entry.rate_guard_exempt) {
    return (
      <Badge variant="outline" className="border-border bg-muted/40 px-1.5 py-0 font-mono text-xs text-muted-foreground">
        已豁免
      </Badge>
    )
  }
  const margin = entry.effective_margin ?? entry.margin
  const cost = entry.effective_upstream_ratio ?? entry.upstream_ratio
  if (!entry.matched || margin == null || cost == null) return null
  const inverted = margin < -0.01
  const sign = margin > 0 ? "+" : ""
  return (
    <Badge
      variant="outline"
      className={cn(
        "px-1.5 py-0 font-mono text-xs tabular-nums",
        inverted
          ? "border-danger/45 bg-danger/10 text-danger"
          : margin >= 0.01
            ? "border-success/30 bg-success/5 text-success"
            : "border-border text-muted-foreground",
      )}
      title={`我方 ${entry.local_ratio}× · 上游 ${entry.upstream_group || "-"} 折后 ${Number(cost.toFixed(4))}× · 差额 ${sign}${Number(margin.toFixed(4))}×`}
    >
      {inverted ? "倒挂 " : ""}成本 {Number(cost.toFixed(4))}× · {sign}{Number(margin.toFixed(4))}×
    </Badge>
  )
}

function UpstreamHealthNote({ account }: { account: OHLaoSchedulerAccount }) {
  const hasUpstream = Boolean(account.upstream_group || account.upstream_channel_name || account.error_title)
  if (!hasUpstream) return null
  const groupLabel =
    account.upstream_group_status === "removed"
      ? "上游分组已删除"
      : account.upstream_group_status === "renamed"
        ? "上游分组已改名"
        : account.upstream_group_status === "exists"
          ? "上游分组存在"
          : account.upstream_group_status === "unknown"
            ? "上游分组待校验"
            : ""
  const groupTone =
    account.upstream_group_status === "removed"
      ? "border-danger/30 text-danger"
      : account.upstream_group_status === "renamed"
        ? "border-warning/40 text-warning"
        : account.upstream_group_status === "exists"
          ? "border-success/30 text-success"
          : "border-warning/30 text-warning"
  return (
    <div className="mt-1 space-y-1 rounded-md bg-muted/30 px-2 py-1 text-[0.72rem] leading-4">
      <div className="flex flex-wrap items-center gap-1">
        {groupLabel ? (
          <Badge variant="outline" className={cn("px-1.5 py-0 text-[0.68rem]", groupTone)}>
            {groupLabel}
          </Badge>
        ) : null}
        {account.error_title && account.upstream_group_status !== "renamed" ? (
          <Badge variant="outline" className="border-warning/40 px-1.5 py-0 text-[0.68rem] text-warning" title={account.error_advice}>
            {account.error_title}
          </Badge>
        ) : null}
        {account.recommended_action === "cleanup" ? (
          <Badge variant="outline" className="border-danger/30 px-1.5 py-0 text-[0.68rem] text-danger">
            建议清理
          </Badge>
        ) : null}
        {account.recommended_action === "retain_wait_upstream" ? (
          <Badge variant="outline" className="border-muted-foreground/30 px-1.5 py-0 text-[0.68rem] text-muted-foreground">
            保留等修复
          </Badge>
        ) : null}
      </div>
      {account.upstream_channel_name || account.upstream_group ? (
        <p className="truncate text-muted-foreground" title={`${account.upstream_channel_name || ""} / ${account.upstream_group || ""}`}>
          上游：{account.upstream_channel_name || "—"} / {account.upstream_group || "—"}
          {account.upstream_group_current && account.upstream_group_current !== account.upstream_group
            ? ` → 现名：${account.upstream_group_current}`
            : ""}
          {account.upstream_key_name ? ` · Key：${account.upstream_key_name}` : ""}
          {account.upstream_verified_at ? ` · 校验 ${relativeTime(account.upstream_verified_at)}` : ""}
        </p>
      ) : null}
      {account.error_advice ? (
        <p className="line-clamp-2 text-muted-foreground" title={account.error_advice}>
          {account.error_advice}
        </p>
      ) : null}
    </div>
  )
}

export function AccountCleanupButton({
  account,
  disabled,
  deleting,
  compact = false,
  onDelete,
}: {
  account: OHLaoSchedulerAccount
  disabled: boolean
  deleting: boolean
  compact?: boolean
  onDelete?: (account: OHLaoSchedulerAccount) => void
}) {
  const needsCleanup = account.upstream_group_status === "removed" || account.recommended_action === "cleanup"
  if (!needsCleanup || !onDelete) return null
  return (
    <Button
      type="button"
      size="sm"
      variant="outline"
      disabled={disabled || deleting}
      title={disabled ? "无写入权限" : "删除该 Sub2API 账号并解除上游分组关联"}
      className={cn(
        "h-7 gap-1 border-danger/35 px-2 text-xs text-danger shadow-none hover:bg-danger/10 hover:text-danger",
        compact && "px-1.5",
      )}
      onClick={() => onDelete(account)}
    >
      {deleting ? <RefreshCw className="size-3.5 animate-spin motion-reduce:animate-none" /> : <Trash2 className="size-3.5" />}
      删除账号
    </Button>
  )
}

export const AccountCards = memo(function AccountCards({
  section,
  mode,
  canWrite,
  priorityPresets,
  rateByKey,
  savingPriorityID,
  activeSavingID,
  onPriorityChange,
  onToggleActive,
  scheduleSavingID,
  onToggleSchedulable,
  rateGuardSavingID,
  onToggleRateGuardExemption,
  onDeleteAccount,
  deletingAccountID,
}: {
  section: AccountSection
  mode: GroupMode
  canWrite: boolean
  priorityPresets: SchedulerPriorityPreset[]
  rateByKey?: Map<string, OHLaoRateMonitorEntry>
  savingPriorityID: number | null
  activeSavingID: number | null
  onPriorityChange: AccountPriorityChangeHandler
  onToggleActive: AccountActiveToggleHandler
  scheduleSavingID: number | null
  onToggleSchedulable: AccountScheduleToggleHandler
  rateGuardSavingID: number | null
  onToggleRateGuardExemption: AccountRateGuardToggleHandler
  onDeleteAccount?: AccountDeleteHandler
  deletingAccountID?: number | null
}) {
  return (
    <div className="grid grid-cols-1 gap-2 lg:grid-cols-2 xl:grid-cols-3 @min-[1440px]:grid-cols-4">
      {section.accounts.map((account) => {
        const rateEntry = lookupAccountRate(rateByKey, account.id, section.group?.name ?? section.name)
        return (
        <div key={account.id} className={cn("ops-cv-card ops-inner-radius border p-2 transition-colors duration-[var(--ops-dur-normal)]", accountCardClass(account))}>
          <div className="flex items-start justify-between gap-2">
            <div className="min-w-0">
              <p className="truncate text-sm font-semibold">{account.name}</p>
              <p className="mt-0.5 text-xs text-muted-foreground">
                #{account.id} · {account.platform || "unknown"} · 并发 {account.concurrency}
              </p>
            </div>
            <div className="flex shrink-0 flex-col items-end gap-1">
              <AccountPoolBadge account={account} />
              {isSlowAccount(account) ? <SlowSourceBadge account={account} /> : null}
            </div>
          </div>
          <div className="mt-1 flex flex-wrap items-center gap-1">
            <span className="truncate text-xs text-muted-foreground" title={relatedNames(account, mode).join(" / ")}>
              {relatedNames(account, mode).slice(0, 3).join(" / ") || "未归类"}
            </span>
            <AccountRateMarginBadge entry={rateEntry} />
          </div>
          <div className="mt-1 grid grid-cols-4 gap-1 text-xs">
            <Metric label="请求" value={`${account.requests_1h}`} />
            <Metric label="错误" value={`${account.errors_1h}`} danger={account.errors_1h > 0} />
            <Metric label="P50" value={ms(account.ttft_p50_ms)} />
            <Metric label="P90" value={ms(account.ttft_p90_ms)} danger={isSlowAccount(account)} />
          </div>
          <div className="mt-1.5 flex flex-wrap items-center gap-1">
            <AccountPriorityControl
              account={account}
              disabled={!canWrite}
              presets={priorityPresets}
              saving={savingPriorityID === account.id}
              onChange={onPriorityChange}
            />
            <AccountActiveToggle
              account={account}
              disabled={!canWrite}
              saving={activeSavingID === account.id}
              onToggle={onToggleActive}
            />
            <AccountScheduleToggle
              account={account}
              disabled={!canWrite}
              saving={scheduleSavingID === account.id}
              onToggle={onToggleSchedulable}
            />
            <AccountRateGuardControl
              account={account}
              disabled={!canWrite}
              saving={rateGuardSavingID === account.id}
              onToggle={onToggleRateGuardExemption}
            />
            <AccountCleanupButton
              account={account}
              disabled={!canWrite}
              deleting={deletingAccountID === account.id}
              onDelete={onDeleteAccount}
            />
            {isCoolingAccount(account) ? <Badge variant="outline" className="border-warning/30 text-warning">冷却中</Badge> : null}
            {account.status && account.status !== "active" ? <Badge variant="outline" className="border-danger/30 text-danger">{account.status}</Badge> : null}
          </div>
          {account.latest_error_message ? (
            <p className="mt-1 truncate rounded-md bg-danger/5 px-2 py-1 text-xs leading-4 text-muted-foreground" title={account.latest_error_message}>
              {account.latest_error_status ? `${account.latest_error_status} · ` : ""}{account.latest_error_message}
            </p>
          ) : null}
          <UpstreamHealthNote account={account} />
          <div className="mt-1 flex items-center justify-between">
            <span className="text-xs text-muted-foreground">{relativeTime(account.latest_error_at || account.updated_at)}</span>
            <AccountScheduleState account={account} />
          </div>
        </div>
        )
      })}
    </div>
  )
})

export const AccountTable = memo(function AccountTable({
  section,
  mode,
  canWrite,
  priorityPresets,
  rateByKey,
  savingPriorityID,
  activeSavingID,
  onPriorityChange,
  onToggleActive,
  scheduleSavingID,
  onToggleSchedulable,
  rateGuardSavingID,
  onToggleRateGuardExemption,
  onDeleteAccount,
  deletingAccountID,
}: {
  section: AccountSection
  mode: GroupMode
  canWrite: boolean
  priorityPresets: SchedulerPriorityPreset[]
  rateByKey?: Map<string, OHLaoRateMonitorEntry>
  savingPriorityID: number | null
  activeSavingID: number | null
  onPriorityChange: AccountPriorityChangeHandler
  onToggleActive: AccountActiveToggleHandler
  scheduleSavingID: number | null
  onToggleSchedulable: AccountScheduleToggleHandler
  rateGuardSavingID: number | null
  onToggleRateGuardExemption: AccountRateGuardToggleHandler
  onDeleteAccount?: AccountDeleteHandler
  deletingAccountID?: number | null
}) {
  return (
    <div className="overflow-x-auto rounded-lg border border-border">
      <Table className="w-full min-w-[860px] table-fixed" ariaLabel="调度账号明细列表">
        <colgroup>
          <col className="w-[18%]" />
          <col className="w-[15%]" />
          <col className="w-[29%]" />
          <col className="w-[12%]" />
          <col className="w-[18%]" />
          <col className="w-[8%]" />
        </colgroup>
        <TableHeader className="bg-muted/35">
          <TableRow>
            <TableHead className="pl-4">账号</TableHead>
            <TableHead>{mode === "group" ? "渠道" : "分组"}</TableHead>
            <TableHead>状态</TableHead>
            <TableHead>近 1 小时</TableHead>
            <TableHead>最近错误</TableHead>
            <TableHead className="pr-4 text-right">监测</TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
          {section.accounts.map((account) => (
            <TableRow key={`${section.name}-${account.id}`}>
              <TableCell className="pl-4">
                <div className="flex min-w-0 flex-col">
                  <span className="truncate font-medium text-foreground" title={account.name}>{account.name}</span>
                  <span className="mt-0.5 truncate text-xs text-muted-foreground">
                    #{account.id} · {account.platform || "unknown"} · 并发 {account.concurrency}
                  </span>
                </div>
              </TableCell>
              <TableCell className="whitespace-normal">
                <div className="flex flex-wrap gap-1">
                  {relatedNames(account, mode).slice(0, 4).map((name) => (
                    <Badge key={name} variant="outline" className="max-w-full truncate text-xs">{name}</Badge>
                  ))}
                </div>
              </TableCell>
              <TableCell className="whitespace-normal">
                <div className="flex flex-wrap items-center gap-1">
                  <Badge variant="outline" className={!isActiveStatus(account) ? "border-danger/30 text-danger" : account.schedulable ? "border-success/30 text-success" : "border-warning/30 text-warning"}>
                    {!isActiveStatus(account) ? "账号已停用" : account.schedulable ? "可调度" : "已暂停"}
                  </Badge>
                  <AccountPoolBadge account={account} />
                  {isSlowAccount(account) ? <SlowSourceBadge account={account} /> : null}
                  <AccountRateMarginBadge entry={lookupAccountRate(rateByKey, account.id, section.group?.name ?? section.name)} />
                  <AccountPriorityControl
                    account={account}
                    disabled={!canWrite}
                    presets={priorityPresets}
                    saving={savingPriorityID === account.id}
                    onChange={onPriorityChange}
                    compact
                  />
                  <AccountActiveToggle
                    account={account}
                    disabled={!canWrite}
                    saving={activeSavingID === account.id}
                    onToggle={onToggleActive}
                    compact
                  />
                  <AccountScheduleToggle
                    account={account}
                    disabled={!canWrite}
                    saving={scheduleSavingID === account.id}
                    onToggle={onToggleSchedulable}
                    compact
                  />
                  <AccountRateGuardControl
                    account={account}
                    disabled={!canWrite}
                    saving={rateGuardSavingID === account.id}
                    onToggle={onToggleRateGuardExemption}
                    compact
                  />
                  <AccountCleanupButton
                    account={account}
                    disabled={!canWrite}
                    deleting={deletingAccountID === account.id}
                    compact
                    onDelete={onDeleteAccount}
                  />
                  <span className={cn("text-xs", account.status === "active" ? "text-muted-foreground" : "text-danger")}>
                    {account.status || "-"}
                  </span>
                </div>
              </TableCell>
              <TableCell>
                <div className="space-y-1 text-xs">
                  <div>请求 <span className="font-mono font-semibold">{account.requests_1h}</span></div>
                  <div>
                    错误{" "}
                    <span className={cn("font-mono font-semibold", account.errors_1h > 0 ? "text-danger" : "text-success")}>
                      {account.errors_1h}
                    </span>
                  </div>
                  <div>P50 <span className="font-mono">{ms(account.ttft_p50_ms)}</span></div>
                  <div>P90 <span className={cn("font-mono", isSlowAccount(account) ? "text-danger" : "")}>{ms(account.ttft_p90_ms)}</span></div>
                </div>
              </TableCell>
              <TableCell>
                <div className="max-w-80 text-xs">
                  <div className="flex items-center gap-2">
                    {account.latest_error_status ? (
                      <Badge variant="outline" className="border-danger/30 text-danger">
                        {account.latest_error_status}
                      </Badge>
                    ) : null}
                    <span className="truncate text-muted-foreground">{account.latest_error_type || "无"}</span>
                  </div>
                  {account.latest_error_message ? (
                    <p className="mt-1 line-clamp-2 leading-5 text-muted-foreground" title={account.latest_error_message}>
                      {account.latest_error_message}
                    </p>
                  ) : null}
                  {account.latest_error_at ? (
                    <p className="mt-1 text-muted-foreground">{relativeTime(account.latest_error_at)}</p>
                  ) : null}
                  <UpstreamHealthNote account={account} />
                </div>
              </TableCell>
              <TableCell className="pr-4 text-right">
                <AccountScheduleState account={account} />
              </TableCell>
            </TableRow>
          ))}
        </TableBody>
      </Table>
    </div>
  )
})

export const AccountChecklist = memo(function AccountChecklist({
  section,
  mode,
  canWrite,
  priorityPresets,
  rateByKey,
  savingPriorityID,
  activeSavingID,
  onToggleActive,
  scheduleSavingID,
  onPriorityChange,
  onToggleSchedulable,
  rateGuardSavingID,
  onToggleRateGuardExemption,
  onDeleteAccount,
  deletingAccountID,
}: {
  section: AccountSection
  mode: GroupMode
  canWrite: boolean
  priorityPresets: SchedulerPriorityPreset[]
  rateByKey?: Map<string, OHLaoRateMonitorEntry>
  savingPriorityID: number | null
  activeSavingID: number | null
  onToggleActive: AccountActiveToggleHandler
  scheduleSavingID: number | null
  onPriorityChange: AccountPriorityChangeHandler
  onToggleSchedulable: AccountScheduleToggleHandler
  rateGuardSavingID: number | null
  onToggleRateGuardExemption: AccountRateGuardToggleHandler
  onDeleteAccount?: AccountDeleteHandler
  deletingAccountID?: number | null
}) {
  return (
    <div className="space-y-2">
      {section.accounts.map((account) => (
        <div key={account.id} className="flex flex-col gap-3 rounded-lg border border-border px-3 py-3 xl:flex-row xl:items-center xl:justify-between">
          <div className="flex min-w-0 items-start gap-3">
            <span className={cn("mt-1.5 size-2.5 rounded-full", account.errors_1h > 0 ? "bg-danger" : account.schedulable ? "bg-success" : "bg-warning")} />
            <div className="min-w-0">
              <p className="truncate text-sm font-medium">{account.name}</p>
              <p className="truncate text-xs text-muted-foreground">
                #{account.id} · {account.platform || "unknown"} · {relatedNames(account, mode).slice(0, 2).join(" / ") || "未归类"}
              </p>
              {account.latest_error_message ? (
                <p className="mt-1 line-clamp-1 text-xs text-danger" title={account.latest_error_message}>
                  {account.latest_error_message}
                </p>
              ) : null}
              <UpstreamHealthNote account={account} />
            </div>
          </div>
          <div className="flex flex-wrap items-center justify-between gap-2 xl:justify-end">
            <span className="text-xs text-muted-foreground">请求 {account.requests_1h}</span>
            <span className={cn("text-xs", account.errors_1h > 0 ? "text-danger" : "text-muted-foreground")}>错误 {account.errors_1h}</span>
            <span className={cn("font-mono text-xs", isSlowAccount(account) ? "text-danger" : "")}>P90 {ms(account.ttft_p90_ms)}</span>
            {isSlowAccount(account) ? <SlowSourceBadge account={account} /> : null}
            <AccountRateMarginBadge entry={lookupAccountRate(rateByKey, account.id, section.group?.name ?? section.name)} />
            <AccountPriorityControl
              account={account}
              disabled={!canWrite}
              presets={priorityPresets}
              saving={savingPriorityID === account.id}
              onChange={onPriorityChange}
              compact
            />
            <AccountActiveToggle
              account={account}
              disabled={!canWrite}
              saving={activeSavingID === account.id}
              onToggle={onToggleActive}
              compact
            />
            <AccountScheduleState account={account} />
            <AccountScheduleToggle
              account={account}
              disabled={!canWrite}
              saving={scheduleSavingID === account.id}
              onToggle={onToggleSchedulable}
              compact
            />
            <AccountRateGuardControl
              account={account}
              disabled={!canWrite}
              saving={rateGuardSavingID === account.id}
              onToggle={onToggleRateGuardExemption}
              compact
            />
            <AccountCleanupButton
              account={account}
              disabled={!canWrite}
              deleting={deletingAccountID === account.id}
              compact
              onDelete={onDeleteAccount}
            />
          </div>
        </div>
      ))}
    </div>
  )
})

export function AccountPriorityControl({
  account,
  disabled,
  presets,
  saving,
  onChange,
  compact = false,
}: {
  account: OHLaoSchedulerAccount
  disabled: boolean
  presets: SchedulerPriorityPreset[]
  saving: boolean
  onChange: AccountPriorityChangeHandler
  compact?: boolean
}) {
  const options = priorityOptions(account.priority, presets)
  return (
    <Select
      value={String(account.priority)}
      disabled={disabled || saving}
      onValueChange={(value) => {
        const priority = Number.parseInt(value, 10)
        if (!Number.isFinite(priority) || priority === account.priority) return
        onChange(account, priority)
      }}
    >
      <SelectTrigger
        className={cn(
          "h-7 border-border/70 bg-background/70 px-2 text-xs shadow-none",
          compact ? "w-[104px]" : "w-[124px]",
          saving && "opacity-70",
        )}
        aria-label={`${account.name} 优先级`}
      >
        <SelectValue placeholder={`优先级 ${account.priority}`} />
      </SelectTrigger>
      <SelectContent align="start">
        {options.map((option) => (
          <SelectItem key={`${option.priority}-${option.label}`} value={String(option.priority)}>
            {option.label} · {option.priority}
          </SelectItem>
        ))}
      </SelectContent>
    </Select>
  )
}

export function AccountScheduleState({ account }: { account: OHLaoSchedulerAccount }) {
  if (!isActiveStatus(account)) {
    return <Badge variant="outline" className="border-danger/30 text-danger">账号已停用</Badge>
  }
  const cooling = isCoolingAccount(account)
  return (
    <Badge variant="outline" className={account.schedulable && !cooling ? "border-success/30 text-success" : "border-warning/30 text-warning"}>
      {cooling ? "冷却中" : account.schedulable ? "参与调度" : "已关闭"}
    </Badge>
  )
}

export function AccountActiveToggle({
  account,
  disabled,
  saving,
  onToggle,
  compact = false,
}: {
  account: OHLaoSchedulerAccount
  disabled: boolean
  saving: boolean
  onToggle: AccountActiveToggleHandler
  compact?: boolean
}) {
  const active = account.status === "active"
  const Icon = saving ? RefreshCw : Power
  return (
    <Button
      type="button"
      size="sm"
      variant="outline"
      disabled={disabled || saving}
      onClick={() => onToggle(account)}
      title={disabled ? "无写入权限" : active ? "停用该账号" : "启用该账号"}
      aria-label={`${active ? "停用" : "启用"} ${account.name || `#${account.id}`}`}
      className={cn(
        "h-7 gap-1 px-2 text-xs shadow-none",
        compact ? "px-1.5" : "",
        active ? "text-warning hover:text-warning" : "text-success hover:text-success",
        saving && "opacity-70",
      )}
    >
      <Icon className={cn("size-3.5", saving && "animate-spin motion-reduce:animate-none")} />
      {compact ? null : saving ? "处理中" : active ? "停用" : "启用"}
    </Button>
  )
}

export function AccountRateGuardControl({
  account,
  disabled,
  saving,
  onToggle,
  compact = false,
}: {
  account: OHLaoSchedulerAccount
  disabled: boolean
  saving: boolean
  onToggle: AccountRateGuardToggleHandler
  compact?: boolean
}) {
  const label = account.rate_guard_exempt
    ? "已开启倍率守卫豁免：倍率倒挂时不自动移出分组"
    : "未开启豁免（受倍率守卫保护）：打开后倒挂时不自动移出分组"
  return (
    <label
      className={cn(
        "flex h-7 items-center gap-1.5 ops-radius border border-border/70 bg-background/70 px-2.5 text-xs",
        compact && "px-1.5",
        account.rate_guard_exempt ? "border-primary/35 text-primary" : "text-muted-foreground",
        (disabled || saving) && "opacity-60",
      )}
      title={`${label}；不影响健康检查、优先级或手动暂停`}
    >
      <ShieldCheck className={cn("size-3.5", saving && "animate-pulse motion-reduce:animate-none")} />
      {compact ? null : <span>倍率守卫豁免</span>}
      <Switch
        checked={account.rate_guard_exempt}
        disabled={disabled || saving}
        onCheckedChange={() => onToggle(account)}
        aria-label={`${account.name} 倍率守卫豁免`}
        className="scale-75"
      />
    </label>
  )
}

export function AccountScheduleToggle({
  account,
  disabled,
  saving,
  onToggle,
  compact = false,
}: {
  account: OHLaoSchedulerAccount
  disabled: boolean
  saving: boolean
  onToggle: AccountScheduleToggleHandler
  compact?: boolean
}) {
  const willPause = account.schedulable
  const Icon = saving ? RefreshCw : willPause ? Pause : Power
  return (
    <Button
      type="button"
      size="sm"
      variant="outline"
      disabled={disabled || saving}
      onClick={() => onToggle(account)}
      title={disabled ? "无写入权限" : willPause ? "暂停该账号调度" : "恢复该账号调度"}
      aria-label={`${willPause ? "暂停" : "恢复"} ${account.name || `#${account.id}`} 调度`}
      className={cn(
        "h-7 gap-1 px-2 text-xs shadow-none",
        compact ? "px-1.5" : "",
        willPause ? "text-warning hover:text-warning" : "text-success hover:text-success",
        saving && "opacity-70",
      )}
    >
      <Icon className={cn("size-3.5", saving && "animate-spin motion-reduce:animate-none")} />
      {compact ? null : saving ? "处理中" : willPause ? "暂停" : "恢复"}
    </Button>
  )
}

export function AccountPoolBadge({ account }: { account: OHLaoSchedulerAccount }) {
  if (isMainCandidate(account)) {
    return <Badge variant="outline" className="border-success/30 text-success transition-colors duration-[var(--ops-dur-normal)]">主池</Badge>
  }
  if (isReserveCandidate(account)) {
    return <Badge variant="outline" className="border-warning/30 text-warning transition-colors duration-[var(--ops-dur-normal)]">观察保底</Badge>
  }
  return <Badge variant="outline" className="border-muted-foreground/30 text-muted-foreground transition-colors duration-[var(--ops-dur-normal)]">暂停冷却</Badge>
}

export function SlowSourceBadge({ account }: { account: OHLaoSchedulerAccount }) {
  return (
    <Badge variant="outline" className="border-danger/30 text-danger transition-colors duration-[var(--ops-dur-normal)]">
      慢源 · {ms(account.ttft_p90_ms)}
    </Badge>
  )
}

export function StrategyMetric({
  label,
  value,
  hint,
  tone = "muted",
}: {
  label: string
  value: string
  hint: string
  tone?: "muted" | "success" | "warning"
}) {
  const toneClass = {
    muted: "text-foreground",
    success: "text-success",
    warning: "text-warning",
  }[tone]
  return (
    <div className="min-w-0 rounded-lg border border-border/60 bg-card/80 px-3 py-2.5">
      <p className="truncate text-xs text-muted-foreground">{label}</p>
      <p className={cn("mt-1 truncate font-mono text-sm font-semibold tabular-nums", toneClass)}>{value}</p>
      <p className="mt-1 truncate text-xs text-muted-foreground" title={hint}>{hint}</p>
    </div>
  )
}

export function SchedulerSkeleton() {
  return (
    <div className="space-y-3" aria-hidden="true">
      {[0, 1, 2].map((i) => (
        <div key={i} className="overflow-hidden rounded-lg border border-border bg-background/50">
          <div className="flex items-center justify-between border-b border-border bg-muted/30 px-4 py-3">
            <div className="flex min-w-0 items-center gap-2">
              <div className="size-4 shrink-0 rounded bg-muted animate-pulse motion-reduce:animate-none" />
              <div className="space-y-1.5">
                <div className="h-3.5 w-32 rounded bg-muted animate-pulse motion-reduce:animate-none" />
                <div className="h-3 w-48 rounded bg-muted/70 animate-pulse motion-reduce:animate-none" />
              </div>
            </div>
            <div className="h-5 w-16 rounded-full bg-muted animate-pulse motion-reduce:animate-none" />
          </div>
          {i === 0 ? (
            <div className="grid grid-cols-1 gap-1.5 p-2.5 lg:grid-cols-2 2xl:grid-cols-3">
              {[0, 1, 2, 3].map((j) => (
                <div key={j} className="h-24 rounded-md border border-border/60 bg-muted/20 animate-pulse motion-reduce:animate-none" />
              ))}
            </div>
          ) : null}
        </div>
      ))}
    </div>
  )
}

export function SchedulerStat({
  icon: Icon,
  label,
  value,
  hint,
  tone = "brand",
  ratioPct,
}: {
  icon: LucideIcon
  label: string
  value: string
  hint: string
  tone?: "brand" | "success" | "warning" | "danger"
  ratioPct?: number
}) {
  const toneClass = {
    brand: "bg-brand/10 text-brand",
    success: "bg-success/10 text-success",
    warning: "bg-warning/10 text-warning",
    danger: "bg-danger/10 text-danger",
  }[tone]
  const barClass = {
    brand: "bg-brand/80",
    success: "bg-success/80",
    warning: "bg-warning/80",
    danger: "bg-danger/80",
  }[tone]
  return (
    <Card className="ops-surface ops-panel-radius border py-0 shadow-none last:col-span-2 xl:last:col-span-1">
      <CardContent className="space-y-2 p-2.5 sm:p-3">
        <div className="flex items-start justify-between gap-2">
          <div className="min-w-0">
            <p className="text-xs text-muted-foreground sm:text-xs">{label}</p>
            <p className="mt-0.5 font-mono text-xl font-bold tracking-tight sm:text-2xl">{value}</p>
            <p className="mt-0.5 truncate text-xs text-muted-foreground sm:text-xs">{hint}</p>
          </div>
          <span className={cn("flex size-8 shrink-0 items-center justify-center rounded-md sm:size-9", toneClass)}>
            <Icon className="size-4" />
          </span>
        </div>
        {typeof ratioPct === "number" ? (
          <div className="h-1 w-full overflow-hidden rounded-full bg-muted/60">
            <div className={cn("h-full rounded-full transition-[width,opacity]", barClass)} style={{ width: `${Math.max(0, Math.min(100, ratioPct))}%` }} />
          </div>
        ) : null}
      </CardContent>
    </Card>
  )
}

export function Segmented({
  value,
  items,
  onChange,
  ariaLabel,
}: {
  value: string
  items: Array<{ value: string; label: string; icon?: LucideIcon }>
  onChange: (value: string) => void
  ariaLabel?: string
}) {
  return (
    <BaseSegmented
      ariaLabel={ariaLabel}
      value={value}
      onValueChange={onChange}
      options={items.map((item) => {
        const Icon = item.icon
        return {
          value: item.value,
          label: item.label,
          icon: Icon ? <Icon className="size-3.5" /> : undefined,
        }
      })}
    />
  )
}

export function Metric({ label, value, danger = false }: { label: string; value: string; danger?: boolean }) {
  return (
    <div className="rounded-md bg-muted/40 px-1.5 py-1">
      <p className="text-xs text-muted-foreground">{label}</p>
      <p className={cn("mt-0.5 truncate font-mono text-xs font-semibold transition-colors duration-[var(--ops-dur-normal)]", danger && "text-danger")}>{value}</p>
    </div>
  )
}
