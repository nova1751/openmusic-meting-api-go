import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { api, ApiError, isSessionExpired, NETWORK_ERROR, setCsrfToken, setUnauthorizedHandler } from '@/lib/api'
import { shouldRetry } from '@/lib/query-client'

const fetchMock = vi.fn<typeof fetch>()

function respond(status: number, body?: unknown) {
  fetchMock.mockResolvedValueOnce(new Response(body === undefined ? null : JSON.stringify(body), {
    status,
    headers: body === undefined ? {} : { 'Content-Type': 'application/json' },
  }))
}

beforeEach(() => {
  vi.stubGlobal('fetch', fetchMock)
  setCsrfToken('csrf-1')
})

afterEach(() => {
  fetchMock.mockReset()
  vi.unstubAllGlobals()
  setCsrfToken('')
  setUnauthorizedHandler(undefined)
})

describe('api client', () => {
  it('sends JSON with the CSRF token on writes', async () => {
    respond(200, { id: 't1' })
    await expect(api.post('/tokens', { name: 'blog' })).resolves.toEqual({ id: 't1' })
    const [url, init] = fetchMock.mock.calls[0]
    expect(url).toBe('/admin/api/tokens')
    expect(init?.method).toBe('POST')
    expect(init?.body).toBe('{"name":"blog"}')
    expect(init?.headers).toMatchObject({ 'X-CSRF-Token': 'csrf-1', 'Content-Type': 'application/json' })
  })

  it('sends no CSRF token or body on reads', async () => {
    respond(200, [])
    await api.get('/accounts')
    const init = fetchMock.mock.calls[0][1]
    expect(init?.headers).toEqual({})
    expect(init?.body).toBeUndefined()
  })

  it('resolves 204 responses without parsing a body', async () => {
    respond(204)
    await expect(api.delete('/tokens/t1')).resolves.toBeUndefined()
    expect(fetchMock.mock.calls[0][1]?.headers).toEqual({ 'X-CSRF-Token': 'csrf-1' })
  })

  it('throws the ErrorResponse message with the status', async () => {
    respond(400, { error: 'Token 名称无效' })
    const error = await api.patch('/tokens/t1', { name: '' }).catch((cause: unknown) => cause)
    expect(error).toBeInstanceOf(ApiError)
    expect(error).toMatchObject({ message: 'Token 名称无效', status: 400 })
  })

  it('falls back to the status when the error body is not JSON', async () => {
    fetchMock.mockResolvedValueOnce(new Response('Method Not Allowed', { status: 405 }))
    await expect(api.get('/session')).rejects.toThrow('请求失败（HTTP 405）')
  })

  it('maps proxy 429 and 503 HTML errors to clear messages', async () => {
    fetchMock.mockResolvedValueOnce(new Response('<html>429</html>', { status: 429 }))
    await expect(api.get('/overview')).rejects.toThrow('请求过于频繁，请稍后再试')
    fetchMock.mockResolvedValueOnce(new Response('<html>503</html>', { status: 503 }))
    await expect(api.get('/overview')).rejects.toThrow('服务暂时不可用，请稍后再试')
  })

  it('propagates caller AbortSignal cancellation and wraps request timeouts', async () => {
    const controller = new AbortController()
    controller.abort(new DOMException('cancelled', 'AbortError'))
    await expect(api.get('/overview', { signal: controller.signal })).rejects.toMatchObject({ name: 'AbortError' })

    fetchMock.mockImplementationOnce(
      (_url, init) =>
        new Promise((_resolve, reject) => {
          init?.signal?.addEventListener('abort', () => reject(new DOMException('timed out', 'AbortError')))
        }),
    )
    const error = await api.get('/overview', { timeoutMs: 15 }).catch((cause: unknown) => cause)
    expect(error).toBeInstanceOf(ApiError)
    expect(error).toMatchObject({ status: NETWORK_ERROR, message: '请求超时，请检查网络连接后重试' })
  })

  it('reports a 401 as a lost session', async () => {
    const handler = vi.fn()
    setUnauthorizedHandler(handler)
    respond(401, { error: '请先登录' })
    await expect(api.get('/accounts')).rejects.toThrow('请先登录')
    expect(handler).toHaveBeenCalledOnce()
  })

  it('does not treat a failed login as a lost session', async () => {
    const handler = vi.fn()
    setUnauthorizedHandler(handler)
    respond(401, { error: '登录失败或账号暂时锁定' })
    await expect(api.post('/session', { username: 'a', password: 'b' })).rejects.toThrow('登录失败')
    expect(handler).not.toHaveBeenCalled()
  })
})

describe('api client failures without a usable response', () => {
  it('wraps network failures in an ApiError', async () => {
    fetchMock.mockRejectedValueOnce(new TypeError('Failed to fetch'))
    const error = await api.get('/accounts').catch((cause: unknown) => cause)
    expect(error).toBeInstanceOf(ApiError)
    expect(error).toMatchObject({ status: NETWORK_ERROR, message: '网络连接失败，请检查网络后重试' })
  })

  it('wraps a successful non-JSON response in an ApiError', async () => {
    fetchMock.mockResolvedValueOnce(new Response('<html>sign in</html>', { status: 200 }))
    const error = await api.get('/accounts').catch((cause: unknown) => cause)
    expect(error).toBeInstanceOf(ApiError)
    expect(error).toMatchObject({ status: 200, message: expect.stringContaining('无法识别的响应') })
  })

  it('resolves 202 Accepted with an empty body', async () => {
    respond(202)
    await expect(api.post('/monitor/check')).resolves.toBeUndefined()
  })

  it('marks only session-ending 401s as expired', async () => {
    respond(401, { error: '请先登录' })
    expect(isSessionExpired(await api.get('/accounts').catch((cause: unknown) => cause))).toBe(true)
    respond(401, { error: '登录失败' })
    expect(isSessionExpired(await api.post('/session', {}).catch((cause: unknown) => cause))).toBe(false)
    respond(403, { error: '无权限' })
    expect(isSessionExpired(await api.get('/users').catch((cause: unknown) => cause))).toBe(false)
  })
})

describe('query retry policy', () => {
  it('retries network and server errors but not client errors', () => {
    expect(shouldRetry(new ApiError('offline', NETWORK_ERROR))).toBe(true)
    expect(shouldRetry(new ApiError('boom', 502))).toBe(true)
    expect(shouldRetry(new ApiError('nope', 404))).toBe(false)
    expect(shouldRetry(new Error('unknown'))).toBe(true)
  })
})
