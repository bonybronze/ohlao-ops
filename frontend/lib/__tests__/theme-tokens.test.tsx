import { act, render, screen } from '@testing-library/react'
import { beforeEach, describe, expect, it } from 'vitest'
import { ThemeProvider, useDesignPreferences } from '@/components/theme-provider'

function Probe() {
  const { design, palette, setDesign, setPalette } = useDesignPreferences()
  return (
    <div>
      <span data-testid="state">{`${design}:${palette}`}</span>
      <button type="button" onClick={() => setDesign('industrial')}>
        industrial
      </button>
      <button type="button" onClick={() => setPalette('cobalt')}>
        cobalt
      </button>
    </div>
  )
}

describe('ThemeProvider design system integration', () => {
  beforeEach(() => {
    window.localStorage.clear()
    document.documentElement.removeAttribute('data-ui-design')
    document.documentElement.removeAttribute('data-ui-palette')
  })

  it('defaults to liquid-glass + glacier and syncs dataset & storage on updates', async () => {
    render(
      <ThemeProvider attribute="class" defaultTheme="light">
        <Probe />
      </ThemeProvider>,
    )

    expect(screen.getByTestId('state')).toHaveTextContent('liquid-glass:glacier')
    expect(document.documentElement.dataset.uiDesign).toBe('liquid-glass')
    expect(document.documentElement.dataset.uiPalette).toBe('glacier')
    expect(document.documentElement.classList.contains('ui-theme')).toBe(true)

    await act(async () => {
      screen.getByText('industrial').click()
      screen.getByText('cobalt').click()
    })

    expect(screen.getByTestId('state')).toHaveTextContent('industrial:cobalt')
    expect(document.documentElement.dataset.uiDesign).toBe('industrial')
    expect(document.documentElement.dataset.uiPalette).toBe('cobalt')
    expect(window.localStorage.getItem('ohlao_ops_ui_design_v1')).toBe('industrial')
    expect(window.localStorage.getItem('ohlao_ops_ui_palette_v1')).toBe('cobalt')
  })
})
