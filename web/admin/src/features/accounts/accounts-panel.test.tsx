import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { TooltipProvider } from '@/components/ui/tooltip'
import { createTestQueryClient, json, stubFetch, wrapperFor } from '@/test/utils'
import { AccountsPanel } from './accounts-panel'

vi.mock('sonner', () => ({ toast: { error: vi.fn(), success: vi.fn() } }))

afterEach(() => {
  vi.unstubAllGlobals()
})

const makeAccount = (id: string, platform: 'netease' | 'tencent' | 'kugou' | 'qishui', nickname: string, note = '') => ({
  id,
  platform,
  nickname,
  note,
  active: true,
  valid: true,
  validatedAt: 1700000000000,
  membership: 'vip' as const,
  fmPriority: false,
  source: 'admin' as const,
  contributor: '',
  validationError: '',
  createdBy: 'root',
  createdAt: 1,
  updatedAt: 1,
})

describe('AccountsPanel', () => {
  it('renders desktop table and filters by platform tabs and search query', async () => {
    stubFetch({
      'GET /admin/api/accounts': () =>
        json(200, [
          makeAccount('1', 'netease', '网易测试号', '主账号'),
          makeAccount('2', 'tencent', 'QQ测试号', '绿钻'),
          makeAccount('3', 'kugou', '酷狗测试号'),
          makeAccount('4', 'qishui', '汽水测试号'),
          makeAccount('5', 'netease', '备用云音乐', '备用'),
        ]),
      'GET /admin/api/accounts/challenges': () => json(200, []),
    })

    render(
      <TooltipProvider>
        <AccountsPanel />
      </TooltipProvider>,
      { wrapper: wrapperFor(createTestQueryClient()) },
    )

    expect(await screen.findByRole('table')).toBeInTheDocument()
    expect(screen.getByText('网易测试号')).toBeInTheDocument()
    expect(screen.getByText('QQ测试号')).toBeInTheDocument()

    const user = userEvent.setup()
    await user.click(screen.getByRole('tab', { name: /QQ 音乐/ }))
    expect(screen.getByText('QQ测试号')).toBeInTheDocument()
    expect(screen.queryByText('网易测试号')).not.toBeInTheDocument()

    await user.click(screen.getByRole('tab', { name: /全部/ }))
    await user.type(screen.getByLabelText('搜索账号'), '备用')
    expect(screen.getByText('备用云音乐')).toBeInTheDocument()
    expect(screen.queryByText('QQ测试号')).not.toBeInTheDocument()

    await user.click(screen.getByRole('button', { name: '清除搜索' }))
    expect(screen.getByText('QQ测试号')).toBeInTheDocument()
  })
})
