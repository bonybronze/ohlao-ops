import { useState } from "react"
import { ChartNoAxesCombined } from "lucide-react"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card"
import { KpiMetricCard } from "@/components/ui/kpi-metric-card"
import { RefreshActionButton } from "@/components/ui/refresh-button"
import { money } from "@/lib/format"
import { useQuery } from "@/lib/queries"

interface InstanceOverview {
  instances: { id: string; name: string; revenue: number | null; requests: number; assigned_cost: number }[]
  costs: { recorded: number; pending: number; evidence_days: number; pending_days: number } | null
  start_date: string
  end_date: string
}

const ranges = [ ["today", "今日"], ["yesterday", "昨日"], ["month", "本月"], ["last_month", "上月"] ] as const

export default function OverviewPage() {
  const [range, setRange] = useState("today")
  const query = useQuery<InstanceOverview>(`/instances/overview?range=${range}`)
  const { data } = query
  const rows = data?.instances ?? []
  const costs = data?.costs?.evidence_days ? data.costs : null
  const confirmed = rows.filter(row => row.revenue != null)
  const revenue = confirmed.reduce((total, row) => total + (row.revenue ?? 0), 0)
  return (
    <section className="space-y-4">
      <header className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <h1 className="flex items-center gap-2 text-lg font-semibold"><ChartNoAxesCombined className="size-5 text-brand" />综合总览<Badge variant="outline">只读</Badge></h1>
          <p className="mt-1 text-xs text-muted-foreground">{data && `${data.start_date} 至 ${data.end_date} · `}上海时间 · USD</p>
        </div>
        <div className="flex flex-wrap items-center gap-1">
          {ranges.map(([key, label]) => (
            <Button key={key} size="sm" variant={range === key ? "default" : "outline"} aria-pressed={range === key} onClick={() => setRange(key)}>{label}</Button>
          ))}
          <RefreshActionButton refreshing={query.loading || query.fetching} onClick={query.refetch} />
        </div>
      </header>
      {query.error && <p role="alert" className="text-sm text-warning">读取总览失败，请刷新重试。</p>}
      {query.loading && !data && <p role="status">正在核对各主站收入与上游记录…</p>}
      {data && <>
        <div className="grid gap-3 sm:grid-cols-3">
          <KpiMetricCard label="已核客户收入" value={confirmed.length ? money(revenue) : "待核"} hint={`${confirmed.length} / ${rows.length} 个主站已核实`} />
          <KpiMetricCard label="已记录上游成本" value={costs ? money(costs.recorded) : "待核"} hint="含待分配金额，按渠道和日期去重" />
          <KpiMetricCard label="待分配成本" value={costs ? money(costs.pending) : "待核"} hint={costs ? `${costs.pending_days} 条渠道日账待核` : "未取得可用成本记录"} tone={costs?.pending_days ? "warning" : "default"} />
        </div>
        <div className="grid gap-3 lg:grid-cols-2">
          {rows.map(row => (
            <Card key={row.id} className="min-w-0 shadow-none">
              <CardHeader className="flex flex-row items-center justify-between gap-2 pb-3">
                <CardTitle className="truncate text-base">{row.name}</CardTitle>
                <Badge variant="outline">{row.id === "main" ? "Sub2API" : "NewAPI"} · {row.revenue == null ? "收入待核" : "收入已核"}</Badge>
              </CardHeader>
              <CardContent>
                <dl className="grid grid-cols-2 gap-3 text-xs text-muted-foreground">
                  <div><dt>客户收入</dt><dd className="mt-1 break-all text-xl font-semibold tabular-nums text-foreground">{row.revenue == null ? "—" : money(row.revenue)}</dd></div>
                  <div><dt>已归属上游成本</dt><dd className="mt-1 break-all text-xl font-semibold tabular-nums text-foreground">{costs ? money(row.assigned_cost) : "—"}</dd></div>
                </dl>
                <p className="mt-4 border-t pt-3 text-xs text-muted-foreground">{row.revenue == null ? "连接或数据不完整，暂未计入合计。" : `${row.requests.toLocaleString()} 次客户请求`}</p>
              </CardContent>
            </Card>
          ))}
        </div>
        <p className="rounded-lg border bg-muted/20 p-3 text-xs leading-5 text-muted-foreground">上游成本优先采用渠道日账，缺少日账时采用已采集流水。共享渠道按明确关联的 Key 归属，重复关联或账目不符的金额留待核对。未采集的成本、号池手工成本和外购支出未计入。</p>
      </>}
    </section>
  )
}
