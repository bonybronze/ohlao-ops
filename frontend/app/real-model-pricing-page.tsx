import { lazy, Suspense, useEffect, useMemo, useState } from "react"
import { useSearchParams } from "react-router-dom"
import {
  AlertTriangle,
  Boxes,
  Coins,
  SlidersHorizontal,
  Sparkles,
  TrendingUp,
} from "lucide-react"
import { toast } from "sonner"

const ChannelFormDialog = lazy(() =>
  import("@/features/channels/channel-form-dialog").then((m) => ({
    default: m.ChannelFormDialog,
  })),
)
import { UiBadge } from "@ai-design-system/react/core"
import { UiSkeleton } from "@ai-design-system/react/primitives"
import { Button } from "@/components/ui/button"
import { Card, CardContent } from "@/components/ui/card"
import { DataPagination } from "@/components/ui/data-pagination"
import { KpiMetricCard } from "@/components/ui/kpi-metric-card"
import { PageHeader } from "@/components/ui/page-header"
import { RouteViewTabs } from "@/components/ui/route-view-tabs"
import { SearchInput } from "@/components/ui/search-input"
import { ErrorAlert } from "@/components/ui/state-feedback"
import { Switch } from "@/components/ui/switch"
import { InstanceDataNotice } from "@/entities/workspace/instance-data-notice"
import { Sub2APIRequiredNotice } from "@/entities/workspace/sub2api-required-notice"
import { saveGlobalExchangeRates, updateChannelQuotaRate } from "@/features/pricing/api"
import type { Channel } from "@/lib/api-types"
import { cnyMoney, DEFAULT_OFFICIAL_USD_CNY_RATE, decimal, officialDiscountLabel } from "@/lib/format"
import { useOpsWorkspace } from "@/lib/ops-workspace-context"
import { useChannels, useOHLaoRealModelPricing, useSystemCapabilities } from "@/lib/queries"
import { useManualRefresh } from "@/lib/use-manual-refresh"
import { cn } from "@/lib/utils"
import { percentText } from "@/features/ledger/accounting-range"
import { ExchangeRatesPanel } from "@/features/pricing/exchange-rates-panel"
import { PricingChannelCardsGrid } from "@/features/pricing/pricing-channel-cards"
import { PricingDetailDialog } from "@/features/pricing/pricing-detail-dialog"

const PRICING_PAGE_SIZE_OPTIONS = [6, 12, 24, 50]

export function RealModelPricingPage() {
  const { isMainInstance } = useOpsWorkspace()
  const capabilities = useSystemCapabilities()
  const sub2Connected = capabilities.data ? capabilities.data.sub2api_connected : true
  const mainSub2Enabled = isMainInstance && sub2Connected

  const { data: channelsList } = useChannels()

  const [showRatesConfig, setShowRatesConfig] = useState(false)
  const [draftDefaultRate, setDraftDefaultRate] = useState("1")
  const [draftLocalRate, setDraftLocalRate] = useState("1")
  const [draftOfficialRate, setDraftOfficialRate] = useState(String(DEFAULT_OFFICIAL_USD_CNY_RATE))
  const [previewRates, setPreviewRates] = useState<
    { defaultQuotaCNY?: number; localQuotaCNY?: number; officialUSDCNY?: number } | undefined
  >(undefined)
  const [savingGlobalRates, setSavingGlobalRates] = useState(false)

  const [searchParams] = useSearchParams()
  const paramQuery = searchParams.get("q") || ""
  const [searchTerm, setSearchTerm] = useState(paramQuery)
  useEffect(() => {
    setSearchTerm(paramQuery)
  }, [paramQuery])
  const [onlyAbnormal, setOnlyAbnormal] = useState(false)
  const [page, setPage] = useState(1)
  const [pageSize, setPageSize] = useState<number>(6)

  const [detailChannelId, setDetailChannelId] = useState<number | null>(null)
  const [channelRateDraft, setChannelRateDraft] = useState("")
  const [savingChannelRate, setSavingChannelRate] = useState(false)
  const [editingChannel, setEditingChannel] = useState<Channel | null>(null)

  const pricingQuery = useOHLaoRealModelPricing(null, previewRates, mainSub2Enabled)
  const snapshot = pricingQuery.data

  const { refreshing: manualRefreshing, triggerRefresh } = useManualRefresh({
    onRefresh: () => pricingQuery.forceRefetch(),
    loading: pricingQuery.fetching,
    successMessage: "已按最新倍率完成近 50 次抽样重算",
  })

  useEffect(() => {
    if (!snapshot?.exchange_rates || previewRates) return
    setDraftDefaultRate(String(snapshot.exchange_rates.default_quota_cny_rate ?? 1))
    setDraftLocalRate(String(snapshot.exchange_rates.local_quota_cny_rate ?? 1))
    setDraftOfficialRate(String(snapshot.exchange_rates.official_usd_cny_rate ?? DEFAULT_OFFICIAL_USD_CNY_RATE))
  }, [snapshot?.exchange_rates, previewRates])

  const channelsMap = useMemo(() => {
    const map = new Map<number, Channel>()
    for (const ch of channelsList ?? []) {
      map.set(ch.id, ch)
    }
    return map
  }, [channelsList])

  const detailChannel = useMemo(
    () => (snapshot?.channels ?? []).find((c) => c.channel_id === detailChannelId) ?? null,
    [snapshot?.channels, detailChannelId],
  )

  useEffect(() => {
    if (!detailChannel) return
    setChannelRateDraft(detailChannel.quota_cny_rate_custom != null ? String(detailChannel.quota_cny_rate_custom) : "")
  }, [detailChannel])

  function validateExchangeDrafts() {
    const defaultVal = Number(draftDefaultRate.trim())
    const localVal = Number(draftLocalRate.trim())
    const officialVal = Number(draftOfficialRate.trim())
    if (!Number.isFinite(defaultVal) || defaultVal < 0.001 || defaultVal > 100) {
      toast.error("上游默认 1 刀汇率必须在 0.001 ~ 100 之间")
      return null
    }
    if (!Number.isFinite(localVal) || localVal < 0.001 || localVal > 100) {
      toast.error("我方售卖 1 刀汇率必须在 0.001 ~ 100 之间")
      return null
    }
    if (!Number.isFinite(officialVal) || officialVal < 1 || officialVal > 50) {
      toast.error("官方美金参考汇率必须在 1 ~ 50 之间")
      return null
    }
    return { defaultQuotaCNY: defaultVal, localQuotaCNY: localVal, officialUSDCNY: officialVal }
  }

  function handleApplyPreview() {
    const parsed = validateExchangeDrafts()
    if (!parsed) return
    setPreviewRates(parsed)
    toast.success("已应用试算汇率")
  }

  function handleResetPreview() {
    setPreviewRates(undefined)
  }

  async function handleSaveGlobalRates() {
    const parsed = validateExchangeDrafts()
    if (!parsed) return
    setSavingGlobalRates(true)
    try {
      await saveGlobalExchangeRates(parsed)
      setPreviewRates(undefined)
      toast.success("全局 1 刀汇率已保存")
      await pricingQuery.forceRefetch()
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "保存汇率失败")
    } finally {
      setSavingGlobalRates(false)
    }
  }

  async function handleSaveChannelQuotaRate(target: NonNullable<typeof detailChannel>) {
    const raw = channelRateDraft.trim()
    let payloadRate = 0
    if (raw !== "") {
      const parsed = Number(raw)
      if (!Number.isFinite(parsed) || parsed < 0.001 || parsed > 100) {
        toast.error("渠道 1 刀汇率需在 0.001 ~ 100 之间（留空恢复全局）")
        return
      }
      payloadRate = parsed
    }
    setSavingChannelRate(true)
    try {
      await updateChannelQuotaRate(target.channel_id, payloadRate)
      toast.success(
        payloadRate > 0 ? `已将「${target.channel_name}」设为 ¥${payloadRate}/刀` : `已恢复「${target.channel_name}」跟随全局汇率`,
      )
      await pricingQuery.forceRefetch()
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "更新渠道汇率失败")
    } finally {
      setSavingChannelRate(false)
    }
  }

  const filteredChannels = useMemo(() => {
    const keyword = searchTerm.trim().toLowerCase()
    return (snapshot?.channels ?? []).filter((ch) => {
      if (onlyAbnormal && ch.health_status !== "abnormal" && ch.health_status !== "fluctuating") {
        return false
      }
      if (!keyword) return true
      return (
        ch.channel_name.toLowerCase().includes(keyword) ||
        (ch.site_host ?? "").toLowerCase().includes(keyword) ||
        (ch.groups ?? []).some((g) => g.group_name.toLowerCase().includes(keyword))
      )
    })
  }, [snapshot?.channels, searchTerm, onlyAbnormal])

  useEffect(() => {
    setPage(1)
  }, [searchTerm, onlyAbnormal])

  if (!isMainInstance) {
    return (
      <div className="space-y-4">
        <InstanceDataNotice
          title="实扣成本核验仅作用于 Sub2API 主站"
          detail="副站视图已隔离，切回主站查看。"
        />
      </div>
    )
  }

  if (capabilities.data && !capabilities.data.sub2api_connected) {
    return (
      <div className="space-y-4">
        <Sub2APIRequiredNotice
          feature="实扣成本核验"
          description="需先连接 Sub2API 主站。"
        />
      </div>
    )
  }

  const totalFiltered = filteredChannels.length
  const totalPages = Math.max(1, Math.ceil(totalFiltered / Math.max(1, pageSize)))
  const currentPage = Math.min(page, totalPages)
  const visibleChannels = filteredChannels.slice((currentPage - 1) * pageSize, currentPage * pageSize)

  const summary = snapshot?.summary
  const exchangeRates = snapshot?.exchange_rates
  const isPreviewActive = Boolean(previewRates) || Boolean(exchangeRates?.using_custom_preview)
  const sampleLimit = snapshot?.sample_limit ?? 50

  const totalStatusChannels = Math.max(
    1,
    (summary?.abnormal_channels ?? 0) + (summary?.fluctuating_channels ?? 0) + (summary?.healthy_channels ?? 0),
  )
  const abnPct = Math.round(((summary?.abnormal_channels ?? 0) / totalStatusChannels) * 100)
  const flucPct = Math.round(((summary?.fluctuating_channels ?? 0) / totalStatusChannels) * 100)
  const okPct = Math.max(0, 100 - abnPct - flucPct)

  return (
    <div className="space-y-4">
      <PageHeader
        icon={<Coins className="size-4" />}
        title="实扣成本核验"
        filters={
          <>
            <RouteViewTabs
              ariaLabel="上游模型与核验视图切换"
              activePath="/channels/pricing"
              items={[
                { to: "/channels/models", label: "模型与比价", icon: Boxes },
                { to: "/channels/pricing", label: "实扣成本核验", icon: Coins },
              ]}
            />
            <UiBadge variant="quiet" mono>
              最新倍率 · 每组近 {sampleLimit} 次
            </UiBadge>
            <UiBadge variant="quiet" mono>
              {`默认 1 刀 = ¥${decimal(exchangeRates?.default_quota_cny_rate ?? 1, 2)}`}
            </UiBadge>
            {isPreviewActive ? (
              <UiBadge variant="dot" tone="warning">
                试算中
              </UiBadge>
            ) : null}
          </>
        }
        actions={
          <>
            <SearchInput
              value={searchTerm}
              onChange={setSearchTerm}
              placeholder="搜上游 / 分组..."
              className="w-44"
            />

            <label className="flex h-8 cursor-pointer items-center gap-1.5 ops-radius border bg-background px-2.5 text-xs">
              <Switch id="only-abnormal-channels" aria-label="仅看异常" checked={onlyAbnormal} onCheckedChange={setOnlyAbnormal} />
              <span>仅看异常</span>
            </label>

            <Button
              type="button"
              variant={showRatesConfig ? "secondary" : "outline"}
              aria-pressed={showRatesConfig}
              size="sm"
              className="h-8 gap-1.5 ops-radius text-xs"
              onClick={() => setShowRatesConfig((v) => !v)}
            >
              <SlidersHorizontal className="size-3.5" />
              汇率
            </Button>
          </>
        }
        onRefresh={() => void triggerRefresh()}
        refreshing={manualRefreshing}
        refreshLabel="重新抽样"
        refreshLoadingLabel="抽样中"
      />

      {showRatesConfig ? (
        <ExchangeRatesPanel
          draftDefaultRate={draftDefaultRate}
          setDraftDefaultRate={setDraftDefaultRate}
          draftLocalRate={draftLocalRate}
          setDraftLocalRate={setDraftLocalRate}
          draftOfficialRate={draftOfficialRate}
          setDraftOfficialRate={setDraftOfficialRate}
          isPreviewActive={isPreviewActive}
          savingGlobalRates={savingGlobalRates}
          onApplyPreview={handleApplyPreview}
          onResetPreview={handleResetPreview}
          onSaveGlobalRates={() => void handleSaveGlobalRates()}
        />
      ) : null}

      {snapshot && !snapshot.sub2api_connected && snapshot.sub2api_error && !snapshot.sub2api_error.includes("not configured") ? (
        <div className="flex flex-wrap items-center justify-between gap-2 ops-radius border border-warning/40 bg-warning/10 px-3.5 py-2 text-xs text-warning">
          <span>主站样本读取未完成（{snapshot.sub2api_error}），可点击右上角「重新抽样」重试。</span>
        </div>
      ) : null}

      {pricingQuery.error ? (
        <ErrorAlert
          message={`加载失败：${pricingQuery.error}`}
          onRetry={() => void triggerRefresh()}
          retrying={manualRefreshing}
        />
      ) : null}

      {/* 4 张核心汇总 KPI */}
      <div className="grid gap-2.5 sm:grid-cols-2 xl:grid-cols-4">
        <button
          type="button"
          aria-pressed={onlyAbnormal}
          title={onlyAbnormal ? "点击取消「仅看异常」，查看全部上游" : "点击仅看异常与波动上游"}
          onClick={() => setOnlyAbnormal((prev) => !prev)}
          className={cn(
            "ops-surface flex flex-col justify-between gap-1 ops-panel-radius border px-3 py-2.5 text-left transition-colors hover:border-[var(--ops-state-hover-border)] hover:bg-[var(--ops-state-hover)] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-brand/40",
            onlyAbnormal ? "border-danger/60 ring-1 ring-danger/35" : "border-border/70",
          )}
        >
          <div className="flex w-full items-center justify-between gap-2 text-xs text-muted-foreground">
            <span>异常 / 波动上游</span>
            <AlertTriangle className={cn("size-3.5", (summary?.abnormal_channels ?? 0) > 0 ? "text-danger" : "text-muted-foreground")} />
          </div>
          <p className="font-mono text-lg font-semibold leading-tight tabular-nums">
            <span className={(summary?.abnormal_channels ?? 0) > 0 ? "text-danger" : "text-foreground"}>
              {summary?.abnormal_channels ?? 0}
            </span>
            <span className="ml-1.5 font-sans text-xs font-normal text-muted-foreground">
              异常 · {summary?.fluctuating_channels ?? 0} 波动 · {summary?.healthy_channels ?? 0} 稳定
            </span>
          </p>
          <div className="flex h-1 w-full overflow-hidden rounded-full bg-muted/60" aria-hidden="true">
            {okPct > 0 ? <span className="h-full bg-success/75" style={{ width: `${okPct}%` }} /> : null}
            {flucPct > 0 ? <span className="h-full bg-warning/80" style={{ width: `${flucPct}%` }} /> : null}
            {abnPct > 0 ? <span className="h-full bg-danger/80" style={{ width: `${abnPct}%` }} /> : null}
          </div>
        </button>

        <KpiMetricCard
          className="ops-surface"
          label="样本实扣 vs 理论应扣"
          icon={<Coins className="size-3.5 text-muted-foreground" />}
          value={
            <span className="inline-flex flex-wrap items-baseline gap-x-2 gap-y-0.5">
              <span>{cnyMoney(summary?.total_real_cost_cny, { precise: true })}</span>
              <span className="whitespace-nowrap font-sans text-xs font-normal text-muted-foreground">
                / 应扣 {cnyMoney(summary?.total_expected_cost_cny, { precise: true })}
              </span>
            </span>
          }
        />

        <KpiMetricCard
          className="ops-surface"
          label="实测折合官价"
          icon={<Sparkles className="size-3.5 text-muted-foreground" />}
          value={
            <>
              {officialDiscountLabel(summary?.avg_official_discount_ratio)}
              {summary?.avg_cny_per_official_usd != null ? (
                <span className="ml-2 font-sans text-xs font-normal text-muted-foreground">
                  每$1实付 ¥{decimal(summary.avg_cny_per_official_usd, 2)}
                </span>
              ) : null}
            </>
          }
        />

        <KpiMetricCard
          className="ops-surface"
          label="最新样本毛利率"
          icon={<TrendingUp className="size-3.5 text-muted-foreground" />}
          valueClassName={
            (summary?.total_profit_cny ?? 0) > 0
              ? "text-success"
              : (summary?.total_profit_cny ?? 0) < 0
                ? "text-danger"
                : "text-foreground"
          }
          value={
            <>
              {summary?.profit_rate != null ? percentText(summary.profit_rate) : cnyMoney(summary?.total_profit_cny, { precise: true })}
              <span className="ml-2 font-sans text-xs font-normal text-muted-foreground">
                样本净利 {cnyMoney(summary?.total_profit_cny, { precise: true })}
              </span>
            </>
          }
          progressPercent={summary?.profit_rate != null ? Math.max(4, Math.min(100, Math.abs(summary.profit_rate) * 100)) : null}
          progressClassName={summary?.profit_rate != null && summary.profit_rate < 0 ? "bg-danger/80" : "bg-success/80"}
        />
      </div>

      {/* 小卡片网格 */}
      {pricingQuery.loading && !snapshot ? (
        <UiSkeleton variant="card" cards={6} label="正在按各分组最新倍率抽取近 50 次样本…" />
      ) : filteredChannels.length === 0 ? (
        <Card className="ops-surface ops-panel-radius border py-0 shadow-none">
          <CardContent className="flex flex-col items-center justify-center gap-2.5 p-8 text-center text-xs text-muted-foreground">
            <span>{onlyAbnormal ? "当前未检测到异常或波动上游。" : "暂无匹配的上游渠道。"}</span>
            {onlyAbnormal || searchTerm.trim() ? (
              <Button
                type="button"
                variant="outline"
                size="sm"
                className="h-7 text-xs"
                onClick={() => {
                  setOnlyAbnormal(false)
                  setSearchTerm("")
                }}
              >
                重置筛选
              </Button>
            ) : null}
          </CardContent>
        </Card>
      ) : (
        <div className="space-y-3">
          <PricingChannelCardsGrid
            channels={visibleChannels}
            onSelectChannel={setDetailChannelId}
          />

          <DataPagination
            page={currentPage}
            pageSize={pageSize}
            total={totalFiltered}
            pageSizeOptions={PRICING_PAGE_SIZE_OPTIONS}
            onPageChange={setPage}
            onPageSizeChange={(next) => {
              setPageSize(next)
              setPage(1)
            }}
            itemLabel="个渠道"
            className="ops-surface ops-panel-radius border px-3 py-2"
          />
        </div>
      )}

      <PricingDetailDialog
        detailChannel={detailChannel}
        onClose={() => setDetailChannelId(null)}
        sampleLimit={sampleLimit}
        defaultQuotaCNYRate={exchangeRates?.default_quota_cny_rate ?? 1}
        channelRateDraft={channelRateDraft}
        setChannelRateDraft={setChannelRateDraft}
        savingChannelRate={savingChannelRate}
        onSaveChannelRate={(target) => void handleSaveChannelQuotaRate(target)}
        channelsMap={channelsMap}
        onEditChannel={setEditingChannel}
        pager={(() => {
          if (!detailChannel) return undefined
          const idx = filteredChannels.findIndex((c) => c.channel_id === detailChannel.channel_id)
          if (idx < 0) return undefined
          return {
            current: idx + 1,
            total: filteredChannels.length,
            prevLabel: "上一条",
            nextLabel: "下一条",
            hasPrev: idx > 0,
            hasNext: idx < filteredChannels.length - 1,
          }
        })()}
        onPrev={() => {
          if (!detailChannel) return
          const idx = filteredChannels.findIndex((c) => c.channel_id === detailChannel.channel_id)
          if (idx > 0) setDetailChannelId(filteredChannels[idx - 1].channel_id)
        }}
        onNext={() => {
          if (!detailChannel) return
          const idx = filteredChannels.findIndex((c) => c.channel_id === detailChannel.channel_id)
          if (idx >= 0 && idx < filteredChannels.length - 1) {
            setDetailChannelId(filteredChannels[idx + 1].channel_id)
          }
        }}
      />

      {editingChannel !== null ? (
        <Suspense fallback={null}>
          <ChannelFormDialog
            open
            onOpenChange={(open) => {
              if (!open) setEditingChannel(null)
            }}
            channel={editingChannel}
          />
        </Suspense>
      ) : null}
    </div>
  )
}

export default RealModelPricingPage
