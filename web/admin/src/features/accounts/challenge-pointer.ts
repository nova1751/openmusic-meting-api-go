// The remote browser viewport the frame image is captured from.
export const FRAME_WIDTH = 400
export const FRAME_HEIGHT = 720

// A cancelled pointer releases the remote button like pointerup.
export type PointerType = 'down' | 'move' | 'up'

export const POINTER_TYPES: Record<string, PointerType | undefined> = {
  pointerdown: 'down',
  pointermove: 'move',
  pointerup: 'up',
  pointercancel: 'up',
}

interface Bounds {
  left: number
  top: number
  width: number
  height: number
}

const clamp = (value: number, limit: number) => Math.min(Math.max(value, 0), limit)

/**
 * Maps a client position over the scaled frame image to remote viewport
 * coordinates. Captured pointers can leave the image, so the result is clamped.
 */
export function toRemotePoint(clientX: number, clientY: number, bounds: Bounds) {
  if (bounds.width <= 0 || bounds.height <= 0) return { x: 0, y: 0 }
  return {
    x: clamp((clientX - bounds.left) * FRAME_WIDTH / bounds.width, FRAME_WIDTH),
    y: clamp((clientY - bounds.top) * FRAME_HEIGHT / bounds.height, FRAME_HEIGHT),
  }
}
