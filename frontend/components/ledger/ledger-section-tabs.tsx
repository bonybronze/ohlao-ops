"use client"

import type { ReactNode } from "react"

export type LedgerSection = "business" | "subscriptions" | "recharges" | "recharge-events"

export function LedgerSectionTabs({ children }: { value?: LedgerSection; children?: ReactNode }) {
  if (!children) return null
  return (
    <div className="flex min-w-0 flex-wrap items-center justify-between gap-2">
      {children}
    </div>
  )
}
