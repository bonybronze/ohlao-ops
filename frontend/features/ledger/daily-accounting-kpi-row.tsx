"use client"

import { Calculator, CalendarDays, CheckCircle2 } from "lucide-react"
import { KpiMetricCard } from "@/components/ui/kpi-metric-card"
import { money } from "@/lib/format"
import type { OHLaoDailyAccountingSnapshot } from "@/lib/api-types"
import { percent } from "@/features/ledger/daily-accounting-helpers"

export interface DailyAccountingKpiRowProps {
  summary?: OHLaoDailyAccountingSnapshot["summary"]
  rangeLabel?: string
  onOpenExternalCosts?: () => void
}

/** 日结对账核心 6 项汇总指标卡片栏。 */
export function DailyAccountingKpiRow({ summary, rangeLabel, onOpenExternalCosts }: DailyAccountingKpiRowProps) {
  const profit = summary?.operating_profit ?? 0
  return (
    <div className="grid grid-cols-2 gap-2 @min-[800px]:grid-cols-3 @min-[1320px]:grid-cols-6">
      <KpiMetricCard
        label="已结账"
        value={`${summary?.confirmed_days ?? 0} 天`}
        hint={rangeLabel ?? "当前范围"}
        icon={<CheckCircle2 className="size-3.5" />}
      />
      <KpiMetricCard
        label="客户收入"
        value={money(summary?.customer_revenue ?? 0, { precise: true })}
        hint="已排除管理员"
        icon={<Calculator className="size-3.5" />}
        valueClassName="text-brand"
      />
      <KpiMetricCard
        label="渠道成本"
        value={money(summary?.channel_cost ?? 0, { precise: true })}
        hint="确认后的上游扣款"
        icon={<CalendarDays className="size-3.5" />}
        valueClassName="text-warning"
      />
      <KpiMetricCard
        label="外购成本"
        value={money(summary?.external_cost ?? 0, { precise: true })}
        hint="手工成本流水"
        icon={<CalendarDays className="size-3.5" />}
        title={onOpenExternalCosts ? "点击打开外购成本流水抽屉" : undefined}
        onClick={onOpenExternalCosts}
      />
      <KpiMetricCard
        label="管理员成本"
        value={money(summary?.administrator_cost ?? 0, { precise: true })}
        hint="单独列示，不分摊"
        icon={<CalendarDays className="size-3.5" />}
      />
      <KpiMetricCard
        label="最终利润"
        value={money(profit, { precise: true })}
        hint={`毛利率 ${percent(summary?.profit_rate)}`}
        icon={<Calculator className="size-3.5" />}
        valueClassName={profit < 0 ? "text-danger" : "text-success"}
      />
    </div>
  )
}
