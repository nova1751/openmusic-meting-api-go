import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { ErrorBoundary } from './error-boundary'

function Boom({ shouldThrow, error }: { shouldThrow: boolean; error?: Error }) {
  if (shouldThrow) {
    throw error ?? new Error('boom')
  }
  return <p>正常内容</p>
}

afterEach(() => {
  vi.restoreAllMocks()
})

describe('ErrorBoundary', () => {
  it('renders children when there is no error', () => {
    render(
      <ErrorBoundary>
        <p>正常内容</p>
      </ErrorBoundary>,
    )
    expect(screen.getByText('正常内容')).toBeInTheDocument()
  })

  it('catches render errors, logs them, and recovers on retry', async () => {
    const consoleError = vi.spyOn(console, 'error').mockImplementation(() => {})
    let shouldThrow = true
    function Subject() {
      return <Boom shouldThrow={shouldThrow} />
    }
    const user = userEvent.setup()
    render(
      <ErrorBoundary>
        <Subject />
      </ErrorBoundary>,
    )
    expect(screen.getByText('页面出现异常')).toBeInTheDocument()
    expect(consoleError).toHaveBeenCalled()

    shouldThrow = false
    await user.click(screen.getByRole('button', { name: '重试' }))
    expect(screen.getByText('正常内容')).toBeInTheDocument()
  })

  it('shows stale-chunk recovery UI and calls onReload for dynamic import errors', async () => {
    vi.spyOn(console, 'error').mockImplementation(() => {})
    const onReload = vi.fn()
    const user = userEvent.setup()
    render(
      <ErrorBoundary fullScreen onReload={onReload}>
        <Boom
          shouldThrow
          error={new TypeError('Failed to fetch dynamically imported module: /admin/assets/x.js')}
        />
      </ErrorBoundary>,
    )
    expect(screen.getByText('页面资源已更新')).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: '重试' })).not.toBeInTheDocument()
    await user.click(screen.getByRole('button', { name: '刷新页面' }))
    expect(onReload).toHaveBeenCalledOnce()
  })

  it('resets error state when resetKey changes', () => {
    vi.spyOn(console, 'error').mockImplementation(() => {})
    const { rerender } = render(
      <ErrorBoundary resetKey="accounts">
        <Boom shouldThrow />
      </ErrorBoundary>,
    )
    expect(screen.getByText('页面出现异常')).toBeInTheDocument()

    rerender(
      <ErrorBoundary resetKey="tokens">
        <Boom shouldThrow={false} />
      </ErrorBoundary>,
    )
    expect(screen.getByText('正常内容')).toBeInTheDocument()
  })
})
