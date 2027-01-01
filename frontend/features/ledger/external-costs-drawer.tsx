import { deferredDelete } from "@/lib/undo-stack"
import { useState, type FormEvent } from "react"
import { Loader2, Plus, Trash2 } from "lucide-react"
import { toast } from "sonner"
import { UiBadge } from "@ai-design-system/react/core"
import { UiDrawer } from "@ai-design-system/react/primitives"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table"
import { SingleDatePickerPopover } from "@/components/ui/date-picker"
import { apiFetch } from "@/lib/api"
import { todayShanghaiDate } from "@/lib/date"
import { money } from "@/lib/format"
import { useOHLaoBusinessExternalCosts } from "@/lib/queries"
import type { OHLaoBusinessExternalCostItem } from "@/lib/api-types"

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
  const [costDate, setCostDate] = useState(() => todayShanghaiDate())
  const [label, setLabel] = useState("")
  const [amount, setAmount] = useState("")
  const [note, setNote] = useState("")
  const [submitting, setSubmitting] = useState(false)
  const [pendingDeletedIDs, setPendingDeletedIDs] = useState<number[]>([])

  const items = (query.data?.items ?? []).filter((item) => !pendingDeletedIDs.includes(item.id))
  const total = items.reduce((sum, item) => sum + item.amount, 0)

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

  function handleDelete(item: OHLaoBusinessExternalCostItem) {
    setPendingDeletedIDs((prev) => (prev.includes(item.id) ? prev : [...prev, item.id]))
    const restore = () => {
      setPendingDeletedIDs((prev) => prev.filter((id) => id !== item.id))
    }
    deferredDelete({
      label: `已删除外购成本「${item.label || item.cost_date}」`,
      execute: async () => { await apiFetch(`/ohlao/business-external-costs/${item.id}`, { method: "DELETE" }) },
      onDone: () => {
        restore()
        query.refetch()
        onChanged?.()
      },
      onUndo: restore,
      onError: (err) => {
        restore()
        toast.error(err instanceof Error ? err.message : "删除外购成本失败")
      },
    })
  }

  return (
    <>
      <UiDrawer
        side="right"
        open={open}
        onOpenChange={onOpenChange}
        title="外购成本流水"
        description="买号/代理/服务器等外购成本，日结自动带入。"
        headerActions={<UiBadge variant="quiet">{rangeLabel || range}</UiBadge>}
        className="w-[min(46rem,95vw)]"
        footer={
          <div className="flex w-full flex-wrap items-center justify-between gap-2 text-xs text-muted-foreground">
            <span>
              当前范围共 {items.length} 笔 · 合计{" "}
              <strong className="font-mono text-sm text-foreground">{money(total, { precise: true })}</strong>
            </span>
            <Button type="button" variant="outline" size="sm" onClick={() => onOpenChange(false)}>
              关闭
            </Button>
          </div>
        }
      >
        <div className="space-y-4">
          <form onSubmit={handleCreate} className="grid gap-2.5 ops-radius border border-border/70 bg-muted/20 p-3 sm:grid-cols-2 lg:grid-cols-[auto_1fr_130px_1fr_auto]">
            <SingleDatePickerPopover
              ariaLabel="成本日期"
              value={costDate}
              onChange={setCostDate}
              className="h-9"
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
            <Button type="submit" size="sm" className="h-9 min-w-[4.75rem] gap-1.5" disabled={submitting} aria-busy={submitting}>
              {submitting ? <Loader2 className="size-3.5 animate-spin" /> : <Plus className="size-3.5" />}
              {submitting ? "录入中" : "录入"}
            </Button>
          </form>

          <div className="overflow-auto ops-radius border border-border/70">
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
        </div>
      </UiDrawer>
    </>
  )
}
