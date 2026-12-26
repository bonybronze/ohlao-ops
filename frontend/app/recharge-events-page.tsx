"use client"

import { useNavigate, useSearchParams } from "react-router-dom"
import { RechargeLedgerView } from "@/features/ledger/recharge-ledger-view"

export default function RechargeEventsPage() {
  const navigate = useNavigate()
  const [searchParams] = useSearchParams()
  const initialChannelID = searchParams.get("channel_id")?.trim() || undefined
  return (
    <div className="flex flex-1 flex-col gap-3">
      <RechargeLedgerView
        view="events"
        initialChannelID={initialChannelID}
        onOpenSummary={() => navigate("/ledger/recharges")}
      />
    </div>
  )
}
