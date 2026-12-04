import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { createTestQueryClient, json, stubFetch, wrapperFor } from '@/test/utils'
import { BackupCard } from './backup-card'

vi.mock('sonner', () => ({ toast: { error: vi.fn(), success: vi.fn() } }))

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('BackupCard', () => {
  it('shows backup status and triggers an immediate snapshot', async () => {
    stubFetch({
      'GET /admin/api/backups': () => json(200, { count: 2, maxKept: 7, latestAt: 1700000000000, keyInDir: false }),
      'POST /admin/api/backups': () => json(200, { count: 3, maxKept: 7, latestAt: 1700000100000, keyInDir: false }),
    })
    render(<BackupCard />, { wrapper: wrapperFor(createTestQueryClient()) })
    expect(await screen.findByText('2 / 7 份')).toBeInTheDocument()
    expect(screen.getByText('外置密钥需单独备份')).toBeInTheDocument()

    const user = userEvent.setup()
    await user.click(screen.getByRole('button', { name: '立即备份' }))
    await waitFor(() => expect(screen.getByText('3 / 7 份')).toBeInTheDocument())
  })
})
