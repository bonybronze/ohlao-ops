import type { Channel, ChannelType, CredentialMode, RechargeMultiplierMode } from "@/lib/api-types"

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
export interface FormState {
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

export function initialState(c?: Channel | null): FormState {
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
    credential_mode: c?.credential_mode ?? "token",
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
export function buildTokenCredential(form: FormState): string {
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

export function validateExternalRechargeURLInput(raw: string): string {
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

export function normalizeURLAliasLines(value: string): string[] {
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

