import type { Transition, Variants } from 'framer-motion'

export const easeSmooth = [0.22, 1, 0.36, 1] as const
export const easeStandard = [0.4, 0, 0.2, 1] as const
export const easeExit = [0.4, 0, 1, 1] as const

export const nowenMotion = {
  standardEase: easeStandard,
  premiumEase: easeSmooth,
  modal: { type: 'spring' as const, stiffness: 310, damping: 25, mass: 0.9 },
  dock: { type: 'spring' as const, stiffness: 360, damping: 24, mass: 0.85 },
  liquidCapsule: { type: 'spring' as const, stiffness: 220, damping: 28, mass: 0.85 },
  playfulPop: { type: 'spring' as const, stiffness: 420, damping: 20, mass: 0.75 },
  magneticAttract: { type: 'spring' as const, stiffness: 220, damping: 24 },
  magneticRelease: { type: 'spring' as const, stiffness: 140, damping: 14, mass: 1.1 },
}

export const springDefault: Transition = {
  duration: 0.32,
  ease: easeSmooth as unknown as [number, number, number, number],
}
export const springBouncy: Transition = nowenMotion.playfulPop
export const springSnappy: Transition = {
  duration: 0.18,
  ease: easeStandard as unknown as [number, number, number, number],
}

export const durations = {
  instant: 0.12,
  fast: 0.18,
  normal: 0.28,
  slow: 0.42,
  slower: 0.56,
  page: 0.28,
}

export const pageVariants: Variants = {
  initial: { opacity: 0, y: 10 },
  enter: { opacity: 1, y: 0, transition: springDefault },
  exit: { opacity: 0, transition: { duration: durations.fast } },
}

export const fadeInVariants: Variants = {
  hidden: { opacity: 0 },
  visible: { opacity: 1, transition: springDefault },
}

export const slideUpVariants: Variants = {
  hidden: { opacity: 0, y: 14 },
  visible: { opacity: 1, y: 0, transition: springDefault },
}

export const scaleInVariants: Variants = {
  hidden: { opacity: 0, scale: 0.95 },
  visible: { opacity: 1, scale: 1, transition: nowenMotion.modal },
}

export const staggerContainerVariants: Variants = {
  hidden: { opacity: 0 },
  visible: {
    opacity: 1,
    transition: { staggerChildren: 0.045, delayChildren: 0.04 },
  },
}

export const staggerItemVariants: Variants = {
  hidden: { opacity: 0, y: 12 },
  visible: { opacity: 1, y: 0, transition: springDefault },
}

export const modalOverlayVariants: Variants = {
  hidden: { opacity: 0 },
  visible: { opacity: 1, transition: { duration: durations.fast } },
  exit: { opacity: 0, transition: { duration: durations.fast } },
}

export const modalContentVariants: Variants = {
  hidden: { opacity: 0, scale: 0.94, y: 10 },
  visible: { opacity: 1, scale: 1, y: 0, transition: nowenMotion.modal },
  exit: { opacity: 0, scale: 0.96, y: 6, transition: { duration: durations.fast } },
}

export const toastVariants: Variants = {
  initial: { opacity: 0, y: 8, scale: 0.96 },
  animate: { opacity: 1, y: 0, scale: 1, transition: nowenMotion.playfulPop },
  exit: { opacity: 0, y: 4, scale: 0.96, transition: { duration: durations.fast } },
}

export const sidebarVariants: Variants = {
  collapsed: { width: 68, minWidth: 68, transition: nowenMotion.liquidCapsule },
  expanded: { width: 212, minWidth: 212, transition: nowenMotion.liquidCapsule },
}

export const sidebarMobileVariants: Variants = {
  hidden: { opacity: 0 },
  visible: { opacity: 1, transition: springDefault },
  exit: { opacity: 0, transition: { duration: durations.fast } },
}

export const carouselVariants: Variants = {
  enter: (direction: number) => ({ opacity: 0, x: direction > 0 ? 16 : -16 }),
  center: { opacity: 1, x: 0, transition: springDefault },
  exit: (direction: number) => ({ opacity: 0, x: direction > 0 ? -16 : 16, transition: { duration: durations.fast } }),
}

export const dropdownVariants: Variants = {
  hidden: { opacity: 0, y: -6, scale: 0.97 },
  visible: { opacity: 1, y: 0, scale: 1, transition: nowenMotion.dock },
  exit: { opacity: 0, y: -4, scale: 0.98, transition: { duration: durations.fast } },
}

export const hoverScale = {
  whileHover: { y: -3, scale: 1.02 },
  whileTap: { y: 0, scale: 0.97 },
  transition: nowenMotion.playfulPop,
}

export const hoverLift = {
  whileHover: { y: -4 },
  whileTap: { y: -1, scale: 0.98 },
  transition: nowenMotion.playfulPop,
}

export const hoverGlow = {
  whileHover: { boxShadow: 'var(--color-shadow-hover)' },
  transition: springDefault,
}

export const reducedMotionVariants: Variants = {
  hidden: { opacity: 0 },
  visible: { opacity: 1, transition: { duration: 0.01 } },
}

export const skeletonExitVariants: Variants = {
  initial: { opacity: 0 },
  animate: { opacity: 1, transition: { duration: durations.fast } },
  exit: { opacity: 0, transition: { duration: durations.fast } },
}

export const contentEnterVariants: Variants = {
  initial: { opacity: 0, y: 8 },
  animate: { opacity: 1, y: 0, transition: springDefault },
}
