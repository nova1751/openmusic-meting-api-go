import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { keys } from '@/lib/queries'
import { createTestQueryClient, json, stubFetch, wrapperFor } from '@/test/utils'
import { UsernameCard } from './username-card'

vi.mock('sonner', () => ({ toast: { error: vi.fn(), success: vi.fn() } }))

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('UsernameCard', () => {
  it('rejects submitting the same username', async () => {
    const client = createTestQueryClient()
    client.setQueryData(keys.session, { username: 'root', role: 'admin', csrf: 'csrf-1' })
    const { calls } = stubFetch({})
    render(<UsernameCard requireCode={false} />, { wrapper: wrapperFor(client) })
    const user = userEvent.setup()
    await user.type(screen.getByLabelText('当前密码'), 'secret-password')
    await user.click(screen.getByRole('button', { name: '更新用户名' }))
    expect(await screen.findByText('新用户名不能与当前用户名相同')).toBeInTheDocument()
    expect(calls()).toEqual([])
  })

  it('renames the signed-in user and updates the session cache', async () => {
    const client = createTestQueryClient()
    client.setQueryData(keys.session, { username: 'root', role: 'admin', csrf: 'csrf-1' })
    const bodies: unknown[] = []
    stubFetch({
      'PUT /admin/api/profile/username': init => {
        bodies.push(JSON.parse(String(init?.body)))
        return json(200, { username: 'owner', role: 'admin', csrf: 'csrf-2' })
      },
    })
    render(<UsernameCard requireCode={false} />, { wrapper: wrapperFor(client) })
    const user = userEvent.setup()
    const input = screen.getByLabelText('新用户名')
    await user.clear(input)
    await user.type(input, 'owner')
    await user.type(screen.getByLabelText('当前密码'), 'secret-password')
    await user.click(screen.getByRole('button', { name: '更新用户名' }))

    await waitFor(() =>
      expect(client.getQueryData(keys.session)).toEqual({ username: 'owner', role: 'admin', csrf: 'csrf-2' }),
    )
    expect(bodies).toEqual([{ newUsername: 'owner', currentPassword: 'secret-password' }])
  })
})
