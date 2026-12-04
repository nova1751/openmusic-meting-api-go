import { useCallback, useEffect, useRef, useState } from 'react'
import { api, imageUrl, isSessionExpired } from '@/lib/api'

/** Pause after a frame loads before requesting the next one. */
export const FRAME_INTERVAL = 250
/** Consecutive failed frames after which the window counts as closed. */
export const MAX_FRAME_ERRORS = 3
/** First retry delay after a failed frame; doubles on each further failure. */
export const FRAME_RETRY_DELAY = 500

export interface ChallengeFrame {
  src: string
  /** Set once frames keep failing, e.g. the window expired or was closed on the server. */
  closed: boolean
  onLoad: () => void
  onError: () => void
  /** Starts requesting frames again after the window counted as closed. */
  reconnect: () => void
}

/**
 * Streams screenshots of the server-side verification page. The next frame
 * is requested only after the previous one settles, so a slow server is never
 * flooded and every frame gets the chance to finish loading.
 */
export function useChallengeFrame(path: string): ChallengeFrame {
  const [src, setSrc] = useState(() => imageUrl(path))
  const [failures, setFailures] = useState(0)
  const timer = useRef<number | undefined>(undefined)

  const requestFrame = useCallback((delay: number) => {
    window.clearTimeout(timer.current)
    timer.current = window.setTimeout(() => setSrc(imageUrl(path)), delay)
  }, [path])

  useEffect(() => () => window.clearTimeout(timer.current), [])

  const onLoad = useCallback(() => {
    setFailures(0)
    requestFrame(FRAME_INTERVAL)
  }, [requestFrame])

  const onError = useCallback(() => {
    const count = failures + 1
    setFailures(count)
    if (count === 1) {
      // An image request cannot report its status. If the session ended, this
      // request reports it through the API client, which signs the user out.
      api.get('/session').catch((cause: unknown) => {
        if (!isSessionExpired(cause)) console.warn('session check after a failed frame', cause)
      })
    }
    if (count < MAX_FRAME_ERRORS) requestFrame(FRAME_RETRY_DELAY * 2 ** (count - 1))
  }, [failures, requestFrame])

  const reconnect = useCallback(() => {
    setFailures(0)
    requestFrame(0)
  }, [requestFrame])

  return { src, closed: failures >= MAX_FRAME_ERRORS, onLoad, onError, reconnect }
}
