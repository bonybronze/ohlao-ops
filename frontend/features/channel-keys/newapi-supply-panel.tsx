import { useMemo } from "react"
import { useNewAPISupply, useOwnedSites } from "@/lib/queries"
import { Link } from "react-router-dom"
import { Database, Layers, Settings2, Sparkles } from "lucide-react"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { PageHeader } from "@/components/ui/page-header"
import { EmptyState, ErrorAlert, PageLoading } from "@/components/ui/state-feedback"
import { useOptionalAddOwnedSite } from "@/lib/add-owned-site-context"
import { SupplyDialog } from "./supply-dialog"
import { NewAPIGroupRatioDialog } from "./newapi-group-ratio-dialog"
import { NewAPIAutopilotInbox } from "./newapi-autopilot-inbox"

export function NewAPISupplyPanel({ siteID }: { siteID: number }) {
  const base = `/owned-sites/${siteID}/newapi/supply`
  const matrix = useNewAPISupply(siteID)
  const ownedSites = useOwnedSites()
  const addOwnedSite = useOptionalAddOwnedSite()
  const currentSite = useMemo(
    () => (ownedSites.data ?? []).find((s) => s.id === siteID) ?? null,
    [ownedSites.data, siteID],
  )
  const canConfigureAccess = Boolean(
    currentSite &&
      addOwnedSite &&
      !matrix.data?.can_write &&
      !(matrix.data?.reason || "").includes("SUB2API_SCHEDULER_WRITE_DISABLED"),
  )
  const sourceModeLabel =
    matrix.data?.source_mode === "hybrid"
      ? "API + PG 双通道"
      : matrix.data?.source_mode === "api"
        ? "Admin API"
        : matrix.data?.source_mode === "db"
          ? "PG 只读"
          : null

  return <div className="space-y-4">
    <PageHeader icon={<Sparkles className="size-4" />} title="智能调控"
      onRefresh={() => void matrix.refetch()}
      refreshing={matrix.fetching}
      status={sourceModeLabel ? <Badge variant="outline" className="border-brand/30 bg-brand/10 text-brand">{sourceModeLabel}</Badge> : undefined}
      actions={<Button asChild size="sm" variant="outline"><Link to="/channels/key-hub"><Database className="size-4" />全网密钥池</Link></Button>} />
    <NewAPIAutopilotInbox siteID={siteID} onMutated={() => matrix.refetch()} />
    <div className="flex flex-wrap items-center justify-between gap-2">
      <h2 className="text-base font-semibold">销售组与货源</h2>
      <div className="flex items-center gap-2">
        <NewAPIGroupRatioDialog siteID={siteID} onSaved={() => matrix.refetch()} />
        <Button size="sm" variant="outline" disabled={matrix.fetching} onClick={() => void matrix.refetch()}>刷新分组</Button>
      </div>
    </div>
    {matrix.loading && !matrix.data ? <PageLoading /> : null}
    {matrix.error ? (
      <ErrorAlert
        title="读取 NewAPI 销售组失败"
        message={matrix.error}
        onRetry={() => void matrix.refetch()}
        retrying={matrix.fetching}
      />
    ) : null}
    {matrix.data?.reason ? (
      <div className="flex flex-wrap items-center justify-between gap-2 rounded-[var(--ui-radius)] border border-warning/35 bg-warning/10 px-3 py-2 text-xs text-warning">
        <span>{matrix.data.reason}（本地准入规则保存与货源扫描仍可正常使用）</span>
        {canConfigureAccess && currentSite && addOwnedSite ? (
          <Button
            type="button"
            size="sm"
            variant="outline"
            className="h-7 shrink-0 gap-1 border-warning/40 bg-background/85 px-2.5 text-xs text-foreground"
            onClick={() => addOwnedSite.openEditSite(currentSite)}
          >
            <Settings2 className="size-3.5" />
            补充 Admin API
          </Button>
        ) : null}
      </div>
    ) : null}
    {!matrix.loading && !matrix.error && matrix.data?.groups.length === 0 ? (
      <EmptyState
        icon={Layers}
        title="未读取到销售组"
        description="请检查 NewAPI 主站分组配置与渠道读取权限，确认后点击重新读取。"
        action={
          <Button size="sm" variant="outline" onClick={() => void matrix.refetch()} disabled={matrix.fetching}>
            重新读取
          </Button>
        }
      />
    ) : null}
    {!matrix.error && matrix.data?.groups.map(row => (
      <section className="flex flex-wrap items-center gap-4 rounded-lg border bg-card p-4" key={row.group_name}>
        <div className="min-w-0 flex-1 space-y-1 break-words">
          <h3 className="font-semibold">{row.group_name}</h3>
          <p className="text-sm text-muted-foreground">{row.active_accounts} 个在用渠道 · {row.unique_providers} 个独立来源 · {row.coverage?.models?.length ?? 0} 个模型</p>
          <p className="text-xs">
            {row.coverage?.pending ? "覆盖待核" : row.single_provider_risk ? `${row.coverage?.missing?.length} 个模型来源不足` : "模型来源充足"} ·{" "}
            {row.pricing?.manual_rate
              ? `最低净售价 ${row.pricing.manual_rate}×`
              : row.sell_rate > 0
                ? `组默认倍率 ${row.sell_rate}×（待确认保底）`
                : "最低净售价待确认"}
          </p>
        </div>
        <SupplyDialog
          row={row}
          newAPIBase={base}
          readOnly={!matrix.data?.can_write}
          canSaveContract={matrix.data?.can_save_contract ?? true}
          readOnlyReason={matrix.data?.reason}
          onConfigureAccess={canConfigureAccess && currentSite && addOwnedSite ? () => addOwnedSite.openEditSite(currentSite) : undefined}
          refresh={matrix.refetch}
        />
      </section>
    ))}
  </div>
}
