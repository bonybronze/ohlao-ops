"use client"

import { useEffect, useState } from "react"
import {
  BookOpen,
  Check,
  CheckCircle2,
  Flame,
  ShieldAlert,
  ShieldCheck,
  Users,
  Wallet,
  X,
} from "lucide-react"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card"
import { CopyButton } from "@/components/ui/copy-button"
import { DataPagination } from "@/components/ui/data-pagination"
import { SearchInput } from "@/components/ui/search-input"
import { Switch } from "@/components/ui/switch"
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs"
import { money, relativeTime } from "@/lib/format"
import { cn } from "@/lib/utils"
import type {
  SecurityGlossaryEntry,
  SecurityOverviewResponse,
  SecurityThreatAlert,
} from "@/lib/api-types"
import { severityBadgeClass, severityLabel } from "@/features/security/shared"

export function SecurityDetailTabs({
  activeTab,
  onTabChange,
  selectedCategory,
  onClearCategory,
  data,
  filteredAlerts,
  showAcked,
  onShowAckedChange,
  ackingId,
  onToggleAck,
  updatingTrustedIP,
  onAddTrustedIP,
  onRemoveTrustedIP,
  onOpenPolicyDialog,
  glossarySearch,
  onGlossarySearchChange,
  glossaryCategory,
  onGlossaryCategoryChange,
  glossaryCategories,
  allGlossary,
  filteredGlossary,
}: {
  activeTab: string
  onTabChange: (tab: string) => void
  selectedCategory: string
  onClearCategory: () => void
  data?: SecurityOverviewResponse | null
  filteredAlerts: SecurityThreatAlert[]
  showAcked: boolean
  onShowAckedChange: (v: boolean) => void
  ackingId: number | null
  onToggleAck: (item: SecurityThreatAlert) => void
  updatingTrustedIP: string | null
  onAddTrustedIP: (ip: string) => void
  onRemoveTrustedIP: (ip: string) => void
  onOpenPolicyDialog: () => void
  glossarySearch: string
  onGlossarySearchChange: (v: string) => void
  glossaryCategory: string
  onGlossaryCategoryChange: (next: string | ((prev: string) => string)) => void
  glossaryCategories: Array<[string, number]>
  allGlossary: SecurityGlossaryEntry[]
  filteredGlossary: SecurityGlossaryEntry[]
}) {
  const [glossaryPage, setGlossaryPage] = useState(1)
  const [glossaryPageSize, setGlossaryPageSize] = useState(20)

  useEffect(() => {
    setGlossaryPage(1)
  }, [glossarySearch, glossaryCategory])

  const glossaryTotalPages = Math.max(1, Math.ceil(filteredGlossary.length / glossaryPageSize))
  const safeGlossaryPage = Math.min(glossaryPage, glossaryTotalPages)
  const pagedGlossary = filteredGlossary.slice(
    (safeGlossaryPage - 1) * glossaryPageSize,
    safeGlossaryPage * glossaryPageSize,
  )

  return (
    <Tabs value={activeTab} onValueChange={onTabChange} className="space-y-3">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <TabsList className="ops-surface h-auto flex-wrap justify-start rounded-[var(--ui-panel-radius)] border p-1 shadow-none">
          <TabsTrigger value="threats" className="gap-1.5 px-3 py-1.5 text-xs">
            <ShieldAlert className="size-3.5" />
            实时威胁与止血 ({filteredAlerts.length})
          </TabsTrigger>
          <TabsTrigger value="ips" className="gap-1.5 px-3 py-1.5 text-xs">
            <Flame className="size-3.5" />
            可疑攻击 IP 榜 ({data?.suspicious_ips?.length ?? 0})
          </TabsTrigger>
          <TabsTrigger value="finance" className="gap-1.5 px-3 py-1.5 text-xs">
            <Wallet className="size-3.5" />
            资金与支付异动 ({(data?.fund_anomalies?.length ?? 0) + (data?.payment_anomalies?.length ?? 0)})
          </TabsTrigger>
          <TabsTrigger value="register" className="gap-1.5 px-3 py-1.5 text-xs">
            <Users className="size-3.5" />
            批量注册与审计 ({(data?.bulk_registrations?.length ?? 0) + (data?.admin_audits?.length ?? 0)})
          </TabsTrigger>
          <TabsTrigger value="beginner" className="gap-1.5 px-3 py-1.5 text-xs">
            <BookOpen className="size-3.5" />
            新手体检与 Sub2API 白话百科
          </TabsTrigger>
        </TabsList>

        {selectedCategory !== "all" ? (
          <Button variant="ghost" size="sm" className="h-7 text-xs" onClick={onClearCategory}>
            清除维度筛选
          </Button>
        ) : null}
      </div>

      {/* 1. 实时威胁与止血 */}
      <TabsContent value="threats" className="space-y-2.5">
        <div className="flex items-center justify-between rounded-[var(--ui-panel-radius)] border border-border/70 bg-background/50 px-3 py-2 text-xs">
          <span className="text-muted-foreground">
            统计周期：{data?.window_label ?? "近 1 小时"} · 每 2 分钟后台静默巡检并按规则冷却推送
          </span>
          <label className="flex cursor-pointer items-center gap-2 text-muted-foreground">
            <Switch checked={showAcked} onCheckedChange={onShowAckedChange} />
            <span>显示已标记处理的历史告警</span>
          </label>
        </div>

        {filteredAlerts.length === 0 ? (
          <Card className="ops-surface rounded-[var(--ui-panel-radius)] border shadow-none">
            <CardContent className="flex items-center gap-3 py-8 text-sm text-muted-foreground">
              <CheckCircle2 className="size-5 text-success" />
              <span>当前筛选范围下暂无未处理的风险告警，防线状态健康。</span>
            </CardContent>
          </Card>
        ) : (
          <div className={cn("grid grid-cols-1 gap-2.5", filteredAlerts.length > 1 && "2xl:grid-cols-2")}>
            {filteredAlerts.map((item) => (
              <Card
                key={item.fingerprint}
                className={cn(
                  "ops-surface rounded-[var(--ui-panel-radius)] border py-0 shadow-none",
                  item.acknowledged && "opacity-65",
                )}
              >
                <CardContent className="space-y-2.5 p-4">
                  <div className="flex flex-col justify-between gap-2 sm:flex-row sm:items-start">
                    <div className="space-y-1">
                      <div className="flex flex-wrap items-center gap-2">
                        <Badge variant="outline" className={cn("shrink-0 whitespace-nowrap text-[0.75rem]", severityBadgeClass(item.severity))}>
                          {severityLabel(item.severity)}
                        </Badge>
                        <Badge variant="outline" className="shrink-0 whitespace-nowrap border-border bg-background/70 text-[0.75rem]">
                          {item.category_label}
                        </Badge>
                        <h3 className="text-sm font-semibold text-foreground">{item.title}</h3>
                        {item.acknowledged ? (
                          <Badge variant="outline" className="border-success/30 bg-success/10 text-[0.75rem] text-success">
                            已处理
                          </Badge>
                        ) : null}
                      </div>
                      <p className="text-xs text-muted-foreground">{item.summary}</p>
                    </div>
                    <div className="flex shrink-0 flex-wrap items-center gap-2">
                      <span className="text-[0.75rem] text-muted-foreground tabular-nums">
                        更新 {item.occurrence_count} 次 · {relativeTime(item.last_seen_at)}
                      </span>
                      {item.nginx_deny_snippet ? (
                        <CopyButton
                          variant="outline"
                          size="sm"
                          text={item.nginx_deny_snippet}
                          toastLabel={`已复制封禁规则：${item.nginx_deny_snippet}`}
                          label="复制封禁"
                          copiedLabel="已复制"
                          title={`复制封禁规则：${item.nginx_deny_snippet}`}
                          copiedTitle="已复制封禁规则"
                          className="h-7 gap-1 px-2 font-mono text-xs"
                        />
                      ) : null}
                      <Button
                        variant="outline"
                        size="sm"
                        className="h-7 gap-1 px-2.5 text-xs"
                        disabled={ackingId === item.id}
                        onClick={() => onToggleAck(item)}
                      >
                        <Check className="size-3.5" />
                        {item.acknowledged ? "取消已处理" : "标记已处理"}
                      </Button>
                    </div>
                  </div>

                  {(item.target_accounts?.length || item.sample_path || item.sample_user_agent || item.source_ips?.length) ? (
                    <div className="flex flex-wrap items-center gap-1.5 text-[0.75rem]">
                      {(item.target_accounts ?? []).map((acc) => {
                        const isMuted = acc.includes("不存在") || acc.includes("已禁用") || acc.includes("已删除")
                        const isKnownClientAlert = item.fingerprint.startsWith("sub2_known_client_key_burst:")
                        return (
                          <Badge
                            key={acc}
                            variant="outline"
                            className={cn(
                              "font-mono text-[0.75rem]",
                              isMuted
                                ? "border-border bg-muted/40 text-muted-foreground"
                                : isKnownClientAlert
                                  ? "border-success/35 bg-success/10 text-success"
                                  : "border-danger/35 bg-danger/10 text-danger",
                            )}
                          >
                            {isKnownClientAlert && !isMuted ? "关联用户" : "目标"}: {acc}
                          </Badge>
                        )
                      })}
                      {item.sample_path ? (
                        <Badge variant="outline" className="border-border bg-background/70 font-mono text-[0.75rem] text-muted-foreground">
                          接口: {item.sample_path}
                        </Badge>
                      ) : null}
                      {item.sample_user_agent ? (
                        <Badge variant="outline" className="border-border bg-background/70 font-mono text-[0.75rem] text-muted-foreground">
                          客户端: {item.sample_user_agent}
                        </Badge>
                      ) : null}
                      {(item.source_ips ?? []).slice(0, 4).map((sip) => (
                        <Badge key={sip} variant="outline" className="border-border/70 bg-muted/25 font-mono text-[0.75rem] text-muted-foreground">
                          IP: {sip}
                        </Badge>
                      ))}
                    </div>
                  ) : null}

                  <div className="grid grid-cols-1 gap-3 rounded-lg border border-border/60 bg-background/55 p-3 text-xs md:grid-cols-2">
                    <p className="leading-5 text-muted-foreground">{item.plain_explain}</p>
                    <p className="leading-5 text-foreground/90">{item.action_guide}</p>
                  </div>
                </CardContent>
              </Card>
            ))}
          </div>
        )}
      </TabsContent>

      {/* 2. 可疑攻击 IP 榜 */}
      <TabsContent value="ips">
        <Card className="ops-surface rounded-[var(--ui-panel-radius)] border shadow-none">
          <CardHeader className="flex flex-row flex-wrap items-center justify-between gap-2 pb-2">
            <div className="flex flex-wrap items-center gap-2">
              <CardTitle className="text-sm font-semibold">可疑来源 IP（点击复制 Nginx 封禁）</CardTitle>
              {(data?.policy?.trusted_ips ?? []).length > 0 ? (
                <Badge variant="outline" className="border-success/35 bg-success/10 text-[0.75rem] text-success">
                  白名单 {(data?.policy?.trusted_ips ?? []).length} 项
                </Badge>
              ) : null}
            </div>
            <Button variant="outline" size="sm" className="h-7 px-2.5 text-xs" onClick={onOpenPolicyDialog}>
              <ShieldCheck className="mr-1.5 size-3.5 text-success" />
              管理白名单
            </Button>
          </CardHeader>
          <CardContent className="space-y-2.5">
            {(data?.policy?.trusted_ips ?? []).length > 0 ? (
              <div className="rounded-lg border border-success/25 bg-success/5 p-2.5">
                <div className="mb-1.5 flex items-center gap-1.5 text-xs font-medium text-success">
                  <ShieldCheck className="size-3.5 shrink-0" />
                  <span>已启用可信白名单（自动跳过 401/拒绝/高频检测，本机环回默认放行）</span>
                </div>
                <div className="flex flex-wrap gap-1.5">
                  {(data?.policy?.trusted_ips ?? []).map((tip) => (
                    <Badge
                      key={tip}
                      variant="outline"
                      className="gap-1 border-success/30 bg-background/80 pr-1 font-mono text-[0.75rem] text-foreground"
                    >
                      <span>{tip}</span>
                      <button
                        type="button"
                        aria-label={`移除白名单 ${tip}`}
                        disabled={updatingTrustedIP === tip}
                        onClick={() => onRemoveTrustedIP(tip)}
                        className="rounded p-0.5 text-muted-foreground hover:bg-muted hover:text-danger disabled:opacity-50"
                      >
                        <X className="size-3" />
                      </button>
                    </Badge>
                  ))}
                </div>
              </div>
            ) : null}
            {(data?.suspicious_ips ?? []).length === 0 ? (
              <p className="py-6 text-center text-xs text-muted-foreground">当前窗口内未发现触发阈值的高风险攻击 IP。</p>
            ) : (
              (data?.suspicious_ips ?? []).map((ip) => (
                <div
                  key={ip.client_ip}
                  className="flex flex-col justify-between gap-3 rounded-lg border border-border/70 bg-background/60 p-3 md:flex-row md:items-center"
                >
                  <div className="min-w-0 space-y-1">
                    <div className="flex flex-wrap items-center gap-2">
                      <span className="font-mono text-sm font-semibold text-foreground">{ip.client_ip}</span>
                      <Badge variant="outline" className={cn("text-[0.75rem]", severityBadgeClass(ip.risk_level))}>
                        {severityLabel(ip.risk_level)}
                      </Badge>
                      {ip.status_label ? (
                        <Badge variant="outline" className="border-brand/40 bg-brand/10 text-[0.75rem] text-brand">
                          {ip.status_label}
                        </Badge>
                      ) : null}
                      {ip.ops_blocked ? (
                        <Badge variant="outline" className="border-danger/40 bg-danger/10 text-[0.75rem] text-danger">
                          OPS 已 429 封锁
                        </Badge>
                      ) : null}
                      {(ip.reasons ?? []).map((r) => (
                        <Badge key={r} variant="outline" className="border-border bg-muted/30 text-[0.75rem]">
                          {r}
                        </Badge>
                      ))}
                    </div>
                    <p className="text-xs text-muted-foreground">{ip.plain_hint}</p>
                    {(ip.known_audit_users?.length || ip.target_accounts?.length || ip.sample_path || ip.sample_user_agent) ? (
                      <div className="flex flex-wrap items-center gap-1.5 pt-0.5 text-[0.75rem]">
                        {(ip.known_audit_users ?? []).map((ku) => (
                          <Badge
                            key={`known-${ku}`}
                            variant="outline"
                            className="border-success/35 bg-success/10 font-mono text-[0.75rem] text-success"
                          >
                            关联活跃用户: {ku}
                          </Badge>
                        ))}
                        {(ip.target_accounts ?? []).map((acc) => (
                          <Badge
                            key={acc}
                            variant="outline"
                            className={cn(
                              "font-mono text-[0.75rem]",
                              acc.includes("不存在") || acc.includes("已禁用") || acc.includes("已删除")
                                ? "border-border bg-muted/35 text-muted-foreground"
                                : "border-danger/35 bg-danger/10 text-danger",
                            )}
                          >
                            目标: {acc}
                          </Badge>
                        ))}
                        {ip.sample_path ? (
                          <Badge variant="outline" className="border-border bg-background/70 font-mono text-[0.75rem] text-muted-foreground">
                            接口: {ip.sample_path}
                          </Badge>
                        ) : null}
                        {ip.sample_user_agent ? (
                          <Badge variant="outline" className="border-border bg-background/70 font-mono text-[0.75rem] text-muted-foreground">
                            UA: {ip.sample_user_agent}
                          </Badge>
                        ) : null}
                      </div>
                    ) : null}
                    <p className="font-mono text-[0.75rem] text-muted-foreground tabular-nums">
                      总命中 {ip.total_hits} · 网关拒绝 {ip.reject_hits} · 登录401 {ip.auth_401_hits}
                      {(ip.login_success_hits ?? 0) > 0 ? `（成功 ${ip.login_success_hits}）` : ""}
                      {" · "}无效 Key {ip.invalid_key_hits}
                      {(ip.disabled_key_hits ?? 0) > 0 ? `（停用 ${ip.disabled_key_hits}）` : ""}
                      {(ip.missing_key_hits ?? 0) > 0 ? `（缺Key ${ip.missing_key_hits}）` : ""}
                      {(ip.peak_hits_per_min ?? 0) > 0 ? ` · 峰值 ${ip.peak_hits_per_min}/分` : ""}
                      {(ip.active_minutes ?? 0) > 0 ? ` · 活跃 ${ip.active_minutes}分` : ""}
                      {typeof ip.historical_usage_30d === "number" && ip.historical_usage_30d > 0 ? ` · 30天正常调用 ${ip.historical_usage_30d}` : ""}
                      {(ip.distinct_key_count ?? 0) > 0 ? ` · 涉及Key ${ip.distinct_key_count}` : ""}
                      {(ip.route_families?.length ?? 0) > 0 ? ` · 路径 ${ip.route_families?.join("/")}` : ""}
                      {" · "}废弃分组 {ip.group_deleted_hits ?? 0} · 非法模型 {ip.model_not_allowed_hits ?? 0} · 接口调用 {ip.usage_requests} · 最近 {relativeTime(ip.last_seen_at)}
                    </p>
                  </div>
                  <div className="flex shrink-0 flex-wrap items-center gap-2">
                    <Button
                      variant="outline"
                      size="sm"
                      className="h-8 gap-1.5 border-success/35 text-xs text-success hover:bg-success/10 hover:text-success"
                      disabled={updatingTrustedIP === ip.client_ip}
                      onClick={() => onAddTrustedIP(ip.client_ip)}
                    >
                      <ShieldCheck className="size-3.5" />
                      {updatingTrustedIP === ip.client_ip ? "加白中..." : "加入白名单"}
                    </Button>
                    <CopyButton
                      variant="outline"
                      size="sm"
                      text={ip.nginx_deny_snippet}
                      toastLabel={`已复制封禁规则：${ip.nginx_deny_snippet}`}
                      label={ip.nginx_deny_snippet}
                      copiedLabel={ip.nginx_deny_snippet}
                      title="复制 Nginx 封禁规则"
                      copiedTitle="已复制 Nginx 封禁规则"
                      className="h-8 shrink-0 gap-1.5 font-mono text-xs text-foreground"
                    />
                  </div>
                </div>
              ))
            )}
          </CardContent>
        </Card>
      </TabsContent>

      {/* 3. 资金与支付异动 */}
      <TabsContent value="finance" className="grid grid-cols-1 gap-3 lg:grid-cols-2">
        <Card className="ops-surface rounded-[var(--ui-panel-radius)] border shadow-none">
          <CardHeader className="pb-2">
            <CardTitle className="text-sm font-semibold">资金与额度异动（调账 / 兑换 / 高耗 / 渠道耗尽）</CardTitle>
          </CardHeader>
          <CardContent className="space-y-2">
            {(data?.fund_anomalies ?? []).length === 0 ? (
              <p className="py-6 text-center text-xs text-muted-foreground">暂无异常人工调账或超额消耗记录。</p>
            ) : (
              (data?.fund_anomalies ?? []).map((item, idx) => (
                <div key={`${item.kind}-${idx}`} className="rounded-lg border border-border/70 bg-background/60 p-3 text-xs">
                  <div className="flex items-center justify-between gap-2">
                    <div className="flex items-center gap-2">
                      <Badge variant="outline" className={severityBadgeClass(item.severity)}>
                        {severityLabel(item.severity)}
                      </Badge>
                      <span className="font-semibold text-foreground">{item.subject}</span>
                    </div>
                    <span className="font-mono font-semibold text-foreground tabular-nums">{money(item.amount_usd)}</span>
                  </div>
                  <p className="mt-1 text-muted-foreground">{item.detail}</p>
                  <p className="mt-1 text-[0.75rem] text-muted-foreground">{item.plain_explain}</p>
                </div>
              ))
            )}
          </CardContent>
        </Card>

        <Card className="ops-surface rounded-[var(--ui-panel-radius)] border shadow-none">
          <CardHeader className="pb-2">
            <CardTitle className="text-sm font-semibold">支付回调、退款与高频取消刷单</CardTitle>
          </CardHeader>
          <CardContent className="space-y-2">
            {(data?.payment_anomalies ?? []).length === 0 ? (
              <p className="py-6 text-center text-xs text-muted-foreground">近期支付订单回调与退款状态平稳。</p>
            ) : (
              (data?.payment_anomalies ?? []).map((item, idx) => (
                <div key={`${item.kind}-${item.order_id ?? idx}`} className="rounded-lg border border-border/70 bg-background/60 p-3 text-xs">
                  <div className="flex items-center justify-between gap-2">
                    <div className="flex flex-wrap items-center gap-1.5">
                      <Badge variant="outline" className={severityBadgeClass(item.severity)}>
                        {item.status}
                      </Badge>
                      {item.order_id ? <span className="font-mono font-semibold">订单 #{item.order_id}</span> : null}
                      {item.client_ip ? <span className="font-mono text-muted-foreground">{item.client_ip}</span> : null}
                    </div>
                    {item.amount > 0 ? (
                      <span className="font-mono font-semibold tabular-nums">{money(item.amount)}</span>
                    ) : null}
                  </div>
                  {item.detail ? <p className="mt-1 text-muted-foreground">{item.detail}</p> : null}
                  <p className="mt-1 text-[0.75rem] text-muted-foreground">{item.plain_explain}</p>
                </div>
              ))
            )}
          </CardContent>
        </Card>
      </TabsContent>

      {/* 4. 批量注册、Key盗刷与后台审计 */}
      <TabsContent value="register" className="grid grid-cols-1 gap-3 lg:grid-cols-2">
        <Card className="ops-surface rounded-[var(--ui-panel-radius)] border shadow-none">
          <CardHeader className="pb-2">
            <CardTitle className="text-sm font-semibold">恶意批量注册 & Key 多 IP 并发盗刷</CardTitle>
          </CardHeader>
          <CardContent className="space-y-2.5">
            {(data?.bulk_registrations ?? []).map((cl) => (
              <div key={`${cl.cluster_type}-${cl.pattern}`} className="rounded-lg border border-warning/35 bg-warning/5 p-3 text-xs">
                <div className="flex items-center justify-between gap-2">
                  <span className="font-mono font-semibold text-foreground">{cl.pattern}</span>
                  <Badge variant="outline" className={severityBadgeClass(cl.severity)}>
                    批量注册 {cl.account_count} 个
                  </Badge>
                </div>
                <p className="mt-1 text-muted-foreground">{cl.plain_explain}</p>
                {cl.sample_emails && cl.sample_emails.length > 0 ? (
                  <p className="mt-1 font-mono text-[0.75rem] text-muted-foreground">样本（已脱敏）：{cl.sample_emails.join(" · ")}</p>
                ) : null}
              </div>
            ))}

            {(data?.key_abuses ?? []).map((k) => (
              <div key={k.api_key_id} className="rounded-lg border border-border/70 bg-background/60 p-3 text-xs">
                <div className="flex items-center justify-between gap-2">
                  <span className="font-semibold text-foreground">
                    API Key #{k.api_key_id}
                    {k.api_key_name ? ` (${k.api_key_name})` : ""}
                    （{k.user_email ? `${k.user_email} · #${k.user_id}` : `用户 #${k.user_id}`}）
                  </span>
                  <Badge variant="outline" className="border-warning/40 bg-warning/10 text-warning tabular-nums">
                    {k.distinct_ips} 个并发 IP · {money(k.actual_cost_usd)}
                  </Badge>
                </div>
                <p className="mt-1 text-muted-foreground">{k.plain_explain}</p>
              </div>
            ))}

            {(data?.bulk_registrations ?? []).length === 0 && (data?.key_abuses ?? []).length === 0 ? (
              <p className="py-6 text-center text-xs text-muted-foreground">未发现异常批量注册军团或单 Key 多地盗刷。</p>
            ) : null}
          </CardContent>
        </Card>

        <Card className="ops-surface rounded-[var(--ui-panel-radius)] border shadow-none">
          <CardHeader className="pb-2">
            <CardTitle className="text-sm font-semibold">Sub2API 近期高危管理操作与删 Key 审计</CardTitle>
          </CardHeader>
          <CardContent className="space-y-1.5">
            {(data?.admin_audits ?? []).length === 0 ? (
              <p className="py-6 text-center text-xs text-muted-foreground">当前窗口内暂无后台高危管理与删除记录。</p>
            ) : (
              (data?.admin_audits ?? []).slice(0, 12).map((au, idx) => (
                <div
                  key={`${au.action}-${idx}`}
                  className="flex items-center justify-between gap-2 rounded-md border border-border/60 bg-background/55 px-2.5 py-2 text-xs"
                >
                  <div className="min-w-0">
                    <div className="flex items-center gap-1.5">
                      <span className="font-medium text-foreground">{au.plain_label}</span>
                      <span className="font-mono text-[0.75rem] text-muted-foreground">{au.actor_masked || "system"}</span>
                    </div>
                    <p
                      className="truncate font-mono text-[0.75rem] text-muted-foreground"
                      title={`${au.action} · ${au.client_ip} · HTTP ${au.status_code}`}
                    >
                      {au.action} · {au.client_ip} · HTTP {au.status_code}
                    </p>
                  </div>
                  <span className="shrink-0 text-[0.75rem] text-muted-foreground">{relativeTime(au.created_at)}</span>
                </div>
              ))
            )}
          </CardContent>
        </Card>
      </TabsContent>

      {/* 5. 新手体检与 Sub2API 白话百科 */}
      <TabsContent value="beginner" className="space-y-3">
        <Card className="ops-surface rounded-[var(--ui-panel-radius)] border shadow-none">
          <CardHeader className="pb-2">
            <CardTitle className="text-sm font-semibold">新手站长 5 项安全配置自检清单</CardTitle>
          </CardHeader>
          <CardContent className="grid grid-cols-1 gap-2.5 md:grid-cols-2">
            {(data?.posture_checks ?? []).map((chk) => (
              <div key={chk.key} className="rounded-lg border border-border/70 bg-background/60 p-3 text-xs">
                <div className="flex items-center justify-between gap-2">
                  <span className="font-semibold text-foreground">{chk.title}</span>
                  <Badge
                    variant="outline"
                    className={cn(
                      "text-[0.75rem]",
                      chk.status === "pass"
                        ? "border-success/40 bg-success/10 text-success"
                        : chk.status === "warn"
                          ? "border-warning/40 bg-warning/10 text-warning"
                          : "border-danger/40 bg-danger/10 text-danger",
                    )}
                  >
                    {chk.status === "pass" ? "已达标" : chk.status === "warn" ? "建议优化" : "亟待修复"}
                  </Badge>
                </div>
                <p className="mt-1 text-foreground/90">{chk.summary}</p>
                <p className="mt-1 text-[0.75rem] text-muted-foreground">操作指引：{chk.beginner_tip}</p>
              </div>
            ))}
          </CardContent>
        </Card>

        <Card className="ops-surface rounded-[var(--ui-panel-radius)] border shadow-none">
          <CardHeader className="space-y-2.5 pb-2">
            <div className="flex flex-col gap-2 sm:flex-row sm:items-center sm:justify-between">
              <CardTitle className="flex items-center gap-2 text-sm font-semibold">
                <span>Sub2API 与常见报错术语百科</span>
                <Badge variant="outline" className="text-[0.75rem] font-normal text-muted-foreground">
                  {filteredGlossary.length === allGlossary.length
                    ? `共 ${allGlossary.length} 条`
                    : `命中 ${filteredGlossary.length} / ${allGlossary.length} 条`}
                </Badge>
              </CardTitle>
              <div className="sm:w-72">
                <SearchInput
                  value={glossarySearch}
                  onChange={onGlossarySearchChange}
                  placeholder="搜索状态码或报错，如 403 / 405 / 502 / 限流..."
                  className="w-full"
                />
              </div>
            </div>

            {glossaryCategories.length > 0 ? (
              <div className="flex flex-wrap items-center gap-1.5">
                <button
                  type="button"
                  onClick={() => onGlossaryCategoryChange("all")}
                  className={cn(
                    "rounded-full border px-2.5 py-0.5 text-[0.75rem] transition-colors",
                    glossaryCategory === "all"
                      ? "border-primary bg-primary text-primary-foreground"
                      : "border-border bg-muted/25 text-muted-foreground hover:text-foreground",
                  )}
                >
                  全部 ({allGlossary.length})
                </button>
                {glossaryCategories.map(([cat, count]) => (
                  <button
                    key={cat}
                    type="button"
                    onClick={() => onGlossaryCategoryChange((prev) => (prev === cat ? "all" : cat))}
                    className={cn(
                      "rounded-full border px-2.5 py-0.5 text-[0.75rem] transition-colors",
                      glossaryCategory === cat
                        ? "border-primary bg-primary text-primary-foreground"
                        : "border-border bg-muted/25 text-muted-foreground hover:text-foreground",
                    )}
                  >
                    {cat} ({count})
                  </button>
                ))}
              </div>
            ) : null}
          </CardHeader>
          <CardContent className="space-y-3">
            <div className="grid grid-cols-1 gap-2.5 md:grid-cols-2">
              {pagedGlossary.length > 0 ? (
                pagedGlossary.map((g) => (
                  <div key={g.term} className="flex flex-col justify-between rounded-lg border border-border/70 bg-background/60 p-3 text-xs">
                    <div>
                      <div className="flex flex-wrap items-center justify-between gap-2">
                        <span className="font-mono font-semibold text-foreground">{g.term}</span>
                        <Badge variant="outline" className="border-border bg-muted/30 text-[0.75rem]">
                          {g.category}
                        </Badge>
                      </div>
                      <p className="mt-1 font-medium text-foreground">{g.plain_title}</p>
                      <p className="mt-1 leading-5 text-muted-foreground">{g.explanation}</p>
                    </div>
                    <p className="mt-2 border-t border-border/50 pt-1.5 text-[0.75rem] text-brand">
                      处置建议：{g.action_tip}
                    </p>
                  </div>
                ))
              ) : (
                <div className="col-span-full flex flex-col items-center justify-center gap-2 rounded-lg border border-dashed border-border/70 py-8 text-xs text-muted-foreground">
                  <p>未找到匹配的报错码或术语，可试试「403」「405」「502」或「余额」。</p>
                  <Button
                    type="button"
                    size="sm"
                    variant="outline"
                    className="h-7 px-2.5 text-xs"
                    onClick={() => {
                      onGlossarySearchChange("")
                      onGlossaryCategoryChange("all")
                    }}
                  >
                    重置筛选
                  </Button>
                </div>
              )}
            </div>
            {filteredGlossary.length > glossaryPageSize ? (
              <DataPagination
                page={safeGlossaryPage}
                pageSize={glossaryPageSize}
                total={filteredGlossary.length}
                pageSizeOptions={[10, 20, 50]}
                onPageChange={setGlossaryPage}
                onPageSizeChange={(next) => {
                  setGlossaryPageSize(next)
                  setGlossaryPage(1)
                }}
                itemLabel="条术语"
                className="px-0"
              />
            ) : null}
          </CardContent>
        </Card>
      </TabsContent>
    </Tabs>
  )
}
