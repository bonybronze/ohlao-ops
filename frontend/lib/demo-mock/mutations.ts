import {
  DEMO_AUTH_PASSWORD,
  DEMO_AUTH_TOKEN,
  DEMO_AUTH_USERNAME,
  DEMO_AUTOPILOT_OVERVIEW,
  DEMO_CHANNELS,
  DEMO_MODEL_PLAZA_AGG,
  DEMO_UNHANDLED,
  demoGroupSyncPolicies,
  demoLocalGroups,
  demoModelSync,
  demoUnauthorizedError,
  dismissedAutopilotIds,
  getDemoGroupSyncPolicy,
  nextDemoLocalGroupID,
  readDemoSessionToken,
} from "./fixtures"

let demoTotpEnabled = false
let demoTotpEnabledAt = ""
let demoTotpRecoveryRemaining = 0

export function handleDemoMutation<T>(pathname: string, method: string, options: RequestInit): T | typeof DEMO_UNHANDLED {
  // Auth endpoints (enforces interactive demo login from LoginPage)
  if (pathname === "/auth/login" && method === "POST") {
    let parsed: { username?: string; password?: string } = {}
    if (typeof options.body === "string") {
      try {
        parsed = JSON.parse(options.body) as { username?: string; password?: string }
      } catch {
        parsed = {}
      }
    }
    const u = (parsed.username ?? "").trim()
    const p = parsed.password ?? ""
    if (u !== DEMO_AUTH_USERNAME || p !== DEMO_AUTH_PASSWORD) {
      throw demoUnauthorizedError("账号或密码错误（演示账号：demo / demo123456）")
    }
    return {
      token: DEMO_AUTH_TOKEN,
      username: DEMO_AUTH_USERNAME,
      role: "admin",
      totp_enabled: demoTotpEnabled,
      auth_disabled: false,
      expires_at: Math.floor(Date.now() / 1000) + 86400 * 30,
    } as T
  }
  if (pathname === "/auth/logout" && method === "POST") {
    return { ok: true } as T
  }
  if (pathname === "/auth/me") {
    const token = readDemoSessionToken()
    if (token !== DEMO_AUTH_TOKEN) {
      throw demoUnauthorizedError("未登录演示账号")
    }
    return {
      username: DEMO_AUTH_USERNAME,
      role: "admin",
      totp_enabled: demoTotpEnabled,
      viewer_configured: true,
      viewer_username: "viewer",
      auth_disabled: false,
    } as T
  }
  if (pathname === "/auth/totp/status" && method === "GET") {
    return {
      enabled: demoTotpEnabled,
      pending_setup: false,
      issuer: "OPS",
      account: DEMO_AUTH_USERNAME,
      enabled_at: demoTotpEnabledAt || undefined,
      recovery_remaining: demoTotpRecoveryRemaining,
      viewer_configured: true,
      viewer_username: "viewer",
    } as T
  }
  if (pathname === "/auth/totp/setup" && method === "POST") {
    return {
      secret: "JBSWY3DPEHPK3PXP",
      otpauth_uri: "otpauth://totp/OPS:demo?secret=JBSWY3DPEHPK3PXP&issuer=OPS&digits=6&period=30",
      issuer: "OPS",
      account: DEMO_AUTH_USERNAME,
    } as T
  }
  if (pathname === "/auth/totp/enable" && method === "POST") {
    demoTotpEnabled = true
    demoTotpEnabledAt = new Date().toISOString()
    demoTotpRecoveryRemaining = 8
    return {
      enabled: true,
      recovery_codes: [
        "DEMO-1A2B-3C",
        "DEMO-4D5E-6F",
        "DEMO-7G8H-9J",
        "DEMO-2K3M-4N",
        "DEMO-5P6Q-7R",
        "DEMO-8S9T-2V",
        "DEMO-3W4X-5Y",
        "DEMO-6Z7A-8B",
      ],
      recovery_remaining: 8,
    } as T
  }
  if (pathname === "/auth/totp/disable" && method === "POST") {
    demoTotpEnabled = false
    demoTotpEnabledAt = ""
    demoTotpRecoveryRemaining = 0
    return { enabled: false } as T
  }
  if (pathname === "/auth/totp/regenerate-recovery" && method === "POST") {
    demoTotpRecoveryRemaining = 8
    return {
      recovery_codes: [
        "NEW1-1A2B-3C",
        "NEW2-4D5E-6F",
        "NEW3-7G8H-9J",
        "NEW4-2K3M-4N",
        "NEW5-5P6Q-7R",
        "NEW6-8S9T-2V",
        "NEW7-3W4X-5Y",
        "NEW8-6Z7A-8B",
      ],
      recovery_remaining: 8,
    } as T
  }

  const keyModels = pathname.match(/^\/ohlao\/key-hub\/keys\/(\d+\/\d+)\/models$/)
  if ((keyModels || pathname === "/ohlao/key-hub/sync-models") && method === "POST") {
    return demoModelSync(JSON.parse(String(options.body)), keyModels?.[1]) as T
  }

  const groupSyncPolicyMatch = pathname.match(/^\/channels\/(\d+)\/group-sync-policy$/)
  if (groupSyncPolicyMatch) {
    const channelID = Number(groupSyncPolicyMatch[1])
    if (method === "GET") {
      return getDemoGroupSyncPolicy(channelID) as T
    }
    if (method === "PUT") {
      const body = typeof options.body === "string" ? (JSON.parse(options.body) as Record<string, unknown>) : {}
      const saved = { ...getDemoGroupSyncPolicy(channelID), ...body, channel_id: channelID, updated_at: new Date().toISOString() }
      demoGroupSyncPolicies.set(channelID, saved)
      return saved as T
    }
  }
  const groupSyncRunMatch = pathname.match(/^\/channels\/(\d+)\/group-sync-policy\/(preview|run)$/)
  if (groupSyncRunMatch && method === "POST") {
    const channelID = Number(groupSyncRunMatch[1])
    const dryRun = groupSyncRunMatch[2] === "preview"
    return {
      dry_run: dryRun,
      channel_id: channelID,
      scanned_groups: 2,
      covered_groups: 1,
      matched_groups: 1,
      new_groups: 0,
      existing_unsynced_groups: 1,
      orphan_keys: 0,
      deleted_keys: 0,
      provisioned: 0,
      keys_renamed: 0,
      accounts_renamed: 0,
      stale_accounts_deleted: 0,
      failed: 0,
      skipped: 1,
      warnings: [],
      items: [
        {
          upstream_group_name: "openai-vip",
          ratio: 0.8,
          status: "planned",
          reason: "上游分组已有密钥但尚未接入 Sub2API；执行时将直接复用（演示模式）",
        },
      ],
      ran_at: new Date().toISOString(),
      applied: false,
    } as T
  }
  const keyMaintenanceMatch = pathname.match(/^\/channels\/(\d+)\/keys-workspace\/maintenance$/)
  if (keyMaintenanceMatch && method === "POST") {
    const body = typeof options.body === "string" ? (JSON.parse(options.body) as { action?: string; dry_run?: boolean }) : {}
    return {
      action: body.action || "all",
      dry_run: Boolean(body.dry_run),
      duplicate_keys: 0,
      orphan_keys: 0,
      missing_groups: 0,
      renameable_keys: 0,
      stale_accounts: 0,
      deleted: 0,
      created: 0,
      renamed: 0,
      accounts_renamed: 0,
      deleted_accounts: 0,
      failed: 0,
      items: [],
    } as T
  }
  if (pathname === "/ohlao/groups") {
    if (method === "GET") {
      return [...demoLocalGroups] as T
    }
    if (method === "POST") {
      const body = typeof options.body === "string" ? (JSON.parse(options.body) as Record<string, unknown>) : {}
      const created = {
        id: nextDemoLocalGroupID(),
        name: String(body.name || "New-Group"),
        description: String(body.description || ""),
        platform: String(body.platform || "openai"),
        rate_multiplier: Number(body.rate_multiplier ?? 1),
        status: String(body.status || "active"),
      }
      demoLocalGroups.push(created)
      return created as T
    }
  }
  const localGroupItemMatch = pathname.match(/^\/ohlao\/groups\/(\d+)$/)
  if (localGroupItemMatch) {
    const gid = Number(localGroupItemMatch[1])
    const idx = demoLocalGroups.findIndex((g) => g.id === gid)
    if (method === "PUT" && idx >= 0) {
      const body = typeof options.body === "string" ? (JSON.parse(options.body) as Record<string, unknown>) : {}
      demoLocalGroups[idx] = {
        ...demoLocalGroups[idx],
        name: body.name != null ? String(body.name) : demoLocalGroups[idx].name,
        description: body.description != null ? String(body.description) : demoLocalGroups[idx].description,
        platform: body.platform != null ? String(body.platform) : demoLocalGroups[idx].platform,
        rate_multiplier: body.rate_multiplier != null ? Number(body.rate_multiplier) : demoLocalGroups[idx].rate_multiplier,
        status: body.status != null ? String(body.status) : demoLocalGroups[idx].status,
      }
      return demoLocalGroups[idx] as T
    }
    if (method === "DELETE" && idx >= 0) {
      demoLocalGroups.splice(idx, 1)
      return { ok: true, id: gid } as T
    }
  }
  if (pathname === "/ohlao/upstream-models/pricing-sync/preview" && method === "POST") {
    const body = typeof options.body === "string" ? (JSON.parse(options.body) as Record<string, unknown>) : {}
    const gid = Number(body.target_group_id || demoLocalGroups[0]?.id || 1)
    const chId = Number(body.channel_id || 101)
    const upGroup = String(body.upstream_group || "")
    const priceMode = body.price_mode === "effective" ? "effective" : "standard"
    const onlyMismatch = Boolean(body.only_mismatch_or_missing)
    const filterModels = Array.isArray(body.models) ? new Set(body.models.map((m) => String(m).toLowerCase())) : null
    const target = demoLocalGroups.find((g) => g.id === gid) ?? demoLocalGroups[0]
    const offers = DEMO_MODEL_PLAZA_AGG.flatMap((m) => m.offers).filter((o) => {
      if (Number(o.ChannelID) !== chId) return false
      if (upGroup && String(o.GroupName || "") !== upGroup) return false
      if (filterModels && !filterModels.has(String(o.ModelName || "").toLowerCase())) return false
      return true
    })
    const items = offers.map((o, idx) => {
      const stdIn = Number(o.standard_input_per_1m || 0)
      const stdOut = Number(o.standard_output_per_1m || 0)
      const effIn = Number(o.effective_input_per_1m || stdIn)
      const effOut = Number(o.effective_output_per_1m || stdOut)
      const in1m = priceMode === "effective" ? effIn : stdIn
      const out1m = priceMode === "effective" ? effOut : stdOut
      const mismatch = ["mismatch_high", "mismatch_low", "mismatch_mixed"].includes(String(o.price_vs_official_status || "")) || idx === 0
      const hasCurrent = idx === 0
      const status = in1m <= 0 && out1m <= 0 ? "skipped" : hasCurrent ? "update" : "add"
      const selected = (status === "add" || status === "update") && (!onlyMismatch || mismatch)
      return {
        model_name: String(o.ModelName),
        channel_id: chId,
        channel_name: String(o.ChannelName || "Demo Channel"),
        upstream_group: String(o.GroupName || upGroup || "default"),
        platform: String(o.Platform || target?.platform || "openai"),
        category: String(o.Category || "text"),
        status,
        price_vs_official_status: mismatch ? "mismatch_high" : "match",
        reference_source: hasCurrent ? "local_sub2api" : "official",
        mismatch_or_missing: mismatch || !hasCurrent,
        selected,
        current: hasCurrent ? { billing_mode: "token", input_per_1m: Number((in1m * 0.9).toFixed(4)), output_per_1m: Number((out1m * 0.9).toFixed(4)) } : null,
        proposed: in1m > 0 || out1m > 0 ? { billing_mode: "token", input_per_1m: in1m, output_per_1m: out1m } : null,
      }
    })
    const add = items.filter((i) => i.status === "add").length
    const update = items.filter((i) => i.status === "update").length
    const unchanged = items.filter((i) => i.status === "unchanged").length
    const skipped = items.filter((i) => i.status === "skipped").length
    const mismatchCount = items.filter((i) => i.mismatch_or_missing).length
    const selectedCount = items.filter((i) => i.selected).length
    const warnings =
      priceMode === "effective" && target && Math.abs(target.rate_multiplier - 1) > 0.001
        ? [`目标分组「${target.name}」当前倍率为 ${target.rate_multiplier}×，写入「上游折后实价」后用户结算会再乘以 ${target.rate_multiplier}×`]
        : []
    return {
      target_group: {
        id: target?.id ?? gid,
        name: target?.name ?? "Claude-Pro",
        platform: target?.platform ?? "anthropic",
        rate_multiplier: target?.rate_multiplier ?? 1,
        existing_pricing_count: 2,
      },
      price_mode: priceMode,
      only_mismatch_or_missing: onlyMismatch,
      warnings,
      summary: {
        total: items.length,
        add,
        update,
        unchanged,
        skipped,
        mismatch_or_missing: mismatchCount,
        selected_count: selectedCount,
        preserved_existing: 1,
      },
      items,
    } as T
  }
  if (pathname === "/ohlao/upstream-models/pricing-sync/apply" && method === "POST") {
    const body = typeof options.body === "string" ? (JSON.parse(options.body) as Record<string, unknown>) : {}
    const gid = Number(body.target_group_id || demoLocalGroups[0]?.id || 1)
    const target = demoLocalGroups.find((g) => g.id === gid) ?? demoLocalGroups[0]
    const models = Array.isArray(body.models) ? body.models.map((m) => String(m)) : []
    return {
      target_group: {
        id: target?.id ?? gid,
        name: target?.name ?? "Claude-Pro",
        rate_multiplier: target?.rate_multiplier ?? 1,
      },
      price_mode: body.price_mode === "effective" ? "effective" : "standard",
      applied_models: models,
      added_count: Math.max(0, models.length - 1),
      updated_count: models.length > 0 ? 1 : 0,
      skipped_count: 0,
      total_group_entries: models.length + 1,
    } as T
  }
  if (pathname === "/ohlao/upstream-status/verify" && method === "POST") {
    return {
      verified_at: new Date().toISOString(),
      channels: DEMO_CHANNELS.map((c) => ({ channel_id: c.id, channel_name: c.name, group_count: 2, verified_at: new Date().toISOString() })),
      failed: 0,
    } as T
  }
  const schedulerGroupAccMatch = pathname.match(/^\/ohlao\/scheduler\/groups\/(\d+)\/accounts(?:\/(\d+))?$/)
  if (schedulerGroupAccMatch && (method === "POST" || method === "DELETE")) {
    const groupID = Number(schedulerGroupAccMatch[1])
    if (method === "DELETE") {
      return { removed: true, group_id: groupID, account_id: Number(schedulerGroupAccMatch[2] ?? 0) } as T
    }
    const body = typeof options.body === "string" ? (JSON.parse(options.body) as { account_ids?: number[] }) : {}
    const count = Array.isArray(body.account_ids) ? body.account_ids.length : 0
    return { group_id: groupID, added: count, exists: 0, failed: 0, results: [] } as T
  }

  // Write requests succeed gracefully in-memory inside Demo Mode
  if (method !== "GET" && method !== "HEAD") {
    if (pathname === "/settings/config") {
      return {
        applied: true,
        applied_sections: ["scheduler", "notifications", "proxy", "upstream"],
        message: "在线演示模式：配置已保存并立即生效",
      } as T
    }
    if (pathname === "/settings/apply") {
      return {
        applied: true,
        applied_sections: ["scheduler", "notifications"],
        message: "在线演示模式：已模拟热重载配置",
      } as T
    }
    if (pathname === "/instances/main/test-connection") {
      return {
        ok: true,
        db_configured: true,
        db_ok: true,
        db_tables_ok: true,
        api_configured: true,
        api_ok: true,
        group_count: 6,
        write_disabled: false,
        capabilities: {
          scoped_key: false,
          groups_read: true,
          accounts_read: true,
          account_health_read: true,
          summary: "全功能权限就绪（含分组管理、账号自愈与健康分体检）",
        },
      } as T
    }
    if (/^\/ohlao\/scheduler\/accounts\/\d+\/test$/.test(pathname)) {
      return {
        ok: true,
        latency_ms: 268,
        model_id: "gpt-4o-mini",
        status: "ok",
      } as T
    }
    if (/^\/ohlao\/scheduler\/accounts\/\d+\/(?:recover-state|clear-error|clear-rate-limit)$/.test(pathname)) {
      return {
        ok: true,
        message: "在线演示模式：已完成账号状态一键恢复",
      } as T
    }
    if (/^\/owned-sites\/\d+\/newapi\/channels\/batch$/.test(pathname)) {
      return {
        action: "test",
        total: 4,
        succeeded: 4,
        failed: 0,
        results: [],
      } as T
    }
    if (/^\/owned-sites\/\d+\/newapi\/channels\/\d+\/fetch-models$/.test(pathname)) {
      return {
        models: ["gpt-4o", "gpt-4o-mini", "claude-sonnet-4-5", "gemini-2.5-pro"],
        count: 4,
      } as T
    }
    if (/^\/owned-sites\/\d+\/newapi\/autopilot\/run$/.test(pathname)) {
      return {
        scanned_channels: 4,
        created: 1,
        cleared: 0,
        active_pending: 1,
      } as T
    }
    if (pathname === "/notifications/channels/test-draft") {
      return {
        ok: true,
        message: "在线演示模式：测试消息已发送",
      } as T
    }
    if (pathname === "/settings/proxy/test") {
      return {
        ok: true,
        latency_ms: 42,
        ip: "203.0.113.10",
        provider: "Demo Edge",
      } as T
    }
    const dismissMatch = pathname.match(/^\/ohlao\/autopilot\/actions\/(\d+)\/(?:dismiss|apply|rollback)$/)
    if (dismissMatch) {
      dismissedAutopilotIds.add(Number(dismissMatch[1]))
      return {
        applied: true,
        overview: {
          ...DEMO_AUTOPILOT_OVERVIEW,
          pending_actions: DEMO_AUTOPILOT_OVERVIEW.pending_actions.filter((a) => !dismissedAutopilotIds.has(a.id)),
        },
      } as T
    }
    return {
      ok: true,
      demo: true,
      message: "在线演示模式：已模拟执行操作（未写入真实后端）",
    } as T
  }

  return DEMO_UNHANDLED
}
