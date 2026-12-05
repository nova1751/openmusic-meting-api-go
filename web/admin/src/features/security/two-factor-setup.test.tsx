import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { toast } from 'sonner'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { createTestQueryClient, json, stubFetch, wrapperFor } from '@/test/utils'
import { TwoFactorSetup } from './two-factor-setup'

vi.mock('sonner', () => ({ toast: { error: vi.fn(), success: vi.fn() } }))

function renderSetup(enable: (init: RequestInit | undefined) => Response) {
  const { calls } = stubFetch({
    'POST /admin/api/profile/2fa/setup': () => json(200, { secret: 'SECRET' }),
    'POST /admin/api/profile/2fa/enable': enable,
  })
  render(<TwoFactorSetup />, { wrapper: wrapperFor(createTestQueryClient()) })
  return { calls, user: userEvent.setup() }
}

async function submitEnable(user: ReturnType<typeof userEvent.setup>, password = 'current-password') {
  const passwordInput = screen.getByLabelText('当前密码')
  await user.clear(passwordInput)
  if (password) await user.type(passwordInput, password)
  const codeInput = screen.getByLabelText('验证码')
  await user.clear(codeInput)
  await user.type(codeInput, '123456')
  await user.click(screen.getByRole('button', { name: '启用' }))
}

afterEach(() => {
  vi.unstubAllGlobals()
  vi.mocked(toast.error).mockClear()
})

describe('TwoFactorSetup', () => {
  it('requires current password before enabling 2FA', async () => {
    const { calls, user } = renderSetup(() => json(204))
    await user.click(screen.getByRole('button', { name: '设置双重验证' }))
    expect(await screen.findByText('SECRET')).toBeInTheDocument()

    await submitEnable(user, '')
    expect(await screen.findByText('请输入当前密码')).toBeInTheDocument()
    expect(calls()).not.toContain('POST /admin/api/profile/2fa/enable')
  })

  it('asks for a new secret after the server discards one for too many wrong codes', async () => {
    const { user } = renderSetup(() => json(400, { error: '验证码错误，请重试' }))
    await user.click(screen.getByRole('button', { name: '设置双重验证' }))
    expect(await screen.findByText('SECRET')).toBeInTheDocument()

    for (let attempt = 1; attempt < 5; attempt++) {
      await submitEnable(user)
      await vi.waitFor(() => expect(toast.error).toHaveBeenCalledTimes(attempt))
    }
    await submitEnable(user)
    expect(await screen.findByRole('alert')).toHaveTextContent('验证码错误次数过多')
    expect(screen.queryByText('SECRET')).not.toBeInTheDocument()
    expect(toast.error).toHaveBeenCalledTimes(4)

    await user.click(screen.getByRole('button', { name: '重新生成密钥' }))
    expect(await screen.findByText('SECRET')).toBeInTheDocument()
    expect(screen.queryByRole('alert')).not.toBeInTheDocument()
  })

  it('recovers when the server reports the secret is gone', async () => {
    const { user } = renderSetup(() => json(400, { error: '请先生成双重验证密钥' }))
    await user.click(screen.getByRole('button', { name: '设置双重验证' }))
    await screen.findByText('SECRET')
    await submitEnable(user)
    expect(await screen.findByRole('alert')).toHaveTextContent('密钥已失效')
    expect(toast.error).not.toHaveBeenCalled()
  })

  it('regenerates the secret on request', async () => {
    const { calls, user } = renderSetup(() => json(204))
    await user.click(screen.getByRole('button', { name: '设置双重验证' }))
    await screen.findByText('SECRET')
    await user.click(screen.getByRole('button', { name: '重新生成' }))
    await vi.waitFor(() => expect(calls().filter(call => call.endsWith('/2fa/setup'))).toHaveLength(2))
  })
})
