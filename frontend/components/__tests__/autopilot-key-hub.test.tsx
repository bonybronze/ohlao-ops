import { describe, expect, it, vi, beforeEach } from "vitest"
import { render, screen, fireEvent, waitFor } from "@testing-library/react"
import { KeyHubPanel } from "@/features/channel-keys/key-hub-panel"
import { AutopilotInboxPanel } from "@/features/channel-keys/autopilot-inbox-panel"

const apiFetchMock = vi.fn()

vi.mock("@/lib/api", () => ({
  apiFetch: (...args: unknown[]) => apiFetchMock(...args),
  getToken: () => null,
}))

const toastSuccessMock = vi.fn()

vi.mock("sonner", () => ({
  toast: {
    success: (...args: unknown[]) => toastSuccessMock(...args),
    info: vi.fn(),
    error: vi.fn(),
    warning: vi.fn(),
  },
}))

describe("KeyHubPanel & AutopilotInboxPanel", () => {
  beforeEach(() => {
    apiFetchMock.mockReset()
    toastSuccessMock.mockReset()
  })

  it("renders cross-channel Key Hub items, filters arbitrage, and toggles standby", async () => {
    apiFetchMock.mockImplementation((path: string) => {
      if (path === "/ohlao/key-hub/overview") {
        return Promise.resolve({
          summary: {
            total_keys: 2,
            linked_keys: 1,
            unlinked_keys: 1,
            invalid_keys: 1,
            arbitrage_keys: 1,
            inverted_keys: 0,
            standby_approved: 0,
            channel_count: 2,
          },
          items: [
            {
              id: 1,
              channel_id: 10,
              channel_name: "MD",
              channel_type: "newapi",
              channel_balance: 88.5,
              upstream_key_id: 101,
              key_name: "MD-OLD-01",
              key_masked: "sk-md***01",
              upstream_group: "ChatGPT-Legacy",
              inferred_platform: "openai",
              upstream_ratio: 0.14,
              effective_ratio: 0.14,
              upstream_status: -1,
              unlimited_quota: true,
              remain_quota: 0,
              used_quota: 0,
              capability_tags: ["no_degrade"],
              standby_approved: false,
              standby_group_ids: [],
              linked_account_ids: [6186],
              linked_group_ids: [168],
              health_flag: "removed",
              missing_streak: 2,
              last_seen_at: "2026-12-09T00:00:00Z",
            },
            {
              id: 2,
              channel_id: 17,
              channel_name: "SIX",
              channel_type: "newapi",
              channel_balance: 210.0,
              upstream_key_id: 202,
              key_name: "SIX-FAST-NEW",
              key_masked: "sk-six***02",
              upstream_group: "ChatGPT-UltraFast",
              inferred_platform: "openai",
              upstream_ratio: 0.12,
              effective_ratio: 0.12,
              upstream_status: 1,
              unlimited_quota: true,
              remain_quota: 0,
              used_quota: 0,
              capability_tags: ["ultrafast_free"],
              standby_approved: false,
              standby_group_ids: [],
              linked_account_ids: [],
              linked_group_ids: [],
              health_flag: "arbitrage",
              missing_streak: 0,
              last_seen_at: "2026-12-09T00:00:00Z",
            },
          ],
          synced_at: "2026-12-09T00:00:00Z",
          generated_at: "2026-12-09T00:01:00Z",
        })
      }
      if (path === "/ohlao/key-hub/keys/17/202/standby") {
        return Promise.resolve({ standby_approved: true })
      }
      return Promise.resolve({})
    })

    const onOpenChannel = vi.fn()
    render(<KeyHubPanel sub2Enabled onOpenChannel={onOpenChannel} />)

    expect(await screen.findByText("MD-OLD-01")).toBeTruthy()
    expect(screen.getByText("SIX-FAST-NEW")).toBeTruthy()

    // Filter to arbitrage only.
    fireEvent.click(screen.getByRole("button", { name: /低价未接入/ }))
    expect(screen.queryByText("MD-OLD-01")).toBeNull()
    expect(screen.getByText("SIX-FAST-NEW")).toBeTruthy()

    // Approve standby.
    fireEvent.click(screen.getByRole("button", { name: "设为预备" }))
    await waitFor(() => {
      expect(apiFetchMock).toHaveBeenCalledWith(
        "/ohlao/key-hub/keys/17/202/standby",
        expect.objectContaining({ method: "POST" }),
      )
    })
  })

  const preview = {
    dry_run: true, can_apply: true, can_edit: true, pending: 3, checked: 4, failed: 1, skipped: 1, unchanged: 0,
    items: [
      { account_id: 11, account_name: "A", platform: "openai", status: "pending", version: "a", prev_count: 2, current_mapping: { old: "old", alias: "target" }, upstream_models: ["old", "new-one", "other"], added_models: ["new-one", "other"] },
      { account_id: 12, account_name: "B", platform: "anthropic", status: "pending", version: "b", prev_count: 1, current_mapping: { second: "second" }, upstream_models: ["new-one", "second"], added_models: ["new-one"] },
      { account_id: 13, account_name: "C", platform: "openai", status: "pending", version: "c", prev_count: 0, upstream_models: ["new-one"], added_models: ["new-one"] },
      { account_id: 14, account_name: "D", status: "failed", error: "上游返回 HTTP 503" },
    ],
  }
  const syncPath = "/ohlao/key-hub/sync-models"
  const hub = { items: [], summary: {} }
  const success = { dry_run: false, updated: 1, failed: 0, items: [] }
  const openEditor = async () => {
    render(<KeyHubPanel sub2Enabled onOpenChannel={vi.fn()} />)
    fireEvent.click(await screen.findByRole("button", { name: "同步上游模型" }))
    await screen.findByText("模型白名单")
  }
  const setInput = (label: string, value: string) => fireEvent.change(screen.getByLabelText(label), { target: { value } })
  const keyPath = "/ohlao/key-hub/keys/7/42/models"
  const keyHub = (ids: number[]) => ({ summary: { total_keys: 1 }, items: [{ channel_id: 7, upstream_key_id: 42, channel_name: "Relay",
    key_name: "one-key", key_masked: "sk-***42", linked_account_ids: ids, health_flag: "ok", effective_ratio: 1 }] })
  const readKey = (n = 1) => ({ ...preview, items: preview.items.slice(0, n).map(a => ({ ...a, status: "unchanged", upstream_models: undefined, added_models: undefined })) })

  it("opens a key in one click, discovers only on demand, keeps manual edits and saves without another dialog", async () => {
    apiFetchMock.mockResolvedValueOnce(keyHub([11])).mockResolvedValueOnce(readKey())
      .mockRejectedValueOnce(new Error("offline")).mockResolvedValueOnce({ ...preview, items: [preview.items[0]] }).mockResolvedValueOnce(success)
    render(<KeyHubPanel sub2Enabled onOpenChannel={vi.fn()} />)
    fireEvent.click(await screen.findByText("sk-***42"))
    expect(await screen.findByText("old")).toBeTruthy()
    expect(screen.queryByLabelText("搜索模型或账号")).toBeNull()
    expect(screen.queryByText("全选匹配项")).toBeNull()
    expect(apiFetchMock).toHaveBeenCalledTimes(2)
    expect(apiFetchMock).toHaveBeenLastCalledWith(keyPath, expect.objectContaining({ body: '{"dry_run":true}' }))
    setInput("自定义模型名称", "manual")
    fireEvent.click(screen.getByText("填入"))
    fireEvent.click(screen.getByText("同步上游支持的模型"))
    expect(await screen.findByText(/同步失败.*offline/)).toBeTruthy()
    expect(screen.getByText("manual")).toBeTruthy()
    fireEvent.click(screen.getByText("同步上游支持的模型"))
    expect(await screen.findByText("new-one")).toBeTruthy()
    expect(apiFetchMock).toHaveBeenLastCalledWith(keyPath, expect.objectContaining({ body: '{"dry_run":true,"fetch_upstream":true}' }))
    fireEvent.click(screen.getByLabelText("移除 other"))
    fireEvent.click(screen.getByText("模型映射"))
    fireEvent.click(screen.getByLabelText("删除映射 alias 到 target"))
    fireEvent.click(screen.getByText("保存"))
    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull())
    expect(toastSuccessMock).toHaveBeenCalledWith("模型设置已保存")
    expect(apiFetchMock.mock.calls.slice(1).every(([path]) => path === keyPath)).toBe(true)
    expect(JSON.parse(apiFetchMock.mock.calls.at(-1)?.[1].body)).toEqual({ dry_run: false, selections: [
      { account_id: 11, version: "a", models: ["new-one"], mappings: [{ source: "manual", target: "manual" }], remove_models: ["alias"] },
    ] })
  })

  it("discards changes on cancel and only changes matching entries across multiple bindings", async () => {
    apiFetchMock.mockResolvedValueOnce(keyHub([11, 12])).mockResolvedValueOnce(readKey(2)).mockResolvedValueOnce(readKey(2)).mockResolvedValueOnce(success)
    render(<KeyHubPanel sub2Enabled onOpenChannel={vi.fn()} />)
    fireEvent.click(await screen.findByText("one-key"))
    fireEvent.click(await screen.findByText("清除所有模型"))
    fireEvent.click(screen.getByText("取消"))
    expect(apiFetchMock).toHaveBeenCalledTimes(2)
    fireEvent.click(screen.getByText("one-key"))
    fireEvent.click(await screen.findByLabelText("移除 second"))
    fireEvent.click(screen.getByText("保存"))
    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull())
    expect(JSON.parse(apiFetchMock.mock.calls.at(-1)?.[1].body)).toEqual({ dry_run: false, selections: [
      { account_id: 12, version: "b", remove_models: ["second"] },
    ] })
  })

  it("does not offer editing on unlinked keys or expose a different binding from a stale overview", async () => {
    apiFetchMock.mockResolvedValueOnce(keyHub([])).mockResolvedValueOnce(keyHub([12])).mockResolvedValueOnce(readKey())
    const { unmount } = render(<KeyHubPanel sub2Enabled onOpenChannel={vi.fn()} />)
    expect(await screen.findByText("one-key")).toBeTruthy()
    expect(screen.queryByRole("button", { name: /编辑 one-key/ })).toBeNull()
    unmount()
    render(<KeyHubPanel sub2Enabled onOpenChannel={vi.fn()} />)
    fireEvent.click(await screen.findByText("one-key"))
    expect(await screen.findByText(/密钥绑定已变化/)).toBeTruthy()
    expect(screen.queryByText("模型白名单")).toBeNull()
  })

  const save = async (n: number) => {
    expect(apiFetchMock).toHaveBeenCalledTimes(2)
    fireEvent.click(screen.getByText(`保存（${n} 个账号）`))
    await screen.findByText("同步结果")
    return JSON.parse(apiFetchMock.mock.calls[2][1].body)
  }

  it("fills each selected account from its own upstream and saves mixed results without selecting blank accounts", async () => {
    apiFetchMock.mockResolvedValueOnce(hub).mockResolvedValueOnce(preview).mockResolvedValueOnce({
      dry_run: false, updated: 1, failed: 1, skipped: 0, items: [
        { account_id: 11, account_name: "A", status: "updated", added_models: ["new-one", "other"] },
        { account_id: 12, account_name: "B", status: "failed", error: "账号已变更，请重新检查" },
      ],
    })
    await openEditor()
    expect(screen.getByText("上游返回 HTTP 503")).toBeTruthy()
    expect(apiFetchMock).toHaveBeenLastCalledWith(syncPath, expect.objectContaining({ body: JSON.stringify({ dry_run: true }) }))
    setInput("搜索模型或账号", "new-one")
    fireEvent.click(screen.getByText("全选匹配项"))
    expect(screen.getByText("已选 2 个账号")).toBeTruthy()
    fireEvent.click(screen.getByText("同步上游支持的模型"))
    expect(await save(2)).toEqual({ dry_run: false, selections: [
      { account_id: 11, version: "a", models: ["new-one", "other"] }, { account_id: 12, version: "b", models: ["new-one"] },
    ] })
    expect(screen.getByText("账号已变更，请重新检查")).toBeTruthy()
    expect(screen.getByText(/已更新 1 个账号/)).toBeTruthy()
  })

  it("clears only the whitelist in the draft, without a second confirmation even when it becomes empty", async () => {
    apiFetchMock.mockResolvedValueOnce(hub).mockResolvedValueOnce(preview).mockResolvedValueOnce(success)
    await openEditor()
    fireEvent.click(screen.getByText("全选匹配项"))
    fireEvent.click(screen.getByText("清除所有模型"))
    expect(screen.getByText("0 个模型")).toBeTruthy()
    fireEvent.click(screen.getByText("模型映射"))
    expect(screen.getByText("alias")).toBeTruthy()
    expect(await save(2)).toEqual({ dry_run: false, selections: [
      { account_id: 11, version: "a", remove_models: ["old"] }, { account_id: 12, version: "b", remove_models: ["second"] },
    ] })
  })

  it("edits existing and custom entries even with no upstream additions, validates wildcard syntax and supports undo", async () => {
    apiFetchMock.mockResolvedValueOnce(hub).mockResolvedValueOnce({ ...preview, pending: 0, items: [{ ...preview.items[0], status: "unchanged", added_models: [] }] }).mockResolvedValueOnce(success)
    await openEditor()
    fireEvent.click(screen.getByText("同步最新支持模型"))
    expect(screen.getByLabelText("移除 gpt-5.6-luna")).toBeTruthy()
    expect(screen.queryByText("new-one")).toBeNull()
    fireEvent.click(screen.getByText("撤销修改"))
    fireEvent.click(screen.getByLabelText("移除 old"))
    setInput("自定义模型名称", " custom ")
    fireEvent.click(screen.getByText("填入"))
    fireEvent.click(screen.getByText("模型映射"))
    fireEvent.click(screen.getByLabelText("编辑映射 alias 到 target"))
    setInput("实际模型", "new-target")
    fireEvent.click(screen.getByText("更新映射"))
    setInput("请求模型", "client-*")
    setInput("实际模型", "bad*")
    fireEvent.click(screen.getByText("添加映射"))
    expect(screen.getByText(/实际模型不能包含通配符/)).toBeTruthy()
    setInput("实际模型", "private")
    fireEvent.click(screen.getByText("添加映射"))
    expect(await save(1)).toEqual({ dry_run: false, selections: [{ account_id: 11, version: "a", remove_models: ["old"], mappings: [
      { source: "custom", target: "custom" }, { source: "alias", target: "new-target" }, { source: "client-*", target: "private" },
    ] }] })
  })

  it("searches available models and deletes an alias without touching other entries", async () => {
    apiFetchMock.mockResolvedValueOnce(hub).mockResolvedValueOnce(preview).mockResolvedValueOnce(success)
    await openEditor()
    fireEvent.click(screen.getByLabelText("选择模型"))
    setInput("搜索模型", "new-one")
    fireEvent.click(screen.getByRole("button", { name: "new-one" }))
    fireEvent.click(screen.getByText("模型映射"))
    fireEvent.click(screen.getByLabelText("删除映射 alias 到 target"))
    expect(await save(1)).toEqual({ dry_run: false, selections: [{ account_id: 11, version: "a", remove_models: ["alias"], models: ["new-one"] }] })
  })

  it("requires a new preview after a write transport error and respects additive and read-only modes", async () => {
    apiFetchMock.mockResolvedValueOnce(hub).mockResolvedValueOnce({ ...preview, can_edit: false }).mockRejectedValueOnce(new Error("timeout"))
      .mockResolvedValueOnce({ ...preview, can_apply: false, can_edit: false })
    await openEditor()
    expect(screen.queryByText("清除所有模型")).toBeNull()
    expect(screen.queryByLabelText("移除 old")).toBeNull()
    fireEvent.click(screen.getByText("同步上游支持的模型"))
    fireEvent.click(screen.getByText("保存（1 个账号）"))
    expect(await screen.findByText(/写入结果未确认/)).toBeTruthy()
    expect(screen.queryByText("保存（1 个账号）")).toBeNull()
    fireEvent.click(screen.getByText("重新检查"))
    expect(await screen.findByText(/当前只读/)).toBeTruthy()
    expect(screen.queryByText("保存")).toBeNull()
    expect(apiFetchMock.mock.calls.map(([,opts]) => opts?.body && JSON.parse(opts.body).dry_run)).toEqual([undefined, true, false, true])
  })

  it("does not offer Sub2API model sync on New API", async () => {
    apiFetchMock.mockResolvedValue(keyHub([11]))
    render(<KeyHubPanel newAPI sub2Enabled onOpenChannel={vi.fn()} />)
    expect(await screen.findByText("NewAPI 上游密钥")).toBeTruthy()
    expect(screen.queryByText("同步上游模型")).toBeNull()
    expect(screen.queryByRole("button", { name: /编辑 one-key/ })).toBeNull()
  })

  it("blocks identical or whitelist-colliding mappings and keeps explicit deletions across upstream discovery", async () => {
    apiFetchMock.mockResolvedValueOnce(keyHub([11])).mockResolvedValueOnce(readKey())
      .mockResolvedValueOnce({ ...preview, items: [preview.items[0]] })
    render(<KeyHubPanel sub2Enabled onOpenChannel={vi.fn()} />)
    fireEvent.click(await screen.findByText("sk-***42"))
    expect(await screen.findByText("old")).toBeTruthy()
    // Explicitly remove existing model "old" before triggering upstream discovery.
    fireEvent.click(screen.getByLabelText("移除 old"))
    expect(screen.queryByLabelText("移除 old")).toBeNull()
    fireEvent.click(screen.getByText("同步上游支持的模型"))
    expect(await screen.findByText("new-one")).toBeTruthy()
    // "old" must stay removed instead of being resurrected from upstream_models.
    expect(screen.queryByLabelText("移除 old")).toBeNull()
    // Switch to mapping tab and verify validation against same-name & whitelist collision.
    fireEvent.click(screen.getByText("模型映射"))
    setInput("请求模型", "new-one")
    setInput("实际模型", "new-one")
    fireEvent.click(screen.getByText("添加映射"))
    expect(screen.getByText(/请在「模型白名单」中添加/)).toBeTruthy()
    setInput("实际模型", "new-one-alias")
    fireEvent.click(screen.getByText("添加映射"))
    expect(screen.getByText(/已在白名单中/)).toBeTruthy()
  })

  it("opens a scoped preview for a model notice rather than applying it directly", async () => {
    apiFetchMock.mockImplementation(async (path: string) => path === syncPath
      ? { ...preview, items: [preview.items[2]], pending: 1, checked: 1, failed: 0 }
      : path === "/ohlao/autopilot/overview" ? {
      policy: { enabled: false, mode: "observe" }, matrix: [], recent_auto_actions: [], write_disabled: true,
      summary: { pending_action_count: 1, p0_pending_count: 0, auto_applied_24h: 0, total_groups: 1 },
      pending_actions: [{ id: 88, kind: "model_drift", group_id: 7, group_name: "test group", title: "补映射", status: "pending",
        action_payload_json: JSON.stringify({ op: "sync_group_models" }), updated_at: new Date().toISOString() }],
    } : {})
    render(<AutopilotInboxPanel />)
    fireEvent.click(await screen.findByText("检查上游模型"))
    expect(await screen.findByText(/当前映射为空/)).toBeTruthy()
    expect(screen.queryByText(/全选匹配项/)).toBeNull()
    expect(apiFetchMock).toHaveBeenCalledWith(syncPath, expect.objectContaining({ body: JSON.stringify({ dry_run: true, group_id: 7 }) }))
  })

  it("renders Autopilot policy, matrix single-provider alert, and applies pending action", async () => {
    apiFetchMock.mockImplementation((path: string) => {
      if (path === "/ohlao/autopilot/overview") {
        return Promise.resolve({
          policy: {
            enabled: true,
            mode: "stop_loss",
            min_net_margin_pct: 5,
            recovery_margin_pct: 10,
            seller_discount_factor_pct: 5,
            min_unique_providers: 2,
            sync_account_cost_enabled: true,
            auto_rebalance_priority: true,
            real_cost_breaker_enabled: true,
            real_cost_min_samples: 5,
            real_cost_min_spend_usd: 1.5,
            real_cost_max_drift_pct: 15,
            auto_disable_invalid_keys: true,
            auto_model_sync_enabled: true,
            auto_standby_promote_enabled: false,
            hourly_loss_cap_usd: 0,
            blast_radius_max_per_10m: 6,
            operator_lock_minutes: 60,
            arbitrage_min_savings_pct: 15,
          },
          write_disabled: false,
          blast_radius_used_10m: 1,
          blast_radius_tripped: false,
          sub2api_connected: true,
          matrix: [
            {
              group_id: 174,
              group_name: "ChatGPT 官Key",
              platform: "openai",
              sell_rate: 0.18,
              net_sell_rate: 0.171,
              min_cost: 0.14,
              max_cost: 0.14,
              worst_spread: 0.04,
              worst_net_margin_pct: 18.1,
              active_accounts: 1,
              unique_providers: 1,
              min_unique_providers: 2,
              single_provider_risk: true,
              priority_inverted: false,
              empty_model_mapping_count: 0,
              health_level: "warning",
              issues: ["独立上游不足（1/2 家）"],
              capability_tags: ["official_key"],
              accounts: [],
              standby_candidates: [],
            },
          ],
          pending_actions: [
            {
              id: 42,
              dedup_key: "cost_drag:103:6100",
              kind: "cost_drag_account",
              severity: "p1",
              status: "pending",
              title: "贵杂号拖死差价：建议将 MD-HS-01 移出 ChatGPT 稳定",
              summary: "移出后仍保留 >=2 家独立上游且最坏净毛利升至 37.5%",
              deep_link: "/channels/keys?view=inbox&group_id=103",
              channel_id: 1,
              channel_name: "MD",
              account_id: 6100,
              account_name: "MD-HS-01",
              group_id: 103,
              group_name: "ChatGPT 稳定",
              upstream_key_id: 0,
              estimated_impact: 0,
              action_payload_json: "{}",
              before_json: "{}",
              after_json: "{}",
              error_message: "",
              can_rollback: false,
              created_at: "2026-12-09T00:00:00Z",
              updated_at: "2026-12-09T00:00:00Z",
            },
            {
              id: 43,
              dedup_key: "upstream_removed:10:id:77:14:123",
              kind: "upstream_removed",
              severity: "p0",
              status: "pending",
              title: "上游分组已移除：示例渠道·标准组 影响 [本地组]",
              summary: "在用密钥 Demo 绑定的上游分组 #77 已移除。",
              deep_link: "/autopilot?group_id=123",
              channel_id: 10,
              channel_name: "示例渠道",
              account_id: 0,
              account_name: "",
              group_id: 123,
              group_name: "本地组",
              upstream_key_id: 14,
              estimated_impact: 0,
              action_payload_json: "{}",
              before_json: "{}",
              after_json: "{}",
              error_message: "",
              can_rollback: false,
              created_at: "2026-12-09T00:00:00Z",
              updated_at: "2026-12-09T00:00:00Z",
            },
          ],
          recent_auto_actions: [
            {
              id: 41,
              dedup_key: "real_cost_surge:1:6186:168",
              kind: "real_cost_surge",
              severity: "p0",
              status: "auto_applied",
              title: "实测暗涨熔断：MD-FAST-01 已自动移出 168 组",
              summary: "实测成本击穿净售价，已自动止损",
              deep_link: "/channels/keys?view=inbox&group_id=168",
              channel_id: 1,
              channel_name: "MD",
              account_id: 6186,
              account_name: "MD-FAST-01",
              group_id: 168,
              group_name: "ChatGPT 免费UltraFast",
              upstream_key_id: 0,
              estimated_impact: 2.5,
              action_payload_json: "{}",
              before_json: "{}",
              after_json: "{}",
              error_message: "",
              can_rollback: true,
              created_at: "2026-12-09T00:00:00Z",
              updated_at: "2026-12-09T00:00:00Z",
            },
          ],
          summary: {
            total_groups: 1,
            single_provider_count: 1,
            priority_invert_count: 0,
            cost_drag_count: 1,
            empty_model_map_count: 0,
            pending_action_count: 2,
            p0_pending_count: 1,
            auto_applied_24h: 1,
          },
          generated_at: "2026-12-09T00:01:00Z",
        })
      }
      return Promise.resolve({ ok: true })
    })

    render(<AutopilotInboxPanel highlightGroupID={174} />)

    // 1. highlightGroupID=174 仅在矩阵中存在，自动切至「分组体检矩阵」定位高亮；护栏参数默认折叠且显示自解释边界提示
    expect(await screen.findByText("ChatGPT 官Key")).toBeTruthy()
    expect(screen.getByText(/T0 自动止损生效中/)).toBeTruthy()
    expect(screen.getByText("1 / 2 家 (1号)")).toBeTruthy()
    expect(screen.getByText("通知定位")).toBeTruthy()
    expect(screen.queryByText("低毛利提示线 (%)")).toBeNull()
    fireEvent.click(screen.getByRole("button", { name: /护栏参数/ }))
    expect(screen.getByText("低毛利提示线 (%)")).toBeTruthy()

    // 2. 查看真实移除告警、详情、关闭撤销与一键采纳
    fireEvent.click(screen.getByRole("button", { name: /变动待办箱/ }))
    expect(await screen.findByText(/贵杂号拖死差价/)).toBeTruthy()
    expect(screen.getByText(/上游分组已移除：示例渠道/)).toBeTruthy()
    expect(screen.getByText(/上游分组 #77 已移除/)).toBeTruthy()
    expect(screen.getAllByRole("button", { name: "一键采纳" })).toHaveLength(1)
    expect(screen.queryByText(/未返回|核对告警中的原名称是否存在/)).toBeNull()
    expect(screen.queryByText(/如已改名/)).toBeNull()
    fireEvent.click(screen.getAllByRole("button", { name: "详情" })[0])
    expect(screen.getByText(/目标分组/)).toBeTruthy()

    // 关闭待办 -> 乐观移出 -> 点击 Toast 撤销立即原地恢复，且未提交后端 /dismiss
    fireEvent.click(screen.getAllByRole("button", { name: "关闭该待办" })[0])
    expect(screen.queryByText(/贵杂号拖死差价/)).toBeNull()
    const dismissToastOpts = toastSuccessMock.mock.calls.at(-1)?.[1] as { action?: { label: string; onClick: () => void } } | undefined
    expect(dismissToastOpts?.action?.label).toBe("撤销关闭")
    dismissToastOpts?.action?.onClick()
    expect(await screen.findByText(/贵杂号拖死差价/)).toBeTruthy()
    expect(apiFetchMock).not.toHaveBeenCalledWith("/ohlao/autopilot/actions/42/dismiss", expect.anything())

    // 正式一键采纳并检查撤销回滚 Toast 动作
    fireEvent.click(screen.getByRole("button", { name: /一键采纳/ }))
    await waitFor(() => {
      expect(apiFetchMock).toHaveBeenCalledWith(
        "/ohlao/autopilot/actions/42/apply",
        expect.objectContaining({ method: "POST" }),
      )
    })

    // 3. 切换至「执行审计与回滚」执行一键回滚
    fireEvent.click(screen.getByRole("button", { name: /执行审计与回滚/ }))
    fireEvent.click(await screen.findByRole("button", { name: /一键回滚/ }))
    await waitFor(() => {
      expect(apiFetchMock).toHaveBeenCalledWith(
        "/ohlao/autopilot/actions/41/rollback",
        expect.objectContaining({ method: "POST" }),
      )
    })
  })

  it("keeps sample loss, low margin, price increase and legacy records advisory", async () => {
    const now = new Date().toISOString()
    apiFetchMock.mockResolvedValue({
      policy: { enabled: true, mode: "autopilot", min_net_margin_pct: 5, min_unique_providers: 2, blast_radius_max_per_10m: 5 },
      matrix: [], recent_auto_actions: [],
      summary: { pending_action_count: 5, p0_pending_count: 1, auto_applied_24h: 0, total_groups: 0 },
      pending_actions: ["sample_loss", "sample_low_margin", "sample_margin_observation", "upstream_price_increase", "real_cost_surge"].map((kind, i) => ({
        id: i + 1, kind, title: kind, summary: "提示示例", severity: "p1", status: "pending",
        action_payload_json: JSON.stringify({ op: i < 3 ? "cost_hint" : i === 3 ? "price_hint" : "remove_from_group", sample_latest_at: now }),
        updated_at: now, account_name: "sample", group_name: "group",
      })),
    })
    render(<AutopilotInboxPanel />)
    expect(await screen.findByText("sample_loss")).toBeTruthy()
    expect(screen.getByText("sample_low_margin")).toBeTruthy()
    expect(screen.getByText("sample_margin_observation")).toBeTruthy()
    expect(screen.getByText("upstream_price_increase")).toBeTruthy()
    expect(screen.getByText(/旧口径成本记录/)).toBeTruthy()
    expect(screen.getAllByText(/最新样本/)).toHaveLength(5)
    expect(screen.queryByRole("button", { name: "一键采纳" })).toBeNull()
    expect(screen.getAllByRole("button", { name: "关闭该待办" })).toHaveLength(5)
    expect(apiFetchMock).not.toHaveBeenCalledWith(expect.stringMatching(/\/apply$/), expect.anything())
  })

  it("renders navigation links for advisory arbitrage/single-provider items and locks group priority order", async () => {
    const now = new Date().toISOString()
    apiFetchMock.mockImplementation((path: string) => {
      if (path === "/ohlao/autopilot/overview") {
        return Promise.resolve({
          policy: { enabled: false, mode: "observe", min_net_margin_pct: 5, min_unique_providers: 2, blast_radius_max_per_10m: 6 },
          write_disabled: false,
          blast_radius_used_10m: 0,
          blast_radius_tripped: false,
          sub2api_connected: true,
          matrix: [
            {
              group_id: 163,
              group_name: "CC MAX 特价",
              platform: "anthropic",
              sell_rate: 1.0,
              net_sell_rate: 0.95,
              min_cost: 0.4,
              max_cost: 0.8,
              worst_spread: 0.2,
              worst_net_margin_pct: 15.8,
              active_accounts: 2,
              unique_providers: 2,
              min_unique_providers: 2,
              single_provider_risk: false,
              priority_inverted: true,
              priority_order_locked: false,
              empty_model_mapping_count: 0,
              health_level: "warning",
              issues: ["组内优先级倒挂（便宜号排在贵号后面）"],
              capability_tags: ["cc_max"],
              accounts: [],
              standby_candidates: [],
            },
          ],
          pending_actions: [
            {
              id: 101,
              dedup_key: "priority_inverted_group:163",
              kind: "priority_inverted",
              severity: "p1",
              status: "pending",
              title: "优先级倒挂：CC MAX 特价 按成本重排组内优先级（HJM-CMT-01 等 2 号）",
              summary: "建议整组按成本分梯队重排：P10:HJM-CMT-01(0.400x) → P20:XT-CMT-01(0.800x)",
              deep_link: "/autopilot?group_id=163",
              group_id: 163,
              group_name: "CC MAX 特价",
              action_payload_json: JSON.stringify({ op: "rebalance_group_priority", group_id: 163, items: [] }),
              updated_at: now,
            },
            {
              id: 102,
              dedup_key: "arbitrage:8:uf:103",
              kind: "arbitrage_opportunity",
              severity: "p1",
              status: "pending",
              title: "低价套利机会：Upstream-B·专属组",
              summary: "可前往密钥管理一键建号同步上线。",
              deep_link: "/channels/keys?channel_id=8",
              group_id: 103,
              group_name: "ChatGPT 稳定",
              action_payload_json: JSON.stringify({ op: "arbitrage_review", channel_id: 8 }),
              updated_at: now,
            },
            {
              id: 103,
              dedup_key: "single_provider:152",
              kind: "single_provider_risk",
              severity: "p0",
              status: "pending",
              title: "分组断流风险：Kimi 当前无可用活跃账号",
              summary: "暂无已入库合规备胎，请在上游渠道新增可用号源",
              deep_link: "/channels/key-hub",
              group_id: 152,
              group_name: "Kimi",
              action_payload_json: JSON.stringify({ op: "single_provider_alert", group_id: 152 }),
              updated_at: now,
            },
          ],
          recent_auto_actions: [],
          summary: {
            total_groups: 1,
            single_provider_count: 0,
            priority_invert_count: 1,
            cost_drag_count: 0,
            empty_model_map_count: 0,
            pending_action_count: 3,
            p0_pending_count: 1,
            auto_applied_24h: 0,
          },
          generated_at: now,
        })
      }
      return Promise.resolve({ priority_order_locked: true })
    })

    render(<AutopilotInboxPanel />)
    expect(await screen.findByText(/按成本重排组内优先级/)).toBeTruthy()
    // Only priority_inverted renders 一键采纳; arbitrage_review & single_provider_alert render navigation links instead.
    expect(screen.getAllByRole("button", { name: "一键采纳" })).toHaveLength(1)
    expect(screen.getByRole("button", { name: /核对并入备用池/ })).toBeTruthy()
    expect(screen.getByRole("link", { name: /去密钥池/ })).toBeTruthy()

    // Clicking 锁定编排 calls PUT /ohlao/autopilot/contracts/163 and optimistically removes the inverted item.
    fireEvent.click(screen.getByRole("button", { name: /锁定编排/ }))
    await waitFor(() => {
      expect(apiFetchMock).toHaveBeenCalledWith(
        "/ohlao/autopilot/contracts/163",
        expect.objectContaining({ method: "PUT" }),
      )
    })
  })

  it("renders unified AutopilotRulesPanel precedence strip, scene presets, and independent rate_guard_enabled toggle", async () => {
    const now = new Date().toISOString()
    apiFetchMock.mockImplementation((path: string) => {
      if (path === "/ohlao/autopilot/overview") {
        return Promise.resolve({
          policy: {
            enabled: false,
            mode: "observe",
            rate_guard_enabled: true,
            min_net_margin_pct: 0,
            recovery_margin_pct: 0,
            seller_discount_factor_pct: 0,
            min_unique_providers: 2,
            sync_account_cost_enabled: false,
            auto_rebalance_priority: false,
            real_cost_breaker_enabled: true,
            real_cost_min_samples: 5,
            real_cost_min_spend_usd: 1.5,
            real_cost_max_drift_pct: 15,
            auto_disable_invalid_keys: false,
            auto_model_sync_enabled: false,
            auto_standby_promote_enabled: false,
            official_outage_guard_enabled: true,
            hourly_loss_cap_usd: 0,
            blast_radius_max_per_10m: 6,
            operator_lock_minutes: 60,
            arbitrage_min_savings_pct: 15,
          },
          write_disabled: false,
          blast_radius_used_10m: 0,
          blast_radius_tripped: false,
          sub2api_connected: true,
          matrix: [],
          pending_actions: [],
          recent_auto_actions: [],
          summary: {
            total_groups: 0,
            single_provider_count: 0,
            priority_invert_count: 0,
            cost_drag_count: 0,
            empty_model_map_count: 0,
            pending_action_count: 0,
            p0_pending_count: 0,
            auto_applied_24h: 0,
          },
          generated_at: now,
        })
      }
      if (path === "/ohlao/autopilot/policy") {
        return Promise.resolve({
          enabled: true,
          mode: "stop_loss",
          rate_guard_enabled: true,
        })
      }
      return Promise.resolve({})
    })

    render(<AutopilotInboxPanel />)
    expect(await screen.findByText(/裁决优先级：人工锁定分组/)).toBeTruthy()
    expect(screen.getByText(/① 倒挂止损与自动调价/)).toBeTruthy()
    expect(screen.getByText(/倍率守卫自动移出（独立开关）/)).toBeTruthy()

    // Selecting "稳健止损 · 推荐" scene preset enables stop_loss + rate_guard_enabled and saves via PUT
    fireEvent.click(screen.getByRole("button", { name: /稳健止损/ }))
    fireEvent.click(screen.getByRole("button", { name: /保存策略/ }))
    await waitFor(() => {
      const putCall = apiFetchMock.mock.calls.find(
        ([url, opts]) => url === "/ohlao/autopilot/policy" && (opts as { method?: string } | undefined)?.method === "PUT",
      )
      expect(putCall).toBeTruthy()
      const body = JSON.parse(String((putCall?.[1] as { body?: string })?.body ?? "{}"))
      expect(body.enabled).toBe(true)
      expect(body.mode).toBe("stop_loss")
      expect(body.rate_guard_enabled).toBe(true)
      expect(body.sync_account_cost_enabled).toBe(false)
    })
  })
})
