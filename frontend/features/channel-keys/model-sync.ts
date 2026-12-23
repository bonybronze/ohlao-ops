import type { OHLaoModelSyncAccount, OHLaoModelSyncSelection } from "@/lib/api-types"
import { platformModels } from "./platform-models"

export type Account = OHLaoModelSyncAccount
export type Draft = Map<string, { target: string; upstream?: boolean }>
export type Row = { account: Account; draft: Draft }
export type Change = { source: string; before?: string; after?: string }

export function original(account: Account): Draft {
  return new Map(Object.entries(account.current_mapping ?? {}).map(([source, target]) => [source, { target }]))
}

export function changesFor({ account, draft }: Row) {
  const changes: Change[] = []
  const selection: OHLaoModelSyncSelection = { account_id: account.account_id, version: account.version! }
  const current = original(account)
  for (const [source, { target, upstream }] of draft) {
    const before = current.get(source)?.target
    if (before === target) continue
    changes.push({ source, before, after: target })
    if (upstream) (selection.models ??= []).push(source)
    else (selection.mappings ??= []).push({ source, target })
  }
  for (const [source, { target }] of current) {
    if (draft.has(source)) continue
    changes.push({ source, before: target })
    ;(selection.remove_models ??= []).push(source)
  }
  return { account, changes, selection, count: draft.size }
}

export function modelOptions(account: Account, canEdit: boolean) {
  return canEdit ? [...new Set([...(account.upstream_models ?? []), ...platformModels(account.platform)])]
    : account.added_models ?? []
}

// Never copy another account's catalog or overwrite an alias from a whitelist action.
export function fillModels(draft: Draft, account: Account, names: readonly string[], fromUpstream: boolean) {
  const additions = new Set(account.added_models)
  const prefixes = Array.from(draft.keys()).filter(k => k.endsWith("*")).map(k => k.slice(0, -1))
  for (const name of names) {
    if (!name || name.includes("*") || draft.has(name) || prefixes.some(p => name.startsWith(p))) continue
    draft.set(name, { target: name, upstream: fromUpstream && additions.has(name) })
  }
}

export function summarize(rows: Row[]) {
  const whitelist = new Map<string, number>()
  const aliases = new Map<string, { source: string; target: string; count: number }>()
  for (const { draft } of rows) for (const [source, { target }] of draft) {
    if (source === target) whitelist.set(source, (whitelist.get(source) ?? 0) + 1)
    else {
      const key = JSON.stringify([source, target])
      const previous = aliases.get(key)
      if (previous) previous.count++
      else aliases.set(key, { source, target, count: 1 })
    }
  }
  return { whitelist, aliases: [...aliases.values()] }
}
