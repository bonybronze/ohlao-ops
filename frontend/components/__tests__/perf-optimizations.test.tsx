import { act, render, screen } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { AutoRefreshCountdown, TargetCountdown } from '@/components/ui/countdown-timer'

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
