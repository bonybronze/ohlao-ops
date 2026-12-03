import fs from 'node:fs'
import path from 'node:path'
import { act, render, screen } from '@testing-library/react'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { DESIGN_PRESETS, ThemeProvider, useDesignPreferences } from '@/components/theme-provider'

function Probe() {
  const { design, palette, density, font, fontSize, setDesign, setPalette, setDensity, setFont, setFontSize } = useDesignPreferences()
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
      <button type="button" onClick={() => setFontSize('md')}>
        size-md
      </button>
      <button type="button" onClick={() => setFontSize('xl')}>
        size-xl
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
  })

  it('defaults to liquid-glass + glacier + comfortable + geist + md and syncs dataset & storage on updates', async () => {
    render(
      <ThemeProvider attribute="class" defaultTheme="light">
        <Probe />
      </ThemeProvider>,
    )

    expect(screen.getByTestId('state')).toHaveTextContent('liquid-glass:glacier:comfortable:geist:md')
    expect(document.documentElement.dataset.uiDesign).toBe('liquid-glass')
    expect(document.documentElement.dataset.uiPalette).toBe('glacier')
    expect(document.documentElement.dataset.uiDensity).toBe('comfortable')
    expect(document.documentElement.dataset.uiFont).toBe('geist')
    expect(document.documentElement.dataset.uiFontSize).toBe('md')
    expect(document.documentElement.classList.contains('ui-theme')).toBe(true)

    await act(async () => {
      screen.getByText('industrial').click()
      screen.getByText('cobalt').click()
      screen.getByText('compact').click()
      screen.getByText('mono').click()
      screen.getByText('size-xl').click()
    })

    expect(screen.getByTestId('state')).toHaveTextContent('industrial:cobalt:compact:mono:xl')
    expect(document.documentElement.dataset.uiDesign).toBe('industrial')
    expect(document.documentElement.dataset.uiPalette).toBe('cobalt')
    expect(document.documentElement.dataset.uiDensity).toBe('compact')
    expect(document.documentElement.dataset.uiFont).toBe('mono')
    expect(document.documentElement.dataset.uiFontSize).toBe('xl')
    expect(window.localStorage.getItem('ohlao_ops_ui_design_v1')).toBe('industrial')
    expect(window.localStorage.getItem('ohlao_ops_ui_palette_v1')).toBe('cobalt')
    expect(window.localStorage.getItem('ohlao_ops_ui_density_v1')).toBe('compact')
    expect(window.localStorage.getItem('ohlao_ops_ui_font_v1')).toBe('mono')
    expect(window.localStorage.getItem('ohlao_ops_ui_font_size_v1')).toBe('xl')
    expect(DESIGN_PRESETS.every((item) => item.label.length <= 4)).toBe(true)
  })

  it('keeps font size independent from compact density while migrating legacy compact users gently', async () => {
    window.localStorage.setItem('ohlao_ops_ui_density_v1', 'compact')
    render(
      <ThemeProvider attribute="class" defaultTheme="light">
        <Probe />
      </ThemeProvider>,
    )

    expect(document.documentElement.dataset.uiDensity).toBe('compact')
    expect(document.documentElement.dataset.uiFontSize).toBe('sm')

    await act(async () => {
      screen.getByText('size-md').click()
    })

    expect(document.documentElement.dataset.uiDensity).toBe('compact')
    expect(document.documentElement.dataset.uiFontSize).toBe('md')
    expect(window.localStorage.getItem('ohlao_ops_ui_font_size_v1')).toBe('md')

    const globalsCss = fs.readFileSync(path.resolve(__dirname, '../../app/globals.css'), 'utf8')
    expect(globalsCss).not.toMatch(/html\[data-ui-density="compact"\][^{]*\{[^}]*font-size\s*:/s)

    const indexHtml = fs.readFileSync(path.resolve(__dirname, '../../index.html'), 'utf8')
    expect(indexHtml).toContain('ohlao_ops_ui_font_v1')
    expect(indexHtml).toContain('ohlao_ops_ui_font_size_v1')

    const dropdownSrc = fs.readFileSync(path.resolve(__dirname, '../../components/ui/dropdown-menu.tsx'), 'utf8')
    expect(dropdownSrc).toMatch(/DropdownMenuSubContent[\s\S]*DropdownMenuPrimitive\.Portal/)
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
