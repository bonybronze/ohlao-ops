import { useState } from "react"
import { useNavigate } from "react-router-dom"
import { ArrowRight } from "lucide-react"
import { UiBadge } from "@ai-design-system/react/core"
import { UiGlowBorder } from "@ai-design-system/react/effects"
import { Button } from "@/components/ui/button"
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card"
import { KpiMetricCard } from "@/components/ui/kpi-metric-card"
import { RefreshActionButton } from "@/components/ui/refresh-button"
import { Skeleton } from "@/components/ui/skeleton"
import { ErrorAlert } from "@/components/ui/state-feedback"
import { money } from "@/lib/format"
import { useOptionalOpsWorkspace } from "@/lib/ops-workspace-context"
import { useQuery } from "@/lib/queries"
import { runViewTransition } from "@/lib/view-transition"

interface InstanceOverview {
  instances: { id: string; name: string; revenue: number | null; requests: number; assigned_cost: number }[]
  costs: { recorded: number; pending: number; evidence_days: number; pending_days: number } | null
  start_date: string
  end_date: string
}

interface CrossImpactItem {
  channel_id: number
  channel_name: string
  host: string
  last_balance?: number | null
  monitor_enabled: boolean
  sub2_account_count: number
  sub2_groups: string[]
  newapi_channel_count: number
  newapi_sites: string[]
  newapi_groups: string[]
  dual_shared: boolean
}

interface CrossImpactResponse {
  items: CrossImpactItem[]
  dual_shared_count: number
}

const ranges = [ ["today", "今日"], ["yesterday", "昨日"], ["month", "本月"], ["last_month", "上月"] ] as const

export default function OverviewPage() {
  const navigate = useNavigate()
  const workspace = useOptionalOpsWorkspace()
  const [range, setRange] = useState("today")
  const query = useQuery<InstanceOverview>(`/instances/overview?range=${range}`)
  const crossImpact = useQuery<CrossImpactResponse>("/instances/cross-impact")
  const { data } = query
  const rows = data?.instances ?? []
  const costs = data?.costs?.evidence_days ? data.costs : null
  const confirmed = rows.filter(row => row.revenue != null)
  const revenue = confirmed.reduce((total, row) => total + (row.revenue ?? 0), 0)

  function openInstanceWorkspace(id: string) {
    workspace?.selectInstance(id)
    runViewTransition(() => navigate("/"), { focusSelector: "#workspace-content" })
  }

  return (
    <section className="space-y-4">
      <header className="flex flex-wrap items-center justify-between gap-3">
        <div className="flex items-center gap-2">
          <h2 className="sr-only">综合总览</h2>
          <UiBadge variant="quiet">只读</UiBadge>
          <p className="text-xs text-muted-foreground">{data && `${data.start_date} 至 ${data.end_date} · `}上海时间 · USD</p>
        </div>
        <div className="flex flex-wrap items-center gap-1">
          {ranges.map(([key, label]) => (
            <Button key={key} size="sm" variant={range === key ? "default" : "outline"} aria-pressed={range === key} onClick={() => setRange(key)}>{label}</Button>
          ))}
          <RefreshActionButton refreshing={query.loading || query.fetching} onClick={query.refetch} />
        </div>
      </header>
      {query.error && <ErrorAlert title="读取综合总览失败" message={query.error} onRetry={query.refetch} />}
      {query.loading && !data && (
        <div className="space-y-4" aria-busy="true" aria-label="正在加载综合总览">
          <div className="grid gap-3 sm:grid-cols-3">
            <Skeleton className="h-24 ops-panel-radius" />
            <Skeleton className="h-24 ops-panel-radius" />
            <Skeleton className="h-24 ops-panel-radius" />
          </div>
          <div className="grid gap-3 lg:grid-cols-2">
            <Skeleton className="h-44 ops-panel-radius" />
            <Skeleton className="h-44 ops-panel-radius" />
          </div>
        </div>
      )}
      {data && <>
        <div className="grid gap-3 sm:grid-cols-3">
          <UiGlowBorder intensity="vivid" trigger="always" dual frame="flush" className="ops-panel-radius h-full">
            <KpiMetricCard className="h-full" label="已核客户收入" value={confirmed.length ? money(revenue) : "待核"} hint={`${confirmed.length} / ${rows.length} 个主站已核实`} />
          </UiGlowBorder>
          <UiGlowBorder intensity="standard" trigger="hover" frame="flush" className="ops-panel-radius h-full">
            <KpiMetricCard className="h-full" label="已记录上游成本" value={costs ? money(costs.recorded) : "待核"} hint="含待分配金额，按渠道和日期去重" />
          </UiGlowBorder>
          <UiGlowBorder intensity="standard" trigger="hover" frame="flush" className="ops-panel-radius h-full">
            <KpiMetricCard
              className="h-full"
              label="待分配成本"
              value={costs ? money(costs.pending) : "待核"}
              hint={costs ? `${costs.pending_days} 条渠道日账待核 · 点击去核账` : "未取得可用成本记录"}
              tone={costs?.pending_days ? "warning" : "default"}
              onClick={costs ? () => runViewTransition(() => navigate("/ledger"), { focusSelector: "#workspace-content" }) : undefined}
            />
          </UiGlowBorder>
        </div>
        <div className="grid gap-3 lg:grid-cols-2">
          {rows.map(row => (
            <UiGlowBorder key={row.id} intensity="standard" trigger="hover" frame="flush" className="ops-panel-radius h-full">
              <button
                type="button"
                onClick={() => openInstanceWorkspace(row.id)}
                className="group block h-full w-full text-left focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--ops-state-focus)] ops-panel-radius"
              >
                <Card className="h-full min-w-0 shadow-none transition-colors group-hover:border-[var(--ops-state-hover-border)]">
                  <CardHeader className="flex flex-row items-center justify-between gap-2 pb-3">
                    <CardTitle className="truncate text-base">{row.name}</CardTitle>
                    <UiBadge
                      variant="compound"
                      tone={row.revenue == null ? "warning" : "success"}
                      prefix={row.id === "main" ? "Sub2API" : "NewAPI"}
                    >
                      {row.revenue == null ? "收入待核" : "收入已核"}
                    </UiBadge>
                  </CardHeader>
                  <CardContent>
                    <dl className="grid grid-cols-2 gap-3 text-xs text-muted-foreground">
                      <div><dt>客户收入</dt><dd className="mt-1 break-all text-xl font-semibold tabular-nums text-foreground">{row.revenue == null ? "—" : money(row.revenue)}</dd></div>
                      <div><dt>已归属上游成本</dt><dd className="mt-1 break-all text-xl font-semibold tabular-nums text-foreground">{costs ? money(row.assigned_cost) : "—"}</dd></div>
                    </dl>
                    <div className="mt-4 flex items-center justify-between gap-2 border-t pt-3 text-xs text-muted-foreground">
                      <span>{row.revenue == null ? "连接或数据不完整，暂未计入合计。" : `${row.requests.toLocaleString()} 次客户请求`}</span>
                      <span className="inline-flex shrink-0 items-center gap-1 font-medium text-foreground group-hover:text-brand">
                        进入工作区
                        <ArrowRight className="size-3.5 transition-transform group-hover:translate-x-0.5" />
                      </span>
                    </div>
                  </CardContent>
                </Card>
              </button>
            </UiGlowBorder>
          ))}
        </div>
        {(crossImpact.data?.items?.length ?? 0) > 0 ? (
          <Card className="shadow-none">
            <CardHeader className="flex flex-row flex-wrap items-center justify-between gap-2 pb-2">
              <CardTitle className="text-sm font-semibold">跨主站上游影响面（联合止损视图）</CardTitle>
              <UiBadge
                variant="compound"
                mono
                tone={(crossImpact.data?.dual_shared_count ?? 0) > 0 ? "warning" : "neutral"}
                prefix="双主站共用上游"
              >
                {crossImpact.data?.dual_shared_count ?? 0} 家
              </UiBadge>
            </CardHeader>
            <CardContent className="space-y-2 text-xs">
              {crossImpact.data!.items.slice(0, 12).map((item) => (
                <div key={item.channel_id} className="flex flex-wrap items-center justify-between gap-2 rounded-md border border-border/75 bg-background/60 px-3 py-2">
                  <div className="min-w-0 flex-1 space-y-0.5">
                    <div className="flex flex-wrap items-center gap-1.5">
                      <span className="font-medium text-foreground">{item.channel_name}</span>
                      <UiBadge variant="quiet" mono>{item.host}</UiBadge>
                      {item.dual_shared ? (
                        <UiBadge variant="dot" tone="warning">
                          双主站共用
                        </UiBadge>
                      ) : null}
                      {item.last_balance != null ? (
                        <span className="ops-text-2xs text-muted-foreground tabular-nums">余额 {money(item.last_balance)}</span>
                      ) : null}
                    </div>
                    <p className="ops-text-2xs text-muted-foreground">
                      {item.sub2_account_count > 0 ? `Sub2API ${item.sub2_account_count} 账号（${item.sub2_groups.join(" / ") || "未分组"}）` : "Sub2API 未挂载"}
                      {" · "}
                      {item.newapi_channel_count > 0 ? `NewAPI ${item.newapi_channel_count} 渠道（${item.newapi_groups.join(" / ") || "未分组"}）` : "NewAPI 未挂载"}
                    </p>
                  </div>
                </div>
              ))}
            </CardContent>
          </Card>
        ) : null}
        <p className="rounded-lg border bg-muted/20 p-3 text-xs leading-5 text-muted-foreground">成本取日账/流水；未采集与外购未计入，异常待核对。</p>
      </>}
    </section>
  )
}
