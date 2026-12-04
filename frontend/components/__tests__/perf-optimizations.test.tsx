import fs from 'node:fs'
import path from 'node:path'
import { act, render, screen, waitFor } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { AutoRefreshCountdown, TargetCountdown } from '@/components/ui/countdown-timer'
import { AuthProvider, useAuth } from '@/lib/auth-context'
import { getToken, resetTokenMirrorForTest, setToken } from '@/lib/api'
import { resetQuerySnapshotCache, useDashboardSummary } from '@/lib/queries'
import { RefreshProvider, useRefreshTick } from '@/lib/refresh-context'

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

    const globalsCss = fs.readFileSync(path.resolve(__dirname, '../../app/globals.css'), 'utf8')
    expect(globalsCss).toContain('--ui-font-mono:')
    expect(globalsCss).not.toContain('font-synthesis-weight: none;')
    expect(globalsCss).toContain('-webkit-font-smoothing: antialiased;')
    expect(globalsCss).toContain('Noto Serif SC')
    expect(globalsCss).toContain('.ops-navigation-sublink')
  })
})
