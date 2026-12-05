import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import type { TencentChallenge } from '@/lib/api-types'
import { createTestQueryClient, json, stubFetch, wrapperFor } from '@/test/utils'
import { QQVerificationDialog } from './qq-verification-dialog'

vi.mock('sonner', () => ({ toast: { error: vi.fn(), success: vi.fn() } }))

afterEach(() => {
  vi.unstubAllGlobals()
})

const baseChallenge: TencentChallenge = {
  accountId: 'a1',
  nickname: 'QQ 主号',
  note: '',
  songmid: '001abc',
  url: 'https://c.y.qq.com/base/fcgi-bin/u?verify=1',
  expiresAt: Date.now() + 60_000,
}

describe('QQVerificationDialog', () => {
  it('links to a safe QQ verification URL and wires recovery actions', async () => {
    const onClose = vi.fn()
    const onResolved = vi.fn()
    const onRescanQQ = vi.fn()
    const onEditCookie = vi.fn()
    stubFetch({
      'POST /admin/api/accounts/a1/challenge/retry': () => json(200, { passed: true }),
    })

    render(
      <QQVerificationDialog
        challenge={baseChallenge}
        onClose={onClose}
        onResolved={onResolved}
        onRescanQQ={onRescanQQ}
        onEditCookie={onEditCookie}
      />,
      { wrapper: wrapperFor(createTestQueryClient()) },
    )

    const link = screen.getByRole('link', { name: '打开 QQ 验证页' })
    expect(link).toHaveAttribute('href', baseChallenge.url)
    expect(link).toHaveAttribute('target', '_blank')
    expect(link).toHaveAttribute('rel', 'noopener noreferrer')

    const user = userEvent.setup()
    await user.click(screen.getByRole('button', { name: '重新扫码 QQ' }))
    expect(onRescanQQ).toHaveBeenCalledTimes(1)

    await user.click(screen.getByRole('button', { name: '更新 Cookie' }))
    expect(onEditCookie).toHaveBeenCalledTimes(1)

    await user.click(screen.getByRole('button', { name: '重试播放' }))
    expect(onResolved).toHaveBeenCalledTimes(1)
  })

  it('falls back to y.qq.com when the challenge URL is not on c.y.qq.com', () => {
    render(
      <QQVerificationDialog
        challenge={{ ...baseChallenge, url: 'https://evil.example/phish' }}
        onClose={vi.fn()}
        onResolved={vi.fn()}
        onRescanQQ={vi.fn()}
        onEditCookie={vi.fn()}
      />,
      { wrapper: wrapperFor(createTestQueryClient()) },
    )

    expect(screen.getByRole('link', { name: '打开 QQ 验证页' })).toHaveAttribute('href', 'https://y.qq.com/')
  })

  it('keeps the dialog open when playback retry still requires verification', async () => {
    const onResolved = vi.fn()
    stubFetch({
      'POST /admin/api/accounts/a1/challenge/retry': () => json(200, { passed: false }),
    })

    render(
      <QQVerificationDialog
        challenge={baseChallenge}
        onClose={vi.fn()}
        onResolved={onResolved}
        onRescanQQ={vi.fn()}
        onEditCookie={vi.fn()}
      />,
      { wrapper: wrapperFor(createTestQueryClient()) },
    )

    const user = userEvent.setup()
    await user.click(screen.getByRole('button', { name: '重试播放' }))
    expect(onResolved).not.toHaveBeenCalled()
  })
})
