import type { ReactNode } from 'react'
import { NavLink, useLocation } from 'react-router-dom'
import { m, useReducedMotion } from 'framer-motion'
import { nowenMotion } from '@/lib/motion'

export interface NavigationRailLinkProps {
  to: string
  icon: ReactNode
  label: string
  activeOn?: string[]
  end?: boolean
  meta?: ReactNode
}

export function NavigationRailLink({
  to,
  icon,
  label,
  end = false,
  meta,
  activeOn,
}: NavigationRailLinkProps) {
  const { pathname } = useLocation()
  const prefersReducedMotion = useReducedMotion()
  const forceActive = activeOn?.some((prefix) => pathname.startsWith(prefix)) ?? false

  return (
    <NavLink
      to={to}
      end={end}
      className={({ isActive }) => `nv-rail-item${isActive || forceActive ? ' active' : ''}`}
      aria-current={forceActive ? 'page' : undefined}
      aria-label={label}
      title={label}
      data-label={label}
    >
      {({ isActive }) => {
        const active = isActive || forceActive
        return (
          <>
            {active && (
              <m.span
                layoutId="nowen-rail-active-pill"
                className="nv-rail-active-capsule"
                transition={prefersReducedMotion ? { duration: 0.01 } : nowenMotion.liquidCapsule}
                aria-hidden="true"
              />
            )}
            <span className="nv-rail-icon">{icon}</span>
            <span className="nv-rail-label">{label}</span>
            {meta !== undefined && <span className="nv-rail-meta">{meta}</span>}
          </>
        )
      }}
    </NavLink>
  )
}

export interface NavigationRailSectionProps {
  title?: ReactNode
  children: ReactNode
}

export function NavigationRailSection({ title, children }: NavigationRailSectionProps) {
  return (
    <section className="nv-rail-section">
      {title && <div className="nv-rail-section-title">{title}</div>}
      <div className="nv-rail-section-links">{children}</div>
    </section>
  )
}

export default NavigationRailLink
