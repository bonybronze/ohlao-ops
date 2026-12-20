import { fireEvent, render, screen } from '@testing-library/react'
import { MemoryRouter, useLocation } from 'react-router-dom'
import { Play } from 'lucide-react'
import { describe, expect, it, vi } from 'vitest'
import { CommandPalette } from '@/components/command-palette'
import { KeyboardNavigationLayer } from '@/components/keyboard-navigation-layer'
import { NetworkStatusBanner } from '@/components/network-status-banner'
import { SearchInput } from '@/components/ui/search-input'
import { usePageCommands } from '@/lib/page-context-actions'
import { clearUndoStackForTest, registerUndoAction } from '@/lib/undo-stack'

const mockTriggerRefresh = vi.fn()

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
      { id: 2, name: 'OllamaCloud', type: 'ollama', site_url: 'https://ollama.com', discount_rate: 1 },
    ],
    loading: false,
    fetching: false,
    error: null,
  }),
}))

vi.mock('@/lib/refresh-context', () => ({
  useTriggerRefresh: () => mockTriggerRefresh,
}))

function LocationProbe() {
  const location = useLocation()
  return (
    <>
      <div data-testid="current-path">{location.pathname}</div>
      <div data-testid="current-full">{`${location.pathname}${location.search}`}</div>
    </>
  )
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

    expect(screen.getByTestId('current-full')).toHaveTextContent('/scheduler?tab=rates')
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
    fireEvent.change(searchInput, { target: { value: '单渠道密钥' } })

    const marks = document.querySelectorAll('mark')
    expect(marks.length).toBeGreaterThan(0)

    fireEvent.keyDown(searchInput, { key: 'Enter' })
    expect(screen.getByTestId('current-path')).toHaveTextContent('/channels/keys')
  })

  it('surfaces context-aware page commands and supports multi-token intent jumps', () => {
    const onRunContextAction = vi.fn()
    function ContextRegistrar() {
      usePageCommands('test-scope', [
        {
          id: 'run-demo',
          title: '执行本页专属巡检',
          subtitle: '测试上下文指令注册',
          keywords: 'patrol 巡检',
          icon: Play,
          action: onRunContextAction,
        },
      ])
      return null
    }

    render(
      <MemoryRouter initialEntries={['/autopilot']}>
        <LocationProbe />
        <ContextRegistrar />
        <CommandPalette />
      </MemoryRouter>,
    )

    fireEvent.keyDown(window, { key: 'k', ctrlKey: true })
    expect(screen.getByText('当前页面')).toBeInTheDocument()
    fireEvent.click(screen.getByRole('option', { name: /执行本页专属巡检/ }))
    expect(onRunContextAction).toHaveBeenCalledTimes(1)

    fireEvent.keyDown(window, { key: 'k', ctrlKey: true })
    const searchInput = screen.getByLabelText('搜索工作台命令')
    fireEvent.change(searchInput, { target: { value: '止损 p0' } })
    fireEvent.keyDown(searchInput, { key: 'Enter' })
    expect(screen.getByTestId('current-full')).toHaveTextContent('/autopilot?tab=pending&severity=p0')
  })

  it('focuses SearchInput on "/", navigates via G-chord, and reacts to offline/online events', () => {
    mockTriggerRefresh.mockClear()
    render(
      <MemoryRouter initialEntries={['/']}>
        <LocationProbe />
        <NetworkStatusBanner />
        <KeyboardNavigationLayer />
        <SearchInput value="" onChange={vi.fn()} placeholder="搜密钥…" />
      </MemoryRouter>,
    )

    const input = screen.getByPlaceholderText('搜密钥…')
    fireEvent.keyDown(window, { key: '/' })
    expect(document.activeElement).toBe(input)
    input.blur()

    fireEvent.keyDown(window, { key: 'g' })
    expect(screen.getByLabelText('快捷导航弦键提示')).toBeInTheDocument()
    fireEvent.keyDown(window, { key: 'a' })
    expect(screen.getByTestId('current-path')).toHaveTextContent('/autopilot')

    fireEvent.keyDown(window, { key: 'r' })
    expect(mockTriggerRefresh).toHaveBeenCalledTimes(1)

    fireEvent(window, new Event('offline'))
    expect(screen.getByText(/当前网络连接已断开/)).toBeInTheDocument()
    fireEvent(window, new Event('online'))
    expect(screen.queryByText(/当前网络连接已断开/)).not.toBeInTheDocument()
    expect(mockTriggerRefresh).toHaveBeenCalledTimes(2)

    // G + M jumps to Model Plaza
    fireEvent.keyDown(window, { key: 'g' })
    fireEvent.keyDown(window, { key: 'm' })
    expect(screen.getByTestId('current-path')).toHaveTextContent('/channels/models')
  })

  it('routes non-key channels (ollama) to /channels?q= and highlights multiple search tokens', () => {
    render(
      <MemoryRouter initialEntries={['/']}>
        <LocationProbe />
        <CommandPalette />
      </MemoryRouter>,
    )

    fireEvent.keyDown(window, { key: 'k', ctrlKey: true })
    const searchInput = screen.getByLabelText('搜索工作台命令')
    fireEvent.change(searchInput, { target: { value: 'OllamaCloud 定位' } })

    const marks = Array.from(document.querySelectorAll('mark')).map((el) => el.textContent)
    expect(marks).toContain('OllamaCloud')
    expect(marks).toContain('定位')

    fireEvent.keyDown(searchInput, { key: 'Enter' })
    expect(screen.getByTestId('current-full')).toHaveTextContent('/channels?q=OllamaCloud')
  })

  it('triggers global Ctrl+Z undo stack and new G+P / G+X / G+B chords while ignoring editable inputs', () => {
    clearUndoStackForTest()
    const undoFn = vi.fn()
    registerUndoAction('撤销测试动作', undoFn, 5000)

    render(
      <MemoryRouter initialEntries={['/']}>
        <LocationProbe />
        <KeyboardNavigationLayer />
        <SearchInput value="" onChange={vi.fn()} placeholder="搜密钥…" />
      </MemoryRouter>,
    )

    // Ctrl+Z inside focused input must NOT consume global undo stack
    const input = screen.getByPlaceholderText('搜密钥…')
    input.focus()
    fireEvent.keyDown(input, { key: 'z', ctrlKey: true })
    expect(undoFn).not.toHaveBeenCalled()

    // Ctrl+Z outside editable inputs consumes latest global undo action
    input.blur()
    fireEvent.keyDown(window, { key: 'z', ctrlKey: true })
    expect(undoFn).toHaveBeenCalledTimes(1)

    // G + P -> /scheduler?tab=rates, G + X -> /security, G + B -> /analysis
    fireEvent.keyDown(window, { key: 'g' })
    fireEvent.keyDown(window, { key: 'p' })
    expect(screen.getByTestId('current-full')).toHaveTextContent('/scheduler?tab=rates')

    fireEvent.keyDown(window, { key: 'g' })
    fireEvent.keyDown(window, { key: 'x' })
    expect(screen.getByTestId('current-path')).toHaveTextContent('/security')

    fireEvent.keyDown(window, { key: 'g' })
    fireEvent.keyDown(window, { key: 'b' })
    expect(screen.getByTestId('current-path')).toHaveTextContent('/analysis')
  })
})
