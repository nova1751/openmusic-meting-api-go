import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { toast } from 'sonner'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { App } from '@/app'
import { json, stubFetch } from '@/test/utils'

const SESSION = { username: 'root', role: 'admin', csrf: 'csrf-1' }
const expired = () => json(401, { error: '请先登录' })

afterEach(() => {
  vi.unstubAllGlobals()
  // Sonner keeps toasts in module state, which would leak into the next test.
  toast.dismiss()
})

describe('App', () => {
  it('signs out once with a single toast when several requests find the session expired', async () => {
    stubFetch({
      'GET /admin/api/session': () => json(200, SESSION),
      'GET /admin/api/accounts': expired,
      'GET /admin/api/accounts/challenges': expired,
      'GET /admin/api/monitor/status': expired,
      'GET /admin/api/monitor': expired,
      'GET /admin/api/monitor/events': expired,
      'GET /admin/api/tokens': expired,
      'GET /admin/api/users': expired,
      'GET /admin/api/profile/2fa': expired,
    })
    render(<App />)
    expect(await screen.findByRole('button', { name: '登录' })).toBeInTheDocument()
    await waitFor(() => expect(screen.getAllByText('登录已过期，请重新登录')).toHaveLength(1))
    expect(screen.queryByText('请先登录')).not.toBeInTheDocument()
  })

  it('logs out with one message when the session had already expired', async () => {
    let signedIn = true
    stubFetch({
      'GET /admin/api/session': () => (signedIn ? json(200, SESSION) : expired()),
      'GET /admin/api/accounts': () => json(200, []),
      'GET /admin/api/accounts/challenges': () => json(200, []),
      'GET /admin/api/monitor/status': () => json(200, { checking: false, lastCheckAt: null, checkCount: 0, errorCount: 0 }),
      'GET /admin/api/monitor': () => json(200, { enabled: false, interval: 60 }),
      'GET /admin/api/monitor/events': () => json(200, []),
      'GET /admin/api/tokens': () => json(200, []),
      'GET /admin/api/users': () => json(200, []),
      'GET /admin/api/profile/2fa': () => json(200, { enabled: false }),
      'DELETE /admin/api/session': () => {
        signedIn = false
        return expired()
      },
    })
    render(<App />)
    const user = userEvent.setup()
    await user.click(await screen.findByRole('button', { name: 'root' }))
    await user.click(await screen.findByRole('menuitem', { name: '退出登录' }))
    expect(await screen.findByRole('button', { name: '登录' })).toBeInTheDocument()
    expect(await screen.findByText('已退出登录')).toBeInTheDocument()
    expect(screen.queryByText('登录已过期，请重新登录')).not.toBeInTheDocument()
  })

  it('syncs sidebar navigation with browser hash history and document title', async () => {
    window.location.hash = ''
    stubFetch({
      'GET /admin/api/session': () => json(200, SESSION),
      'GET /admin/api/accounts': () => json(200, []),
      'GET /admin/api/accounts/challenges': () => json(200, []),
      'GET /admin/api/monitor/status': () => json(200, { checking: false, lastCheckAt: null, checkCount: 0, errorCount: 0 }),
      'GET /admin/api/monitor': () => json(200, { enabled: false, interval: 60 }),
      'GET /admin/api/monitor/events': () => json(200, []),
      'GET /admin/api/tokens': () => json(200, []),
      'GET /admin/api/users': () => json(200, []),
      'GET /admin/api/profile/2fa': () => json(200, { enabled: false }),
      'GET /admin/api/settings': () =>
        json(200, {
          adminPath: 'admin',
          openmusicAuth: true,
          backupEnabled: true,
          qishuiSignerUrl: '',
          loudnessServiceUrl: '',
          envOverrides: [],
        }),
      'GET /admin/api/backups': () => json(200, { count: 0, maxKept: 7, latestAt: null, keyInDir: false }),
    })
    render(<App />)
    const user = userEvent.setup()

    await user.click(await screen.findByRole('button', { name: 'API Token' }))
    expect(await screen.findByRole('heading', { name: 'API Token' })).toBeInTheDocument()
    expect(window.location.hash).toBe('#tokens')
    expect(document.title).toBe('API Token · 音乐账号管理')

    window.location.hash = '#settings'
    window.dispatchEvent(new HashChangeEvent('hashchange'))
    expect(await screen.findByRole('heading', { name: '系统设置' })).toBeInTheDocument()
    expect(document.title).toBe('系统设置 · 音乐账号管理')
  })
})
