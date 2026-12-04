import { useCallback, useEffect, useRef, type PointerEvent } from 'react'
import { toast } from 'sonner'
import { api, isSessionExpired } from '@/lib/api'
import type { PointerEvent as RemotePointer } from '@/lib/api-types'
import { errorMessage } from '@/lib/utils'
import { POINTER_TYPES, toRemotePoint } from './challenge-pointer'

const MOVE_THROTTLE = 50
const POINTER_ERROR_TOAST = 'qq-challenge-pointer'

/**
 * Forwards pointer input over the frame image to the remote page. Events are
 * sent strictly in order so drags replay correctly. After a failed event the
 * rest of that gesture's moves are dropped, but a press that reached the page
 * is always released, also when the dialog closes mid-drag, so the remote
 * slider is never left held.
 */
export function useChallengePointer(path: string, enabled: boolean) {
  const dragging = useRef(false)
  const lastMove = useRef(0)
  const queue = useRef<Promise<void>>(Promise.resolve())
  // Each pointerdown starts a gesture; a failure cancels only its own gesture.
  const gesture = useRef(0)
  const failedGesture = useRef(-1)
  // The gesture whose press the remote page accepted and has not yet released.
  const pressedGesture = useRef(-1)
  const lastPoint = useRef<Pick<RemotePointer, 'x' | 'y'>>({ x: 0, y: 0 })
  const mounted = useRef(false)
  const pathRef = useRef(path)
  useEffect(() => {
    pathRef.current = path
  }, [path])

  useEffect(() => {
    mounted.current = true
    return () => {
      mounted.current = false
      // Release a press left open by closing the dialog mid-drag. Best effort:
      // the dialog is gone, so there is nobody to report a failure to.
      // eslint-disable-next-line react-hooks/exhaustive-deps -- capture the gesture active at unmount, not mount
      const closingGesture = gesture.current
      queue.current = queue.current.then(async () => {
        if (pressedGesture.current < 0 || pressedGesture.current > closingGesture) return
        pressedGesture.current = -1
        await api.post(`${pathRef.current}/pointer`, { type: 'up', ...lastPoint.current } satisfies RemotePointer)
          .catch((cause: unknown) => console.warn('releasing the QQ verification pointer failed', cause))
      })
      dragging.current = false
    }
  }, [])

  return useCallback((event: PointerEvent<HTMLElement>) => {
    const type = POINTER_TYPES[event.type]
    if (!enabled || !type || (!dragging.current && type !== 'down')) return
    if (type === 'move' && Date.now() - lastMove.current < MOVE_THROTTLE) return
    lastMove.current = Date.now()
    if (type === 'down') {
      gesture.current++
      dragging.current = true
      event.currentTarget.setPointerCapture(event.pointerId)
    }
    if (type === 'up') dragging.current = false
    const current = gesture.current
    // Moves of a failed gesture are dropped; its release still goes out below.
    if (type !== 'up' && failedGesture.current === current) return
    const point = toRemotePoint(event.clientX, event.clientY, event.currentTarget.getBoundingClientRect())
    const body: RemotePointer = { type, ...point }
    queue.current = queue.current.then(async () => {
      if (!mounted.current) return
      if (type === 'up' && pressedGesture.current !== current) return
      if (type !== 'up' && failedGesture.current === current) return
      try {
        await api.post(`${path}/pointer`, body)
        lastPoint.current = point
        if (type === 'down') pressedGesture.current = current
        if (type === 'up') pressedGesture.current = -1
      } catch (cause) {
        failedGesture.current = current
        if (type === 'up') pressedGesture.current = -1
        // The fixed id replaces an earlier error instead of stacking toasts.
        if (mounted.current && !isSessionExpired(cause)) toast.error(errorMessage(cause), { id: POINTER_ERROR_TOAST })
      }
    })
  }, [enabled, path])
}
