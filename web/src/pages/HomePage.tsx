import { useEffect, useRef, useState, useCallback, useMemo } from 'react'
import { Link } from 'react-router-dom'
import { libraryApi, mediaApi, recommendApi, streamApi } from '@/api'
import { useWebSocket, WS_EVENTS } from '@/hooks/useWebSocket'
import { useTranslation } from '@/i18n'
import { usePageCache } from '@/hooks/usePageCache'
import { useAuthStore } from '@/stores/auth'
import { useSettingsModalStore } from '@/stores/settingsModal'
import { episodeLabel, remainingMinutes } from '@/utils/viewing'
import { formatProgress } from '@/utils/format'
import type { Library, WatchHistory, RecommendedMedia, MixedItem } from '@/types'
import MediaCard from '@/components/MediaCard'
import SuggestOne from '@/components/SuggestOne'
import FamilyRemainingChip from '@/components/FamilyRemainingChip'
import HeroCarousel from '@/components/HeroCarousel'
import { Button, EmptyState, Section } from '@/components/design-system'
import { NowenSpotlightCard } from '@/components/nowen'
import { MediaArtwork, MediaRail } from '@/ui'
import { ChevronRight, Film, Flame, LayoutGrid, Play, Popcorn, Sparkles, Tv } from 'lucide-react'

interface HomeData {
  recentItems: MixedItem[]
  continueList: WatchHistory[]
  recommendations: RecommendedMedia[]
  libraries: Library[]
  contentFailed: boolean
  historyFailed: boolean
  librariesFailed: boolean
}

interface HomeShelf {
  key: string
  title: string
  to: string
  items: MixedItem[]
}

function getContinueArtwork(item: WatchHistory): string | null {
  const media = item.media
  if (media.media_type === 'episode' && media.series_id && media.series?.backdrop_path) {
    return streamApi.getSeriesBackdropUrl(media.series_id)
  }
  if (media.media_type === 'episode' && media.series_id && media.series?.poster_path) {
    return streamApi.getSeriesPosterUrl(media.series_id)
  }
  if (media.backdrop_path) return streamApi.getBackdropUrl(item.media_id)
  if (media.poster_path) return streamApi.getPosterUrl(item.media_id)
  return null
}

function getHomeGreetingCopy() {
  const hour = new Date().getHours()
  if (hour >= 5 && hour < 11) return { tag: '早安片场', line: '清晨光线正好，挑一部轻快好片暖场吧' }
  if (hour >= 11 && hour < 14) return { tag: '午休加映', line: '午间小憩片刻，爆米花已经准备就绪' }
  if (hour >= 14 && hour < 18) return { tag: '午后影厅', line: '拉上窗帘，随时进入你的私人放映空间' }
  if (hour >= 18 && hour < 23) return { tag: '黄金夜场', line: '灯光调暗，今晚想让哪部故事先开场？' }
  return { tag: '午夜限定', line: '夜深安静，适合独享一场好梦般的电影' }
}

function RailTitleLink({ to, label, count }: { to: string; label: string; count?: number }) {
  return (
    <Link to={to} className="nv-home-rail-title-link">
      <span className="nowen-energy-dot" aria-hidden="true" />
      <span>{label}</span>
      {typeof count === 'number' && count > 0 && (
        <span className="nv-home-rail-count">{count}</span>
      )}
      <ChevronRight size={16} strokeWidth={1.9} aria-hidden="true" />
    </Link>
  )
}

export default function HomePage() {
  const { on, off } = useWebSocket()
  const user = useAuthStore((state) => state.user)
  const { t, locale } = useTranslation()
  const [includeAll, setIncludeAll] = useState(false)
  const catalog = includeAll ? undefined : 'home'
  const refreshTimerRef = useRef<ReturnType<typeof setTimeout> | null>(null)

  const { data, loading, refreshing, error, refetch, invalidate } = usePageCache<HomeData>(
    `home:family:${user?.id || 'guest'}:${catalog ?? 'all'}`,
    async () => {
      const requests = [
        mediaApi.recentMixed(24, catalog),
        mediaApi.continueWatching(10, catalog),
        recommendApi.getRecommendations(5, catalog),
        libraryApi.list(),
      ] as const

      const results = await Promise.allSettled(requests)
      const [recentResult, continueResult, recommendResult, libraryResult] = results
      const recentItems = recentResult.status === 'fulfilled' ? (recentResult.value.data.data || []) : []
      return {
        recentItems,
        continueList: continueResult.status === 'fulfilled' ? (continueResult.value.data.data || []) : [],
        recommendations: recommendResult.status === 'fulfilled' ? (recommendResult.value.data.data || []) : [],
        libraries: libraryResult.status === 'fulfilled' ? (libraryResult.value.data.data || []) : [],
        contentFailed: recentResult.status === 'rejected',
        historyFailed: continueResult.status === 'rejected',
        librariesFailed: libraryResult.status === 'rejected',
      }
    },
    { ttl: 30_000 },
  )

  const recentItems = data?.recentItems ?? []
  const continueList = data?.continueList ?? []
  const recommendations = data?.recommendations ?? []
  const libraries = data?.libraries ?? []
  const hasBothModes = libraries.some((lib) => lib.content_mode === 'jav')
    && libraries.some((lib) => lib.content_mode !== 'jav')
  const watchStateByMediaId = useMemo(() => Object.fromEntries(
    continueList.map((item) => [item.media_id, { position: item.position, duration: item.duration }]),
  ), [continueList])

  const silentRefresh = useCallback(() => refetch(true), [refetch])

  useEffect(() => {
    let lastProgressRefreshAt = 0
    let progressTimer: ReturnType<typeof setTimeout> | null = null

    const debouncedRefresh = () => {
      if (progressTimer) {
        clearTimeout(progressTimer)
        progressTimer = null
      }
      if (refreshTimerRef.current) clearTimeout(refreshTimerRef.current)
      refreshTimerRef.current = setTimeout(silentRefresh, 800)
    }
    const handleLibraryDeleted = () => {
      invalidate()
      silentRefresh()
    }
    const handleContentChanged = () => debouncedRefresh()
    const handleScanProgress = () => {
      const now = Date.now()
      if (lastProgressRefreshAt === 0 || now - lastProgressRefreshAt >= 2500) {
        if (progressTimer) return
        const delay = lastProgressRefreshAt === 0 ? 300 : 200
        progressTimer = setTimeout(() => {
          progressTimer = null
          lastProgressRefreshAt = Date.now()
          silentRefresh()
        }, delay)
      }
    }

    on(WS_EVENTS.LIBRARY_DELETED, handleLibraryDeleted)
    on(WS_EVENTS.LIBRARY_UPDATED, handleContentChanged)
    on(WS_EVENTS.SCAN_PROGRESS, handleScanProgress)
    on(WS_EVENTS.SCAN_COMPLETED, handleContentChanged)
    on(WS_EVENTS.SCRAPE_COMPLETED, handleContentChanged)

    return () => {
      off(WS_EVENTS.LIBRARY_DELETED, handleLibraryDeleted)
      off(WS_EVENTS.LIBRARY_UPDATED, handleContentChanged)
      off(WS_EVENTS.SCAN_PROGRESS, handleScanProgress)
      off(WS_EVENTS.SCAN_COMPLETED, handleContentChanged)
      off(WS_EVENTS.SCRAPE_COMPLETED, handleContentChanged)
      if (progressTimer) clearTimeout(progressTimer)
      if (refreshTimerRef.current) clearTimeout(refreshTimerRef.current)
    }
  }, [on, off, invalidate, silentRefresh])

  useEffect(() => {
    if (!user?.child_mode) return
    const refresh = () => { if (document.visibilityState === 'visible') void silentRefresh() }
    const timer = window.setInterval(refresh, 30_000)
    window.addEventListener('focus', refresh)
    return () => { window.clearInterval(timer); window.removeEventListener('focus', refresh) }
  }, [user?.child_mode, silentRefresh])

  const noContent = recentItems.length === 0 && continueList.length === 0 && recommendations.length === 0
  const loadFailed = Boolean(error || data?.contentFailed)
  const isAdmin = user?.role === 'admin'
  const emptyHint = user?.child_mode ? t('family.emptyChild') : !isAdmin ? t('family.emptyViewer')
    : libraries.length > 0 ? t('family.emptyLibrary') : t('family.emptyAdmin')
  const homeGreeting = useMemo(() => getHomeGreetingCopy(), [])
  const displayName = user?.nickname?.trim() || user?.username || ''

  return (
    <div className="nv-home-page">
      <div className="nv-home-content-flow">
        {!user?.child_mode && (hasBothModes || includeAll) && (
          <div className="flex items-center gap-2" role="group" aria-label="首页内容范围">
            <span className="text-sm text-[var(--nv-text-tertiary)]">首页显示</span>
            <Button size="sm" variant={includeAll ? 'ghost' : 'secondary'} aria-pressed={!includeAll} onClick={() => setIncludeAll(false)}>常规影视</Button>
            <Button size="sm" variant={includeAll ? 'secondary' : 'ghost'} aria-pressed={includeAll} onClick={() => setIncludeAll(true)}>全部媒体</Button>
          </div>
        )}
        {/* NOWEN 灵动迎宾条：编辑感问候 + 盲盒挑片 */}
        {!noContent && (
          <NowenSpotlightCard as="section" className="nv-home-welcome-banner" aria-label="影院迎宾">
            <div className="nv-home-welcome-copy">
              <div className="nv-home-welcome-eyebrow">
                <Popcorn size={13} style={{ color: 'var(--color-playful-warm)' }} aria-hidden="true" />
                <span>{homeGreeting.tag}</span>
                {displayName && (
                  <>
                    <span aria-hidden="true">·</span>
                    <span>Hi, {displayName}</span>
                  </>
                )}
              </div>
              <p className="nv-home-welcome-line">{homeGreeting.line}</p>
            </div>
            <div className="nv-home-welcome-actions">
              <SuggestOne key={user?.id} items={recentItems} childMode={Boolean(user?.child_mode)} />
            </div>
          </NowenSpotlightCard>
        )}

        {user?.child_mode && (
          <div className="flex flex-wrap items-center gap-2">
            <FamilyRemainingChip />
            <p className="text-sm text-[var(--nv-text-tertiary)]">儿童空间 · 只显示家长已确认的影片</p>
          </div>
        )}
        {continueList.length > 0 && (
          <ContinueWatchingRow items={continueList} title={t('home.continueWatching')} locale={locale}
            remainingLabel={(minutes) => minutes === null ? t('family.resume') : t('family.remaining', { minutes })} />
        )}
        {!loading && data?.historyFailed && (
          <div className="flex flex-wrap items-center gap-3 text-sm" role="status">
            <span>{t('family.historyFailed')}</span>
            <Button type="button" variant="secondary" disabled={refreshing} onClick={() => void refetch()}>{t('family.retry')}</Button>
          </div>
        )}
        {(recommendations.length > 0 || recentItems.length > 0) && (
          <section aria-label={t('family.today')} className="nv-home-hero-section">
            <div className="nv-home-section-heading">
              <span className="nv-home-section-icon" aria-hidden="true">
                <Flame size={15} />
              </span>
              <h2>{t('family.today')}</h2>
            </div>
            <HeroCarousel items={recommendations} fallbackItems={recentItems} maxItems={5} watchStateByMediaId={watchStateByMediaId} />
          </section>
        )}
        {libraries.length > 0 && <HomeLibrarySection libraries={libraries} />}
        {loading && noContent && (
          <div className="nv-section-stack" aria-busy="true" aria-label="正在加载首页内容">
            <HomeRailSkeleton title={t('home.continueWatching')} landscape />
            <HomeRailSkeleton title={t('home.recentlyAdded')} />
          </div>
        )}
        {recentItems.length > 0 && (
          <HomePosterShelf shelf={{ key: 'recent', title: t('home.recentlyAdded'), to: '/browse?sort=created_desc', items: recentItems }} watchStateByMediaId={watchStateByMediaId} />
        )}
        {!loading && noContent && (
          <EmptyState icon={<Play size={22} aria-hidden="true" />}
            title={loadFailed ? t('family.loadFailed') : t('family.emptyTitle')}
            description={loadFailed ? t('family.loadFailedHint') : emptyHint}
            action={loadFailed || data?.librariesFailed ? (
              <Button type="button" variant="primary" disabled={refreshing} onClick={() => void refetch()}>{t('family.retry')}</Button>
            ) : import.meta.env.MODE === 'cloudflare' ? (
              <Link className="nv-button" data-variant="primary" to="/manage-library">上传第一部影片</Link>
            ) : isAdmin ? (
              <Button type="button" variant="primary" onClick={() => useSettingsModalStore.getState().openSettings('library')}>
                {libraries.length ? t('family.manageLibrary') : t('family.addFolder')}
              </Button>
            ) : user?.child_mode ? <Button disabled={refreshing} onClick={() => void refetch()}>再看看</Button> : undefined} />
        )}
        {!loading && !noContent && loadFailed && (
          <div className="flex flex-wrap items-center gap-3 text-sm" role="status">
            <span>{t('family.partialFailure')}</span>
            <Button type="button" variant="secondary" disabled={refreshing} onClick={() => void refetch()}>{t('family.retry')}</Button>
          </div>
        )}
      </div>
    </div>
  )
}

function ContinueWatchingRow({
  items,
  title,
  remainingLabel,
  locale,
}: {
  items: WatchHistory[]
  title: string
  remainingLabel: (minutes: number | null) => string
  locale: string
}) {
  return (
    <MediaRail
      title={<RailTitleLink to="/history" label={title} count={items.length} />}
      ariaLabel={title}
      itemCount={items.length}
      className="nv-home-continue-rail"
    >
      {items.map((item) => {
        const percent = formatProgress(item.position, item.duration)
        const displayTitle = item.media.media_type === 'episode' && item.media.series
          ? `${item.media.series.title} · ${episodeLabel(item.media.season_num, item.media.episode_num, locale)}`
          : item.media.title
        const artworkUrl = getContinueArtwork(item)

        return (
          <article key={item.id} className="nv-continue-card group flex-shrink-0">
            <Link to={`/play/${item.media_id}`} className="block" aria-label={`继续播放 ${displayTitle}`}>
              <MediaArtwork
                src={artworkUrl}
                alt=""
                ratio="landscape"
                className="nv-continue-artwork"
                imageClassName="nv-continue-artwork-image"
                fallback={<Play size={22} aria-hidden="true" />}
              >
                <div className="nv-media-card-progress"><span style={{ width: `${percent}%` }} /></div>
              </MediaArtwork>

              <div className="nv-continue-copy">
                <h3 className="nv-media-card-title">{displayTitle}</h3>
                <p className="nv-continue-progress-label">{remainingLabel(remainingMinutes(item.position, item.duration))}</p>
              </div>
            </Link>
          </article>
        )
      })}
    </MediaRail>
  )
}

function HomeRailSkeleton({ title, landscape = false }: { title: string; landscape?: boolean }) {
  return (
    <Section title={title}>
      <div className="flex gap-[var(--nv-grid-gap-x)] overflow-hidden pb-3 pt-1">
        {Array.from({ length: landscape ? 6 : 9 }).map((_, index) => (
          <div key={index} className={landscape ? 'nv-continue-card flex-shrink-0' : 'nv-home-shelf-poster-slot flex-shrink-0'}>
            <div className={`skeleton w-full rounded-[var(--nv-radius-card)] ${landscape ? 'aspect-video' : 'aspect-[2/3]'}`} />
            <div className="mt-2 space-y-2">
              <div className="skeleton h-3 w-3/4" />
              <div className="skeleton h-2.5 w-1/2" />
            </div>
          </div>
        ))}
      </div>
    </Section>
  )
}

function HomeLibrarySection({ libraries }: { libraries: Library[] }) {
  const { t } = useTranslation()
  if (libraries.length === 0) return null
  return (
    <section className="nv-home-library-section" aria-label={t('home.libraries')}>
      <div className="nv-home-section-heading">
        <span className="nv-home-section-icon nv-home-section-icon--accent" aria-hidden="true">
          <Sparkles size={15} />
        </span>
        <h2>{t('home.libraries')}</h2>
        <span className="nv-home-rail-count">{libraries.length}</span>
      </div>
      <div className="nv-home-library-grid">
        {libraries.map((library) => {
          const tone = library.type === 'movie' ? 'movie' : library.type === 'tvshow' ? 'tvshow' : 'mixed'
          return (
            <NowenSpotlightCard key={library.id} interactive className="nv-home-library-card">
              <Link to={`/library/${library.id}`} className="nv-home-library-tile">
                <span className="nv-home-library-icon" data-tone={tone} aria-hidden="true">
                  {library.type === 'movie' ? <Film size={18} /> : library.type === 'tvshow' ? <Tv size={18} /> : <LayoutGrid size={18} />}
                </span>
                <span className="nv-home-library-copy">
                  <span className="flex min-w-0 items-center gap-1.5">
                    <strong>{library.name}</strong>
                    {library.content_mode === 'jav' && (
                      <span role="img" className="shrink-0 text-base leading-none" aria-label={t('home.adultLibrary')} title={t('home.adultLibrary')}>🔞</span>
                    )}
                  </span>
                  {typeof library.media_count === 'number' && (
                    <span className="nv-home-library-count">{t('home.libraryCount', { count: library.media_count })}</span>
                  )}
                </span>
                <ChevronRight size={15} className="nv-home-library-arrow" aria-hidden="true" />
              </Link>
            </NowenSpotlightCard>
          )
        })}
      </div>
    </section>
  )
}

function HomePosterShelf({ shelf, watchStateByMediaId = {} }: {
  shelf: HomeShelf
  watchStateByMediaId?: Record<string, { position: number; duration: number }>
}) {
  return (
    <MediaRail
      title={<RailTitleLink to={shelf.to} label={shelf.title} count={shelf.items.length} />}
      ariaLabel={shelf.title}
      itemCount={shelf.items.length}
      className="nv-home-compact-shelf"
    >
      {shelf.items.slice(0, 16).map((item) => {
        const media = item.type === 'movie' ? item.media : item.series
        if (!media) return null
        // 影片若在继续观看列表里，卡片底部显示观看进度条。
        const watchState = item.media ? watchStateByMediaId[item.media.id] : undefined
        const progress = watchState && watchState.duration > 0
          ? Math.max(0, Math.min(100, Math.round((watchState.position / watchState.duration) * 100)))
          : undefined
        return (
          <div key={`${shelf.key}-${item.type}-${media.id}`} className="nv-home-shelf-poster-slot flex-shrink-0">
            {item.type === 'series' && item.series
              ? <MediaCard series={item.series} showBadges={false} />
              : item.media
                ? <MediaCard media={item.media} showBadges={false} progress={progress} />
                : null}
          </div>
        )
      })}
    </MediaRail>
  )
}
