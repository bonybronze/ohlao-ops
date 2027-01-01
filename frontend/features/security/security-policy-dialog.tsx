import { useEffect, useState } from "react"
import { Bell } from "lucide-react"
import { Button } from "@/components/ui/button"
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
import type { SecurityPolicy } from "@/lib/api-types"

export function SecurityPolicyDialog({
  open,
  onOpenChange,
  policy,
  saving,
  onSave,
}: {
  open: boolean
  onOpenChange: (open: boolean) => void
  policy: SecurityPolicy | null | undefined
  saving: boolean
  onSave: (draft: SecurityPolicy, trustedIPsText: string) => Promise<void>
}) {
  const [draft, setDraft] = useState<SecurityPolicy | null>(null)
  const [trustedIPsText, setTrustedIPsText] = useState("")

  useEffect(() => {
    if (!open || !policy) return
    setDraft({ ...policy })
    setTrustedIPsText((policy.trusted_ips ?? []).join("\n"))
  }, [open, policy])

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent placement="top" stickyLayout className="w-[calc(100vw-2rem)] sm:max-w-2xl">
        <DialogHeader className="shrink-0 border-b border-border/65 px-5 py-4 pr-10">
          <DialogTitle className="flex items-center gap-2">
            <Bell className="size-4" />
            安全防护阈值与多渠道报警策略
          </DialogTitle>
          <DialogDescription>
            命中高危项后通过已配置通知渠道推送告警。
          </DialogDescription>
        </DialogHeader>

        <DialogBody>
        {draft ? (
          <div className="space-y-4 text-xs">
            <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
              <div className="flex items-center justify-between rounded-lg border border-border p-3">
                <div>
                  <p className="font-medium text-foreground">启用定时安全巡检</p>
                  <p className="text-xs text-muted-foreground">每 2 分钟只读检查全部风险维度</p>
                </div>
                <Switch
                  aria-label="启用定时安全巡检"
                  checked={draft.enabled}
                  onCheckedChange={(v) => setDraft({ ...draft, enabled: v })}
                />
              </div>
              <div className="flex items-center justify-between rounded-lg border border-border p-3">
                <div>
                  <p className="font-medium text-foreground">自动多渠道推送报警</p>
                  <p className="text-xs text-muted-foreground">发现高危风险主动向手机发通知</p>
                </div>
                <Switch
                  aria-label="自动多渠道推送报警"
                  checked={draft.auto_notify}
                  onCheckedChange={(v) => setDraft({ ...draft, auto_notify: v })}
                />
              </div>
            </div>

            <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
              <div className="grid gap-1.5">
                <Label>最低触发报警等级</Label>
                <Select
                  value={draft.notify_min_severity}
                  onValueChange={(v) =>
                    setDraft({
                      ...draft,
                      notify_min_severity: v as SecurityPolicy["notify_min_severity"],
                    })
                  }
                >
                  <SelectTrigger>
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value="critical">仅严重（减少打扰）</SelectItem>
                    <SelectItem value="high">高危及以上（推荐）</SelectItem>
                    <SelectItem value="warning">全部预警及以上</SelectItem>
                  </SelectContent>
                </Select>
              </div>
              <div className="grid gap-1.5">
                <Label htmlFor="sec-cooldown">同指纹告警冷却时间（分钟）</Label>
                <Input
                  id="sec-cooldown"
                  type="number"
                  value={draft.cooldown_minutes}
                  onChange={(e) => setDraft({ ...draft, cooldown_minutes: Number(e.target.value) || 15 })}
                />
              </div>
              <div className="grid gap-1.5">
                <Label htmlFor="sec-cpu">服务器 CPU 警戒 (%)</Label>
                <Input
                  id="sec-cpu"
                  type="number"
                  value={draft.cpu_percent_threshold}
                  onChange={(e) => setDraft({ ...draft, cpu_percent_threshold: Number(e.target.value) || 85 })}
                />
              </div>
              <div className="grid gap-1.5">
                <Label htmlFor="sec-qps">DDoS QPS 突增阈值</Label>
                <Input
                  id="sec-qps"
                  type="number"
                  value={draft.qps_anomaly_threshold}
                  onChange={(e) => setDraft({ ...draft, qps_anomaly_threshold: Number(e.target.value) || 80 })}
                />
              </div>
              <div className="grid gap-1.5">
                <Label htmlFor="sec-401">单 IP 401 爆破阈值（次）</Label>
                <Input
                  id="sec-401"
                  type="number"
                  value={draft.brute_force_401_threshold}
                  onChange={(e) => setDraft({ ...draft, brute_force_401_threshold: Number(e.target.value) || 60 })}
                />
              </div>
              <div className="grid gap-1.5">
                <Label htmlFor="sec-key">单 IP 无效 Key 试探阈值</Label>
                <Input
                  id="sec-key"
                  type="number"
                  value={draft.invalid_key_reject_threshold}
                  onChange={(e) => setDraft({ ...draft, invalid_key_reject_threshold: Number(e.target.value) || 80 })}
                />
              </div>
              <div className="grid gap-1.5">
                <Label htmlFor="sec-reg">同域批量注册预警阈值</Label>
                <Input
                  id="sec-reg"
                  type="number"
                  value={draft.bulk_register_domain_threshold}
                  onChange={(e) => setDraft({ ...draft, bulk_register_domain_threshold: Number(e.target.value) || 5 })}
                />
              </div>
              <div className="grid gap-1.5">
                <Label htmlFor="sec-multiip">单 Key 多 IP 并发盗刷阈值</Label>
                <Input
                  id="sec-multiip"
                  type="number"
                  value={draft.key_multi_ip_threshold}
                  onChange={(e) => setDraft({ ...draft, key_multi_ip_threshold: Number(e.target.value) || 5 })}
                />
              </div>
            </div>

            <div className="grid gap-1.5">
              <Label htmlFor="sec-trusted-ips">可信 IP / 网段白名单（每行一个 IP 或 CIDR）</Label>
              <Textarea
                id="sec-trusted-ips"
                rows={3}
                value={trustedIPsText}
                onChange={(e) => setTrustedIPsText(e.target.value)}
                placeholder={"例如：\n198.51.100.10\n10.0.0.0/8"}
                className="font-mono text-xs"
              />
              <p className="text-xs text-muted-foreground">
                命中白名单或本机环回地址的流量将自动跳过登录 401 爆破、入口拒绝与单 IP 突发检测。
              </p>
            </div>
          </div>
        ) : null}
        </DialogBody>

        <DialogFooter className="shrink-0 border-t border-border/65 px-5 py-3">
          <Button variant="outline" onClick={() => onOpenChange(false)}>
            取消
          </Button>
          <Button onClick={() => draft && void onSave(draft, trustedIPsText)} disabled={saving || !draft}>
            {saving ? "保存中..." : "保存策略"}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
