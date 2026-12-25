import { useId, useState } from "react"
import { ArrowRight, Check, ChevronDown, CircleCheck, Pencil, Shuffle, X } from "lucide-react"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { SearchInput } from "@/components/ui/search-input"
import { cn } from "@/lib/utils"
import { fillModels, modelOptions, summarize, type Account, type Draft, type Row } from "./model-sync"
import { platformModels } from "./platform-models"

type Props = {
  rows: Row[]
  canEdit: boolean
  canApply: boolean
  onDiscover?: () => void
  discovering?: boolean
  update: (change: (draft: Draft, account: Account) => void) => void
}

export function ModelEditor({ rows, canEdit, canApply, update, onDiscover, discovering }: Props) {
  const { whitelist, aliases } = summarize(rows)
  const [mapping, setMapping] = useState(!whitelist.size && aliases.length > 0)
  const [expanded, setExpanded] = useState(false)
  const [query, setQuery] = useState("")
  const [custom, setCustom] = useState("")
  const [source, setSource] = useState("")
  const [target, setTarget] = useState("")
  const [editing, setEditing] = useState<{ source: string; target: string }>()
  const [message, setMessage] = useState("")
  const customInputId = useId()
  const targetListId = useId()
  const aliasSourceSet = new Set(aliases.map(m => m.source))
  const options = new Set(rows.flatMap(({ account }) => modelOptions(account, canEdit)))
  const matches = [...options].filter(name => name.toLowerCase().includes(query.trim().toLowerCase()) && !name.includes("*"))
  const accounts = rows.length
  const hasUpstream = rows.some(({ account }) => account.added_models?.length || (canEdit && account.upstream_models?.length))
  const hasPresets = rows.some(({ account }) => platformModels(account.platform).length)
  const fraction = (n: number) => accounts > 1 && n < accounts ? ` (${n}/${accounts})` : ""

  function resetMapping() {
    setSource("")
    setTarget("")
    setEditing(undefined)
    setMessage("")
  }

  function addCustom() {
    const name = custom.trim()
    if (!name) return
    if (name.includes("*")) return setMessage("模型白名单不支持通配符，请输入完整名称。")
    if (aliases.some(m => m.source === name)) return setMessage("该名称已有映射，请在模型映射中修改。")
    if (whitelist.get(name) === accounts) return setMessage("该模型已在白名单中。")
    update(draft => { if (!draft.has(name)) draft.set(name, { target: name }) })
    setCustom("")
    setMessage("")
  }

  function saveMapping() {
    const from = source.trim(), to = target.trim()
    if (!from || !to) return
    if (from === to) return setMessage("请求模型与实际模型相同时，请在「模型白名单」中添加。")
    if (from.slice(0, -1).includes("*")) return setMessage("请求模型的通配符 * 只能放在末尾。")
    if (to.includes("*")) return setMessage("实际模型不能包含通配符 *。")
    if (from !== editing?.source && aliases.some(m => m.source === from)) return setMessage("该请求模型已有映射，请编辑已有条目。")
    if (from !== editing?.source && whitelist.has(from)) return setMessage("该模型已在白名单中，请先在白名单移除后再配置映射。")
    update(draft => {
      if (editing && draft.get(editing.source)?.target !== editing.target) return
      if (editing) draft.delete(editing.source)
      draft.set(from, { target: to })
    })
    resetMapping()
  }

  function remove(from: string, to: string) {
    update(draft => { if (draft.get(from)?.target === to) draft.delete(from) })
    if (editing?.source === from && editing.target === to) resetMapping()
    setMessage("")
  }

  function fill(upstream: boolean) {
    update((draft, account) => fillModels(draft, account, upstream
      ? (canEdit ? account.upstream_models : account.added_models) ?? []
      : platformModels(account.platform), upstream))
    setMessage("")
  }

  return <div className="min-w-0 space-y-3">
    <div className="grid grid-cols-2 gap-2" role="group" aria-label="模型设置">
      {([false, true] as const).map(isMapping => {
        const Icon = isMapping ? Shuffle : CircleCheck
        return <Button key={String(isMapping)} size="sm" variant="secondary" aria-pressed={mapping === isMapping}
          className={cn("h-9 text-muted-foreground", mapping === isMapping && "bg-brand/10 text-brand hover:bg-brand/15")}
          onClick={() => { setMapping(isMapping); setMessage("") }}>
          <Icon className="size-4" />{isMapping ? "模型映射" : "模型白名单"}
        </Button>
      })}
    </div>
    {!mapping ? <>
      <div className="space-y-2 rounded-lg border bg-card p-2.5">
        <div className="grid max-h-48 grid-cols-1 gap-1.5 overflow-y-auto overscroll-contain sm:grid-cols-2">
          {[...whitelist].map(([name, count]) => <div key={name} className="flex min-w-0 items-center gap-1 rounded bg-muted px-2 text-xs">
            <span className="min-w-0 flex-1 truncate py-1.5" title={name}>{name}</span>{fraction(count)}
            {canApply && (canEdit || rows.some(r => r.draft.get(name)?.upstream)) &&
              <button type="button" className="cursor-pointer p-1 hover:text-danger" aria-label={`移除 ${name}`} onClick={() => canEdit ? remove(name, name) : update(d => { if (d.get(name)?.upstream) d.delete(name) })}><X className="size-3.5" /></button>}
          </div>)}
          {!whitelist.size && <span className="col-span-full py-2 text-center text-xs text-muted-foreground">{aliases.length ? "暂无同名模型，另有模型映射" : "当前映射为空，使用平台默认规则"}</span>}
        </div>
        <button type="button" aria-expanded={expanded} aria-label="选择模型" className="flex w-full cursor-pointer items-center justify-between border-t pt-2 text-xs text-muted-foreground" onClick={() => { setExpanded(!expanded); setQuery("") }}>
          {whitelist.size} 个模型<ChevronDown className={cn("size-4", expanded && "rotate-180")} />
        </button>
        {expanded && <>
          <SearchInput value={query} onChange={setQuery} ariaLabel="搜索模型" placeholder="搜索模型" showShortcutHint={false} />
          <div className="max-h-44 space-y-0.5 overflow-y-auto overscroll-contain">
            {!matches.length && <p className="p-2 text-xs text-muted-foreground">没有匹配的模型</p>}
            {matches.map(name => {
              const checked = whitelist.has(name)
              const hasAlias = aliasSourceSet.has(name)
              const disabled = hasAlias || !canApply || (!canEdit && checked && !rows.some(r => r.draft.get(name)?.upstream))
              return <button type="button" key={name} aria-pressed={checked} disabled={disabled}
                className="flex w-full cursor-pointer items-center gap-2 rounded p-1.5 text-left text-xs hover:bg-[var(--ops-state-hover)] disabled:cursor-default disabled:text-muted-foreground/65 disabled:hover:bg-transparent"
                onClick={() => update((draft, account) => {
                  if (checked) {
                    const value = draft.get(name)
                    if (value?.target === name && (canEdit || value.upstream)) draft.delete(name)
                  } else if (modelOptions(account, canEdit).includes(name) && !draft.has(name)) {
                    const upstream = account.added_models?.includes(name)
                    if (canEdit || upstream) draft.set(name, { target: name, upstream })
                  }
                })}>
                <span className={cn("size-4 shrink-0 rounded border", checked && "border-brand text-brand")}>{checked && <Check className="size-3.5" />}</span>
                <span className="min-w-0 flex-1 break-all">{name}</span>
                {hasAlias && <span className="shrink-0 rounded bg-muted px-1 text-[11px] text-muted-foreground">已映射</span>}
              </button>
            })}
          </div>
        </>}
      </div>
      {canApply && <div className="flex flex-wrap gap-2">
        {canEdit && <Button variant="outline" size="sm" className="border-brand/30 px-2.5 text-brand" disabled={!hasPresets} onClick={() => fill(false)}>同步最新支持模型</Button>}
        <Button variant="outline" size="sm" className="border-success/40 px-2.5 text-success" disabled={discovering || (!onDiscover && !hasUpstream)} onClick={() => {
          setMessage("")
          if (onDiscover) onDiscover()
          else fill(true)
        }}>{discovering ? "正在读取上游…" : "同步上游支持的模型"}</Button>
        {canEdit && <Button variant="outline" size="sm" className="border-danger/30 px-2.5 text-danger" disabled={!whitelist.size} onClick={() => {
          update(draft => { for (const [key, value] of draft) if (key === value.target) draft.delete(key) })
          setMessage("")
        }}>清除所有模型</Button>}
      </div>}
      {canEdit && <div className="space-y-1.5">
        <label className="text-sm font-medium" htmlFor={customInputId}>自定义模型名称</label>
        <div className="flex gap-2">
          <Input id={customInputId} value={custom} placeholder="输入自定义模型名称" onChange={e => setCustom(e.target.value)}
            onKeyDown={e => { if (e.key === "Enter" && !e.nativeEvent.isComposing) addCustom() }} />
          <Button variant="secondary" disabled={!custom.trim()} onClick={addCustom}>填入</Button>
        </div>
      </div>}
    </> : <>
      {canEdit && <div className="space-y-2">
        <div className="flex items-center gap-1.5">
          <Input aria-label="请求模型" placeholder="请求模型" value={source} onChange={e => setSource(e.target.value)} />
          <ArrowRight className="size-4 shrink-0 text-muted-foreground" />
          <Input aria-label="实际模型" placeholder="实际模型" value={target} list={targetListId} onChange={e => setTarget(e.target.value)}
            onKeyDown={e => { if (e.key === "Enter" && !e.nativeEvent.isComposing) saveMapping() }} />
          <datalist id={targetListId}>{[...options].map(m => <option key={m} value={m} />)}</datalist>
        </div>
        <div className="flex flex-wrap items-center justify-end gap-2">
          <span className="mr-auto text-xs text-muted-foreground">请求模型支持末尾 * 通配符</span>
          {editing && <Button size="sm" variant="ghost" onClick={resetMapping}>取消</Button>}
          <Button size="sm" variant="outline" disabled={!source.trim() || !target.trim()} onClick={saveMapping}>{editing ? "更新映射" : "添加映射"}</Button>
        </div>
      </div>}
      {!aliases.length && <p className="py-4 text-center text-sm text-muted-foreground">暂无模型映射</p>}
      {aliases.map(({ source: from, target: to, count }) => <div className="flex items-center gap-2 border-t pt-2 text-xs" key={JSON.stringify([from, to])}>
        <span className="min-w-0 flex-1 break-all">{from}</span><ArrowRight className="size-4 shrink-0 text-muted-foreground" />
        <span className="min-w-0 flex-1 break-all">{to}{fraction(count)}</span>
        {canEdit && <>
          <Button variant="ghost" size="icon-sm" aria-label={`编辑映射 ${from} 到 ${to}`} onClick={() => {
            setEditing({ source: from, target: to }); setSource(from); setTarget(to); setMessage("")
          }}><Pencil /></Button>
          <Button variant="ghost" size="icon-sm" aria-label={`删除映射 ${from} 到 ${to}`} onClick={() => remove(from, to)}><X /></Button>
        </>}
      </div>)}
    </>}
    {message && <p role="alert" className="text-xs text-warning">{message}</p>}
  </div>
}
