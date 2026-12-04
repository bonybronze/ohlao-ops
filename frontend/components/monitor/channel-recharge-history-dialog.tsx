"use client"

import { useEffect, useMemo, useState } from "react"
import { CreditCard, RefreshCw } from "lucide-react"
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog"
import { Button } from "@/components/ui/button"
import { ScrollArea } from "@/components/ui/scroll-area"
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table"
import { apiFetch } from "@/lib/api"
import { dateTime, money } from "@/lib/format"
import { cn } from "@/lib/utils"
import type { BalanceSnapshot, Channel, CostSnapshot } from "@/lib/api-types"

interface ChannelRechargeHistoryDialogProps {
  open: boolean
  onOpenChange: (open: boolean) => void
  channel: Channel | null
  onOpenRecharge: (channel: Channel) => void
}

function deltaText(delta: number | null) {
  if (delta == null) return "—"
  const sign = delta > 0 ? "+" : ""
  return `${sign}${money(delta, { precise: true })}`
}

function deltaTone(delta: number | null) {
  if (delta == null) return "text-muted-foreground"
  if (delta > 0) return "text-success"
  if (delta < 0) return "text-danger"
  return "text-muted-foreground"
}

export function ChannelRechargeHistoryDialog({
  open,
  onOpenChange,
  channel,
  onOpenRecharge,
}: ChannelRechargeHistoryDialogProps) {
  const [balances, setBalances] = useState<BalanceSnapshot[]>([])
  const [costs, setCosts] = useState<CostSnapshot[]>([])
  const [loading, setLoading] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const [reloadKey, setReloadKey] = useState(0)

  useEffect(() => {
    if (!open || !channel) return
    let cancelled = false
    setLoading(true)
    setError(null)
    Promise.allSettled([
      apiFetch<BalanceSnapshot[]>(`/channels/${channel.id}/balance-history?limit=80`),
      apiFetch<CostSnapshot[]>(`/channels/${channel.id}/cost-history?limit=80`),
    ])
      .then(([balanceResult, costResult]) => {
        if (cancelled) return
        if (balanceResult.status === "fulfilled") {
          setBalances(balanceResult.value ?? [])
        } else {
          setBalances([])
          setError((balanceResult.reason as Error)?.message || "加载余额记录失败")
        }
        if (costResult.status === "fulfilled") {
          setCosts(costResult.value ?? [])
        } else {
          setCosts([])
          setError((prev) => prev ?? ((costResult.reason as Error)?.message || "加载成本记录失败"))
        }
      })
      .finally(() => {
        if (!cancelled) setLoading(false)
      })
    return () => {
      cancelled = true
    }
  }, [open, channel, reloadKey])

  const balanceRows = useMemo(
    () =>
      balances.map((item, index) => {
        const previous = balances[index + 1]
        const delta = previous ? item.balance - previous.balance : null
        return { item, delta }
      }),
    [balances],
  )

  const latestBalanceChange = balanceRows.find((row) => row.delta != null && row.delta !== 0)?.delta ?? null

  if (!channel) return null

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="sm:max-w-4xl">
        <DialogHeader>
          <DialogTitle className="text-base font-medium">{"余额与充值"}</DialogTitle>
          <DialogDescription className="text-xs">
            {channel.name}
            {" · 余额、扣款和充值入口；订单明细取决于上游。"}
          </DialogDescription>
        </DialogHeader>

        <div className="flex flex-col gap-2 sm:flex-row sm:items-center sm:justify-between">
          <div className="grid flex-1 grid-cols-2 gap-2 lg:grid-cols-4">
            <div className="rounded-md border border-border bg-muted/20 px-3 py-2">
              <p className="text-[0.75rem] text-muted-foreground">{"当前余额"}</p>
              <p className="mt-1 text-sm font-semibold">{money(channel.last_balance, { precise: true })}</p>
            </div>
            <div className="rounded-md border border-border bg-muted/20 px-3 py-2">
              <p className="text-[0.75rem] text-muted-foreground">{"最近变化"}</p>
              <p className={cn("mt-1 text-sm font-semibold", deltaTone(latestBalanceChange))}>
                {deltaText(latestBalanceChange)}
              </p>
            </div>
            <div className="rounded-md border border-border bg-muted/20 px-3 py-2">
              <p className="text-[0.75rem] text-muted-foreground">{"今日成本"}</p>
              <p className="mt-1 text-sm font-semibold">{money(channel.today_cost, { precise: true })}</p>
            </div>
            <div className="rounded-md border border-border bg-muted/20 px-3 py-2">
              <p className="text-[0.75rem] text-muted-foreground">{"累计成本"}</p>
              <p className="mt-1 text-sm font-semibold">{money(channel.total_cost, { precise: true })}</p>
            </div>
          </div>
          <div className="flex shrink-0 gap-2">
            <Button
              type="button"
              variant="outline"
              size="sm"
              className="gap-1.5 text-xs"
              disabled={loading}
              onClick={() => setReloadKey((v) => v + 1)}
            >
              <RefreshCw className={cn("size-3.5", loading && "animate-spin")} />
              {"刷新"}
            </Button>
            <Button
              type="button"
              size="sm"
              className="gap-1.5 text-xs"
              onClick={() => {
                onOpenChange(false)
                onOpenRecharge(channel)
              }}
            >
              <CreditCard className="size-3.5" />
              {"打开充值"}
            </Button>
          </div>
        </div>

        {error ? (
          <div className="rounded-md border border-danger/30 bg-danger/10 px-3 py-2 text-xs text-danger">
            {error}
          </div>
        ) : null}

        <div className="grid gap-3 lg:grid-cols-[1.2fr_1fr]">
          <section className="rounded-md border border-border">
            <div className="flex items-center justify-between border-b border-border px-3 py-2">
              <div>
                <h3 className="text-sm font-medium">{"余额变动"}</h3>
                <p className="text-[0.75rem] text-muted-foreground">{"正数为充值/返还，负数为余额扣款。"}</p>
              </div>
              <span className="text-[0.75rem] text-muted-foreground">{balances.length}{" 条"}</span>
            </div>
            <ScrollArea className="h-80">
              <Table className="text-xs">
                <TableHeader>
                  <TableRow>
                    <TableHead className="h-9">{"时间"}</TableHead>
                    <TableHead className="h-9 text-right">{"余额"}</TableHead>
                    <TableHead className="h-9 text-right">{"变化"}</TableHead>
                  </TableRow>
                </TableHeader>
                <TableBody>
                  {loading && balances.length === 0 ? (
                    <TableRow>
                      <TableCell colSpan={3} className="h-24 text-center text-muted-foreground">
                        {"加载中…"}
                      </TableCell>
                    </TableRow>
                  ) : balanceRows.length === 0 ? (
                    <TableRow>
                      <TableCell colSpan={3} className="h-24 text-center text-muted-foreground">
                        {"暂无余额记录"}
                      </TableCell>
                    </TableRow>
                  ) : (
                    balanceRows.map(({ item, delta }) => (
                      <TableRow key={item.id}>
                        <TableCell className="whitespace-nowrap text-muted-foreground">{dateTime(item.sampled_at)}</TableCell>
                        <TableCell className="text-right tabular-nums">{money(item.balance, { precise: true })}</TableCell>
                        <TableCell className={cn("text-right font-medium tabular-nums", deltaTone(delta))}>
                          {deltaText(delta)}
                        </TableCell>
                      </TableRow>
                    ))
                  )}
                </TableBody>
              </Table>
            </ScrollArea>
          </section>

          <section className="rounded-md border border-border">
            <div className="flex items-center justify-between border-b border-border px-3 py-2">
              <div>
                <h3 className="text-sm font-medium">{"成本采样"}</h3>
                <p className="text-[0.75rem] text-muted-foreground">{"同步任务读取的上游成本口径。"}</p>
              </div>
              <span className="text-[0.75rem] text-muted-foreground">{costs.length}{" 条"}</span>
            </div>
            <ScrollArea className="h-80">
              <Table className="text-xs">
                <TableHeader>
                  <TableRow>
                    <TableHead className="h-9">{"时间"}</TableHead>
                    <TableHead className="h-9 text-right">{"今日"}</TableHead>
                    <TableHead className="h-9 text-right">{"累计"}</TableHead>
                  </TableRow>
                </TableHeader>
                <TableBody>
                  {loading && costs.length === 0 ? (
                    <TableRow>
                      <TableCell colSpan={3} className="h-24 text-center text-muted-foreground">
                        {"加载中…"}
                      </TableCell>
                    </TableRow>
                  ) : costs.length === 0 ? (
                    <TableRow>
                      <TableCell colSpan={3} className="h-24 text-center text-muted-foreground">
                        {"暂无成本记录"}
                      </TableCell>
                    </TableRow>
                  ) : (
                    costs.map((item) => (
                      <TableRow key={item.id}>
                        <TableCell className="whitespace-nowrap text-muted-foreground">{dateTime(item.sampled_at)}</TableCell>
                        <TableCell className="text-right tabular-nums">{money(item.today_cost, { precise: true })}</TableCell>
                        <TableCell className="text-right tabular-nums">{money(item.total_cost, { precise: true })}</TableCell>
                      </TableRow>
                    ))
                  )}
                </TableBody>
              </Table>
            </ScrollArea>
          </section>
        </div>
      </DialogContent>
    </Dialog>
  )
}
