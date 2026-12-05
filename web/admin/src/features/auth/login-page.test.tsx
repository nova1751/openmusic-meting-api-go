import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { LoginResponse } from '@/lib/api-types'
import { LoginPage } from './login-page'

const fetchMock = vi.fn<typeof fetch>()

function respond(status: number, body: unknown) {
  fetchMock.mockResolvedValueOnce(new Response(JSON.stringify(body), { status }))
}

function renderLogin() {
  const onLogin = vi.fn()
  const client = new QueryClient({ defaultOptions: { mutations: { retry: false } } })
  render(
    <QueryClientProvider client={client}>
      <LoginPage onLogin={onLogin} />
    </QueryClientProvider>,
  )
  return { onLogin, user: userEvent.setup() }
}

const sentBodies = () => fetchMock.mock.calls.map(([, init]) => JSON.parse(String(init?.body)))

beforeEach(() => {
  vi.stubGlobal('fetch', fetchMock)
})

afterEach(() => {
  fetchMock.mockReset()
  vi.unstubAllGlobals()
})

describe('LoginPage', () => {
  it('validates required fields before calling the API', async () => {
    const { user } = renderLogin()
    await user.click(screen.getByRole('button', { name: '登录' }))
    expect(await screen.findByText('请输入用户名')).toBeInTheDocument()
    expect(screen.getByText('请输入密码')).toBeInTheDocument()
    expect(fetchMock).not.toHaveBeenCalled()
  })

  it('signs in directly when no second factor is needed', async () => {
    const session = { username: 'admin', role: 'admin', csrf: 'c' } as const
    respond(200, { require2FA: false, session } satisfies LoginResponse)
    const { onLogin, user } = renderLogin()
    await user.type(screen.getByLabelText('用户名'), 'admin')
    await user.type(screen.getByLabelText('密码'), 'secret-password')
    await user.click(screen.getByRole('button', { name: '登录' }))
    await vi.waitFor(() => expect(onLogin).toHaveBeenCalledWith(session))
    expect(fetchMock.mock.calls[0][0]).toBe('/admin/api/session')
    expect(sentBodies()[0]).toEqual({ username: 'admin', password: 'secret-password' })
  })

  it('asks for the TOTP code and resubmits with it', async () => {
    respond(200, { require2FA: true, session: null } satisfies LoginResponse)
    const session = { username: 'admin', role: 'user', csrf: 'c' } as const
    respond(200, { require2FA: false, session } satisfies LoginResponse)
    const { onLogin, user } = renderLogin()
    await user.type(screen.getByLabelText('用户名'), 'admin')
    await user.type(screen.getByLabelText('密码'), 'secret-password')
    await user.click(screen.getByRole('button', { name: '登录' }))

    const code = await screen.findByLabelText('双重验证码')
    expect(onLogin).not.toHaveBeenCalled()
    await user.click(screen.getByRole('button', { name: '登录' }))
    expect(await screen.findByText('请输入双重验证码')).toBeInTheDocument()
    expect(fetchMock).toHaveBeenCalledTimes(1)

    await user.type(code, '123456')
    await user.click(screen.getByRole('button', { name: '登录' }))
    await vi.waitFor(() => expect(onLogin).toHaveBeenCalledWith(session))
    expect(sentBodies()[1]).toEqual({ username: 'admin', password: 'secret-password', code: '123456' })
  })

  it('shows the server error for rejected credentials', async () => {
    respond(401, { error: '登录失败或账号暂时锁定' })
    const { onLogin, user } = renderLogin()
    await user.type(screen.getByLabelText('用户名'), 'admin')
    await user.type(screen.getByLabelText('密码'), 'wrong')
    await user.click(screen.getByRole('button', { name: '登录' }))
    expect(await screen.findByText('登录失败或账号暂时锁定')).toBeInTheDocument()
    expect(onLogin).not.toHaveBeenCalled()
  })

  it('blocks incomplete 2FA codes and resets 2FA prompt when switching usernames', async () => {
    respond(200, { require2FA: true, session: null } satisfies LoginResponse)
    const { user } = renderLogin()
    await user.type(screen.getByLabelText('用户名'), 'admin')
    await user.type(screen.getByLabelText('密码'), 'secret-password')
    await user.click(screen.getByRole('button', { name: '登录' }))

    const code = await screen.findByLabelText('双重验证码')
    await user.type(code, '123')
    await user.click(screen.getByRole('button', { name: '登录' }))
    expect(await screen.findByText('请输入 6 位数字验证码')).toBeInTheDocument()
    expect(fetchMock).toHaveBeenCalledTimes(1)

    await user.type(screen.getByLabelText('用户名'), '2')
    expect(screen.queryByLabelText('双重验证码')).not.toBeInTheDocument()
  })
})
