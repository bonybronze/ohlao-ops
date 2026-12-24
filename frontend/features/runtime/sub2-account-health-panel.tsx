"use client"

import { useCallback, useEffect, useState } from "react"
import { Activity, Loader2, RefreshCw, RotateCcw, ShieldAlert, ShieldCheck, Stethoscope } from "lucide-react"
import { toast } from "sonner"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card"
import { apiFetch } from "@/lib/api"
import { cn } from "@/lib/utils"

interface HealthAccountItem {
  account_id?: number
  id?: number
  account_name?: string
  name?: string
  platform?: string
  score?: number
  health_score?: number
  state?: string
  status?: string
  isolated?: boolean
  reason?: string
  last_error?: string
}

interface HealthResponse {
  available: boolean
  unsupported_reason?: string
  snapshot?: {
    enabled?: boolean
    total_accounts?: number
    healthy_count?: number
    degraded_count?: number
    isolated_count?: number
    accounts?: HealthAccountItem[]
    items?: HealthAccountItem[]
  }
}

interface AntiBanDoctorCheck {
  id?: string
  key?: string
  title?: string
  name?: string
  status?: string
  level?: string
  severity?: string
  message?: string
  detail?: string
  suggestion?: string
}

interface AntiBanDoctorResponse {
  available: boolean
  unsupported_reason?: string
  report?: {
    score?: number
    summary?: string
    checks?: AntiBanDoctorCheck[]
    items?: AntiBanDoctorCheck[]
  }
}

export function Sub2AccountHealthPanel({ canWrite = true }: { canWrite?: boolean }) {
  const [data, setData] = useState<HealthResponse | null>(null)
  const [loading, setLoading] = useState(false)
  const [doctor, setDoctor] = useState<AntiBanDoctorResponse | null>(null)
  const [doctorBusy, setDoctorBusy] = useState(false)
  const [busyKey, setBusyKey] = useState<string | null>(null)

  const loadHealth = useCallback(async () => {
    setLoading(true)
    try {
      const res = await apiFetch<HealthResponse>("/ohlao/account-health")
      setData(res)
    } catch (err) {
      setData({
        available: false,
        unsupported_reason: err instanceof Error ? err.message : "读取账号健康分失败",
      })
    } finally {
      setLoading(false)
    }
  }, [])

  useEffect(() => {
    void loadHealth()
  }, [loadHealth])

  async function runAntiBanDoctor() {
    setDoctorBusy(true)
    try {
      const res = await apiFetch<AntiBanDoctorResponse>("/ohlao/account-health/anti-ban-doctor")
      setDoctor(res)
      if (!res.available) {
        toast.info(res.unsupported_reason || "当前 Sub2API 未提供防封体检接口")
      } else {
        toast.success("防封与开站体检已完成")
      }
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "运行防封体检失败")
    } finally {
      setDoctorBusy(false)
    }
  }

  async function handleAccountOp(accountID: number, name: string, op: "test" | "recover" | "resume") {
    setBusyKey(`${op}:${accountID}`)
    try {
      if (op === "test") {
        const res = await apiFetch<{ ok: boolean; latency_ms?: number; error?: string }>(
          `/ohlao/scheduler/accounts/${accountID}/test`,
          { method: "POST", body: JSON.stringify({}) },
        )
        if (res.ok) {
          toast.success(`「${name}」测活通过 · ${res.latency_ms ?? 0}ms`)
        } else {
          toast.error(`「${name}」测活失败：${res.error || "未知错误"}`)
        }
      } else if (op === "recover") {
        await apiFetch(`/ohlao/scheduler/accounts/${accountID}/recover-state`, { method: "POST" })
        toast.success(`「${name}」已一键恢复（清错 + 解限流/临停）`)
      } else {
        await apiFetch(`/ohlao/account-health/${accountID}/resume`, { method: "POST" })
        toast.success(`「${name}」已解除健康分隔离`)
      }
      await loadHealth()
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "操作失败")
    } finally {
      setBusyKey(null)
    }
  }

  const snap = data?.snapshot
  const rawAccounts = snap?.accounts ?? snap?.items ?? []
  const problemAccounts = rawAccounts.filter((item) => {
    const score = item.score ?? item.health_score ?? 100
    const st = (item.state ?? item.status ?? "").toLowerCase()
    return item.isolated || st === "isolated" || st === "degraded" || st === "error" || score < 80
  })
  const doctorChecks = doctor?.report?.checks ?? doctor?.report?.items ?? []

  return (
    <Card className="ops-surface rounded-[var(--ui-panel-radius)] border shadow-none">
      <CardHeader className="flex flex-row flex-wrap items-center justify-between gap-2 px-4 py-3">
        <div className="flex items-center gap-2">
          <ShieldCheck className="size-4 text-brand" />
          <CardTitle className="text-sm font-semibold">Sub2API 账号健康分与一键自愈</CardTitle>
          {data?.available && snap ? (
            <div className="flex flex-wrap items-center gap-1.5 text-xs">
              <Badge variant="outline" className="border-success/30 text-success">
                健康 {snap.healthy_count ?? Math.max(0, rawAccounts.length - problemAccounts.length)}
              </Badge>
              {(snap.degraded_count ?? 0) > 0 ? (
                <Badge variant="outline" className="border-warning/35 text-warning">
                  降级 {snap.degraded_count}
                </Badge>
              ) : null}
              {(snap.isolated_count ?? 0) > 0 ? (
                <Badge variant="outline" className="border-danger/35 text-danger">
                  隔离 {snap.isolated_count}
                </Badge>
              ) : null}
            </div>
          ) : null}
        </div>
        <div className="flex items-center gap-1.5">
          <Button
            type="button"
            size="sm"
            variant="outline"
            className="h-7 gap-1 px-2.5 text-xs"
            disabled={doctorBusy || data?.available === false}
            onClick={() => void runAntiBanDoctor()}
          >
            {doctorBusy ? <Loader2 className="size-3.5 animate-spin" /> : <Stethoscope className="size-3.5" />}
            防封体检
          </Button>
          <Button
            type="button"
            size="sm"
            variant="ghost"
            className="h-7 gap-1 px-2 text-xs"
            disabled={loading}
            onClick={() => void loadHealth()}
          >
            <RefreshCw className={cn("size-3.5", loading && "animate-spin")} />
            刷新
          </Button>
        </div>
      </CardHeader>
      <CardContent className="space-y-3 border-t border-border/60 px-4 py-3 text-xs">
        {loading && !data ? (
          <p className="text-muted-foreground">正在读取 Sub2API 账号健康分…</p>
        ) : data && !data.available ? (
          <p className="text-muted-foreground">{data.unsupported_reason || "当前未获取到 Sub2API 账号健康分"}</p>
        ) : problemAccounts.length === 0 ? (
          <p className="text-muted-foreground">当前没有降级或被隔离的 Sub2API 账号，全部主站账号健康分正常。</p>
        ) : (
          <div className="space-y-1.5">
            {problemAccounts.slice(0, 12).map((item, idx) => {
              const id = item.account_id ?? item.id ?? 0
              const name = item.account_name ?? item.name ?? `#${id}`
              const score = item.score ?? item.health_score
              const isIsolated = Boolean(item.isolated) || (item.state ?? item.status ?? "").toLowerCase() === "isolated"
              return (
                <div key={id || idx} className="flex flex-wrap items-center justify-between gap-2 rounded-[var(--ui-radius)] border border-border/75 bg-background/60 px-3 py-2">
                  <div className="min-w-0 flex-1">
                    <div className="flex flex-wrap items-center gap-1.5">
                      <span className="truncate font-medium text-foreground">{name}</span>
                      {id > 0 ? <span className="text-muted-foreground">#{id}</span> : null}
                      {item.platform ? <Badge variant="outline" className="h-4 px-1 text-[10px]">{item.platform}</Badge> : null}
                      {score != null ? (
                        <Badge variant="outline" className={cn("h-4 px-1.5 text-[10px]", score < 60 ? "border-danger/35 text-danger" : "border-warning/35 text-warning")}>
                          健康分 {Math.round(score)}
                        </Badge>
                      ) : null}
                      {isIsolated ? <Badge variant="outline" className="h-4 border-danger/35 px-1 text-[10px] text-danger">已隔离</Badge> : null}
                    </div>
                    {item.reason || item.last_error ? (
                      <p className="mt-0.5 truncate text-[11px] text-muted-foreground">{item.reason || item.last_error}</p>
                    ) : null}
                  </div>
                  {id > 0 ? (
                    <div className="flex items-center gap-1.5">
                      <Button
                        type="button"
                        size="sm"
                        variant="outline"
                        className="h-7 gap-1 px-2 text-xs"
                        disabled={busyKey !== null}
                        onClick={() => void handleAccountOp(id, name, "test")}
                      >
                        {busyKey === `test:${id}` ? <Loader2 className="size-3 animate-spin" /> : <Activity className="size-3" />}
                        测活
                      </Button>
                      <Button
                        type="button"
                        size="sm"
                        variant="outline"
                        className="h-7 gap-1 px-2 text-xs"
                        disabled={!canWrite || busyKey !== null}
                        onClick={() => void handleAccountOp(id, name, "recover")}
                      >
                        {busyKey === `recover:${id}` ? <Loader2 className="size-3 animate-spin" /> : <RotateCcw className="size-3" />}
                        一键恢复
                      </Button>
                      {isIsolated ? (
                        <Button
                          type="button"
                          size="sm"
                          variant="outline"
                          className="h-7 gap-1 border-success/40 px-2 text-xs text-success"
                          disabled={!canWrite || busyKey !== null}
                          onClick={() => void handleAccountOp(id, name, "resume")}
                        >
                          {busyKey === `resume:${id}` ? <Loader2 className="size-3 animate-spin" /> : <ShieldCheck className="size-3" />}
                          解除隔离
                        </Button>
                      ) : null}
                    </div>
                  ) : null}
                </div>
              )
            })}
          </div>
        )}

        {doctor?.available && doctor.report ? (
          <div className="space-y-1.5 rounded-[var(--ui-radius)] border border-border/80 bg-muted/20 p-2.5">
            <div className="flex items-center justify-between gap-2">
              <span className="flex items-center gap-1.5 font-medium text-foreground">
                <ShieldAlert className="size-3.5 text-brand" />
                防封与开站体检报告
                {doctor.report.score != null ? `（得分 ${doctor.report.score}）` : ""}
              </span>
              {doctor.report.summary ? <span className="text-muted-foreground">{doctor.report.summary}</span> : null}
            </div>
            {doctorChecks.length > 0 ? (
              <div className="grid gap-1.5 sm:grid-cols-2">
                {doctorChecks.slice(0, 8).map((chk, idx) => {
                  const st = (chk.status ?? chk.level ?? chk.severity ?? "").toLowerCase()
                  const warn = st.includes("warn") || st.includes("fail") || st.includes("error") || st.includes("risk")
                  return (
                    <div key={chk.id ?? chk.key ?? idx} className="rounded border border-border/60 bg-background/70 px-2.5 py-1.5">
                      <p className={cn("font-medium", warn ? "text-warning" : "text-foreground")}>
                        {chk.title || chk.name || `检查项 #${idx + 1}`}
                      </p>
                      <p className="text-[11px] text-muted-foreground">{chk.message || chk.detail || chk.suggestion || "正常"}</p>
                    </div>
                  )
                })}
              </div>
            ) : null}
          </div>
        ) : null}
      </CardContent>
    </Card>
  )
}
