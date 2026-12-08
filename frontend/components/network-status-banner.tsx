import { useEffect, useRef, useState } from "react"
import { RefreshCw, WifiOff } from "lucide-react"
import { toast } from "sonner"
import { Button } from "@/components/ui/button"
import { useTriggerRefresh } from "@/lib/refresh-context"

/**
 * 全站断网与恢复感知条：网络离线时提供非阻塞状态提醒，恢复联网后自动触发数据重拉。
 */
export function NetworkStatusBanner() {
  const triggerRefresh = useTriggerRefresh()
  const [offline, setOffline] = useState(() =>
    typeof navigator !== "undefined" ? navigator.onLine === false : false,
  )
  const wasOfflineRef = useRef(offline)

  useEffect(() => {
    function handleOffline() {
      wasOfflineRef.current = true
      setOffline(true)
    }

    function handleOnline() {
      setOffline(false)
      if (wasOfflineRef.current) {
        wasOfflineRef.current = false
        triggerRefresh()
        toast.success("网络已恢复，正在同步最新数据", { duration: 2200 })
      }
    }

    window.addEventListener("offline", handleOffline)
    window.addEventListener("online", handleOnline)
    return () => {
      window.removeEventListener("offline", handleOffline)
      window.removeEventListener("online", handleOnline)
    }
  }, [triggerRefresh])

  if (!offline) return null

  return (
    <div
      role="status"
      aria-live="polite"
      className="flex flex-wrap items-center justify-between gap-2 border-b border-warning/35 bg-warning/12 px-4 py-2 text-xs text-warning"
    >
      <div className="flex items-center gap-2">
        <WifiOff className="size-3.5 shrink-0" aria-hidden="true" />
        <span>当前网络连接已断开，页面显示为离线缓存快照，写入操作暂不可用。</span>
      </div>
      <Button
        type="button"
        variant="outline"
        size="sm"
        className="h-7 gap-1 rounded-[var(--ui-radius)] border-warning/40 bg-background/80 px-2.5 text-xs text-warning hover:bg-warning/15 hover:text-warning"
        onClick={() => {
          if (typeof navigator !== "undefined" && navigator.onLine) {
            setOffline(false)
            wasOfflineRef.current = false
            triggerRefresh()
            toast.success("网络已恢复，正在同步最新数据")
          } else {
            toast.warning("仍处于离线状态，请检查本机网络")
          }
        }}
      >
        <RefreshCw className="size-3" aria-hidden="true" />
        重新检测
      </Button>
    </div>
  )
}
