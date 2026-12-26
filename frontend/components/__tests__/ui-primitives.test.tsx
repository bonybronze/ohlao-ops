import fs from 'node:fs'
import path from 'node:path'
import { fireEvent, render, screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import { Button } from '@/components/ui/button'
import { CopyButton } from '@/components/ui/copy-button'
import { DataPagination } from '@/components/ui/data-pagination'
import { KpiMetricCard } from '@/components/ui/kpi-metric-card'
import { PageHeader } from '@/components/ui/page-header'
import { TopbarPageSlotProvider, useTopbarPageSlot } from '@/lib/topbar-page-slot-context'
import { RefreshActionButton } from '@/components/ui/refresh-button'
import { SearchInput } from '@/components/ui/search-input'
import { Segmented } from '@/components/ui/segmented'

describe('Wave 1 shared UI primitives', () => {
  it('renders RefreshActionButton with token radius, disabled guard, and aria-busy', () => {
    const onClick = vi.fn()
    const { rerender } = render(<RefreshActionButton refreshing={false} onClick={onClick} />)

    const idleBtn = screen.getByRole('button', { name: '刷新' })
    expect(idleBtn).toBeEnabled()
    expect(idleBtn).toHaveAttribute('aria-busy', 'false')
    expect(idleBtn.className).toContain('ops-radius')
    fireEvent.click(idleBtn)
    expect(onClick).toHaveBeenCalledTimes(1)

    rerender(<RefreshActionButton refreshing={true} onClick={onClick} />)
    const busyBtn = screen.getByRole('button', { name: '刷新中' })
    expect(busyBtn).toBeDisabled()
    expect(busyBtn).toHaveAttribute('aria-busy', 'true')
  })

  it('renders PageHeader tool row without visible duplicate title, with filters, status, actions, and refresh button', () => {
    const onRefresh = vi.fn()
    const { container } = render(
      <PageHeader
        title="渠道经营分析"
        description="实时与历史核算"
        filters={<span>筛选区</span>}
        status={<span>数据采集于 刚刚</span>}
        actions={<button type="button">导出</button>}
        onRefresh={onRefresh}
        refreshing={false}
      />,
    )

    const root = container.firstElementChild as HTMLElement
    expect(root.className).toContain('border-b')
    expect(root).toHaveAttribute('data-slot', 'page-header')
    expect(screen.getByRole('heading', { level: 2, name: '渠道经营分析' })).toHaveClass('sr-only')
    expect(screen.getByRole('status')).toHaveTextContent('数据采集于 刚刚')
    expect(screen.getByRole('button', { name: '导出' })).toBeInTheDocument()
    const filtersRow = container.querySelector('[data-slot="page-header-filters"]') as HTMLElement
    const rightGroup = container.querySelector('[data-slot="page-header-right"]') as HTMLElement
    const actionsGroup = container.querySelector('[data-slot="page-header-actions"]') as HTMLElement
    expect(filtersRow).toBeInTheDocument()
    expect(filtersRow).toHaveTextContent('筛选区')
    expect(rightGroup).toHaveAttribute('data-has-status', 'true')
    expect(rightGroup).toHaveAttribute('data-has-actions', 'true')
    expect(rightGroup).not.toHaveAttribute('data-single-action')
    expect(actionsGroup).toHaveTextContent('导出')
    fireEvent.click(screen.getByRole('button', { name: '刷新' }))
    expect(onRefresh).toHaveBeenCalledTimes(1)
  })

  it('marks filters-plus-refresh-only PageHeader for compact single-row responsive behavior and wires @container page-header CSS', () => {
    const { container } = render(
      <PageHeader
        title="套餐与订阅账本"
        filters={<span>时间范围</span>}
        onRefresh={vi.fn()}
      />,
    )

    const row = container.querySelector('[data-slot="page-header-row"]') as HTMLElement
    const right = container.querySelector('[data-slot="page-header-right"]') as HTMLElement
    expect(row).toHaveAttribute('data-filters-only-refresh', 'true')
    expect(right).toHaveAttribute('data-single-action', 'true')

    const surfacesCss = fs.readFileSync(path.resolve(__dirname, '../../styles/app-surfaces.css'), 'utf8')
    expect(surfacesCss).toContain('container-name: page-header;')
    expect(surfacesCss).toContain('@container page-header (40rem <= width < 60rem)')
    expect(surfacesCss).toContain('@container page-header (width < 40rem)')
    expect(surfacesCss).toContain('@container page-header (width < 30rem)')
  })

  it('places description and actions on one single toolbar row when filters are absent', () => {
    const { container } = render(
      <PageHeader
        title="渠道管理"
        description="主站上游 · 显示 1–6 / 共 6 个渠道"
        actions={<button type="button">新增</button>}
        onRefresh={vi.fn()}
      />,
    )

    const row = container.querySelector('[data-slot="page-header-row"]') as HTMLElement
    expect(row).toBeInTheDocument()
    expect(row).toHaveTextContent('主站上游 · 显示 1–6 / 共 6 个渠道')
    expect(row).toHaveTextContent('新增')
    expect(container.querySelectorAll('p')).toHaveLength(1)
  })

  it('lifts right-only PageHeader into desktop topbar slot so sparse pages do not waste a full empty row', () => {
    const origMatchMedia = window.matchMedia
    window.matchMedia = vi.fn().mockImplementation((query: string) => ({
      matches: query.includes('1024px'),
      media: query,
      onchange: null,
      addEventListener: vi.fn(),
      removeEventListener: vi.fn(),
      addListener: vi.fn(),
      removeListener: vi.fn(),
      dispatchEvent: vi.fn(),
    }))

    function Harness() {
      const slot = useTopbarPageSlot()
      return (
        <div>
          <header data-testid="fake-topbar">
            <div ref={slot?.setSlotEl} data-testid="topbar-slot" />
            <span data-testid="lifted-flag">{slot?.liftedMeta?.hasRefresh ? 'lifted' : 'none'}</span>
          </header>
          <main data-testid="fake-main">
            <PageHeader
              title="分组状态监控"
              status={<span>数据源正常</span>}
              onRefresh={vi.fn()}
            />
          </main>
        </div>
      )
    }

    try {
      render(
        <TopbarPageSlotProvider>
          <Harness />
        </TopbarPageSlotProvider>,
      )

      const slotEl = screen.getByTestId('topbar-slot')
      const mainEl = screen.getByTestId('fake-main')
      expect(screen.getByTestId('lifted-flag')).toHaveTextContent('lifted')
      expect(slotEl).toHaveTextContent('数据源正常')
      expect(slotEl).toHaveTextContent('刷新')
      expect(mainEl.querySelector('[data-slot="page-header-row"]')).toBeNull()
    } finally {
      window.matchMedia = origMatchMedia
    }
  })

  it('renders Segmented on a single non-wrapping scrollable track and triggers onValueChange', () => {
    const onValueChange = vi.fn()
    render(
      <Segmented
        ariaLabel="时间范围"
        value="today"
        onValueChange={onValueChange}
        options={[
          { value: 'today', label: '今日实时' },
          { value: '7d', label: '近7天' },
        ]}
      />,
    )

    const group = screen.getByRole('group', { name: '时间范围' })
    expect(group.className).toContain('flex-nowrap')
    expect(group.className).toContain('overflow-x-auto')
    expect(group.className).not.toContain('flex-wrap')

    const todayBtn = screen.getByRole('button', { name: '今日实时' })
    const weekBtn = screen.getByRole('button', { name: '近7天' })
    expect(todayBtn).toHaveAttribute('aria-pressed', 'true')
    expect(weekBtn).toHaveAttribute('aria-pressed', 'false')

    fireEvent.click(weekBtn)
    expect(onValueChange).toHaveBeenCalledWith('7d')
  })

  it('collapses overflow Segmented options into a More dropdown showing the active overflow label', () => {
    const onValueChange = vi.fn()
    render(
      <Segmented
        ariaLabel="监控时间窗口"
        value="15m"
        onValueChange={onValueChange}
        primaryValues={['5m', '1h', '24h']}
        options={[
          { value: '1m', label: '1分钟' },
          { value: '5m', label: '5分钟' },
          { value: '15m', label: '15分钟' },
          { value: '1h', label: '1小时' },
          { value: '24h', label: '24小时' },
          { value: 'custom', label: '自定义' },
        ]}
      />,
    )
    expect(screen.getByRole('button', { name: '5分钟' })).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: '1分钟' })).not.toBeInTheDocument()
    const more = screen.getByRole('button', { name: /更多选项，当前 15分钟/ })
    expect(more).toHaveAttribute('aria-pressed', 'true')
    expect(more).toHaveTextContent('15分钟')
  })

  it('renders SearchInput clear button and supports Escape key clear', () => {
    const onChange = vi.fn()
    render(<SearchInput value="openai" onChange={onChange} placeholder="搜索渠道名…" />)

    const input = screen.getByRole('combobox', { name: '搜索渠道名…' })
    expect(input.className).toContain('pl-8')
    expect(input.className).toContain('h-8')

    const clearBtn = screen.getByRole('button', { name: '清空搜索' })
    fireEvent.click(clearBtn)
    expect(onChange).toHaveBeenCalledWith('')

    fireEvent.keyDown(input, { key: 'Escape' })
    expect(onChange).toHaveBeenCalledTimes(2)
  })

  it('supports ArrowRight/ArrowLeft keyboard navigation on Segmented', () => {
    const onValueChange = vi.fn()
    render(
      <Segmented
        ariaLabel="时间范围"
        value="today"
        onValueChange={onValueChange}
        options={[
          { value: 'today', label: '今日实时' },
          { value: '7d', label: '近7天' },
          { value: '30d', label: '近30天' },
        ]}
      />,
    )

    const group = screen.getByRole('group', { name: '时间范围' })
    fireEvent.keyDown(group, { key: 'ArrowRight' })
    expect(onValueChange).toHaveBeenCalledWith('7d')

    fireEvent.keyDown(group, { key: 'ArrowLeft' })
    expect(onValueChange).toHaveBeenCalledWith('30d')
  })

  it('switches CopyButton into copied check state after successful copy', async () => {
    const onCopy = vi.fn().mockResolvedValue(true)
    render(<CopyButton onCopy={onCopy} title="复制密钥" copiedTitle="已复制密钥" />)

    const btn = screen.getByRole('button', { name: '复制密钥' })
    expect(btn).toHaveAttribute('data-copied', 'false')
    fireEvent.click(btn)

    await screen.findByRole('button', { name: '已复制密钥' })
    expect(onCopy).toHaveBeenCalledTimes(1)
    expect(screen.getByRole('button', { name: '已复制密钥' })).toHaveAttribute('data-copied', 'true')
  })

  it('adds cursor-pointer utility on Button variants', () => {
    render(<Button type="button">操作</Button>)
    expect(screen.getByRole('button', { name: '操作' }).className).toContain('cursor-pointer')
  })

  it('renders DataPagination and enforces page bounds', () => {
    const onPageChange = vi.fn()
    const onPageSizeChange = vi.fn()
    render(
      <DataPagination
        page={2}
        pageSize={10}
        total={25}
        onPageChange={onPageChange}
        onPageSizeChange={onPageSizeChange}
      />,
    )

    expect(screen.getByText('共 25 条 · 第 2 / 3 页')).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: '上一页' }))
    expect(onPageChange).toHaveBeenCalledWith(1)
    fireEvent.click(screen.getByRole('button', { name: '下一页' }))
    expect(onPageChange).toHaveBeenCalledWith(3)
  })

  it('renders KpiMetricCard with py-0 override, tabular-nums, and clamped progress bar', () => {
    const { container } = render(
      <KpiMetricCard
        label="可用账号"
        value="12 / 15"
        hint="正常 12 · 异常 3"
        progressPercent={80}
      />,
    )

    const card = container.querySelector('[data-slot="card"]') as HTMLElement
    expect(card.className).toContain('py-0')
    expect(card.className).toContain('ops-panel-radius')
    expect(card.getAttribute('data-interactive')).toBeNull()
    expect(card.querySelector('.ops-kpi-cue')).toBeNull()
    expect(screen.getByText('12 / 15').className).toContain('tabular-nums')
  })

  it('renders interactive KpiMetricCard as a button with aria-pressed, subtle cue, and invokes onClick', () => {
    const onClick = vi.fn()
    render(
      <KpiMetricCard
        label="偏离官价"
        value={27}
        hint="涉及 58 条报价"
        active
        onClick={onClick}
      />,
    )

    const button = screen.getByRole('button', { name: /偏离官价/ })
    expect(button.getAttribute('data-slot')).toBe('card')
    expect(button.getAttribute('data-interactive')).toBe('true')
    expect(button.getAttribute('aria-pressed')).toBe('true')
    expect(button.className).toContain('cursor-pointer')
    expect(button.className).toContain('py-0')
    expect(button.querySelector('.ops-kpi-cue')).not.toBeNull()
    fireEvent.click(button)
    expect(onClick).toHaveBeenCalledTimes(1)
  })

  it('configures Toaster centered below header with auto-dismiss duration and omits hardcoded position in main.tsx', () => {
    const sonnerSrc = fs.readFileSync(path.resolve(__dirname, '../ui/sonner.tsx'), 'utf8')
    const mainSrc = fs.readFileSync(path.resolve(__dirname, '../../src/main.tsx'), 'utf8')

    expect(sonnerSrc).toContain("position = 'top-center'")
    expect(sonnerSrc).toContain('top: 68')
    expect(sonnerSrc).toContain('duration = 2500')
    expect(mainSrc).toContain('<Toaster richColors closeButton />')
    expect(mainSrc).not.toContain('<Toaster richColors closeButton position="top-right"')
  })
})
