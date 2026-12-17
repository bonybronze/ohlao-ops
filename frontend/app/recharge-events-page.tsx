"use client"

import { useNavigate } from "react-router-dom"
import { RechargeLedgerView } from "@/app/recharge-ledger-view"

export default function RechargeEventsPage() {
  const navigate = useNavigate()
  return (
    <div className="flex flex-1 flex-col gap-3">
      <RechargeLedgerView view="events" onOpenSummary={() => navigate("/ledger/recharges")} />
    </div>
  )
}
