"use client"

import { Loader2, Send } from "lucide-react"
import { Button } from "@/components/ui/button"
import { Checkbox } from "@/components/ui/checkbox"
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog"
import { Input } from "@/components/ui/input"
import { Label } from "@/components/ui/label"
import { RadioGroup, RadioGroupItem } from "@/components/ui/radio-group"
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select"
import type {
  ChannelKeySub2APIGroupOption,
  ChannelKeyWorkspaceItem,
  ChannelKeyWorkspaceResponse,
  LocalSub2APIGroup,
} from "@/lib/api-types"
import { InlineLocalGroupCreator } from "@/features/channel-keys/inline-local-group-creator"
import {
  defaultForPlatform,
  maskDisplayKey,
  PLATFORM_OPTIONS,
  singlePlatformGroupIDs,
  type DeleteLinkAction,
} from "@/features/channel-keys/shared"

export interface SyncExistingKeyDialogProps {
  syncingKey: ChannelKeyWorkspaceItem | null
  onClose: () => void
  workspace: ChannelKeyWorkspaceResponse | null
  syncSubName: string
  setSyncSubName: (val: string) => void
  syncSubPlatform: string
  setSyncSubPlatform: (val: string) => void
  syncSubBaseURL: string
  setSyncSubBaseURL: (val: string) => void
  syncSubConcurrency: string
  setSyncSubConcurrency: (val: string) => void
  syncSubPriority: string
  setSyncSubPriority: (val: string) => void
  syncSubRateMult: string
  setSyncSubRateMult: (val: string) => void
  syncSubGroupIDs: number[]
  setSyncSubGroupIDs: (updater: (prev: number[]) => number[]) => void
  sub2GroupsForSync: ChannelKeySub2APIGroupOption[]
  syncSubError: string | null
  syncSubMixedConflict: boolean
  syncSubSubmitting: boolean
  onSubmit: (confirmMixed: boolean) => void
  onGroupCreated?: (group: LocalSub2APIGroup) => void | Promise<void>
}

/**
 * 已有上游密钥发送至 Sub2API 弹窗。
 */
export function SyncExistingKeyDialog({
  syncingKey,
  onClose,
  workspace,
  syncSubName,
  setSyncSubName,
  syncSubPlatform,
  setSyncSubPlatform,
  syncSubBaseURL,
  setSyncSubBaseURL,
  syncSubConcurrency,
  setSyncSubConcurrency,
  syncSubPriority,
  setSyncSubPriority,
  syncSubRateMult,
  setSyncSubRateMult,
  syncSubGroupIDs,
  setSyncSubGroupIDs,
  sub2GroupsForSync,
  syncSubError,
  syncSubMixedConflict,
  syncSubSubmitting,
  onSubmit,
  onGroupCreated,
}: SyncExistingKeyDialogProps) {
  return (
    <Dialog open={syncingKey != null} onOpenChange={(open) => !open && onClose()}>
      <DialogContent className="sm:max-w-lg">
        <DialogHeader>
          <DialogTitle>发送密钥到我方 Sub2API</DialogTitle>
          <DialogDescription>
            将上游密钥 {syncingKey?.name}（{syncingKey ? maskDisplayKey(syncingKey) : ""}）创建为我方 Sub2API 账号
          </DialogDescription>
        </DialogHeader>
        <div className="space-y-3">
          <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
            <div className="space-y-1">
              <Label htmlFor="sync-acc-name">Sub2API 账号名称</Label>
              <Input id="sync-acc-name" value={syncSubName} onChange={(e) => setSyncSubName(e.target.value)} />
            </div>
            <div className="space-y-1">
              <Label htmlFor="sync-acc-plat">目标平台</Label>
              <Select
                value={syncSubPlatform}
                onValueChange={(plat) => {
                  const def = defaultForPlatform(workspace, plat)
                  setSyncSubPlatform(plat)
                  setSyncSubBaseURL(def.base_url)
                  setSyncSubConcurrency(String(def.concurrency || 10))
                  setSyncSubPriority(String(def.priority || 10))
                  setSyncSubGroupIDs(() => singlePlatformGroupIDs(workspace, plat))
                }}
              >
                <SelectTrigger id="sync-acc-plat">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  {PLATFORM_OPTIONS.map((p) => (
                    <SelectItem key={p.value} value={p.value}>
                      {p.label}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </div>
          </div>
          <div className="space-y-1.5">
            <div className="flex items-center justify-between gap-2">
              <Label>挂载我方分组</Label>
              <InlineLocalGroupCreator
                defaultPlatform={syncSubPlatform}
                canWrite={Boolean(workspace?.can_write)}
                disabled={syncSubSubmitting}
                onCreated={async (created) => {
                  await onGroupCreated?.(created)
                  if (created.id > 0) {
                    setSyncSubGroupIDs((prev) => (prev.includes(created.id) ? prev : [...prev, created.id]))
                  }
                }}
              />
            </div>
            <div className="grid max-h-36 grid-cols-2 gap-1.5 overflow-y-auto rounded-[var(--ui-radius)] border border-border p-2">
              {sub2GroupsForSync.length === 0 ? (
                <span className="col-span-2 py-2 text-center text-xs text-muted-foreground">该平台暂无可选分组，可点上方「新建本地分组」</span>
              ) : (
                sub2GroupsForSync.map((g) => (
                  <label key={g.id} className="flex cursor-pointer items-center gap-2 rounded px-1.5 py-1 text-xs hover:bg-muted/50">
                    <Checkbox
                      checked={syncSubGroupIDs.includes(g.id)}
                      onCheckedChange={(v) =>
                        setSyncSubGroupIDs((prev) => (v ? [...prev, g.id] : prev.filter((id) => id !== g.id)))
                      }
                    />
                    <span className="truncate">{g.name}</span>
                  </label>
                ))
              )}
            </div>
          </div>
          <details className="rounded-[var(--ui-radius)] border border-border/75 bg-muted/15 px-3 py-2 text-xs">
            <summary className="cursor-pointer select-none font-medium text-muted-foreground hover:text-foreground">
              高级参数：并发 {syncSubConcurrency || "10"} · 优先级 {syncSubPriority || "10"} · {syncSubBaseURL ? `Base URL ${syncSubBaseURL}` : "Base URL 自动继承"}
            </summary>
            <div className="mt-2.5 space-y-2.5 border-t border-border/60 pt-2.5">
              <div className="space-y-1">
                <Label htmlFor="sync-acc-url">上游 Base URL</Label>
                <Input id="sync-acc-url" value={syncSubBaseURL} onChange={(e) => setSyncSubBaseURL(e.target.value)} />
              </div>
              <div className="grid grid-cols-3 gap-2">
                <div className="space-y-1">
                  <Label htmlFor="sync-acc-conc">并发</Label>
                  <Input id="sync-acc-conc" value={syncSubConcurrency} onChange={(e) => setSyncSubConcurrency(e.target.value)} />
                </div>
                <div className="space-y-1">
                  <Label htmlFor="sync-acc-prio">优先级</Label>
                  <Input id="sync-acc-prio" value={syncSubPriority} onChange={(e) => setSyncSubPriority(e.target.value)} />
                </div>
                <div className="space-y-1">
                  <Label htmlFor="sync-acc-rate">计费倍率</Label>
                  <Input id="sync-acc-rate" value={syncSubRateMult} onChange={(e) => setSyncSubRateMult(e.target.value)} placeholder="留空默认" />
                </div>
              </div>
            </div>
          </details>
          {syncSubError ? (
            <div className="space-y-2 rounded-[var(--ui-radius)] border border-danger/40 bg-danger/10 p-2.5 text-xs text-danger">
              <p>{syncSubError}</p>
              {syncSubMixedConflict ? (
                <Button type="button" size="sm" variant="outline" disabled={syncSubSubmitting} onClick={() => onSubmit(true)}>
                  确认混合渠道风险并同步
                </Button>
              ) : null}
            </div>
          ) : null}
        </div>
        <DialogFooter>
          <Button type="button" variant="outline" onClick={onClose}>
            取消
          </Button>
          <Button type="button" disabled={syncSubSubmitting} onClick={() => onSubmit(false)}>
            {syncSubSubmitting ? <Loader2 className="mr-1.5 size-3.5 animate-spin" /> : <Send className="mr-1.5 size-3.5" />}
            发送到 Sub2API
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}

export interface SafeDeleteKeyDialogProps {
  deletingKey: ChannelKeyWorkspaceItem | null
  onClose: () => void
  deleteLinkAction: DeleteLinkAction
  setDeleteLinkAction: (action: DeleteLinkAction) => void
  deletingSubmit: boolean
  onConfirm: () => void
}

/**
 * 安全联动删除单个上游密钥确认弹窗。
 */
export function SafeDeleteKeyDialog({
  deletingKey,
  onClose,
  deleteLinkAction,
  setDeleteLinkAction,
  deletingSubmit,
  onConfirm,
}: SafeDeleteKeyDialogProps) {
  return (
    <Dialog open={deletingKey != null} onOpenChange={(open) => !open && onClose()}>
      <DialogContent className="sm:max-w-md">
        <DialogHeader>
          <DialogTitle>确认删除上游密钥</DialogTitle>
          <DialogDescription>
            即将删除上游密钥 {deletingKey?.name}（#{deletingKey?.id}）
          </DialogDescription>
        </DialogHeader>
        {deletingKey && deletingKey.linked_accounts.length > 0 ? (
          <div className="space-y-3 text-xs">
            <div className="rounded-[var(--ui-radius)] border border-warning/40 bg-warning/10 p-2.5 text-warning">
              检测到此密钥已绑定 {deletingKey.linked_accounts.length} 个我方 Sub2API 账号（
              {deletingKey.linked_accounts.map((a) => `#${a.id} ${a.name}`).join("、")}），直接删上游密钥会导致线上流量报错 401。
            </div>
            <RadioGroup
              value={deleteLinkAction}
              onValueChange={(v) => setDeleteLinkAction(v as DeleteLinkAction)}
              className="space-y-2"
            >
              <label className="flex cursor-pointer items-start gap-2 rounded-[var(--ui-radius)] border border-border p-2.5">
                <RadioGroupItem value="disable_and_unbind" id="del-act-disable" className="mt-0.5" />
                <div>
                  <p className="font-medium text-foreground">停用我方账号并移出分组 + 删除上游密钥（推荐）</p>
                  <p className="text-muted-foreground">零 401 报错且保留历史账单与日志</p>
                </div>
              </label>
              <label className="flex cursor-pointer items-start gap-2 rounded-[var(--ui-radius)] border border-border p-2.5">
                <RadioGroupItem value="delete_account" id="del-act-delete" className="mt-0.5" />
                <div>
                  <p className="font-medium text-foreground">同时删除我方 Sub2API 账号 + 删除上游密钥</p>
                  <p className="text-muted-foreground">彻底清理两端账号与密钥记录</p>
                </div>
              </label>
              <label className="flex cursor-pointer items-start gap-2 rounded-[var(--ui-radius)] border border-border p-2.5">
                <RadioGroupItem value="none" id="del-act-none" className="mt-0.5" />
                <div>
                  <p className="font-medium text-foreground">仅删除上游密钥</p>
                  <p className="text-muted-foreground">保持我方 Sub2API 账号不动</p>
                </div>
              </label>
            </RadioGroup>
          </div>
        ) : (
          <p className="text-xs text-muted-foreground">该密钥未关联我方 Sub2API 账号，删除后不可恢复。</p>
        )}
        <DialogFooter>
          <Button type="button" variant="outline" onClick={onClose}>
            取消
          </Button>
          <Button type="button" variant="destructive" disabled={deletingSubmit} onClick={onConfirm}>
            {deletingSubmit ? <Loader2 className="mr-1.5 size-3.5 animate-spin" /> : null}
            确认删除
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
