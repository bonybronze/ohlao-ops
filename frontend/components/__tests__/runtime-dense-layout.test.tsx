import { fireEvent, render, screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import { GroupTable } from '@/app/runtime-page'
import { OpsHealthDonutChart, OpsLatencyBarChart } from '@/components/charts/runtime-charts'

describe('Runtime dense layout components', () => {
  it('renders GroupTable as dense cards by default and toggles cleanly to table view', () => {
    const groups = [
      {
        group_id: 1,
        group_name: 'ChatGPT 免费UltraFast',
        platform: 'openai',
        requests: 17,
        errors: 0,
        error_rate: 0,
        non_stream_requests: 2,
        image_requests: 0,
        ttft_p50_ms: 1948,
        cache_read_tokens: 765568,
        cache_create_tokens: 0,
        has_sample: true,
      },
      {
        group_id: 2,
        group_name: 'DeepSeek',
        platform: 'deepseek',
        requests: 4,
        errors: 1,
        error_rate: 0.25,
        non_stream_requests: 0,
        image_requests: 0,
        ttft_p50_ms: 12275,
        cache_read_tokens: 427681,
        cache_create_tokens: 0,
        has_sample: true,
      },
    ]

    render(
      <GroupTable
        groups={groups}
        windowLabel="5分钟"
        loading={false}
        collapsed={false}
        onCollapsedChange={vi.fn()}
      />,
    )

    expect(screen.getByText('分组运行态')).toBeInTheDocument()
    expect(screen.getByText('2组 · 2活跃')).toBeInTheDocument()
    expect(screen.getByText('ChatGPT 免费UltraFast')).toBeInTheDocument()
    expect(screen.getByText('错率 25.0%')).toBeInTheDocument()
    expect(screen.queryByRole('table')).not.toBeInTheDocument()

    fireEvent.click(screen.getByRole('button', { name: '表格' }))
    expect(screen.getByRole('table')).toBeInTheDocument()
    expect(screen.getByText('流量热度')).toBeInTheDocument()
    expect(screen.getByText('765,568')).toBeInTheDocument()

    fireEvent.click(screen.getByRole('button', { name: '卡片' }))
    expect(screen.queryByRole('table')).not.toBeInTheDocument()
  })

  it('renders horizontal P50/P90 latency comparison bars with tail delta and ratio', () => {
    render(
      <OpsLatencyBarChart
        durationP50={2000}
        durationP90={32000}
        ttftP50={2500}
        ttftP90={15000}
      />,
    )

    expect(screen.getByText('延迟分位对比 (P50 / P90)')).toBeInTheDocument()
    expect(screen.getByText('端到端耗时')).toBeInTheDocument()
    expect(screen.getByText('首字 TTFT')).toBeInTheDocument()
    expect(screen.getByText('P90/P50 ×16.0')).toBeInTheDocument()
    expect(screen.getByText('P90/P50 ×6.0')).toBeInTheDocument()
    expect(screen.getByText('尾差 +30.0s')).toBeInTheDocument()
  })

  it('renders OpsHealthDonutChart slices with total and percentage summary', () => {
    render(
      <OpsHealthDonutChart
        centerValue="62.7%"
        centerLabel="成功率"
        slices={[
          { name: '成功调用', value: 42, color: '#10b981' },
          { name: '业务限流', value: 24, color: '#64748b' },
          { name: '上游其他错误', value: 1, color: '#ef4444' },
        ]}
      />,
    )

    expect(screen.getByText('调用构成分布')).toBeInTheDocument()
    expect(screen.getByText('总计 67')).toBeInTheDocument()
    expect(screen.getByText('成功调用')).toBeInTheDocument()
    expect(screen.getByText('业务限流')).toBeInTheDocument()
  })
})
