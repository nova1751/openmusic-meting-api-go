import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { keys } from '@/lib/queries'
import { createTestQueryClient, json, stubFetch, wrapperFor } from '@/test/utils'
import { UsersPanel } from './users-panel'

vi.mock('sonner', () => ({ toast: { error: vi.fn(), success: vi.fn() } }))

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('UsersPanel', () => {
  it('disables self password reset and deletion while allowing management of other users', async () => {
    stubFetch({
      'GET /admin/api/users': () => json(200, [
        { username: 'admin', role: 'admin', twoFactorEnabled: true, createdAt: 1, createdBy: 'system', lastLoginAt: 2 },
        { username: 'alice', role: 'user', twoFactorEnabled: false, createdAt: 1, createdBy: 'admin', lastLoginAt: null },
      ]),
    })
    const client = createTestQueryClient()
    client.setQueryData(keys.session, { username: 'admin', role: 'admin', csrf: 'c' })

    const onOpenSecurity = vi.fn()
    render(<UsersPanel onOpenSecurity={onOpenSecurity} />, { wrapper: wrapperFor(client) })
    const user = userEvent.setup()

    await user.click(await screen.findByRole('button', { name: '管理 admin' }))
    expect(await screen.findByRole('menuitem', { name: '前往个人与安全' })).toBeInTheDocument()
    expect(screen.getByRole('menuitem', { name: '重置密码' })).toHaveAttribute('aria-disabled', 'true')
    expect(screen.getByRole('menuitem', { name: '删除用户' })).toHaveAttribute('aria-disabled', 'true')
    await user.click(screen.getByRole('menuitem', { name: '前往个人与安全' }))
    expect(onOpenSecurity).toHaveBeenCalledTimes(1)

    await user.click(screen.getByRole('button', { name: '管理 alice' }))
    expect(await screen.findByRole('menuitem', { name: '重置密码' })).not.toHaveAttribute('aria-disabled', 'true')
  })
})
