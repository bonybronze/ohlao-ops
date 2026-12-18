import { useNewAPISupply } from "@/lib/queries"
import { Link } from "react-router-dom"
import { Database, Sparkles } from "lucide-react"
import { Button } from "@/components/ui/button"
import { PageHeader } from "@/components/ui/page-header"
import { SupplyDialog } from "./supply-dialog"

export function NewAPISupplyPanel({ siteID }: { siteID: number }) {
  const base = `/owned-sites/${siteID}/newapi/supply`
  const matrix = useNewAPISupply(siteID)
  return <div className="space-y-4">
    <PageHeader icon={<Sparkles className="size-4" />} title="智能调控" description="按 NewAPI 销售组核对模型覆盖、独立来源和备用渠道"
      actions={<Button asChild size="sm" variant="outline"><Link to="/channels/key-hub"><Database className="size-4" />全网密钥池</Link></Button>} />
    <div className="flex flex-wrap items-center justify-between gap-2">
      <h2 className="text-base font-semibold">销售组与货源</h2>
      <Button size="sm" variant="outline" disabled={matrix.fetching} onClick={() => void matrix.refetch()}>刷新分组</Button>
    </div>
    {matrix.loading && <p role="status">正在读取 NewAPI 销售组…</p>}
    {matrix.error && <p role="alert" className="text-destructive">{matrix.error}</p>}
    {matrix.data?.reason && <p className="text-sm text-muted-foreground">{matrix.data.reason}</p>}
    {!matrix.error && matrix.data?.groups.length === 0 && <p>未读取到销售组，请检查主站分组和渠道读取权限。</p>}
    {!matrix.error && matrix.data?.groups.map(row => (
      <section className="flex flex-wrap items-center gap-4 rounded-lg border bg-card p-4" key={row.group_name}>
        <div className="min-w-0 flex-1 space-y-1 break-words">
          <h3 className="font-semibold">{row.group_name}</h3>
          <p className="text-sm text-muted-foreground">{row.active_accounts} 个在用渠道 · {row.unique_providers} 个独立来源 · {row.coverage?.models?.length ?? 0} 个模型</p>
          <p className="text-xs">{row.coverage?.pending ? "覆盖待核" : row.single_provider_risk ? `${row.coverage?.missing?.length} 个模型来源不足` : "模型来源充足"} · {row.pricing?.manual_rate ? `最低净售价 ${row.pricing.manual_rate}×` : "最低净售价待确认"}</p>
        </div>
        <SupplyDialog row={row} newAPIBase={base} readOnly={!matrix.data?.can_write} refresh={matrix.refetch} />
      </section>
    ))}
  </div>
}
