import type { ErrorResponse } from '@/lib/api-types'

/** Status of an ApiError raised before any HTTP response arrived. */
export const NETWORK_ERROR = 0

export class ApiError extends Error {
  readonly status: number
  /**
   * Set when the error ended the session (a 401 outside login). The app has
   * already signed out and told the user, so callers should stay quiet.
   */
  readonly sessionExpired: boolean

  constructor(message: string, status: number, sessionExpired = false) {
    super(message)
    this.name = 'ApiError'
    this.status = status
    this.sessionExpired = sessionExpired
  }
}

/** True for errors the app has already reported as an expired session. */
export const isSessionExpired = (error: unknown) => error instanceof ApiError && error.sessionExpired

type Method = 'GET' | 'POST' | 'PUT' | 'PATCH' | 'DELETE'

export const API_ROOT = '/admin/api'
const LOGIN = `${API_ROOT}/session`
const DEFAULT_TIMEOUT_MS = 20_000
/** Timeout for endpoints that wait on slow upstream music providers (Go handlers allow 25s–40s). */
export const LONG_TIMEOUT_MS = 45_000

export interface RequestOptions {
  signal?: AbortSignal
  timeoutMs?: number
}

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
    // Not JSON, e.g. a 405 from the router or a proxy error page.
  }
  if (response.status === 429) return '请求过于频繁，请稍后再试'
  if (response.status === 502 || response.status === 503 || response.status === 504) {
    return '服务暂时不可用，请稍后再试'
  }
  return `请求失败（HTTP ${response.status}）`
}

/** Parses a success body; 204, 202 and other empty bodies resolve to undefined. */
async function bodyFrom<T>(response: Response): Promise<T> {
  const text = await response.text()
  if (!text) return undefined as T
  try {
    return JSON.parse(text) as T
  } catch {
    // A 200 HTML page usually means a proxy or single sign-on page answered instead.
    throw new ApiError('服务器返回了无法识别的响应，请刷新页面后重试', response.status)
  }
}

async function request<T>(method: Method, path: string, body?: unknown, options?: RequestOptions): Promise<T> {
  const callerSignal = options?.signal
  if (callerSignal?.aborted) {
    throw callerSignal.reason instanceof Error ? callerSignal.reason : new DOMException('Aborted', 'AbortError')
  }
  const url = `${API_ROOT}${path}`
  const headers: Record<string, string> = {}
  const controller = new AbortController()
  let timedOut = false
  const timeoutMs = options?.timeoutMs ?? DEFAULT_TIMEOUT_MS
  const timer = timeoutMs > 0
    ? setTimeout(() => {
        timedOut = true
        controller.abort()
      }, timeoutMs)
    : undefined
  const onAbort = () => controller.abort(callerSignal?.reason)
  callerSignal?.addEventListener('abort', onAbort, { once: true })

  const init: RequestInit = { method, credentials: 'same-origin', headers, signal: controller.signal }
  if (method !== 'GET') {
    if (csrfToken) headers['X-CSRF-Token'] = csrfToken
    if (body !== undefined) {
      headers['Content-Type'] = 'application/json'
      init.body = JSON.stringify(body)
    }
  }
  let response: Response
  try {
    response = await fetch(url, init)
  } catch (cause) {
    if (callerSignal?.aborted) throw cause
    if (timedOut) {
      throw new ApiError('请求超时，请检查网络连接后重试', NETWORK_ERROR)
    }
    // fetch rejects only when no response arrived: offline, DNS, TLS or CORS failures.
    throw new ApiError('网络连接失败，请检查网络后重试', NETWORK_ERROR)
  } finally {
    if (timer !== undefined) clearTimeout(timer)
    callerSignal?.removeEventListener('abort', onAbort)
  }
  if (!response.ok) {
    const expired = response.status === 401 && !(method === 'POST' && url === LOGIN)
    const message = await errorFrom(response)
    if (expired) unauthorizedHandler?.()
    throw new ApiError(message, response.status, expired)
  }
  return bodyFrom<T>(response)
}

/** Typed client for the native admin API; paths are relative to /admin/api. */
export const api = {
  get: <T>(path: string, options?: RequestOptions) => request<T>('GET', path, undefined, options),
  post: <T = void>(path: string, body?: unknown, options?: RequestOptions) => request<T>('POST', path, body, options),
  put: <T = void>(path: string, body?: unknown, options?: RequestOptions) => request<T>('PUT', path, body, options),
  patch: <T>(path: string, body: unknown, options?: RequestOptions) => request<T>('PATCH', path, body, options),
  delete: <T = void>(path: string, options?: RequestOptions) => request<T>('DELETE', path, undefined, options),
}

/** Encodes a server-supplied identifier as one path segment. */
export const segment = (value: string) => encodeURIComponent(value)

let imageSequence = 0

/** URL of an image endpoint, unique per call so each one fetches a fresh frame. */
export const imageUrl = (path: string) => `${API_ROOT}${path}?t=${Date.now()}.${++imageSequence}`
