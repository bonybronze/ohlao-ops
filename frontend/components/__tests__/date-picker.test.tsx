import { fireEvent, render, screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import {
  DateRangePickerPopover,
  MonthPickerPopover,
  SingleDatePickerPopover,
} from '@/components/ui/date-picker'

describe('date-picker popovers', () => {
  it('MonthPickerPopover selects a month and calls onChange', () => {
    const onChange = vi.fn()
    render(<MonthPickerPopover value="2026-11" maxMonth="2026-12" onChange={onChange} />)

    fireEvent.click(screen.getByRole('button', { name: '选择月份' }))
    fireEvent.click(screen.getByRole('button', { name: '10月' }))

    expect(onChange).toHaveBeenCalledWith('2026-10')
  })

  it('DateRangePickerPopover supports clicking start and end dates in reverse order', () => {
    const onChange = vi.fn()
    render(
      <DateRangePickerPopover
        start="2026-11-10"
        end="2026-11-20"
        maxDate="2026-11-30"
        onChange={onChange}
      />,
    )

    expect(screen.getByText('11天')).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: '选择日期范围' }))
    fireEvent.click(screen.getByRole('button', { name: '2026-11-18' }))
    fireEvent.click(screen.getByRole('button', { name: '2026-11-05' }))

    expect(onChange).toHaveBeenCalledWith('2026-11-05', '2026-11-18')
  })

  it('SingleDatePickerPopover picks a single date', () => {
    const onChange = vi.fn()
    render(<SingleDatePickerPopover value="2026-11-12" maxDate="2026-11-30" onChange={onChange} />)

    fireEvent.click(screen.getByRole('button', { name: '选择日期' }))
    fireEvent.click(screen.getByRole('button', { name: '2026-11-15' }))

    expect(onChange).toHaveBeenCalledWith('2026-11-15')
  })
})
