import { Component, Suspense, useEffect, useLayoutEffect, useMemo, useRef, useState, type FormEvent, type ReactNode } from 'react'
import { Outlet, useLocation, useNavigate } from 'react-router-dom'
import { Moon, Search, Sun } from 'lucide-react'
import { useAuthStore } from '@/stores/auth'
import { useThemeStore } from '@/stores/theme'
import Sidebar from './Sidebar'
import PageLoader from './PageLoader'
import GlobalSettingsModal from './admin/GlobalSettingsModal'
import { Button, PageContainer } from './design-system'
import { NowenAtmosphere, NowenEnergyDock } from './nowen'
import { durations, easeSmooth } from '@/lib/motion'
import { AppShell } from '@/ui'

const SCROLL_KEY_PREFIX = 'nowen_scroll_'
const SIDEBAR_COLLAPSED_KEY = 'nowen_sidebar_collapsed'
const WIDE_PAGE_PREFIXES = ['/browse', '/search', '/library', '/files', '/preprocess', '/admin', '/collections', '/media/', '/series/', '/person/']
const DETAIL_PAGE_PREFIXES = ['/media/', '/series/', '/person/']

const TITLE_BY_PREFIX: Array<[string, string]> = [
  ['/browse', '找片'],
  ['/search', '搜索'],
  ['/favorites', '想看'],
  ['/history', '观看历史'],
  ['/playlists', '播放列表'],
  ['/collections', '合集'],
  ['/files', '文件管理'],
  ['/manage-library', '管理片库'],
  ['/preprocess', '任务中心'],
  ['/stats', '统计'],
  ['/profile', '个人资料'],
  ['/my', '我的'],
  ['/library/', '媒体库'],
  ['/library', '片库'],
  ['/series/', '剧集详情'],
  ['/media/', '媒体详情'],
  ['/person/', '人物详情'],
]

const SAFE_INLINE_STYLE = {
  paddingInlineStart: 'max(var(--nv-page-gutter), env(safe-area-inset-left, 0px))',
  paddingInlineEnd: 'max(var(--nv-page-gutter), env(safe-area-inset-right, 0px))',
} as const

function resolveTitle(pathname: string) {
  if (pathname === '/') return '首页'
  return TITLE_BY_PREFIX.find(([prefix]) => pathname.startsWith(prefix))?.[1] ?? 'Nowen Video'
}

function readInitialSidebarCollapsed() {
  try {
    return window.localStorage.getItem(SIDEBAR_COLLAPSED_KEY) === '1'
  } catch {
    return false
  }
}

function formatNowTime() {
  const now = new Date()
  return `${String(now.getHours()).padStart(2, '0')}:${String(now.getMinutes()).padStart(2, '0')}`
}

function MinimalToolbar() {
  const location = useLocation()
  const navigate = useNavigate()
  const { theme, toggleTheme } = useThemeStore()
  const inputRef = useRef<HTMLInputElement>(null)
  const title = useMemo(() => resolveTitle(location.pathname), [location.pathname])
  const isDetailRoute = DETAIL_PAGE_PREFIXES.some((prefix) => location.pathname.startsWith(prefix))
  const searchFromUrl = location.pathname === '/search' ? new URLSearchParams(location.search).get('q') || '' : ''
  const [query, setQuery] = useState(searchFromUrl)
  const [clock, setClock] = useState(formatNowTime)

  useEffect(() => {
    if (location.pathname === '/search') setQuery(searchFromUrl)
  }, [location.pathname, searchFromUrl])

  useEffect(() => {
    const timer = window.setInterval(() => setClock(formatNowTime()), 15_000)
    return () => window.clearInterval(timer)
  }, [])

  useEffect(() => {
    const handleKeyDown = (event: KeyboardEvent) => {
      if ((event.metaKey || event.ctrlKey) && event.key.toLowerCase() === 'k') {
        event.preventDefault()
        if (inputRef.current) {
          inputRef.current.focus()
          inputRef.current.select()
        } else {
          navigate('/search')
        }
      }
    }
    window.addEventListener('keydown', handleKeyDown)
    return () => window.removeEventListener('keydown', handleKeyDown)
  }, [navigate])

  const handleSearch = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault()
    const next = query.trim()
    navigate(next ? `/search?q=${encodeURIComponent(next)}` : '/search')
  }

  if (location.pathname === '/browse' || location.pathname === '/search' || location.pathname === '/admin') return null

  const isDark = theme === 'dark'

  return (
    <header className="nv-minimal-toolbar" style={SAFE_INLINE_STYLE}>
      <div className="nv-minimal-toolbar-side">
        <button
          type="button"
          className="nv-mobile-brand-orb overflow-hidden"
          onClick={() => navigate('/')}
          aria-label="返回首页"
          title="Nowen Video 首页"
        >
          <img src="/assets/nowen-video.svg" alt="Nowen Video" className="h-full w-full object-cover" />
        </button>
        {!isDetailRoute && (
          <span className="nv-toolbar-route-pill">
            <span className="nowen-energy-dot" aria-hidden="true" />
            <span className="nv-toolbar-route-title">{title}</span>
          </span>
        )}
      </div>

      <form className="nv-toolbar-search" role="search" onSubmit={handleSearch}>
        <Search size={15} aria-hidden="true" />
        <input
          ref={inputRef}
          value={query}
          onChange={(event) => setQuery(event.target.value)}
          placeholder="搜部好片、演员或剧集..."
          aria-label="搜索片名"
        />
        <kbd className="nv-toolbar-kbd" aria-hidden="true">⌘K</kbd>
      </form>

      <div className="nv-minimal-toolbar-side nv-minimal-toolbar-side--end">
        <span className="nv-toolbar-clock" aria-label="当前时间">{clock}</span>
        <button
          type="button"
          className="nv-toolbar-theme-btn"
          onClick={(event) => toggleTheme({ x: event.clientX, y: event.clientY })}
          aria-label={isDark ? '切换到晴空白昼主题' : '切换到深空星云主题'}
          title={isDark ? '切换晴空白昼' : '切换深空星云'}
        >
          {isDark ? <Sun size={16} aria-hidden="true" /> : <Moon size={16} aria-hidden="true" />}
        </button>
      </div>
    </header>
  )
}

class RouteErrorBoundary extends Component<
  { routeKey: string; children: ReactNode },
  { hasError: boolean; prevKey: string }
> {
  state = { hasError: false, prevKey: this.props.routeKey }

  static getDerivedStateFromProps(nextProps: { routeKey: string }, prevState: { hasError: boolean; prevKey: string }) {
    if (nextProps.routeKey !== prevState.prevKey) {
      return { hasError: false, prevKey: nextProps.routeKey }
    }
    return null
  }

  static getDerivedStateFromError() {
    return { hasError: true }
  }

  componentDidCatch(error: Error) {
    const msg = error?.message || ''
    if (/dynamically imported module|Loading chunk|MIME type/i.test(msg)) {
      window.location.reload()
    }
  }

  render() {
    if (this.state.hasError) {
      return (
        <div className="flex flex-col items-center justify-center gap-3 py-20 text-center">
          <p className="text-sm text-[var(--nv-text-secondary)]">页面资源已更新或加载异常，刷新即可恢复。</p>
          <Button variant="primary" size="sm" onClick={() => window.location.reload()}>
            立即刷新
          </Button>
        </div>
      )
    }
    return this.props.children
  }
}

export default function Layout() {
  const location = useLocation()
  const mainRef = useRef<HTMLElement>(null)
  const previousPathRef = useRef(location.pathname)
  const viewerId = useAuthStore((state) => state.user?.id)
  const [sidebarCollapsed, setSidebarCollapsed] = useState(readInitialSidebarCollapsed)
  const isWidePage = location.pathname === '/' || WIDE_PAGE_PREFIXES.some((prefix) => location.pathname.startsWith(prefix))
  const usesLocalDetailChrome = location.pathname.startsWith('/media/') || location.pathname.startsWith('/series/')

  useEffect(() => {
    try {
      window.localStorage.setItem(SIDEBAR_COLLAPSED_KEY, sidebarCollapsed ? '1' : '0')
    } catch {
      // Storage may be unavailable in privacy-restricted browser contexts.
    }
  }, [sidebarCollapsed])

  useEffect(() => {
    const mainEl = mainRef.current
    if (!mainEl) return
    const key = SCROLL_KEY_PREFIX + viewerId + location.pathname + location.search
    let target = 0
    try { target = Math.max(0, Number(sessionStorage.getItem(key)) || 0) } catch { /* Optional storage. */ }
    let restoring = target > 0
    let lastPosition = target
    let frame = 0
    const save = () => {
      if (restoring) return
      try { sessionStorage.setItem(key, String(lastPosition)) } catch { /* Optional storage. */ }
    }
    const restore = () => {
      if (!restoring) return
      mainEl.scrollTop = target
      if (Math.abs(mainEl.scrollTop - target) < 1) { restoring = false; lastPosition = mainEl.scrollTop }
    }
    // Lazy pages initially render a short loader. Restore again when their
    // content grows instead of overwriting the saved offset with a clamped zero.
    const observer = new ResizeObserver(restore)
    Array.from(mainEl.children).forEach((child) => observer.observe(child))
    mainEl.scrollTop = 0
    frame = requestAnimationFrame(restore)
    const stopRestoring = () => { restoring = false }
    const handleScroll = () => {
      if (!restoring) lastPosition = mainEl.scrollTop
      cancelAnimationFrame(frame)
      frame = requestAnimationFrame(save)
    }
    mainEl.addEventListener('scroll', handleScroll, { passive: true })
    mainEl.addEventListener('wheel', stopRestoring, { passive: true })
    mainEl.addEventListener('touchstart', stopRestoring, { passive: true })
    mainEl.addEventListener('pointerdown', stopRestoring)
    mainEl.addEventListener('keydown', stopRestoring)
    return () => {
      cancelAnimationFrame(frame)
      save()
      observer.disconnect()
      mainEl.removeEventListener('scroll', handleScroll)
      mainEl.removeEventListener('wheel', stopRestoring)
      mainEl.removeEventListener('touchstart', stopRestoring)
      mainEl.removeEventListener('pointerdown', stopRestoring)
      mainEl.removeEventListener('keydown', stopRestoring)
    }
  }, [location.pathname, location.search, viewerId])

  // Animate only route *path* changes. Never remount the Outlet or animate search
  // params: doing so would reset page state and interfere with scroll recovery.
  useLayoutEffect(() => {
    if (previousPathRef.current === location.pathname) return
    previousPathRef.current = location.pathname
    const element = mainRef.current?.querySelector<HTMLElement>(':scope > .nv-page-container')
    const reducedMotion = window.matchMedia('(prefers-reduced-motion: reduce)')
    if (!element?.animate || reducedMotion.matches) return

    // Opacity keeps viewport-fixed overlays and sticky toolbars in place.
    const animation = element.animate(
      [{ opacity: 0.88 }, { opacity: 1 }],
      { duration: durations.page * 1000, easing: `cubic-bezier(${easeSmooth.join(', ')})` },
    )
    const cancel = () => animation.cancel()
    reducedMotion.addEventListener('change', cancel, { once: true })
    return () => {
      reducedMotion.removeEventListener('change', cancel)
      cancel()
    }
  }, [location.pathname])

  return (
    <AppShell
      className="nv-navigation-shell"
      sidebar={(
        <Sidebar
          collapsed={sidebarCollapsed}
          onCollapsedChange={setSidebarCollapsed}
        />
      )}
    >
      <NowenAtmosphere />
      <main
        ref={mainRef}
        id="main-scroll-container"
        className="nv-main-scroll relative z-10 min-w-0 flex-1 overflow-y-auto overscroll-contain"
      >
        {import.meta.env.MODE === 'demo' && (
          <p className="border-b border-[var(--color-glass-border)] py-2 text-center text-xs text-[var(--nv-text-secondary)]" style={SAFE_INLINE_STYLE}>
            公开演示 · 奥斯卡获奖片库 · 示意封面与播放样片
            <a href="/demo-credits.html" className="ml-2 underline underline-offset-2">资料与图片来源</a>
          </p>
        )}
        <MinimalToolbar />
        <PageContainer
          width={isWidePage ? 'wide' : 'content'}
          className={usesLocalDetailChrome ? 'nv-page-container--detail' : 'nv-page-container--minimal'}
          style={SAFE_INLINE_STYLE}
        >
          <RouteErrorBoundary routeKey={location.pathname + location.search}>
            <Suspense fallback={<PageLoader />}>
              <Outlet />
            </Suspense>
          </RouteErrorBoundary>
        </PageContainer>
      </main>
      <NowenEnergyDock />
      <GlobalSettingsModal />
    </AppShell>
  )
}
