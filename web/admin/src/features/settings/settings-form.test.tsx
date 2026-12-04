import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import type { Settings } from '@/lib/api-types'
import { createTestQueryClient, json, stubFetch, wrapperFor } from '@/test/utils'
import { SettingsForm } from './settings-form'

vi.mock('sonner', () => ({ toast: { error: vi.fn(), success: vi.fn() } }))

const INITIAL: Settings = {
  adminPath: 'admin',
  openmusicAuth: true,
  backupEnabled: false,
  qishuiSignerUrl: '',
  loudnessServiceUrl: 'https://loudness.example',
  envOverrides: ['loudnessServiceUrl'],
}

function renderForm() {
  const sent: unknown[] = []
  stubFetch({
    'PATCH /admin/api/settings': init => {
      const body = JSON.parse(String(init?.body)) as Partial<Settings>
      sent.push(body)
      return json(200, { ...INITIAL, ...body })
    },
  })
  render(<SettingsForm initial={INITIAL} />, { wrapper: wrapperFor(createTestQueryClient()) })
  return { sent, user: userEvent.setup() }
}

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('SettingsForm', () => {
  it('sends only the fields that changed', async () => {
    const { sent, user } = renderForm()
    const path = screen.getByLabelText('管理页面路径')
    await user.clear(path)
    await user.type(path, 'panel')
    await user.click(screen.getByRole('switch', { name: '自动备份' }))
    await user.click(screen.getByRole('button', { name: '保存' }))
    await waitFor(() => expect(sent).toEqual([{ adminPath: 'panel', backupEnabled: true }]))
  })

  it('never sends a field fixed by the environment', async () => {
    const { user } = renderForm()
    expect(screen.getByLabelText('响度服务')).toBeDisabled()
    expect(screen.getByRole('button', { name: '保存' })).toBeDisabled()
    await user.click(screen.getByRole('switch', { name: '要求 OpenMusic 签名' }))
    expect(screen.getByRole('button', { name: '保存' })).toBeEnabled()
  })

  it('leaves out a field edited back to its saved value', async () => {
    const { sent, user } = renderForm()
    const signer = screen.getByLabelText('汽水签名服务')
    await user.type(signer, 'https://signer.example')
    await user.clear(signer)
    await user.click(screen.getByRole('switch', { name: '要求 OpenMusic 签名' }))
    await user.click(screen.getByRole('button', { name: '保存' }))
    await waitFor(() => expect(sent).toEqual([{ openmusicAuth: false }]))
  })
})
