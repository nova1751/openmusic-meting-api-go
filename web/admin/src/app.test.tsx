import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { toast } from 'sonner'
import { afterEach, beforeAll, describe, expect, it, vi } from 'vitest'
import { App } from '@/app'
import { json, stubFetch } from '@/test/utils'

const SESSION = { username: 'root', role: 'admin', csrf: 'csrf-1' }
const EMPTY_OVERVIEW = {
  accounts: [],
  challenges: [],
  monitor: { enabled: false, interval: 60 },
  monitorStatus: { checking: false, lastCheckAt: null, checkCount: 0, errorCount: 0 },
  monitorEvents: [],
  tokens: [],
  users: [],
  twoFactor: { enabled: false },
  siteGateway: {
    listening: false,
    listenAddr: '',
    requireSecret: false,
    source: 'none',
    fileConfigured: false,
    publicBase: 'https://music.example',
    clientIPHeaderFromEnv: false,
    defaultClientIPHeader: '',
    config: null,
  },
}
const expired = () => json(401, { error: '请先登录' })

beforeAll(async () => {
  // Warm the lazy Dashboard chunk before Testing Library's 1s findBy timeouts run on slower CI runners.
  await import('@/features/dashboard')
})

afterEach(() => {
  vi.unstubAllGlobals()
  // Sonner keeps toasts in module state, which would leak into the next test.
  toast.dismiss()
})

describe('App', () => {
  it('signs out once with a single toast when bootstrap finds the session expired', async () => {
    stubFetch({
      'GET /admin/api/session': () => json(200, SESSION),
      'GET /admin/api/overview': expired,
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
      'GET /admin/api/overview': () => json(200, EMPTY_OVERVIEW),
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

  it('bootstraps with one overview request and syncs sidebar navigation with hash history', async () => {
    window.location.hash = ''
    const { calls } = stubFetch({
      'GET /admin/api/session': () => json(200, SESSION),
      'GET /admin/api/overview': () => json(200, EMPTY_OVERVIEW),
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

    expect(await screen.findByRole('heading', { name: '仪表盘' })).toBeInTheDocument()
    expect(calls()).toEqual(['GET /admin/api/session', 'GET /admin/api/overview'])

    await user.click(screen.getByRole('button', { name: 'API Token' }))
    expect(await screen.findByRole('heading', { name: 'API Token' })).toBeInTheDocument()
    expect(window.location.hash).toBe('#tokens')
    expect(document.title).toBe('API Token · 音乐账号管理')
    // Tokens panel used the hydrated overview cache without firing an extra request.
    expect(calls()).toHaveLength(2)

    window.location.hash = '#settings'
    window.dispatchEvent(new HashChangeEvent('hashchange'))
    expect(await screen.findByRole('heading', { name: '系统设置' })).toBeInTheDocument()
    expect(document.title).toBe('系统设置 · 音乐账号管理')

    // Single <main> landmark and non-intercepting collapsed sidebar group labels.
    expect(document.querySelectorAll('main')).toHaveLength(1)
    const groupLabels = [...document.querySelectorAll('[data-sidebar="group-label"]')]
    expect(groupLabels.length).toBeGreaterThan(0)
    for (const label of groupLabels) {
      expect(label.className).toContain('group-data-[collapsible=icon]:pointer-events-none')
    }
  })

  it('shows and clears the offline status banner on network transitions', async () => {
    stubFetch({ 'GET /admin/api/session': expired })
    render(<App />)
    expect(await screen.findByRole('button', { name: '登录' })).toBeInTheDocument()
    expect(screen.queryByRole('status')).not.toBeInTheDocument()

    window.dispatchEvent(new Event('offline'))
    expect(await screen.findByRole('status')).toHaveTextContent('当前处于离线状态')

    window.dispatchEvent(new Event('online'))
    await waitFor(() => expect(screen.queryByRole('status')).not.toBeInTheDocument())
  })
})
