import { useEffect, useId, useRef, useState, type CSSProperties, type KeyboardEvent, type MouseEvent, type ReactNode } from 'react'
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
  const menuId = useId()
  const triggerRef = useRef<HTMLButtonElement>(null)
  const menuRef = useRef<HTMLDivElement>(null)

  const haptic = () => {
    if (!prefersReducedMotion) triggerHaptic()
  }

  const dismissMenu = (restoreFocus = false) => {
    setMenuOpen(false)
    if (restoreFocus) triggerRef.current?.focus()
  }

  const handleMenuKeys = (event: KeyboardEvent<HTMLDivElement>) => {
    const items = Array.from(event.currentTarget.querySelectorAll<HTMLButtonElement>('[role="menuitem"]'))
    const focused = items.indexOf(document.activeElement as HTMLButtonElement)
    const last = items.length - 1
    const index = event.key === 'ArrowDown' ? (focused + 1) % items.length
      : event.key === 'ArrowUp' ? (focused <= 0 ? last : focused - 1)
      : event.key === 'Home' ? 0
      : event.key === 'End' ? last
      : -1
    if (index < 0) return
    event.preventDefault()
    items[index]?.focus()
  }

  useEffect(() => {
    setMenuOpen(false)
  }, [location.pathname, location.search])

  useEffect(() => {
    if (!menuOpen) return
    const firstAction = menuRef.current?.querySelector<HTMLButtonElement>('[role="menuitem"]')
    // When invoked by keyboard, hand focus to the menu without forcing focus on touch.
    if (triggerRef.current?.matches(':focus-visible')) firstAction?.focus()
    const handleKeyDown = (event: globalThis.KeyboardEvent) => {
      if (event.key === 'Escape') {
        event.preventDefault()
        setMenuOpen(false)
        triggerRef.current?.focus()
      }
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
        haptic()
        toggleTheme({ x: event.clientX, y: event.clientY })
        dismissMenu(event.detail === 0)
      },
    },
    {
      id: 'history',
      label: '观看记录',
      subtitle: '接着上次的进度继续看',
      icon: <Clock size={18} aria-hidden="true" />,
      tone: 'accent',
      onSelect: () => {
        haptic()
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
              haptic()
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
              haptic()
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
        haptic()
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
      onSelect: (event) => {
        haptic()
        dismissMenu(event.detail === 0)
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
              onClick={() => dismissMenu()}
              aria-hidden="true"
            />
            <m.div
              key="mobile-orb-sheet"
              id={menuId}
              ref={menuRef}
              role="menu"
              onKeyDown={handleMenuKeys}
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
              onClick={haptic}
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
                        layoutId={prefersReducedMotion ? undefined : 'nowen-mobile-active-pill'}
                        className="nv-mobile-nav-pill"
                        transition={prefersReducedMotion ? { duration: 0.01 } : nowenMotion.liquidCapsule}
                        aria-hidden="true"
                      />
                    )}
                    <span className="nv-mobile-nav-icon">{item.icon}</span>
                    <span className="nv-mobile-nav-label">{item.label}</span>
                    {active && <span className="nv-mobile-nav-signal" aria-hidden="true" />}
                  </>
                )
              }}
            </NavLink>
          )
        })}

        <button
          ref={triggerRef}
          type="button"
          className={clsx('nv-mobile-orb-trigger', menuOpen && 'is-open')}
          onClick={() => {
            haptic()
            setMenuOpen((prev) => !prev)
          }}
          aria-label={menuOpen ? '收起快捷菜单' : '展开快捷菜单'}
          aria-expanded={menuOpen}
          aria-haspopup="menu"
          aria-controls={menuOpen ? menuId : undefined}
          title={menuOpen ? '收起快捷菜单' : '快捷能量球'}
        >
          {menuOpen ? <X size={18} aria-hidden="true" /> : <Sparkles size={18} aria-hidden="true" />}
        </button>
      </nav>
    </>
  )
}

export default BottomNavigation
