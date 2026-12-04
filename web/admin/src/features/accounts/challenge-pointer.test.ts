import { describe, expect, it } from 'vitest'
import { FRAME_HEIGHT, FRAME_WIDTH, toRemotePoint } from './challenge-pointer'

describe('toRemotePoint', () => {
  const bounds = { left: 100, top: 50, width: 200, height: 360 }

  it('scales positions over the displayed image to the remote viewport', () => {
    expect(toRemotePoint(100, 50, bounds)).toEqual({ x: 0, y: 0 })
    expect(toRemotePoint(200, 230, bounds)).toEqual({ x: FRAME_WIDTH / 2, y: FRAME_HEIGHT / 2 })
    expect(toRemotePoint(300, 410, bounds)).toEqual({ x: FRAME_WIDTH, y: FRAME_HEIGHT })
  })

  it('clamps captured pointers that leave the image', () => {
    expect(toRemotePoint(0, 1000, bounds)).toEqual({ x: 0, y: FRAME_HEIGHT })
  })

  it('does not divide by zero before the image has a size', () => {
    expect(toRemotePoint(10, 10, { left: 0, top: 0, width: 0, height: 0 })).toEqual({ x: 0, y: 0 })
  })
})
