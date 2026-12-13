import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { ConfirmProvider } from '@/components/confirm-dialog'
import type { SiteGatewayState, UpdateSiteGatewayRequest } from '@/lib/api-types'
import { createTestQueryClient, json, stubFetch, wrapperFor } from '@/test/utils'
import { SiteGatewayPanel } from './site-gateway-panel'

vi.mock('sonner', () => ({ toast: { error: vi.fn(), success: vi.fn() } }))

const FILE_STATE: SiteGatewayState = {
  listening: true,
  listenAddr: '127.0.0.1:3358',
  requireSecret: true,
  source: 'file',
  fileConfigured: true,
  publicBase: 'https://music.example.com',
  clientIPHeaderFromEnv: true,
  defaultClientIPHeader: 'X-Real-Ip',
  config: {
    publicBase: 'https://music.example.com',
    origins: ['https://blog.example.com'],
    collections: [{ server: 'netease', type: 'playlist', id: '111', quality: 'standard' }],
    defaultQuality: 'standard',
    maxQuality: '',
    allowJSONLyrics: false,
    clientIPHeader: 'Cf-Connecting-Ip',
    rateLimit: { requestsPerMinute: 180, burst: 45, disabled: false },
    fm: { enabled: false, servers: [], refreshMinutes: 15, quality: '' },
  },
}

function renderPanel(initial: SiteGatewayState = FILE_STATE) {
  const puts: UpdateSiteGatewayRequest[] = []
  let deleted = false
  let current = initial

  stubFetch({
    'GET /admin/api/site-gateway': () => json(200, current),
    'PUT /admin/api/site-gateway': init => {
      const body = JSON.parse(String(init?.body)) as UpdateSiteGatewayRequest
      puts.push(body)
      current = {
        ...current,
        source: 'database',
        config: {
          publicBase: current.publicBase,
          origins: body.origins,
          collections: body.collections,
          defaultQuality: body.defaultQuality,
          maxQuality: body.maxQuality,
          allowJSONLyrics: body.allowJSONLyrics,
          clientIPHeader: current.clientIPHeaderFromEnv ? 'Cf-Connecting-Ip' : body.clientIPHeader,
          rateLimit: body.rateLimit,
          fm: body.fm,
        },
      }
      return json(200, current)
    },
    'DELETE /admin/api/site-gateway': () => {
      deleted = true
      current = FILE_STATE
      return json(200, current)
    },
    'POST /admin/api/site-gateway/test': () =>
      json(200, { ok: true, trackCount: 24, sampleTitle: '晴天 - 周杰伦', latencyMs: 88 }),
  })

  const Wrapper = wrapperFor(createTestQueryClient())
  render(
    <Wrapper>
      <ConfirmProvider>
        <SiteGatewayPanel />
      </ConfirmProvider>
    </Wrapper>,
  )
  return { puts, wasDeleted: () => deleted, user: userEvent.setup() }
}

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('SiteGatewayPanel', () => {
  it('renders live file-backed status and saves updated collections and origins', async () => {
    const { puts, user } = renderPanel()

    expect(await screen.findByText('运行中')).toBeInTheDocument()
    expect(screen.getByText('边缘密钥模式（Worker）')).toBeInTheDocument()
    expect(screen.getByLabelText('反代真实 IP 请求头')).toBeDisabled()

    await user.click(screen.getByRole('button', { name: /添加条目/ }))
    const idInputs = screen.getAllByLabelText('歌单 / 专辑 / 单曲 ID')
    expect(idInputs).toHaveLength(2)
    await user.type(idInputs[1], '222')

    const origins = screen.getByLabelText('允许访问的来源域名（Origins）')
    await user.type(origins, '\nhttps://www.example.com')

    await user.click(screen.getByRole('button', { name: '保存并热生效' }))

    await waitFor(() => expect(puts).toHaveLength(1))
    expect(puts[0]).toEqual({
      origins: ['https://blog.example.com', 'https://www.example.com'],
      defaultQuality: 'standard',
      maxQuality: '',
      allowJSONLyrics: false,
      clientIPHeader: '',
      rateLimit: { disabled: false, requestsPerMinute: 180, burst: 45 },
      fm: { enabled: false, servers: [], refreshMinutes: 15, quality: '' },
      collections: [
        { server: 'netease', type: 'playlist', id: '111', quality: 'standard' },
        { server: 'netease', type: 'playlist', id: '222' },
      ],
    })
  })

  it('rejects insecure HTTP origins before calling the API', async () => {
    const { puts, user } = renderPanel()
    const origins = await screen.findByLabelText('允许访问的来源域名（Origins）')
    await user.clear(origins)
    await user.type(origins, 'http://insecure.example.com')
    await user.click(screen.getByRole('button', { name: '保存并热生效' }))

    expect(await screen.findByText(/必须是完整 HTTPS Origin/)).toBeInTheDocument()
    expect(puts).toHaveLength(0)
  })

  it('enables shared public FM pool and saves selected platform and refresh interval', async () => {
    const { puts, user } = renderPanel()
    await user.click(await screen.findByRole('switch', { name: '启用公开共享 FM 池' }))
    await user.click(screen.getByRole('switch', { name: '开放网易云音乐 FM' }))
    const refresh = screen.getByLabelText('共享池刷新间隔（分钟）')
    await user.clear(refresh)
    await user.type(refresh, '20')
    await user.click(screen.getByRole('button', { name: '保存并热生效' }))

    await waitFor(() => expect(puts).toHaveLength(1))
    expect(puts[0].fm).toEqual({
      enabled: true,
      servers: ['netease'],
      refreshMinutes: 20,
      quality: '',
    })
  })

  it('extracts platform, type, and id from pasted share links and probes connectivity live', async () => {
    const { puts, user } = renderPanel()
    const firstId = await screen.findByLabelText('歌单 / 专辑 / 单曲 ID')
    await user.clear(firstId)
    await user.click(firstId)
    await user.paste('https://music.163.com/#/song?id=452804393')

    expect(firstId).toHaveValue('452804393')

    await user.click(screen.getByRole('button', { name: '探测第 1 项连通性' }))
    expect(await screen.findByText(/连通正常 · 24 首（示例：晴天 - 周杰伦） · 88 ms/)).toBeInTheDocument()

    await user.click(screen.getByRole('button', { name: '保存并热生效' }))
    await waitFor(() => expect(puts).toHaveLength(1))
    expect(puts[0].collections[0]).toEqual({ server: 'netease', type: 'song', id: '452804393', quality: 'standard' })
  })

  it('resets database override back to file configuration after confirmation', async () => {
    const dbState: SiteGatewayState = { ...FILE_STATE, source: 'database' }
    const { wasDeleted, user } = renderPanel(dbState)

    await user.click(await screen.findByRole('button', { name: '恢复文件配置' }))
    await user.click(await screen.findByRole('button', { name: '恢复文件配置', hidden: false }))

    await waitFor(() => expect(wasDeleted()).toBe(true))
  })
})
