import { act, render, screen } from '@testing-library/react'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { DESIGN_PRESETS, ThemeProvider, useDesignPreferences } from '@/components/theme-provider'

function Probe() {
  const { design, palette, density, font, setDesign, setPalette, setDensity, setFont } = useDesignPreferences()
  return (
    <div>
      <span data-testid="state">{`${design}:${palette}:${density}:${font}`}</span>
      <button type="button" onClick={() => setDesign('industrial')}>
        industrial
      </button>
      <button type="button" onClick={() => setPalette('cobalt')}>
        cobalt
      </button>
      <button type="button" onClick={() => setDensity('compact')}>
        compact
      </button>
      <button type="button" onClick={() => setFont('mono')}>
        mono
      </button>
    </div>
  )
}

describe('ThemeProvider design system integration', () => {
  beforeEach(() => {
    window.localStorage.clear()
    document.documentElement.removeAttribute('data-ui-design')
    document.documentElement.removeAttribute('data-ui-palette')
    document.documentElement.removeAttribute('data-ui-density')
    document.documentElement.removeAttribute('data-ui-font')
  })

  it('defaults to liquid-glass + glacier + comfortable + geist and syncs dataset & storage on updates', async () => {
    render(
      <ThemeProvider attribute="class" defaultTheme="light">
        <Probe />
      </ThemeProvider>,
    )

    expect(screen.getByTestId('state')).toHaveTextContent('liquid-glass:glacier:comfortable:geist')
    expect(document.documentElement.dataset.uiDesign).toBe('liquid-glass')
    expect(document.documentElement.dataset.uiPalette).toBe('glacier')
    expect(document.documentElement.dataset.uiDensity).toBe('comfortable')
    expect(document.documentElement.dataset.uiFont).toBe('geist')
    expect(document.documentElement.classList.contains('ui-theme')).toBe(true)

    await act(async () => {
      screen.getByText('industrial').click()
      screen.getByText('cobalt').click()
      screen.getByText('compact').click()
      screen.getByText('mono').click()
    })

    expect(screen.getByTestId('state')).toHaveTextContent('industrial:cobalt:compact:mono')
    expect(document.documentElement.dataset.uiDesign).toBe('industrial')
    expect(document.documentElement.dataset.uiPalette).toBe('cobalt')
    expect(document.documentElement.dataset.uiDensity).toBe('compact')
    expect(document.documentElement.dataset.uiFont).toBe('mono')
    expect(window.localStorage.getItem('ohlao_ops_ui_design_v1')).toBe('industrial')
    expect(window.localStorage.getItem('ohlao_ops_ui_palette_v1')).toBe('cobalt')
    expect(window.localStorage.getItem('ohlao_ops_ui_density_v1')).toBe('compact')
    expect(window.localStorage.getItem('ohlao_ops_ui_font_v1')).toBe('mono')
    expect(DESIGN_PRESETS.every((item) => item.label.length <= 4)).toBe(true)
  })

  it('enables global scrollbar autohide and reveals scrolling containers temporarily on scroll', async () => {
    vi.useFakeTimers()
    try {
      const { unmount } = render(
        <ThemeProvider attribute="class" defaultTheme="light">
          <div data-testid="scroller" />
        </ThemeProvider>,
      )

      expect(document.documentElement.dataset.uiScrollbarAutohide).toBe('true')
      const scroller = screen.getByTestId('scroller')

      act(() => {
        scroller.dispatchEvent(new Event('scroll'))
      })
      expect(scroller.dataset.uiScrolling).toBe('true')

      act(() => {
        vi.advanceTimersByTime(900)
      })
      expect(scroller.dataset.uiScrolling).toBeUndefined()

      unmount()
      expect(document.documentElement.dataset.uiScrollbarAutohide).toBeUndefined()
    } finally {
      vi.useRealTimers()
    }
  })
})
