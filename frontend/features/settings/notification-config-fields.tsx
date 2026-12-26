import { ExternalLink } from "lucide-react"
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
import { cn } from "@/lib/utils"
import type { NotificationChannelType } from "@/lib/api-types"
import type { ConfigState } from "./notification-form-helpers"

export interface ConfigFieldsProps {
  type: NotificationChannelType
  cfg: ConfigState
  updateCfg: (patch: Partial<ConfigState>) => void
  disabled: boolean
  isEdit: boolean
}

export function ConfigFields({ type, cfg, updateCfg, disabled, isEdit }: ConfigFieldsProps) {
  const hint = isEdit ? (
    <p className="text-xs text-muted-foreground">编辑模式下留空保留原值</p>
  ) : null

  if (type === "telegram") {
    return (
      <div className="space-y-2 rounded-lg border border-border p-3">
        <p className="text-xs font-medium text-muted-foreground">Telegram</p>
        <div className="grid grid-cols-1 gap-2 sm:grid-cols-2">
          <div className="space-y-1.5">
            <Label htmlFor="tg-token">Bot Token</Label>
            <Input
              id="tg-token"
              type="password"
              placeholder="123456:ABC-..."
              value={cfg.bot_token}
              onChange={(e) => updateCfg({ bot_token: e.target.value })}
              required={!isEdit}
              disabled={disabled}
            />
          </div>
          <div className="space-y-1.5">
            <Label htmlFor="tg-chat">Chat ID</Label>
            <Input
              id="tg-chat"
              placeholder="-1001234567890 或 @channelname"
              value={cfg.chat_id}
              onChange={(e) => updateCfg({ chat_id: e.target.value })}
              required={!isEdit}
              disabled={disabled}
            />
          </div>
        </div>
        {hint}
      </div>
    )
  }

  if (type === "webhook") {
    return (
      <div className="space-y-2 rounded-lg border border-border p-3">
        <p className="text-xs font-medium text-muted-foreground">Webhook</p>
        <div className="space-y-1.5">
          <Label htmlFor="wh-url">URL</Label>
          <Input
            id="wh-url"
            placeholder="https://example.com/hook"
            value={cfg.url}
            onChange={(e) => updateCfg({ url: e.target.value })}
            required={!isEdit}
            disabled={disabled}
          />
        </div>
        <div className="grid grid-cols-1 gap-2 sm:grid-cols-3">
          <div className="space-y-1.5">
            <Label htmlFor="wh-method">Method</Label>
            <Select
              value={cfg.method || "POST"}
              onValueChange={(v) => updateCfg({ method: v })}
              disabled={disabled}
            >
              <SelectTrigger id="wh-method">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value="POST">POST</SelectItem>
                <SelectItem value="PUT">PUT</SelectItem>
              </SelectContent>
            </Select>
          </div>
          <div className="space-y-1.5 sm:col-span-2">
            <Label htmlFor="wh-headers">Headers (JSON, 可选)</Label>
            <Input
              id="wh-headers"
              placeholder='{"X-Ops-Notify-Token":"..."} 或 {"Authorization":"Bearer ..."}'
              value={cfg.headers}
              onChange={(e) => updateCfg({ headers: e.target.value })}
              disabled={disabled}
            />
          </div>
        </div>
        <div className="space-y-1.5">
          <Label htmlFor="wh-payload-format">推送格式</Label>
          <Select
            value={cfg.payload_format || "default"}
            onValueChange={(v) =>
              updateCfg({ payload_format: v as ConfigState["payload_format"] })
            }
            disabled={disabled}
          >
            <SelectTrigger id="wh-payload-format">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value="default">标准事件 JSON（默认）</SelectItem>
              <SelectItem value="ops_bot">通用运维 Bot（兼容 /api/v1/ops/notify）</SelectItem>
              <SelectItem value="custom_json">自定义 JSON 模板</SelectItem>
            </SelectContent>
          </Select>
        </div>

        {cfg.payload_format === "ops_bot" ? (
          <div className="grid grid-cols-1 gap-2 rounded-md border border-border/70 bg-muted/20 p-2.5 sm:grid-cols-2">
            <div className="space-y-1">
              <Label htmlFor="wh-source" className="text-xs">来源标识（可选）</Label>
              <Input
                id="wh-source"
                placeholder="ops"
                value={cfg.source}
                onChange={(e) => updateCfg({ source: e.target.value })}
                disabled={disabled}
              />
            </div>
            <div className="space-y-1">
              <Label htmlFor="wh-bot-mode" className="text-xs">播报模式</Label>
              <Select
                value={cfg.bot_mode || "direct"}
                onValueChange={(v) => updateCfg({ bot_mode: v as "direct" | "persona" })}
                disabled={disabled}
              >
                <SelectTrigger id="wh-bot-mode">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="direct">直推原始告警（direct）</SelectItem>
                  <SelectItem value="persona">拟人转写播报（persona）</SelectItem>
                </SelectContent>
              </Select>
            </div>
            <div className="space-y-1">
              <Label htmlFor="wh-bot-channel" className="text-xs">目标通道（可选）</Label>
              <Input
                id="wh-bot-channel"
                placeholder="留空走机器人默认目标"
                value={cfg.bot_channel}
                onChange={(e) => updateCfg({ bot_channel: e.target.value })}
                disabled={disabled}
              />
            </div>
            <div className="space-y-1">
              <Label htmlFor="wh-bot-target" className="text-xs">目标会话 ID（可选）</Label>
              <Input
                id="wh-bot-target"
                placeholder="例如群号或 Chat ID，留空走默认"
                value={cfg.bot_target}
                onChange={(e) => updateCfg({ bot_target: e.target.value })}
                disabled={disabled}
              />
            </div>
          </div>
        ) : null}

        {cfg.payload_format === "custom_json" ? (
          <div className="space-y-1.5">
            <Label htmlFor="wh-body-tpl">JSON 模板</Label>
            <textarea
              id="wh-body-tpl"
              rows={4}
              placeholder='{"title":"{{title}}","content":"{{body}}","level":"{{severity}}"}'
              value={cfg.body_template}
              onChange={(e) => updateCfg({ body_template: e.target.value })}
              disabled={disabled}
              className="w-full rounded-md border border-input bg-background px-3 py-2 font-mono text-xs outline-none focus-visible:ring-1 focus-visible:ring-[var(--ops-state-focus)]"
            />
            <p className="text-xs text-muted-foreground">
              支持占位符：<code className="font-mono">{"{{event}}"}</code>、<code className="font-mono">{"{{severity}}"}</code>、<code className="font-mono">{"{{title}}"}</code>、<code className="font-mono">{"{{body}}"}</code>、<code className="font-mono">{"{{source}}"}</code>（已自动 JSON 转义）。
            </p>
          </div>
        ) : null}
        {hint}
      </div>
    )
  }

  if (type === "email") {
    return (
      <div className="space-y-2 rounded-lg border border-border p-3">
        <p className="text-xs font-medium text-muted-foreground">Email (SMTP)</p>
        <div className="grid grid-cols-1 gap-2 sm:grid-cols-3">
          <div className="space-y-1.5 sm:col-span-2">
            <Label htmlFor="em-host">Host</Label>
            <Input
              id="em-host"
              placeholder="smtp.example.com"
              value={cfg.host}
              onChange={(e) => updateCfg({ host: e.target.value })}
              required={!isEdit}
              disabled={disabled}
            />
          </div>
          <div className="space-y-1.5">
            <Label htmlFor="em-port">Port</Label>
            <Input
              id="em-port"
              type="number"
              placeholder="465"
              value={cfg.port}
              onChange={(e) => updateCfg({ port: e.target.value })}
              required={!isEdit}
              disabled={disabled}
            />
          </div>
        </div>
        <div className="grid grid-cols-1 gap-2 sm:grid-cols-2">
          <div className="space-y-1.5">
            <Label htmlFor="em-user">Username</Label>
            <Input
              id="em-user"
              value={cfg.username}
              onChange={(e) => updateCfg({ username: e.target.value })}
              disabled={disabled}
            />
          </div>
          <div className="space-y-1.5">
            <Label htmlFor="em-pass">Password</Label>
            <Input
              id="em-pass"
              type="password"
              value={cfg.password}
              onChange={(e) => updateCfg({ password: e.target.value })}
              disabled={disabled}
            />
          </div>
        </div>
        <div className="grid grid-cols-1 gap-2 sm:grid-cols-2">
          <div className="space-y-1.5">
            <Label htmlFor="em-from">From</Label>
            <Input
              id="em-from"
              placeholder="alert@example.com"
              value={cfg.from}
              onChange={(e) => updateCfg({ from: e.target.value })}
              required={!isEdit}
              disabled={disabled}
            />
          </div>
          <div className="space-y-1.5">
            <Label htmlFor="em-to">To (逗号分隔多个)</Label>
            <Input
              id="em-to"
              placeholder="a@x.com, b@x.com"
              value={cfg.to}
              onChange={(e) => updateCfg({ to: e.target.value })}
              required={!isEdit}
              disabled={disabled}
            />
          </div>
        </div>
        <div className="flex items-center justify-between">
          <Label htmlFor="em-tls" className="text-sm font-normal">
            隐式 TLS (一般 465 端口开启)
          </Label>
          <Switch
            id="em-tls"
            checked={cfg.use_tls}
            onCheckedChange={(v) => updateCfg({ use_tls: v })}
            disabled={disabled}
          />
        </div>
        {hint}
      </div>
    )
  }

  if (type === "pushplus") {
    return (
      <div className="space-y-2 rounded-lg border border-border p-3">
        <p className="text-xs font-medium text-muted-foreground">PushPlus（微信推送）</p>
        <div className="space-y-1.5">
          <Label htmlFor="pp-token">Token</Label>
          <Input
            id="pp-token"
            type="password"
            placeholder="粘贴 PushPlus 的 Token"
            value={cfg.pushplus_token}
            onChange={(e) => updateCfg({ pushplus_token: e.target.value })}
            required={!isEdit}
            disabled={disabled}
            autoComplete="off"
          />
          <p className="text-xs text-muted-foreground">
            只需要填写 Token。还没有？{" "}
            <a
              href="https://www.pushplus.plus/"
              target="_blank"
              rel="noreferrer"
              className="inline-flex items-center gap-0.5 font-medium text-primary underline underline-offset-2 hover:opacity-80"
            >
              打开 PushPlus 获取 Token
              <ExternalLink className="size-3" />
            </a>
            （微信扫码登录后复制）
          </p>
        </div>
        {hint}
      </div>
    )
  }

  if (type === "serverchan") {
    return (
      <div className="space-y-2 rounded-lg border border-border p-3">
        <p className="text-xs font-medium text-muted-foreground">Server酱（微信推送）</p>
        <div className="space-y-1.5">
          <Label htmlFor="sc-sendkey">SendKey</Label>
          <Input
            id="sc-sendkey"
            type="password"
            placeholder="粘贴 Server酱的 SendKey"
            value={cfg.serverchan_sendkey}
            onChange={(e) => updateCfg({ serverchan_sendkey: e.target.value })}
            required={!isEdit}
            disabled={disabled}
            autoComplete="off"
          />
          <p className="text-xs text-muted-foreground">
            只需要填写 SendKey。还没有？{" "}
            <a
              href="https://sct.ftqq.com/"
              target="_blank"
              rel="noreferrer"
              className="inline-flex items-center gap-0.5 font-medium text-primary underline underline-offset-2 hover:opacity-80"
            >
              打开 Server酱获取 SendKey
              <ExternalLink className="size-3" />
            </a>
            （微信扫码登录后复制）
          </p>
        </div>
        {hint}
      </div>
    )
  }

  // wecom / dingtalk / feishu
  const supportsSecret = type === "dingtalk" || type === "feishu"
  return (
    <div className="space-y-2 rounded-lg border border-border p-3">
      <p className="text-xs font-medium text-muted-foreground">
        {type === "wecom" ? "企业微信" : type === "dingtalk" ? "钉钉" : "飞书"}
      </p>
      <div className={cn("grid grid-cols-1 gap-2", supportsSecret && "sm:grid-cols-[minmax(0,1.4fr)_minmax(0,1fr)]")}>
        <div className="space-y-1.5">
          <Label htmlFor="wb-url">Webhook URL</Label>
          <Input
            id="wb-url"
            value={cfg.webhook_url}
            onChange={(e) => updateCfg({ webhook_url: e.target.value })}
            required={!isEdit}
            disabled={disabled}
          />
        </div>
        {supportsSecret ? (
          <div className="space-y-1.5">
            <Label htmlFor="wb-secret">Secret (可选, HMAC 签名)</Label>
            <Input
              id="wb-secret"
              type="password"
              value={cfg.secret}
              onChange={(e) => updateCfg({ secret: e.target.value })}
              disabled={disabled}
            />
          </div>
        ) : null}
      </div>
      {hint}
    </div>
  )
}

