"use client"

import { memo, useMemo, useState } from "react"
import { Segmented } from "@/components/ui/segmented"
import { KineticCard, UiLiveSpreadChart, type LiveSpreadPoint, type LiveSpreadSummaryStat } from "@/components/charts/kinetic"
import { useBalanceTrend, useCostTrend } from "@/lib/queries"
import { money } from "@/lib/format"

function formatDay(iso: string) {
  const d = new Date(iso)
  if (Number.isNaN(d.getTime())) return iso
  return `${d.getMonth() + 1}月${d.getDate()}日`
}

interface MergedPoint {
  day: string
  balance: number
  cost: number
}

export const BalanceOverview = memo(function BalanceOverview() {
  const [days, setDays] = useState<"7" | "30">("7")
  const numericDays = days === "30" ? 30 : 7
  const trend = useBalanceTrend(numericDays)
  const costTrend = useCostTrend(numericDays)

  const { points, periodCost, averageCost, latestBalance, firstBalance, balanceDelta } = useMemo(() => {
    const trendMap = new Map<string, { day: string; balance: number | null; cost: number | null }>()

    for (const point of trend.data ?? []) {
      const existing = trendMap.get(point.day)
      trendMap.set(point.day, {
        day: formatDay(point.day),
        balance: point.balance,
        cost: existing?.cost ?? null,
      })
    }
    for (const point of costTrend.data ?? []) {
      const existing = trendMap.get(point.day)
      trendMap.set(point.day, {
        day: existing?.day ?? formatDay(point.day),
        balance: existing?.balance ?? null,
        cost: point.cost,
      })
    }

    const sorted: MergedPoint[] = Array.from(trendMap.entries())
      .sort(([a], [b]) => new Date(a).getTime() - new Date(b).getTime())
      .map(([, value]) => ({
        day: value.day,
        balance: value.balance ?? 0,
        cost: value.cost ?? 0,
      }))

    const computedPeriodCost = sorted.reduce((sum, pt) => sum + pt.cost, 0)
    const computedAverageCost = sorted.length > 0 ? Math.round((computedPeriodCost / sorted.length) * 100) / 100 : 0
    const latest = sorted.at(-1)?.balance ?? null
    const first = sorted[0]?.balance ?? null
    const delta = latest != null && first != null ? Math.round((latest - first) * 10000) / 10000 : null

    const livePoints: LiveSpreadPoint[] = sorted.map((pt) => ({
      label: pt.day,
      primary: pt.balance,
      secondary: pt.cost,
    }))

    return {
      points: livePoints,
      periodCost: computedPeriodCost,
      averageCost: computedAverageCost,
      latestBalance: latest,
      firstBalance: first,
      balanceDelta: delta,
    }
  }, [costTrend.data, trend.data])

  const isLoading = trend.loading || costTrend.loading

  const restStats = useMemo<LiveSpreadSummaryStat[]>(
    () => [
      {
        label: "期末余额",
        value: money(latestBalance),
        tone: (latestBalance ?? 0) < 0 ? "danger" : "default",
      },
      {
        label: `${numericDays}天渠道成本`,
        value: money(periodCost),
        tone: "muted",
      },
      {
        label: "日均成本",
        value: money(averageCost),
        hint:
          balanceDelta == null
            ? undefined
            : `余额 ${balanceDelta >= 0 ? "+" : ""}${money(balanceDelta)}`,
        tone: "default",
      },
    ],
    [averageCost, balanceDelta, latestBalance, numericDays, periodCost],
  )

  const rangeSwitcher = (
    <Segmented
      ariaLabel="趋势周期"
      value={days}
      onValueChange={setDays}
      options={[
        { value: "7", label: "7天" },
        { value: "30", label: "30天" },
      ]}
    />
  )

  if (isLoading) {
    return (
      <KineticCard className="h-full min-h-0" spotlight={false}>
        <div className="flex min-h-12 shrink-0 items-center justify-between border-b border-border/65 px-4 py-2.5">
          <h3 className="text-[13px] font-medium tracking-[-0.01em] text-foreground">资金与成本趋势</h3>
          {rangeSwitcher}
        </div>
        <div className="flex flex-1 flex-col justify-end gap-2.5 p-4" aria-busy="true">
          <div className="flex flex-1 items-end gap-2.5 px-2">
            <div className="h-[38%] flex-1 animate-pulse rounded-sm bg-muted/65" />
            <div className="h-[62%] flex-1 animate-pulse rounded-sm bg-muted/65" />
            <div className="h-[48%] flex-1 animate-pulse rounded-sm bg-muted/65" />
            <div className="h-[74%] flex-1 animate-pulse rounded-sm bg-muted/65" />
            <div className="h-[55%] flex-1 animate-pulse rounded-sm bg-muted/65" />
            <div className="h-[82%] flex-1 animate-pulse rounded-sm bg-muted/65" />
            <div className="h-[64%] flex-1 animate-pulse rounded-sm bg-muted/65" />
          </div>
          <div className="h-px w-full bg-border/60" />
        </div>
      </KineticCard>
    )
  }

  return (
    <UiLiveSpreadChart
      title="资金与成本趋势"
      subtitle="划过曲线追焦当日余额与日成本"
      headerExtra={rangeSwitcher}
      points={points}
      mode="dual-axis"
      primaryLabel="渠道余额"
      secondaryLabel="日消费成本"
      primaryColor="var(--foreground)"
      secondaryColor="var(--warning)"
      restStats={restStats}
      formatScrubStats={({ primary, secondary }) => {
        const deltaFromFirst = firstBalance != null ? primary - firstBalance : null
        return [
          {
            label: "当日余额",
            value: money(primary),
            tone: primary < 0 ? "danger" : "default",
          },
          {
            label: "当日消费",
            value: money(secondary),
            tone: "warning",
          },
          {
            label: "较首日变化",
            value:
              deltaFromFirst == null
                ? "—"
                : `${deltaFromFirst >= 0 ? "+" : ""}${money(deltaFromFirst)}`,
            tone:
              deltaFromFirst == null
                ? "muted"
                : deltaFromFirst < 0
                  ? "danger"
                  : "success",
          },
        ]
      }}
      emptyText="暂无趋势采样，等待下次扫描或手动刷新"
      heightClass="h-[192px] lg:h-auto lg:min-h-[188px]"
      className="h-full min-h-0"
    />
  )
})
