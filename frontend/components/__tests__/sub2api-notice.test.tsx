import { render, screen } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import { describe, expect, it } from 'vitest'
import { Sub2APIRequiredNotice } from '@/components/monitor/sub2api-required-notice'

describe('Sub2APIRequiredNotice', () => {
  it('renders AI Design System empty state and guides users to settings', () => {
    render(
      <MemoryRouter>
        <Sub2APIRequiredNotice feature="倍率守护与主站分组比对" />
      </MemoryRouter>,
    )

    expect(screen.getByText('倍率守护与主站分组比对需接入主站数据源')).toBeInTheDocument()
    expect(screen.getByText('通用模式运行中')).toBeInTheDocument()
    const settingsLink = screen.getByRole('link', { name: /前往配置主站联动/ })
    expect(settingsLink).toHaveAttribute('href', '/settings')
  })
})
