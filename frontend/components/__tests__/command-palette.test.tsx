import { fireEvent, render, screen } from '@testing-library/react'
import { MemoryRouter, useLocation } from 'react-router-dom'
import { describe, expect, it, vi } from 'vitest'
import { CommandPalette } from '@/components/command-palette'

vi.mock('next-themes', () => ({
  useTheme: () => ({
    resolvedTheme: 'light',
    setTheme: vi.fn(),
  }),
}))

vi.mock('@/components/theme-provider', () => ({
  useDesignPreferences: () => ({
    design: 'base',
    palette: 'neutral-black',
    density: 'comfortable',
    setDesign: vi.fn(),
    setPalette: vi.fn(),
    setDensity: vi.fn(),
  }),
}))

vi.mock('@/lib/queries', () => ({
  useChannels: () => ({
    data: [
      { id: 1, name: 'DemoDiscountChannel', type: 'newapi', site_url: 'https://demo.test', discount_rate: 0.7 },
    ],
    loading: false,
    fetching: false,
    error: null,
  }),
}))

vi.mock('@/lib/refresh-context', () => ({
  useTriggerRefresh: () => vi.fn(),
}))

function LocationProbe() {
  const location = useLocation()
  return <div data-testid="current-path">{location.pathname}</div>
}

describe('CommandPalette', () => {
  it('opens on Ctrl+K, filters commands, and navigates to the selected route', () => {
    render(
      <MemoryRouter initialEntries={['/']}>
        <LocationProbe />
        <CommandPalette />
      </MemoryRouter>,
    )

    fireEvent.keyDown(window, { key: 'k', ctrlKey: true })

    const searchInput = screen.getByLabelText('搜索工作台命令')
    expect(searchInput).toBeTruthy()

    fireEvent.change(searchInput, { target: { value: '倍率守护' } })
    fireEvent.keyDown(searchInput, { key: 'Enter' })

    expect(screen.getByTestId('current-path')).toHaveTextContent('/rates')
  })

  it('includes /channels/keys route and highlights matched text', () => {
    render(
      <MemoryRouter initialEntries={['/']}>
        <LocationProbe />
        <CommandPalette />
      </MemoryRouter>,
    )

    fireEvent.keyDown(window, { key: 'k', ctrlKey: true })

    const searchInput = screen.getByLabelText('搜索工作台命令')
    fireEvent.change(searchInput, { target: { value: '密钥管理' } })

    const marks = document.querySelectorAll('mark')
    expect(marks.length).toBeGreaterThan(0)

    fireEvent.keyDown(searchInput, { key: 'Enter' })
    expect(screen.getByTestId('current-path')).toHaveTextContent('/channels/keys')
  })
})
