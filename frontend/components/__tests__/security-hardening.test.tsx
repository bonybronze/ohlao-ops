import { act, fireEvent, render, renderHook, screen, waitFor } from '@testing-library/react'
import { afterEach, beforeAll, describe, expect, it, vi } from 'vitest'
import { UpstreamActivityCard } from '@/features/operations/upstream-activity-card'
import { safeExternalFormAction, safeExternalURL } from '@/lib/utils'
import * as apiModule from '@/lib/api'
import {
  useOHLaoCashflowSummary,
  useOHLaoRealModelPricing,
  useOHLaoSubscriptionLedger,
} from '@/lib/queries'

beforeAll(() => {
  globalThis.ResizeObserver = class ResizeObserver {
    observe() {}
    unobserve() {}
    disconnect() {}
  }
})

describe('External URL and form action validation', () => {
  it('allows only http/https URLs and blocks dangerous schemes', () => {
    expect(safeExternalURL('https://pay.example.com/checkout?id=1')).toBe('https://pay.example.com/checkout?id=1')
    expect(safeExternalURL('http://status.example.com/info')).toBe('http://status.example.com/info')
    expect(safeExternalURL('javascript:alert(1)')).toBeNull()
    expect(safeExternalURL('data:text/html,<script>alert(1)</script>')).toBeNull()
    expect(safeExternalURL('vbscript:msgbox(1)')).toBeNull()
    expect(safeExternalURL('/api/channels/1/delete')).toBeNull()
    expect(safeExternalURL('')).toBeNull()
  })

  it('rejects same-origin form_action to prevent cross-site self-POST CSRF', () => {
    const currentOrigin = window.location.origin
    expect(safeExternalFormAction(`${currentOrigin}/api/settings/config`)).toBeNull()
    expect(safeExternalFormAction('/api/channels')).toBeNull()
    expect(safeExternalFormAction('javascript:alert(1)')).toBeNull()
    expect(safeExternalFormAction('https://gateway.thirdparty.example/pay')).toBe('https://gateway.thirdparty.example/pay')
  })

  it('does not render javascript: announcement link in UpstreamActivityCard', async () => {
    render(
      <UpstreamActivityCard
        announcements={[
          {
            id: 1,
            channel_id: 1,
            channel_name: 'Demo',
            title: '恶意公告',
            content: '测试正文',
            link: 'javascript:alert(1)',
            first_seen_at: '2026-12-04T00:00:00Z',
          } as never,
          {
            id: 2,
            channel_id: 1,
            channel_name: 'Demo',
            title: '安全公告',
            content: '正常正文',
            link: 'https://notice.example.com/post/1',
            first_seen_at: '2026-12-04T00:00:00Z',
          } as never,
        ]}
        changes={[]}
        channels={[]}
        loading={false}
        onRefresh={() => {}}
      />,
    )

    fireEvent.click(screen.getByText('恶意公告'))
    await waitFor(() => {
      expect(screen.getByRole('dialog')).toBeInTheDocument()
    })
    expect(screen.queryByText('打开原公告')).toBeNull()

    fireEvent.keyDown(document, { key: 'Escape' })
    await waitFor(() => {
      expect(screen.queryByRole('dialog')).toBeNull()
    })

    fireEvent.click(screen.getByText('安全公告'))
    await waitFor(() => {
      const link = screen.getByRole('link', { name: /打开原公告/ })
      expect(link).toHaveAttribute('href', 'https://notice.example.com/post/1')
      expect(link).toHaveAttribute('rel', 'noopener noreferrer')
    })
  })
})

describe('Query hook forceRefetch single-flight and activePath guard', () => {
  afterEach(() => {
    vi.restoreAllMocks()
  })

  it('deduplicates concurrent forceRefetch calls and ignores stale responses after path change', async () => {
    let resolveFirstForce: ((value: unknown) => void) | undefined
    let forceCallCount = 0

    vi.spyOn(apiModule, 'apiFetch').mockImplementation(async (path: string) => {
      if (path.includes('force=1')) {
        forceCallCount += 1
        return await new Promise((resolve) => {
          resolveFirstForce = resolve
        })
      }
      if (path.includes('range=today')) {
        return { generated_at: '2026-12-04T00:00:00Z', range: 'today', summary: { net_cashflow: 10 } }
      }
      return { generated_at: '2026-12-04T00:00:00Z', range: '7d', summary: { net_cashflow: 70 } }
    })

    const { result, rerender } = renderHook(
      ({ range }: { range: string }) => useOHLaoCashflowSummary(range, '', '', '', true),
      { initialProps: { range: 'today' } },
    )

    await waitFor(() => {
      expect((result.current.data as { range?: string } | null)?.range).toBe('today')
    })

    // Trigger two concurrent forceRefetch calls -> single-flight deduplication must keep count at 1.
    let p1!: Promise<void>
    let p2!: Promise<void>
    act(() => {
      p1 = result.current.forceRefetch()
      p2 = result.current.forceRefetch()
    })
    expect(forceCallCount).toBe(1)

    // Switch range before the slow force request resolves.
    rerender({ range: '7d' })
    await waitFor(() => {
      expect((result.current.data as { range?: string } | null)?.range).toBe('7d')
    })

    // Resolve the stale in-flight force request with old 'today' data -> must NOT overwrite '7d' state.
    await act(async () => {
      resolveFirstForce?.({ generated_at: '2026-12-04T00:00:00Z', range: 'today', summary: { net_cashflow: 999 } })
      await Promise.all([p1, p2])
    })

    expect((result.current.data as { range?: string } | null)?.range).toBe('7d')
  })

  it('deduplicates forceRefetch on subscription ledger and real model pricing hooks', async () => {
    let subForceCalls = 0
    let pricingForceCalls = 0
    let resolveSub!: (v: unknown) => void
    let resolvePricing!: (v: unknown) => void

    vi.spyOn(apiModule, 'apiFetch').mockImplementation(async (path: string) => {
      if (path.startsWith('/ohlao/subscription-ledger')) {
        if (path.includes('force=1')) {
          subForceCalls += 1
          return await new Promise((r) => { resolveSub = r })
        }
        return { range: '30d', items: [] }
      }
      if (path.startsWith('/ohlao/real-model-pricing')) {
        if (path.includes('force=1')) {
          pricingForceCalls += 1
          return await new Promise((r) => { resolvePricing = r })
        }
        return { channels: [] }
      }
      return {}
    })

    const subHook = renderHook(() => useOHLaoSubscriptionLedger('30d', '', '', true))
    const pricingHook = renderHook(() => useOHLaoRealModelPricing(null, undefined, true))

    await waitFor(() => {
      expect(subHook.result.current.data).not.toBeNull()
      expect(pricingHook.result.current.data).not.toBeNull()
    })

    let s1!: Promise<void>, s2!: Promise<void>, m1!: Promise<void>, m2!: Promise<void>
    act(() => {
      s1 = subHook.result.current.forceRefetch()
      s2 = subHook.result.current.forceRefetch()
      m1 = pricingHook.result.current.forceRefetch()
      m2 = pricingHook.result.current.forceRefetch()
    })

    expect(subForceCalls).toBe(1)
    expect(pricingForceCalls).toBe(1)

    await act(async () => {
      resolveSub({ range: '30d', items: [] })
      resolvePricing({ channels: [] })
      await Promise.all([s1, s2, m1, m2])
    })
  })
})
