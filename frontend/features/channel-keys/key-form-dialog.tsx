import type { Dispatch, FormEvent, SetStateAction } from "react"
import { Loader2 } from "lucide-react"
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
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select"
import { Switch } from "@/components/ui/switch"
import { Textarea } from "@/components/ui/textarea"
import type {
  Channel,
  ChannelKeySub2APIGroupOption,
  ChannelKeyUpstreamGroupItem,
  ChannelKeyWorkspaceResponse,
  LocalSub2APIGroup,
} from "@/lib/api-types"
import { formatChannelDisplayName, formatRatio } from "@/lib/format"
import { InlineLocalGroupCreator } from "@/features/channel-keys/inline-local-group-creator"
import {
  defaultForPlatform,
  PLATFORM_OPTIONS,
  singlePlatformGroupIDs,
  type KeyFormState,
} from "@/features/channel-keys/shared"

export interface ChannelKeyFormDialogProps {
  open: boolean
  onOpenChange: (open: boolean) => void
  mode: "create" | "edit"
  channel: Channel | null
  workspace: ChannelKeyWorkspaceResponse | null
  upstreamGroups: ChannelKeyUpstreamGroupItem[]
  sub2GroupsForCreate: ChannelKeySub2APIGroupOption[]
  selectedUpstreamGroupInfo: ChannelKeyUpstreamGroupItem | null
  form: KeyFormState
  setForm: Dispatch<SetStateAction<KeyFormState>>
  submitting: boolean
  error: string | null
  mixedConflict: boolean
  onApplyUpstreamGroup: (group: ChannelKeyUpstreamGroupItem | undefined, prev: KeyFormState) => KeyFormState
  onSubmit: (e: FormEvent, confirmMixedOverride?: boolean) => void
  onGroupCreated?: (group: LocalSub2APIGroup) => void | Promise<void>
}

/**
 * 新建 / 编辑上游密钥弹窗（新建时支持一键同步创建 Sub2API 账号）。
 */
export function ChannelKeyFormDialog({
  open,
  onOpenChange,
  mode,
  channel,
  workspace,
  upstreamGroups,
  sub2GroupsForCreate,
  selectedUpstreamGroupInfo,
  form,
  setForm,
  submitting,
  error,
  mixedConflict,
  onApplyUpstreamGroup,
  onSubmit,
  onGroupCreated,
}: ChannelKeyFormDialogProps) {
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent stickyLayout className="max-h-[90vh] sm:max-w-2xl">
        <DialogHeader className="shrink-0 border-b border-border/70 px-4 py-3.5 sm:px-6">
          <DialogTitle>{mode === "create" ? "新增上游密钥（可联动发送 Sub2API）" : "编辑上游密钥"}</DialogTitle>
          <DialogDescription>
            {channel ? formatChannelDisplayName(channel.name, channel.type) : ""}
          </DialogDescription>
        </DialogHeader>
        <form className="flex min-h-0 flex-1 flex-col overflow-hidden" onSubmit={(e) => onSubmit(e)}>
          <DialogBody className="space-y-4">
          <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
            <div className="space-y-1.5">
              <Label htmlFor="ck-name">密钥名称</Label>
              <Input
                id="ck-name"
                value={form.name}
                onChange={(e) => setForm((prev) => ({ ...prev, name: e.target.value }))}
                placeholder="例如 ops-vip"
              />
            </div>
            {channel?.type === "newapi" ? (
              <div className="space-y-1.5">
                <Label htmlFor="ck-up-group">上游分组</Label>
                <Select
                  value={form.group || "__default"}
                  onValueChange={(val) => {
                    const nextGroup = val === "__default" ? "" : val
                    const found = upstreamGroups.find((g) => g.name === nextGroup)
                    setForm((prev) =>
                      onApplyUpstreamGroup(found, {
                        ...prev,
                        group: nextGroup,
                      }),
                    )
                  }}
                >
                  <SelectTrigger id="ck-up-group">
                    <SelectValue placeholder="选择上游分组" />
                  </SelectTrigger>
                  <SelectContent>
                    {upstreamGroups.map((g) => (
                      <SelectItem key={g.name} value={g.name}>
                        {g.name}（倍率 {formatRatio(g.ratio)}）
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
              </div>
            ) : (
              <div className="space-y-1.5">
                <Label htmlFor="ck-up-gid">上游分组</Label>
                <Select
                  value={form.group_id || "__none"}
                  onValueChange={(val) => {
                    const nextID = val === "__none" ? "" : val
                    const found = upstreamGroups.find((g) => g.id != null && String(g.id) === nextID)
                    setForm((prev) =>
                      onApplyUpstreamGroup(found, {
                        ...prev,
                        group_id: nextID,
                      }),
                    )
                  }}
                >
                  <SelectTrigger id="ck-up-gid">
                    <SelectValue placeholder="选择上游分组" />
                  </SelectTrigger>
                  <SelectContent>
                    {upstreamGroups
                      .filter((g) => g.id != null)
                      .map((g) => (
                        <SelectItem key={String(g.id)} value={String(g.id)}>
                          {g.name}（倍率 {formatRatio(g.ratio)}）
                        </SelectItem>
                      ))}
                  </SelectContent>
                </Select>
              </div>
            )}
          </div>

          {selectedUpstreamGroupInfo ? (
            <div className="ops-radius border border-border bg-muted/30 px-3 py-2 text-xs">
              <span className="font-medium text-foreground">当前上游分组：{selectedUpstreamGroupInfo.name}</span>
              <span className="ml-2 font-mono text-brand">上游倍率 {formatRatio(selectedUpstreamGroupInfo.ratio)}</span>
              {selectedUpstreamGroupInfo.description ? (
                <p className="mt-0.5 text-muted-foreground">{selectedUpstreamGroupInfo.description}</p>
              ) : null}
            </div>
          ) : null}

          {mode === "edit" ? (
            <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
              <div className="space-y-1.5">
                <Label htmlFor="ck-status">上游密钥状态</Label>
                <Select value={form.status} onValueChange={(v) => setForm((prev) => ({ ...prev, status: v as "active" | "disabled" }))}>
                  <SelectTrigger id="ck-status">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value="active">启用</SelectItem>
                    <SelectItem value="disabled">停用</SelectItem>
                  </SelectContent>
                </Select>
              </div>
            </div>
          ) : (
            <div className="space-y-1.5">
              <Label htmlFor="ck-custom-key">自定义密钥（可选，留空由上游自动生成）</Label>
              <Input
                id="ck-custom-key"
                value={form.custom_key}
                onChange={(e) => setForm((prev) => ({ ...prev, custom_key: e.target.value }))}
                placeholder="留空自动生成 sk-..."
              />
            </div>
          )}

          {channel?.type === "newapi" ? (
            <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
              <div className="flex items-center justify-between ops-radius border border-border px-3 py-2">
                <Label htmlFor="ck-unlim" className="text-xs">无限额度</Label>
                <Switch
                  id="ck-unlim"
                  checked={form.unlimited_quota}
                  onCheckedChange={(v) => setForm((prev) => ({ ...prev, unlimited_quota: v }))}
                />
              </div>
              {!form.unlimited_quota ? (
                <div className="space-y-1.5">
                  <Label htmlFor="ck-quota">剩余额度（$ USD）</Label>
                  <Input
                    id="ck-quota"
                    inputMode="decimal"
                    value={form.remain_quota}
                    onChange={(e) => setForm((prev) => ({ ...prev, remain_quota: e.target.value }))}
                    placeholder="100"
                  />
                </div>
              ) : null}
            </div>
          ) : null}

          {mode === "create" ? (
            <div className="space-y-3 ops-radius border border-border bg-muted/15 p-3">
              <div className="flex items-center justify-between gap-2">
                <div>
                  <p className="text-xs font-semibold text-foreground">同时发送到我方 Sub2API 账号池</p>
                  <p className="text-[0.72rem] text-muted-foreground">
                    自动读取新建密钥明文并写入我方 Sub2API Admin API，失败时保留上游密钥支持行内重试
                  </p>
                </div>
                <Switch
                  checked={form.sync_to_sub2api}
                  disabled={!workspace?.can_write}
                  onCheckedChange={(v) => setForm((prev) => ({ ...prev, sync_to_sub2api: v }))}
                  aria-label="同时发送到我方 Sub2API 账号池"
                />
              </div>

              {form.sync_to_sub2api ? (
                <div className="space-y-3 border-t border-border pt-3">
                  <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
                    <div className="space-y-1">
                      <Label htmlFor="ck-sub2-name">Sub2API 账号名称</Label>
                      <Input
                        id="ck-sub2-name"
                        value={form.sub2_name}
                        onChange={(e) => setForm((prev) => ({ ...prev, sub2_name: e.target.value }))}
                        placeholder="默认：渠道名 · 上游分组"
                      />
                    </div>
                    <div className="space-y-1">
                      <Label htmlFor="ck-sub2-platform">目标平台</Label>
                      <Select
                        value={form.sub2_platform}
                        onValueChange={(plat) => {
                          const def = defaultForPlatform(workspace, plat)
                          setForm((prev) => ({
                            ...prev,
                            sub2_platform: plat,
                            sub2_base_url: def.base_url,
                            sub2_group_ids: singlePlatformGroupIDs(workspace, plat),
                            sub2_concurrency: String(def.concurrency || 10),
                            sub2_priority: String(def.priority || 10),
                          }))
                        }}
                      >
                        <SelectTrigger id="ck-sub2-platform">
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
                      <Label>挂载我方 Sub2API 分组（{form.sub2_platform}）</Label>
                      <InlineLocalGroupCreator
                        defaultPlatform={form.sub2_platform}
                        canWrite={Boolean(workspace?.can_write)}
                        disabled={submitting}
                        onCreated={async (created) => {
                          await onGroupCreated?.(created)
                          if (created.id > 0) {
                            setForm((prev) => ({
                              ...prev,
                              sub2_group_ids: prev.sub2_group_ids.includes(created.id)
                                ? prev.sub2_group_ids
                                : [...prev.sub2_group_ids, created.id],
                            }))
                          }
                        }}
                      />
                    </div>
                    <div className="grid max-h-36 grid-cols-2 gap-1.5 overflow-y-auto ops-radius border border-border bg-background p-2">
                      {sub2GroupsForCreate.length === 0 ? (
                        <span className="col-span-2 py-2 text-center text-xs text-muted-foreground">该平台暂无可选分组，可点上方「新建本地分组」</span>
                      ) : (
                        sub2GroupsForCreate.map((g) => {
                          const checked = form.sub2_group_ids.includes(g.id)
                          return (
                            <label key={g.id} className="flex cursor-pointer items-center gap-2 rounded px-1.5 py-1 text-xs hover:bg-[var(--ops-state-hover)]">
                              <Checkbox
                                checked={checked}
                                onCheckedChange={(v) =>
                                  setForm((prev) => ({
                                    ...prev,
                                    sub2_group_ids: v
                                      ? [...prev.sub2_group_ids, g.id]
                                      : prev.sub2_group_ids.filter((id) => id !== g.id),
                                  }))
                                }
                              />
                              <span className="truncate">{g.name}</span>
                            </label>
                          )
                        })
                      )}
                    </div>
                  </div>
                  <details className="ops-radius border border-border/75 bg-background/60 px-3 py-2 text-xs">
                    <summary className="cursor-pointer select-none font-medium text-muted-foreground hover:text-foreground">
                      高级参数：并发 {form.sub2_concurrency || "10"} · 优先级 {form.sub2_priority || "10"} · {form.sub2_base_url ? `Base URL ${form.sub2_base_url}` : "Base URL 自动继承"}
                    </summary>
                    <div className="mt-2.5 space-y-2.5 border-t border-border/60 pt-2.5">
                      <div className="space-y-1">
                        <Label htmlFor="ck-sub2-url">上游 Base URL</Label>
                        <Input
                          id="ck-sub2-url"
                          value={form.sub2_base_url}
                          onChange={(e) => setForm((prev) => ({ ...prev, sub2_base_url: e.target.value }))}
                          placeholder="https://example.com"
                        />
                      </div>
                      <div className="grid grid-cols-3 gap-2">
                        <div className="space-y-1">
                          <Label htmlFor="ck-sub2-conc">并发</Label>
                          <Input
                            id="ck-sub2-conc"
                            value={form.sub2_concurrency}
                            onChange={(e) => setForm((prev) => ({ ...prev, sub2_concurrency: e.target.value }))}
                          />
                        </div>
                        <div className="space-y-1">
                          <Label htmlFor="ck-sub2-prio">优先级</Label>
                          <Input
                            id="ck-sub2-prio"
                            value={form.sub2_priority}
                            onChange={(e) => setForm((prev) => ({ ...prev, sub2_priority: e.target.value }))}
                          />
                        </div>
                        <div className="space-y-1">
                          <Label htmlFor="ck-sub2-rate">计费倍率（可选）</Label>
                          <Input
                            id="ck-sub2-rate"
                            value={form.sub2_rate_multiplier}
                            onChange={(e) => setForm((prev) => ({ ...prev, sub2_rate_multiplier: e.target.value }))}
                            placeholder="留空默认"
                          />
                        </div>
                      </div>
                      <div className="space-y-1">
                        <Label htmlFor="ck-sub2-notes">备注（可选）</Label>
                        <Textarea
                          id="ck-sub2-notes"
                          rows={2}
                          value={form.sub2_notes}
                          onChange={(e) => setForm((prev) => ({ ...prev, sub2_notes: e.target.value }))}
                          placeholder="留空将自动写入 ops_channel_id 与 upstream_key_id 溯源标记"
                        />
                      </div>
                    </div>
                  </details>
                </div>
              ) : null}
            </div>
          ) : null}

          {error ? (
            <div className="space-y-2 ops-radius border border-danger/40 bg-danger/10 p-2.5 text-xs text-danger">
              <p>{error}</p>
              {mixedConflict ? (
                <Button
                  type="button"
                  size="sm"
                  variant="outline"
                  onClick={(e) => onSubmit(e, true)}
                  disabled={submitting}
                >
                  确认混合渠道风险并强制同步
                </Button>
              ) : null}
            </div>
          ) : null}
          </DialogBody>

          <DialogFooter className="shrink-0 border-t border-border/70 px-4 py-3 sm:px-6">
            <Button type="button" size="sm" variant="outline" onClick={() => onOpenChange(false)}>
              取消
            </Button>
            <Button type="submit" size="sm" disabled={submitting} aria-busy={submitting}>
              {submitting ? <Loader2 className="mr-1.5 size-3.5 animate-spin" /> : null}
              {mode === "create"
                ? form.sync_to_sub2api
                  ? "新建并发送到 Sub2API"
                  : "仅新建上游密钥"
                : "保存修改"}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  )
}
