"use client"

import { Activity, AlertTriangle, Layers, Server } from "lucide-react"
import { useLocation, useNavigate } from "react-router-dom"
import { Tabs, TabsList, TabsTrigger } from "@/components/ui/tabs"

type MonitorView = "runtime" | "alerts" | "status" | "pools"

function monitorView(pathname: string): MonitorView {
  if (pathname === "/runtime/alerts") return "alerts"
  if (pathname === "/pools") return "pools"
  if (pathname === "/status") return "status"
  return "runtime"
}

export function MonitorWorkspaceTabs() {
  const location = useLocation()
  const navigate = useNavigate()

  function changeView(value: string) {
    if (value === "alerts") {
      navigate("/runtime/alerts")
      return
    }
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
        <TabsList className="grid h-auto w-full min-w-72 grid-cols-2 gap-1 p-1 sm:h-9 sm:w-[490px] sm:grid-cols-4 sm:gap-0">
          <TabsTrigger value="runtime" className="gap-1.5 text-xs sm:text-sm">
            <Activity className="size-3.5" />
            运行总览
          </TabsTrigger>
          <TabsTrigger value="alerts" className="gap-1.5 text-xs sm:text-sm">
            <AlertTriangle className="size-3.5" />
            异常与热态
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
