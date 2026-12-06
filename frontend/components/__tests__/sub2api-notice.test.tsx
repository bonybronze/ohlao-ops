import { render, screen } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import { describe, expect, it } from 'vitest'
import { InstanceDataNotice } from '@/components/monitor/instance-data-notice'
import { Sub2APIRequiredNotice } from '@/components/monitor/sub2api-required-notice'

describe('Sub2APIRequiredNotice & InstanceDataNotice', () => {
  it('renders unified card notice for Sub2API requirement and guides users to settings', () => {
    const { container } = render(
      <MemoryRouter>
        <Sub2APIRequiredNotice feature="倍率守护与主站分组比对" />
      </MemoryRouter>,
    )

    expect(screen.getByText('倍率守护与主站分组比对需接入主站数据源')).toBeInTheDocument()
    expect(screen.getByText('通用模式运行中')).toBeInTheDocument()
    expect(screen.getByText('可选增强联动')).toBeInTheDocument()
    const settingsLink = screen.getByRole('link', { name: /前往配置主站联动/ })
    expect(settingsLink).toHaveAttribute('href', '/settings')
    expect(screen.getByRole('link', { name: /管理上游渠道/ })).toHaveAttribute('href', '/channels')
    expect(container.querySelector('[data-slot="card"].ops-surface')).toBeInTheDocument()
  })

  it('renders InstanceDataNotice with aligned visual spec and workspace return link', () => {
    const { container } = render(
      <MemoryRouter>
        <InstanceDataNotice
          title="当前副站尚未接入独立经营分析"
          detail="当前选择的实例（site:7）不会回退展示 Sub2API 主站数据。"
        />
      </MemoryRouter>,
    )

    expect(screen.getByText('当前副站尚未接入独立经营分析')).toBeInTheDocument()
    expect(screen.getByText('副站实例隔离')).toBeInTheDocument()
    expect(screen.getByRole('link', { name: /回到当前实例工作台/ })).toHaveAttribute('href', '/')
    expect(container.querySelector('[data-slot="card"].ops-surface')).toBeInTheDocument()
  })
})
