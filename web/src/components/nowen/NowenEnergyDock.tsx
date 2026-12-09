import { useEffect, useState, type MouseEvent } from 'react'
import { useLocation, useNavigate } from 'react-router-dom'
import { AnimatePresence, m, useReducedMotion } from 'framer-motion'
import { ArrowUp, Compass, Heart, Moon, Search, Sparkles, Sun, X } from 'lucide-react'
import { useThemeStore } from '@/stores/theme'
import { nowenMotion } from '@/lib/motion'

const DOCK_STATE_KEY = 'nowen_energy_dock_open'

function readInitialOpen() {
  try {
    return window.localStorage.getItem(DOCK_STATE_KEY) === '1'
  } catch {
    return false
  }
}

/**
 * NOWEN Desktop Floating Energy-Orb Dock:
 * - Collapsed: 48x48 luminous energy orb with slow breathing halo.
 * - Expanded: tactile glass capsule with playful spring micro-actions.
 * - Hidden on mobile viewports (<768px) where safe-area BottomNavigation owns navigation.
 */
export function NowenEnergyDock() {
  const navigate = useNavigate()
  const location = useLocation()
  const { theme, toggleTheme } = useThemeStore()
  const prefersReducedMotion = useReducedMotion()
  const [open, setOpen] = useState(readInitialOpen)
  const [showBackTop, setShowBackTop] = useState(false)

  useEffect(() => {
    try {
      window.localStorage.setItem(DOCK_STATE_KEY, open ? '1' : '0')
    } catch {
      // Optional storage
    }
  }, [open])

  useEffect(() => {
    const scroller = document.getElementById('main-scroll-container')
    if (!scroller) return
    const handleScroll = () => setShowBackTop(scroller.scrollTop > 320)
    handleScroll()
    scroller.addEventListener('scroll', handleScroll, { passive: true })
    return () => scroller.removeEventListener('scroll', handleScroll)
  }, [location.pathname])

  const handleToggleTheme = (event: MouseEvent<HTMLButtonElement>) => {
    toggleTheme({ x: event.clientX, y: event.clientY })
  }

  const handleScrollTop = () => {
    const scroller = document.getElementById('main-scroll-container')
    scroller?.scrollTo({ top: 0, behavior: prefersReducedMotion ? 'auto' : 'smooth' })
  }

  const handleQuickSearch = () => {
    const searchInput = document.querySelector<HTMLInputElement>('.nv-toolbar-search input')
    if (searchInput) {
      searchInput.focus()
      searchInput.select()
      return
    }
    navigate('/search')
  }

  const isDark = theme === 'dark'

  return (
    <div className="nowen-energy-dock-anchor" aria-label="快捷能量球导航">
      <AnimatePresence mode="wait" initial={false}>
        {open ? (
          <m.div
            key="dock-expanded"
            initial={prefersReducedMotion ? { opacity: 0 } : { opacity: 0, scale: 0.86, y: 12 }}
            animate={{ opacity: 1, scale: 1, y: 0 }}
            exit={prefersReducedMotion ? { opacity: 0 } : { opacity: 0, scale: 0.88, y: 10 }}
            transition={nowenMotion.dock}
            className="nowen-energy-dock-capsule nowen-glass"
          >
            <button
              type="button"
              className="nowen-dock-btn"
              onClick={handleQuickSearch}
              aria-label="快捷搜索 (⌘K)"
              title="快捷搜索 (⌘K)"
            >
              <Search size={17} aria-hidden="true" />
            </button>

            <button
              type="button"
              className="nowen-dock-btn"
              onClick={() => navigate('/browse')}
              aria-label="探索片库"
              title="探索片库"
              data-active={location.pathname === '/browse' || undefined}
            >
              <Compass size={17} aria-hidden="true" />
            </button>

            <button
              type="button"
              className="nowen-dock-btn"
              onClick={() => navigate('/favorites')}
              aria-label="我的收藏"
              title="我的收藏"
              data-active={location.pathname === '/favorites' || undefined}
            >
              <Heart size={17} aria-hidden="true" />
            </button>

            <button
              type="button"
              className="nowen-dock-btn"
              onClick={handleToggleTheme}
              aria-label={isDark ? '切换到晴空白昼主题' : '切换到深空星云主题'}
              title={isDark ? '切换日间模式' : '切换深空模式'}
            >
              {isDark ? <Sun size={17} aria-hidden="true" /> : <Moon size={17} aria-hidden="true" />}
            </button>

            {showBackTop && (
              <button
                type="button"
                className="nowen-dock-btn"
                onClick={handleScrollTop}
                aria-label="回到顶部"
                title="回到顶部"
              >
                <ArrowUp size={17} aria-hidden="true" />
              </button>
            )}

            <span className="nowen-dock-divider" aria-hidden="true" />

            <button
              type="button"
              className="nowen-dock-btn nowen-dock-btn--close"
              onClick={() => setOpen(false)}
              aria-label="收起快捷能量球"
              aria-expanded="true"
              title="收起"
            >
              <X size={16} aria-hidden="true" />
            </button>
          </m.div>
        ) : (
          <m.button
            key="dock-orb"
            type="button"
            initial={prefersReducedMotion ? { opacity: 0 } : { opacity: 0, scale: 0.72 }}
            animate={{ opacity: 1, scale: 1 }}
            exit={prefersReducedMotion ? { opacity: 0 } : { opacity: 0, scale: 0.76 }}
            whileHover={prefersReducedMotion ? undefined : { scale: 1.09, rotate: 10 }}
            whileTap={prefersReducedMotion ? undefined : { scale: 0.93 }}
            transition={nowenMotion.playfulPop}
            className="nowen-energy-orb"
            onClick={() => setOpen(true)}
            aria-label="展开快捷能量球"
            aria-expanded="false"
            title="打开 NOWEN 快捷能量球"
          >
            <span className="nowen-energy-orb-ring" aria-hidden="true" />
            <Sparkles size={19} aria-hidden="true" />
          </m.button>
        )}
      </AnimatePresence>
    </div>
  )
}

export default NowenEnergyDock
