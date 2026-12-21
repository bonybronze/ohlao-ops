import { act, render, screen, waitFor } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { toast } from 'sonner'
import { copyText } from '@/lib/clipboard'
import { formatShanghaiTime, safeRound4, shanghaiDate, shanghaiMonth, todayShanghaiDate } from '@/lib/date'
import { channelNameContainsType, formatChannelDisplayName, money } from '@/lib/format'
import { localDateTimeToISO, optionalFloat, optionalInt, splitLines, toDateTimeLocal } from '@/lib/form-parsers'
import { OpsWorkspaceProvider, useOpsWorkspace } from '@/lib/ops-workspace-context'
import {
  resetQuerySnapshotCache,
  useManualQuery,
  useOHLaoBillingSummary,
  useOHLaoGroupStatuses,
  useOHLaoRateGuardStatus,
  useQuery,
} from '@/lib/queries'
import { useManualRefresh } from '@/lib/use-manual-refresh'

vi.mock('sonner', () => ({
  toast: {
    success: vi.fn(),
    error: vi.fn(),
    info: vi.fn(),
    warning: vi.fn(),
  },
}))

describe('clipboard helper', () => {
  afterEach(() => {
    vi.restoreAllMocks()
    vi.unstubAllGlobals()
  })

  it('uses navigator.clipboard when available and falls back to execCommand on failure', async () => {
    const writeText = vi.fn().mockResolvedValue(undefined)
    Object.defineProperty(navigator, 'clipboard', {
      configurable: true,
      value: { writeText },
    })

    await copyText('secret-key', '已复制密钥')
    expect(writeText).toHaveBeenCalledWith('secret-key')
    expect(toast.success).toHaveBeenCalledWith('已复制密钥')

    writeText.mockRejectedValueOnce(new Error('denied'))
    const execCommandMock = vi.fn().mockReturnValue(true)
    Object.defineProperty(document, 'execCommand', {
      configurable: true,
      value: execCommandMock,
    })

    await copyText('fallback-key', '回退复制成功')
    expect(execCommandMock).toHaveBeenCalledWith('copy')
    expect(toast.success).toHaveBeenCalledWith('回退复制成功')
  })

  it('throws when both clipboard API and execCommand fail', async () => {
    Object.defineProperty(navigator, 'clipboard', {
      configurable: true,
      value: undefined,
    })
    Object.defineProperty(document, 'execCommand', {
      configurable: true,
      value: vi.fn().mockReturnValue(false),
    })

    await expect(copyText('x')).rejects.toThrow('复制失败')
  })
})

describe('form-parsers & date helpers', () => {
  it('parses lines, optional integers/floats, and datetime-local values', () => {
    expect(splitLines('a, b\nc\r\n  \n d ')).toEqual(['a', 'b', 'c', 'd'])
    expect(optionalInt('   ')).toBeUndefined()
    expect(optionalInt(' 42.9 ')).toBe(42)
    expect(() => optionalInt('abc')).toThrow('请输入有效整数')

    expect(optionalFloat('')).toBeUndefined()
    expect(optionalFloat(' 3.14 ')).toBeCloseTo(3.14)
    expect(() => optionalFloat('NaN')).toThrow('请输入有效数字')

    const sample = new Date(2026, 4, 6, 9, 5)
    expect(toDateTimeLocal(sample.toISOString())).toBe('2026-05-06T09:05')
    expect(toDateTimeLocal('invalid')).toBe('')
    expect(localDateTimeToISO('   ')).toBeUndefined()
    expect(localDateTimeToISO('2026-05-06T09:05')).toBe(new Date('2026-05-06T09:05').toISOString())
    expect(() => localDateTimeToISO('not-a-date')).toThrow('过期时间格式无效')
  })

  it('formats Shanghai dates/times and safeRound4 consistently', () => {
    const utcDate = new Date('2026-06-01T16:30:05.000Z') // Asia/Shanghai = 2026-06-02 00:30:05
    expect(shanghaiDate(0, utcDate)).toBe('2026-06-02')
    expect(shanghaiDate(-1, utcDate)).toBe('2026-06-01')
    expect(todayShanghaiDate()).toMatch(/^\d{4}-\d{2}-\d{2}$/)
    expect(shanghaiMonth(0)).toMatch(/^\d{4}-\d{2}$/)
    expect(formatShanghaiTime(utcDate)).toBe('00:30:05')
    expect(formatShanghaiTime('invalid')).toBe('—')
    expect(safeRound4(1.234567)).toBe(1.2346)
    expect(safeRound4(null)).toBe(0)
    expect(safeRound4(Number.NaN)).toBe(0)
  })

  it('clamps money() floating-point tails to 2 decimals by default and 4 in precise mode while preserving micro amounts', () => {
    expect(money(56.321468376)).toBe('$56.32')
    expect(money(4989.272885787)).toBe('$4,989.27')
    expect(money(0.0025)).toBe('$0.0025')
    expect(money(4963.60569734, { precise: true })).toBe('$4,963.6057')
    expect(money(300, { precise: true })).toBe('$300.0000')
    expect(money(0.000123, { precise: true })).toBe('$0.000123')
    expect(money(null)).toBe('—')
  })

  it('avoids repeating channel type suffix when channel name already includes the platform token', () => {
    expect(channelNameContainsType('哈吉米 Sub2API', 'sub2api')).toBe(true)
    expect(channelNameContainsType('官方 New-API', 'newapi')).toBe(true)
    expect(channelNameContainsType('SIX', 'sub2api')).toBe(false)
    expect(formatChannelDisplayName('哈吉米 Sub2API', 'sub2api')).toBe('哈吉米 Sub2API')
    expect(formatChannelDisplayName('麻豆 Sub2API', 'sub2api')).toBe('麻豆 Sub2API')
    expect(formatChannelDisplayName('SIX', 'sub2api')).toBe('SIX · Sub2API')
    expect(formatChannelDisplayName(undefined, 'sub2api', '渠道 #7')).toBe('渠道 #7 · Sub2API')
    expect(formatChannelDisplayName('VendorA', 'api_compat')).toBe('VendorA · 通用协议')
    expect(formatChannelDisplayName('DemoStation', 'third_party_relay')).toBe('DemoStation · 第三方中转')
  })
})

describe('useManualRefresh', () => {
  beforeEach(() => {
    vi.clearAllMocks()
  })

  it('deduplicates concurrent clicks, prevents re-entry during debounce, and shows timestamped toast when requested', async () => {
    let resolveRefresh!: () => void
    const onRefresh = vi.fn(
      () =>
        new Promise<void>((resolve) => {
          resolveRefresh = resolve
        }),
    )

    let api!: ReturnType<typeof useManualRefresh>
    function Probe() {
      api = useManualRefresh({
        onRefresh,
        successMessage: '经营分析已刷新',
        debounceMs: 500,
      })
      return <span data-testid="state">{api.refreshing ? 'busy' : 'idle'}</span>
    }

    render(<Probe />)
    expect(screen.getByTestId('state')).toHaveTextContent('idle')

    let p1!: Promise<void>
    await act(async () => {
      p1 = api.triggerRefresh()
      void api.triggerRefresh()
    })
    expect(onRefresh).toHaveBeenCalledTimes(1)
    expect(screen.getByTestId('state')).toHaveTextContent('busy')

    await act(async () => {
      resolveRefresh()
      await p1
    })
    expect(screen.getByTestId('state')).toHaveTextContent('idle')
    expect(toast.success).toHaveBeenCalledWith(expect.stringMatching(/^经营分析已刷新 · \d{2}:\d{2}:\d{2}$/))

    // 紧接着在 debounce 窗口内点击会被节流
    await act(async () => {
      await api.triggerRefresh()
    })
    expect(onRefresh).toHaveBeenCalledTimes(1)
  })

  it('stays silent on success by default and surfaces errors via toast.error', async () => {
    const onRefresh = vi.fn().mockResolvedValueOnce(undefined).mockRejectedValueOnce(new Error('网络异常'))
    let api!: ReturnType<typeof useManualRefresh>
    function Probe() {
      api = useManualRefresh({ onRefresh, debounceMs: 0 })
      return null
    }
    render(<Probe />)

    await act(async () => {
      await api.triggerRefresh()
    })
    expect(toast.success).not.toHaveBeenCalled()

    await act(async () => {
      await api.triggerRefresh()
    })
    expect(toast.error).toHaveBeenCalledWith('网络异常')
  })
})

describe('queries.ts enabled gates, useQuery/useManualQuery, and OpsWorkspaceProvider validation', () => {
  beforeEach(() => {
    resetQuerySnapshotCache()
    window.localStorage.clear()
    window.sessionStorage.clear()
  })

  afterEach(() => {
    vi.restoreAllMocks()
    vi.unstubAllGlobals()
    resetQuerySnapshotCache()
  })

  it('skips network fetches when enabled=false and handles useManualQuery abort/race cleanly', async () => {
    const fetchMock = vi.fn(async (input: RequestInfo | URL) => {
      const url = String(input)
      return new Response(JSON.stringify({ data: { url } }), {
        status: 200,
        headers: { 'Content-Type': 'application/json' },
      })
    })
    vi.stubGlobal('fetch', fetchMock)

    let manual!: ReturnType<typeof useManualQuery<{ url: string }>>
    function Probe() {
      const disabledRateGuard = useOHLaoRateGuardStatus(false)
      const disabledBilling = useOHLaoBillingSummary(false)
      const genericQuery = useQuery<{ url: string }>(null)
      manual = useManualQuery<{ url: string }>()
      return (
        <span data-testid="probe">
          {String(disabledRateGuard.loading)}:{String(disabledBilling.loading)}:{String(genericQuery.loading)}:{manual.data?.url ?? 'none'}
        </span>
      )
    }

    render(<Probe />)
    expect(fetchMock).not.toHaveBeenCalled()
    expect(screen.getByTestId('probe')).toHaveTextContent('false:false:false:none')

    await act(async () => {
      await manual.execute('/ohlao/manual-check')
    })
    expect(fetchMock).toHaveBeenCalledTimes(1)
    expect(screen.getByTestId('probe')).toHaveTextContent('/ohlao/manual-check')
  })

  it('resolves refetch() Promise only after async fetch finishes', async () => {
    let resolveSecondFetch!: (value: Response) => void
    let callCount = 0
    const fetchMock = vi.fn(() => {
      callCount += 1
      if (callCount === 1) {
        return Promise.resolve(
          new Response(JSON.stringify({ data: { version: 1 } }), {
            status: 200,
            headers: { 'Content-Type': 'application/json' },
          }),
        )
      }
      return new Promise<Response>((resolve) => {
        resolveSecondFetch = resolve
      })
    })
    vi.stubGlobal('fetch', fetchMock)

    let latestRefetch!: () => Promise<void>
    function Probe() {
      const q = useQuery<{ version: number }>('/ohlao/refetch-check')
      latestRefetch = q.refetch
      return <span data-testid="ver">{q.data?.version ?? 'loading'}</span>
    }

    render(<Probe />)
    await screen.findByText('1')

    let finished = false
    let refetchPromise!: Promise<void>
    await act(async () => {
      refetchPromise = latestRefetch().then(() => {
        finished = true
      })
    })
    expect(finished).toBe(false)

    await act(async () => {
      resolveSecondFetch(
        new Response(JSON.stringify({ data: { version: 2 } }), {
          status: 200,
          headers: { 'Content-Type': 'application/json' },
        }),
      )
      await refetchPromise
    })
    expect(finished).toBe(true)
    expect(screen.getByTestId('ver')).toHaveTextContent('2')
  })

  it('falls back invalid selectedInstanceID to main centrally in OpsWorkspaceProvider', async () => {
    window.localStorage.setItem('ohlao_ops_selected_instance_v1', 'site:999')

    const fetchMock = vi.fn(async (input: RequestInfo | URL) => {
      const url = String(input)
      if (url.includes('/system/capabilities')) {
        return Response.json({ data: { sub2api_configured: true, sub2api_connected: false } })
      }
      if (url.includes('/owned-sites')) {
        return new Response(
          JSON.stringify({
            data: [
              {
                id: 7,
                name: 'NewAPI 副站',
                enabled: true,
                url: 'https://newapi.example.com',
                site_kind: 'newapi',
                site_role: 'site',
              },
            ],
          }),
          { status: 200, headers: { 'Content-Type': 'application/json' } },
        )
      }
      return new Response(JSON.stringify({ data: null }), {
        status: 200,
        headers: { 'Content-Type': 'application/json' },
      })
    })
    vi.stubGlobal('fetch', fetchMock)

    function WorkspaceProbe() {
      const { selectedInstanceID, isMainInstance } = useOpsWorkspace()
      return <span data-testid="ws">{`${selectedInstanceID}:${isMainInstance}`}</span>
    }

    render(
      <OpsWorkspaceProvider>
        <WorkspaceProbe />
      </OpsWorkspaceProvider>,
    )

    await waitFor(() => {
      expect(screen.getByTestId('ws')).toHaveTextContent('main:true')
    })
    expect(window.localStorage.getItem('ohlao_ops_selected_instance_v1')).toBe('main')
  })

  it('unwraps both object { items, generated_at } and legacy array payloads in useOHLaoGroupStatuses', async () => {
    let mode: 'wrapped' | 'legacy' = 'wrapped'
    const fetchMock = vi.fn(async () => {
      const body =
        mode === 'wrapped'
          ? {
              data: {
                items: [{ group_id: 1, group_name: 'pro', platform: 'openai', ok: 5, error: 0, total: 5, availability: 100 }],
                generated_at: '2026-12-06T09:00:00Z',
              },
            }
          : {
              data: [{ group_id: 2, group_name: 'std', platform: 'openai', ok: 3, error: 1, total: 4, availability: 75 }],
            }
      return new Response(JSON.stringify(body), {
        status: 200,
        headers: { 'Content-Type': 'application/json' },
      })
    })
    vi.stubGlobal('fetch', fetchMock)

    let refetchFn: (() => void) | null = null
    function GroupStatusProbe() {
      const q = useOHLaoGroupStatuses('6h', true)
      refetchFn = q.refetch
      return (
        <span data-testid="gs">
          {q.data ? `${q.data.map((item) => item.group_name).join(',')}:${q.generatedAt ?? 'none'}` : 'empty'}
        </span>
      )
    }

    render(<GroupStatusProbe />)
    await waitFor(() => {
      expect(screen.getByTestId('gs')).toHaveTextContent('pro:2026-12-06T09:00:00Z')
    })

    mode = 'legacy'
    await act(async () => {
      refetchFn?.()
    })
    await waitFor(() => {
      expect(screen.getByTestId('gs')).toHaveTextContent('std:none')
    })
  })
})
