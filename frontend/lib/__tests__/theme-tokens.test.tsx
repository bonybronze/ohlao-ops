import fs from 'node:fs'
import path from 'node:path'
import { act, render, screen } from '@testing-library/react'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { ThemeProvider, useDesignPreferences } from '@/components/theme-provider'
import { readResolvedCss } from '@/lib/test-css-loader'

function Probe() {
  const { design, palette, pack, density, font, headingFont, fontSize, setDensity, setFontSize, applyAppearanceBundle } =
    useDesignPreferences()
  return (
    <div>
      <span data-testid="state">{`${design}:${palette}:${pack ?? '-'}:${density}:${font}:${headingFont}:${fontSize}`}</span>
      <button type="button" onClick={() => setDensity('compact')}>
        compact
      </button>
      <button type="button" onClick={() => setFontSize(16)}>
        size-16
      </button>
      <button type="button" onClick={() => setFontSize(18)}>
        size-18
      </button>
      <button
        type="button"
        onClick={() =>
          applyAppearanceBundle({ design: 'brutal', palette: 'pop', pack: 'pop' })
        }
      >
        bundle-pop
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

  it('defaults to liquid pack whole style; density/font-size stay independent user layers', async () => {
    render(
      <ThemeProvider attribute="class" defaultTheme="light">
        <Probe />
      </ThemeProvider>,
    )

    expect(screen.getByTestId('state')).toHaveTextContent('ios:ios:liquid:comfortable:system:system:16')
    expect(document.documentElement.dataset.uiDesign).toBe('ios')
    expect(document.documentElement.dataset.uiPalette).toBe('ios')
    expect(document.documentElement.dataset.uiPack).toBe('liquid')
    expect(document.documentElement.dataset.uiFont).toBe('system')
    expect(document.documentElement.dataset.uiHeadingFont).toBe('system')
    expect(document.documentElement.dataset.uiMaterial).toBe('liquid')
    expect(document.documentElement.dataset.uiDecoration).toBe('gradient')
    expect(document.documentElement.dataset.uiDensity).toBe('comfortable')
    expect(document.documentElement.dataset.uiFontSize).toBe('16')
    expect(document.documentElement.style.getPropertyValue('--ops-root-font-size')).toBe('16px')
    expect(document.documentElement.classList.contains('ui-theme')).toBe(true)

    await act(async () => {
      screen.getByText('compact').click()
      screen.getByText('size-18').click()
    })

    expect(screen.getByTestId('state')).toHaveTextContent('ios:ios:liquid:compact:system:system:18')
    expect(window.localStorage.getItem('ohlao_ops_ui_density_v1')).toBe('compact')
    expect(window.localStorage.getItem('ohlao_ops_ui_font_size_v1')).toBe('18')
  })

  it('migrates legacy independent palette/font storage to the selected pack', () => {
    window.localStorage.setItem('ohlao_ops_ui_pack_v1', 'pop')
    window.localStorage.setItem('ohlao_ops_ui_design_v1', 'ios')
    window.localStorage.setItem('ohlao_ops_ui_palette_v1', 'neutral-black')
    window.localStorage.setItem('ohlao_ops_ui_font_v1', 'geist')
    render(
      <ThemeProvider attribute="class" defaultTheme="light">
        <Probe />
      </ThemeProvider>,
    )
    // 旧版单独改的点缀色（炭墨）/字体与波普包冲突，以包为准
    expect(screen.getByTestId('state')).toHaveTextContent('brutal:pop:pop:comfortable:space-grotesk:space-grotesk:16')
    expect(document.documentElement.dataset.uiDesign).toBe('brutal')
    expect(document.documentElement.dataset.uiButtonFeel).toBe('stamp')
    expect(document.documentElement.dataset.uiMotion).toBe('crisp')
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

    const globalsCss = readResolvedCss(path.resolve(__dirname, '../../app/globals.css'))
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
      screen.getByText('bundle-pop').click()
    })
    expect(document.documentElement.dataset.uiDesign).toBe('brutal')
    expect(document.documentElement.dataset.uiPalette).toBe('pop')
    expect(document.documentElement.dataset.uiPack).toBe('pop')
    expect(document.documentElement.dataset.uiFont).toBe('space-grotesk')
    expect(window.localStorage.getItem('ohlao_ops_ui_palette_v1')).toBe('pop')
    expect(window.localStorage.getItem('ohlao_ops_ui_font_v1')).toBe('space-grotesk')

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
      expect(screen.getByTestId('state')).toHaveTextContent('ios:ios:liquid:comfortable:system:system:16')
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
