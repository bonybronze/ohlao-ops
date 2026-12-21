"use client"

import { useEffect, useState, type FormEvent } from "react"
import { HelpCircle, LogIn, Wifi } from "lucide-react"
import { toast } from "sonner"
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
import { Button } from "@/components/ui/button"
import { Textarea } from "@/components/ui/textarea"
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select"
import { Switch } from "@/components/ui/switch"
import {
  Popover,
  PopoverContent,
  PopoverTrigger,
} from "@/components/ui/popover"
import type { Channel, ChannelType, ChannelWalletDupWarning, CredentialMode, RechargeMultiplierMode } from "@/lib/api-types"
import { apiFetch } from "@/lib/api"
import { useTriggerRefresh } from "@/lib/refresh-context"
import { useCaptchaConfigs } from "@/lib/queries"
import { testUnsavedLoginStream } from "@/lib/sync-stream"
import { cn } from "@/lib/utils"

interface ChannelFormDialogProps {
  open: boolean
  onOpenChange: (v: boolean) => void
  /** 编辑模式时传入；为空表示新增 */
  channel?: Channel | null
  /** 仅手动单条新建成功时回调，用于列表定位与高亮 */
  onCreated?: (created: Channel) => void
}

export function formatRatePreviewValue(value: number, maxDecimals = 6): string {
  if (!Number.isFinite(value)) return "0.00"
  const factor = 10 ** maxDecimals
  const rounded = Math.round(value * factor) / factor
  return rounded.toLocaleString("en-US", {
    minimumFractionDigits: 2,
    maximumFractionDigits: maxDecimals,
    useGrouping: false,
  })
}

/**
 * FormState 是表单的所有可编辑字段。
 *
 * password 字段在 token 模式下不展示；
 * token 字段（cookie / user_id / access_token）在 password 模式下不展示。
 * 这些状态对应保留在内存里，方便用户来回切换不丢失输入。
 */
interface FormState {
  name: string
  type: ChannelType
  site_url: string
  external_recharge_url: string
  usage_stats_path: string
  url_aliases: string
  assigned_key_ids: string
  username: string
  sort_order: string
  password: string
  login_extra_params: string

  credential_mode: CredentialMode
  // NewAPI 免登录模式：api_key（免登录 0 会话） / access_token（系统访问令牌） / cookie
  newapi_token_kind: "api_key" | "access_token" | "cookie"
  newapi_api_key: string
  newapi_cookie: string
  newapi_access_token: string
  newapi_user_id: string
  // Sub2API 免登录模式：api_key（免登录 0 会话） / access_token（JWT）
  sub2api_token_kind: "api_key" | "access_token"
  sub2api_api_key: string
  sub2api_access_token: string
  sub2api_refresh_token: string
  // 第三方媒体开放 API：仅需一把开放 API 密钥，无访问令牌和分组倍率
  third_party_media_api_key: string
  // Ollama Cloud：官方 API Key（Bearer），仅采集 /api/balance
  ollama_api_key: string
  // 通用标准协议（api_compat）：OpenAI / Anthropic / Gemini 模型目录 + 可选自定义 JSON 余额接口
  api_compat_api_key: string
  api_compat_protocol: "auto" | "openai" | "anthropic" | "gemini"
  api_compat_models_path: string
  api_compat_balance_path: string
  api_compat_balance_method: "GET" | "POST"
  api_compat_balance_json_path: string
  api_compat_balance_auth_header: string
  api_compat_balance_cookie: string
  api_compat_balance_body: string
  // 第三方中转开放 API：sk-... 普通密钥 + 选填 sk-mgmt-... 管理密钥
  third_party_relay_api_key: string
  third_party_relay_mgmt_key: string

  balance_threshold: string
  recharge_multiplier: string
  recharge_multiplier_mode: RechargeMultiplierMode
  discount_rate: string
  quota_cny_rate: string
  non_beijing_day_reset: boolean
  monitor_enabled: boolean
  turnstile_enabled: boolean
  ignore_announcements: boolean
  subscription_enabled: boolean
  proxy_enabled: boolean
  captcha_config_id: string // "" 表示不绑定
}

function initialState(c?: Channel | null): FormState {
  const rechargeMultiplierMode = c?.recharge_multiplier_mode === "multiply" ? "multiply" : "divide"
  const detectedNewAPIKind: FormState["newapi_token_kind"] =
    c?.token_kind === "api_key"
      ? "api_key"
      : c?.token_kind === "access_token"
        ? "access_token"
        : c?.token_kind === "cookie"
          ? "cookie"
          : c
            ? "cookie"
            : "api_key"
  const detectedSub2Kind: FormState["sub2api_token_kind"] =
    c?.token_kind === "access_token" ? "access_token" : "api_key"
  return {
    name: c?.name ?? "",
    type: c?.type ?? "sub2api",
    site_url: c?.site_url ?? "",
    external_recharge_url: c?.external_recharge_url ?? "",
    usage_stats_path: c?.usage_stats_path ?? (c?.type === "newapi" ? "/api/log/self/stat" : ""),
    url_aliases: (c?.url_aliases ?? []).join("\n"),
    assigned_key_ids: (c?.assigned_key_ids ?? []).join(", "),
    username: c?.username ?? "",
    sort_order: c?.sort_order != null ? String(c.sort_order) : "1",
    password: "",
    login_extra_params: c?.login_extra_params ?? "",
    credential_mode: c?.credential_mode ?? "password",
    newapi_token_kind: detectedNewAPIKind,
    newapi_api_key: "",
    newapi_cookie: "",
    newapi_access_token: "",
    newapi_user_id: c?.type === "newapi" ? (c.user_id ?? "") : "",
    sub2api_token_kind: detectedSub2Kind,
    sub2api_api_key: "",
    sub2api_access_token: "",
    sub2api_refresh_token: "",
    third_party_media_api_key: "",
    ollama_api_key: "",
    api_compat_api_key: "",
    api_compat_protocol: "auto",
    api_compat_models_path: "",
    api_compat_balance_path: "",
    api_compat_balance_method: "GET",
    api_compat_balance_json_path: "",
    api_compat_balance_auth_header: "",
    api_compat_balance_cookie: "",
    api_compat_balance_body: "",
    third_party_relay_api_key: "",
    third_party_relay_mgmt_key: "",
    balance_threshold: c?.balance_threshold != null ? String(c.balance_threshold) : "0",
    recharge_multiplier: c?.recharge_multiplier != null ? String(c.recharge_multiplier) : "",
    recharge_multiplier_mode: rechargeMultiplierMode,
    discount_rate: c?.discount_rate != null && c.discount_rate > 0 ? String(c.discount_rate) : "1",
    quota_cny_rate: c?.quota_cny_rate != null && c.quota_cny_rate > 0 ? String(c.quota_cny_rate) : "",
    non_beijing_day_reset: c?.non_beijing_day_reset ?? false,
    monitor_enabled: c?.monitor_enabled ?? true,
    turnstile_enabled: c?.turnstile_enabled ?? false,
    ignore_announcements: c?.ignore_announcements ?? false,
    subscription_enabled: c?.subscription_enabled ?? false,
    proxy_enabled: c?.proxy_enabled ?? false,
    captcha_config_id: c?.captcha_config_id != null ? String(c.captcha_config_id) : "",
  }
}

import { normalizeSecretInput } from "@/lib/form-parsers"

/**
 * buildTokenCredential 把当前表单里的 API Key / Token 字段序列化成后端期望的 JSON 字符串。
 * 字段命名与 channel/service.go 里的 NewAPITokenCredential / Sub2APITokenCredential 对齐。
 */
function buildTokenCredential(form: FormState): string {
  if (form.type === "third_party_media") {
    return JSON.stringify({
      api_key: normalizeSecretInput(form.third_party_media_api_key),
    })
  }
  if (form.type === "ollama") {
    return JSON.stringify({
      api_key: normalizeSecretInput(form.ollama_api_key),
    })
  }
  if (form.type === "third_party_relay") {
    const mgmtKey = normalizeSecretInput(form.third_party_relay_mgmt_key)
    return JSON.stringify({
      api_key: normalizeSecretInput(form.third_party_relay_api_key),
      ...(mgmtKey ? { management_key: mgmtKey } : {}),
    })
  }
  if (form.type === "api_compat") {
    const modelsPath = form.api_compat_models_path.trim()
    const balancePath = form.api_compat_balance_path.trim()
    const balanceJsonPath = form.api_compat_balance_json_path.trim()
    const balanceAuthHeader = form.api_compat_balance_auth_header.trim()
    const balanceCookie = form.api_compat_balance_cookie.replace(/[\u200B-\u200D\uFEFF]/g, "").trim()
    const balanceBody = form.api_compat_balance_body.trim()
    return JSON.stringify({
      api_key: normalizeSecretInput(form.api_compat_api_key),
      protocol: form.api_compat_protocol || "auto",
      ...(modelsPath ? { models_path: modelsPath } : {}),
      ...(balancePath
        ? {
            balance_path: balancePath,
            balance_method: form.api_compat_balance_method || "GET",
            balance_json_path: balanceJsonPath,
            ...(balanceAuthHeader ? { balance_auth_header: balanceAuthHeader } : {}),
            ...(balanceCookie ? { balance_cookie: balanceCookie } : {}),
            ...(form.api_compat_balance_method === "POST" && balanceBody ? { balance_body: balanceBody } : {}),
          }
        : {}),
    })
  }
  if (form.type === "newapi") {
    if (form.newapi_token_kind === "api_key") {
      return JSON.stringify({
        api_key: normalizeSecretInput(form.newapi_api_key),
      })
    }
    if (form.newapi_token_kind === "access_token") {
      return JSON.stringify({
        access_token: normalizeSecretInput(form.newapi_access_token),
        user_id: form.newapi_user_id.trim(),
      })
    }
    return JSON.stringify({
      cookie: form.newapi_cookie.replace(/[\u200B-\u200D\uFEFF]/g, "").trim(),
      user_id: form.newapi_user_id.trim(),
    })
  }
  if (form.sub2api_token_kind === "api_key") {
    return JSON.stringify({
      api_key: normalizeSecretInput(form.sub2api_api_key),
    })
  }
  const refreshToken = normalizeSecretInput(form.sub2api_refresh_token)
  return JSON.stringify({
    access_token: normalizeSecretInput(form.sub2api_access_token),
    ...(refreshToken ? { refresh_token: refreshToken } : {}),
  })
}

function validateExternalRechargeURLInput(raw: string): string {
  const value = raw.trim()
  if (!value) return ""
  try {
    const parsed = new URL(value)
    if ((parsed.protocol !== "http:" && parsed.protocol !== "https:") || !parsed.host) {
      throw new Error("invalid")
    }
    return value
  } catch {
    throw new Error("外部充值 / 买卡密地址必须是有效的 http(s):// 链接")
  }
}

function normalizeURLAliasLines(value: string): string[] {
  const aliases: string[] = []
  const seen = new Set<string>()
  for (const part of value.replace(/[\u200B-\u200D\uFEFF]/g, "").split(/[\n,;，；、]+/)) {
    const alias = part.trim().replace(/\/+$/, "")
    if (!alias) continue
    const key = alias.toLowerCase()
    if (seen.has(key)) continue
    seen.add(key)
    aliases.push(alias)
  }
  return aliases
}

export function ChannelFormDialog({ open, onOpenChange, channel, onCreated }: ChannelFormDialogProps) {
  const [form, setForm] = useState<FormState>(() => initialState(channel))
  const [submitting, setSubmitting] = useState(false)
  const [testingConnection, setTestingConnection] = useState(false)
  const [testingLogin, setTestingLogin] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const [dupWarnings, setDupWarnings] = useState<ChannelWalletDupWarning[]>([])
  const [dupSignature, setDupSignature] = useState("")
  const refresh = useTriggerRefresh()
  const captchas = useCaptchaConfigs(open)

  // 打开 / 切换目标渠道时重置表单。
  useEffect(() => {
    if (open) {
      setForm(initialState(channel))
      setError(null)
      setDupWarnings([])
      setDupSignature("")
    }
  }, [open, channel])

  const isEdit = !!channel
  const isTokenMode = form.credential_mode === "token"
  const isTokenOnlyType =
    form.type === "third_party_media" || form.type === "ollama" || form.type === "api_compat" || form.type === "third_party_relay"
  const directKey = isTokenOnlyType || (isTokenMode &&
    (form.type === "newapi" ? form.newapi_token_kind : form.sub2api_token_kind) === "api_key")
  const supportsSubscription = form.type === "sub2api"
  const typeChanged = isEdit && form.type !== channel?.type
  // 编辑模式下，若 credential_mode 没变，token / password 都可以留空表示不修改。
  const modeChanged = isEdit && form.credential_mode !== (channel?.credential_mode ?? "password")
  const existingNewAPIUserID =
    isEdit && !typeChanged && channel?.type === "newapi" ? (channel.user_id ?? "").trim() : ""

  function buildUnsavedLoginTestBody() {
    const siteURL = form.site_url.trim()
    if (!siteURL) throw new Error("请先填写连接器地址")

    const sortOrder = Number(form.sort_order)
    if (!Number.isInteger(sortOrder)) {
      throw new Error("排序必须是整数")
    }

    const loginExtraParams = isTokenMode ? "" : form.login_extra_params.trim()
    if (loginExtraParams) {
      let parsed: unknown
      try {
        parsed = JSON.parse(loginExtraParams)
      } catch {
        throw new Error("附加表单参数 JSON 格式错误")
      }
      if (!parsed || Array.isArray(parsed) || typeof parsed !== "object") {
        throw new Error("附加表单参数必须是 JSON 对象")
      }
    }

    let tokenCredential = ""
    if (isTokenMode) {
      if (form.type === "third_party_media") {
        const apiKey = form.third_party_media_api_key.trim()
        const shouldSendCredential = !isEdit || modeChanged || typeChanged || !!apiKey
        if (!apiKey && shouldSendCredential) {
          throw new Error("第三方媒体免登录模式必须填写开放 API 密钥")
        }
        if (shouldSendCredential) tokenCredential = buildTokenCredential(form)
      } else if (form.type === "ollama") {
        const apiKey = form.ollama_api_key.trim()
        const shouldSendCredential = !isEdit || modeChanged || typeChanged || !!apiKey
        if (!apiKey && shouldSendCredential) {
          throw new Error("Ollama Cloud 免登录模式必须填写官方 API Key")
        }
        if (shouldSendCredential) tokenCredential = buildTokenCredential(form)
      } else if (form.type === "third_party_relay") {
        const apiKey = form.third_party_relay_api_key.trim()
        const mgmtKey = form.third_party_relay_mgmt_key.trim()
        const shouldSendCredential = !isEdit || modeChanged || typeChanged || !!apiKey || !!mgmtKey
        if (!apiKey && shouldSendCredential) {
          throw new Error("第三方中转免登录模式必须填写 API Key（sk-...）；修改管理密钥时也需同时填写 API Key")
        }
        if (shouldSendCredential) tokenCredential = buildTokenCredential(form)
      } else if (form.type === "api_compat") {
        const apiKey = form.api_compat_api_key.trim()
        const hasCustomFields = Boolean(
          form.api_compat_models_path.trim() ||
          form.api_compat_balance_path.trim() ||
          form.api_compat_balance_json_path.trim() ||
          form.api_compat_balance_auth_header.trim() ||
          form.api_compat_balance_cookie.trim() ||
          form.api_compat_protocol !== "auto",
        )
        const shouldSendCredential = !isEdit || modeChanged || typeChanged || !!apiKey || hasCustomFields
        if (!apiKey && shouldSendCredential) {
          throw new Error("通用协议模式必须填写 API Key（编辑时修改协议或自定义余额配置需同时重新填写 API Key）")
        }
        if (form.api_compat_balance_path.trim() && !form.api_compat_balance_json_path.trim()) {
          throw new Error("填写自定义余额接口时，必须指定余额 JSON 字段路径（例如 data.balance）")
        }
        if (shouldSendCredential) tokenCredential = buildTokenCredential(form)
      } else if (form.type === "newapi") {
        if (form.newapi_token_kind === "api_key") {
          const apiKey = form.newapi_api_key.trim()
          const shouldSendCredential = !isEdit || modeChanged || typeChanged || !!apiKey
          if (!apiKey && shouldSendCredential) {
            throw new Error("请填写 NewAPI API Key (sk-...)")
          }
          if (shouldSendCredential) tokenCredential = buildTokenCredential(form)
        } else {
          const credField =
            form.newapi_token_kind === "access_token"
              ? form.newapi_access_token.trim()
              : form.newapi_cookie.trim()
          const userID = form.newapi_user_id.trim()
          const userIDChanged = isEdit ? userID !== existingNewAPIUserID : userID !== ""
          const shouldSendCredential =
            !isEdit || modeChanged || typeChanged || !!credField || userIDChanged
          if (!credField && shouldSendCredential) {
            throw new Error(
              form.newapi_token_kind === "access_token"
                ? "NewAPI 免登录模式必须填写系统访问令牌"
                : "NewAPI 免登录模式必须填写 Cookie",
            )
          }
          if (!userID && shouldSendCredential) {
            throw new Error("NewAPI Cookie / 系统访问令牌模式必须填写 User ID")
          }
          if (shouldSendCredential) tokenCredential = buildTokenCredential(form)
        }
      } else if (form.sub2api_token_kind === "api_key") {
        const apiKey = form.sub2api_api_key.trim()
        const shouldSendCredential = !isEdit || modeChanged || typeChanged || !!apiKey
        if (!apiKey && shouldSendCredential) {
          throw new Error("请填写 Sub2API API Key (sk-...)")
        }
        if (shouldSendCredential) tokenCredential = buildTokenCredential(form)
      } else {
        const hasCredentialInput = !!(
          form.sub2api_access_token.trim() || form.sub2api_refresh_token.trim()
        )
        const shouldSendCredential = !isEdit || modeChanged || typeChanged || hasCredentialInput
        if (!form.sub2api_access_token.trim() && shouldSendCredential) {
          throw new Error("Sub2API JWT 模式必须填写 Access Token")
        }
        if (shouldSendCredential) tokenCredential = buildTokenCredential(form)
      }
    } else {
      if (!form.username.trim()) throw new Error("请先填写账号 / 邮箱")
      if (!form.password && (!isEdit || modeChanged || typeChanged)) {
        throw new Error("切换平台或账号密码模式时必须填写密码")
      }
    }

    const useCaptcha = !isTokenMode && form.turnstile_enabled
    const captchaConfigID =
      useCaptcha && form.captcha_config_id ? Number(form.captcha_config_id) : null
    if (useCaptcha && captchaConfigID == null) {
      throw new Error("启用 Turnstile 时必须选择一个打码 provider")
    }

    return {
      ...(channel ? { channel_id: channel.id } : {}),
      name: form.name.trim() || "未保存渠道",
      type: form.type,
      site_url: siteURL,
      username: form.username,
      sort_order: sortOrder,
      credential_mode: form.credential_mode,
      login_extra_params: loginExtraParams,
      password: isTokenMode ? "" : form.password,
      token_credential: isTokenMode ? tokenCredential : "",
      balance_threshold: 0,
      recharge_multiplier: 0,
      recharge_multiplier_mode: form.recharge_multiplier_mode,
      discount_rate: Number(form.discount_rate.trim() || "1") || 1,
      ...(form.quota_cny_rate.trim() ? { quota_cny_rate: Number(form.quota_cny_rate.trim()) } : {}),
      non_beijing_day_reset: form.non_beijing_day_reset,
      monitor_enabled: form.monitor_enabled,
      turnstile_enabled: !isTokenMode && form.turnstile_enabled,
      ignore_announcements: form.ignore_announcements,
      subscription_enabled: supportsSubscription && form.subscription_enabled,
      proxy_enabled: form.proxy_enabled,
      captcha_config_id: captchaConfigID,
    }
  }

  async function handleTestConnection() {
    const siteURL = form.site_url.trim()
    if (!siteURL) {
      toast.error("请先填写连接器地址")
      return
    }
    setTestingConnection(true)
    try {
      const result = await apiFetch<{
        ok: boolean
        status?: number
        latency_ms: number
        url: string
        error?: string
      }>("/channels/test-connection", {
        method: "POST",
        body: JSON.stringify({ site_url: siteURL }),
      })
      if (result.ok) {
        toast.success(`连接正常：HTTP ${result.status ?? "-"} · ${result.latency_ms}ms`)
      } else {
        toast.error(result.error || `连接异常：HTTP ${result.status ?? "-"}`)
      }
    } catch (e) {
      const err = e as Error
      toast.error(err.message || "测试连接失败")
    } finally {
      setTestingConnection(false)
    }
  }

  async function handleTestLogin() {
    setTestingLogin(true)
    try {
      let sawError = false
      let lastMessage = ""
      const onEvent = (ev: { stage: string; ok?: boolean; message?: string }) => {
        lastMessage = ev.message || lastMessage
        if (ev.stage === "error" || ev.ok === false) sawError = true
      }
      await testUnsavedLoginStream({
        body: buildUnsavedLoginTestBody(),
        onEvent,
      })
      if (sawError) {
        toast.error(lastMessage || "测试登录失败")
      } else {
        toast.success(lastMessage || "登录测试已通过")
      }
    } catch (e) {
      const err = e as Error
      toast.error(err.message || "测试登录失败")
    } finally {
      setTestingLogin(false)
    }
  }

  async function submitChannel(opts?: { forceMonitorDisabled?: boolean; disableOtherIDs?: number[]; skipDupCheck?: boolean }) {
    setError(null)
    setSubmitting(true)
    try {
      const threshold = Number(form.balance_threshold)
      if (!Number.isFinite(threshold) || threshold < 0) {
        throw new Error("余额阈值必须是非负数")
      }
      const sortOrder = Number(form.sort_order)
      if (!Number.isInteger(sortOrder)) {
        throw new Error("排序必须是整数")
      }
      let rechargeMultiplier = 0
      const rechargeMultiplierText = form.recharge_multiplier.trim()
      if (rechargeMultiplierText) {
        rechargeMultiplier = Number(rechargeMultiplierText)
        if (!Number.isFinite(rechargeMultiplier) || rechargeMultiplier <= 0) {
          throw new Error("充值倍率必须大于 0，或留空跟随上游")
        }
      }
      const discountRate = Number(form.discount_rate.trim() || "1")
      if (!Number.isFinite(discountRate) || discountRate < 0.01 || discountRate > 2) {
        throw new Error("采购折扣系数必须在 0.01 到 2 之间")
      }
      let quotaCNYRate: number | undefined
      const quotaCNYText = form.quota_cny_rate.trim()
      if (quotaCNYText) {
        quotaCNYRate = Number(quotaCNYText)
        if (!Number.isFinite(quotaCNYRate) || quotaCNYRate < 0.001 || quotaCNYRate > 100) {
          throw new Error("1 刀换算人民币汇率必须在 0.001 到 100 之间，或留空跟随默认")
        }
      }
      const loginExtraParams = isTokenMode ? "" : form.login_extra_params.trim()
      const urlAliases = normalizeURLAliasLines(form.url_aliases)
      const ids = directKey ? [] : form.assigned_key_ids.trim().split(/[，,\s]+/).filter(Boolean)
      if (ids.some((id) => !/^[1-9]\d*$/.test(id) || !Number.isSafeInteger(Number(id))) ||
          (!directKey && form.assigned_key_ids.trim() && ids.length === 0)) {
        throw new Error("请填写上游 Key 的数字 ID，多个 ID 用逗号分隔")
      }
      const assignedKeyIDs = [...new Set(ids.map(Number))]
      if (loginExtraParams) {
        let parsed: unknown
        try {
          parsed = JSON.parse(loginExtraParams)
        } catch {
          throw new Error("附加表单参数 JSON 格式错误")
        }
        if (!parsed || Array.isArray(parsed) || typeof parsed !== "object") {
          throw new Error("附加表单参数必须是 JSON 对象")
        }
      }

      // API Key / Token 模式：按所选子类型组装后端 JSON
      let tokenCredential = ""
      const externalRechargeURL = validateExternalRechargeURLInput(form.external_recharge_url)
      if (isTokenMode) {
        if (form.type === "third_party_media") {
          const apiKey = form.third_party_media_api_key.trim()
          if (!isEdit || modeChanged || typeChanged || apiKey) {
            if (!apiKey) throw new Error("第三方媒体免登录模式必须填写开放 API 密钥")
            tokenCredential = buildTokenCredential(form)
          }
        } else if (form.type === "ollama") {
          const apiKey = form.ollama_api_key.trim()
          if (!isEdit || modeChanged || typeChanged || apiKey) {
            if (!apiKey) throw new Error("Ollama Cloud 免登录模式必须填写官方 API Key")
            tokenCredential = buildTokenCredential(form)
          }
        } else if (form.type === "third_party_relay") {
          const apiKey = form.third_party_relay_api_key.trim()
          const mgmtKey = form.third_party_relay_mgmt_key.trim()
          if (!isEdit || modeChanged || typeChanged || apiKey || mgmtKey) {
            if (!apiKey) throw new Error("第三方中转免登录模式必须填写 API Key（sk-...）；修改管理密钥时也需同时填写 API Key")
            tokenCredential = buildTokenCredential(form)
          }
        } else if (form.type === "api_compat") {
          const apiKey = form.api_compat_api_key.trim()
          const hasCustomFields = Boolean(
            form.api_compat_models_path.trim() ||
            form.api_compat_balance_path.trim() ||
            form.api_compat_balance_json_path.trim() ||
            form.api_compat_balance_auth_header.trim() ||
            form.api_compat_balance_cookie.trim() ||
            form.api_compat_protocol !== "auto",
          )
          if (!isEdit || modeChanged || typeChanged || apiKey || hasCustomFields) {
            if (!apiKey) throw new Error("通用协议模式必须填写 API Key（编辑时修改协议或自定义余额配置需同时重新填写 API Key）")
            if (form.api_compat_balance_path.trim() && !form.api_compat_balance_json_path.trim()) {
              throw new Error("填写自定义余额接口时，必须指定余额 JSON 字段路径（例如 data.balance）")
            }
            tokenCredential = buildTokenCredential(form)
          }
        } else if (form.type === "newapi") {
          if (form.newapi_token_kind === "api_key") {
            const apiKey = form.newapi_api_key.trim()
            if (!isEdit || modeChanged || typeChanged || apiKey) {
              if (!apiKey) throw new Error("请填写 NewAPI API Key (sk-...)")
              tokenCredential = buildTokenCredential(form)
            }
          } else {
            const credField =
              form.newapi_token_kind === "access_token"
                ? form.newapi_access_token.trim()
                : form.newapi_cookie.trim()
            const userID = form.newapi_user_id.trim()
            const userIDChanged = isEdit ? userID !== existingNewAPIUserID : userID !== ""
            if (!isEdit || modeChanged || typeChanged || credField || userIDChanged) {
              if (!credField) {
                throw new Error(
                  form.newapi_token_kind === "access_token"
                    ? "NewAPI 免登录模式必须填写系统访问令牌"
                    : "NewAPI 免登录模式必须填写 Cookie",
                )
              }
              if (!userID) throw new Error("NewAPI Cookie / 系统访问令牌模式必须填写 User ID")
              tokenCredential = buildTokenCredential(form)
            }
          }
        } else if (form.sub2api_token_kind === "api_key") {
          const apiKey = form.sub2api_api_key.trim()
          if (!isEdit || modeChanged || typeChanged || apiKey) {
            if (!apiKey) throw new Error("请填写 Sub2API API Key (sk-...)")
            tokenCredential = buildTokenCredential(form)
          }
        } else {
          if (!isEdit || modeChanged || typeChanged || form.sub2api_access_token || form.sub2api_refresh_token) {
            if (!form.sub2api_access_token.trim())
              throw new Error("Sub2API JWT 模式必须填写 Access Token")
            tokenCredential = buildTokenCredential(form)
          }
        }
      }

      // 打码 provider 只在 password 模式 + 启用 Turnstile 时生效
      const useCaptcha = !isTokenMode && form.turnstile_enabled
      const captchaConfigID =
        useCaptcha && form.captcha_config_id ? Number(form.captcha_config_id) : null
      if (useCaptcha && captchaConfigID == null) {
        throw new Error("启用 Turnstile 时必须选择一个打码 provider")
      }

      // password 模式下的密码校验
      if (!isTokenMode) {
        if (!isEdit && !form.password) throw new Error("新建时必须填写密码")
        if ((modeChanged || typeChanged) && !form.password) {
          throw new Error("切换平台或账号密码模式时必须填写密码")
        }
      }

      const effectiveMonitorEnabled = opts?.forceMonitorDisabled ? false : form.monitor_enabled
      const checkSig = JSON.stringify([
        channel?.id ?? 0,
        form.type,
        form.site_url.trim(),
        urlAliases,
        form.username.trim(),
        form.credential_mode,
        tokenCredential ? "has-token" : "",
      ])
      if (!opts?.skipDupCheck && effectiveMonitorEnabled && checkSig !== dupSignature) {
        try {
          const checkRes = await apiFetch<{ warnings?: ChannelWalletDupWarning[] }>("/channels/check-duplicate-wallet", {
            method: "POST",
            body: JSON.stringify({
              exclude_channel_id: channel?.id ?? 0,
              type: form.type,
              site_url: form.site_url,
              url_aliases: urlAliases,
              username: form.username,
              credential_mode: form.credential_mode,
              token_credential: isTokenMode ? tokenCredential : "",
            }),
          })
          const found = checkRes?.warnings ?? []
          if (found.length > 0) {
            setDupWarnings(found)
            setDupSignature(checkSig)
            return
          }
          setDupWarnings([])
          setDupSignature(checkSig)
        } catch {
          // Non-blocking: do not break channel save if local duplicate check fails unexpectedly.
        }
      }

      let createdChannel: Channel | null = null
      if (isEdit) {
        const body: Record<string, unknown> = {
          name: form.name,
          type: form.type,
          site_url: form.site_url,
          external_recharge_url: externalRechargeURL,
          usage_stats_path: form.type === "newapi" ? form.usage_stats_path.trim() : "",
          url_aliases: urlAliases,
          assigned_key_ids: assignedKeyIDs,
          username: form.username,
          sort_order: sortOrder,
          credential_mode: form.credential_mode,
          login_extra_params: loginExtraParams,
          balance_threshold: threshold,
          recharge_multiplier: rechargeMultiplier,
          recharge_multiplier_mode: form.recharge_multiplier_mode,
          discount_rate: discountRate,
          quota_cny_rate: quotaCNYRate ?? 0,
          non_beijing_day_reset: form.non_beijing_day_reset,
          monitor_enabled: effectiveMonitorEnabled,
          turnstile_enabled: !isTokenMode && form.turnstile_enabled,
          ignore_announcements: form.ignore_announcements,
          subscription_enabled: supportsSubscription && form.subscription_enabled,
          proxy_enabled: form.proxy_enabled,
          captcha_config_id: captchaConfigID,
        }
        if (!isTokenMode && form.password) body.password = form.password
        if (isTokenMode && tokenCredential) body.token_credential = tokenCredential
        await apiFetch(`/channels/${channel!.id}`, {
          method: "PUT",
          body: JSON.stringify(body),
        })
      } else {
        createdChannel = await apiFetch<Channel>(`/channels`, {
          method: "POST",
          body: JSON.stringify({
            name: form.name,
            type: form.type,
            site_url: form.site_url,
            external_recharge_url: externalRechargeURL,
            usage_stats_path: form.type === "newapi" ? form.usage_stats_path.trim() : "",
            url_aliases: urlAliases,
            assigned_key_ids: assignedKeyIDs,
            username: form.username,
            sort_order: sortOrder,
            credential_mode: form.credential_mode,
            login_extra_params: loginExtraParams,
            password: isTokenMode ? "" : form.password,
            token_credential: isTokenMode ? tokenCredential : "",
            balance_threshold: threshold,
            recharge_multiplier: rechargeMultiplier,
            recharge_multiplier_mode: form.recharge_multiplier_mode,
            discount_rate: discountRate,
            ...(quotaCNYRate !== undefined ? { quota_cny_rate: quotaCNYRate } : {}),
            non_beijing_day_reset: form.non_beijing_day_reset,
            monitor_enabled: effectiveMonitorEnabled,
            turnstile_enabled: !isTokenMode && form.turnstile_enabled,
            ignore_announcements: form.ignore_announcements,
            subscription_enabled: supportsSubscription && form.subscription_enabled,
            proxy_enabled: form.proxy_enabled,
            captcha_config_id: captchaConfigID,
          }),
        })
      }
      if (opts?.disableOtherIDs && opts.disableOtherIDs.length > 0) {
        await Promise.all(
          opts.disableOtherIDs.map((otherID) =>
            apiFetch(`/channels/${otherID}/disable`, { method: "POST" }).catch(() => null),
          ),
        )
        toast.success("已保存当前渠道并暂停重复钱包渠道监控（历史账务与绑定均保留）")
      }
      setDupWarnings([])
      onOpenChange(false)
      if (createdChannel && onCreated) {
        onCreated(createdChannel)
      }
      refresh()
    } catch (e) {
      const err = e as Error
      setError(err.message || "保存失败")
    } finally {
      setSubmitting(false)
    }
  }

  function handleSubmit(e: FormEvent<HTMLFormElement>) {
    e.preventDefault()
    void submitChannel()
  }

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="w-[calc(100vw-2rem)] sm:max-w-3xl">
        <DialogHeader>
          <DialogTitle>{isEdit ? "编辑渠道" : "新增渠道"}</DialogTitle>
          <DialogDescription>
            {isEdit
              ? "平台类型可以持久切换；历史记录保留，切换时会清空旧登录会话。"
              : "支持账号密码自动登录，或使用 API Key / 系统访问令牌免登录直连（推荐，0 会话更稳定）。"}
          </DialogDescription>
        </DialogHeader>

        <form onSubmit={handleSubmit} className="space-y-4">
          {/* 区块一：基础信息与连接地址（按行对齐网格） */}
          <div className="space-y-3">
            <div className="grid grid-cols-1 items-start gap-4 md:grid-cols-2">
              <div className="grid grid-cols-1 gap-3 sm:grid-cols-[minmax(0,1fr)_96px]">
                <div className="space-y-1.5">
                  <Label htmlFor="name">渠道名</Label>
                  <Input
                    id="name"
                    value={form.name}
                    onChange={(e) => setForm({ ...form, name: e.target.value })}
                    required
                    disabled={submitting}
                  />
                </div>
                <div className="space-y-1.5">
                  <Label htmlFor="sort-order">排序</Label>
                  <Input
                    id="sort-order"
                    type="number"
                    step="1"
                    value={form.sort_order}
                    onChange={(e) => setForm({ ...form, sort_order: e.target.value })}
                    disabled={submitting}
                  />
                </div>
              </div>

              <div className="space-y-1.5">
                <Label htmlFor="type">类型</Label>
                <Select
                  value={form.type}
                  onValueChange={(v) =>
                    setForm({
                      ...form,
                      type: v as ChannelType,
                      // 第三方协议、Ollama Cloud 与通用协议仅支持 API Key 免登录模式
                      credential_mode:
                        v === "third_party_media" || v === "ollama" || v === "api_compat" || v === "third_party_relay"
                          ? "token"
                          : form.credential_mode,
                      site_url:
                        v === "ollama" && !form.site_url.trim()
                          ? "https://ollama.com"
                          : form.site_url,
                      usage_stats_path:
                        v === "newapi" && !form.usage_stats_path ? "/api/log/self/stat" : form.usage_stats_path,
                    })
                  }
                  disabled={submitting}
                >
                  <SelectTrigger id="type" className="w-full">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value="sub2api">Sub2API</SelectItem>
                    <SelectItem value="newapi">NewAPI</SelectItem>
                    <SelectItem value="third_party_media">第三方（媒体 OpenAPI）</SelectItem>
                    <SelectItem value="ollama">Ollama Cloud（官方云余额）</SelectItem>
                    <SelectItem value="third_party_relay">第三方（中转 OpenAPI）</SelectItem>
                    <SelectItem value="api_compat">通用协议（OpenAI / Anthropic / Gemini）</SelectItem>
                  </SelectContent>
                </Select>
                {typeChanged ? (
                  <p className="text-[0.75rem] text-warning">
                    切换平台后必须重新填写当前凭据；保存会清除旧会话，渠道历史不会删除。
                  </p>
                ) : null}
              </div>
            </div>

            <div className="grid grid-cols-1 items-start gap-4 md:grid-cols-2">
              <div className="space-y-1.5">
                <Label htmlFor="site_url">连接器地址</Label>
                <Input
                  id="site_url"
                  placeholder={
                    form.type === "ollama"
                      ? "https://ollama.com"
                      : form.type === "third_party_relay" || form.type === "third_party_media"
                        ? "https://api.vendor.example"
                        : form.type === "newapi"
                          ? "https://example.com/newapi-monitor"
                          : "https://example.com"
                  }
                  value={form.site_url}
                  onChange={(e) => setForm({ ...form, site_url: e.target.value })}
                  required
                  disabled={submitting}
                />
                <p className="text-[0.75rem] leading-5 text-muted-foreground">
                  与“站点管理”同域名和路径时会自动归属到对应站点视图。
                </p>
              </div>

              <div className="space-y-1.5">
                <Label htmlFor="external_recharge_url">外部充值 / 买卡密地址（选填）</Label>
                <Input
                  id="external_recharge_url"
                  type="url"
                  placeholder="https://shop.example.com/cards"
                  value={form.external_recharge_url}
                  onChange={(e) => setForm({ ...form, external_recharge_url: e.target.value })}
                  disabled={submitting}
                />
                <p className="text-[0.75rem] leading-5 text-muted-foreground">
                  填写后可在渠道「打开充值」弹窗内一键前往外部收银台或发卡网。
                </p>
              </div>
            </div>

            {form.type === "newapi" ? (
              <div className="grid grid-cols-1 items-start gap-4 md:grid-cols-2">
                <div className="space-y-1.5">
                  <Label htmlFor="usage_stats_path">历史成本采集路径</Label>
                  <Input
                    id="usage_stats_path"
                    className="font-mono text-xs"
                    placeholder="/api/log/self/stat"
                    value={form.usage_stats_path}
                    onChange={(e) => setForm({ ...form, usage_stats_path: e.target.value })}
                    required
                    disabled={submitting}
                  />
                  <p className="text-[0.75rem] leading-5 text-muted-foreground">
                    NewAPI 站点统计消费记录的接口路径，默认 /api/log/self/stat。
                  </p>
                </div>

                <div className="space-y-1.5">
                  <Label htmlFor="url_aliases">关联 URL（选填）</Label>
                  <Textarea
                    id="url_aliases"
                    placeholder={"一行一个额外入口，例如：\nhttps://api.example.com"}
                    value={form.url_aliases}
                    onChange={(e) => setForm({ ...form, url_aliases: e.target.value })}
                    rows={2}
                    className="field-sizing-fixed text-xs font-mono"
                    disabled={submitting}
                  />
                  <p className="text-[0.75rem] leading-5 text-muted-foreground">
                    同一渠道有多个 API 域名时填在这里，经营核算和倍率监控会自动合并。
                  </p>
                </div>
              </div>
            ) : (
              <div className="space-y-1.5">
                <Label htmlFor="url_aliases">关联 URL（选填）</Label>
                <Textarea
                  id="url_aliases"
                  placeholder={"一行一个额外入口，例如：\nhttps://api.example.com"}
                  value={form.url_aliases}
                  onChange={(e) => setForm({ ...form, url_aliases: e.target.value })}
                  rows={2}
                  className="field-sizing-fixed text-xs font-mono"
                  disabled={submitting}
                />
                <p className="text-[0.75rem] leading-5 text-muted-foreground">
                  同一渠道有多个 API 域名时填在这里，经营核算和倍率监控会自动合并。
                </p>
              </div>
            )}
          </div>

          {/* 区块二：凭据认证方式（全宽清晰分区） */}
          <div className="space-y-3 rounded-[var(--ui-panel-radius)] border border-border/80 bg-muted/25 p-3.5">
            <div className="space-y-1.5">
              <Label>凭据类型</Label>
              <div className="grid grid-cols-1 gap-1 rounded-[var(--ui-radius)] border border-border/75 bg-muted/65 p-0.5 shadow-[var(--ops-shadow-track)] dark:bg-muted/35 sm:grid-cols-2">
                <button
                  type="button"
                  disabled={submitting || isTokenOnlyType}
                  title={
                    form.type === "ollama"
                      ? "Ollama Cloud 仅支持官方 API Key（Bearer）免登录监控"
                      : form.type === "third_party_media"
                        ? "第三方媒体开放 API 仅支持 API Key 免登录模式"
                        : form.type === "third_party_relay"
                          ? "第三方中转开放 API 仅支持 API Key（Bearer sk-...）免登录接入，无需浏览器登录"
                          : form.type === "api_compat"
                            ? "通用协议渠道仅支持 API Key 免登录模式（可选自定义 JSON 余额接口）"
                            : undefined
                  }
                  onClick={() => setForm({ ...form, credential_mode: "password" })}
                  className={cn(
                    "cursor-pointer rounded-[max(0px,calc(var(--ui-radius)-2px))] border px-3 py-1.5 text-xs font-medium transition-all",
                    !isTokenMode
                      ? "border-border/75 bg-card font-semibold text-foreground shadow-[var(--ops-shadow-control)] dark:border-white/10 dark:bg-popover"
                      : "border-transparent text-muted-foreground hover:text-foreground",
                    isTokenOnlyType && "cursor-not-allowed text-muted-foreground/75 opacity-60 hover:text-muted-foreground/75",
                  )}
                >
                  账号密码
                </button>
                <button
                  type="button"
                  disabled={submitting}
                  onClick={() => setForm({ ...form, credential_mode: "token" })}
                  className={cn(
                    "cursor-pointer rounded-[max(0px,calc(var(--ui-radius)-2px))] border px-3 py-1.5 text-xs font-medium transition-all",
                    isTokenMode
                      ? "border-border/75 bg-card font-semibold text-foreground shadow-[var(--ops-shadow-control)] dark:border-white/10 dark:bg-popover"
                      : "border-transparent text-muted-foreground hover:text-foreground",
                  )}
                >
                  API Key / Token (免登录 · 推荐)
                </button>
              </div>
              <p className="text-[0.75rem] text-muted-foreground">
                {form.type === "third_party_relay"
                  ? "支持兼容 /v1/skills 与 /v1/keys 开放协议的第三方中转站：用 sk-... 密钥自动获取余额、今日消费、模型目录与按次/按秒/按 token 定价；选填 sk-mgmt-... 管理密钥后支持在线管理密钥。"
                  : form.type === "api_compat"
                  ? "不限域名，支持 OpenAI / Anthropic / Gemini 标准协议同步模型目录；如需同时监控余额，可展开下方「自定义 JSON 余额接口」纯 HTTP 提取。"
                  : form.type === "ollama"
                    ? "Ollama Cloud 官方接口仅需 Bearer API Key，通过 GET /api/balance 监控套餐额度与充值包余额，不虚构消费记录、不把周期重置误记为充值。"
                    : form.type === "third_party_media"
                      ? "适用于仅提供 /api/v1/openapi 开放协议的第三方媒体站：填写开放 API 密钥即可同步型号单价与钱包余额。"
                      : isTokenMode
                        ? "支持直接填写 API Key (sk-...)、NewAPI 系统访问令牌或已登录 Cookie/JWT，0 登录会话不触发登录频率限制。"
                        : "提供账号密码，系统自动登录并复用缓存会话；可能需要配合打码 provider。"}
              </p>
            </div>

            {!isTokenMode ? (
              <div className="space-y-3">
                <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
                  <div className="space-y-1.5">
                    <Label htmlFor="username">账号 / 邮箱</Label>
                    <Input
                      id="username"
                      value={form.username}
                      onChange={(e) => setForm({ ...form, username: e.target.value })}
                      required
                      disabled={submitting}
                    />
                  </div>
                  <div className="space-y-1.5">
                    <Label htmlFor="password">
                      {isEdit ? "新密码 (留空不变)" : "密码"}
                    </Label>
                    <Input
                      id="password"
                      type="password"
                      value={form.password}
                      onChange={(e) => setForm({ ...form, password: e.target.value })}
                      required={!isEdit || modeChanged || typeChanged}
                      disabled={submitting}
                    />
                  </div>
                </div>
                <div className="space-y-1.5">
                  <Label htmlFor="login-extra-params">附加表单参数（选填，非标准魔改版登录字段）</Label>
                  <Input
                    id="login-extra-params"
                    placeholder='{"device_id":"xxx"}（常规渠道留空）'
                    value={form.login_extra_params}
                    onChange={(e) => setForm({ ...form, login_extra_params: e.target.value })}
                    className="font-mono text-xs"
                    disabled={submitting}
                  />
                </div>
              </div>
            ) : (
              <div className="space-y-3">
                <div className="grid grid-cols-1 gap-3 md:grid-cols-2">
                  <div className="space-y-1.5">
                    <Label htmlFor="username-display">备注（可选）</Label>
                    <Input
                      id="username-display"
                      placeholder="如：ops-key@example.com（仅作展示）"
                      value={form.username}
                      onChange={(e) => setForm({ ...form, username: e.target.value })}
                      disabled={submitting}
                    />
                  </div>

                  {form.type === "newapi" ? (
                    <div className="space-y-1.5">
                      <Label>免登录鉴权方式</Label>
                      <div className="grid grid-cols-3 gap-0.5 rounded-[var(--ui-radius)] border border-border/75 bg-muted/65 p-0.5 shadow-[var(--ops-shadow-track)] dark:bg-muted/35">
                        <button
                          type="button"
                          disabled={submitting}
                          onClick={() => setForm({ ...form, newapi_token_kind: "api_key" })}
                          className={cn(
                            "cursor-pointer rounded-[max(0px,calc(var(--ui-radius)-2px))] border px-2 py-1.5 text-xs font-medium transition-all",
                            form.newapi_token_kind === "api_key"
                              ? "border-border/75 bg-card font-semibold text-foreground shadow-[var(--ops-shadow-control)] dark:border-white/10 dark:bg-popover"
                              : "border-transparent text-muted-foreground hover:text-foreground",
                          )}
                        >
                          API Key (sk-)
                        </button>
                        <button
                          type="button"
                          disabled={submitting}
                          onClick={() => setForm({ ...form, newapi_token_kind: "access_token" })}
                          className={cn(
                            "cursor-pointer rounded-[max(0px,calc(var(--ui-radius)-2px))] border px-2 py-1.5 text-xs font-medium transition-all",
                            form.newapi_token_kind === "access_token"
                              ? "border-border/75 bg-card font-semibold text-foreground shadow-[var(--ops-shadow-control)] dark:border-white/10 dark:bg-popover"
                              : "border-transparent text-muted-foreground hover:text-foreground",
                          )}
                        >
                          系统访问令牌
                        </button>
                        <button
                          type="button"
                          disabled={submitting}
                          onClick={() => setForm({ ...form, newapi_token_kind: "cookie" })}
                          className={cn(
                            "cursor-pointer rounded-[max(0px,calc(var(--ui-radius)-2px))] border px-2 py-1.5 text-xs font-medium transition-all",
                            form.newapi_token_kind === "cookie"
                              ? "border-border/75 bg-card font-semibold text-foreground shadow-[var(--ops-shadow-control)] dark:border-white/10 dark:bg-popover"
                              : "border-transparent text-muted-foreground hover:text-foreground",
                          )}
                        >
                          Cookie
                        </button>
                      </div>
                    </div>
                  ) : isTokenOnlyType ? null : (
                    <div className="space-y-1.5">
                      <Label>免登录鉴权方式</Label>
                      <div className="grid grid-cols-2 gap-0.5 rounded-[var(--ui-radius)] border border-border/75 bg-muted/65 p-0.5 shadow-[var(--ops-shadow-track)] dark:bg-muted/35">
                        <button
                          type="button"
                          disabled={submitting}
                          onClick={() => setForm({ ...form, sub2api_token_kind: "api_key" })}
                          className={cn(
                            "cursor-pointer rounded-[max(0px,calc(var(--ui-radius)-2px))] border px-2.5 py-1.5 text-xs font-medium transition-all",
                            form.sub2api_token_kind === "api_key"
                              ? "border-border/75 bg-card font-semibold text-foreground shadow-[var(--ops-shadow-control)] dark:border-white/10 dark:bg-popover"
                              : "border-transparent text-muted-foreground hover:text-foreground",
                          )}
                        >
                          API Key (sk- · 推荐)
                        </button>
                        <button
                          type="button"
                          disabled={submitting}
                          onClick={() => setForm({ ...form, sub2api_token_kind: "access_token" })}
                          className={cn(
                            "cursor-pointer rounded-[max(0px,calc(var(--ui-radius)-2px))] border px-2.5 py-1.5 text-xs font-medium transition-all",
                            form.sub2api_token_kind === "access_token"
                              ? "border-border/75 bg-card font-semibold text-foreground shadow-[var(--ops-shadow-control)] dark:border-white/10 dark:bg-popover"
                              : "border-transparent text-muted-foreground hover:text-foreground",
                          )}
                        >
                          Access Token (JWT)
                        </button>
                      </div>
                    </div>
                  )}
                </div>

                {form.type === "newapi" ? (
                  form.newapi_token_kind === "api_key" ? (
                    <div className="space-y-1.5">
                      <div className="flex items-center justify-between">
                        <Label htmlFor="newapi-api-key">API Key (sk-...)</Label>
                        <NewAPITokenHelp kind="api_key" />
                      </div>
                      <Input
                        id="newapi-api-key"
                        type="password"
                        placeholder={
                          isEdit && channel?.token_kind === "api_key"
                            ? "已配置 API Key，留空不修改；填写则覆盖"
                            : "粘贴 sk-... 网关令牌（无需 User ID，0 登录会话）"
                        }
                        value={form.newapi_api_key}
                        onChange={(e) => setForm({ ...form, newapi_api_key: e.target.value })}
                        className="font-mono text-xs"
                        disabled={submitting}
                      />
                    </div>
                  ) : (
                    <div className="grid grid-cols-1 gap-3 md:grid-cols-[1fr_180px]">
                      {form.newapi_token_kind === "cookie" ? (
                        <div className="space-y-1.5">
                          <div className="flex min-h-5 items-center justify-between">
                            <Label htmlFor="newapi-cookie">Cookie</Label>
                            <NewAPITokenHelp kind="cookie" />
                          </div>
                          <Textarea
                            id="newapi-cookie"
                            placeholder={
                              isEdit
                                ? "留空 = 不修改；填写则覆盖原 token"
                                : "粘贴整段 Cookie 字符串，例：session=...; ..."
                            }
                            value={form.newapi_cookie}
                            onChange={(e) => setForm({ ...form, newapi_cookie: e.target.value })}
                            rows={2}
                            className="field-sizing-fixed text-xs font-mono break-all"
                            disabled={submitting}
                          />
                        </div>
                      ) : (
                        <div className="space-y-1.5">
                          <div className="flex min-h-5 items-center justify-between">
                            <Label htmlFor="newapi-access-token">系统访问令牌</Label>
                            <NewAPITokenHelp kind="access_token" />
                          </div>
                          <Textarea
                            id="newapi-access-token"
                            placeholder={
                              isEdit
                                ? "留空 = 不修改；填写则覆盖原令牌"
                                : "粘贴 NewAPI 生成的 32 位系统访问令牌（推荐，0 登录会话）"
                            }
                            value={form.newapi_access_token}
                            onChange={(e) =>
                              setForm({ ...form, newapi_access_token: e.target.value })
                            }
                            rows={2}
                            className="field-sizing-fixed text-xs font-mono break-all"
                            disabled={submitting}
                          />
                        </div>
                      )}
                      <div className="space-y-1.5">
                        <div className="flex min-h-5 items-center justify-between">
                          <Label htmlFor="newapi-user-id">User ID</Label>
                        </div>
                        <Input
                          id="newapi-user-id"
                          placeholder={
                            isEdit
                              ? "留空 = 不修改"
                              : "个人设置页整数 ID"
                          }
                          value={form.newapi_user_id}
                          onChange={(e) => setForm({ ...form, newapi_user_id: e.target.value })}
                          disabled={submitting}
                        />
                      </div>
                    </div>
                  )
                ) : form.type === "third_party_relay" ? (
                  <div className="space-y-3">
                    <div className="space-y-1.5">
                      <div className="flex items-center justify-between">
                        <Label htmlFor="third-party-relay-api-key">第三方 API Key (sk-...)</Label>
                        <span className="text-[0.75rem] text-muted-foreground">
                          用于余额、今日消费与模型完整定价
                        </span>
                      </div>
                      <Input
                        id="third-party-relay-api-key"
                        type="password"
                        autoComplete="off"
                        placeholder={
                          isEdit && !typeChanged && channel?.token_kind === "api_key"
                            ? "已配置 API Key，留空保持原凭据；填写则覆盖"
                            : "粘贴第三方普通 API Key（sk-...）"
                        }
                        value={form.third_party_relay_api_key}
                        onChange={(e) => setForm({ ...form, third_party_relay_api_key: e.target.value })}
                        className="font-mono text-xs"
                        disabled={submitting}
                      />
                    </div>
                    <div className="space-y-1.5">
                      <div className="flex items-center justify-between">
                        <Label htmlFor="third-party-relay-mgmt-key">管理密钥 (sk-mgmt-...，选填)</Label>
                        <span className="text-[0.75rem] text-muted-foreground">
                          仅需要在线列/增/改/删密钥时填写
                        </span>
                      </div>
                      <Input
                        id="third-party-relay-mgmt-key"
                        type="password"
                        autoComplete="off"
                        placeholder="选填 sk-mgmt-... 管理密钥（不可用于模型调用）"
                        value={form.third_party_relay_mgmt_key}
                        onChange={(e) => setForm({ ...form, third_party_relay_mgmt_key: e.target.value })}
                        className="font-mono text-xs"
                        disabled={submitting}
                      />
                    </div>
                    <p className="text-[0.75rem] leading-5 text-muted-foreground">
                      连接器地址填第三方 API 域名（如 <span className="font-mono">https://api.vendor.example</span>）；若余额单位为积分/算力，可在下方「充值倍率 / 换算」设置除数自动折算。
                    </p>
                  </div>
                ) : form.type === "api_compat" ? (
                  <div className="space-y-3">
                    <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
                      <div className="space-y-1.5">
                        <Label htmlFor="api-compat-protocol">模型目录协议</Label>
                        <Select
                          value={form.api_compat_protocol}
                          onValueChange={(v) =>
                            setForm({
                              ...form,
                              api_compat_protocol: v as FormState["api_compat_protocol"],
                            })
                          }
                          disabled={submitting}
                        >
                          <SelectTrigger id="api-compat-protocol" className="w-full">
                            <SelectValue />
                          </SelectTrigger>
                          <SelectContent>
                            <SelectItem value="auto">自动探测（OpenAI → Anthropic → Gemini）</SelectItem>
                            <SelectItem value="openai">OpenAI 兼容（Bearer + /v1/models）</SelectItem>
                            <SelectItem value="anthropic">Anthropic / Claude（x-api-key + /v1/models）</SelectItem>
                            <SelectItem value="gemini">Google Gemini（x-goog-api-key + /v1beta/models）</SelectItem>
                          </SelectContent>
                        </Select>
                      </div>
                      <div className="space-y-1.5">
                        <Label htmlFor="api-compat-models-path">自定义模型目录路径（选填）</Label>
                        <Input
                          id="api-compat-models-path"
                          placeholder="留空默认，如 /v1/models"
                          value={form.api_compat_models_path}
                          onChange={(e) => setForm({ ...form, api_compat_models_path: e.target.value })}
                          className="font-mono text-xs"
                          disabled={submitting}
                        />
                      </div>
                    </div>

                    <div className="space-y-1.5">
                      <div className="flex items-center justify-between">
                        <Label htmlFor="api-compat-key">上游 API Key</Label>
                        <span className="text-[0.75rem] text-muted-foreground">
                          不限域名，兼容标准中转站与官方接口
                        </span>
                      </div>
                      <Input
                        id="api-compat-key"
                        type="password"
                        autoComplete="off"
                        placeholder={
                          isEdit && !typeChanged && channel?.token_kind === "api_key"
                            ? "已配置 API Key，留空保持原凭据；修改协议或余额配置需重填"
                            : "粘贴上游 API Key（如 sk-... / AIza...）"
                        }
                        value={form.api_compat_api_key}
                        onChange={(e) => setForm({ ...form, api_compat_api_key: e.target.value })}
                        className="font-mono text-xs"
                        disabled={submitting}
                      />
                    </div>

                    <details className="rounded-[var(--ui-radius)] border border-border/80 bg-card/75 p-2.5">
                      <summary className="cursor-pointer select-none text-xs font-medium text-foreground">
                        高级可选：自定义 JSON 余额接口（纯 HTTP，无需浏览器）
                      </summary>
                      <div className="mt-3 space-y-3">
                        <div className="grid grid-cols-1 gap-3 sm:grid-cols-3">
                          <div className="space-y-1.5 sm:col-span-2">
                            <Label htmlFor="api-compat-balance-path">余额接口路径或完整 URL</Label>
                            <Input
                              id="api-compat-balance-path"
                              placeholder="如 /api/v1/balance 或 https://api.example.com/wallet"
                              value={form.api_compat_balance_path}
                              onChange={(e) => setForm({ ...form, api_compat_balance_path: e.target.value })}
                              className="font-mono text-xs"
                              disabled={submitting}
                            />
                          </div>
                          <div className="space-y-1.5">
                            <Label htmlFor="api-compat-balance-method">请求方法</Label>
                            <Select
                              value={form.api_compat_balance_method}
                              onValueChange={(v) =>
                                setForm({
                                  ...form,
                                  api_compat_balance_method: v as "GET" | "POST",
                                })
                              }
                              disabled={submitting}
                            >
                              <SelectTrigger id="api-compat-balance-method" className="w-full">
                                <SelectValue />
                              </SelectTrigger>
                              <SelectContent>
                                <SelectItem value="GET">GET</SelectItem>
                                <SelectItem value="POST">POST</SelectItem>
                              </SelectContent>
                            </Select>
                          </div>
                        </div>

                        <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
                          <div className="space-y-1.5">
                            <Label htmlFor="api-compat-balance-json-path">余额 JSON 字段路径</Label>
                            <Input
                              id="api-compat-balance-json-path"
                              placeholder="如 data.balance、$.data.余额、total_available"
                              value={form.api_compat_balance_json_path}
                              onChange={(e) => setForm({ ...form, api_compat_balance_json_path: e.target.value })}
                              className="font-mono text-xs"
                              disabled={submitting}
                            />
                          </div>
                          <div className="space-y-1.5">
                            <Label htmlFor="api-compat-balance-auth">自定义认证头（留空复用上方 Key）</Label>
                            <Input
                              id="api-compat-balance-auth"
                              type="password"
                              autoComplete="off"
                              placeholder="如 Authorization: Bearer xxx 或 X-Token: xxx"
                              value={form.api_compat_balance_auth_header}
                              onChange={(e) => setForm({ ...form, api_compat_balance_auth_header: e.target.value })}
                              className="font-mono text-xs"
                              disabled={submitting}
                            />
                          </div>
                        </div>

                        <div className="space-y-1.5">
                          <Label htmlFor="api-compat-balance-cookie">自定义 Cookie（选填）</Label>
                          <Input
                            id="api-compat-balance-cookie"
                            type="password"
                            autoComplete="off"
                            placeholder="如 session=xxx; token=yyy（仅余额接口需要 Cookie 时填写）"
                            value={form.api_compat_balance_cookie}
                            onChange={(e) => setForm({ ...form, api_compat_balance_cookie: e.target.value })}
                            className="font-mono text-xs"
                            disabled={submitting}
                          />
                        </div>

                        {form.api_compat_balance_method === "POST" ? (
                          <div className="space-y-1.5">
                            <Label htmlFor="api-compat-balance-body">POST JSON 请求体（留空发送 {"{}"}）</Label>
                            <Input
                              id="api-compat-balance-body"
                              placeholder='如 {"scope":"api"}'
                              value={form.api_compat_balance_body}
                              onChange={(e) => setForm({ ...form, api_compat_balance_body: e.target.value })}
                              className="font-mono text-xs"
                              disabled={submitting}
                            />
                          </div>
                        ) : null}
                        <p className="text-[0.75rem] leading-5 text-muted-foreground">
                          若返回值为人民币或内部额度，可在下方「充值倍率 / 换算」设置除数（如 7.2）自动折算为展示余额。
                        </p>
                      </div>
                    </details>
                  </div>
                ) : form.type === "ollama" ? (
                  <div className="space-y-1.5">
                    <div className="flex items-center justify-between">
                      <Label htmlFor="ollama-api-key">Ollama Cloud API Key</Label>
                      <span className="text-[0.75rem] text-muted-foreground">
                        ollama.com/settings/keys 创建
                      </span>
                    </div>
                    <Input
                      id="ollama-api-key"
                      type="password"
                      placeholder={
                        isEdit && channel?.token_kind === "api_key"
                          ? "已配置 API Key，留空不修改；填写则覆盖"
                          : "粘贴 Ollama Cloud API Key（通过 GET /api/balance 监控余额）"
                      }
                      value={form.ollama_api_key}
                      onChange={(e) => setForm({ ...form, ollama_api_key: e.target.value })}
                      className="font-mono text-xs"
                      disabled={submitting}
                    />
                    <p className="text-[0.75rem] leading-5 text-muted-foreground">
                      连接器地址默认填 <span className="font-mono">https://ollama.com</span>
                      （填写 <span className="font-mono">/api</span> 或 <span className="font-mono">/v1</span> 后缀也会自动归一化到 <span className="font-mono">/api/balance</span>）。
                    </p>
                  </div>
                ) : form.type === "third_party_media" ? (
                  <div className="space-y-1.5">
                    <div className="flex items-center justify-between">
                      <Label htmlFor="third-party-media-api-key">第三方开放 API 密钥</Label>
                      <span className="text-[0.75rem] text-muted-foreground">
                        在第三方站点「API 接入」页创建，权限需含 read
                      </span>
                    </div>
                    <Input
                      id="third-party-media-api-key"
                      type="password"
                      placeholder={
                        isEdit && channel?.token_kind === "api_key"
                          ? "已配置密钥，留空不修改；填写则覆盖"
                          : "粘贴开放 API 密钥（用于抓型号单价 + 钱包余额，免登录）"
                      }
                      value={form.third_party_media_api_key}
                      onChange={(e) => setForm({ ...form, third_party_media_api_key: e.target.value })}
                      className="font-mono text-xs"
                      disabled={submitting}
                    />
                    <p className="text-[0.75rem] leading-5 text-muted-foreground">
                      连接器地址填站点根地址（如 <span className="font-mono">https://api.vendor.example</span>），系统会自动走 <span className="font-mono">/api/v1/openapi</span>。
                    </p>
                  </div>
                ) : form.sub2api_token_kind === "api_key" ? (
                  <div className="space-y-1.5">
                    <div className="flex items-center justify-between">
                      <Label htmlFor="sub2api-api-key">API Key (sk-...)</Label>
                      <Sub2APITokenHelp kind="api_key" />
                    </div>
                    <Input
                      id="sub2api-api-key"
                      type="password"
                      placeholder={
                        isEdit && channel?.token_kind === "api_key"
                          ? "已配置 API Key，留空不修改；填写则覆盖"
                          : "粘贴 sk-...，通过 /v1/usage 与 /v1/sub2api/billing 采集余额与倍率（免登录永不过期）"
                      }
                      value={form.sub2api_api_key}
                      onChange={(e) => setForm({ ...form, sub2api_api_key: e.target.value })}
                      className="font-mono text-xs"
                      disabled={submitting}
                    />
                  </div>
                ) : (
                  <div className="grid grid-cols-1 gap-3 md:grid-cols-2">
                    <div className="space-y-1.5">
                      <div className="flex items-center justify-between">
                        <Label htmlFor="sub2api-token">Access Token</Label>
                        <Sub2APITokenHelp kind="access_token" />
                      </div>
                      <Textarea
                        id="sub2api-token"
                        placeholder={
                          isEdit
                            ? "留空 = 不修改；填写则覆盖原 token"
                            : "粘贴 access_token"
                        }
                        value={form.sub2api_access_token}
                        onChange={(e) =>
                          setForm({ ...form, sub2api_access_token: e.target.value })
                        }
                        rows={2}
                        className="field-sizing-fixed text-xs font-mono break-all"
                        disabled={submitting}
                      />
                    </div>
                    <div className="space-y-1.5">
                      <Label htmlFor="sub2api-refresh-token">Refresh Token</Label>
                      <Textarea
                        id="sub2api-refresh-token"
                        placeholder={
                          isEdit
                            ? "留空 = 不修改；如填写需同时填写 Access Token"
                            : "粘贴 refresh_token（建议填写，用于后续续期）"
                        }
                        value={form.sub2api_refresh_token}
                        onChange={(e) =>
                          setForm({ ...form, sub2api_refresh_token: e.target.value })
                        }
                        rows={2}
                        className="field-sizing-fixed text-xs font-mono break-all"
                        disabled={submitting}
                      />
                    </div>
                  </div>
                )}
              </div>
            )}
          </div>

          {!directKey && (
            <div className="space-y-1.5">
              <Label htmlFor="assigned-key-ids">本站管理的 Key ID（选填）</Label>
              <Input
                id="assigned-key-ids"
                value={form.assigned_key_ids}
                placeholder="例如 12, 35"
                onChange={(e) => setForm({ ...form, assigned_key_ids: e.target.value })}
                disabled={submitting}
                aria-describedby="assigned-key-help"
              />
              <p id="assigned-key-help" className="text-xs text-muted-foreground">
                共用上游账号时，两站分别填写不同的数字 ID。留空管理整个账号的 Key。钱包和账号限额仍共享。
              </p>
            </div>
          )}

          {/* 区块三：计费参数与监控开关（桌面端双栏对齐） */}
          <div className="grid grid-cols-1 items-start gap-4 md:grid-cols-2">
            <div className="space-y-3">
              <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
                <div className="flex flex-col justify-end gap-1.5">
                  <Label htmlFor="threshold" className="leading-5">余额告警阈值</Label>
                  <Input
                    id="threshold"
                    type="number"
                    step="0.01"
                    min="0"
                    placeholder="0 = 不告警"
                    value={form.balance_threshold}
                    onChange={(e) => setForm({ ...form, balance_threshold: e.target.value })}
                    disabled={submitting}
                  />
                </div>
                <div className="flex flex-col justify-end gap-1.5">
                  <Label htmlFor="channel-discount-rate" className="leading-5">采购折扣系数</Label>
                  <Input
                    id="channel-discount-rate"
                    type="number"
                    step="any"
                    min="0.01"
                    max="2"
                    placeholder="默认 1（如 0.7 为七折）"
                    value={form.discount_rate}
                    onChange={(e) => setForm({ ...form, discount_rate: e.target.value })}
                    disabled={submitting}
                  />
                </div>
                <div className="flex flex-col justify-end gap-1.5">
                  <Label htmlFor="recharge-multiplier" className="leading-5">充值倍率</Label>
                  <Input
                    id="recharge-multiplier"
                    type="number"
                    step="0.0001"
                    min="0"
                    placeholder="留空 = 跟随上游"
                    value={form.recharge_multiplier}
                    onChange={(e) => setForm({ ...form, recharge_multiplier: e.target.value })}
                    disabled={submitting}
                  />
                </div>
                <div className="flex flex-col justify-end gap-1.5">
                  <Label htmlFor="recharge-multiplier-mode" className="leading-5">换算方式</Label>
                  <Select
                    value={form.recharge_multiplier_mode}
                    onValueChange={(v) =>
                      setForm({ ...form, recharge_multiplier_mode: v as RechargeMultiplierMode })
                    }
                    disabled={submitting}
                  >
                    <SelectTrigger id="recharge-multiplier-mode" className="w-full">
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      <SelectItem value="divide">余额 / 倍率</SelectItem>
                      <SelectItem value="multiply">余额 × 倍率</SelectItem>
                    </SelectContent>
                  </Select>
                </div>
              </div>

              <div className="space-y-1.5">
                <Label htmlFor="channel-quota-cny-rate">1 刀换算人民币（¥ / 刀）</Label>
                <Input
                  id="channel-quota-cny-rate"
                  type="number"
                  step="any"
                  min="0.001"
                  max="100"
                  placeholder="留空 = 跟随全局默认（默认 1.0 RMB）"
                  value={form.quota_cny_rate}
                  onChange={(e) => setForm({ ...form, quota_cny_rate: e.target.value })}
                  disabled={submitting}
                />
                <p className="text-[0.75rem] leading-5 text-muted-foreground">
                  {(() => {
                    const base = Number(form.quota_cny_rate.trim())
                    const baseRate = Number.isFinite(base) && base > 0 ? base : 1
                    const discount = Number(form.discount_rate.trim())
                    const effDiscount = Number.isFinite(discount) && discount > 0 ? discount : 1
                    return `实付 ¥${formatRatePreviewValue(baseRate * effDiscount)} / 刀（按 1 刀 = ¥${formatRatePreviewValue(baseRate)} × 折扣 ${formatRatePreviewValue(effDiscount)} 自动换算真实上游价格）。`
                  })()}
                </p>
              </div>
            </div>

            <div className="space-y-2">
              <div className="flex items-center justify-between rounded-lg border border-border px-3 py-2">
                <div>
                  <Label htmlFor="channel-monitor-enabled" className="text-sm font-medium">启用监控</Label>
                  <p className="text-xs text-muted-foreground">关闭后调度器不会扫描此渠道</p>
                </div>
                <Switch
                  id="channel-monitor-enabled"
                  checked={form.monitor_enabled}
                  onCheckedChange={(v) => setForm({ ...form, monitor_enabled: v })}
                  disabled={submitting}
                />
              </div>

              <div className="flex items-center justify-between rounded-lg border border-border px-3 py-2">
                <div>
                  <Label htmlFor="channel-non-beijing-reset" className="text-sm font-medium">上游不按北京时间零点归零</Label>
                  <p className="text-xs text-muted-foreground">开启后使用余额与充值账本采集当天渠道成本</p>
                </div>
                <Switch
                  id="channel-non-beijing-reset"
                  checked={form.non_beijing_day_reset}
                  onCheckedChange={(v) => setForm({ ...form, non_beijing_day_reset: v })}
                  disabled={submitting}
                />
              </div>

              <div className="flex items-center justify-between rounded-lg border border-border px-3 py-2">
                <div>
                  <Label htmlFor="channel-ignore-announcements" className="text-sm font-medium">忽略公告</Label>
                  <p className="text-xs text-muted-foreground">开启后不会拉取该渠道公告</p>
                </div>
                <Switch
                  id="channel-ignore-announcements"
                  checked={form.ignore_announcements}
                  onCheckedChange={(v) => setForm({ ...form, ignore_announcements: v })}
                  disabled={submitting}
                />
              </div>

              {supportsSubscription ? (
                <div className="flex items-center justify-between rounded-lg border border-border px-3 py-2">
                  <div>
                    <Label htmlFor="channel-subscription-enabled" className="text-sm font-medium">启用订阅购买</Label>
                    <p className="text-xs text-muted-foreground">开启后充值弹窗显示订阅购买</p>
                  </div>
                  <Switch
                    id="channel-subscription-enabled"
                    checked={form.subscription_enabled}
                    onCheckedChange={(v) => setForm({ ...form, subscription_enabled: v })}
                    disabled={submitting}
                  />
                </div>
              ) : null}

              <div className="flex items-center justify-between rounded-lg border border-border px-3 py-2">
                <div>
                  <Label htmlFor="channel-proxy-enabled" className="text-sm font-medium">启用代理 IP</Label>
                  <p className="text-xs text-muted-foreground">全局代理启用后，该渠道上游请求走系统代理配置</p>
                </div>
                <Switch
                  id="channel-proxy-enabled"
                  checked={form.proxy_enabled}
                  onCheckedChange={(v) => setForm({ ...form, proxy_enabled: v })}
                  disabled={submitting}
                />
              </div>

              {!isTokenMode ? (
                <>
                  <div className="flex items-center justify-between rounded-lg border border-border px-3 py-2">
                    <div>
                      <Label htmlFor="channel-turnstile-enabled" className="text-sm font-medium">Turnstile 人机校验</Label>
                      <p className="text-xs text-muted-foreground">站点开启 Cloudflare Turnstile 时打开</p>
                    </div>
                    <Switch
                      id="channel-turnstile-enabled"
                      checked={form.turnstile_enabled}
                      onCheckedChange={(v) => setForm({ ...form, turnstile_enabled: v })}
                      disabled={submitting}
                    />
                  </div>

                  {form.turnstile_enabled ? (
                    <div className="space-y-1.5 rounded-lg border border-border/80 bg-muted/20 p-2.5">
                      <Label htmlFor="captcha-config">打码 provider</Label>
                      <Select
                        value={form.captcha_config_id}
                        onValueChange={(v) => setForm({ ...form, captcha_config_id: v })}
                        disabled={submitting}
                      >
                        <SelectTrigger id="captcha-config" className="w-full">
                          <SelectValue
                            placeholder={
                              captchas.data && captchas.data.length > 0
                                ? "选择 provider"
                                : "先到底部 [验证码服务] 卡片新增"
                            }
                          />
                        </SelectTrigger>
                        <SelectContent>
                          {(captchas.data ?? [])
                            .filter((c) => c.enabled)
                            .map((c) => (
                              <SelectItem key={c.id} value={String(c.id)}>
                                {c.name}
                              </SelectItem>
                            ))}
                        </SelectContent>
                      </Select>
                      <p className="text-[0.75rem] text-muted-foreground">
                        {"siteKey 会自动从上游公开接口拉取，无需在此填写。"}
                      </p>
                    </div>
                  ) : null}
                </>
              ) : null}
            </div>
          </div>

          {dupWarnings.length > 0 ? (
            <div role="alert" className="space-y-2 rounded-lg border border-warning/40 bg-warning/10 p-3 text-xs">
              <p className="font-medium text-foreground">
                检测到可能重复监控同一上游钱包（历史账务与主站绑定均不受影响）：
              </p>
              <ul className="space-y-1 text-muted-foreground">
                {dupWarnings.map((w) => (
                  <li key={`${w.channel_id}-${w.level}`}>
                    <span className="font-medium text-foreground">
                      [{w.level === "confirmed" ? "已确认共同钱包" : "可能重复"}] {w.channel_name}
                    </span>
                    （{w.monitor_enabled ? "监控中" : "已暂停"}）：{w.reason}
                  </li>
                ))}
              </ul>
              <div className="flex flex-wrap items-center gap-2 pt-1">
                {dupWarnings.some((w) => w.monitor_enabled) ? (
                  <Button
                    type="button"
                    size="sm"
                    variant="default"
                    className="h-7 text-xs"
                    disabled={submitting}
                    onClick={() =>
                      void submitChannel({
                        skipDupCheck: true,
                        disableOtherIDs: dupWarnings.filter((w) => w.monitor_enabled).map((w) => w.channel_id),
                      })
                    }
                  >
                    保存并暂停旧渠道监控
                  </Button>
                ) : null}
                <Button
                  type="button"
                  size="sm"
                  variant="outline"
                  className="h-7 text-xs"
                  disabled={submitting}
                  onClick={() => void submitChannel({ skipDupCheck: true, forceMonitorDisabled: true })}
                >
                  保存本条但先暂停监控
                </Button>
                <Button
                  type="button"
                  size="sm"
                  variant="outline"
                  className="h-7 text-xs"
                  disabled={submitting}
                  onClick={() => void submitChannel({ skipDupCheck: true })}
                >
                  保留两条同时监控
                </Button>
              </div>
            </div>
          ) : null}

          {error ? (
            <p className="text-sm text-destructive" role="alert">
              {error}
            </p>
          ) : null}

          <DialogFooter className="sticky -bottom-4 z-10 -mx-4 mt-2 gap-2 border-t border-border/75 bg-popover/95 px-4 py-3 backdrop-blur-xs sm:-bottom-6 sm:-mx-6 sm:justify-between sm:px-6">
            <div className="flex flex-wrap items-center gap-2">
              <Button
                type="button"
                variant="outline"
                size="sm"
                className="gap-1.5"
                onClick={handleTestConnection}
                disabled={submitting || testingConnection || testingLogin}
              >
                <Wifi className={cn("size-3.5", testingConnection && "animate-pulse")} />
                {testingConnection ? "连接中..." : "测试连接"}
              </Button>
              <Button
                type="button"
                variant="outline"
                size="sm"
                className="gap-1.5"
                onClick={handleTestLogin}
                disabled={submitting || testingConnection || testingLogin}
                title="使用当前表单信息测试登录；密码或 token 留空时仅复用已保存的凭据"
              >
                <LogIn className={cn("size-3.5", testingLogin && "animate-pulse")} />
                {testingLogin ? "校验中..." : "测试凭据"}
              </Button>
            </div>
            <div className="flex items-center gap-2">
              <Button type="button" variant="outline" onClick={() => onOpenChange(false)} disabled={submitting || testingConnection || testingLogin}>
                取消
              </Button>
              <Button type="submit" disabled={submitting || testingConnection || testingLogin}>
                {submitting ? "保存中…" : "保存"}
              </Button>
            </div>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  )
}

function NewAPITokenHelp({ kind = "cookie" }: { kind?: "api_key" | "cookie" | "access_token" }) {
  return (
    <Popover>
      <PopoverTrigger asChild>
        <button
          type="button"
          className="inline-flex items-center gap-1 text-[0.75rem] text-muted-foreground hover:text-foreground"
        >
          <HelpCircle className="size-3" />
          如何获取？
        </button>
      </PopoverTrigger>
      <PopoverContent className="w-80 text-xs" align="end">
        {kind === "api_key" ? (
          <>
            <p className="font-medium text-foreground">使用 NewAPI API Key (sk-...)</p>
            <ol className="mt-1 ml-4 list-decimal space-y-0.5 text-muted-foreground">
              <li>在 NewAPI「令牌」页面创建任意一个 <span className="font-mono text-foreground">sk-...</span> 令牌</li>
              <li>系统将通过 <span className="font-mono text-foreground">/v1/dashboard/billing/*</span> 与公开 <span className="font-mono">/api/pricing</span> 获取余额、消费和倍率</li>
              <li>免登录、无需 User ID、不会创建用户登录会话</li>
            </ol>
          </>
        ) : kind === "access_token" ? (
          <>
            <p className="font-medium text-foreground">获取系统访问令牌</p>
            <ol className="mt-1 ml-4 list-decimal space-y-0.5 text-muted-foreground">
              <li>在浏览器登录 NewAPI 站点，进入「个人设置」页</li>
              <li>找到「生成的系统访问令牌」区块并复制 32 位令牌</li>
            </ol>
            <p className="mt-2 font-medium text-foreground">获取 User ID</p>
            <p className="mt-1 text-muted-foreground">
              同页面顶部展示的用户数字 ID（需填入右侧 User ID 框）。
            </p>
          </>
        ) : (
          <>
            <p className="font-medium text-foreground">获取 Cookie</p>
            <ol className="mt-1 ml-4 list-decimal space-y-0.5 text-muted-foreground">
              <li>在浏览器登录 NewAPI 站点后按 F12 打开 DevTools</li>
              <li>在 Application → Cookies 复制 <span className="font-mono">session=...</span></li>
            </ol>
            <p className="mt-2 font-medium text-foreground">获取 User ID</p>
            <p className="mt-1 text-muted-foreground">
              在「个人设置」页查看用户数字 ID 并填入 User ID。
            </p>
          </>
        )}
      </PopoverContent>
    </Popover>
  )
}

function Sub2APITokenHelp({ kind = "api_key" }: { kind?: "api_key" | "access_token" }) {
  return (
    <Popover>
      <PopoverTrigger asChild>
        <button
          type="button"
          className="inline-flex items-center gap-1 text-[0.75rem] text-muted-foreground hover:text-foreground"
        >
          <HelpCircle className="size-3" />
          如何获取？
        </button>
      </PopoverTrigger>
      <PopoverContent className="w-96 text-xs" align="end">
        {kind === "api_key" ? (
          <>
            <p className="font-medium text-foreground">使用 Sub2API API Key (sk-...)</p>
            <ol className="mt-1 ml-4 list-decimal space-y-0.5 text-muted-foreground">
              <li>在上游 Sub2API「API Keys」页生成一个 Key 并复制</li>
              <li>工作台通过 <span className="font-mono text-foreground">/v1/usage</span> 获取余额与消费，通过 <span className="font-mono text-foreground">/v1/sub2api/billing</span> 读取分组倍率</li>
              <li>完全免登录、无过期续期问题、适合长期稳定监控</li>
            </ol>
          </>
        ) : (
          <>
            <p className="font-medium text-foreground">获取 Access Token / Refresh Token</p>
            <ol className="mt-1 ml-4 list-decimal space-y-0.5 text-muted-foreground">
              <li>浏览器登录 Sub2API 站点后按 F12 打开 DevTools</li>
              <li>Application → Local Storage 复制 <span className="font-mono text-foreground">auth_token</span> 与 <span className="font-mono text-foreground">refresh_token</span></li>
            </ol>
          </>
        )}
      </PopoverContent>
    </Popover>
  )
}
