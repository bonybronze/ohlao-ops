"use client"

import { Activity, Server } from "lucide-react"
import { useLocation, useNavigate } from "react-router-dom"
import { Tabs, TabsList, TabsTrigger } from "@/components/ui/tabs"

type MonitorView = "runtime" | "status"

function monitorView(pathname: string): MonitorView {
  return pathname === "/pools" || pathname === "/status" ? "status" : "runtime"
}

export function MonitorWorkspaceTabs() {
  const location = useLocation()
  const navigate = useNavigate()

  function changeView(value: string) {
    navigate(value === "status" ? "/pools" : "/runtime")
  }

  return (
    <div className="flex items-center justify-between gap-3 border-b border-border/70 pb-2">
      <Tabs value={monitorView(location.pathname)} onValueChange={changeView}>
        <TabsList className="grid h-9 w-full min-w-56 grid-cols-2 sm:w-80">
          <TabsTrigger value="runtime" className="gap-1.5 text-xs sm:text-sm">
            <Activity className="size-3.5" />
            实时监控
          </TabsTrigger>
          <TabsTrigger value="status" className="gap-1.5 text-xs sm:text-sm">
            <Server className="size-3.5" />
            号池与状态
          </TabsTrigger>
        </TabsList>
      </Tabs>
    </div>
  )
}
