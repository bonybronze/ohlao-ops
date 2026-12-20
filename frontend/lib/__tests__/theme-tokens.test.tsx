import fs from 'node:fs'
import path from 'node:path'
import { act, render, screen } from '@testing-library/react'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { DESIGN_PRESETS, ThemeProvider, useDesignPreferences } from '@/components/theme-provider'

function Probe() {
  const { design, palette, density, font, fontSize, setDesign, setPalette, setDensity, setFont, setFontSize, applyAppearanceBundle } = useDesignPreferences()
  return (
    <div>
      <span data-testid="state">{`${design}:${palette}:${density}:${font}:${fontSize}`}</span>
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
      <button type="button" onClick={() => setFontSize(16)}>
        size-16
      </button>
      <button type="button" onClick={() => setFontSize(18)}>
        size-18
      </button>
      <button
        type="button"
        onClick={() => applyAppearanceBundle({ design: 'liquid-glass', palette: 'black-gold' })}
      >
        bundle-black-gold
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
    document.documentElement.removeAttribute('data-ui-font-size')
    document.documentElement.style.removeProperty('--ops-root-font-size')
  })

  it('defaults to canonical liquid (ios + ios) + comfortable + geist + 16 and normalizes legacy aliases on updates', async () => {
    render(
      <ThemeProvider attribute="class" defaultTheme="light">
        <Probe />
      </ThemeProvider>,
    )

    expect(screen.getByTestId('state')).toHaveTextContent('ios:ios:comfortable:geist:16')
    expect(document.documentElement.dataset.uiDesign).toBe('ios')
    expect(document.documentElement.dataset.uiPalette).toBe('ios')
    expect(document.documentElement.dataset.uiPack).toBe('liquid')
    expect(document.documentElement.dataset.uiDensity).toBe('comfortable')
    expect(document.documentElement.dataset.uiFont).toBe('geist')
    expect(document.documentElement.dataset.uiFontSize).toBe('16')
    expect(document.documentElement.style.getPropertyValue('--ops-root-font-size')).toBe('16px')
    expect(document.documentElement.classList.contains('ui-theme')).toBe(true)

    await act(async () => {
      screen.getByText('industrial').click()
      screen.getByText('cobalt').click()
      screen.getByText('compact').click()
      screen.getByText('mono').click()
      screen.getByText('size-18').click()
    })

    expect(screen.getByTestId('state')).toHaveTextContent('carbon:cobalt:compact:plex-mono:18')
    expect(document.documentElement.dataset.uiDesign).toBe('carbon')
    expect(document.documentElement.dataset.uiPalette).toBe('cobalt')
    expect(document.documentElement.dataset.uiDensity).toBe('compact')
    expect(document.documentElement.dataset.uiFont).toBe('plex-mono')
    expect(document.documentElement.dataset.uiFontSize).toBe('18')
    expect(document.documentElement.style.getPropertyValue('--ops-root-font-size')).toBe('18px')
    expect(window.localStorage.getItem('ohlao_ops_ui_design_v1')).toBe('carbon')
    expect(window.localStorage.getItem('ohlao_ops_ui_palette_v1')).toBe('cobalt')
    expect(window.localStorage.getItem('ohlao_ops_ui_density_v1')).toBe('compact')
    expect(window.localStorage.getItem('ohlao_ops_ui_font_v1')).toBe('plex-mono')
    expect(window.localStorage.getItem('ohlao_ops_ui_font_size_v1')).toBe('18')
    expect(DESIGN_PRESETS.every((item) => item.label.length <= 4)).toBe(true)
  })

  it('keeps numeric font size independent from compact density while migrating legacy compact users gently', async () => {
    window.localStorage.setItem('ohlao_ops_ui_density_v1', 'compact')
    render(
      <ThemeProvider attribute="class" defaultTheme="light">
        <Probe />
      </ThemeProvider>,
    )

    expect(document.documentElement.dataset.uiDensity).toBe('compact')
    expect(document.documentElement.dataset.uiFontSize).toBe('14')
    expect(document.documentElement.style.getPropertyValue('--ops-root-font-size')).toBe('14px')

    await act(async () => {
      screen.getByText('size-16').click()
    })

    expect(document.documentElement.dataset.uiDensity).toBe('compact')
    expect(document.documentElement.dataset.uiFontSize).toBe('16')
    expect(document.documentElement.style.getPropertyValue('--ops-root-font-size')).toBe('16px')
    expect(window.localStorage.getItem('ohlao_ops_ui_font_size_v1')).toBe('16')

    const globalsCss = fs.readFileSync(path.resolve(__dirname, '../../app/globals.css'), 'utf8')
    expect(globalsCss).not.toMatch(/html\[data-ui-density="compact"\][^{]*\{[^}]*font-size\s*:/s)

    const indexHtml = fs.readFileSync(path.resolve(__dirname, '../../index.html'), 'utf8')
    expect(indexHtml).toContain('ohlao_ops_ui_font_v1')
    expect(indexHtml).toContain('ohlao_ops_ui_font_size_v1')
    expect(indexHtml).toContain('--ops-root-font-size')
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

  it('applies appearance bundle atomically and degrades gracefully when localStorage throws', async () => {
    const { unmount } = render(
      <ThemeProvider attribute="class" defaultTheme="light">
        <Probe />
      </ThemeProvider>,
    )

    await act(async () => {
      screen.getByText('bundle-black-gold').click()
    })
    expect(document.documentElement.dataset.uiDesign).toBe('ios')
    expect(document.documentElement.dataset.uiPalette).toBe('black-gold')
    expect(window.localStorage.getItem('ohlao_ops_ui_design_v1')).toBe('ios')
    expect(window.localStorage.getItem('ohlao_ops_ui_palette_v1')).toBe('black-gold')
    unmount()

    const getSpy = vi.spyOn(Storage.prototype, 'getItem').mockImplementation(() => {
      throw new Error('SecurityError')
    })
    const setSpy = vi.spyOn(Storage.prototype, 'setItem').mockImplementation(() => {
      throw new Error('QuotaExceededError')
    })
    try {
      render(
        <ThemeProvider attribute="class" defaultTheme="light">
          <Probe />
        </ThemeProvider>,
      )
      expect(screen.getByTestId('state')).toHaveTextContent('ios:ios:comfortable:geist:16')
      await act(async () => {
        screen.getByText('size-18').click()
      })
      expect(document.documentElement.dataset.uiFontSize).toBe('18')
    } finally {
      getSpy.mockRestore()
      setSpy.mockRestore()
    }
  })
})
