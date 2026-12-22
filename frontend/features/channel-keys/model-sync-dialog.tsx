import { useEffect, useRef, useState } from "react"
import { Check, Loader2, RefreshCw } from "lucide-react"
import { Button } from "@/components/ui/button"
import { Checkbox } from "@/components/ui/checkbox"
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from "@/components/ui/dialog"
import { SearchInput } from "@/components/ui/search-input"
import { apiFetch } from "@/lib/api"
import type { OHLaoModelSyncAccount, OHLaoModelSyncResult, OHLaoModelSyncSelection } from "@/lib/api-types"
import { cn } from "@/lib/utils"

const statusText = { pending: "待补入", updated: "已补入", failed: "失败", unchanged: "无新增", skipped: "已跳过" }
const key = (id: number, model: string) => `${id}:${model}`

export function ModelSyncDialog({ onClose, groupId, groupName }: { onClose: () => void; groupId?: number; groupName?: string }) {
  const [result, setResult] = useState<OHLaoModelSyncResult>()
  const [selected, setSelected] = useState(new Set<string>())
  const [query, setQuery] = useState("")
  const [review, setReview] = useState(false)
  const [error, setError] = useState("")
  const [busy, setBusy] = useState<"checking" | "applying" | null>("checking")
  const request = useRef<AbortController | null>(null)

  async function run(selections?: OHLaoModelSyncSelection[]) {
    if (request.current) return
    const ctrl = new AbortController()
    request.current = ctrl
    setBusy(selections ? "applying" : "checking")
    setError("")
    setReview(false)
    setQuery("")
    setSelected(new Set())
    setResult(undefined)
    try {
      const data = await apiFetch<OHLaoModelSyncResult>("/ohlao/key-hub/sync-models", {
        method: "POST", signal: ctrl.signal, timeoutMs: 120_000,
        body: JSON.stringify({ dry_run: !selections, selections, group_id: groupId }),
      })
      if (!Array.isArray(data?.items) || data.dry_run !== !selections) throw new Error("请检查 OPS 服务端版本")
      if (!ctrl.signal.aborted) setResult(data)
    } catch (e) {
      if (!ctrl.signal.aborted) setError(selections
        ? `写入结果未确认，请重新检查后再操作。${(e as Error).message}`
        : `检查失败：${(e as Error).message}`)
    } finally {
      if (request.current === ctrl) {
        request.current = null
        setBusy(null)
      }
    }
  }

  useEffect(() => {
    void run()
    return () => {
      request.current?.abort()
      request.current = null
    }
  }, [])

  const items = result?.items ?? []
  const selections: OHLaoModelSyncSelection[] = []
  const visible: OHLaoModelSyncAccount[] = []
  const term = query.trim().toLowerCase()
  for (const item of items) {
    const models = item.added_models ?? []
    const chosen = models.filter(m => selected.has(key(item.account_id, m)))
    if (chosen.length && item.version) selections.push({ account_id: item.account_id, version: item.version, models: chosen })
    const matchAccount = `${item.account_name} #${item.account_id} ${item.platform}`.toLowerCase().includes(term)
    const shown = review ? chosen : matchAccount ? models : models.filter(m => m.toLowerCase().includes(term))
    if (shown.length || (!review && matchAccount && item.status === "failed")) visible.push({ ...item, added_models: shown })
  }
  const selectable = result?.dry_run && result.can_apply && !review
  const batch = visible.filter(i => i.prev_count > 0 && i.status === "pending" && i.version)
  function toggle(rows: OHLaoModelSyncAccount[], checked: boolean) {
    setSelected(prev => {
      const next = new Set(prev)
      for (const row of rows) for (const m of row.added_models ?? []) {
        const id = key(row.account_id, m)
        if (checked) next.add(id)
        else next.delete(id)
      }
      return next
    })
  }

  return (
    <Dialog open onOpenChange={open => { if (!open && busy !== "applying") onClose() }}>
      <DialogContent showCloseButton={busy !== "applying"} className="flex max-h-[min(85dvh,48rem)] flex-col gap-3 sm:max-w-3xl">
        <DialogHeader className="pr-6 text-left">
          <DialogTitle>{review ? "确认补入模型" : result && !result.dry_run ? "同步结果" : "同步上游模型"}</DialogTitle>
          <DialogDescription>{groupId ? `只检查「${groupName || `#${groupId}`}」的空映射账号。` : "逐个检查在用的 Sub2API 密钥账号。"}只补入所选模型，不删除旧模型或改写别名。</DialogDescription>
        </DialogHeader>
        {busy && <div role="status" className="flex items-center justify-center gap-2 py-10 text-sm">
          <Loader2 className="size-4 animate-spin" />{busy === "checking" ? "正在读取各账号的上游模型…" : "正在复核上游并写入所选模型…"}
        </div>}
        {error && <p role="alert" className="break-words text-sm text-danger">{error}</p>}
        {result && <>
          <div role="status" className="text-sm tabular-nums">
            {review ? `将向 ${selections.length} 个账号补入 ${selected.size} 条映射` : result.dry_run
              ? `检查 ${result.checked} 个账号 · ${result.pending} 个有新增 · ${result.unchanged} 个无新增 · 跳过 ${result.skipped} 个`
              : `已更新 ${result.updated} 个账号 · 跳过 ${result.skipped} 个`}
            {!review && result.failed > 0 && <span className="text-danger"> · {result.failed} 个失败</span>}
          </div>
          {result.dry_run && !result.can_apply && <p className="text-xs text-warning">当前只读。写锁下需放行 model_mapping 才能手动补入。</p>}
          {result.dry_run && !review && result.pending > 0 && <div className="flex flex-wrap items-center gap-2">
            <SearchInput className="min-w-40 flex-1" ariaLabel="搜索模型或账号" placeholder="搜索模型或账号" value={query} onChange={setQuery} showShortcutHint={false} />
            {selectable && !groupId && <>
              <Button size="sm" variant="outline" disabled={!batch.length} onClick={() => toggle(batch, true)}>全选匹配项（不含空映射）</Button>
              <Button size="sm" variant="ghost" disabled={!selected.size} onClick={() => setSelected(new Set())}>清空选择</Button>
            </>}
          </div>}
          <div key={String(review)} className="min-h-0 space-y-2 overflow-y-auto overscroll-contain" aria-label="账号差异">
            {!visible.length && <p className="py-6 text-center text-sm text-muted-foreground">{term ? "没有匹配的账号或模型" : result.checked ? "没有需要补入的新模型" : "没有可同步的账号"}</p>}
            {visible.map(item => {
              const models = item.added_models ?? []
              const count = models.filter(m => selected.has(key(item.account_id, m))).length
              const editable = selectable && item.status === "pending" && !!item.version
              const name = `${item.account_name} #${item.account_id}`
              return <section key={item.account_id} className="space-y-2 rounded-[var(--ui-radius)] border p-3">
                <div className="flex flex-wrap items-center gap-2 text-sm">
                  {editable && <Checkbox aria-label={`全选 ${name}`} checked={count === models.length || (count > 0 && "indeterminate")} onCheckedChange={v => toggle([item], v === true)} />}
                  <strong className="min-w-0 break-all font-medium">{name}</strong>
                  <span className="text-xs text-muted-foreground">{item.platform}</span>
                  <span className="ml-auto text-xs tabular-nums">{statusText[item.status]}{models.length > 0 && ` ${models.length} 项`}</span>
                </div>
                {item.error && <p className="text-xs text-danger">{item.error}</p>}
                {item.status === "pending" && !item.prev_count && <p className="text-xs text-warning">当前映射为空。补入后可能只允许所选模型，限制其他模型调用。</p>}
                {!!models.length && <div className="flex flex-wrap gap-1.5">{models.map(model => {
                  const checked = selected.has(key(item.account_id, model))
                  return editable ? <button key={model} type="button" aria-pressed={checked} aria-label={`${name} ${model}`}
                    onClick={() => toggle([{ ...item, added_models: [model] }], !checked)}
                    className={cn("inline-flex max-w-full items-center gap-1 rounded-[var(--ui-radius)] border px-2 py-1.5 text-left font-mono text-xs hover:border-brand", checked && "border-brand bg-brand/10 text-brand")}>
                    {checked && <Check className="size-3 shrink-0" />}<span className="break-all">{model}</span>
                  </button> : <span key={model} className="break-all rounded bg-muted px-2 py-1 font-mono text-xs">{model}</span>
                })}</div>}
              </section>
            })}
          </div>
        </>}
        {!busy && <div className="flex flex-wrap items-center justify-end gap-2 border-t pt-3">
          {selectable && <span className="mr-auto text-xs text-muted-foreground">已选 {selections.length} 个账号 · {selected.size} 项</span>}
          {review ? <>
            <Button size="sm" variant="outline" onClick={() => setReview(false)}>返回调整</Button>
            <Button size="sm" onClick={() => void run(selections)}>确认补入 {selected.size} 项</Button>
          </> : <>
            <Button size="sm" variant="outline" onClick={() => void run()}><RefreshCw className="size-3.5" />重新检查</Button>
            {selectable && result.pending > 0 ? <Button size="sm" disabled={!selections.length} onClick={() => setReview(true)}>核对所选</Button>
              : <Button size="sm" onClick={onClose}>完成</Button>}
          </>}
        </div>}
      </DialogContent>
    </Dialog>
  )
}
