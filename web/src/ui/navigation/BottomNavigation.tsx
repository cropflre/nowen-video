import { useEffect, useState, type CSSProperties, type MouseEvent, type ReactNode } from 'react'
import { NavLink, useLocation, useNavigate } from 'react-router-dom'
import { AnimatePresence, m, useReducedMotion } from 'framer-motion'
import { ArrowUp, Clock, FolderKanban, ListVideo, Moon, Settings, Sparkles, Sun, X } from 'lucide-react'
import clsx from 'clsx'
import { useAuthStore } from '@/stores/auth'
import { useTranslation } from '@/i18n'
import { defaultPersonalSection, useSettingsModalStore } from '@/stores/settingsModal'
import { useThemeStore } from '@/stores/theme'
import { nowenMotion } from '@/lib/motion'

export interface BottomNavigationItem {
  to: string
  label: string
  icon: ReactNode
  end?: boolean
  /** Extra route prefixes that should keep this navigation item selected. */
  activeOn?: string[]
}

export interface BottomNavigationProps {
  items: BottomNavigationItem[]
  className?: string
}

interface QuickMenuItem {
  id: string
  label: string
  subtitle: string
  icon: ReactNode
  tone: 'primary' | 'accent' | 'playful' | 'warm'
  onSelect: (event: MouseEvent<HTMLButtonElement>) => void
}

function triggerHaptic() {
  try {
    if (typeof navigator !== 'undefined' && typeof navigator.vibrate === 'function') {
      navigator.vibrate(8)
    }
  } catch {
    // Haptics optional
  }
}

export function BottomNavigation({ items, className }: BottomNavigationProps) {
  const location = useLocation()
  const navigate = useNavigate()
  const user = useAuthStore((state) => state.user)
  const openSettings = useSettingsModalStore((state) => state.openSettings)
  const { theme, toggleTheme } = useThemeStore()
  const prefersReducedMotion = useReducedMotion()
  const [menuOpen, setMenuOpen] = useState(false)

  useEffect(() => {
    setMenuOpen(false)
  }, [location.pathname, location.search])

  useEffect(() => {
    if (!menuOpen) return
    const handleKeyDown = (event: KeyboardEvent) => {
      if (event.key === 'Escape') setMenuOpen(false)
    }
    window.addEventListener('keydown', handleKeyDown)
    return () => window.removeEventListener('keydown', handleKeyDown)
  }, [menuOpen])

  const isDark = theme === 'dark'
  const isChild = Boolean(user?.child_mode)
  const { t } = useTranslation()

  const quickActions: QuickMenuItem[] = [
    {
      id: 'theme',
      label: isDark ? '晴空白昼' : '深空星云',
      subtitle: isDark ? '切换清爽纸感日间主题' : '切换沉浸星云深色主题',
      icon: isDark ? <Sun size={18} aria-hidden="true" /> : <Moon size={18} aria-hidden="true" />,
      tone: 'warm',
      onSelect: (event) => {
        triggerHaptic()
        toggleTheme({ x: event.clientX, y: event.clientY })
        setMenuOpen(false)
      },
    },
    {
      id: 'history',
      label: '观看记录',
      subtitle: '接着上次的进度继续看',
      icon: <Clock size={18} aria-hidden="true" />,
      tone: 'accent',
      onSelect: () => {
        triggerHaptic()
        setMenuOpen(false)
        navigate('/history')
      },
    },
    ...(!isChild
      ? [
          {
            id: 'playlists',
            label: '我的片单',
            subtitle: '整理收藏与主题观影列表',
            icon: <ListVideo size={18} aria-hidden="true" />,
            tone: 'playful' as const,
            onSelect: () => {
              triggerHaptic()
              setMenuOpen(false)
              navigate('/playlists')
            },
          },
          {
            id: 'collections',
            label: '精选合集',
            subtitle: '按系列浏览完整电影合集',
            icon: <FolderKanban size={18} aria-hidden="true" />,
            tone: 'primary' as const,
            onSelect: () => {
              triggerHaptic()
              setMenuOpen(false)
              navigate('/collections')
            },
          },
        ]
      : []),
    {
      id: 'settings',
      label: t('settings.title'),
      subtitle: t('settings.shortcut'),
      icon: <Settings size={18} aria-hidden="true" />,
      tone: 'primary',
      onSelect: () => {
        triggerHaptic()
        setMenuOpen(false)
        openSettings(defaultPersonalSection)
      },
    },
    {
      id: 'top',
      label: '回到顶部',
      subtitle: '轻快滑回页面最上方',
      icon: <ArrowUp size={18} aria-hidden="true" />,
      tone: 'accent',
      onSelect: () => {
        triggerHaptic()
        setMenuOpen(false)
        const scroller = document.getElementById('main-scroll-container')
        scroller?.scrollTo({ top: 0, behavior: prefersReducedMotion ? 'auto' : 'smooth' })
      },
    },
  ]

  return (
    <>
      <AnimatePresence>
        {menuOpen && (
          <>
            <m.div
              key="mobile-orb-backdrop"
              initial={{ opacity: 0 }}
              animate={{ opacity: 1 }}
              exit={{ opacity: 0 }}
              transition={{ duration: 0.2 }}
              className="nv-mobile-orb-backdrop"
              onClick={() => setMenuOpen(false)}
              aria-hidden="true"
            />
            <m.div
              key="mobile-orb-sheet"
              role="menu"
              aria-label="移动端快捷能量菜单"
              initial={prefersReducedMotion ? { opacity: 0 } : { opacity: 0, y: 18, scale: 0.96 }}
              animate={{ opacity: 1, y: 0, scale: 1 }}
              exit={prefersReducedMotion ? { opacity: 0 } : { opacity: 0, y: 14, scale: 0.96 }}
              transition={nowenMotion.dock}
              className="nv-mobile-orb-menu"
            >
              {quickActions.map((action, index) => (
                <m.button
                  key={action.id}
                  type="button"
                  role="menuitem"
                  initial={prefersReducedMotion ? false : { opacity: 0, y: 12 }}
                  animate={{ opacity: 1, y: 0 }}
                  transition={prefersReducedMotion ? { duration: 0.01 } : { ...nowenMotion.playfulPop, delay: index * 0.03 }}
                  className="nv-mobile-orb-card nowen-glass"
                  onClick={action.onSelect}
                >
                  <span className="nv-mobile-orb-card-icon" data-tone={action.tone} aria-hidden="true">
                    {action.icon}
                  </span>
                  <span className="nv-mobile-orb-card-copy">
                    <strong>{action.label}</strong>
                    <span>{action.subtitle}</span>
                  </span>
                </m.button>
              ))}
            </m.div>
          </>
        )}
      </AnimatePresence>

      <nav
        className={clsx('nv-mobile-nav', className)}
        style={{ '--nv-mobile-nav-items': items.length } as CSSProperties}
        aria-label="移动端主导航"
      >
        {items.map((item) => {
          const forceActive = item.activeOn?.some((prefix) => location.pathname.startsWith(prefix)) ?? false
          return (
            <NavLink
              key={item.to}
              to={item.to}
              end={item.end}
              onClick={() => triggerHaptic()}
              className={({ isActive }) => clsx(
                'nv-mobile-nav-item',
                (isActive || forceActive) && 'active',
              )}
              aria-label={item.label}
              title={item.label}
              aria-current={forceActive ? 'page' : undefined}
            >
              {({ isActive }) => {
                const active = isActive || forceActive
                return (
                  <>
                    {active && (
                      <m.span
                        layoutId="nowen-mobile-active-pill"
                        className="nv-mobile-nav-pill"
                        transition={prefersReducedMotion ? { duration: 0.01 } : nowenMotion.liquidCapsule}
                        aria-hidden="true"
                      />
                    )}
                    <span className="nv-mobile-nav-icon">{item.icon}</span>
                    <span className="nv-mobile-nav-label">{item.label}</span>
                  </>
                )
              }}
            </NavLink>
          )
        })}

        <button
          type="button"
          className={clsx('nv-mobile-orb-trigger', menuOpen && 'is-open')}
          onClick={() => {
            triggerHaptic()
            setMenuOpen((prev) => !prev)
          }}
          aria-label={menuOpen ? '收起快捷菜单' : '展开快捷菜单'}
          aria-expanded={menuOpen}
          title={menuOpen ? '收起快捷菜单' : '快捷能量球'}
        >
          {menuOpen ? <X size={18} aria-hidden="true" /> : <Sparkles size={18} aria-hidden="true" />}
        </button>
      </nav>
    </>
  )
}

export default BottomNavigation
