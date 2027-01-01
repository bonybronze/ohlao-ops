import { Check, Loader2, Send } from "lucide-react"
import { Button } from "@/components/ui/button"
import { Checkbox } from "@/components/ui/checkbox"
import {
  Dialog,
  DialogBody,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog"
import { Input } from "@/components/ui/input"
import { Label } from "@/components/ui/label"
import { RadioGroup, RadioGroupItem } from "@/components/ui/radio-group"
import { SearchInput } from "@/components/ui/search-input"
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select"
import type {
  ChannelKeyLinkedAccount,
  ChannelKeySub2APIGroupOption,
  ChannelKeyWorkspaceItem,
  ChannelKeyWorkspaceResponse,
  LocalSub2APIGroup,
} from "@/lib/api-types"
import { formatRatio } from "@/lib/format"
import { cn } from "@/lib/utils"
import { InlineLocalGroupCreator } from "@/features/channel-keys/inline-local-group-creator"
import {
  defaultForPlatform,
  PLATFORM_OPTIONS,
  singlePlatformGroupIDs,
  type BulkGroupConflictItem,
  type BulkGroupMode,
  type BulkRunResult,
  type BulkSyncConflictItem,
  type DeleteLinkAction,
} from "@/features/channel-keys/shared"

export interface BulkGroupsDialogProps {
  open: boolean
  onOpenChange: (open: boolean) => void
  accounts: ChannelKeyLinkedAccount[]
  platforms: Set<string>
  mode: BulkGroupMode
  setMode: (mode: BulkGroupMode) => void
  groupIDs: number[]
  setGroupIDs: (updater: (prev: number[]) => number[]) => void
  search: string
  setSearch: (val: string) => void
  candidates: ChannelKeySub2APIGroupOption[]
  running: boolean
  progress: BulkRunResult | null
  conflicts: BulkGroupConflictItem[]
  onRun: (onlyConflicts: boolean) => void
  canWrite?: boolean
  onGroupCreated?: (group: LocalSub2APIGroup) => void | Promise<void>
}

/**
 * 批量修改关联 Sub2API 分组弹窗。
 */
export function BulkGroupsDialog({
  open,
  onOpenChange,
  accounts,
  platforms,
  mode,
  setMode,
  groupIDs,
  setGroupIDs,
  search,
  setSearch,
  candidates,
  running,
  progress,
  conflicts,
  onRun,
  canWrite = true,
  onGroupCreated,
}: BulkGroupsDialogProps) {
  return (
    <Dialog open={open} onOpenChange={(next) => !running && onOpenChange(next)}>
      <DialogContent stickyLayout className="max-h-[90vh] sm:max-w-lg">
        <DialogHeader className="shrink-0 border-b border-border/70 px-4 py-3.5 sm:px-6">
          <DialogTitle>批量修改我方 Sub2API 分组</DialogTitle>
          <DialogDescription>
            将对 {accounts.length} 个关联 Sub2API 账号执行分组变更
            {platforms.size > 1 ? "（检测到多平台混选，保存时各账号仅应用同平台分组）" : ""}
          </DialogDescription>
        </DialogHeader>
        <DialogBody className="space-y-3 text-xs">
          <RadioGroup
            value={mode}
            onValueChange={(v) => setMode(v as BulkGroupMode)}
            className="grid grid-cols-3 gap-2"
          >
            <label className="flex cursor-pointer items-center gap-2 ops-radius border border-border px-2.5 py-2">
              <RadioGroupItem value="add" id="bg-mode-add" />
              <span className="font-medium">追加绑定</span>
            </label>
            <label className="flex cursor-pointer items-center gap-2 ops-radius border border-border px-2.5 py-2">
              <RadioGroupItem value="remove" id="bg-mode-remove" />
              <span className="font-medium">移出分组</span>
            </label>
            <label className="flex cursor-pointer items-center gap-2 ops-radius border border-border px-2.5 py-2">
              <RadioGroupItem value="replace" id="bg-mode-replace" />
              <span className="font-medium">覆盖替换</span>
            </label>
          </RadioGroup>

          {mode === "replace" && groupIDs.length === 0 ? (
            <div className="ops-radius border border-warning/40 bg-warning/10 px-2.5 py-1.5 text-warning">
              注意：覆盖替换模式下未勾选任何分组时，将清空所选账号的全部已绑分组。
            </div>
          ) : null}

          <div className="flex flex-wrap items-center justify-between gap-2">
            <div className="min-w-0 flex-1">
              <SearchInput
                value={search}
                onChange={setSearch}
                placeholder="筛选我方分组..."
              />
            </div>
            <InlineLocalGroupCreator
              defaultPlatform={platforms.size === 1 ? Array.from(platforms)[0] : "openai"}
              canWrite={canWrite}
              disabled={running}
              onCreated={async (created) => {
                await onGroupCreated?.(created)
                if (created.id > 0) {
                  setGroupIDs((prev) => (prev.includes(created.id) ? prev : [...prev, created.id]))
                }
              }}
            />
          </div>

          <div className="max-h-56 space-y-1 overflow-y-auto ops-radius border border-border p-2">
            {candidates.length === 0 ? (
              <p className="py-4 text-center text-muted-foreground">暂无同平台可用分组</p>
            ) : (
              candidates.map((g) => {
                const checked = groupIDs.includes(g.id)
                return (
                  <label
                    key={g.id}
                    className={cn(
                      "flex cursor-pointer items-center justify-between gap-2 rounded px-2 py-1.5 transition-colors",
                      checked ? "bg-brand/8 text-foreground" : "hover:bg-[var(--ops-state-hover)]",
                    )}
                  >
                    <span className="flex min-w-0 items-center gap-2">
                      <Checkbox
                        checked={checked}
                        onCheckedChange={(v) =>
                          setGroupIDs((prev) =>
                            v === true ? (prev.includes(g.id) ? prev : [...prev, g.id]) : prev.filter((id) => id !== g.id),
                          )
                        }
                        aria-label={`批量选择分组 ${g.name}`}
                      />
                      <span className="truncate font-medium">{g.name}</span>
                      {platforms.size > 1 ? (
                        <span className="rounded bg-muted px-1 py-0.2 text-[11px] text-muted-foreground">{g.platform}</span>
                      ) : null}
                    </span>
                    <span className="shrink-0 font-mono ops-text-2xs text-muted-foreground tabular-nums">
                      ×{formatRatio(g.rate_multiplier)}
                    </span>
                  </label>
                )
              })
            )}
          </div>

          {progress ? (
            <div className="space-y-1.5 ops-radius border border-border bg-muted/25 p-2.5">
              <p className="font-medium tabular-nums">
                执行进度：{progress.done} / {progress.total}（成功 {progress.success}，失败 {progress.failed.length}，混合风险待确认 {conflicts.length}）
              </p>
              {progress.failed.slice(0, 5).map((f, idx) => (
                <p key={idx} className="text-danger">
                  {f.label}：{f.error}
                </p>
              ))}
              {conflicts.length > 0 ? (
                <div className="space-y-1.5 pt-1 text-warning">
                  <p>以下 {conflicts.length} 个账号触发混合渠道风险（409）：</p>
                  <p className="text-muted-foreground">
                    {conflicts.map((c) => `#${c.account.id} ${c.account.name}`).join("、")}
                  </p>
                  <Button
                    type="button"
                    size="sm"
                    variant="outline"
                    className="h-7 border-warning/50 text-xs text-warning hover:bg-warning/15"
                    disabled={running}
                    onClick={() => onRun(true)}
                  >
                    确认混合渠道风险并重试冲突项 ({conflicts.length})
                  </Button>
                </div>
              ) : null}
            </div>
          ) : null}
        </DialogBody>
        <DialogFooter className="shrink-0 border-t border-border/70 px-4 py-3 sm:px-6">
          <Button type="button" size="sm" variant="outline" disabled={running} onClick={() => onOpenChange(false)}>
            关闭
          </Button>
          <Button
            type="button"
            size="sm"
            disabled={running || (mode !== "replace" && groupIDs.length === 0)}
            onClick={() => onRun(false)}
          >
            {running ? <Loader2 className="mr-1.5 size-3.5 animate-spin" /> : <Check className="mr-1.5 size-3.5" />}
            应用分组修改
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}

export interface BulkSyncDialogProps {
  open: boolean
  onOpenChange: (open: boolean) => void
  workspace: ChannelKeyWorkspaceResponse | null
  items: ChannelKeyWorkspaceItem[]
  platform: string
  setPlatform: (val: string) => void
  baseURL: string
  setBaseURL: (val: string) => void
  concurrency: string
  setConcurrency: (val: string) => void
  priority: string
  setPriority: (val: string) => void
  rateMult: string
  setRateMult: (val: string) => void
  groupIDs: number[]
  setGroupIDs: (updater: (prev: number[]) => number[]) => void
  platforms: Set<string>
  candidates: ChannelKeySub2APIGroupOption[]
  confirmMixed: boolean
  setConfirmMixed: (val: boolean) => void
  running: boolean
  progress: BulkRunResult | null
  conflicts: BulkSyncConflictItem[]
  onRun: (onlyConflicts: boolean) => void
  onGroupCreated?: (group: LocalSub2APIGroup) => void | Promise<void>
}

/**
 * 批量发送未接入密钥至 Sub2API 弹窗。
 */
export function BulkSyncDialog({
  open,
  onOpenChange,
  workspace,
  items,
  platform,
  setPlatform,
  baseURL,
  setBaseURL,
  concurrency,
  setConcurrency,
  priority,
  setPriority,
  rateMult,
  setRateMult,
  groupIDs,
  setGroupIDs,
  platforms,
  candidates,
  confirmMixed,
  setConfirmMixed,
  running,
  progress,
  conflicts,
  onRun,
  onGroupCreated,
}: BulkSyncDialogProps) {
  return (
    <Dialog open={open} onOpenChange={(next) => !running && onOpenChange(next)}>
      <DialogContent stickyLayout className="max-h-[90vh] sm:max-w-lg">
        <DialogHeader className="shrink-0 border-b border-border/70 px-4 py-3.5 sm:px-6">
          <DialogTitle>批量发送到我方 Sub2API</DialogTitle>
          <DialogDescription>
            将为 {items.length} 把未接入密钥自动创建我方 Sub2API 账号（名称默认「渠道名 · 上游分组」）
          </DialogDescription>
        </DialogHeader>
        <DialogBody className="space-y-3 text-xs">
          <div className="space-y-1">
            <Label htmlFor="bsync-plat">目标平台策略</Label>
            <Select
              value={platform}
              onValueChange={(v) => {
                setPlatform(v)
                setGroupIDs(() => (v === "auto" ? [] : singlePlatformGroupIDs(workspace, v)))
                if (v !== "auto") {
                  const def = defaultForPlatform(workspace, v)
                  setConcurrency(String(def.concurrency || 10))
                  setPriority(String(def.priority || 10))
                }
              }}
            >
              <SelectTrigger id="bsync-plat">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value="auto">按上游分组自动识别</SelectItem>
                {PLATFORM_OPTIONS.map((p) => (
                  <SelectItem key={p.value} value={p.value}>
                    统一指定为 {p.label}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </div>

          <div className="space-y-1.5">
            <div className="flex items-center justify-between gap-2">
              <Label>默认挂载我方分组（按各账号平台自动匹配）</Label>
              <InlineLocalGroupCreator
                defaultPlatform={platform === "auto" ? (platforms.size === 1 ? Array.from(platforms)[0] : "openai") : platform}
                canWrite={Boolean(workspace?.can_write)}
                disabled={running}
                onCreated={async (created) => {
                  await onGroupCreated?.(created)
                  if (created.id > 0) {
                    setGroupIDs((prev) => (prev.includes(created.id) ? prev : [...prev, created.id]))
                  }
                }}
              />
            </div>
            <div className="grid max-h-36 grid-cols-2 gap-1.5 overflow-y-auto ops-radius border border-border p-2">
              {candidates.length === 0 ? (
                <span className="col-span-2 py-2 text-center text-muted-foreground">暂无可用同平台分组，可点上方「新建本地分组」</span>
              ) : (
                candidates.map((g) => (
                  <label key={g.id} className="flex cursor-pointer items-center gap-2 rounded px-1.5 py-1 hover:bg-[var(--ops-state-hover)]">
                    <Checkbox
                      checked={groupIDs.includes(g.id)}
                      onCheckedChange={(v) =>
                        setGroupIDs((prev) =>
                          v === true ? (prev.includes(g.id) ? prev : [...prev, g.id]) : prev.filter((id) => id !== g.id),
                        )
                      }
                    />
                    <span className="truncate">{g.name}</span>
                    {platforms.size > 1 ? (
                      <span className="ml-auto text-[11px] text-muted-foreground">{g.platform}</span>
                    ) : null}
                  </label>
                ))
              )}
            </div>
          </div>

          <details className="ops-radius border border-border/75 bg-muted/15 px-3 py-2 text-xs">
            <summary className="cursor-pointer select-none font-medium text-muted-foreground hover:text-foreground">
              高级参数：并发 {concurrency || "10"} · 优先级 {priority || "10"} · {baseURL.trim() ? `Base URL ${baseURL.trim()}` : "Base URL 自动继承"}
            </summary>
            <div className="mt-2.5 space-y-2.5 border-t border-border/60 pt-2.5">
              <div className="space-y-1">
                <Label htmlFor="bsync-url">覆盖 Base URL（可选）</Label>
                <Input
                  id="bsync-url"
                  value={baseURL}
                  onChange={(e) => setBaseURL(e.target.value)}
                  placeholder="留空按各平台自动继承"
                />
              </div>
              <div className="grid grid-cols-3 gap-2">
                <div className="space-y-1">
                  <Label htmlFor="bsync-conc">默认并发</Label>
                  <Input id="bsync-conc" value={concurrency} onChange={(e) => setConcurrency(e.target.value)} />
                </div>
                <div className="space-y-1">
                  <Label htmlFor="bsync-prio">默认优先级</Label>
                  <Input id="bsync-prio" value={priority} onChange={(e) => setPriority(e.target.value)} />
                </div>
                <div className="space-y-1">
                  <Label htmlFor="bsync-rate">计费倍率</Label>
                  <Input id="bsync-rate" value={rateMult} onChange={(e) => setRateMult(e.target.value)} placeholder="留空默认" />
                </div>
              </div>
            </div>
          </details>

          <label className="flex cursor-pointer items-center gap-2">
            <Checkbox checked={confirmMixed} onCheckedChange={(v) => setConfirmMixed(v === true)} />
            <span className="text-muted-foreground">如遇混合渠道风险，确认直接绑定目标分组</span>
          </label>

          {progress ? (
            <div className="space-y-1.5 ops-radius border border-border bg-muted/25 p-2.5">
              <p className="font-medium tabular-nums">
                执行进度：{progress.done} / {progress.total}（成功 {progress.success}，失败 {progress.failed.length}，混合风险待确认 {conflicts.length}）
              </p>
              {progress.failed.slice(0, 5).map((f, idx) => (
                <p key={idx} className="text-danger">
                  {f.label}：{f.error}
                </p>
              ))}
              {conflicts.length > 0 ? (
                <Button
                  type="button"
                  size="sm"
                  variant="outline"
                  className="h-7 border-warning/50 text-xs text-warning hover:bg-warning/15"
                  disabled={running}
                  onClick={() => onRun(true)}
                >
                  确认混合渠道风险并重试冲突项 ({conflicts.length})
                </Button>
              ) : null}
            </div>
          ) : null}
        </DialogBody>
        <DialogFooter className="shrink-0 border-t border-border/70 px-4 py-3 sm:px-6">
          <Button type="button" size="sm" variant="outline" disabled={running} onClick={() => onOpenChange(false)}>
            关闭
          </Button>
          <Button type="button" size="sm" disabled={running || items.length === 0} onClick={() => onRun(false)}>
            {running ? <Loader2 className="mr-1.5 size-3.5 animate-spin" /> : <Send className="mr-1.5 size-3.5" />}
            开始批量发送
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}

export interface BulkStatusDialogProps {
  target: "active" | "disabled" | null
  onClose: () => void
  items: ChannelKeyWorkspaceItem[]
  running: boolean
  progress: BulkRunResult | null
  onConfirm: () => void
}

/**
 * 批量启用 / 停用上游密钥确认弹窗。
 */
export function BulkStatusDialog({
  target,
  onClose,
  items,
  running,
  progress,
  onConfirm,
}: BulkStatusDialogProps) {
  return (
    <Dialog open={target != null} onOpenChange={(open) => !open && !running && onClose()}>
      <DialogContent className="sm:max-w-md">
        <DialogHeader>
          <DialogTitle>{target === "active" ? "批量启用上游密钥" : "批量停用上游密钥"}</DialogTitle>
          <DialogDescription>
            即将对 {items.length} 把上游密钥执行{target === "active" ? "启用" : "停用"}操作
          </DialogDescription>
        </DialogHeader>
        <div className="space-y-2.5 text-xs">
          <div className="ops-radius border border-border bg-muted/20 p-2.5 text-muted-foreground">
            涉及密钥：{items.slice(0, 5).map((i) => i.name).join("、")}
            {items.length > 5 ? ` 等 ${items.length} 把` : ""}
          </div>
          {progress ? (
            <div className="space-y-1 ops-radius border border-border bg-muted/25 p-2.5">
              <p className="font-medium tabular-nums">
                执行进度：{progress.done} / {progress.total}（成功 {progress.success}，失败 {progress.failed.length}）
              </p>
              {progress.failed.slice(0, 5).map((f, idx) => (
                <p key={idx} className="text-danger">
                  {f.label}：{f.error}
                </p>
              ))}
            </div>
          ) : null}
        </div>
        <DialogFooter>
          <Button type="button" variant="outline" disabled={running} onClick={onClose}>
            取消
          </Button>
          <Button type="button" disabled={running} onClick={onConfirm}>
            {running ? <Loader2 className="mr-1.5 size-3.5 animate-spin" /> : null}
            确认{target === "active" ? "启用" : "停用"}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}

export interface BulkDeleteDialogProps {
  open: boolean
  onOpenChange: (open: boolean) => void
  items: ChannelKeyWorkspaceItem[]
  action: DeleteLinkAction
  setAction: (action: DeleteLinkAction) => void
  running: boolean
  progress: BulkRunResult | null
  onConfirm: () => void
}

/**
 * 批量安全联动删除上游密钥弹窗。
 */
export function BulkDeleteDialog({
  open,
  onOpenChange,
  items,
  action,
  setAction,
  running,
  progress,
  onConfirm,
}: BulkDeleteDialogProps) {
  return (
    <Dialog open={open} onOpenChange={(next) => !running && onOpenChange(next)}>
      <DialogContent className="sm:max-w-md">
        <DialogHeader>
          <DialogTitle>批量安全删除上游密钥</DialogTitle>
          <DialogDescription>
            即将删除 {items.length} 把上游密钥，共关联{" "}
            {items.reduce((sum, item) => sum + item.linked_accounts.length, 0)} 个我方 Sub2API 账号
          </DialogDescription>
        </DialogHeader>
        <div className="space-y-3 text-xs">
          <div className="ops-radius border border-border bg-muted/20 p-2.5 text-muted-foreground">
            涉及密钥：{items.slice(0, 5).map((i) => `${i.name} (#${i.id})`).join("、")}
            {items.length > 5 ? ` 等 ${items.length} 把` : ""}
          </div>
          {items.some((item) => item.linked_accounts.length > 0) ? (
            <RadioGroup
              value={action}
              onValueChange={(v) => setAction(v as DeleteLinkAction)}
              className="space-y-2"
            >
              <label className="flex cursor-pointer items-start gap-2 ops-radius border border-border p-2.5">
                <RadioGroupItem value="disable_and_unbind" id="bdel-act-disable" className="mt-0.5" />
                <div>
                  <p className="font-medium text-foreground">停用我方账号并移出分组 + 删除上游密钥（推荐）</p>
                  <p className="text-muted-foreground">零 401 报错且保留历史账单与日志</p>
                </div>
              </label>
              <label className="flex cursor-pointer items-start gap-2 ops-radius border border-border p-2.5">
                <RadioGroupItem value="delete_account" id="bdel-act-delete" className="mt-0.5" />
                <div>
                  <p className="font-medium text-foreground">同时删除我方 Sub2API 账号 + 删除上游密钥</p>
                  <p className="text-muted-foreground">彻底清理两端账号与密钥记录</p>
                </div>
              </label>
              <label className="flex cursor-pointer items-start gap-2 ops-radius border border-border p-2.5">
                <RadioGroupItem value="none" id="bdel-act-none" className="mt-0.5" />
                <div>
                  <p className="font-medium text-foreground">仅删除上游密钥</p>
                  <p className="text-muted-foreground">保持我方 Sub2API 账号不动</p>
                </div>
              </label>
            </RadioGroup>
          ) : (
            <p className="text-muted-foreground">所选密钥均未关联我方 Sub2API 账号，删除后不可恢复。</p>
          )}
          {progress ? (
            <div className="space-y-1 ops-radius border border-border bg-muted/25 p-2.5">
              <p className="font-medium tabular-nums">
                执行进度：{progress.done} / {progress.total}（成功 {progress.success}，失败 {progress.failed.length}）
              </p>
              {progress.failed.slice(0, 5).map((f, idx) => (
                <p key={idx} className="text-danger">
                  {f.label}：{f.error}
                </p>
              ))}
            </div>
          ) : null}
        </div>
        <DialogFooter>
          <Button type="button" variant="outline" disabled={running} onClick={() => onOpenChange(false)}>
            取消
          </Button>
          <Button type="button" variant="destructive" disabled={running} onClick={onConfirm}>
            {running ? <Loader2 className="mr-1.5 size-3.5 animate-spin" /> : null}
            确认批量删除
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
