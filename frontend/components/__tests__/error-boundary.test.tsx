import { fireEvent, render, screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import { WorkspaceErrorBoundary } from '@/components/error-boundary'

function ExplodingView({ shouldThrow }: { shouldThrow: boolean }) {
  if (shouldThrow) {
    throw new Error('simulated runtime render failure')
  }
  return <div>正常渲染内容</div>
}

describe('WorkspaceErrorBoundary', () => {
  it('catches child render errors and recovers when reset is clicked', () => {
    const consoleErrorSpy = vi.spyOn(console, 'error').mockImplementation(() => {})
    try {
      let broken = true
      const { rerender } = render(
        <WorkspaceErrorBoundary>
          <ExplodingView shouldThrow={broken} />
        </WorkspaceErrorBoundary>,
      )

      expect(screen.getByRole('alert')).toBeTruthy()
      expect(screen.getByText('工作台视图加载异常')).toBeTruthy()
      expect(screen.getByText('simulated runtime render failure')).toBeTruthy()

      broken = false
      rerender(
        <WorkspaceErrorBoundary>
          <ExplodingView shouldThrow={broken} />
        </WorkspaceErrorBoundary>,
      )
      fireEvent.click(screen.getByRole('button', { name: /重试渲染/ }))

      expect(screen.getByText('正常渲染内容')).toBeTruthy()
    } finally {
      consoleErrorSpy.mockRestore()
    }
  })

  it('resets error state automatically when key changes across route transitions', () => {
    const consoleErrorSpy = vi.spyOn(console, 'error').mockImplementation(() => {})
    try {
      const { rerender } = render(
        <WorkspaceErrorBoundary key="/broken">
          <ExplodingView shouldThrow />
        </WorkspaceErrorBoundary>,
      )
      expect(screen.getByRole('alert')).toBeTruthy()

      rerender(
        <WorkspaceErrorBoundary key="/healthy">
          <ExplodingView shouldThrow={false} />
        </WorkspaceErrorBoundary>,
      )
      expect(screen.queryByRole('alert')).toBeNull()
      expect(screen.getByText('正常渲染内容')).toBeTruthy()
    } finally {
      consoleErrorSpy.mockRestore()
    }
  })
})
