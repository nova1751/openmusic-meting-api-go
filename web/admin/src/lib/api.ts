import type { ErrorResponse } from '@/lib/api-types'

export class ApiError extends Error {
  readonly status: number

  constructor(message: string, status: number) {
    super(message)
    this.name = 'ApiError'
    this.status = status
  }
}

type Method = 'GET' | 'POST' | 'PUT' | 'PATCH' | 'DELETE'

export const API_ROOT = '/admin/api'
const LOGIN = `${API_ROOT}/session`

let csrfToken = ''
let unauthorizedHandler: (() => void) | undefined

export function setCsrfToken(token: string) {
  csrfToken = token
}

/** Called after any 401 other than a failed login: the session is gone. */
export function setUnauthorizedHandler(handler: (() => void) | undefined) {
  unauthorizedHandler = handler
}

async function errorFrom(response: Response) {
  try {
    const body = (await response.json()) as Partial<ErrorResponse>
    if (body.error) return body.error
  } catch {
    // Not JSON, e.g. a 405 from the router.
  }
  return `请求失败（HTTP ${response.status}）`
}

async function request<T>(method: Method, path: string, body?: unknown): Promise<T> {
  const url = `${API_ROOT}${path}`
  const headers: Record<string, string> = {}
  const init: RequestInit = { method, credentials: 'same-origin', headers }
  if (method !== 'GET') {
    if (csrfToken) headers['X-CSRF-Token'] = csrfToken
    if (body !== undefined) {
      headers['Content-Type'] = 'application/json'
      init.body = JSON.stringify(body)
    }
  }
  const response = await fetch(url, init)
  if (!response.ok) {
    if (response.status === 401 && !(method === 'POST' && url === LOGIN)) unauthorizedHandler?.()
    throw new ApiError(await errorFrom(response), response.status)
  }
  if (response.status === 204) return undefined as T
  return (await response.json()) as T
}

/** Typed client for the native admin API; paths are relative to /admin/api. */
export const api = {
  get: <T>(path: string) => request<T>('GET', path),
  post: <T = void>(path: string, body?: unknown) => request<T>('POST', path, body),
  put: <T = void>(path: string, body?: unknown) => request<T>('PUT', path, body),
  patch: <T>(path: string, body: unknown) => request<T>('PATCH', path, body),
  delete: (path: string) => request<void>('DELETE', path),
}

/** Encodes a server-supplied identifier as one path segment. */
export const segment = (value: string) => encodeURIComponent(value)

/** URL of an image endpoint, cache-busted so each render fetches a fresh frame. */
export const imageUrl = (path: string) => `${API_ROOT}${path}?t=${Date.now()}`
