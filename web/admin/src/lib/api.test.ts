import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { api, ApiError, setCsrfToken, setUnauthorizedHandler } from '@/lib/api'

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
