import { act, fireEvent, render, screen } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { createTestQueryClient, json, stubFetch, wrapperFor } from '@/test/utils'
import { QQVerificationDialog } from './qq-verification-dialog'
import { FRAME_RETRY_DELAY, MAX_FRAME_ERRORS } from './use-challenge-frame'

beforeEach(() => {
  vi.useFakeTimers()
})

afterEach(() => {
  vi.useRealTimers()
  vi.unstubAllGlobals()
})

describe('QQVerificationDialog', () => {
  it('shows a closed window after repeated frame failures and can reconnect', async () => {
    stubFetch({ 'GET /admin/api/session': () => json(200, {}) })
    render(<QQVerificationDialog accountId="a1" onClose={vi.fn()} onResolved={vi.fn()} />,
      { wrapper: wrapperFor(createTestQueryClient()) })

    for (let failure = 1; failure <= MAX_FRAME_ERRORS; failure++) {
      fireEvent.error(screen.getByAltText('QQ 音乐验证窗口'))
      await act(() => vi.advanceTimersByTimeAsync(FRAME_RETRY_DELAY * 2 ** (failure - 1)))
    }
    expect(screen.getByText('验证窗口已关闭')).toBeInTheDocument()
    expect(screen.queryByAltText('QQ 音乐验证窗口')).not.toBeInTheDocument()

    fireEvent.click(screen.getByRole('button', { name: '重新连接' }))
    await act(() => vi.advanceTimersByTimeAsync(0))
    expect(screen.getByAltText('QQ 音乐验证窗口')).toBeInTheDocument()
  })
})
