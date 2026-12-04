import { useQueryClient } from '@tanstack/react-query'
import { useCallback, useEffect, useRef, useState } from 'react'
import { toast } from 'sonner'
import { api, ApiError, imageUrl } from '@/lib/api'
import type { CreateQRRequest, Platform, QRPollResponse, QRStatus } from '@/lib/api-types'
import { keys } from '@/lib/queries'
import { errorMessage } from '@/lib/utils'

export const POLL_INTERVAL = 2500
const KEEP_POLLING: QRStatus[] = ['waiting', 'scanned']

export interface QRLoginState {
  status?: QRStatus
  failure: string
  image: string
  /** Set while Qishui asks for its second verification in the sandbox page. */
  verifyKey: string
}

const IDLE: QRLoginState = { failure: '', image: '', verifyKey: '' }

/**
 * Tells the server to drop an abandoned QR login, which may hold a browser.
 * Fire and forget: the user is leaving, so failures are logged, not shown.
 */
function cancelOnServer() {
  api.delete('/qr').catch((cause: unknown) => {
    // 401: the app already signed out; 404: an older server without the route.
    if (cause instanceof ApiError && (cause.status === 401 || cause.status === 404)) return
    console.warn('cancelling the QR login failed', cause)
  })
}

/**
 * Creates a QR code on the server and polls its status until it settles.
 * Each start or reset invalidates the previous code's in-flight requests, and
 * a login that is abandoned before it completes is cancelled on the server.
 * The returned functions are stable across renders.
 */
export function useQRLogin() {
  const queryClient = useQueryClient()
  const [state, setState] = useState<QRLoginState>(IDLE)
  const [starting, setStarting] = useState(false)
  // Non-zero while polling; a new value restarts the polling loop.
  const [polling, setPolling] = useState(0)
  const generation = useRef(0)
  // True from creating a code on the server until it is confirmed or cancelled.
  const pending = useRef(false)
  // Generation of the most recent start, to tell a reset from a newer start.
  const lastStart = useRef(0)

  useEffect(() => {
    if (!polling) return
    let cancelled = false
    let timer = 0
    async function tick() {
      try {
        const result = await api.post<QRPollResponse>('/qr/poll')
        if (cancelled) return
        setState(current => ({ ...current, status: result.status, verifyKey: result.verifyKey ?? '' }))
        if (KEEP_POLLING.includes(result.status)) {
          timer = window.setTimeout(tick, POLL_INTERVAL)
          return
        }
        setPolling(0)
        if (result.status === 'confirmed') {
          pending.current = false
          await queryClient.invalidateQueries({ queryKey: keys.accounts })
          toast.success('扫码登录成功，账号已保存')
        }
      } catch (cause) {
        if (cancelled) return
        setState(current => ({ ...current, status: 'error', failure: errorMessage(cause) }))
        setPolling(0)
      }
    }
    timer = window.setTimeout(tick, POLL_INTERVAL)
    return () => {
      cancelled = true
      window.clearTimeout(timer)
    }
  }, [polling, queryClient])

  // Leaving the page or tab mid-login abandons it as well.
  useEffect(() => () => {
    if (pending.current) cancelOnServer()
  }, [])

  const start = useCallback(async (platform: Platform) => {
    const current = ++generation.current
    lastStart.current = current
    setPolling(0)
    setState(IDLE)
    setStarting(true)
    try {
      await api.post('/qr', { platform } satisfies CreateQRRequest)
      if (current !== generation.current) {
        // Reset while the code was being created: drop it, unless a newer
        // start already replaced it on the server.
        if (lastStart.current === current) cancelOnServer()
        return
      }
      pending.current = true
      setState({ ...IDLE, status: 'waiting', image: imageUrl('/qr/image') })
      setPolling(current)
    } catch (cause) {
      if (current === generation.current) toast.error(errorMessage(cause))
    } finally {
      if (current === generation.current) setStarting(false)
    }
  }, [])

  /** Continues polling after the Qishui sandbox reports completion. */
  const resume = useCallback(() => {
    setState(current => ({ ...current, verifyKey: '' }))
    setPolling(++generation.current)
  }, [])

  /**
   * Abandons the current login, cancelling it on the server unless it
   * completed. A poll in flight may have just saved the account before the
   * cancel arrives, so the account list is refreshed as well.
   */
  const reset = useCallback(() => {
    generation.current++
    setPolling(0)
    setStarting(false)
    setState(IDLE)
    if (pending.current) {
      pending.current = false
      cancelOnServer()
      void queryClient.invalidateQueries({ queryKey: keys.accounts })
    }
  }, [queryClient])

  return { ...state, starting, start, resume, reset }
}
