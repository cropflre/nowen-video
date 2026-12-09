import { useEffect, useRef } from 'react'

/**
 * NOWEN three-layer atmospheric background:
 * 1. Base canvas (--color-bg-primary)
 * 2. Semantic theme atmosphere gradient (--color-bg-gradient)
 * 3. Desktop-only floating aurora orbs + RAF-throttled pointer glow
 *    (automatically disabled on coarse pointers, mobile viewports, and reduced motion).
 */
export function NowenAtmosphere() {
  const containerRef = useRef<HTMLDivElement>(null)

  useEffect(() => {
    const element = containerRef.current
    if (!element || typeof window === 'undefined') return

    const finePointer = window.matchMedia('(hover: hover) and (pointer: fine)')
    const reducedMotion = window.matchMedia('(prefers-reduced-motion: reduce)')
    if (!finePointer.matches || reducedMotion.matches) return

    let rafId = 0
    let active = false

    const handlePointerMove = (event: PointerEvent) => {
      cancelAnimationFrame(rafId)
      rafId = requestAnimationFrame(() => {
        if (!containerRef.current) return
        containerRef.current.style.setProperty('--aurora-x', `${Math.round(event.clientX)}px`)
        containerRef.current.style.setProperty('--aurora-y', `${Math.round(event.clientY)}px`)
        if (!active) {
          active = true
          containerRef.current.setAttribute('data-pointer-active', 'true')
        }
      })
    }

    const handlePointerLeave = () => {
      active = false
      containerRef.current?.removeAttribute('data-pointer-active')
    }

    window.addEventListener('pointermove', handlePointerMove, { passive: true })
    document.addEventListener('pointerleave', handlePointerLeave)

    return () => {
      cancelAnimationFrame(rafId)
      window.removeEventListener('pointermove', handlePointerMove)
      document.removeEventListener('pointerleave', handlePointerLeave)
    }
  }, [])

  return (
    <div ref={containerRef} className="nowen-atmosphere" aria-hidden="true">
      <div className="nowen-atmosphere-gradient" />
      <div className="nowen-atmosphere-orb nowen-atmosphere-orb--primary" />
      <div className="nowen-atmosphere-orb nowen-atmosphere-orb--accent" />
      <div className="nowen-atmosphere-orb nowen-atmosphere-orb--playful" />
      <div className="nowen-atmosphere-pointer" />
    </div>
  )
}

export default NowenAtmosphere
