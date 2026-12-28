import { useEffect, useRef, useState, type CSSProperties, type RefObject } from 'react'

/** Position of the enlarged picture; x and y are shares of its frame. */
type Spot = { scale: number; x: number; y: number }
const whole: Spot = { scale: 1, x: 0, y: 0 }
const most = 5
const clamp = (v: number, limit: number) => Math.min(limit, Math.max(-limit, v))

/** Enlarges around a point of the frame (from its middle) and moves that point along. */
function moved(s: Spot, factor: number, from: { x: number; y: number }, to = from): Spot {
  const scale = Math.min(most, Math.max(1, s.scale * factor))
  const limit = (scale - 1) / 2 // the edge of the picture never comes into the frame
  const place = (a: 'x' | 'y') => clamp(to[a] - ((from[a] - s[a]) / s.scale) * scale, limit)
  return { scale, x: place('x'), y: place('y') }
}

/** Zooming with two fingers, a double tap, the trackpad or buttons, and moving with one finger. */
export function useZoom(ref: RefObject<HTMLElement | null>) {
  const [spot, setSpot] = useState(whole)
  const zoomed = spot.scale > 1
  const enlarged = useRef(false)
  useEffect(() => { enlarged.current = zoomed }, [zoomed])
  useEffect(() => {
    const el = ref.current
    if (!el) return
    const fingers = new Map<number, { x: number; y: number }>()
    const at = (e: MouseEvent) => {
      // The frame, because the element itself is already enlarged.
      const r = el.parentElement!.getBoundingClientRect()
      return { x: (e.clientX - r.left) / r.width - 0.5, y: (e.clientY - r.top) / r.height - 0.5 }
    }
    const pair = () => {
      const [a, b] = [...fingers.values()]
      const r = el.parentElement!.getBoundingClientRect()
      return { middle: { x: (a.x + b.x) / 2, y: (a.y + b.y) / 2 }, apart: Math.hypot((a.x - b.x) * r.width, (a.y - b.y) * r.height) }
    }
    const down = (e: PointerEvent) => {
      if (e.button || fingers.size === 2) return
      fingers.set(e.pointerId, at(e))
      el.setPointerCapture(e.pointerId)
    }
    const move = (e: PointerEvent) => {
      const before = fingers.get(e.pointerId)
      if (!before) return
      if (fingers.size === 2) {
        const a = pair()
        fingers.set(e.pointerId, at(e))
        const b = pair()
        if (a.apart > 0) setSpot((s) => moved(s, b.apart / a.apart, a.middle, b.middle))
      } else {
        const to = at(e)
        fingers.set(e.pointerId, to)
        setSpot((s) => (s.scale > 1 ? moved(s, 1, before, to) : s))
      }
    }
    const up = (e: PointerEvent) => fingers.delete(e.pointerId)
    const double = (e: MouseEvent) => setSpot((s) => (s.scale > 1 ? whole : moved(s, 2.5, at(e))))
    const wheel = (e: WheelEvent) => {
      // Two fingers on a trackpad arrive as a wheel with ctrl.
      if (!e.ctrlKey) return
      e.preventDefault()
      setSpot((s) => moved(s, Math.exp(-e.deltaY / 100), at(e)))
    }
    // touch-action alone does not keep every browser from enlarging or moving the page as well.
    const hold = (e: TouchEvent) => { if ((e.touches.length > 1 || enlarged.current) && e.cancelable) e.preventDefault() }
    el.addEventListener('touchstart', hold, { passive: false })
    el.addEventListener('touchmove', hold, { passive: false })
    el.addEventListener('pointerdown', down)
    el.addEventListener('pointermove', move)
    el.addEventListener('pointerup', up)
    el.addEventListener('pointercancel', up)
    el.addEventListener('dblclick', double)
    el.addEventListener('wheel', wheel, { passive: false })
    return () => {
      el.removeEventListener('touchstart', hold)
      el.removeEventListener('touchmove', hold)
      el.removeEventListener('pointerdown', down)
      el.removeEventListener('pointermove', move)
      el.removeEventListener('pointerup', up)
      el.removeEventListener('pointercancel', up)
      el.removeEventListener('dblclick', double)
      el.removeEventListener('wheel', wheel)
    }
  }, [ref])
  const style: CSSProperties = {
    transform: zoomed ? `translate(${spot.x * 100}%, ${spot.y * 100}%) scale(${spot.scale})` : undefined,
    // Otherwise one finger still scrolls the page.
    touchAction: zoomed ? 'none' : 'pan-y',
    cursor: zoomed ? 'grab' : undefined,
  }
  const by = (factor: number) => setSpot((s) => moved(s, factor, { x: 0, y: 0 }))
  return { style, zoomed, full: spot.scale >= most, by }
}
