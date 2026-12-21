import { fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { MemoryRouter, Route, Routes } from 'react-router-dom'
import { afterEach, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest'
import ChannelKeysPage from '@/app/channel-keys-page'
import { resetQuerySnapshotCache } from '@/lib/queries'

let mockIsMainInstance = true

vi.mock('@/lib/ops-workspace-context', () => ({
  useOpsWorkspace: () => ({
    selectedInstanceID: mockIsMainInstance ? 'main' : 'site:7',
    isMainInstance: mockIsMainInstance,
    selectInstance: vi.fn(),
  }),
}))

beforeAll(() => {
  globalThis.ResizeObserver = class ResizeObserver {
    observe() {}
    unobserve() {}
    disconnect() {}
  }
})

describe('ChannelKeysPage', () => {
  beforeEach(() => {
    resetQuerySnapshotCache()
    window.localStorage.clear()
    window.sessionStorage.clear()
    mockIsMainInstance = true
  })

  afterEach(() => {
    vi.restoreAllMocks()
    vi.unstubAllGlobals()
    resetQuerySnapshotCache()
  })

  it('NewAPI 视角即使双实例已连接也只创建上游密钥', async () => {
    mockIsMainInstance = false
    const payloads: unknown[] = []
    vi.stubGlobal('fetch', vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      const path = String(input)
      if (path.endsWith('/system/capabilities')) return Response.json({ data: { sub2api_connected: true, sub2api_configured: true } })
      if (path.endsWith('/channels')) return Response.json({ data: [{ id: 1, name: 'XT', type: 'newapi', site_url: 'https://xt.example.com', username: 'admin', monitor_enabled: true }] })
      if (path.endsWith('/keys-workspace/provision')) {
        payloads.push(JSON.parse(String(init?.body)))
        return Response.json({ data: { upstream_key: { id: 99, name: 'test' } } })
      }
      if (path.endsWith('/keys-workspace')) return Response.json(buildWorkspacePayload())
      return Response.json({ data: [] })
    }))
    render(<MemoryRouter initialEntries={['/channels/keys?channel_id=1']}><ChannelKeysPage /></MemoryRouter>)
    expect(await screen.findByText('sk-plus****1234')).toBeInTheDocument()
    expect(screen.queryByText('#701')).not.toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: /新增密钥/ }))
    const dialog = await screen.findByRole('dialog')
    fireEvent.click(within(dialog).getByRole('button', { name: '仅新建上游密钥' }))
    await waitFor(() => expect(payloads).toEqual([expect.objectContaining({ sync_to_sub2api: false })]))
  })

  it('NewAPI 视角展示自动匹配渠道、一键认领建议以及行内关联与推送弹窗', async () => {
    mockIsMainInstance = false
    const mutations: Array<{ url: string; method: string; body?: unknown }> = []
    vi.stubGlobal('fetch', vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      const path = String(input)
      const method = (init?.method ?? 'GET').toUpperCase()
      if (method !== 'GET') {
        mutations.push({
          url: path,
          method,
          body: init?.body ? JSON.parse(String(init.body)) : undefined,
        })
      }
      if (path.endsWith('/system/capabilities')) {
        return Response.json({ data: { sub2api_connected: false, sub2api_configured: false } })
      }
      if (path.endsWith('/channels')) {
        return Response.json({
          data: [{ id: 1, name: 'XT', type: 'newapi', site_url: 'https://xt.example.com', username: 'admin', monitor_enabled: true }],
        })
      }
      if (path.endsWith('/keys-workspace/newapi-link')) {
        return Response.json({ data: { channel_id: 23, sales_groups: ['default'] } })
      }
      if (path.endsWith('/keys-workspace/newapi-push')) {
        return Response.json({ data: { channel_id: 25, name: 'XT · spare', group: 'vip', status: 2 } })
      }
      if (path.endsWith('/keys-workspace')) {
        return Response.json({
          data: {
            channel: {
              id: 1,
              name: 'XT',
              type: 'newapi',
              site_url: 'https://xt.example.com',
              username: 'admin',
              monitor_enabled: true,
              last_balance: 188.5,
              balance_threshold: 10,
              sort_order: 1,
            },
            sub2api_connected: false,
            can_write: false,
            newapi_connected: true,
            newapi_source_mode: 'api',
            newapi_key_read_blocked: true,
            newapi_key_read_hint: '当前 NewAPI 实例禁止 Admin API 直接读取渠道 Key',
            newapi_can_write: true,
            newapi_groups: ['default', 'vip'],
            newapi_channels: [
              { id: 23, name: 'XT-OpenAI', groups: ['default'], status: 1, base_url: 'https://xt.example.com', same_domain: true },
            ],
            upstream_groups: [],
            sub2api_groups: [],
            platform_defaults: [],
            summary: { total_keys: 2, synced_keys: 1, unsynced_keys: 1, upstream_group_count: 0 },
            items: [
              {
                id: 11,
                key: 'sk-auto****1111',
                key_masked_view: 'sk-auto****1111',
                name: 'primary',
                status: 'active',
                group: 'vip',
                group_name: 'vip',
                group_ratio: 0.08,
                quota: 0,
                quota_used: 0,
                unlimited_quota: true,
                expired_time: -1,
                model_limits_enabled: false,
                cross_group_retry: false,
                rate_limit_5h: 0,
                rate_limit_1d: 0,
                rate_limit_7d: 0,
                usage_5h: 0,
                usage_1d: 0,
                usage_7d: 0,
                linked_channel_ids: [11],
                linked_newapi_channels: [
                  { id: 11, name: 'XT-Primary', status: 1, groups: ['default', 'vip'], match_source: '精确 key 匹配' },
                ],
                sales_groups: ['default', 'vip'],
                linked_accounts: [],
                synced_to_sub2api: false,
              },
              {
                id: 12,
                key: 'sk-spare****2222',
                key_masked_view: 'sk-spare****2222',
                name: 'spare',
                status: 'active',
                group: 'default',
                group_name: 'default',
                group_ratio: 0.1,
                quota: 0,
                quota_used: 0,
                unlimited_quota: true,
                expired_time: -1,
                model_limits_enabled: false,
                cross_group_retry: false,
                rate_limit_5h: 0,
                rate_limit_1d: 0,
                rate_limit_7d: 0,
                usage_5h: 0,
                usage_1d: 0,
                usage_7d: 0,
                linked_channel_ids: [],
                linked_newapi_channels: [],
                suggested_newapi_channel: { id: 23, name: 'XT-OpenAI', status: 1, groups: ['default'] },
                sales_groups: [],
                linked_accounts: [],
                synced_to_sub2api: false,
              },
            ],
          },
        })
      }
      return Response.json({ data: [] })
    }))

    render(<MemoryRouter initialEntries={['/channels/keys?channel_id=1']}><ChannelKeysPage /></MemoryRouter>)

    // Auto-matched NewAPI channel & sales groups render directly in the table.
    expect(await screen.findByText('XT-Primary')).toBeInTheDocument()
    expect(screen.getByText('精确 key 匹配')).toBeInTheDocument()
    expect(screen.getByText('认领 #23')).toBeInTheDocument()

    // 1-click claim suggestion calls PUT .../newapi-link.
    fireEvent.click(screen.getByRole('button', { name: '认领 #23' }))
    await waitFor(() => {
      expect(mutations).toContainEqual(expect.objectContaining({
        method: 'PUT',
        url: expect.stringContaining('/channels/1/keys-workspace/newapi-link'),
        body: { upstream_key_id: 12, newapi_channel_id: 23, sales_groups: ['default'] },
      }))
    })

    // Open inline NewAPI link dialog and push a new channel.
    const linkButtons = screen.getAllByRole('button', { name: '关联' })
    fireEvent.click(linkButtons[1])
    const dialog = await screen.findByRole('dialog')
    expect(within(dialog).getByText('同域名推荐')).toBeInTheDocument()
    fireEvent.click(within(dialog).getByRole('button', { name: '推送新建渠道' }))
    fireEvent.click(within(dialog).getByRole('button', { name: '推送并关联' }))
    await waitFor(() => {
      expect(mutations).toContainEqual(expect.objectContaining({
        method: 'POST',
        url: expect.stringContaining('/channels/1/keys-workspace/newapi-push'),
        body: expect.objectContaining({ upstream_key_id: 12, group: 'default', enabled: false }),
      }))
    })
  })

  function buildWorkspacePayload(syncRates = false) {
    return {
      data: {
        channel: {
          id: 1,
          name: 'XT Sub2API',
          type: 'newapi',
          site_url: 'https://xt.example.com',
          username: 'admin',
          monitor_enabled: true,
          last_balance: 188.5,
          balance_threshold: 10,
          sort_order: 1,
        },
        synced_at: syncRates ? '2026-12-06T03:00:00Z' : null,
        sub2api_connected: true,
        can_write: true,
        upstream_groups: [
          { id: null, name: 'vip', description: 'ChatGPT【vip特价】', ratio: syncRates ? 0.09 : 0.08, rate_verified: true, max_ratio: 0.08, inferred_platform: 'openai' },
          { id: null, name: 'claude', description: 'Claude-Kiro 逆向', ratio: 0.18, rate_verified: true, max_ratio: 0.18, inferred_platform: 'anthropic' },
        ],
        items: [
          {
            id: 11,
            key: 'sk-plus****1234',
            key_masked_view: 'sk-plus****1234',
            name: 'plus',
            status: 'active',
            group: 'vip',
            group_name: 'vip',
            group_description: 'ChatGPT【vip特价】',
            group_ratio: syncRates ? 0.09 : 0.08,
            quota: 0,
            quota_used: 0,
            unlimited_quota: true,
            expired_time: -1,
            model_limits_enabled: false,
            cross_group_retry: false,
            rate_limit_5h: 0,
            rate_limit_1d: 0,
            rate_limit_7d: 0,
            usage_5h: 0,
            usage_1d: 0,
            usage_7d: 0,
            synced_to_sub2api: true,
            linked_accounts: [
              {
                id: 701,
                name: 'XT · vip',
                platform: 'openai',
                base_url: 'https://xt.example.com/v1',
                status: 'active',
                schedulable: true,
                concurrency: 10,
                priority: 10,
                match_source: '精确 key 匹配',
                groups: [{ id: 101, name: 'openai-vip', platform: 'openai', rate_multiplier: 0.12 }],
              },
            ],
          },
          {
            id: 12,
            key: 'sk-unsy****9999',
            key_masked_view: 'sk-unsy****9999',
            name: 'kiro',
            status: 'active',
            group: 'claude',
            group_name: 'claude',
            group_description: 'Claude-Kiro 逆向',
            group_ratio: 0.18,
            quota: 0,
            quota_used: 0,
            unlimited_quota: true,
            expired_time: -1,
            model_limits_enabled: false,
            cross_group_retry: false,
            rate_limit_5h: 0,
            rate_limit_1d: 0,
            rate_limit_7d: 0,
            usage_5h: 0,
            usage_1d: 0,
            usage_7d: 0,
            synced_to_sub2api: false,
            linked_accounts: [],
          },
        ],
        sub2api_groups: [
          { id: 101, name: 'openai-vip', platform: 'openai', status: 'active', rate_multiplier: 0.12 },
          { id: 102, name: 'openai-plus', platform: 'openai', status: 'active', rate_multiplier: 0.16 },
          { id: 201, name: 'claude-kiro', platform: 'anthropic', status: 'active', rate_multiplier: 0.25 },
        ],
        platform_defaults: [
          { platform: 'openai', base_url: 'https://xt.example.com/v1', concurrency: 10, priority: 10 },
          { platform: 'anthropic', base_url: 'https://xt.example.com', concurrency: 8, priority: 5 },
        ],
        summary: {
          total_keys: 2,
          synced_keys: 1,
          unsynced_keys: 1,
          upstream_group_count: 2,
        },
      },
    }
  }

  it('renders single-channel keys, syncs upstream rates, updates Sub2API groups with 409 confirm, provisions, and safely deletes', async () => {
    const calls: Array<{ url: string; method: string; body?: unknown }> = []
    let firstGroupPut = true

    const fetchMock = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      const url = String(input)
      const method = (init?.method ?? 'GET').toUpperCase()
      const parsedBody = init?.body ? JSON.parse(String(init.body)) : undefined
      calls.push({ url, method, body: parsedBody })

      if (url.endsWith('/system/capabilities')) {
        return new Response(
          JSON.stringify({ data: { sub2api_connected: true, } }),
          { status: 200, headers: { 'Content-Type': 'application/json' } },
        )
      }
      if (url.endsWith('/channels')) {
        return new Response(
          JSON.stringify({
            data: [{ id: 1, name: 'XT Sub2API', type: 'newapi', site_url: 'https://xt.example.com', username: 'admin', monitor_enabled: true, sort_order: 1 }],
          }),
          { status: 200, headers: { 'Content-Type': 'application/json' } },
        )
      }
      if (url.includes('/channels/1/keys-workspace?sync_rates=1')) {
        return new Response(JSON.stringify(buildWorkspacePayload(true)), { status: 200, headers: { 'Content-Type': 'application/json' } })
      }
      if (url.endsWith('/channels/1/keys-workspace')) {
        return new Response(JSON.stringify(buildWorkspacePayload(false)), { status: 200, headers: { 'Content-Type': 'application/json' } })
      }
      if (url.endsWith('/channels/1/keys-workspace/accounts/701/groups') && method === 'PUT') {
        if (firstGroupPut) {
          firstGroupPut = false
          return new Response(JSON.stringify({ error: '存在混合渠道风险', mixed_channel_conflict: true }), {
            status: 409,
            headers: { 'Content-Type': 'application/json' },
          })
        }
        return new Response(JSON.stringify({ data: { id: 701, group_ids: [101, 102] } }), {
          status: 200,
          headers: { 'Content-Type': 'application/json' },
        })
      }
      if (url.endsWith('/channels/1/keys-workspace/provision') && method === 'POST') {
        return new Response(
          JSON.stringify({
            data: {
              upstream_key: { id: 99, name: 'ops-vip', key: 'sk-new****9999', key_masked_view: 'sk-new****9999' },
              sub2api_account: { id: 888, name: 'XT Sub2API · vip', platform: 'openai', status: 'active' },
              partial: false,
            },
          }),
          { status: 200, headers: { 'Content-Type': 'application/json' } },
        )
      }
      if (url.endsWith('/channels/1/api-keys/11/delete') && method === 'POST') {
        return new Response(JSON.stringify({ ok: true }), { status: 200, headers: { 'Content-Type': 'application/json' } })
      }
      return new Response(JSON.stringify({ data: {} }), { status: 200, headers: { 'Content-Type': 'application/json' } })
    })
    vi.stubGlobal('fetch', fetchMock)

    render(
      <MemoryRouter initialEntries={['/channels/keys?channel_id=1']}>
        <Routes>
          <Route path="/channels/keys" element={<ChannelKeysPage />} />
        </Routes>
      </MemoryRouter>,
    )

    // 1. Renders upstream keys + upstream ratios + Sub2API account & group pills
    expect(await screen.findByText('sk-plus****1234')).toBeInTheDocument()
    expect(screen.getByText('0.08×')).toBeInTheDocument()
    expect(screen.getByText('#701')).toBeInTheDocument()
    expect(screen.getByText('openai-vip')).toBeInTheDocument()

    // 2. Sync upstream rates button updates displayed ratio
    fireEvent.click(screen.getByRole('button', { name: /同步上游倍率/ }))
    await waitFor(() => {
      expect(screen.getByText('0.09×')).toBeInTheDocument()
    })

    // 3. Toggle Sub2API groups in Popover -> 409 mixed-channel prompt -> confirm retry
    fireEvent.click(screen.getByRole('button', { name: /管理分组/ }))
    const plusCheckbox = await screen.findByRole('checkbox', { name: '选择分组 openai-plus' })
    fireEvent.click(plusCheckbox)
    fireEvent.click(screen.getByRole('button', { name: '保存' }))
    expect(await screen.findByText('存在混合渠道风险')).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: '确认混合渠道风险并保存' }))
    await waitFor(() => {
      const retryCall = calls.find((c) => c.url.endsWith('/accounts/701/groups') && (c.body as { confirm_mixed_channel_risk?: boolean })?.confirm_mixed_channel_risk)
      expect(retryCall?.body).toEqual({ group_ids: [101, 102], confirm_mixed_channel_risk: true })
    })

    // 4. Provision new upstream key and sync to Sub2API
    fireEvent.click(screen.getByRole('button', { name: /新增密钥/ }))
    const dialog = await screen.findByRole('dialog')
    fireEvent.click(within(dialog).getByRole('button', { name: '新建并发送到 Sub2API' }))
    await waitFor(() => {
      const provCall = calls.find((c) => c.url.endsWith('/keys-workspace/provision'))
      expect(provCall).toBeTruthy()
      expect((provCall?.body as { sync_to_sub2api?: boolean })?.sync_to_sub2api).toBe(true)
    })

    // 5. Linked safe delete sends disable_and_unbind by default
    const deleteButtons = screen.getAllByTitle('删除密钥')
    fireEvent.click(deleteButtons[0])
    const delDialog = await screen.findByRole('dialog')
    expect(within(delDialog).getByText(/停用我方账号并移出分组 \+ 删除上游密钥/)).toBeInTheDocument()
    fireEvent.click(within(delDialog).getByRole('button', { name: '确认删除' }))
    await waitFor(() => {
      const delCall = calls.find((c) => c.url.endsWith('/api-keys/11/delete'))
      expect(delCall?.body).toEqual({ sub2api_action: 'disable_and_unbind', account_ids: [701] })
    })
  }, 15000)

  it('supports bulk selection, bulk group binding, bulk Sub2API sync, and bulk safe delete', async () => {
    const calls: Array<{ url: string; method: string; body?: unknown }> = []

    const fetchMock = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      const url = String(input)
      const method = (init?.method ?? 'GET').toUpperCase()
      const parsedBody = init?.body ? JSON.parse(String(init.body)) : undefined
      calls.push({ url, method, body: parsedBody })

      if (url.endsWith('/system/capabilities')) {
        return new Response(
          JSON.stringify({ data: { sub2api_connected: true, } }),
          { status: 200, headers: { 'Content-Type': 'application/json' } },
        )
      }
      if (url.endsWith('/channels')) {
        return new Response(
          JSON.stringify({
            data: [{ id: 1, name: 'XT Sub2API', type: 'newapi', site_url: 'https://xt.example.com', username: 'admin', monitor_enabled: true, sort_order: 1 }],
          }),
          { status: 200, headers: { 'Content-Type': 'application/json' } },
        )
      }
      if (url.endsWith('/channels/1/keys-workspace')) {
        return new Response(JSON.stringify(buildWorkspacePayload(false)), { status: 200, headers: { 'Content-Type': 'application/json' } })
      }
      if (url.endsWith('/channels/1/keys-workspace/accounts/701/groups') && method === 'PUT') {
        return new Response(JSON.stringify({ data: { id: 701, group_ids: [101, 102] } }), {
          status: 200,
          headers: { 'Content-Type': 'application/json' },
        })
      }
      if (url.endsWith('/channels/1/api-keys/12/sync-to-sub2api') && method === 'POST') {
        return new Response(JSON.stringify({ data: { id: 702, name: 'XT Sub2API · claude' } }), {
          status: 200,
          headers: { 'Content-Type': 'application/json' },
        })
      }
      if (url.endsWith('/api-keys/11/delete') || url.endsWith('/api-keys/12/delete')) {
        return new Response(JSON.stringify({ ok: true }), { status: 200, headers: { 'Content-Type': 'application/json' } })
      }
      return new Response(JSON.stringify({ data: {} }), { status: 200, headers: { 'Content-Type': 'application/json' } })
    })
    vi.stubGlobal('fetch', fetchMock)

    render(
      <MemoryRouter initialEntries={['/channels/keys?channel_id=1']}>
        <Routes>
          <Route path="/channels/keys" element={<ChannelKeysPage />} />
        </Routes>
      </MemoryRouter>,
    )

    expect(await screen.findByText('sk-plus****1234')).toBeInTheDocument()

    // 1. Select all keys via header checkbox -> bulk toolbar renders
    fireEvent.click(screen.getByRole('checkbox', { name: '全选当前列表密钥' }))
    expect(await screen.findByText('已选 2 项')).toBeInTheDocument()

    // 2. Bulk update Sub2API groups (add openai-plus to #701)
    fireEvent.click(screen.getByRole('button', { name: '批量改分组' }))
    const groupsDialog = await screen.findByRole('dialog')
    fireEvent.click(within(groupsDialog).getByRole('checkbox', { name: '批量选择分组 openai-plus' }))
    fireEvent.click(within(groupsDialog).getByRole('button', { name: '应用分组修改' }))
    await waitFor(() => {
      const putCall = calls.find((c) => c.url.endsWith('/accounts/701/groups') && c.method === 'PUT')
      expect(putCall?.body).toEqual({ group_ids: [101, 102], confirm_mixed_channel_risk: false })
    })

    // 3. Bulk send unsynced keys to Sub2API -> only sends #12
    fireEvent.click(screen.getByRole('button', { name: /批量发 Sub2API/ }))
    const syncDialog = await screen.findByRole('dialog')
    fireEvent.click(within(syncDialog).getByRole('button', { name: '开始批量发送' }))
    await waitFor(() => {
      expect(calls.some((c) => c.url.endsWith('/api-keys/12/sync-to-sub2api') && c.method === 'POST')).toBe(true)
    })
    expect(calls.some((c) => c.url.endsWith('/api-keys/11/sync-to-sub2api'))).toBe(false)

    // 4. Re-select all and bulk safe delete
    fireEvent.click(screen.getByRole('checkbox', { name: '全选当前列表密钥' }))
    expect(await screen.findByText('已选 2 项')).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: '批量删除' }))
    const delDialog = await screen.findByRole('dialog')
    fireEvent.click(within(delDialog).getByRole('button', { name: '确认批量删除' }))
    await waitFor(() => {
      const del11 = calls.find((c) => c.url.endsWith('/api-keys/11/delete'))
      const del12 = calls.find((c) => c.url.endsWith('/api-keys/12/delete'))
      expect(del11?.body).toEqual({ sub2api_action: 'disable_and_unbind', account_ids: [701] })
      expect(del12?.body).toEqual({ sub2api_action: 'none', account_ids: [] })
    })
  }, 15000)

  it('runs in standalone upstream key mode when detached instance or Sub2API disconnected', async () => {
    vi.stubGlobal('fetch', vi.fn(async (input: RequestInfo | URL) => {
      const url = String(input)
      if (url.endsWith('/system/capabilities')) {
        return new Response(
          JSON.stringify({ data: { sub2api_connected: false } }),
          { status: 200, headers: { 'Content-Type': 'application/json' } },
        )
      }
      if (url.endsWith('/channels')) {
        return new Response(JSON.stringify({ data: [] }), { status: 200, headers: { 'Content-Type': 'application/json' } })
      }
      return new Response(JSON.stringify({ data: {} }), { status: 200, headers: { 'Content-Type': 'application/json' } })
    }))

    mockIsMainInstance = false
    const { unmount } = render(
      <MemoryRouter initialEntries={['/channels/keys']}>
        <Routes>
          <Route path="/channels/keys" element={<ChannelKeysPage />} />
        </Routes>
      </MemoryRouter>,
    )
    expect(screen.getByText(/选择销售组并核对货源/)).toBeInTheDocument()
    unmount()

    mockIsMainInstance = true
    render(
      <MemoryRouter initialEntries={['/channels/keys']}>
        <Routes>
          <Route path="/channels/keys" element={<ChannelKeysPage />} />
        </Routes>
      </MemoryRouter>,
    )
    expect(await screen.findByText(/选择销售组并核对货源/)).toBeInTheDocument()
  })

  it('redirects legacy ?view=inbox and ?view=hub links to /autopilot and /channels/key-hub', () => {
    const { unmount } = render(
      <MemoryRouter initialEntries={['/channels/keys?view=inbox&group_id=174']}>
        <Routes>
          <Route path="/channels/keys" element={<ChannelKeysPage />} />
          <Route path="/autopilot" element={<div data-testid="autopilot-landing">Autopilot Ready</div>} />
        </Routes>
      </MemoryRouter>,
    )
    expect(screen.getByTestId('autopilot-landing')).toBeInTheDocument()
    unmount()

    render(
      <MemoryRouter initialEntries={['/channels/keys?view=hub']}>
        <Routes>
          <Route path="/channels/keys" element={<ChannelKeysPage />} />
          <Route path="/channels/key-hub" element={<div data-testid="keyhub-landing">KeyHub Ready</div>} />
        </Routes>
      </MemoryRouter>,
    )
    expect(screen.getByTestId('keyhub-landing')).toBeInTheDocument()
  })
})
