import { useEffect, useRef, type CSSProperties, type HTMLAttributes, type PointerEvent } from 'react'
import clsx from 'clsx'

export interface NowenSpotlightCardProps extends HTMLAttributes<HTMLElement> {
  as?: 'div' | 'section' | 'article' | 'main'
  interactive?: boolean
  lightweight?: boolean
  spotlightColor?: string
}

/**
 * NOWEN Spotlight Card primitive:
 * - Translucent glass surface + semantic border + diffuse light-mode elevation.
 * - Dark desktop renders a RAF-throttled radial spotlight following the cursor via CSS variables.
 * - Lightweight mode skips pointer tracking and glow layers for large grids or low-power contexts.
 */
export function NowenSpotlightCard({
  as = 'div',
  interactive = false,
  lightweight = false,
  spotlightColor,
  className,
  style,
  children,
  onPointerMove,
  ...props
}: NowenSpotlightCardProps) {
  const ref = useRef<HTMLElement>(null)
  const rafRef = useRef(0)

  useEffect(() => () => cancelAnimationFrame(rafRef.current), [])

  const handlePointerMove = (event: PointerEvent<HTMLElement>) => {
    onPointerMove?.(event)
    if (lightweight) return
    const clientX = event.clientX
    const clientY = event.clientY
    cancelAnimationFrame(rafRef.current)
    rafRef.current = requestAnimationFrame(() => {
      const element = ref.current
      if (!element) return
      const rect = element.getBoundingClientRect()
      element.style.setProperty('--spotlight-x', `${Math.round(clientX - rect.left)}px`)
      element.style.setProperty('--spotlight-y', `${Math.round(clientY - rect.top)}px`)
    })
  }

  const mergedStyle: CSSProperties = spotlightColor
    ? { ...style, ['--spotlight-color' as string]: spotlightColor }
    : (style ?? {})

  const Tag = as as 'div'

  return (
    <Tag
      ref={ref as React.RefObject<HTMLDivElement>}
      onPointerMove={handlePointerMove}
      data-interactive={interactive ? 'true' : undefined}
      className={clsx('nowen-spotlight-card', className)}
      style={mergedStyle}
      {...(props as HTMLAttributes<HTMLDivElement>)}
    >
      {!lightweight && <div aria-hidden="true" className="nowen-spotlight-glow" />}
      <div className="relative z-10">{children}</div>
    </Tag>
  )
}

export default NowenSpotlightCard
