import { useLocation, useNavigate } from 'react-router-dom'
import { useAuthStore } from '@/stores/auth'
import { defaultPersonalSection, useSettingsModalStore } from '@/stores/settingsModal'
import { useThemeStore } from '@/stores/theme'
import { useTranslation } from '@/i18n'
import { useToast } from '@/components/Toast'
import { logoutDevice } from '@/utils/logoutDevice'
import { BottomNavigation, NavigationRailLink, NavigationRailSection } from '@/ui'
import { ChevronLeft, ChevronRight, Film, Heart, Home, LibraryBig, LogOut, Moon, Search, Settings, Sun, UserRound } from 'lucide-react'

interface SidebarProps {
  isMobileOpen?: boolean
  onMobileClose?: () => void
  collapsed?: boolean
  onCollapsedChange?: (collapsed: boolean) => void
}

export default function Sidebar({ collapsed = false, onCollapsedChange }: SidebarProps) {
  const { user } = useAuthStore()
  const toast = useToast()
  const { theme, toggleTheme } = useThemeStore()
  const { t } = useTranslation()
  const location = useLocation()
  const navigate = useNavigate()
  const settingsOpen = useSettingsModalStore((state) => state.open)
  const openSettings = useSettingsModalStore((state) => state.openSettings)
  const isDarkTheme = theme === 'dark'
  const themeActionLabel = isDarkTheme ? t('nav.switchToLight') : t('nav.switchToDark')
  const collapseActionLabel = collapsed ? '展开侧边栏' : '收起侧边栏'
  const canManage = user?.role === 'admin' && !user.child_mode
  const settingsLabel = t('settings.title')

  const displayName = user?.nickname?.trim() || user?.username || 'Admin'
  const initials = displayName.slice(0, 1).toUpperCase()
  const myNavigationItem = {
    to: '/my', icon: <UserRound size={18} aria-hidden="true" />, label: t('nav.my'),
    activeOn: ['/profile', '/history', '/playlists', '/stats', '/files', '/preprocess'],
  }
  const navigationItems = [
    { to: '/', end: true, icon: <Home size={18} aria-hidden="true" />, label: t('nav.home') },
    {
      to: '/browse', icon: <Film size={18} aria-hidden="true" />, label: t('nav.browse'),
      activeOn: ['/search', '/media/', '/series/', '/collections', '/person/'],
    },
    { to: '/library', icon: <LibraryBig size={18} aria-hidden="true" />, label: t('nav.libraryHub') },
    { to: '/favorites', icon: <Heart size={18} aria-hidden="true" />, label: t('nav.favorites') },
  ]
  // Keep the mobile search shortcut; the desktop toolbar already offers search.
  const searchNavigationItem = { to: '/search', icon: <Search size={18} aria-hidden="true" />, label: t('nav.search') }
  const bottomNavigationItems = [
    navigationItems[0],
    { ...navigationItems[1], activeOn: (navigationItems[1].activeOn ?? []).filter((prefix) => prefix !== '/search') },
    navigationItems[2],
    searchNavigationItem,
    navigationItems[3],
    { ...myNavigationItem, activeOn: [...myNavigationItem.activeOn, '/admin', '/manage-library'] },
  ]

  const handleLogout = async () => {
    const confirmed = await logoutDevice()
    if (!useAuthStore.getState().isAuthenticated) navigate('/login')
    if (!confirmed && !useAuthStore.getState().isAuthenticated) toast.info('已在本机退出。需要撤销其他登录时，请在“登录设备”中操作。')
  }

  return (
    <>
      <aside id="main-sidebar" className="nv-rail" aria-label="主导航" data-collapsed={collapsed ? 'true' : 'false'}>
        <div className="nv-rail-brand-row">
          {!collapsed && (
            <button type="button" className="nv-rail-wordmark" onClick={() => navigate('/')} aria-label="返回首页">
              <span className="nv-rail-brand-orb overflow-hidden" aria-hidden="true">
                <img src="/assets/nowen-video.svg" alt="" className="h-full w-full object-cover" />
              </span>
              <span className="nv-rail-brand-copy">
                <strong>Nowen</strong>
                <span>Video</span>
              </span>
            </button>
          )}

          {onCollapsedChange && (
            <button
              type="button"
              className="nv-rail-collapse-toggle"
              onClick={() => onCollapsedChange(!collapsed)}
              aria-label={collapseActionLabel}
              aria-controls="main-sidebar"
              aria-expanded={!collapsed}
              title={collapseActionLabel}
            >
              {collapsed
                ? <ChevronRight size={16} aria-hidden="true" />
                : <ChevronLeft size={16} aria-hidden="true" />}
            </button>
          )}
        </div>

        <nav className="nv-rail-scroll">
          <NavigationRailSection>
            {[...navigationItems, myNavigationItem].map((item) => <NavigationRailLink key={item.to} {...item} />)}
            {import.meta.env.MODE === 'cloudflare' && (
              <NavigationRailLink to="/manage-library" icon={<Settings size={18} aria-hidden="true" />} label="管理片库" />
            )}
          </NavigationRailSection>
        </nav>

        <div className="nv-rail-footer">
          <button
            type="button"
            className="nv-rail-profile"
            onClick={() => navigate('/my')}
            aria-label={t('nav.my')}
            title={displayName}
          >
            <span className="nv-rail-avatar" aria-hidden="true">{initials}</span>
            <span className="nv-rail-profile-copy">
              <strong>{displayName}</strong>
              <span>{user?.child_mode ? '儿童空间' : user?.role === 'admin' ? '管理员' : '用户'}</span>
            </span>
          </button>

          <div className="nv-rail-footer-actions">
            <button
              type="button"
              className={`nv-rail-action${settingsOpen || location.pathname === '/admin' ? ' active' : ''}`}
              onClick={() => openSettings(canManage ? 'library' : defaultPersonalSection)}
              aria-label={settingsLabel}
              aria-expanded={settingsOpen}
              title={settingsLabel}
            >
              <Settings size={15} aria-hidden="true" />
            </button>
            <button
              type="button"
              className="nv-rail-action"
              onClick={(event) => toggleTheme({ x: event.clientX, y: event.clientY })}
              aria-label={themeActionLabel}
              aria-pressed={!isDarkTheme}
              title={themeActionLabel}
            >
              {isDarkTheme ? <Sun size={15} aria-hidden="true" /> : <Moon size={15} aria-hidden="true" />}
            </button>
            {import.meta.env.MODE !== 'demo' && (
              <button type="button" className="nv-rail-action" onClick={handleLogout} aria-label={t('nav.logout')} title={t('nav.logout')}>
                <LogOut size={15} aria-hidden="true" />
              </button>
            )}
          </div>
        </div>
      </aside>

      <BottomNavigation items={bottomNavigationItems} />
    </>
  )
}
