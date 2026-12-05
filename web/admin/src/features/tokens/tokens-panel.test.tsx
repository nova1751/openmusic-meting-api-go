import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { createTestQueryClient, json, stubFetch, wrapperFor } from '@/test/utils'
import { TokensPanel } from './tokens-panel'

vi.mock('sonner', () => ({ toast: { error: vi.fn(), success: vi.fn() } }))

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('TokensPanel', () => {
  it('resets copied state across newly created tokens and confirms revocation', async () => {
    let seq = 0

    const { calls } = stubFetch({
      'GET /admin/api/tokens': () => json(200, [
        { id: 't1', name: 'OpenMusic 主站', createdAt: 1700000000000, createdBy: 'admin', lastUsedAt: null, usageCount: 3 },
      ]),
      'POST /admin/api/tokens': () => {
        seq++
        return json(201, {
          token: { id: `new-${seq}`, name: `Token ${seq}`, createdAt: 1700000000000, createdBy: 'admin', lastUsedAt: null, usageCount: 0 },
          secret: `secret-token-value-${seq}`,
        })
      },
      'DELETE /admin/api/tokens/t1': () => json(204),
    })

    render(<TokensPanel />, { wrapper: wrapperFor(createTestQueryClient()) })
    const user = userEvent.setup()
    const writeText = vi.spyOn(navigator.clipboard, 'writeText')

    const nameInput = await screen.findByLabelText('新建 Token')
    await user.type(nameInput, 'Token 1')
    await user.click(screen.getByRole('button', { name: '创建' }))
    expect(await screen.findByDisplayValue('secret-token-value-1')).toBeInTheDocument()

    await user.click(screen.getByRole('button', { name: '复制 Token' }))
    expect(writeText).toHaveBeenCalledWith('secret-token-value-1')
    expect(await screen.findByRole('button', { name: '已复制' })).toBeInTheDocument()

    // Creating a second token mounts a fresh CreatedToken so "已复制" does not stick.
    await user.type(nameInput, 'Token 2')
    await user.click(screen.getByRole('button', { name: '创建' }))
    expect(await screen.findByDisplayValue('secret-token-value-2')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: '复制 Token' })).toBeInTheDocument()

    await user.click(screen.getByRole('button', { name: '撤销' }))
    expect(await screen.findByText('撤销 Token「OpenMusic 主站」？')).toBeInTheDocument()
    await user.click(screen.getByRole('button', { name: '撤销' }))
    await vi.waitFor(() => expect(calls()).toContain('DELETE /admin/api/tokens/t1'))
  })
})
