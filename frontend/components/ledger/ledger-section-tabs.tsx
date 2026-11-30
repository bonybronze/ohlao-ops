"use client"

import { ChartNoAxesCombined, ListChecks, PackageCheck, WalletCards } from "lucide-react"
import { useNavigate } from "react-router-dom"
import type { ReactNode } from "react"
import { Tabs, TabsList, TabsTrigger } from "@/components/ui/tabs"

export type LedgerSection = "business" | "subscriptions" | "recharges" | "recharge-events"

const routes: Record<LedgerSection, string> = {
  business: "/ledger",
  subscriptions: "/ledger/subscriptions",
  recharges: "/ledger/recharges",
  "recharge-events": "/ledger/recharges/events",
}

export function LedgerSectionTabs({ value, children }: { value: LedgerSection; children?: ReactNode }) {
  const navigate = useNavigate()
  return (
    <div className="flex min-w-0 flex-col gap-2 @min-[1080px]:flex-row @min-[1080px]:items-start @min-[1080px]:justify-between">
      <Tabs className="min-w-0 @min-[1080px]:flex-1" value={value} onValueChange={(next) => navigate(routes[next as LedgerSection])}>
        <TabsList aria-label="财务核账视图" className="grid h-auto w-full grid-cols-2 gap-1 rounded-[var(--ui-radius)] border border-border bg-card p-1 shadow-none sm:h-10 sm:grid-cols-4 sm:gap-0">
          <TabsTrigger value="business" className="min-w-0 px-1 text-xs sm:px-2 sm:text-sm"><ChartNoAxesCombined className="hidden size-3.5 sm:block" />历史日结</TabsTrigger>
          <TabsTrigger value="subscriptions" className="min-w-0 px-1 text-xs sm:px-2 sm:text-sm"><PackageCheck className="hidden size-3.5 sm:block" />套餐账</TabsTrigger>
          <TabsTrigger value="recharges" className="min-w-0 px-1 text-xs sm:px-2 sm:text-sm"><WalletCards className="hidden size-3.5 sm:block" />充值汇总</TabsTrigger>
          <TabsTrigger value="recharge-events" className="min-w-0 px-1 text-xs sm:px-2 sm:text-sm"><ListChecks className="hidden size-3.5 sm:block" />充值明细</TabsTrigger>
        </TabsList>
      </Tabs>
      {children ? <div className="flex flex-wrap items-center justify-end gap-2 @min-[1080px]:max-w-[50%]">{children}</div> : null}
    </div>
  )
}
