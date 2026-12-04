"use client"

import { useState, type FormEvent } from "react"
import { Plus, ReceiptText, Trash2 } from "lucide-react"
import { toast } from "sonner"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog"
import { Input } from "@/components/ui/input"
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table"
import { useConfirm } from "@/components/ui/confirm-dialog"
import { apiFetch } from "@/lib/api"
import { money } from "@/lib/format"
import { useOHLaoBusinessExternalCosts } from "@/lib/queries"
import type { OHLaoBusinessExternalCostItem } from "@/lib/api-types"

function todayShanghaiDate() {
  return new Date().toLocaleDateString("en-CA", { timeZone: "Asia/Shanghai" })
}

export function ExternalCostsDrawer({
  open,
  onOpenChange,
  range,
  start,
  end,
  rangeLabel,
  onChanged,
}: {
  open: boolean
  onOpenChange: (open: boolean) => void
  range: string
  start?: string
  end?: string
  rangeLabel?: string
  onChanged?: () => void
}) {
  const query = useOHLaoBusinessExternalCosts(range, start, end, open)
  const { confirm, dialog: confirmDialog } = useConfirm()
  const [costDate, setCostDate] = useState(() => todayShanghaiDate())
  const [label, setLabel] = useState("")
  const [amount, setAmount] = useState("")
  const [note, setNote] = useState("")
  const [submitting, setSubmitting] = useState(false)
  const [deletingID, setDeletingID] = useState<number | null>(null)

  const items = query.data?.items ?? []
  const total = query.data?.total ?? 0

  async function handleCreate(event: FormEvent) {
    event.preventDefault()
    const parsedAmount = Number(amount)
    if (!costDate) {
      toast.warning("请选择成本归属日期")
      return
    }
    if (!Number.isFinite(parsedAmount) || parsedAmount <= 0) {
      toast.warning("外购成本金额必须大于 0")
      return
    }
    setSubmitting(true)
    try {
      await apiFetch("/ohlao/business-external-costs", {
        method: "POST",
        body: JSON.stringify({
          cost_date: costDate,
          amount: parsedAmount,
          attribution_kind: "oauth_pool",
          label: label.trim() || "外购号池 / 代理成本",
          note: note.trim(),
        }),
      })
      setAmount("")
      setLabel("")
      setNote("")
      query.refetch()
      onChanged?.()
      toast.success("已录入外购成本")
    } catch (error) {
      toast.error(error instanceof Error ? error.message : "录入外购成本失败")
    } finally {
      setSubmitting(false)
    }
  }

  async function handleDelete(item: OHLaoBusinessExternalCostItem) {
    const ok = await confirm({
      title: `删除 ${item.cost_date} 外购成本？`,
      description: `${item.label || "手工成本"}（${money(item.amount, { precise: true })}）删除后将影响对应日期核对参考。`,
      confirmLabel: "确认删除",
      destructive: true,
    })
    if (!ok) return
    setDeletingID(item.id)
    try {
      await apiFetch(`/ohlao/business-external-costs/${item.id}`, { method: "DELETE" })
      query.refetch()
      onChanged?.()
      toast.success("已删除该笔外购成本")
    } catch (error) {
      toast.error(error instanceof Error ? error.message : "删除失败")
    } finally {
      setDeletingID(null)
    }
  }

  return (
    <>
      <Dialog open={open} onOpenChange={onOpenChange}>
        <DialogContent className="max-h-[85vh] w-[calc(100vw-2rem)] max-w-[calc(100vw-2rem)] overflow-y-auto sm:max-w-3xl">
          <DialogHeader>
            <DialogTitle className="flex items-center gap-2">
              <ReceiptText className="size-4 text-brand" />
              <span>外购成本流水</span>
              <Badge variant="outline" className="ml-1 text-xs">{rangeLabel || range}</Badge>
            </DialogTitle>
            <DialogDescription>
              记录号池买号费、代理 IP、服务器或人工分摊等外购成本，并在历史日结时自动带入核减参考。
            </DialogDescription>
          </DialogHeader>

          <form onSubmit={handleCreate} className="grid gap-2.5 rounded-[var(--ui-radius)] border border-border/70 bg-muted/20 p-3 sm:grid-cols-2 lg:grid-cols-[140px_1fr_130px_1fr_auto]">
            <Input
              type="date"
              aria-label="成本日期"
              value={costDate}
              onChange={(e) => setCostDate(e.target.value)}
              disabled={submitting}
              className="h-9 text-xs"
            />
            <Input
              aria-label="成本项目"
              placeholder="项目名，如 代理月租 / 买号成本"
              value={label}
              onChange={(e) => setLabel(e.target.value)}
              disabled={submitting}
              className="h-9 text-xs"
            />
            <Input
              type="number"
              min="0.000001"
              step="0.000001"
              inputMode="decimal"
              aria-label="外购金额 USD"
              placeholder="金额 (USD)"
              value={amount}
              onChange={(e) => setAmount(e.target.value)}
              disabled={submitting}
              className="h-9 font-mono text-xs"
            />
            <Input
              aria-label="备注"
              placeholder="备注（可选）"
              value={note}
              onChange={(e) => setNote(e.target.value)}
              disabled={submitting}
              className="h-9 text-xs"
            />
            <Button type="submit" size="sm" className="h-9 gap-1.5" disabled={submitting}>
              <Plus className="size-3.5" />
              {submitting ? "录入中" : "录入"}
            </Button>
          </form>

          <div className="flex items-center justify-between text-xs text-muted-foreground">
            <span>当前范围共 {items.length} 笔外购成本</span>
            <span>合计：<strong className="font-mono text-sm text-foreground">{money(total, { precise: true })}</strong></span>
          </div>

          <div className="max-h-[48vh] overflow-auto rounded-[var(--ui-radius)] border border-border/70">
            <Table>
              <TableHeader className="bg-muted/35">
                <TableRow>
                  <TableHead>日期</TableHead>
                  <TableHead>项目</TableHead>
                  <TableHead className="text-right">金额</TableHead>
                  <TableHead>备注</TableHead>
                  <TableHead className="w-16 text-right">操作</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {items.map((item) => (
                  <TableRow key={item.id}>
                    <TableCell className="whitespace-nowrap font-mono text-xs">{item.cost_date}</TableCell>
                    <TableCell className="max-w-44 truncate text-xs font-medium" title={item.label}>
                      {item.label || item.attribution_kind || "手工外购成本"}
                    </TableCell>
                    <TableCell className="text-right font-mono text-xs tabular-nums">{money(item.amount, { precise: true })}</TableCell>
                    <TableCell className="max-w-52 truncate text-xs text-muted-foreground" title={item.note}>
                      {item.note || "-"}
                    </TableCell>
                    <TableCell className="text-right">
                      <Button
                        type="button"
                        variant="ghost"
                        size="icon"
                        className="size-7 text-muted-foreground hover:text-danger"
                        disabled={deletingID != null}
                        aria-label={`删除 ${item.label || item.cost_date}`}
                        onClick={() => void handleDelete(item)}
                      >
                        <Trash2 className="size-3.5" />
                      </Button>
                    </TableCell>
                  </TableRow>
                ))}
                {!query.loading && items.length === 0 ? (
                  <TableRow>
                    <TableCell colSpan={5} className="h-20 text-center text-xs text-muted-foreground">
                      当前范围没有外购成本流水，可直接点击上方录入。
                    </TableCell>
                  </TableRow>
                ) : null}
              </TableBody>
            </Table>
          </div>
        </DialogContent>
      </Dialog>
      {confirmDialog}
    </>
  )
}
