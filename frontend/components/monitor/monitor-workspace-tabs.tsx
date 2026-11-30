"use client"

import { Activity, Layers, Server } from "lucide-react"
import { useLocation, useNavigate } from "react-router-dom"
import { Tabs, TabsList, TabsTrigger } from "@/components/ui/tabs"

type MonitorView = "runtime" | "status" | "pools"

function monitorView(pathname: string): MonitorView {
  if (pathname === "/pools") return "pools"
  if (pathname === "/status") return "status"
  return "runtime"
}

export function MonitorWorkspaceTabs() {
  const location = useLocation()
  const navigate = useNavigate()

  function changeView(value: string) {
    if (value === "status") {
      navigate("/status")
      return
    }
    if (value === "pools") {
      navigate("/pools")
      return
    }
    navigate("/runtime")
  }

  return (
    <div className="flex items-center justify-between gap-3 border-b border-border/70 pb-2">
      <Tabs value={monitorView(location.pathname)} onValueChange={changeView}>
        <TabsList className="grid h-9 w-full min-w-72 grid-cols-3 sm:w-[390px]">
          <TabsTrigger value="runtime" className="gap-1.5 text-xs sm:text-sm">
            <Activity className="size-3.5" />
            实时监控
          </TabsTrigger>
          <TabsTrigger value="status" className="gap-1.5 text-xs sm:text-sm">
            <Server className="size-3.5" />
            状态监控
          </TabsTrigger>
          <TabsTrigger value="pools" className="gap-1.5 text-xs sm:text-sm">
            <Layers className="size-3.5" />
            号池管理
          </TabsTrigger>
        </TabsList>
      </Tabs>
    </div>
  )
}
