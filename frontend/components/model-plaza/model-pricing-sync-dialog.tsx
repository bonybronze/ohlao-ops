"use client"

import { useCallback, useEffect, useMemo, useState } from "react"
import {
  AlertTriangle,
  ArrowRight,
  CheckCircle2,
  Loader2,
  RefreshCw,
  SlidersHorizontal,
} from "lucide-react"
import { toast } from "sonner"

import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Checkbox } from "@/components/ui/checkbox"
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog"
import { Label } from "@/components/ui/label"
import { Segmented } from "@/components/ui/segmented"
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select"
import { EmptyState, ErrorAlert } from "@/components/ui/state-feedback"
import { Switch } from "@/components/ui/switch"
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table"
import type { GroupSummary } from "@/features/model-plaza/types"
import { apiFetch } from "@/lib/api"
import { cn } from "@/lib/utils"

type PriceMode = "standard" | "effective"

interface LocalSub2Group {
  id: number
  name: string
  platform?: string
  rate_multiplier: number
  status?: string
  model_pricing?: Array<{ models?: string[] }>
}

interface ModelPricingValueView {
  billing_mode: string
  input_per_1m?: number
  output_per_1m?: number
  cache_read_per_1m?: number
  cache_write_per_1m?: number
  per_request_price?: number
}

interface ModelPricingSyncPreviewItem {
  model_name: string
  channel_id: number
  channel_name: string
  upstream_group: string
  platform?: string
  category?: string
  status: "add" | "update" | "unchanged" | "skipped"
  reason?: string
  price_vs_official_status?: string
  price_vs_official_delta_pct?: number
  price_vs_official_note?: string
  reference_source?: string
  mismatch_or_missing: boolean
  selected: boolean
  effective_multiplier?: number
  current?: ModelPricingValueView | null
  proposed?: ModelPricingValueView | null
}

interface ModelPricingSyncPreviewResponse {
  target_group: {
    id: number
    name: string
    platform?: string
    rate_multiplier: number
    existing_pricing_count: number
  }
  price_mode: PriceMode
  only_mismatch_or_missing: boolean
  warnings?: string[]
  summary: {
    total: number
    add: number
    update: number
    unchanged: number
    skipped: number
    mismatch_or_missing: number
    selected_count: number
    preserved_existing: number
  }
  items: ModelPricingSyncPreviewItem[]
}

interface ModelPricingSyncApplyResponse {
  target_group: {
    id: number
    name: string
    rate_multiplier: number
  }
  price_mode: PriceMode
  applied_models: string[]
  added_count: number
  updated_count: number
  skipped_count: number
  total_group_entries: number
}

export interface ModelPricingSyncSource {
  channelId?: number | string
  upstreamGroup?: string
  modelName?: string
}

function fmtUsd(v?: number | null): string {
  if (v == null || !Number.isFinite(v) || v <= 0) return "—"
  if (v >= 10) return `$${Number(v.toFixed(2))}`
  if (v >= 0.1) return `$${Number(v.toFixed(4))}`
  return `$${Number(v.toFixed(6))}`
}

function formatPriceView(v?: ModelPricingValueView | null): { main: string; sub?: string } {
  if (!v) return { main: "沿用官价" }
  if (v.billing_mode === "per_request" || v.billing_mode === "image" || v.billing_mode === "video") {
    return { main: `${fmtUsd(v.per_request_price)} / 次` }
  }
  const main = `${fmtUsd(v.input_per_1m)} / ${fmtUsd(v.output_per_1m)}`
  const parts: string[] = []
  if (v.cache_read_per_1m && v.cache_read_per_1m > 0) {
    parts.push(`读缓存 ${fmtUsd(v.cache_read_per_1m)}`)
  }
  if (v.cache_write_per_1m && v.cache_write_per_1m > 0) {
    parts.push(`写缓存 ${fmtUsd(v.cache_write_per_1m)}`)
  }
  return { main, sub: parts.length ? parts.join(" · ") : undefined }
}

function statusBadgeMeta(status: ModelPricingSyncPreviewItem["status"]) {
  switch (status) {
    case "add":
      return { label: "新增", cls: "border-brand/35 bg-brand/10 text-brand" }
    case "update":
      return { label: "更新", cls: "border-warning/40 bg-warning/10 text-warning" }
    case "unchanged":
      return { label: "一致", cls: "border-success/35 bg-success/10 text-success" }
    default:
      return { label: "跳过", cls: "border-border bg-muted/40 text-muted-foreground" }
  }
}

export function ModelPricingSyncDialog({
  open,
  onOpenChange,
  groups,
  source,
  onApplied,
}: {
  open: boolean
  onOpenChange: (open: boolean) => void
  groups: GroupSummary[]
  source?: ModelPricingSyncSource | null
  onApplied?: () => void
}) {
  const [localGroups, setLocalGroups] = useState<LocalSub2Group[]>([])
  const [loadingGroups, setLoadingGroups] = useState(false)
  const [groupsError, setGroupsError] = useState<string | null>(null)

  const [targetGroupId, setTargetGroupId] = useState<string>("")
  const [channelId, setChannelId] = useState<string>("")
  const [upstreamGroup, setUpstreamGroup] = useState<string>("")
  const [scopeModel, setScopeModel] = useState<string>("")
  const [priceMode, setPriceMode] = useState<PriceMode>("standard")
  const [onlyMismatchOrMissing, setOnlyMismatchOrMissing] = useState<boolean>(false)

  const [preview, setPreview] = useState<ModelPricingSyncPreviewResponse | null>(null)
  const [previewLoading, setPreviewLoading] = useState(false)
  const [previewError, setPreviewError] = useState<string | null>(null)
  const [selectedModels, setSelectedModels] = useState<Set<string>>(new Set())
  const [applying, setApplying] = useState(false)

  const upstreamChannels = useMemo(() => {
    const map = new Map<string, { id: number; name: string; count: number }>()
    for (const g of groups) {
      const key = String(g.channel_id)
      const cur = map.get(key)
      if (!cur) {
        map.set(key, { id: g.channel_id, name: g.channel_name, count: g.models })
      } else {
        cur.count += g.models
      }
    }
    return [...map.values()].sort((a, b) => a.name.localeCompare(b.name))
  }, [groups])

  const upstreamGroupsForChannel = useMemo(() => {
    if (!channelId) return []
    return groups
      .filter((g) => String(g.channel_id) === channelId)
      .sort((a, b) => a.group_name.localeCompare(b.group_name))
  }, [groups, channelId])

  useEffect(() => {
    if (!open) return
    const nextChannel = source?.channelId ? String(source.channelId) : upstreamChannels[0] ? String(upstreamChannels[0].id) : ""
    setChannelId(nextChannel)
    if (source?.upstreamGroup) {
      setUpstreamGroup(source.upstreamGroup)
    } else {
      const firstGroup = groups.find((g) => String(g.channel_id) === nextChannel)
      setUpstreamGroup(firstGroup?.group_name ?? "")
    }
    setScopeModel(source?.modelName?.trim() || "")
    setPriceMode("standard")
    setOnlyMismatchOrMissing(false)
    setPreview(null)
    setPreviewError(null)
  }, [open, source, upstreamChannels, groups])

  useEffect(() => {
    if (!open || !channelId) return
    const matches = upstreamGroupsForChannel.some((g) => g.group_name === upstreamGroup)
    if (!matches) {
      setUpstreamGroup(upstreamGroupsForChannel[0]?.group_name ?? "")
    }
  }, [open, channelId, upstreamGroup, upstreamGroupsForChannel])

  const loadLocalGroups = useCallback(async () => {
    setLoadingGroups(true)
    setGroupsError(null)
    try {
      const list = await apiFetch<LocalSub2Group[]>("/ohlao/groups")
      const active = (list ?? []).filter((g) => g.status !== "deleted")
      setLocalGroups(active)
      setTargetGroupId((prev) => {
        if (prev && active.some((g) => String(g.id) === prev)) return prev
        return active[0] ? String(active[0].id) : ""
      })
    } catch (e) {
      setGroupsError(e instanceof Error ? e.message : "加载本站 Sub2API 分组失败")
    } finally {
      setLoadingGroups(false)
    }
  }, [])

  useEffect(() => {
    if (open) {
      void loadLocalGroups()
    }
  }, [open, loadLocalGroups])

  const runPreview = useCallback(async () => {
    if (!open || !targetGroupId || !channelId) return
    setPreviewLoading(true)
    setPreviewError(null)
    try {
      const res = await apiFetch<ModelPricingSyncPreviewResponse>(
        "/ohlao/upstream-models/pricing-sync/preview",
        {
          method: "POST",
          body: JSON.stringify({
            target_group_id: Number(targetGroupId),
            channel_id: Number(channelId),
            upstream_group: upstreamGroup,
            models: scopeModel ? [scopeModel] : undefined,
            price_mode: priceMode,
            only_mismatch_or_missing: onlyMismatchOrMissing,
          }),
        },
      )
      setPreview(res)
      const nextSelected = new Set<string>()
      for (const item of res.items ?? []) {
        if (item.selected) nextSelected.add(item.model_name)
      }
      setSelectedModels(nextSelected)
    } catch (e) {
      setPreview(null)
      setSelectedModels(new Set())
      setPreviewError(e instanceof Error ? e.message : "加载单模型基准价预览失败")
    } finally {
      setPreviewLoading(false)
    }
  }, [open, targetGroupId, channelId, upstreamGroup, scopeModel, priceMode, onlyMismatchOrMissing])

  useEffect(() => {
    if (!open || !targetGroupId || !channelId) return
    void runPreview()
  }, [open, targetGroupId, channelId, upstreamGroup, scopeModel, priceMode, onlyMismatchOrMissing, runPreview])

  const actionableItems = useMemo(
    () => (preview?.items ?? []).filter((item) => item.status === "add" || item.status === "update"),
    [preview],
  )

  const allActionableSelected =
    actionableItems.length > 0 && actionableItems.every((item) => selectedModels.has(item.model_name))

  const toggleAllActionable = (checked: boolean) => {
    if (!checked) {
      setSelectedModels(new Set())
      return
    }
    const next = new Set<string>()
    for (const item of actionableItems) {
      if (!onlyMismatchOrMissing || item.mismatch_or_missing) {
        next.add(item.model_name)
      }
    }
    setSelectedModels(next)
  }

  const toggleOneModel = (modelName: string, checked: boolean) => {
    setSelectedModels((prev) => {
      const next = new Set(prev)
      if (checked) next.add(modelName)
      else next.delete(modelName)
      return next
    })
  }

  const handleApply = async () => {
    if (!preview || selectedModels.size === 0 || applying) return
    setApplying(true)
    try {
      const res = await apiFetch<ModelPricingSyncApplyResponse>(
        "/ohlao/upstream-models/pricing-sync/apply",
        {
          method: "POST",
          body: JSON.stringify({
            target_group_id: Number(targetGroupId),
            channel_id: Number(channelId),
            upstream_group: upstreamGroup,
            models: [...selectedModels],
            price_mode: priceMode,
            only_mismatch_or_missing: onlyMismatchOrMissing,
          }),
        },
      )
      toast.success(
        `已同步 ${res.applied_models.length} 个模型基准价到「${res.target_group.name}」（新增 ${res.added_count} / 更新 ${res.updated_count}）`,
      )
      onApplied?.()
      await runPreview()
    } catch (e) {
      toast.error(e instanceof Error ? e.message : "同步单模型基准价失败")
    } finally {
      setApplying(false)
    }
  }

  const targetGroupName =
    preview?.target_group.name ||
    localGroups.find((g) => String(g.id) === targetGroupId)?.name ||
    "目标分组"

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="flex max-h-[88vh] max-w-4xl flex-col gap-3 overflow-hidden p-5">
        <DialogHeader className="space-y-1">
          <DialogTitle className="flex items-center gap-2 text-base">
            <SlidersHorizontal className="size-4 text-brand" />
            <span>同步单模型基准价到 Sub2API 分组</span>
          </DialogTitle>
          <DialogDescription className="text-xs text-muted-foreground">
            按模型增量合并写入目标分组的 <code className="font-mono">model_pricing</code>，自动保留分组内其他模型的既有自定义价与分段规则。
          </DialogDescription>
        </DialogHeader>

        {groupsError ? <ErrorAlert message={groupsError} /> : null}

        <div className="ops-inset-tile grid grid-cols-1 gap-3 p-3 sm:grid-cols-3">
          <div className="space-y-1">
            <Label className="text-xs text-muted-foreground">目标 Sub2API 分组</Label>
            <Select value={targetGroupId} onValueChange={setTargetGroupId} disabled={loadingGroups || localGroups.length === 0}>
              <SelectTrigger className="h-8 ops-radius text-xs">
                <SelectValue placeholder={loadingGroups ? "加载分组中…" : "选择本站分组"} />
              </SelectTrigger>
              <SelectContent>
                {localGroups.map((g) => {
                  const customCount = (g.model_pricing ?? []).reduce((acc, p) => acc + (p.models?.length ?? 0), 0)
                  return (
                    <SelectItem key={g.id} value={String(g.id)} className="text-xs">
                      <span className="font-medium">{g.name}</span>
                      <span className="ml-1.5 font-mono text-muted-foreground">
                        {g.rate_multiplier}×{customCount > 0 ? ` · 已自定义 ${customCount}` : ""}
                      </span>
                    </SelectItem>
                  )
                })}
              </SelectContent>
            </Select>
          </div>

          <div className="space-y-1">
            <Label className="text-xs text-muted-foreground">来源上游渠道</Label>
            <Select value={channelId} onValueChange={(v) => { setChannelId(v); setScopeModel("") }} disabled={upstreamChannels.length === 0}>
              <SelectTrigger className="h-8 ops-radius text-xs">
                <SelectValue placeholder="选择上游渠道" />
              </SelectTrigger>
              <SelectContent>
                {upstreamChannels.map((ch) => (
                  <SelectItem key={ch.id} value={String(ch.id)} className="text-xs">
                    {ch.name} ({ch.count})
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </div>

          <div className="space-y-1">
            <Label className="text-xs text-muted-foreground">来源上游分组</Label>
            <Select
              value={upstreamGroup}
              onValueChange={(v) => { setUpstreamGroup(v); setScopeModel("") }}
              disabled={upstreamGroupsForChannel.length === 0}
            >
              <SelectTrigger className="h-8 ops-radius text-xs">
                <SelectValue placeholder="选择上游分组" />
              </SelectTrigger>
              <SelectContent>
                {upstreamGroupsForChannel.map((g) => (
                  <SelectItem key={`${g.channel_id}:${g.group_name}`} value={g.group_name} className="text-xs">
                    {g.group_name || "默认分组"} ({g.models})
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </div>
        </div>

        <div className="flex flex-wrap items-center justify-between gap-2.5">
          <div className="flex flex-wrap items-center gap-2">
            <Segmented
              value={priceMode}
              onValueChange={(val) => setPriceMode(val as PriceMode)}
              ariaLabel="价格同步口径"
              options={[
                { value: "standard", label: "上游标准价（推荐）" },
                { value: "effective", label: "上游折后实价" },
              ]}
            />
            {scopeModel ? (
              <div className="inline-flex items-center gap-1.5 ops-radius border border-brand/30 bg-brand/8 px-2 py-1 text-xs text-foreground">
                <span className="font-mono">{scopeModel}</span>
                <button
                  type="button"
                  className="cursor-pointer text-brand underline-offset-2 hover:underline"
                  onClick={() => setScopeModel("")}
                >
                  展开整组
                </button>
              </div>
            ) : null}
          </div>

          <div className="flex items-center gap-3">
            <label className="inline-flex cursor-pointer items-center gap-2 text-xs text-foreground">
              <Switch
                checked={onlyMismatchOrMissing}
                onCheckedChange={setOnlyMismatchOrMissing}
                aria-label="仅同步偏离官价或缺失的模型"
              />
              <span>仅同步偏离官价或缺失的模型</span>
            </label>
            <Button
              type="button"
              variant="ghost"
              size="icon-sm"
              className="size-7 ops-radius"
              onClick={() => void runPreview()}
              disabled={previewLoading}
              title="重新计算差异预览"
            >
              <RefreshCw className={cn("size-3.5", previewLoading && "animate-spin")} />
            </Button>
          </div>
        </div>

        {preview?.warnings && preview.warnings.length > 0 ? (
          <div className="space-y-1">
            {preview.warnings.map((w) => (
              <div
                key={w}
                className="flex items-start gap-2 ops-radius border border-warning/40 bg-warning/10 px-3 py-2 text-xs text-warning"
              >
                <AlertTriangle className="mt-0.5 size-3.5 shrink-0" />
                <span>{w}</span>
              </div>
            ))}
          </div>
        ) : null}

        {previewError ? <ErrorAlert message={previewError} /> : null}

        {preview ? (
          <div className="flex flex-wrap items-center justify-between gap-2 text-xs text-muted-foreground">
            <div className="flex flex-wrap items-center gap-2 tabular-nums">
              <span>共 {preview.summary.total} 项</span>
              <span className="text-brand">新增 {preview.summary.add}</span>
              <span className="text-warning">更新 {preview.summary.update}</span>
              <span className="text-success">一致 {preview.summary.unchanged}</span>
              <span>跳过 {preview.summary.skipped}</span>
              {preview.summary.mismatch_or_missing > 0 ? (
                <span className="text-danger">偏离/缺失 {preview.summary.mismatch_or_missing}</span>
              ) : null}
            </div>
            <span className="tabular-nums">
              保留分组内其他模型自定义价：{preview.summary.preserved_existing} 项
            </span>
          </div>
        ) : null}

        <div className="min-h-0 flex-1 overflow-y-auto ops-radius border border-border/70">
          {previewLoading && !preview ? (
            <div className="flex items-center justify-center gap-2 py-12 text-xs text-muted-foreground">
              <Loader2 className="size-4 animate-spin" />
              <span>正在对照目标分组现有定价…</span>
            </div>
          ) : !preview || preview.items.length === 0 ? (
            <EmptyState
              compact
              title="暂无可预览的模型报价"
              description="请确认已选择目标 Sub2API 分组与包含报价的上游渠道分组。"
            />
          ) : (
            <Table className="w-full table-fixed" ariaLabel="单模型基准价同步预览表">
              <colgroup>
                <col className="w-[40px]" />
                <col className="w-[34%]" />
                <col className="w-[15%]" />
                <col className="w-[23%]" />
                <col className="w-[24%]" />
              </colgroup>
              <TableHeader className="bg-muted/35">
                <TableRow>
                  <TableHead className="text-center">
                    <Checkbox
                      checked={allActionableSelected}
                      onCheckedChange={(v) => toggleAllActionable(Boolean(v))}
                      disabled={actionableItems.length === 0}
                      aria-label="全选可同步模型"
                    />
                  </TableHead>
                  <TableHead>模型</TableHead>
                  <TableHead>变更状态</TableHead>
                  <TableHead>本站分组当前价</TableHead>
                  <TableHead>将写入基准价（每百万 / 按次）</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {preview.items.map((item) => {
                  const canSelect = item.status === "add" || item.status === "update"
                  const isChecked = selectedModels.has(item.model_name)
                  const st = statusBadgeMeta(item.status)
                  const cur = formatPriceView(item.current)
                  const prop = formatPriceView(item.proposed)
                  return (
                    <TableRow
                      key={item.model_name}
                      className={cn(
                        item.status === "skipped" && "opacity-60",
                        item.mismatch_or_missing && canSelect && "bg-danger/[0.03]",
                      )}
                    >
                      <TableCell className="text-center align-middle">
                        <Checkbox
                          checked={isChecked}
                          disabled={!canSelect}
                          onCheckedChange={(v) => toggleOneModel(item.model_name, Boolean(v))}
                          aria-label={`选择 ${item.model_name}`}
                        />
                      </TableCell>
                      <TableCell className="align-middle">
                        <div className="truncate font-mono text-xs font-semibold text-foreground" title={item.model_name}>
                          {item.model_name}
                        </div>
                        <div className="mt-0.5 flex flex-wrap items-center gap-1">
                          {item.price_vs_official_status &&
                          ["mismatch_high", "mismatch_low", "mismatch_mixed"].includes(item.price_vs_official_status) ? (
                            <span className="ops-radius border border-danger/35 bg-danger/10 px-1.5 py-0 text-[0.68rem] text-danger">
                              偏离官价
                            </span>
                          ) : null}
                          {item.mismatch_or_missing && item.reference_source !== "local_sub2api" && !item.current ? (
                            <span className="ops-radius border border-warning/35 bg-warning/10 px-1.5 py-0 text-[0.68rem] text-warning">
                              本站缺失
                            </span>
                          ) : null}
                          {item.reason ? (
                            <span className="truncate text-[0.7rem] text-muted-foreground" title={item.reason}>
                              {item.reason}
                            </span>
                          ) : null}
                        </div>
                      </TableCell>
                      <TableCell className="align-middle">
                        <Badge variant="outline" className={cn("ops-radius px-1.5 py-0 text-[0.7rem] font-medium", st.cls)}>
                          {st.label}
                        </Badge>
                      </TableCell>
                      <TableCell className="align-middle font-mono text-xs text-muted-foreground tabular-nums">
                        <div>{cur.main}</div>
                        {cur.sub ? <div className="text-[0.68rem] opacity-80">{cur.sub}</div> : null}
                      </TableCell>
                      <TableCell className="align-middle font-mono text-xs tabular-nums">
                        {item.proposed ? (
                          <div className="flex items-center gap-1.5">
                            <ArrowRight className="size-3 shrink-0 text-muted-foreground" />
                            <div>
                              <div className="font-semibold text-foreground">{prop.main}</div>
                              {prop.sub ? <div className="text-[0.68rem] text-muted-foreground">{prop.sub}</div> : null}
                            </div>
                          </div>
                        ) : (
                          <span className="text-muted-foreground">—</span>
                        )}
                      </TableCell>
                    </TableRow>
                  )
                })}
              </TableBody>
            </Table>
          )}
        </div>

        <DialogFooter className="flex flex-wrap items-center justify-between gap-2 border-t border-border/60 pt-3 sm:justify-between">
          <div className="text-xs text-muted-foreground tabular-nums">
            已选 <strong className="text-foreground">{selectedModels.size}</strong> 项 · 写入口径：
            <strong className="text-foreground">
              {priceMode === "standard" ? "上游标准价" : "上游折后实价"}
            </strong>
          </div>
          <div className="flex items-center gap-2">
            <Button type="button" variant="outline" size="sm" className="ops-radius" onClick={() => onOpenChange(false)}>
              取消
            </Button>
            <Button
              type="button"
              size="sm"
              className="gap-1.5 ops-radius"
              disabled={applying || previewLoading || selectedModels.size === 0}
              onClick={() => void handleApply()}
            >
              {applying ? <Loader2 className="size-3.5 animate-spin" /> : <CheckCircle2 className="size-3.5" />}
              <span>
                {applying ? "同步中…" : `同步 ${selectedModels.size} 项到「${targetGroupName}」`}
              </span>
            </Button>
          </div>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
