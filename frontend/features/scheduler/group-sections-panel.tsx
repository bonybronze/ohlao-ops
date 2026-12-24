"use client"

import { Activity, ChevronRight, Layers3, LayoutGrid, List, ListChecks, Lock, Search, Unlock, UserPlus } from "lucide-react"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card"
import { PlatformBadge } from "@/components/ui/platform-badge"
import { SearchInput } from "@/components/ui/search-input"
import { Segmented } from "@/components/ui/segmented"
import { cn } from "@/lib/utils"
import { money } from "@/lib/format"
import type {
  OHLaoGroupEconomicsRow,
  OHLaoRateMonitorEntry,
  OHLaoSchedulerAccount,
  OHLaoSchedulerGroup,
  SchedulerPriorityPreset,
} from "@/lib/api-types"
import {
  isSlowAccount,
  type AccountSection,
  type GroupAccountCheckState,
  type GroupMode,
  type GroupRiskFilter,
  type ViewMode,
} from "@/features/scheduler/shared"
import {
  AccountCards,
  AccountChecklist,
  AccountTable,
  SchedulerSkeleton,
  SectionPoolSummary,
} from "@/features/scheduler/account-views"

export interface SchedulerGroupSectionsPanelProps {
  groupMode: GroupMode
  onGroupModeChange: (mode: GroupMode) => void
  viewMode: ViewMode
  onViewModeChange: (mode: ViewMode) => void
  input: string
  onInputChange: (val: string) => void
  query: string
  onSearchSubmit: (val: string) => void
  onSearchClear: () => void
  sourceConnected?: boolean
  sourceError?: string
  loading: boolean
  sections: AccountSection[]
  expandedSection: string | null
  onToggleSection: (name: string) => void
  canWrite: boolean
  priorityPresets: SchedulerPriorityPreset[]
  prioritySavingID: number | null
  activeSavingID: number | null
  scheduleSavingID: number | null
  rateGuardSavingID: number | null
  onPriorityChange: (account: OHLaoSchedulerAccount, priority: number) => void
  onToggleActive: (account: OHLaoSchedulerAccount) => void
  onToggleSchedulable: (account: OHLaoSchedulerAccount) => void
  onToggleRateGuardExemption: (account: OHLaoSchedulerAccount) => void
  groupCheck: GroupAccountCheckState
  onCheckGroupAccounts: (group: OHLaoSchedulerGroup) => void
  onManageGroupAccounts?: (group: OHLaoSchedulerGroup) => void
  onDeleteAccount?: (account: OHLaoSchedulerAccount) => void
  deletingAccountID?: number | null
  rateByKey?: Map<string, OHLaoRateMonitorEntry>
  economicsByGroupID?: Map<number, OHLaoGroupEconomicsRow>
  busyLockGroupID?: number | null
  onTogglePriorityLock?: (groupID: number, groupName: string, platform: string, lock: boolean) => void
  riskFilter?: GroupRiskFilter
  onRiskFilterChange?: (filter: GroupRiskFilter) => void
  groupSummary?: {
    filtered?: boolean
    matchedGroups?: number
    totalGroups: number
    emptyGroups: number
    ungroupedAccounts: number
    totalAccounts: number
  }
}

export function SchedulerGroupSectionsPanel({
  groupMode,
  onGroupModeChange,
  viewMode,
  onViewModeChange,
  input,
  onInputChange,
  query,
  onSearchSubmit,
  onSearchClear,
  sourceConnected,
  sourceError,
  loading,
  sections,
  expandedSection,
  onToggleSection,
  canWrite,
  priorityPresets,
  prioritySavingID,
  activeSavingID,
  scheduleSavingID,
  rateGuardSavingID,
  onPriorityChange,
  onToggleActive,
  onToggleSchedulable,
  onToggleRateGuardExemption,
  groupCheck,
  onCheckGroupAccounts,
  onManageGroupAccounts,
  onDeleteAccount,
  deletingAccountID,
  rateByKey,
  economicsByGroupID,
  busyLockGroupID,
  onTogglePriorityLock,
  riskFilter = "all",
  onRiskFilterChange,
  groupSummary,
}: SchedulerGroupSectionsPanelProps) {
  function countInvertedInSection(section: AccountSection): number {
    if (!rateByKey || rateByKey.size === 0) return 0
    let cnt = 0
    for (const acc of section.accounts) {
      const groupName = section.group?.name ?? section.name
      const entry = (groupName ? rateByKey.get(`${acc.id}:${groupName}`) : undefined) ?? rateByKey.get(String(acc.id))
      if (!entry || entry.rate_guard_exempt || !entry.matched) continue
      const m = entry.effective_margin ?? entry.margin
      if (m != null && m < -0.01) cnt++
    }
    return cnt
  }

  const visibleSections = sections.filter((section) => {
    if (riskFilter === "all") return true
    const econ = section.group?.id ? economicsByGroupID?.get(section.group.id) : undefined
    if (riskFilter === "single") {
      return Boolean(econ?.single_provider_risk)
    }
    return section.errors > 0 || countInvertedInSection(section) > 0 || Boolean(econ?.priority_inverted) || Boolean(econ?.single_provider_risk)
  })

  return (
    <Card className="ops-surface rounded-[var(--ui-panel-radius)] border shadow-none">
      <CardHeader className="flex flex-col gap-3 pb-3 2xl:flex-row 2xl:items-center 2xl:justify-between">
        <div className="flex flex-wrap items-center gap-2">
          <div>
            <CardTitle className="text-base font-semibold">分组调度与毛利总览</CardTitle>
            {groupMode === "group" && groupSummary ? (
              <p className="mt-0.5 text-xs text-muted-foreground tabular-nums">
                {groupSummary.filtered ? (
                  <>
                    筛选命中 {groupSummary.matchedGroups ?? sections.length} 个分组 · {groupSummary.totalAccounts} 个账号
                  </>
                ) : (
                  <>
                    共 {groupSummary.totalGroups} 个分组
                    {groupSummary.emptyGroups > 0 ? `（含 ${groupSummary.emptyGroups} 个暂无账号）` : ""}
                    {" · "}{groupSummary.totalAccounts} 个账号
                    {groupSummary.ungroupedAccounts > 0 ? ` · 未分组 ${groupSummary.ungroupedAccounts}` : ""}
                  </>
                )}
              </p>
            ) : null}
          </div>
          <Segmented
            ariaLabel="分组维度"
            value={groupMode}
            onValueChange={(v) => onGroupModeChange(v as GroupMode)}
            options={[
              { value: "group", label: "按分组" },
              { value: "channel", label: "按渠道" },
            ]}
          />
          {onRiskFilterChange ? (
            <Segmented
              ariaLabel="风险筛选"
              value={riskFilter}
              onValueChange={(v) => onRiskFilterChange(v as GroupRiskFilter)}
              options={[
                { value: "all", label: "全部" },
                { value: "issues", label: "异常/倒挂" },
                { value: "single", label: "单点风险" },
              ]}
            />
          ) : null}
          <Segmented
            ariaLabel="展示视图"
            value={viewMode}
            onValueChange={(v) => onViewModeChange(v as ViewMode)}
            options={[
              { value: "cards", label: "卡片", icon: <LayoutGrid className="size-3.5" /> },
              { value: "list", label: "列表", icon: <List className="size-3.5" /> },
              { value: "checklist", label: "清单", icon: <ListChecks className="size-3.5" /> },
            ]}
          />
        </div>
        <form
          className="flex w-full gap-2 2xl:w-96"
          onSubmit={(e) => {
            e.preventDefault()
            onSearchSubmit(input.trim())
          }}
        >
          <SearchInput
            value={input}
            onChange={(next) => {
              onInputChange(next)
              if (!next && query) onSearchClear()
            }}
            className="min-w-0 flex-1"
            placeholder="搜索账号、平台、状态"
          />
          <Button type="submit" variant="outline" size="sm" className="h-8 rounded-[var(--ui-radius)] text-xs">
            搜索
          </Button>
        </form>
      </CardHeader>
      <CardContent className="px-4 pb-4">
        {sourceError ? (
          <div className="mb-3 rounded-[var(--ui-radius)] border border-danger/30 bg-danger/5 px-3 py-2 text-sm text-danger">
            {sourceError}
          </div>
        ) : null}

        <div
          className={cn(
            "max-h-[720px] overflow-y-auto pr-1",
            viewMode === "cards"
              ? "grid grid-cols-1 items-start gap-3 md:grid-cols-2 xl:grid-cols-3"
              : "space-y-3",
          )}
        >
          {loading && sections.length === 0 ? (
            <div className={viewMode === "cards" ? "md:col-span-2 xl:col-span-3" : undefined}>
              <SchedulerSkeleton />
            </div>
          ) : null}
          {visibleSections.map((section) => {
            const isCollapsed = expandedSection !== section.name
            const slowCount = section.accounts.filter(isSlowAccount).length
            const invertedCount = countInvertedInSection(section)
            const econ = section.group?.id ? economicsByGroupID?.get(section.group.id) : undefined
            if (viewMode === "cards" && isCollapsed) {
              const statusDotClass =
                section.errors > 0
                  ? "bg-danger"
                  : section.schedulable > 0
                    ? "bg-success"
                    : "bg-warning"
              return (
                <div
                  key={section.name}
                  className="ops-surface ops-card-motion group flex flex-col justify-between gap-2.5 rounded-[var(--ui-panel-radius)] border p-3 text-left transition-colors hover:border-brand/45"
                >
                  <button
                    type="button"
                    onClick={() => onToggleSection(section.name)}
                    className="flex w-full flex-col gap-2.5 text-left"
                  >
                    <div className="flex items-start justify-between gap-2">
                      <div className="flex min-w-0 items-center gap-1.5">
                        <span className={cn("size-2 shrink-0 rounded-full", statusDotClass)} />
                        <p className="truncate text-sm font-semibold text-foreground" title={section.name}>
                          {section.name}
                        </p>
                        {groupMode === "group" && section.group?.platform ? (
                          <PlatformBadge platform={section.group.platform} compact />
                        ) : null}
                      </div>
                      <Badge
                        variant="outline"
                        className={cn(
                          "shrink-0 px-1.5 py-0 text-[0.75rem] tabular-nums",
                          section.errors > 0 ? "border-danger/30 text-danger" : "border-success/30 text-success",
                        )}
                      >
                        请求 {section.requests}
                      </Badge>
                    </div>

                    <div className="grid grid-cols-4 gap-1.5 rounded-md border border-border/70 bg-background/55 px-2 py-1.5 text-center">
                      <div>
                        <p className="text-[0.75rem] text-muted-foreground">可调度</p>
                        <p className="font-mono text-xs font-semibold text-success tabular-nums">{section.schedulable}</p>
                      </div>
                      <div>
                        <p className="text-[0.75rem] text-muted-foreground">已暂停</p>
                        <p className="font-mono text-xs font-semibold text-muted-foreground tabular-nums">{section.paused}</p>
                      </div>
                      <div>
                        <p className="text-[0.75rem] text-muted-foreground">错误</p>
                        <p className={cn("font-mono text-xs font-semibold tabular-nums", section.errors > 0 ? "text-danger" : "text-foreground")}>
                          {section.errors}
                        </p>
                      </div>
                      <div>
                        <p className="text-[0.75rem] text-muted-foreground">慢源</p>
                        <p className={cn("font-mono text-xs font-semibold tabular-nums", slowCount > 0 ? "text-warning" : "text-foreground")}>
                          {slowCount}
                        </p>
                      </div>
                    </div>
                  </button>

                  <div className="flex flex-wrap items-center justify-between gap-2 pt-0.5 text-xs">
                    <button
                      type="button"
                      onClick={() => onToggleSection(section.name)}
                      className="inline-flex items-center gap-1 text-muted-foreground tabular-nums hover:text-foreground"
                    >
                      <ChevronRight className="size-3.5 text-muted-foreground transition-transform group-hover:translate-x-0.5" />
                      共 {section.accounts.length} 个账号
                    </button>
                    {groupMode === "group" && section.group && (section.group.available_balance_usd != null || section.group.avg_quota_remaining_pct != null) ? (
                      <div className="flex flex-wrap items-center gap-1">
                        {section.group.available_balance_usd != null ? (
                          <span
                            className={cn(
                              "rounded border px-1.5 py-px font-mono text-[0.75rem] font-medium tabular-nums",
                              (section.group.low_balance_channel_count ?? 0) > 0
                                ? "border-warning/35 bg-warning/10 text-warning"
                                : "border-success/30 bg-success/10 text-success",
                            )}
                            title={`按组去重聚合 ${section.group.balance_channel_count ?? 0} 个绑定渠道可用余额${(section.group.low_balance_channel_count ?? 0) > 0 ? `（含 ${section.group.low_balance_channel_count} 个低余额）` : ""}`}
                          >
                            可用 {money(section.group.available_balance_usd)} · {section.group.balance_channel_count ?? 0}渠道
                          </span>
                        ) : null}
                        {section.group.avg_quota_remaining_pct != null ? (
                          <span className="rounded border border-brand/30 bg-brand/10 px-1.5 py-px font-mono text-[0.75rem] font-medium text-brand tabular-nums">
                            配额余量 {section.group.avg_quota_remaining_pct.toFixed(0)}%
                          </span>
                        ) : null}
                      </div>
                    ) : null}
                    {groupMode === "group" && section.group ? (
                      <>
                        {onManageGroupAccounts ? (
                          <Button
                            type="button"
                            variant="outline"
                            size="sm"
                            className="h-7 gap-1 px-2 text-[0.75rem]"
                            disabled={!canWrite}
                            onClick={() => onManageGroupAccounts(section.group!)}
                            title={section.group.id === 0 ? "处理未分组账号：移入同平台分组、测活或删除账号" : "管理该分组内的账号：添加已有账号到本组、从本组移除、删除账号"}
                          >
                            <UserPlus className="size-3" />
                            {section.group.id === 0 ? "处理账号" : "管理账号"}
                          </Button>
                        ) : null}
                        <Button
                          type="button"
                          variant="outline"
                          size="sm"
                          className="h-7 gap-1 px-2 text-[0.75rem]"
                          disabled={groupCheck.running}
                          onClick={() => onCheckGroupAccounts(section.group!)}
                        >
                          <Activity className={cn("size-3", groupCheck.running && groupCheck.group?.id === section.group.id && "animate-pulse")} />
                          {groupCheck.running && groupCheck.group?.id === section.group.id
                            ? `检查中 ${groupCheck.completed}/${groupCheck.total || "-"}`
                            : "检查账号"}
                        </Button>
                      </>
                    ) : null}
                  </div>
                </div>
              )
            }

            return (
              <div
                key={section.name}
                className={cn(
                  "ops-group-section overflow-hidden rounded-[var(--ui-panel-radius)] border border-border bg-background/50",
                  viewMode === "cards" && !isCollapsed && "md:col-span-2 xl:col-span-3",
                )}
              >
                <div className="ops-group-row flex flex-col gap-2 border-b border-border px-3 py-2.5 sm:flex-row sm:items-center">
                  <button
                    type="button"
                    onClick={() => onToggleSection(section.name)}
                    className="flex min-w-0 flex-1 items-center gap-2 rounded px-1 py-0.5 text-left transition-colors duration-200 hover:text-primary"
                  >
                    <ChevronRight className={cn("size-4 shrink-0 text-muted-foreground transition-transform duration-200 motion-reduce:transition-none", !isCollapsed && "rotate-90")} />
                    <div className="min-w-0">
                      <div className="ops-group-badges flex flex-wrap items-center gap-x-1.5 gap-y-1">
                        <p className="ops-group-name truncate text-sm font-semibold">{section.name}</p>
                        {groupMode === "group" && section.group?.platform ? (
                          <PlatformBadge platform={section.group.platform} compact />
                        ) : null}
                        {econ ? (
                          <Badge variant="outline" className="px-1.5 py-0 font-mono text-[0.75rem] tabular-nums text-foreground">
                            卖价 {Number(econ.sell_rate.toFixed(4))}× · 成本 {Number(econ.min_cost.toFixed(3))}~{Number(econ.max_cost.toFixed(3))}×
                          </Badge>
                        ) : null}
                        {invertedCount > 0 ? (
                          <Badge variant="outline" className="border-danger/40 bg-danger/10 px-1.5 py-0 text-[0.75rem] text-danger">
                            倒挂 {invertedCount}
                          </Badge>
                        ) : null}
                        {econ ? (
                          <Badge
                            variant="outline"
                            className={cn(
                              "px-1.5 py-0 font-mono text-[0.75rem] tabular-nums",
                              econ.single_provider_risk
                                ? "border-warning/40 bg-warning/10 text-warning"
                                : "border-success/30 text-success",
                            )}
                          >
                            {econ.single_provider_risk ? `单点 ${econ.unique_providers}/${econ.min_unique_providers}家` : `${econ.unique_providers}家上游`}
                          </Badge>
                        ) : null}
                        {groupMode === "group" && section.group?.available_balance_usd != null ? (
                          <Badge
                            variant="outline"
                            className={cn(
                              "px-1.5 py-0 font-mono text-[0.75rem] tabular-nums",
                              (section.group.low_balance_channel_count ?? 0) > 0
                                ? "border-warning/35 bg-warning/10 text-warning"
                                : "border-success/30 bg-success/10 text-success",
                            )}
                          >
                            可用总额 {money(section.group.available_balance_usd)} · {section.group.balance_channel_count ?? 0} 渠道
                          </Badge>
                        ) : null}
                        {groupMode === "group" && section.group?.avg_quota_remaining_pct != null ? (
                          <Badge variant="outline" className="border-brand/30 bg-brand/10 px-1.5 py-0 font-mono text-[0.75rem] text-brand tabular-nums">
                            OAuth 余量 {section.group.avg_quota_remaining_pct.toFixed(0)}%
                          </Badge>
                        ) : null}
                        {groupMode === "group" && section.group?.priority_min != null && section.group?.priority_max != null ? (
                          <span className="rounded bg-muted px-1.5 py-px font-mono text-[0.75rem] text-muted-foreground tabular-nums">
                            P{section.group.priority_min}–P{section.group.priority_max}
                            {section.group.scheduling_mode === "weighted_lb" ? " · 加权LB" : ""}
                          </span>
                        ) : null}
                      </div>
                      <p className="text-xs text-muted-foreground">
                        {section.accounts.length} 个账号 · 可调度 {section.schedulable} · 已暂停 {section.paused} · 错误 {section.errors} · 慢源 {slowCount}
                      </p>
                    </div>
                  </button>
                  <div className="flex shrink-0 items-center gap-2 pl-7 sm:pl-0">
                    {econ && onTogglePriorityLock ? (
                      <Button
                        type="button"
                        variant="outline"
                        size="sm"
                        className={cn(
                          "h-7 gap-1 px-2 text-xs",
                          econ.priority_order_locked ? "border-brand/45 bg-brand/10 text-brand" : "text-muted-foreground",
                        )}
                        disabled={!canWrite || busyLockGroupID === econ.group_id}
                        title={econ.priority_order_locked ? "已锁定手工顺位，自动成本提权将跳过本组；点击解锁" : "锁定当前组内手工优先级顺位，防止自动重排"}
                        onClick={() => onTogglePriorityLock(econ.group_id, econ.group_name, econ.platform, !econ.priority_order_locked)}
                      >
                        {econ.priority_order_locked ? <Lock className="size-3" /> : <Unlock className="size-3" />}
                        {econ.priority_order_locked ? "顺位已锁" : "锁定顺位"}
                      </Button>
                    ) : null}
                    <Badge variant="outline" className={section.errors > 0 ? "border-danger/30 text-danger" : "border-success/30 text-success"}>
                      请求 {section.requests}
                    </Badge>
                    {groupMode === "group" && section.group ? (
                      <>
                        {onManageGroupAccounts ? (
                          <Button
                            type="button"
                            variant="outline"
                            size="sm"
                            className="h-7 gap-1.5"
                            disabled={!canWrite}
                            onClick={() => onManageGroupAccounts(section.group!)}
                            title={section.group.id === 0 ? "处理未分组账号：移入同平台分组、测活或删除账号" : "管理该分组内的账号：添加已有账号到本组、从本组移除、删除账号"}
                          >
                            <UserPlus className="size-3.5" />
                            {section.group.id === 0 ? "处理账号" : "管理账号"}
                          </Button>
                        ) : null}
                        <Button
                          type="button"
                          variant="outline"
                          size="sm"
                          className="h-7 gap-1.5"
                          disabled={groupCheck.running}
                          onClick={() => onCheckGroupAccounts(section.group!)}
                        >
                          <Activity className={cn("size-3.5", groupCheck.running && groupCheck.group?.id === section.group.id && "animate-pulse")} />
                          {groupCheck.running && groupCheck.group?.id === section.group.id
                            ? `检查中 ${groupCheck.completed}/${groupCheck.total || "-"}`
                            : "检查账号"}
                        </Button>
                      </>
                    ) : null}
                  </div>
                </div>

                {isCollapsed ? null : (
                  <div className="p-2.5">
                    <SectionPoolSummary section={section} />
                    {viewMode === "cards" ? (
                      <AccountCards
                        section={section}
                        mode={groupMode}
                        canWrite={canWrite}
                        priorityPresets={priorityPresets}
                        rateByKey={rateByKey}
                        savingPriorityID={prioritySavingID}
                        activeSavingID={activeSavingID}
                        onPriorityChange={onPriorityChange}
                        onToggleActive={onToggleActive}
                        scheduleSavingID={scheduleSavingID}
                        onToggleSchedulable={onToggleSchedulable}
                        rateGuardSavingID={rateGuardSavingID}
                        onToggleRateGuardExemption={onToggleRateGuardExemption}
                        onDeleteAccount={onDeleteAccount}
                        deletingAccountID={deletingAccountID}
                      />
                    ) : null}
                    {viewMode === "list" ? (
                      <AccountTable
                        section={section}
                        mode={groupMode}
                        canWrite={canWrite}
                        priorityPresets={priorityPresets}
                        rateByKey={rateByKey}
                        savingPriorityID={prioritySavingID}
                        activeSavingID={activeSavingID}
                        onPriorityChange={onPriorityChange}
                        onToggleActive={onToggleActive}
                        scheduleSavingID={scheduleSavingID}
                        onToggleSchedulable={onToggleSchedulable}
                        rateGuardSavingID={rateGuardSavingID}
                        onToggleRateGuardExemption={onToggleRateGuardExemption}
                        onDeleteAccount={onDeleteAccount}
                        deletingAccountID={deletingAccountID}
                      />
                    ) : null}
                    {viewMode === "checklist" ? (
                      <AccountChecklist
                        section={section}
                        mode={groupMode}
                        canWrite={canWrite}
                        priorityPresets={priorityPresets}
                        rateByKey={rateByKey}
                        savingPriorityID={prioritySavingID}
                        activeSavingID={activeSavingID}
                        onPriorityChange={onPriorityChange}
                        onToggleActive={onToggleActive}
                        scheduleSavingID={scheduleSavingID}
                        onToggleSchedulable={onToggleSchedulable}
                        rateGuardSavingID={rateGuardSavingID}
                        onToggleRateGuardExemption={onToggleRateGuardExemption}
                        onDeleteAccount={onDeleteAccount}
                        deletingAccountID={deletingAccountID}
                      />
                    ) : null}
                  </div>
                )}
              </div>
            )
          })}

          {!loading && visibleSections.length === 0 ? (
            <div className={cn("flex flex-col items-center gap-2 rounded-lg border border-dashed border-border px-6 py-10 text-center", viewMode === "cards" && "md:col-span-2 xl:col-span-3")}>
              {query ? (
                <>
                  <Search className="size-6 text-muted-foreground/60" />
                  <p className="text-sm text-muted-foreground">没有匹配“{query}”的账号</p>
                  <Button
                    type="button"
                    variant="outline"
                    size="sm"
                    onClick={onSearchClear}
                    className="h-7 text-xs"
                  >
                    重置搜索条件
                  </Button>
                </>
              ) : (
                <>
                  <Layers3 className="size-6 text-muted-foreground/60" />
                  <p className="text-sm text-muted-foreground">
                    {sourceConnected ? "暂无可展示的调度账号" : "数据源未连接，暂时无法拉取账号"}
                  </p>
                </>
              )}
            </div>
          ) : null}
        </div>
      </CardContent>
    </Card>
  )
}
