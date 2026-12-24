"use client"

import { useCallback, useEffect, useState } from "react"
import { Check, Loader2, Play, RotateCcw, ShieldAlert, X } from "lucide-react"
import { toast } from "sonner"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card"
import { apiFetch } from "@/lib/api"
import { relativeTime } from "@/lib/format"
import { cn } from "@/lib/utils"

interface NewAPIAutopilotAction {
  id: number
  site_id: number
  kind: string
  severity: "p0" | "p1" | "p2" | string
  status: string
  action_type: string
  title: string
  summary: string
  channel_id: number
  channel_name: string
  group_name: string
  can_rollback: boolean
  applied_at?: string
  rolled_back_at?: string
  updated_at: string
}

interface NewAPIAutopilotOverview {
  site_id: number
  source_mode: string
  can_write: boolean
  write_disabled_reason?: string
  pending_actions: NewAPIAutopilotAction[]
  recent_actions: NewAPIAutopilotAction[]
  summary: {
    pending_count: number
    p0_count: number
    applied_count: number
  }
}

export function NewAPIAutopilotInbox({
  siteID,
  onMutated,
}: {
  siteID: number
  onMutated?: () => void | Promise<void>
}) {
  const [data, setData] = useState<NewAPIAutopilotOverview | null>(null)
  const [loading, setLoading] = useState(false)
  const [running, setRunning] = useState(false)
  const [busyID, setBusyID] = useState<string | null>(null)

  const loadOverview = useCallback(async () => {
    setLoading(true)
    try {
      const res = await apiFetch<NewAPIAutopilotOverview>(`/owned-sites/${siteID}/newapi/autopilot/overview`)
      setData(res)
    } catch {
      // Keep UI quiet if endpoint is unavailable in older mocks
    } finally {
      setLoading(false)
    }
  }, [siteID])

  useEffect(() => {
    void loadOverview()
  }, [loadOverview])

  async function runPatrol() {
    setRunning(true)
    try {
      const res = await apiFetch<{ scanned_channels: number; created: number; active_pending: number }>(
        `/owned-sites/${siteID}/newapi/autopilot/run`,
        { method: "POST" },
      )
      toast.success(`巡检完成：扫描 ${res.scanned_channels} 个渠道，当前待办 ${res.active_pending} 项`)
      await loadOverview()
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "巡检失败")
    } finally {
      setRunning(false)
    }
  }

  async function handleAction(id: number, op: "apply" | "rollback" | "dismiss") {
    setBusyID(`${op}:${id}`)
    try {
      const res = await apiFetch<{ message?: string }>(`/owned-sites/${siteID}/newapi/autopilot/actions/${id}/${op}`, {
        method: "POST",
      })
      toast.success(
        res.message ||
          (op === "apply" ? "已采纳执行并记录回滚快照" : op === "rollback" ? "已回滚渠道到变更前状态" : "已忽略该待办"),
      )
      await loadOverview()
      if (op !== "dismiss") {
        await onMutated?.()
      }
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "操作失败")
    } finally {
      setBusyID(null)
    }
  }

  const pending = data?.pending_actions ?? []
  const recent = data?.recent_actions ?? []
  const canWrite = Boolean(data?.can_write)

  return (
    <Card className="ops-surface rounded-[var(--ui-panel-radius)] border shadow-none">
      <CardHeader className="flex flex-row flex-wrap items-center justify-between gap-2 px-4 py-3">
        <div className="flex flex-wrap items-center gap-2">
          <ShieldAlert className="size-4 text-brand" />
          <CardTitle className="text-sm font-semibold">NewAPI 智能调控待办与回滚审计</CardTitle>
          <Badge variant="outline" className={cn("text-xs", (data?.summary?.p0_count ?? 0) > 0 ? "border-danger/35 text-danger" : "text-muted-foreground")}>
            待办 {pending.length}
          </Badge>
          {recent.length > 0 ? (
            <Badge variant="outline" className="text-xs text-muted-foreground">
              审计 {recent.length}
            </Badge>
          ) : null}
        </div>
        <Button type="button" size="sm" variant="outline" className="h-7 gap-1 px-2.5 text-xs" disabled={running || loading} onClick={() => void runPatrol()}>
          {running ? <Loader2 className="size-3.5 animate-spin" /> : <Play className="size-3.5" />}
          {running ? "巡检中…" : "立即巡检"}
        </Button>
      </CardHeader>
      <CardContent className="space-y-3 border-t border-border/60 px-4 py-3 text-xs">
        {!canWrite && data?.write_disabled_reason ? (
          <p className="rounded-md border border-warning/35 bg-warning/10 px-2.5 py-1.5 text-warning">
            {data.write_disabled_reason}（可正常执行巡检发现问题；一键采纳与回滚需 Admin API 写权限）
          </p>
        ) : null}

        {pending.length === 0 ? (
          <p className="text-muted-foreground">
            暂无待处理的倒挂、高报错率或停用恢复建议。点击「立即巡检」扫描全部 NewAPI 渠道。
          </p>
        ) : (
          <div className="space-y-1.5">
            {pending.map((item) => (
              <div key={item.id} className="flex flex-wrap items-center justify-between gap-2 rounded-[var(--ui-radius)] border border-border/75 bg-background/60 px-3 py-2">
                <div className="min-w-0 flex-1 space-y-0.5">
                  <div className="flex flex-wrap items-center gap-1.5">
                    <Badge
                      variant="outline"
                      className={cn(
                        "h-4 px-1.5 text-[10px] uppercase",
                        item.severity === "p0"
                          ? "border-danger/40 text-danger"
                          : item.severity === "p1"
                            ? "border-warning/40 text-warning"
                            : "text-muted-foreground",
                      )}
                    >
                      {item.severity}
                    </Badge>
                    <span className="font-medium text-foreground">{item.title}</span>
                  </div>
                  <p className="text-[11px] text-muted-foreground">{item.summary}</p>
                </div>
                <div className="flex items-center gap-1.5">
                  <Button
                    type="button"
                    size="sm"
                    className="h-7 gap-1 px-2 text-xs"
                    disabled={!canWrite || busyID !== null}
                    onClick={() => void handleAction(item.id, "apply")}
                  >
                    {busyID === `apply:${item.id}` ? <Loader2 className="size-3 animate-spin" /> : <Check className="size-3" />}
                    采纳
                  </Button>
                  <Button
                    type="button"
                    size="sm"
                    variant="ghost"
                    className="h-7 gap-1 px-2 text-xs text-muted-foreground"
                    disabled={busyID !== null}
                    onClick={() => void handleAction(item.id, "dismiss")}
                  >
                    <X className="size-3" />
                    忽略
                  </Button>
                </div>
              </div>
            ))}
          </div>
        )}

        {recent.length > 0 ? (
          <details className="rounded-[var(--ui-radius)] border border-border/60 bg-muted/15 px-3 py-2">
            <summary className="cursor-pointer select-none font-medium text-muted-foreground hover:text-foreground">
              最近执行审计与回滚（{recent.length} 条）
            </summary>
            <div className="mt-2 space-y-1.5 border-t border-border/50 pt-2">
              {recent.slice(0, 10).map((item) => (
                <div key={item.id} className="flex flex-wrap items-center justify-between gap-2 rounded border border-border/60 bg-background/70 px-2.5 py-1.5">
                  <div className="min-w-0 flex-1">
                    <div className="flex flex-wrap items-center gap-1.5">
                      <Badge variant="outline" className={cn("h-4 px-1.5 text-[10px]", item.status === "rolled_back" ? "text-muted-foreground" : "border-success/35 text-success")}>
                        {item.status === "rolled_back" ? "已回滚" : "已执行"}
                      </Badge>
                      <span className="truncate font-medium text-foreground">{item.title}</span>
                      <span className="text-[11px] text-muted-foreground">{relativeTime(item.applied_at || item.updated_at)}</span>
                    </div>
                  </div>
                  {item.status === "applied" && item.can_rollback ? (
                    <Button
                      type="button"
                      size="sm"
                      variant="outline"
                      className="h-6 gap-1 px-2 text-[11px]"
                      disabled={!canWrite || busyID !== null}
                      onClick={() => void handleAction(item.id, "rollback")}
                    >
                      {busyID === `rollback:${item.id}` ? <Loader2 className="size-3 animate-spin" /> : <RotateCcw className="size-3" />}
                      一键回滚
                    </Button>
                  ) : null}
                </div>
              ))}
            </div>
          </details>
        ) : null}
      </CardContent>
    </Card>
  )
}
