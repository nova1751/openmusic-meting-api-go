import { act, render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { createTestQueryClient, json, stubFetch, wrapperFor } from '@/test/utils'
import { ManualAccountDialog } from './manual-account-dialog'

vi.mock('sonner', () => ({ toast: { error: vi.fn(), success: vi.fn() } }))

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('ManualAccountDialog', () => {
  it('ignores stale cookie validation responses after the user edits the cookie', async () => {
    let resolveFirst!: (res: Response) => void
    stubFetch({
      'POST /admin/api/accounts/validate': () => new Promise<Response>(resolve => {
        resolveFirst = resolve
      }),
    })

    render(
      <ManualAccountDialog open initialPlatform="qishui" onOpenChange={vi.fn()} />,
      { wrapper: wrapperFor(createTestQueryClient()) },
    )
    const user = userEvent.setup()

    const cookieInput = screen.getByLabelText('Cookie')
    await user.type(cookieInput, 'sessionid=first-cookie-value')
    await user.click(screen.getByRole('button', { name: '测试验证' }))

    // User edits the cookie before the first request resolves.
    await user.type(cookieInput, '-edited')
    await act(async () => {
      resolveFirst(json(200, { valid: true, profile: { userId: '1', nickname: 'StaleUser', membership: 'vip' } }))
    })
    expect(screen.queryByText(/StaleUser/)).not.toBeInTheDocument()
  })
})
