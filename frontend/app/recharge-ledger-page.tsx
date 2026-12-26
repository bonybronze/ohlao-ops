"use client"

import { useNavigate } from "react-router-dom"
import { RechargeLedgerView } from "@/features/ledger/recharge-ledger-view"

export default function RechargeLedgerPage() {
  const navigate = useNavigate()
  return (
    <div className="flex flex-1 flex-col gap-3">
      <RechargeLedgerView
        view="summary"
        onOpenEvents={() => navigate("/ledger/recharges/events")}
        onOpenChannelEvents={(channelID) => navigate(`/ledger/recharges/events?channel_id=${channelID}`)}
      />
    </div>
  )
}
