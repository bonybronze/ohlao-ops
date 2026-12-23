import { useEffect, useRef, useState } from "react"
import { Loader2, RefreshCw, Undo2 } from "lucide-react"
import { toast } from "sonner"
import { Button } from "@/components/ui/button"
import { Checkbox } from "@/components/ui/checkbox"
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from "@/components/ui/dialog"
import { SearchInput } from "@/components/ui/search-input"
import { apiFetch } from "@/lib/api"
import type { OHLaoKeyHubItem, OHLaoModelSyncResult, OHLaoModelSyncSelection } from "@/lib/api-types"
import { cn } from "@/lib/utils"
import { ModelEditor } from "./model-editor"
import { changesFor, fillModels, original, type Account, type Draft } from "./model-sync"

const label = (a: Account) => `${a.account_name} #${a.account_id}`

type Props = { onClose: () => void; groupId?: number; groupName?: string; keyItem?: OHLaoKeyHubItem }

export function ModelSyncDialog({ onClose, groupId, groupName, keyItem }: Props) {
  const path = keyItem ? `/ohlao/key-hub/keys/${keyItem.channel_id}/${keyItem.upstream_key_id}/models` : "/ohlao/key-hub/sync-models"
  const [result, setResult] = useState<OHLaoModelSyncResult>()
  const [selected, setSelected] = useState(new Set<number>())
  const [drafts, setDrafts] = useState(new Map<number, Draft>())
  const [query, setQuery] = useState("")
  const [error, setError] = useState("")
  const [busy, setBusy] = useState<"checking" | "discovering" | "applying" | null>("checking")
  const request = useRef<AbortController | null>(null)

  async function run(selections?: OHLaoModelSyncSelection[], discover = false) {
    if (request.current) return
    const ctrl = new AbortController()
    request.current = ctrl
    setBusy(selections ? "applying" : discover ? "discovering" : "checking")
    setError("")
    if (!discover) {
      setQuery("")
      setSelected(new Set())
      setDrafts(new Map())
      setResult(undefined)
    }
    try {
      const data = await apiFetch<OHLaoModelSyncResult>(path, {
        method: "POST", signal: ctrl.signal, timeoutMs: 120_000,
        body: JSON.stringify({ dry_run: !selections, selections, group_id: groupId, fetch_upstream: discover || undefined }),
      })
      if (ctrl.signal.aborted) return
      if (!Array.isArray(data?.items) || data.dry_run !== !selections) throw new Error("请检查 OPS 服务端版本")
      if (keyItem && data.dry_run) {
        const ids = keyItem.linked_account_ids
        if (!ids?.length || data.items.length !== ids.length || data.items.some(a => !ids.includes(a.account_id))) {
          throw new Error("密钥绑定已变化，请刷新密钥池")
        }
        if (discover) {
          const next = new Map(drafts)
          let added = 0
          for (const { account, draft } of rows) {
            const fresh = data.items.find(a => a.account_id === account.account_id)
            if (!fresh || fresh.version !== account.version) throw new Error("模型配置已变化，请重新打开密钥")
            if (fresh.error) throw new Error(fresh.error)
            const copy = new Map(draft)
            const removedByUser = new Set(
              Object.keys(account.current_mapping ?? {}).filter(name => !draft.has(name)),
            )
            const candidates = ((data.can_edit ? fresh.upstream_models : fresh.added_models) ?? []).filter(
              name => !removedByUser.has(name),
            )
            fillModels(copy, fresh, candidates, true)
            added += copy.size - draft.size
            next.set(account.account_id, copy)
          }
          setDrafts(next)
          if (!added) toast.info("没有可补入的上游模型")
        }
      } else if (keyItem && selections && !data.failed && data.updated === selections.length) {
        toast.success("模型设置已保存")
        onClose()
        return
      } else if (!keyItem) {
        const first = data.items.find(a => a.status === "pending" && a.version) ?? data.items.find(a => a.version)
        if (data.dry_run && first) setSelected(new Set([first.account_id]))
      }
      setResult(data)
    } catch (e) {
      if (!ctrl.signal.aborted) {
        const status = (e as { status?: number })?.status
        const msg = (e as Error).message
        if (selections) {
          const deterministicReject = status === 400 || status === 403 || status === 409
          setError(deterministicReject ? `保存被拒绝：${msg}` : `写入结果未确认，请重新检查后再操作。${msg}`)
        } else {
          setError(`${discover ? "同步失败" : "读取失败"}：${msg}`)
        }
      }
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

  const accounts = (result?.items ?? []).filter(a => a.status !== "skipped")
  const term = query.trim().toLowerCase()
  const visible = accounts.filter(a => !term || [label(a), a.platform, ...(a.upstream_models ?? []), ...Object.entries(a.current_mapping ?? {}).flat()]
    .some(value => value?.toLowerCase().includes(term)))
  const batch = visible.filter(a => a.version && a.prev_count > 0 && a.status !== "failed")
  const rows = accounts.filter(a => (keyItem || selected.has(a.account_id)) && a.version).map(account => ({ account, draft: drafts.get(account.account_id) ?? original(account) }))
  const pending = rows.map(changesFor).filter(p => p.changes.length > 0)
  const count = pending.reduce((n, p) => n + p.changes.length, 0)
  function update(change: (draft: Draft, account: Account) => void) {
    const next = new Map(drafts)
    for (const { draft, account } of rows) {
      const copy = new Map(draft)
      change(copy, account)
      next.set(account.account_id, copy)
    }
    setDrafts(next)
  }

  return (
    <Dialog open onOpenChange={open => { if (!open && busy !== "applying") onClose() }}>
      <DialogContent showCloseButton={busy !== "applying"} className={cn("flex max-h-[min(94dvh,50rem)] flex-col gap-3", keyItem ? "sm:max-w-2xl" : "sm:max-w-4xl")}>
        <DialogHeader className="pr-6 text-left">
          <DialogTitle>{result && !result.dry_run ? "同步结果" : keyItem ? "编辑模型" : "同步上游模型"}</DialogTitle>
          {keyItem ? <DialogDescription className="flex flex-wrap items-baseline gap-x-2 [overflow-wrap:anywhere]">
            <span>{keyItem.key_name || `#${keyItem.upstream_key_id}`}</span>
            <span className="font-mono text-xs">{keyItem.key_masked}</span>
            <span>{keyItem.channel_name}</span>
          </DialogDescription>
            : <DialogDescription>{groupId ? `「${groupName || `#${groupId}`}」的空映射账号` : "Sub2API 在用密钥账号"}{result?.dry_run && ` · ${result.checked} 个账号，${result.pending} 个有新增${result.failed ? `，${result.failed} 个检查失败` : ""}`}</DialogDescription>}
        </DialogHeader>
        {busy && busy !== "discovering" && <div role="status" className="flex items-center justify-center gap-2 py-10 text-sm">
          <Loader2 className="size-4 animate-spin" />{busy === "applying" ? "正在保存模型设置…" : keyItem ? "正在读取模型设置…" : "正在读取各账号的上游模型…"}
        </div>}
        {error && <p role="alert" className="break-words text-sm text-danger">{error}</p>}
        {result && (result.dry_run ? <>
          {!result.can_apply ? <p className="text-xs text-warning">当前只读，无法修改模型设置。</p> : !result.can_edit && <p className="text-xs text-warning">当前只允许补入上游新增模型。</p>}
          <div className={cn("min-h-0 overflow-y-auto overscroll-contain", !keyItem && "grid gap-4 md:grid-cols-[14rem_minmax(0,1fr)]")}>
            {!keyItem && <div className="min-w-0 space-y-2 md:border-r md:pr-3">
              <SearchInput ariaLabel="搜索模型或账号" placeholder="搜索模型或账号" value={query} onChange={setQuery} showShortcutHint={false} />
              <div className="flex items-center justify-between gap-2 text-xs">
                <span>已选 {rows.length} 个账号</span>
                {!groupId && <button type="button" className="cursor-pointer text-brand disabled:text-muted-foreground" disabled={!batch.length}
                  title="选中匹配的正常账号，不含空映射" onClick={() => setSelected(new Set(batch.map(a => a.account_id)))}>全选匹配项</button>}
                <button type="button" className="cursor-pointer text-muted-foreground" onClick={() => setSelected(new Set())}>取消选择</button>
              </div>
              <div className="max-h-32 space-y-1 overflow-y-auto overscroll-contain md:max-h-[min(48dvh,27rem)]">
                {!visible.length && <p className="py-3 text-center text-xs text-muted-foreground">{term ? "没有匹配的账号或模型" : "没有可同步的账号"}</p>}
                {visible.map(a => <div key={a.account_id} className={cn("flex items-center gap-2 rounded-md p-2", selected.has(a.account_id) && "bg-brand/10")}>
                  <Checkbox aria-label={`选择 ${label(a)}`} disabled={!a.version} checked={selected.has(a.account_id)} onCheckedChange={v => {
                    const next = new Set(selected)
                    if (v) next.add(a.account_id)
                    else next.delete(a.account_id)
                    setSelected(next)
                  }} />
                  <button type="button" className="min-w-0 flex-1 cursor-pointer space-y-0.5 text-left" disabled={!a.version} aria-label={label(a)} onClick={() => setSelected(new Set([a.account_id]))}>
                    <span className="block truncate text-sm font-medium" title={label(a)}>{label(a)}</span>
                    <span className="block text-xs text-muted-foreground">{a.platform} · {a.prev_count} 条{a.added_models?.length ? ` · 可新增 ${a.added_models.length}` : ""}</span>
                    {a.error && <span className="block break-words text-xs text-danger">{a.error}</span>}
                  </button>
                </div>)}
              </div>
            </div>}
            <fieldset className="min-w-0 space-y-3" disabled={busy === "discovering"}>
              {keyItem && rows.length > 0 && rows.length < result.items.length && <p className="text-xs text-warning">仅编辑这条密钥下的 {rows.length} 个可用账号，其他账号已跳过。</p>}
              {!rows.length ? <p className="py-10 text-center text-sm text-muted-foreground">{keyItem ? accounts[0]?.error || "这条密钥暂无可编辑的在用账号" : "请选择要编辑的账号"}</p> : <>
                {rows.length > 1 && <p className="break-words text-xs text-muted-foreground">批量编辑 {rows.length} 个账号，括号内为已配置的账号数。同步按各账号分别补入。</p>}
                <ModelEditor key={rows.map(r => r.account.account_id).join(",")} rows={rows} canEdit={!!result.can_edit && result.can_apply} canApply={result.can_apply} update={update}
                  onDiscover={keyItem ? () => void run(undefined, true) : undefined} discovering={busy === "discovering"} />
                {rows.some(r => r.account.error) && <p className="text-xs text-warning">检查失败的账号无法同步上游列表。</p>}
                {count > 0 && (!keyItem || rows.length > 1) && <details className="border-t pt-2 text-xs">
                  <summary className="cursor-pointer py-1 text-muted-foreground">查看变更 · {pending.length} 个账号 · {count} 项</summary>
                  {pending.map(({ account, changes, count: total }) => <section key={account.account_id} className="space-y-1 break-all py-2">
                    <strong className="font-medium">{label(account)}（{account.prev_count} → {total} 条）</strong>
                    {changes.map(({ source, before, after }) => <div key={source} className="flex items-center gap-2">
                      <span className={cn("shrink-0", after === undefined ? "text-danger" : "text-brand")}>{after === undefined ? "删除" : before === undefined ? "新增" : "修改"}</span>
                      <span>{source}{before !== undefined && before !== source && `：${before}`}{after !== undefined && after !== source && ` → ${after}`}</span>
                    </div>)}
                  </section>)}
                </details>}
              </>}
            </fieldset>
          </div>
        </> : <div className="min-h-0 space-y-2 overflow-y-auto text-sm">
          <p role="status">已更新 {result.updated} 个账号 · {result.failed} 个失败</p>
          {accounts.map(a => <div key={a.account_id} className="flex flex-wrap justify-between gap-2 break-all rounded-md bg-muted p-2">
            <span>{label(a)}</span>{a.error ? <span className="text-danger">{a.error}</span> : <span>{a.prev_count} → {a.next_count} 条</span>}
          </div>)}
        </div>)}
        {keyItem && result?.dry_run ? <div className="flex justify-end gap-2 border-t pt-3">
          <Button variant="outline" onClick={onClose}>{result.can_apply && rows.length ? "取消" : "关闭"}</Button>
          {result.can_apply && rows.length > 0 && <Button disabled={!count || !!busy} onClick={() => void run(pending.map(p => p.selection))}>保存</Button>}
        </div> : !busy && <div className="flex flex-wrap items-center justify-end gap-2 border-t pt-3">
          {count > 0 && <Button size="sm" variant="ghost" className="mr-auto" onClick={() => {
            const next = new Map(drafts)
            for (const id of selected) next.delete(id)
            setDrafts(next)
          }}><Undo2 />撤销修改</Button>}
          <Button size="sm" variant="outline" onClick={() => void run()}><RefreshCw className="size-3.5" />重新检查</Button>
          {result?.dry_run && result.can_apply ? <Button size="sm" disabled={!count} onClick={() => void run(pending.map(p => p.selection))}>保存{count ? `（${pending.length} 个账号）` : ""}</Button>
            : <Button size="sm" onClick={onClose}>完成</Button>}
        </div>}
      </DialogContent>
    </Dialog>
  )
}
