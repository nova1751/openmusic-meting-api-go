import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { createTestQueryClient, json, stubFetch, wrapperFor } from '@/test/utils'
import { OverviewPanel } from './overview-panel'

vi.mock('sonner', () => ({ toast: { error: vi.fn(), success: vi.fn() } }))

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('OverviewPanel', () => {
  it('shows KPI summaries, actionable alerts, and navigates to sections', async () => {
    const onNavigate = vi.fn()
    stubFetch({
      'GET /admin/api/accounts': () =>
        json(200, [
          {
            id: 'a1',
            platform: 'netease',
            nickname: 'demo',
            note: '',
            active: true,
            valid: true,
            validatedAt: 1700000000000,
            membership: 'vip',
            fmPriority: false,
            source: 'admin',
            createdAt: 1,
            updatedAt: 1,
          },
        ]),
      'GET /admin/api/accounts/challenges': () =>
        json(200, [{ accountId: 'a2', nickname: 'qq', note: '', songmid: 'm1', url: 'https://c.y.qq.com/verify', expiresAt: 2 }]),
      'GET /admin/api/monitor': () => json(200, { enabled: true, interval: 30 }),
      'GET /admin/api/monitor/status': () =>
        json(200, { checking: false, lastCheckAt: 1700000000000, checkCount: 4, errorCount: 0 }),
      'GET /admin/api/monitor/events': () => json(200, []),
      'GET /admin/api/tokens': () => json(200, [{ id: 't1', name: 'site', createdAt: 1, createdBy: 'root', lastUsedAt: null, usageCount: 0 }]),
      'GET /admin/api/users': () =>
        json(200, [{ username: 'root', role: 'admin', twoFactorEnabled: false, createdAt: 1, createdBy: 'system', lastLoginAt: null }]),
      'GET /admin/api/profile/2fa': () => json(200, { enabled: false }),
      'GET /admin/api/site-gateway': () =>
        json(200, {
          listening: true,
          listenAddr: '127.0.0.1:3358',
          requireSecret: true,
          source: 'file',
          fileConfigured: true,
          publicBase: 'https://music.example',
          clientIPHeaderFromEnv: false,
          defaultClientIPHeader: 'X-Real-Ip',
          config: {
            publicBase: 'https://music.example',
            origins: ['https://blog.example'],
            collections: [{ server: 'netease', type: 'playlist', id: '1' }],
            defaultQuality: 'standard',
            maxQuality: '',
            allowJSONLyrics: false,
            clientIPHeader: 'X-Real-Ip',
            rateLimit: { requestsPerMinute: 180, burst: 45, disabled: false },
            fm: { enabled: false, servers: [], refreshMinutes: 15, quality: '' },
          },
        }),
    })

    render(<OverviewPanel onNavigate={onNavigate} />, { wrapper: wrapperFor(createTestQueryClient()) })
    expect(await screen.findByText('有 1 个 QQ 音乐账号等待交互验证')).toBeInTheDocument()
    expect(screen.getByText('建议开启双重验证（2FA）')).toBeInTheDocument()
    expect(screen.getByText('1 / 1')).toBeInTheDocument()
    expect(screen.getByText('1 个 Token')).toBeInTheDocument()

    const user = userEvent.setup()
    await user.click(screen.getByRole('button', { name: '前往处理' }))
    expect(onNavigate).toHaveBeenCalledWith('accounts')
  })
})
