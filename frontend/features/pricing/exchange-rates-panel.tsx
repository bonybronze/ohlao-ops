"use client"

import { Calculator, RotateCcw, Save } from "lucide-react"
import { Button } from "@/components/ui/button"
import { Card, CardContent } from "@/components/ui/card"
import { Input } from "@/components/ui/input"
import { Label } from "@/components/ui/label"

export interface ExchangeRatesPanelProps {
  draftDefaultRate: string
  setDraftDefaultRate: (val: string) => void
  draftLocalRate: string
  setDraftLocalRate: (val: string) => void
  draftOfficialRate: string
  setDraftOfficialRate: (val: string) => void
  isPreviewActive: boolean
  savingGlobalRates: boolean
  onApplyPreview: () => void
  onResetPreview: () => void
  onSaveGlobalRates: () => void
}

/**
 * 可折叠全局 1 刀汇率设置与试算面板。
 */
export function ExchangeRatesPanel({
  draftDefaultRate,
  setDraftDefaultRate,
  draftLocalRate,
  setDraftLocalRate,
  draftOfficialRate,
  setDraftOfficialRate,
  isPreviewActive,
  savingGlobalRates,
  onApplyPreview,
  onResetPreview,
  onSaveGlobalRates,
}: ExchangeRatesPanelProps) {
  return (
    <Card className="ops-surface rounded-[var(--ui-panel-radius)] border py-0 shadow-none">
      <CardContent className="flex flex-wrap items-end justify-between gap-3 p-3.5">
        <div className="grid grid-cols-1 gap-3 sm:grid-cols-3">
          <div className="space-y-1">
            <Label htmlFor="rate-default-cny" className="text-xs text-muted-foreground">
              上游默认 1 刀 = ¥
            </Label>
            <Input
              id="rate-default-cny"
              type="number"
              step="0.01"
              value={draftDefaultRate}
              onChange={(e) => setDraftDefaultRate(e.target.value)}
              className="h-8 w-40 font-mono text-xs"
            />
          </div>
          <div className="space-y-1">
            <Label htmlFor="rate-local-cny" className="text-xs text-muted-foreground">
              我方售卖 1 刀 = ¥
            </Label>
            <Input
              id="rate-local-cny"
              type="number"
              step="0.01"
              value={draftLocalRate}
              onChange={(e) => setDraftLocalRate(e.target.value)}
              className="h-8 w-40 font-mono text-xs"
            />
          </div>
          <div className="space-y-1">
            <Label htmlFor="rate-official-usd" className="text-xs text-muted-foreground">
              官方美元参考价 = ¥
            </Label>
            <Input
              id="rate-official-usd"
              type="number"
              step="0.01"
              value={draftOfficialRate}
              onChange={(e) => setDraftOfficialRate(e.target.value)}
              className="h-8 w-40 font-mono text-xs"
            />
          </div>
        </div>

        <div className="flex flex-wrap items-center gap-2">
          <Button type="button" variant="outline" size="sm" className="h-8 gap-1 rounded-[var(--ui-radius)] text-xs" onClick={onApplyPreview}>
            <Calculator className="size-3.5" />
            仅试算
          </Button>
          {isPreviewActive ? (
            <Button type="button" variant="ghost" size="sm" className="h-8 gap-1 rounded-[var(--ui-radius)] text-xs" onClick={onResetPreview}>
              <RotateCcw className="size-3.5" />
              重置
            </Button>
          ) : null}
          <Button
            type="button"
            size="sm"
            className="h-8 gap-1 rounded-[var(--ui-radius)] text-xs"
            disabled={savingGlobalRates}
            onClick={onSaveGlobalRates}
          >
            <Save className="size-3.5" />
            {savingGlobalRates ? "保存中..." : "设为全局默认"}
          </Button>
        </div>
      </CardContent>
    </Card>
  )
}
