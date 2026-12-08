"use client"

import { useEffect, useRef, useState, type ReactNode } from "react"
import { toast } from "sonner"
import { BrainCircuit, KeyRound, Play, RefreshCw, RotateCcw, Save } from "lucide-react"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card"
import { Input } from "@/components/ui/input"
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select"
import { Switch } from "@/components/ui/switch"
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table"
import { apiFetch } from "@/lib/api"
import { relativeTime } from "@/lib/format"
import { cn } from "@/lib/utils"
import type {
  AIAdvisorAuthority,
  OHLaoAIAdvisorConfig,
  OHLaoAIAdvisorEvaluationResult,
  OHLaoAIAdvisorRecommendation,
  OHLaoAIAdvisorRun,
  OHLaoAIAdvisorTestResult,
} from "@/lib/api-types"
import { type AIAdvisorDraft, type ConfirmFn } from "@/features/scheduler/shared"

export function AIAdvisorPanel({
  snapshot,
  loading,
  confirm,
  onChanged,
}: {
  snapshot: OHLaoAIAdvisorConfig | null
  loading: boolean
  confirm?: ConfirmFn
  onChanged: () => void
}) {
  const [draft, setDraft] = useState<AIAdvisorDraft>(() => aiAdvisorToDraft(snapshot))
  const [saving, setSaving] = useState(false)
  const [testing, setTesting] = useState(false)
  const [evaluating, setEvaluating] = useState(false)
  const [applyingKey, setApplyingKey] = useState<string | null>(null)
  const [clearAPIKey, setClearAPIKey] = useState(false)
  const [result, setResult] = useState<OHLaoAIAdvisorEvaluationResult | null>(null)
  const current = aiAdvisorToDraft(snapshot)
  const dirty = JSON.stringify(draft) !== JSON.stringify(current) || clearAPIKey
  const busy = loading || saving || testing || evaluating || applyingKey !== null
  const latestResult = result ?? snapshot?.last_run?.result ?? null
  const latestRun = snapshot?.last_run
  const missingConfig = draft.enabled && (!draft.base_url.trim() || !draft.model.trim())

  const draftRef = useRef(draft)
  draftRef.current = draft
  const clearAPIKeyRef = useRef(clearAPIKey)
  clearAPIKeyRef.current = clearAPIKey
  const syncedDraftJsonRef = useRef<string>(JSON.stringify(aiAdvisorToDraft(snapshot)))

  useEffect(() => {
    if (snapshot?.last_run?.result) setResult(snapshot.last_run.result)
    const next = aiAdvisorToDraft(snapshot)
    const nextJson = JSON.stringify(next)
    if (nextJson === syncedDraftJsonRef.current) return
    const currentDraftJson = JSON.stringify(draftRef.current)
    // 用户正在编辑表单或准备清除密钥时，不被后台轮询覆写草稿
    if (clearAPIKeyRef.current || (currentDraftJson !== syncedDraftJsonRef.current && currentDraftJson !== nextJson)) {
      return
    }
    syncedDraftJsonRef.current = nextJson
    if (currentDraftJson !== nextJson) {
      setDraft(next)
      setClearAPIKey(false)
    }
  }, [snapshot])

  function updateDraft(patch: Partial<AIAdvisorDraft>) {
    setDraft((prev) => ({ ...prev, ...patch }))
  }

  function resetDraft() {
    const next = aiAdvisorToDraft(snapshot)
    syncedDraftJsonRef.current = JSON.stringify(next)
    setDraft(next)
    setClearAPIKey(false)
  }

  function numericValue(value: string, fallback: number) {
    const parsed = Number(value)
    return Number.isFinite(parsed) ? parsed : fallback
  }

  async function save() {
    if (!dirty) return
    if (missingConfig) {
      toast.error("开启 AI 增强需要先填写 Base URL 和模型")
      return
    }
    setSaving(true)
    try {
      const saved = await apiFetch<OHLaoAIAdvisorConfig>("/ohlao/scheduler/ai-advisor", {
        method: "PUT",
        body: JSON.stringify({
          enabled: draft.enabled,
          auto_schedule: draft.auto_schedule,
          base_url: draft.base_url.trim(),
          model: draft.model.trim(),
          api_key: draft.api_key,
          clear_api_key: clearAPIKey,
          authority: draft.authority,
          interval_minutes: numericValue(draft.interval_minutes, 5),
          timeout_seconds: numericValue(draft.timeout_seconds, 30),
          max_output_tokens: numericValue(draft.max_output_tokens, 800),
          daily_token_budget: numericValue(draft.daily_token_budget, 500000),
          confidence_threshold: Math.min(1, Math.max(0.5, numericValue(draft.confidence_threshold, 0.75))),
        }),
      })
      const next = aiAdvisorToDraft(saved)
      syncedDraftJsonRef.current = JSON.stringify(next)
      setDraft(next)
      setClearAPIKey(false)
      onChanged()
      toast.success("AI 顾问配置已保存")
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "AI 配置保存失败")
    } finally {
      setSaving(false)
    }
  }

  async function testConnection() {
    if (clearAPIKey) {
      toast.error("清除密钥后请先保存，再测试连接")
      return
    }
    setTesting(true)
    try {
      const tested = await apiFetch<OHLaoAIAdvisorTestResult>("/ohlao/scheduler/ai-advisor/test", {
        method: "POST",
        body: JSON.stringify({
          base_url: draft.base_url.trim(),
          model: draft.model.trim(),
          api_key: draft.api_key,
          timeout_seconds: numericValue(draft.timeout_seconds, 30),
        }),
      })
      toast.success(`AI 连接正常 · ${tested.latency_ms}ms${tested.response_model ? ` · ${tested.response_model}` : ""}`)
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "AI 连接测试失败")
    } finally {
      setTesting(false)
    }
  }

  async function evaluateNow() {
    if (!draft.enabled) {
      toast.error("请先开启 AI 增强")
      return
    }
    if (!snapshot?.api_key_configured) {
      toast.error("请先保存 AI API Key，再开始评估")
      return
    }
    setEvaluating(true)
    try {
      const run = await apiFetch<OHLaoAIAdvisorRun>("/ohlao/scheduler/ai-advisor/evaluate", {
        method: "POST",
      })
      setResult(run.result ?? null)
      onChanged()
      const recommendationCount = Array.isArray(run.result?.recommendations) ? run.result.recommendations.length : 0
      toast.success(run.result ? `评估完成 · ${recommendationCount} 条建议` : "评估完成")
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "AI 评估失败")
    } finally {
      setEvaluating(false)
    }
  }

  async function applyRecommendation(item: OHLaoAIAdvisorRecommendation) {
    const key = `${item.account_id}-${item.action}`
    if (confirm) {
      const ok = await confirm({
        title: `采纳 AI 建议：${item.account_name || `#${item.account_id}`}？`,
        description: `动作：${aiAdvisorActionLabel(item.action)}${item.target_priority != null ? ` · 目标优先级 P${item.target_priority}` : ""}。${item.reason || ""}`,
        confirmLabel: "确认执行",
        destructive: item.action === "pause_candidate",
      })
      if (!ok) return
    }
    setApplyingKey(key)
    try {
      await apiFetch("/ohlao/scheduler/ai-advisor/apply", {
        method: "POST",
        body: JSON.stringify({
          account_id: item.account_id,
          action: item.action,
          target_priority: item.target_priority,
          reason: item.reason,
        }),
      })
      onChanged()
      toast.success(`已执行建议：${item.account_name || `#${item.account_id}`}`)
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "采纳执行失败")
    } finally {
      setApplyingKey(null)
    }
  }

  return (
    <Card className="border border-border shadow-none">
      <CardHeader className="flex flex-col gap-3 pb-3 xl:flex-row xl:items-center xl:justify-between">
        <div className="flex min-w-0 items-center gap-2.5">
          <BrainCircuit className="size-4 shrink-0 text-muted-foreground" />
          <div className="min-w-0">
            <CardTitle className="text-base font-semibold">AI 增强补充</CardTitle>
          </div>
        </div>
        <div className="flex flex-wrap items-center gap-2">
          <Badge variant="outline" className={draft.enabled ? "border-success/30 text-success" : "text-muted-foreground"}>
            AI 增强 {draft.enabled ? "已开启" : "已关闭"}
          </Badge>
          <Badge variant="outline" className={snapshot?.api_key_configured ? "border-success/30 text-success" : "text-muted-foreground"}>
            {snapshot?.api_key_configured ? "密钥已配置" : "未配置密钥"}
          </Badge>
          <Button type="button" variant="outline" size="sm" className="gap-1.5" onClick={resetDraft} disabled={!dirty || busy}>
            <RotateCcw className="size-3.5" />
            恢复当前
          </Button>
          <Button type="button" variant="outline" size="sm" className="gap-1.5" onClick={save} disabled={!dirty || busy || missingConfig} title={missingConfig ? "开启 AI 增强需先填写 Base URL 和模型" : undefined}>
            <Save className="size-3.5" />
            {saving ? "保存中" : "保存配置"}
          </Button>
        </div>
      </CardHeader>
      <CardContent className="space-y-3">
        <div className="grid gap-2 md:grid-cols-2">
          <section className={cn("flex min-h-16 items-center justify-between gap-4 rounded-[var(--ui-radius)] border px-3 py-2.5", draft.enabled ? "border-primary/30 bg-primary/5" : "border-border/60")}>
            <div className="min-w-0">
              <p className="text-sm font-medium text-foreground">启用 AI 诊断建议</p>
              <p className="mt-0.5 text-[0.75rem] text-muted-foreground">按需诊断并逐条确认执行</p>
            </div>
            <Switch checked={draft.enabled} disabled={busy} onCheckedChange={(enabled) => updateDraft({ enabled })} aria-label="启用 AI 增强" />
          </section>
          <section className={cn("flex min-h-16 items-center justify-between gap-4 rounded-[var(--ui-radius)] border px-3 py-2.5", draft.auto_schedule ? "border-warning/40 bg-warning/5" : "border-border/60")}>
            <div className="min-w-0">
              <p className="text-sm font-medium text-foreground">定时自动诊断（默认关闭）</p>
              <p className="mt-0.5 text-[0.75rem] text-muted-foreground">按周期自动评估，默认关闭省 Token</p>
            </div>
            <Switch checked={draft.auto_schedule} disabled={busy || !draft.enabled} onCheckedChange={(auto_schedule) => updateDraft({ auto_schedule })} aria-label="定时自动诊断" />
          </section>
        </div>

        <div className="grid grid-cols-1 gap-2 md:grid-cols-2 xl:grid-cols-3">
          <AIAdvisorField label="Base URL" hint="例如 https://api.openai.com/v1">
            <Input
              value={draft.base_url}
              onChange={(event) => updateDraft({ base_url: event.target.value })}
              disabled={busy}
              autoComplete="off"
              className={cn("h-8 font-mono text-xs", missingConfig && !draft.base_url.trim() && "border-danger/60 focus-visible:ring-danger/30")}
            />
          </AIAdvisorField>
          <AIAdvisorField label="模型" hint="按你的兼容网关实际模型填写">
            <Input
              value={draft.model}
              onChange={(event) => updateDraft({ model: event.target.value })}
              disabled={busy}
              autoComplete="off"
              className={cn("h-8 font-mono text-xs", missingConfig && !draft.model.trim() && "border-danger/60 focus-visible:ring-danger/30")}
            />
          </AIAdvisorField>
          <AIAdvisorField label="API Key" hint={snapshot?.api_key_configured ? "留空保持已保存密钥" : "仅写入 OPS 密文存储"}>
            <div className="flex gap-1.5">
              <Input
                type="password"
                value={draft.api_key}
                onChange={(event) => {
                  setClearAPIKey(false)
                  updateDraft({ api_key: event.target.value })
                }}
                disabled={busy}
                autoComplete="new-password"
                placeholder={snapshot?.api_key_configured ? "已配置，留空不变" : "sk-..."}
                className="h-8 min-w-0 flex-1 font-mono text-xs"
              />
              {snapshot?.api_key_configured ? (
                <Button
                  type="button"
                  variant={clearAPIKey ? "destructive" : "outline"}
                  size="icon-sm"
                  title="清除已保存密钥"
                  onClick={() => setClearAPIKey((value) => !value)}
                  disabled={busy}
                >
                  <KeyRound className="size-3.5" />
                </Button>
              ) : null}
            </div>
          </AIAdvisorField>
        </div>

        <div className="grid grid-cols-1 gap-2 md:grid-cols-2 xl:grid-cols-5">
          <AIAdvisorNumberField label="AI 评估间隔（分钟）" value={draft.interval_minutes} disabled={busy} onChange={(interval_minutes) => updateDraft({ interval_minutes })} />
          <AIAdvisorNumberField label="超时（秒）" value={draft.timeout_seconds} disabled={busy} onChange={(timeout_seconds) => updateDraft({ timeout_seconds })} />
          <AIAdvisorNumberField label="输出 token" value={draft.max_output_tokens} disabled={busy} onChange={(max_output_tokens) => updateDraft({ max_output_tokens })} />
          <AIAdvisorNumberField label="每日 token 上限" value={draft.daily_token_budget} disabled={busy} onChange={(daily_token_budget) => updateDraft({ daily_token_budget })} />
          <AIAdvisorField
            label="执行权限"
            hint={snapshot?.effective_authority === "guarded_auto" ? "受控自动调权已激活" : "受控自动模式受安全护栏约束"}
          >
            <Select
              value={draft.authority}
              disabled={busy}
              onValueChange={(value) => updateDraft({ authority: value as AIAdvisorAuthority })}
            >
              <SelectTrigger className="h-8 text-xs" aria-label="AI 执行权限"><SelectValue /></SelectTrigger>
              <SelectContent>
                <SelectItem value="advisory">仅建议 (advisory)</SelectItem>
                <SelectItem value="approval">待人工采纳 (approval)</SelectItem>
                <SelectItem value="guarded_auto">受控自动调权 (guarded_auto)</SelectItem>
              </SelectContent>
            </Select>
          </AIAdvisorField>
        </div>

        <div className="flex flex-wrap items-end justify-between gap-2 rounded-md border border-border/70 bg-background/60 p-2.5">
          <div className="flex flex-wrap items-center gap-3 text-xs text-muted-foreground">
            <span>置信度门槛</span>
            <Input
              type="number"
              min={0.5}
              max={1}
              step={0.01}
              value={draft.confidence_threshold}
              onChange={(event) => updateDraft({ confidence_threshold: event.target.value })}
              disabled={busy}
              className="h-8 w-24 font-mono text-xs"
            />
            <span>今日 {snapshot?.daily_tokens_used ?? 0} / {snapshot?.daily_token_budget ?? numericValue(draft.daily_token_budget, 500000)} tokens</span>
            {latestRun ? <span>最近 {relativeTime(latestRun.started_at)}</span> : <span>尚无评估记录</span>}
          </div>
          <div className="flex flex-wrap items-center gap-1.5">
            <Button type="button" variant="outline" size="sm" className="gap-1.5" onClick={testConnection} disabled={busy}>
              <KeyRound className={cn("size-3.5", testing && "animate-pulse motion-reduce:animate-none")} />
              {testing ? "测试中" : "测试连接"}
            </Button>
            <Button type="button" size="sm" className="gap-1.5" onClick={evaluateNow} disabled={busy || !draft.enabled || !snapshot?.api_key_configured}>
              <Play className={cn("size-3.5", evaluating && "animate-pulse motion-reduce:animate-none")} />
              {evaluating ? "评估中" : "立即评估"}
            </Button>
          </div>
        </div>

        {latestResult ? <AIAdvisorResult result={latestResult} applyingKey={applyingKey} onApply={applyRecommendation} /> : null}
        {latestRun?.error_message ? <div className="rounded-md border border-danger/30 bg-danger/5 px-3 py-2 text-xs text-danger">{latestRun.error_message}</div> : null}
      </CardContent>
    </Card>
  )
}

export function AIAdvisorField({ label, hint, children }: { label: string; hint?: string; children: ReactNode }) {
  return (
    <label className="min-w-0 space-y-1">
      <span className="block text-[0.75rem] font-medium text-foreground">{label}</span>
      {children}
      {hint ? <span className="block truncate text-[0.75rem] text-muted-foreground" title={hint}>{hint}</span> : null}
    </label>
  )
}

export function AIAdvisorNumberField({ label, value, disabled, onChange }: { label: string; value: string; disabled: boolean; onChange: (value: string) => void }) {
  return (
    <AIAdvisorField label={label}>
      <Input type="number" value={value} onChange={(event) => onChange(event.target.value)} disabled={disabled} className="h-8 font-mono text-xs" />
    </AIAdvisorField>
  )
}

function canApplyAIRecommendation(item: OHLaoAIAdvisorRecommendation) {
  switch (item.action) {
    case "prioritize":
    case "deprioritize":
    case "adjust_priority":
      return item.target_priority != null
    case "pause_candidate":
    case "recover_candidate":
      return true
    default:
      return false
  }
}

export function AIAdvisorResult({
  result,
  applyingKey,
  onApply,
}: {
  result: OHLaoAIAdvisorEvaluationResult
  applyingKey?: string | null
  onApply?: (item: OHLaoAIAdvisorRecommendation) => void
}) {
  const recommendations = Array.isArray(result.recommendations) ? result.recommendations : []
  const overallConfidence = Number.isFinite(result.confidence) ? Math.round(result.confidence * 100) : 0
  return (
    <div className="overflow-hidden rounded-[var(--ui-radius)] border border-border/70">
      <div className="flex flex-wrap items-center justify-between gap-2 border-b border-border/70 bg-background/60 px-3 py-2">
        <div className="min-w-0">
          <p className="text-xs font-medium">{result.summary || "AI 评估完成"}</p>
          <p className="mt-0.5 text-[0.75rem] text-muted-foreground">
            整体置信度 {overallConfidence}% ·{" "}
            {result.automatic_actions_applied ? "已按安全护栏自动下发部分建议，高风险动作仍需人工确认" : "建议由人工确认后执行"}
          </p>
        </div>
        <div className="flex flex-wrap items-center gap-1.5">
          {result.automatic_actions_applied ? (
            <Badge variant="outline" className="border-primary/40 text-primary">已自动下发调权</Badge>
          ) : null}
          <Badge variant="outline" className="text-muted-foreground">{recommendations.length} 条建议</Badge>
        </div>
      </div>
      {recommendations.length > 0 ? (
        <div className="max-h-64 overflow-auto">
          <Table className="w-full min-w-[900px] table-fixed" ariaLabel="AI 调度建议列表">
            <colgroup>
              <col className="w-[17%]" />
              <col className="w-[16%]" />
              <col className="w-[12%]" />
              <col className="w-[10%]" />
              <col className="w-[32%]" />
              <col className="w-[13%]" />
            </colgroup>
            <TableHeader className="bg-muted/35">
              <TableRow>
                <TableHead>账号</TableHead>
                <TableHead>动作</TableHead>
                <TableHead>目标优先级</TableHead>
                <TableHead>置信度</TableHead>
                <TableHead>原因</TableHead>
                <TableHead className="text-right">操作</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {recommendations.map((item) => {
                const key = `${item.account_id}-${item.action}`
                const applicable = canApplyAIRecommendation(item)
                const itemConfidence = Number.isFinite(item.confidence) ? Math.round(item.confidence * 100) : 0
                return (
                  <TableRow key={key}>
                    <TableCell className="truncate text-sm font-medium text-foreground" title={item.account_name}>{item.account_name || `#${item.account_id}`}</TableCell>
                    <TableCell><Badge variant="outline" className={cn("text-xs", item.eligible ? "border-success/30 text-success" : "text-muted-foreground")}>{aiAdvisorActionLabel(item.action)}</Badge></TableCell>
                    <TableCell className="font-mono text-sm">{item.target_priority ?? "-"}</TableCell>
                    <TableCell className="font-mono text-sm">{itemConfidence}%</TableCell>
                    <TableCell className="whitespace-normal text-xs leading-5 text-muted-foreground" title={item.reason}>{item.reason || "-"}</TableCell>
                    <TableCell className="text-right">
                      {applicable && onApply ? (
                        <Button
                          type="button"
                          variant="outline"
                          size="sm"
                          className="h-8 px-2.5 text-xs"
                          disabled={applyingKey !== null && applyingKey !== undefined}
                          onClick={() => onApply(item)}
                        >
                          {applyingKey === key ? "执行中" : "采纳执行"}
                        </Button>
                      ) : (
                        <span className="text-xs text-muted-foreground">—</span>
                      )}
                    </TableCell>
                  </TableRow>
                )
              })}
            </TableBody>
          </Table>
        </div>
      ) : <p className="px-3 py-3 text-xs text-muted-foreground">本轮没有可展示的账号建议。</p>}
    </div>
  )
}

export function aiAdvisorToDraft(snapshot: OHLaoAIAdvisorConfig | null): AIAdvisorDraft {
  return {
    enabled: snapshot?.enabled ?? false,
    auto_schedule: snapshot?.auto_schedule ?? false,
    base_url: snapshot?.base_url ?? "https://api.openai.com/v1",
    model: snapshot?.model ?? "gpt-4.1-mini",
    api_key: "",
    authority: snapshot?.authority ?? "advisory",
    interval_minutes: String(snapshot?.interval_minutes ?? 5),
    timeout_seconds: String(snapshot?.timeout_seconds ?? 30),
    max_output_tokens: String(snapshot?.max_output_tokens ?? 800),
    daily_token_budget: String(snapshot?.daily_token_budget ?? 500000),
    confidence_threshold: String(snapshot?.confidence_threshold ?? 0.75),
  }
}

export function aiAdvisorActionLabel(action: string) {
  switch (action) {
    case "prioritize": return "提高优先级"
    case "deprioritize": return "降低优先级"
    case "adjust_priority": return "微调规则优先级"
    case "pause_candidate": return "临停候选"
    case "recover_candidate": return "恢复候选"
    case "observe": return "观察"
    default: return "保持"
  }
}
