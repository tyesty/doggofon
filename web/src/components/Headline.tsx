import { useLayoutEffect, useRef } from 'react'

/** The smallest share of its usual size at which a heading is still one. */
const LEAST = 0.68
/** The size over two lines, when one is not enough. */
const WRAPPED = 0.8

/** A heading that gets smaller until it fits on one line. Only what is still too long then takes a second one. */
export function Headline({ children }: { children: string }) {
  const ref = useRef<HTMLHeadingElement>(null)
  useLayoutEffect(() => {
    const h = ref.current!
    let width = 0
    const fit = () => {
      h.style.fontSize = ''
      h.style.whiteSpace = 'nowrap'
      const share = Math.min(1, h.clientWidth / h.scrollWidth)
      const size = parseFloat(getComputedStyle(h).fontSize)
      h.style.whiteSpace = share < LEAST ? '' : 'nowrap'
      if (share < 1) h.style.fontSize = `${Math.floor(size * (share < LEAST ? WRAPPED : share) * 10) / 10}px`
    }
    fit()
    let there = true
    void document.fonts.ready.then(() => there && fit()) // before that, another font was measured
    const seen = new ResizeObserver(() => {
      if (h.clientWidth === width) return // only the height changed, through this
      width = h.clientWidth
      fit()
    })
    seen.observe(h)
    return () => {
      there = false
      seen.disconnect()
    }
  }, [children])
  return <h1 ref={ref}>{children}</h1>
}
