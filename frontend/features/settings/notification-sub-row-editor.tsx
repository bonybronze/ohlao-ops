import { useId, useMemo, useState } from "react"
import { KeyRound, Loader2, Trash2 } from "lucide-react"
import { Input } from "@/components/ui/input"
import { Label } from "@/components/ui/label"
import { Button } from "@/components/ui/button"
import { Checkbox } from "@/components/ui/checkbox"
import { RadioGroup, RadioGroupItem } from "@/components/ui/radio-group"
import { ScrollArea } from "@/components/ui/scroll-area"
import { Switch } from "@/components/ui/switch"
import { useMultiChannelRates } from "@/lib/queries"
import type { Channel, NotificationEvent } from "@/lib/api-types"
import {
  allNotificationEvents,
  hasRateEvents,
  notificationEventOptions,
  type ActiveKeySelector,
  type SubRow,
} from "./notification-form-helpers"

export interface SubRowEditorProps {
  rowIndex: number
  row: SubRow
  channels: Channel[]
  activeKeySelector: ActiveKeySelector
  onChange: (patch: Partial<SubRow>) => void
  onRemove: () => void
  disabled: boolean
}

export function SubRowEditor({
  rowIndex,
  row,
  channels,
  activeKeySelector,
  onChange,
  onRemove,
  disabled,
}: SubRowEditorProps) {
  const [channelSearch, setChannelSearch] = useState("")
  // 只有真正展开 "指定分组" 时才拉 rates，避免每行都打一次接口
  const showRateGroupFilter = hasRateEvents(row)
  const rateFetchIDs =
    showRateGroupFilter && row.mode === "groups" ? row.channel_ids : []
  const rates = useMultiChannelRates(rateFetchIDs)

  const channelNameMap = useMemo(() => {
    const map = new Map<number, string>()
    for (const c of channels) map.set(c.id, c.name)
    return map
  }, [channels])

  const groupsByChannel = useMemo(() => {
    const map = new Map<number, Set<string>>()
    for (const r of rates.data ?? []) {
      if (!map.has(r.channel_id)) map.set(r.channel_id, new Set())
      map.get(r.channel_id)!.add(r.model_name)
    }
    return Array.from(map.entries())
      .map(([channelId, groups]) => ({
        channelId,
        channelName: channelNameMap.get(channelId) ?? `渠道 ${channelId}`,
        groups: Array.from(groups).sort((a, b) => a.localeCompare(b)),
      }))
      .sort((a, b) => a.channelName.localeCompare(b.channelName))
  }, [rates.data, channelNameMap])

  const groupNames = useMemo(() => {
    const set = new Set<string>()
    for (const r of rates.data ?? []) set.add(r.model_name)
    return Array.from(set).sort((a, b) => a.localeCompare(b))
  }, [rates.data])
  const selectedGroupCount = groupNames.filter((name) => row.groups.includes(name)).length
  const allGroupsSelected = groupNames.length > 0 && selectedGroupCount === groupNames.length
  const someGroupsSelected = selectedGroupCount > 0 && !allGroupsSelected
  const allGroupsChecked = allGroupsSelected ? true : someGroupsSelected ? "indeterminate" : false
  const selectedEventCount = notificationEventOptions.filter((option) =>
    option.events.some((event) => row.events.includes(event)),
  ).length
  const allEventsSelected =
    allNotificationEvents.length > 0 &&
    allNotificationEvents.every((event) => row.events.includes(event))
  const someEventsSelected = row.events.length > 0 && !allEventsSelected
  const allEventsChecked = allEventsSelected ? true : someEventsSelected ? "indeterminate" : false

  function toggleGroup(name: string, checked: boolean) {
    const next = checked
      ? Array.from(new Set([...row.groups, name]))
      : row.groups.filter((g) => g !== name)
    onChange({ groups: next })
  }

  function eventOptionChecked(events: NotificationEvent[]) {
    const matched = events.filter((event) => row.events.includes(event)).length
    if (matched === events.length) return true
    if (matched > 0) return "indeterminate"
    return false
  }

  function toggleEventOption(events: NotificationEvent[], checked: boolean) {
    const eventSet = new Set(events)
    const next = checked
      ? Array.from(new Set([...row.events, ...events]))
      : row.events.filter((item) => !eventSet.has(item))
    onChange({ events: next })
  }

  const activeOnlySwitchId = useId()
  const selectedChannelCount = row.channel_ids.length
  const activeChannelIDs = useMemo(
    () => channels.filter((channel) => channel.monitor_enabled).map((channel) => channel.id),
    [channels],
  )
  const selectedActiveCount = row.channel_ids.filter((id) => activeChannelIDs.includes(id)).length
  const activeKeyIDSet = useMemo(
    () => new Set(activeKeySelector.knownIDs ?? []),
    [activeKeySelector.knownIDs],
  )
  const filteredChannels = useMemo(() => {
    const q = channelSearch.trim().toLowerCase()
    if (!q) return channels
    return channels.filter((c) => {
      const haystack = `${c.id} ${c.name} ${c.type} ${c.site_url}`.toLowerCase()
      return haystack.includes(q)
    })
  }, [channels, channelSearch])

  function toggleChannel(id: number, checked: boolean) {
    const next = checked
      ? Array.from(new Set([...row.channel_ids, id]))
      : row.channel_ids.filter((c) => c !== id)
    onChange({ channel_ids: next })
  }

  function selectActiveChannels() {
    onChange({ channel_ids: activeChannelIDs, active_only: true })
  }

  async function selectActiveKeyChannels() {
    const ids = await activeKeySelector.load()
    onChange({ channel_ids: ids })
  }

  return (
    <div className="space-y-2 rounded-md border border-border p-2.5">
      <div className="space-y-1.5">
        <div className="flex items-center justify-between gap-2 text-xs">
          <span className="font-medium">选择渠道</span>
          <div className="flex items-center gap-1">
            <span className="text-xs text-muted-foreground">
              已选 {selectedChannelCount}/{channels.length}
              {row.active_only ? ` · 使用中 ${selectedActiveCount}` : ""}
            </span>
            <Button
              type="button"
              size="icon"
              variant="ghost"
              className="h-7 w-7 text-destructive hover:bg-destructive/10 hover:text-destructive"
              aria-label="删除订阅规则"
              onClick={onRemove}
              disabled={disabled}
            >
              <Trash2 className="size-3.5" />
            </Button>
            </div>
        </div>
        <div className="flex items-center justify-between gap-3 rounded-md border border-border bg-muted/10 px-2.5 py-2">
          <div className="min-w-0">
            <Label htmlFor={activeOnlySwitchId} className="text-xs font-medium text-foreground">仅通知使用中渠道</Label>
            <p className="mt-0.5 text-xs text-muted-foreground">
              使用中以渠道的“监控”开关为准；关闭后不再推送
            </p>
          </div>
          <Switch
            id={activeOnlySwitchId}
            checked={row.active_only}
            onCheckedChange={(v) => onChange({ active_only: v })}
            disabled={disabled}
          />
        </div>
        {channels.length === 0 ? (
          <p className="text-xs text-muted-foreground">暂无可选上游渠道</p>
        ) : (
          <div className="min-h-0 overflow-hidden rounded-md border border-border bg-muted/20">
            <div className="grid gap-2 border-b border-border p-2 lg:grid-cols-[minmax(0,1fr)_auto] lg:items-center">
              <Input
                value={channelSearch}
                onChange={(e) => setChannelSearch(e.target.value)}
                placeholder="搜索渠道"
                className="h-8 min-w-0 text-xs"
                disabled={disabled}
              />
              <div className="flex min-w-0 flex-wrap gap-1 lg:justify-end">
                <Button
                  type="button"
                  size="sm"
                  variant="outline"
                  className="h-8 px-2 text-xs"
                  onClick={() => onChange({ channel_ids: channels.map((c) => c.id) })}
                  disabled={disabled || channels.length === 0}
                >
                  全选
                </Button>
                <Button
                  type="button"
                  size="sm"
                  variant="outline"
                  className="h-8 px-2 text-xs"
                  onClick={selectActiveChannels}
                  disabled={disabled || activeChannelIDs.length === 0}
                >
                  使用中
                </Button>
                <Button
                  type="button"
                  size="sm"
                  variant="outline"
                  className="h-8 gap-1 px-2 text-xs"
                  onClick={selectActiveKeyChannels}
                  disabled={disabled || activeKeySelector.loading || channels.length === 0}
                >
                  {activeKeySelector.loading ? (
                    <Loader2 className="size-3 animate-spin" />
                  ) : (
                    <KeyRound className="size-3" />
                  )}
                  启用 Key
                </Button>
                <Button
                  type="button"
                  size="sm"
                  variant="ghost"
                  className="h-8 px-2 text-xs"
                  onClick={() => onChange({ channel_ids: [] })}
                  disabled={disabled || row.channel_ids.length === 0}
                >
                  清空
                </Button>
              </div>
            </div>
            <div className="flex items-center justify-between gap-2 px-2 py-1.5 text-xs text-muted-foreground">
              <span>显示 {filteredChannels.length}/{channels.length}</span>
              <span>
                监控开 {activeChannelIDs.length}
                {activeKeySelector.knownIDs || activeKeySelector.loading || activeKeySelector.errorCount > 0 ? " · " : ""}
                {activeKeySelector.knownIDs
                  ? `启用 Key ${activeKeySelector.knownIDs.length}`
                  : activeKeySelector.loading
                    ? "检查 Key 中"
                    : ""}
                {activeKeySelector.errorCount > 0
                  ? ` · ${activeKeySelector.errorCount} 个检查失败`
                  : ""}
              </span>
            </div>
            <ScrollArea className="h-56 max-h-[40vh] overflow-hidden">
              <div className="grid grid-cols-1 gap-1 p-2 sm:grid-cols-2">
                {filteredChannels.length === 0 ? (
                  <p className="col-span-full px-1 py-3 text-xs text-muted-foreground">未找到匹配渠道</p>
                ) : null}
                {filteredChannels.map((c) => {
                  const id = `ch-${rowIndex}-${c.id}`
                  const checked = row.channel_ids.includes(c.id)
                  const keyKnown = activeKeySelector.knownIDs !== null
                  const hasActiveKey = activeKeyIDSet.has(c.id)
                  const isActive = c.monitor_enabled
                  return (
                    <label
                      key={c.id}
                      htmlFor={id}
                      className="flex min-w-0 cursor-pointer items-start gap-2 rounded px-2 py-1.5 text-xs hover:bg-[var(--ops-state-hover)]"
                    >
                      <Checkbox
                        id={id}
                        checked={checked}
                        onCheckedChange={(v) => toggleChannel(c.id, !!v)}
                        disabled={disabled}
                        className="mt-0.5"
                      />
                      <span className="min-w-0 flex-1">
                        <span className="block truncate font-medium text-foreground">{c.name}</span>
                        <span className="mt-0.5 flex min-w-0 items-center gap-1.5 text-xs text-muted-foreground">
                          <span className="shrink-0">#{c.id}</span>
                          <span className="shrink-0">{c.type}</span>
                          <span className={isActive ? "shrink-0 text-success" : "shrink-0 text-warning"}>
                            {isActive ? "监控开" : "监控关"}
                          </span>
                          {keyKnown ? (
                            <span
                              className={
                                hasActiveKey ? "shrink-0 text-success" : "shrink-0 text-muted-foreground"
                              }
                            >
                              {hasActiveKey ? "Key 开" : "无启用 Key"}
                            </span>
                          ) : null}
                        </span>
                      </span>
                    </label>
                  )
                })}
              </div>
            </ScrollArea>
          </div>
        )}
      </div>

      <RadioGroup
        value={row.event_mode}
        onValueChange={(v) => {
          const eventMode = v as "all" | "custom"
          onChange({ event_mode: eventMode, events: eventMode === "all" ? [] : row.events })
        }}
        className="flex flex-wrap gap-4"
        disabled={disabled}
      >
        <div className="flex items-center gap-1.5">
          <RadioGroupItem value="all" id={`event-all-${rowIndex}`} />
          <Label
            htmlFor={`event-all-${rowIndex}`}
            className="text-xs font-normal"
          >
            全部事件
          </Label>
        </div>
        <div className="flex items-center gap-1.5">
          <RadioGroupItem value="custom" id={`event-custom-${rowIndex}`} />
          <Label
            htmlFor={`event-custom-${rowIndex}`}
            className="text-xs font-normal"
          >
            指定事件
          </Label>
        </div>
      </RadioGroup>

      {row.event_mode === "custom" ? (
        <div className="space-y-1.5">
          <div className="flex items-center justify-between gap-2 text-xs">
            <label className="flex cursor-pointer items-center gap-1.5">
              <Checkbox
                checked={allEventsChecked}
                onCheckedChange={(v) =>
                  onChange({
                    events: v === true ? allNotificationEvents : [],
                  })
                }
                disabled={disabled}
              />
              <span>全选事件</span>
            </label>
            <span className="text-xs text-muted-foreground">
              已选 {selectedEventCount}/{notificationEventOptions.length}
            </span>
          </div>
          <ScrollArea className="h-56 max-h-[40vh] overflow-hidden rounded border border-border bg-muted/30">
            <div className="grid grid-cols-1 gap-1.5 p-2 sm:grid-cols-2">
              {notificationEventOptions.map((option) => {
                const id = `event-${rowIndex}-${option.id}`
                const checked = eventOptionChecked(option.events)
                return (
                  <label
                    key={option.id}
                    htmlFor={id}
                    className="flex cursor-pointer items-center gap-1.5 text-xs"
                  >
                    <Checkbox
                      id={id}
                      checked={checked}
                      onCheckedChange={(v) => toggleEventOption(option.events, v === true)}
                      disabled={disabled}
                    />
                    <span className="truncate">{option.label}</span>
                  </label>
                )
              })}
            </div>
          </ScrollArea>
        </div>
      ) : null}

      {showRateGroupFilter ? (
        <div className="space-y-1.5">
          <p className="text-xs font-medium text-muted-foreground">倍率分组</p>
          <RadioGroup
            value={row.mode}
            onValueChange={(v) => onChange({ mode: v as "all" | "groups", groups: [] })}
            className="flex flex-wrap gap-4"
            disabled={disabled}
          >
            <div className="flex items-center gap-1.5">
              <RadioGroupItem value="all" id={`mode-all-${rowIndex}`} />
              <Label htmlFor={`mode-all-${rowIndex}`} className="text-xs font-normal">
                所有分组
              </Label>
            </div>
            <div className="flex items-center gap-1.5">
              <RadioGroupItem value="groups" id={`mode-grp-${rowIndex}`} />
              <Label htmlFor={`mode-grp-${rowIndex}`} className="text-xs font-normal">
                指定分组
              </Label>
            </div>
          </RadioGroup>
        </div>
      ) : null}

      {showRateGroupFilter && row.mode === "groups" ? (
        <div className="space-y-1.5">
          {row.channel_ids.length === 0 ? (
            <p className="text-xs text-muted-foreground">请先选择上游</p>
          ) : rates.loading ? (
            <p className="text-xs text-muted-foreground">加载分组…</p>
          ) : groupNames.length === 0 ? (
            <p className="text-xs text-muted-foreground">
              所选上游暂未采集到分组数据，先去渠道页"手动刷新倍率"
            </p>
          ) : (
            <div className="space-y-1.5">
              <div className="flex items-center justify-between gap-2 text-xs">
                <label className="flex cursor-pointer items-center gap-1.5">
                  <Checkbox
                    checked={allGroupsChecked}
                    onCheckedChange={(v) => onChange({ groups: v === true ? groupNames : [] })}
                    disabled={disabled}
                  />
                  <span>全选</span>
                </label>
                <span className="text-xs text-muted-foreground">
                  已选 {selectedGroupCount}/{groupNames.length}
                </span>
              </div>
              <ScrollArea className="h-64 max-h-[42vh] overflow-hidden rounded border border-border bg-muted/30">
                <div className="space-y-2 p-2">
                  {groupsByChannel.map(({ channelId, channelName, groups }) => (
                    <div key={channelId} className="space-y-1">
                      <p className="text-xs font-medium text-muted-foreground px-1">
                        {channelName}
                      </p>
                      <div className="grid grid-cols-1 gap-1 sm:grid-cols-2">
                        {groups.map((name) => {
                          const id = `grp-${rowIndex}-${channelId}-${name}`
                          const checked = row.groups.includes(name)
                          return (
                            <label
                              key={name}
                              htmlFor={id}
                              className="flex cursor-pointer items-center gap-1.5 rounded px-1 py-0.5 text-xs hover:bg-[var(--ops-state-hover)]"
                            >
                              <Checkbox
                                id={id}
                                checked={checked}
                                onCheckedChange={(v) => toggleGroup(name, !!v)}
                                disabled={disabled}
                              />
                              <span className="truncate">{name}</span>
                            </label>
                          )
                        })}
                      </div>
                    </div>
                  ))}
                </div>
              </ScrollArea>
            </div>
          )}
          {row.mode === "groups" && row.groups.length === 0 && row.channel_ids.length > 0 ? (
            <p className="text-xs text-warning">未勾选任何分组，倍率类事件不会命中</p>
          ) : null}
        </div>
      ) : null}
    </div>
  )
}
