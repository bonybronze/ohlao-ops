import fs from 'node:fs'
import path from 'node:path'
import { act, render, screen, waitFor } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { ThemeProvider } from '@/components/theme-provider'
import { AutoRefreshCountdown, TargetCountdown } from '@/components/ui/countdown-timer'
import { AuthProvider, useAuth } from '@/lib/auth-context'
import { apiFetch, getToken, resetTokenMirrorForTest, setToken, setUnauthorizedHandler } from '@/lib/api'
import { resetQuerySnapshotCache, useBalanceTrend, useDashboardSummary, useOHLaoGroupStatuses, useOHLaoRateMonitor, useOHLaoSecurityOverview, useOHLaoSubscriptionLedger } from '@/lib/queries'
import { RefreshProvider, useManualRefreshTick, useRefreshTick, useTriggerRefresh } from '@/lib/refresh-context'
import { readResolvedCss } from '@/lib/test-css-loader'

describe('Countdown isolation components', () => {
  beforeEach(() => {
    vi.useFakeTimers()
  })

  afterEach(() => {
    vi.useRealTimers()
  })

  it('ticks inside AutoRefreshCountdown without re-rendering parent and triggers callback at zero', () => {
    let parentRenders = 0
    const onTrigger = vi.fn()

    function Parent() {
      parentRenders += 1
      return (
        <div>
          <AutoRefreshCountdown intervalSeconds={3} onTrigger={onTrigger} suffix=" 秒自动刷新" />
        </div>
      )
    }

    render(<Parent />)
    expect(parentRenders).toBe(1)
    expect(screen.getByText('3 秒自动刷新')).toBeInTheDocument()

    act(() => {
      vi.advanceTimersByTime(1000)
    })
    expect(screen.getByText('2 秒自动刷新')).toBeInTheDocument()
    expect(parentRenders).toBe(1)

    act(() => {
      vi.advanceTimersByTime(2000)
    })
    expect(onTrigger).toHaveBeenCalledTimes(1)
    expect(screen.getByText('3 秒自动刷新')).toBeInTheDocument()
    expect(parentRenders).toBe(1)
  })

  it('does not start any interval in TargetCountdown when targetMs is null (manual mode)', () => {
    const spy = vi.spyOn(window, 'setInterval')
    render(<TargetCountdown targetMs={null} idleLabel="自动关" />)
    expect(screen.getByText('自动关')).toBeInTheDocument()
    expect(spy).not.toHaveBeenCalled()
    spy.mockRestore()
  })
})

describe('useApi zero re-render on identical JSON signature', () => {
  beforeEach(() => {
    resetQuerySnapshotCache()
    window.localStorage.clear()
    window.sessionStorage.clear()
  })

  afterEach(() => {
    vi.restoreAllMocks()
    vi.unstubAllGlobals()
  })

  it('avoids extra re-render and keeps identical data reference when response JSON is unchanged', async () => {
    let payloadVersion = 1
    const fetchMock = vi.fn(async () => {
      const body =
        payloadVersion === 1
          ? { data: { total_channels: 3, healthy_channels: 3, total_balance: 100 } }
          : { data: { total_channels: 4, healthy_channels: 3, total_balance: 120 } }
      return new Response(JSON.stringify(body), {
        status: 200,
        headers: { 'Content-Type': 'application/json' },
      })
    })
    vi.stubGlobal('fetch', fetchMock)

    let renderCount = 0
    const seenData: unknown[] = []
    let latestState: ReturnType<typeof useDashboardSummary> | null = null

    function Probe() {
      renderCount += 1
      const query = useDashboardSummary()
      latestState = query
      if (query.data) seenData.push(query.data)
      return <div data-testid="total">{query.data ? String((query.data as { total_channels?: number }).total_channels) : 'empty'}</div>
    }

    render(<Probe />)

    await waitFor(() => {
      expect(screen.getByTestId('total')).toHaveTextContent('3')
    })
    const initialDataRef = seenData[seenData.length - 1]
    expect(fetchMock).toHaveBeenCalledTimes(1)

    // 先通过 setData 写入一份相同 JSON 签名的数据，同时模拟闭包中仍可能捕获旧 result 的情况，
    // 再触发一次自动刷新/重拉，验证 resolve 后不会二次触发 setResult 重渲染。
    await act(async () => {
      latestState?.refetch()
    })
    await waitFor(() => {
      expect(fetchMock).toHaveBeenCalledTimes(2)
    })

    // 刷新一个微任务周期确认没有任何多余渲染发生
    const rendersBeforeResolveCheck = renderCount
    await act(async () => {
      await Promise.resolve()
    })
    expect(renderCount).toBe(rendersBeforeResolveCheck)
    expect(seenData[seenData.length - 1]).toBe(initialDataRef)

    // 当返回数据真正变化时，应触发更新并生成新引用
    payloadVersion = 2
    await act(async () => {
      latestState?.refetch()
    })
    await waitFor(() => {
      expect(screen.getByTestId('total')).toHaveTextContent('4')
    })
    expect(seenData[seenData.length - 1]).not.toBe(initialDataRef)
  })
})

describe('RefreshProvider background visibility sleep and foreground resume compensation', () => {
  const originalVisibilityDescriptor = Object.getOwnPropertyDescriptor(document, 'visibilityState')
  const originalHiddenDescriptor = Object.getOwnPropertyDescriptor(document, 'hidden')

  function setVisibility(state: 'visible' | 'hidden') {
    Object.defineProperty(document, 'visibilityState', {
      configurable: true,
      get: () => state,
    })
    Object.defineProperty(document, 'hidden', {
      configurable: true,
      get: () => state === 'hidden',
    })
    document.dispatchEvent(new Event('visibilitychange'))
  }

  beforeEach(() => {
    vi.useFakeTimers()
    setVisibility('visible')
  })

  afterEach(() => {
    vi.useRealTimers()
    if (originalVisibilityDescriptor) {
      Object.defineProperty(document, 'visibilityState', originalVisibilityDescriptor)
    }
    if (originalHiddenDescriptor) {
      Object.defineProperty(document, 'hidden', originalHiddenDescriptor)
    }
  })

  it('pauses polling while hidden, compensates once on resume >= 5000ms, and skips immediate compensation < 5000ms', () => {
    function TickProbe() {
      const tick = useRefreshTick()
      return <span data-testid="tick">{tick}</span>
    }

    render(
      <RefreshProvider>
        <TickProbe />
      </RefreshProvider>,
    )

    expect(screen.getByTestId('tick')).toHaveTextContent('0')

    // 前台运行 30s -> 递增一次
    act(() => {
      vi.advanceTimersByTime(30_000)
    })
    expect(screen.getByTestId('tick')).toHaveTextContent('1')

    // 切到后台并推进 90s -> 定时器暂停，tick 保持不变
    act(() => {
      setVisibility('hidden')
      vi.advanceTimersByTime(90_000)
    })
    expect(screen.getByTestId('tick')).toHaveTextContent('1')

    // 切回前台且已超周期 / >= 5000ms -> 立即补偿一次 tick 并恢复调度
    act(() => {
      setVisibility('visible')
    })
    expect(screen.getByTestId('tick')).toHaveTextContent('2')

    // 恢复后的 30s 正常推进到 3
    act(() => {
      vi.advanceTimersByTime(30_000)
    })
    expect(screen.getByTestId('tick')).toHaveTextContent('3')

    // 切到后台仅 2000ms 后立刻切回前台（< 5000ms）-> 不重复补偿
    act(() => {
      setVisibility('hidden')
      vi.advanceTimersByTime(2_000)
      setVisibility('visible')
    })
    expect(screen.getByTestId('tick')).toHaveTextContent('3')

    // 再过 30s 调度依然正常工作
    act(() => {
      vi.advanceTimersByTime(30_000)
    })
    expect(screen.getByTestId('tick')).toHaveTextContent('4')
  })
})

describe('Auth token memory mirror and test storage compatibility', () => {
  beforeEach(() => {
    window.localStorage.clear()
    window.sessionStorage.clear()
    resetTokenMirrorForTest()
  })

  afterEach(() => {
    vi.unstubAllEnvs()
    vi.restoreAllMocks()
    resetTokenMirrorForTest()
  })

  it('reads directly from storage in Vitest test mode for direct localStorage.setItem compatibility', () => {
    window.localStorage.setItem('uh_token', 'direct-test-token')
    expect(getToken()).toBe('direct-test-token')
  })

  it('serves O(1) from memory mirror in non-test runtime and syncs via setToken and storage events', () => {
    vi.stubEnv('MODE', 'production')
    window.localStorage.setItem('uh_token', 'boot-token')

    const localGetSpy = vi.spyOn(Storage.prototype, 'getItem')
    expect(getToken()).toBe('boot-token')
    const afterFirstReadCalls = localGetSpy.mock.calls.length
    expect(afterFirstReadCalls).toBeGreaterThan(0)

    // 后续高频读取直接命中内存镜像，不再同步读 Storage
    expect(getToken()).toBe('boot-token')
    expect(getToken()).toBe('boot-token')
    expect(localGetSpy.mock.calls.length).toBe(afterFirstReadCalls)

    // setToken 实时更新镜像
    setToken('updated-token', true)
    expect(getToken()).toBe('updated-token')
    expect(localGetSpy.mock.calls.length).toBe(afterFirstReadCalls)

    // 模拟其他标签页变更触发 window storage 事件
    window.localStorage.setItem('uh_token', 'cross-tab-token')
    window.dispatchEvent(new StorageEvent('storage', { key: 'uh_token', newValue: 'cross-tab-token' }))
    expect(getToken()).toBe('cross-tab-token')
  })
})

describe('Auth logout clears query caches and font system uses core latin woff2', () => {
  beforeEach(() => {
    resetQuerySnapshotCache()
    window.localStorage.clear()
    window.sessionStorage.clear()
    resetTokenMirrorForTest()
  })

  afterEach(() => {
    vi.restoreAllMocks()
    resetQuerySnapshotCache()
  })

  it('clears query cache on logout via AuthProvider', async () => {
    window.localStorage.setItem('uh_token', 'session-tok')
    const fetchMock = vi.fn(async (input: RequestInfo | URL) => {
      const url = String(input)
      if (url.includes('/auth/me')) {
        return new Response(JSON.stringify({ data: { username: 'admin', auth_disabled: false } }), {
          status: 200,
          headers: { 'Content-Type': 'application/json' },
        })
      }
      if (url.includes('/dashboard/summary')) {
        return new Response(JSON.stringify({ data: { total_channels: 1 } }), {
          status: 200,
          headers: { 'Content-Type': 'application/json' },
        })
      }
      return new Response(JSON.stringify({ data: { ok: true } }), {
        status: 200,
        headers: { 'Content-Type': 'application/json' },
      })
    })
    vi.stubGlobal('fetch', fetchMock)

    function AuthLogoutProbe() {
      const { status, logout } = useAuth()
      const summary = useDashboardSummary(status === 'authenticated')
      return (
        <div>
          <span data-testid="auth-status">{status}:{summary.data?.total_channels ?? -1}</span>
          <button type="button" onClick={logout}>logout</button>
        </div>
      )
    }

    render(
      <AuthProvider>
        <AuthLogoutProbe />
      </AuthProvider>,
    )

    await waitFor(() => {
      expect(screen.getByTestId('auth-status')).toHaveTextContent('authenticated:1')
    })

    await act(async () => {
      screen.getByText('logout').click()
    })
    expect(screen.getByTestId('auth-status')).toHaveTextContent('anonymous')
    expect(getToken()).toBeNull()
  })

  it('ships only latin variable woff2 subsets and defines unified Chinese fallback for monospace and editorial presets', () => {
    const fontsCss = fs.readFileSync(path.resolve(__dirname, '../../app/fonts.css'), 'utf8')
    expect(fontsCss).toContain('geist-latin-wght-normal.woff2')
    expect(fontsCss).toContain('geist-mono-latin-wght-normal.woff2')
    expect(fontsCss).not.toContain('cyrillic')
    expect(fontsCss).not.toContain('vietnamese')

    const globalsCss = readResolvedCss(path.resolve(__dirname, '../../app/globals.css'))
    expect(globalsCss).toContain('--ui-font-mono:')
    expect(globalsCss).not.toContain('font-synthesis-weight: none;')
    expect(globalsCss).toContain('-webkit-font-smoothing: antialiased;')
    const upstreamTokensCss = fs.readFileSync(
      path.resolve(__dirname, '../../node_modules/@ai-design-system/tokens/tokens.css'),
      'utf8',
    )
    expect(upstreamTokensCss).toContain('Noto Serif SC')
    expect(upstreamTokensCss).toContain('PingFang SC')
    expect(globalsCss).toContain('.ops-navigation-sublink')
  })
})

describe('Auth 401 token snapshot guard, cross-tab sync, and non-401 startup error', () => {
  beforeEach(() => {
    resetQuerySnapshotCache()
    window.localStorage.clear()
    window.sessionStorage.clear()
    resetTokenMirrorForTest()
    setUnauthorizedHandler(null)
  })

  afterEach(() => {
    setUnauthorizedHandler(null)
    vi.restoreAllMocks()
    vi.unstubAllGlobals()
    resetQuerySnapshotCache()
  })

  it('ignores stale 401 responses when token changed to a newer login session', async () => {
    setToken('old-session-token', true)
    const onUnauthorized = vi.fn()
    setUnauthorizedHandler(onUnauthorized)

    let resolveSlowFetch!: (res: Response) => void
    const fetchMock = vi.fn(
      () =>
        new Promise<Response>((resolve) => {
          resolveSlowFetch = resolve
        }),
    )
    vi.stubGlobal('fetch', fetchMock)

    const slowPromise = apiFetch('/channels').catch((err: Error) => err)
    await waitFor(() => {
      expect(fetchMock).toHaveBeenCalledTimes(1)
    })

    // 在慢请求返回前，用户已完成重新登录并写入新 token
    setToken('fresh-login-token', true)

    resolveSlowFetch(
      new Response(JSON.stringify({ error: 'unauthorized' }), {
        status: 401,
        headers: { 'Content-Type': 'application/json' },
      }),
    )

    const err = await slowPromise
    expect(err).toBeInstanceOf(Error)
    expect(onUnauthorized).not.toHaveBeenCalled()
    expect(getToken()).toBe('fresh-login-token')
  })

  it('syncs cross-tab logout via storage event and preserves token on non-401 startup error', async () => {
    window.localStorage.setItem('uh_token', 'tab-token')
    let meStatus = 200
    const fetchMock = vi.fn(async (input: RequestInfo | URL) => {
      const url = String(input)
      if (url.includes('/auth/me')) {
        if (meStatus !== 200) {
          return new Response(JSON.stringify({ error: 'bad gateway' }), {
            status: meStatus,
            headers: { 'Content-Type': 'application/json' },
          })
        }
        return new Response(JSON.stringify({ data: { username: 'admin', auth_disabled: false } }), {
          status: 200,
          headers: { 'Content-Type': 'application/json' },
        })
      }
      return new Response(JSON.stringify({ data: { total_channels: 2 } }), {
        status: 200,
        headers: { 'Content-Type': 'application/json' },
      })
    })
    vi.stubGlobal('fetch', fetchMock)

    function Probe() {
      const { status, connectionError } = useAuth()
      const summary = useDashboardSummary(status === 'authenticated')
      return <span data-testid="probe">{`${status}:${summary.data?.total_channels ?? -1}:${connectionError ?? ''}`}</span>
    }

    const { unmount } = render(
      <AuthProvider>
        <Probe />
      </AuthProvider>,
    )

    await waitFor(() => {
      expect(screen.getByTestId('probe')).toHaveTextContent('authenticated:2:')
    })

    // 模拟另一个标签页清除 uh_token 并触发 storage 事件
    act(() => {
      window.localStorage.removeItem('uh_token')
      window.dispatchEvent(new StorageEvent('storage', { key: 'uh_token', newValue: null }))
    })
    expect(screen.getByTestId('probe')).toHaveTextContent('anonymous:-1:')
    unmount()

    // 验证启动时 /auth/me 返回 502 时保留本地 token 且进入 error 可重连态
    window.localStorage.setItem('uh_token', 'keep-me-on-502')
    meStatus = 502
    render(
      <AuthProvider>
        <Probe />
      </AuthProvider>,
    )

    await waitFor(() => {
      expect(screen.getByTestId('probe')).toHaveTextContent('error:-1:')
    })
    expect(getToken()).toBe('keep-me-on-502')
  })
})

describe('queries.ts bypassInflight, rate-monitor polling resilience, and useForceRefetch token guard', () => {
  beforeEach(() => {
    resetQuerySnapshotCache()
    window.localStorage.clear()
    window.sessionStorage.clear()
    resetTokenMirrorForTest()
  })

  afterEach(() => {
    vi.useRealTimers()
    vi.restoreAllMocks()
    vi.unstubAllGlobals()
    resetQuerySnapshotCache()
  })

  it('bypasses stale inflight request on manual refetch so post-write reads get fresh data', async () => {
    const resolvers: Array<(res: Response) => void> = []
    const fetchMock = vi.fn(
      () =>
        new Promise<Response>((resolve) => {
          resolvers.push(resolve)
        }),
    )
    vi.stubGlobal('fetch', fetchMock)

    let latestState: ReturnType<typeof useDashboardSummary> | null = null
    function Probe() {
      const query = useDashboardSummary()
      latestState = query
      return <span data-testid="val">{query.data ? String((query.data as { total_channels?: number }).total_channels) : 'empty'}</span>
    }

    render(<Probe />)
    expect(fetchMock).toHaveBeenCalledTimes(1)

    // 首次请求仍在途，发起手动 refetch 必须绕过旧 inflight 发出第 2 个请求
    await act(async () => {
      latestState?.refetch()
    })
    expect(fetchMock).toHaveBeenCalledTimes(2)

    // 新请求先返回 99，随后旧请求返回 1 不得覆盖新结果
    await act(async () => {
      resolvers[1](
        new Response(JSON.stringify({ data: { total_channels: 99 } }), {
          status: 200,
          headers: { 'Content-Type': 'application/json' },
        }),
      )
    })
    await waitFor(() => {
      expect(screen.getByTestId('val')).toHaveTextContent('99')
    })

    await act(async () => {
      resolvers[0](
        new Response(JSON.stringify({ data: { total_channels: 1 } }), {
          status: 200,
          headers: { 'Content-Type': 'application/json' },
        }),
      )
    })
    expect(screen.getByTestId('val')).toHaveTextContent('99')
  })

  it('continues 1s polling in useOHLaoRateMonitor on identical refreshing snapshots and resumes on visibilitychange', async () => {
    vi.useFakeTimers()
    const originalVisibility = Object.getOwnPropertyDescriptor(document, 'visibilityState')
    let visibility: 'visible' | 'hidden' = 'visible'
    Object.defineProperty(document, 'visibilityState', {
      configurable: true,
      get: () => visibility,
    })

    try {
      const fetchMock = vi.fn(async () =>
        new Response(
          JSON.stringify({
            data: {
              refreshing: true,
              has_snapshot: true,
              items: [{ channel_id: 1, name: 'c1' }],
            },
          }),
          { status: 200, headers: { 'Content-Type': 'application/json' } },
        ),
      )
      vi.stubGlobal('fetch', fetchMock)

      function RateProbe() {
        const q = useOHLaoRateMonitor([1])
        return <span data-testid="rate">{q.refreshing ? 'refreshing' : 'idle'}</span>
      }

      render(<RateProbe />)

      // 冲刷首次请求的微任务
      await act(async () => {
        await Promise.resolve()
        await Promise.resolve()
      })
      expect(fetchMock).toHaveBeenCalledTimes(1)

      // 推进 1s -> 第 2 次轮询（返回完全相同的 JSON）
      await act(async () => {
        vi.advanceTimersByTime(1000)
        await Promise.resolve()
        await Promise.resolve()
      })
      expect(fetchMock).toHaveBeenCalledTimes(2)

      // 再推进 1s -> 即使响应 JSON 完全一致（data 引用不变），第 3 次轮询依然继续
      await act(async () => {
        vi.advanceTimersByTime(1000)
        await Promise.resolve()
        await Promise.resolve()
      })
      expect(fetchMock).toHaveBeenCalledTimes(3)

      // 切到后台 -> 暂停轮询
      await act(async () => {
        visibility = 'hidden'
        document.dispatchEvent(new Event('visibilitychange'))
        vi.advanceTimersByTime(3000)
      })
      expect(fetchMock).toHaveBeenCalledTimes(3)

      // 切回前台 -> 立即恢复触发轮询
      await act(async () => {
        visibility = 'visible'
        document.dispatchEvent(new Event('visibilitychange'))
        await Promise.resolve()
        await Promise.resolve()
      })
      expect(fetchMock).toHaveBeenCalledTimes(4)
    } finally {
      if (originalVisibility) {
        Object.defineProperty(document, 'visibilityState', originalVisibility)
      }
    }
  })

  it('prevents stale A->B->A forceRefetch from clearing newer forceLoading state', async () => {
    const forceResolvers: Array<(res: Response) => void> = []
    const fetchMock = vi.fn((input: RequestInfo | URL) => {
      const url = String(input)
      if (url.includes('force=1')) {
        return new Promise<Response>((resolve) => {
          forceResolvers.push(resolve)
        })
      }
      return Promise.resolve(
        new Response(JSON.stringify({ data: { items: [], total: 0 } }), {
          status: 200,
          headers: { 'Content-Type': 'application/json' },
        }),
      )
    })
    vi.stubGlobal('fetch', fetchMock)

    let latestForceRefetch: (() => Promise<void>) | null = null
    function LedgerProbe({ range }: { range: string }) {
      const q = useOHLaoSubscriptionLedger(range)
      latestForceRefetch = q.forceRefetch
      return <span data-testid="fetching">{String(q.fetching)}</span>
    }

    const { rerender } = render(<LedgerProbe range="today" />)
    await waitFor(() => {
      expect(screen.getByTestId('fetching')).toHaveTextContent('false')
    })

    // 路径 A 发起 req1
    let p1!: Promise<void>
    await act(async () => {
      p1 = latestForceRefetch!()
    })
    expect(screen.getByTestId('fetching')).toHaveTextContent('true')

    // 快速切到 B 再切回 A
    rerender(<LedgerProbe range="7d" />)
    rerender(<LedgerProbe range="today" />)
    await waitFor(() => {
      expect(screen.getByTestId('fetching')).toHaveTextContent('false')
    })

    // 路径 A 再次发起 req2
    let p2!: Promise<void>
    await act(async () => {
      p2 = latestForceRefetch!()
    })
    expect(screen.getByTestId('fetching')).toHaveTextContent('true')
    expect(forceResolvers).toHaveLength(2)

    // req1 迟到返回，不应提前清掉 req2 的 loading 状态
    await act(async () => {
      forceResolvers[0](
        new Response(JSON.stringify({ data: { items: [], total: 1 } }), {
          status: 200,
          headers: { 'Content-Type': 'application/json' },
        }),
      )
      await p1
    })
    expect(screen.getByTestId('fetching')).toHaveTextContent('true')

    // req2 完成后才恢复 false
    await act(async () => {
      forceResolvers[1](
        new Response(JSON.stringify({ data: { items: [], total: 2 } }), {
          status: 200,
          headers: { 'Content-Type': 'application/json' },
        }),
      )
      await p2
    })
    expect(screen.getByTestId('fetching')).toHaveTextContent('false')
  })
})

describe('globals.css cascade layer safety and dead code removal', () => {
  it('protects collapsed compact navigation buttons, card shadows, and removes legacy size classes', () => {
    const globalsCss = readResolvedCss(path.resolve(__dirname, '../../app/globals.css'))
    expect(globalsCss).toContain('[data-ui-density="compact"] .ops-navigation-link:not([data-collapsible="icon"] *)')
    expect(globalsCss).toContain('[data-ui-density="compact"] [data-collapsible="icon"] .ops-workspace-sidebar .ops-navigation-link')
    expect(globalsCss).toMatch(/\.ops-card-breathe-danger\s*\{[^}]*var\(--ui-shadow\)/s)
    expect(globalsCss).not.toContain('html[data-ui-font-size="sm"]')
    expect(globalsCss).not.toContain('html[data-ui-font-size="xl"]')
  })

  it('centers collapsed sidebar icons cleanly and removes main content 1600px width cap', () => {
    const workspaceSidebar = fs.readFileSync(path.resolve(__dirname, '../workspace-sidebar.tsx'), 'utf8')
    const appShell = fs.readFileSync(path.resolve(__dirname, '../app-shell.tsx'), 'utf8')
    const globalsCss = readResolvedCss(path.resolve(__dirname, '../../app/globals.css'))

    expect(workspaceSidebar).toContain('group-data-[collapsible=icon]:hidden">{item.label}</span>')
    expect(workspaceSidebar).toContain('group-data-[collapsible=icon]:p-0!')
    expect(workspaceSidebar).toContain('group-data-[collapsible=icon]:gap-0')
    expect(workspaceSidebar).toContain('group-data-[collapsible=icon]:justify-center')
    expect(globalsCss).toMatch(/\[data-collapsible="icon"\]\s+\.ops-workspace-sidebar\s+\.ops-navigation-link[^}]*padding:\s*0;\s*gap:\s*0;/s)
    expect(appShell).not.toContain('max-w-[1600px]')
  })
})

describe('RefreshProvider context splitting, scroll throttling, and GPU compositor guards', () => {
  beforeEach(() => {
    vi.useFakeTimers()
  })

  afterEach(() => {
    vi.useRealTimers()
    vi.restoreAllMocks()
  })

  it('keeps useTriggerRefresh consumers at zero extra renders when background tick advances', () => {
    let triggerOnlyRenders = 0
    let tickRenders = 0

    function TriggerOnlyConsumer() {
      triggerOnlyRenders += 1
      const refresh = useTriggerRefresh()
      return <button type="button" data-testid="bump-btn" onClick={refresh}>refresh</button>
    }

    function TickConsumer() {
      tickRenders += 1
      const tick = useRefreshTick()
      return <span data-testid="tick-val">{tick}</span>
    }

    render(
      <RefreshProvider>
        <TriggerOnlyConsumer />
        <TickConsumer />
      </RefreshProvider>,
    )

    expect(triggerOnlyRenders).toBe(1)
    expect(tickRenders).toBe(1)
    expect(screen.getByTestId('tick-val')).toHaveTextContent('0')

    act(() => {
      vi.advanceTimersByTime(30_000)
    })
    expect(screen.getByTestId('tick-val')).toHaveTextContent('1')
    expect(triggerOnlyRenders).toBe(1)
    expect(tickRenders).toBe(2)

    act(() => {
      screen.getByTestId('bump-btn').click()
    })
    expect(screen.getByTestId('tick-val')).toHaveTextContent('2')
    expect(triggerOnlyRenders).toBe(1)
    expect(tickRenders).toBe(3)
  })

  it('throttles data-ui-scrolling DOM writes to a single write per active scroll burst and cleans up after idle', async () => {
    Object.defineProperty(window, 'matchMedia', {
      writable: true,
      value: vi.fn().mockImplementation((query: string) => ({
        matches: false,
        media: query,
        onchange: null,
        addListener: vi.fn(),
        removeListener: vi.fn(),
        addEventListener: vi.fn(),
        removeEventListener: vi.fn(),
        dispatchEvent: vi.fn(),
      })),
    })

    render(
      <ThemeProvider attribute="class" defaultTheme="light">
        <div data-testid="scroll-box" style={{ overflow: 'auto', height: 100 }} />
      </ThemeProvider>,
    )

    const scrollBox = screen.getByTestId('scroll-box')
    const mutations: Array<string | null> = []
    const observer = new MutationObserver((records) => {
      for (const record of records) {
        if (record.attributeName === 'data-ui-scrolling') {
          mutations.push(scrollBox.getAttribute('data-ui-scrolling'))
        }
      }
    })
    observer.observe(scrollBox, { attributes: true, attributeFilter: ['data-ui-scrolling'] })

    act(() => {
      for (let i = 0; i < 20; i += 1) {
        scrollBox.dispatchEvent(new Event('scroll', { bubbles: false }))
        vi.advanceTimersByTime(16)
      }
    })
    await Promise.resolve()

    expect(scrollBox.getAttribute('data-ui-scrolling')).toBe('true')
    expect(mutations).toEqual(['true'])

    act(() => {
      vi.advanceTimersByTime(900)
    })
    await Promise.resolve()

    expect(scrollBox.getAttribute('data-ui-scrolling')).toBeNull()
    expect(mutations).toEqual(['true', null])
    observer.disconnect()
  })

  it('enforces globals.css compositor, backdrop-filter, content-visibility, and static breathe guards', () => {
    const globalsCss = readResolvedCss(path.resolve(__dirname, '../../app/globals.css'))
    expect(globalsCss).not.toContain('text-rendering: optimizeLegibility')
    expect(globalsCss).toMatch(/\.ops-workspace-scroll\s*\{[^}]*contain:\s*layout paint;/s)
    expect(globalsCss).toMatch(/\.ops-workspace-scroll\s*\{[^}]*background-color:\s*var\(--background\);/s)
    expect(globalsCss).toMatch(/\.ops-workspace-scroll\s*\{[^}]*will-change:\s*scroll-position;/s)
    expect(globalsCss).toMatch(/\.ops-shell\s*\{[^}]*background-color:\s*var\(--background\);/s)
    expect(globalsCss).toMatch(/\.ops-shell\s*\{[^}]*background-image:\s*none;/s)
    expect(globalsCss).not.toMatch(/^\s*\.ops-shell\s*\{[^}]*radial-gradient/m)
    expect(globalsCss).not.toMatch(/^\s*\.ops-workspace-scroll\s*\{[^}]*background:\s*transparent/m)
    expect(globalsCss).toMatch(/\[data-ui-design='glass'\]\s+\.ops-workspace-sidebar\s+\[data-slot="sidebar-inner"\][^}]*(?!backdrop-filter)[^}]*\}/s)
    expect(globalsCss).not.toMatch(/^\s*\.ops-workspace-sidebar\s+\[data-slot="sidebar-inner"\]\s*\{[^}]*backdrop-filter/m)
    expect(globalsCss).not.toMatch(/^\s*\.ops-workspace-header\s*\{[^}]*backdrop-filter/m)
    expect(globalsCss).toMatch(/\.ops-cv-card\s*\{[^}]*content-visibility:\s*auto;/s)
    // 防止指针聚光坐标继承触发整卡 1500+ 后代 RecalcStyle（必须注册 inherits: false）
    expect(globalsCss).toMatch(/@property\s+--ui-spot-x\s*\{[^}]*inherits:\s*false;/s)
    expect(globalsCss).toMatch(/@property\s+--ui-spot-y\s*\{[^}]*inherits:\s*false;/s)
    // 防止滚动区内容卡片重新挂上 backdrop-filter 引发多卡嵌套毛玻璃掉帧
    expect(globalsCss).toMatch(/:is\(\[data-slot='card'\],\.ops-surface,\.ops-panel,\.ui-craft-card-inner,\.ops-group-section\):not\(\.ops-kpi-hero\)\{[^}]*backdrop-filter:\s*none/s)
    expect(globalsCss).not.toMatch(/details\.ops-surface,\.ops-panel,\.ops-surface,\.ui-skel-card\)\s*\{[^}]*backdrop-filter:/s)
    const schedulerPanelSrc = fs.readFileSync(
      path.resolve(__dirname, '../../features/scheduler/group-sections-panel.tsx'),
      'utf8',
    )
    expect(schedulerPanelSrc).not.toContain('max-h-[720px] overflow-y-auto')
    expect(schedulerPanelSrc).toContain('data-ui-spotlight="false"')
    expect(globalsCss).toMatch(/\.ops-card-breathe-danger::before\s*\{[^}]*animation:\s*none;/s)
    expect(globalsCss).toMatch(/\.ops-card-breathe-warning::before\s*\{[^}]*animation:\s*none;/s)
    expect(globalsCss).toMatch(/\.ops-card-breathe-success::before\s*\{[^}]*animation:\s*none;/s)
    expect(globalsCss).toMatch(/\.ops-dot-breathe::after\s*\{[^}]*animation:\s*none;/s)
  })

  it('skips automatic 30s tick polling inside staleTimeMs while honoring manual refetch', async () => {
    resetQuerySnapshotCache()
    const fetchMock = vi.fn(async () =>
      new Response(JSON.stringify({ data: [] }), {
        status: 200,
        headers: { 'Content-Type': 'application/json' },
      }),
    )
    vi.stubGlobal('fetch', fetchMock)

    let latestBalanceRefetch: (() => void) | null = null
    let latestSecurityRefetch: (() => void) | null = null

    function StaleProbe() {
      const tick = useRefreshTick()
      const balance = useBalanceTrend(7)
      const security = useOHLaoSecurityOverview('1h')
      latestBalanceRefetch = balance.refetch
      latestSecurityRefetch = security.refetch
      return <span data-testid="stale-tick">{tick}</span>
    }

    try {
      render(
        <RefreshProvider>
          <StaleProbe />
        </RefreshProvider>,
      )

      await act(async () => {
        await Promise.resolve()
        await Promise.resolve()
      })
      expect(fetchMock).toHaveBeenCalledTimes(2)

      // 推进 30s 触发全局 refreshTick，仍在 staleTimeMs 窗口内不应重复发起网络请求
      await act(async () => {
        vi.advanceTimersByTime(30_000)
        await Promise.resolve()
        await Promise.resolve()
      })
      expect(screen.getByTestId('stale-tick')).toHaveTextContent('1')
      expect(fetchMock).toHaveBeenCalledTimes(2)

      // 手动调用 refetch() 必须立即强制刷新
      await act(async () => {
        latestBalanceRefetch?.()
        latestSecurityRefetch?.()
        await Promise.resolve()
        await Promise.resolve()
      })
      expect(fetchMock).toHaveBeenCalledTimes(4)
    } finally {
      vi.unstubAllGlobals()
      resetQuerySnapshotCache()
    }
  })

  it('bypasses staleTimeMs when global manual refresh trigger is invoked and wires ?force=1 for security & group-status', async () => {
    resetQuerySnapshotCache()
    const fetchMock = vi.fn(async (input: RequestInfo | URL) => {
      const url = String(input)
      if (url.includes('/ohlao/admin/group-status')) {
        return new Response(JSON.stringify({ data: { items: [], generated_at: '2026-12-07T06:00:00Z' } }), {
          status: 200,
          headers: { 'Content-Type': 'application/json' },
        })
      }
      return new Response(JSON.stringify({ data: {} }), {
        status: 200,
        headers: { 'Content-Type': 'application/json' },
      })
    })
    vi.stubGlobal('fetch', fetchMock)

    let triggerGlobalRefresh: (() => void) | null = null
    let forceSecurity: (() => Promise<void>) | null = null
    let forceGroupStatus: (() => Promise<void>) | null = null

    function GlobalBypassProbe() {
      const refresh = useTriggerRefresh()
      const manualTick = useManualRefreshTick()
      const security = useOHLaoSecurityOverview('1h')
      const groupStatuses = useOHLaoGroupStatuses('6h')
      triggerGlobalRefresh = refresh
      forceSecurity = security.forceRefetch
      forceGroupStatus = groupStatuses.forceRefetch
      return <span data-testid="manual-tick">{manualTick}</span>
    }

    try {
      render(
        <RefreshProvider>
          <GlobalBypassProbe />
        </RefreshProvider>,
      )

      await act(async () => {
        await Promise.resolve()
        await Promise.resolve()
      })
      expect(fetchMock).toHaveBeenCalledTimes(2)

      // 模拟用户点击顶栏全局刷新：即使仍在 staleTimeMs (25s/45s) 内，也必须真实发起重拉
      await act(async () => {
        triggerGlobalRefresh?.()
        await Promise.resolve()
        await Promise.resolve()
      })
      expect(screen.getByTestId('manual-tick')).toHaveTextContent('1')
      expect(fetchMock).toHaveBeenCalledTimes(4)

      // 显式 forceRefetch() 必须带 ?force=1 穿透后端缓存
      await act(async () => {
        await forceSecurity?.()
        await forceGroupStatus?.()
      })
      const calledUrls = fetchMock.mock.calls.map((args) => String(args[0]))
      expect(calledUrls.some((url) => url.includes('/ohlao/security/overview?window=1h&force=1'))).toBe(true)
      expect(calledUrls.some((url) => url.includes('/ohlao/admin/group-status?window=6h&force=1'))).toBe(true)
    } finally {
      vi.unstubAllGlobals()
      resetQuerySnapshotCache()
    }
  })
})
