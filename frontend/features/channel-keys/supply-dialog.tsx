import { useEffect, useRef, useState } from "react"
import { toast } from "sonner"
import { Button } from "@/components/ui/button"
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle, DialogTrigger } from "@/components/ui/dialog"
import { Input } from "@/components/ui/input"
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select"
import { Skeleton } from "@/components/ui/skeleton"
import { apiFetch, type ApiError } from "@/lib/api"
import { relativeTime } from "@/lib/format"
import type { OHLaoGroupEconomicsRow } from "@/lib/api-types"
import { cn } from "@/lib/utils"

const states = { bound: "已绑定", reuse: "可复用账号", link_key: "已有 Key 待关联", new_key: "需新建 Key", catalog: "仅目录可见", unknown: "无法确认" }
interface Offer {
  source: string
  revision: string
  channel_id: number
  channel: string
  host: string
  upstream: string
  account_id?: number
  key_id?: number
  needs_quota?: boolean
  independent: boolean
  covered: string[] | null
  missing: string[] | null
  billing: string[] | null
  cost: number
  status: keyof typeof states
  schedulable?: boolean
  account_status?: string
  samples: number
  success?: number
  p95?: number
  last_request_at?: string
  telemetry_known?: boolean
  block?: string
  pool?: { state: string; history: string; account_id: number }
}
type Verification = { origin: string; channel_id: number }
type Challenge = { target: Verification; source: string; action: "enroll" | "promote" }
type Preview = { offers: Offer[]; removed: string[]; total: number }
type Props = {
  row: OHLaoGroupEconomicsRow
  newAPIBase?: string
  readOnly?: boolean
  canSaveContract?: boolean
  readOnlyReason?: string
  onConfigureAccess?: () => void
  refresh: () => Promise<void>
  autoOpen?: boolean
  initialSearch?: string
  hintCount?: number
  onAutoOpened?: () => void
}
const pct = (n?: number) => n == null ? "待核" : `${n.toFixed(1)}%`
const rate = (n?: number) => n == null ? "待核" : `${n.toFixed(4)}×`

function boundBadgeText(o: Offer, object: string): string {
  if (o.status !== "bound") {
    return o.status === "reuse" ? `可复用${object}` : states[o.status]
  }
  if (o.account_status && o.account_status !== "active") return `已绑定 · 未启用(${o.account_status})`
  if (o.schedulable === false) return o.pool?.state === "ready" ? "已绑定 · 冷备" : "已绑定 · 调度关闭"
  if (o.schedulable === true) return "已绑定 · 可调度"
  return states.bound
}

export function SupplyDialog(props: Props) {
  const [open, setOpen] = useState(false)
  useEffect(() => {
    if (props.autoOpen) {
      setOpen(true)
      props.onAutoOpened?.()
    }
  }, [props.autoOpen, props.onAutoOpened])
  return (
    <Dialog open={open} onOpenChange={setOpen}>
      <DialogTrigger asChild>
        <Button variant="outline" size="sm" className="mb-1 gap-1.5">
          <span>准入与货源</span>
          {(props.hintCount ?? 0) > 0 ? (
            <span className="ops-badge-radius border border-[var(--ops-status-success-border)] bg-[var(--ops-status-success-bg)] px-1.5 py-0.5 text-[0.7rem] font-semibold text-[var(--ops-status-success-fg)] tabular-nums">
              新机会 {props.hintCount}
            </span>
          ) : null}
        </Button>
      </DialogTrigger>
      {open && <SupplyDetails key={`${props.newAPIBase}:${props.row.group_id}`} {...props} />}
    </Dialog>
  )
}

function SupplyDetails({ row, refresh, newAPIBase, readOnly, canSaveContract, readOnlyReason, onConfigureAccess, initialSearch }: Props) {
  const base = newAPIBase || "/ohlao/autopilot/supply"
  const object = newAPIBase ? "渠道" : "账号"
  const allowSaveContract = canSaveContract ?? (newAPIBase ? true : !readOnly)
  const [quota, setQuota] = useState("")
  const { pricing, coverage } = row
  const [mode, setMode] = useState<string>(pricing?.mode ?? "minimum")
  const initialManual = pricing?.manual_rate
    ? String(pricing.manual_rate)
    : newAPIBase && row.sell_rate > 0
      ? String(row.sell_rate)
      : ""
  const [manual, setManual] = useState(initialManual)
  const [required, setRequired] = useState(coverage?.source === "contract" ? coverage.models?.join(", ") ?? "" : "")
  const [offers, setOffers] = useState<Offer[] | null>(null)
  const [busy, setBusy] = useState(false)
  const [scanning, setScanning] = useState(false)
  const [message, setMessage] = useState("")
  const [challenge, setChallenge] = useState<Challenge | null>(null)
  const [selected, setSelected] = useState("")
  const [cap, setCap] = useState("")
  const [search, setSearch] = useState(initialSearch ?? "")
  const [limit, setLimit] = useState(20)
  const autoScannedRef = useRef(false)
  const group_id = row.group_id
  async function run(work: () => Promise<unknown>) {
    setChallenge(null)
    setBusy(true)
    setMessage("")
    try { await work() } catch (e) { setMessage((e as Error).message || "操作未确认，请重新扫描") } finally { setBusy(false) }
  }
  async function save() {
    const required_models = required.split(/[,，\n]/).map(m => m.trim()).filter(Boolean)
    await apiFetch(newAPIBase ? `${base}/contract` : `/ohlao/autopilot/contracts/${group_id}`, { method: newAPIBase ? "POST" : "PUT", body: JSON.stringify({
      group_id, group_name: row.group_name, platform: row.platform, price_mode: mode, manual_sell_rate: Number(manual), required_models,
    }) })
    setOffers(null)
    setSelected("")
    await refresh()
    toast.success("已保存准入规则")
  }
  async function scan(delta: boolean) {
    setScanning(true)
    try {
      const previous = delta ? offers ?? [] : []
      const known = Object.fromEntries(previous.map(o => [o.source, o.revision]))
      const data = await apiFetch<Preview>(`${base}/preview`, { method: "POST", body: JSON.stringify({ group_id, group_name: row.group_name, known }) })
      const nextOffers = Array.isArray(data?.offers) ? data.offers : []
      const nextRemoved = Array.isArray(data?.removed) ? data.removed : []
      const removed = new Set([...nextRemoved, ...nextOffers.map(o => o.source)])
      const next = [...nextOffers, ...previous.filter(o => !removed.has(o.source))]
      setOffers(next)
      setSelected("")
      setMessage(`共 ${data?.total ?? next.length} 条，本次更新 ${nextOffers.length} 条，移除 ${nextRemoved.length} 条`)
      return next
    } catch (e) {
      setMessage((e as Error).message || "货源扫描未完成，请重试")
      return offers ?? []
    } finally {
      setScanning(false)
    }
  }
  async function apply(o: Offer, action: "withdraw" | "enroll" | "promote", verification?: Verification & { code: string }) {
    try {
      await apiFetch(`${base}/${action}`, { method: "POST", redirect: "error", body: JSON.stringify({
        group_id, group_name: row.group_name, traffic: action === "promote", key_quota: Number(quota), source: o.source, channel_id: o.channel_id, revision: o.revision, max_cost: Number(cap),
        create_key: o.status === "new_key", create_account: o.status === "link_key" || o.status === "new_key", verification,
      }) })
    } catch (e) {
      const error = e as ApiError
      const target = (error.body as { verification?: Verification })?.verification
      if (!newAPIBase || action === "withdraw" || error.status !== 409 || !target || verification) throw e
      // Enrolling can leave a new review record. Reconcile before confirming the same disabled channel.
      if (action === "enroll") {
        const current = (await scan(true)).find(item => item.source === o.source)
        if (current?.account_id !== target.channel_id || current.pool?.state !== "review" || current.block || current.cost > Number(cap)) {
          throw new Error("渠道或报价已变化，请重新核对货源")
        }
      } else if (o.pool?.account_id !== target.channel_id) throw new Error("备用渠道已变化，请重新扫描")
      setChallenge({ target, source: o.source, action })
      setSelected(o.source)
      setMessage("")
      return
    }
    toast.success(action === "withdraw" ? `已撤回备用标记，保留原${object}和 Key` : action === "promote" ? "已核实渠道启用" : "已入备用池，未放量")
    setSelected("")
    await scan(true)
    if (action === "promote") await refresh()
  }
  useEffect(() => {
    if (!autoScannedRef.current) {
      autoScannedRef.current = true
      void scan(false)
    }
  }, [])

  const requiredModelList = required.split(/[,，\n]/).map(m => m.trim()).filter(Boolean)
  const requiredModelSet = new Set(requiredModelList.map(m => m.toLowerCase()))
  function toggleRequiredModel(model: string) {
    const key = model.toLowerCase()
    const next = requiredModelSet.has(key)
      ? requiredModelList.filter(m => m.toLowerCase() !== key)
      : [...requiredModelList, model]
    setRequired(next.join(", "))
  }
  const visible = offers?.filter(o => `${o.channel} ${o.host} ${o.upstream} ${boundBadgeText(o, object)} ${o.block ?? ""} ${o.covered?.join(" ")}`.toLowerCase().includes(search.trim().toLowerCase())) ?? []
  return (
    <DialogContent className="max-h-[88vh] overflow-y-auto overscroll-contain sm:max-w-3xl">
      <DialogHeader>
        <DialogTitle>{row.group_name} · 准入与货源</DialogTitle>
        <DialogDescription>按模型核对独立上游。专属价低于毛利线的线路需人工复核。</DialogDescription>
      </DialogHeader>
      <section className="space-y-3 rounded-lg border p-3 text-sm">
        {newAPIBase ? (
          <p>
            {row.sell_rate > 0 ? <>NewAPI 组默认倍率 <strong className="tabular-nums">{rate(row.sell_rate)}</strong> · </> : null}
            最低净售价应包含所有客户折扣。毛利底线 {pct(row.min_margin_pct)}，新建渠道默认为停用状态。
          </p>
        ) : <div className="flex flex-wrap gap-x-6 gap-y-1 tabular-nums">
          <span>默认 {rate(row.sell_rate)} · {pct(row.worst_net_margin_pct)}</span>
          <span>保守 {pricing?.reason ? "待核" : rate(pricing?.conservative_rate)} · {pct(row.conservative_margin_pct)}</span>
          <span>生效专属价 {pricing?.active_overrides ?? "—"} / {pricing?.configured ?? "—"}</span>
        </div>}
        {pricing?.reason && <p className="text-warning">{pricing.reason}</p>}
        {!newAPIBase && <p className="text-xs text-muted-foreground">近 7 日钱包成交倍率 · {pricing?.samples ? `${pricing.samples} 笔，P10 ${rate(pricing.p10)} / P50 ${rate(pricing.p50)} / P90 ${rate(pricing.p90)}` : pricing?.history_read ? "暂无样本" : "数据待核"}</p>}
        <div className="flex flex-wrap items-end gap-2">
          {!newAPIBase && (
            <div className="grid gap-1 text-xs">
              <span>售价依据</span>
              <Select value={mode} onValueChange={setMode} disabled={!allowSaveContract || busy}>
                <SelectTrigger className="h-9 w-36 text-xs" aria-label="售价依据">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="minimum">有效用户最低价</SelectItem>
                  <SelectItem value="default">组默认价</SelectItem>
                  <SelectItem value="manual">手工保底价</SelectItem>
                </SelectContent>
              </Select>
            </div>
          )}
          {mode === "manual" && (
            <label className="grid w-28 gap-1 text-xs">
              保底倍率
              <Input
                type="number"
                min="0"
                step="any"
                value={manual}
                placeholder={row.sell_rate > 0 ? String(row.sell_rate) : "如 1.0"}
                onChange={e => setManual(e.target.value)}
              />
            </label>
          )}
          <label className="grid min-w-40 flex-1 gap-1 text-xs">必需模型（逗号分隔）<Input value={required} onChange={e => setRequired(e.target.value)} placeholder={newAPIBase ? "留空按在用渠道模型" : "留空按近 7 日请求"} /></label>
          <Button disabled={!allowSaveContract || busy || (mode === "manual" && !(Number(manual) > 0))} onClick={() => void run(save)}>保存规则</Button>
        </div>
        {readOnly ? (
          <div className="flex flex-wrap items-center justify-between gap-2 rounded-md border border-warning/35 bg-warning/10 px-3 py-2 text-xs text-warning">
            <span>
              {readOnlyReason || `当前实例为只读模式：可正常保存本地准入规则与扫描存量货源；远端${object}入池与放量需补充管理员写权限。`}
            </span>
            {onConfigureAccess ? (
              <Button type="button" size="sm" variant="outline" className="h-7 shrink-0 border-warning/40 bg-background/80 px-2.5 text-xs text-foreground" onClick={onConfigureAccess}>
                补充 Admin API
              </Button>
            ) : null}
          </div>
        ) : null}
        <div className="flex flex-wrap gap-1.5 text-xs">
          {coverage?.pending && <span className="text-warning">覆盖待核</span>}
          {coverage?.models?.map(m => {
            const picked = requiredModelSet.has(m.toLowerCase())
            const isMissing = coverage.missing?.includes(m)
            return (
              <button
                key={m}
                type="button"
                disabled={!allowSaveContract || busy}
                onClick={() => toggleRequiredModel(m)}
                title={picked ? "点击移出必需模型" : "点击加入必需模型"}
                className={cn(
                  "inline-flex cursor-pointer items-center gap-1 ops-radius border px-2 py-0.5 ops-text-2xs transition-colors",
                  picked
                    ? "border-brand bg-brand/12 font-medium text-brand"
                    : isMissing
                      ? "border-warning/40 bg-warning/8 text-warning hover:border-warning"
                      : "border-border/80 bg-muted/25 text-muted-foreground hover:border-[var(--ops-state-hover-border)] hover:text-foreground",
                )}
              >
                <span>{m}</span>
                <span className="opacity-75">· {coverage.providers[m]}/{row.min_unique_providers} 家</span>
              </button>
            )
          })}
        </div>
        {[...row.standby_candidates ?? [], ...row.review_candidates ?? []].map(c => <p key={`${c.channel_id}-${c.upstream_key_id}`} className="text-xs">{c.channel_name} · {c.upstream_group}　默认 {pct(c.default_margin_pct)} / 保守 {pct(c.conservative_margin_pct)}　{c.review || "可候选"}</p>)}
      </section>
      <div className="flex flex-wrap items-center gap-2">
        <h3 className="mr-auto text-sm font-semibold">存量货源</h3>
        <Button size="sm" variant="outline" disabled={busy || scanning} onClick={() => void scan(false)}>{scanning ? "扫描中…" : "全量扫描"}</Button>
        <Button size="sm" variant="outline" disabled={busy || scanning || !offers} onClick={() => void scan(true)}>增量更新</Button>
      </div>
      <p className="text-xs text-muted-foreground">扫描仅读取目录和近 24 小时{object}统计，不发付费探测。入池仅授权所选供应商和销售组，正式放量需另行审批。</p>
      {message && <p role="status" className="text-sm">{message}</p>}
      {(busy || scanning) && !offers ? (
        <div className="space-y-2" aria-busy="true">
          <Skeleton className="h-24 rounded-lg" />
          <Skeleton className="h-24 rounded-lg" />
        </div>
      ) : null}
      {offers && <Input aria-label="筛选货源" placeholder="搜索渠道、上游组、模型或状态" value={search} onChange={e => { setSearch(e.target.value); setLimit(20) }} />}
      {offers && visible.length === 0 ? (
        <div className="rounded-lg border border-dashed border-border px-4 py-6 text-center text-xs text-muted-foreground">
          {search.trim() ? `未找到匹配「${search.trim()}」的货源` : "暂无符合条件的候选货源，可调整必需模型后重新扫描。"}
          {search.trim() ? (
            <div className="mt-2">
              <Button type="button" size="sm" variant="outline" onClick={() => setSearch("")}>清空搜索</Button>
            </div>
          ) : null}
        </div>
      ) : null}
      {visible.slice(0, limit).map(o => {
        const withdraw = o.pool?.state === "ready"
        const capTooLow = !(Number(cap) >= o.cost)
        const quotaMissing = Boolean(o.needs_quota && !(Number(quota) > 0))
        return <section className="space-y-2 rounded-lg border p-3 text-xs break-words" key={o.source}>
          <div className="flex flex-wrap items-center gap-2"><strong className="mr-auto text-sm">{o.channel} · {o.upstream}</strong><span>{boundBadgeText(o, object)} {o.key_id && `#${o.key_id}`}</span><strong>{o.cost > 0 ? rate(o.cost) : "成本待核"}</strong></div>
          <p>{o.host || "来源待核"} · {o.independent ? "独立来源" : "已有来源"} · {o.billing?.join(" / ") || "计费待核"} · {o.samples > 0 ? `近 24h ${o.samples} 笔，成功率 ${pct(o.success)}，首字 P95 ${o.p95 == null ? "—" : `${Math.round(o.p95)} ms`}${o.last_request_at ? `（最近 ${relativeTime(o.last_request_at)}）` : ""}` : o.telemetry_known ? "近 24h 无请求" : "近期统计未知"}</p>
          <p>覆盖 {o.covered?.join("、") || "—"}　缺失 {o.missing?.join("、") || "—"}</p>
          {o.block && <p className="text-warning">{o.block}</p>}
          {o.pool && <details><summary className="cursor-pointer">{withdraw ? `备用池 · ${object} #${o.pool.account_id}` : o.pool.state === "withdrawn" ? "已撤回" : o.pool.state === "serving" ? "已放量" : "待核实"} · 操作记录</summary><p className="mt-2 whitespace-pre-wrap">{o.pool.history}</p></details>}
          {challenge?.source === o.source && !readOnly ? (
            <ChannelVerification challenge={challenge} onCancel={() => { setChallenge(null); setSelected("") }}
              onVerify={code => void run(() => apply(o, challenge.action, { ...challenge.target, code }))} />
          ) : (<>
            {newAPIBase && !readOnly && withdraw && !o.block && o.status === "reuse" && (
              selected === o.source ? <Button size="sm" disabled={busy} onClick={() => void run(() => apply(o, "promote"))}>确认启用渠道 #{o.pool?.account_id} 并放量</Button>
                : <Button size="sm" disabled={busy} onClick={() => { setChallenge(null); setSelected(o.source) }}>审批放量</Button>
            )}
            {readOnly || o.pool?.state === "serving" || o.pool?.state === "promoting" ? null : withdraw ? <Button variant="outline" size="sm" disabled={busy} onClick={() => void run(() => apply(o, "withdraw"))}>撤回备用标记</Button> : !o.block && o.pool?.state !== "withdrawn" && (selected !== o.source ?
              <Button variant="outline" size="sm" disabled={busy} onClick={() => { setChallenge(null); setSelected(o.source); setCap(o.cost > 0 ? (Math.ceil(o.cost * 10000) / 10000).toFixed(4) : ""); setQuota("") }}>{o.pool ? "核实结果" : "授权入池"}</Button> :
              <div className="space-y-1.5">
                <div className="flex flex-wrap items-center gap-2"><span>{o.pool ? "仅核实，不重复创建" : o.status === "new_key" ? `新建 Key 和备用${object}` : o.status === "link_key" ? `复用 Key 并建备用${object}` : `复用${object} #${o.account_id}`}</span>
                  {o.needs_quota && <Input className="w-36" type="number" min="0" step="any" aria-label="新 Key 额度（美元）" placeholder="新 Key 额度（美元）" value={quota} onChange={e => setQuota(e.target.value)} />}
                  <Input className="w-32" type="number" step="any" aria-label="折后成本上限" placeholder={o.cost > 0 ? `≥ ${o.cost.toFixed(4)}` : "折后成本上限"} value={cap} onChange={e => setCap(e.target.value)} />
                  <Button size="sm" disabled={busy || quotaMissing || capTooLow} onClick={() => void run(() => apply(o, "enroll"))}>确认入池</Button>
                </div>
                {(quotaMissing || capTooLow) ? (
                  <p className="text-[0.7rem] text-warning">
                    {quotaMissing ? "请先填写大于 0 的新 Key 美元额度；" : ""}
                    {capTooLow ? `折后成本上限需 ≥ 当前报价 ${o.cost.toFixed(4)}× 才可确认入池。` : ""}
                  </p>
                ) : null}
              </div>)}
          </>)}
        </section>
      })}
      {visible.length > limit && <Button variant="outline" onClick={() => setLimit(limit + 20)}>显示更多</Button>}
    </DialogContent>
  )
}

function ChannelVerification({ challenge, onCancel, onVerify }: {
  challenge: Challenge
  onCancel: () => void
  onVerify: (code: string) => void
}) {
  const [code, setCode] = useState("")
  const { origin, channel_id } = challenge.target
  return (
    <div className="space-y-2 rounded-md bg-muted/50 p-3">
      <p>请核对 NewAPI 主站 {origin} 和渠道 #{channel_id}，再输入该站验证器的 6 位动态码。</p>
      <div className="flex flex-wrap items-center gap-2">
        <Input className="w-36" aria-label="NewAPI 动态码" placeholder="6 位动态码" autoComplete="one-time-code"
          inputMode="numeric" maxLength={6} value={code} onChange={e => setCode(e.target.value.replace(/[^0-9]/g, ""))} />
        <Button size="sm" disabled={code.length !== 6} onClick={() => onVerify(code)}>
          {challenge.action === "promote" ? "验证并放量" : "验证并入备用池"}
        </Button>
        <Button size="sm" variant="outline" onClick={onCancel}>取消验证</Button>
      </div>
    </div>
  )
}
