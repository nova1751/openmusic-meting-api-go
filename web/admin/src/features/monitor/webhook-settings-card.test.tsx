import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { createTestQueryClient, json, stubFetch, wrapperFor } from '@/test/utils'
import { WebhookSettingsCard } from './webhook-settings-card'

vi.mock('sonner', () => ({ toast: { error: vi.fn(), success: vi.fn() } }))

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('WebhookSettingsCard', () => {
  it('only tests saved settings', async () => {
    stubFetch({
      'GET /admin/api/webhook': () => json(200, {
        enabled: true, url: 'https://hooks.example', contentType: 'application/json', headers: {}, bodyTemplate: '',
      }),
    })
    render(<WebhookSettingsCard />, { wrapper: wrapperFor(createTestQueryClient()) })
    const user = userEvent.setup()
    const test = await screen.findByRole('button', { name: '发送测试通知' })
    expect(test).toBeEnabled()

    await user.type(screen.getByLabelText('Webhook 地址'), '/other')
    expect(test).toBeDisabled()
    expect(test).toHaveAccessibleDescription('测试使用已保存的设置，请先保存修改。')
  })

  it('keeps JSON valid when inserting template variables and disables test when URL is empty', async () => {
    stubFetch({
      'GET /admin/api/webhook': () => json(200, {
        enabled: false, url: '', contentType: 'application/json', headers: {}, bodyTemplate: '',
      }),
    })
    render(<WebhookSettingsCard />, { wrapper: wrapperFor(createTestQueryClient()) })
    const user = userEvent.setup()
    const test = await screen.findByRole('button', { name: '发送测试通知' })
    expect(test).toBeDisabled()

    await user.click(screen.getByRole('button', { name: '飞书' }))
    await user.click(screen.getByRole('button', { name: '{{priority}}' }))
    const template = screen.getByLabelText('消息模板 JSON') as HTMLTextAreaElement
    expect(() => JSON.parse(template.value)).not.toThrow()
    expect(template.value).toContain('{{priority}}')
  })
})
